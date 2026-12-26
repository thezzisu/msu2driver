package layout

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
	"time"
)

var pngSig = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type pngChunk struct {
	typ  string
	data []byte
}

type apngFrame struct {
	w, h      int
	xOff      int
	yOff      int
	delay     time.Duration
	disposeOp byte // 0=NONE, 1=BACKGROUND, 2=PREVIOUS
	blendOp   byte // 0=SOURCE, 1=OVER
	data      [][]byte
}

// isAPNG reports whether data starts with a PNG signature and contains an acTL chunk.
func isAPNG(data []byte) bool {
	if len(data) < 8 || !bytes.Equal(data[:8], pngSig) {
		return false
	}
	off := 8
	for off+12 <= len(data) {
		ln := int(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		if off+12+ln > len(data) {
			return false
		}
		if typ == "acTL" {
			return true
		}
		if typ == "IDAT" || typ == "IEND" {
			return false
		}
		off += 12 + ln
	}
	return false
}

// decodeAPNG decodes an animated PNG into pre-composited RGBA frames with full 8-bit alpha.
func decodeAPNG(data []byte) (*cachedMedia, error) {
	if len(data) < 8 || !bytes.Equal(data[:8], pngSig) {
		return nil, fmt.Errorf("invalid PNG signature")
	}
	var ihdr []byte
	var shared []pngChunk
	var frames []apngFrame
	var cur *apngFrame
	seenIDAT := false

	off := 8
	for off+12 <= len(data) {
		ln := int(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		if ln < 0 || off+12+ln > len(data) {
			return nil, fmt.Errorf("truncated PNG chunk %q", typ)
		}
		payload := data[off+8 : off+8+ln]
		off += 12 + ln

		switch typ {
		case "IHDR":
			ihdr = append([]byte(nil), payload...)
		case "acTL":
			// Animation control header; frame count derived from fcTL chunks.
		case "fcTL":
			if len(payload) < 26 {
				return nil, fmt.Errorf("short fcTL chunk")
			}
			delayNum := binary.BigEndian.Uint16(payload[20:22])
			delayDen := binary.BigEndian.Uint16(payload[22:24])
			if delayDen == 0 {
				delayDen = 100
			}
			delay := time.Duration(float64(delayNum) / float64(delayDen) * float64(time.Second))
			if delay <= 0 {
				delay = 40 * time.Millisecond
			}
			f := apngFrame{
				w:         int(binary.BigEndian.Uint32(payload[4:8])),
				h:         int(binary.BigEndian.Uint32(payload[8:12])),
				xOff:      int(binary.BigEndian.Uint32(payload[12:16])),
				yOff:      int(binary.BigEndian.Uint32(payload[16:20])),
				delay:     delay,
				disposeOp: payload[24],
				blendOp:   payload[25],
			}
			frames = append(frames, f)
			cur = &frames[len(frames)-1]
		case "IDAT":
			seenIDAT = true
			if cur != nil && len(frames) == 1 {
				cur.data = append(cur.data, payload)
			}
		case "fdAT":
			if len(payload) < 4 {
				return nil, fmt.Errorf("short fdAT chunk")
			}
			if cur != nil {
				cur.data = append(cur.data, payload[4:])
			}
		case "PLTE", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP":
			if !seenIDAT {
				shared = append(shared, pngChunk{typ: typ, data: payload})
			}
		case "IEND":
			off = len(data)
		}
	}

	if len(ihdr) < 13 {
		return nil, fmt.Errorf("missing IHDR chunk")
	}
	canvasW := int(binary.BigEndian.Uint32(ihdr[0:4]))
	canvasH := int(binary.BigEndian.Uint32(ihdr[4:8]))
	if canvasW <= 0 || canvasH <= 0 {
		return nil, fmt.Errorf("invalid APNG canvas size %dx%d", canvasW, canvasH)
	}
	if len(frames) == 0 {
		im, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return &cachedMedia{frames: []image.Image{im}}, nil
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	out := &cachedMedia{
		frames: make([]image.Image, 0, len(frames)),
		delays: make([]time.Duration, 0, len(frames)),
	}

	for idx, f := range frames {
		if len(f.data) == 0 {
			continue
		}
		subPNG := buildSinglePNG(ihdr, shared, f)
		im, err := png.Decode(bytes.NewReader(subPNG))
		if err != nil {
			return nil, fmt.Errorf("decode APNG frame %d: %w", idx, err)
		}
		dstRect := image.Rect(f.xOff, f.yOff, f.xOff+f.w, f.yOff+f.h)
		var prev *image.RGBA
		if f.disposeOp == 2 {
			prev = image.NewRGBA(canvas.Bounds())
			copy(prev.Pix, canvas.Pix)
		}
		op := draw.Over
		if f.blendOp == 0 {
			op = draw.Src
		}
		draw.Draw(canvas, dstRect, im, im.Bounds().Min, op)

		snap := image.NewRGBA(canvas.Bounds())
		copy(snap.Pix, canvas.Pix)
		out.frames = append(out.frames, snap)
		out.delays = append(out.delays, f.delay)
		out.total += f.delay

		switch f.disposeOp {
		case 1:
			draw.Draw(canvas, dstRect, image.Transparent, image.Point{}, draw.Src)
		case 2:
			if prev != nil {
				copy(canvas.Pix, prev.Pix)
			}
		}
	}
	if len(out.frames) == 0 {
		return nil, fmt.Errorf("APNG contained no decodable frames")
	}
	if out.total <= 0 {
		out.total = time.Duration(len(out.frames)) * 40 * time.Millisecond
	}
	return out, nil
}

func buildSinglePNG(ihdr []byte, shared []pngChunk, f apngFrame) []byte {
	var buf bytes.Buffer
	buf.Write(pngSig)
	hdr := append([]byte(nil), ihdr...)
	binary.BigEndian.PutUint32(hdr[0:4], uint32(f.w))
	binary.BigEndian.PutUint32(hdr[4:8], uint32(f.h))
	writePNGChunk(&buf, "IHDR", hdr)
	for _, c := range shared {
		writePNGChunk(&buf, c.typ, c.data)
	}
	for _, idat := range f.data {
		writePNGChunk(&buf, "IDAT", idat)
	}
	writePNGChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func writePNGChunk(buf *bytes.Buffer, typ string, data []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	buf.Write(lenBuf[:])
	buf.WriteString(typ)
	if len(data) > 0 {
		buf.Write(data)
	}
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte(typ))
	if len(data) > 0 {
		_, _ = crc.Write(data)
	}
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	buf.Write(crcBuf[:])
}
