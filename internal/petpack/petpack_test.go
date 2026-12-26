package petpack

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadAndSelector(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.json")
	content := `{
  "characters": [
    {
      "name": "plana",
      "moods": {
        "idle": ["plana/idle.gif"],
        "attention": ["plana/a1.gif", "plana/a2.gif"],
        "pat": ["plana/p1.gif", "plana/p2.gif"]
      }
    },
    {
      "name": "arona",
      "moods": {
        "idle": ["arona/idle.gif"],
        "pat": ["arona/p1.gif"]
      }
    }
  ]
}`
	if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	sel := NewSelector(m, rand.New(rand.NewSource(42)))

	now := time.Unix(100, 0)
	if got := sel.CharacterName(); got != "plana" {
		t.Fatalf("expected plana, got %s", got)
	}
	if want := filepath.Join(dir, "plana/idle.gif"); sel.ActiveImage(now) != want {
		t.Fatalf("expected %s, got %s", want, sel.ActiveImage(now))
	}

	// Changing mood picks from pool; repeating same mood does not change clip.
	if !sel.SetMood("attention") {
		t.Fatal("expected mood change")
	}
	firstAttn := sel.ActiveImage(now)
	if sel.SetMood("attention") {
		t.Fatal("did not expect duplicate mood change")
	}
	if sel.ActiveImage(now) != firstAttn {
		t.Fatal("expected stable clip while mood unchanged")
	}

	// Consecutive TriggerPat calls must alternate when pool has 2 clips.
	p1 := sel.TriggerPat(now, 3*time.Second)
	p2 := sel.TriggerPat(now.Add(100*time.Millisecond), 3*time.Second)
	if p1 == p2 {
		t.Fatalf("expected non-repeating pat picks, both were %s", p1)
	}
	if sel.ActiveImage(now.Add(1*time.Second)) != p2 {
		t.Fatalf("expected active pat override %s", p2)
	}
	// After expiry, reverts to currentMood image.
	if sel.ActiveImage(now.Add(4*time.Second)) != firstAttn {
		t.Fatalf("expected revert to %s, got %s", firstAttn, sel.ActiveImage(now.Add(4*time.Second)))
	}

	// Fallback to idle when character lacks mood.
	if got := sel.SwitchCharacter(); got != "arona" {
		t.Fatalf("expected arona, got %s", got)
	}
	if want := filepath.Join(dir, "arona/idle.gif"); sel.ActiveImage(now.Add(4*time.Second)) != want {
		t.Fatalf("expected idle fallback %s, got %s", want, sel.ActiveImage(now.Add(4*time.Second)))
	}
}
