# Apple Music Downloader

[English](./README.md) | [简体中文](./README-CN.md) | [Cloud Server / Proxy Setup](./PROXY-SETUP.md)

> **Original script by Sorrow.** Modified with fixes and improvements.

This command-line tool downloads albums, songs, playlists, stations and music videos from Apple Music, preserves or embeds metadata and lyrics, and supports ALAC, AAC and Dolby Atmos. Use it only with content you are entitled to access and in accordance with Apple's terms and applicable law.

## Hiro branch

This branch includes an experimental integration of [Hiro](https://github.com/SyngUp/Hiro).
From a source checkout or Hiro release bundle, it can use an interactive Hiro login instead of a
running wrapper for the supported audio and video paths. It caches account
state locally; never commit or share that state or device credentials.

From a source checkout, run `go run . --hiro-setup` once. The command creates
its Python environment and installs its dependencies automatically, then prompts
for your Apple account and any required two-factor code. After setup, run the
downloader as usual.

### Hiro precompiled release

Download the executable for your platform from the [releases page](https://github.com/1727disc/am-dl/releases).
Intel Mac users should choose `amdl_darwin_amd64`. The first download or search
in an interactive terminal starts setup automatically; alternatively run:

```bash
./amdl_darwin_amd64 --hiro-setup
```

On Windows, run the downloaded `.exe` with `--hiro-setup`. The executable embeds
the bridge, creates a private Python environment, and downloads its dependencies.
When Python is absent, it downloads and verifies a Python runtime for macOS,
Windows, and glibc Linux on x86-64 or ARM64. Internet access is required.
Android requires a compatible Python installation; some platforms may require
additional system tools to build Python packages. Setup prompts for your own
account credentials and any required two-factor code locally. It saves the
session under the user's configuration directory (`~/Library/Application Support/am-dl/hiro/state`
on macOS). Never share that directory or your device credentials.

See the [bridge setup guide](internal/hiro_bridge/README.md) for music-video
device configuration and current limitations. Optional ZIP bundles include the
executable and source files. Hiro releases do not currently support in-app
updates; download a newer executable to update. The Docker instructions below
describe the wrapper-based setup.

## Contents

- [Features](#features)
- [Supported formats](#supported-formats)
- [Requirements](#requirements)
- [Quick Start](#quick-start)
- [Docker](#docker)
- [Configuration](#configuration)
- [Usage](#usage)
- [Upgrade](#upgrade)
- [For Developers](#for-developers)
- [Get media-user-token](#get-media-user-token)
- [Lyrics options](#lyrics-options)
- [Asset downloads](#artist-and-release-asset-downloads)
- [Credits](#credits)

## Features

1. Inline cover art and LRC/TTML lyrics.
2. Word-by-word, line-by-line, and unsynchronized lyrics.
3. Artist, album, and playlist asset downloads.
4. Streaming download and decryption for large files.
5. Music-video downloads using in-process mp4ff decryption.
6. Interactive search and track selection.

## Supported formats

| Format | Description | Requires subscription |
|---|---|---|
| `alac` | `audio-alac-stereo` | Yes |
| `ec3` | `audio-atmos` / `audio-ec3` | Yes |
| `aac` | `audio-stereo` | Yes |
| `aac-lc` | `audio-stereo` | Yes |
| `aac-binaural` | `audio-stereo-binaural` | Yes |
| `aac-downmix` | `audio-stereo-downmix` | Yes |
| `MV` | Music video | Yes |

Stations require a valid `media-user-token` from an active subscription.

## Requirements

Install and prepare these before running the downloader:

1. **Playback backend**: Set up the [Hiro bridge](internal/hiro_bridge/README.md), or use [wrapper-lite](https://github.com/1727disc/wrapper/tree/development) and configure its `lite-server` endpoint.
2. **ffmpeg** (Optional): Required only for post-download conversion, animated artwork, or `ffmpeg`-dependent features. See [ffmpeg.org](https://ffmpeg.org/).

3. **Go 1.23.1 or newer**: [go.dev/dl](https://go.dev/dl/) (required when building from source).

## Quick Start

> For Hiro mode, download a platform ZIP as described in [Hiro precompiled release](#hiro-precompiled-release). To build from source, see [For Developers](#for-developers).

Download the precompiled binary for your operating system and architecture from the [latest GitHub Releases](https://github.com/1727disc/am-dl/releases/latest):

| Platform | Architecture | Precompiled Binary |
|---|---|---|
| **Windows** | x86_64 (64-bit) | `amdl_windows_amd64.exe` |
| **Windows** | ARM64 | `amdl_windows_arm64.exe` |
| **macOS** | Apple Silicon (M1/M2/M3/M4) | `amdl_darwin_arm64` |
| **macOS** | Intel (x86_64) | `amdl_darwin_amd64` |
| **Linux** | x86_64 (amd64) | `amdl_linux_amd64` |
| **Linux** | ARM64 (aarch64) | `amdl_linux_arm64` |
| **Android (Termux)** | ARM64 (aarch64) | `amdl_android_arm64` |

---

### Windows (PowerShell)

1. Open PowerShell and run the following command to download the executable:

```powershell
# Download precompiled binary (example for 64-bit Windows)
Invoke-WebRequest -Uri "https://github.com/1727disc/am-dl/releases/latest/download/amdl_windows_amd64.exe" -OutFile "amdl.exe"
```

2. Run `amdl.exe` once to automatically generate the default `config.yaml`:

```powershell
.\amdl.exe
```

3. Open and edit `config.yaml` to set your `lite-server` address and destination paths.
4. Test running the downloader:

```powershell
.\amdl.exe --help
```

Example:

```powershell
.\amdl.exe "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### macOS

1. Download the precompiled binary:

```bash
# For Apple Silicon (M-series):
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_darwin_arm64

# For Intel Macs:
# curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_darwin_amd64

# Grant execution permission
chmod +x amdl
```

> **Tip (macOS Gatekeeper)**: If macOS blocks running `amdl` because it is from an unidentified developer, remove the quarantine attribute:
> ```bash
> xattr -d com.apple.quarantine amdl
> ```

2. Run `amdl` once to automatically generate the default `config.yaml`:

```bash
./amdl
```

3. Edit `config.yaml` with your settings.
4. Run the downloader:

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### Linux

1. Download the precompiled binary:

```bash
# For x86_64 / amd64:
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_linux_amd64

# For ARM64:
# curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_linux_arm64

# Grant execution permission
chmod +x amdl
```

2. Run `amdl` once to automatically generate the default `config.yaml`:

```bash
./amdl
```

3. Edit `config.yaml` with your settings.
4. Run the downloader:

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### Android (Termux)

Install Termux from [F-Droid](https://f-droid.org/en/packages/com.termux/) or the [official GitHub releases](https://github.com/termux/termux-app/releases) (do not use the obsolete Play Store version).

1. Update packages and install curl (and optionally ffmpeg):

```bash
pkg update && pkg upgrade
pkg install -y curl ffmpeg
```

2. Grant access to shared Android storage (creates `~/storage/shared`):

```bash
termux-setup-storage
```

3. Download precompiled binary:

```bash
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_android_arm64
chmod +x amdl
```

4. Run `amdl` once to automatically generate the default `config.yaml`:

```bash
./amdl
```

5. Edit `config.yaml`. To save downloads into Android's shared Music directory, point the paths in `config.yaml` to the shared mount:

```yaml
paths:
  alac: "/sdcard/Music/amdl"
  surround: "/sdcard/Music/amdl-surround"
  aac: "/sdcard/Music/amdl-aac"
  mv: "/sdcard/Music/amdl-mv"
```

6. Run:

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

> **Tips for Termux**:
> - For long downloads, prevent Android from sleeping with `termux-wake-lock` (release with `termux-wake-unlock` when done).
> - If wrapper-lite runs on another device on your network, point `lite-server` to that device's LAN IP, not `127.0.0.1`.
> - These instructions target current Android arm64 Termux environments; 32-bit Android is not a documented target.
> - If self-update on an older version fails with `lookup api.github.com on [::1]:53 ... connection refused`, re-download the binary once as in step 3; later versions update normally.

## Docker

After a successful release, a multi-arch image (`linux/amd64`, `linux/arm64`, ffmpeg included) is published to GHCR at `ghcr.io/1727disc/am-dl`. Tags: `latest`, `<major>.<minor>`, and the exact version (prereleases only get the exact version).

`/data` is the working directory inside the container: `config.yaml` is created there on first run and all download folders (`AM-Lossless`, ...) end up there too.

### Docker Compose

wrapper-lite is not part of this image or compose file; run it separately (see [Requirements](#requirements)). By default the container looks for it on the Docker host at port `12340`.

```bash
cp .env.example .env              # set AMDL_LITE_SERVER if wrapper-lite is elsewhere; set PUID / PGID
mkdir -p data                     # keep it user-owned instead of root-owned
docker compose run --rm amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
docker compose run --rm amdl --atmos --select "https://music.apple.com/..."
```

Downloads and `config.yaml` appear in `./data`.

> wrapper-lite listens on `127.0.0.1` by default, which a container cannot reach. Start it with `--host 0.0.0.0` (and keep the port firewalled) or point `AMDL_LITE_SERVER` at an address it does listen on.

### Standalone image

If wrapper-lite already runs somewhere else:

```bash
docker run --rm -it --user "$(id -u):$(id -g)" \
  -v "$PWD/data:/data" \
  -e AMDL_LITE_SERVER=http://192.168.1.10:12340 \
  ghcr.io/1727disc/am-dl:latest \
  "https://music.apple.com/us/album/..."
```

- `AMDL_LITE_SERVER` overrides `lite-server` from `config.yaml` (the default `127.0.0.1` is the container itself). An explicit `--lite-server` flag still takes precedence.
- Keep `-it` when you use `--select`, search, or anything else that prompts.
- Update by pulling a newer image. `--update` would only modify the container's own filesystem.
- To build locally: `docker build -t amdl .`

## Configuration

When `amdl` is run for the first time without an existing configuration file, it automatically creates `config.yaml` in the current directory from an embedded default template.

At minimum, review and set:

```yaml
general:
  # wrapper-lite HTTP API endpoint.
  lite-server: "http://127.0.0.1:12340"

  # Required for stations. See "Get media-user-token" below.
  media-user-token: "your-media-user-token"

# Destination folders. Relative paths are resolved from the working directory.
paths:
  alac: "AM-Lossless"
  surround: "AM-Surround"
  aac: "AM-AAC"
  mv: "AM-MV"
```

If wrapper-lite runs on another machine or container, replace `127.0.0.1` with that host's reachable LAN or public address.

Surround downloads use `paths.surround` with subfolders for `Dolby Atmos`, `Dolby Audio`, `Binaural`, and `Downmix`. Use `--atmos` for Atmos, `--dolby-audio` for AC-3, or `--aac --aac-type aac-binaural` / `aac-downmix` for the AAC spatial profiles. The folder reflects the requested mode; an Atmos download may include an AC-3 fallback. Replace the old `paths.atmos` setting with `paths.surround` in existing configurations.

## Usage

Before downloading, set up the Hiro bridge or start wrapper-lite and configure
`lite-server`. See [Hiro branch](#hiro-branch) for the source-checkout setup.

### Album

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

On Windows:

```powershell
.\amdl.exe "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

### Single song

```bash
./amdl "https://music.apple.com/us/album/never-gonna-give-you-up-2022-remaster/1624945511?i=1624945512"
./amdl "https://music.apple.com/us/song/you-move-me-2022-remaster/1624945520"
```

### Artist albums

```bash
./amdl --all-album "https://music.apple.com/us/artist/taylor-swift/159260351"
```

### Playlist

```bash
./amdl "https://music.apple.com/us/playlist/taylor-swift-essentials/pl.3950454ced8c45a3b0cc693c2a7db97b"
```

### Interactive selection

```bash
./amdl --select "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

Enter track numbers separated by spaces.

### Interactive search

Use `--get-url` to print an Apple Music link without downloading. Add `full`
to include the tracks of an album or playlist, or an artist's releases grouped
by Apple's available categories. An album link with `?i=` prints only that song.

```bash
./amdl --get-url "https://music.apple.com/us/album/example/123456789"
./amdl --get-url full "https://music.apple.com/us/artist/example/123456789"
./amdl --get-url full --search album "album name"
./amdl --get-url full --search playlist "playlist name"
```

```bash
./amdl --search "never gonna give you up"
./amdl --search album "never gonna give you up"
./amdl --search song "you move me"
./amdl --search artist "taylor swift"
./amdl --search video "you move me"
./amdl --search playlist "Taylor Swift Essentials"
./amdl --search label "SM Entertainment"
./amdl --search library
./amdl --search library recent
./amdl --search library playlist "Favorites"
./amdl --search library song "you move me"
./amdl --search library album "Thriller"
```

Library search requires a media user token. Set the `WLITE_PWD` environment
variable to the password configured on a compatible wrapper to fetch the current tokens
automatically, or set `general.media-user-token` manually. The wrapper password
and tokens travel in plaintext over HTTP; use loopback or a protected tunnel
for a remote wrapper. Recently added items can be
filtered by adding a query after `recent`. Private library songs and collections
can contain uploaded files and catalog songs. Uploaded files are saved in their
available source format in the AAC output folder, without conversion; the
quality selector applies to catalog songs. Catalog songs in private collections
use their normal album download paths. Uploaded files retain their existing
metadata; playlist-specific tagging, playlist files and extra assets are not
yet generated for private collections.
Label results let you browse pages of Top Releases or Latest Releases and select an album to download. To save label information in an experimental label folder, enable these settings:

```yaml
paths:
  label-folders: true
metadata:
  extras:
    save-label-extras: true
```

Albums remain in their normal artist folders. Label extras save `image.png`, `banner.png`, and `about.txt` under `<quality>/Label/<label> [ID]`, or under the artist’s `label-extra/<label> [ID]` when label folders are disabled. With symlinking enabled, label files are stored once in Master and linked into the selected location.


Without a type, search shows supported top results together. Scroll down to browse paged results by type, or specify a type in the command.

### Dolby Atmos

```bash
./amdl --atmos "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### AAC

```bash
./amdl --aac "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### Show quality information

```bash
./amdl --debug "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### Common options

```text
--alac-max <sample-rate>
--atmos-max <bitrate>
--aac-type <aac|aac-lc|aac-binaural|aac-downmix>
--mv-max <resolution>
--mv-audio-type <atmos|ac3|aac>
--lite-server <wrapper-lite-url>
```

## Get media-user-token

`media-user-token` is required for stations.

1. Open [Apple Music](https://music.apple.com) and sign in.
2. Open browser developer tools with `F12`.
3. Go to `Application` > `Storage` > `Cookies` > `https://music.apple.com`.
4. Find the cookie named `media-user-token` and copy its value.
5. Paste it into `general.media-user-token` in `config.yaml`.
6. Restart the downloader.

## Lyrics options

Use `--lyric` with a song, album, playlist, artist, or supported station URL to save lyrics without downloading audio, videos, or artwork:

```bash
./amdl --lyric "https://music.apple.com/us/album/example/1234567890"
```

Lyrics use the configured format and options even when `metadata.lyrics.save-file` is `false`. Existing lyric files are skipped. Music videos and streaming stations without individual song tracks are skipped. Quality placeholders in paths are empty in lyrics-only mode.

Configure lyrics settings under `metadata.lyrics` in `config.yaml`:

```yaml
metadata:
  lyrics:
    save-file: false                      # Save lyrics file to disk
    embed: true                           # Embed lyrics directly into audio container tags
    type: "lyrics"                        # Lyrics type: "lyrics" (standard line-by-line) "syllable-lyrics" (word-by-word), or "plain" (untimed)
    format: "lrc"                         # Lyrics file format: "lrc", "ttml", or untimed "txt"
    extra: ""                             # Additional options: "" (default), "translation", or "pronunciation"
```

> **Tips**:
> - Set `general.language` in `config.yaml` (e.g. `"en-US"`, `"zh-Hans-CN"`, `"ja"`) to control the target language for translated lyrics.
> - `extra`: set to `"translation"` for translated lyrics or `"pronunciation"` for phonetic/romanized lyrics (when provided by Apple Music).
> - `format: "txt"` saves untimed lines in a `.txt` file and joins embedded lines with ` / `.

## Artist and release asset downloads

To fetch saved album and artist information from a different storefront or language while
keeping the normal search, playback, and lyrics settings, set these optional
overrides (an empty value uses `general.storefront` or `general.language`):

```yaml
general:
  metadata-storefront: "jp"
  metadata-language: "ja-JP"
```

Album information lists available audio traits reported by Apple before the
editorial descriptions. Use `--refresh` and select Album information to
replace an existing information file with metadata from the new settings.
If the release is unavailable in the selected metadata storefront, the downloader
falls back to the standard storefront and language.
If the requested settings return no album description or artist biography,
the downloader reports the fallback and uses the standard settings for that text
when available. Artwork continues to use the item's normal storefront.

`save-artist-extras` saves an artist's logo, color, and about section. `save-release-extras` saves album and playlist information, descriptions, and track lists in `release-extra/release-info.txt`, and embeds available song credits. Animated preview frames are saved when both `save-release-animated` and `save-release-extras` are enabled, or when both `save-artist-animated` and `save-artist-extras` are enabled. Set `metadata.extras.orientation-motion-previews` to `false` to skip the square and tall release preview frames while keeping wide and video preview frames. Artist previews are unaffected.

Configure extras settings under `metadata.extras` in `config.yaml`:

```yaml
metadata:
  extras:
    save-release-extras: true              # Save album and playlist information and embed song credits.
    save-artist-extras: true              # Save artist animated previews, logo, color, and about information.

  artwork:
    save-release-animated: true
    save-artist-animated: true
```

Symbolic linking and album versioning are experimental and disabled by default. To share artwork, lyrics, and artist and release information between codec folders, enable symbolic links and choose a Master folder:

```yaml
paths:
  symlinking: true
  master: "AM-Master"
```

New assets are saved under artist and release names in Master, with IDs to distinguish matching names. The codec folders contain links to those files. Existing files are left in place. Relative paths are resolved from the working directory. With `--save-m3u8-playlist`, separate playlists are stored in Master and linked into each output folder; their track paths are relative to that folder.

Use `amdl --refresh <URL>` to choose which content to refresh. Use the arrow keys and space bar to select Audio, Lyrics, Covers, Motion Artwork, Album information, and/or Artist information, then press Enter. Only the selected categories are refreshed. Music videos and station streams are not refreshed by this option.

Refresh also works with search. Select what to refresh, choose a search result,
and select its quality folder when prompted:

```bash
amdl --refresh --search album "album name"
amdl --refresh --search song "song name"
amdl --refresh --search playlist "playlist name"
```

To keep a separate copy when downloading an album whose folder already exists, set `paths.versioning: true`. Duplicate album folders receive a timestamp. Retries use the same folder; song-only, lyrics-only, and `--refresh` runs continue using the original folder.

## Upgrade

### Built-in Self Update (Recommended)

Upgrade to the latest release from this fork with automatic checksum verification and interactive configuration migration:

```bash
# Check and perform self-update with interactive config migration
./amdl --update

# Shorthand flag
./amdl -U

# Check for updates without downloading
./amdl --check-update

# Automated / non-interactive mode (automatically accept new option defaults)
./amdl -U -y
```

On Windows PowerShell:

```powershell
# Perform self-update
.\amdl.exe --update

# Shorthand flag
.\amdl.exe -U
```

> **Note**: Self-update automatically creates a timestamped `config.yaml.bak_...` backup and safely guides the migration of new settings without overwriting your credentials, custom paths, or comments. If a proxy is configured in `config.yaml`, the updater automatically routes through it.

### Manual Binary Update

Download the latest precompiled executable from [GitHub Releases](https://github.com/1727disc/am-dl/releases/latest) and replace your current `amdl` / `amdl.exe` binary.

> For developers building from source, see [For Developers](#for-developers).

## For Developers

If you want to contribute, modify the code, or build the downloader from source:

### Prerequisites

1. **Go 1.23.1 or newer**: [go.dev/dl](https://go.dev/dl/).
2. **Git**: [git-scm.com](https://git-scm.com/).
3. **ffmpeg**: [ffmpeg.org](https://ffmpeg.org/) (optional for audio conversion or animated artwork).

### Clone and Build

**macOS / Linux**:

```bash
git clone https://github.com/1727disc/am-dl.git
cd am-dl
cp config.yaml.example config.yaml
go build -o amdl .
./amdl --help
```

**Windows (PowerShell)**:

```powershell
git clone https://github.com/1727disc/am-dl.git
cd am-dl
copy config.yaml.example config.yaml
go build -o amdl.exe .
.\amdl.exe --help
```

### Run in Development

```bash
go run . "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

### Update Source Code

```bash
git pull
go build -o amdl .
```

On Windows (PowerShell):

```powershell
git pull
go build -o amdl.exe .
```

### Releasing

Releases are driven by the `VERSION` file. When a push to `development` carries a `VERSION` whose `v<VERSION>` tag does not exist yet, the Release workflow builds every platform and publishes a GitHub Release with that tag. To cut a release, bump `VERSION` (e.g. `0.1.0` → `0.1.1`) and push it to `development`. A version with a suffix such as `0.2.0-beta.1` is published as a pre-release.

Release binaries self-update from the repository that built them, so a fork's releases update from the fork.

## Credits

- **Sorrow** created the original script.
- **WorldObservationLog** and the contributors to [Hiro](https://github.com/SyngUp/Hiro) created the vendored authentication and playback components.
- **WorldObservationLog** created [wrapper / wrapper-lite](https://github.com/WorldObservationLog/wrapper), used as the backend decryption service.
- **Sendy McSenderson** contributed the streaming download-and-decrypt implementation.
- [go-mp4tag](https://github.com/itouakirai/go-mp4tag) writes station MP4 metadata.
- [FFmpeg](https://ffmpeg.org/) supports optional conversion and animated-artwork features.
