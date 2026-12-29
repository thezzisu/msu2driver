package layout

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/thezzisu/msu2driver/internal/font"
	"github.com/thezzisu/msu2driver/internal/msn"
	"gopkg.in/yaml.v3"
)

// Template describes a declarative 160x80 or 80x160 MSU2_MINI layout.
type Template struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Width       int    `yaml:"width,omitempty" json:"width,omitempty"`
	Height      int    `yaml:"height,omitempty" json:"height,omitempty"`
	Rotate      int    `yaml:"rotate,omitempty" json:"rotate,omitempty"` // 0, 90, 180, 270
	Background  string `yaml:"background,omitempty" json:"background,omitempty"`
	Root        Node   `yaml:"root" json:"root"`
}

// ColorRule overrides a color when a numeric expression meets a threshold.
type ColorRule struct {
	GTE   *float64 `yaml:"gte,omitempty" json:"gte,omitempty"`
	LTE   *float64 `yaml:"lte,omitempty" json:"lte,omitempty"`
	Color string   `yaml:"color" json:"color"`
}

// Node represents a layout container or widget in the Ink-inspired flex tree.
type Node struct {
	Type       string      `yaml:"type" json:"type"` // column | row | stack | text | bar | sparkline | rect | image | bitmap | spacer
	Width      int         `yaml:"width,omitempty" json:"width,omitempty"`
	Height     int         `yaml:"height,omitempty" json:"height,omitempty"`
	Flex       int         `yaml:"flex,omitempty" json:"flex,omitempty"`
	Padding    []int       `yaml:"padding,omitempty" json:"padding,omitempty"` // [all] | [v,h] | [t,r,b,l]
	Gap        int         `yaml:"gap,omitempty" json:"gap,omitempty"`
	Align      string      `yaml:"align,omitempty" json:"align,omitempty"`     // start | center | end
	Justify    string      `yaml:"justify,omitempty" json:"justify,omitempty"` // start | center | end | between
	Background string      `yaml:"background,omitempty" json:"background,omitempty"`
	Border     string      `yaml:"border,omitempty" json:"border,omitempty"`
	Radius     int         `yaml:"radius,omitempty" json:"radius,omitempty"`
	Text       string      `yaml:"text,omitempty" json:"text,omitempty"`
	Value      string      `yaml:"value,omitempty" json:"value,omitempty"` // numeric template expression for bar/rules
	Series     string      `yaml:"series,omitempty" json:"series,omitempty"`
	Min        float64     `yaml:"min,omitempty" json:"min,omitempty"`
	Max        float64     `yaml:"max,omitempty" json:"max,omitempty"`
	Color      string      `yaml:"color,omitempty" json:"color,omitempty"`
	TrackColor string      `yaml:"track_color,omitempty" json:"track_color,omitempty"`
	Scale      int         `yaml:"scale,omitempty" json:"scale,omitempty"`
	Rules      []ColorRule `yaml:"rules,omitempty" json:"rules,omitempty"`
	Src        string      `yaml:"src,omitempty" json:"src,omitempty"`
	Crop       []int       `yaml:"crop,omitempty" json:"crop,omitempty"` // [x, y, w, h] sub-rect before scaling
	DataKey    string      `yaml:"data_key,omitempty" json:"data_key,omitempty"`
	Thickness  int         `yaml:"thickness,omitempty" json:"thickness,omitempty"`
	Rows       []string    `yaml:"rows,omitempty" json:"rows,omitempty"` // inline 1-bit pixel art ('#' or '1' = on)
	Children   []Node      `yaml:"children,omitempty" json:"children,omitempty"`
}

// Parse decodes and validates a YAML template.
func Parse(data []byte) (*Template, error) {
	var t Template
	if err := yaml.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("parse template yaml: %w", err)
	}
	if t.Width == 0 {
		if t.Rotate == 90 || t.Rotate == 270 {
			t.Width = msn.PanelHeight
		} else {
			t.Width = msn.PanelWidth
		}
	}
	if t.Height == 0 {
		if t.Rotate == 90 || t.Rotate == 270 {
			t.Height = msn.PanelWidth
		} else {
			t.Height = msn.PanelHeight
		}
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return &t, nil
}

// Validate checks layout constraints and widget types.
func (t *Template) Validate() error {
	if t.Width <= 0 || t.Height <= 0 || t.Width > 320 || t.Height > 320 {
		return fmt.Errorf("invalid template dimensions %dx%d", t.Width, t.Height)
	}
	switch t.Rotate {
	case 0, 90, 180, 270:
	default:
		return fmt.Errorf("invalid rotate %d (allowed: 0, 90, 180, 270)", t.Rotate)
	}
	if t.Background != "" && !strings.Contains(t.Background, "{{") {
		if _, err := ParseColor(t.Background); err != nil {
			return fmt.Errorf("background: %w", err)
		}
	}
	return validateNode(t.Root, "root")
}

func validateNode(n Node, path string) error {
	switch n.Type {
	case "column", "row", "stack", "text", "bar", "sparkline", "rect", "image", "bitmap", "spacer", "indicators", "edge_alert":
	default:
		return fmt.Errorf("%s: unknown node type %q", path, n.Type)
	}
	if len(n.Crop) != 0 {
		if len(n.Crop) != 4 || n.Crop[2] <= 0 || n.Crop[3] <= 0 {
			return fmt.Errorf("%s.crop: must be [x, y, w, h] with w>0 and h>0", path)
		}
	}
	for _, field := range []struct {
		name, val string
	}{
		{"color", n.Color},
		{"background", n.Background},
		{"border", n.Border},
		{"track_color", n.TrackColor},
	} {
		if field.val != "" && !strings.Contains(field.val, "{{") {
			if _, err := ParseColor(field.val); err != nil {
				return fmt.Errorf("%s.%s: %w", path, field.name, err)
			}
		}
	}
	for i, r := range n.Rules {
		if !strings.Contains(r.Color, "{{") {
			if _, err := ParseColor(r.Color); err != nil {
				return fmt.Errorf("%s.rules[%d].color: %w", path, i, err)
			}
		}
	}
	for i, ch := range n.Children {
		if err := validateNode(ch, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

// Render evaluates templates against data and draws onto a canvas of size (t.Width, t.Height).
// When applyRotate is true, returns a 160x80 physical panel image rotated according to rotateOverride
// (if non-nil) or t.Rotate.
func (t *Template) Render(data map[string]any, bf *font.BitmapFont, rotateOverride *int, applyRotate bool) (*image.RGBA, error) {
	if bf == nil {
		var err error
		bf, err = font.Default()
		if err != nil {
			return nil, err
		}
	}
	if data == nil {
		data = map[string]any{}
	}
	canvas := image.NewRGBA(image.Rect(0, 0, t.Width, t.Height))
	bg := color.RGBA{10, 14, 22, 255}
	if bgStr := evalText(t.Background, data); bgStr != "" {
		if c, err := ParseColor(bgStr); err == nil {
			bg = c
		}
	}
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)

	r := image.Rect(0, 0, t.Width, t.Height)
	drawNodeKeyed(canvas, r, t.Root, data, bf, "root")

	if !applyRotate {
		return canvas, nil
	}
	deg := t.Rotate
	if rotateOverride != nil {
		deg = *rotateOverride
	}
	if deg == 0 && (t.Width == msn.PanelHeight && t.Height == msn.PanelWidth) {
		deg = 90
	}
	rotated := msn.RotateImage(canvas, deg)
	return FitCover(rotated, msn.PanelWidth, msn.PanelHeight), nil
}

func pad4(p []int) (top, right, bottom, left int) {
	switch len(p) {
	case 1:
		return p[0], p[0], p[0], p[0]
	case 2:
		return p[0], p[1], p[0], p[1]
	case 3:
		return p[0], p[1], p[2], p[1]
	case 4:
		return p[0], p[1], p[2], p[3]
	default:
		return 0, 0, 0, 0
	}
}

func drawBoxChrome(dst *image.RGBA, r image.Rectangle, n Node, data map[string]any) {
	if n.Background != "" {
		if c, err := ParseColor(evalText(n.Background, data)); err == nil {
			fillRect(dst, r, c)
		}
	}
	if n.Border != "" && n.Type != "bar" {
		if c, err := ParseColor(evalText(n.Border, data)); err == nil {
			strokeRect(dst, r, c)
		}
	}
}

func drawNode(dst *image.RGBA, r image.Rectangle, n Node, data map[string]any, bf *font.BitmapFont) {
	drawNodeKeyed(dst, r, n, data, bf, "root")
}

func drawNodeKeyed(dst *image.RGBA, r image.Rectangle, n Node, data map[string]any, bf *font.BitmapFont, key string) {
	if r.Empty() {
		return
	}
	drawBoxChrome(dst, r, n, data)
	pt, pr, pb, pl := pad4(n.Padding)
	inner := image.Rect(r.Min.X+pl, r.Min.Y+pt, r.Max.X-pr, r.Max.Y-pb)
	if inner.Empty() {
		return
	}

	switch n.Type {
	case "spacer", "rect":
		return
	case "stack":
		for i, ch := range n.Children {
			drawNodeKeyed(dst, inner, ch, data, bf, key+".s"+strconv.Itoa(i))
		}
	case "column":
		layoutLinear(dst, inner, n, data, bf, true, key)
	case "row":
		layoutLinear(dst, inner, n, data, bf, false, key)
	case "text":
		s := evalText(n.Text, data)
		col := resolveColor(n.Color, color.RGBA{230, 238, 250, 255}, n.Value, n.Rules, data)
		scale := n.Scale
		if scale < 1 {
			scale = 1
		}
		tw := bf.Measure(s, scale)
		th := bf.LineHeight(scale)
		x := inner.Min.X
		switch n.Align {
		case "center":
			x = inner.Min.X + (inner.Dx()-tw)/2
		case "end", "right":
			x = inner.Max.X - tw
		}
		y := inner.Min.Y + (inner.Dy()-th)/2
		if y < inner.Min.Y {
			y = inner.Min.Y
		}
		bf.DrawString(dst, x, y, s, col, scale)
	case "bar":
		maxV := n.Max
		if maxV <= n.Min {
			maxV = 100
		}
		val := evalFloat(n.Value, data)
		ratio := (val - n.Min) / (maxV - n.Min)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		track := color.RGBA{26, 36, 52, 255}
		if n.TrackColor != "" {
			if c, err := ParseColor(evalText(n.TrackColor, data)); err == nil {
				track = c
			}
		}
		fill := resolveColor(n.Color, color.RGBA{80, 220, 140, 255}, n.Value, n.Rules, data)
		border := color.RGBA{55, 70, 92, 255}
		if n.Border != "" {
			if c, err := ParseColor(evalText(n.Border, data)); err == nil {
				border = c
			}
		}
		// Ensure crisp vertical centering inside taller boxes.
		br := r
		if n.Height > 0 && n.Height < r.Dy() {
			y0 := r.Min.Y + (r.Dy()-n.Height)/2
			br = image.Rect(r.Min.X, y0, r.Max.X, y0+n.Height)
		}
		fillRect(dst, br, track)
		strokeRect(dst, br, border)
		fw := int(math.Round(float64(br.Dx()-2) * ratio))
		if fw > 0 {
			fillRect(dst, image.Rect(br.Min.X+1, br.Min.Y+1, br.Min.X+1+fw, br.Max.Y-1), fill)
		}
	case "sparkline":
		series := extractSeries(n.Series, data)
		if len(series) == 0 {
			return
		}
		minV, maxV := n.Min, n.Max
		if maxV <= minV {
			minV, maxV = 0, 100
			for _, v := range series {
				if v > maxV {
					maxV = v
				}
			}
		}
		col := resolveColor(n.Color, color.RGBA{56, 189, 248, 255}, "", n.Rules, data)
		if n.TrackColor != "" {
			if tc, err := ParseColor(evalText(n.TrackColor, data)); err == nil {
				fillRect(dst, inner, tc)
			}
		}
		w, h := inner.Dx(), inner.Dy()
		if w <= 1 || h <= 1 {
			return
		}
		prevX, prevY := -1, -1
		for i, v := range series {
			norm := (v - minV) / (maxV - minV)
			if norm < 0 {
				norm = 0
			}
			if norm > 1 {
				norm = 1
			}
			x := inner.Min.X
			if len(series) > 1 {
				x = inner.Min.X + int(math.Round(float64(i)*float64(w-1)/float64(len(series)-1)))
			}
			y := inner.Max.Y - 1 - int(math.Round(norm*float64(h-1)))
			if prevX >= 0 {
				drawLine(dst, prevX, prevY, x, y, col)
			} else {
				dst.Set(x, y, col)
			}
			prevX, prevY = x, y
		}
	case "bitmap":
		if len(n.Rows) == 0 {
			return
		}
		col := resolveColor(n.Color, color.RGBA{255, 255, 255, 255}, "", n.Rules, data)
		scale := n.Scale
		if scale < 1 {
			scale = 1
		}
		bh := len(n.Rows) * scale
		bw := 0
		for _, row := range n.Rows {
			if len(row) > bw {
				bw = len(row)
			}
		}
		bw *= scale
		ox := inner.Min.X
		if n.Align == "center" {
			ox = inner.Min.X + (inner.Dx()-bw)/2
		} else if n.Align == "end" || n.Align == "right" {
			ox = inner.Max.X - bw
		}
		oy := inner.Min.Y + (inner.Dy()-bh)/2
		for ry, row := range n.Rows {
			for rx, ch := range row {
				if ch != '#' && ch != '1' && ch != 'X' && ch != 'x' {
					continue
				}
				fillRect(dst, image.Rect(ox+rx*scale, oy+ry*scale, ox+(rx+1)*scale, oy+(ry+1)*scale), col)
			}
		}
	case "image":
		p := evalText(n.Src, data)
		if p == "" {
			return
		}
		now := nowMillis(data)
		im, err := loadAnimatedFrameAt(p, now)
		if err != nil {
			return
		}
		if len(n.Crop) == 4 {
			im = cropSubImage(im, n.Crop[0], n.Crop[1], n.Crop[2], n.Crop[3])
		}
		fitted := FitCover(im, inner.Dx(), inner.Dy())
		disableFade, _ := data["DisableImageFade"].(bool)
		if !disableFade {
			fitted = applyImageCrossFade(key, p, fitted, now)
		} else {
			recordImageFrame(key, p, fitted)
		}
		draw.Draw(dst, inner, fitted, image.Point{}, draw.Over)
	case "indicators":
		items := extractIndicators(n.DataKey, data)
		if len(items) == 0 {
			return
		}
		scale := n.Scale
		if scale < 1 {
			scale = 2
		}
		now := nowMillis(data)
		slotCount := len(items)
		totalW := inner.Dx()
		th := 7 * scale
		ty := inner.Min.Y + (inner.Dy()-th)/2
		clip := image.Rect(inner.Min.X, ty-1, inner.Max.X, ty+th+1)
		rollStates := updateIndicatorRolls(key, items, now)
		for i, item := range items {
			x0 := inner.Min.X + (totalW*i)/slotCount
			x1 := inner.Min.X + (totalW*(i+1))/slotCount
			slotW := x1 - x0
			txt := strconv.Itoa(item.Count)
			digW := measureCompactDigits(bf, txt, scale, 1)
			dotSz := 6
			if scale == 1 {
				dotSz = 4
			}
			gap := 2
			if dotSz+gap+digW > slotW-2 {
				gap = 1
			}
			groupW := dotSz + gap + digW
			gx := x0 + (slotW-groupW)/2
			if gx < x0 {
				gx = x0
			}
			col := color.RGBA{255, 255, 255, 255}
			if c, err := ParseColor(item.Color); err == nil {
				col = c
			}
			dy := inner.Min.Y + (inner.Dy()-dotSz)/2
			drawPixelDot(dst, gx, dy, dotSz, col)
			tx := gx + dotSz + gap
			if rs := rollStates[i]; rs.active {
				ep := EaseInOut(rs.progress)
				dir := -1 // increase rolls upward
				if item.Count < rs.oldCount {
					dir = 1
				}
				span := th + 2
				shift := int(math.Round(ep * float64(span)))
				oldTxt := strconv.Itoa(rs.oldCount)
				drawCompactDigitsClipped(dst, bf, clip, tx, ty+dir*shift, oldTxt, col, scale, 1)
				drawCompactDigitsClipped(dst, bf, clip, tx, ty-dir*(span-shift), txt, col, scale, 1)
			} else {
				drawCompactDigits(dst, bf, tx, ty, txt, col, scale, 1)
			}
		}
	case "edge_alert":
		al, ok := extractAlert(n.DataKey, data)
		if !ok || al.Mode == "" || al.Mode == "none" {
			return
		}
		col, err := ParseColor(al.Color)
		if err != nil {
			return
		}
		thick := al.Thickness
		if thick <= 0 {
			thick = n.Thickness
		}
		if thick <= 0 {
			thick = 2
		}
		period := al.PeriodMs
		if period <= 0 {
			if al.Mode == "blink" {
				period = 600
			} else {
				period = 3000
			}
		}
		phase := float64(nowMillis(data)%int64(period)) / float64(period)
		var alpha float64
		switch al.Mode {
		case "blink":
			// Solid opaque flash so msn's uniform-border FillColor fast-path fires all
			// four edges simultaneously (~3.5ms total, eliminating rolling-scan marquee).
			if phase < 0.45 {
				alpha = 1.0
			} else {
				alpha = 0.0
			}
		case "breathe":
			// Smooth cosine wave: 0.14 <-> 0.88
			wave := 0.5 - 0.5*math.Cos(phase*2*math.Pi)
			alpha = 0.14 + 0.74*wave
		case "solid":
			alpha = 0.90
		default:
			return
		}
		if alpha <= 0.01 {
			return
		}
		col.A = uint8(math.Round(alpha * 255))
		// Four non-overlapping edge bars.
		fillRect(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+thick), col)
		fillRect(dst, image.Rect(r.Min.X, r.Max.Y-thick, r.Max.X, r.Max.Y), col)
		fillRect(dst, image.Rect(r.Min.X, r.Min.Y+thick, r.Min.X+thick, r.Max.Y-thick), col)
		fillRect(dst, image.Rect(r.Max.X-thick, r.Min.Y+thick, r.Max.X, r.Max.Y-thick), col)
	}
}

func measureNatural(n Node, bf *font.BitmapFont, data map[string]any, vertical bool) int {
	pt, pr, pb, pl := pad4(n.Padding)
	if vertical {
		if n.Type == "indicators" {
			if len(extractIndicators(n.DataKey, data)) == 0 {
				return 0
			}
			if n.Height > 0 {
				return n.Height
			}
			s := n.Scale
			if s < 1 {
				s = 2
			}
			return 7*s + 2 + pt + pb
		}
		if n.Height > 0 {
			return n.Height
		}
		switch n.Type {
		case "text":
			s := n.Scale
			if s < 1 {
				s = 1
			}
			return bf.LineHeight(s) + pt + pb
		case "bar":
			return 6 + pt + pb
		case "bitmap":
			s := n.Scale
			if s < 1 {
				s = 1
			}
			return len(n.Rows)*s + pt + pb
		case "column":
			sum := pt + pb
			visible := 0
			for _, ch := range n.Children {
				h := measureNatural(ch, bf, data, true)
				if ch.Type == "indicators" && h == 0 {
					continue
				}
				if visible > 0 {
					sum += n.Gap
				}
				sum += h
				visible++
			}
			return sum
		default:
			return 0
		}
	}
	if n.Width > 0 {
		return n.Width
	}
	switch n.Type {
	case "text":
		s := n.Scale
		if s < 1 {
			s = 1
		}
		return bf.Measure(evalText(n.Text, data), s) + pl + pr
	case "bitmap":
		s := n.Scale
		if s < 1 {
			s = 1
		}
		maxW := 0
		for _, row := range n.Rows {
			if len(row) > maxW {
				maxW = len(row)
			}
		}
		return maxW*s + pl + pr
	default:
		return 0
	}
}

func layoutLinear(dst *image.RGBA, area image.Rectangle, n Node, data map[string]any, bf *font.BitmapFont, vertical bool, key string) {
	count := len(n.Children)
	if count == 0 {
		return
	}
	mainAvail := area.Dx()
	if vertical {
		mainAvail = area.Dy()
	}
	totalGap := n.Gap * (count - 1)
	sizes := make([]int, count)
	fixedSum := 0
	flexSum := 0
	for i, ch := range n.Children {
		if ch.Flex > 0 {
			flexSum += ch.Flex
			continue
		}
		if vertical && ch.Type == "indicators" {
			sz := measureNatural(ch, bf, data, true)
			sizes[i] = sz
			fixedSum += sz
			continue
		}
		if (vertical && ch.Height > 0) || (!vertical && ch.Width > 0) {
			if vertical {
				sizes[i] = ch.Height
			} else {
				sizes[i] = ch.Width
			}
			fixedSum += sizes[i]
		} else if ch.Type == "spacer" {
			flexSum += 1
		} else {
			sz := measureNatural(ch, bf, data, vertical)
			sizes[i] = sz
			fixedSum += sz
		}
	}
	rem := mainAvail - totalGap - fixedSum
	if rem < 0 {
		rem = 0
	}
	if flexSum > 0 {
		usedFlex := 0
		lastFlexIdx := -1
		for i, ch := range n.Children {
			w := ch.Flex
			if w <= 0 && ch.Type == "spacer" {
				w = 1
			}
			if w > 0 {
				sizes[i] = rem * w / flexSum
				usedFlex += sizes[i]
				lastFlexIdx = i
			}
		}
		if lastFlexIdx >= 0 {
			sizes[lastFlexIdx] += rem - usedFlex
		}
	}
	pos := 0
	if n.Justify == "center" && flexSum == 0 {
		pos = rem / 2
	} else if n.Justify == "end" && flexSum == 0 {
		pos = rem
	}
	betweenGap := n.Gap
	if n.Justify == "between" && flexSum == 0 && count > 1 {
		betweenGap = n.Gap + rem/(count-1)
	}
	for i, ch := range n.Children {
		if sizes[i] <= 0 {
			continue
		}
		var cr image.Rectangle
		if vertical {
			y0 := area.Min.Y + pos
			y1 := y0 + sizes[i]
			if y1 > area.Max.Y {
				y1 = area.Max.Y
			}
			cr = image.Rect(area.Min.X, y0, area.Max.X, y1)
		} else {
			x0 := area.Min.X + pos
			x1 := x0 + sizes[i]
			if x1 > area.Max.X {
				x1 = area.Max.X
			}
			cr = image.Rect(x0, area.Min.Y, x1, area.Max.Y)
		}
		drawNodeKeyed(dst, cr, ch, data, bf, key+".c"+strconv.Itoa(i))
		pos += sizes[i] + betweenGap
	}
}

func evalText(tmpl string, data map[string]any) string {
	if !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	t, err := template.New("t").Option("missingkey=zero").Parse(tmpl)
	if err != nil {
		return tmpl
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return tmpl
	}
	return b.String()
}

func evalFloat(expr string, data map[string]any) float64 {
	s := strings.TrimSpace(evalText(expr, data))
	s = strings.TrimSuffix(s, "%")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

func extractSeries(key string, data map[string]any) []float64 {
	if key == "" {
		return nil
	}
	raw, ok := data[key]
	if !ok || raw == nil {
		return nil
	}
	switch s := raw.(type) {
	case []float64:
		return s
	case []any:
		out := make([]float64, 0, len(s))
		for _, item := range s {
			switch v := item.(type) {
			case float64:
				out = append(out, v)
			case int:
				out = append(out, float64(v))
			}
		}
		return out
	default:
		return nil
	}
}

func resolveColor(base string, fallback color.RGBA, valueExpr string, rules []ColorRule, data map[string]any) color.RGBA {
	col := fallback
	if base != "" {
		if c, err := ParseColor(evalText(base, data)); err == nil {
			col = c
		}
	}
	if len(rules) == 0 || valueExpr == "" {
		return col
	}
	v := evalFloat(valueExpr, data)
	for _, r := range rules {
		ok := true
		if r.GTE != nil && v < *r.GTE {
			ok = false
		}
		if r.LTE != nil && v > *r.LTE {
			ok = false
		}
		if ok {
			if c, err := ParseColor(evalText(r.Color, data)); err == nil {
				col = c
			}
		}
	}
	return col
}

// ParseColor parses #RGB, #RRGGBB, or #RRGGBBAA hex strings.
func ParseColor(s string) (color.RGBA, error) {
	hx := strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(hx) {
	case 3:
		r, err1 := strconv.ParseUint(strings.Repeat(hx[0:1], 2), 16, 8)
		g, err2 := strconv.ParseUint(strings.Repeat(hx[1:2], 2), 16, 8)
		b, err3 := strconv.ParseUint(strings.Repeat(hx[2:3], 2), 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.RGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return color.RGBA{uint8(r), uint8(g), uint8(b), 255}, nil
	case 6:
		v, err := strconv.ParseUint(hx, 16, 32)
		if err != nil {
			return color.RGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
	case 8:
		v, err := strconv.ParseUint(hx, 16, 32)
		if err != nil {
			return color.RGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return color.RGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
	default:
		return color.RGBA{}, fmt.Errorf("invalid hex color %q", s)
	}
}

func fillRect(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	if c.A == 255 {
		draw.Draw(dst, r, &image.Uniform{c}, image.Point{}, draw.Src)
	} else {
		// ParseColor produces straight-alpha bytes; wrap as NRGBA so draw.Over never overflows.
		draw.Draw(dst, r, &image.Uniform{color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}}, image.Point{}, draw.Over)
	}
}

func strokeRect(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	fillRect(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1), c)
	fillRect(dst, image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y), c)
	fillRect(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Max.Y), c)
	fillRect(dst, image.Rect(r.Max.X-1, r.Min.Y, r.Max.X, r.Max.Y), c)
}

func drawLine(dst *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	sx := 1
	if x0 > x1 {
		sx = -1
	}
	dy := y1 - y0
	if dy > 0 {
		dy = -dy
	}
	sy := 1
	if y0 > y1 {
		sy = -1
	}
	err := dx + dy
	for {
		dst.Set(x0, y0, c)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

type cachedMedia struct {
	modTime time.Time
	frames  []image.Image
	delays  []time.Duration
	total   time.Duration
}

var (
	mediaCacheMu sync.Mutex
	mediaCache   = map[string]*cachedMedia{}
)

// LoadImageFile decodes a PNG, JPEG, or GIF image from disk (first frame for GIF).
func LoadImageFile(path string) (image.Image, error) {
	cm, err := loadCachedMedia(path)
	if err != nil {
		return nil, err
	}
	return cm.frames[0], nil
}

// loadAnimatedFrameAt returns the GIF frame corresponding to nowMs (milliseconds).
func loadAnimatedFrameAt(path string, nowMs int64) (image.Image, error) {
	cm, err := loadCachedMedia(path)
	if err != nil {
		return nil, err
	}
	if len(cm.frames) == 1 || cm.total <= 0 {
		return cm.frames[0], nil
	}
	pos := (time.Duration(nowMs) * time.Millisecond) % cm.total
	if pos < 0 {
		pos += cm.total
	}
	var acc time.Duration
	for i, d := range cm.delays {
		acc += d
		if pos < acc {
			return cm.frames[i], nil
		}
	}
	return cm.frames[len(cm.frames)-1], nil
}

type IndicatorItem struct {
	Color string `json:"color"`
	Count int    `json:"count"`
}

type AlertSpec struct {
	Mode      string `json:"mode"` // none | blink | breathe | solid
	Color     string `json:"color"`
	PeriodMs  int    `json:"period_ms"`
	Thickness int    `json:"thickness"`
}

func nowMillis(data map[string]any) int64 {
	if raw, ok := data["NowMs"]; ok {
		switch v := raw.(type) {
		case int64:
			return v
		case int:
			return int64(v)
		case float64:
			return int64(v)
		}
	}
	return time.Now().UnixMilli()
}

func extractIndicators(key string, data map[string]any) []IndicatorItem {
	if key == "" {
		return nil
	}
	raw, ok := data[key]
	if !ok || raw == nil {
		return nil
	}
	var out []IndicatorItem
	switch v := raw.(type) {
	case []IndicatorItem:
		for _, it := range v {
			if it.Count > 0 {
				out = append(out, it)
			}
		}
	case []any:
		for _, entry := range v {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			it := IndicatorItem{}
			if cs, ok := m["color"].(string); ok {
				it.Color = cs
			}
			switch cv := m["count"].(type) {
			case float64:
				it.Count = int(cv)
			case int:
				it.Count = cv
			}
			if it.Count > 0 {
				out = append(out, it)
			}
		}
	}
	return out
}

func extractAlert(key string, data map[string]any) (AlertSpec, bool) {
	if key == "" {
		return AlertSpec{}, false
	}
	raw, ok := data[key]
	if !ok || raw == nil {
		return AlertSpec{}, false
	}
	switch v := raw.(type) {
	case AlertSpec:
		return v, true
	case map[string]any:
		a := AlertSpec{}
		if s, ok := v["mode"].(string); ok {
			a.Mode = s
		}
		if s, ok := v["color"].(string); ok {
			a.Color = s
		}
		switch pv := v["period_ms"].(type) {
		case float64:
			a.PeriodMs = int(pv)
		case int:
			a.PeriodMs = pv
		}
		switch tv := v["thickness"].(type) {
		case float64:
			a.Thickness = int(tv)
		case int:
			a.Thickness = tv
		}
		return a, true
	}
	return AlertSpec{}, false
}

func drawPixelDot(dst *image.RGBA, x, y, sz int, col color.RGBA) {
	for dy := 0; dy < sz; dy++ {
		for dx := 0; dx < sz; dx++ {
			if sz >= 4 && (dx == 0 || dx == sz-1) && (dy == 0 || dy == sz-1) {
				continue
			}
			dst.Set(x+dx, y+dy, col)
		}
	}
}

func measureCompactDigits(bf *font.BitmapFont, s string, scale, gap int) int {
	total := 0
	for i, r := range s {
		g, ok := bf.Glyphs[r]
		if !ok {
			continue
		}
		if i > 0 {
			total += gap
		}
		total += g.W * scale
	}
	return total
}

// compactDigitOverrides replaces glyphs that are ambiguous when scaled up in tiny indicator strips.
var compactDigitOverrides = map[rune][]string{
	'4': {
		"#..#",
		"#..#",
		"#..#",
		"####",
		"...#",
		"...#",
		"...#",
	},
}

func drawCompactDigits(dst *image.RGBA, bf *font.BitmapFont, x, y int, s string, col color.RGBA, scale, gap int) {
	drawCompactDigitsClipped(dst, bf, dst.Bounds(), x, y, s, col, scale, gap)
}

func drawCompactDigitsClipped(dst *image.RGBA, bf *font.BitmapFont, bounds image.Rectangle, x, y int, s string, col color.RGBA, scale, gap int) {
	bounds = bounds.Intersect(dst.Bounds())
	cx := x
	for i, r := range s {
		if rows, ok := compactDigitOverrides[r]; ok && len(rows) > 0 {
			if i > 0 {
				cx += gap
			}
			w := len(rows[0])
			for row, line := range rows {
				for colIdx, ch := range line {
					if ch != '#' {
						continue
					}
					for sy := 0; sy < scale; sy++ {
						py := y + row*scale + sy
						if py < bounds.Min.Y || py >= bounds.Max.Y {
							continue
						}
						for sx := 0; sx < scale; sx++ {
							px := cx + colIdx*scale + sx
							if px < bounds.Min.X || px >= bounds.Max.X {
								continue
							}
							dst.Set(px, py, col)
						}
					}
				}
			}
			cx += w * scale
			continue
		}
		g, ok := bf.Glyphs[r]
		if !ok {
			continue
		}
		if i > 0 {
			cx += gap
		}
		rowBytes := (g.W + 7) / 8
		for row := 0; row < g.H; row++ {
			for colIdx := 0; colIdx < g.W; colIdx++ {
				b := g.Bitmap[row*rowBytes+colIdx/8]
				if (b & (1 << uint(7-(colIdx%8)))) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					py := y + row*scale + sy
					if py < bounds.Min.Y || py >= bounds.Max.Y {
						continue
					}
					for sx := 0; sx < scale; sx++ {
						px := cx + colIdx*scale + sx
						if px < bounds.Min.X || px >= bounds.Max.X {
							continue
						}
						dst.Set(px, py, col)
					}
				}
			}
		}
		cx += g.W * scale
	}
}

const (
	expressionFadeDurMs = 280
	indicatorRollDurMs  = 240
)

type imageFadeEntry struct {
	lastPath  string
	lastFrame *image.RGBA
	prevFrame *image.RGBA
	fadeStart int64
}

type indSlotState struct {
	curCount  int
	oldCount  int
	rollStart int64
}

type indRollView struct {
	active   bool
	oldCount int
	progress float64
}

var (
	uiAnimMu      sync.Mutex
	imageFades    = map[string]*imageFadeEntry{}
	indicatorAnim = map[string][]indSlotState{}
)

func recordImageFrame(key, path string, cur *image.RGBA) {
	cp := image.NewRGBA(cur.Bounds())
	copy(cp.Pix, cur.Pix)
	uiAnimMu.Lock()
	imageFades[key] = &imageFadeEntry{lastPath: path, lastFrame: cp}
	uiAnimMu.Unlock()
}

func applyImageCrossFade(key, path string, cur *image.RGBA, nowMs int64) *image.RGBA {
	cp := image.NewRGBA(cur.Bounds())
	copy(cp.Pix, cur.Pix)

	uiAnimMu.Lock()
	defer uiAnimMu.Unlock()
	st, ok := imageFades[key]
	if !ok {
		imageFades[key] = &imageFadeEntry{lastPath: path, lastFrame: cp}
		return cur
	}
	if path != st.lastPath {
		if st.lastFrame != nil && st.lastFrame.Bounds() == cur.Bounds() {
			st.prevFrame = st.lastFrame
			st.fadeStart = nowMs
		}
		st.lastPath = path
	}
	st.lastFrame = cp
	if st.prevFrame == nil {
		return cur
	}
	elapsed := nowMs - st.fadeStart
	if elapsed >= expressionFadeDurMs || elapsed < 0 {
		st.prevFrame = nil
		return cur
	}
	t := EaseInOut(float64(elapsed) / float64(expressionFadeDurMs))
	return CrossFade(st.prevFrame, cur, t)
}

func updateIndicatorRolls(key string, items []IndicatorItem, nowMs int64) []indRollView {
	views := make([]indRollView, len(items))
	uiAnimMu.Lock()
	defer uiAnimMu.Unlock()
	prev := indicatorAnim[key]
	next := make([]indSlotState, len(items))
	for i, it := range items {
		ns := indSlotState{curCount: it.Count}
		if i < len(prev) {
			ps := prev[i]
			if it.Count != ps.curCount && ps.curCount > 0 {
				ns.oldCount = ps.curCount
				ns.rollStart = nowMs
			} else if ps.rollStart > 0 && nowMs-ps.rollStart < indicatorRollDurMs && nowMs >= ps.rollStart {
				ns.oldCount = ps.oldCount
				ns.rollStart = ps.rollStart
			}
		}
		if ns.rollStart > 0 {
			elapsed := nowMs - ns.rollStart
			if elapsed >= 0 && elapsed < indicatorRollDurMs {
				views[i] = indRollView{
					active:   true,
					oldCount: ns.oldCount,
					progress: float64(elapsed) / float64(indicatorRollDurMs),
				}
			} else {
				ns.rollStart = 0
			}
		}
		next[i] = ns
	}
	indicatorAnim[key] = next
	return views
}

func cropSubImage(src image.Image, x, y, w, h int) image.Image {
	b := src.Bounds()
	rect := image.Rect(b.Min.X+x, b.Min.Y+y, b.Min.X+x+w, b.Min.Y+y+h).Intersect(b)
	if rect.Empty() {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(out, out.Bounds(), src, rect.Min, draw.Src)
	return out
}

func loadCachedMedia(path string) (*cachedMedia, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mediaCacheMu.Lock()
	if cm, ok := mediaCache[path]; ok && cm.modTime.Equal(st.ModTime()) {
		mediaCacheMu.Unlock()
		return cm, nil
	}
	mediaCacheMu.Unlock()

	var cm *cachedMedia
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".gif") {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		g, err := gif.DecodeAll(f)
		if err != nil {
			return nil, err
		}
		if len(g.Image) == 0 {
			return nil, fmt.Errorf("gif %s has no frames", path)
		}
		bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
		canvas := image.NewRGBA(bounds)
		cm = &cachedMedia{
			modTime: st.ModTime(),
			frames:  make([]image.Image, 0, len(g.Image)),
			delays:  make([]time.Duration, 0, len(g.Image)),
		}
		for i, src := range g.Image {
			draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
			snap := image.NewRGBA(bounds)
			draw.Draw(snap, bounds, canvas, image.Point{}, draw.Src)
			cm.frames = append(cm.frames, snap)
			d := 100 * time.Millisecond
			if i < len(g.Delay) && g.Delay[i] > 0 {
				d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
			}
			cm.delays = append(cm.delays, d)
			cm.total += d
		}
	} else if strings.HasSuffix(lower, ".apng") || strings.HasSuffix(lower, ".png") {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if isAPNG(raw) {
			cm, err = decodeAPNG(raw)
			if err != nil {
				return nil, err
			}
			cm.modTime = st.ModTime()
		} else {
			im, _, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			cm = &cachedMedia{modTime: st.ModTime(), frames: []image.Image{im}}
		}
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		im, _, err := image.Decode(f)
		if err != nil {
			return nil, err
		}
		cm = &cachedMedia{modTime: st.ModTime(), frames: []image.Image{im}}
	}

	mediaCacheMu.Lock()
	mediaCache[path] = cm
	mediaCacheMu.Unlock()
	return cm, nil
}

// FitCover scales and center-crops src to fill width x height using nearest-neighbor/bilinear sampling.
func FitCover(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if src == nil || w <= 0 || h <= 0 {
		return dst
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}
	if sw == w && sh == h {
		draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
		return dst
	}
	scaleX := float64(w) / float64(sw)
	scaleY := float64(h) / float64(sh)
	scale := scaleX
	if scaleY > scale {
		scale = scaleY
	}
	cropW := float64(w) / scale
	cropH := float64(h) / scale
	offX := (float64(sw) - cropW) / 2
	offY := (float64(sh) - cropH) / 2
	for y := 0; y < h; y++ {
		sy := sb.Min.Y + int(offY+(float64(y)+0.5)/scale)
		if sy < sb.Min.Y {
			sy = sb.Min.Y
		}
		if sy >= sb.Max.Y {
			sy = sb.Max.Y - 1
		}
		for x := 0; x < w; x++ {
			sx := sb.Min.X + int(offX+(float64(x)+0.5)/scale)
			if sx < sb.Min.X {
				sx = sb.Min.X
			}
			if sx >= sb.Max.X {
				sx = sb.Max.X - 1
			}
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
