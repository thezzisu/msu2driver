package layout

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"
)

func encodeFrameChunks(t *testing.T, im image.Image) (ihdr []byte, idats [][]byte) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	off := 8
	for off+12 <= len(raw) {
		ln := int(binary.BigEndian.Uint32(raw[off : off+4]))
		typ := string(raw[off+4 : off+8])
		payload := raw[off+8 : off+8+ln]
		off += 12 + ln
		if typ == "IHDR" {
			ihdr = append([]byte(nil), payload...)
		} else if typ == "IDAT" {
			idats = append(idats, append([]byte(nil), payload...))
		}
	}
	return ihdr, idats
}

func makeTestAPNG(t *testing.T) []byte {
	t.Helper()
	f0 := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	f0.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 128}) // semi-transparent red!
	f1 := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	f1.SetNRGBA(1, 0, color.NRGBA{0, 0, 255, 255}) // opaque blue!

	ihdr, idat0 := encodeFrameChunks(t, f0)
	_, idat1 := encodeFrameChunks(t, f1)

	var buf bytes.Buffer
	buf.Write(pngSig)
	writePNGChunk(&buf, "IHDR", ihdr)
	var actl [8]byte
	binary.BigEndian.PutUint32(actl[0:4], 2) // 2 frames
	binary.BigEndian.PutUint32(actl[4:8], 0) // loop forever
	writePNGChunk(&buf, "acTL", actl[:])

	seq := uint32(0)
	writeFcTL := func(dispose, blend byte, num, den uint16) {
		var p [26]byte
		binary.BigEndian.PutUint32(p[0:4], seq)
		seq++
		binary.BigEndian.PutUint32(p[4:8], 4)
		binary.BigEndian.PutUint32(p[8:12], 4)
		binary.BigEndian.PutUint16(p[20:22], num)
		binary.BigEndian.PutUint16(p[22:24], den)
		p[24] = dispose
		p[25] = blend
		writePNGChunk(&buf, "fcTL", p[:])
	}
	writeFcTL(1, 0, 4, 100) // 40ms, dispose background, blend source
	for _, d := range idat0 {
		writePNGChunk(&buf, "IDAT", d)
	}
	writeFcTL(1, 0, 8, 100) // 80ms
	for _, d := range idat1 {
		var fd bytes.Buffer
		var sb [4]byte
		binary.BigEndian.PutUint32(sb[:], seq)
		seq++
		fd.Write(sb[:])
		fd.Write(d)
		writePNGChunk(&buf, "fdAT", fd.Bytes())
	}
	writePNGChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func TestDecodeAPNGAlphaAndTiming(t *testing.T) {
	data := makeTestAPNG(t)
	if !isAPNG(data) {
		t.Fatal("expected isAPNG to detect acTL")
	}
	cm, err := decodeAPNG(data)
	if err != nil {
		t.Fatalf("decodeAPNG failed: %v", err)
	}
	if len(cm.frames) != 2 {
		t.Fatalf("expected 2 frames, got %d", len(cm.frames))
	}
	if cm.delays[0] != 40*time.Millisecond || cm.delays[1] != 80*time.Millisecond {
		t.Fatalf("unexpected delays: %v", cm.delays)
	}
	// Verify semi-transparent pixel preserved (alpha ~128).
	_, _, _, a0 := cm.frames[0].At(0, 0).RGBA()
	if a0>>8 < 120 || a0>>8 > 136 {
		t.Fatalf("expected ~128 alpha on frame 0, got %d", a0>>8)
	}
	// Verify dispose cleared (0,0) before frame 1.
	_, _, _, a1 := cm.frames[1].At(0, 0).RGBA()
	if a1 != 0 {
		t.Fatalf("expected frame 1 (0,0) cleared by dispose_op=1, got alpha=%d", a1)
	}
	r, _, b, ab := cm.frames[1].At(1, 0).RGBA()
	if r != 0 || b>>8 != 255 || ab>>8 != 255 {
		t.Fatalf("expected opaque blue on frame 1 (1,0), got %d,%d,%d", r, b, ab)
	}
}
