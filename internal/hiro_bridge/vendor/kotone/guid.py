"""GUID generation and parsing.

A GUID is a 111-character identifier made of six dot-separated segments:

    F1 . F2 . F3 . F4 . F5 . F6

    F1  36 hex chars (18 B)  G(android_id): the device-derived digest
    F2  14 hex chars ( 7 B)  a constant segment (DEFAULT_F2; observed F2 differs per build)
    F3  14 hex chars         a config string, normally all zeros
    F4  14 hex chars         sha1(android_id as ASCII)[-14:]
    F5  14 hex chars         all zeros
    F6  14 hex chars         all zeros

F1 is computed in pure Python by the generated module kotone._guid_f1. F2 is a
F1 is computed in pure Python by the generated module kotone._guid_f1. F2 is a
constant; this library defaults it to all zeros, and OBSERVED_F2 records the
value measured on the verified device for callers who need that variant.
"""

from __future__ import annotations

import hashlib
import re

from ._guid_f1 import f1, f1_digest20

__all__ = [
    "DEFAULT_F2",
    "OBSERVED_F2",
    "SEGMENT_LENGTHS",
    "normalize_android_id",
    "f1",
    "f1_digest20",
    "f4",
    "build_guid",
    "parse_guid",
    "verify_guid",
]

#: F2 segment used by build_guid when the caller does not override it.
DEFAULT_F2 = "00000000000000"

#: F2 observed on the verified device/library, kept for reference. Pass it
#: explicitly (f2=OBSERVED_F2) to reproduce the recorded sample.
OBSERVED_F2 = "97cccc9966e22c"

#: Character length of each segment, in order.
SEGMENT_LENGTHS = (36, 14, 14, 14, 14, 14)

_Z14 = "0" * 14
_AID_RE = re.compile(r"[0-9A-Fa-f]{16}")
#: Any 14 printable ASCII characters except '.', which would break the
#: dot-separated layout. The service validates the segment length, not its content.
_SEGMENT14_RE = re.compile(r"[\x21-\x2d\x2f-\x7e]{14}")


def normalize_android_id(android_id: str) -> str:
    """Validate an android_id and return it unchanged (case is significant)."""
    if not isinstance(android_id, str) or not _AID_RE.fullmatch(android_id):
        raise ValueError(f"android_id must be exactly 16 hex characters, got: {android_id!r}")
    return android_id


def f4(android_id: str) -> str:
    """Return segment F4 = sha1(android_id ASCII)[-14:] as 14 lowercase hex chars."""
    normalize_android_id(android_id)
    return hashlib.sha1(android_id.encode("ascii")).hexdigest()[-14:]


def _check_segment14(value: str, name: str) -> str:
    """Validate a free-form 14-character segment (printable ASCII, no dot)."""
    if not isinstance(value, str) or not _SEGMENT14_RE.fullmatch(value):
        raise ValueError(
            f"{name} must be exactly 14 printable ASCII characters other than '.', got: {value!r}"
        )
    return value


def build_guid(android_id: str, f2: str = DEFAULT_F2, conf2: str = "") -> str:
    """Build the full 111-character GUID for an android_id.

    android_id must be 16 hex chars (case is used verbatim). f2 is the 7-byte
    constant segment given as 14 characters. conf2 is the optional F3 segment
    (14 characters); when empty, F3 is 14 zeros. Only the length of these two
    segments is meaningful to the service, so any printable ASCII characters
    other than '.' are accepted.
    """
    aid = normalize_android_id(android_id)

    f2_norm = _check_segment14(f2 if f2 else DEFAULT_F2, "f2")
    f3 = _check_segment14(conf2 if conf2 else _Z14, "conf2")

    return ".".join([f1(aid).hex(), f2_norm, f3, f4(aid), _Z14, _Z14])


def parse_guid(guid: str) -> dict:
    """Split a GUID into its six segments and record their lengths."""
    if not isinstance(guid, str):
        raise TypeError("guid must be a string")
    parts = guid.split(".")
    if len(parts) != 6:
        raise ValueError(f"a GUID has 6 dot-separated segments, got {len(parts)}")
    lengths = tuple(len(p) for p in parts)
    if lengths != SEGMENT_LENGTHS:
        raise ValueError(f"segment lengths must be {SEGMENT_LENGTHS}, got {lengths}")
    return {
        "F1": parts[0],
        "F2": parts[1],
        "F3": parts[2],
        "F4": parts[3],
        "F5": parts[4],
        "F6": parts[5],
        "lengths": lengths,
    }


def verify_guid(guid: str, android_id: str) -> dict:
    """Check that a GUID's F1 and F4 match the given android_id.

    Returns a dict with overall validity plus the individual comparisons and the
    segments parsed from the input.
    """
    aid = normalize_android_id(android_id)
    parsed = parse_guid(guid)
    expected_f1 = f1(aid).hex()
    expected_f4 = f4(aid)
    f1_match = parsed["F1"].lower() == expected_f1
    f4_match = parsed["F4"].lower() == expected_f4
    return {
        "valid": f1_match and f4_match,
        "f1_match": f1_match,
        "f4_match": f4_match,
        "expected_f1": expected_f1,
        "expected_f4": expected_f4,
        "segments": parsed,
    }
