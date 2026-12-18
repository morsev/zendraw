package engine

import (
	"math"
	"testing"
)

func TestCameraRoundTrip(t *testing.T) {
	zooms := []float64{0.5, 1.0, 2.5}
	camOffsetX, camOffsetY := 137.25, -84.5
	screenPts := []Vec2{
		{X: 0, Y: 0},
		{X: 320.5, Y: 240.75},
		{X: -150.25, Y: 612.125},
	}

	for _, zoom := range zooms {
		cam := Camera{X: camOffsetX, Y: camOffsetY, Zoom: zoom}
		for _, sp := range screenPts {
			world := cam.ScreenToWorld(sp.X, sp.Y)
			rtScreen := cam.WorldToScreen(world.X, world.Y)
			if math.Abs(rtScreen.X-sp.X) > 1e-6 || math.Abs(rtScreen.Y-sp.Y) > 1e-6 {
				t.Fatalf("zoom %v: ScreenToWorld->WorldToScreen mismatch: got %+v, want %+v", zoom, rtScreen, sp)
			}

			rtWorld := cam.ScreenToWorld(rtScreen.X, rtScreen.Y)
			if math.Abs(rtWorld.X-world.X) > 1e-6 || math.Abs(rtWorld.Y-world.Y) > 1e-6 {
				t.Fatalf("zoom %v: WorldToScreen->ScreenToWorld mismatch: got %+v, want %+v", zoom, rtWorld, world)
			}
		}
	}
}

func TestBuildStrokeOutlineSingleDot(t *testing.T) {
	pts := []Point{{X: 120, Y: 80, Pressure: 0.5, Timestamp: 100}}
	outline, bounds := BuildStrokeOutline(pts, 4.0)

	if len(outline) == 0 {
		t.Fatal("expected non-empty outline for single dot")
	}
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("expected positive width and height bounds, got %+v", bounds)
	}
	if !bounds.Contains(Vec2{X: pts[0].X, Y: pts[0].Y}, 0) {
		t.Fatalf("expected bounds %+v to contain dot %+v", bounds, pts[0])
	}
}

func TestBuildStrokeOutlineTwoPoints(t *testing.T) {
	pts := []Point{
		{X: 10, Y: 20, Pressure: 0.5, Timestamp: 10},
		{X: 60, Y: 45, Pressure: 0.5, Timestamp: 30},
	}
	outline, bounds := BuildStrokeOutline(pts, 3.5)

	if len(outline) == 0 {
		t.Fatal("expected non-empty outline for two points")
	}
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("expected positive bounds, got %+v", bounds)
	}
	for _, p := range pts {
		if !bounds.Contains(Vec2{X: p.X, Y: p.Y}, 0) {
			t.Fatalf("expected bounds %+v to contain point %+v", bounds, p)
		}
	}
}

func TestBuildStrokeOutlineCurved(t *testing.T) {
	pts := make([]Point, 0, 8)
	for i := 0; i < 8; i++ {
		x := float64(i) * 25.0
		y := math.Sin(float64(i)*0.7) * 40.0
		pts = append(pts, Point{
			X:         x,
			Y:         y,
			Pressure:  0.5,
			Timestamp: float64(i * 16),
		})
	}

	outline, bounds := BuildStrokeOutline(pts, 4.0)

	if len(outline) <= len(pts)*2 {
		t.Fatalf("expected smooth outline with > %d vertices, got %d", len(pts)*2, len(outline))
	}
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("expected valid positive bounds, got %+v", bounds)
	}
	for _, p := range pts {
		if !bounds.Contains(Vec2{X: p.X, Y: p.Y}, 0) {
			t.Fatalf("expected bounds %+v to cover curve point %+v", bounds, p)
		}
	}
}
