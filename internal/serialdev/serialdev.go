package serialdev

import "fmt"

const (
	// DefaultVID and DefaultPID match the factory CH32x035 MSU2_MINI USB IDs.
	DefaultVID = 0x1A86
	DefaultPID = 0xFE0C
)

// Device describes a candidate serial port.
type Device struct {
	Port        string `json:"port"`
	VID         uint16 `json:"vid,omitempty"`
	PID         uint16 `json:"pid,omitempty"`
	Serial      string `json:"serial,omitempty"`
	Product     string `json:"product,omitempty"`
	MatchExact  bool   `json:"match_exact"`
	Description string `json:"description,omitempty"`
}

// ResolvePort returns explicitPort if non-empty, otherwise the best detected MSU2_MINI port.
func ResolvePort(explicitPort string) (string, error) {
	if explicitPort != "" {
		return explicitPort, nil
	}
	devs, err := Discover()
	if err != nil {
		return "", err
	}
	for _, d := range devs {
		if d.MatchExact {
			return d.Port, nil
		}
	}
	if len(devs) == 1 {
		return devs[0].Port, nil
	}
	if len(devs) == 0 {
		return "", fmt.Errorf("no MSU2_MINI (%04x:%04x) serial device found; pass --port explicitly or run `msu2driver doctor`", DefaultVID, DefaultPID)
	}
	return "", fmt.Errorf("multiple serial devices found (%d) and none matched %04x:%04x; pass --port explicitly", len(devs), DefaultVID, DefaultPID)
}
