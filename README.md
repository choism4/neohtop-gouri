# NeoHtop on Gouri (`CGO_ENABLED=0` Pure Go)

A Zero-Cgo Pure Go port of [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) (MIT License) running the **exact unmodified upstream SvelteKit frontend** (`0` lines changed in `src/`) on macOS `WKWebView` via [Gouri](https://github.com/choism4/gouri).

![NeoHtop running live on macOS WKWebView with Pure Go Gouri backend](./neohtop-gouri-live.png)

## Upstream Attribution & License

All frontend UI, design, themes, icons, and original Tauri architecture belong to [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) under the [MIT License](./LICENSE). This showcase keeps `src/` completely untouched and replaces only the Rust backend (`src-tauri/`) with a 100% Pure Go (`CGO_ENABLED=0`) backend (`gouri-backend/`) plus opt-in Vite aliases (`GOURI=1`).

## Key Results (Apple M4 Pro, 12 Cores, Unthrottled)

Full methodology and raw trial numbers are documented in [BENCHMARK.md](./BENCHMARK.md).

| Metric | Rust Tauri v2 | Pure Go Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | ---: |
| Frontend `src/` edits | — | **0 lines** | Zero rewrite |
| Tauri commands implemented | 18 / 18 | **18 / 18 (0 stubs)** | 100% parity |
| External dependencies | 514 Cargo crates | **2 Go modules** (`gouri`, `purego`) | **257x fewer** |
| Clean debug build | 37.36 s | **4.36 s** | **8.6x faster** |
| 1-line incremental rebuild | 5.54 s | **0.39 s** | **14.3x faster** |
| Clean stripped release build | 99.47 s | **4.10 s** | **24.3x faster** |
| 20-worktree cache (debug + release) | 77.6 GiB | **245.9 MiB** (shared `GOCACHE`) | **323x smaller** |
| Debug / Release binary size | 82.63 / 5.75 MiB | **11.72 / 8.43 MiB** | 7.1x smaller debug |

## Architecture (Zero Cgo, Zero Stubs)

All native macOS telemetry and desktop integration in `gouri-backend/` is implemented in Pure Go (`CGO_ENABLED=0`, zero `import "C"`) via Go stdlib `syscall` and `github.com/ebitengine/purego`:

- **CPU / Memory / Swap / Network / Storage** (`sysmetrics_darwin.go`): Mach `host_processor_info`, `host_statistics64`, `sysctlbyname`, `syscall.Getfsstat`, and `getifaddrs` (`AF_LINK`).
- **Process Monitor & Control** (`procmonitor_darwin.go`): `libproc` (`proc_listallpids`, `proc_pidinfo`, `proc_pid_rusage`, `proc_pidpath`), `sysctl KERN_PROCARGS2`, `syscall.Kill`, and on-demand `lsof` local port indexing.
- **Apple Silicon GPU** (`gpu_darwin.go`): IOKit `IOAccelerator` + CoreFoundation `PerformanceStatistics` and `gpu-core-count`.
- **Native App Icons** (`icons_darwin.go`): AppKit `NSWorkspace.sharedWorkspace.iconForFile:` rendered to 64x64 `NSBitmapImageRep` PNG data URLs with a bounded LRU cache.
- **Menu Bar Companion & Multi-Window** (`companion_darwin.go`, `desktop.go`): `NSStatusBar` monochrome ghost template icon, native macOS `NSMenu`, and all 4 windows (`main`, `overview`, `settings`, `about`).
- **Tauri v2 Compatibility Layer**: Opt-in `GOURI=1` aliases in `vite.config.js` map `@tauri-apps/api/*`, `@tauri-apps/plugin-os`, and `@tauri-apps/plugin-shell` to `.gouri/tauri-compat/`.

## Build, Test, and Run

```sh
# 1. Build unmodified SvelteKit frontend with opt-in Gouri compat aliases
npm ci
GOURI=1 npm run build

# 2. Run Pure Go backend unit & schema parity tests
(cd gouri-backend && CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test -v ./...)

# 3. Package standalone macOS NeoHtop.app bundle
gouri build --dir ./gouri-backend --out ./dist-gouri

# 4. Launch NeoHtop.app
open ./dist-gouri/NeoHtop.app
```
