<div align="center">
  <img src="web/icon.svg" width="56" alt="ZenDraw Logo" />
  <h1>ZenDraw</h1>
  <p>Minimalist infinite drawing canvas powered by Go, WebAssembly &amp; WebView2</p>

  ![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)
  ![WebAssembly](https://img.shields.io/badge/WebAssembly-WASM-654FF0?style=flat-square&logo=webassembly&logoColor=white)
  ![WebView2](https://img.shields.io/badge/WebView2-Windows-0078D4?style=flat-square&logo=windows&logoColor=white)
  ![Zero CGO](https://img.shields.io/badge/Zero_CGO-Pure_Go-2EA44F?style=flat-square)
</div>

![ZenDraw Architecture Diagram](docs/screenshots/hero-architecture.png)

## Features

- **Smooth Catmull-Rom Freehand Strokes** — Velocity-sensitive stroke ribbons with Catmull-Rom spline interpolation for natural ink rendering.
- **Rounded Boxes & Centered Labels** — Draw rounded rectangles (`Shift` to constrain square) and double-click any box to edit centered **JetBrains Mono** labels.
- **Pro-Grade Smart Connectors** — Cubic Bezier S-curve connectors with automatic cardinal anchoring that stay attached to boxes during moves and resizes.
- **Direct Manipulation** — Interactive corner resize handles and 1:1 zero-lag selection dragging across the infinite pan/zoom canvas.
- **Native Screenshot & Image Paste** — Press `Ctrl+V` or drag-and-drop images directly onto the canvas for instant visual annotation.
- **Multi-File Workspace & Command Palette** — Persistent project files stored in `%APPDATA%\ZenDraw\files\` alongside a VS Code-style Command Palette (`Ctrl+Shift+P` / `Ctrl+P`) for fast command execution and file switching.

### Screenshots

| Command Palette | System Flow | Sketch Notes |
| :---: | :---: | :---: |
| ![Command Palette](docs/screenshots/command-palette.png) | ![System Flow](docs/screenshots/system-flow.png) | ![Sketch Notes](docs/screenshots/sketch-notes.png) |
| *VS Code-style command & quick-open palette (`Ctrl+Shift+P` / `Ctrl+P`)* | *Boxes, cardinal Cubic Bezier connectors, and JetBrains Mono labels* | *Freehand Catmull-Rom ink strokes and annotations* |

## Installation (Windows)

Download the latest release from [GitHub Releases](https://github.com/morsev/zendraw/releases/latest):

- **Option 1 — Windows Installer:** Download and run `ZenDraw-Setup.exe` from the [latest release](https://github.com/morsev/zendraw/releases/latest) for a self-contained setup with Start Menu & Desktop shortcuts and an Add/Remove Programs entry (no admin rights required).
- **Option 2 — Portable Binary:** Download and run `zendraw.exe` from the [latest release](https://github.com/morsev/zendraw/releases/latest) directly as a standalone portable executable.

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `1` / `V` | Select |
| `2` / `D` / `P` | Freehand Draw |
| `3` / `R` | Rounded Box (`Shift` for square) |
| `4` / `T` | Text (`Double-click` box for centered label) |
| `5` / `L` / `A` | Smart Link |
| `6` / `E` | Eraser |
| `Ctrl+Shift+P` | Command Palette (Commands) |
| `Ctrl+P` | Quick Open File |
| `Ctrl+N` | New Project File |
| `Ctrl+A` / `Ctrl+C` / `Ctrl+V` / `Ctrl+D` | Select All / Copy / Paste (objects or OS screenshot) / Duplicate |
| `Ctrl+Z` / `Ctrl+Shift+Z` / `Ctrl+Y` | Undo / Redo |
| `Space + Drag` / `Ctrl + Wheel` / `0` | Pan / Zoom / Reset Camera |
| `Ctrl+S` / `Delete` | Export JSON / Delete Selected |

## Architecture

ZenDraw pairs a lightweight HTML5 Canvas2D shell with a pure-Go WebAssembly state and geometry engine (`internal/engine`), backed by local JSON project storage (`internal/storage`) embedded into a native WebView2 desktop host (`cmd/desktop`) or local HTTP server (`cmd/server`).

```mermaid
flowchart LR
    Client["Client Shell (Canvas2D)"] <--> Engine["Go WASM Engine"]
    Engine <--> Store["Local Project Store"]
```

### Architectural Decisions

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the full system diagram and deep dive.

| Area | Decision | Rationale |
| :--- | :--- | :--- |
| **Core Engine** | Pure-Go `internal/engine` compiled to `GOOS=js GOARCH=wasm` | Zero-dependency geometry, Catmull-Rom smoothing, hit-testing, and `maxHistory = 100` undo/redo testable via headless `go test ./...` |
| **Render Bridge** | Dirty-flag `getRenderState(false)` + idle-gated 120fps Canvas2D | Avoids per-draw-call `syscall/js` chatter; `displayCam` spring interpolation and `isDragging` 1:1 lock keep rest CPU near 0% |
| **Desktop Shell** | Pure-Go `go-webview2` (zero CGO) + `go:embed` | Produces a ~15 MB standalone `zendraw.exe` with Windows 11 dark titlebar (`#0A0A0A`), programmatic ICO, and GUI installer (`cmd/installer`) |
| **Persistence** | Atomic multi-file JSON store in `%APPDATA%\ZenDraw\files\` | Survives `127.0.0.1:0` ephemeral port changes, supports `64 MiB` scenes for screenshots, flushes via `sendBeacon`, and migrates legacy `scene.json` |
| **Text Editing** | Floating `<textarea>` (`white-space: pre`) + dual line-height metrics | Native IME/caret/selection with exact `1.12` / `1.32` Canvas2D line-height parity and double-click `RectNode` labels |
| **Connectors** | Cardinal side-center anchoring + Cubic Bezier S-curves | `computeLinkGeometry` + `cardinalAnchor` produce clean orthogonal entry/exit with 2-control-point curves and open-chevron arrows |

## Build from Source

Requires **Go 1.27** on Windows (for `WebView2` desktop & installer builds; zero CGO required).

Run the full build script (`build.ps1`) to execute tests and produce `web/main.wasm`, `zendraw.exe`, and `dist/ZenDraw-Setup.exe`:

```powershell
.\build.ps1
```

Run the Go test suite:

```powershell
go test ./...
```

Run the browser dev server directly:

```powershell
go run ./cmd/server
```
