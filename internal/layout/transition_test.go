package layout

import (
	"image"
	"image/color"
	"testing"
)

func solidImg(w, h int, c color.RGBA) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, c)
		}
	}
	return im
}

func TestCrossFadeAndSlideLeft(t *testing.T) {
	red := solidImg(10, 10, color.RGBA{255, 0, 0, 255})
	blue := solidImg(10, 10, color.RGBA{0, 0, 255, 255})

	mid := CrossFade(red, blue, 0.5)
	c := mid.RGBAAt(5, 5)
	if c.R < 120 || c.R > 135 || c.B < 120 || c.B > 135 {
		t.Fatalf("unexpected midpoint CrossFade color: %+v", c)
	}

	s0 := SlideLeft(red, blue, 0)
	if s0.RGBAAt(0, 0).R != 255 {
		t.Fatalf("expected red at t=0, got %+v", s0.RGBAAt(0, 0))
	}
	s1 := SlideLeft(red, blue, 1)
	if s1.RGBAAt(9, 9).B != 255 {
		t.Fatalf("expected blue at t=1, got %+v", s1.RGBAAt(9, 9))
	}
	sm := SlideLeft(red, blue, 0.5)
	if sm.RGBAAt(0, 0).R != 255 {
		t.Fatalf("expected left side still showing old image at t=0.5, got %+v", sm.RGBAAt(0, 0))
	}
	if sm.RGBAAt(9, 5).B == 0 {
		t.Fatalf("expected right side showing incoming blue at t=0.5, got %+v", sm.RGBAAt(9, 5))
	}
}
