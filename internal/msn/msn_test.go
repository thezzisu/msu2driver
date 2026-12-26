package msn

import (
	"image"
	"image/color"
	"testing"
)

func TestRGBTo565(t *testing.T) {
	cases := []struct {
		r, g, b uint8
		want    uint16
	}{
		{255, 0, 0, 0xF800},
		{0, 255, 0, 0x07E0},
		{0, 0, 255, 0x001F},
		{255, 255, 255, 0xFFFF},
		{0, 0, 0, 0x0000},
	}
	for _, tc := range cases {
		if got := RGBTo565(tc.r, tc.g, tc.b); got != tc.want {
			t.Fatalf("RGBTo565(%d,%d,%d)=0x%04x want 0x%04x", tc.r, tc.g, tc.b, got, tc.want)
		}
	}
}

func TestEncodeFrameCompression(t *testing.T) {
	solid := make([]byte, PanelWidth*PanelHeight*2)
	enc := EncodeFrame(solid, true, false)
	// 100 pages * (fill 6B + commit 6B) = 1200B
	if len(enc) != 1200 {
		t.Fatalf("solid encoded len=%d want 1200", len(enc))
	}
	raw := EncodeFrame(solid, false, false)
	if len(raw) != 100*(64*6+6) {
		t.Fatalf("raw encoded len=%d want %d", len(raw), 100*(64*6+6))
	}
}

func TestRotateImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	r90 := RotateImage(src, 90)
	if r90.Bounds().Dx() != 2 || r90.Bounds().Dy() != 4 {
		t.Fatalf("unexpected 90 bounds: %v", r90.Bounds())
	}
	if r90.At(1, 0) != (color.RGBA{255, 0, 0, 255}) {
		t.Fatalf("pixel did not rotate to (1,0): %v", r90.At(1, 0))
	}
	r270 := RotateImage(src, 270)
	if r270.At(0, 3) != (color.RGBA{255, 0, 0, 255}) {
		t.Fatalf("pixel did not rotate to (0,3): %v", r270.At(0, 3))
	}
}
