(() => {
  "use strict";

  const STORAGE_KEY = "zendraw:scene";
  const SCENE_KEY_PREFIX = "zendraw:scene:";
  const MONO_FONT = "'JetBrains Mono', monospace";
  const SINGLE_LINE_RATIO = 1.12;
  const MULTI_LINE_STEP = 1.32;
  const GRID_SPACING = 28;
  const POP_IN_DURATION_MS = 220;
  const ERASER_TRAIL_MAX_AGE_MS = 220;

  const canvas = document.getElementById("canvas");
  const ctx = canvas.getContext("2d", { alpha: false });
  const toolbar = document.getElementById("toolbar");
  const brandMark = document.getElementById("brand-mark");
  const activeFileNameEl = document.getElementById("active-file-name");
  const topActions = document.getElementById("top-actions");
  const toolIndicator = document.getElementById("tool-indicator");
  const textEditor = document.getElementById("text-editor");
  const zoomPill = document.getElementById("zoom-pill");
  const paletteBackdrop = document.getElementById("palette-backdrop");
  const paletteModal = document.getElementById("palette-modal");
  const paletteInput = document.getElementById("palette-input");
  const paletteList = document.getElementById("palette-list");
  const paletteHighlight = document.getElementById("palette-highlight");

  const toolButtons = Array.from(document.querySelectorAll(".tool-btn[data-tool]"));
  const colorButtons = Array.from(document.querySelectorAll(".color-btn[data-color]"));
  const sizeButtons = Array.from(document.querySelectorAll(".size-btn[data-size]"));
  const btnUndo = document.getElementById("btn-undo");
  const btnRedo = document.getElementById("btn-redo");
  const btnExport = document.getElementById("btn-export");
  const btnClear = document.getElementById("btn-clear");

  let dpr = window.devicePixelRatio || 1;
  let forceRender = true;
  let spaceDown = false;
  let isInteracting = false;
  let isPanningInteraction = false;
  let lastState = null;
  let activeEditingId = "";
  let activeEditingKind = "";
  let isCommittingText = false;
  let saveTimer = null;
  let lastFrameTime = performance.now();

  // Multi-file project state
  let fileIndex = {
    activeId: "main",
    files: [{ id: "main", name: "main", updatedAt: Date.now() }],
  };
  let activeFileId = "main";
  let hasFilesApi = false;

  // Command palette state
  let paletteOpen = false;
  let promptMode = null; // "create" | "rename" | null
  let promptTargetId = "";
  let paletteItems = [];
  let paletteSelectedIdx = 0;

  // Image cache (dataUrl -> { img, loaded, error })
  const imageCache = new Map();

  // Motion engine state
  const displayCam = { x: 0, y: 0, zoom: 1, initialized: false };
  const lastEditorCam = { x: NaN, y: NaN, zoom: NaN };
  let animSelBox = { x: 0, y: 0, w: 0, h: 0, alpha: 0 };
  const appearMap = new Map();
  const knownElementIds = new Set();
  let initialSceneSeeded = false;

  let activeHoverId = "";
  let hoverAlpha = 0;

  const eraserTrail = [];
  let eraserSeq = 0;

  const measureCanvas = document.createElement("canvas");
  const measureCtx = measureCanvas.getContext("2d");

  function getActiveCam(state) {
    if (displayCam.initialized) return displayCam;
    return (state && state.camera) || { x: 0, y: 0, zoom: 1 };
  }

  function updateToolIndicator(tool) {
    if (!toolIndicator) return;
    const activeBtn =
      toolButtons.find((b) => b.dataset.tool === tool) ||
      toolButtons.find((b) => b.classList.contains("active"));
    if (!activeBtn) return;
    toolIndicator.style.width = `${activeBtn.offsetWidth}px`;
    toolIndicator.style.transform = `translateX(${activeBtn.offsetLeft}px)`;
  }

  function resizeCanvas() {
    dpr = window.devicePixelRatio || 1;
    const width = Math.max(1, Math.floor(window.innerWidth));
    const height = Math.max(1, Math.floor(window.innerHeight));
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
    updateToolIndicator(lastState ? lastState.tool : "draw");
    forceRender = true;
  }

  function updateActiveFileBadge() {
    if (!activeFileNameEl) return;
    const meta = fileIndex.files.find((f) => f.id === activeFileId);
    activeFileNameEl.textContent = (meta && meta.name) || activeFileId || "main";
  }

  async function refreshFileIndex() {
    try {
      const res = await fetch("/api/files", { cache: "no-store" });
      if (res.ok) {
        const data = await res.json();
        if (data && Array.isArray(data.files)) {
          hasFilesApi = true;
          fileIndex = data;
          if (!fileIndex.files.some((f) => f.id === activeFileId)) {
            activeFileId = data.activeId || (data.files[0] && data.files[0].id) || "main";
          }
          updateActiveFileBadge();
          return true;
        }
      }
    } catch (_) {
      // Ignore network errors and keep fallback behavior.
    }
    return false;
  }

  async function saveNow() {
    if (!window.ZenEngine) return;
    clearTimeout(saveTimer);
    try {
      const json = window.ZenEngine.exportJSON();
      if (!json) return;
      try {
        localStorage.setItem(SCENE_KEY_PREFIX + activeFileId, json);
        if (activeFileId === "main" || !hasFilesApi) {
          localStorage.setItem(STORAGE_KEY, json);
        }
      } catch (_) {
        // Ignore storage quota errors.
      }
      const endpoint = hasFilesApi
        ? `/api/files/${encodeURIComponent(activeFileId)}`
        : "/api/scene";
      try {
        const res = await fetch(endpoint, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: json,
        });
        if (res.status === 404 && hasFilesApi) {
          await fetch("/api/scene", {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: json,
          }).catch(() => {});
        } else if (res.ok) {
          const meta = fileIndex.files.find((f) => f.id === activeFileId);
          if (meta) meta.updatedAt = Date.now();
        }
      } catch (_) {
        // Ignore network errors.
      }
    } catch (_) {
      // Ignore serialization errors.
    }
  }

  function scheduleSave() {
    if (!window.ZenEngine) return;
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => {
      saveNow();
    }, 300);
  }

  function beaconSave() {
    if (!window.ZenEngine) return;
    try {
      const json = window.ZenEngine.exportJSON();
      if (!json) return;
      try {
        localStorage.setItem(SCENE_KEY_PREFIX + activeFileId, json);
        if (activeFileId === "main" || !hasFilesApi) {
          localStorage.setItem(STORAGE_KEY, json);
        }
      } catch (_) {
        // Ignore storage quota errors.
      }
      if (navigator.sendBeacon) {
        const endpoint = hasFilesApi
          ? `/api/files/${encodeURIComponent(activeFileId)}`
          : "/api/scene";
        navigator.sendBeacon(endpoint, json);
      }
    } catch (_) {
      // Ignore serialization errors.
    }
  }

  function downloadScene() {
    if (!window.ZenEngine) return;
    const json = window.ZenEngine.exportJSON();
    if (!json) return;
    const meta = fileIndex.files.find((f) => f.id === activeFileId);
    const baseName = ((meta && meta.name) || activeFileId || "drawing")
      .replace(/[^a-zA-Z0-9._-]+/g, "-")
      .replace(/^-+|-+$/g, "") || "drawing";
    const blob = new Blob([json], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${baseName}.zendraw.json`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  }

  function worldToScreen(cam, wx, wy) {
    return {
      x: wx * cam.zoom + cam.x,
      y: wy * cam.zoom + cam.y,
    };
  }

  function screenToWorld(cam, sx, sy) {
    return {
      x: (sx - cam.x) / cam.zoom,
      y: (sy - cam.y) / cam.zoom,
    };
  }

  function computeTextBlockHeight(lineCount, fontSize) {
    if (lineCount <= 1) {
      return Math.ceil(fontSize * SINGLE_LINE_RATIO);
    }
    return Math.ceil((lineCount - 1) * fontSize * MULTI_LINE_STEP + fontSize * SINGLE_LINE_RATIO);
  }

  function resizeTextEditor(fontSizeScreen) {
    if (!textEditor || textEditor.hidden) return;
    const lines = (textEditor.value || "").split("\n");
    measureCtx.font = `${fontSizeScreen}px ${MONO_FONT}`;
    let maxWidth = 0;
    for (const line of lines) {
      const w = measureCtx.measureText(line || " ").width;
      if (w > maxWidth) maxWidth = w;
    }
    textEditor.style.lineHeight =
      lines.length <= 1 ? String(SINGLE_LINE_RATIO) : String(MULTI_LINE_STEP);
    const contentH = computeTextBlockHeight(lines.length, fontSizeScreen);
    textEditor.style.width = `${Math.max(12, Math.ceil(maxWidth + 4)) + 12}px`;
    textEditor.style.height = `${contentH + 8}px`;
  }

  function positionTextEditor(node, cam) {
    const pos = worldToScreen(cam, node.x, node.y);
    const fontSizeScreen = Math.max(8, node.fontSize * cam.zoom);
    textEditor.style.left = `${pos.x - 6}px`;
    textEditor.style.top = `${pos.y - 4}px`;
    textEditor.style.fontSize = `${fontSizeScreen}px`;
    textEditor.style.color = node.color || "#E2E2E2";
    resizeTextEditor(fontSizeScreen);
  }

  function positionRectLabelEditor(rect, cam) {
    const fontSizeScreen = Math.max(8, (rect.fontSize || 16) * cam.zoom);
    const lines = (textEditor.value || "").split("\n");
    measureCtx.font = `${fontSizeScreen}px ${MONO_FONT}`;
    let maxWidth = 0;
    for (const line of lines) {
      const w = measureCtx.measureText(line || " ").width;
      if (w > maxWidth) maxWidth = w;
    }
    const innerW = Math.max(Math.ceil(maxWidth + 16), Math.round(rect.w * cam.zoom - 12), 48);
    const contentH = computeTextBlockHeight(lines.length, fontSizeScreen) + 8;
    const screenCenter = worldToScreen(cam, rect.x + rect.w / 2, rect.y + rect.h / 2);

    textEditor.style.left = `${screenCenter.x - innerW / 2}px`;
    textEditor.style.top = `${screenCenter.y - contentH / 2}px`;
    textEditor.style.width = `${innerW}px`;
    textEditor.style.height = `${contentH}px`;
    textEditor.style.fontSize = `${fontSizeScreen}px`;
    textEditor.style.lineHeight =
      lines.length <= 1 ? String(SINGLE_LINE_RATIO) : String(MULTI_LINE_STEP);
    textEditor.style.color = rect.color || "#E2E2E2";
  }

  function resetEditorCam() {
    lastEditorCam.x = NaN;
    lastEditorCam.y = NaN;
    lastEditorCam.zoom = NaN;
  }

  function syncTextEditor(state) {
    const editingTextId = state.editingTextId || "";
    const editingRectId = state.editingRectId || "";
    const editingId = editingTextId || editingRectId;
    if (!editingId) {
      if (activeEditingId || activeEditingKind) {
        activeEditingId = "";
        activeEditingKind = "";
        textEditor.classList.remove("rect-label-editor");
        textEditor.hidden = true;
        resetEditorCam();
      }
      return;
    }

    const cam = getActiveCam(state);
    if (editingRectId) {
      const rects = (state.scene && state.scene.rects) || [];
      const rect = rects.find((r) => r.id === editingRectId);
      if (!rect) {
        activeEditingId = "";
        activeEditingKind = "";
        textEditor.classList.remove("rect-label-editor");
        textEditor.hidden = true;
        resetEditorCam();
        return;
      }

      if (editingId !== activeEditingId || activeEditingKind !== "rect") {
        activeEditingId = editingId;
        activeEditingKind = "rect";
        textEditor.classList.add("rect-label-editor");
        textEditor.value = rect.label || "";
        textEditor.hidden = false;
        positionRectLabelEditor(rect, cam);
        lastEditorCam.x = cam.x;
        lastEditorCam.y = cam.y;
        lastEditorCam.zoom = cam.zoom;
        requestAnimationFrame(() => {
          if (!textEditor.hidden) {
            textEditor.focus();
            const len = textEditor.value.length;
            textEditor.setSelectionRange(len, len);
          }
        });
      } else if (!textEditor.hidden) {
        if (
          cam.x !== lastEditorCam.x ||
          cam.y !== lastEditorCam.y ||
          cam.zoom !== lastEditorCam.zoom
        ) {
          positionRectLabelEditor(rect, cam);
          lastEditorCam.x = cam.x;
          lastEditorCam.y = cam.y;
          lastEditorCam.zoom = cam.zoom;
        }
      }
      return;
    }

    const texts = (state.scene && state.scene.texts) || [];
    const node = texts.find((t) => t.id === editingTextId);
    if (!node) {
      activeEditingId = "";
      activeEditingKind = "";
      textEditor.classList.remove("rect-label-editor");
      textEditor.hidden = true;
      resetEditorCam();
      return;
    }

    if (editingId !== activeEditingId || activeEditingKind !== "text") {
      activeEditingId = editingId;
      activeEditingKind = "text";
      textEditor.classList.remove("rect-label-editor");
      textEditor.value = node.content || "";
      textEditor.hidden = false;
      positionTextEditor(node, cam);
      lastEditorCam.x = cam.x;
      lastEditorCam.y = cam.y;
      lastEditorCam.zoom = cam.zoom;
      requestAnimationFrame(() => {
        if (!textEditor.hidden) {
          textEditor.focus();
          const len = textEditor.value.length;
          textEditor.setSelectionRange(len, len);
        }
      });
    } else if (!textEditor.hidden) {
      if (
        cam.x !== lastEditorCam.x ||
        cam.y !== lastEditorCam.y ||
        cam.zoom !== lastEditorCam.zoom
      ) {
        positionTextEditor(node, cam);
        lastEditorCam.x = cam.x;
        lastEditorCam.y = cam.y;
        lastEditorCam.zoom = cam.zoom;
      }
    }
  }

  function commitActiveText() {
    if (isCommittingText || !activeEditingId || !window.ZenEngine) return;
    isCommittingText = true;
    const id = activeEditingId;
    const kind = activeEditingKind;
    const content = textEditor.value;

    if (kind === "rect") {
      activeEditingId = "";
      activeEditingKind = "";
      textEditor.classList.remove("rect-label-editor");
      textEditor.hidden = true;
      resetEditorCam();
      window.ZenEngine.commitRectLabel(id, content);
      isCommittingText = false;
      flushEngineState();
      return;
    }

    const texts = (lastState && lastState.scene && lastState.scene.texts) || [];
    const node = texts.find((t) => t.id === id);
    const fontSize = (node && node.fontSize) || 18;
    const lines = content.split("\n");

    measureCtx.font = `${fontSize}px ${MONO_FONT}`;
    let maxLineWidth = 0;
    for (const line of lines) {
      const w = measureCtx.measureText(line).width;
      if (w > maxLineWidth) maxLineWidth = w;
    }
    const worldW = Math.max(10, Math.ceil(maxLineWidth + 2));
    const worldH = Math.max(14, computeTextBlockHeight(lines.length, fontSize));

    activeEditingId = "";
    activeEditingKind = "";
    textEditor.classList.remove("rect-label-editor");
    textEditor.hidden = true;
    resetEditorCam();
    window.ZenEngine.commitText(id, content, worldW, worldH);
    isCommittingText = false;
    flushEngineState();
  }

  function syncUI(state) {
    for (const btn of toolButtons) {
      btn.classList.toggle("active", btn.dataset.tool === state.tool);
    }
    updateToolIndicator(state.tool);

    const activeColor = (state.color || "").toUpperCase();
    for (const btn of colorButtons) {
      btn.classList.toggle("active", (btn.dataset.color || "").toUpperCase() === activeColor);
    }

    let closestSizeBtn = null;
    let bestDiff = Infinity;
    for (const btn of sizeButtons) {
      const val = parseFloat(btn.dataset.size || "0");
      const diff = Math.abs(val - state.strokeSize);
      if (diff < bestDiff) {
        bestDiff = diff;
        closestSizeBtn = btn;
      }
    }
    for (const btn of sizeButtons) {
      btn.classList.toggle("active", btn === closestSizeBtn);
    }

    btnUndo.disabled = !state.canUndo;
    btnRedo.disabled = !state.canRedo;
    zoomPill.textContent = `${Math.round((state.camera.zoom || 1) * 100)}%`;

    if (spaceDown && state.cursor !== "grabbing") {
      canvas.style.cursor = "grab";
    } else {
      canvas.style.cursor = state.cursor || "default";
    }

    syncTextEditor(state);
  }

  function easeOutBack(t) {
    const c1 = 1.70158;
    const c3 = c1 + 1;
    return 1 + c3 * Math.pow(t - 1, 3) + c1 * Math.pow(t - 1, 2);
  }

  function roundedRectPath(context, x, y, w, h, r) {
    const radius = Math.max(0, Math.min(r, w / 2, h / 2));
    context.beginPath();
    if (typeof context.roundRect === "function") {
      context.roundRect(x, y, w, h, radius);
    } else {
      context.moveTo(x + radius, y);
      context.lineTo(x + w - radius, y);
      context.arcTo(x + w, y, x + w, y + radius, radius);
      context.lineTo(x + w, y + h - radius);
      context.arcTo(x + w, y + h, x + w - radius, y + h, radius);
      context.lineTo(x + radius, y + h);
      context.arcTo(x, y + h, x, y + h - radius, radius);
      context.lineTo(x, y + radius);
      context.arcTo(x, y, x + radius, y, radius);
      context.closePath();
    }
  }

  function syncScenePopIns(scene, now) {
    const currentIds = new Set();
    const groups = [
      scene.images || [],
      scene.strokes || [],
      scene.rects || [],
      scene.links || [],
      scene.texts || [],
    ];

    for (const list of groups) {
      for (const el of list) {
        if (!el || !el.id) continue;
        currentIds.add(el.id);
        if (!knownElementIds.has(el.id)) {
          knownElementIds.add(el.id);
          if (initialSceneSeeded) {
            appearMap.set(el.id, now);
          }
        }
      }
    }

    initialSceneSeeded = true;

    for (const id of Array.from(knownElementIds)) {
      if (!currentIds.has(id)) {
        knownElementIds.delete(id);
        appearMap.delete(id);
      }
    }

    for (const [id, startTime] of appearMap.entries()) {
      if (now - startTime >= POP_IN_DURATION_MS) {
        appearMap.delete(id);
      }
    }

    return appearMap.size > 0;
  }

  function seedKnownIds(scene) {
    knownElementIds.clear();
    appearMap.clear();
    initialSceneSeeded = false;
    syncScenePopIns(scene || {}, performance.now());
  }

  function stepMotion(state, now, dt) {
    // 1. Spring camera
    const targetCam = state.camera || { x: 0, y: 0, zoom: 1 };
    let cameraSettling = false;
    if (!displayCam.initialized) {
      displayCam.x = targetCam.x;
      displayCam.y = targetCam.y;
      displayCam.zoom = targetCam.zoom;
      displayCam.initialized = true;
    } else {
      const dx = targetCam.x - displayCam.x;
      const dy = targetCam.y - displayCam.y;
      const dz = targetCam.zoom - displayCam.zoom;
      if (Math.abs(dx) < 0.05 && Math.abs(dy) < 0.05 && Math.abs(dz) < 0.0002) {
        displayCam.x = targetCam.x;
        displayCam.y = targetCam.y;
        displayCam.zoom = targetCam.zoom;
      } else {
        const camAlpha = 1 - Math.exp(-20 * dt);
        displayCam.x += dx * camAlpha;
        displayCam.y += dy * camAlpha;
        displayCam.zoom += dz * camAlpha;
        cameraSettling = true;
      }
    }

    // 2. Morphing selection box (1:1 locked during drag with zero lerp lag)
    const isEditingText = Boolean(
      (state.editingTextId || state.editingRectId) && !textEditor.hidden
    );
    const targetSel = !isEditingText && state.selectionBox ? state.selectionBox : null;
    let selAnimating = false;

    if (state.isDragging && targetSel) {
      animSelBox = {
        x: targetSel.x,
        y: targetSel.y,
        w: targetSel.w,
        h: targetSel.h,
        alpha: 1,
      };
    } else if (targetSel) {
      if (animSelBox.alpha < 0.01) {
        animSelBox.x = targetSel.x;
        animSelBox.y = targetSel.y;
        animSelBox.w = targetSel.w;
        animSelBox.h = targetSel.h;
      } else {
        const boxAlpha = 1 - Math.exp(-24 * dt);
        const bx = targetSel.x - animSelBox.x;
        const by = targetSel.y - animSelBox.y;
        const bw = targetSel.w - animSelBox.w;
        const bh = targetSel.h - animSelBox.h;
        if (
          Math.abs(bx) < 0.05 &&
          Math.abs(by) < 0.05 &&
          Math.abs(bw) < 0.05 &&
          Math.abs(bh) < 0.05
        ) {
          animSelBox.x = targetSel.x;
          animSelBox.y = targetSel.y;
          animSelBox.w = targetSel.w;
          animSelBox.h = targetSel.h;
        } else {
          animSelBox.x += bx * boxAlpha;
          animSelBox.y += by * boxAlpha;
          animSelBox.w += bw * boxAlpha;
          animSelBox.h += bh * boxAlpha;
          selAnimating = true;
        }
      }

      if (1 - animSelBox.alpha < 0.01) {
        animSelBox.alpha = 1;
      } else {
        const fadeIn = 1 - Math.exp(-22 * dt);
        animSelBox.alpha += (1 - animSelBox.alpha) * fadeIn;
        selAnimating = true;
      }
    } else if (isEditingText) {
      animSelBox.alpha = 0;
    } else if (animSelBox.alpha > 0) {
      if (animSelBox.alpha < 0.01) {
        animSelBox.alpha = 0;
      } else {
        const fadeOut = 1 - Math.exp(-22 * dt);
        animSelBox.alpha += (0 - animSelBox.alpha) * fadeOut;
        selAnimating = true;
      }
    }

    // 3. Element pop-ins
    const hasActivePopIns = syncScenePopIns(state.scene || {}, now);

    // 4. Animated hover glow (suppressed while dragging)
    let hoverAnimating = false;
    if (state.isDragging) {
      hoverAlpha = 0;
      activeHoverId = "";
    } else {
      const rawHoverId = state.hoverTargetId || "";
      const targetHoverAlpha = rawHoverId && !isEditingText ? 1 : 0;
      if (rawHoverId && !isEditingText) {
        activeHoverId = rawHoverId;
      }
      if (Math.abs(targetHoverAlpha - hoverAlpha) < 0.01) {
        hoverAlpha = targetHoverAlpha;
        if (hoverAlpha === 0) activeHoverId = "";
      } else {
        const hAlpha = 1 - Math.exp(-22 * dt);
        hoverAlpha += (targetHoverAlpha - hoverAlpha) * hAlpha;
        hoverAnimating = true;
      }
    }

    return {
      cameraSettling,
      selAnimating,
      hasActivePopIns,
      hoverAnimating,
    };
  }

  function getStrokeCenter(stroke) {
    if (stroke.bounds) {
      return {
        x: stroke.bounds.x + stroke.bounds.w / 2,
        y: stroke.bounds.y + stroke.bounds.h / 2,
      };
    }
    const pts = stroke.outline;
    if (!pts || pts.length === 0) return { x: 0, y: 0 };
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const p of pts) {
      if (p.x < minX) minX = p.x;
      if (p.y < minY) minY = p.y;
      if (p.x > maxX) maxX = p.x;
      if (p.y > maxY) maxY = p.y;
    }
    return { x: (minX + maxX) / 2, y: (minY + maxY) / 2 };
  }

  function getRectCenter(rect) {
    return { x: rect.x + rect.w / 2, y: rect.y + rect.h / 2 };
  }

  function getLinkCenter(link) {
    const ctrl = link.control || {
      x: (link.from.x + link.to.x) / 2,
      y: (link.from.y + link.to.y) / 2,
    };
    const ctrl2 =
      link.control2 && (link.control2.x !== 0 || link.control2.y !== 0) ? link.control2 : ctrl;
    const minX = Math.min(link.from.x, ctrl.x, ctrl2.x, link.to.x);
    const minY = Math.min(link.from.y, ctrl.y, ctrl2.y, link.to.y);
    const maxX = Math.max(link.from.x, ctrl.x, ctrl2.x, link.to.x);
    const maxY = Math.max(link.from.y, ctrl.y, ctrl2.y, link.to.y);
    return { x: (minX + maxX) / 2, y: (minY + maxY) / 2 };
  }

  function getTextCenter(node) {
    const w = Math.max(10, node.width || 10);
    const h = Math.max(14, node.height || 14);
    return { x: node.x + w / 2, y: node.y + h / 2 };
  }

  function getImageCenter(im) {
    return { x: im.x + im.w / 2, y: im.y + im.h / 2 };
  }

  function getCachedImage(dataUrl) {
    if (!dataUrl) return null;
    let entry = imageCache.get(dataUrl);
    if (!entry) {
      const img = new Image();
      entry = { img, loaded: false, error: false };
      imageCache.set(dataUrl, entry);
      img.onload = () => {
        entry.loaded = true;
        forceRender = true;
      };
      img.onerror = () => {
        entry.error = true;
      };
      img.src = dataUrl;
    }
    return entry;
  }

  function drawImageNode(im, cam) {
    if (!im) return;
    const x = im.w < 0 ? im.x + im.w : im.x;
    const y = im.h < 0 ? im.y + im.h : im.y;
    const w = Math.abs(im.w);
    const h = Math.abs(im.h);
    if (w <= 0 || h <= 0) return;

    const entry = getCachedImage(im.dataUrl);

    ctx.save();
    roundedRectPath(ctx, x, y, w, h, 8);
    ctx.clip();
    if (entry && entry.loaded && entry.img.naturalWidth > 0) {
      ctx.drawImage(entry.img, x, y, w, h);
    } else {
      ctx.fillStyle = "rgba(255, 255, 255, 0.03)";
      ctx.fillRect(x, y, w, h);
    }
    ctx.restore();

    ctx.save();
    roundedRectPath(ctx, x, y, w, h, 8);
    ctx.strokeStyle = "rgba(255, 255, 255, 0.11)";
    ctx.lineWidth = 1 / cam.zoom;
    ctx.stroke();
    ctx.restore();
  }

  function insertImageFile(file, dropClientX, dropClientY) {
    if (!file || !window.ZenEngine) return;
    const reader = new FileReader();
    reader.onload = () => {
      const dataUrl = typeof reader.result === "string" ? reader.result : "";
      if (!dataUrl || !window.ZenEngine) return;
      const img = new Image();
      img.onload = () => {
        if (!window.ZenEngine) return;
        let w = img.naturalWidth || 320;
        let h = img.naturalHeight || 240;
        const maxDim = Math.max(w, h);
        if (maxDim > 520) {
          const scale = 520 / maxDim;
          w = Math.round(w * scale);
          h = Math.round(h * scale);
        }
        const sx = typeof dropClientX === "number" ? dropClientX : window.innerWidth / 2;
        const sy = typeof dropClientY === "number" ? dropClientY : window.innerHeight / 2;
        const cam = getActiveCam(lastState);
        const wx = (sx - cam.x) / cam.zoom - w / 2;
        const wy = (sy - cam.y) / cam.zoom - h / 2;
        imageCache.set(dataUrl, { img, loaded: true, error: false });
        window.ZenEngine.addImage(wx, wy, w, h, dataUrl);
        flushEngineState();
      };
      img.src = dataUrl;
    };
    reader.readAsDataURL(file);
  }

  function withPopIn(id, centerFn, el, now, drawFn) {
    const startTime = id ? appearMap.get(id) : undefined;
    if (startTime === undefined) {
      drawFn();
      return;
    }
    const t = Math.min(1, Math.max(0, (now - startTime) / POP_IN_DURATION_MS));
    const scale = 0.94 + 0.06 * easeOutBack(t);
    const opacity = t;
    const center = centerFn(el);

    ctx.save();
    ctx.globalAlpha *= opacity;
    ctx.translate(center.x, center.y);
    ctx.scale(scale, scale);
    ctx.translate(-center.x, -center.y);
    drawFn();
    ctx.restore();
  }

  function drawDotGrid(cam) {
    if (cam.zoom < 0.35) return;
    const w = canvas.width;
    const h = canvas.height;
    const step = GRID_SPACING;
    const minWorldX = -cam.x / cam.zoom;
    const minWorldY = -cam.y / cam.zoom;
    const maxWorldX = (w / dpr - cam.x) / cam.zoom;
    const maxWorldY = (h / dpr - cam.y) / cam.zoom;

    const startX = Math.floor(minWorldX / step) * step;
    const startY = Math.floor(minWorldY / step) * step;
    const dotSize = Math.max(1, Math.round(1.25 * dpr));

    ctx.fillStyle = "#171717";
    for (let wx = startX; wx <= maxWorldX; wx += step) {
      const sx = Math.round(dpr * (wx * cam.zoom + cam.x));
      for (let wy = startY; wy <= maxWorldY; wy += step) {
        const sy = Math.round(dpr * (wy * cam.zoom + cam.y));
        ctx.fillRect(sx, sy, dotSize, dotSize);
      }
    }
  }

  function drawStroke(stroke) {
    const pts = stroke && stroke.outline;
    if (!pts || pts.length === 0) return;
    ctx.beginPath();
    ctx.moveTo(pts[0].x, pts[0].y);
    for (let i = 1; i < pts.length; i++) {
      ctx.lineTo(pts[i].x, pts[i].y);
    }
    ctx.closePath();
    ctx.fillStyle = stroke.color || "#E2E2E2";
    ctx.fill();
  }

  function drawRectNode(r, state) {
    if (!r) return;
    const x = r.w < 0 ? r.x + r.w : r.x;
    const y = r.h < 0 ? r.y + r.h : r.y;
    const w = Math.abs(r.w);
    const h = Math.abs(r.h);
    const radius = Math.max(0, Math.min(r.radius || 8, w / 2, h / 2));

    ctx.save();
    ctx.beginPath();
    if (typeof ctx.roundRect === "function") {
      ctx.roundRect(x, y, w, h, radius);
    } else {
      roundedRectPath(ctx, x, y, w, h, radius);
    }
    ctx.fillStyle = "rgba(255, 255, 255, 0.025)";
    ctx.fill();
    ctx.strokeStyle = r.color || "#E2E2E2";
    ctx.lineWidth = r.strokeWidth || 2;
    ctx.lineJoin = "round";
    ctx.stroke();
    ctx.restore();

    if (r.label && r.id !== (state && state.editingRectId)) {
      const fontSize = r.fontSize || 16;
      const lines = r.label.split("\n");
      const step = fontSize * MULTI_LINE_STEP;
      const totalH = computeTextBlockHeight(lines.length, fontSize);
      const cx = x + w / 2;
      const startY = y + (h - totalH) / 2 + fontSize * 0.06;

      ctx.save();
      ctx.font = `${fontSize}px ${MONO_FONT}`;
      ctx.fillStyle = r.color || "#E2E2E2";
      ctx.textAlign = "center";
      ctx.textBaseline = "top";
      for (let i = 0; i < lines.length; i++) {
        ctx.fillText(lines[i], cx, startY + i * step);
      }
      ctx.restore();
    }
  }

  function drawLink(link, isSelected) {
    if (!link) return;
    const { from, to, color, hasArrow } = link;
    const c1 = link.control || { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 };
    const c2 =
      link.control2 && (link.control2.x !== 0 || link.control2.y !== 0) ? link.control2 : c1;
    const strokeCol = isSelected ? "#D49A6A" : color || "#E2E2E2";

    ctx.beginPath();
    ctx.moveTo(from.x, from.y);
    ctx.bezierCurveTo(c1.x, c1.y, c2.x, c2.y, to.x, to.y);
    ctx.lineCap = "round";
    ctx.lineJoin = "round";

    if (isSelected) {
      ctx.strokeStyle = "rgba(212, 154, 106, 0.24)";
      ctx.lineWidth = 5;
      ctx.stroke();
    }

    ctx.strokeStyle = strokeCol;
    ctx.lineWidth = isSelected ? 2.2 : 1.9;
    ctx.stroke();

    if (hasArrow === false) return;

    let dx = to.x - c2.x;
    let dy = to.y - c2.y;
    let len = Math.hypot(dx, dy);
    if (len < 1e-4) {
      dx = to.x - c1.x;
      dy = to.y - c1.y;
      len = Math.hypot(dx, dy);
    }
    if (len < 1e-4) {
      dx = to.x - from.x;
      dy = to.y - from.y;
      len = Math.hypot(dx, dy);
    }
    if (len < 1e-4) return;

    const angle = Math.atan2(dy, dx);
    const headLen = 9.5;
    const spread = Math.PI / 5.2;

    ctx.beginPath();
    ctx.moveTo(to.x - headLen * Math.cos(angle - spread), to.y - headLen * Math.sin(angle - spread));
    ctx.lineTo(to.x, to.y);
    ctx.lineTo(to.x - headLen * Math.cos(angle + spread), to.y - headLen * Math.sin(angle + spread));
    ctx.strokeStyle = strokeCol;
    ctx.lineWidth = isSelected ? 2.2 : 1.9;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.stroke();
  }

  function drawActiveLinkFlow(link, now, cam, hasHoverTarget) {
    if (!link) return;
    const { from, to, fromId, toId } = link;
    const c1 = link.control || { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 };
    const c2 =
      link.control2 && (link.control2.x !== 0 || link.control2.y !== 0) ? link.control2 : c1;

    ctx.save();
    ctx.beginPath();
    ctx.moveTo(from.x, from.y);
    ctx.bezierCurveTo(c1.x, c1.y, c2.x, c2.y, to.x, to.y);
    ctx.strokeStyle = "rgba(212, 154, 106, 0.85)";
    ctx.lineWidth = 2.2 / cam.zoom;
    ctx.lineCap = "round";
    ctx.setLineDash([7 / cam.zoom, 7 / cam.zoom]);
    ctx.lineDashOffset = -(now * 0.06);
    ctx.stroke();
    ctx.restore();

    const snapDotRadius = 3.5 / cam.zoom;
    for (const [pt, snappedId] of [
      [from, fromId],
      [to, toId],
    ]) {
      if (!snappedId) continue;
      ctx.save();
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, snapDotRadius, 0, Math.PI * 2);
      ctx.fillStyle = "#D49A6A";
      ctx.fill();
      ctx.restore();
    }

    if (hasHoverTarget) {
      const pulse = 0.5 + 0.5 * Math.sin(now * 0.008);
      const ringRadius = (10 + pulse * 5) / cam.zoom;
      ctx.save();
      ctx.beginPath();
      ctx.arc(to.x, to.y, ringRadius, 0, Math.PI * 2);
      ctx.strokeStyle = `rgba(212, 154, 106, ${0.42 + 0.38 * pulse})`;
      ctx.lineWidth = 1.5 / cam.zoom;
      ctx.stroke();
      ctx.restore();
    }
  }

  function drawTextNode(node) {
    if (!node || !node.content) return;
    const fontSize = node.fontSize || 18;
    const step = fontSize * MULTI_LINE_STEP;
    const yOffset = fontSize * 0.06;
    const lines = node.content.split("\n");

    ctx.font = `${fontSize}px ${MONO_FONT}`;
    ctx.fillStyle = node.color || "#E2E2E2";
    ctx.textBaseline = "top";

    for (let i = 0; i < lines.length; i++) {
      ctx.fillText(lines[i], node.x, node.y + yOffset + i * step);
    }
  }

  function drawEraserTrail(now, cam) {
    if (eraserTrail.length === 0) return;
    ctx.save();
    ctx.lineCap = "round";
    ctx.lineJoin = "round";

    for (let i = 1; i < eraserTrail.length; i++) {
      const prev = eraserTrail[i - 1];
      const curr = eraserTrail[i];
      if (prev.seq !== curr.seq) continue;
      const age = now - curr.t;
      const life = Math.max(0, 1 - age / ERASER_TRAIL_MAX_AGE_MS);
      if (life <= 0) continue;

      ctx.beginPath();
      ctx.moveTo(prev.x, prev.y);
      ctx.lineTo(curr.x, curr.y);
      ctx.strokeStyle = `rgba(212, 154, 106, ${(life * 0.42).toFixed(3)})`;
      ctx.lineWidth = ((2.5 + 4.5 * life) / cam.zoom);
      ctx.stroke();
    }

    const head = eraserTrail[eraserTrail.length - 1];
    const headLife = Math.max(0, 1 - (now - head.t) / ERASER_TRAIL_MAX_AGE_MS);
    if (headLife > 0) {
      ctx.beginPath();
      ctx.arc(head.x, head.y, (5.5 * headLife) / cam.zoom, 0, Math.PI * 2);
      ctx.fillStyle = `rgba(142, 142, 142, ${(headLife * 0.28).toFixed(3)})`;
      ctx.fill();
    }

    ctx.restore();
  }

  function findTargetBounds(scene, id) {
    if (!id || !scene) return null;
    for (const im of scene.images || []) {
      if (im.id === id) {
        return { x: im.x, y: im.y, w: im.w, h: im.h };
      }
    }
    for (const s of scene.strokes || []) {
      if (s.id === id && s.bounds) return s.bounds;
    }
    for (const r of scene.rects || []) {
      if (r.id === id) {
        return { x: r.x, y: r.y, w: r.w, h: r.h };
      }
    }
    for (const t of scene.texts || []) {
      if (t.id === id) {
        return {
          x: t.x,
          y: t.y,
          w: Math.max(10, t.width || 10),
          h: Math.max(14, t.height || 14),
        };
      }
    }
    for (const l of scene.links || []) {
      if (l.id === id) {
        const c1 = l.control || { x: (l.from.x + l.to.x) / 2, y: (l.from.y + l.to.y) / 2 };
        const c2 =
          l.control2 && (l.control2.x !== 0 || l.control2.y !== 0) ? l.control2 : c1;
        const minX = Math.min(l.from.x, c1.x, c2.x, l.to.x);
        const minY = Math.min(l.from.y, c1.y, c2.y, l.to.y);
        const maxX = Math.max(l.from.x, c1.x, c2.x, l.to.x);
        const maxY = Math.max(l.from.y, c1.y, c2.y, l.to.y);
        return { x: minX, y: minY, w: maxX - minX, h: maxY - minY };
      }
    }
    return null;
  }

  function render(state, now = performance.now()) {
    const cam = getActiveCam(state);
    const scene = state.scene || {};
    const isEditingText = Boolean(
      (state.editingTextId || state.editingRectId) && !textEditor.hidden
    );
    if (isEditingText) {
      animSelBox.alpha = 0;
    }

    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.fillStyle = "#0A0A0A";
    ctx.fillRect(0, 0, canvas.width, canvas.height);

    drawDotGrid(cam);

    ctx.setTransform(dpr * cam.zoom, 0, 0, dpr * cam.zoom, dpr * cam.x, dpr * cam.y);

    for (const im of scene.images || []) {
      withPopIn(im.id, getImageCenter, im, now, () => drawImageNode(im, cam));
    }

    for (const rect of scene.rects || []) {
      withPopIn(rect.id, getRectCenter, rect, now, () => drawRectNode(rect, state));
    }
    if (state.activeRect) {
      drawRectNode(state.activeRect, state);
    }

    for (const stroke of scene.strokes || []) {
      withPopIn(stroke.id, getStrokeCenter, stroke, now, () => drawStroke(stroke));
    }
    if (state.activeStroke) {
      drawStroke(state.activeStroke);
    }

    const selectedSet = new Set(state.selectedIds || []);
    for (const link of scene.links || []) {
      const isSelected = selectedSet.has(link.id);
      withPopIn(link.id, getLinkCenter, link, now, () => drawLink(link, isSelected));
    }
    if (state.activeLink) {
      drawLink(state.activeLink, false);
      drawActiveLinkFlow(state.activeLink, now, cam, Boolean(state.hoverTargetId));
    }

    for (const node of scene.texts || []) {
      if (node.id === state.editingTextId && !textEditor.hidden) {
        continue;
      }
      withPopIn(node.id, getTextCenter, node, now, () => drawTextNode(node));
    }

    if (!state.isDragging && hoverAlpha > 0.005 && activeHoverId && !isEditingText) {
      const hoverBounds = findTargetBounds(scene, activeHoverId);
      if (hoverBounds) {
        const pad = 6 / cam.zoom;
        const radius = 8 / cam.zoom;
        ctx.save();
        ctx.globalAlpha = hoverAlpha;
        roundedRectPath(
          ctx,
          hoverBounds.x - pad,
          hoverBounds.y - pad,
          hoverBounds.w + pad * 2,
          hoverBounds.h + pad * 2,
          radius
        );
        ctx.fillStyle = "rgba(212, 154, 106, 0.09)";
        ctx.fill();
        ctx.strokeStyle = "rgba(212, 154, 106, 0.45)";
        ctx.lineWidth = 1.5 / cam.zoom;
        ctx.stroke();
        ctx.restore();
      }
    }

    if (!isEditingText && animSelBox.alpha > 0.005) {
      const pad = 6 / cam.zoom;
      const bx = animSelBox.x - pad;
      const by = animSelBox.y - pad;
      const bw = animSelBox.w + pad * 2;
      const bh = animSelBox.h + pad * 2;
      const radius = 8 / cam.zoom;

      ctx.save();
      ctx.globalAlpha = animSelBox.alpha;
      roundedRectPath(ctx, bx, by, bw, bh, radius);
      ctx.fillStyle = "rgba(212, 154, 106, 0.04)";
      ctx.fill();
      ctx.strokeStyle = "#D49A6A";
      ctx.lineWidth = 1.25 / cam.zoom;
      ctx.stroke();

      const handleRadius = 4.2 / cam.zoom;
      const corners = [
        [bx, by],
        [bx + bw, by],
        [bx + bw, by + bh],
        [bx, by + bh],
      ];
      ctx.fillStyle = "#0A0A0A";
      ctx.strokeStyle = "#D49A6A";
      ctx.lineWidth = 1.25 / cam.zoom;
      for (const [cx, cy] of corners) {
        ctx.beginPath();
        ctx.arc(cx, cy, handleRadius, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
      }
      ctx.restore();
    }

    if (state.marquee) {
      const m = state.marquee;
      ctx.save();
      ctx.fillStyle = "rgba(212, 154, 106, 0.12)";
      ctx.strokeStyle = "#D49A6A";
      ctx.lineWidth = 1 / cam.zoom;
      ctx.fillRect(m.x, m.y, m.w, m.h);
      ctx.strokeRect(m.x, m.y, m.w, m.h);
      ctx.restore();
    }

    drawEraserTrail(now, cam);
  }

  function flushEngineState() {
    if (!window.ZenEngine) return;
    const raw = window.ZenEngine.getRenderState(true);
    if (!raw) return;
    forceRender = false;
    lastState = JSON.parse(raw);
    syncUI(lastState);
    const now = performance.now();
    stepMotion(lastState, now, 1 / 60);
    render(lastState, now);
    scheduleSave();
  }

  function frameLoop(now) {
    const dt = Math.min(0.05, Math.max(0.001, (now - lastFrameTime) / 1000));
    lastFrameTime = now;

    while (eraserTrail.length > 0 && now - eraserTrail[0].t > ERASER_TRAIL_MAX_AGE_MS) {
      eraserTrail.shift();
    }

    if (window.ZenEngine) {
      const raw = window.ZenEngine.getRenderState(forceRender);
      forceRender = false;
      let dirty = false;
      if (raw) {
        lastState = JSON.parse(raw);
        dirty = true;
        syncUI(lastState);
        scheduleSave();
      }

      if (lastState) {
        const animState = stepMotion(lastState, now, dt);
        if (
          dirty ||
          animState.cameraSettling ||
          animState.selAnimating ||
          animState.hasActivePopIns ||
          animState.hoverAnimating ||
          !!lastState.activeLink ||
          eraserTrail.length > 0
        ) {
          if (!dirty && (lastState.editingTextId || lastState.editingRectId) && !textEditor.hidden) {
            syncTextEditor(lastState);
          }
          render(lastState, now);
        }
      }
    }
    requestAnimationFrame(frameLoop);
  }

  function setToolbarDrawing(active) {
    document.body.classList.toggle("is-drawing", active);
    if (toolbar) toolbar.classList.toggle("drawing", active);
    if (brandMark) brandMark.classList.toggle("drawing", active);
    if (topActions) topActions.classList.toggle("drawing", active);
  }

  function recordEraserPoint(clientX, clientY) {
    const cam = getActiveCam(lastState);
    const worldPt = screenToWorld(cam, clientX, clientY);
    eraserTrail.push({
      x: worldPt.x,
      y: worldPt.y,
      t: performance.now(),
      seq: eraserSeq,
    });
  }

  function triggerCanvasFadeIn() {
    if (canvas && typeof canvas.animate === "function") {
      canvas.animate(
        [{ opacity: 0.42 }, { opacity: 1 }],
        { duration: 190, easing: "cubic-bezier(0.22, 1, 0.36, 1)" }
      );
    }
  }

  async function switchToFile(id, options = {}) {
    if (!window.ZenEngine || !id) return;
    if (!textEditor.hidden && activeEditingId) {
      commitActiveText();
    }
    clearTimeout(saveTimer);
    if (!options.skipSave) {
      await saveNow();
    }

    let text = "";
    let loaded = false;
    if (hasFilesApi) {
      try {
        const res = await fetch(`/api/files/${encodeURIComponent(id)}`, { cache: "no-store" });
        if (res.ok) {
          loaded = true;
          if (res.status === 200) {
            text = await res.text();
          }
        }
      } catch (_) {
        // Fall back to localStorage below.
      }
    }

    if (!loaded) {
      try {
        text = localStorage.getItem(SCENE_KEY_PREFIX + id) || "";
      } catch (_) {
        text = "";
      }
    }

    window.ZenEngine.importJSON(text && text.trim() ? text : "{}");
    displayCam.initialized = false;
    animSelBox = { x: 0, y: 0, w: 0, h: 0, alpha: 0 };
    activeHoverId = "";
    hoverAlpha = 0;

    activeFileId = id;
    fileIndex.activeId = id;
    updateActiveFileBadge();

    const rawState = window.ZenEngine.getRenderState(true);
    if (rawState) {
      const parsed = JSON.parse(rawState);
      seedKnownIds(parsed.scene || {});
    } else {
      seedKnownIds({});
    }

    triggerCanvasFadeIn();
    flushEngineState();
    if (hasFilesApi) {
      refreshFileIndex().catch(() => {});
    }
  }

  async function createNewFile(name) {
    if (!window.ZenEngine) return;
    if (!textEditor.hidden && activeEditingId) {
      commitActiveText();
    }
    clearTimeout(saveTimer);
    await saveNow();

    const cleanName = (name || "").trim();
    let createdMeta = null;

    if (hasFilesApi) {
      try {
        const res = await fetch("/api/files", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ name: cleanName }),
        });
        if (res.ok) {
          createdMeta = await res.json();
        }
      } catch (_) {
        // Fall back to local file metadata below.
      }
    }

    if (!createdMeta) {
      const fallbackName = cleanName || `untitled-${fileIndex.files.length + 1}`;
      const slug =
        fallbackName
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .replace(/^-+|-+$/g, "") || "file";
      let uid = slug;
      let n = 2;
      while (fileIndex.files.some((f) => f.id === uid)) {
        uid = `${slug}-${n++}`;
      }
      createdMeta = { id: uid, name: fallbackName, updatedAt: Date.now() };
    }

    fileIndex.files = [createdMeta, ...fileIndex.files.filter((f) => f.id !== createdMeta.id)];
    activeFileId = createdMeta.id;
    fileIndex.activeId = createdMeta.id;
    updateActiveFileBadge();

    window.ZenEngine.importJSON("{}");
    displayCam.initialized = false;
    animSelBox = { x: 0, y: 0, w: 0, h: 0, alpha: 0 };
    activeHoverId = "";
    hoverAlpha = 0;
    seedKnownIds({});
    triggerCanvasFadeIn();
    flushEngineState();
  }

  async function renameFileById(id, newName) {
    const cleanName = (newName || "").trim();
    if (!id || !cleanName) return;

    let updatedMeta = null;
    if (hasFilesApi) {
      try {
        const res = await fetch(`/api/files/${encodeURIComponent(id)}`, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ name: cleanName }),
        });
        if (res.ok) {
          updatedMeta = await res.json();
        }
      } catch (_) {
        // Ignore network errors.
      }
    }

    fileIndex.files = fileIndex.files.map((f) => {
      if (f.id !== id) return f;
      return updatedMeta || { ...f, name: cleanName, updatedAt: Date.now() };
    });
    updateActiveFileBadge();
  }

  async function deleteFileById(id) {
    if (!id) return;
    try {
      localStorage.removeItem(SCENE_KEY_PREFIX + id);
    } catch (_) {
      // Ignore storage errors.
    }

    let nextActiveId = activeFileId;
    if (hasFilesApi) {
      try {
        const res = await fetch(`/api/files/${encodeURIComponent(id)}`, {
          method: "DELETE",
        });
        if (res.ok) {
          const idx = await res.json();
          if (idx && Array.isArray(idx.files)) {
            fileIndex = idx;
            nextActiveId = idx.activeId || (idx.files[0] && idx.files[0].id) || "main";
          }
        }
      } catch (_) {
        // Ignore network errors.
      }
    } else {
      fileIndex.files = fileIndex.files.filter((f) => f.id !== id);
      if (fileIndex.files.length === 0) {
        fileIndex.files = [{ id: "main", name: "main", updatedAt: Date.now() }];
        nextActiveId = "main";
      } else if (activeFileId === id) {
        nextActiveId = fileIndex.files[0].id;
      }
      fileIndex.activeId = nextActiveId;
    }

    if (id === activeFileId || nextActiveId !== activeFileId) {
      await switchToFile(nextActiveId, { skipSave: true });
    } else {
      updateActiveFileBadge();
    }
  }

  const ICON_FILE =
    '<svg class="palette-item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/></svg>';
  const ICON_PLUS =
    '<svg class="palette-item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5v14M5 12h14"/></svg>';
  const ICON_CMD =
    '<svg class="palette-item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>';
  const ICON_PENCIL =
    '<svg viewBox="0 0 24 24"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg>';
  const ICON_TRASH =
    '<svg viewBox="0 0 24 24"><path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/></svg>';

  function getPaletteCommands() {
    return [
      {
        title: "New File",
        hint: "Ctrl+N",
        keywords: "create add file canvas new",
        run: () => openCreatePrompt(),
      },
      {
        title: "Rename Current File",
        hint: "",
        keywords: "rename file name edit",
        run: () => openRenamePrompt(activeFileId),
      },
      {
        title: "Delete Current File",
        hint: "",
        keywords: "delete remove file",
        run: async () => {
          closePalette();
          await deleteFileById(activeFileId);
        },
      },
      {
        title: "Export JSON",
        hint: "Ctrl+S",
        keywords: "save download export json",
        run: () => {
          closePalette();
          downloadScene();
        },
      },
      {
        title: "Reset View",
        hint: "0",
        keywords: "camera zoom reset center",
        run: () => {
          closePalette();
          if (window.ZenEngine) {
            window.ZenEngine.resetCamera();
            flushEngineState();
          }
        },
      },
      {
        title: "Clear Canvas",
        hint: "",
        keywords: "clear wipe reset canvas",
        run: () => {
          closePalette();
          if (window.ZenEngine) {
            window.ZenEngine.clear();
            flushEngineState();
          }
        },
      },
      {
        title: "Select All",
        hint: "Ctrl+A",
        keywords: "select all elements",
        run: () => {
          closePalette();
          if (window.ZenEngine) {
            window.ZenEngine.selectAll();
            flushEngineState();
          }
        },
      },
      {
        title: "Copy",
        hint: "Ctrl+C",
        keywords: "copy selection",
        run: () => {
          closePalette();
          if (window.ZenEngine) {
            window.ZenEngine.copySelected();
          }
        },
      },
      {
        title: "Paste",
        hint: "Ctrl+V",
        keywords: "paste clipboard",
        run: () => {
          closePalette();
          if (window.ZenEngine) {
            window.ZenEngine.paste();
            flushEngineState();
          }
        },
      },
    ];
  }

  function clearPaletteRows() {
    if (!paletteList) return;
    const children = Array.from(paletteList.children);
    for (const child of children) {
      if (child !== paletteHighlight) {
        child.remove();
      }
    }
  }

  function updatePaletteHighlight() {
    if (!paletteList || !paletteHighlight) return;
    const selectedEl = paletteList.querySelector(".palette-item.selected");
    if (!selectedEl || promptMode !== null) {
      paletteHighlight.style.opacity = "0";
      return;
    }
    paletteHighlight.style.opacity = "1";
    paletteHighlight.style.height = `${selectedEl.offsetHeight}px`;
    paletteHighlight.style.transform = `translateY(${selectedEl.offsetTop}px)`;
  }

  function setPaletteSelection(idx) {
    if (!paletteList || paletteItems.length === 0) {
      paletteSelectedIdx = 0;
      updatePaletteHighlight();
      return;
    }
    const clamped = ((idx % paletteItems.length) + paletteItems.length) % paletteItems.length;
    paletteSelectedIdx = clamped;
    const rows = paletteList.querySelectorAll(".palette-item");
    let activeRow = null;
    for (const row of rows) {
      const match = Number(row.dataset.idx) === clamped;
      row.classList.toggle("selected", match);
      if (match) activeRow = row;
    }
    updatePaletteHighlight();
    if (activeRow && typeof activeRow.scrollIntoView === "function") {
      activeRow.scrollIntoView({ block: "nearest" });
    }
  }

  function renderPalette() {
    if (!paletteList || !paletteInput) return;
    clearPaletteRows();
    paletteItems = [];

    if (promptMode === "create") {
      const info = document.createElement("div");
      info.className = "palette-prompt-info";
      info.innerHTML =
        'New file name &mdash; press <strong>Enter</strong> to create, <strong>Esc</strong> to cancel';
      paletteList.appendChild(info);
      updatePaletteHighlight();
      return;
    }

    if (promptMode === "rename") {
      const target = fileIndex.files.find((f) => f.id === promptTargetId);
      const targetName = (target && target.name) || promptTargetId || "file";
      const info = document.createElement("div");
      info.className = "palette-prompt-info";
      const strong = document.createElement("strong");
      strong.textContent = targetName;
      info.append("Renaming ", strong, " — press Enter to save, Esc to cancel");
      paletteList.appendChild(info);
      updatePaletteHighlight();
      return;
    }

    const raw = paletteInput.value || "";
    const trimmed = raw.trim();
    const isCommandMode = raw.trimStart().startsWith(">");
    const commands = getPaletteCommands();

    const addSectionLabel = (text) => {
      const lbl = document.createElement("div");
      lbl.className = "palette-section-label";
      lbl.textContent = text;
      paletteList.appendChild(lbl);
    };

    const addItemRow = (item) => {
      const idx = paletteItems.length;
      paletteItems.push(item);

      const row = document.createElement("div");
      row.className = "palette-item";
      if (item.isActive) row.classList.add("is-active-file");
      row.dataset.idx = String(idx);

      const left = document.createElement("div");
      left.className = "palette-item-left";
      left.innerHTML = item.iconSvg || ICON_CMD;

      const title = document.createElement("span");
      title.className = "palette-item-title";
      title.textContent = item.title;
      left.appendChild(title);

      if (item.isActive) {
        const badge = document.createElement("span");
        badge.className = "palette-active-badge";
        badge.textContent = "active";
        left.appendChild(badge);
      }

      const right = document.createElement("div");
      right.className = "palette-item-right";

      if (item.hint) {
        const hint = document.createElement("span");
        hint.className = "palette-hint";
        hint.textContent = item.hint;
        right.appendChild(hint);
      }

      if (item.fileId) {
        const actions = document.createElement("div");
        actions.className = "palette-row-actions";

        const renameBtn = document.createElement("button");
        renameBtn.type = "button";
        renameBtn.className = "palette-row-btn";
        renameBtn.title = "Rename file";
        renameBtn.setAttribute("aria-label", "Rename file");
        renameBtn.innerHTML = ICON_PENCIL;
        renameBtn.addEventListener("click", (e) => {
          e.stopPropagation();
          openRenamePrompt(item.fileId);
        });

        const deleteBtn = document.createElement("button");
        deleteBtn.type = "button";
        deleteBtn.className = "palette-row-btn danger";
        deleteBtn.title = "Delete file";
        deleteBtn.setAttribute("aria-label", "Delete file");
        deleteBtn.innerHTML = ICON_TRASH;
        deleteBtn.addEventListener("click", async (e) => {
          e.stopPropagation();
          await deleteFileById(item.fileId);
          if (paletteOpen) {
            renderPalette();
          }
        });

        actions.appendChild(renameBtn);
        actions.appendChild(deleteBtn);
        right.appendChild(actions);
      }

      row.appendChild(left);
      row.appendChild(right);

      row.addEventListener("mouseenter", () => {
        if (paletteSelectedIdx !== idx) {
          setPaletteSelection(idx);
        }
      });

      row.addEventListener("click", () => {
        item.onSelect();
      });

      paletteList.appendChild(row);
    };

    if (isCommandMode) {
      const q = raw.trimStart().slice(1).trim().toLowerCase();
      const filteredCmds = commands.filter(
        (c) =>
          !q ||
          c.title.toLowerCase().includes(q) ||
          c.keywords.toLowerCase().includes(q)
      );
      if (filteredCmds.length > 0) {
        addSectionLabel("Commands");
        for (const cmd of filteredCmds) {
          addItemRow({
            title: cmd.title,
            hint: cmd.hint,
            iconSvg: ICON_CMD,
            onSelect: cmd.run,
          });
        }
      }
    } else {
      const q = trimmed.toLowerCase();
      const files = fileIndex.files || [];
      const matchedFiles = files.filter(
        (f) =>
          !q ||
          (f.name || "").toLowerCase().includes(q) ||
          (f.id || "").toLowerCase().includes(q)
      );
      const exactFileMatch =
        q !== "" && files.some((f) => (f.name || "").toLowerCase() === q);

      if (matchedFiles.length > 0 || (q !== "" && !exactFileMatch)) {
        addSectionLabel("Files");
        for (const f of matchedFiles) {
          addItemRow({
            title: f.name || f.id,
            hint: "",
            fileId: f.id,
            isActive: f.id === activeFileId,
            iconSvg: ICON_FILE,
            onSelect: async () => {
              closePalette();
              if (f.id !== activeFileId) {
                await switchToFile(f.id);
              }
            },
          });
        }

        if (q !== "" && !exactFileMatch) {
          addItemRow({
            title: `+ Create "${trimmed}"`,
            hint: "New file",
            iconSvg: ICON_PLUS,
            onSelect: async () => {
              closePalette();
              await createNewFile(trimmed);
            },
          });
        }
      }

      const matchedCmds = commands.filter(
        (c) =>
          !q ||
          c.title.toLowerCase().includes(q) ||
          c.keywords.toLowerCase().includes(q)
      );
      if (matchedCmds.length > 0) {
        addSectionLabel("Commands");
        for (const cmd of matchedCmds) {
          addItemRow({
            title: cmd.title,
            hint: cmd.hint,
            iconSvg: ICON_CMD,
            onSelect: cmd.run,
          });
        }
      }
    }

    if (paletteItems.length === 0) {
      const empty = document.createElement("div");
      empty.className = "palette-empty";
      empty.textContent = "No matching files or commands";
      paletteList.appendChild(empty);
      updatePaletteHighlight();
      return;
    }

    setPaletteSelection(0);
  }

  function openPalette(initialValue = "", mode = null, targetId = "") {
    if (!paletteBackdrop || !paletteInput) return;
    if (!textEditor.hidden && activeEditingId) {
      commitActiveText();
    }
    paletteOpen = true;
    promptMode = mode;
    promptTargetId = targetId || activeFileId;
    paletteBackdrop.hidden = false;
    paletteInput.value = initialValue;

    if (promptMode === "create") {
      paletteInput.placeholder = "New file name...";
    } else if (promptMode === "rename") {
      paletteInput.placeholder = "Rename file...";
    } else {
      paletteInput.placeholder = "Open file or type > for commands...";
    }

    renderPalette();

    requestAnimationFrame(() => {
      if (!paletteOpen) return;
      paletteInput.focus();
      if (promptMode === "rename") {
        paletteInput.select();
      } else {
        const len = paletteInput.value.length;
        paletteInput.setSelectionRange(len, len);
      }
      updatePaletteHighlight();
    });

    if (hasFilesApi && !promptMode) {
      refreshFileIndex().then((ok) => {
        if (ok && paletteOpen && !promptMode) {
          renderPalette();
        }
      });
    }
  }

  function openCreatePrompt() {
    openPalette("", "create", "");
  }

  function openRenamePrompt(targetId = activeFileId) {
    const meta = fileIndex.files.find((f) => f.id === targetId);
    const currentName = (meta && meta.name) || targetId || "";
    openPalette(currentName, "rename", targetId);
  }

  function closePalette() {
    if (!paletteBackdrop || !paletteInput) return;
    paletteOpen = false;
    promptMode = null;
    promptTargetId = "";
    paletteBackdrop.hidden = true;
    paletteInput.value = "";
    paletteInput.placeholder = "Open file or type > for commands...";
  }

  function bindEvents() {
    window.addEventListener("resize", resizeCanvas);
    window.addEventListener("beforeunload", beaconSave);
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "hidden") {
        beaconSave();
      }
    });

    canvas.addEventListener("pointerdown", (e) => {
      if (!window.ZenEngine) return;
      if (!textEditor.hidden && activeEditingId) {
        commitActiveText();
      }
      try {
        canvas.setPointerCapture(e.pointerId);
      } catch (_) {
        // Ignore capture failures on synthetic events.
      }

      isInteracting = true;
      const tool = lastState && lastState.tool;
      const panning = e.buttons === 4 || spaceDown;
      isPanningInteraction = panning;

      if (!panning && (tool === "draw" || tool === "rect" || tool === "link")) {
        setToolbarDrawing(true);
      }
      if (!panning && tool === "eraser") {
        eraserSeq += 1;
        recordEraserPoint(e.clientX, e.clientY);
      }

      const pressure = e.pointerType === "pen" ? e.pressure : e.pressure || 0.5;
      window.ZenEngine.onPointerDown(
        e.clientX,
        e.clientY,
        pressure,
        e.buttons,
        e.shiftKey,
        spaceDown,
        e.timeStamp
      );
    });

    canvas.addEventListener("pointermove", (e) => {
      if (!window.ZenEngine) return;
      if (
        isInteracting &&
        !isPanningInteraction &&
        lastState &&
        lastState.tool === "eraser"
      ) {
        recordEraserPoint(e.clientX, e.clientY);
      }
      const pressure = e.pointerType === "pen" ? e.pressure : e.pressure || 0.5;
      window.ZenEngine.onPointerMove(
        e.clientX,
        e.clientY,
        pressure,
        e.buttons,
        e.shiftKey,
        e.timeStamp
      );
    });

    const endPointer = (e) => {
      if (!window.ZenEngine) return;
      if (canvas.hasPointerCapture && canvas.hasPointerCapture(e.pointerId)) {
        try {
          canvas.releasePointerCapture(e.pointerId);
        } catch (_) {
          // Ignore release failures.
        }
      }
      if (isInteracting) {
        isInteracting = false;
        isPanningInteraction = false;
        setToolbarDrawing(false);
        window.ZenEngine.onPointerUp(e.clientX, e.clientY);
      }
    };

    canvas.addEventListener("pointerup", endPointer);
    canvas.addEventListener("pointercancel", endPointer);

    canvas.addEventListener("dblclick", (e) => {
      if (!window.ZenEngine) return;
      window.ZenEngine.onDoubleClick(e.clientX, e.clientY);
    });

    canvas.addEventListener(
      "wheel",
      (e) => {
        if (!window.ZenEngine) return;
        e.preventDefault();
        window.ZenEngine.onWheel(e.deltaX, e.deltaY, e.ctrlKey || e.metaKey, e.clientX, e.clientY);
      },
      { passive: false }
    );

    textEditor.addEventListener("input", () => {
      const cam = getActiveCam(lastState);
      if (activeEditingKind === "rect") {
        const rects = (lastState && lastState.scene && lastState.scene.rects) || [];
        const rect = rects.find((r) => r.id === activeEditingId);
        if (rect) {
          positionRectLabelEditor(rect, displayCam.initialized ? displayCam : cam);
        }
        return;
      }
      const texts = (lastState && lastState.scene && lastState.scene.texts) || [];
      const node = texts.find((t) => t.id === activeEditingId);
      const fontSize = (node ? node.fontSize : 18) * cam.zoom;
      resizeTextEditor(Math.max(8, fontSize));
    });

    textEditor.addEventListener("keydown", (e) => {
      if (e.key === "Escape" || ((e.ctrlKey || e.metaKey) && e.key === "Enter")) {
        e.preventDefault();
        e.stopPropagation();
        commitActiveText();
      }
    });

    textEditor.addEventListener("blur", () => {
      commitActiveText();
    });

    for (const btn of toolButtons) {
      btn.addEventListener("click", () => {
        if (!window.ZenEngine) return;
        window.ZenEngine.setTool(btn.dataset.tool);
        flushEngineState();
      });
    }

    for (const btn of colorButtons) {
      btn.addEventListener("click", () => {
        if (!window.ZenEngine) return;
        window.ZenEngine.setColor(btn.dataset.color);
      });
    }

    for (const btn of sizeButtons) {
      btn.addEventListener("click", () => {
        if (!window.ZenEngine) return;
        window.ZenEngine.setStrokeSize(parseFloat(btn.dataset.size));
      });
    }

    btnUndo.addEventListener("click", () => {
      if (!window.ZenEngine) return;
      window.ZenEngine.undo();
      flushEngineState();
    });
    btnRedo.addEventListener("click", () => {
      if (!window.ZenEngine) return;
      window.ZenEngine.redo();
      flushEngineState();
    });
    btnExport.addEventListener("click", downloadScene);
    btnClear.addEventListener("click", () => {
      if (!window.ZenEngine) return;
      window.ZenEngine.clear();
      flushEngineState();
    });
    zoomPill.addEventListener("click", () => {
      if (!window.ZenEngine) return;
      window.ZenEngine.resetCamera();
      flushEngineState();
    });

    if (brandMark) {
      brandMark.addEventListener("click", () => {
        openPalette("");
      });
    }

    if (paletteBackdrop) {
      paletteBackdrop.addEventListener("mousedown", (e) => {
        if (e.target === paletteBackdrop) {
          closePalette();
        }
      });
    }

    if (paletteInput) {
      paletteInput.addEventListener("input", () => {
        if (promptMode === null) {
          renderPalette();
        }
      });

      paletteInput.addEventListener("keydown", async (e) => {
        const mod = e.ctrlKey || e.metaKey;
        const key = e.key.toLowerCase();

        if (mod && key === "n") {
          e.preventDefault();
          e.stopPropagation();
          openCreatePrompt();
          return;
        }

        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          closePalette();
          return;
        }

        if (promptMode === "create") {
          if (e.key === "Enter") {
            e.preventDefault();
            const val = paletteInput.value.trim();
            closePalette();
            await createNewFile(val);
          }
          return;
        }

        if (promptMode === "rename") {
          if (e.key === "Enter") {
            e.preventDefault();
            const val = paletteInput.value.trim();
            const tid = promptTargetId;
            closePalette();
            if (val) {
              await renameFileById(tid, val);
            }
          }
          return;
        }

        if (e.key === "ArrowDown") {
          e.preventDefault();
          setPaletteSelection(paletteSelectedIdx + 1);
          return;
        }

        if (e.key === "ArrowUp") {
          e.preventDefault();
          setPaletteSelection(paletteSelectedIdx - 1);
          return;
        }

        if (e.key === "Enter") {
          e.preventDefault();
          const item = paletteItems[paletteSelectedIdx];
          if (item && typeof item.onSelect === "function") {
            item.onSelect();
          }
        }
      });
    }

    window.addEventListener("keydown", (e) => {
      const mod = e.ctrlKey || e.metaKey;
      const key = e.key.toLowerCase();

      if (mod && e.shiftKey && key === "p") {
        e.preventDefault();
        openPalette(">");
        return;
      }

      if (mod && !e.shiftKey && key === "p") {
        e.preventDefault();
        openPalette("");
        return;
      }

      if (mod && key === "n") {
        e.preventDefault();
        openCreatePrompt();
        return;
      }

      if (paletteOpen) {
        if (e.key === "Escape") {
          e.preventDefault();
          closePalette();
        }
        return;
      }

      if (document.activeElement === textEditor) {
        if (e.key === "Escape" || ((e.ctrlKey || e.metaKey) && e.key === "Enter")) {
          e.preventDefault();
          commitActiveText();
        }
        return;
      }

      if (!window.ZenEngine) return;

      if (e.code === "Space") {
        e.preventDefault();
        if (!spaceDown) {
          spaceDown = true;
          if (!isInteracting) {
            canvas.style.cursor = "grab";
          }
        }
        return;
      }

      if (mod && key === "a") {
        e.preventDefault();
        window.ZenEngine.selectAll();
        flushEngineState();
        return;
      }

      if (mod && key === "c") {
        e.preventDefault();
        window.ZenEngine.copySelected();
        return;
      }

      if (mod && key === "d") {
        e.preventDefault();
        window.ZenEngine.duplicate();
        flushEngineState();
        return;
      }

      if (mod && key === "z") {
        e.preventDefault();
        if (e.shiftKey) {
          window.ZenEngine.redo();
        } else {
          window.ZenEngine.undo();
        }
        flushEngineState();
        return;
      }

      if (mod && key === "y") {
        e.preventDefault();
        window.ZenEngine.redo();
        flushEngineState();
        return;
      }

      if (mod && key === "s") {
        e.preventDefault();
        downloadScene();
        return;
      }

      if (mod) return;

      switch (key) {
        case "1":
        case "v":
          window.ZenEngine.setTool("select");
          flushEngineState();
          break;
        case "2":
        case "d":
        case "p":
          window.ZenEngine.setTool("draw");
          flushEngineState();
          break;
        case "3":
        case "r":
          window.ZenEngine.setTool("rect");
          flushEngineState();
          break;
        case "4":
        case "t":
          window.ZenEngine.setTool("text");
          flushEngineState();
          break;
        case "5":
        case "l":
        case "a":
          window.ZenEngine.setTool("link");
          flushEngineState();
          break;
        case "6":
        case "e":
          window.ZenEngine.setTool("eraser");
          flushEngineState();
          break;
        case "delete":
        case "backspace":
          e.preventDefault();
          window.ZenEngine.deleteSelected();
          flushEngineState();
          break;
        case "0":
          window.ZenEngine.resetCamera();
          flushEngineState();
          break;
        case "escape":
          if (
            lastState &&
            lastState.tool === "select" &&
            lastState.selectedIds &&
            lastState.selectedIds.length > 0
          ) {
            window.ZenEngine.onPointerDown(-99999, -99999, 0.5, 1, false, false, e.timeStamp);
            window.ZenEngine.onPointerUp(-99999, -99999);
          } else {
            window.ZenEngine.setTool("select");
            flushEngineState();
          }
          break;
      }
    });

    window.addEventListener("keyup", (e) => {
      if (e.code === "Space") {
        spaceDown = false;
        if (lastState && !isInteracting) {
          canvas.style.cursor = lastState.cursor || "default";
        }
      }
    });

    window.addEventListener("blur", () => {
      spaceDown = false;
      isPanningInteraction = false;
      setToolbarDrawing(false);
    });

    window.addEventListener("paste", (e) => {
      if (
        document.activeElement === textEditor ||
        document.activeElement === paletteInput
      ) {
        return;
      }
      if (!window.ZenEngine) return;

      const items = e.clipboardData && e.clipboardData.items;
      if (items) {
        for (let i = 0; i < items.length; i++) {
          const item = items[i];
          if (item.type && item.type.startsWith("image/")) {
            const file = item.getAsFile();
            if (file) {
              e.preventDefault();
              insertImageFile(file, window.innerWidth / 2, window.innerHeight / 2);
              return;
            }
          }
        }
      }

      e.preventDefault();
      window.ZenEngine.paste();
      flushEngineState();
    });

    window.addEventListener("dragover", (e) => {
      e.preventDefault();
    });

    window.addEventListener("drop", async (e) => {
      e.preventDefault();
      if (!window.ZenEngine) return;
      const file = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
      if (!file) return;
      const nameLower = (file.name || "").toLowerCase();
      if (
        (file.type && file.type.startsWith("image/")) ||
        /\.(png|jpe?g|webp|gif)$/.test(nameLower)
      ) {
        insertImageFile(file, e.clientX, e.clientY);
        return;
      }
      if (!nameLower.endsWith(".json")) return;
      try {
        const text = await file.text();
        const err = window.ZenEngine.importJSON(text);
        if (!err) {
          displayCam.initialized = false;
          const rawState = window.ZenEngine.getRenderState(true);
          if (rawState) {
            seedKnownIds((JSON.parse(rawState) || {}).scene || {});
          }
          flushEngineState();
        }
      } catch (_) {
        // Ignore invalid dropped files.
      }
    });
  }

  async function waitForEngine() {
    while (!window.ZenEngine) {
      await new Promise((resolve) => requestAnimationFrame(resolve));
    }
  }

  async function init() {
    resizeCanvas();
    bindEvents();

    const go = new Go();
    const result = await WebAssembly.instantiateStreaming(fetch("main.wasm"), go.importObject);
    go.run(result.instance);

    await waitForEngine();

    // Match default UI stroke size (4.0) before restoring any saved scene.
    window.ZenEngine.setStrokeSize(4.0);

    let loadedFromServer = false;
    const gotIndex = await refreshFileIndex();
    if (gotIndex) {
      updateActiveFileBadge();
      try {
        const res = await fetch(`/api/files/${encodeURIComponent(activeFileId)}`, {
          cache: "no-store",
        });
        if (res.ok) {
          if (res.status === 200) {
            const text = await res.text();
            if (text && text.trim()) {
              const err = window.ZenEngine.importJSON(text);
              if (!err) loadedFromServer = true;
            } else {
              loadedFromServer = true;
            }
          } else if (res.status === 204) {
            loadedFromServer = true;
          }
        }
      } catch (_) {
        // Fall back below.
      }
    } else {
      updateActiveFileBadge();
      try {
        const res = await fetch("/api/scene", { cache: "no-store" });
        if (res.ok && res.status === 200) {
          const text = await res.text();
          if (text && text.trim()) {
            const err = window.ZenEngine.importJSON(text);
            if (!err) {
              loadedFromServer = true;
            }
          }
        }
      } catch (_) {
        // Ignore network errors and fall back to localStorage.
      }
    }

    if (!loadedFromServer) {
      try {
        const saved =
          localStorage.getItem(SCENE_KEY_PREFIX + activeFileId) ||
          localStorage.getItem(STORAGE_KEY);
        if (saved) {
          window.ZenEngine.importJSON(saved);
        }
      } catch (_) {
        // Ignore storage read errors.
      }
    }

    // Seed knownElementIds so restored scene elements don't play pop-in on boot.
    const initialRaw = window.ZenEngine.getRenderState(true);
    if (initialRaw) {
      lastState = JSON.parse(initialRaw);
      seedKnownIds(lastState.scene || {});
      syncUI(lastState);
    }

    if (document.fonts && document.fonts.load) {
      await Promise.race([
        document.fonts.load('400 18px "JetBrains Mono"'),
        new Promise((r) => setTimeout(r, 500)),
      ]);
      document.fonts.ready.then(() => {
        forceRender = true;
      });
    }

    updateToolIndicator(lastState ? lastState.tool : "draw");
    forceRender = true;
    lastFrameTime = performance.now();
    requestAnimationFrame(frameLoop);
  }

  init().catch((err) => {
    console.error("Failed to initialize ZenDraw:", err);
  });
})();
