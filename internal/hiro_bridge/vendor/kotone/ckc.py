"""Offline Content Key Context (CKC) container, TLV, and extended video-key parsing helpers."""

from __future__ import annotations

from dataclasses import dataclass
import hashlib
import struct
from typing import Any

from . import container

TAG_R1 = 0xEA74C4645D5EFEE9
TAG_ENCRYPTED_CK = 0x58B38165AF0E3D5A
TAG_EXTENDED_CK = 0x657F8B8DA628EF83
TAG_SESSION_KEY_VERSION_USED = 0x42CA089E8E9FA924
TAG_DURATION_CK = 0x47ACF6A418CD091A
TAG_HDCP = 0x2E52F1530D8DDB4A
TAG_SECURITY_LEVEL_REQUIRED = 0x644CB1DAC0313250
TAG_OFFLINE_KEY = 0x6375D9727060218C

SESSION_KEY_GENERIC = 0x182B0BB9F37383D1
SESSION_KEY_VIDEO = 0x02A69D25F4B94C7C

HDCP_NOT_REQUIRED = 0xEF72894CA7895B78
HDCP_TYPE_0 = 0x40791AC78BD5C571
HDCP_TYPE_1 = 0x285A0863BBA8E1D3

SECURITY_LEVEL_AUDIO = 0x17D99D574EED567D
SECURITY_LEVEL_BASELINE = 0x32F0004966A5C4F8
SECURITY_LEVEL_MAIN = 0x4E7FD92421D588B4

EXTENDED_CK_PRIMARY_LEN = 0x20
EXTENDED_CK_HEADER_LEN = 32

HEADER_LEN = 28
SLAB_HEADER_LEN = 16

KNOWN_SLABS: dict[str, int] = {
    "R1": TAG_R1,
    "EncryptedCK": TAG_ENCRYPTED_CK,
    "ExtendedCK": TAG_EXTENDED_CK,
    "SessionKeyVersionUsed": TAG_SESSION_KEY_VERSION_USED,
    "DurationCK": TAG_DURATION_CK,
    "HDCPEnforcement": TAG_HDCP,
    "SecurityLevelRequired": TAG_SECURITY_LEVEL_REQUIRED,
    "OfflineKey": TAG_OFFLINE_KEY,
}

_SESSION_KEY_NAMES: dict[int, str] = {
    SESSION_KEY_GENERIC: "generic",
    SESSION_KEY_VIDEO: "video",
}

_HDCP_NAMES: dict[int, str] = {
    HDCP_NOT_REQUIRED: "none",
    HDCP_TYPE_0: "type-0",
    HDCP_TYPE_1: "type-1",
}

_SECURITY_LEVEL_NAMES: dict[int, str] = {
    SECURITY_LEVEL_AUDIO: "audio",
    SECURITY_LEVEL_BASELINE: "baseline",
    SECURITY_LEVEL_MAIN: "main",
}


class CkcError(ValueError):
    """Raised when a CKC container or TLV payload is malformed or fails verification."""

    def __init__(self, message: str, **detail: Any) -> None:
        self.message = message
        self.detail: dict[str, Any] = dict(detail)
        if detail:
            suffix = ", ".join(f"{k}={v!r}" for k, v in detail.items())
            super().__init__(f"{message} ({suffix})")
        else:
            super().__init__(message)


def _read_be32(data: bytes, offset: int) -> int:
    return int(struct.unpack_from(">I", data, offset)[0])


@dataclass(frozen=True)
class CkcMessage:
    """Parsed CKC container header, outer IV, and encrypted payload bytes."""

    version: int
    reserved: int
    iv: bytes
    payload: bytes

    @property
    def payload_len(self) -> int:
        """Return the byte length of the encrypted CKC payload."""
        return len(self.payload)


@dataclass(frozen=True)
class Slab:
    """Single tag-length-value (TLV) block extracted from a decrypted CKC payload."""

    tag: int
    value: bytes
    total: int

    @property
    def name(self) -> str:
        """Return the known slab name for ``tag``, or its hexadecimal representation."""
        for name, code in KNOWN_SLABS.items():
            if code == self.tag:
                return name
        return hex(self.tag)


@dataclass(frozen=True)
class SessionKeyVersionInfo:
    """Parsed ``SessionKeyVersionUsed`` (``0x42ca089e8e9fa924``) CKC TLV block."""

    version: int
    reserved: int
    value: int

    @property
    def kind(self) -> str:
        """Return the symbolic session key kind (``generic``, ``video``, or hex)."""
        return _SESSION_KEY_NAMES.get(self.value, hex(self.value))


@dataclass(frozen=True)
class ExtendedCkPayload:
    """Parsed extended video content-key TLV (``0x657f8b8da628ef83``) layout."""

    primary_len: int
    extended_len: int
    content_iv: bytes
    wrapped_key: bytes
    header_version: int
    header_magic: int
    header_extra: bytes
    extended_blob: bytes


@dataclass(frozen=True)
class CkcMetadata:
    """High-level CKC policy and key-format metadata parsed from decrypted slabs."""

    key_format_tag: int | None
    session_key_version: SessionKeyVersionInfo | None
    hdcp_level: str | None
    security_level_required: str | None
    extended_ck: ExtendedCkPayload | None


@dataclass(frozen=True)
class CkcKey:
    """Unwrapped content key, IV, echoed R1 challenge, and parsed TLV slabs."""

    key: bytes
    iv: bytes
    r1: bytes
    slabs: tuple[Slab, ...]


def parse_session_key_version(value: bytes) -> SessionKeyVersionInfo:
    """Parse a 16-byte ``SessionKeyVersionUsed`` (``0x42ca089e8e9fa924``) value."""
    raw = bytes(value)
    if len(raw) != 16:
        raise CkcError("SessionKeyVersionUsed must be 16 bytes", length=len(raw))
    version, reserved, sk_val = struct.unpack(">IIQ", raw)
    return SessionKeyVersionInfo(version=version, reserved=reserved, value=sk_val)


def parse_extended_ck(value: bytes) -> ExtendedCkPayload:
    """Parse an extended video key TLV (``0x657f8b8da628ef83``, typically 520 bytes)."""
    raw = bytes(value)
    if len(raw) < 8 + EXTENDED_CK_PRIMARY_LEN + EXTENDED_CK_HEADER_LEN:
        raise CkcError("ExtendedCK block is truncated", length=len(raw))
    primary_len, extended_len = struct.unpack(">II", raw[0:8])
    if primary_len != EXTENDED_CK_PRIMARY_LEN:
        raise CkcError(
            "ExtendedCK primary block length must be 32 bytes",
            primary_len=primary_len,
        )
    expected_len = 8 + primary_len + EXTENDED_CK_HEADER_LEN + extended_len
    if len(raw) != expected_len:
        raise CkcError(
            "ExtendedCK length does not match declared header sizes",
            declared=expected_len,
            actual=len(raw),
            primary_len=primary_len,
            extended_len=extended_len,
        )
    content_iv = raw[8:24]
    wrapped_key = raw[24:40]
    header_version, header_magic = struct.unpack(">II", raw[40:48])
    header_extra = raw[48:72]
    extended_blob = raw[72 : 72 + extended_len]
    return ExtendedCkPayload(
        primary_len=primary_len,
        extended_len=extended_len,
        content_iv=content_iv,
        wrapped_key=wrapped_key,
        header_version=header_version,
        header_magic=header_magic,
        header_extra=header_extra,
        extended_blob=extended_blob,
    )


def inspect_ckc_slabs(slabs: tuple[Slab, ...]) -> CkcMetadata:
    """Extract structured key-format, session-key, HDCP, and security-level metadata from CKC slabs."""
    by_tag = {slab.tag: slab for slab in slabs}
    key_format_tag: int | None = None
    extended_ck: ExtendedCkPayload | None = None
    if TAG_ENCRYPTED_CK in by_tag:
        key_format_tag = TAG_ENCRYPTED_CK
    elif TAG_EXTENDED_CK in by_tag:
        key_format_tag = TAG_EXTENDED_CK
        extended_ck = parse_extended_ck(by_tag[TAG_EXTENDED_CK].value)

    sk_ver: SessionKeyVersionInfo | None = None
    if TAG_SESSION_KEY_VERSION_USED in by_tag:
        sk_ver = parse_session_key_version(by_tag[TAG_SESSION_KEY_VERSION_USED].value)

    hdcp_level: str | None = None
    if TAG_HDCP in by_tag and len(by_tag[TAG_HDCP].value) == 16:
        hdcp_val = int.from_bytes(by_tag[TAG_HDCP].value[0:8], "big")
        hdcp_level = _HDCP_NAMES.get(hdcp_val, hex(hdcp_val))

    sec_req: str | None = None
    if TAG_SECURITY_LEVEL_REQUIRED in by_tag and len(by_tag[TAG_SECURITY_LEVEL_REQUIRED].value) == 16:
        sec_val = int.from_bytes(by_tag[TAG_SECURITY_LEVEL_REQUIRED].value[8:16], "big")
        sec_req = _SECURITY_LEVEL_NAMES.get(sec_val, hex(sec_val))

    return CkcMetadata(
        key_format_tag=key_format_tag,
        session_key_version=sk_ver,
        hdcp_level=hdcp_level,
        security_level_required=sec_req,
        extended_ck=extended_ck,
    )


def parse_ckc(data: bytes) -> CkcMessage:
    """Parse a binary CKC message into a ``CkcMessage``, raising ``CkcError`` if malformed."""
    raw = bytes(data)
    if len(raw) < HEADER_LEN:
        raise CkcError("CKC is shorter than its header", length=len(raw))
    version = _read_be32(raw, 0)
    reserved = _read_be32(raw, 4)
    iv = raw[8:24]
    payload_len = _read_be32(raw, 24)
    if payload_len % 16:
        raise CkcError("CKC payload is not 16-byte aligned", payload_len=payload_len)
    expected = HEADER_LEN + payload_len
    if len(raw) != expected:
        raise CkcError("CKC length does not match its declared payload", declared=expected, actual=len(raw))
    return CkcMessage(version=version, reserved=reserved, iv=iv, payload=raw[HEADER_LEN:])


def parse_slabs(buffer: bytes) -> tuple[Slab, ...]:
    """Parse a decrypted CKC payload buffer into a tuple of ``Slab`` entries."""
    raw = bytes(buffer)
    slabs: list[Slab] = []
    offset = 0
    total_buffer = len(raw)
    while offset < total_buffer:
        if total_buffer - offset < SLAB_HEADER_LEN:
            raise CkcError("truncated TLV header", offset=offset)
        tag = int.from_bytes(raw[offset : offset + 8], "big")
        total = _read_be32(raw, offset + 8)
        vlen = _read_be32(raw, offset + 12)
        if total % 16:
            raise CkcError("TLV total is not 16-byte aligned", tag=hex(tag), total=total)
        if vlen > total:
            raise CkcError("TLV value is longer than its block", tag=hex(tag), vlen=vlen, total=total)
        end = offset + SLAB_HEADER_LEN + total
        if end > total_buffer:
            raise CkcError("TLV overruns the buffer", tag=hex(tag), offset=offset)
        slabs.append(
            Slab(
                tag=tag,
                value=raw[offset + SLAB_HEADER_LEN : offset + SLAB_HEADER_LEN + vlen],
                total=total,
            )
        )
        offset = end
    return tuple(slabs)


def ckc_wrap_key(r1: bytes, anti_replay_seed: bytes) -> bytes:
    """Derive the AES-CBC wrap key from ``r1`` and the 16-byte ``anti_replay_seed``."""
    seed = bytes(anti_replay_seed)
    r1_bytes = bytes(r1)
    if len(seed) != 16:
        raise CkcError("anti-replay seed must be 16 bytes", length=len(seed))
    if len(r1_bytes) == 0:
        raise CkcError("R1 is empty")
    return container.aes128_ecb_encrypt(hashlib.sha1(r1_bytes).digest()[:16], seed)


def decrypt_ckc_slabs(ckc: CkcMessage, *, r1: bytes, anti_replay_seed: bytes) -> tuple[Slab, ...]:
    """Decrypt ``ckc`` payload with the anti-replay wrap key, verify R1 echo, and parse slabs."""
    wrap_key = ckc_wrap_key(r1, anti_replay_seed)
    plaintext = container.aes128_cbc_decrypt_nopad(wrap_key, ckc.iv, ckc.payload)
    slabs = parse_slabs(plaintext)
    by_tag = {slab.tag: slab for slab in slabs}
    if TAG_R1 in by_tag and by_tag[TAG_R1].value != bytes(r1):
        raise CkcError("CKC R1 does not echo the SPC R1")
    return slabs


def unwrap_ckc_extended(
    ckc: CkcMessage,
    *,
    r1: bytes,
    anti_replay_seed: bytes,
) -> tuple[ExtendedCkPayload, CkcMetadata, tuple[Slab, ...]]:
    """Decrypt ``ckc`` and parse its extended video key block (``0x657f8b8da628ef83``) and metadata."""
    slabs = decrypt_ckc_slabs(ckc, r1=r1, anti_replay_seed=anti_replay_seed)
    meta = inspect_ckc_slabs(slabs)
    if meta.extended_ck is None:
        raise CkcError(
            "CKC has no ExtendedCK (0x657f8b8da628ef83) block",
            tags=[hex(s.tag) for s in slabs],
        )
    return meta.extended_ck, meta, slabs


def unwrap_ckc(ckc: CkcMessage, *, r1: bytes, anti_replay_seed: bytes, sk: bytes) -> CkcKey:
    """Decrypt ``ckc`` using SPC session material and extract the content key and IV."""
    sk_bytes = bytes(sk)
    if len(sk_bytes) != 16:
        raise CkcError("session key must be 16 bytes", length=len(sk_bytes))
    slabs = decrypt_ckc_slabs(ckc, r1=r1, anti_replay_seed=anti_replay_seed)

    by_tag = {slab.tag: slab for slab in slabs}
    if TAG_ENCRYPTED_CK not in by_tag:
        if TAG_EXTENDED_CK in by_tag:
            meta = inspect_ckc_slabs(slabs)
            ext = meta.extended_ck
            raise CkcError(
                "CKC uses extended video key format (0x657f8b8da628ef83) instead of v1 EncryptedCK",
                key_format=hex(TAG_EXTENDED_CK),
                session_key_version=(
                    meta.session_key_version.kind if meta.session_key_version else None
                ),
                hdcp_level=meta.hdcp_level,
                security_level_required=meta.security_level_required,
                primary_len=ext.primary_len if ext else None,
                extended_len=ext.extended_len if ext else None,
                header_magic=hex(ext.header_magic) if ext else None,
                content_iv_hex=ext.content_iv.hex() if ext else None,
            )
        raise CkcError("CKC has no EncryptedCK block", tags=[hex(s.tag) for s in slabs])

    encrypted = by_tag[TAG_ENCRYPTED_CK].value
    if len(encrypted) != 32:
        raise CkcError("EncryptedCK must hold a 16-byte IV and a 16-byte parcel", length=len(encrypted))
    content_iv = encrypted[0:16]
    content_key = container.aes128_ecb_decrypt(sk_bytes, encrypted[16:32])
    return CkcKey(key=content_key, iv=content_iv, r1=bytes(r1), slabs=slabs)
