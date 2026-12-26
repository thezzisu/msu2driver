//go:build darwin

package serialdev

import (
	"path/filepath"
	"sort"
)

// Discover enumerates macOS USB CDC serial candidates without CGO.
func Discover() ([]Device, error) {
	patterns := []string{"/dev/cu.usbmodem*", "/dev/cu.wchusbserial*"}
	var out []Device
	seen := map[string]bool{}
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		sort.Strings(matches)
		for _, m := range matches {
			if seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, Device{
				Port:        m,
				Description: "usbmodem candidate (verify via MSN handshake)",
			})
		}
	}
	return out, nil
}
