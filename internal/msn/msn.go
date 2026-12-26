package msn

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"time"

	"go.bug.st/serial"
)

const (
	PanelWidth  = 160
	PanelHeight = 80
	PageSize    = 256
)

// SFREntry represents a descriptor parsed from the device's 0x0100 SFR table.
type SFREntry struct {
	Name   string `json:"name"`
	Unit   string `json:"unit,omitempty"`
	Family byte   `json:"family"`
	Kind   byte   `json:"kind"`
	Len    byte   `json:"len"`
	Data   []byte `json:"data"`
}

// Client speaks the factory MSN 6-byte command protocol over a serial port.
type Client struct {
	portName   string
	port       serial.Port
	Version    int
	Width      int
	Height     int
	hasBorder  bool
	lastBorder uint16
}

// Open connects to the specified serial port using the given baud rate.
func Open(portName string, baudRate int) (*Client, error) {
	if baudRate <= 0 {
		baudRate = 115200
	}
	mode := &serial.Mode{
		BaudRate: baudRate,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}
	p, err := serial.Open(portName, mode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", portName, err)
	}
	// Assert DTR/RTS to match pyserial / vendor MSU2_MINI demo behavior on Windows usbser.sys.
	_ = p.SetDTR(true)
	_ = p.SetRTS(true)
	_ = p.SetReadTimeout(150 * time.Millisecond)
	return &Client{
		portName: portName,
		port:     p,
		Width:    PanelWidth,
		Height:   PanelHeight,
	}, nil
}

// Close closes the underlying serial port.
func (c *Client) Close() error {
	if c == nil || c.port == nil {
		return nil
	}
	return c.port.Close()
}

// Port returns the opened port path.
func (c *Client) Port() string {
	return c.portName
}

func (c *Client) readMin(wait time.Duration, minBytes int) ([]byte, error) {
	deadline := time.Now().Add(wait)
	var out []byte
	tmp := make([]byte, 256)
	for time.Now().Before(deadline) {
		n, err := c.port.Read(tmp)
		if n > 0 {
			out = append(out, tmp[:n]...)
			if len(out) >= minBytes {
				return out, nil
			}
		}
		if err != nil {
			return out, err
		}
		if n == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return out, nil
}

func (c *Client) writeAll(p []byte) error {
	for len(p) > 0 {
		n, err := c.port.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 {
			return fmt.Errorf("short serial write: 0 bytes written (%d remaining)", len(p))
		}
		p = p[n:]
	}
	return nil
}

func (c *Client) cmdAck(pkt []byte, wait time.Duration, minBytes int) ([]byte, error) {
	_ = c.port.ResetInputBuffer()
	if err := c.writeAll(pkt); err != nil {
		return nil, err
	}
	return c.readMin(wait, minBytes)
}

// Handshake waits for an \x00MSNxx beacon, replies \x00MSNCN, and verifies the echo.
// If the device is already in connected state and no longer beaconing, falls back to direct \x00MSNCN.
func (c *Client) Handshake(timeout time.Duration) (int, error) {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	var buf []byte
	tmp := make([]byte, 128)
	for time.Now().Before(deadline) {
		n, _ := c.port.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for i := 0; i <= len(buf)-6; i++ {
				if bytes.Equal(buf[i:i+4], []byte{0, 'M', 'S', 'N'}) {
					d1, d2 := buf[i+4], buf[i+5]
					if d1 >= '0' && d1 <= '9' && d2 >= '0' && d2 <= '9' {
						ver := int(d1-'0')*10 + int(d2-'0')
						var lastErr error
						for attempt := 0; attempt < 5; attempt++ {
							if err := c.sendMSNCNAndWait(500*time.Millisecond, attempt == 0); err == nil {
								c.Version = ver
								_ = c.port.ResetInputBuffer()
								_ = c.port.ResetOutputBuffer()
								return ver, nil
							} else {
								lastErr = err
							}
							time.Sleep(100 * time.Millisecond)
						}
						return 0, lastErr
					}
				}
			}
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	// Fallback: already connected state.
	for attempt := 0; attempt < 3; attempt++ {
		if err := c.sendMSNCNAndWait(500*time.Millisecond, attempt == 0); err == nil {
			c.Version = -1
			_ = c.port.ResetInputBuffer()
			_ = c.port.ResetOutputBuffer()
			return -1, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0, fmt.Errorf("no MSN beacon or MSNCN ack on %s (saw %x)", c.portName, buf)
}

func (c *Client) sendMSNCNAndWait(timeout time.Duration, flushBefore bool) error {
	want := []byte{0, 'M', 'S', 'N', 'C', 'N'}
	if flushBefore {
		_ = c.port.ResetInputBuffer()
	}
	if err := c.writeAll(want); err != nil {
		return fmt.Errorf("send MSNCN: %w", err)
	}
	deadline := time.Now().Add(timeout)
	var acc []byte
	tmp := make([]byte, 128)
	for time.Now().Before(deadline) {
		n, err := c.port.Read(tmp)
		if n > 0 {
			acc = append(acc, tmp[:n]...)
			if bytes.Contains(acc, want) {
				return nil
			}
		}
		if err != nil {
			return fmt.Errorf("read MSNCN echo: %w", err)
		}
		if n == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	return fmt.Errorf("MSNCN echo mismatch: %x", acc)
}

// ReadMU8 reads an 8-bit SFR value from a 16-bit address.
func (c *Client) ReadMU8(addr uint16) (byte, error) {
	pkt := []byte{0, 48, 0, byte(addr >> 8), byte(addr), 0}
	resp, err := c.cmdAck(pkt, 500*time.Millisecond, 6)
	if err != nil {
		return 0, err
	}
	if len(resp) < 6 {
		return 0, fmt.Errorf("short ReadMU8(0x%04x) reply: %x", addr, resp)
	}
	return resp[5], nil
}

// ReadMU16 reads a 16-bit SFR value from an 8-bit address.
func (c *Client) ReadMU16(addr byte) (uint16, error) {
	pkt := []byte{0, 48, 32, addr, 0, 0}
	resp, err := c.cmdAck(pkt, 500*time.Millisecond, 6)
	if err != nil {
		return 0, err
	}
	if len(resp) < 6 {
		return 0, fmt.Errorf("short ReadMU16(0x%02x) reply: %x", addr, resp)
	}
	return binary.BigEndian.Uint16(resp[4:6]), nil
}

// ReadADC reads the raw ADC channel value (channel 9 is the touch button).
func (c *Client) ReadADC(ch byte) (uint16, error) {
	pkt := []byte{8, ch, 0, 0, 0, 0}
	resp, err := c.cmdAck(pkt, 120*time.Millisecond, 6)
	if err != nil {
		return 0, err
	}
	if len(resp) < 6 {
		return 0, fmt.Errorf("short ReadADC(%d) reply: %x", ch, resp)
	}
	if resp[0] != 8 || resp[1] != ch {
		return 0, fmt.Errorf("unexpected ReadADC(%d) header: %x", ch, resp)
	}
	return binary.BigEndian.Uint16(resp[4:6]), nil
}

// ReadSFRTable parses the descriptor table starting at base (default 0x0100).
func (c *Client) ReadSFRTable(base uint16, length int) ([]SFREntry, error) {
	raw := make([]byte, length)
	for i := 0; i < length; i++ {
		b, err := c.ReadMU8(base + uint16(i))
		if err != nil {
			return nil, err
		}
		raw[i] = b
	}
	var entries []SFREntry
	state := 0
	var cur, name, unit []byte
	var family byte
	dataLen := 0
	for _, b := range raw {
		if state < 3 {
			if b != 0 {
				cur = append(cur, b)
				continue
			}
			if len(cur) == 0 {
				break
			}
			switch state {
			case 0:
				name = append([]byte(nil), cur...)
				state = 1
			case 1:
				unit = append([]byte(nil), cur...)
				state = 2
			case 2:
				family = cur[0]
				kind := family / 32
				switch kind {
				case 0, 2:
					dataLen = 2
				case 1:
					dataLen = 1
				case 3, 4:
					dataLen = int(family % 32)
				default:
					dataLen = 0
				}
				state = 3
			}
			cur = nil
			continue
		}
		if state == 3 && dataLen > 0 {
			cur = append(cur, b)
			dataLen--
		}
		if state == 3 && dataLen == 0 {
			entries = append(entries, SFREntry{
				Name:   string(name),
				Unit:   string(unit),
				Family: family,
				Kind:   family / 32,
				Len:    family % 32,
				Data:   append([]byte(nil), cur...),
			})
			cur = nil
			state = 0
		}
	}
	return entries, nil
}

// ReadSFRValue resolves the current value of an SFREntry.
func (c *Client) ReadSFRValue(e SFREntry) (any, error) {
	switch e.Kind {
	case 0:
		if len(e.Data) != 2 {
			return e.Data, nil
		}
		addr := binary.BigEndian.Uint16(e.Data)
		out := make([]int, e.Len)
		for i := 0; i < int(e.Len); i++ {
			v, err := c.ReadMU8(addr + uint16(i))
			if err != nil {
				return nil, err
			}
			out[i] = int(v)
		}
		return out, nil
	case 1:
		if len(e.Data) != 1 {
			return e.Data, nil
		}
		return c.ReadMU16(e.Data[0])
	case 3:
		return string(e.Data), nil
	default:
		return e.Data, nil
	}
}

// SetDirection sets the hardware LCD orientation (0..7).
func (c *Client) SetDirection(dir byte) error {
	pkt := []byte{2, 3, 10, dir, 0, 0}
	resp, err := c.cmdAck(pkt, time.Second, 6)
	if err != nil {
		return err
	}
	if len(resp) < 2 || resp[0] != 2 || resp[1] != 3 {
		return fmt.Errorf("SetDirection(%d) failed: %x", dir, resp)
	}
	return nil
}

// FillColor fills a rectangle with a solid RGB565 color.
func (c *Client) FillColor(x, y, w, h uint16, rgb565 uint16) error {
	pkt := make([]byte, 0, 18)
	pkt = appendSetWindowCmds(pkt, x, y, w, h)
	pkt = append(pkt, 2, 3, 11, byte(rgb565>>8), byte(rgb565), 0)
	_ = c.port.ResetInputBuffer()
	if err := c.writeAll(pkt); err != nil {
		return err
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	var acc []byte
	tmp := make([]byte, 64)
	for time.Now().Before(deadline) {
		n, err := c.port.Read(tmp)
		if n > 0 {
			acc = append(acc, tmp[:n]...)
			if bytes.Contains(acc, []byte{2, 3}) {
				return nil
			}
		}
		if err != nil {
			return err
		}
		if n == 0 {
			time.Sleep(500 * time.Microsecond)
		}
	}
	return fmt.Errorf("FillColor failed: %x", acc)
}

// SetWindow selects the active drawing rectangle (LCD_ADD).
func (c *Client) SetWindow(x, y, w, h uint16) error {
	pkt := make([]byte, 0, 18)
	pkt = appendSetWindowCmds(pkt, x, y, w, h)
	pkt = append(pkt, 2, 3, 7, 0, 0, 0)
	_ = c.port.ResetInputBuffer()
	if err := c.writeAll(pkt); err != nil {
		return err
	}
	deadline := time.Now().Add(time.Second)
	var acc []byte
	tmp := make([]byte, 64)
	for time.Now().Before(deadline) {
		n, err := c.port.Read(tmp)
		if n > 0 {
			acc = append(acc, tmp[:n]...)
			if bytes.Contains(acc, []byte{2, 3}) {
				return nil
			}
		}
		if err != nil {
			return err
		}
		if n == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return fmt.Errorf("SetWindow(%d,%d,%d,%d) failed: %x", x, y, w, h, acc)
}

func appendSetWindowCmds(dst []byte, x, y, w, h uint16) []byte {
	return append(dst,
		2, 0, byte(x>>8), byte(x), byte(y>>8), byte(y),
		2, 1, byte(w>>8), byte(w), byte(h>>8), byte(h),
	)
}

// WriteImage converts img (expected 160x80 after any software rotation) and streams it to the panel.
// If the frame carries a uniform solid 2px border that differs from the previous frame, all four
// edges are fast-filled first (~3.5ms total via FillColor) so the border flips simultaneously
// instead of tearing across the 32ms rolling scan.
func (c *Client) WriteImage(img image.Image, compress bool) (int, time.Duration, error) {
	t0 := time.Now()
	rgb565 := ImageToRGB565(img, PanelWidth, PanelHeight)
	if col, ok := uniformBorder565(rgb565, PanelWidth, PanelHeight, 2); ok {
		if !c.hasBorder || col != c.lastBorder {
			if err := c.fillBorder(2, col); err == nil {
				c.hasBorder = true
				c.lastBorder = col
			}
		}
	} else if c.hasBorder {
		// Transitioning off a uniform border: snap all 4 edges back to the frame's
		// corner color first (~3.5ms) so OFF feels simultaneous too, then full frame
		// restores any edge artwork/bars cleanly.
		bg := uint16(rgb565[0])<<8 | uint16(rgb565[1])
		_ = c.fillBorder(2, bg)
		c.hasBorder = false
	}
	payload := EncodeFrame(rgb565, compress, false)
	if err := c.SetWindow(0, 0, PanelWidth, PanelHeight); err != nil {
		return 0, 0, err
	}
	if err := c.writeAll(payload); err != nil {
		return 0, 0, err
	}
	_ = c.port.Drain()
	return len(payload), time.Since(t0), nil
}

func (c *Client) fillBorder(th uint16, rgb565 uint16) error {
	if err := c.FillColor(0, 0, PanelWidth, th, rgb565); err != nil {
		return err
	}
	if err := c.FillColor(0, PanelHeight-th, PanelWidth, th, rgb565); err != nil {
		return err
	}
	if err := c.FillColor(0, th, th, PanelHeight-2*th, rgb565); err != nil {
		return err
	}
	return c.FillColor(PanelWidth-th, th, th, PanelHeight-2*th, rgb565)
}

func uniformBorder565(rgb565 []byte, w, h, th int) (uint16, bool) {
	if len(rgb565) < w*h*2 || th <= 0 || th*2 >= w || th*2 >= h {
		return 0, false
	}
	px := func(x, y int) uint16 {
		i := (y*w + x) * 2
		return uint16(rgb565[i])<<8 | uint16(rgb565[i+1])
	}
	ref := px(0, 0)
	for x := 0; x < w; x++ {
		for y := 0; y < th; y++ {
			if px(x, y) != ref || px(x, h-1-y) != ref {
				return 0, false
			}
		}
	}
	for y := th; y < h-th; y++ {
		for x := 0; x < th; x++ {
			if px(x, y) != ref || px(w-1-x, y) != ref {
				return 0, false
			}
		}
	}
	return ref, true
}

// RGBTo565 converts 8-bit RGB channels to big-endian RGB565 uint16.
func RGBTo565(r, g, b uint8) uint16 {
	return (uint16(r&0xF8) << 8) | (uint16(g&0xFC) << 3) | (uint16(b) >> 3)
}

// ColorTo565 converts color.Color to RGB565.
func ColorTo565(c color.Color) uint16 {
	r, g, b, _ := c.RGBA()
	return RGBTo565(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// ImageToRGB565 converts img into a big-endian RGB565 byte slice of size width*height*2.
func ImageToRGB565(img image.Image, width, height int) []byte {
	b := img.Bounds()
	out := make([]byte, width*height*2)
	j := 0
	for y := 0; y < height; y++ {
		sy := b.Min.Y + y
		for x := 0; x < width; x++ {
			sx := b.Min.X + x
			var v uint16
			if sx < b.Max.X && sy < b.Max.Y {
				r, g, bl, _ := img.At(sx, sy).RGBA()
				v = RGBTo565(uint8(r>>8), uint8(g>>8), uint8(bl>>8))
			}
			out[j] = byte(v >> 8)
			out[j+1] = byte(v)
			j += 2
		}
	}
	return out
}

// RotateImage rotates an image clockwise by 0, 90, 180, or 270 degrees.
func RotateImage(src image.Image, deg int) image.Image {
	deg = ((deg % 360) + 360) % 360
	if deg == 0 {
		return src
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	switch deg {
	case 90:
		dst := image.NewRGBA(image.Rect(0, 0, sh, sw))
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				dst.Set(sh-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 180:
		dst := image.NewRGBA(image.Rect(0, 0, sw, sh))
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				dst.Set(sw-1-x, sh-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 270:
		dst := image.NewRGBA(image.Rect(0, 0, sh, sw))
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				dst.Set(y, sw-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}

// EncodeFrame encodes a big-endian RGB565 buffer into MSN 6-byte streaming commands.
// When compress is true, each 256-byte page fills the device buffer with the most frequent
// 4-byte word and patches only differing words.
func EncodeFrame(rgb565 []byte, compress, flushEnd bool) []byte {
	padded := rgb565
	if rem := len(padded) % PageSize; rem != 0 {
		padded = append(append([]byte(nil), padded...), make([]byte, PageSize-rem)...)
	}
	buf := make([]byte, 0, len(padded)*2)
	for off := 0; off < len(padded); off += PageSize {
		page := padded[off : off+PageSize]
		if compress {
			var counts map[[4]byte]int
			counts = make(map[[4]byte]int, 64)
			var bg [4]byte
			best := 0
			for i := 0; i < 64; i++ {
				var w [4]byte
				copy(w[:], page[i*4:i*4+4])
				c := counts[w] + 1
				counts[w] = c
				if c > best {
					best = c
					bg = w
				}
			}
			buf = append(buf, 2, 4, bg[0], bg[1], bg[2], bg[3])
			for i := 0; i < 64; i++ {
				var w [4]byte
				copy(w[:], page[i*4:i*4+4])
				if w != bg {
					buf = append(buf, 4, byte(i), w[0], w[1], w[2], w[3])
				}
			}
		} else {
			for i := 0; i < 64; i++ {
				j := i * 4
				buf = append(buf, 4, byte(i), page[j], page[j+1], page[j+2], page[j+3])
			}
		}
		buf = append(buf, 2, 3, 8, 1, 0, 0)
	}
	if flushEnd {
		buf = append(buf, 2, 3, 9, 0, 0, 0)
	}
	return buf
}
