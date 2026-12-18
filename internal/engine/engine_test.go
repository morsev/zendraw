package engine

import (
	"math"
	"testing"
)

func TestDrawAndUndoRedo(t *testing.T) {
	e := NewEngine()
	e.SetTool(ToolDraw)

	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(130, 115, 0.5, 1, false, 26)
	e.OnPointerMove(165, 140, 0.5, 1, false, 42)
	e.OnPointerUp(165, 140)

	state := e.GetRenderState()
	if len(state.Scene.Strokes) != 1 {
		t.Fatalf("expected 1 stroke after drawing, got %d", len(state.Scene.Strokes))
	}
	if !state.CanUndo {
		t.Fatal("expected CanUndo to be true after drawing")
	}

	e.Undo()
	state = e.GetRenderState()
	if len(state.Scene.Strokes) != 0 {
		t.Fatalf("expected 0 strokes after Undo, got %d", len(state.Scene.Strokes))
	}
	if !state.CanRedo {
		t.Fatal("expected CanRedo to be true after Undo")
	}

	e.Redo()
	state = e.GetRenderState()
	if len(state.Scene.Strokes) != 1 {
		t.Fatalf("expected 1 stroke after Redo, got %d", len(state.Scene.Strokes))
	}
}

func TestTextAndSmartLinkMovement(t *testing.T) {
	e := NewEngine()

	// Create first text node
	e.SetTool(ToolText)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerUp(100, 100)
	id1 := e.GetRenderState().EditingTextID
	if id1 == "" {
		t.Fatal("expected EditingTextID to be set for first text node")
	}
	e.CommitText(id1, "Start", 120, 34)

	// Create second text node
	e.SetTool(ToolText)
	e.OnPointerDown(400, 200, 0.5, 1, false, false, 20)
	e.OnPointerUp(400, 200)
	id2 := e.GetRenderState().EditingTextID
	if id2 == "" {
		t.Fatal("expected EditingTextID to be set for second text node")
	}
	e.CommitText(id2, "End", 120, 34)

	// Link first text node to second text node
	e.SetTool(ToolLink)
	e.OnPointerDown(160, 117, 0.5, 1, false, false, 30)
	e.OnPointerMove(460, 217, 0.5, 1, false, 45)
	e.OnPointerUp(460, 217)

	state := e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(state.Scene.Links))
	}
	link := state.Scene.Links[0]
	if link.FromID != id1 || link.ToID != id2 {
		t.Fatalf("expected link bound from %q to %q, got from %q to %q", id1, id2, link.FromID, link.ToID)
	}
	origFrom := link.From

	// Switch to Select tool, click first text node, and drag by (100, 50)
	e.SetTool(ToolSelect)
	e.OnPointerDown(160, 117, 0.5, 1, false, false, 60)
	e.OnPointerMove(260, 167, 0.5, 1, false, 80)
	e.OnPointerUp(260, 167)

	state = e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link after move, got %d", len(state.Scene.Links))
	}
	movedLink := state.Scene.Links[0]
	if movedLink.FromID != id1 {
		t.Fatalf("expected FromID %q to be preserved, got %q", id1, movedLink.FromID)
	}
	if movedLink.ToID != id2 {
		t.Fatalf("expected ToID %q to be preserved, got %q", id2, movedLink.ToID)
	}
	if math.Hypot(movedLink.From.X-origFrom.X, movedLink.From.Y-origFrom.Y) < 10 {
		t.Fatalf("expected link From point to move significantly from %+v, got %+v", origFrom, movedLink.From)
	}
	if movedLink.From.X <= origFrom.X || movedLink.From.Y <= origFrom.Y {
		t.Fatalf("expected link From point to move positively with node drag (100, 50): orig %+v -> moved %+v", origFrom, movedLink.From)
	}
}

func TestExportImportJSON(t *testing.T) {
	e := NewEngine()

	// Add a stroke
	e.SetTool(ToolDraw)
	e.OnPointerDown(20, 30, 0.5, 1, false, false, 10)
	e.OnPointerMove(50, 60, 0.5, 1, false, 26)
	e.OnPointerMove(90, 80, 0.5, 1, false, 42)
	e.OnPointerUp(90, 80)

	// Add two text nodes
	e.SetTool(ToolText)
	e.OnPointerDown(150, 100, 0.5, 1, false, false, 50)
	e.OnPointerUp(150, 100)
	id1 := e.GetRenderState().EditingTextID
	e.CommitText(id1, "Alpha", 120, 34)

	e.SetTool(ToolText)
	e.OnPointerDown(380, 220, 0.5, 1, false, false, 60)
	e.OnPointerUp(380, 220)
	id2 := e.GetRenderState().EditingTextID
	e.CommitText(id2, "Beta", 120, 34)

	// Add a link between them
	e.SetTool(ToolLink)
	e.OnPointerDown(210, 117, 0.5, 1, false, false, 70)
	e.OnPointerMove(440, 237, 0.5, 1, false, 85)
	e.OnPointerUp(440, 237)

	origState := e.GetRenderState()
	if len(origState.Scene.Strokes) != 1 || len(origState.Scene.Texts) != 2 || len(origState.Scene.Links) != 1 {
		t.Fatalf("unexpected initial counts: strokes=%d texts=%d links=%d",
			len(origState.Scene.Strokes), len(origState.Scene.Texts), len(origState.Scene.Links))
	}

	exported, err := e.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}

	e.Clear()
	cleared := e.GetRenderState()
	if len(cleared.Scene.Strokes) != 0 || len(cleared.Scene.Texts) != 0 || len(cleared.Scene.Links) != 0 {
		t.Fatalf("expected empty scene after Clear, got strokes=%d texts=%d links=%d",
			len(cleared.Scene.Strokes), len(cleared.Scene.Texts), len(cleared.Scene.Links))
	}

	if err := e.ImportJSON(exported); err != nil {
		t.Fatalf("ImportJSON failed: %v", err)
	}

	imported := e.GetRenderState()
	if len(imported.Scene.Strokes) != len(origState.Scene.Strokes) {
		t.Fatalf("stroke count mismatch: got %d, want %d", len(imported.Scene.Strokes), len(origState.Scene.Strokes))
	}
	if len(imported.Scene.Texts) != len(origState.Scene.Texts) {
		t.Fatalf("text count mismatch: got %d, want %d", len(imported.Scene.Texts), len(origState.Scene.Texts))
	}
	if len(imported.Scene.Links) != len(origState.Scene.Links) {
		t.Fatalf("link count mismatch: got %d, want %d", len(imported.Scene.Links), len(origState.Scene.Links))
	}

	if imported.Scene.Texts[0].Content != "Alpha" || imported.Scene.Texts[1].Content != "Beta" {
		t.Fatalf("text contents mismatch: got %q, %q", imported.Scene.Texts[0].Content, imported.Scene.Texts[1].Content)
	}

	origLink := origState.Scene.Links[0]
	impLink := imported.Scene.Links[0]
	if impLink.FromID != origLink.FromID || impLink.ToID != origLink.ToID {
		t.Fatalf("link bindings mismatch: got (%q -> %q), want (%q -> %q)",
			impLink.FromID, impLink.ToID, origLink.FromID, origLink.ToID)
	}
	if math.Abs(impLink.From.X-origLink.From.X) > 1e-6 || math.Abs(impLink.From.Y-origLink.From.Y) > 1e-6 ||
		math.Abs(impLink.To.X-origLink.To.X) > 1e-6 || math.Abs(impLink.To.Y-origLink.To.Y) > 1e-6 {
		t.Fatalf("link endpoints mismatch: got (%+v -> %+v), want (%+v -> %+v)",
			impLink.From, impLink.To, origLink.From, origLink.To)
	}
}

func TestSelectBoxDragStroke(t *testing.T) {
	e := NewEngine()
	e.SetTool(ToolDraw)
	// Draw an L/U shaped stroke whose center is empty space inside its bounding box
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(100, 220, 0.5, 1, false, 20)
	e.OnPointerMove(220, 220, 0.5, 1, false, 30)
	e.OnPointerMove(220, 100, 0.5, 1, false, 40)
	e.OnPointerUp(220, 100)

	origBounds := e.GetRenderState().Scene.Strokes[0].Bounds

	// Select the stroke by clicking on a stroke segment
	e.SetTool(ToolSelect)
	e.OnPointerDown(100, 160, 0.5, 1, false, false, 50)
	e.OnPointerUp(100, 160)
	if len(e.GetRenderState().SelectedIDs) != 1 {
		t.Fatal("expected stroke to be selected")
	}

	// Grab empty interior of the selection box (160, 150) and drag by (50, 40)
	e.OnPointerDown(160, 150, 0.5, 1, false, false, 60)
	e.OnPointerMove(210, 190, 0.5, 1, false, 75)
	e.OnPointerUp(210, 190)

	movedBounds := e.GetRenderState().Scene.Strokes[0].Bounds
	if math.Abs((movedBounds.X-origBounds.X)-50) > 1e-6 || math.Abs((movedBounds.Y-origBounds.Y)-40) > 1e-6 {
		t.Fatalf("expected stroke to translate by (50, 40), got (%v, %v)", movedBounds.X-origBounds.X, movedBounds.Y-origBounds.Y)
	}
}

func TestRectToolAndLink(t *testing.T) {
	e := NewEngine()

	// Draw rectangle from (100, 100) to (220, 180)
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(220, 180, 0.5, 1, false, 20)
	e.OnPointerUp(220, 180)

	state := e.GetRenderState()
	if len(state.Scene.Rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(state.Scene.Rects))
	}
	rectNode := state.Scene.Rects[0]

	// Create text node at (340, 140) and commit "box" (36x24)
	e.SetTool(ToolText)
	e.OnPointerDown(340, 140, 0.5, 1, false, false, 30)
	e.OnPointerUp(340, 140)
	textID := e.GetRenderState().EditingTextID
	if textID == "" {
		t.Fatal("expected EditingTextID to be set for text node")
	}
	e.CommitText(textID, "box", 36, 24)

	// Link rect (center 160, 140) to text (center ~358, 152 -> 355, 152)
	e.SetTool(ToolLink)
	e.OnPointerDown(160, 140, 0.5, 1, false, false, 40)
	e.OnPointerMove(355, 152, 0.5, 1, false, 50)
	e.OnPointerUp(355, 152)

	state = e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(state.Scene.Links))
	}
	origLink := state.Scene.Links[0]
	if origLink.FromID != rectNode.ID || origLink.ToID != textID {
		t.Fatalf("expected link from %q to %q, got from %q to %q", rectNode.ID, textID, origLink.FromID, origLink.ToID)
	}

	// Drag rect by (40, 50) using ToolSelect
	e.SetTool(ToolSelect)
	e.OnPointerDown(160, 140, 0.5, 1, false, false, 60)
	e.OnPointerMove(200, 190, 0.5, 1, false, 75)
	e.OnPointerUp(200, 190)

	state = e.GetRenderState()
	movedRect := state.Scene.Rects[0]
	if math.Abs((movedRect.X-rectNode.X)-40) > 1e-6 || math.Abs((movedRect.Y-rectNode.Y)-50) > 1e-6 {
		t.Fatalf("expected rect to move by (40, 50), got (%v, %v)", movedRect.X-rectNode.X, movedRect.Y-rectNode.Y)
	}
	movedLink := state.Scene.Links[0]
	if movedLink.FromID != rectNode.ID {
		t.Fatalf("expected FromID %q to be preserved, got %q", rectNode.ID, movedLink.FromID)
	}
	if math.Hypot(movedLink.From.X-origLink.From.X, movedLink.From.Y-origLink.From.Y) < 10 {
		t.Fatalf("expected LinkNode.From to update when rect moved: orig %+v -> moved %+v", origLink.From, movedLink.From)
	}
}

func TestTightTextBounds(t *testing.T) {
	e := NewEngine()
	e.SetTool(ToolText)
	e.OnPointerDown(50, 50, 0.5, 1, false, false, 10)
	e.OnPointerUp(50, 50)

	id := e.GetRenderState().EditingTextID
	if id == "" {
		t.Fatal("expected EditingTextID to be set")
	}
	e.CommitText(id, "a", 12, 24)

	state := e.GetRenderState()
	if len(state.Scene.Texts) != 1 {
		t.Fatalf("expected 1 text node, got %d", len(state.Scene.Texts))
	}
	bounds := state.Scene.Texts[0].Bounds()
	if bounds.W != 12 || bounds.H != 24 {
		t.Fatalf("expected tight bounds W=12, H=24, got W=%v, H=%v", bounds.W, bounds.H)
	}
}

func TestSelectAllCopyPaste(t *testing.T) {
	e := NewEngine()

	// Create 1 rect
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(200, 160, 0.5, 1, false, 20)
	e.OnPointerUp(200, 160)

	// Create 1 text node
	e.SetTool(ToolText)
	e.OnPointerDown(320, 120, 0.5, 1, false, false, 30)
	e.OnPointerUp(320, 120)
	textID := e.GetRenderState().EditingTextID
	if textID == "" {
		t.Fatal("expected EditingTextID to be set")
	}
	e.CommitText(textID, "node", 48, 24)

	// Create 1 link between them
	e.SetTool(ToolLink)
	e.OnPointerDown(150, 130, 0.5, 1, false, false, 40)
	e.OnPointerMove(340, 132, 0.5, 1, false, 50)
	e.OnPointerUp(340, 132)

	state := e.GetRenderState()
	if len(state.Scene.Rects) != 1 || len(state.Scene.Texts) != 1 || len(state.Scene.Links) != 1 {
		t.Fatalf("unexpected initial counts: rects=%d texts=%d links=%d",
			len(state.Scene.Rects), len(state.Scene.Texts), len(state.Scene.Links))
	}
	origLink := state.Scene.Links[0]

	e.SelectAll()
	if got := len(e.GetRenderState().SelectedIDs); got != 3 {
		t.Fatalf("expected 3 selected IDs after SelectAll, got %d", got)
	}

	if n := e.CopySelected(); n != 3 {
		t.Fatalf("expected CopySelected to return 3, got %d", n)
	}

	e.Paste()
	state = e.GetRenderState()
	if len(state.Scene.Rects) != 2 || len(state.Scene.Texts) != 2 || len(state.Scene.Links) != 2 {
		t.Fatalf("expected 2 rects, 2 texts, 2 links after Paste, got rects=%d texts=%d links=%d",
			len(state.Scene.Rects), len(state.Scene.Texts), len(state.Scene.Links))
	}

	pastedRect := state.Scene.Rects[1]
	pastedText := state.Scene.Texts[1]
	pastedLink := state.Scene.Links[1]

	if pastedLink.ID == origLink.ID {
		t.Fatalf("expected pasted link to have a different ID, got %q", pastedLink.ID)
	}
	if pastedLink.FromID == origLink.FromID || pastedLink.ToID == origLink.ToID {
		t.Fatalf("expected pasted link bindings (%q -> %q) to differ from original (%q -> %q)",
			pastedLink.FromID, pastedLink.ToID, origLink.FromID, origLink.ToID)
	}
	if pastedLink.FromID != pastedRect.ID || pastedLink.ToID != pastedText.ID {
		t.Fatalf("expected pasted link bound to pasted rect %q and text %q, got (%q -> %q)",
			pastedRect.ID, pastedText.ID, pastedLink.FromID, pastedLink.ToID)
	}

	e.Undo()
	state = e.GetRenderState()
	if len(state.Scene.Rects) != 1 || len(state.Scene.Texts) != 1 || len(state.Scene.Links) != 1 {
		t.Fatalf("expected counts to return to 1 rect, 1 text, 1 link after Undo, got rects=%d texts=%d links=%d",
			len(state.Scene.Rects), len(state.Scene.Texts), len(state.Scene.Links))
	}
}

func TestCornerResizeRectAndText(t *testing.T) {
	e := NewEngine()

	// Draw RectNode from (100, 100) to (200, 180)
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(200, 180, 0.5, 1, false, 20)
	e.OnPointerUp(200, 180)

	// Switch to ToolSelect and drag "se" corner handle at (206, 186) to (256, 216)
	e.SetTool(ToolSelect)
	e.OnPointerDown(206, 186, 0.5, 1, false, false, 30)
	e.OnPointerMove(256, 216, 0.5, 1, false, 40)
	e.OnPointerUp(256, 216)

	state := e.GetRenderState()
	if len(state.Scene.Rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(state.Scene.Rects))
	}
	rect := state.Scene.Rects[0]
	if math.Abs(rect.W-150) > 1e-6 || math.Abs(rect.H-110) > 1e-6 {
		t.Fatalf("expected resized rect W=150, H=110, got W=%v, H=%v", rect.W, rect.H)
	}

	e.Undo()
	state = e.GetRenderState()
	rect = state.Scene.Rects[0]
	if math.Abs(rect.W-100) > 1e-6 || math.Abs(rect.H-80) > 1e-6 {
		t.Fatalf("expected rect after Undo W=100, H=80, got W=%v, H=%v", rect.W, rect.H)
	}

	// Create TextNode at (300, 300) and commit "hello" (55x22)
	e.SetTool(ToolText)
	e.OnPointerDown(300, 300, 0.5, 1, false, false, 50)
	e.OnPointerUp(300, 300)
	id := e.GetRenderState().EditingTextID
	if id == "" {
		t.Fatal("expected EditingTextID to be set for text node")
	}
	e.CommitText(id, "hello", 55, 22)

	// Switch to ToolSelect (CommitText keeps text selected) and drag "se" handle at (361, 328) by (+55, +22) to (416, 350)
	e.SetTool(ToolSelect)
	e.OnPointerDown(361, 328, 0.5, 1, false, false, 60)
	e.OnPointerMove(416, 350, 0.5, 1, false, 70)
	e.OnPointerUp(416, 350)

	state = e.GetRenderState()
	if len(state.Scene.Texts) != 1 {
		t.Fatalf("expected 1 text node, got %d", len(state.Scene.Texts))
	}
	txt := state.Scene.Texts[0]
	if txt.FontSize <= 24 {
		t.Fatalf("expected TextNode.FontSize to scale up significantly > 18, got %v", txt.FontSize)
	}
	if txt.Bounds().W <= 55 {
		t.Fatalf("expected TextNode.Bounds().W > 55, got %v", txt.Bounds().W)
	}
}

func TestLinkFollowsBothOriginAndTarget(t *testing.T) {
	e := NewEngine()

	// Create text node A at (100, 100)
	e.SetTool(ToolText)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerUp(100, 100)
	idA := e.GetRenderState().EditingTextID
	if idA == "" {
		t.Fatal("expected EditingTextID to be set for text node A")
	}
	e.CommitText(idA, "A", 14, 21)

	// Create text node B at (350, 220)
	e.SetTool(ToolText)
	e.OnPointerDown(350, 220, 0.5, 1, false, false, 20)
	e.OnPointerUp(350, 220)
	idB := e.GetRenderState().EditingTextID
	if idB == "" {
		t.Fatal("expected EditingTextID to be set for text node B")
	}
	e.CommitText(idB, "B", 14, 21)

	// Link starting near A's edge at (124, 110) and releasing on B at (357, 230)
	e.SetTool(ToolLink)
	e.OnPointerDown(124, 110, 0.5, 1, false, false, 30)
	e.OnPointerMove(357, 230, 0.5, 1, false, 40)
	e.OnPointerUp(357, 230)

	state := e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(state.Scene.Links))
	}
	link := state.Scene.Links[0]
	if link.FromID != idA || link.ToID != idB {
		t.Fatalf("expected link from %q to %q, got from %q to %q", idA, idB, link.FromID, link.ToID)
	}
	origFrom := link.From
	origTo := link.To

	// Drag A (origin) from (107, 110) to (107, 180)
	e.SetTool(ToolSelect)
	e.OnPointerDown(107, 110, 0.5, 1, false, false, 50)
	e.OnPointerMove(107, 180, 0.5, 1, false, 60)
	e.OnPointerUp(107, 180)

	state = e.GetRenderState()
	link = state.Scene.Links[0]
	if link.FromID != idA {
		t.Fatalf("expected FromID %q to be preserved, got %q", idA, link.FromID)
	}
	if link.From.Y <= origFrom.Y+30 {
		t.Fatalf("expected link.From.Y > %v, got %v", origFrom.Y+30, link.From.Y)
	}

	// Drag B (target) from (357, 230) to (420, 230)
	e.OnPointerDown(357, 230, 0.5, 1, false, false, 70)
	e.OnPointerMove(420, 230, 0.5, 1, false, 80)
	e.OnPointerUp(420, 230)

	state = e.GetRenderState()
	link = state.Scene.Links[0]
	if link.ToID != idB {
		t.Fatalf("expected ToID %q to be preserved, got %q", idB, link.ToID)
	}
	if link.To.X <= origTo.X+30 {
		t.Fatalf("expected link.To.X > %v, got %v", origTo.X+30, link.To.X)
	}
}

func TestAutoSwitchToSelectOnShortcuts(t *testing.T) {
	e := NewEngine()

	// Draw a rect from (100, 100) to (200, 160)
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(200, 160, 0.5, 1, false, 20)
	e.OnPointerUp(200, 160)

	e.SelectAll()
	state := e.GetRenderState()
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after SelectAll, got %q", state.Tool)
	}
	if len(state.SelectedIDs) != 1 {
		t.Fatalf("expected 1 selected ID after SelectAll, got %d", len(state.SelectedIDs))
	}

	e.SetTool(ToolDraw)
	if n := e.CopySelected(); n != 1 {
		t.Fatalf("expected CopySelected to copy 1 item, got %d", n)
	}
	e.Paste()

	state = e.GetRenderState()
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after Paste, got %q", state.Tool)
	}
	if len(state.Scene.Rects) != 2 {
		t.Fatalf("expected 2 rects after Paste, got %d", len(state.Scene.Rects))
	}
}

func TestImageNodeAddResizeLinkCopyPaste(t *testing.T) {
	e := NewEngine()

	id := e.AddImage(100, 100, 200, 100, "data:image/png;base64,abc")
	if id == "" {
		t.Fatal("expected non-empty image ID")
	}
	state := e.GetRenderState()
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after AddImage, got %q", state.Tool)
	}

	// Grab "se" corner handle at (306, 206) and drag to (406, 226) (+100, +20)
	e.OnPointerDown(306, 206, 0.5, 1, false, false, 10)
	e.OnPointerMove(406, 226, 0.5, 1, false, 20)
	e.OnPointerUp(406, 226)

	state = e.GetRenderState()
	if len(state.Scene.Images) != 1 {
		t.Fatalf("expected 1 image, got %d", len(state.Scene.Images))
	}
	im := state.Scene.Images[0]
	if im.W <= 200 {
		t.Fatalf("expected resized image W > 200, got %v", im.W)
	}
	if math.Abs(im.W/im.H-2.0) >= 1e-4 {
		t.Fatalf("expected 2:1 aspect ratio, got W=%v H=%v (ratio=%v)", im.W, im.H, im.W/im.H)
	}

	// Create a TextNode and link it to the ImageNode
	e.SetTool(ToolText)
	e.OnPointerDown(500, 150, 0.5, 1, false, false, 30)
	e.OnPointerUp(500, 150)
	textID := e.GetRenderState().EditingTextID
	if textID == "" {
		t.Fatal("expected EditingTextID to be set for text node")
	}
	e.CommitText(textID, "caption", 60, 24)

	imgCenterX := im.X + im.W/2
	imgCenterY := im.Y + im.H/2
	e.SetTool(ToolLink)
	e.OnPointerDown(530, 162, 0.5, 1, false, false, 40)
	e.OnPointerMove(imgCenterX, imgCenterY, 0.5, 1, false, 50)
	e.OnPointerUp(imgCenterX, imgCenterY)

	state = e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(state.Scene.Links))
	}
	link := state.Scene.Links[0]
	if link.ToID != id && link.FromID != id {
		t.Fatalf("expected link attached to image %q, got FromID=%q ToID=%q", id, link.FromID, link.ToID)
	}
	origTo := link.To

	// Drag the ImageNode in ToolSelect and verify link stays attached
	e.SetTool(ToolSelect)
	e.OnPointerDown(imgCenterX, imgCenterY, 0.5, 1, false, false, 60)
	e.OnPointerMove(imgCenterX, imgCenterY+80, 0.5, 1, false, 70)
	e.OnPointerUp(imgCenterX, imgCenterY+80)

	state = e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link after dragging image, got %d", len(state.Scene.Links))
	}
	movedLink := state.Scene.Links[0]
	if movedLink.ToID != id && movedLink.FromID != id {
		t.Fatalf("expected link to stay attached to image %q after drag, got FromID=%q ToID=%q", id, movedLink.FromID, movedLink.ToID)
	}
	if movedLink.To.Y <= origTo.Y+30 {
		t.Fatalf("expected link To.Y to move with image drag: orig %+v -> moved %+v", origTo, movedLink.To)
	}

	e.SelectAll()
	e.CopySelected()
	e.Paste()

	state = e.GetRenderState()
	if len(state.Scene.Images) != 2 {
		t.Fatalf("expected 2 images after Paste, got %d", len(state.Scene.Images))
	}
}

func TestAutoSelectAfterCreation(t *testing.T) {
	e := NewEngine()

	// Draw rectangle (100, 100) -> (200, 170)
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(200, 170, 0.5, 1, false, 20)
	e.OnPointerUp(200, 170)

	state := e.GetRenderState()
	if len(state.Scene.Rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(state.Scene.Rects))
	}
	rectID := state.Scene.Rects[0].ID
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after rect creation, got %q", state.Tool)
	}
	if len(state.SelectedIDs) != 1 || state.SelectedIDs[0] != rectID {
		t.Fatalf("expected SelectedIDs [%q], got %v", rectID, state.SelectedIDs)
	}

	// Create text node at (300, 120) and commit
	e.SetTool(ToolText)
	e.OnPointerDown(300, 120, 0.5, 1, false, false, 30)
	e.OnPointerUp(300, 120)
	textID := e.GetRenderState().EditingTextID
	if textID == "" {
		t.Fatal("expected EditingTextID to be set for text node")
	}
	e.CommitText(textID, "node", 44, 21)

	state = e.GetRenderState()
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after CommitText, got %q", state.Tool)
	}
	if len(state.SelectedIDs) != 1 || state.SelectedIDs[0] != textID {
		t.Fatalf("expected SelectedIDs [%q], got %v", textID, state.SelectedIDs)
	}

	// Draw link from (150, 135) to (320, 130)
	e.SetTool(ToolLink)
	e.OnPointerDown(150, 135, 0.5, 1, false, false, 40)
	e.OnPointerMove(320, 130, 0.5, 1, false, 50)
	e.OnPointerUp(320, 130)

	state = e.GetRenderState()
	if len(state.Scene.Links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(state.Scene.Links))
	}
	linkID := state.Scene.Links[0].ID
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after link creation, got %q", state.Tool)
	}
	if len(state.SelectedIDs) != 1 || state.SelectedIDs[0] != linkID {
		t.Fatalf("expected SelectedIDs [%q], got %v", linkID, state.SelectedIDs)
	}

	// Verify ToolDraw stays in ToolDraw after drawing a stroke
	e.SetTool(ToolDraw)
	e.OnPointerDown(50, 50, 0.5, 1, false, false, 60)
	e.OnPointerMove(80, 90, 0.5, 1, false, 70)
	e.OnPointerUp(80, 90)

	state = e.GetRenderState()
	if state.Tool != ToolDraw {
		t.Fatalf("expected ToolDraw to stay active after drawing a stroke, got %q", state.Tool)
	}
}

func TestDoubleClickRectLabel(t *testing.T) {
	e := NewEngine()

	// Draw a RectNode from (100, 100) to (240, 180)
	e.SetTool(ToolRect)
	e.OnPointerDown(100, 100, 0.5, 1, false, false, 10)
	e.OnPointerMove(240, 180, 0.5, 1, false, 20)
	e.OnPointerUp(240, 180)

	e.OnDoubleClick(170, 140)
	state := e.GetRenderState()
	if state.EditingRectID == "" {
		t.Fatal("expected EditingRectID to be non-empty after double-clicking rect")
	}
	if state.EditingTextID != "" {
		t.Fatalf("expected EditingTextID to be empty, got %q", state.EditingTextID)
	}
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect, got %q", state.Tool)
	}

	e.CommitRectLabel(state.EditingRectID, "Gateway")
	state = e.GetRenderState()
	if state.EditingRectID != "" {
		t.Fatalf("expected EditingRectID to be empty after CommitRectLabel, got %q", state.EditingRectID)
	}
	if len(state.Scene.Rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(state.Scene.Rects))
	}
	if state.Scene.Rects[0].Label != "Gateway" {
		t.Fatalf("expected rect Label %q, got %q", "Gateway", state.Scene.Rects[0].Label)
	}
	if state.Scene.Rects[0].FontSize != 16 {
		t.Fatalf("expected rect FontSize 16, got %v", state.Scene.Rects[0].FontSize)
	}
	if state.Tool != ToolSelect {
		t.Fatalf("expected ToolSelect after CommitRectLabel, got %q", state.Tool)
	}
}
