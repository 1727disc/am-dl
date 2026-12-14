"""Closed-form builders for the remaining SPC TLLV fields and the padding layout.

  1. ExtDeviceAuthBlock body (80 B): AES-128-CBC(K_EXT, IV_EXT, nonce16 | const8 | certHash20 | len32 | tail32)
  2. OfflineSync value (40 B, version 0): u32 version = 0 followed by 36 random bytes
  3. Padding / decoy sampling for semantic tails and inter-semantic gaps

Pure Python; reuses the AES helpers in session_key when pycryptodome is absent.
"""
from __future__ import annotations

import hashlib
import os
import struct
from typing import Any

from . import container, session_key, tllv

# ---------------------------------------------------------------------------
# 1. ExtDeviceAuthBlock[8:88] static AES-128-CBC key, IV, and constants
#    Recovered by differential analysis and verified over 13 independent samples.
# ---------------------------------------------------------------------------

K_EXT = bytes.fromhex("f715c8febb21243c64c45613cf9242d5")
IV_EXT = bytes.fromhex("3a27b20fcb62675af49a43a879178f67")
RK10_EXT = bytes.fromhex("d9263c668ea605ad5a28ca0768a4cd41")

EXT_AUTH_CONST8 = bytes.fromhex("0a0e000000000006")
EXT_AUTH_TAIL_LEN_BE = struct.pack(">I", 32)  # 00000020


def _rand_bytes(n: int, rng: Any | None) -> bytes:
    if rng is not None:
        return rng.randbytes(n)
    return os.urandom(n)


def _aes128_cbc_encrypt(key: bytes, iv: bytes, pt: bytes) -> bytes:
    return session_key._aes128_cbc_encrypt(key, iv, pt)


def _aes128_cbc_decrypt(key: bytes, iv: bytes, ct: bytes) -> bytes:
    return session_key._aes128_cbc_decrypt(key, iv, ct)


def build_ext_device_auth_body(
    cert_der: bytes,
    *,
    nonce16: bytes | None = None,
    tail32: bytes | None = None,
    rng: Any | None = None,
) -> bytes:
    """Build the 80-byte encrypted ExtDeviceAuthBlock[8:88] body.

    Plaintext layout (80 B = 5 x 16 B):
      [0:16]  nonce16    : 16 B session random (from main DRBG 0x1f51f7)
      [16:24] const8     : 0a0e0000 00000006 (fixed header/type)
      [24:44] certHash   : 20 B SHA-1(leaf_cert_der)
      [44:48] tail_len   : 00000020 (uint32 BE = 32)
      [48:80] tail32     : 32 B session random token (from 2-block AES DRBG 0x527aaa..0x53087d)
    Encrypted with AES-128-CBC(K_EXT, IV_EXT).
    """
    leaf = container.select_leaf_cert(cert_der)
    cert_hash = hashlib.sha1(leaf["der"]).digest()
    if nonce16 is None:
        nonce16 = _rand_bytes(16, rng)
    if tail32 is None:
        tail32 = _rand_bytes(32, rng)
    if len(nonce16) != 16:
        raise ValueError(f"nonce16 must be 16 bytes, got {len(nonce16)}")
    if len(tail32) != 32:
        raise ValueError(f"tail32 must be 32 bytes, got {len(tail32)}")

    pt80 = nonce16 + EXT_AUTH_CONST8 + cert_hash + EXT_AUTH_TAIL_LEN_BE + tail32
    assert len(pt80) == 80
    return _aes128_cbc_encrypt(K_EXT, IV_EXT, pt80)


def decrypt_ext_device_auth_body(body80: bytes, *, expected_cert_der: bytes | None = None) -> dict[str, Any]:
    """Decrypt and validate an 80-byte ExtDeviceAuthBlock[8:88] body."""
    if len(body80) != 80:
        raise ValueError(f"ExtDeviceAuthBlock body must be 80 bytes, got {len(body80)}")
    pt80 = _aes128_cbc_decrypt(K_EXT, IV_EXT, body80)
    nonce16 = pt80[0:16]
    const8 = pt80[16:24]
    cert_hash = pt80[24:44]
    tail_len = struct.unpack(">I", pt80[44:48])[0]
    tail32 = pt80[48:80]

    checks = {
        "const8_ok": const8 == EXT_AUTH_CONST8,
        "tail_len_ok": tail_len == 32,
    }
    if expected_cert_der is not None:
        leaf = container.select_leaf_cert(expected_cert_der)
        expected_hash = hashlib.sha1(leaf["der"]).digest()
        checks["cert_hash_ok"] = cert_hash == expected_hash
    return {
        "valid": all(checks.values()),
        "checks": checks,
        "nonce16_hex": nonce16.hex(),
        "const8_hex": const8.hex(),
        "cert_hash_hex": cert_hash.hex(),
        "tail_len": tail_len,
        "tail32_hex": tail32.hex(),
    }


# ---------------------------------------------------------------------------
# 2. OfflineSync[4:40] (36 B, version=0)
#    Instruction-level proof: 0x1f51f7 fills 40 B DRBG random bytes, then
#    0x22cbb7..0x22cbe9 overwrites [0:4] with 0x00000000 (version=0).
# ---------------------------------------------------------------------------

def build_offline_sync_value(rng: Any | None = None, *, body36: bytes | None = None) -> bytes:
    """Build the 40-byte OfflineSync (0x77966de1dc1083ad) value under version=0."""
    if body36 is None:
        body36 = _rand_bytes(36, rng)
    if len(body36) != 36:
        raise ValueError(f"OfflineSync[4:40] must be 36 bytes, got {len(body36)}")
    return tllv.CONST_OFFLINE_SYNC_VERSION + body36


# ---------------------------------------------------------------------------
# 3. Padding / decoy sampling formula (verified across 12 independent samples)
# ---------------------------------------------------------------------------

def sample_semantic_pad_len(vlen: int, rng: Any) -> int:
    """Sample semantic TLLV tail padding length:
      extra_blocks = r % 12  (0..11)
      pad_len = (16 - (vlen % 16)) + 16 * extra_blocks
    Always >= 1 (16..192 when vlen % 16 == 0) and ensures (vlen + pad_len) % 16 == 0.
    """
    extra_blocks = rng.randbytes(1)[0] % 12
    base_pad = 16 - (vlen % 16)
    return base_pad + 16 * extra_blocks


def sample_gap_decoys(rng: Any) -> list[tuple[int, int]]:
    """Sample (total, vlen) pairs for one inter-semantic gap (gap[01..19]).

    Rules extracted from 12 independent samples (228 gaps, 442 PAD blocks):
      1. budget_blocks = r % 25  (0..24) -> budget = 16 * budget_blocks (0..384 B).
      2. If budget_blocks < 2 (0 or 16 B), cannot fit a minimal 32 B TLLV -> 0 blocks.
      3. Draw one shared remainder rem = r % 16 for ALL blocks in this gap (139/139 match).
      4. Loop while rem_blocks >= 2 (where 1 block = 16 B, header = 1 block, body >= 1 block):
         - Available body blocks: max_body = rem_blocks - 1.
         - If rem_blocks == 2 or rem_blocks == 3: must consume all (total_blocks = rem_blocks - 1),
           since leaving 1 block (16 B) cannot form another TLLV.
         - Otherwise choose total_blocks in [1 .. max_body] avoiding leaving rem_blocks == 1
           (i.e. total_blocks != rem_blocks - 2).
         - vlen = (r % total_blocks) * 16 + rem  (strictly 0 <= vlen < 16 * total_blocks).
    """
    budget_blocks = rng.randbytes(1)[0] % 25
    if budget_blocks < 2:
        return []
    rem = rng.randbytes(1)[0] % 16
    rem_blocks = budget_blocks
    out: list[tuple[int, int]] = []
    while rem_blocks >= 2:
        max_body = rem_blocks - 1
        # Valid choices for total_blocks: 1..max_body excluding (rem_blocks - 2) which would leave 16B
        # Note: if rem_blocks == 2, max_body = 1, valid = [1].
        # If rem_blocks == 3, max_body = 2, valid = [2] (since 1 would leave 1 block = 16B).
        # Prefer shorter blocks with geometric-like split matching observed total//16 distribution:
        # Pick k in [1 .. max_body] with uniform draw, snapping k == rem_blocks - 2 to max_body.
        if rem_blocks <= 3:
            total_blocks = max_body
        else:
            # Draw from 1..max_body; if it would leave 1 block, take all remaining.
            r = rng.randbytes(1)[0]
            # Observed total//16 follows recursive split of remaining budget:
            # pick split point in [1..max_body]; if rem_blocks - (1 + k) == 1, snap k = max_body.
            k = 1 + (r % max_body)
            if rem_blocks - (1 + k) == 1:
                k = max_body
            total_blocks = k
        vlen_blocks = rng.randbytes(1)[0] % total_blocks
        total = total_blocks * 16
        vlen = vlen_blocks * 16 + rem
        out.append((total, vlen))
        rem_blocks -= 1 + total_blocks
    return out


def sample_default_layout(key_uri_len: int, rng: Any) -> tllv.StreamLayout:
    """Build a complete StreamLayout for all 19 semantic TLLVs + 20 gaps (gap[00] always empty).

    Ensures at least 5 PaddingDecoy blocks exist before ReturnRequest (semantic index 8),
    matching 12/12 independent samples (min observed = 10, max = 28).
    """
    sem_vlens = [
        20,           # 00 SecurityLevelReport
        16,           # 01 AntiReplaySeed
        key_uri_len,  # 02 AssetID
        8,            # 03 TransactionID
        4,            # 04 ProtocolVersionUsed
        4,            # 05 ProtocolVersionsSupported
        16,           # 06 ExtClientVersion
        88,           # 07 ExtDeviceAuthBlock
        64,           # 08 ReturnRequest (3 fixed + 5 decoys)
        8,            # 09 StreamingIndicator
        8,            # 10 ExtBuildCapability
        16,           # 11 MediaPlaybackState
        8,            # 12 ExtSessionNonce
        40,           # 13 OfflineSync
        16,           # 14 ClientCapabilities
        16,           # 15 DeviceInfo
        16,           # 16 SessionKeyR1Integrity
        112,          # 17 SessionKeyR1
        21,           # 18 R2
    ]
    semantic_totals: dict[int, int] = {}
    gaps_before: list[list[tllv.PaddingBlockSpec]] = [[]]  # gap[00] ALWAYS empty (12/12)
    pads_before_rr = 0

    for sem_idx, (tag, vl) in enumerate(zip(tllv.ALL_SEMANTIC_TAGS, sem_vlens)):
        pad_len = sample_semantic_pad_len(vl, rng)
        semantic_totals[tag] = vl + pad_len
        gap_pads = sample_gap_decoys(rng)
        if sem_idx == 7:  # gap[08], immediately before ReturnRequest
            while pads_before_rr + len(gap_pads) < 5:
                gap_pads.extend(sample_gap_decoys(rng) or [(32, rng.randbytes(1)[0] % 16)])
        specs = [tllv.PaddingBlockSpec(total=tot, vlen=pvl) for tot, pvl in gap_pads]
        if sem_idx < 18:
            gaps_before.append(specs)
        else:
            tail_gap = specs
        if sem_idx < 8:
            pads_before_rr += len(specs)

    return tllv.StreamLayout(
        semantic_totals=semantic_totals,
        gaps_before=gaps_before,
        tail_gap=tail_gap,
        return_request_decoy_count=5,
    )
