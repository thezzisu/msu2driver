package layout

import (
	"testing"
)

func TestParseAndRenderPortraitAndLandscape(t *testing.T) {
	yamlData := []byte(`
name: test-bars
background: "#0a0e16"
root:
  type: column
  padding: [2, 4]
  gap: 2
  children:
    - type: row
      height: 12
      justify: between
      children:
        - type: text
          text: "{{.Host}} ●"
          color: "#82dcff"
        - type: text
          text: "{{.Time}}"
          color: "#f0f5ff"
          align: end
    - type: row
      height: 12
      gap: 4
      children:
        - type: text
          text: "CPU"
          width: 24
        - type: bar
          flex: 1
          height: 8
          value: "{{.CPU}}"
          color: "#50dc8c"
    - type: sparkline
      flex: 1
      series: CPUHistory
      color: "#38bdf8"
`)
	tmpl, err := Parse(yamlData)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	data := map[string]any{
		"Host":       "cctl",
		"Time":       "12:34",
		"CPU":        42.0,
		"CPUHistory": []float64{10, 25, 42, 60, 38, 55},
	}
	img, err := tmpl.Render(data, nil, nil, true)
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}
	if img.Bounds().Dx() != 160 || img.Bounds().Dy() != 80 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
	rot := 90
	rimg, err := tmpl.Render(data, nil, &rot, true)
	if err != nil {
		t.Fatalf("Rotate render error: %v", err)
	}
	if rimg.Bounds().Dx() != 160 || rimg.Bounds().Dy() != 80 {
		t.Fatalf("unexpected rotated bounds: %v", rimg.Bounds())
	}
}
