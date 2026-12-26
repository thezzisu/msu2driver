package petpack

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Character defines a named pet and its mood-to-media pools.
type Character struct {
	Name  string              `json:"name"`
	Moods map[string][]string `json:"moods"`
}

// Manifest describes a collection of switchable characters and mood pools.
type Manifest struct {
	Characters []Character `json:"characters"`
}

// Load reads a manifest JSON file and resolves relative media paths against its directory.
func Load(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read pet pack %s: %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse pet pack %s: %w", path, err)
	}
	if len(m.Characters) == 0 {
		return nil, fmt.Errorf("pet pack %s has no characters", path)
	}
	base := filepath.Dir(path)
	for i := range m.Characters {
		ch := &m.Characters[i]
		if ch.Name == "" {
			return nil, fmt.Errorf("pet pack %s: character[%d] missing name", path, i)
		}
		for mood, files := range ch.Moods {
			resolved := make([]string, 0, len(files))
			for _, f := range files {
				if f == "" {
					continue
				}
				if filepath.IsAbs(f) {
					resolved = append(resolved, f)
				} else {
					resolved = append(resolved, filepath.Join(base, f))
				}
			}
			ch.Moods[mood] = resolved
		}
	}
	return &m, nil
}

// Selector chooses active GIF/image paths from a Manifest with non-repeating randomness.
type Selector struct {
	mu          sync.Mutex
	manifest    *Manifest
	rng         *rand.Rand
	charIdx     int
	currentMood string
	currentFile string
	lastPick    map[string]string // key: charName + ":" + mood
	patFile     string
	patUntil    time.Time
}

// NewSelector creates a Selector starting on the first character in the "idle" mood.
func NewSelector(m *Manifest, rng *rand.Rand) *Selector {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	s := &Selector{
		manifest:    m,
		rng:         rng,
		currentMood: "idle",
		lastPick:    map[string]string{},
	}
	s.currentFile = s.pickLocked("idle")
	return s
}

func (s *Selector) pickLocked(mood string) string {
	ch := s.manifest.Characters[s.charIdx]
	pool := ch.Moods[mood]
	if len(pool) == 0 && mood != "idle" {
		pool = ch.Moods["idle"]
		mood = "idle"
	}
	if len(pool) == 0 {
		return ""
	}
	if len(pool) == 1 {
		s.lastPick[ch.Name+":"+mood] = pool[0]
		return pool[0]
	}
	key := ch.Name + ":" + mood
	prev := s.lastPick[key]
	candidates := make([]string, 0, len(pool))
	for _, f := range pool {
		if f != prev {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		candidates = pool
	}
	chosen := candidates[s.rng.Intn(len(candidates))]
	s.lastPick[key] = chosen
	return chosen
}

// CharacterName returns the currently active character's name.
func (s *Selector) CharacterName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.manifest.Characters[s.charIdx].Name
}

// Mood returns the current base mood.
func (s *Selector) Mood() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentMood
}

// SetMood updates the base mood and picks a new clip only when the mood changes.
// Returns true if the mood changed.
func (s *Selector) SetMood(mood string) bool {
	if mood == "" {
		mood = "idle"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if mood == s.currentMood {
		return false
	}
	s.currentMood = mood
	s.currentFile = s.pickLocked(mood)
	return true
}

// TriggerPat plays a random clip from the "pat" pool for duration, overriding the base mood.
func (s *Selector) TriggerPat(now time.Time, duration time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.pickLocked("pat")
	if f == "" {
		return ""
	}
	s.patFile = f
	s.patUntil = now.Add(duration)
	return f
}

// SwitchCharacter advances to the next character and returns its name.
func (s *Selector) SwitchCharacter() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.charIdx = (s.charIdx + 1) % len(s.manifest.Characters)
	s.patUntil = time.Time{}
	s.patFile = ""
	s.currentFile = s.pickLocked(s.currentMood)
	return s.manifest.Characters[s.charIdx].Name
}

// ActiveImage returns the image path that should be rendered at time now.
func (s *Selector) ActiveImage(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.patFile != "" && now.Before(s.patUntil) {
		return s.patFile
	}
	if s.patFile != "" {
		s.patFile = ""
		s.patUntil = time.Time{}
	}
	return s.currentFile
}
