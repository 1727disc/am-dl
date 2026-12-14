"""SPC v2 container builder and parser (pure Python + cryptography).

Implements the verified SPC v2 binary container format:

Header layout (304 bytes total, big-endian):
  0x000..0x004 (  4 B): version        = 2
  0x004..0x008 (  4 B): reserved       = 0
  0x008..0x018 ( 16 B): dataIV         = AES-128-CBC IV
  0x018..0x118 (256 B): wrappedKey     = RSA-2048-OAEP-SHA256(SPCK)
  0x118..0x12C ( 20 B): certHash       = SHA-1(leaf certificate DER)
  0x12C..0x130 (  4 B): payloadLength  = len(encrypted TLLV payload)
  0x130..      (  N B): payload        = AES-128-CBC(SPCK, dataIV, tllv_bytes)

Payload encryption uses raw AES-128-CBC without extra PKCS#7 padding because
the plaintext TLLV stream is already 16-byte aligned (payloadLength % 16 == 0).
"""

from __future__ import annotations

import hashlib
import hmac
import os
import struct
from typing import Any

from cryptography import x509
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric import padding as asym_padding
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
from cryptography.hazmat.primitives.cmac import CMAC

SPC_V2_VERSION = 2
SPC_V2_RESERVED = 0
SPC_V2_HEADER_LEN = 304

SPC_V3_VERSION = 3
SPC_V3_RESERVED = 0
SPC_V3_HEADER_LEN = 328
SPC_V3_INTEGRITY_TAG_LEN = 16
SPC_V3_MIN_LEN = SPC_V3_HEADER_LEN + SPC_V3_INTEGRITY_TAG_LEN
SPC_V3_WRAPPED_KEY_LEN = 256
SPC_V3_CERT_HASH_LEN = 32
SPC_V3_PROTOCOL_VERSION_UUID = bytes.fromhex("6644ff2ba87c99b6ff9655270cd068a6")
SPC_V3_ENCRYPTION_KEY_SEED = bytes.fromhex("70d1e6c34f07e849b3a624340f4f176d")
SPC_V3_INTEGRITY_KEY_SEED = bytes.fromhex("96d3435f6ef08d7d121fa86b253e4ac9")
SPC_V3_ENCRYPTION_IV_SEED = bytes.fromhex("c11b3ed1a3803f4e1322a08803145ac6")

OFF_VERSION = 0x00
OFF_RESERVED = 0x04
OFF_DATA_IV = 0x08
OFF_WRAPPED_KEY = 0x18
OFF_CERT_HASH = 0x118
OFF_PAYLOAD_LEN = 0x12C
OFF_PAYLOAD = 0x130

LEN_DATA_IV = 16
LEN_SPCK = 16
LEN_WRAPPED_KEY = 256
LEN_CERT_HASH = 20


def split_der_certs(cert_bundle: bytes) -> list[tuple[int, bytes]]:
    """Split one or more concatenated X.509 DER certificates.

    Returns a list of (offset, der_bytes) tuples.
    """
    if not cert_bundle:
        raise ValueError("Empty certificate buffer")
    out: list[tuple[int, bytes]] = []
    off = 0
    total_len = len(cert_bundle)
    while off < total_len:
        if off + 2 > total_len or cert_bundle[off] != 0x30:
            raise ValueError(f"Expected ASN.1 SEQUENCE (0x30) at offset {off}")
        len_byte = cert_bundle[off + 1]
        if len_byte & 0x80:
            num_octets = len_byte & 0x7F
            if num_octets == 0 or off + 2 + num_octets > total_len:
                raise ValueError(f"Invalid DER indefinite/truncated length at offset {off}")
            body_len = int.from_bytes(cert_bundle[off + 2 : off + 2 + num_octets], "big")
            elem_len = 2 + num_octets + body_len
        else:
            elem_len = 2 + len_byte
        if off + elem_len > total_len:
            raise ValueError(
                f"DER certificate at offset {off} extends beyond buffer ({off + elem_len} > {total_len})"
            )
        out.append((off, cert_bundle[off : off + elem_len]))
        off += elem_len
    return out


def select_leaf_cert(cert_bundle: bytes) -> dict[str, Any]:
    """Select the RSA-2048 leaf certificate from a single DER or concatenated DER bundle.

    For the standard 2598 B FPS certificate bundle, cert[0] (off 0, 1234 B) is the
    1024-bit FPS1 certificate and cert[1] (off 1234, 1364 B) is the 2048-bit leaf
    certificate whose SHA-1 matches certHash.
    """
    entries = split_der_certs(cert_bundle)
    parsed: list[dict[str, Any]] = []
    for idx, (off, raw) in enumerate(entries):
        cert_obj = x509.load_der_x509_certificate(raw)
        pub = cert_obj.public_key()
        key_size = getattr(pub, "key_size", None)
        parsed.append(
            {
                "index": idx,
                "offset": off,
                "length": len(raw),
                "der": raw,
                "sha1": hashlib.sha1(raw).digest(),
                "cert": cert_obj,
                "public_key": pub,
                "key_size": key_size,
                "subject": cert_obj.subject.rfc4514_string(),
            }
        )

    rsa2048 = [p for p in parsed if isinstance(p["public_key"], rsa.RSAPublicKey) and p["key_size"] == 2048]
    if not rsa2048:
        sizes = [(p["index"], p["key_size"], p["subject"]) for p in parsed]
        raise ValueError(f"No RSA-2048 leaf certificate found in bundle: {sizes}")
    return rsa2048[-1]


def cert_sha1(cert_der: bytes) -> bytes:
    """Return the 20-byte SHA-1 hash of the selected RSA-2048 leaf certificate."""
    return select_leaf_cert(cert_der)["sha1"]


def rsa_oaep_sha256_encrypt(public_key: rsa.RSAPublicKey, plaintext: bytes) -> bytes:
    """Encrypt bytes with RSA-2048-OAEP (SHA-256 hash, MGF1-SHA256, empty label)."""
    if not isinstance(public_key, rsa.RSAPublicKey) or public_key.key_size != 2048:
        raise ValueError("RSA-2048 public key is required for SPC v2")
    wrapped = public_key.encrypt(
        plaintext,
        asym_padding.OAEP(
            mgf=asym_padding.MGF1(algorithm=hashes.SHA256()),
            algorithm=hashes.SHA256(),
            label=None,
        ),
    )
    if len(wrapped) != LEN_WRAPPED_KEY:
        raise ValueError(f"Unexpected wrapped key length {len(wrapped)} != {LEN_WRAPPED_KEY}")
    return wrapped


def rsa_oaep_sha256_decrypt(private_key: rsa.RSAPrivateKey, ciphertext: bytes) -> bytes:
    """Decrypt RSA-2048-OAEP-SHA256 wrapped key block."""
    if len(ciphertext) != LEN_WRAPPED_KEY:
        raise ValueError(f"Expected {LEN_WRAPPED_KEY}-byte wrapped key, got {len(ciphertext)}")
    return private_key.decrypt(
        ciphertext,
        asym_padding.OAEP(
            mgf=asym_padding.MGF1(algorithm=hashes.SHA256()),
            algorithm=hashes.SHA256(),
            label=None,
        ),
    )


def aes128_cbc_encrypt_nopad(key: bytes, iv: bytes, plaintext: bytes) -> bytes:
    """Encrypt 16-byte aligned plaintext using raw AES-128-CBC (no extra padding)."""
    if len(key) != LEN_SPCK:
        raise ValueError(f"AES-128 key must be {LEN_SPCK} bytes, got {len(key)}")
    if len(iv) != LEN_DATA_IV:
        raise ValueError(f"AES-128-CBC IV must be {LEN_DATA_IV} bytes, got {len(iv)}")
    if len(plaintext) == 0 or len(plaintext) % 16 != 0:
        raise ValueError(f"Plaintext TLLV length must be a positive multiple of 16, got {len(plaintext)}")
    enc = Cipher(algorithms.AES(key), modes.CBC(iv)).encryptor()
    return enc.update(plaintext) + enc.finalize()


def aes128_cbc_decrypt_nopad(key: bytes, iv: bytes, ciphertext: bytes) -> bytes:
    """Decrypt 16-byte aligned ciphertext using raw AES-128-CBC (no padding strip)."""
    if len(key) != LEN_SPCK:
        raise ValueError(f"AES-128 key must be {LEN_SPCK} bytes, got {len(key)}")
    if len(iv) != LEN_DATA_IV:
        raise ValueError(f"AES-128-CBC IV must be {LEN_DATA_IV} bytes, got {len(iv)}")
    if len(ciphertext) == 0 or len(ciphertext) % 16 != 0:
        raise ValueError(f"Encrypted payload length must be a positive multiple of 16, got {len(ciphertext)}")
    dec = Cipher(algorithms.AES(key), modes.CBC(iv)).decryptor()
    return dec.update(ciphertext) + dec.finalize()


def build_spc(
    tllv_bytes: bytes,
    cert_der: bytes,
    spck: bytes | None = None,
    data_iv: bytes | None = None,
) -> bytes:
    """Assemble a complete SPC v2 binary message from plaintext TLLV bytes.

    Parameters
    ----------
    tllv_bytes : bytes
        Plaintext TLLV stream (must be non-empty and 16-byte aligned).
    cert_der : bytes
        FPS certificate DER (single leaf DER or concatenated DER bundle).
    spck : bytes | None
        16-byte AES-128 payload key (SPCK). Generated via os.urandom(16) if None.
    data_iv : bytes | None
        16-byte AES-128-CBC IV. Generated via os.urandom(16) if None.
    """
    if not isinstance(tllv_bytes, (bytes, bytearray)):
        raise TypeError("tllv_bytes must be bytes")
    tllv = bytes(tllv_bytes)
    if len(tllv) == 0 or len(tllv) % 16 != 0:
        raise ValueError(f"tllv_bytes length must be a positive multiple of 16, got {len(tllv)}")

    key = os.urandom(LEN_SPCK) if spck is None else bytes(spck)
    iv = os.urandom(LEN_DATA_IV) if data_iv is None else bytes(data_iv)
    if len(key) != LEN_SPCK:
        raise ValueError(f"spck must be {LEN_SPCK} bytes, got {len(key)}")
    if len(iv) != LEN_DATA_IV:
        raise ValueError(f"data_iv must be {LEN_DATA_IV} bytes, got {len(iv)}")

    leaf = select_leaf_cert(cert_der)
    wrapped_key = rsa_oaep_sha256_encrypt(leaf["public_key"], key)
    c_hash = leaf["sha1"]
    payload = aes128_cbc_encrypt_nopad(key, iv, tllv)

    header = (
        struct.pack(">II", SPC_V2_VERSION, SPC_V2_RESERVED)
        + iv
        + wrapped_key
        + c_hash
        + struct.pack(">I", len(payload))
    )
    assert len(header) == SPC_V2_HEADER_LEN
    return header + payload


def parse_spc(
    data: bytes,
    *,
    expected_cert_der: bytes | None = None,
    expected_cert_hash: bytes | None = None,
    spck: bytes | None = None,
    private_key: rsa.RSAPrivateKey | None = None,
) -> dict[str, Any]:
    """Parse an SPC v2 binary message and validate structural invariants.

    Optionally verifies certHash against expected_cert_der / expected_cert_hash,
    unwraps SPCK via private_key, and decrypts the TLLV payload when SPCK is known.
    """
    if not isinstance(data, (bytes, bytearray)):
        raise TypeError("data must be bytes")
    raw = bytes(data)
    total_len = len(raw)
    if total_len < SPC_V2_HEADER_LEN:
        raise ValueError(f"SPC buffer too short: {total_len} < {SPC_V2_HEADER_LEN}")

    version, reserved = struct.unpack(">II", raw[OFF_VERSION:OFF_DATA_IV])
    data_iv = raw[OFF_DATA_IV:OFF_WRAPPED_KEY]
    wrapped_key = raw[OFF_WRAPPED_KEY:OFF_CERT_HASH]
    c_hash = raw[OFF_CERT_HASH:OFF_PAYLOAD_LEN]
    (payload_len,) = struct.unpack(">I", raw[OFF_PAYLOAD_LEN:OFF_PAYLOAD])
    payload = raw[OFF_PAYLOAD:]

    exp_hash: bytes | None = None
    if expected_cert_hash is not None:
        exp_hash = bytes(expected_cert_hash)
    elif expected_cert_der is not None:
        exp_hash = cert_sha1(expected_cert_der)

    checks: dict[str, bool] = {
        "version_eq_2": version == SPC_V2_VERSION,
        "reserved_eq_0": reserved == SPC_V2_RESERVED,
        "wrapped_len_256": len(wrapped_key) == LEN_WRAPPED_KEY,
        "cert_hash_len_20": len(c_hash) == LEN_CERT_HASH,
        "payload_non_empty": payload_len > 0,
        "payload_len_mod16": (payload_len % 16) == 0,
        "size_conservation": (SPC_V2_HEADER_LEN + payload_len) == total_len,
    }
    if exp_hash is not None:
        checks["cert_hash_match"] = c_hash == exp_hash

    unwrapped_spck: bytes | None = None
    if private_key is not None:
        unwrapped_spck = rsa_oaep_sha256_decrypt(private_key, wrapped_key)
        checks["oaep_unwrap_len_16"] = len(unwrapped_spck) == LEN_SPCK
        if spck is not None:
            checks["oaep_spck_match"] = unwrapped_spck == bytes(spck)

    decrypt_key = unwrapped_spck if unwrapped_spck is not None else (bytes(spck) if spck is not None else None)
    plaintext_tllv: bytes | None = None
    if (
        decrypt_key is not None
        and checks["size_conservation"]
        and checks["payload_len_mod16"]
        and checks["payload_non_empty"]
    ):
        plaintext_tllv = aes128_cbc_decrypt_nopad(decrypt_key, data_iv, payload)

    return {
        "total_len": total_len,
        "header_len": SPC_V2_HEADER_LEN,
        "version": version,
        "reserved": reserved,
        "data_iv": data_iv,
        "data_iv_hex": data_iv.hex(),
        "wrapped_key": wrapped_key,
        "wrapped_key_hex": wrapped_key.hex(),
        "cert_hash": c_hash,
        "cert_hash_hex": c_hash.hex(),
        "payload_len": payload_len,
        "payload": payload,
        "unwrapped_spck": unwrapped_spck,
        "plaintext_tllv": plaintext_tllv,
        "checks": checks,
        "valid": all(checks.values()),
    }


def aes128_ecb_encrypt(key: bytes, plaintext: bytes) -> bytes:
    """AES-128-ECB encrypt without padding; plaintext length must be a multiple of 16."""
    k = bytes(key)
    pt = bytes(plaintext)
    if len(k) != 16:
        raise ValueError(f"AES-128 key must be 16 bytes, got {len(k)}")
    if len(pt) == 0 or len(pt) % 16 != 0:
        raise ValueError(f"ECB plaintext length must be a positive multiple of 16, got {len(pt)}")
    enc = Cipher(algorithms.AES(k), modes.ECB()).encryptor()
    return enc.update(pt) + enc.finalize()


def aes128_ecb_decrypt(key: bytes, ciphertext: bytes) -> bytes:
    """AES-128-ECB decrypt without padding; ciphertext length must be a multiple of 16."""
    k = bytes(key)
    ct = bytes(ciphertext)
    if len(k) != 16:
        raise ValueError(f"AES-128 key must be 16 bytes, got {len(k)}")
    if len(ct) == 0 or len(ct) % 16 != 0:
        raise ValueError(f"ECB ciphertext length must be a positive multiple of 16, got {len(ct)}")
    dec = Cipher(algorithms.AES(k), modes.ECB()).decryptor()
    return dec.update(ct) + dec.finalize()


def _select_rsa2048_leaf_cert(cert_bundle: bytes) -> tuple[bytes, rsa.RSAPublicKey]:
    certs = split_der_certs(bytes(cert_bundle))
    fallback: tuple[bytes, rsa.RSAPublicKey] | None = None
    for _, der in certs:
        cert_obj = x509.load_der_x509_certificate(der)
        pub = cert_obj.public_key()
        if isinstance(pub, rsa.RSAPublicKey):
            if pub.key_size == 2048:
                return der, pub
            if fallback is None:
                fallback = (der, pub)
    if fallback is not None:
        raise ValueError("SPC v3 requires a 2048-bit RSA leaf certificate")
    raise ValueError("no RSA certificate found in certificate bundle")


def derive_spc_v3_keys(master_key: bytes) -> tuple[bytes, bytes, bytes]:
    """Derive ``(encryption_key, encryption_iv, integrity_key)`` from a 16-byte SPC v3 master key."""
    mk = bytes(master_key)
    if len(mk) != 16:
        raise ValueError(f"master_key must be 16 bytes, got {len(mk)}")
    enc_key = aes128_ecb_encrypt(mk, SPC_V3_ENCRYPTION_KEY_SEED)
    enc_iv = aes128_ecb_encrypt(mk, SPC_V3_ENCRYPTION_IV_SEED)
    int_key = aes128_ecb_encrypt(mk, SPC_V3_INTEGRITY_KEY_SEED)
    return enc_key, enc_iv, int_key


def compute_spc_v3_cmac(integrity_key: bytes, data: bytes) -> bytes:
    """Compute the 16-byte AES-128-CMAC transport integrity tag for an SPC v3 message."""
    key = bytes(integrity_key)
    if len(key) != 16:
        raise ValueError(f"integrity_key must be 16 bytes, got {len(key)}")
    mac = CMAC(algorithms.AES(key))
    mac.update(bytes(data))
    return bytes(mac.finalize())


def build_spc_v3_container(
    plaintext_tllv: bytes,
    cert_der: bytes,
    *,
    master_key: bytes | None = None,
    protocol_version_uuid: bytes = SPC_V3_PROTOCOL_VERSION_UUID,
) -> tuple[bytes, bytes, bytes]:
    """Wrap a 16-byte-aligned TLLV stream into an SPC v3 container and return ``(spc_bytes, master_key, data_iv)``."""
    plain = bytes(plaintext_tllv)
    if not plain or len(plain) % 16 != 0:
        raise ValueError(f"SPC v3 plaintext TLLV payload must be non-empty and 16-byte aligned, got {len(plain)}")
    uuid_bytes = bytes(protocol_version_uuid)
    if len(uuid_bytes) != 16:
        raise ValueError(f"protocol_version_uuid must be 16 bytes, got {len(uuid_bytes)}")
    mk = bytes(master_key) if master_key is not None else os.urandom(16)
    if len(mk) != 16:
        raise ValueError(f"master_key must be 16 bytes, got {len(mk)}")
    leaf_der, pub_key = _select_rsa2048_leaf_cert(cert_der)
    wrapped_key = rsa_oaep_sha256_encrypt(pub_key, mk)
    if len(wrapped_key) != SPC_V3_WRAPPED_KEY_LEN:
        raise ValueError(f"wrapped master key must be 256 bytes, got {len(wrapped_key)}")
    cert_hash_256 = hashlib.sha256(leaf_der).digest()
    enc_key, enc_iv, int_key = derive_spc_v3_keys(mk)
    enc_payload = aes128_cbc_encrypt_nopad(enc_key, enc_iv, plain)
    len_field = b"\x00" * 12 + struct.pack(">I", len(enc_payload))
    cmac_input = wrapped_key + cert_hash_256 + len_field + enc_payload
    integrity_tag = compute_spc_v3_cmac(int_key, cmac_input)
    raw = struct.pack(">II", SPC_V3_VERSION, SPC_V3_RESERVED) + uuid_bytes + cmac_input + integrity_tag
    return raw, mk, enc_iv


def parse_spc_v3_container(
    spc_bytes: bytes,
    *,
    expected_cert_der: bytes | None = None,
    master_key: bytes | None = None,
    private_key: Any | None = None,
) -> dict[str, Any]:
    """Parse and validate an SPC v3 binary container, optionally verifying CMAC and decrypting its TLLV payload."""
    raw = bytes(spc_bytes)
    checks: dict[str, bool] = {}
    if len(raw) < SPC_V3_MIN_LEN:
        checks["min_length"] = False
        return {"valid": False, "version": None, "checks": checks, "plaintext_tllv": None}
    checks["min_length"] = True

    version, reserved = struct.unpack(">II", raw[0:8])
    proto_uuid = raw[8:24]
    wrapped_key = raw[24:280]
    cert_hash_256 = raw[280:312]
    reserved_pad = raw[312:324]
    payload_length = struct.unpack(">I", raw[324:328])[0]
    expected_total = SPC_V3_HEADER_LEN + payload_length + SPC_V3_INTEGRITY_TAG_LEN
    checks["version_is_3"] = version == SPC_V3_VERSION
    checks["reserved_zero"] = reserved == SPC_V3_RESERVED
    checks["protocol_version_uuid"] = proto_uuid == SPC_V3_PROTOCOL_VERSION_UUID
    checks["reserved_pad_zero"] = reserved_pad == b"\x00" * 12
    checks["payload_aligned_16"] = payload_length > 0 and (payload_length % 16 == 0)
    checks["length_matches"] = len(raw) == expected_total

    if expected_cert_der is not None:
        leaf_der, _ = _select_rsa2048_leaf_cert(expected_cert_der)
        checks["cert_hash_matches"] = hmac.compare_digest(
            cert_hash_256, hashlib.sha256(leaf_der).digest()
        )

    enc_payload = raw[SPC_V3_HEADER_LEN : SPC_V3_HEADER_LEN + payload_length] if checks["length_matches"] else b""
    integrity_tag = raw[SPC_V3_HEADER_LEN + payload_length :] if checks["length_matches"] else b""

    mk_resolved: bytes | None = None
    if master_key is not None:
        mk_bytes = bytes(master_key)
        if len(mk_bytes) != 16:
            raise ValueError(f"master_key must be 16 bytes, got {len(mk_bytes)}")
        mk_resolved = mk_bytes
    elif private_key is not None and checks["length_matches"]:
        try:
            decrypted = rsa_oaep_sha256_decrypt(private_key, wrapped_key)
            if len(decrypted) >= 16:
                mk_resolved = decrypted[:16]
                checks["rsa_decrypt_ok"] = True
            else:
                checks["rsa_decrypt_ok"] = False
        except Exception:
            checks["rsa_decrypt_ok"] = False

    enc_key: bytes | None = None
    enc_iv: bytes | None = None
    int_key: bytes | None = None
    plaintext_tllv: bytes | None = None
    if mk_resolved is not None and checks["length_matches"] and checks["payload_aligned_16"]:
        enc_key, enc_iv, int_key = derive_spc_v3_keys(mk_resolved)
        calc_cmac = compute_spc_v3_cmac(int_key, raw[24 : SPC_V3_HEADER_LEN + payload_length])
        checks["cmac_valid"] = hmac.compare_digest(calc_cmac, integrity_tag)
        if checks["cmac_valid"]:
            plaintext_tllv = aes128_cbc_decrypt_nopad(enc_key, enc_iv, enc_payload)

    valid = all(checks.values())
    return {
        "valid": valid,
        "version": version,
        "reserved": reserved,
        "protocol_version_uuid": proto_uuid,
        "wrapped_key": wrapped_key,
        "cert_hash_256": cert_hash_256,
        "payload_length": payload_length,
        "integrity_tag": integrity_tag,
        "master_key": mk_resolved,
        "encryption_key": enc_key,
        "data_iv": enc_iv,
        "integrity_key": int_key,
        "plaintext_tllv": plaintext_tllv,
        "checks": checks,
    }
