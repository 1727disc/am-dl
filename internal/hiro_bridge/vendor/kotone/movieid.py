"""KDGenMovieId PRNG: the movieId generator used by the client key engine.

The algorithm:

1. MT19937 variant (N=624, M=397, INIT_MULT=0x6c078965, MATRIX_A=0x9908b0df,
   standard tempering >>11, <<7&0x9d2c5680, <<15&0xefc60000, >>18) that
   performs a FULL 624-word twist BEFORE EVERY 32-bit word extraction.
2. Each extracted 32-bit word is split LSB->MSB into 4 bytes and XORed with 0x47.
3. Non-zero rejection sampling: if (byte ^ 0x47) == 0x00, discard and continue.
4. Accepted bytes are written in reverse order out[7..0] and returned as a
   big-endian uint64. Consequently, no valid movieId contains a 0x00 byte.

Default seeding collects 3x 32-bit OS random words (analogous to arc4random x3)
plus 2x (tv_sec, tv_usec) timestamps (analogous to gettimeofday x2). Explicit
seeds or full (mt, mti) snapshots can be injected for deterministic tests.
"""

from __future__ import annotations

import os
import struct
import time
from typing import Sequence

MT_N = 624
MT_M = 397
MT_MATRIX_A = 0x9908B0DF
MT_UPPER_MASK = 0x80000000
MT_LOWER_MASK = 0x7FFFFFFF
MT_INIT_MULT = 0x6C078965
MOVIE_ID_XOR = 0x47


def mt_init_state(seed: int) -> list[int]:
    """Initialize a 624-word MT19937 state array from a 32-bit seed."""
    mt = [0] * MT_N
    mt[0] = seed & 0xFFFFFFFF
    for i in range(1, MT_N):
        prev = mt[i - 1]
        mt[i] = (MT_INIT_MULT * (prev ^ (prev >> 30)) + i) & 0xFFFFFFFF
    return mt


def mt_twist(mt: list[int]) -> None:
    """In-place standard 624-word MT19937 state twist."""
    for kk in range(MT_N - MT_M):
        y = (mt[kk] & MT_UPPER_MASK) | (mt[kk + 1] & MT_LOWER_MASK)
        mt[kk] = mt[kk + MT_M] ^ (y >> 1) ^ (MT_MATRIX_A if (y & 1) else 0)
    for kk in range(MT_N - MT_M, MT_N - 1):
        y = (mt[kk] & MT_UPPER_MASK) | (mt[kk + 1] & MT_LOWER_MASK)
        mt[kk] = mt[kk - (MT_N - MT_M)] ^ (y >> 1) ^ (MT_MATRIX_A if (y & 1) else 0)
    y = (mt[MT_N - 1] & MT_UPPER_MASK) | (mt[0] & MT_LOWER_MASK)
    mt[MT_N - 1] = mt[MT_M - 1] ^ (y >> 1) ^ (MT_MATRIX_A if (y & 1) else 0)


def mt_temper(y: int) -> int:
    """Standard MT19937 32-bit tempering transform."""
    y &= 0xFFFFFFFF
    y ^= y >> 11
    y ^= (y << 7) & 0x9D2C5680
    y ^= (y << 15) & 0xEFC60000
    y ^= y >> 18
    return y & 0xFFFFFFFF


def mix_entropy_seed(
    arc4_words: Sequence[int],
    gtod_pairs: Sequence[tuple[int, int]],
) -> int:
    """Mix (arc4random x3 + gettimeofday x2) entropy tuples into a 32-bit seed."""
    if len(arc4_words) != 3:
        raise ValueError(f"Expected 3 arc4random 32-bit words, got {len(arc4_words)}")
    if len(gtod_pairs) != 2:
        raise ValueError(f"Expected 2 gettimeofday (tv_sec, tv_usec) pairs, got {len(gtod_pairs)}")
    acc = 0x811C9DC5
    words = [w & 0xFFFFFFFF for w in arc4_words]
    for sec, usec in gtod_pairs:
        words.append(sec & 0xFFFFFFFF)
        words.append((sec >> 32) & 0xFFFFFFFF)
        words.append(usec & 0xFFFFFFFF)
    for idx, w in enumerate(words):
        acc ^= (w + idx * 0x9E3779B9) & 0xFFFFFFFF
        acc = (acc * MT_INIT_MULT + 1) & 0xFFFFFFFF
    return acc


def collect_system_entropy() -> tuple[tuple[int, int, int], tuple[tuple[int, int], tuple[int, int]]]:
    """Collect 3x 32-bit random words and 2x (tv_sec, tv_usec) timestamps."""
    r0, r1, r2 = struct.unpack("<3I", os.urandom(12))
    ns0 = time.time_ns()
    ns1 = time.time_ns()
    p0 = (ns0 // 1_000_000_000, (ns0 % 1_000_000_000) // 1000)
    p1 = (ns1 // 1_000_000_000, (ns1 % 1_000_000_000) // 1000)
    return (r0, r1, r2), (p0, p1)


def is_valid_movie_id(movie_id: int) -> bool:
    """Return True iff movie_id is a uint64 whose 8 big-endian bytes contain no 0x00."""
    if not isinstance(movie_id, int) or movie_id < 0 or movie_id > 0xFFFFFFFFFFFFFFFF:
        return False
    return 0 not in movie_id.to_bytes(8, "big")


class MovieIdGenerator:
    """Stateful generator implementing the per-word-twist MT19937 movieId PRNG."""

    def __init__(
        self,
        *,
        seed: int | None = None,
        arc4_words: Sequence[int] | None = None,
        gtod_pairs: Sequence[tuple[int, int]] | None = None,
        mt_state: Sequence[int] | None = None,
        mti: int = 0,
    ) -> None:
        if mt_state is not None:
            if len(mt_state) != MT_N:
                raise ValueError(f"mt_state must have {MT_N} uint32 words, got {len(mt_state)}")
            self.mt: list[int] = [w & 0xFFFFFFFF for w in mt_state]
            self.mti: int = int(mti)
            self.initial_seed: int | None = None
        elif seed is not None:
            self.initial_seed = int(seed) & 0xFFFFFFFF
            self.mt = mt_init_state(self.initial_seed)
            self.mti = int(mti)
        else:
            if arc4_words is None or gtod_pairs is None:
                sys_arc4, sys_gtod = collect_system_entropy()
                arc4_words = sys_arc4 if arc4_words is None else arc4_words
                gtod_pairs = sys_gtod if gtod_pairs is None else gtod_pairs
            self.initial_seed = mix_entropy_seed(arc4_words, gtod_pairs)
            self.mt = mt_init_state(self.initial_seed)
            self.mti = int(mti)

    def next_movie_id_with_trace(self) -> dict[str, int | str]:
        """Generate the next 64-bit movieId and return step-level execution telemetry."""
        out = bytearray(8)
        pos = 7
        twists = 0
        words = 0
        rejected = 0

        while pos >= 0:
            mt_twist(self.mt)
            twists += 1
            if self.mti >= MT_N:
                self.mti = 0
            w = mt_temper(self.mt[self.mti])
            self.mti += 1
            words += 1
            for shift in (0, 8, 16, 24):
                b = ((w >> shift) & 0xFF) ^ MOVIE_ID_XOR
                if b == 0:
                    rejected += 1
                    continue
                out[pos] = b
                pos -= 1
                if pos < 0:
                    break

        movie_id = int.from_bytes(out, "big")
        return {
            "movie_id": movie_id,
            "movie_id_hex": f"0x{movie_id:016x}",
            "twists": twists,
            "words": words,
            "rejected_zero_bytes": rejected,
            "mti_after": self.mti,
        }

    def next_movie_id(self) -> int:
        """Generate the next 64-bit movieId (8 big-endian non-zero bytes)."""
        return int(self.next_movie_id_with_trace()["movie_id"])


def generate_movie_id(
    *,
    seed: int | None = None,
    arc4_words: Sequence[int] | None = None,
    gtod_pairs: Sequence[tuple[int, int]] | None = None,
) -> int:
    """Convenience one-shot movieId generator with optional deterministic seed injection."""
    return MovieIdGenerator(seed=seed, arc4_words=arc4_words, gtod_pairs=gtod_pairs).next_movie_id()
