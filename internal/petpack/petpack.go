package petpack

import (
	"math/rand"
	"sort"
	"sync"
	"time"

	"github.com/thezzisu/msu2driver/internal/config"
)

// Selector chooses active GIF/image paths from configured YAML characters with non-repeating randomness.
type Selector struct {
	mu          sync.Mutex
	characters  map[string]config.Character
	order       []string
	activeName  string
	rng         *rand.Rand
	currentMood string
	currentFile string
	lastPick    map[string]string // key: charName + ":" + mood
}

// NewSelector creates a Selector from a character map and optional preferred initial character.
func NewSelector(characters map[string]config.Character, active string, rng *rand.Rand) *Selector {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	order := make([]string, 0, len(characters))
	for name := range characters {
		order = append(order, name)
	}
	sort.Strings(order)
	if active == "" || len(characters[active].Moods) == 0 {
		if len(order) > 0 {
			active = order[0]
		}
	}
	s := &Selector{
		characters:  characters,
		order:       order,
		activeName:  active,
		rng:         rng,
		currentMood: "idle",
		lastPick:    map[string]string{},
	}
	if s.activeName != "" {
		s.currentFile = s.pickLocked("idle")
	}
	return s
}

func (s *Selector) pickLocked(mood string) string {
	ch, ok := s.characters[s.activeName]
	if !ok {
		return ""
	}
	pool := ch.Moods[mood]
	if len(pool) == 0 && mood != "idle" {
		pool = ch.Moods["idle"]
		mood = "idle"
	}
	if len(pool) == 0 {
		return ""
	}
	if len(pool) == 1 {
		s.lastPick[s.activeName+":"+mood] = pool[0]
		return pool[0]
	}
	key := s.activeName + ":" + mood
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

// CharacterName returns the currently active character name.
func (s *Selector) CharacterName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeName
}

// SetCharacter switches to a named character if it exists and returns true on change.
func (s *Selector) SetCharacter(name string) bool {
	if name == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == s.activeName {
		return false
	}
	if _, ok := s.characters[name]; !ok {
		return false
	}
	s.activeName = name
	s.currentFile = s.pickLocked(s.currentMood)
	return true
}

// SetMood updates the current mood and picks a new clip only when the mood changes.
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

// ActiveImage returns the image path currently selected.
func (s *Selector) ActiveImage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentFile
}
