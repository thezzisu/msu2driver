package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var validSlotRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,48}$`)

// Slot represents a daemonless display slot stored atomically in the state dir.
type Slot struct {
	Name      string         `json:"name"`
	Priority  int            `json:"priority"`
	Template  string         `json:"template,omitempty"`
	ImagePath string         `json:"image_path,omitempty"`
	Rotate    *int           `json:"rotate,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
	ExpiresAt *time.Time     `json:"expires_at,omitempty"`
}

// Expired reports whether s has passed its TTL.
func (s Slot) Expired(now time.Time) bool {
	return s.ExpiresAt != nil && now.After(*s.ExpiresAt)
}

func slotPath(dir, name string) (string, error) {
	if !validSlotRe.MatchString(name) {
		return "", fmt.Errorf("invalid slot name %q (use letters, digits, ., _, -)", name)
	}
	return filepath.Join(dir, name+".json"), nil
}

// Put writes a slot atomically.
func Put(dir string, s Slot) error {
	p, err := slotPath(dir, s.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = time.Now().UTC()
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Delete removes a slot file (no error if absent).
func Delete(dir, name string) error {
	p, err := slotPath(dir, name)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// List returns all non-expired slots sorted by priority desc, then UpdatedAt desc.
func List(dir string, includeExpired bool) ([]Slot, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	now := time.Now().UTC()
	var out []Slot
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var s Slot
		if err := json.Unmarshal(raw, &s); err != nil {
			continue
		}
		if s.Name == "" {
			s.Name = strings.TrimSuffix(e.Name(), ".json")
		}
		if !includeExpired && s.Expired(now) {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

// Active returns the highest-priority unexpired slot, if any.
func Active(dir string) (*Slot, error) {
	slots, err := List(dir, false)
	if err != nil || len(slots) == 0 {
		return nil, err
	}
	s := slots[0]
	return &s, nil
}
