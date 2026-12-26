package font

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"sync"

	"github.com/thezzisu/msu2driver"
)

// Glyph holds a single packed 1-bit bitmap glyph.
type Glyph struct {
	Advance int
	W       int
	H       int
	XOff    int
	YOff    int
	Bitmap  []byte
}

// BitmapFont holds an indexed M2BF pixel font.
type BitmapFont struct {
	Height int
	Ascent int
	Glyphs map[rune]Glyph
}

var (
	defaultOnce sync.Once
	defaultFont *BitmapFont
	defaultErr  error
)

// Default returns the embedded 10px pan-CJK bitmap font.
func Default() (*BitmapFont, error) {
	defaultOnce.Do(func() {
		defaultFont, defaultErr = LoadM2BFGzip(msu2driver.EmbeddedFont)
	})
	return defaultFont, defaultErr
}

// LoadM2BFGzip parses a gzip-compressed M2BF bitmap font payload.
func LoadM2BFGzip(gzData []byte) (*BitmapFont, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("decompress font: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read font: %w", err)
	}
	return LoadM2BF(raw)
}

// LoadM2BF parses a raw M2BF binary glyph table.
func LoadM2BF(data []byte) (*BitmapFont, error) {
	if len(data) < 11 {
		return nil, fmt.Errorf("m2bf too short: %d", len(data))
	}
	if string(data[:4]) != "M2BF" {
		return nil, fmt.Errorf("invalid m2bf magic: %q", data[:4])
	}
	if data[4] != 1 {
		return nil, fmt.Errorf("unsupported m2bf version: %d", data[4])
	}
	f := &BitmapFont{
		Height: int(data[5]),
		Ascent: int(int8(data[6])),
	}
	count := int(binary.LittleEndian.Uint32(data[7:11]))
	f.Glyphs = make(map[rune]Glyph, count)
	off := 11
	for i := 0; i < count; i++ {
		if off+7 > len(data) {
			return nil, fmt.Errorf("truncated glyph header at %d", i)
		}
		cp := rune(binary.LittleEndian.Uint16(data[off : off+2]))
		adv := int(data[off+2])
		w := int(data[off+3])
		h := int(data[off+4])
		xoff := int(int8(data[off+5]))
		yoff := int(int8(data[off+6]))
		off += 7
		rowBytes := (w + 7) / 8
		bmLen := h * rowBytes
		if off+bmLen > len(data) {
			return nil, fmt.Errorf("truncated glyph bitmap for U+%04X", cp)
		}
		bm := make([]byte, bmLen)
		copy(bm, data[off:off+bmLen])
		off += bmLen
		f.Glyphs[cp] = Glyph{
			Advance: adv,
			W:       w,
			H:       h,
			XOff:    xoff,
			YOff:    yoff,
			Bitmap:  bm,
		}
	}
	return f, nil
}

func (f *BitmapFont) glyphOrFallback(r rune) (Glyph, bool) {
	if g, ok := f.Glyphs[r]; ok {
		return g, true
	}
	if g, ok := f.Glyphs['?']; ok {
		return g, true
	}
	return Glyph{Advance: 5}, false
}

// Measure returns the pixel width of s at integer scale.
func (f *BitmapFont) Measure(s string, scale int) int {
	if scale < 1 {
		scale = 1
	}
	w := 0
	for _, r := range s {
		g, _ := f.glyphOrFallback(r)
		w += g.Advance * scale
	}
	return w
}

// LineHeight returns the pixel height of a single line at integer scale.
func (f *BitmapFont) LineHeight(scale int) int {
	if scale < 1 {
		scale = 1
	}
	return f.Height * scale
}

// DrawString renders s onto dst with top-left origin (x, y) and returns the x advance.
func (f *BitmapFont) DrawString(dst *image.RGBA, x, y int, s string, col color.Color, scale int) int {
	if scale < 1 {
		scale = 1
	}
	bounds := dst.Bounds()
	cx := x
	for _, r := range s {
		g, ok := f.glyphOrFallback(r)
		if ok && g.W > 0 && g.H > 0 {
			rowBytes := (g.W + 7) / 8
			baseY := y + (f.Ascent-g.YOff-g.H)*scale
			baseX := cx + g.XOff*scale
			for row := 0; row < g.H; row++ {
				for colIdx := 0; colIdx < g.W; colIdx++ {
					b := g.Bitmap[row*rowBytes+colIdx/8]
					if (b & (1 << uint(7-(colIdx%8)))) == 0 {
						continue
					}
					for sy := 0; sy < scale; sy++ {
						py := baseY + row*scale + sy
						if py < bounds.Min.Y || py >= bounds.Max.Y {
							continue
						}
						for sx := 0; sx < scale; sx++ {
							px := baseX + colIdx*scale + sx
							if px < bounds.Min.X || px >= bounds.Max.X {
								continue
							}
							dst.Set(px, py, col)
						}
					}
				}
			}
		}
		cx += g.Advance * scale
	}
	return cx - x
}
