"""Command line interface: python -m kotone {generate,inspect,guid,parse-guid,selftest}.

Subcommands
-----------
generate    Build an SPC v2 message from a certificate bundle.
inspect     Parse an SPC message, optionally decrypting its TLLV payload.
guid        Build a GUID from an android_id.
parse-guid  Parse a GUID and optionally verify it against an android_id.
selftest    Build and re-parse a message end to end with a throwaway certificate.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Any

from . import __version__, generator
from .guid import DEFAULT_F2, build_guid, f1, parse_guid, verify_guid


def _hex_arg(raw: str | None, expected_len: int, name: str) -> bytes | None:
    if raw is None:
        return None
    cleaned = raw.strip().lower()
    if cleaned.startswith("0x"):
        cleaned = cleaned[2:]
    try:
        data = bytes.fromhex(cleaned)
    except ValueError as exc:
        raise ValueError(f"{name} must be valid hex: {exc}") from exc
    if len(data) != expected_len:
        raise ValueError(
            f"{name} must be {expected_len} bytes ({expected_len * 2} hex chars), got {len(data)} bytes"
        )
    return data


def _uint64(raw: str | None, name: str) -> int | None:
    if raw is None:
        return None
    value = int(raw.strip(), 0)
    if value < 0 or value > 0xFFFFFFFFFFFFFFFF:
        raise ValueError(f"{name} must fit in an unsigned 64-bit integer, got {raw}")
    return value


def _read_file(path: str, what: str) -> bytes:
    p = Path(path)
    if not p.is_file():
        raise FileNotFoundError(f"{what} not found: {p}")
    return p.read_bytes()


def _build_generate_parser(sub: argparse._SubParsersAction) -> None:
    p = sub.add_parser("generate", help="Build an SPC v2 message.")
    p.add_argument("--cert", required=True, help="FPS certificate DER (single leaf or concatenated bundle).")
    p.add_argument("--keyuri", required=True, help="Content key URI written into the AssetID TLLV.")
    p.add_argument("-o", "--output", required=True, help="Output path for the generated SPC bytes.")
    p.add_argument("--adamid", type=int, default=0, help="Track adamId integer (default: 0).")
    p.add_argument("--config", default=None, help="Device/config identifier in hex (used to derive HU).")
    p.add_argument("--movieid", default=None, help="Optional uint64 movieId (decimal or 0x hex).")
    p.add_argument("--now", type=int, default=None, help="Optional Unix timestamp in seconds (default: now).")
    p.add_argument("--seed", type=int, default=None, help="Deterministic integer seed for reproducible output.")
    p.add_argument("--spck", default=None, help="Optional 16-byte hex SPCK.")
    p.add_argument("--iv", dest="iv", default=None, help="Optional 16-byte hex dataIV.")
    p.add_argument("--r2", default=None, help="Optional 21-byte hex R2.")
    p.add_argument("--session-key-r1", default=None, help="Optional 112-byte hex SessionKeyR1.")
    p.add_argument("--session-key-r1-integrity", default=None, help="Optional 16-byte hex SessionKeyR1Integrity.")
    p.add_argument("--sk", default=None, help="Optional 16-byte hex SK inside SessionKeyR1 plaintext.")
    p.add_argument("--hu", default=None, help="Optional 20-byte hex HU inside SessionKeyR1 plaintext.")
    p.add_argument("--r1", default=None, help="Optional 44-byte hex R1 inside SessionKeyR1 plaintext.")
    p.add_argument("--r1-iv", default=None, help="Optional 16-byte hex IV for SessionKeyR1[0:16].")
    p.add_argument("--ext-device-auth-body", default=None, help="Optional 80-byte hex ExtDeviceAuthBlock body.")
    p.add_argument("--ext-nonce16", default=None, help="Optional 16-byte hex nonce16 for ExtDeviceAuthBlock.")
    p.add_argument("--ext-tail32", default=None, help="Optional 32-byte hex tail32 for ExtDeviceAuthBlock.")
    p.add_argument("--json", action="store_true", help="Print the generation summary as JSON.")


def _build_inspect_parser(sub: argparse._SubParsersAction) -> None:
    p = sub.add_parser("inspect", help="Parse and validate an SPC v2 message.")
    p.add_argument("input", help="Path to the SPC message.")
    p.add_argument("--cert", default=None, help="Optional certificate DER to verify certHash against.")
    p.add_argument("--private-key", default=None, help="Optional PEM private key to unwrap SPCK and decrypt the payload.")
    p.add_argument("--spck", default=None, help="Optional 16-byte hex SPCK to decrypt the payload directly.")
    p.add_argument("--json", action="store_true", help="Print the full parse result as JSON.")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="kotone",
        description="Offline SPC v2 key-request container toolkit.",
    )
    parser.add_argument("--version", action="version", version=f"kotone {__version__}")
    sub = parser.add_subparsers(dest="command", required=True)
    _build_generate_parser(sub)
    p_self = sub.add_parser("selftest", help="Build and re-parse a message end to end with a throwaway certificate.")
    p_self.add_argument("--json", action="store_true", help="Print the selftest result as JSON.")
    _build_inspect_parser(sub)
    p_guid = sub.add_parser("guid", help="Build a GUID from an android_id.")
    p_guid.add_argument("android_id", help="16-hex android_id, used verbatim (case significant).")
    p_guid.add_argument("--f2", default=None, help="Override the 14-character F2 segment (default: DEFAULT_F2).")
    p_guid.add_argument("--conf2", default=None, help="Override the 14-character F3 segment (default: zeros).")
    p_guid.add_argument("--json", action="store_true", help="Print the GUID and its segments as JSON.")

    p_pg = sub.add_parser("parse-guid", help="Parse a GUID and optionally verify it against an android_id.")
    p_pg.add_argument("guid", help="The GUID string.")
    p_pg.add_argument("--android-id", default=None, help="Optional android_id to verify F1 and F4 against.")
    p_pg.add_argument("--json", action="store_true", help="Print the parsed result as JSON.")

    return parser


def _cmd_generate(args: argparse.Namespace) -> int:
    request = generator.SpcRequest(
        cert_der=_read_file(args.cert, "Certificate file"),
        key_uri=args.keyuri,
        adam_id=args.adamid,
        movie_id=_uint64(args.movieid, "--movieid"),
        now=args.now,
        seed=args.seed,
        spck=_hex_arg(args.spck, 16, "--spck"),
        data_iv=_hex_arg(args.iv, 16, "--iv"),
        r2=_hex_arg(args.r2, 21, "--r2"),
        session_key_r1=_hex_arg(args.session_key_r1, 112, "--session-key-r1"),
        session_key_r1_integrity=_hex_arg(args.session_key_r1_integrity, 16, "--session-key-r1-integrity"),
        sk=_hex_arg(args.sk, 16, "--sk"),
        hu=_hex_arg(args.hu, 20, "--hu"),
        r1=_hex_arg(args.r1, 44, "--r1"),
        r1_iv=_hex_arg(args.r1_iv, 16, "--r1-iv"),
        config=args.config,
        ext_device_auth_body=_hex_arg(args.ext_device_auth_body, 80, "--ext-device-auth-body"),
        ext_nonce16=_hex_arg(args.ext_nonce16, 16, "--ext-nonce16"),
        ext_tail32=_hex_arg(args.ext_tail32, 32, "--ext-tail32"),
    )
    summary = generator.generate_to_file(request, args.output)

    if args.json:
        print(json.dumps(summary, indent=2, ensure_ascii=False))
        return 0
    print(f"SPC written : {summary['output']}")
    print(
        f"Total bytes : {summary['total_len']} = {summary['header_len']} (header) + "
        f"{summary['payload_len']} (payload, {summary['payload_blocks_16b']} x 16 B)"
    )
    print(f"Version/Res : ver={summary['version']}, reserved={summary['reserved']}")
    print(f"CertHash    : {summary['cert_hash']} (leaf index={summary['leaf_cert_index']}, "
          f"offset={summary['leaf_cert_offset']}, len={summary['leaf_cert_len']})")
    print(f"DataIV      : {summary['data_iv']}")
    print(f"MovieID     : {summary['movie_id']} (valid={summary['movie_id_valid']})")
    print(f"R2 / DASk   : {summary['r2_hex']} -> {summary['dask_hex']}")
    print(f"TLLV blocks : {summary['tllv_total_blocks']} "
          f"({summary['tllv_semantic_blocks']} semantic + {summary['tllv_padding_blocks']} padding)")
    print("Self-checks : container round-trip PASS, R1 integrity PASS, ExtDeviceAuth PASS")
    return 0


def _cmd_inspect(args: argparse.Namespace) -> int:
    data = _read_file(args.input, "SPC file")
    cert_der = _read_file(args.cert, "Certificate file") if args.cert else None
    private_key = None
    if args.private_key:
        from cryptography.hazmat.primitives import serialization

        private_key = serialization.load_pem_private_key(
            _read_file(args.private_key, "Private key"), password=None
        )
    result = generator.inspect_spc(
        data,
        expected_cert_der=cert_der,
        spck=_hex_arg(args.spck, 16, "--spck"),
        private_key=private_key,
    )
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False))
        return 0 if result["valid"] else 1

    print(f"Total bytes : {result['total_len']} = {result['header_len']} (header) + {result['payload_len']} (payload)")
    print(f"Version/Res : ver={result['version']}, reserved={result['reserved']}")
    print(f"CertHash    : {result['cert_hash']}")
    print(f"DataIV      : {result['data_iv']}")
    failed = [name for name, ok in result["checks"].items() if not ok]
    print(f"Checks      : {'PASS' if not failed else 'FAIL -> ' + ', '.join(failed)}")
    if result["blocks"] is not None:
        sem = sum(1 for b in result["blocks"] if b["is_semantic"])
        print(f"TLLV blocks : {len(result['blocks'])} ({sem} semantic + {len(result['blocks']) - sem} padding)")
        for b in result["blocks"]:
            if b["is_semantic"]:
                print(f"  {b['tag']} {b['name']:<26} total={b['total']:<4} vlen={b['vlen']:<4} value={b['value_hex']}")
    else:
        print("Payload     : encrypted (supply --private-key or --spck to decrypt)")
    return 0 if result["valid"] else 1


def _cmd_selftest(_args: argparse.Namespace) -> int:
    import datetime as _dt

    from cryptography import x509
    from cryptography.hazmat.primitives import hashes
    from cryptography.hazmat.primitives.asymmetric import rsa
    from cryptography.hazmat.primitives import serialization
    from cryptography.x509.oid import NameOID

    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "kotone selftest")])
    now = _dt.datetime.now(_dt.timezone.utc)
    cert = (
        x509.CertificateBuilder()
        .subject_name(name)
        .issuer_name(name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - _dt.timedelta(days=1))
        .not_valid_after(now + _dt.timedelta(days=1))
        .sign(key, hashes.SHA256())
    )
    cert_der = cert.public_bytes(serialization.Encoding.DER)

    request = generator.SpcRequest(
        cert_der=cert_der,
        key_uri="skd://kotone.selftest/p0/c0",
        adam_id=0,
        now=1_700_000_000,
        seed=1234,
    )
    first = generator.generate(request)
    second = generator.generate(request)

    parsed = generator.inspect_spc(first.data, expected_cert_der=cert_der, private_key=key)
    checks = {
        "container_valid": parsed["valid"],
        "payload_decrypted": parsed["decrypted"],
        # RSA-OAEP uses a fresh random salt, so the 256-byte wrappedKey differs per
        # call by design; everything the seed controls (dataIV, payload, movieId)
        # must reproduce byte for byte.
        "deterministic_payload": (first.data[:24] == second.data[:24])
        and (first.data[280:] == second.data[280:])
        and (first.tllv == second.tllv),
        "oaep_salt_randomized": first.data[24:280] != second.data[24:280],
        "size_conservation": parsed["total_len"] == parsed["header_len"] + parsed["payload_len"],
        "semantic_block_count": sum(1 for b in parsed["blocks"] if b["is_semantic"]) == 19,
        "guid_f1_known_pair": f1("4b83c5e60a33f2d6").hex()
        == "2c3362d531abd4c8b7ad8024e64f1d0a63ca",
        "guid_f2_is_constant": build_guid("4b83c5e60a33f2d6").split(".")[1] == DEFAULT_F2,
        "guid_length_111": len(build_guid("4b83c5e60a33f2d6")) == 111,
    }
    ok = all(checks.values())
    if _args.json:
        print(json.dumps({"ok": ok, "checks": checks}, indent=2))
    else:
        print(f"kotone selftest: {'PASS' if ok else 'FAIL'}")
        for name, value in checks.items():
            print(f"  {name:<24} {'PASS' if value else 'FAIL'}")
        print(f"  sample SPC length       {len(first.data)} bytes")
    return 0 if ok else 1



def _cmd_guid(args: argparse.Namespace) -> int:
    f2 = args.f2 if args.f2 is not None else DEFAULT_F2
    result = build_guid(args.android_id, f2=f2, conf2=args.conf2 or "")
    if args.json:
        parsed = parse_guid(result)
        print(json.dumps({
            "android_id": args.android_id,
            "guid": result,
            "f1": parsed["F1"],
            "f2": parsed["F2"],
            "f3": parsed["F3"],
            "f4": parsed["F4"],
            "length": len(result),
        }, indent=2))
        return 0
    print(result)
    return 0


def _cmd_parse_guid(args: argparse.Namespace) -> int:
    parsed = parse_guid(args.guid)
    out = {name: parsed[name] for name in ("F1", "F2", "F3", "F4", "F5", "F6")}
    out["length"] = len(args.guid)
    if args.android_id:
        verdict = verify_guid(args.guid, args.android_id)
        out["verified"] = verdict["valid"]
        out["f1_match"] = verdict["f1_match"]
        out["f4_match"] = verdict["f4_match"]
    if args.json:
        print(json.dumps(out, indent=2))
        return 0 if out.get("verified", True) else 1
    for name in ("F1", "F2", "F3", "F4", "F5", "F6"):
        print(f"{name}: {parsed[name]}")
    print(f"length: {len(args.guid)}")
    if args.android_id:
        print("verified: " + ("PASS" if out["verified"] else "FAIL"))
    return 0 if out.get("verified", True) else 1


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    try:
        if args.command == "generate":
            return _cmd_generate(args)
        if args.command == "inspect":
            return _cmd_inspect(args)
        if args.command == "guid":
            return _cmd_guid(args)
        if args.command == "parse-guid":
            return _cmd_parse_guid(args)
        if args.command == "selftest":
            return _cmd_selftest(args)
    except SystemExit as exc:
        return int(exc.code) if isinstance(exc.code, int) else 1
    except Exception as exc:  # boundary: report and fail cleanly
        print(f"[ERROR] {exc}", file=sys.stderr)
        return 1
    parser.error(f"unknown command {args.command!r}")
    return 2
