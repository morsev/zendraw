# ZenDraw Architecture

ZenDraw is a minimalist infinite drawing canvas built around a pure-Go core engine compiled to WebAssembly, a lightweight HTML5 Canvas2D shell, and a zero-CGO Windows WebView2 desktop host with atomic multi-file persistence.

## System Architecture

```mermaid
flowchart TB
    subgraph Desktop["Desktop Shell (cmd/desktop/main.go)"]
        WV["go-webview2 Window<br/>(DwmSetWindowAttribute + WM_SETICON)"]
        HTTP["Local HTTP Server<br/>(127.0.0.1:0)"]
        Embed["web.FS (go:embed)<br/>index.html, app.js, styles.css, main.wasm"]
        Store["storage.Store (internal/storage/files.go)<br/>%APPDATA%\\ZenDraw\\files\\"]
        WV <--> HTTP
        HTTP --> Embed
        HTTP <-->|/api/files, /api/scene| Store
    end

    subgraph Browser["Browser Shell (web/app.js + web/styles.css)"]
        Canvas["Canvas2D Renderer<br/>(120fps motion + idle gating)"]
        Textarea["Floating &lt;textarea&gt; Overlay<br/>(#text-editor, white-space: pre)"]
        Bridge["WASM JS Bridge<br/>(wasm_exec.js + window.ZenEngine)"]
        Canvas <--> Bridge
        Textarea -->|commitText / commitRectLabel| Bridge
        Bridge -.->|fetch / sendBeacon| HTTP
    end

    subgraph Core["Go WASM Core Engine (cmd/wasm/main.go + internal/engine)"]
        Engine["engine.Engine<br/>Scene, Camera, Tools, Undo/Redo"]
        Smooth["BuildStrokeOutline<br/>(Catmull-Rom + velocity width)"]
        Links["computeLinkGeometry<br/>(cardinalAnchor + Cubic Bezier)"]
        Engine --- Smooth
        Engine --- Links
    end

    WV --> Browser
    Bridge <-->|syscall/js + RenderState JSON| Engine
```

> **Note:** For browser-only development, `cmd/server/main.go` serves the same `web/` directory and `storage.Store` API over a configurable HTTP address (default `:8080`).

---

## Architectural Decisions & Trade-offs

### 1. Go 1.27 + WebAssembly (`GOOS=js GOARCH=wasm`) Core Engine

- **Decision:** Keep all document state (`Scene`, `Camera`, `Stroke`, `RectNode`, `TextNode`, `LinkNode`, `ImageNode`), coordinate transforms (`Camera.ScreenToWorld`, `Camera.WorldToScreen`), stroke ribbon generation (`BuildStrokeOutline`), spatial hit-testing (`hitTestText`, `hitTestRect`, `hitTestImage`, `hitTestStroke`, `hitTestLink`, `hitTestLinkable`, `hitTestResizeHandle`), and snapshot undo/redo (`undoStack`/`redoStack`, `maxHistory = 100`) inside zero-dependency Go (`internal/engine`).
- **Why:**
  - **Headless testability:** The entire geometry, selection, connector, and history pipeline runs under `go test ./...` in milliseconds with zero browser or DOM mocks.
  - **Predictable stroke math:** `BuildStrokeOutline` (`internal/engine/smoothing.go`) filters micro-jitter (`< 1.5` px), runs a zero-phase symmetric pass (`0.08 / 0.84 / 0.08`), computes velocity- and pressure-sensitive radii, subdivides with `catmullRom` / `catmullRomScalar`, and stitches left/right offset rails with rounded start/end caps inside Go rather than duplicating math in JS.
- **Trade-off:** Data crosses the JS/WASM boundary as serialized JSON rather than shared linear-memory structs, which is mitigated by dirty-flag snapshot batching.

### 2. Dirty-Flag Snapshot Bridge + Idle-Aware 120fps Canvas2D Motion Engine

- **Decision:** Batch engine-to-UI state updates behind `ZenEngine.getRenderState(false)` (`cmd/wasm/main.go`), which checks `eng.IsDirty()` and only marshals a `RenderState` JSON snapshot when `dirty` is `true` (clearing `e.dirty = false` inside `GetRenderState()`).
- **Why:**
  - **Zero per-draw-call bridge chatter:** Instead of issuing thousands of `syscall/js` calls per frame to draw strokes or read coordinates, JS receives a single consistent `RenderState` snapshot only when input or tool state mutates.
  - **Fluid motion with ~0% idle CPU:** In `web/app.js`, `frameLoop` runs on `requestAnimationFrame` and interpolates `displayCam` smoothly toward `state.camera` (`camAlpha = 1 - Math.exp(-20 * dt)`, snapping within `0.05` px / `0.0002` zoom) while locking `animSelBox` 1:1 with zero lerp lag whenever `state.isDragging` is `true` (otherwise lerping at `1 - Math.exp(-24 * dt)`). `appearMap` animates newly added elements over `POP_IN_DURATION_MS = 220` ms. When nothing is dirty and no camera settling, selection box animation, pop-in, hover transition, active link, or eraser trail is active, `render()` is skipped completely.
- **Trade-off:** Full-scene JSON serialization scales with scene size; acceptable for interactive diagramming/sketching scenes and trivial to optimize later with incremental diffs if ever needed.

### 3. Pure-Go WebView2 (`go-webview2`, Zero CGO) + `go:embed`

- **Decision:** Bundle all frontend assets (`web/embed.go` `//go:embed`) into a pure-Go Windows executable (`cmd/desktop/main.go`) using `github.com/jchv/go-webview2` and a loopback HTTP server (`127.0.0.1:0`), built with `-ldflags="-H=windowsgui"`.
- **Why:**
  - **Small standalone footprint, zero native toolchain:** Produces a ~15 MB standalone `zendraw.exe` without Electron's Chromium bundle and without requiring CGO, GCC, or Rust toolchains.
  - **Native Windows 11 integration:** `cmd/desktop/main.go` uses `syscall.NewLazyDLL` to prevent white-flash startup via `setInitialBackground` (`CreateSolidBrush` + `SetClassLongPtrW` with `colorBg0A0A0A = 0x000A0A0A`), styles the Windows 11 frame via `applyDarkTitleBar` (`dwmapi.dll` `DwmSetWindowAttribute` for `dwmwaUseImmersiveDarkMode = 20`, `dwmwaBorderColor = 34` = `#1E1E1E`, `dwmwaCaptionColor = 35` = `#0A0A0A`), and generates crisp 32x32 and 48x48 window icons programmatically via `buildZenDrawIconICO` + `CreateIconFromResourceEx` + `SendMessageW` (`wmSetIcon = 0x0080`).
  - **Self-contained GUI installer:** `cmd/installer/main.go` embeds `assets/zendraw.exe` and `assets/zendraw.ico` in a 460x340 WebView2 setup wizard (`ZenDraw Setup`), installing to `%LOCALAPPDATA%\ZenDraw` without admin rights, creating Start Menu and optional Desktop shortcuts, writing `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\ZenDraw`, and supporting `--uninstall`.
- **Trade-off:** Targets Windows 10/11 machines with the WebView2 Runtime present (pre-installed on Windows 11 and modern Windows 10); cross-platform users can run the browser shell via `go run ./cmd/server`.

### 4. Atomic Multi-File Disk Persistence (`internal/storage/files.go`)

- **Decision:** Persist project files on disk under `%APPDATA%\ZenDraw\` (`index.json` + `files/<id>.json`) through `storage.Store` and `/api/files`, `/api/files/{id}`, and `/api/scene`.
- **Why:**
  - **Ephemeral port origin isolation:** `cmd/desktop/main.go` listens on `127.0.0.1:0` to avoid port conflicts, which changes the HTTP origin on every launch and breaks `localStorage` persistence across restarts.
  - **Crash-safe writes & large images:** `Store` guards state with `sync.Mutex` and writes every index and scene update via `atomicWrite` (`os.CreateTemp` in the target directory followed by `os.Rename`), supporting `maxSceneBytes = 64 << 20` (64 MiB) for pasted base64 screenshots.
  - **Close flush & legacy migration:** `web/app.js` binds `beforeunload` and `visibilitychange` (`hidden`) to `beaconSave()`, using `navigator.sendBeacon` to flush the active scene before the window exits. On initialization without an `index.json`, `NewStore` automatically migrates any legacy `scene.json` into `files/main.json`.
- **Trade-off:** Requires the local HTTP server (`cmd/desktop` or `cmd/server`) to be running for disk persistence, with `localStorage` kept as a fallback cache in `web/app.js`.

### 5. Native `<textarea>` Overlay & Dual Line-Height Metrics

- **Decision:** Render committed text on Canvas2D, but mount a floating native `<textarea id="text-editor">` with `white-space: pre` (`web/styles.css`) during active text and box-label editing.
- **Why:**
  - **Native OS text editing:** Provides full IME composition, native caret blinking, word selection, and clipboard shortcuts without re-implementing a text engine on `<canvas>`, while `white-space: pre` prevents soft-wrap jitter between DOM layout and Canvas2D line splitting.
  - **Exact Canvas/DOM parity:** Both `<textarea>` auto-sizing (`computeTextBlockHeight`, `resizeTextEditor`) and Canvas2D rendering share `SINGLE_LINE_RATIO = 1.12` (single-line height) and `MULTI_LINE_STEP = 1.32` (multi-line baseline step).
  - **Centered box labels:** Double-clicking a `RectNode` (`Engine.OnDoubleClick` sets `editingRectID`) switches to `#text-editor.rect-label-editor` centered over the rectangle (`positionRectLabelEditor`) and saves via `Engine.CommitRectLabel` (defaulting `FontSize` to `16` when unset).
- **Trade-off:** Slight sub-pixel font rasterization differences can occur between DOM `<textarea>` and Canvas2D on zoom, minimized by matching `JetBrains Mono` metrics and screen-space font sizing.

### 6. Cardinal Side-Center Anchoring + Cubic Bezier S-Curves

- **Decision:** Route bound connectors (`LinkNode`) using cardinal side-center anchoring (`cardinalAnchor`) and 2-control-point Cubic Bezier S-curves (`Control`, `Control2`) inside `Engine.computeLinkGeometry` (`internal/engine/engine.go`).
- **Why:**
  - **Clean diagram routing:** Replacing diagonal ray-to-corner box intersections and single-control quadratic curves eliminates awkward corner attachments and pinched bends. `computeLinkGeometry` compares center-to-center delta (`math.Abs(dx) >= math.Abs(dy)*0.55`) to choose horizontal vs. vertical exit normals (`nFrom`, `nTo`), pads connected bounds by `5` world units (`padRect(rect, 5)`), and anchors endpoints cleanly at cardinal side centers.
  - **Balanced S-curves & crisp arrowheads:** `Control` and `Control2` extend along `nFrom` and `nTo` by `clamp(span*0.45, 28, 140)` (or `chord * 0.35` when `chord < 36`), rendered by `drawLink` in `web/app.js` with `ctx.bezierCurveTo` and an open-chevron arrowhead (`headLen = 9.5`, `spread = Math.PI / 5.2`) aligned to the final curve tangent.
- **Trade-off:** Automatic cardinal routing prioritizes clean orthogonal entry/exit over manual per-link control handle dragging.
