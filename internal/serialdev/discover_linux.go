//go:build linux

package serialdev

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Discover scans /sys/bus/usb/devices for CDC-ACM ports without CGO.
func Discover() ([]Device, error) {
	var out []Device
	matches, _ := filepath.Glob("/sys/class/tty/ttyACM*")
	sort.Strings(matches)
	for _, sysTTY := range matches {
		name := filepath.Base(sysTTY)
		devPath := filepath.Join("/dev", name)
		d := Device{Port: devPath}

		real, err := filepath.EvalSymlinks(filepath.Join(sysTTY, "device"))
		if err == nil {
			// Walk up to find idVendor/idProduct.
			cur := real
			for i := 0; i < 4; i++ {
				vidStr, e1 := readTrim(filepath.Join(cur, "idVendor"))
				pidStr, e2 := readTrim(filepath.Join(cur, "idProduct"))
				if e1 == nil && e2 == nil {
					if v, err := strconv.ParseUint(vidStr, 16, 16); err == nil {
						d.VID = uint16(v)
					}
					if p, err := strconv.ParseUint(pidStr, 16, 16); err == nil {
						d.PID = uint16(p)
					}
					d.Serial, _ = readTrim(filepath.Join(cur, "serial"))
					d.Product, _ = readTrim(filepath.Join(cur, "product"))
					d.MatchExact = d.VID == DefaultVID && d.PID == DefaultPID
					break
				}
				parent := filepath.Dir(cur)
				if parent == cur {
					break
				}
				cur = parent
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func readTrim(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
