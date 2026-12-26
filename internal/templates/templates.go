package templates

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thezzisu/msu2driver"
	"github.com/thezzisu/msu2driver/internal/config"
	"github.com/thezzisu/msu2driver/internal/layout"
)

// Info describes a discovered template.
type Info struct {
	Name        string `json:"name"`
	Source      string `json:"source"` // builtin | user | file
	Description string `json:"description,omitempty"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Rotate      int    `json:"rotate"`
	Path        string `json:"path,omitempty"`
}

// List returns all built-in and user-override templates.
func List() ([]Info, error) {
	byName := map[string]Info{}
	entries, err := fs.ReadDir(msu2driver.EmbeddedTemplates, "templates")
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
				continue
			}
			raw, err := fs.ReadFile(msu2driver.EmbeddedTemplates, "templates/"+e.Name())
			if err != nil {
				continue
			}
			t, err := layout.Parse(raw)
			if err != nil {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ".yaml")
			byName[name] = Info{
				Name:        name,
				Source:      "builtin",
				Description: t.Description,
				Width:       t.Width,
				Height:      t.Height,
				Rotate:      t.Rotate,
			}
		}
	}
	if udir, err := config.TemplatesDir(); err == nil {
		if uentries, err := os.ReadDir(udir); err == nil {
			for _, e := range uentries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
					continue
				}
				full := filepath.Join(udir, e.Name())
				raw, err := os.ReadFile(full)
				if err != nil {
					continue
				}
				t, err := layout.Parse(raw)
				if err != nil {
					continue
				}
				name := strings.TrimSuffix(e.Name(), ".yaml")
				byName[name] = Info{
					Name:        name,
					Source:      "user",
					Description: t.Description,
					Width:       t.Width,
					Height:      t.Height,
					Rotate:      t.Rotate,
					Path:        full,
				}
			}
		}
	}
	out := make([]Info, 0, len(byName))
	for _, info := range byName {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// LoadRaw resolves a template by file path, user override name, or embedded name.
func LoadRaw(nameOrPath string) ([]byte, string, error) {
	if strings.ContainsAny(nameOrPath, `/\`) || strings.HasSuffix(nameOrPath, ".yaml") || strings.HasSuffix(nameOrPath, ".yml") {
		raw, err := os.ReadFile(nameOrPath)
		if err != nil {
			return nil, "", err
		}
		return raw, "file", nil
	}
	if udir, err := config.TemplatesDir(); err == nil {
		p := filepath.Join(udir, nameOrPath+".yaml")
		if raw, err := os.ReadFile(p); err == nil {
			return raw, "user", nil
		}
	}
	raw, err := fs.ReadFile(msu2driver.EmbeddedTemplates, "templates/"+nameOrPath+".yaml")
	if err != nil {
		return nil, "", fmt.Errorf("template %q not found (run `msu2driver templates list`)", nameOrPath)
	}
	return raw, "builtin", nil
}

// Load parses a template by name or file path.
func Load(nameOrPath string) (*layout.Template, error) {
	raw, _, err := LoadRaw(nameOrPath)
	if err != nil {
		return nil, err
	}
	return layout.Parse(raw)
}

// Export writes an embedded template into the user's config templates directory.
func Export(name string, overwrite bool) (string, error) {
	raw, err := fs.ReadFile(msu2driver.EmbeddedTemplates, "templates/"+name+".yaml")
	if err != nil {
		return "", fmt.Errorf("builtin template %q not found", name)
	}
	dir, err := config.TemplatesDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, name+".yaml")
	if !overwrite {
		if _, err := os.Stat(dst); err == nil {
			return "", fmt.Errorf("%s already exists (pass --force to overwrite)", dst)
		}
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}
