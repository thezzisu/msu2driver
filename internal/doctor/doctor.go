package doctor

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/thezzisu/msu2driver/internal/config"
	"github.com/thezzisu/msu2driver/internal/font"
	"github.com/thezzisu/msu2driver/internal/msn"
	"github.com/thezzisu/msu2driver/internal/serialdev"
)

// Check describes one diagnostic check result.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | warn | fail
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// Report aggregates all doctor checks.
type Report struct {
	OS      string             `json:"os"`
	Arch    string             `json:"arch"`
	Devices []serialdev.Device `json:"devices,omitempty"`
	Checks  []Check            `json:"checks"`
}

// Run executes host, font, device discovery, permission, and optional handshake diagnostics.
func Run(explicitPort string, baudRate int, probe bool) Report {
	rep := Report{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
	}

	if bf, err := font.Default(); err != nil {
		rep.Checks = append(rep.Checks, Check{Name: "embedded_font", Status: "fail", Detail: err.Error()})
	} else {
		rep.Checks = append(rep.Checks, Check{
			Name:   "embedded_font",
			Status: "ok",
			Detail: fmt.Sprintf("Fusion Pixel 10px M2BF (%d glyphs, height=%d)", len(bf.Glyphs), bf.Height),
		})
	}

	if cfgDir, err := config.ConfigDir(); err == nil {
		rep.Checks = append(rep.Checks, Check{Name: "config_dir", Status: "ok", Detail: cfgDir})
	}
	if stateDir, err := config.StateDir(); err == nil {
		rep.Checks = append(rep.Checks, Check{Name: "state_dir", Status: "ok", Detail: stateDir})
	}

	devs, err := serialdev.Discover()
	if err != nil {
		rep.Checks = append(rep.Checks, Check{Name: "usb_discovery", Status: "fail", Detail: err.Error()})
		return rep
	}
	rep.Devices = devs
	port, err := serialdev.ResolvePort(explicitPort)
	if err != nil {
		hint := "plug in MSU2_MINI (1a86:fe0c) or pass --port"
		if runtime.GOOS == "linux" {
			hint += "; ensure cdc_acm driver is loaded"
		}
		rep.Checks = append(rep.Checks, Check{Name: "device", Status: "fail", Detail: err.Error(), Hint: hint})
		return rep
	}
	rep.Checks = append(rep.Checks, Check{Name: "device", Status: "ok", Detail: port})

	if runtime.GOOS == "linux" {
		if f, err := os.OpenFile(port, os.O_RDWR, 0); err != nil {
			rep.Checks = append(rep.Checks, Check{
				Name:   "permissions",
				Status: "fail",
				Detail: err.Error(),
				Hint:   "add user to dialout (`sudo usermod -aG dialout $USER`) and re-login, or install a udev rule for 1a86:fe0c",
			})
			return rep
		} else {
			_ = f.Close()
			rep.Checks = append(rep.Checks, Check{Name: "permissions", Status: "ok", Detail: port + " readable/writable"})
		}
	}

	if !probe {
		return rep
	}
	cli, err := msn.Open(port, baudRate)
	if err != nil {
		rep.Checks = append(rep.Checks, Check{Name: "handshake", Status: "fail", Detail: err.Error()})
		return rep
	}
	defer cli.Close()
	ver, err := cli.Handshake(1500 * time.Millisecond)
	if err != nil {
		rep.Checks = append(rep.Checks, Check{Name: "handshake", Status: "fail", Detail: err.Error()})
		return rep
	}
	rep.Checks = append(rep.Checks, Check{Name: "handshake", Status: "ok", Detail: fmt.Sprintf("MSN version=%d", ver)})
	if adc, err := cli.ReadADC(9); err == nil {
		rep.Checks = append(rep.Checks, Check{Name: "touch_adc", Status: "ok", Detail: fmt.Sprintf("ch9=%d", adc)})
	}
	return rep
}
