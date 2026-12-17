package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// RenderAppIconPNG generates a crisp rounded-square gradient badge icon with a bold "W" glyph.
func RenderAppIconPNG(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fSize := float64(size)
	radius := fSize * 0.24
	margin := fSize * 0.04

	// Rounded rectangle background with indigo-to-cyan gradient.
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx := float64(x) + 0.5
			fy := float64(y) + 0.5
			d := roundedRectSDF(fx, fy, margin, margin, fSize-margin, fSize-margin, radius)
			if d > 1.0 {
				continue
			}
			alpha := clamp01(0.5 - d)
			t := clamp01((fx*0.65 + fy*0.85) / (fSize * 1.4))
			r := lerp(37, 14, t)   // #2563eb -> #0ea5e9
			g := lerp(99, 165, t)
			b := lerp(235, 233, t)
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r),
				G: uint8(g),
				B: uint8(b),
				A: uint8(alpha * 255),
			})
		}
	}

	// Draw a clean white geometric "W" (4 connected thick segments).
	pts := [][2]float64{
		{0.22 * fSize, 0.28 * fSize},
		{0.35 * fSize, 0.73 * fSize},
		{0.50 * fSize, 0.41 * fSize},
		{0.65 * fSize, 0.73 * fSize},
		{0.78 * fSize, 0.28 * fSize},
	}
	stroke := fSize * 0.068
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx := float64(x) + 0.5
			fy := float64(y) + 0.5
			minD := 1e9
			for i := 0; i < len(pts)-1; i++ {
				d := segmentDist(fx, fy, pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1])
				if d < minD {
					minD = d
				}
			}
			cov := clamp01(stroke - minD + 0.6)
			if cov <= 0 {
				continue
			}
			bg := img.NRGBAAt(x, y)
			img.SetNRGBA(x, y, blendOver(bg, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(cov * 255)}))
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func roundedRectSDF(x, y, x0, y0, x1, y1, r float64) float64 {
	cx := (x0 + x1) * 0.5
	cy := (y0 + y1) * 0.5
	hw := (x1-x0)*0.5 - r
	hh := (y1-y0)*0.5 - r
	dx := math.Abs(x-cx) - hw
	dy := math.Abs(y-cy) - hh
	outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	inside := math.Min(math.Max(dx, dy), 0)
	return outside + inside - r
}

func segmentDist(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	wx, wy := px-ax, py-ay
	l2 := vx*vx + vy*vy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := clamp01((wx*vx + wy*vy) / l2)
	projX := ax + t*vx
	projY := ay + t*vy
	return math.Hypot(px-projX, py-projY)
}

func blendOver(dst, src color.NRGBA) color.NRGBA {
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return color.NRGBA{}
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1-sa)) / outA
	return color.NRGBA{
		R: uint8(clamp255(r)),
		G: uint8(clamp255(g)),
		B: uint8(clamp255(b)),
		A: uint8(clamp255(outA * 255)),
	}
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}
