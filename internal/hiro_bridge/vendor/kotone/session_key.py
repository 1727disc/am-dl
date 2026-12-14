"""Pure-Python D-Function (DASk = D(R2)) and SessionKeyR1 builder.

Zero binary dependencies (no native library, no emulator, no FFI).

Recovered algebraic structure:
    H16   = SHA-1(R2 || TAIL27)[:16]
    S3    = Stage3(R2 || TAIL27)       # 47-round 16-lane S-box state machine + final-byte XOR
    Y     = AES-128-ECB-ENC(K3, H16)   # K3 statically derived by Stage 4 (AES #1A -> #1B -> #2) from C16
    DASk  = Y ^ S3
"""

from __future__ import annotations

import hashlib
import os
from typing import Any

TAIL27 = bytes.fromhex("80d35ce97a0fa845e68b34e1924700bd7e430cd9aa7f583516fbe4")
STAGE3_INIT = bytes.fromhex("0506899edfbe481c974f0add1b1872a5")
K3 = bytes.fromhex("2c272cab2d8c32fcacb3a4aa37534563")

STAGE3_SBOX: tuple[int, ...] = (
    0xFD, 0x64, 0x21, 0x0E, 0xBA, 0x8C, 0xBF, 0xD7, 0xEE, 0x79, 0x86, 0x63, 0x16, 0x2B, 0xCD, 0x7A,
    0xF5, 0x25, 0xC0, 0x14, 0xA5, 0x80, 0x52, 0x0B, 0xDC, 0xD8, 0xB7, 0x13, 0x7E, 0xC1, 0x2F, 0x2A,
    0x56, 0x04, 0x1B, 0x4C, 0xF8, 0x54, 0x2E, 0xCE, 0x3B, 0xA8, 0xE8, 0xF1, 0x03, 0x6B, 0xED, 0xFE,
    0x58, 0x37, 0x87, 0xDA, 0x93, 0xB6, 0xC9, 0x50, 0x0F, 0xA1, 0x35, 0x60, 0x66, 0x72, 0x6A, 0xDF,
    0x32, 0x94, 0x42, 0xE3, 0x78, 0xE5, 0x5F, 0xB0, 0x19, 0xD9, 0xF0, 0x15, 0x17, 0xB1, 0xEA, 0xA9,
    0x71, 0x73, 0x0D, 0x77, 0x31, 0x92, 0xCC, 0x44, 0xE2, 0xF9, 0x7C, 0x05, 0x9E, 0x97, 0x9D, 0xC8,
    0xC3, 0x06, 0x5D, 0x43, 0x5C, 0x85, 0x6F, 0xBC, 0x3D, 0xF3, 0xD2, 0xAB, 0x09, 0x00, 0x5B, 0x51,
    0x1C, 0xB8, 0x5A, 0xE4, 0x83, 0x38, 0xC2, 0xD3, 0xA7, 0x26, 0x8E, 0x70, 0xC7, 0x18, 0xCB, 0xBD,
    0x74, 0x2D, 0xBE, 0x7F, 0xEF, 0x57, 0xD1, 0x99, 0xE6, 0x6D, 0xE9, 0xD0, 0x9B, 0x40, 0xA3, 0xDD,
    0xCF, 0x90, 0x69, 0xCA, 0x48, 0xD4, 0xA6, 0xB9, 0x11, 0x8F, 0xB4, 0xAC, 0x7B, 0xD5, 0x59, 0xB2,
    0x84, 0x55, 0x67, 0x65, 0x91, 0x1E, 0x3F, 0x82, 0x1F, 0x1D, 0x07, 0x9F, 0x45, 0x8D, 0x34, 0xEB,
    0xE7, 0xC6, 0x88, 0x68, 0x36, 0x75, 0x53, 0x46, 0xAE, 0x89, 0xF7, 0x02, 0xF4, 0x41, 0x33, 0x98,
    0xC5, 0x12, 0xA4, 0xA2, 0xAD, 0x0A, 0x4D, 0x10, 0xB5, 0xFB, 0x08, 0xE0, 0x01, 0x95, 0x22, 0x3C,
    0xAF, 0x3E, 0x96, 0x29, 0x23, 0xFF, 0x49, 0xF6, 0xBB, 0xFA, 0xEC, 0x24, 0x9A, 0x0C, 0xE1, 0x20,
    0x6C, 0x61, 0x28, 0x9C, 0x2C, 0x76, 0xFC, 0xD6, 0x4E, 0xC4, 0x8B, 0xF2, 0x4F, 0x47, 0xDB, 0x4B,
    0x27, 0x4A, 0xDE, 0x30, 0x8A, 0xAA, 0x6E, 0xB3, 0x5E, 0x3A, 0xA0, 0x81, 0x39, 0x62, 0x7D, 0x1A,
)


def _aes128_ecb_encrypt(key: bytes, block: bytes) -> bytes:
    try:
        from Crypto.Cipher import AES  # type: ignore

        return AES.new(key, AES.MODE_ECB).encrypt(block)
    except ImportError:
        pass
    try:
        from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes  # type: ignore

        enc = Cipher(algorithms.AES(key), modes.ECB()).encryptor()
        return enc.update(block) + enc.finalize()
    except ImportError:
        pass
    return _pure_aes128_encrypt_block(key, block)


def _aes128_cbc_encrypt(key: bytes, iv: bytes, data: bytes) -> bytes:
    if len(data) % 16 != 0:
        raise ValueError(f"CBC plaintext length must be a multiple of 16, got {len(data)}")
    try:
        from Crypto.Cipher import AES  # type: ignore

        return AES.new(key, AES.MODE_CBC, iv).encrypt(data)
    except ImportError:
        pass
    try:
        from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes  # type: ignore

        enc = Cipher(algorithms.AES(key), modes.CBC(iv)).encryptor()
        return enc.update(data) + enc.finalize()
    except ImportError:
        pass
    out = bytearray()
    prev = iv
    for off in range(0, len(data), 16):
        blk = bytes(a ^ b for a, b in zip(data[off : off + 16], prev))
        prev = _pure_aes128_encrypt_block(key, blk)
        out.extend(prev)
    return bytes(out)


def _aes128_cbc_decrypt(key: bytes, iv: bytes, data: bytes) -> bytes:
    if len(data) % 16 != 0:
        raise ValueError(f"CBC ciphertext length must be a multiple of 16, got {len(data)}")
    try:
        from Crypto.Cipher import AES  # type: ignore

        return AES.new(key, AES.MODE_CBC, iv).decrypt(data)
    except ImportError:
        pass
    from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes  # type: ignore

    dec = Cipher(algorithms.AES(key), modes.CBC(iv)).decryptor()
    return dec.update(data) + dec.finalize()


# Minimal pure-Python AES-128 block encrypt fallback (standard FIPS-197)
_AES_SBOX = (
    0x63,0x7C,0x77,0x7B,0xF2,0x6B,0x6F,0xC5,0x30,0x01,0x67,0x2B,0xFE,0xD7,0xAB,0x76,
    0xCA,0x82,0xC9,0x7D,0xFA,0x59,0x47,0xF0,0xAD,0xD4,0xA2,0xAF,0x9C,0xA4,0x72,0xC0,
    0xB7,0xFD,0x93,0x26,0x36,0x3F,0xF7,0xCC,0x34,0xA5,0xE5,0xF1,0x71,0xD8,0x31,0x15,
    0x04,0xC7,0x23,0xC3,0x18,0x96,0x05,0x9A,0x07,0x12,0x80,0xE2,0xEB,0x27,0xB2,0x75,
    0x09,0x83,0x2C,0x1A,0x1B,0x6E,0x5A,0xA0,0x52,0x3B,0xD6,0xB3,0x29,0xE3,0x2F,0x84,
    0x53,0xD1,0x00,0xED,0x20,0xFC,0xB1,0x5B,0x6A,0xCB,0xBE,0x39,0x4A,0x4C,0x58,0xCF,
    0xD0,0xEF,0xAA,0xFB,0x43,0x4D,0x33,0x85,0x45,0xF9,0x02,0x7F,0x50,0x3C,0x9F,0xA8,
    0x51,0xA3,0x40,0x8F,0x92,0x9D,0x38,0xF5,0xBC,0xB6,0xDA,0x21,0x10,0xFF,0xF3,0xD2,
    0xCD,0x0C,0x13,0xEC,0x5F,0x97,0x44,0x17,0xC4,0xA7,0x7E,0x3D,0x64,0x5D,0x19,0x73,
    0x60,0x81,0x4F,0xDC,0x22,0x2A,0x90,0x88,0x46,0xEE,0xB8,0x14,0xDE,0x5E,0x0B,0xDB,
    0xE0,0x32,0x3A,0x0A,0x49,0x06,0x24,0x5C,0xC2,0xD3,0xAC,0x62,0x91,0x95,0xE4,0x79,
    0xE7,0xC8,0x37,0x6D,0x8D,0xD5,0x4E,0xA9,0x6C,0x56,0xF4,0xEA,0x65,0x7A,0xAE,0x08,
    0xBA,0x78,0x25,0x2E,0x1C,0xA6,0xB4,0xC6,0xE8,0xDD,0x74,0x1F,0x4B,0xBD,0x8B,0x8A,
    0x70,0x3E,0xB5,0x66,0x48,0x03,0xF6,0x0E,0x61,0x35,0x57,0xB9,0x86,0xC1,0x1D,0x9E,
    0xE1,0xF8,0x98,0x11,0x69,0xD9,0x8E,0x94,0x9B,0x1E,0x87,0xE9,0xCE,0x55,0x28,0xDF,
    0x8C,0xA1,0x89,0x0D,0xBF,0xE6,0x42,0x68,0x41,0x99,0x2D,0x0F,0xB0,0x54,0xBB,0x16,
)
_RCON = (0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1B, 0x36)


def _xtime(a: int) -> int:
    return ((a << 1) ^ 0x1B) & 0xFF if (a & 0x80) else (a << 1)


def _pure_aes128_encrypt_block(key: bytes, block: bytes) -> bytes:
    w = [list(key[i : i + 4]) for i in range(0, 16, 4)]
    for r in range(10):
        t = [_AES_SBOX[w[-1][(j + 1) % 4]] for j in range(4)]
        t[0] ^= _RCON[r]
        w.append([w[-4][j] ^ t[j] for j in range(4)])
        for _ in range(3):
            w.append([w[-4][j] ^ w[-1][j] for j in range(4)])
    rks = [[b for col in w[4 * r : 4 * r + 4] for b in col] for r in range(11)]
    s = [a ^ b for a, b in zip(block, rks[0])]
    for r in range(1, 11):
        s = [_AES_SBOX[x] for x in s]
        s = [
            s[0], s[5], s[10], s[15],
            s[4], s[9], s[14], s[3],
            s[8], s[13], s[2], s[7],
            s[12], s[1], s[6], s[11],
        ]
        if r < 10:
            for c in range(0, 16, 4):
                a0, a1, a2, a3 = s[c], s[c + 1], s[c + 2], s[c + 3]
                t = a0 ^ a1 ^ a2 ^ a3
                s[c]     ^= t ^ _xtime(a0 ^ a1)
                s[c + 1] ^= t ^ _xtime(a1 ^ a2)
                s[c + 2] ^= t ^ _xtime(a2 ^ a3)
                s[c + 3] ^= t ^ _xtime(a3 ^ a0)
        rk = rks[r]
        s = [a ^ b for a, b in zip(s, rk)]
    return bytes(s)


def stage1(r2: bytes) -> bytes:
    """Stage 1: H16 = SHA-1(R2 || TAIL27)[:16]."""
    if len(r2) != 21:
        raise ValueError(f"R2 must be 21 bytes, got {len(r2)}")
    return hashlib.sha1(r2 + TAIL27).digest()[:16]


def stage3(r2: bytes) -> bytes:
    """Stage 3: 47-round 16-lane S-box state machine over R2 || TAIL27, XORed with final byte."""
    if len(r2) != 21:
        raise ValueError(f"R2 must be 21 bytes, got {len(r2)}")
    buf48 = r2 + TAIL27
    sbox = STAGE3_SBOX
    st = list(STAGE3_INIT)
    for i in range(47):
        c = buf48[i]
        st = [sbox[x ^ c] for x in st]
    last = buf48[47]
    return bytes(x ^ last for x in st)


def stage5_aes3(h16: bytes) -> bytes:
    """Stage 5 (AES #3 with K3 derived from Stage 4): AES-128-ECB-ENC(K3, H16)."""
    if len(h16) != 16:
        raise ValueError(f"H16 must be 16 bytes, got {len(h16)}")
    return _aes128_ecb_encrypt(K3, h16)


def dfunc(r2: bytes) -> bytes:
    """Compute 16-byte DASk = D(R2) in pure Python without any binary dependency."""
    h16 = stage1(r2)
    s3 = stage3(r2)
    y = stage5_aes3(h16)
    return bytes(a ^ b for a, b in zip(y, s3))


def derive_hu_from_config(config_hex: str | None = None, serial_bytes: bytes | None = None) -> bytes:
    """Derive 20-byte HU = SHA-1(serial_or_config_bytes)."""
    if serial_bytes is not None:
        return hashlib.sha1(serial_bytes).digest()
    if config_hex is not None:
        cleaned = config_hex.strip().lower()
        if cleaned.startswith("0x"):
            cleaned = cleaned[2:]
        return hashlib.sha1(cleaned.upper().encode("ascii")).digest()
    return hashlib.sha1(b"0123456789ABCDEF").digest()


def build_session_key_r1(
    r2: bytes,
    *,
    sk: bytes | None = None,
    hu: bytes | None = None,
    r1: bytes | None = None,
    iv: bytes | None = None,
    integrity: bytes | None = None,
    rng: Any | None = None,
) -> tuple[bytes, bytes]:
    """Build valid 112-byte SessionKeyR1 and 16-byte SessionKeyR1Integrity using pure-Python D(R2).

    Layout:
        SessionKeyR1[0:16]   = IV (16 B)
        SessionKeyR1[16:112] = AES-128-CBC(DASk=dfunc(r2), IV, SK(16) || HU(20) || R1(44) || Integrity(16))
    """
    if len(r2) != 21:
        raise ValueError(f"R2 must be 21 bytes, got {len(r2)}")

    def _rand(n: int) -> bytes:
        return rng.randbytes(n) if rng is not None else os.urandom(n)

    sk_b = sk if sk is not None else _rand(16)
    hu_b = hu if hu is not None else _rand(20)
    r1_b = r1 if r1 is not None else _rand(44)
    iv_b = iv if iv is not None else _rand(16)
    int_b = integrity if integrity is not None else _rand(16)

    if len(sk_b) != 16:
        raise ValueError(f"SK must be 16 bytes, got {len(sk_b)}")
    if len(hu_b) != 20:
        raise ValueError(f"HU must be 20 bytes, got {len(hu_b)}")
    if len(r1_b) != 44:
        raise ValueError(f"R1 must be 44 bytes, got {len(r1_b)}")
    if len(iv_b) != 16:
        raise ValueError(f"IV must be 16 bytes, got {len(iv_b)}")
    if len(int_b) != 16:
        raise ValueError(f"Integrity must be 16 bytes, got {len(int_b)}")

    dask = dfunc(r2)
    pt96 = sk_b + hu_b + r1_b + int_b
    ct96 = _aes128_cbc_encrypt(dask, iv_b, pt96)
    return iv_b + ct96, int_b


def verify_session_key_r1(r2: bytes, session_key_r1: bytes, integrity: bytes) -> dict[str, Any]:
    """Decrypt SessionKeyR1[16:112] with DASk=dfunc(r2) and verify trailing 16 B == integrity."""
    if len(session_key_r1) != 112:
        raise ValueError(f"SessionKeyR1 must be 112 bytes, got {len(session_key_r1)}")
    if len(integrity) != 16:
        raise ValueError(f"SessionKeyR1Integrity must be 16 bytes, got {len(integrity)}")
    dask = dfunc(r2)
    iv = session_key_r1[:16]
    ct96 = session_key_r1[16:112]
    pt96 = _aes128_cbc_decrypt(dask, iv, ct96)
    return {
        "valid": pt96[80:96] == integrity,
        "dask_hex": dask.hex(),
        "sk_hex": pt96[0:16].hex(),
        "hu_hex": pt96[16:36].hex(),
        "r1_hex": pt96[36:80].hex(),
        "integrity_decrypted_hex": pt96[80:96].hex(),
    }
