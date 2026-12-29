package layout

import (
	"image"
	"math"
)

// EaseInOut applies a smooth cubic hermite curve on [0, 1].
func EaseInOut(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t * t * (3 - 2*t)
}

func lerpU8(a, b uint8, t float64) uint8 {
	v := float64(a) + (float64(b)-float64(a))*t
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// CrossFade blends two same-sized RGBA images linearly at t in [0, 1].
func CrossFade(a, b *image.RGBA, t float64) *image.RGBA {
	if t <= 0 {
		cp := image.NewRGBA(a.Bounds())
		copy(cp.Pix, a.Pix)
		return cp
	}
	if t >= 1 {
		cp := image.NewRGBA(b.Bounds())
		copy(cp.Pix, b.Pix)
		return cp
	}
	out := image.NewRGBA(a.Bounds())
	n := len(out.Pix)
	if len(b.Pix) < n {
		n = len(b.Pix)
	}
	for i := 0; i+3 < n; i += 4 {
		out.Pix[i] = lerpU8(a.Pix[i], b.Pix[i], t)
		out.Pix[i+1] = lerpU8(a.Pix[i+1], b.Pix[i+1], t)
		out.Pix[i+2] = lerpU8(a.Pix[i+2], b.Pix[i+2], t)
		out.Pix[i+3] = lerpU8(a.Pix[i+3], b.Pix[i+3], t)
	}
	return out
}

// SlideLeft transitions from a to b by drifting a slightly left while gliding b in from the right.
// Returns a copy of b if bounds do not match.
func SlideLeft(a, b *image.RGBA, t float64) *image.RGBA {
	if t <= 0 && a.Bounds() == b.Bounds() {
		cp := image.NewRGBA(a.Bounds())
		copy(cp.Pix, a.Pix)
		return cp
	}
	if t >= 1 || a.Bounds() != b.Bounds() {
		cp := image.NewRGBA(b.Bounds())
		copy(cp.Pix, b.Pix)
		return cp
	}
	out := image.NewRGBA(b.Bounds())
	w, h := b.Bounds().Dx(), b.Bounds().Dy()
	shiftB := int(math.Round((1 - t) * float64(w)))
	shiftA := -int(math.Round(t * float64(w) * 0.35))
	mix := 0.3 + 0.7*t
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dstOff := y*out.Stride + x*4
			if x >= shiftB {
				bx := x - shiftB
				bOff := y*b.Stride + bx*4
				ax := x - shiftA
				if ax >= 0 && ax < w {
					aOff := y*a.Stride + ax*4
					out.Pix[dstOff] = lerpU8(a.Pix[aOff], b.Pix[bOff], mix)
					out.Pix[dstOff+1] = lerpU8(a.Pix[aOff+1], b.Pix[bOff+1], mix)
					out.Pix[dstOff+2] = lerpU8(a.Pix[aOff+2], b.Pix[bOff+2], mix)
					out.Pix[dstOff+3] = 255
				} else {
					copy(out.Pix[dstOff:dstOff+4], b.Pix[bOff:bOff+4])
				}
			} else {
				ax := x - shiftA
				if ax < 0 {
					ax = 0
				}
				if ax >= w {
					ax = w - 1
				}
				aOff := y*a.Stride + ax*4
				copy(out.Pix[dstOff:dstOff+4], a.Pix[aOff:aOff+4])
			}
		}
	}
	return out
}

// OverlayEdgeAlert renders an edge_alert node onto a rotated physical panel image
// after any scene transition so alert borders never ghost or break hardware blink fast-paths.
func OverlayEdgeAlert(dst *image.RGBA, data map[string]any, dataKey string, thickness int) {
	if dataKey == "" {
		dataKey = "Alert"
	}
	al, ok := extractAlert(dataKey, data)
	if !ok || al.Mode == "" || al.Mode == "none" {
		return
	}
	col, err := ParseColor(al.Color)
	if err != nil {
		return
	}
	thick := al.Thickness
	if thick <= 0 {
		thick = thickness
	}
	if thick <= 0 {
		thick = 2
	}
	alpha := 1.0
	now := nowMillis(data)
	switch al.Mode {
	case "blink":
		period := al.PeriodMs
		if period <= 0 {
			period = 600
		}
		if (now % int64(period)) >= int64(period)/2 {
			return
		}
	case "breathe":
		period := al.PeriodMs
		if period <= 0 {
			period = 3000
		}
		phase := float64(now%int64(period)) / float64(period)
		alpha = 0.25 + 0.75*(0.5-0.5*math.Cos(phase*2*math.Pi))
	case "solid":
	default:
		return
	}
	col.A = uint8(math.Round(float64(col.A) * alpha))
	b := dst.Bounds()
	for i := 0; i < thick; i++ {
		if b.Min.Y+i >= b.Max.Y-i || b.Min.X+i >= b.Max.X-i {
			break
		}
		strokeRect(dst, image.Rect(b.Min.X+i, b.Min.Y+i, b.Max.X-i, b.Max.Y-i), col)
	}
}
