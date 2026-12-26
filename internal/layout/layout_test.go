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

func TestIndicatorsCollapseAndEdgeAlert(t *testing.T) {
	tmpl, err := Parse([]byte(`
name: ind-test
width: 80
height: 160
rotate: 90
background: "#0b1626"
root:
  type: stack
  children:
    - type: column
      children:
        - type: spacer
          flex: 1
        - type: column
          background: "#09111eb8"
          padding: [2, 1, 1, 2]
          gap: 1
          children:
            - type: indicators
              data_key: Indicators
              scale: 2
            - type: row
              height: 10
              children:
                - type: text
                  text: "CPU"
    - type: edge_alert
      data_key: Alert
      thickness: 2
`))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	// Empty -> collapsed (no panic, valid dimensions)
	if _, err := tmpl.Render(map[string]any{"NowMs": int64(0)}, nil, nil, false); err != nil {
		t.Fatalf("Render empty error: %v", err)
	}
	// Extreme 99 / 99 / 99 + blink hold peak (phase = 120/600 = 0.20)
	img, err := tmpl.Render(map[string]any{
		"NowMs": int64(120),
		"Indicators": []IndicatorItem{
			{Color: "#f38ba8", Count: 99},
			{Color: "#a6e3a1", Count: 99},
			{Color: "#94e2d5", Count: 99},
		},
		"Alert": AlertSpec{Mode: "blink", Color: "#f38ba8", PeriodMs: 600, Thickness: 2},
	}, nil, nil, false)
	if err != nil {
		t.Fatalf("Render extreme error: %v", err)
	}
	// Edge pixel should be red-tinted when blink is at hold peak.
	px := img.RGBAAt(0, 0)
	if px.R < 200 || px.G > 160 {
		t.Fatalf("expected blink edge pixel near #f38ba8, got %+v", px)
	}
	// Mid-ramp frame should be softer than peak (anti-tearing trapezoid).
	rampImg, err := tmpl.Render(map[string]any{
		"NowMs": int64(36),
		"Alert": AlertSpec{Mode: "blink", Color: "#f38ba8", PeriodMs: 600, Thickness: 2},
	}, nil, nil, false)
	if err != nil {
		t.Fatalf("Render ramp error: %v", err)
	}
	if rpx := rampImg.RGBAAt(0, 0); rpx.R >= px.R || rpx.R <= 20 {
		t.Fatalf("expected ramp edge between bg and peak, got %+v (peak %+v)", rpx, px)
	}
}
