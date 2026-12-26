package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const AppName = "msu2driver"

// Config holds persistent user settings without hardcoded machine-specific paths.
type Config struct {
	Port        string `json:"port,omitempty"`
	BaudRate    int    `json:"baud_rate,omitempty"`
	Template    string `json:"template,omitempty"`
	HWDirection *int   `json:"hw_direction,omitempty"`
	Rotate      int    `json:"rotate,omitempty"` // software rotation: 0, 90, 180, 270
	Interval     string `json:"interval,omitempty"`
	FontPath     string `json:"font_path,omitempty"`
	PetPack      string `json:"pet_pack,omitempty"`
	TouchEnabled *bool  `json:"touch_enabled,omitempty"`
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

// StateDir returns the OS-appropriate runtime state directory (used for daemonless slots & lock).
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

// ConfigPath returns the JSON config file path.
func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads config.json if it exists, otherwise returns defaults.
func Load() (Config, error) {
	cfg := Config{
		BaudRate: 115200,
		Template: "sys-bars",
		Rotate:   0,
		Interval: "40ms",
	}
	p, err := ConfigPath()
	if err != nil {
		return cfg, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", p, err)
	}
	if cfg.BaudRate == 0 {
		cfg.BaudRate = 115200
	}
	if cfg.Template == "" {
		cfg.Template = "sys-bars"
	}
	if cfg.Interval == "" {
		cfg.Interval = "40ms"
	}
	return cfg, nil
}

// Save writes config.json atomically.
func Save(cfg Config) error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ParseInterval parses cfg.Interval with a safe floor.
func (c Config) ParseInterval() time.Duration {
	d, err := time.ParseDuration(c.Interval)
	if err != nil || d < 20*time.Millisecond {
		return 40 * time.Millisecond
	}
	return d
}
