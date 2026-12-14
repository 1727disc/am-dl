"""High-level orchestration: build one complete, self-verified SPC v2 message.

The toolkit is layered; this module wires the layers together in the order the
real client uses them:

    fields    -> ExtDeviceAuthBlock body, OfflineSync value, padding layout
    dfunc     -> R2 -> DASk -> SessionKeyR1 / SessionKeyR1Integrity
    movieid   -> KDGenMovieId PRNG (when no movieId is supplied)
    tllv      -> plaintext TLLV stream
    container -> 304-byte header + AES-128-CBC payload, then round-trip check

Deterministic seeding contract (frozen; changing a constant changes output for a
given seed, so treat them as part of the public API):

    tllv_rng = Random(seed ^ 0x544C4C56)
    ext_rng  = Random(seed ^ 0x45585441)
    r1_rng   = Random(seed ^ 0x52314446)
    spck     = Random(seed ^ 0x5350434B).randbytes(16)
    data_iv  = Random(seed ^ 0x44415441).randbytes(16)
    movie_id = movieid.generate_movie_id(seed=seed)
"""

from __future__ import annotations

import os
import random
import struct
import time
from dataclasses import dataclass, field, replace
from pathlib import Path
from typing import Any

from . import container, fields, movieid, options as options_mod, session_key, tllv

SEED_TLLV = 0x544C4C56
SEED_EXT = 0x45585441
SEED_R1 = 0x52314446
SEED_SPCK = 0x5350434B
SEED_IV = 0x44415441


class OsRng:
    """os.urandom adapter implementing the RngLike protocol."""

    def randbytes(self, n: int) -> bytes:
        return os.urandom(n)


@dataclass
class SpcRequest:
    """Every input needed to build one SPC v2 message.

    Only cert_der and key_uri are mandatory. Any other field left as None is
    derived from seed (deterministic) or from the OS (random).
    """

    cert_der: bytes
    key_uri: str
    adam_id: int = 0
    movie_id: int | None = None
    now: int | None = None
    seed: int | None = None
    spck: bytes | None = None
    data_iv: bytes | None = None

    # Session-key block. If session_key_r1 is given it is used verbatim; its
    # integrity half is derived from it when not supplied. Otherwise R2 and the
    # key block are generated, with the plaintext fields below as optional inputs.
    r2: bytes | None = None
    session_key_r1: bytes | None = None
    session_key_r1_integrity: bytes | None = None
    sk: bytes | None = None
    hu: bytes | None = None
    r1: bytes | None = None
    r1_iv: bytes | None = None
    config: str | None = None

    # ExtDeviceAuthBlock body (80 B). Built from the certificate when omitted.
    ext_device_auth_body: bytes | None = None
    ext_nonce16: bytes | None = None
    ext_tail32: bytes | None = None


@dataclass
class SpcResult:
    """A generated SPC message plus a human-readable summary of how it was built."""

    data: bytes
    tllv: bytes
    summary: dict[str, Any] = field(default_factory=dict)


def _rand(rng: Any, n: int) -> bytes:
    return rng.randbytes(n) if rng is not None else os.urandom(n)


def _make_rngs(seed: int | None) -> tuple[Any, Any, Any]:
    """Return (tllv_rng, ext_rng, r1_rng); r1_rng is None when not seeded."""
    if seed is None:
        return OsRng(), OsRng(), None
    seed = int(seed)
    return (
        random.Random(seed ^ SEED_TLLV),
        random.Random(seed ^ SEED_EXT),
        random.Random(seed ^ SEED_R1),
    )


def _require_len(value: bytes, n: int, name: str) -> bytes:
    b = bytes(value)
    if len(b) != n:
        raise ValueError(f"{name} must be {n} bytes, got {len(b)}")
    return b


def build_session_block(
    request: SpcRequest, r1_rng: Any
) -> tuple[bytes, bytes, bytes, dict[str, Any]]:
    """Return (r2, session_key_r1, session_key_r1_integrity, meta) and self-check them."""
    r2 = _require_len(request.r2, 21, "r2") if request.r2 is not None else _rand(r1_rng, 21)

    r1_blob = request.session_key_r1
    r1_int = request.session_key_r1_integrity
    if r1_blob is not None:
        r1_blob = _require_len(r1_blob, 112, "session_key_r1")
        if r1_int is None:
            dask = session_key.dfunc(r2)
            pt96 = session_key._aes128_cbc_decrypt(dask, r1_blob[:16], r1_blob[16:112])
            r1_int = pt96[80:96]
        else:
            r1_int = _require_len(r1_int, 16, "session_key_r1_integrity")
    else:
        hu = request.hu
        if hu is None and request.config:
            hu = session_key.derive_hu_from_config(request.config)
        r1_int = request.session_key_r1_integrity
        r1_blob, r1_int = session_key.build_session_key_r1(
            r2,
            sk=request.sk,
            hu=hu,
            r1=request.r1,
            iv=request.r1_iv,
            integrity=r1_int,
            rng=r1_rng,
        )

    check = session_key.verify_session_key_r1(r2, r1_blob, r1_int)
    if not check["valid"]:
        raise RuntimeError("SessionKeyR1 failed the D(R2) AES-128-CBC integrity self-check")

    meta = {
        "r2_hex": r2.hex(),
        "dask_hex": check["dask_hex"],
        "r1_integrity_hex": r1_int.hex(),
    }
    return r2, r1_blob, r1_int, meta


def generate(request: SpcRequest) -> SpcResult:
    """Build one SPC v2 message and run the full self-verification chain.

    Raises ValueError for bad inputs and RuntimeError if any of the three internal
    self-checks fails (container round-trip, R1 integrity, ExtDeviceAuthBlock).
    """
    if not request.key_uri:
        raise ValueError("key_uri must not be empty")
    if not isinstance(request.cert_der, (bytes, bytearray)) or not request.cert_der:
        raise ValueError("cert_der must be non-empty bytes")
    cert_der = bytes(request.cert_der)

    leaf = container.select_leaf_cert(cert_der)
    tllv_rng, ext_rng, r1_rng = _make_rngs(request.seed)

    r2, r1_blob, r1_int, r1_meta = build_session_block(request, r1_rng)

    if request.seed is not None:
        seed = int(request.seed)
        spck = _require_len(request.spck, 16, "spck") if request.spck is not None else random.Random(seed ^ SEED_SPCK).randbytes(16)
        data_iv = _require_len(request.data_iv, 16, "data_iv") if request.data_iv is not None else random.Random(seed ^ SEED_IV).randbytes(16)
        movie_id = int(request.movie_id) if request.movie_id is not None else movieid.generate_movie_id(seed=seed)
    else:
        spck = _require_len(request.spck, 16, "spck") if request.spck is not None else os.urandom(16)
        data_iv = _require_len(request.data_iv, 16, "data_iv") if request.data_iv is not None else os.urandom(16)
        movie_id = int(request.movie_id) if request.movie_id is not None else movieid.generate_movie_id()

    now_ts = int(time.time()) if request.now is None else int(request.now)

    if request.ext_device_auth_body is not None:
        ext80 = _require_len(request.ext_device_auth_body, 80, "ext_device_auth_body")
    else:
        ext80 = fields.build_ext_device_auth_body(
            cert_der, nonce16=request.ext_nonce16, tail32=request.ext_tail32, rng=ext_rng
        )
    ext_check = fields.decrypt_ext_device_auth_body(ext80, expected_cert_der=cert_der)
    if not ext_check["valid"]:
        raise RuntimeError(f"ExtDeviceAuthBlock body failed the K_EXT/IV_EXT self-check: {ext_check['checks']}")

    layout = fields.sample_default_layout(len(request.key_uri.encode("utf-8")), tllv_rng)
    tllv_bytes = tllv.build_tllv_stream(
        request.key_uri,
        request.adam_id,
        movie_id,
        now_ts,
        tllv_rng,
        layout=layout,
        ext_device_auth_body=ext80,
        session_key_r1_integrity=r1_int,
        session_key_r1=r1_blob,
        r2=r2,
    )

    spc_bytes = container.build_spc(tllv_bytes, cert_der, spck=spck, data_iv=data_iv)
    parsed = container.parse_spc(spc_bytes, expected_cert_der=cert_der, spck=spck)
    if not parsed["valid"]:
        raise RuntimeError(f"Generated SPC failed the container self-check: {parsed['checks']}")
    if parsed["plaintext_tllv"] != tllv_bytes:
        raise RuntimeError("Generated SPC failed the AES-128-CBC round-trip verification")

    blocks = tllv.parse_tllv_stream(parsed["plaintext_tllv"])
    sem_count = sum(1 for b in blocks if b["is_semantic"])

    summary: dict[str, Any] = {
        "total_len": parsed["total_len"],
        "header_len": parsed["header_len"],
        "version": parsed["version"],
        "reserved": parsed["reserved"],
        "data_iv": parsed["data_iv_hex"],
        "cert_hash": parsed["cert_hash_hex"],
        "leaf_cert_index": leaf["index"],
        "leaf_cert_offset": leaf["offset"],
        "leaf_cert_len": leaf["length"],
        "payload_len": parsed["payload_len"],
        "payload_blocks_16b": parsed["payload_len"] // 16,
        "tllv_total_blocks": len(blocks),
        "tllv_semantic_blocks": sem_count,
        "tllv_padding_blocks": len(blocks) - sem_count,
        "movie_id": f"0x{movie_id:016x}",
        "movie_id_valid": movieid.is_valid_movie_id(movie_id),
        "adam_id": int(request.adam_id),
        "key_uri": request.key_uri,
        "now": now_ts,
        "seed": request.seed,
        "self_check_valid": True,
        "self_checks": {
            "container_roundtrip": True,
            "r1_integrity": True,
            "ext_device_auth": True,
        },
    }
    summary.update(r1_meta)
    return SpcResult(data=spc_bytes, tllv=tllv_bytes, summary=summary)


def generate_to_file(request: SpcRequest, output: str | os.PathLike) -> dict[str, Any]:
    """Build an SPC message, write it to output and return the summary."""
    result = generate(request)
    out_path = Path(output)
    if out_path.parent and str(out_path.parent) not in ("", "."):
        out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_bytes(result.data)
    summary = dict(result.summary)
    summary["output"] = str(out_path)
    return summary


def inspect_spc(
    data: bytes,
    *,
    expected_cert_der: bytes | None = None,
    spck: bytes | None = None,
    private_key: Any | None = None,
) -> dict[str, Any]:
    """Parse an SPC message, returning a JSON-friendly summary and its TLLV blocks.

    Supply private_key (an RSA private key object) to unwrap SPCK and decrypt the
    payload; supply spck when the payload key is already known.
    """
    raw = bytes(data)
    if len(raw) >= 4 and struct.unpack(">I", raw[:4])[0] == container.SPC_V3_VERSION:
        parsed_v3 = container.parse_spc_v3_container(
            raw,
            expected_cert_der=expected_cert_der,
            master_key=spck,
            private_key=private_key,
        )
        out: dict[str, Any] = dict(parsed_v3)
        plain = parsed_v3.get("plaintext_tllv")
        out["decrypted"] = plain is not None
        if plain is not None:
            raw_tllvs = tllv.parse_tllv_stream(plain)
            out["tllvs"] = raw_tllvs
            out["blocks"] = [
                {
                    "index": b["index"],
                    "offset": b["offset"],
                    "tag": b["tag_hex"],
                    "name": b["name"],
                    "is_semantic": b["is_semantic"],
                    "total": b["total"],
                    "vlen": b["vlen"],
                    "value_hex": b["value"].hex(),
                }
                for b in raw_tllvs
            ]
        else:
            out["blocks"] = None
        return out

    parsed = container.parse_spc(
        raw, expected_cert_der=expected_cert_der, spck=spck, private_key=private_key
    )
    blocks = None
    if parsed["plaintext_tllv"] is not None:
        blocks = [
            {
                "index": b["index"],
                "offset": b["offset"],
                "tag": b["tag_hex"],
                "name": b["name"],
                "is_semantic": b["is_semantic"],
                "total": b["total"],
                "vlen": b["vlen"],
                "value_hex": b["value"].hex(),
            }
            for b in tllv.parse_tllv_stream(parsed["plaintext_tllv"])
        ]
    return {
        "total_len": parsed["total_len"],
        "header_len": parsed["header_len"],
        "version": parsed["version"],
        "reserved": parsed["reserved"],
        "data_iv": parsed["data_iv_hex"],
        "wrapped_key": parsed["wrapped_key_hex"],
        "cert_hash": parsed["cert_hash_hex"],
        "payload_len": parsed["payload_len"],
        "checks": parsed["checks"],
        "valid": parsed["valid"],
        "decrypted": parsed["plaintext_tllv"] is not None,
        "blocks": blocks,
    }


def apply_tllv_options(
    spc_bytes: bytes,
    *,
    cert_der: bytes,
    spck: bytes,
    options: options_mod.SpcTllvOptions,
    seed: int | None = None,
    container_version: int = container.SPC_V2_VERSION,
) -> tuple[bytes, bytes]:
    """Apply ``SpcTllvOptions`` to a base SPC v2 message and repackage as SPC v2 or v3."""
    parsed = container.parse_spc(bytes(spc_bytes), spck=spck)
    if not parsed.get("valid") or parsed.get("plaintext_tllv") is None:
        raise ValueError("base SPC failed validation before TLLV alignment")
    aligned_plain = options_mod.transform_tllv_stream(
        bytes(parsed["plaintext_tllv"]),
        options=options,
        seed=seed,
    )
    if container_version == container.SPC_V3_VERSION:
        rebuilt_v3, _, _ = container.build_spc_v3_container(
            aligned_plain,
            bytes(cert_der),
            master_key=spck,
        )
        verify_v3 = container.parse_spc_v3_container(
            rebuilt_v3,
            expected_cert_der=bytes(cert_der),
            master_key=spck,
        )
        if not verify_v3.get("valid"):
            raise RuntimeError(f"aligned SPC v3 failed container validation: {verify_v3.get('checks')}")
        return rebuilt_v3, aligned_plain
    if container_version != container.SPC_V2_VERSION:
        raise ValueError(f"unsupported SPC container version: {container_version}")
    rebuilt = container.build_spc(
        aligned_plain,
        bytes(cert_der),
        spck=spck,
        data_iv=bytes(parsed["data_iv"]),
    )
    verify = container.parse_spc(rebuilt, expected_cert_der=bytes(cert_der), spck=spck)
    if not verify.get("valid"):
        raise RuntimeError(f"aligned SPC failed container validation: {verify.get('checks')}")
    return bytes(rebuilt), aligned_plain


def build_spc_v3_video(
    cert_der: bytes,
    key_uri: str,
    adam_id: int,
    *,
    config: str | None = None,
    spck: bytes | None = None,
    seed: int | None = None,
    now: int | None = None,
    tllv_options: options_mod.SpcTllvOptions | None = None,
    protocol_version_used: int = 2,
    r2_v3: bytes | None = None,
    sk_r1_v3: bytes | None = None,
    ext_device_auth: bytes | None = None,
    device_identity: bytes | None = None,
    windows_ext_context: bytes | None = None,
) -> SpcResult:
    """Build an SPC v3 video container message aligned with Main/4K client options."""
    if tllv_options is None:
        opts = options_mod.SpcTllvOptions.windows_v3_video(
            protocol_version_used=protocol_version_used,
            ext_device_auth=ext_device_auth,
            device_identity=device_identity,
            r2_v3=r2_v3,
            sk_r1_v3=sk_r1_v3,
            windows_ext_context=windows_ext_context,
        )
    else:
        updates: dict[str, Any] = {}
        if ext_device_auth is not None:
            updates["ext_device_auth"] = ext_device_auth
        if device_identity is not None:
            updates["device_identity"] = device_identity
        if r2_v3 is not None:
            updates["r2_v3"] = r2_v3
        if sk_r1_v3 is not None:
            updates["sk_r1_v3"] = sk_r1_v3
        if windows_ext_context is not None:
            updates["windows_ext_context"] = windows_ext_context
        opts = replace(tllv_options, **updates) if updates else tllv_options

    if spck is not None:
        spck_bytes = _require_len(spck, 16, "spck")
    elif seed is not None:
        spck_bytes = random.Random(int(seed) ^ SEED_SPCK).randbytes(16)
    else:
        spck_bytes = os.urandom(16)

    base = generate(
        SpcRequest(
            cert_der=bytes(cert_der),
            key_uri=key_uri,
            adam_id=int(adam_id),
            config=config,
            spck=spck_bytes,
            seed=seed,
            now=now,
        )
    )
    v3_bytes, aligned_plain = apply_tllv_options(
        base.data,
        cert_der=bytes(cert_der),
        spck=spck_bytes,
        options=opts,
        seed=seed,
        container_version=container.SPC_V3_VERSION,
    )
    summary = dict(base.summary)
    summary["tllv_options"] = opts.describe()
    summary["spc_version"] = container.SPC_V3_VERSION
    summary["container_len"] = len(v3_bytes)
    summary["has_video_session_key"] = bool(opts.r2_v3 and opts.sk_r1_v3)
    return SpcResult(data=v3_bytes, tllv=aligned_plain, summary=summary)
