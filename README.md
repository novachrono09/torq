# ⚡ torq

> High-performance, keyboard-driven multi-tracker media engine, downloader & zero-disk streamer for your terminal.
> **Written in Go — Standalone Native Binary with a Bubble Tea TUI. Zero Python required.**

```
  _______ ____  _____   ____ 
 |__   __/ __ \|  __ \ / __ \
    | | | |  | | |__) | |  | |
    | | | |  | |  _  /| |  | |
    | | | |__| | | \ \| |__| |
    |_|  \____/|_|  \_\\___\_\
```

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Platform: Linux / Termux / macOS / Windows](https://img.shields.io/badge/Platform-Linux%20%7C%20Termux%20%7C%20macOS%20%7C%20Windows-green.svg)]()
[![Language: Go](https://img.shields.io/badge/Language-Go%201.24%2B-00ADD8.svg)]()
[![Engines: aria2 + rqbit](https://img.shields.io/badge/Engines-aria2%20%2B%20rqbit-red.svg)]()

---

## ⚡ Why torq?

| Feature | Python / Node CLIs | ⚡ `torq` (Go) |
| :--- | :--- | :--- |
| **Runtime** | Python / Node runtime + pip/npm | **Single Native Go Binary** |
| **Startup Time** | ~120 ms+ | **~2 ms (Instant)** |
| **Scraping Concurrency** | Sequential / GIL-limited | **Parallel Goroutines (TPB, Nyaa, YTS, AnimeTosho)** |
| **Streaming** | Often downloads full archive | **Zero-disk single-file HTTP gateway via `rqbit`** |
| **Termux / Android** | Manual workarounds | **First-class support (`am start`, Termux paths, ARM64/ARMv7)** |

---

## ✨ What's New in v2.0.0

- 🎨 **4-Tab Bubble Tea TUI** — Full-screen interactive interface with `Search`, `Downloads`, `Stream`, and `Settings` tabs (`Tab` / `Shift+Tab` or `1`–`4`).
- 🎬 **Zero-Disk Video Streaming (`rqbit`)** — Stream any torrent or magnet link directly to your media player (MPV, VLC, or Rex Player on Android/Termux) via a clean local HTTP gateway, with multi-file episode selection and automatic cache cleanup.
- 🏷️ **Codec & Quality Classification** — Automatically detects `AV1`, `HEVC (x265)`, `AVC (x264)` alongside `4K / UHD / Remux`, `1080p FHD`, `720p HD`, and `480p / SD`.
- 🚦 **Live & Persistent Bandwidth Throttling (`torq limit`)** — Cap download/upload speeds on the fly or persist limits across sessions.
- ⚡ **Multi-Tracker Speed Injection** — Automatically injects Tier-1 public UDP trackers into magnet links for faster peer discovery.
- 📦 **Background `aria2` Queue Manager** — Pause, resume, cancel, and monitor downloads in real time (`torq queue`, `torq pause`, `torq resume`, `torq cancel`).
- 🔄 **One-Command Self-Updater** — `torq -u` updates the binary directly from GitHub Releases.

---

## 📋 Requirements

`torq` itself is a standalone Go binary, and uses lightweight external engines for its heavy lifting:
- **`aria2c`** — Required for downloading (`install.sh` installs it automatically on Termux, Debian/Ubuntu, Arch, Fedora, and macOS).
- **`rqbit`** — Required for zero-disk streaming (`torq stream` / `p` in TUI).
- **Video Player** — `mpv`, `vlc`, or an Android video player (e.g. Rex Player / VLC / MX Player on Termux).

---

## 🚀 Quick Install (1-Line)

**Termux / Linux / macOS:**
```bash
curl -fsSL https://raw.githubusercontent.com/novachrono09/torq/main/install.sh | bash
```

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/novachrono09/torq/main/install.ps1 | iex
```

### Manual Installation (From Source)

```bash
git clone https://github.com/novachrono09/torq.git
cd torq
go build -ldflags="-s -w" -o torq .
chmod +x torq

mv torq $PREFIX/bin/         # On Termux
# or: sudo mv torq /usr/local/bin/   # On Linux / macOS
```

---

## 🎮 Usage

### 1. Interactive Bubble Tea TUI
```bash
torq "Interstellar"
```
Or launch `torq` with no arguments to open the interactive search bar.

### 2. Zero-Disk Streaming
```bash
# Stream top search result immediately
torq stream "Big Buck Bunny"
torq -p "Interstellar"

# Stream a direct magnet link
torq stream "magnet:?xt=urn:btih:..."
```

### 3. Download Queue & Bandwidth Limits
```bash
# Open the Downloads tab directly
torq queue

# Set download speed limit (live + persistent)
torq limit 2M        # Cap download at 2 MiB/s
torq limit 500K 100K # Cap download at 500 KiB/s, upload at 100 KiB/s
torq limit 0         # Unlimited

# Manage background downloads
torq pause all
torq resume all
torq cancel all
```

### 4. Non-Interactive / Scripting
```bash
torq -l "Doraemon"               # List formatted results and exit
torq -m "Ubuntu 24.04"           # Print top magnet link (pipeline friendly)
torq -d "Debian"                 # Queue top result immediately in aria2c
torq -q highest "Oppenheimer"    # Filter 4K / UHD / Remux releases
torq -s nyaa "Frieren"           # Query a specific source (all, tpb, yts, nyaa, tosho)
torq -u                          # Self-update from GitHub Releases
```

---

## ⌨️ Keyboard Controls

### Global
| Key | Action |
| :--- | :--- |
| `Tab` / `Shift+Tab` | Cycle through tabs (`Search` → `Downloads` → `Stream` → `Settings`) |
| `1` / `2` / `3` / `4` | Jump directly to a tab |
| `q` / `Ctrl+C` | Exit `torq` |

### Search Tab
| Key | Action |
| :--- | :--- |
| `↑` / `k`, `↓` / `j` | Move cursor up / down |
| `PgUp` / `PgDn` / `←` / `→` | Page up / down |
| `/` | Filter current results by text |
| `i` | Focus search input for a new query |
| `t` | Cycle quality tier (`All` → `4K` → `1080p` → `720p` → `480p`) |
| `s` | Cycle tracker source (`All` → `TPB` → `Nyaa` → `YTS` → `AnimeTosho`) |
| `Enter` / `d` | Download selected torrent via `aria2` |
| `p` | Stream selected torrent via `rqbit` |
| `c` / `m` | Copy magnet link to clipboard |

### Downloads Tab
| Key | Action |
| :--- | :--- |
| `↑` / `k`, `↓` / `j` | Select download task |
| `p` / `Space` | **Pause** / **Resume** selected download |
| `x` / `c` | **Cancel** selected download |
| `o` | **Open** downloads directory |

### Stream Tab
| Key | Action |
| :--- | :--- |
| `↑` / `k`, `↓` / `j`, `Enter` | Select episode/file (for multi-file torrents) |
| `p` / `Space` | **Pause** / **Resume** stream |
| `o` | Re-launch video player |
| `c` | Copy local HTTP stream URL |
| `x` | Stop stream and purge temporary cache |

### Settings Tab
| Key | Action |
| :--- | :--- |
| `l` | Toggle 2 MiB/s download speed cap |

---

## 📄 License

This project is licensed under the [MIT License](LICENSE).
