# NeoHtop — Rust Tauri v2 vs Pure Go Gouri (`CGO_ENABLED=0`) Benchmark

Reproducible side-by-side measurements comparing upstream [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) (commit `dab34f5`, MIT License, Tauri v2.1 + SvelteKit) against a 100% Pure Go (`CGO_ENABLED=0`, zero stubs) Gouri backend rendering the exact unmodified upstream `src/` frontend.

## Hardware & Toolchain

- **Machine**: Apple M4 Pro, 12 CPU cores, 24 GiB unified memory, macOS (`darwin/arm64`)
- **Rust**: `rustc 1.98.1`, `cargo 1.98.1`
- **Go**: `go 1.26.0` (`CGO_ENABLED=0`)
- **Node**: `v25.9.0`
- **Frontend**: Identical SvelteKit production build (`GOURI=1 npm run build`, `0` lines changed in `src/`)

## Methodology

- **Unthrottled Rust**: All 12 CPU cores enabled (`CARGO_BUILD_JOBS=12`), no compiler wrapper (`CARGO_BUILD_RUSTC_WRAPPER=""`), incremental compilation enabled for debug (`CARGO_INCREMENTAL=1`), crates pre-fetched (`cargo fetch`) so network I/O is excluded. Release uses upstream `src-tauri/Cargo.toml` `[profile.release]` (`lto = "fat"`, `codegen-units = 1`, `opt-level = 3`, `strip = true`, `panic = "abort"`).
- **Pure Go Gouri**: Strict `CGO_ENABLED=0` (zero `import "C"`). Clean builds use a fresh empty `GOCACHE`. Release uses `-trimpath -ldflags="-s -w"`. Frontend assets are embedded directly into the binary via `//go:embed all:dist` (matching Tauri's `custom-protocol` asset embedding).
- **1-Line Incremental Rebuild**: 3 consecutive trials modifying a single executable line inside `kill_process` (`src-tauri/src/commands.rs` vs `gouri-backend/main.go`); median reported.

## Side-by-Side Results

| Metric | Rust Tauri v2 (`src-tauri/`) | Pure Go Gouri (`gouri-backend/`) | Comparison |
| --- | ---: | ---: | ---: |
| Frontend `src/` diff | baseline | **0 lines** | Identical UI |
| Backend commands implemented | 18 / 18 | **18 / 18 (0 stubs)** | 100% parity |
| Backend LOC (excl. tests) | 3,672 (Rust) | 3,601 (Go) | Comparable |
| External dependencies | 514 Cargo packages (`Cargo.lock`) | **2 Go modules** (`gouri`, `purego`) | **257x fewer** |
| Clean debug build | 37.36 s | **4.36 s** | **8.6x faster** |
| 1-line incremental rebuild (median of 3) | 5.54 s (`6.29s / 5.43s / 5.54s`) | **0.39 s** (`0.40s / 0.38s / 0.39s`) | **14.3x faster** |
| Clean stripped release build | 99.47 s | **4.10 s** | **24.3x faster** |
| 1-worktree build cache (debug only) | 2.54 GiB (`2,601.0 MiB`) | **121.7 MiB** (shared `GOCACHE`) | **21.4x smaller** |
| 1-worktree build cache (debug + release) | 3.88 GiB (`3,975.5 MiB`) | **245.9 MiB** (shared `GOCACHE`) | **16.2x smaller** |
| 20-worktree build cache (debug only) | 50.8 GiB (`20 x target/`) | **121.7 MiB** (1 shared `GOCACHE`) | **427x smaller** |
| 20-worktree build cache (debug + release) | 77.6 GiB (`20 x target/`) | **245.9 MiB** (1 shared `GOCACHE`) | **323x smaller** |
| Debug binary size (w/ embedded frontend) | 82.63 MiB | **11.72 MiB** | **7.1x smaller** |
| Stripped release binary size (w/ embedded frontend) | **5.75 MiB** (`lto=fat`) | 8.43 MiB (`-s -w`) | +2.68 MiB |

> Note on release binary size: Rust's `5.75 MiB` binary reflects `99.47s` of `lto = "fat"` + `codegen-units = 1` + `panic = "abort"`. Go produces an `8.43 MiB` self-contained binary (Go runtime + GC + embedded SvelteKit/LayerChart/Tailwind bundle) in `4.10s` with zero Cgo.

## Command Parity Matrix (18 / 18, Zero Stubs)

| # | Command | Pure Go (`CGO_ENABLED=0`) Implementation |
| --- | --- | --- |
| 1 | `get_processes` | Shared interval-gated `SamplingHub`; Mach `host_processor_info`, `host_statistics64`, `sysctl`, `syscall.Getfsstat`, `getifaddrs`, `libproc` (`proc_listallpids`, `proc_pidinfo`, `proc_pid_rusage`, `proc_pidpath`), IOKit `IOAccelerator` GPU, on-demand `lsof` port scan |
| 2 | `kill_process` | `syscall.Kill(pid, syscall.SIGKILL)` |
| 3 | `get_process_icons` | `NSWorkspace.sharedWorkspace.iconForFile:` rendered to 64x64 `NSBitmapImageRep` PNG data URLs via `purego` (256-entry bounded cache, `MAX_BATCH = 32`) |
| 4 | `get_overview` | Top-5 busy process projection + shared system/GPU/history snapshot |
| 5 | `set_monitor_paused` | Pauses/resumes `SamplingHub` with gap sample + `"monitor-control"` event |
| 6 | `set_monitor_interval` | Clamps refresh cadence (`1000 -> 1500`, `[1500, 30000]`) |
| 7 | `read_preferences` | Atomic JSON persistence in app config dir with embedded defaults and validation |
| 8 | `update_preferences` | Validated patch merge, atomic write + rollback, `"preferences-change"` broadcast |
| 9 | `track_usage` | Allowlist-checked (`telemetry/events.json`), 30s rate limit, optional HTTPS POST |
| 10 | `analytics_configured` | Strict `https://.../v1/events` env validation (`false` by default) |
| 11 | `open_settings` | Pane validation, `"settings-pane"` event, focuses `"settings"` window |
| 12 | `settings_pane` | Returns active settings pane |
| 13 | `open_about` | Focuses `"about"` window, emits `"check-updates"` when requested |
| 14 | `configure_companion` | macOS `NSStatusBar` monochrome ghost template tray icon via `purego` + `keep_running` |
| 15 | `show_companion` | Shows & focuses `"overview"` window, emits `"companion-visibility": true` |
| 16 | `hide_companion` | Hides `"overview"` window, emits `"companion-visibility": false` |
| 17 | `open_main_window` | Validates process identity, shows `"main"`, emits `"open-process"` |
| 18 | `quit_app` | Cleanly terminates native `NSApplication` loop |

## Live `WKWebView` Verification

- Bundle built via `gouri build --dir ./gouri-backend`: `NeoHtop.app` (self-contained binary + `AppIcon.icns` + `Info.plist`).
- Live probe (`NeoHtop --e2e-probe --smoke-test`):
  - `uncaughtJsErrors`: `0`
  - `consoleErrors`: `0`
  - `brokenImages`: `0` (`16 / 16` images decoded, including native macOS `.app` icons)
  - Live data rendered: 12 CPU cores + per-core bars + sparklines, 24.0 GiB Memory, Apple M4 Pro GPU via IOKit, APFS Storage, System uptime/load averages, Network RX/TX rates, and 145+ real macOS processes.
- Visual capture: `./neohtop-gouri-live.png`.
