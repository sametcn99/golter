# Golter

![Logo](https://golter.vercel.app/opengraph-image)

Terminal-based file converter built with Go. It provides a modern, user-friendly Terminal User Interface (TUI) for batch converting images, videos, audio, and documents between various formats.

## Table of Contents

- [Features](#features)
- [Supported Formats](#supported-formats)
  - [Images](#images)
  - [Videos](#videos)
  - [Audio](#audio)
  - [Documents](#documents)
- [Installation](#installation)
  - [Prerequisites](#prerequisites)
  - [Linux downloads](#linux-downloads)
  - [Quick Install](#quick-install)
  - [Build from Source](#build-from-source)
  - [Platform-Specific Setup](#platform-specific-setup)
- [Usage](#usage)
  - [Keyboard Controls](#keyboard-controls)
- [Notes](#notes)
- [License](#license)

## Features

- **Modern TUI Interface:** Beautiful terminal interface with smooth animations and visual feedback.
- **Batch Conversion:** Select multiple files and convert them all at once with concurrent processing.
- **Image Conversion:** Native Go implementation for high-performance image processing with quality control.
- **Video Conversion:** Leverages `ffmpeg` for robust video format support with optimized encoding presets.
- **Audio Conversion:** Convert between various audio formats using `ffmpeg` with bitrate control.
- **Document Conversion:** Support for PDF, Markdown, HTML, EPUB, and doc data conversions (JSON/YAML/XML/TOML/CSV/Excel).
- **Keyboard Navigation:** Full keyboard support with Vim-like keybindings (`j`/`k`, `h`/`l`).
- **Cross-Platform:** Works on Linux, macOS, and Windows.
- **Compression Options:** Choose encoding profiles supported by the selected targets.
- **Real-time Progress:** Visual progress indicators during conversion.
- **Smart File Selection:** Only files of the same type can be selected together for consistent conversions.

## Supported Formats

### Images

| Input                            | Output                  |
|----------------------------------|-------------------------|
| `.jpg`, `.jpeg`, `.png`, `.webp` | `.jpg`, `.png`, `.webp` |

**Features:**

- JPEG encoding at High (92), Balanced (75) and Compact (55) settings
- Lossless 8-bit WebP with alpha via the Lossless profile
- Lossless PNG compression at Fast, Balanced or Maximum effort

### Videos

| Input                                           | Output                                          |
|-------------------------------------------------|-------------------------------------------------|
| `.mp4`, `.avi`, `.mkv`, `.webm`, `.gif`, `.mov` | `.mp4`, `.avi`, `.mkv`, `.webm`, `.gif`, `.mov` |

**Features:**

- H.264 for MP4 and H.265 for MKV. MKV uses opaque YUV 4:2:0 and pads odd dimensions to even sizes
- VP9 encoding for WebM
- Optimized GIF creation with palette generation
- Single heavy job with a bounded software encoding budget
- Fast-start enabled for MP4 streaming

### Audio

| Input                                           | Output                                          |
|-------------------------------------------------|-------------------------------------------------|
| `.mp3`, `.wav`, `.ogg`, `.flac`, `.m4a`, `.aac` | `.mp3`, `.wav`, `.ogg`, `.flac`, `.m4a`, `.aac` |

**Features:**

- Bitrate control (320k High, 192k Balanced, 128k Compact)
- FLAC lossless encoding at the input sample rate
- Vorbis encoding for OGG

> **Note:** Video and audio conversion requires both `ffmpeg` and `ffprobe`. Ebook conversions beyond EPUB require Calibre's `ebook-convert`. DOCX conversions require Pandoc.

### Documents

| Input | Available outputs |
|---|---|
| PDF | Markdown, optimized PDF |
| Markdown | HTML, PDF, DOCX, EPUB, MOBI, AZW3, FB2 |
| HTML | Markdown, DOCX, EPUB, MOBI, AZW3, FB2 |
| DOCX | Markdown, HTML, plain text |
| EPUB, MOBI, AZW, AZW3, FB2 | PDF, HTML, plain text, Markdown, EPUB, MOBI, AZW3, FB2 (excluding the source format) |
| CSV | XLSX, JSON |
| XLSX (first sheet) | CSV, JSON |
| JSON | YAML (.yaml or .yml), XML, CSV, XLSX |
| YAML (.yaml or .yml) | JSON, TOML |
| TOML | YAML (.yaml or .yml) |
| XML | JSON |

AZW is an input format. Use AZW3 for Kindle output. For Excel 97–2003 workbooks, save a copy as XLSX before converting. CSV and XLSX exports to JSON require unique column names. Empty headers are assigned positional names such as `col1`.

**Features:**

- PDF text extraction to Markdown
- Markdown to styled HTML with responsive design
- Markdown/HTML to EPUB conversion
- EPUB/MOBI/AZW/AZW3/FB2 conversions via Calibre (if installed)
- DOCX conversions via Pandoc (if installed)
- PDF compression/optimization
- CSV to Excel conversion with styled headers and auto-fit columns
- Excel to CSV export (exports first sheet)
- JSON ↔ YAML conversion for single documents with string keys
- JSON ↔ XML conversion for supported element and attribute structures
- JSON ↔ CSV / Excel (first sheet) with explicit text cell semantics
- YAML ↔ TOML conversion

## Conversion guarantees and limits

The [approved route list](internal/converter/testdata/routes.txt) contains 154 directed menu choices for 32 source extensions. Each line gives a source followed by its targets. The image menu uses `.jpg` for both JPEG names. Seventeen source extensions support same-format processing, including `.jpeg`.

Golter checks available tools, supported profiles and destination conflicts before a batch starts. A review appears for warnings, errors or skips. Press Enter to continue with eligible files or Esc to go back. Use ↑ and ↓ to scroll the review and results. The final screen distinguishes successes, warnings, skips, cancellations and failures, with the selected engine, elapsed time and byte difference. A compressed file may be larger than the source.

### Recover a batch

| Results key | Action |
| --- | --- |
| R | Retry only failed and cancelled files with the original format, profile and WAV settings. |
| C | Review numbered alternatives such as `photo (1).jpg` for skipped conflicts. |
| E | Export all current results, including errors, warnings, paths and byte counts, to a new `golter-results-*.json` file in the working directory. |
| N or Esc | Clear the batch and select new files. |

R and C check the inputs and dependencies again. Press Enter to run the reviewed
subset or Esc in the review to keep the previous results. The report keeps one
row per original file and updates only retried rows. Successful outputs and
outputs with warnings stay untouched. If a proposed name is taken before the
file is published, the result remains a conflict. Press C again for another name.
Export before starting a new batch if you need to keep the report.

Each conversion writes into a private directory beside its destination. Golter checks the output before publishing it with a no-replace operation. Cancellation stops queued work and waits for active jobs. A completed file stays published if a later job fails. One heavy job runs at a time. Small structured documents can use up to four slots.

| Target or source | Behavior |
|---|---|
| PNG / FLAC | Fast, Balanced and Maximum control encoding effort. Samples remain lossless for supported precision. |
| JPEG / WebP | JPEG discards transparency. WebP offers Lossless, Balanced and Compact for 8-bit samples. JPEG, PNG and WebP apply all eight EXIF orientations to pixels and preserve RGB ICC profiles. Other EXIF metadata is stripped. Unsupported non-RGB profiles, APNG and animated WebP are rejected. |
| WAV | Preserve keeps the source sample rate and chooses a suitable PCM depth. Unsupported reductions fail validation. Choose Custom and use ← and → to select a PCM rate and bit depth. |
| Audio / video | High, Balanced and Compact are lossy profiles. Golter maps the first video stream and all audio tracks explicitly, checks codec, duration, dimensions and audio count, and omits subtitle, cover and attachment streams. GIF uses 480 px width at 15 fps without audio. WebM uses VP9 with an explicit alpha format for GIF input. GIF to MP4, MOV, MKV and WebM uses centisecond timestamps. AVI timing can change. AVI and MP3 refuse audio with more than two channels before encoding. |
| PDF | PDF to PDF runs structural optimization. Markdown uses Pandoc when its default PDF engine is available, otherwise basic embedded fonts and layout. The built-in writer rejects embedded images. PDF to Markdown extracts text only. Scanned pages need OCR. |
| EPUB | Chapters follow the reading order. Missing sections, unreadable content and unsupported multiple renditions fail conversion. External assets and styling may not survive text exports. |
| JSON / YAML / TOML | Duplicate JSON keys, extra documents, unsupported YAML tags, aliases and non-string keys are rejected. Decimal JSON numbers retain their spelling on supported YAML round trips. YAML timestamps export as strings. TOML numbers use signed 64-bit integers and floating-point decimals. Null is rejected for TOML. |
| XML | One root. Attributes use `-name`, attributed text uses `#text`, repeated adjacent children become arrays. Values return as strings. Arrays and multi-key objects can gain a wrapper. Namespaces, mixed content, null and unsupported names are rejected. |
| CSV / XLSX | Strict UTF-8 CSV with optional leading BOM, quoted fields and consistent widths. Embedded CRLF is normalized to LF. Only the first worksheet is exported. Formulas and styles become displayed values. JSON table rows need consistent keys with no nulls. Cells become text. Nested JSON cells remain serialized strings. Oversized cells fail before writing. |

Tree-based text inputs and EPUB reading-order data have a 64 MiB limit. JSON, XML and YAML nesting is limited to 128 levels. Image headers have an 8 MiB read budget and decoded images are capped at 64 million pixels. CSV, workbook and JSON-to-table paths iterate rows. A top-level JSON array can exceed 64 MiB when exported to CSV or XLSX. Each JSON record still has a 64 MiB limit. Columns are sorted by key and every row must match the first record. The runtime checks focus on structure. CI additionally compares decoded content and uses independent readers.

Set `GOLTER_OFFLINE=1` to skip the GitHub update check. External converters run locally and may have their own settings for linked resources.

## Installation

### Prerequisites

- **For source builds only**, Go 1.24.4+ and a C compiler for CGO (WebP). On Windows, use a GCC toolchain compatible with Go, such as MinGW-w64.
- **ffmpeg and ffprobe** (required for video/audio conversion)
- **Poppler pdftotext** (recommended for PDF text extraction, required for composite Unicode fonts)
- **Calibre (ebook-convert)** (required for ebook conversions beyond EPUB)
- **Pandoc** (required for DOCX conversions)

### Linux downloads

Choose a file from the [latest release](https://github.com/sametcn99/golter/releases/latest). Use `amd64` for `x86_64` or `arm64` for `aarch64` as reported by `uname -m`. The examples use amd64. The static executable also runs on musl systems. It includes the built-in converters. Install the optional tools above on the host for additional formats.

Download `SHA256SUMS` and your selected asset from the same trusted release into a new directory. Check the chosen file before installation. Substitute your exact filename.

```bash
file=golter-linux-amd64.AppImage
awk -v file="$file" '$2 == file' SHA256SUMS | sha256sum -c - &&
  chmod +x "$file" && "./$file" --version
```

Run `./golter-linux-amd64.AppImage` in a terminal. Without FUSE use `./golter-linux-amd64.AppImage --appimage-extract-and-run`. For the smallest setup steps on any compatible Linux, download the standalone `golter-linux-amd64` and use `install -Dm755 golter-linux-amd64 "$HOME/.local/bin/golter"`. The `.tar.gz` archive also includes the README and license.

| System or package manager | Local installation from a verified release file |
|---|---|
| Debian, Ubuntu, Mint, Pop!_OS | `sudo apt install ./golter-linux-amd64.deb` |
| Fedora, RHEL, Rocky, AlmaLinux | `sudo dnf install ./golter-linux-amd64.rpm` |
| openSUSE | `sudo zypper install ./golter-linux-amd64.rpm` |
| Arch, EndeavourOS, Manjaro | `sudo pacman -U ./golter-linux-amd64.pkg.tar.zst` |
| Alpine | `sudo apk add --allow-untrusted ./golter-linux-amd64.apk` |
| opkg with matching package architecture | `opkg install ./golter-linux-amd64.ipk` |
| Slackware pkgtools | `sudo installpkg golter-<version>-x86_64-1.txz` (replace `<version>`) |
| Nix with nixpkgs | `nix-build ./golter-linux-amd64.nix` then `./result/bin/golter` |
| Snap | `sudo snap install --dangerous ./golter-linux-amd64.snap` |
| Flatpak | `flatpak install --user --bundle ./golter-linux-amd64.flatpak` then `flatpak run io.github.sametcn99.Golter` |

These are direct downloads. They are unsigned and do not register a distribution repository or store. Checksums detect corruption. The Alpine and Snap commands explicitly allow local unsigned packages. Use them only if you trust the release. Confirm installation with `golter --version`. For other distributions, including Gentoo and Void, use the standalone binary, archive or AppImage.

Snap and Flatpak restrict filesystem access and may lack external converters available on the host. The Flatpak uses the Freedesktop 26.08 runtime. Use the native packages or AppImage for host FFmpeg, Calibre, Pandoc and Poppler integration. Other CPU architectures require a source build. Compatibility depends on the kernel, architecture and package manager.

### Quick Install

```bash
go install github.com/sametcn99/golter@latest
```

### Build from Source

#### Using Taskfile (Recommended)

```bash
# Install task if not already installed
go install github.com/go-task/task/v3/cmd/task@latest

# Build and run
task build
./bin/golter
```

| Command          | Description                      |
|------------------|----------------------------------|
| `task build`     | Compiles to `bin/golter`         |
| `task run`       | Runs the application             |
| `task clean`     | Removes build artifacts          |
| `task test`      | Runs the test suite              |
| `task fmt`       | Formats the code                 |
| `task build-all` | Builds platform targets (requires matching CGO toolchains) |
| `task install`   | Installs the executable for the current user |

### Platform-Specific Setup

<details>
<summary><b>Linux</b></summary>

```bash
# Ubuntu/Debian
sudo apt update && sudo apt install build-essential ffmpeg calibre pandoc

# Fedora
sudo dnf install gcc ffmpeg calibre pandoc

# Arch Linux
sudo pacman -S base-devel ffmpeg calibre pandoc

# Build
go build -o golter main.go

# Run
./golter
```

</details>

<details>
<summary><b>macOS</b></summary>

```bash
# Install ffmpeg
brew install ffmpeg

# Install Calibre (ebook-convert)
brew install --cask calibre

# Install Pandoc
brew install pandoc

# Build
go build -o golter main.go

# Run
./golter
```

</details>

<details>
<summary><b>Windows</b></summary>

```powershell
# Using winget
winget install ffmpeg

# Calibre (ebook-convert)
winget install calibre.calibre

# Pandoc
winget install --id JohnMacFarlane.Pandoc

# Or using chocolatey
choco install ffmpeg

# Calibre (ebook-convert)
choco install calibre

# Pandoc
choco install pandoc

# Build
go build -o golter.exe main.go

# Run
.\golter.exe
```

</details>

## Usage

Start in current directory:

```bash
./golter
```

Start in a specific directory:

```bash
./golter /path/to/your/media
```

A batch offers only formats shared by every selected file. Compression is available when all inputs support their own format. Existing destinations and inputs that map to the same destination are reported as conflicts. Other files continue. Golter publishes each completed output beside its source. Ctrl+C during a batch cancels pending work and shows the results after running workers finish.

### Keyboard Controls

| Key       | Action                        |
|-----------|-------------------------------|
| `↑` / `k` | Move cursor up                |
| `↓` / `j` | Move cursor down              |
| `←` / `h` | Go to parent directory        |
| `→` / `l` | Enter directory               |
| `Space`   | Select/Deselect file          |
| `a`       | Select all files of same type |
| `d`       | Deselect all files            |
| `Enter`   | Open directory                |
| `c`       | Confirm selection and proceed |
| `/`       | Filter files                  |
| `g`       | Go to top                     |
| `G`       | Go to bottom                  |
| `Esc`     | Go back / Cancel              |
| `q`       | Quit application              |

## Running the tests

Run `go test ./...` for the local suite. The full Linux suite uses FFmpeg and FFprobe, Pandoc, Calibre and Poppler's pdftotext. With these available on PATH, run:

```sh
GOLTER_REQUIRE_TOOLS=1 QT_QPA_PLATFORM=offscreen go test -race -json -count=1 -coverprofile=coverage.out ./... > test-results.jsonl
python3 tests/coverage_summary.py test-results.jsonl coverage.out
```

The strict run fails on missing tools or failed fixture generation. The summary checks the independent route snapshot, empty-input rejection, content tests, ebook read-back, media combinations and required regression groups. Use `--local` as the last argument to list unverified routes when optional document tools are absent. This flag still requires the full media toolchain. The release workflow also drives the built executable through a native terminal on each platform, converts a Unicode XML file, reads back the JSON values and checks that a pre-existing destination is skipped. Linux runs the full suite twice before publishing and records tool versions. A separate FFmpeg 9.1 job runs `bash tests/media_compat.sh`. Nightly fuzz targets cover XML, table values and EPUB parsing.

The optional stress suite creates local fixtures under the test temporary directory. Allow about 1 GiB of free space for sequential runs and run with one worker. It checks one million CSV rows, a 150,000-row workbook, a 500-page PDF, 24-megapixel PNG pixels, 10 minutes of stereo PCM, a three-minute video, large queues and cancellation. It needs FFmpeg, ffprobe and pdftotext.

```sh
GOLTER_REQUIRE_TOOLS=1 GOMAXPROCS=1 go test -p=1 -parallel=1 -tags golterstress -run '^TestLarge' -timeout=15m -count=1 -v ./internal/converter
```

The regular suite checks variable frame timing, rotation, odd dimensions, surround sound, EXIF and multi-segment ICC transport. Set `GOLTER_TEST_RGB_ICC` to an RGB profile path to run `TestProfileRoundTrip` with that profile.

Run a bounded local fuzz session and the queue checks with one worker.

```sh
go test -parallel=1 -run '^$' -fuzz '^FuzzXML$' -fuzztime=15s ./internal/converter
go test -parallel=1 -v -run 'TestStreamingQueue|TestBatchBudgetAndCancellation' ./internal/...
```

## Notes

**PATH Note (ebook-convert):**

- **Linux:** Typically available at `/usr/bin/ebook-convert` (or `/snap/bin/ebook-convert`). Ensure the directory is on `PATH`.
- **macOS (Homebrew):** `/opt/homebrew/bin/ebook-convert` (Apple Silicon) or `/usr/local/bin/ebook-convert` (Intel).
- **Windows:** `C:\Program Files\Calibre2\ebook-convert.exe` (or `C:\Program Files (x86)\Calibre2\ebook-convert.exe`). Add the folder to `PATH` if not detected.

**PATH Note (pandoc):**

- **Linux:** Typically available at `/usr/bin/pandoc` or `/usr/local/bin/pandoc`.
- **macOS (Homebrew):** `/opt/homebrew/bin/pandoc` (Apple Silicon) or `/usr/local/bin/pandoc` (Intel).
- **Windows:** `C:\Program Files\Pandoc\pandoc.exe` (or `C:\Program Files (x86)\Pandoc\pandoc.exe`). Add the folder to `PATH` if not detected.

## License

[GPL-3.0](LICENSE)
