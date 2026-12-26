package petpack

import (
	"math/rand"
	"testing"

	"github.com/thezzisu/msu2driver/internal/config"
)

func TestSelectorMoodPoolsAndSwitch(t *testing.T) {
	chars := map[string]config.Character{
		"plana": {
			Name: "plana",
			Moods: map[string][]string{
				"idle":      {"plana/idle.gif"},
				"attention": {"plana/a1.gif", "plana/a2.gif"},
			},
		},
		"arona": {
			Name: "arona",
			Moods: map[string][]string{
				"idle": {"arona/idle.gif"},
			},
		},
	}
	sel := NewSelector(chars, "plana", rand.New(rand.NewSource(7)))
	if sel.CharacterName() != "plana" || sel.ActiveImage() != "plana/idle.gif" {
		t.Fatalf("unexpected initial: %s %s", sel.CharacterName(), sel.ActiveImage())
	}
	if !sel.SetMood("attention") {
		t.Fatal("expected mood change")
	}
	a1 := sel.ActiveImage()
	if sel.SetMood("attention") || sel.ActiveImage() != a1 {
		t.Fatal("expected stable clip while mood unchanged")
	}
	sel.SetMood("idle")
	sel.SetMood("attention")
	if sel.ActiveImage() == a1 {
		t.Fatalf("expected non-repeating pick from 2-item pool, got %s twice", a1)
	}
	if !sel.SetCharacter("arona") || sel.ActiveImage() != "arona/idle.gif" {
		t.Fatalf("expected fallback to arona idle, got %s %s", sel.CharacterName(), sel.ActiveImage())
	}
}
