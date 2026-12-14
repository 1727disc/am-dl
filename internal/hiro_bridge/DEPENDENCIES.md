# Hiro bridge dependencies and remaining work

This inventory describes the experimental integration as checked in the local
working tree. A checked item means code is present, not that it has passed a
live-account test.

## Runtime dependencies

- Python 3.10 or newer, plus the vendored `vendor/hiro` package and its
  `data/*.xz` assets. The package is copied from the local Hiro checkout,
  including its local modifications; it is not a clean upstream release.
- Hiro's direct Python dependencies are `cryptography`, `httpx[http2]`,
  `loguru`, and `kotone` (vendored under `vendor/kotone`). Their declared version ranges
  are preserved in `hiro-pyproject.toml`.
- `requirements.lock` records the exact direct and transitive packages in the
  local virtual environment, including the resolved Kotone commit. It is an
  environment snapshot, not a cross-platform, hash-verified lockfile.
- Hiro lists `pycryptodome`, `truststore`, and development tools as optional;
  they are not installed in this environment or required by this proof of
  concept.
- The Go downloader and its modules remain required. `mp4ff` supplies the
  sample decryption used in the experimental Hiro path.
- Hiro is AGPL-3.0-only; its license is included as `LICENSE.hiro`. Review the
  licensing implications before distributing a combined build.

The bridge imports `hiro.cli`, `hiro.runtime`, `hiro.live`, and
`hiro.subplayback`. Those modules in turn import other Hiro modules, including
media-related modules; the bridge does not invoke Hiro's downloader. Removing
the unused code safely requires separating these imports first.

## What Hiro uses each package for

| Package | Role in Hiro | Bridge relevance |
| --- | --- | --- |
| `cryptography` | Symmetric cryptography and certificate handling, including account and device authentication. | Used by authentication and related cryptographic code; keep for the current bridge. |
| `kotone` | Device identity helpers and FairPlay request and response processing. Hiro's `spc.py` and `ckc.py` wrap its APIs. | Used by the current key request path and device setup. |
| `httpx[http2]` | HTTP transport, connection pooling, retries, and optional HTTP/2. | Used for account, dispatch, certificate, and license requests. |
| `loguru` | Structured logging and secret-redaction hooks. | Imported by Hiro's CLI and runtime; keep while using those modules. |
| `pycryptodome` | Optional accelerated AES backend in `kbsync.py`. | Not installed in the current environment. |
| `truststore` | Optional use of the operating system's certificate store. | Not installed in the current environment. |

`requirements.lock` also contains transitive dependencies installed for these
packages; Hiro does not necessarily import each one directly.

### Device identity and provisioning

Device setup uses Hiro's vendored `identity.py`, `device_cli.py`,
`device_admin.py`, `backends/port.py`, and the `auth/` package. `kotone`
provides a GUID-building helper, `cryptography` provides cryptographic and
certificate primitives, and `httpx` provides the provisioning transport;
`loguru` is imported by the CLI and runtime. These packages are installed in
the local bridge virtual environment. Python's standard library supplies the
remaining imports used by these modules.

Local offline checks passed for the vendored code: Hiro's 14 identity tests
and nine provisioning-session tests. They do not establish that a device has
been provisioned with the service or that account login works. Device setup
and login commands are in `README.md`.

## How Hiro handles multiple playlist keys

Hiro reads the selected media playlist, collects the distinct key URIs, and
requests material for each. It supplies an inline response from the dispatch
document only when there is exactly one unique key URI. Otherwise it leaves
the inline response unset for each request. The Go worker now counts playlist
key URIs and passes this choice to the bridge; real rotated-key media still
needs testing.

## Present in the proof of concept

- [x] Interactive device setup and login through the local bridge.
- [x] Go-to-Python subprocess protocol for playlist and key requests.
- [x] FairPlay audio worker can consume bridge key material when
  `AMDL_HIRO_STATE` is set; the prefetch template remains the existing local
  template.
- [x] Synthetic subprocess protocol tests and the Go test suite pass locally.

## Remaining work and verification

- [x] Device setup, login, playlist dispatch and lossless decryption were tested
  by the user for one track; the full range of cases has not been validated.
- [ ] Verify key rotation and multiple-key playlists with real media. The bridge
  now supplies inline dispatch responses only for one unique key URI, like
  Hiro; synthetic tests cover the flag but not a complete rotated-key stream.
- [ ] Test the newer lyrics and AAC-LC paths against the service. Hiro lyrics
  uses the account storefront and does not expose the separate language and
  syllable controls offered by wrapper.
- [ ] Test library browsing with the Hiro session against the service. The
  bridge obtains cached or fresh credentials, and library search retries once
  after a rejected credential response.
- [ ] Add meaningful fixture-based coverage of encrypted media, IV handling,
  malformed responses, error paths, and rotated keys. Current new tests mock
  subprocess output; they do not prove media decryption.
- [ ] Replace the bridge's use of Hiro's private runtime methods with a stable
  interface; handle session expiry, renewal, subscription prechecks, retries,
  proxy settings, timeouts, and process cancellation as appropriate.
- [ ] Reduce the vendored dependency graph if the goal is to remove Hiro's
  separate downloader source, rather than merely leave it unused.
- [ ] Verify Hiro release bundles on each supported platform. The ZIP bundles
  embed the bridge and assets; setup installs a Python runtime when necessary on supported desktop platforms. Android requires a separately installed Python
  environment. Container packaging and discovery outside the bundle directory
  remain separate work.
- [ ] Live-test the direct PlayReady music-video flow and confirm that the
  configured device meets the selected stream's requirements. A Widevine video
  has been tested by the user.
- [ ] Replace or retain wrapper functions intentionally: the existing non-Hiro
  fallbacks still reference it. Library credentials, lyrics and AAC-LC have
  Hiro paths but need live validation. Status checks are skipped in Hiro mode.
- [ ] Review account-state storage, file permissions, diagnostic redaction,
  subprocess output handling, and distribution licensing.
