package font

import (
	"image"
	"image/color"
	"testing"
)

func TestDefaultFontLoadsAndDraws(t *testing.T) {
	f, err := Default()
	if err != nil {
		t.Fatalf("Default() error: %v", err)
	}
	if len(f.Glyphs) < 20000 {
		t.Fatalf("unexpected glyph count: %d", len(f.Glyphs))
	}
	for _, r := range []rune("A0中文字体日本語アロナプラナ●▲✓✗⚠⚡°℃") {
		if _, ok := f.Glyphs[r]; !ok {
			t.Fatalf("missing glyph %q (U+%04X)", r, r)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, 160, 80))
	adv := f.DrawString(dst, 2, 2, "CPU 42% 日本語 ✓", color.RGBA{255, 255, 255, 255}, 1)
	if adv <= 0 {
		t.Fatalf("expected positive advance, got %d", adv)
	}
}
