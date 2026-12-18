package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const maxHistory = 100

// Engine manages the infinite canvas scene, tools, camera, and undo/redo history.
type Engine struct {
	scene      Scene
	camera     Camera
	tool       Tool
	color      string
	strokeSize float64
	dirty      bool
	nextID     int

	activeStroke  *Stroke
	activeRect    *RectNode
	rectOrigin    Vec2
	activeLink    *LinkNode
	selectedIDs   map[string]bool
	editingTextID string
	editingRectID string
	hoverTargetID string

	clipboard  *Scene
	pasteCount int

	marquee       *Rect
	marqueeOrigin Vec2

	isPanning bool
	panStart  Vec2
	camStart  Vec2

	isDraggingSelection bool
	dragLastWorld       Vec2
	dragMoved           bool
	overSelection       bool

	resizeHandle     string
	hoverHandle      string
	resizeStartBox   Rect
	resizeStartWorld Vec2
	resizeOrigScene  Scene

	isErasing    bool
	erasedInDrag bool

	undoStack []Scene
	redoStack []Scene
}

// NewEngine creates a ready-to-use ZenDraw engine with sensible defaults.
func NewEngine() *Engine {
	return &Engine{
		scene:       Scene{},
		camera:      Camera{X: 0, Y: 0, Zoom: 1},
		tool:        ToolDraw,
		color:       "#E2E2E2",
		strokeSize:  3.5,
		dirty:       true,
		selectedIDs: make(map[string]bool),
	}
}

func (e *Engine) genID(prefix string) string {
	e.nextID++
	return fmt.Sprintf("%s-%d", prefix, e.nextID)
}

func (e *Engine) pushUndo() {
	e.undoStack = append(e.undoStack, cloneScene(e.scene))
	if len(e.undoStack) > maxHistory {
		e.undoStack = e.undoStack[len(e.undoStack)-maxHistory:]
	}
	e.redoStack = nil
}

// SetTool switches the active tool and clears transient interaction states.
func (e *Engine) SetTool(t Tool) {
	switch t {
	case ToolSelect, ToolDraw, ToolRect, ToolText, ToolLink, ToolEraser:
		e.tool = t
	default:
		return
	}
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.marquee = nil
	e.hoverTargetID = ""
	e.isDraggingSelection = false
	e.overSelection = false
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.isErasing = false
	if t != ToolText && t != ToolSelect {
		e.editingTextID = ""
		e.editingRectID = ""
	}
	e.dirty = true
}

// SetColor updates the active color and recolors any currently selected elements.
func (e *Engine) SetColor(hex string) {
	if hex == "" {
		return
	}
	e.color = hex
	if len(e.selectedIDs) > 0 {
		changed := false
		for i := range e.scene.Strokes {
			if e.selectedIDs[e.scene.Strokes[i].ID] && e.scene.Strokes[i].Color != hex {
				if !changed {
					e.pushUndo()
					changed = true
				}
				e.scene.Strokes[i].Color = hex
			}
		}
		for i := range e.scene.Rects {
			if e.selectedIDs[e.scene.Rects[i].ID] && e.scene.Rects[i].Color != hex {
				if !changed {
					e.pushUndo()
					changed = true
				}
				e.scene.Rects[i].Color = hex
			}
		}
		for i := range e.scene.Texts {
			if e.selectedIDs[e.scene.Texts[i].ID] && e.scene.Texts[i].Color != hex {
				if !changed {
					e.pushUndo()
					changed = true
				}
				e.scene.Texts[i].Color = hex
			}
		}
		for i := range e.scene.Links {
			if e.selectedIDs[e.scene.Links[i].ID] && e.scene.Links[i].Color != hex {
				if !changed {
					e.pushUndo()
					changed = true
				}
				e.scene.Links[i].Color = hex
			}
		}
	}
	e.dirty = true
}

// SetStrokeSize updates the active freehand brush size clamped to [1.5, 16].
func (e *Engine) SetStrokeSize(s float64) {
	if s < 1.5 {
		s = 1.5
	}
	if s > 16 {
		s = 16
	}
	e.strokeSize = s
	e.dirty = true
}

// StartPan begins a camera pan gesture from screen coordinates.
func (e *Engine) StartPan(sx, sy float64) {
	e.isPanning = true
	e.panStart = Vec2{X: sx, Y: sy}
	e.camStart = Vec2{X: e.camera.X, Y: e.camera.Y}
	e.dirty = true
}

// MovePan updates the camera offset during an active pan gesture.
func (e *Engine) MovePan(sx, sy float64) {
	if !e.isPanning {
		return
	}
	e.camera.X = e.camStart.X + (sx - e.panStart.X)
	e.camera.Y = e.camStart.Y + (sy - e.panStart.Y)
	e.dirty = true
}

// EndPan finishes an active pan gesture.
func (e *Engine) EndPan() {
	if e.isPanning {
		e.isPanning = false
		e.dirty = true
	}
}

// OnPointerDown handles mouse/stylus press events in screen coordinates.
func (e *Engine) OnPointerDown(sx, sy, pressure float64, buttons int, shiftKey, spaceKey bool, ts float64) {
	if buttons == 4 || spaceKey {
		e.StartPan(sx, sy)
		return
	}

	w := e.camera.ScreenToWorld(sx, sy)

	switch e.tool {
	case ToolDraw:
		e.selectedIDs = make(map[string]bool)
		e.editingTextID = ""
		e.editingRectID = ""
		pt := Point{X: w.X, Y: w.Y, Pressure: pressure, Timestamp: ts}
		outline, bounds := BuildStrokeOutline([]Point{pt}, e.strokeSize)
		e.activeStroke = &Stroke{
			ID:      e.genID("s"),
			Points:  []Point{pt},
			Outline: outline,
			Color:   e.color,
			Size:    e.strokeSize,
			Bounds:  bounds,
		}
		e.dirty = true

	case ToolRect:
		e.selectedIDs = make(map[string]bool)
		e.editingTextID = ""
		e.editingRectID = ""
		e.rectOrigin = w
		sw := math.Max(1.8, e.strokeSize*0.55)
		e.activeRect = &RectNode{
			ID:          e.genID("r"),
			X:           w.X,
			Y:           w.Y,
			W:           0,
			H:           0,
			Color:       e.color,
			StrokeWidth: sw,
			Radius:      8,
		}
		e.dirty = true

	case ToolText:
		if hitID := e.hitTestText(w); hitID != "" {
			e.editingTextID = hitID
			e.selectedIDs = map[string]bool{hitID: true}
			e.dirty = true
			return
		}
		e.pushUndo()
		node := TextNode{
			ID:       e.genID("t"),
			X:        w.X,
			Y:        w.Y,
			Width:    24,
			Height:   24,
			Content:  "",
			Color:    e.color,
			FontSize: 18,
		}
		e.scene.Texts = append(e.scene.Texts, node)
		e.editingTextID = node.ID
		e.selectedIDs = map[string]bool{node.ID: true}
		e.dirty = true

	case ToolLink:
		e.selectedIDs = make(map[string]bool)
		e.editingTextID = ""
		e.editingRectID = ""
		hitID := e.hitTestLinkable(w, "")
		if hitID == "" && e.hoverTargetID != "" {
			hitID = e.hoverTargetID
		}
		link := &LinkNode{
			ID:       e.genID("l"),
			FromID:   hitID,
			From:     w,
			To:       w,
			Control:  w,
			Control2: w,
			Color:    e.color,
			HasArrow: true,
		}
		e.computeLinkGeometry(link)
		e.activeLink = link
		e.dirty = true

	case ToolSelect:
		e.editingTextID = ""
		e.editingRectID = ""
		if handle := e.hitTestResizeHandle(w); handle != "" {
			if selBox := e.computeSelectionBounds(); selBox != nil {
				e.resizeHandle = handle
				e.resizeStartBox = *selBox
				e.resizeStartWorld = w
				e.resizeOrigScene = cloneScene(e.scene)
				e.dragMoved = false
				e.hoverTargetID = ""
				e.dirty = true
				return
			}
		}
		pad := 10.0 / math.Max(e.camera.Zoom, 0.25)
		hitID := e.hitTestAny(w)
		if len(e.selectedIDs) > 0 && !shiftKey && (hitID == "" || e.selectedIDs[hitID]) {
			if selBox := e.computeSelectionBounds(); selBox != nil && selBox.Contains(w, pad) {
				e.isDraggingSelection = true
				e.hoverTargetID = ""
				e.dragLastWorld = w
				e.dragMoved = false
				e.dirty = true
				return
			}
		}
		if hitID != "" {
			if !e.selectedIDs[hitID] && !shiftKey {
				e.selectedIDs = map[string]bool{hitID: true}
			} else if shiftKey {
				if e.selectedIDs[hitID] {
					delete(e.selectedIDs, hitID)
				} else {
					e.selectedIDs[hitID] = true
				}
			}
			e.isDraggingSelection = len(e.selectedIDs) > 0
			e.hoverTargetID = ""
			e.dragLastWorld = w
			e.dragMoved = false
		} else {
			if !shiftKey {
				e.selectedIDs = make(map[string]bool)
			}
			e.marqueeOrigin = w
			e.marquee = &Rect{X: w.X, Y: w.Y, W: 0, H: 0}
		}
		e.dirty = true

	case ToolEraser:
		e.selectedIDs = make(map[string]bool)
		e.editingTextID = ""
		e.editingRectID = ""
		e.isErasing = true
		e.erasedInDrag = false
		e.eraseAt(w)
	}
}

// OnPointerMove handles pointer movement in screen coordinates.
func (e *Engine) OnPointerMove(sx, sy, pressure float64, buttons int, shiftKey bool, ts float64) {
	if e.isPanning {
		e.MovePan(sx, sy)
		return
	}

	w := e.camera.ScreenToWorld(sx, sy)

	switch e.tool {
	case ToolDraw:
		if e.activeStroke != nil {
			pt := Point{X: w.X, Y: w.Y, Pressure: pressure, Timestamp: ts}
			e.activeStroke.Points = append(e.activeStroke.Points, pt)
			outline, bounds := BuildStrokeOutline(e.activeStroke.Points, e.activeStroke.Size)
			e.activeStroke.Outline = outline
			e.activeStroke.Bounds = bounds
			e.dirty = true
		}

	case ToolRect:
		if e.activeRect != nil {
			dx := w.X - e.rectOrigin.X
			dy := w.Y - e.rectOrigin.Y
			if shiftKey {
				side := math.Max(math.Abs(dx), math.Abs(dy))
				if dx < 0 {
					dx = -side
				} else {
					dx = side
				}
				if dy < 0 {
					dy = -side
				} else {
					dy = side
				}
			}
			x := e.rectOrigin.X
			y := e.rectOrigin.Y
			if dx < 0 {
				x = e.rectOrigin.X + dx
				dx = -dx
			}
			if dy < 0 {
				y = e.rectOrigin.Y + dy
				dy = -dy
			}
			e.activeRect.X = x
			e.activeRect.Y = y
			e.activeRect.W = dx
			e.activeRect.H = dy
			e.dirty = true
		}

	case ToolLink:
		exclude := ""
		if e.activeLink != nil {
			exclude = e.activeLink.FromID
		}
		hover := e.hitTestLinkable(w, exclude)
		if hover != e.hoverTargetID {
			e.hoverTargetID = hover
			e.dirty = true
		}
		if e.activeLink != nil {
			e.activeLink.ToID = hover
			e.activeLink.To = w
			e.computeLinkGeometry(e.activeLink)
			e.dirty = true
		}

	case ToolSelect:
		if e.resizeHandle != "" {
			if !e.dragMoved {
				e.pushUndo()
				e.dragMoved = true
			}
			proportional := shiftKey || e.isSingleProportionalSelected()
			delta := Vec2{X: w.X - e.resizeStartWorld.X, Y: w.Y - e.resizeStartWorld.Y}
			newBox := computeResizedBox(e.resizeStartBox, e.resizeHandle, delta, proportional)
			e.applyResize(e.resizeStartBox, newBox)
			e.updateBoundLinks()
			e.dirty = true
			return
		}
		if e.isDraggingSelection {
			dx := w.X - e.dragLastWorld.X
			dy := w.Y - e.dragLastWorld.Y
			if dx != 0 || dy != 0 {
				if !e.dragMoved {
					e.pushUndo()
					e.dragMoved = true
				}
				e.translateSelection(dx, dy)
				e.dragLastWorld = w
				e.updateBoundLinks()
				e.dirty = true
			}
		} else if e.marquee != nil {
			minX := math.Min(e.marqueeOrigin.X, w.X)
			minY := math.Min(e.marqueeOrigin.Y, w.Y)
			maxX := math.Max(e.marqueeOrigin.X, w.X)
			maxY := math.Max(e.marqueeOrigin.Y, w.Y)
			m := Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
			e.marquee = &m
			e.selectInRect(m)
			e.dirty = true
		} else {
			hover := e.hitTestAny(w)
			hHandle := e.hitTestResizeHandle(w)
			overSel := false
			if len(e.selectedIDs) > 0 {
				if selBox := e.computeSelectionBounds(); selBox != nil && selBox.Contains(w, 10.0/math.Max(e.camera.Zoom, 0.25)) {
					overSel = true
				}
			}
			if hover != e.hoverTargetID || overSel != e.overSelection || hHandle != e.hoverHandle {
				e.hoverTargetID = hover
				e.hoverHandle = hHandle
				e.overSelection = overSel
				e.dirty = true
			}
		}

	case ToolEraser:
		if e.isErasing {
			e.eraseAt(w)
		}
	}
}

// OnPointerUp finalizes any active draw, link, drag, marquee, or erase interaction.
func (e *Engine) OnPointerUp(sx, sy float64) {
	if e.isPanning {
		e.EndPan()
		return
	}

	if e.activeStroke != nil {
		e.pushUndo()
		e.scene.Strokes = append(e.scene.Strokes, *e.activeStroke)
		e.activeStroke = nil
		e.dirty = true
	}

	if e.activeRect != nil {
		if e.activeRect.W > 4 || e.activeRect.H > 4 {
			if e.activeRect.W < 4 {
				e.activeRect.W = 4
			}
			if e.activeRect.H < 4 {
				e.activeRect.H = 4
			}
			e.pushUndo()
			e.scene.Rects = append(e.scene.Rects, *e.activeRect)
			e.selectedIDs = map[string]bool{e.activeRect.ID: true}
			e.tool = ToolSelect
		}
		e.activeRect = nil
		e.dirty = true
	}

	if e.activeLink != nil {
		w := e.camera.ScreenToWorld(sx, sy)
		if toHit := e.hitTestLinkable(w, e.activeLink.FromID); toHit != "" {
			e.activeLink.ToID = toHit
		} else if e.activeLink.ToID == "" {
			e.activeLink.To = w
		}
		e.computeLinkGeometry(e.activeLink)
		validLen := dist2D(e.activeLink.From, e.activeLink.To) > 8
		boundPair := e.activeLink.FromID != "" && e.activeLink.ToID != "" && e.activeLink.FromID != e.activeLink.ToID
		if validLen || boundPair {
			e.pushUndo()
			e.scene.Links = append(e.scene.Links, *e.activeLink)
			e.selectedIDs = map[string]bool{e.activeLink.ID: true}
			e.tool = ToolSelect
		}
		e.activeLink = nil
		e.hoverTargetID = ""
		e.dirty = true
	}

	if e.isDraggingSelection || e.resizeHandle != "" || e.marquee != nil || e.isErasing {
		e.isDraggingSelection = false
		e.resizeHandle = ""
		e.dragMoved = false
		e.marquee = nil
		e.isErasing = false
		e.erasedInDrag = false
		e.dirty = true
	}
}

// OnDoubleClick opens an existing text node or rectangle label for editing, or creates a new text node.
func (e *Engine) OnDoubleClick(sx, sy float64) {
	w := e.camera.ScreenToWorld(sx, sy)
	if hitID := e.hitTestText(w); hitID != "" {
		e.editingTextID = hitID
		e.editingRectID = ""
		e.selectedIDs = map[string]bool{hitID: true}
		e.dirty = true
		return
	}
	if hitID := e.hitTestRect(w); hitID != "" {
		e.editingRectID = hitID
		e.editingTextID = ""
		e.selectedIDs = map[string]bool{hitID: true}
		e.tool = ToolSelect
		e.dirty = true
		return
	}
	if e.tool == ToolSelect || e.tool == ToolText {
		e.pushUndo()
		node := TextNode{
			ID:       e.genID("t"),
			X:        w.X,
			Y:        w.Y,
			Width:    24,
			Height:   24,
			Content:  "",
			Color:    e.color,
			FontSize: 18,
		}
		e.scene.Texts = append(e.scene.Texts, node)
		e.editingTextID = node.ID
		e.editingRectID = ""
		e.selectedIDs = map[string]bool{node.ID: true}
		e.dirty = true
	}
}

// OnWheel handles smooth zooming (with ctrlKey) or canvas panning.
func (e *Engine) OnWheel(deltaX, deltaY float64, ctrlKey bool, sx, sy float64) {
	if ctrlKey {
		factor := math.Exp(-deltaY * 0.0025)
		newZoom := e.camera.Zoom * factor
		if newZoom < 0.15 {
			newZoom = 0.15
		}
		if newZoom > 6.0 {
			newZoom = 6.0
		}
		worldBefore := e.camera.ScreenToWorld(sx, sy)
		e.camera.Zoom = newZoom
		e.camera.X = sx - worldBefore.X*newZoom
		e.camera.Y = sy - worldBefore.Y*newZoom
	} else {
		e.camera.X -= deltaX
		e.camera.Y -= deltaY
	}
	e.dirty = true
}

// CommitText saves edited text content or removes the node if left blank.
func (e *Engine) CommitText(id, content string, width, height float64) {
	if strings.TrimSpace(content) == "" {
		e.removeTextAndDetachLinks(id)
	} else {
		for i := range e.scene.Texts {
			if e.scene.Texts[i].ID == id {
				e.scene.Texts[i].Content = content
				if width > 4 {
					e.scene.Texts[i].Width = width
				}
				if height > 12 {
					e.scene.Texts[i].Height = height
				}
				break
			}
		}
		e.updateBoundLinks()
		e.selectedIDs = map[string]bool{id: true}
		e.tool = ToolSelect
	}
	if e.editingTextID == id {
		e.editingTextID = ""
	}
	e.dirty = true
}

// CommitRectLabel saves a centered label inside a RectNode.
func (e *Engine) CommitRectLabel(id, label string) {
	trimmed := strings.TrimSpace(label)
	for i := range e.scene.Rects {
		if e.scene.Rects[i].ID == id {
			if e.scene.Rects[i].Label != trimmed {
				e.pushUndo()
				e.scene.Rects[i].Label = trimmed
				if e.scene.Rects[i].FontSize == 0 {
					e.scene.Rects[i].FontSize = 16
				}
			}
			break
		}
	}
	if e.editingRectID == id {
		e.editingRectID = ""
	}
	e.selectedIDs = map[string]bool{id: true}
	e.tool = ToolSelect
	e.dirty = true
}

// Undo reverts to the previous scene snapshot.
func (e *Engine) Undo() {
	if len(e.undoStack) == 0 {
		return
	}
	e.redoStack = append(e.redoStack, cloneScene(e.scene))
	e.scene = e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	e.selectedIDs = make(map[string]bool)
	e.editingTextID = ""
	e.editingRectID = ""
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.dirty = true
}

// Redo reapplies a previously undone scene snapshot.
func (e *Engine) Redo() {
	if len(e.redoStack) == 0 {
		return
	}
	e.undoStack = append(e.undoStack, cloneScene(e.scene))
	e.scene = e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	e.selectedIDs = make(map[string]bool)
	e.editingTextID = ""
	e.editingRectID = ""
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.dirty = true
}

// DeleteSelected removes all currently selected elements and cleans up bound links.
func (e *Engine) DeleteSelected() {
	if len(e.selectedIDs) == 0 {
		return
	}
	e.pushUndo()
	e.deleteIDs(e.selectedIDs)
	e.selectedIDs = make(map[string]bool)
	e.editingTextID = ""
	e.editingRectID = ""
	e.dirty = true
}

// Clear removes all elements from the scene.
func (e *Engine) Clear() {
	if len(e.scene.Strokes) == 0 && len(e.scene.Rects) == 0 && len(e.scene.Images) == 0 && len(e.scene.Texts) == 0 && len(e.scene.Links) == 0 {
		return
	}
	e.pushUndo()
	e.scene = Scene{}
	e.selectedIDs = make(map[string]bool)
	e.editingTextID = ""
	e.editingRectID = ""
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.dirty = true
}

// AddImage inserts an image node at the given world bounds and switches to Select.
func (e *Engine) AddImage(x, y, w, h float64, dataURL string) string {
	if dataURL == "" || w <= 0 || h <= 0 {
		return ""
	}
	e.pushUndo()
	node := ImageNode{
		ID:      e.genID("img"),
		X:       x,
		Y:       y,
		W:       w,
		H:       h,
		DataURL: dataURL,
	}
	e.scene.Images = append(e.scene.Images, node)
	e.tool = ToolSelect
	e.selectedIDs = map[string]bool{node.ID: true}
	e.editingTextID = ""
	e.editingRectID = ""
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.dirty = true
	return node.ID
}

// SelectAll selects every element in the scene and switches to Select when non-empty.
func (e *Engine) SelectAll() {
	e.selectedIDs = make(map[string]bool)
	for _, s := range e.scene.Strokes {
		e.selectedIDs[s.ID] = true
	}
	for _, r := range e.scene.Rects {
		e.selectedIDs[r.ID] = true
	}
	for _, im := range e.scene.Images {
		e.selectedIDs[im.ID] = true
	}
	for _, t := range e.scene.Texts {
		e.selectedIDs[t.ID] = true
	}
	for _, l := range e.scene.Links {
		e.selectedIDs[l.ID] = true
	}
	if len(e.selectedIDs) > 0 {
		e.tool = ToolSelect
		e.activeStroke = nil
		e.activeRect = nil
		e.activeLink = nil
	}
	e.editingTextID = ""
	e.editingRectID = ""
	e.dirty = true
}

// CopySelected snapshots the current selection into the engine clipboard.
func (e *Engine) CopySelected() int {
	if len(e.selectedIDs) == 0 {
		return 0
	}
	var clip Scene
	for _, s := range e.scene.Strokes {
		if e.selectedIDs[s.ID] {
			cp := s
			cp.Points = append([]Point(nil), s.Points...)
			cp.Outline = append([]Vec2(nil), s.Outline...)
			clip.Strokes = append(clip.Strokes, cp)
		}
	}
	for _, r := range e.scene.Rects {
		if e.selectedIDs[r.ID] {
			clip.Rects = append(clip.Rects, r)
		}
	}
	for _, im := range e.scene.Images {
		if e.selectedIDs[im.ID] {
			clip.Images = append(clip.Images, im)
		}
	}
	for _, t := range e.scene.Texts {
		if e.selectedIDs[t.ID] {
			clip.Texts = append(clip.Texts, t)
		}
	}
	for _, l := range e.scene.Links {
		if !e.selectedIDs[l.ID] {
			continue
		}
		if l.FromID != "" && !e.selectedIDs[l.FromID] {
			continue
		}
		if l.ToID != "" && !e.selectedIDs[l.ToID] {
			continue
		}
		clip.Links = append(clip.Links, l)
	}
	count := len(clip.Strokes) + len(clip.Rects) + len(clip.Images) + len(clip.Texts) + len(clip.Links)
	if count == 0 {
		return 0
	}
	e.clipboard = &clip
	e.pasteCount = 0
	return count
}

// Paste inserts cloned elements from the clipboard with remapped IDs and switches to Select.
func (e *Engine) Paste() {
	if e.clipboard == nil {
		return
	}
	total := len(e.clipboard.Strokes) + len(e.clipboard.Rects) + len(e.clipboard.Images) + len(e.clipboard.Texts) + len(e.clipboard.Links)
	if total == 0 {
		return
	}
	e.pushUndo()
	e.pasteCount++
	off := float64(e.pasteCount) * 24.0

	idMap := make(map[string]string, total)
	newSel := make(map[string]bool, total)

	for _, s := range e.clipboard.Strokes {
		cp := s
		newID := e.genID("s")
		idMap[s.ID] = newID
		cp.ID = newID
		cp.Points = make([]Point, len(s.Points))
		for i, pt := range s.Points {
			pt.X += off
			pt.Y += off
			cp.Points[i] = pt
		}
		cp.Outline = make([]Vec2, len(s.Outline))
		for i, pt := range s.Outline {
			cp.Outline[i] = Vec2{X: pt.X + off, Y: pt.Y + off}
		}
		cp.Bounds.X += off
		cp.Bounds.Y += off
		e.scene.Strokes = append(e.scene.Strokes, cp)
		newSel[newID] = true
	}

	for _, r := range e.clipboard.Rects {
		cp := r
		newID := e.genID("r")
		idMap[r.ID] = newID
		cp.ID = newID
		cp.X += off
		cp.Y += off
		e.scene.Rects = append(e.scene.Rects, cp)
		newSel[newID] = true
	}

	for _, im := range e.clipboard.Images {
		cp := im
		newID := e.genID("img")
		idMap[im.ID] = newID
		cp.ID = newID
		cp.X += off
		cp.Y += off
		e.scene.Images = append(e.scene.Images, cp)
		newSel[newID] = true
	}

	for _, t := range e.clipboard.Texts {
		cp := t
		newID := e.genID("t")
		idMap[t.ID] = newID
		cp.ID = newID
		cp.X += off
		cp.Y += off
		e.scene.Texts = append(e.scene.Texts, cp)
		newSel[newID] = true
	}

	for _, l := range e.clipboard.Links {
		cp := l
		newID := e.genID("l")
		cp.ID = newID
		if cp.FromID != "" {
			cp.FromID = idMap[cp.FromID]
		} else {
			cp.From.X += off
			cp.From.Y += off
		}
		if cp.ToID != "" {
			cp.ToID = idMap[cp.ToID]
		} else {
			cp.To.X += off
			cp.To.Y += off
		}
		cp.Control.X += off
		cp.Control.Y += off
		cp.Control2.X += off
		cp.Control2.Y += off
		e.scene.Links = append(e.scene.Links, cp)
		newSel[newID] = true
	}

	e.tool = ToolSelect
	e.activeStroke = nil
	e.activeRect = nil
	e.activeLink = nil
	e.selectedIDs = newSel
	e.editingTextID = ""
	e.editingRectID = ""
	e.updateBoundLinks()
	e.dirty = true
}

// Duplicate copies and immediately pastes the current selection.
func (e *Engine) Duplicate() {
	if e.CopySelected() > 0 {
		e.Paste()
	}
}

// ResetCamera resets pan and zoom back to origin at 100%.
func (e *Engine) ResetCamera() {
	e.camera = Camera{X: 0, Y: 0, Zoom: 1}
	e.dirty = true
}

// ExportJSON serializes the current scene into indented JSON.
func (e *Engine) ExportJSON() (string, error) {
	b, err := json.MarshalIndent(e.scene, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportJSON loads a scene from JSON, rebuilding outlines and link bindings.
func (e *Engine) ImportJSON(data string) error {
	var loaded Scene
	if err := json.Unmarshal([]byte(data), &loaded); err != nil {
		return err
	}
	for i := range loaded.Strokes {
		if len(loaded.Strokes[i].Outline) == 0 && len(loaded.Strokes[i].Points) > 0 {
			outline, bounds := BuildStrokeOutline(loaded.Strokes[i].Points, loaded.Strokes[i].Size)
			loaded.Strokes[i].Outline = outline
			loaded.Strokes[i].Bounds = bounds
		}
		e.syncNextID(loaded.Strokes[i].ID)
	}
	for i := range loaded.Rects {
		e.syncNextID(loaded.Rects[i].ID)
	}
	for i := range loaded.Images {
		e.syncNextID(loaded.Images[i].ID)
	}
	for i := range loaded.Texts {
		e.syncNextID(loaded.Texts[i].ID)
	}
	for i := range loaded.Links {
		e.syncNextID(loaded.Links[i].ID)
	}
	e.scene = loaded
	e.undoStack = nil
	e.redoStack = nil
	e.selectedIDs = make(map[string]bool)
	e.editingTextID = ""
	e.editingRectID = ""
	e.resizeHandle = ""
	e.hoverHandle = ""
	e.updateBoundLinks()
	e.dirty = true
	return nil
}

func (e *Engine) syncNextID(id string) {
	var num int
	if idx := strings.LastIndex(id, "-"); idx >= 0 {
		if _, err := fmt.Sscanf(id[idx+1:], "%d", &num); err == nil && num >= e.nextID {
			e.nextID = num + 1
		}
	}
}

// GetRenderState builds the current snapshot for rendering and clears the dirty flag.
func (e *Engine) GetRenderState() RenderState {
	selected := make([]string, 0, len(e.selectedIDs))
	for id := range e.selectedIDs {
		selected = append(selected, id)
	}
	sort.Strings(selected)

	var selBox *Rect
	if len(selected) > 0 && !e.isOnlyLinksSelected() {
		selBox = e.computeSelectionBounds()
	}

	cursor := "default"
	if e.isPanning || e.isDraggingSelection {
		cursor = "grabbing"
	} else {
		activeH := e.resizeHandle
		if activeH == "" && e.tool == ToolSelect {
			activeH = e.hoverHandle
		}
		if activeH == "nw" || activeH == "se" {
			cursor = "nwse-resize"
		} else if activeH == "ne" || activeH == "sw" {
			cursor = "nesw-resize"
		} else {
			switch e.tool {
			case ToolSelect:
				if e.hoverTargetID != "" || e.overSelection {
					cursor = "grab"
				}
			case ToolDraw, ToolRect, ToolLink:
				cursor = "crosshair"
			case ToolText:
				cursor = "text"
			case ToolEraser:
				cursor = "cell"
			}
		}
	}

	state := RenderState{
		Dirty:         e.dirty,
		Camera:        e.camera,
		Tool:          e.tool,
		Color:         e.color,
		StrokeSize:    e.strokeSize,
		Cursor:        cursor,
		Scene:         e.scene,
		ActiveStroke:  e.activeStroke,
		ActiveRect:    e.activeRect,
		ActiveLink:    e.activeLink,
		SelectedIDs:   selected,
		SelectionBox:  selBox,
		Marquee:       e.marquee,
		HoverTargetID: e.hoverTargetID,
		EditingTextID: e.editingTextID,
		EditingRectID: e.editingRectID,
		IsDragging:    e.isDraggingSelection || e.isPanning || e.resizeHandle != "",
		CanUndo:       len(e.undoStack) > 0,
		CanRedo:       len(e.redoStack) > 0,
	}
	e.dirty = false
	return state
}

// IsDirty returns whether the render state has unconsumed visual updates.
func (e *Engine) IsDirty() bool {
	return e.dirty
}

func (e *Engine) translateSelection(dx, dy float64) {
	for i := range e.scene.Strokes {
		s := &e.scene.Strokes[i]
		if !e.selectedIDs[s.ID] {
			continue
		}
		for j := range s.Points {
			s.Points[j].X += dx
			s.Points[j].Y += dy
		}
		for j := range s.Outline {
			s.Outline[j].X += dx
			s.Outline[j].Y += dy
		}
		s.Bounds.X += dx
		s.Bounds.Y += dy
	}
	for i := range e.scene.Rects {
		r := &e.scene.Rects[i]
		if !e.selectedIDs[r.ID] {
			continue
		}
		r.X += dx
		r.Y += dy
	}
	for i := range e.scene.Images {
		im := &e.scene.Images[i]
		if !e.selectedIDs[im.ID] {
			continue
		}
		im.X += dx
		im.Y += dy
	}
	for i := range e.scene.Texts {
		t := &e.scene.Texts[i]
		if !e.selectedIDs[t.ID] {
			continue
		}
		t.X += dx
		t.Y += dy
	}
	for i := range e.scene.Links {
		l := &e.scene.Links[i]
		if !e.selectedIDs[l.ID] {
			continue
		}
		if l.FromID == "" {
			l.From.X += dx
			l.From.Y += dy
		}
		if l.ToID == "" {
			l.To.X += dx
			l.To.Y += dy
		}
		if l.FromID == "" && l.ToID == "" {
			l.Control.X += dx
			l.Control.Y += dy
			l.Control2.X += dx
			l.Control2.Y += dy
		}
	}
}

func (e *Engine) updateBoundLinks() {
	for i := range e.scene.Links {
		e.computeLinkGeometry(&e.scene.Links[i])
	}
}

func (e *Engine) computeLinkGeometry(l *LinkNode) {
	fromRect, hasFrom := e.boundsByID(l.FromID)
	toRect, hasTo := e.boundsByID(l.ToID)

	fc := l.From
	if hasFrom {
		fc = fromRect.Center()
	}
	tc := l.To
	if hasTo {
		tc = toRect.Center()
	}

	dx := tc.X - fc.X
	dy := tc.Y - fc.Y
	horizontal := math.Abs(dx) >= math.Abs(dy)*0.55

	var nFrom, nTo Vec2
	if horizontal {
		if dx >= 0 {
			nFrom = Vec2{X: 1, Y: 0}
			nTo = Vec2{X: -1, Y: 0}
		} else {
			nFrom = Vec2{X: -1, Y: 0}
			nTo = Vec2{X: 1, Y: 0}
		}
	} else {
		if dy >= 0 {
			nFrom = Vec2{X: 0, Y: 1}
			nTo = Vec2{X: 0, Y: -1}
		} else {
			nFrom = Vec2{X: 0, Y: -1}
			nTo = Vec2{X: 0, Y: 1}
		}
	}

	if hasFrom {
		fr := padRect(fromRect, 5)
		l.From = cardinalAnchor(fr, nFrom)
	}
	if hasTo {
		tr := padRect(toRect, 5)
		l.To = cardinalAnchor(tr, nTo)
	}

	var span float64
	if horizontal {
		span = math.Abs(l.To.X - l.From.X)
	} else {
		span = math.Abs(l.To.Y - l.From.Y)
	}
	handleLen := math.Max(span*0.45, 28)
	if handleLen > 140 {
		handleLen = 140
	}
	chord := dist2D(l.From, l.To)
	if chord < 36 {
		handleLen = chord * 0.35
	}

	l.Control = Vec2{
		X: l.From.X + nFrom.X*handleLen,
		Y: l.From.Y + nFrom.Y*handleLen,
	}
	l.Control2 = Vec2{
		X: l.To.X + nTo.X*handleLen,
		Y: l.To.Y + nTo.Y*handleLen,
	}
}

func cardinalAnchor(r Rect, normal Vec2) Vec2 {
	c := r.Center()
	if normal.X > 0.5 {
		return Vec2{X: r.X + r.W, Y: c.Y}
	}
	if normal.X < -0.5 {
		return Vec2{X: r.X, Y: c.Y}
	}
	if normal.Y > 0.5 {
		return Vec2{X: c.X, Y: r.Y + r.H}
	}
	return Vec2{X: c.X, Y: r.Y}
}

func padRect(r Rect, pad float64) Rect {
	return Rect{X: r.X - pad, Y: r.Y - pad, W: r.W + pad*2, H: r.H + pad*2}
}

func (e *Engine) boundsByID(id string) (Rect, bool) {
	if id == "" {
		return Rect{}, false
	}
	for i := range e.scene.Texts {
		if e.scene.Texts[i].ID == id {
			return e.scene.Texts[i].Bounds(), true
		}
	}
	for i := range e.scene.Rects {
		if e.scene.Rects[i].ID == id {
			return e.scene.Rects[i].Bounds(), true
		}
	}
	for i := range e.scene.Images {
		if e.scene.Images[i].ID == id {
			return e.scene.Images[i].Bounds(), true
		}
	}
	for i := range e.scene.Strokes {
		if e.scene.Strokes[i].ID == id {
			return e.scene.Strokes[i].Bounds, true
		}
	}
	return Rect{}, false
}

func (e *Engine) hitTestText(w Vec2) string {
	pad := 6.0 / math.Max(e.camera.Zoom, 0.25)
	for i := len(e.scene.Texts) - 1; i >= 0; i-- {
		if e.scene.Texts[i].Bounds().Contains(w, pad) {
			return e.scene.Texts[i].ID
		}
	}
	return ""
}

func (e *Engine) hitTestRect(w Vec2) string {
	pad := 6.0 / math.Max(e.camera.Zoom, 0.25)
	for i := len(e.scene.Rects) - 1; i >= 0; i-- {
		if e.scene.Rects[i].Bounds().Contains(w, pad) {
			return e.scene.Rects[i].ID
		}
	}
	return ""
}

func (e *Engine) hitTestImage(w Vec2) string {
	pad := 4.0 / math.Max(e.camera.Zoom, 0.25)
	for i := len(e.scene.Images) - 1; i >= 0; i-- {
		if e.scene.Images[i].Bounds().Contains(w, pad) {
			return e.scene.Images[i].ID
		}
	}
	return ""
}

func (e *Engine) hitTestStroke(w Vec2) string {
	tolBase := 12.0 / math.Max(e.camera.Zoom, 0.25)
	for i := len(e.scene.Strokes) - 1; i >= 0; i-- {
		s := e.scene.Strokes[i]
		tol := math.Max(s.Size*1.8, tolBase)
		if !s.Bounds.Contains(w, tol) {
			continue
		}
		if e.selectedIDs[s.ID] {
			return s.ID
		}
		if len(s.Points) == 1 {
			if dist2D(w, Vec2{X: s.Points[0].X, Y: s.Points[0].Y}) <= tol {
				return s.ID
			}
			continue
		}
		for j := 1; j < len(s.Points); j++ {
			a := Vec2{X: s.Points[j-1].X, Y: s.Points[j-1].Y}
			b := Vec2{X: s.Points[j].X, Y: s.Points[j].Y}
			if distToSegment(w, a, b) <= tol {
				return s.ID
			}
		}
	}
	return ""
}

func (e *Engine) hitTestLink(w Vec2) string {
	tol := 8.0 / math.Max(e.camera.Zoom, 0.25)
	for i := len(e.scene.Links) - 1; i >= 0; i-- {
		l := e.scene.Links[i]
		c2 := l.Control2
		if c2 == (Vec2{}) {
			c2 = l.Control
		}
		prev := l.From
		const steps = 18
		for s := 1; s <= steps; s++ {
			t := float64(s) / steps
			curr := evalCubicBezier(l.From, l.Control, c2, l.To, t)
			if distToSegment(w, prev, curr) <= tol {
				return l.ID
			}
			prev = curr
		}
	}
	return ""
}

func (e *Engine) hitTestLinkable(w Vec2, excludeID string) string {
	snapPad := 18.0 / math.Max(e.camera.Zoom, 0.25)
	bestID := ""
	bestDist := math.Inf(1)

	consider := func(id string, b Rect) {
		if id == "" || id == excludeID {
			return
		}
		if b.Contains(w, snapPad) {
			d := dist2D(w, b.Center())
			if d < bestDist {
				bestDist = d
				bestID = id
			}
		}
	}

	for i := len(e.scene.Texts) - 1; i >= 0; i-- {
		consider(e.scene.Texts[i].ID, e.scene.Texts[i].Bounds())
	}
	for i := len(e.scene.Rects) - 1; i >= 0; i-- {
		consider(e.scene.Rects[i].ID, e.scene.Rects[i].Bounds())
	}
	for i := len(e.scene.Images) - 1; i >= 0; i-- {
		consider(e.scene.Images[i].ID, e.scene.Images[i].Bounds())
	}
	for i := len(e.scene.Strokes) - 1; i >= 0; i-- {
		s := e.scene.Strokes[i]
		if s.ID == excludeID {
			continue
		}
		tol := math.Max(s.Size*1.8, snapPad)
		if !s.Bounds.Contains(w, tol) {
			continue
		}
		hit := false
		if len(s.Points) == 1 {
			hit = dist2D(w, Vec2{X: s.Points[0].X, Y: s.Points[0].Y}) <= tol
		} else {
			for j := 1; j < len(s.Points); j++ {
				a := Vec2{X: s.Points[j-1].X, Y: s.Points[j-1].Y}
				b := Vec2{X: s.Points[j].X, Y: s.Points[j].Y}
				if distToSegment(w, a, b) <= tol {
					hit = true
					break
				}
			}
		}
		if hit {
			d := dist2D(w, s.Bounds.Center())
			if d < bestDist {
				bestDist = d
				bestID = s.ID
			}
		}
	}
	return bestID
}

func (e *Engine) isOnlyLinksSelected() bool {
	if len(e.selectedIDs) == 0 {
		return false
	}
	linkIDs := make(map[string]bool, len(e.scene.Links))
	for _, l := range e.scene.Links {
		linkIDs[l.ID] = true
	}
	for id := range e.selectedIDs {
		if !linkIDs[id] {
			return false
		}
	}
	return true
}

func (e *Engine) hitTestResizeHandle(w Vec2) string {
	if len(e.selectedIDs) == 0 || e.editingTextID != "" || e.editingRectID != "" || e.isOnlyLinksSelected() {
		return ""
	}
	selBox := e.computeSelectionBounds()
	if selBox == nil {
		return ""
	}
	pad := 6.0 / math.Max(e.camera.Zoom, 0.25)
	tol := 11.0 / math.Max(e.camera.Zoom, 0.25)
	corners := []struct {
		name string
		pt   Vec2
	}{
		{"nw", Vec2{X: selBox.X - pad, Y: selBox.Y - pad}},
		{"ne", Vec2{X: selBox.X + selBox.W + pad, Y: selBox.Y - pad}},
		{"sw", Vec2{X: selBox.X - pad, Y: selBox.Y + selBox.H + pad}},
		{"se", Vec2{X: selBox.X + selBox.W + pad, Y: selBox.Y + selBox.H + pad}},
	}
	best := ""
	bestDist := tol
	for _, c := range corners {
		if d := dist2D(w, c.pt); d <= bestDist {
			bestDist = d
			best = c.name
		}
	}
	return best
}

func (e *Engine) isSingleProportionalSelected() bool {
	if len(e.selectedIDs) != 1 {
		return false
	}
	for _, t := range e.scene.Texts {
		if e.selectedIDs[t.ID] {
			return true
		}
	}
	for _, im := range e.scene.Images {
		if e.selectedIDs[im.ID] {
			return true
		}
	}
	return false
}

func computeResizedBox(orig Rect, handle string, delta Vec2, proportional bool) Rect {
	const minW = 16.0
	const minH = 14.0

	left := orig.X
	top := orig.Y
	right := orig.X + orig.W
	bottom := orig.Y + orig.H

	switch handle {
	case "nw":
		left = math.Min(orig.X+delta.X, right-minW)
		top = math.Min(orig.Y+delta.Y, bottom-minH)
	case "ne":
		right = math.Max(orig.X+orig.W+delta.X, left+minW)
		top = math.Min(orig.Y+delta.Y, bottom-minH)
	case "sw":
		left = math.Min(orig.X+delta.X, right-minW)
		bottom = math.Max(orig.Y+orig.H+delta.Y, top+minH)
	case "se":
		right = math.Max(orig.X+orig.W+delta.X, left+minW)
		bottom = math.Max(orig.Y+orig.H+delta.Y, top+minH)
	}

	nw := right - left
	nh := bottom - top

	if proportional && orig.W > 0 && orig.H > 0 {
		scale := math.Max(nw/orig.W, nh/orig.H)
		nw = math.Max(minW, orig.W*scale)
		nh = math.Max(minH, orig.H*scale)
		if nw == minW || nh == minH {
			scale = math.Max(minW/orig.W, minH/orig.H)
			nw = orig.W * scale
			nh = orig.H * scale
		}
		switch handle {
		case "nw":
			left = (orig.X + orig.W) - nw
			top = (orig.Y + orig.H) - nh
		case "ne":
			left = orig.X
			top = (orig.Y + orig.H) - nh
		case "sw":
			left = (orig.X + orig.W) - nw
			top = orig.Y
		case "se":
			left = orig.X
			top = orig.Y
		}
	}

	return Rect{X: left, Y: top, W: nw, H: nh}
}

func (e *Engine) applyResize(oldBox, newBox Rect) {
	oldW := math.Max(oldBox.W, 1)
	oldH := math.Max(oldBox.H, 1)
	sx := newBox.W / oldW
	sy := newBox.H / oldH

	for i := range e.scene.Rects {
		if !e.selectedIDs[e.scene.Rects[i].ID] {
			continue
		}
		orig := e.resizeOrigScene.Rects[i]
		e.scene.Rects[i].X = newBox.X + (orig.X-oldBox.X)*sx
		e.scene.Rects[i].Y = newBox.Y + (orig.Y-oldBox.Y)*sy
		e.scene.Rects[i].W = orig.W * sx
		e.scene.Rects[i].H = orig.H * sy
	}

	for i := range e.scene.Images {
		if !e.selectedIDs[e.scene.Images[i].ID] {
			continue
		}
		orig := e.resizeOrigScene.Images[i]
		e.scene.Images[i].X = newBox.X + (orig.X-oldBox.X)*sx
		e.scene.Images[i].Y = newBox.Y + (orig.Y-oldBox.Y)*sy
		e.scene.Images[i].W = orig.W * sx
		e.scene.Images[i].H = orig.H * sy
	}

	for i := range e.scene.Strokes {
		if !e.selectedIDs[e.scene.Strokes[i].ID] {
			continue
		}
		orig := e.resizeOrigScene.Strokes[i]
		for j := range orig.Points {
			e.scene.Strokes[i].Points[j].X = newBox.X + (orig.Points[j].X-oldBox.X)*sx
			e.scene.Strokes[i].Points[j].Y = newBox.Y + (orig.Points[j].Y-oldBox.Y)*sy
		}
		for j := range orig.Outline {
			e.scene.Strokes[i].Outline[j].X = newBox.X + (orig.Outline[j].X-oldBox.X)*sx
			e.scene.Strokes[i].Outline[j].Y = newBox.Y + (orig.Outline[j].Y-oldBox.Y)*sy
		}
		e.scene.Strokes[i].Bounds = computeBounds(e.scene.Strokes[i].Outline)
	}

	for i := range e.scene.Texts {
		if !e.selectedIDs[e.scene.Texts[i].ID] {
			continue
		}
		orig := e.resizeOrigScene.Texts[i]
		e.scene.Texts[i].X = newBox.X + (orig.X-oldBox.X)*sx
		e.scene.Texts[i].Y = newBox.Y + (orig.Y-oldBox.Y)*sy
		e.scene.Texts[i].Width = orig.Bounds().W * sx
		e.scene.Texts[i].Height = orig.Bounds().H * sy
		fs := orig.FontSize * sy
		if fs < 8 {
			fs = 8
		}
		if fs > 140 {
			fs = 140
		}
		e.scene.Texts[i].FontSize = fs
	}

	for i := range e.scene.Links {
		if !e.selectedIDs[e.scene.Links[i].ID] {
			continue
		}
		orig := e.resizeOrigScene.Links[i]
		if orig.FromID == "" {
			e.scene.Links[i].From.X = newBox.X + (orig.From.X-oldBox.X)*sx
			e.scene.Links[i].From.Y = newBox.Y + (orig.From.Y-oldBox.Y)*sy
		}
		if orig.ToID == "" {
			e.scene.Links[i].To.X = newBox.X + (orig.To.X-oldBox.X)*sx
			e.scene.Links[i].To.Y = newBox.Y + (orig.To.Y-oldBox.Y)*sy
		}
		if orig.FromID == "" && orig.ToID == "" {
			e.scene.Links[i].Control.X = newBox.X + (orig.Control.X-oldBox.X)*sx
			e.scene.Links[i].Control.Y = newBox.Y + (orig.Control.Y-oldBox.Y)*sy
			e.scene.Links[i].Control2.X = newBox.X + (orig.Control2.X-oldBox.X)*sx
			e.scene.Links[i].Control2.Y = newBox.Y + (orig.Control2.Y-oldBox.Y)*sy
		}
	}
}

func (e *Engine) hitTestAny(w Vec2) string {
	if id := e.hitTestText(w); id != "" {
		return id
	}
	if id := e.hitTestRect(w); id != "" {
		return id
	}
	if id := e.hitTestStroke(w); id != "" {
		return id
	}
	if id := e.hitTestImage(w); id != "" {
		return id
	}
	return e.hitTestLink(w)
}

func (e *Engine) selectInRect(m Rect) {
	e.selectedIDs = make(map[string]bool)
	for _, t := range e.scene.Texts {
		if t.Bounds().Intersects(m) {
			e.selectedIDs[t.ID] = true
		}
	}
	for _, r := range e.scene.Rects {
		if r.Bounds().Intersects(m) {
			e.selectedIDs[r.ID] = true
		}
	}
	for _, im := range e.scene.Images {
		if im.Bounds().Intersects(m) {
			e.selectedIDs[im.ID] = true
		}
	}
	for _, s := range e.scene.Strokes {
		if s.Bounds.Intersects(m) {
			e.selectedIDs[s.ID] = true
		}
	}
	for _, l := range e.scene.Links {
		lb := computeBounds([]Vec2{l.From, l.Control, l.Control2, l.To})
		if lb.Intersects(m) {
			e.selectedIDs[l.ID] = true
		}
	}
}

func (e *Engine) eraseAt(w Vec2) {
	hitID := e.hitTestAny(w)
	if hitID == "" {
		return
	}
	if !e.erasedInDrag {
		e.pushUndo()
		e.erasedInDrag = true
	}
	e.deleteIDs(map[string]bool{hitID: true})
	e.dirty = true
}

func (e *Engine) removeTextAndDetachLinks(id string) {
	texts := e.scene.Texts[:0]
	for _, t := range e.scene.Texts {
		if t.ID != id {
			texts = append(texts, t)
		}
	}
	e.scene.Texts = texts
	delete(e.selectedIDs, id)
	for i := range e.scene.Links {
		if e.scene.Links[i].FromID == id {
			e.scene.Links[i].FromID = ""
		}
		if e.scene.Links[i].ToID == id {
			e.scene.Links[i].ToID = ""
		}
	}
}

func (e *Engine) deleteIDs(ids map[string]bool) {
	strokes := make([]Stroke, 0, len(e.scene.Strokes))
	for _, s := range e.scene.Strokes {
		if !ids[s.ID] {
			strokes = append(strokes, s)
		}
	}
	e.scene.Strokes = strokes

	rects := make([]RectNode, 0, len(e.scene.Rects))
	for _, r := range e.scene.Rects {
		if !ids[r.ID] {
			rects = append(rects, r)
		}
	}
	e.scene.Rects = rects

	images := make([]ImageNode, 0, len(e.scene.Images))
	for _, im := range e.scene.Images {
		if !ids[im.ID] {
			images = append(images, im)
		}
	}
	e.scene.Images = images

	texts := make([]TextNode, 0, len(e.scene.Texts))
	for _, t := range e.scene.Texts {
		if !ids[t.ID] {
			texts = append(texts, t)
		}
	}
	e.scene.Texts = texts

	links := make([]LinkNode, 0, len(e.scene.Links))
	for _, l := range e.scene.Links {
		// Remove explicitly selected links, or links whose attached node was deleted
		if ids[l.ID] || (l.FromID != "" && ids[l.FromID]) || (l.ToID != "" && ids[l.ToID]) {
			continue
		}
		links = append(links, l)
	}
	e.scene.Links = links
}

func (e *Engine) computeSelectionBounds() *Rect {
	hasAny := false
	var minX, minY, maxX, maxY float64
	expand := func(r Rect) {
		if !hasAny {
			minX, minY, maxX, maxY = r.X, r.Y, r.X+r.W, r.Y+r.H
			hasAny = true
			return
		}
		if r.X < minX {
			minX = r.X
		}
		if r.Y < minY {
			minY = r.Y
		}
		if r.X+r.W > maxX {
			maxX = r.X + r.W
		}
		if r.Y+r.H > maxY {
			maxY = r.Y + r.H
		}
	}

	for _, s := range e.scene.Strokes {
		if e.selectedIDs[s.ID] {
			expand(s.Bounds)
		}
	}
	for _, r := range e.scene.Rects {
		if e.selectedIDs[r.ID] {
			expand(r.Bounds())
		}
	}
	for _, im := range e.scene.Images {
		if e.selectedIDs[im.ID] {
			expand(im.Bounds())
		}
	}
	for _, t := range e.scene.Texts {
		if e.selectedIDs[t.ID] {
			expand(t.Bounds())
		}
	}
	for _, l := range e.scene.Links {
		if e.selectedIDs[l.ID] {
			expand(computeBounds([]Vec2{l.From, l.Control, l.Control2, l.To}))
		}
	}
	if !hasAny {
		return nil
	}
	return &Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

func cloneScene(src Scene) Scene {
	out := Scene{
		Strokes: make([]Stroke, len(src.Strokes)),
		Rects:   make([]RectNode, len(src.Rects)),
		Images:  make([]ImageNode, len(src.Images)),
		Texts:   make([]TextNode, len(src.Texts)),
		Links:   make([]LinkNode, len(src.Links)),
	}
	for i, s := range src.Strokes {
		cp := s
		cp.Points = append([]Point(nil), s.Points...)
		cp.Outline = append([]Vec2(nil), s.Outline...)
		out.Strokes[i] = cp
	}
	copy(out.Rects, src.Rects)
	copy(out.Images, src.Images)
	copy(out.Texts, src.Texts)
	copy(out.Links, src.Links)
	return out
}

func evalCubicBezier(p0, p1, p2, p3 Vec2, t float64) Vec2 {
	u := 1 - t
	uu := u * u
	tt := t * t
	return Vec2{
		X: uu*u*p0.X + 3*uu*t*p1.X + 3*u*tt*p2.X + tt*t*p3.X,
		Y: uu*u*p0.Y + 3*uu*t*p1.Y + 3*u*tt*p2.Y + tt*t*p3.Y,
	}
}

func distToSegment(p, a, b Vec2) float64 {
	dx := b.X - a.X
	dy := b.Y - a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-9 {
		return dist2D(p, a)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	proj := Vec2{X: a.X + t*dx, Y: a.Y + t*dy}
	return dist2D(p, proj)
}
