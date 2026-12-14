# Apple Music ALAC / 杜比全景声下载器

[English](./README.md) | [简体中文](./README-CN.md) | [云服务器 / 代理配置](./PROXY-SETUP.md)

> **原脚本由 Sorrow 编写。** 本仓库已修改并包含修复与改进。

这是一个命令行工具，可从 Apple Music 下载专辑、单曲、播放列表、电台和音乐视频，支持 ALAC、AAC 和杜比全景声，并能保留或嵌入元数据与歌词。请仅用于你有权访问的内容，并遵守 Apple 条款和适用法律。

## 目录

- [功能特性](#功能特性)
- [支持的格式](#支持的格式)
- [前置要求](#前置要求)
- [快速开始](#快速开始)
- [Docker](#docker)
- [配置](#配置)
- [使用方法](#使用方法)
- [升级](#升级)
- [开发者指南](#开发者指南)
- [获取 media-user-token](#获取-media-user-token)
- [歌词设置](#歌词设置)
- [歌手、专辑和播放列表素材下载](#歌手专辑和播放列表素材下载)
- [致谢](#致谢)

## 功能特性

1. 内嵌封面和 LRC 歌词。
2. 逐词歌词和未同步歌词。
3. 歌手全部专辑下载。
4. 大文件流式下载和解密。
5. 音乐视频下载，使用进程内 mp4ff 解密。
6. 交互式搜索和曲目选择。
7. 歌手、专辑和播放列表素材下载。

## 支持的格式

| 格式 | 描述 | 需要订阅 |
|---|---|---|
| `alac` | `audio-alac-stereo` | 是 |
| `ec3` | `audio-atmos` / `audio-ec3` | 是 |
| `aac` | `audio-stereo` | 是 |
| `aac-lc` | `audio-stereo` | 是 |
| `aac-binaural` | `audio-stereo-binaural` | 是 |
| `aac-downmix` | `audio-stereo-downmix` | 是 |
| `MV` | 音乐视频 | 是 |

下载电台需要来自有效订阅的 `media-user-token`。

## 前置要求

运行前必须准备：

1. **wrapper-lite**：[github.com/1727disc/wrapper/tree/development](https://github.com/1727disc/wrapper/tree/development)。必需的后端解密服务。必须先启动它，并在 `lite-server` 中写入其 HTTP 地址，例如 `http://127.0.0.1:12340`。
2. **ffmpeg**（可选）：仅在后下载转换、动态封面或依赖 ffmpeg 的功能中需要。见 [ffmpeg.org](https://ffmpeg.org/)。

3. **Go 1.23.1 或更新版本**：[go.dev/dl](https://go.dev/dl/)（从源码构建时需要）。

## 快速开始

> 此分支首次成功发布后，预编译下载文件才会可用。从源码构建请参阅[开发者指南](#开发者指南)。

从 [最新 GitHub Releases](https://github.com/1727disc/am-dl/releases/latest) 下载适合你系统和架构的预编译二进制文件：

| 系统平台 | 硬件架构 | 预编译二进制文件名 |
|---|---|---|
| **Windows** | x86_64 (64位) | `amdl_windows_amd64.exe` |
| **Windows** | ARM64 | `amdl_windows_arm64.exe` |
| **macOS** | Apple Silicon (M1/M2/M3/M4) | `amdl_darwin_arm64` |
| **macOS** | Intel (x86_64) | `amdl_darwin_amd64` |
| **Linux** | x86_64 (amd64) | `amdl_linux_amd64` |
| **Linux** | ARM64 (aarch64) | `amdl_linux_arm64` |
| **Android (Termux)** | ARM64 (aarch64) | `amdl_android_arm64` |

---

### Windows (PowerShell)

1. 打开 PowerShell 终端，执行以下命令下载程序：

```powershell
# 下载预编译二进制（以 64 位 Windows 为例）
Invoke-WebRequest -Uri "https://github.com/1727disc/am-dl/releases/latest/download/amdl_windows_amd64.exe" -OutFile "amdl.exe"
```

2. 首次运行 `amdl.exe`，程序将自动在当前目录下生成默认的 `config.yaml`：

```powershell
.\amdl.exe
```

3. 用文本编辑器打开生成的 `config.yaml`，按需配置 `lite-server` 地址与保存路径。
4. 运行测试：

```powershell
.\amdl.exe --help
```

下载示例：

```powershell
.\amdl.exe "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### macOS

1. 下载预编译二进制：

```bash
# Apple Silicon 芯片（M 系列）：
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_darwin_arm64

# Intel 芯片：
# curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_darwin_amd64

# 赋予执行权限
chmod +x amdl
```

> **macOS Gatekeeper 提示**：如果系统提示“无法打开，因为无法验证开发者”，请在终端执行以下命令移除隔离属性：
> ```bash
> xattr -d com.apple.quarantine amdl
> ```

2. 首次运行 `amdl`，程序将自动生成默认的 `config.yaml`：

```bash
./amdl
```

3. 编辑 `config.yaml` 填写你的配置。
4. 运行测试：

```bash
./amdl --help
```

下载示例：

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### Linux

1. 下载预编译二进制：

```bash
# x86_64 / amd64 架构：
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_linux_amd64

# ARM64 架构：
# curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_linux_arm64

# 赋予执行权限
chmod +x amdl
```

2. 首次运行 `amdl`，程序将自动生成默认的 `config.yaml`：

```bash
./amdl
```

3. 编辑 `config.yaml` 填写你的配置。
4. 运行测试：

```bash
./amdl --help
```

下载示例：

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

---

### Android / Termux

请从 [F-Droid](https://f-droid.org/en/packages/com.termux/) 或 [官方 GitHub Releases](https://github.com/termux/termux-app/releases) 安装 Termux（切勿使用 Google Play 商店的旧版）。

1. 更新软件包并安装 curl（ffmpeg 可选，用于格式转换或动态封面）：

```bash
pkg update && pkg upgrade
pkg install -y curl ffmpeg
```

2. 授权访问 Android 存储空间（同意权限后将创建 `~/storage/shared`）：

```bash
termux-setup-storage
```

3. 下载预编译二进制：

```bash
curl -L -o amdl https://github.com/1727disc/am-dl/releases/latest/download/amdl_android_arm64
chmod +x amdl
```

4. 首次运行 `amdl`，程序将自动生成默认的 `config.yaml`：

```bash
./amdl
```

5. 编辑 `config.yaml`。若希望将音乐直接下载到系统音乐目录，可将配置中的路径设置为共享存储路径：

```yaml
paths:
  alac: "/sdcard/Music/amdl"
  surround: "/sdcard/Music/amdl-surround"
  aac: "/sdcard/Music/amdl-aac"
  mv: "/sdcard/Music/amdl-mv"
```

6. 正常下载：

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

> **Termux 使用提示**：
> - 长时间或后台批量下载前，建议使用 `termux-wake-lock` 防止系统休眠，下载完成后执行 `termux-wake-unlock` 释放。
> - 如果 wrapper-lite 运行在局域网内其他设备上，`lite-server` 需填写该设备的局域网 IP，不能填写 `127.0.0.1`。
> - 本说明面向 Android arm64 环境；32 位 Android 不在文档支持范围内。
> - 旧版本自更新若报错 `lookup api.github.com on [::1]:53 ... connection refused`，请按第 3 步重新下载一次，此后即可正常自更新。

## Docker

成功发布 Release 后会向 GHCR 推送多架构镜像（`linux/amd64`、`linux/arm64`，已内置 ffmpeg）：`ghcr.io/1727disc/am-dl`。标签：`latest`、`<主>.<次>` 以及精确版本号（预发布版本只有精确版本号标签）。

容器内的工作目录是 `/data`：首次运行会在此生成 `config.yaml`，所有下载目录（`AM-Lossless` 等）也在这里。

### Docker Compose

wrapper-lite 不包含在镜像和 compose 文件中，需要单独运行（见 [前置要求](#前置要求)）。容器默认访问 Docker 宿主机的 `12340` 端口。

```bash
cp .env.example .env              # wrapper-lite 不在本机时设置 AMDL_LITE_SERVER；设置 PUID / PGID
mkdir -p data                     # 提前创建，避免被 Docker 创建成 root 所有
docker compose run --rm amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
docker compose run --rm amdl --atmos --select "https://music.apple.com/..."
```

下载文件和 `config.yaml` 位于 `./data`。

> wrapper-lite 默认只监听 `127.0.0.1`，容器无法访问。请用 `--host 0.0.0.0` 启动它（并用防火墙限制该端口），或把 `AMDL_LITE_SERVER` 指向它实际监听的地址。

### 单独使用镜像

如果 wrapper-lite 已在别处运行：

```bash
docker run --rm -it --user "$(id -u):$(id -g)" \
  -v "$PWD/data:/data" \
  -e AMDL_LITE_SERVER=http://192.168.1.10:12340 \
  ghcr.io/1727disc/am-dl:latest \
  "https://music.apple.com/us/album/..."
```

- `AMDL_LITE_SERVER` 会覆盖 `config.yaml` 中的 `lite-server`（默认的 `127.0.0.1` 指向容器自身）；显式传入的 `--lite-server` 优先级更高。
- 使用 `--select`、搜索等需要交互输入的功能时请保留 `-it`。
- 升级请直接拉取新镜像；`--update` 只会修改容器自身的文件系统。
- 本地构建：`docker build -t amdl .`

## 配置

首次运行 `amdl` 时，如果当前目录下不存在配置文件，程序将自动从内置默认模板生成 `config.yaml`。

至少检查并设置：

```yaml
general:
  # wrapper-lite HTTP API 地址。
  lite-server: "http://127.0.0.1:12340"

  # 下载电台必需，见下文“获取 media-user-token”。
  media-user-token: "your-media-user-token"

# 保存目录。相对路径从运行目录解析。
paths:
  alac: "AM-Lossless"
  surround: "AM-Surround"
  aac: "AM-AAC"
  mv: "AM-MV"
```

如果 wrapper-lite 运行在其他机器或容器中，把 `127.0.0.1` 换成该主机的局域网地址或公网可达地址。

环绕音频使用 `paths.surround`，并按请求格式保存到 `Atmos`、`Dolby Audio`、`Binaural` 或 `Downmix` 子文件夹。Atmos 下载可能包含 AC-3 回退音轨。现有配置应将 `paths.atmos` 改为 `paths.surround`。

## 使用方法

执行任何命令前确认：

1. wrapper-lite 正在运行。
2. `config.yaml` 存在，并且 `lite-server` 正确。

### 专辑

```bash
./amdl "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

Windows PowerShell：

```powershell
.\amdl.exe "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

### 单曲

```bash
./amdl "https://music.apple.com/us/album/never-gonna-give-you-up-2022-remaster/1624945511?i=1624945512"
./amdl "https://music.apple.com/us/song/you-move-me-2022-remaster/1624945520"
```

### 歌手全部专辑

```bash
./amdl --all-album "https://music.apple.com/us/artist/taylor-swift/159260351"
```

### 播放列表

```bash
./amdl "https://music.apple.com/us/playlist/taylor-swift-essentials/pl.3950454ced8c45a3b0cc693c2a7db97b"
```

### 交互式选择

```bash
./amdl --select "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

输入以空格分隔的曲目编号。

### 交互式搜索

使用 `--get-url` 可以只输出 Apple Music 链接，不下载文件。添加 `full` 后会输出专辑或播放列表中的曲目链接，或按 Apple 提供的分类输出歌手作品。带 `?i=` 的专辑链接只输出对应歌曲链接。

```bash
./amdl --get-url "https://music.apple.com/us/album/example/123456789"
./amdl --get-url full "https://music.apple.com/us/artist/example/123456789"
./amdl --get-url full --search album "专辑名称"
./amdl --get-url full --search playlist "播放列表名称"
```

```bash
./amdl --search "never gonna give you up"
./amdl --search album "never gonna give you up"
./amdl --search song "you move me"
./amdl --search artist "taylor swift"
./amdl --search video "you move me"
./amdl --search playlist "Taylor Swift Essentials"
./amdl --search label "SM Entertainment"
```
唱片公司结果可按热门发行或最新发行翻页浏览，并选择专辑下载。 启用实验性选项 `paths.label-folders` 可将唱片公司资料保存在唱片公司文件夹下；启用 `metadata.extras.save-label-extras` 可保存唱片公司图片和简介（如果可用）。专辑始终保存在歌手文件夹下；未启用唱片公司文件夹时，唱片公司资料保存在歌手文件夹的 `label-extra` 下。启用符号链接后，唱片公司资料保存在 Master 中，并链接到所选位置。


不指定类型时，将一起显示 Apple 推荐的歌曲、专辑、歌手和音乐视频结果。指定类型可以浏览更多该类型的结果。

### 杜比全景声

```bash
./amdl --atmos "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### AAC

```bash
./amdl --aac "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### 查看音质信息

```bash
./amdl --debug "https://music.apple.com/us/album/1989-taylors-version-deluxe/1713845538"
```

### 常用参数

```text
--alac-max <sample-rate>
--atmos-max <bitrate>
--aac-type <aac|aac-lc|aac-binaural|aac-downmix>
--mv-max <resolution>
--mv-audio-type <atmos|ac3|aac>
--lite-server <wrapper-lite-url>
```

## 获取 media-user-token

`media-user-token` 是下载电台必需的。

1. 打开 [Apple Music](https://music.apple.com) 并登录。
2. 按 `F12` 打开开发者工具。
3. 进入 `Application` > `Storage` > `Cookies` > `https://music.apple.com`。
4. 找到名为 `media-user-token` 的 Cookie，复制它的值。
5. 将值粘贴到 `config.yaml` 的 `general.media-user-token`。
6. 重启下载器。

## 歌词设置

使用 `--lyric` 和歌曲、专辑、播放列表、歌手或支持的电台链接，仅保存歌词，不下载音频、视频或封面：

```bash
./amdl --lyric "https://music.apple.com/us/album/example/1234567890"
```

即使 `metadata.lyrics.save-file` 为 `false`，歌词仍会按配置的格式和选项保存；已存在的歌词文件会被跳过。音乐视频以及没有独立歌曲的流式电台会被跳过。仅下载歌词时，路径中的音质占位符为空。

在 `config.yaml` 的 `metadata.lyrics` 节点下配置歌词选项：

```yaml
metadata:
  lyrics:
    save-file: false                      # 是否保存外部歌词文件（.lrc / .ttml / .txt）到磁盘
    embed: true                           # 是否将歌词直接嵌入音频文件标签
    type: "lyrics"                        # 歌词类型："lyrics"（标准逐行歌词）"syllable-lyrics"（逐词/逐字动态歌词）或 "plain"（无时间戳）
    format: "lrc"                         # 歌词格式："lrc"、"ttml" 或无时间戳的 "txt"
    extra: ""                             # 附加歌词选项：""（默认原语种）、"translation"（翻译歌词）或 "pronunciation"（发音/罗马音歌词）
```

> **提示**：
> - 可在 `config.yaml` 的 `general.language` 中配置目标语言代码（如 `"zh-Hans-CN"`、`"en-US"`、`"ja"` 等），用以控制歌词翻译的目标语言。
> - `extra` 设置为 `"translation"` 获取翻译歌词，设置为 `"pronunciation"` 获取发音/罗马音歌词（需 Apple Music 官方提供对应数据）。

## 歌手、专辑和播放列表素材下载

设置 `metadata.artwork.save-tall-cover: true` 可将可用的专辑静态竖版封面保存到 `release-extra`。

`save-artist-extras` 保存歌手的标志、颜色和简介。`save-release-extras` 将专辑和播放列表的信息、简介及曲目列表保存到 `release-extra/release-info.txt`，并在有数据时将歌曲制作人员信息嵌入歌曲元数据。同时启用 `save-release-animated` 和 `save-release-extras` 时会保存专辑或播放列表的动态封面预览帧；同时启用 `save-artist-animated` 和 `save-artist-extras` 时会保存歌手的预览帧。 将 `metadata.extras.orientation-motion-previews` 设为 `false` 可跳过方形和竖向作品预览帧，同时保留宽屏及视频预览帧；歌手预览帧不受影响。

在 `config.yaml` 的 `metadata.extras` 下配置附加素材，并在 `metadata.artwork` 下配置动态封面：

```yaml
metadata:
  extras:
    save-release-extras: true              # 保存专辑和播放列表信息并嵌入歌曲制作人员信息
    save-artist-extras: true              # 保存歌手标志、颜色和简介

  artwork:
    save-release-animated: true           # 保存专辑、播放列表和电台的动态封面
    save-artist-animated: true            # 保存歌手动态封面
```

符号链接和专辑版本管理为实验性功能，默认关闭。如需在不同音质文件夹之间共享封面、动态素材、歌词以及歌手和作品信息，可启用符号链接并设置 Master 文件夹：

```yaml
paths:
  symlinking: true
  master: "AM-Master"
```

新素材会按歌手和作品名称保存在 Master 中，并附带 ID 以区分同名内容。各音质文件夹中会创建指向这些文件的链接；已有文件保留在原处。相对路径以当前工作目录为基准。 启用 `--save-m3u8-playlist` 后，每个输出文件夹的播放列表会分别保存在 Master 中，并链接回对应文件夹。播放列表中的歌曲路径相对于对应的输出文件夹。

使用 `amdl --refresh <URL>` 选择要刷新的内容。使用方向键和空格选择音频、歌词、封面、动态素材、专辑信息和/或歌手信息，然后按 Enter。仅刷新所选类别；音乐视频和电台流不包含在内。

刷新也可与搜索一起使用，例如 `amdl --refresh --search album "专辑名称"`。先选择要刷新的内容，再选择搜索结果和音质文件夹。

设置 `paths.versioning: true` 后，下载文件夹已存在的专辑时会创建带时间戳的文件夹。重试使用同一文件夹；单曲、仅歌词和 `--refresh` 仍使用原文件夹。

可选配置 `general.metadata-storefront` 和 `general.metadata-language` 可分别指定专辑和歌手信息的地区和语言；留空时使用 `general.storefront` 和 `general.language`。如果所选地区没有该作品，或者没有专辑简介或歌手简介，会提示并尝试使用标准地区和语言。修改后可使用 `--refresh` 并选择对应的信息来更新已有文件。

## 升级

### 内置自升级（推荐）

通过内置的自升级命令一键升级至此分支的最新 Release，自动下载校验对应平台二进制，并提供配置增量迁移向导：

```bash
# 检查并执行自升级与配置迁移
./amdl --update

# 也可以使用简写
./amdl -U

# 仅检查是否有新版本，不执行下载
./amdl --check-update

# 脚本或自动化模式（自动接受新增配置默认值）
./amdl -U -y
```

Windows PowerShell：

```powershell
# 执行自升级
.\amdl.exe --update

# 简写
.\amdl.exe -U
```

> **提示**：自升级会自动创建 `config.yaml.bak_...` 备份文件，并安全引导合并新配置项，原有注释与凭据不会丢失。如果配置了 `proxy`，自升级将自动走代理连接官方 GitHub。

### 手动更新二进制

直接前往 [GitHub Releases](https://github.com/1727disc/am-dl/releases/latest) 下载对应平台的最新预编译二进制文件，替换原有的 `amdl` 或 `amdl.exe` 即可。

> 如果是通过源码构建的用户，请参阅 [开发者指南](#开发者指南)。

## 开发者指南

如果你希望参与代码贡献或自行从源码构建：

### 环境要求

1. **Go 1.23.1 或更新版本**：[go.dev/dl](https://go.dev/dl/)。
2. **Git**：[git-scm.com](https://git-scm.com/)。
3. **ffmpeg**：[ffmpeg.org](https://ffmpeg.org/)（可选，用于后处理转换或动态封面）。

### 克隆与构建

**macOS / Linux**：

```bash
git clone https://github.com/1727disc/am-dl.git
cd am-dl
cp config.yaml.example config.yaml
go build -o amdl .
./amdl --help
```

**Windows (PowerShell)**：

```powershell
git clone https://github.com/1727disc/am-dl.git
cd am-dl
copy config.yaml.example config.yaml
go build -o amdl.exe .
.\amdl.exe --help
```

### 开发环境运行

```bash
go run . "https://music.apple.com/us/album/whenever-you-need-somebody-2022-remaster/1624945511"
```

### 源码更新

```bash
git pull
go build -o amdl .
```

Windows (PowerShell)：

```powershell
git pull
go build -o amdl.exe .
```

### 发布版本

版本发布由 `VERSION` 文件驱动：推送到 `development` 时，如果 `v<VERSION>` 这个 tag 还不存在，Release 工作流会构建所有平台的二进制并以该 tag 发布 GitHub Release。发版只需修改 `VERSION`（如 `0.1.0` → `0.1.1`）并推送到 `development`。带后缀的版本（如 `0.2.0-beta.1`）会作为预发布版本发布。

Release 二进制会从构建它的仓库自升级，因此 fork 发布的版本会从 fork 获取更新。

## 致谢

- **Sorrow** 编写了原始脚本。
- **WorldObservationLog** 开发了 [wrapper / wrapper-lite](https://github.com/WorldObservationLog/wrapper)，本项目将其作为后端解密服务。
- **Sendy McSenderson** 提供了流式下载和解密实现。
- [go-mp4tag](https://github.com/itouakirai/go-mp4tag) 用于写入电台 MP4 元数据。
- [FFmpeg](https://ffmpeg.org/) 支持可选的转换和动态封面功能。
