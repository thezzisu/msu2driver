//go:build windows

package serialdev

import (
	"strconv"
	"strings"

	"go.bug.st/serial/enumerator"
)

// Discover uses go.bug.st/serial/enumerator (pure Go on Windows) to locate MSU2_MINI.
func Discover() ([]Device, error) {
	ports, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(ports))
	for _, p := range ports {
		d := Device{
			Port:    p.Name,
			Serial:  p.SerialNumber,
			Product: p.Product,
		}
		if p.IsUSB {
			if v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(p.VID), "0x"), 16, 16); err == nil {
				d.VID = uint16(v)
			}
			if v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(p.PID), "0x"), 16, 16); err == nil {
				d.PID = uint16(v)
			}
			d.MatchExact = d.VID == DefaultVID && d.PID == DefaultPID
		}
		out = append(out, d)
	}
	return out, nil
}
