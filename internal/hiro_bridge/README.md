# Experimental Hiro bridge

This is a proof of concept for using the vendored Hiro account and license code
with the downloader's FairPlay audio pipeline. The existing Go downloader still
handles media. Hiro is AGPL-3.0-only; its license is in `LICENSE.hiro`.

From the repository root, install the bridge dependencies into a local virtual
environment (or use an existing environment containing the dependencies listed
in `hiro-pyproject.toml`):

```sh
python3 -m venv internal/hiro_bridge/.venv
internal/hiro_bridge/.venv/bin/pip install 'cryptography>=41' 'httpx[http2]>=0.27' 'loguru>=0.7' 'kotone @ git+https://github.com/SyngUp/Kotone.git'
```

`requirements.lock` records the exact packages installed in the local
environment. See `DEPENDENCIES.md` for the dependency inventory and remaining
integration work.

Set up the device and log in interactively once, from the downloader directory
(source checkout):

```sh
go run . --hiro-setup
```

In a precompiled Hiro bundle, use `./amdl --hiro-setup` instead (on Windows,
`amdl.exe --hiro-setup`). Keep the `internal/hiro_bridge` directory next to the
executable and install the Python environment as above. A system Python 3.10+
and the Python dependencies are required; the ZIP does not bundle Python.

The command prompts for your email, password and, when required, a two-factor
code. It reuses an existing device profile. Run the downloader normally from
the repository directory afterwards: it detects the saved session and uses
Hiro automatically for FairPlay audio. Re-run setup if the session expires.
`AMDL_HIRO_STATE`, `AMDL_HIRO_PYTHON`, and `AMDL_HIRO_BRIDGE` remain optional
overrides. Passwords and keys are not passed as command-line arguments. State
files are private and should not be shared.

Library search also uses the Hiro session automatically. For example:

```sh
go run . --search library recent
```

For normal runs the bridge automatically retrieves both the developer
authorization token and media-user token from the Hiro session, reusing cached
tokens where available. Tokens are used in memory and are not written to
`config.yaml`. If the token request fails, non-library commands fall back to
available configured or public credentials; library search reports the error
and retries once with refreshed credentials when the service rejects them.
Some web-license requests also need a web-specific authorization token, which
the downloader fetches separately. Library and station flows need live testing.

One lossless track has been tested with a live account. The newer lyrics,
AAC-LC selection and multiple-key changes have offline tests but still need
live testing. Hiro's lyrics API returns the account storefront's TTML and does
not currently honor the downloader's separate language or syllable options.
Music-video web playback is routed through Hiro. The Widevine video path can
use your own authorized local device credentials and send license requests
directly. Configure paths once under `general` in `config.yaml`:

```yaml
general:
  widevine-key-file: "/absolute/path/to/device-private-key.pem"
  widevine-client-id-file: "/absolute/path/to/device-client-id.bin"
```

The key must be a PKCS#1 PEM RSA private key and the client ID a serialized
binary client-identification blob. Keep both files outside the repository and
restricted to your user. Alternatively, set `AMDL_WIDEVINE_KEY_FILE` and
`AMDL_WIDEVINE_CLIENT_ID_FILE`; environment values override config paths.
When Hiro is active, the Widevine video path requires both files and does not
fall back to an embedded Widevine identity. PlayReady video licenses also use
the direct exchange when Hiro is active, with the device identity currently
provided by the PlayReady library. Both direct routes have offline tests; the
PlayReady and Widevine video paths have each been exercised with one live
video, but format and device support can vary. Wrapper remains available when
Hiro is not enabled.
