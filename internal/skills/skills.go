package skills

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/thezzisu/msu2driver"
)

// Skill describes an embedded AI agent skill.
type Skill struct {
	Name        string `json:"name"`
	Dir         string `json:"dir"`
	Description string `json:"description"`
}

// List returns all bundled skills ordered by name.
func List() ([]Skill, error) {
	entries, err := fs.ReadDir(msu2driver.EmbeddedSkills, "skills")
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := fs.ReadFile(msu2driver.EmbeddedSkills, "skills/"+e.Name()+"/SKILL.md")
		if err != nil {
			continue
		}
		name := strings.TrimPrefix(e.Name(), "msu2-")
		out = append(out, Skill{
			Name:        name,
			Dir:         e.Name(),
			Description: parseDescription(string(raw)),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Read returns the SKILL.md content for the named skill (with or without `msu2-` prefix).
func Read(name string) (string, error) {
	candidates := []string{
		"skills/" + name + "/SKILL.md",
		"skills/msu2-" + name + "/SKILL.md",
	}
	for _, p := range candidates {
		raw, err := fs.ReadFile(msu2driver.EmbeddedSkills, p)
		if err == nil {
			return string(raw), nil
		}
	}
	return "", fmt.Errorf("skill %q not found (run `msu2driver skills`)", name)
}

func parseDescription(md string) string {
	lines := strings.Split(md, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		t := strings.TrimSpace(line)
		if t == "---" {
			break
		}
		if strings.HasPrefix(t, "description:") {
			return strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "description:")), `"'`)
		}
	}
	return ""
}
