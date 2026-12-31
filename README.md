# NeoHtop on Gouri (`CGO_ENABLED=0` Pure Go)

A Zero-Cgo Pure Go port of [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) (MIT License) running the **exact unmodified upstream SvelteKit frontend** (`0` lines changed in `src/`) on [Gouri `v0.13.0`](https://github.com/choism4/gouri).

![NeoHtop running live on macOS WKWebView with Pure Go Gouri backend](./neohtop-gouri-live.png)

## Upstream Attribution & License

All frontend UI, design, themes, icons, and original Tauri architecture belong to [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) under the [MIT License](./LICENSE). This repository keeps `src/` completely untouched (`0` lines changed) and replaces the Rust backend (`src-tauri/`) with a 100% Pure Go (`CGO_ENABLED=0`) backend (`gouri-backend/`) plus opt-in Vite aliases (`GOURI=1`).

## Architecture (Zero Cgo, Cross-OS, Capability-Scoped)

All telemetry, window orchestration, security enforcement, and desktop integration in `gouri-backend/` compile cleanly with `CGO_ENABLED=0` across **macOS (`darwin`)**, **Linux (`linux`)**, and **Windows (`windows`)**:

- **Per-Window Capability Isolation (`capabilities.go`)**: Enforces fail-closed `ipc.IPCPolicy` (`DefaultDeny: true`) matching upstream `src-tauri/capabilities/{default,overview,settings}.json`:
  - `overview`: `core`/window/event + read-only telemetry (`get_overview`, `get_processes`, `get_process_icons`, `set_monitor_paused`, `open_main_window`, `hide_companion`, `quit_app`) — rejects `fs`, `shell`, `kill_process`, `update_preferences` with `ERR_PERMISSION_DENIED`.
  - `settings` / `about`: `core:app` version, `set_theme`, `event`, preferences (`read_preferences`, `update_preferences`, `settings_pane`, `analytics_configured`, `track_usage`) — rejects `fs`, `shell`, `kill_process`, `get_processes`.
  - `main`: explicit allowlist for all 18 commands plus HTTPS/HTTP-only `plugin:shell|open` (no `file://`, no `plugin:fs`, no `plugin:dialog`, no `plugin:clipboard`).
- **Cross-Window Events & Navigation (`main.go`, `.gouri/tauri-compat/`)**: Registers `plugin:event|emit` and `plugin:event|emit_to` so `theme-change` and `preferences-runtime-*` synchronize across all 4 windows (`main`, `overview`, `settings`, `about`), and routes external `<a target="_blank">` clicks through `OnNavigation` to the system browser.
- **macOS (`*_darwin.go`)**:
  - **System & GPU** (`sysmetrics_darwin.go`, `gpu_darwin.go`): Mach `host_processor_info`, `host_statistics64`, `sysctlbyname`, `syscall.Getfsstat`, `getifaddrs` (`AF_LINK`), and IOKit `IOAccelerator` via `purego`.
  - **Processes & Sockets** (`procmonitor_darwin.go`): `libproc` (`proc_listallpids`, `proc_pidinfo`, `proc_pid_rusage`, `proc_pidpath`, `PROC_PIDVNODEPATHINFO` for `Root`), `sysctl KERN_PROCARGS2` with dynamic buffer growth up to 256 KiB and full uncapped `environ`, `syscall.Kill`, and in-process `libproc` (`PROC_PIDLISTFDS` / `PROC_PIDFDSOCKETINFO`) socket port discovery.
  - **Icons** (`icons_darwin.go`): Deduplicated `ResolveBatch` with Pure Go `.icns` PNG extraction off the main thread and a single batched `NSWorkspace`/`NSBitmapImageRep` fallback for `Assets.car`-only bundles.
  - **Tray & Popover** (`companion_darwin.go`): `NSStatusBar` monochrome ghost template icon, live `NSMenu` right-click menu (`Show overview`, `Open NeoHtop`, `Quit NeoHtop`), anchored placement below the menu-bar icon, declarative frameless/alwaysOnTop/skipTaskbar/shadowless `overview` styling, blur auto-hide (`WithOnWindowFocusChanged`), and `hudWindow` vibrancy on `main`.
- **Linux (`*_linux.go`)**: Pure Go `/proc` (`stat`, `meminfo`, `loadavg`, `uptime`, `cpuinfo`, `net/dev`, `self/mounts`, `<pid>/{stat,status,io,cmdline,environ,exe,root,fd}`), `/proc/net/{tcp,tcp6,udp,udp6}` socket port mapping, `syscall.Statfs`, and `/sys/class/drm` GPU telemetry.
- **Windows (`*_windows.go`)**: Pure Go `CGO_ENABLED=0` Win32 `syscall` (`GetSystemTimes`, `GlobalMemoryStatusEx`, `GetPerformanceInfo`, `GetIfTable`, `RtlGetVersion`, `CreateToolhelp32Snapshot`, `GetProcessTimes`, `GetProcessMemoryInfo`, `GetProcessIoCounters`, `GetExtendedTcpTable`/`GetExtendedUdpTable`, Registry display adapter metadata).
- **Build-Time Telemetry (`telemetry.go`)**: `analyticsEndpoint` is injected only at link time (`-ldflags "-X main.analyticsEndpoint=https://..."`), never via runtime environment variables.

## Build, Test, and Run

```sh
# 1. Build unmodified SvelteKit frontend with opt-in Gouri compat aliases
npm ci
GOURI=1 npm run build && rm -rf gouri-backend/dist && cp -R build gouri-backend/dist

# 2. Verify Zero-Cgo vet, tests, and 3-OS cross-compilation
(cd gouri-backend && \
  CGO_ENABLED=0 go vet ./... && \
  CGO_ENABLED=0 go test -count=1 -v ./... && \
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./... && \
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...)

# 3. Package standalone macOS NeoHtop.app bundle (requires Gouri v0.13.0 CLI)
go install github.com/choism4/gouri/cmd/gouri@v0.13.0
gouri build --dir ./gouri-backend --out ./dist-gouri

# 4. Launch NeoHtop.app
open ./dist-gouri/NeoHtop.app
```

## Benchmark Notes

Apple M4 Pro comparison measurements between Rust Tauri v2 and Pure Go Gouri are recorded in [BENCHMARK.md](./BENCHMARK.md).
