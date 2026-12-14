"""SPC v2 plaintext TLLV stream — serializer and parser.

Rebuilds the plaintext TLLV stream that sits underneath the AES-128-CBC /
RSA-2048-OAEP wrapping and the 304-byte SPC v2 header. Pure Python standard
library only: no binary dependencies and no native library are required.

The 19 semantic tags and their emission order were recovered from the SPC
generator inside the FPS key-delivery engine (opcode 0x9985b955, sub-version 4).
"""

from __future__ import annotations

from dataclasses import dataclass, field
import random
import struct
from typing import Protocol, Sequence

# ---------------------------------------------------------------------------
# Tag definitions (64-bit big-endian), in the exact emission order used by the
# client key engine (opcode 0x9985b955, sub-version 4).
# ---------------------------------------------------------------------------

TAG_SECURITY_LEVEL_REPORT = 0xB18EE16EA50F6C02
TAG_ANTI_REPLAY_SEED = 0x89C90F12204106B2
TAG_ASSET_ID = 0x1BF7F53F5D5D5A1F
TAG_TRANSACTION_ID = 0x47AA7AD3440577DE
TAG_PROTOCOL_VERSION_USED = 0x5D81BCBCC7F61703
TAG_PROTOCOL_VERSIONS_SUPPORTED = 0x67B8FB79ECCE1A13
TAG_EXT_CLIENT_VERSION = 0x90AC153DACFF0416
TAG_EXT_DEVICE_AUTH_BLOCK = 0x82C2A59E989CD817
TAG_RETURN_REQUEST = 0x19F9D4E5AB7609CB
TAG_STREAMING_INDICATOR = 0xABB0256A31843974
TAG_EXT_BUILD_CAPABILITY = 0xA8F47E43AF7E84E8
TAG_MEDIA_PLAYBACK_STATE = 0xEB8EFDF2B25AB3A0
TAG_EXT_SESSION_NONCE = 0xC392EC5891EFA7D0
TAG_OFFLINE_SYNC = 0x77966DE1DC1083AD
TAG_CLIENT_CAPABILITIES = 0x9C02AF3253C07FB2
TAG_DEVICE_INFO = 0xD43FC6ABC596AAE7
TAG_SESSION_KEY_R1_INTEGRITY = 0xB349D4809E910687
TAG_SESSION_KEY_R1 = 0x3D1A10B8BFFAC2EC
TAG_R2 = 0x71B5595AC1521133

# Extended / client-profile semantic tags (not emitted by legacy baseline v2 generator):
TAG_SUPPORTED_KEY_FORMATS = 0x8D8E84FA6CC35EB7
TAG_SUPPORTED_KEY_FORMAT_UNUSED = TAG_SUPPORTED_KEY_FORMATS
TAG_KEXT_DENY_LIST = 0x70ECA6573388E329
TAG_DEVICE_IDENTITY = 0x94C17CD676C69B59
TAG_SKR1_V3 = 0x697AF6213858562F
TAG_R2_V3 = 0xDB30B89DCB5834B3
TAG_WINDOWS_EXT_CONTEXT = 0xC7C67FDBAF10FB7E
TAG_WINDOWS_EXT_FLAGS = 0xCDE1413EB749A58C
TAG_MACOS_PLATFORM_EXT = 0x44D4A37A8E2A749E
TAG_APPLE_SILICON_ATTESTATION = 0x43EFAE046D5449A5
TAG_APPLE_SILICON_CHIP_ID = 0x756440E240499F70

EXTENDED_TAGS: tuple[int, ...] = (
    TAG_SUPPORTED_KEY_FORMATS,
    TAG_KEXT_DENY_LIST,
    TAG_DEVICE_IDENTITY,
    TAG_SKR1_V3,
    TAG_R2_V3,
    TAG_WINDOWS_EXT_CONTEXT,
    TAG_WINDOWS_EXT_FLAGS,
    TAG_MACOS_PLATFORM_EXT,
    TAG_APPLE_SILICON_ATTESTATION,
    TAG_APPLE_SILICON_CHIP_ID,
)

SEGMENT1_TAGS: tuple[int, ...] = (
    TAG_SECURITY_LEVEL_REPORT,
    TAG_ANTI_REPLAY_SEED,
    TAG_ASSET_ID,
    TAG_TRANSACTION_ID,
    TAG_PROTOCOL_VERSION_USED,
    TAG_PROTOCOL_VERSIONS_SUPPORTED,
    TAG_EXT_CLIENT_VERSION,
    TAG_EXT_DEVICE_AUTH_BLOCK,
    TAG_RETURN_REQUEST,
    TAG_STREAMING_INDICATOR,
    TAG_EXT_BUILD_CAPABILITY,
    TAG_MEDIA_PLAYBACK_STATE,
    TAG_EXT_SESSION_NONCE,
    TAG_OFFLINE_SYNC,
    TAG_CLIENT_CAPABILITIES,
    TAG_DEVICE_INFO,
)

SEGMENT2_TAGS: tuple[int, ...] = (
    TAG_SESSION_KEY_R1_INTEGRITY,
    TAG_SESSION_KEY_R1,
    TAG_R2,
)

ALL_SEMANTIC_TAGS: tuple[int, ...] = SEGMENT1_TAGS + SEGMENT2_TAGS

TAG_NAMES: dict[int, str] = {
    TAG_SECURITY_LEVEL_REPORT: "SecurityLevelReport",
    TAG_ANTI_REPLAY_SEED: "AntiReplaySeed",
    TAG_ASSET_ID: "AssetID",
    TAG_TRANSACTION_ID: "TransactionID",
    TAG_PROTOCOL_VERSION_USED: "ProtocolVersionUsed",
    TAG_PROTOCOL_VERSIONS_SUPPORTED: "ProtocolVersionsSupported",
    TAG_EXT_CLIENT_VERSION: "ExtClientVersion",
    TAG_EXT_DEVICE_AUTH_BLOCK: "ExtDeviceAuthBlock",
    TAG_RETURN_REQUEST: "ReturnRequest",
    TAG_STREAMING_INDICATOR: "StreamingIndicator",
    TAG_EXT_BUILD_CAPABILITY: "ExtBuildCapability",
    TAG_MEDIA_PLAYBACK_STATE: "MediaPlaybackState",
    TAG_EXT_SESSION_NONCE: "ExtSessionNonce",
    TAG_OFFLINE_SYNC: "OfflineSync",
    TAG_CLIENT_CAPABILITIES: "ClientCapabilities",
    TAG_DEVICE_INFO: "DeviceInfo",
    TAG_SESSION_KEY_R1_INTEGRITY: "SessionKeyR1Integrity",
    TAG_SESSION_KEY_R1: "SessionKeyR1",
    TAG_R2: "R2",
    TAG_SUPPORTED_KEY_FORMATS: "SupportedKeyFormats",
    TAG_KEXT_DENY_LIST: "KextDenyList",
    TAG_DEVICE_IDENTITY: "DeviceIdentity",
    TAG_SKR1_V3: "SessionKeyR1V3",
    TAG_R2_V3: "R2V3",
    TAG_WINDOWS_EXT_CONTEXT: "WindowsExtContext",
    TAG_WINDOWS_EXT_FLAGS: "WindowsExtFlags",
    TAG_MACOS_PLATFORM_EXT: "MacosPlatformExt",
    TAG_APPLE_SILICON_ATTESTATION: "AppleSiliconAttestation",
    TAG_APPLE_SILICON_CHIP_ID: "AppleSiliconChipId",
}

KNOWN_TAG_SET: frozenset[int] = frozenset(ALL_SEMANTIC_TAGS)

# ---------------------------------------------------------------------------
# Verified constant payloads (invariant across real captures and controlled
# offline runs varying keyUri, movieId, now, serial and RNG).
# ---------------------------------------------------------------------------

CONST_SECURITY_LEVEL_REPORT = struct.pack(">IIQI", 1, 0, 0x32F0004966A5C4F8, 0)  # 20 B (BASELINE)
CONST_PROTOCOL_VERSION_USED = struct.pack(">I", 1)  # 4 B
CONST_PROTOCOL_VERSIONS_SUPPORTED = struct.pack(">I", 1)  # 4 B
CONST_EXT_CLIENT_VERSION = struct.pack(">QQ", 1, 10)  # 16 B
CONST_EXT_DEVICE_AUTH_HEADER = struct.pack(">II", 2, 0x50)  # 8 B (ver=2, payload_len=80)
CONST_RETURN_REQUEST_FIXED_TAGS = struct.pack(
    ">QQQ",
    TAG_ASSET_ID,
    TAG_TRANSACTION_ID,
    TAG_EXT_SESSION_NONCE,
)  # 24 B
CONST_EXT_BUILD_CAPABILITY = struct.pack(">Q", 0x000000018A447B20)  # 8 B
CONST_PLAYBACK_STATE_READY_TO_START = 0xF4DEE5A2  # 4 B (normal path after KDGenMovieId)
CONST_PLAYBACK_STATE_UNREGISTERED = 0x5991BF20  # 4 B (observed when genSpc called without prior KDGenMovieId slot)
CONST_PLAYBACK_STATE_WORD = CONST_PLAYBACK_STATE_READY_TO_START
CONST_OFFLINE_SYNC_VERSION = struct.pack(">I", 0)  # 4 B (version=0, no offline requested)
CONST_CLIENT_CAPABILITIES = struct.pack(">QQ", 0, 0x5F)  # 16 B
CONST_DEVICE_INFO = struct.pack(">QQ", 0x61F568A4799CEF9B, 1)  # 16 B


class RngLike(Protocol):
    """Minimal RNG interface accepted by build_tllv_stream (random.Random satisfies this)."""

    def randbytes(self, n: int) -> bytes: ...


class FixedByteRng:
    """Deterministic RNG returning a fixed byte pattern or queued byte chunks."""

    def __init__(self, fill_byte: int = 0xAA, queue: Sequence[bytes] | None = None) -> None:
        self.fill_byte = fill_byte & 0xFF
        self._queue = list(queue) if queue else []

    def randbytes(self, n: int) -> bytes:
        if self._queue:
            chunk = self._queue.pop(0)
            if len(chunk) != n:
                raise ValueError(f"Queued RNG chunk length {len(chunk)} != requested {n}")
            return chunk
        return bytes([self.fill_byte]) * n


@dataclass
class PaddingBlockSpec:
    """Exact geometry for a single padding/decoy TLLV block."""

    total: int
    vlen: int
    tag: int | None = None  # None -> draw random 64-bit tag not colliding with KNOWN_TAG_SET


@dataclass
class StreamLayout:
    """Optional layout override enabling byte-exact structural alignment against a captured dump."""

    semantic_totals: dict[int, int] = field(default_factory=dict)
    gaps_before: list[list[PaddingBlockSpec] | int] = field(default_factory=list)
    tail_gap: list[PaddingBlockSpec] | int = field(default_factory=list)
    return_request_decoy_count: int = 5
    include_segment2: bool = True
    truncate_to_bytes: int | None = None
    raw_gap_fill_byte: int | None = None


def _align16_min(vlen: int) -> int:
    if vlen == 0:
        return 16
    return (vlen + 15) & ~15


def _rand_u32(rng: RngLike) -> int:
    return struct.unpack(">I", rng.randbytes(4))[0]


def _rand_int(rng: RngLike, lo: int, hi: int) -> int:
    """Inclusive integer in [lo, hi] driven solely by rng.randbytes."""
    span = hi - lo + 1
    if span <= 1:
        return lo
    return lo + (_rand_u32(rng) % span)


def _rand_decoy_tag(rng: RngLike, used: set[int]) -> int:
    for attempt in range(16):
        t = struct.unpack(">Q", rng.randbytes(8))[0]
        if attempt > 0:
            t = (t ^ ((attempt * 0x9E3779B97F4A7C15) & 0xFFFFFFFFFFFFFFFF)) & 0xFFFFFFFFFFFFFFFF
        if t not in KNOWN_TAG_SET and t not in used and t != 0:
            used.add(t)
            return t
    # Deterministic fallback if RNG is completely degenerate
    t = (0x5A5A5A5A5A5A5A5A ^ len(used)) & 0xFFFFFFFFFFFFFFFF
    while t in KNOWN_TAG_SET or t in used or t == 0:
        t = (t + 1) & 0xFFFFFFFFFFFFFFFF
    used.add(t)
    return t


def _pack_tllv(tag: int, value: bytes, total: int, rng: RngLike) -> bytes:
    vlen = len(value)
    if total % 16 != 0:
        raise ValueError(f"TLLV 0x{tag:016x}: total={total} is not a multiple of 16")
    if total < vlen:
        raise ValueError(f"TLLV 0x{tag:016x}: total={total} < vlen={vlen}")
    pad_len = total - vlen
    pad = rng.randbytes(pad_len) if pad_len > 0 else b""
    return struct.pack(">QII", tag, total, vlen) + value + pad


def _generate_default_layout(
    rng: RngLike,
    emitted_tags: Sequence[int],
    return_request_decoy_count: int,
) -> StreamLayout:
    """Generate a realistic random padding/decoy layout matching observed distributions."""
    gaps_before: list[list[PaddingBlockSpec] | int] = []
    for i, _tag in enumerate(emitted_tags):
        if i == 0:
            gaps_before.append([])
            continue
        n_dec = _rand_int(rng, 1, 3) if i <= 8 else _rand_int(rng, 0, 3)
        gap_specs: list[PaddingBlockSpec] = []
        for _ in range(n_dec):
            vlen = _rand_int(rng, 0, 80)
            extra = _rand_int(rng, 0, 6) * 16
            tot = _align16_min(vlen) + extra
            gap_specs.append(PaddingBlockSpec(total=tot, vlen=vlen))
        gaps_before.append(gap_specs)

    rr_idx = emitted_tags.index(TAG_RETURN_REQUEST) if TAG_RETURN_REQUEST in emitted_tags else -1
    if rr_idx > 0:
        preceding = sum(len(g) for g in gaps_before[: rr_idx + 1] if isinstance(g, list))
        while preceding < return_request_decoy_count:
            vlen = _rand_int(rng, 4, 48)
            gaps_before[1].append(PaddingBlockSpec(total=_align16_min(vlen) + 16, vlen=vlen))  # type: ignore[union-attr]
            preceding += 1

    n_tail = _rand_int(rng, 1, 3)
    tail_specs = [
        PaddingBlockSpec(total=_align16_min(vl) + _rand_int(rng, 0, 4) * 16, vlen=vl)
        for vl in (_rand_int(rng, 0, 64) for _ in range(n_tail))
    ]
    return StreamLayout(
        semantic_totals={},
        gaps_before=gaps_before,
        tail_gap=tail_specs,
        return_request_decoy_count=return_request_decoy_count,
        include_segment2=True,
    )


def build_tllv_stream(
    key_uri: str,
    adam_id: int,
    movie_id: int,
    now: int,
    rng: RngLike | None = None,
    *,
    layout: StreamLayout | None = None,
    return_request_decoy_count: int = 5,
    ext_device_auth_body: bytes | None = None,
    session_key_r1_integrity: bytes | None = None,
    session_key_r1: bytes | None = None,
    r2: bytes | None = None,
    playback_state: int = CONST_PLAYBACK_STATE_READY_TO_START,
    include_segment2: bool = True,
) -> bytes:
    """Build an SPC plaintext TLLV stream.

    Parameters
    ----------
    key_uri : str
        FairPlay key URI (emitted verbatim as UTF-8 bytes inside AssetID 0x1bf7f53f5d5d5a1f).
    adam_id : int
        Track adamId (accepted by the API contract; verified not to appear
        directly in any TLLV byte outside key_uri).
    movie_id : int
        64-bit unsigned session/movie ID emitted as big-endian u64 in MediaPlaybackState[8:16].
    now : int
        Unix timestamp in seconds emitted as big-endian u32 in MediaPlaybackState[0:4].
    rng : RngLike | None
        Random byte source supporting .randbytes(n). Defaults to random.Random() if None.
        Inject random.Random(seed) or FixedByteRng(...) for deterministic output.
    layout : StreamLayout | None
        Optional explicit block/gap layout for byte-exact alignment against reference dumps.
    """
    _ = int(adam_id)
    if rng is None:
        rng = random.Random()

    use_seg2 = layout.include_segment2 if layout is not None else include_segment2
    emitted_tags = ALL_SEMANTIC_TAGS if use_seg2 else SEGMENT1_TAGS
    rr_decoy_cnt = layout.return_request_decoy_count if layout is not None else return_request_decoy_count

    if layout is None:
        layout = _generate_default_layout(rng, emitted_tags, rr_decoy_cnt)

    key_uri_bytes = key_uri.encode("utf-8")
    movie_u64 = movie_id & 0xFFFFFFFFFFFFFFFF
    now_u32 = now & 0xFFFFFFFF

    used_tags: set[int] = set(ALL_SEMANTIC_TAGS)
    rendered_gaps: list[bytes] = []
    decoy_tags_before_rr: list[int] = []
    rr_pos = emitted_tags.index(TAG_RETURN_REQUEST) if TAG_RETURN_REQUEST in emitted_tags else len(emitted_tags)

    for i in range(len(emitted_tags)):
        g = layout.gaps_before[i] if i < len(layout.gaps_before) else []
        if isinstance(g, int):
            if g > 0:
                fill = bytes([layout.raw_gap_fill_byte]) * g if layout.raw_gap_fill_byte is not None else rng.randbytes(g)
                rendered_gaps.append(fill)
            else:
                rendered_gaps.append(b"")
        else:
            buf = bytearray()
            for spec in g:
                dtag = spec.tag if spec.tag is not None else _rand_decoy_tag(rng, used_tags)
                used_tags.add(dtag)
                if i <= rr_pos:
                    decoy_tags_before_rr.append(dtag)
                dval = rng.randbytes(spec.vlen) if spec.vlen > 0 else b""
                buf.extend(_pack_tllv(dtag, dval, spec.total, rng))
            rendered_gaps.append(bytes(buf))

    rr_decoys: list[int] = []
    pool = list(decoy_tags_before_rr)
    while len(rr_decoys) < rr_decoy_cnt and pool:
        pick = _rand_int(rng, 0, len(pool) - 1)
        rr_decoys.append(pool.pop(pick))
    while len(rr_decoys) < rr_decoy_cnt:
        rr_decoys.append(_rand_decoy_tag(rng, used_tags))

    ext88_body = ext_device_auth_body if ext_device_auth_body is not None else rng.randbytes(80)
    if len(ext88_body) != 80:
        raise ValueError(f"ext_device_auth_body must be 80 bytes, got {len(ext88_body)}")

    r1_int_val = session_key_r1_integrity if session_key_r1_integrity is not None else rng.randbytes(16)
    if len(r1_int_val) != 16:
        raise ValueError(f"session_key_r1_integrity must be 16 bytes, got {len(r1_int_val)}")

    r1_val = session_key_r1 if session_key_r1 is not None else rng.randbytes(112)
    if len(r1_val) != 112:
        raise ValueError(f"session_key_r1 must be 112 bytes, got {len(r1_val)}")

    r2_val = r2 if r2 is not None else rng.randbytes(21)
    if len(r2_val) != 21:
        raise ValueError(f"r2 must be 21 bytes, got {len(r2_val)}")

    semantic_values: dict[int, bytes] = {
        TAG_SECURITY_LEVEL_REPORT: CONST_SECURITY_LEVEL_REPORT,
        TAG_ANTI_REPLAY_SEED: rng.randbytes(16),
        TAG_ASSET_ID: key_uri_bytes,
        TAG_TRANSACTION_ID: rng.randbytes(8),
        TAG_PROTOCOL_VERSION_USED: CONST_PROTOCOL_VERSION_USED,
        TAG_PROTOCOL_VERSIONS_SUPPORTED: CONST_PROTOCOL_VERSIONS_SUPPORTED,
        TAG_EXT_CLIENT_VERSION: CONST_EXT_CLIENT_VERSION,
        TAG_EXT_DEVICE_AUTH_BLOCK: CONST_EXT_DEVICE_AUTH_HEADER + ext88_body,
        TAG_RETURN_REQUEST: CONST_RETURN_REQUEST_FIXED_TAGS + b"".join(struct.pack(">Q", t) for t in rr_decoys),
        TAG_STREAMING_INDICATOR: rng.randbytes(8),
        TAG_EXT_BUILD_CAPABILITY: CONST_EXT_BUILD_CAPABILITY,
        TAG_MEDIA_PLAYBACK_STATE: struct.pack(">IIQ", now_u32, playback_state & 0xFFFFFFFF, movie_u64),
        TAG_EXT_SESSION_NONCE: rng.randbytes(8),
        TAG_OFFLINE_SYNC: CONST_OFFLINE_SYNC_VERSION + rng.randbytes(36),
        TAG_CLIENT_CAPABILITIES: CONST_CLIENT_CAPABILITIES,
        TAG_DEVICE_INFO: CONST_DEVICE_INFO,
        TAG_SESSION_KEY_R1_INTEGRITY: r1_int_val,
        TAG_SESSION_KEY_R1: r1_val,
        TAG_R2: r2_val,
    }

    out = bytearray()
    for i, tag in enumerate(emitted_tags):
        out.extend(rendered_gaps[i])
        val = semantic_values[tag]
        if tag in layout.semantic_totals:
            total = layout.semantic_totals[tag]
        else:
            extra_blocks = _rand_int(rng, 0, 10)
            total = _align16_min(len(val)) + extra_blocks * 16
        out.extend(_pack_tllv(tag, val, total, rng))

    tg = layout.tail_gap
    if isinstance(tg, int):
        if tg > 0:
            fill = bytes([layout.raw_gap_fill_byte]) * tg if layout.raw_gap_fill_byte is not None else rng.randbytes(tg)
            out.extend(fill)
    else:
        for spec in tg:
            dtag = spec.tag if spec.tag is not None else _rand_decoy_tag(rng, used_tags)
            used_tags.add(dtag)
            dval = rng.randbytes(spec.vlen) if spec.vlen > 0 else b""
            out.extend(_pack_tllv(dtag, dval, spec.total, rng))

    if layout.truncate_to_bytes is not None:
        return bytes(out[: layout.truncate_to_bytes])
    return bytes(out)


def parse_tllv_stream(data: bytes) -> list[dict]:
    """Parse a complete (non-sparse) plaintext TLLV stream into block dicts."""
    off = 0
    blocks = []
    idx = 0
    while off < len(data):
        if off + 16 > len(data):
            raise ValueError(f"Truncated TLLV header at offset {off}")
        tag, total, vlen = struct.unpack(">QII", data[off : off + 16])
        if total % 16 != 0 or total < vlen or off + 16 + total > len(data):
            raise ValueError(
                f"Invalid TLLV at offset {off}: tag=0x{tag:016x}, total={total}, vlen={vlen}, len={len(data)}"
            )
        val = data[off + 16 : off + 16 + vlen]
        pad = data[off + 16 + vlen : off + 16 + total]
        blocks.append(
            {
                "index": idx,
                "offset": off,
                "tag": tag,
                "tag_hex": f"0x{tag:016x}",
                "name": TAG_NAMES.get(tag, "PaddingDecoy"),
                "is_semantic": tag in KNOWN_TAG_SET,
                "total": total,
                "vlen": vlen,
                "value": val,
                "pad": pad,
            }
        )
        off += 16 + total
        idx += 1
    return blocks


def deterministic_value_ranges(tag: int, vlen: int) -> list[tuple[int, int, str]]:
    """Return list of (start, end, category) deterministic byte intervals inside a semantic TLLV value."""
    if tag in (
        TAG_SECURITY_LEVEL_REPORT,
        TAG_PROTOCOL_VERSION_USED,
        TAG_PROTOCOL_VERSIONS_SUPPORTED,
        TAG_EXT_CLIENT_VERSION,
        TAG_EXT_BUILD_CAPABILITY,
        TAG_CLIENT_CAPABILITIES,
        TAG_DEVICE_INFO,
    ):
        return [(0, vlen, "constant")]
    if tag == TAG_ASSET_ID:
        return [(0, vlen, "input:keyUri")]
    if tag == TAG_EXT_DEVICE_AUTH_BLOCK:
        return [(0, min(8, vlen), "constant:header")]
    if tag == TAG_RETURN_REQUEST:
        return [(0, min(24, vlen), "constant:fixed_3_tags")]
    if tag == TAG_MEDIA_PLAYBACK_STATE:
        return [
            (0, min(4, vlen), "time:now_u32"),
            (4, min(8, vlen), "constant:state_word"),
            (8, min(16, vlen), "input:movieId_u64"),
        ]
    if tag == TAG_OFFLINE_SYNC:
        return [(0, min(4, vlen), "constant:version_0")]
    return []


def extract_layout_from_sparse_dump_json(dump_doc: dict) -> StreamLayout:
    """Build a StreamLayout from a sparse dump JSON description."""
    sem_totals: dict[int, int] = {}
    gaps_before: list[list[PaddingBlockSpec] | int] = []
    pending_gap = 0
    rr_decoy_count = 5

    for entry in dump_doc["blocks"]:
        if entry["kind"] == "padding_gap_uncaptured":
            pending_gap += entry["length"]
        else:
            tag = int(entry["tag"], 16)
            sem_totals[tag] = entry["total"]
            gaps_before.append(pending_gap)
            pending_gap = 0
            if tag == TAG_RETURN_REQUEST:
                rr_decoy_count = (entry["vlen"] - 24) // 8

    return StreamLayout(
        semantic_totals=sem_totals,
        gaps_before=gaps_before,
        tail_gap=pending_gap,
        return_request_decoy_count=rr_decoy_count,
        include_segment2=False,
        truncate_to_bytes=dump_doc["total_bytes"],
        raw_gap_fill_byte=0xFC,
    )


def extract_layout_from_full_blocks(blocks: Sequence[dict]) -> StreamLayout:
    """Build a StreamLayout from a complete parsed block list."""
    sem_totals: dict[int, int] = {}
    gaps_before: list[list[PaddingBlockSpec] | int] = []
    cur_pads: list[PaddingBlockSpec] = []
    rr_decoy_count = 5

    for b in blocks:
        tag = b["tag"] if isinstance(b["tag"], int) else int(b["tag"], 16)
        if tag in KNOWN_TAG_SET:
            sem_totals[tag] = b["total"]
            gaps_before.append(cur_pads)
            cur_pads = []
            if tag == TAG_RETURN_REQUEST:
                rr_decoy_count = (b["vlen"] - 24) // 8
        else:
            cur_pads.append(PaddingBlockSpec(total=b["total"], vlen=b["vlen"], tag=None))

    return StreamLayout(
        semantic_totals=sem_totals,
        gaps_before=gaps_before,
        tail_gap=cur_pads,
        return_request_decoy_count=rr_decoy_count,
        include_segment2=True,
    )


def pack_tllv_block(tag: int, value: bytes, rng: RngLike, *, min_total: int = 0) -> bytes:
    """Pack one 16-byte-aligned TLLV block with random tail padding."""
    raw = bytes(value)
    vlen = len(raw)
    base_total = ((vlen + 15) // 16) * 16 if vlen > 0 else 16
    total = max(base_total, int(min_total))
    if total % 16 != 0:
        total = ((total + 15) // 16) * 16
    pad_len = total - vlen
    pad = rng.randbytes(pad_len) if pad_len > 0 else b""
    return struct.pack(">QII", int(tag), total, vlen) + raw + pad
