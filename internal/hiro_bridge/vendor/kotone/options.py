"""Configurable SPC TLLV options, client presets, and offline TLLV stream alignment."""

from __future__ import annotations

from dataclasses import dataclass, replace
import os
import random
import struct
from typing import Any, ClassVar

from . import device_auth, tllv

SKR1_V3_VERSION_UUID = bytes.fromhex("6de84b4dcbe428b1c3d5a6cc0dcfaa34")
SKR1_V3_MAX_LEN = 256
SKR1_V3_STD_LEN = 96
R2_V3_MAX_LEN = 64
R2_V3_STD_LEN = 21

MACOS_PROTOCOL_VERSIONS_SUPPORTED: tuple[int, ...] = (1, 2, 4)
MACOS_DEVICE_IDENTITY_LEN = device_auth.MACOS_DEVICE_IDENTITY_LEN
MACOS_PLATFORM_EXT_LEN = 8
APPLE_SILICON_CHIP_ID_LEN = 28

SECURITY_LEVEL_AUDIO = 0x17D99D574EED567D
SECURITY_LEVEL_BASELINE = 0x32F0004966A5C4F8
SECURITY_LEVEL_MAIN = 0x4E7FD92421D588B4

CAPABILITIES_BASELINE = 0x5F
CAPABILITIES_MAIN = 0x7F

DEVICE_TYPE_ANDROID = 0x61F568A4799CEF9B
DEVICE_TYPE_MAC = 0x358C41B1EC78F599
DEVICE_TYPE_IOS = 0x8551FD5E31F479B3
DEVICE_TYPE_TV = 0xC1500767C86C1FAE
DEVICE_TYPE_WINDOWS = 0xFFFFFFFFF1832AC9

KEY_FORMAT_V1_ENCRYPTED_CK = 0x58B38165AF0E3D5A
KEY_FORMAT_EXTENDED_ALT = 0xC548FE97476B5220
KEY_FORMAT_VIDEO_EXTENDED = 0x657F8B8DA628EF83
DEFAULT_SUPPORTED_KEY_FORMATS: tuple[int, ...] = (
    KEY_FORMAT_V1_ENCRYPTED_CK,
    KEY_FORMAT_EXTENDED_ALT,
    KEY_FORMAT_VIDEO_EXTENDED,
)
MACOS_SUPPORTED_KEY_FORMATS: tuple[int, ...] = DEFAULT_SUPPORTED_KEY_FORMATS

KEY_FORMAT_V1_ENCRYPTED_CK_WINDOWS = 0xFFFFFFFFAF0E3D5A
KEY_FORMAT_EXTENDED_ALT_WINDOWS = 0x00000000476B5220
KEY_FORMAT_VIDEO_EXTENDED_WINDOWS = 0xFFFFFFFFA628EF83
WINDOWS_SUPPORTED_KEY_FORMATS: tuple[int, ...] = (
    KEY_FORMAT_V1_ENCRYPTED_CK_WINDOWS,
    KEY_FORMAT_EXTENDED_ALT_WINDOWS,
    KEY_FORMAT_VIDEO_EXTENDED_WINDOWS,
)
WINDOWS_PROTOCOL_VERSIONS_SUPPORTED: tuple[int, ...] = (1, 2, 4)

STREAMING_INDICATOR_DEFAULT = 0xABB0256A31843974
STREAMING_INDICATOR_ALT = 0xB25E8ADBEE01F4D5
STREAMING_INDICATOR_AIRPLAY = STREAMING_INDICATOR_DEFAULT
STREAMING_INDICATOR_AV_ADAPTER = STREAMING_INDICATOR_ALT
WINDOWS_EXT_CONTEXT_MAGIC = 0x87E5AC08


class _OsRandom:
    def randbytes(self, n: int) -> bytes:
        return os.urandom(n)


@dataclass(frozen=True)
class SpcTllvOptions:
    """Configurable SPC TLLV field alignment options matching reference clients."""

    _error_cls: ClassVar[type[Exception]] = ValueError

    security_level: int = SECURITY_LEVEL_MAIN
    security_level_kdl: int = 0
    capabilities_low: int = CAPABILITIES_MAIN
    capabilities_high: int = 0
    protocol_version_used: int = 1
    protocol_versions_supported: tuple[int, ...] = (1, 2)
    supported_key_formats: tuple[int, ...] | None = DEFAULT_SUPPORTED_KEY_FORMATS
    device_type: int | None = None
    device_os_version: int = 0x000F0000
    device_class: int = 1
    kext_deny_list_version: int | None = None
    streaming_indicator: int | None = None
    windows_ext_flags: int | None = None
    windows_ext_context: bytes | None = None
    ext_device_auth: bytes | None = None
    device_identity: bytes | None = None
    r2_v3: bytes | None = None
    sk_r1_v3: bytes | None = None
    macos_platform_ext: bytes | None = None
    apple_silicon_attestation: bytes | None = None
    apple_silicon_chip_id: bytes | None = None

    @classmethod
    def _raise(cls, message: str) -> Any:
        raise cls._error_cls(message)

    @classmethod
    def _require_len(cls, value: bytes, size: int, name: str) -> bytes:
        raw = bytes(value)
        if len(raw) != size:
            cls._raise(f"{name} must be {size} bytes")
        return raw

    @classmethod
    def reference_client(cls) -> "SpcTllvOptions":
        """Return default options aligned with the reference macOS/Main client profile."""
        return cls(
            security_level=SECURITY_LEVEL_MAIN,
            capabilities_low=CAPABILITIES_MAIN,
            protocol_version_used=1,
            protocol_versions_supported=(1, 2),
            supported_key_formats=DEFAULT_SUPPORTED_KEY_FORMATS,
            device_type=DEVICE_TYPE_MAC,
        )

    @classmethod
    def windows_client(cls) -> "SpcTllvOptions":
        """Return options aligned with the Windows desktop client SPC TLLV profile."""
        return cls(
            security_level=SECURITY_LEVEL_MAIN,
            security_level_kdl=0,
            capabilities_low=CAPABILITIES_MAIN,
            capabilities_high=0,
            protocol_version_used=1,
            protocol_versions_supported=WINDOWS_PROTOCOL_VERSIONS_SUPPORTED,
            supported_key_formats=WINDOWS_SUPPORTED_KEY_FORMATS,
            device_type=DEVICE_TYPE_WINDOWS,
            device_os_version=0,
            device_class=1,
            streaming_indicator=None,
            windows_ext_flags=0,
        )

    @classmethod
    def windows_v3_video(
        cls,
        *,
        protocol_version_used: int = 2,
        ext_device_auth: bytes | None = None,
        device_identity: bytes | None = None,
        r2_v3: bytes | None = None,
        sk_r1_v3: bytes | None = None,
        windows_ext_context: bytes | None = None,
    ) -> "SpcTllvOptions":
        """Return Windows Main/4K options paired with optional SPC v3 video session-key fields."""
        return replace(
            cls.windows_client(),
            protocol_version_used=int(protocol_version_used),
            ext_device_auth=ext_device_auth,
            device_identity=device_identity,
            r2_v3=r2_v3,
            sk_r1_v3=sk_r1_v3,
            windows_ext_context=windows_ext_context,
        )

    @classmethod
    def macos_client(
        cls,
        *,
        main: bool = True,
        device_os_version: int = 0x001A0703,
        kext_deny_list_version: int | None = 0,
        protocol_version_used: int = 1,
        ext_device_auth: bytes | None = None,
        device_identity: bytes | None = None,
        windows_ext_context: bytes | None = None,
        macos_platform_ext: bytes | None = None,
        apple_silicon_attestation: bytes | None = None,
        apple_silicon_chip_id: bytes | None = None,
        r2_v3: bytes | None = None,
        sk_r1_v3: bytes | None = None,
    ) -> "SpcTllvOptions":
        """Return options aligned with the macOS desktop client SPC TLLV profile."""
        return cls(
            security_level=SECURITY_LEVEL_MAIN if main else SECURITY_LEVEL_BASELINE,
            security_level_kdl=0,
            capabilities_low=CAPABILITIES_MAIN if main else CAPABILITIES_BASELINE,
            capabilities_high=0,
            protocol_version_used=int(protocol_version_used),
            protocol_versions_supported=MACOS_PROTOCOL_VERSIONS_SUPPORTED,
            supported_key_formats=MACOS_SUPPORTED_KEY_FORMATS,
            device_type=DEVICE_TYPE_MAC,
            device_os_version=int(device_os_version),
            device_class=1,
            kext_deny_list_version=kext_deny_list_version,
            streaming_indicator=None,
            windows_ext_flags=None,
            windows_ext_context=windows_ext_context,
            ext_device_auth=ext_device_auth,
            device_identity=device_identity,
            r2_v3=r2_v3,
            sk_r1_v3=sk_r1_v3,
            macos_platform_ext=macos_platform_ext,
            apple_silicon_attestation=apple_silicon_attestation,
            apple_silicon_chip_id=apple_silicon_chip_id,
        )

    @classmethod
    def macos_v3_video(
        cls,
        *,
        main: bool = True,
        device_os_version: int = 0x001A0703,
        kext_deny_list_version: int | None = 0,
        protocol_version_used: int = 2,
        ext_device_auth: bytes | None = None,
        device_identity: bytes | None = None,
        windows_ext_context: bytes | None = None,
        macos_platform_ext: bytes | None = None,
        apple_silicon_attestation: bytes | None = None,
        apple_silicon_chip_id: bytes | None = None,
        r2_v3: bytes | None = None,
        sk_r1_v3: bytes | None = None,
    ) -> "SpcTllvOptions":
        """Return macOS Main/4K options paired with optional SPC v3 video session-key fields."""
        return cls.macos_client(
            main=main,
            device_os_version=device_os_version,
            kext_deny_list_version=kext_deny_list_version,
            protocol_version_used=protocol_version_used,
            ext_device_auth=ext_device_auth,
            device_identity=device_identity,
            windows_ext_context=windows_ext_context,
            macos_platform_ext=macos_platform_ext,
            apple_silicon_attestation=apple_silicon_attestation,
            apple_silicon_chip_id=apple_silicon_chip_id,
            r2_v3=r2_v3,
            sk_r1_v3=sk_r1_v3,
        )

    @classmethod
    def baseline(cls) -> "SpcTllvOptions":
        """Return Baseline options matching legacy kotone defaults."""
        return cls(
            security_level=SECURITY_LEVEL_BASELINE,
            capabilities_low=CAPABILITIES_BASELINE,
            protocol_version_used=1,
            protocol_versions_supported=(1,),
            supported_key_formats=None,
            device_type=None,
        )

    def encode_security_level_report(self) -> bytes:
        """Encode the 20-byte SecurityLevelReport (0xb18ee16ea50f6c02) TLLV value."""
        return struct.pack(">IIQI", 1, 0, int(self.security_level), int(self.security_level_kdl))

    def encode_capabilities(self) -> bytes:
        """Encode the 16-byte Capabilities (0x9c02af3253c07fb2) TLLV value."""
        return struct.pack(">QQ", int(self.capabilities_high), int(self.capabilities_low))

    def encode_protocol_version_used(self) -> bytes:
        """Encode the 4-byte ProtocolVersionUsed (0x5d81bcbcc7f61703) TLLV value."""
        version = int(self.protocol_version_used)
        if version <= 0:
            self._raise(f"protocol_version_used must be positive (version={version})")
        return struct.pack(">I", version)

    def encode_protocol_versions_supported(self) -> bytes:
        """Encode the ProtocolVersionsSupported (0x67b8fb79ecce1a13) TLLV value."""
        if not self.protocol_versions_supported:
            self._raise("protocol_versions_supported must not be empty")
        return b"".join(struct.pack(">I", int(v)) for v in self.protocol_versions_supported)

    def encode_supported_key_formats(self) -> bytes | None:
        """Encode the SupportedKeyFormats (0x8d8e84fa6cc35eb7) TLLV value, or None if omitted."""
        if not self.supported_key_formats:
            return None
        formats = tuple(int(tag) for tag in self.supported_key_formats)
        return struct.pack(">III", 1, 0, len(formats)) + b"".join(
            struct.pack(">Q", tag) for tag in formats
        )

    def encode_device_info(self) -> bytes | None:
        """Encode the 16-byte DeviceInfo (0xd43fc6abc596aae7) TLLV value if configured."""
        if self.device_type is None:
            return None
        return struct.pack(
            ">QII",
            int(self.device_type),
            int(self.device_os_version),
            int(self.device_class),
        )

    def encode_kext_deny_list(self) -> bytes | None:
        """Encode the 4-byte KextDenyList (0x70eca6573388e329) TLLV value if configured."""
        if self.kext_deny_list_version is None:
            return None
        return struct.pack(">I", int(self.kext_deny_list_version))

    def encode_streaming_indicator(self) -> bytes | None:
        """Encode the 8-byte StreamingIndicator (0xabb0256a31843974) TLLV value if configured."""
        if self.streaming_indicator is None:
            return None
        return struct.pack(">Q", int(self.streaming_indicator))

    def encode_windows_ext_flags(self) -> bytes | None:
        """Encode the 4-byte Windows extension flags (0xcde1413eb749a58c) TLLV value if configured."""
        if self.windows_ext_flags is None:
            return None
        return struct.pack(">I", int(self.windows_ext_flags))

    @staticmethod
    def encode_windows_ext_context_value(
        value_u64: int,
        *,
        magic: int = WINDOWS_EXT_CONTEXT_MAGIC,
        reserved: int = 0,
        trailing: bytes = b"",
    ) -> bytes:
        """Encode the Windows extension context (0xc7c67fdbaf10fb7e) TLLV value."""
        tail = bytes(trailing)
        return struct.pack(">IIQI", int(magic), int(reserved), int(value_u64), len(tail)) + tail

    def encode_windows_ext_context(self) -> bytes | None:
        """Return the configured Windows extension context (0xc7c67fdbaf10fb7e) bytes if set."""
        if self.windows_ext_context is None:
            return None
        raw = bytes(self.windows_ext_context)
        if not raw:
            self._raise("windows_ext_context must not be empty when configured")
        return raw

    @classmethod
    def encode_ext_device_auth_value(cls, body: bytes, *, version: int = 2) -> bytes:
        """Encode an ExtDeviceAuthBlock (0x82c2a59e989cd817) header + body payload."""
        try:
            return device_auth.encode_ext_device_auth_value(body, version=version)
        except ValueError as error:
            raise cls._error_cls(str(error)) from error

    def encode_ext_device_auth(self) -> bytes | None:
        """Return the configured ExtDeviceAuthBlock (0x82c2a59e989cd817) bytes if set."""
        if self.ext_device_auth is None:
            return None
        raw = bytes(self.ext_device_auth)
        if not raw:
            self._raise("ext_device_auth must not be empty when configured")
        return raw

    def encode_device_identity(self) -> bytes | None:
        """Return the configured DeviceIdentity (0x94c17cd676c69b59) bytes if set."""
        if self.device_identity is None:
            return None
        raw = bytes(self.device_identity)
        if not raw:
            self._raise("device_identity must not be empty when configured")
        return raw

    @classmethod
    def encode_macos_device_identity_value(
        cls,
        platform_uuid: bytes,
        *,
        version: int = 1,
        flags: int = 0,
        os_version: int = 0,
    ) -> bytes:
        """Encode the 36-byte compact macOS DeviceIdentity (0x94c17cd676c69b59) TLLV value."""
        try:
            return device_auth.encode_macos_device_identity_value(
                platform_uuid,
                version=version,
                flags=flags,
                os_version=os_version,
            )
        except ValueError as error:
            raise cls._error_cls(str(error)) from error

    @classmethod
    def encode_macos_device_identity_from_uuid(
        cls,
        io_platform_uuid: str,
        *,
        version: int = 1,
        flags: int = 0,
        os_version: int = 0,
    ) -> bytes:
        """Parse a canonical IOPlatformUUID string and encode the 36-byte macOS DeviceIdentity value."""
        try:
            return device_auth.encode_macos_device_identity_from_uuid(
                io_platform_uuid,
                version=version,
                flags=flags,
                os_version=os_version,
            )
        except ValueError as error:
            raise cls._error_cls(str(error)) from error

    @classmethod
    def decode_macos_device_identity_value(cls, raw: bytes) -> dict[str, Any]:
        """Decode a 36-byte compact macOS DeviceIdentity (0x94c17cd676c69b59) TLLV value."""
        try:
            return device_auth.decode_macos_device_identity_value(raw)
        except ValueError as error:
            raise cls._error_cls(str(error)) from error

    def encode_macos_platform_ext(self) -> bytes | None:
        """Return the configured 8-byte macOS platform extension (0x44d4a37a8e2a749e) bytes if set."""
        if self.macos_platform_ext is None:
            return None
        return self._require_len(bytes(self.macos_platform_ext), MACOS_PLATFORM_EXT_LEN, "macos_platform_ext")

    def encode_apple_silicon_attestation(self) -> bytes | None:
        """Return the configured Apple Silicon attestation (0x43efae046d5449a5) bytes if set."""
        if self.apple_silicon_attestation is None:
            return None
        raw = bytes(self.apple_silicon_attestation)
        if not raw:
            self._raise("apple_silicon_attestation must not be empty when configured")
        return raw

    def encode_apple_silicon_chip_id(self) -> bytes | None:
        """Return the configured 28-byte Apple Silicon chip identity (0x756440e240499f70) bytes if set."""
        if self.apple_silicon_chip_id is None:
            return None
        return self._require_len(
            bytes(self.apple_silicon_chip_id),
            APPLE_SILICON_CHIP_ID_LEN,
            "apple_silicon_chip_id",
        )

    def encode_r2_v3(self) -> bytes | None:
        """Return the configured R2_v3 (0xdb30b89dcb5834b3) bytes if set."""
        if self.r2_v3 is None:
            return None
        raw = bytes(self.r2_v3)
        if not 1 <= len(raw) <= R2_V3_MAX_LEN:
            self._raise(f"r2_v3 length must be between 1 and 64 bytes (length={len(raw)})")
        return raw

    def encode_sk_r1_v3(self) -> bytes | None:
        """Return the configured SK_R1_v3 (0x697af6213858562f) bytes if set."""
        if self.sk_r1_v3 is None:
            return None
        raw = bytes(self.sk_r1_v3)
        if not 1 <= len(raw) <= SKR1_V3_MAX_LEN:
            self._raise(f"sk_r1_v3 length must be between 1 and 256 bytes (length={len(raw)})")
        return raw

    def to_overrides(self) -> dict[int, bytes]:
        """Build the tag-to-value mapping for all configured TLLV overrides."""
        overrides: dict[int, bytes] = {
            tllv.TAG_SECURITY_LEVEL_REPORT: self.encode_security_level_report(),
            tllv.TAG_CLIENT_CAPABILITIES: self.encode_capabilities(),
            tllv.TAG_PROTOCOL_VERSION_USED: self.encode_protocol_version_used(),
            tllv.TAG_PROTOCOL_VERSIONS_SUPPORTED: self.encode_protocol_versions_supported(),
        }
        dev_info = self.encode_device_info()
        if dev_info is not None:
            overrides[tllv.TAG_DEVICE_INFO] = dev_info
        streaming = self.encode_streaming_indicator()
        if streaming is not None:
            overrides[tllv.TAG_STREAMING_INDICATOR] = streaming
        ext_auth = self.encode_ext_device_auth()
        if ext_auth is not None:
            overrides[tllv.TAG_EXT_DEVICE_AUTH_BLOCK] = ext_auth
        return overrides

    def to_insertions(self) -> dict[int, list[tuple[int, bytes]]]:
        """Build optional TLLV blocks inserted after anchor tags when absent from base stream."""
        insertions: dict[int, list[tuple[int, bytes]]] = {}
        skf = self.encode_supported_key_formats()
        if skf is not None:
            insertions.setdefault(tllv.TAG_SECURITY_LEVEL_REPORT, []).append(
                (tllv.TAG_SUPPORTED_KEY_FORMATS, skf)
            )
        ext_ctx = self.encode_windows_ext_context()
        if ext_ctx is not None:
            insertions.setdefault(tllv.TAG_OFFLINE_SYNC, []).append(
                (tllv.TAG_WINDOWS_EXT_CONTEXT, ext_ctx)
            )
        dev_id = self.encode_device_identity()
        if dev_id is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_DEVICE_IDENTITY, dev_id))
        kdl = self.encode_kext_deny_list()
        if kdl is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_KEXT_DENY_LIST, kdl))
        ext_flags = self.encode_windows_ext_flags()
        if ext_flags is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_WINDOWS_EXT_FLAGS, ext_flags))
        mac_ext = self.encode_macos_platform_ext()
        if mac_ext is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_MACOS_PLATFORM_EXT, mac_ext))
        as_attest = self.encode_apple_silicon_attestation()
        if as_attest is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_APPLE_SILICON_ATTESTATION, as_attest))
        as_chip = self.encode_apple_silicon_chip_id()
        if as_chip is not None:
            insertions.setdefault(tllv.TAG_DEVICE_INFO, []).append((tllv.TAG_APPLE_SILICON_CHIP_ID, as_chip))
        r2_v3 = self.encode_r2_v3()
        if r2_v3 is not None:
            insertions.setdefault(tllv.TAG_R2, []).append((tllv.TAG_R2_V3, r2_v3))
        sk_r1_v3 = self.encode_sk_r1_v3()
        if sk_r1_v3 is not None:
            insertions.setdefault(tllv.TAG_R2, []).append((tllv.TAG_SKR1_V3, sk_r1_v3))
        return insertions

    def describe(self) -> dict[str, Any]:
        """Return a non-secret summary dictionary of the configured TLLV alignment fields."""
        return {
            "security_level": hex(int(self.security_level)),
            "capabilities": hex((int(self.capabilities_high) << 64) | int(self.capabilities_low)),
            "protocol_version_used": int(self.protocol_version_used),
            "protocol_versions_supported": [int(v) for v in self.protocol_versions_supported],
            "supported_key_formats": (
                [hex(int(tag)) for tag in self.supported_key_formats]
                if self.supported_key_formats
                else None
            ),
            "device_type": hex(int(self.device_type)) if self.device_type is not None else None,
            "device_os_version": hex(int(self.device_os_version)) if self.device_type is not None else None,
            "device_class": int(self.device_class) if self.device_type is not None else None,
            "kext_deny_list_version": self.kext_deny_list_version,
            "streaming_indicator": (
                hex(int(self.streaming_indicator)) if self.streaming_indicator is not None else None
            ),
            "windows_ext_flags": (
                hex(int(self.windows_ext_flags)) if self.windows_ext_flags is not None else None
            ),
            "windows_ext_context_len": (
                len(self.windows_ext_context) if self.windows_ext_context is not None else None
            ),
            "ext_device_auth_len": (
                len(self.ext_device_auth) if self.ext_device_auth is not None else None
            ),
            "device_identity_len": (
                len(self.device_identity) if self.device_identity is not None else None
            ),
            "r2_v3_len": len(self.r2_v3) if self.r2_v3 is not None else None,
            "sk_r1_v3_len": len(self.sk_r1_v3) if self.sk_r1_v3 is not None else None,
            "macos_platform_ext_len": (
                len(self.macos_platform_ext) if self.macos_platform_ext is not None else None
            ),
            "apple_silicon_attestation_len": (
                len(self.apple_silicon_attestation)
                if self.apple_silicon_attestation is not None
                else None
            ),
            "apple_silicon_chip_id_len": (
                len(self.apple_silicon_chip_id) if self.apple_silicon_chip_id is not None else None
            ),
        }


def transform_tllv_stream(
    plaintext_tllv: bytes,
    *,
    options: SpcTllvOptions,
    seed: int | None = None,
) -> bytes:
    """Rewrite a plaintext TLLV stream by applying ``options`` overrides and insertions."""
    blocks = tllv.parse_tllv_stream(bytes(plaintext_tllv))
    rng: Any = random.Random(int(seed) ^ 0x13572468) if seed is not None else _OsRandom()
    overrides = options.to_overrides()
    insertions = options.to_insertions()

    out = bytearray()
    seen: set[int] = set()
    for block in blocks:
        tag = int(block["tag"])
        seen.add(tag)
        if tag in overrides:
            out.extend(tllv.pack_tllv_block(tag, overrides[tag], rng, min_total=int(block["total"])))
        else:
            out.extend(
                struct.pack(">QII", tag, int(block["total"]), int(block["vlen"]))
                + bytes(block["value"])
                + bytes(block["pad"])
            )
        if tag in insertions:
            for insert_tag, insert_value in insertions[tag]:
                if insert_tag not in seen:
                    out.extend(tllv.pack_tllv_block(insert_tag, insert_value, rng))
                    seen.add(insert_tag)
    for tag, value in overrides.items():
        if tag not in seen:
            out.extend(tllv.pack_tllv_block(tag, value, rng))
            seen.add(tag)
    for entries in insertions.values():
        for insert_tag, insert_value in entries:
            if insert_tag not in seen:
                out.extend(tllv.pack_tllv_block(insert_tag, insert_value, rng))
                seen.add(insert_tag)
    return bytes(out)
