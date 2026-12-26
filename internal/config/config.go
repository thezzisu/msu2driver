package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const AppName = "msu2driver"

// Device holds hardware/runtime settings.
type Device struct {
	Port        string `yaml:"port,omitempty" json:"port,omitempty"`
	BaudRate    int    `yaml:"baud_rate,omitempty" json:"baud_rate,omitempty"`
	HWDirection *int   `yaml:"hw_direction,omitempty" json:"hw_direction,omitempty"`
	Rotate      int    `yaml:"rotate,omitempty" json:"rotate,omitempty"`
	Interval    string `yaml:"interval,omitempty" json:"interval,omitempty"`
	FontPath    string `yaml:"font_path,omitempty" json:"font_path,omitempty"`
}

// Source declares an external command data source (stream NDJSON or poll JSON).
type Source struct {
	Name     string            `yaml:"-" json:"name"`
	Enabled  *bool             `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Mode     string            `yaml:"mode,omitempty" json:"mode,omitempty"` // stream | poll
	Command  []string          `yaml:"command,omitempty" json:"command,omitempty"`
	Cwd      string            `yaml:"cwd,omitempty" json:"cwd,omitempty"`
	Env      map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Interval string            `yaml:"interval,omitempty" json:"interval,omitempty"` // poll interval
	Timeout  string            `yaml:"timeout,omitempty" json:"timeout,omitempty"`   // poll timeout
	TTL      string            `yaml:"ttl,omitempty" json:"ttl,omitempty"`           // expiry duration
	Priority *int              `yaml:"priority,omitempty" json:"priority,omitempty"`
	Origin   string            `yaml:"-" json:"origin,omitempty"`
}

// IsEnabled reports whether the source is enabled (defaults to true).
func (s Source) IsEnabled() bool {
	if s.Enabled == nil {
		return true
	}
	return *s.Enabled
}

// EffectivePriority returns the source merge priority (defaults to 15).
func (s Source) EffectivePriority() int {
	if s.Priority == nil {
		return 15
	}
	return *s.Priority
}

// Character declares a pet character with mood-to-media pools and an optional recommended theme.
type Character struct {
	Name   string              `yaml:"-" json:"name"`
	Theme  string              `yaml:"theme,omitempty" json:"theme,omitempty"`
	Moods  map[string][]string `yaml:"moods,omitempty" json:"moods,omitempty"`
	Origin string              `yaml:"-" json:"origin,omitempty"`
}

// Theme defines a visual color palette for views without coupling to business semantics.
type Theme struct {
	Name       string `yaml:"-" json:"name"`
	Scheme     string `yaml:"scheme,omitempty" json:"scheme,omitempty"` // dark | light
	Background string `yaml:"background,omitempty" json:"background,omitempty"`
	Panel      string `yaml:"panel,omitempty" json:"panel,omitempty"`
	Scrim      string `yaml:"scrim,omitempty" json:"scrim,omitempty"`
	Divider    string `yaml:"divider,omitempty" json:"divider,omitempty"`
	Track      string `yaml:"track,omitempty" json:"track,omitempty"`
	CPULabel   string `yaml:"cpu_label,omitempty" json:"cpu_label,omitempty"`
	CPUBar     string `yaml:"cpu_bar,omitempty" json:"cpu_bar,omitempty"`
	CPUBorder  string `yaml:"cpu_border,omitempty" json:"cpu_border,omitempty"`
	GPULabel   string `yaml:"gpu_label,omitempty" json:"gpu_label,omitempty"`
	GPUBar     string `yaml:"gpu_bar,omitempty" json:"gpu_bar,omitempty"`
	GPUBorder  string `yaml:"gpu_border,omitempty" json:"gpu_border,omitempty"`
	MEMLabel   string `yaml:"mem_label,omitempty" json:"mem_label,omitempty"`
	MEMBar     string `yaml:"mem_bar,omitempty" json:"mem_bar,omitempty"`
	MEMBorder  string `yaml:"mem_border,omitempty" json:"mem_border,omitempty"`
	Origin     string `yaml:"-" json:"origin,omitempty"`
}

// ApplyInto writes theme palette variables into a render data map (without clobbering explicit overrides).
func (t Theme) ApplyInto(dst map[string]any) {
	scheme := t.Scheme
	if scheme != "light" {
		scheme = "dark"
	}
	dst["ThemeName"] = t.Name
	dst["ThemeScheme"] = scheme
	dst["ThemeBg"] = t.Background
	dst["ThemePanel"] = t.Panel
	dst["ThemeScrim"] = t.Scrim
	dst["ThemeDivider"] = t.Divider
	dst["ThemeTrack"] = t.Track
	dst["ThemeCPULabel"] = t.CPULabel
	dst["ThemeCPUBar"] = t.CPUBar
	dst["ThemeCPUBorder"] = t.CPUBorder
	dst["ThemeGPULabel"] = t.GPULabel
	dst["ThemeGPUBar"] = t.GPUBar
	dst["ThemeGPUBorder"] = t.GPUBorder
	dst["ThemeMEMLabel"] = t.MEMLabel
	dst["ThemeMEMBar"] = t.MEMBar
	dst["ThemeMEMBorder"] = t.MEMBorder
}

// BuiltInThemes returns the default dark and light palettes.
func BuiltInThemes() map[string]Theme {
	return map[string]Theme{
		"dark": {
			Name:       "dark",
			Scheme:     "dark",
			Background: "#0b1626",
			Panel:      "#09111e",
			Scrim:      "#09111eb8",
			Divider:    "#334155",
			Track:      "#0b162690",
			CPULabel:   "#5eead4",
			CPUBar:     "#38bdf8",
			CPUBorder:  "#38bdf888",
			GPULabel:   "#f472b6",
			GPUBar:     "#f472b6",
			GPUBorder:  "#f472b688",
			MEMLabel:   "#93c5fd",
			MEMBar:     "#60a5fa",
			MEMBorder:  "#60a5fa88",
			Origin:     "built-in",
		},
		"light": {
			Name:       "light",
			Scheme:     "light",
			Background: "#eef4fb",
			Panel:      "#f7fafe",
			Scrim:      "#eef4fbd8",
			Divider:    "#cbd5e1",
			Track:      "#dce6f2",
			CPULabel:   "#0d9488",
			CPUBar:     "#0284c7",
			CPUBorder:  "#0284c788",
			GPULabel:   "#db2777",
			GPUBar:     "#ec4899",
			GPUBorder:  "#ec489988",
			MEMLabel:   "#1d4ed8",
			MEMBar:     "#3b82f6",
			MEMBorder:  "#3b82f688",
			Origin:     "built-in",
		},
	}
}

// View holds a named YAML layout definition stored verbatim as raw YAML bytes plus its origin.
type View struct {
	Name   string `yaml:"-" json:"name"`
	YAML   []byte `yaml:"-" json:"-"`
	Origin string `yaml:"-" json:"origin,omitempty"`
}

// Config is the merged runtime configuration loaded from config.yml and its imports.
type Config struct {
	Device          Device               `json:"device"`
	ActiveView      string               `json:"active_view,omitempty"`
	ActiveCharacter string               `json:"active_character,omitempty"`
	ActiveTheme     string               `json:"active_theme,omitempty"` // auto | dark | light | <custom>
	Sources         map[string]Source    `json:"sources,omitempty"`
	Characters      map[string]Character `json:"characters,omitempty"`
	Themes          map[string]Theme     `json:"themes,omitempty"`
	Views           map[string]View      `json:"views,omitempty"`
	Files           []string             `json:"files,omitempty"` // load order
}

// ResolveTheme picks the effective theme: explicit override > cfg.ActiveTheme > character.Theme > "dark".
func (c Config) ResolveTheme(override, charName string) Theme {
	name := override
	if name == "" {
		name = c.ActiveTheme
	}
	if name == "" || name == "auto" {
		if ch, ok := c.Characters[charName]; ok && ch.Theme != "" {
			name = ch.Theme
		} else {
			name = "dark"
		}
	}
	if t, ok := c.Themes[name]; ok {
		return t
	}
	builtins := BuiltInThemes()
	if t, ok := builtins[name]; ok {
		return t
	}
	return builtins["dark"]
}

// Default returns a baseline Config with safe defaults.
func Default() Config {
	return Config{
		Device: Device{
			BaudRate: 115200,
			Rotate:   0,
			Interval: "40ms",
		},
		ActiveView:  "sys-bars",
		ActiveTheme: "auto",
		Sources:     map[string]Source{},
		Characters:  map[string]Character{},
		Themes:      BuiltInThemes(),
		Views:       map[string]View{},
	}
}

// ConfigDir returns the OS-appropriate configuration directory.
func ConfigDir() (string, error) {
	if env := os.Getenv("MSU2_CONFIG_DIR"); env != "" {
		return env, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppName), nil
}

// StateDir returns the OS-appropriate runtime state directory (used for slots, lock, pid, logs).
func StateDir() (string, error) {
	if env := os.Getenv("MSU2_STATE_DIR"); env != "" {
		return env, nil
	}
	if runtime.GOOS == "linux" {
		if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
			return filepath.Join(xdg, AppName), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "state", AppName), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppName), nil
}

// TemplatesDir returns the user override templates directory.
func TemplatesDir() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "templates"), nil
}

// SlotsDir returns the daemonless slot mailbox directory.
func SlotsDir() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "slots"), nil
}

// LockPath returns the advisory file lock path guarding direct serial access.
func LockPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "device.lock"), nil
}

// ConfigPath returns the unified YAML config file path.
func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yml"), nil
}

// ParseInterval parses cfg.Device.Interval with a safe floor.
func (c Config) ParseInterval() time.Duration {
	d, err := time.ParseDuration(c.Device.Interval)
	if err != nil || d < 20*time.Millisecond {
		return 40 * time.Millisecond
	}
	return d
}

// raw structs use pointers so omitted fields never overwrite previously merged values.
type rawDevice struct {
	Port        *string `yaml:"port"`
	BaudRate    *int    `yaml:"baud_rate"`
	HWDirection *int    `yaml:"hw_direction"`
	Rotate      *int    `yaml:"rotate"`
	Interval    *string `yaml:"interval"`
	FontPath    *string `yaml:"font_path"`
}

type rawSource struct {
	Enabled  *bool             `yaml:"enabled"`
	Mode     *string           `yaml:"mode"`
	Command  *[]string         `yaml:"command"`
	Cwd      *string           `yaml:"cwd"`
	Env      map[string]string `yaml:"env"`
	Interval *string           `yaml:"interval"`
	Timeout  *string           `yaml:"timeout"`
	TTL      *string           `yaml:"ttl"`
	Priority *int              `yaml:"priority"`
}

type rawCharacter struct {
	Theme *string             `yaml:"theme"`
	Moods map[string][]string `yaml:"moods"`
}

type rawTheme struct {
	Scheme     *string `yaml:"scheme"`
	Background *string `yaml:"background"`
	Panel      *string `yaml:"panel"`
	Scrim      *string `yaml:"scrim"`
	Divider    *string `yaml:"divider"`
	Track      *string `yaml:"track"`
	CPULabel   *string `yaml:"cpu_label"`
	CPUBar     *string `yaml:"cpu_bar"`
	CPUBorder  *string `yaml:"cpu_border"`
	GPULabel   *string `yaml:"gpu_label"`
	GPUBar     *string `yaml:"gpu_bar"`
	GPUBorder  *string `yaml:"gpu_border"`
	MEMLabel   *string `yaml:"mem_label"`
	MEMBar     *string `yaml:"mem_bar"`
	MEMBorder  *string `yaml:"mem_border"`
}

type rawFile struct {
	Device          *rawDevice              `yaml:"device"`
	ActiveView      *string                 `yaml:"active_view"`
	ActiveCharacter *string                 `yaml:"active_character"`
	ActiveTheme     *string                 `yaml:"active_theme"`
	Imports         []string                `yaml:"imports"`
	Sources         map[string]rawSource    `yaml:"sources"`
	Characters      map[string]rawCharacter `yaml:"characters"`
	Themes          map[string]rawTheme     `yaml:"themes"`
	Views           map[string]yaml.Node    `yaml:"views"`
}

var allowedTopKeys = map[string]bool{
	"device":           true,
	"active_view":      true,
	"active_character": true,
	"active_theme":     true,
	"imports":          true,
	"sources":          true,
	"characters":       true,
	"themes":           true,
	"views":            true,
}

// Load reads config.yml (if present) and recursively merges any imports.
func Load() (Config, error) {
	p, err := ConfigPath()
	if err != nil {
		return Default(), nil
	}
	if _, err := os.Stat(p); err != nil {
		if os.IsNotExist(err) {
			// Check fallback config.yaml
			alt := strings.TrimSuffix(p, ".yml") + ".yaml"
			if _, err2 := os.Stat(alt); err2 == nil {
				return LoadFile(alt)
			}
			return Default(), nil
		}
		return Default(), err
	}
	return LoadFile(p)
}

// LoadFile loads a specific YAML config entrypoint with depth-first imports and deterministic merge rules.
func LoadFile(path string) (Config, error) {
	cfg := Default()
	active := map[string]bool{}
	loaded := map[string]bool{}
	if err := loadRecursive(path, &cfg, active, loaded); err != nil {
		return Config{}, err
	}
	if cfg.Device.BaudRate <= 0 {
		cfg.Device.BaudRate = 115200
	}
	if cfg.Device.Interval == "" {
		cfg.Device.Interval = "40ms"
	}
	if cfg.ActiveView == "" {
		cfg.ActiveView = "sys-bars"
	}
	// Validate resolved sources.
	for name, s := range cfg.Sources {
		if !s.IsEnabled() {
			continue
		}
		if s.Mode == "" {
			s.Mode = "poll"
			cfg.Sources[name] = s
		}
		switch s.Mode {
		case "stream", "poll":
		default:
			return Config{}, fmt.Errorf("source %q: invalid mode %q (allowed: stream, poll)", name, s.Mode)
		}
		if len(s.Command) == 0 {
			return Config{}, fmt.Errorf("source %q: command is required", name)
		}
		for _, dur := range []struct{ k, v string }{
			{"interval", s.Interval}, {"timeout", s.Timeout}, {"ttl", s.TTL},
		} {
			if dur.v != "" {
				if _, err := time.ParseDuration(dur.v); err != nil {
					return Config{}, fmt.Errorf("source %q: invalid %s %q: %w", name, dur.k, dur.v, err)
				}
			}
		}
	}
	return cfg, nil
}

func canonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs, nil
	}
	return real, nil
}

func hasGlobMeta(p string) bool {
	return strings.ContainsAny(p, "*?[")
}

func loadRecursive(path string, cfg *Config, active, loaded map[string]bool) error {
	canon, err := canonicalPath(path)
	if err != nil {
		return err
	}
	if active[canon] {
		return fmt.Errorf("config import cycle detected at %s", canon)
	}
	if loaded[canon] {
		return nil
	}
	data, err := os.ReadFile(canon)
	if err != nil {
		return fmt.Errorf("read config %s: %w", canon, err)
	}
	// Validate top-level keys strictly via yaml.Node.
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", canon, err)
	}
	if len(doc.Content) > 0 && doc.Content[0].Kind == yaml.MappingNode {
		m := doc.Content[0]
		for i := 0; i+1 < len(m.Content); i += 2 {
			k := m.Content[i].Value
			if !allowedTopKeys[k] {
				return fmt.Errorf("%s: unknown top-level key %q", canon, k)
			}
		}
	}
	var rf rawFile
	if err := yaml.Unmarshal(data, &rf); err != nil {
		return fmt.Errorf("parse %s: %w", canon, err)
	}

	baseDir := filepath.Dir(canon)
	active[canon] = true
	for _, imp := range rf.Imports {
		pat := imp
		if !filepath.IsAbs(pat) {
			pat = filepath.Join(baseDir, pat)
		}
		if hasGlobMeta(imp) {
			matches, err := filepath.Glob(pat)
			if err != nil {
				delete(active, canon)
				return fmt.Errorf("%s: invalid import glob %q: %w", canon, imp, err)
			}
			sort.Strings(matches)
			for _, m := range matches {
				if err := loadRecursive(m, cfg, active, loaded); err != nil {
					delete(active, canon)
					return err
				}
			}
		} else {
			if _, err := os.Stat(pat); err != nil {
				delete(active, canon)
				return fmt.Errorf("%s: missing import %q", canon, imp)
			}
			if err := loadRecursive(pat, cfg, active, loaded); err != nil {
				delete(active, canon)
				return err
			}
		}
	}
	delete(active, canon)
	loaded[canon] = true
	cfg.Files = append(cfg.Files, canon)

	// Merge this file's own values AFTER its imports so the importing file wins.
	if rf.Device != nil {
		if rf.Device.Port != nil {
			cfg.Device.Port = *rf.Device.Port
		}
		if rf.Device.BaudRate != nil {
			cfg.Device.BaudRate = *rf.Device.BaudRate
		}
		if rf.Device.HWDirection != nil {
			v := *rf.Device.HWDirection
			cfg.Device.HWDirection = &v
		}
		if rf.Device.Rotate != nil {
			cfg.Device.Rotate = *rf.Device.Rotate
		}
		if rf.Device.Interval != nil {
			cfg.Device.Interval = *rf.Device.Interval
		}
		if rf.Device.FontPath != nil {
			cfg.Device.FontPath = resolvePath(baseDir, *rf.Device.FontPath)
		}
	}
	if rf.ActiveView != nil {
		cfg.ActiveView = *rf.ActiveView
	}
	if rf.ActiveCharacter != nil {
		cfg.ActiveCharacter = *rf.ActiveCharacter
	}
	if rf.ActiveTheme != nil {
		cfg.ActiveTheme = *rf.ActiveTheme
	}

	// sources.<name>: field-level shallow merge.
	for name, rs := range rf.Sources {
		cur := cfg.Sources[name]
		cur.Name = name
		if rs.Enabled != nil {
			v := *rs.Enabled
			cur.Enabled = &v
		}
		if rs.Mode != nil {
			cur.Mode = *rs.Mode
		}
		if rs.Command != nil {
			cmd := make([]string, len(*rs.Command))
			for i, tok := range *rs.Command {
				if isExplicitRelative(tok) {
					cmd[i] = filepath.Join(baseDir, tok)
				} else {
					cmd[i] = tok
				}
			}
			cur.Command = cmd
		}
		if rs.Cwd != nil {
			cur.Cwd = resolvePath(baseDir, *rs.Cwd)
		}
		if rs.Env != nil {
			if cur.Env == nil {
				cur.Env = map[string]string{}
			}
			for k, v := range rs.Env {
				cur.Env[k] = v
			}
		}
		if rs.Interval != nil {
			cur.Interval = *rs.Interval
		}
		if rs.Timeout != nil {
			cur.Timeout = *rs.Timeout
		}
		if rs.TTL != nil {
			cur.TTL = *rs.TTL
		}
		if rs.Priority != nil {
			v := *rs.Priority
			cur.Priority = &v
		}
		cur.Origin = canon
		cfg.Sources[name] = cur
	}

	// characters.<name>: per-mood merge; explicit [] clears that mood.
	for name, rc := range rf.Characters {
		cur := cfg.Characters[name]
		cur.Name = name
		if rc.Theme != nil {
			cur.Theme = *rc.Theme
		}
		if cur.Moods == nil {
			cur.Moods = map[string][]string{}
		}
		for mood, files := range rc.Moods {
			resolved := make([]string, 0, len(files))
			for _, f := range files {
				if f == "" {
					continue
				}
				resolved = append(resolved, resolvePath(baseDir, f))
			}
			cur.Moods[mood] = resolved
		}
		cur.Origin = canon
		cfg.Characters[name] = cur
	}

	// themes.<name>: field-level shallow merge.
	for name, rt := range rf.Themes {
		cur := cfg.Themes[name]
		cur.Name = name
		if rt.Scheme != nil {
			cur.Scheme = *rt.Scheme
		}
		if rt.Background != nil {
			cur.Background = *rt.Background
		}
		if rt.Panel != nil {
			cur.Panel = *rt.Panel
		}
		if rt.Scrim != nil {
			cur.Scrim = *rt.Scrim
		}
		if rt.Divider != nil {
			cur.Divider = *rt.Divider
		}
		if rt.Track != nil {
			cur.Track = *rt.Track
		}
		if rt.CPULabel != nil {
			cur.CPULabel = *rt.CPULabel
		}
		if rt.CPUBar != nil {
			cur.CPUBar = *rt.CPUBar
		}
		if rt.CPUBorder != nil {
			cur.CPUBorder = *rt.CPUBorder
		}
		if rt.GPULabel != nil {
			cur.GPULabel = *rt.GPULabel
		}
		if rt.GPUBar != nil {
			cur.GPUBar = *rt.GPUBar
		}
		if rt.GPUBorder != nil {
			cur.GPUBorder = *rt.GPUBorder
		}
		if rt.MEMLabel != nil {
			cur.MEMLabel = *rt.MEMLabel
		}
		if rt.MEMBar != nil {
			cur.MEMBar = *rt.MEMBar
		}
		if rt.MEMBorder != nil {
			cur.MEMBorder = *rt.MEMBorder
		}
		cur.Origin = canon
		cfg.Themes[name] = cur
	}

	// views.<name>: replace whole view definition.
	for name, node := range rf.Views {
		if node.Kind != yaml.MappingNode {
			return fmt.Errorf("%s: view %q must be a mapping", canon, name)
		}
		// Resolve relative image src values against this YAML file's directory.
		resolveViewImageSrcs(&node, baseDir)
		raw, err := yaml.Marshal(&node)
		if err != nil {
			return fmt.Errorf("%s: marshal view %q: %w", canon, name, err)
		}
		cfg.Views[name] = View{
			Name:   name,
			YAML:   raw,
			Origin: canon,
		}
	}

	return nil
}

func isExplicitRelative(tok string) bool {
	return strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") || strings.HasPrefix(tok, ".\\") || strings.HasPrefix(tok, "..\\")
}

func resolvePath(baseDir, p string) string {
	if p == "" || filepath.IsAbs(p) || strings.Contains(p, "{{") {
		return p
	}
	return filepath.Join(baseDir, p)
}

func resolveViewImageSrcs(node *yaml.Node, baseDir string) {
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i].Value
			v := node.Content[i+1]
			if k == "src" && v.Kind == yaml.ScalarNode {
				v.Value = resolvePath(baseDir, v.Value)
			} else {
				resolveViewImageSrcs(v, baseDir)
			}
		}
	case yaml.SequenceNode:
		for _, el := range node.Content {
			resolveViewImageSrcs(el, baseDir)
		}
	}
}
