# TinyDash

A small, keyboard-first launcher for macOS, Windows, and Linux. Press a shortcut, type a few letters, and press Enter.

- **Find** apps, files, clipboard history, snippets, quicklinks, emoji, and system commands.
- **Answer** calculations, unit and currency conversions, dates, time zones, passwords, and clean URLs.
- **Stay private:** everything runs on your computer. The packaged app downloads only two things, and only after you turn them on: the daily currency rate table, and the weather for the city that you set (Open-Meteo receives the city name). A run from source also downloads the SQLite library once.

TinyDash is written in Go with [mygo](https://github.com/egoist/mygo) native UI. Versions up to 0.9.0 were a Rust and Tauri app; the Go app reads their settings and data.

Press **Control+Shift+Space** to open TinyDash. See [all features and shortcuts](docs/features.md).

## Compared with the Rust app

The Go app draws its window natively. The Rust app drew a web page in a WebView, which ran four WebKit helper processes beside it. Without them, the Go app starts faster and uses less memory and CPU:

| Measure                          | Go app      | Rust app 0.9.0                  | Change               |
| -------------------------------- | ----------- | ------------------------------- | -------------------- |
| Time to index 131 apps at start  | 0.21–0.24 s | 0.34–0.45 s                     | about 40% faster     |
| Memory (macOS footprint)         | 36 MB       | 93 MB (26 MB + 67 MB WebKit)    | about 60% less       |
| Memory (resident)                | 108 MB      | 181 MB (96 MB + 85 MB WebKit)   | about 40% less       |
| CPU while idle, over 60 s        | 0.15 s      | 0.31 s (0.02 s + 0.29 s WebKit) | about half           |
| Search, p95 per query            | 0.12–4.3 ms | 0.12–4.4 ms                     | up to about 1.5 times slower |
| App size, universal macOS        | 42 MB       | 22 MB                           | larger               |
| Download (.dmg), universal macOS | 13.2 MB     | 8 MB                            | larger               |

Both apps stay within the 8 ms search budget. The search time leaves out drawing: in the Rust app, each keystroke also went to the WebView and back.

How it was measured, on an Apple M2 Mac with macOS 27.2, on 2026-11-10: each app started hidden, three times, with the same settings and data. The Rust app was the installed 0.9.0 release; the Go app was built from this repository (the two sizes are from 2026-12-23). Memory was read 30 s after start, and idle CPU from 10 s to 70 s, with the Rust app's WebKit helpers counted. Search used the same 5,000 apps, 50,000 files, and queries in both apps: `BenchmarkSearch` in `internal/search`, and the same data in a release build of the Rust code.

## Install

- **macOS (Homebrew):**

  ```sh
  brew install jewei/tap/tinydash
  ```

- **macOS (download):** the `.dmg` from [Releases](https://github.com/jewei/tinydash/releases). The app is signed with a Developer ID and notarized by Apple.
- **Windows:** `tinydash-setup-<version>-amd64.exe` from [Releases](https://github.com/jewei/tinydash/releases). It is not signed, so Windows SmartScreen may ask you to confirm (More info > Run anyway).
- **Linux:** from [Releases](https://github.com/jewei/tinydash/releases), the `.deb` (Debian, Ubuntu), the `.rpm` (Fedora, openSUSE), or the `.tar.gz` and `install.sh` (other distributions: download both into one folder and run `sh install.sh` there, which installs TinyDash for your user in `~/.local`). These are not signed.

TinyDash does not update itself. Get new versions from Releases, or with `brew upgrade --cask tinydash`. Version 0.9.0 and earlier, the Rust app, do not offer 0.10.0 as an update.

You can check that a download was built from this repository by its release workflow. Run `gh attestation verify FILE --repo jewei/tinydash` with the [GitHub CLI](https://cli.github.com).

## Build from source

Install Go 1.27.3 or later. Compiling needs nothing else: TinyDash loads its libraries when it runs, and it does not use cgo. On Linux, running it needs GTK 4.14 or later (Ubuntu 24.04, Debian 13, or newer):

```sh
sudo apt install libgtk-4-1
```

Then:

```sh
go tool mygo build                                # the packaged app, into build/
go run ./cmd/tinydash --data-dir "$(mktemp -d)"    # try it with empty, throwaway data
```

On macOS, `go tool mygo build` makes `build/darwin-arm64/TinyDash.app` and a disk image. Without `--data-dir`, TinyDash uses your real settings and data.

## Documentation

- [Features](docs/features.md): what TinyDash does, its limits, and what changed from the Rust app.
- [Architecture](docs/architecture.md): how it works and why.
- [Development](docs/development.md): setup, checks, tests, and packaging.
- [AGENTS.md](AGENTS.md): rules for contributors, human or AI.

## License

MIT (see [LICENSE](LICENSE)). The bundled fonts, Figtree and Caprasimo, use the SIL Open Font License; see `internal/ui/kit/fonts`. The emoji keyword data uses the Unicode License; see `internal/feature/emoji/data/LICENSE`.
