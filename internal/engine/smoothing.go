package engine

import "math"

// BuildStrokeOutline generates a smooth variable-width ribbon polygon from raw input points.
// It uses Catmull-Rom spline interpolation, velocity-sensitive width, and rounded end caps.
func BuildStrokeOutline(raw []Point, baseSize float64) ([]Vec2, Rect) {
	if len(raw) == 0 {
		return nil, Rect{}
	}
	if baseSize <= 0 {
		baseSize = 3.5
	}

	// Single dot: return a smooth circle
	if len(raw) == 1 {
		r := baseSize * 0.65
		outline := makeCircle(Vec2{X: raw[0].X, Y: raw[0].Y}, r, 12)
		return outline, computeBounds(outline)
	}

	// 1. Filter redundant points to eliminate micro-jitter
	filtered := make([]Point, 0, len(raw))
	filtered = append(filtered, raw[0])
	for i := 1; i < len(raw)-1; i++ {
		last := filtered[len(filtered)-1]
		if math.Hypot(raw[i].X-last.X, raw[i].Y-last.Y) >= 1.5 {
			filtered = append(filtered, raw[i])
		}
	}
	filtered = append(filtered, raw[len(raw)-1])

	if len(filtered) == 1 {
		r := baseSize * 0.65
		outline := makeCircle(Vec2{X: filtered[0].X, Y: filtered[0].Y}, r, 12)
		return outline, computeBounds(outline)
	}

	// 1b. Zero-phase symmetric smoothing pass to remove mouse jitter without directional lag
	if len(filtered) > 2 {
		smoothed := make([]Point, len(filtered))
		smoothed[0] = filtered[0]
		for i := 1; i < len(filtered)-1; i++ {
			prev := filtered[i-1]
			cur := filtered[i]
			next := filtered[i+1]
			smoothed[i] = Point{
				X:         prev.X*0.08 + cur.X*0.84 + next.X*0.08,
				Y:         prev.Y*0.08 + cur.Y*0.84 + next.Y*0.08,
				Pressure:  cur.Pressure,
				Timestamp: cur.Timestamp,
			}
		}
		smoothed[len(filtered)-1] = filtered[len(filtered)-1]
		filtered = smoothed
	}

	// 2. Compute smoothed radii at each filtered point
	radii := make([]float64, len(filtered))
	prevR := baseSize * 0.55
	for i := range filtered {
		r := baseSize * 0.55
		if i > 0 {
			dx := filtered[i].X - filtered[i-1].X
			dy := filtered[i].Y - filtered[i-1].Y
			dist := math.Hypot(dx, dy)
			dt := filtered[i].Timestamp - filtered[i-1].Timestamp
			if dt <= 0 {
				dt = 16
			}
			vel := dist / dt // world px per ms
			// Faster movement -> slightly thinner, slower -> slightly fuller
			target := baseSize * (0.68 - math.Min(vel*0.14, 0.30))
			if filtered[i].Pressure > 0 && filtered[i].Pressure != 0.5 {
				target = baseSize * (0.35 + filtered[i].Pressure*0.65)
			}
			r = prevR*0.65 + target*0.35
		}
		prevR = r
		radii[i] = r
	}

	// 3. Subdivide with Catmull-Rom spline for silky curves
	type sample struct {
		pos Vec2
		r   float64
	}
	samples := make([]sample, 0, len(filtered)*4)
	n := len(filtered)
	for i := 0; i < n-1; i++ {
		p0 := filtered[maxInt(0, i-1)]
		p1 := filtered[i]
		p2 := filtered[i+1]
		p3 := filtered[minInt(n-1, i+2)]

		r0 := radii[maxInt(0, i-1)]
		r1 := radii[i]
		r2 := radii[i+1]
		r3 := radii[minInt(n-1, i+2)]

		segLen := math.Hypot(p2.X-p1.X, p2.Y-p1.Y)
		steps := int(math.Ceil(segLen / 3.0))
		if steps < 2 {
			steps = 2
		}
		if steps > 12 {
			steps = 12
		}

		for s := 0; s < steps; s++ {
			t := float64(s) / float64(steps)
			pos := catmullRom(
				Vec2{X: p0.X, Y: p0.Y},
				Vec2{X: p1.X, Y: p1.Y},
				Vec2{X: p2.X, Y: p2.Y},
				Vec2{X: p3.X, Y: p3.Y},
				t,
			)
			rad := catmullRomScalar(r0, r1, r2, r3, t)
			if rad < 0.6 {
				rad = 0.6
			}
			samples = append(samples, sample{pos: pos, r: rad})
		}
	}
	samples = append(samples, sample{
		pos: Vec2{X: filtered[n-1].X, Y: filtered[n-1].Y},
		r:   math.Max(0.6, radii[n-1]),
	})

	// Gentle taper at the very start and end
	taperCount := minInt(6, len(samples)/3)
	for i := 0; i < taperCount; i++ {
		factor := 0.45 + 0.55*float64(i+1)/float64(taperCount+1)
		samples[i].r *= factor
		samples[len(samples)-1-i].r *= factor
	}

	// 4. Build left & right offset rails
	left := make([]Vec2, len(samples))
	right := make([]Vec2, len(samples))

	for i := range samples {
		var tx, ty float64
		if i == 0 {
			tx = samples[1].pos.X - samples[0].pos.X
			ty = samples[1].pos.Y - samples[0].pos.Y
		} else if i == len(samples)-1 {
			tx = samples[i].pos.X - samples[i-1].pos.X
			ty = samples[i].pos.Y - samples[i-1].pos.Y
		} else {
			tx = samples[i+1].pos.X - samples[i-1].pos.X
			ty = samples[i+1].pos.Y - samples[i-1].pos.Y
		}
		length := math.Hypot(tx, ty)
		if length < 1e-6 {
			tx, ty = 1, 0
		} else {
			tx /= length
			ty /= length
		}
		nx, ny := -ty, tx
		r := samples[i].r
		left[i] = Vec2{X: samples[i].pos.X + nx*r, Y: samples[i].pos.Y + ny*r}
		right[i] = Vec2{X: samples[i].pos.X - nx*r, Y: samples[i].pos.Y - ny*r}
	}

	// 5. Stitch left rail + end cap + reversed right rail + start cap
	outline := make([]Vec2, 0, len(left)+len(right)+12)
	outline = append(outline, left...)

	// End cap
	endCenter := samples[len(samples)-1].pos
	endR := samples[len(samples)-1].r
	endAngle := math.Atan2(left[len(left)-1].Y-endCenter.Y, left[len(left)-1].X-endCenter.X)
	for s := 1; s < 6; s++ {
		a := endAngle - math.Pi*float64(s)/6.0
		outline = append(outline, Vec2{
			X: endCenter.X + math.Cos(a)*endR,
			Y: endCenter.Y + math.Sin(a)*endR,
		})
	}

	for i := len(right) - 1; i >= 0; i-- {
		outline = append(outline, right[i])
	}

	// Start cap
	startCenter := samples[0].pos
	startR := samples[0].r
	startAngle := math.Atan2(right[0].Y-startCenter.Y, right[0].X-startCenter.X)
	for s := 1; s < 6; s++ {
		a := startAngle - math.Pi*float64(s)/6.0
		outline = append(outline, Vec2{
			X: startCenter.X + math.Cos(a)*startR,
			Y: startCenter.Y + math.Sin(a)*startR,
		})
	}

	return outline, computeBounds(outline)
}

func catmullRom(p0, p1, p2, p3 Vec2, t float64) Vec2 {
	t2 := t * t
	t3 := t2 * t
	return Vec2{
		X: 0.5 * ((2 * p1.X) + (-p0.X+p2.X)*t + (2*p0.X-5*p1.X+4*p2.X-p3.X)*t2 + (-p0.X+3*p1.X-3*p2.X+p3.X)*t3),
		Y: 0.5 * ((2 * p1.Y) + (-p0.Y+p2.Y)*t + (2*p0.Y-5*p1.Y+4*p2.Y-p3.Y)*t2 + (-p0.Y+3*p1.Y-3*p2.Y+p3.Y)*t3),
	}
}

func catmullRomScalar(p0, p1, p2, p3, t float64) float64 {
	t2 := t * t
	t3 := t2 * t
	return 0.5 * ((2 * p1) + (-p0+p2)*t + (2*p0-5*p1+4*p2-p3)*t2 + (-p0+3*p1-3*p2+p3)*t3)
}

func makeCircle(center Vec2, r float64, segments int) []Vec2 {
	pts := make([]Vec2, segments)
	for i := 0; i < segments; i++ {
		a := 2 * math.Pi * float64(i) / float64(segments)
		pts[i] = Vec2{
			X: center.X + math.Cos(a)*r,
			Y: center.Y + math.Sin(a)*r,
		}
	}
	return pts
}

func computeBounds(pts []Vec2) Rect {
	if len(pts) == 0 {
		return Rect{}
	}
	minX, minY := pts[0].X, pts[0].Y
	maxX, maxY := pts[0].X, pts[0].Y
	for _, p := range pts[1:] {
		if p.X < minX {
			minX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	return Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
