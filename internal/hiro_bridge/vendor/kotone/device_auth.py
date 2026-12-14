"""ExtDeviceAuthBlock (88 B) and compact macOS DeviceIdentity (36 B) codecs."""

from __future__ import annotations

import hashlib
import os
import struct
import uuid
from typing import Any

from . import container, fields

EXT_DEVICE_AUTH_VERSION = 2
EXT_DEVICE_AUTH_BODY_LEN = 80
EXT_DEVICE_AUTH_TOTAL_LEN = 88
EXT_DEVICE_AUTH_NONCE_LEN = 16
EXT_DEVICE_AUTH_CERT_SHA1_LEN = 20
EXT_DEVICE_AUTH_SESSION_MATERIAL_LEN = 32
EXT_DEVICE_AUTH_FLAGS = 0x14080100
EXT_DEVICE_AUTH_TYPE = 4
EXT_DEVICE_AUTH_TYPE_MACOS = 2
EXT_DEVICE_AUTH_AES_KEY = fields.K_EXT
EXT_DEVICE_AUTH_AES_IV = fields.IV_EXT

MACOS_DEVICE_IDENTITY_LEN = 36


def _require_len(value: bytes, size: int, name: str) -> bytes:
    raw = bytes(value)
    if len(raw) != size:
        raise ValueError(f"{name} must be {size} bytes, got {len(raw)}")
    return raw


def _resolve_ext_device_auth_cert_sha1(
    *,
    cert_sha1: bytes | None = None,
    cert_der: bytes | None = None,
) -> bytes:
    if cert_sha1 is not None:
        return _require_len(cert_sha1, EXT_DEVICE_AUTH_CERT_SHA1_LEN, "cert_sha1")
    if cert_der is None:
        raise ValueError("either cert_sha1 or cert_der is required for ExtDeviceAuthBlock")
    raw_cert = bytes(cert_der)
    if not raw_cert:
        raise ValueError("cert_der must not be empty")
    try:
        leaf = container.select_leaf_cert(raw_cert)
        return bytes(leaf["sha1"])
    except ValueError:
        certs = container.split_der_certs(raw_cert)
        return hashlib.sha1(certs[0][1]).digest()


def encode_ext_device_auth_value(body: bytes, *, version: int = EXT_DEVICE_AUTH_VERSION) -> bytes:
    """Encode an ExtDeviceAuthBlock (0x82c2a59e989cd817) 8-byte header + body payload."""
    raw_body = bytes(body)
    if not raw_body:
        raise ValueError("ext_device_auth body must not be empty")
    return struct.pack(">II", int(version), len(raw_body)) + raw_body


def encode_ext_device_auth_plaintext(
    *,
    cert_sha1: bytes | None = None,
    cert_der: bytes | None = None,
    nonce: bytes | None = None,
    session_material: bytes | None = None,
    flags: int = EXT_DEVICE_AUTH_FLAGS,
    auth_type: int = EXT_DEVICE_AUTH_TYPE,
) -> bytes:
    """Assemble the 80-byte plaintext body for an ExtDeviceAuthBlock (0x82c2a59e989cd817)."""
    nonce_bytes = (
        _require_len(nonce, EXT_DEVICE_AUTH_NONCE_LEN, "nonce")
        if nonce is not None
        else os.urandom(EXT_DEVICE_AUTH_NONCE_LEN)
    )
    cert_digest = _resolve_ext_device_auth_cert_sha1(cert_sha1=cert_sha1, cert_der=cert_der)
    material_bytes = (
        _require_len(session_material, EXT_DEVICE_AUTH_SESSION_MATERIAL_LEN, "session_material")
        if session_material is not None
        else os.urandom(EXT_DEVICE_AUTH_SESSION_MATERIAL_LEN)
    )
    return (
        nonce_bytes
        + struct.pack(">II", int(flags) & 0xFFFFFFFF, int(auth_type) & 0xFFFFFFFF)
        + cert_digest
        + struct.pack(">I", len(material_bytes))
        + material_bytes
    )


def encode_ext_device_auth_block(
    *,
    cert_sha1: bytes | None = None,
    cert_der: bytes | None = None,
    nonce: bytes | None = None,
    session_material: bytes | None = None,
    plaintext_body: bytes | None = None,
    flags: int = EXT_DEVICE_AUTH_FLAGS,
    auth_type: int = EXT_DEVICE_AUTH_TYPE,
    version: int = EXT_DEVICE_AUTH_VERSION,
) -> bytes:
    """Encode an 88-byte ExtDeviceAuthBlock (8-byte header + AES-128-CBC encrypted 80-byte body)."""
    if plaintext_body is not None:
        body_plain = _require_len(plaintext_body, EXT_DEVICE_AUTH_BODY_LEN, "plaintext_body")
    else:
        body_plain = encode_ext_device_auth_plaintext(
            cert_sha1=cert_sha1,
            cert_der=cert_der,
            nonce=nonce,
            session_material=session_material,
            flags=flags,
            auth_type=auth_type,
        )
    encrypted_body = container.aes128_cbc_encrypt_nopad(
        EXT_DEVICE_AUTH_AES_KEY,
        EXT_DEVICE_AUTH_AES_IV,
        body_plain,
    )
    return encode_ext_device_auth_value(encrypted_body, version=version)


def decode_ext_device_auth_block(raw: bytes) -> dict[str, Any]:
    """Decode and decrypt an 88-byte ExtDeviceAuthBlock into its structured fields."""
    data = bytes(raw)
    if len(data) != EXT_DEVICE_AUTH_TOTAL_LEN:
        raise ValueError(f"ExtDeviceAuthBlock must be 88 bytes, got {len(data)}")
    version, body_len = struct.unpack(">II", data[:8])
    if body_len != EXT_DEVICE_AUTH_BODY_LEN:
        raise ValueError(f"ExtDeviceAuthBlock body length must be 80 bytes, got {body_len}")
    body_plain = container.aes128_cbc_decrypt_nopad(
        EXT_DEVICE_AUTH_AES_KEY,
        EXT_DEVICE_AUTH_AES_IV,
        data[8:],
    )
    flags, auth_type = struct.unpack(">II", body_plain[16:24])
    material_len = struct.unpack(">I", body_plain[44:48])[0]
    return {
        "version": version,
        "body_len": body_len,
        "nonce": body_plain[0:16],
        "flags": flags,
        "auth_type": auth_type,
        "cert_sha1": body_plain[24:44],
        "session_material_len": material_len,
        "session_material": body_plain[48:80],
        "plaintext_body": body_plain,
    }


def encode_macos_device_identity_value(
    platform_uuid: bytes,
    *,
    version: int = 1,
    flags: int = 0,
    os_version: int = 0,
) -> bytes:
    """Encode the 36-byte compact macOS DeviceIdentity (0x94c17cd676c69b59) TLLV value."""
    uuid_bytes = _require_len(platform_uuid, 16, "platform_uuid")
    return (
        struct.pack(">II", int(version) & 0xFFFFFFFF, int(flags) & 0xFFFFFFFF)
        + uuid_bytes
        + struct.pack(">III", 0, 0, int(os_version) & 0xFFFFFFFF)
    )


def encode_macos_device_identity_from_uuid(
    io_platform_uuid: str,
    *,
    version: int = 1,
    flags: int = 0,
    os_version: int = 0,
) -> bytes:
    """Parse a canonical IOPlatformUUID string and encode the 36-byte macOS DeviceIdentity value."""
    try:
        parsed_uuid = uuid.UUID(str(io_platform_uuid).strip())
    except (ValueError, AttributeError, TypeError) as error:
        raise ValueError("io_platform_uuid must be a valid UUID string") from error
    return encode_macos_device_identity_value(
        parsed_uuid.bytes,
        version=version,
        flags=flags,
        os_version=os_version,
    )


def decode_macos_device_identity_value(raw: bytes) -> dict[str, Any]:
    """Decode a 36-byte compact macOS DeviceIdentity (0x94c17cd676c69b59) TLLV value."""
    data = _require_len(raw, MACOS_DEVICE_IDENTITY_LEN, "device_identity")
    version, flags = struct.unpack(">II", data[:8])
    uuid_bytes = data[8:24]
    reserved0, reserved1, os_version = struct.unpack(">III", data[24:36])
    return {
        "version": version,
        "flags": flags,
        "platform_uuid": uuid_bytes,
        "platform_uuid_str": str(uuid.UUID(bytes=uuid_bytes)).upper(),
        "reserved": (reserved0, reserved1),
        "os_version": os_version,
    }
