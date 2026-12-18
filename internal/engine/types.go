package engine

import "math"

// Tool represents the active interaction tool on the canvas.
type Tool string

const (
	ToolSelect Tool = "select"
	ToolDraw   Tool = "draw"
	ToolRect   Tool = "rect"
	ToolText   Tool = "text"
	ToolLink   Tool = "link"
	ToolEraser Tool = "eraser"
)

// Point represents a raw pointer sample in world coordinates.
type Point struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Pressure  float64 `json:"pressure"`
	Timestamp float64 `json:"t"`
}

// Vec2 is a 2D point in world or screen space.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Rect is an axis-aligned bounding box in world coordinates.
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r Rect) Center() Vec2 {
	return Vec2{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func (r Rect) Contains(p Vec2, pad float64) bool {
	return p.X >= r.X-pad && p.X <= r.X+r.W+pad &&
		p.Y >= r.Y-pad && p.Y <= r.Y+r.H+pad
}

func (r Rect) Intersects(o Rect) bool {
	return r.X <= o.X+o.W && r.X+r.W >= o.X &&
		r.Y <= o.Y+o.H && r.Y+r.H >= o.Y
}

// Camera manages pan and zoom on the infinite canvas.
type Camera struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

func (c Camera) ScreenToWorld(sx, sy float64) Vec2 {
	z := c.Zoom
	if z <= 0 {
		z = 1
	}
	return Vec2{
		X: (sx - c.X) / z,
		Y: (sy - c.Y) / z,
	}
}

func (c Camera) WorldToScreen(wx, wy float64) Vec2 {
	return Vec2{
		X: wx*c.Zoom + c.X,
		Y: wy*c.Zoom + c.Y,
	}
}

// Stroke is a smooth freehand drawing element.
type Stroke struct {
	ID      string  `json:"id"`
	Points  []Point `json:"points"`
	Outline []Vec2  `json:"outline"`
	Color   string  `json:"color"`
	Size    float64 `json:"size"`
	Bounds  Rect    `json:"bounds"`
}

// RectNode is a rounded rectangle shape on the canvas.
type RectNode struct {
	ID          string  `json:"id"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	W           float64 `json:"w"`
	H           float64 `json:"h"`
	Color       string  `json:"color"`
	StrokeWidth float64 `json:"strokeWidth"`
	Radius      float64 `json:"radius"`
	Label       string  `json:"label,omitempty"`
	FontSize    float64 `json:"fontSize,omitempty"`
}

func (r RectNode) Bounds() Rect {
	return Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
}

// TextNode is a text block placed on the canvas.
type TextNode struct {
	ID       string  `json:"id"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Content  string  `json:"content"`
	Color    string  `json:"color"`
	FontSize float64 `json:"fontSize"`
}

func (t TextNode) Bounds() Rect {
	w := t.Width
	if w < 10 {
		w = 10
	}
	h := t.Height
	if h < 14 {
		h = 14
	}
	return Rect{X: t.X, Y: t.Y, W: w, H: h}
}

// LinkNode is a smart connector / arrow between two elements or free points.
type LinkNode struct {
	ID       string `json:"id"`
	FromID   string `json:"fromId,omitempty"`
	ToID     string `json:"toId,omitempty"`
	From     Vec2   `json:"from"`
	To       Vec2   `json:"to"`
	Control  Vec2   `json:"control"`
	Control2 Vec2   `json:"control2"`
	Color    string `json:"color"`
	HasArrow bool   `json:"hasArrow"`
}

// ImageNode is an embedded screenshot or image placed on the canvas.
type ImageNode struct {
	ID      string  `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	DataURL string  `json:"dataUrl"`
}

func (im ImageNode) Bounds() Rect {
	return Rect{X: im.X, Y: im.Y, W: im.W, H: im.H}
}

// Scene holds the persistent document state.
type Scene struct {
	Strokes []Stroke    `json:"strokes"`
	Rects   []RectNode  `json:"rects"`
	Images  []ImageNode `json:"images"`
	Texts   []TextNode  `json:"texts"`
	Links   []LinkNode  `json:"links"`
}

// RenderState is the snapshot exported to the Canvas2D frontend.
type RenderState struct {
	Dirty         bool       `json:"dirty"`
	Camera        Camera     `json:"camera"`
	Tool          Tool       `json:"tool"`
	Color         string     `json:"color"`
	StrokeSize    float64    `json:"strokeSize"`
	Cursor        string     `json:"cursor"`
	Scene         Scene      `json:"scene"`
	ActiveStroke  *Stroke    `json:"activeStroke,omitempty"`
	ActiveRect    *RectNode  `json:"activeRect,omitempty"`
	ActiveLink    *LinkNode  `json:"activeLink,omitempty"`
	SelectedIDs   []string   `json:"selectedIds,omitempty"`
	SelectionBox  *Rect      `json:"selectionBox,omitempty"`
	Marquee       *Rect      `json:"marquee,omitempty"`
	HoverTargetID string     `json:"hoverTargetId,omitempty"`
	EditingTextID string     `json:"editingTextId,omitempty"`
	EditingRectID string     `json:"editingRectId,omitempty"`
	IsDragging    bool       `json:"isDragging"`
	CanUndo       bool       `json:"canUndo"`
	CanRedo       bool       `json:"canRedo"`
}

func dist2D(a, b Vec2) float64 {
	return math.Hypot(b.X-a.X, b.Y-a.Y)
}
