package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFileImportsAndMergeRules(t *testing.T) {
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "sources", "10-canvas.yml"), `
sources:
  canvas:
    mode: stream
    command: ["node", "./bridge.ts"]
    priority: 20
    ttl: 45s
`)
	writeFile(t, filepath.Join(dir, "characters", "plana.yml"), `
characters:
  plana:
    moods:
      idle: ["../assets/plana/idle.gif"]
      pat: ["../assets/plana/p1.gif", "../assets/plana/p2.gif"]
`)
	writeFile(t, filepath.Join(dir, "characters", "z-override.yml"), `
characters:
  plana:
    moods:
      pat: ["../assets/plana/p3.gif"]
`)
	writeFile(t, filepath.Join(dir, "views", "pet.yml"), `
views:
  pet-custom:
    width: 160
    height: 80
    root:
      type: image
      src: "../assets/bg.png"
`)
	writeFile(t, filepath.Join(dir, "config.yml"), `
device:
  rotate: 90
  interval: 40ms
active_view: pet-custom
active_character: plana
imports:
  - sources/*.yml
  - characters/*.yml
  - views/*.yml
  - local/*.yml
sources:
  canvas:
    priority: 30
    enabled: false
`)

	cfg, err := LoadFile(filepath.Join(dir, "config.yml"))
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}

	// Device fields merged without clobbering defaults.
	if cfg.Device.BaudRate != 115200 || cfg.Device.Rotate != 90 || cfg.Device.Interval != "40ms" {
		t.Fatalf("unexpected device: %+v", cfg.Device)
	}

	// Source field-level override from root config.yml preserved command while updating priority & enabled.
	s := cfg.Sources["canvas"]
	if s.EffectivePriority() != 30 || s.IsEnabled() {
		t.Fatalf("expected priority=30 enabled=false, got %+v", s)
	}
	wantScript := filepath.Join(dir, "sources", "bridge.ts")
	if len(s.Command) != 2 || s.Command[1] != wantScript {
		t.Fatalf("expected resolved script %s, got %v", wantScript, s.Command)
	}

	// Character per-mood merge preserved idle and replaced pat.
	ch := cfg.Characters["plana"]
	if len(ch.Moods["idle"]) != 1 || ch.Moods["idle"][0] != filepath.Join(dir, "assets/plana/idle.gif") {
		t.Fatalf("expected idle preserved & resolved, got %v", ch.Moods["idle"])
	}
	if len(ch.Moods["pat"]) != 1 || ch.Moods["pat"][0] != filepath.Join(dir, "assets/plana/p3.gif") {
		t.Fatalf("expected pat overridden by later glob file, got %v", ch.Moods["pat"])
	}

	// View src resolved relative to views/pet.yml.
	v := cfg.Views["pet-custom"]
	if !strings.Contains(string(v.YAML), filepath.Join(dir, "assets/bg.png")) {
		t.Fatalf("expected resolved view src, got:\n%s", string(v.YAML))
	}
}

func TestLoadFileDetectsCycleAndUnknownKey(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yml"), "imports: [b.yml]\n")
	writeFile(t, filepath.Join(dir, "b.yml"), "imports: [a.yml]\n")
	if _, err := LoadFile(filepath.Join(dir, "a.yml")); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}

	writeFile(t, filepath.Join(dir, "bad.yml"), "view:\n  foo: {}\n")
	if _, err := LoadFile(filepath.Join(dir, "bad.yml")); err == nil || !strings.Contains(err.Error(), "unknown top-level key") {
		t.Fatalf("expected unknown key error, got %v", err)
	}

	writeFile(t, filepath.Join(dir, "miss.yml"), "imports: [nope.yml]\n")
	if _, err := LoadFile(filepath.Join(dir, "miss.yml")); err == nil || !strings.Contains(err.Error(), "missing import") {
		t.Fatalf("expected missing import error, got %v", err)
	}
}
