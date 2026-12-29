package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/thezzisu/msu2driver/internal/config"
	"github.com/thezzisu/msu2driver/internal/doctor"
	"github.com/thezzisu/msu2driver/internal/font"
	"github.com/thezzisu/msu2driver/internal/layout"
	"github.com/thezzisu/msu2driver/internal/msn"
	"github.com/thezzisu/msu2driver/internal/petpack"
	"github.com/thezzisu/msu2driver/internal/selfupdate"
	"github.com/thezzisu/msu2driver/internal/serialdev"
	"github.com/thezzisu/msu2driver/internal/skills"
	"github.com/thezzisu/msu2driver/internal/sources"
	"github.com/thezzisu/msu2driver/internal/state"
	"github.com/thezzisu/msu2driver/internal/sysmon"
	"github.com/thezzisu/msu2driver/internal/templates"
)

type rootOpts struct {
	port        string
	baudRate    int
	jsonOut     bool
	rotate      int
	rotateSet   bool
	hwDir       int
	hwDirSet    bool
	compress    bool
	versionName string
}

// Execute builds and runs the msu2driver CLI.
func Execute(version string) error {
	opts := &rootOpts{
		baudRate:    115200,
		compress:    true,
		versionName: version,
	}
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		cfg = config.Default()
	}
	if cfg.Device.BaudRate > 0 {
		opts.baudRate = cfg.Device.BaudRate
	}

	root := &cobra.Command{
		Use:           "msu2driver",
		Short:         "Cross-platform CLI driver for MSU2_MINI (160x80) USB displays",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version,
	}
	root.PersistentFlags().StringVar(&opts.port, "port", "", "Serial device path (auto-detected if omitted)")
	root.PersistentFlags().IntVar(&opts.baudRate, "baud", opts.baudRate, "Serial baud rate")
	root.PersistentFlags().BoolVar(&opts.jsonOut, "json", os.Getenv("MSU2_JSON") == "1", "Emit structured JSON output")
	root.PersistentFlags().IntVar(&opts.rotate, "rotate", cfg.Device.Rotate, "Software rotation degrees (0, 90, 180, 270)")
	root.PersistentFlags().IntVar(&opts.hwDir, "hw-dir", 0, "Hardware LCD_State direction (0..7)")
	root.PersistentFlags().BoolVar(&opts.compress, "compress", true, "Use MSN 4-byte page compression")
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		opts.rotateSet = cmd.Flags().Changed("rotate")
		opts.hwDirSet = cmd.Flags().Changed("hw-dir")
		if opts.port == "" && cfg.Device.Port != "" {
			opts.port = cfg.Device.Port
		}
		if !opts.hwDirSet && cfg.Device.HWDirection != nil {
			opts.hwDir = *cfg.Device.HWDirection
			opts.hwDirSet = true
		}
	}

	root.AddCommand(
		newRunCmd(opts, cfg, cfgErr),
		newStopCmd(opts),
		newConfigCmd(opts),
		newPushCmd(opts),
		newRenderCmd(opts),
		newStateCmd(opts),
		newTemplatesCmd(opts),
		newSkillsCmd(opts),
		newDoctorCmd(opts),
		newDebugCmd(opts),
		newUpdateCmd(opts),
	)
	return root.Execute()
}

func (o *rootOpts) rotatePtr() *int {
	if !o.rotateSet {
		return nil
	}
	v := o.rotate
	return &v
}

func emitJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func openDevice(o *rootOpts) (*msn.Client, error) {
	port, err := serialdev.ResolvePort(o.port)
	if err != nil {
		return nil, err
	}
	dev, err := msn.Open(port, o.baudRate)
	if err != nil {
		return nil, err
	}
	if _, err := dev.Handshake(1500 * time.Millisecond); err != nil {
		_ = dev.Close()
		return nil, err
	}
	if o.hwDirSet {
		if err := dev.SetDirection(byte(o.hwDir)); err != nil {
			_ = dev.Close()
			return nil, err
		}
	}
	return dev, nil
}

func parseDataJSON(raw string, path string) (map[string]any, error) {
	out := map[string]any{}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	if raw != "" {
		extra := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &extra); err != nil {
			return nil, fmt.Errorf("parse --data json: %w", err)
		}
		for k, v := range extra {
			out[k] = v
		}
	}
	return out, nil
}

type pidInfo struct {
	PID       int    `json:"pid"`
	StartedAt string `json:"started_at"`
}

func pidFilePath() (string, error) {
	dir, err := config.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "run.pid"), nil
}

func stopFilePath() (string, error) {
	dir, err := config.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "run.stop"), nil
}

func readPIDFile() (pidInfo, bool) {
	p, err := pidFilePath()
	if err != nil {
		return pidInfo{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return pidInfo{}, false
	}
	var info pidInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.PID <= 0 {
		return pidInfo{}, false
	}
	return info, true
}

func writePIDFile() error {
	p, err := pidFilePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, _ := json.Marshal(pidInfo{PID: os.Getpid(), StartedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	return os.WriteFile(p, raw, 0o644)
}

func clearRunMarkers() {
	if p, err := pidFilePath(); err == nil {
		_ = os.Remove(p)
	}
	if s, err := stopFilePath(); err == nil {
		_ = os.Remove(s)
	}
}

func stopExistingRun(timeout time.Duration) (bool, int) {
	info, ok := readPIDFile()
	if !ok || info.PID == os.Getpid() || !processAlive(info.PID) {
		if sp, err := stopFilePath(); err == nil {
			_ = os.Remove(sp)
		}
		return false, 0
	}
	if sp, err := stopFilePath(); err == nil {
		_ = os.MkdirAll(filepath.Dir(sp), 0o755)
		_ = os.WriteFile(sp, []byte("stop\n"), 0o644)
	}
	signalTerm(info.PID)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(info.PID) {
			return true, info.PID
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false, info.PID
}

func loadViewTemplate(cfg config.Config, name string) (*layout.Template, error) {
	if v, ok := cfg.Views[name]; ok {
		return layout.Parse(v.YAML)
	}
	return templates.Load(name)
}

func newRunCmd(opts *rootOpts, cfg config.Config, cfgErr error) *cobra.Command {
	var tmplName string
	var interval time.Duration
	var once bool
	var dataJSON string
	var dataFile string
	var daemon bool
	var noReplace bool
	var configFile string
	var charOverride string
	var themeOverride string

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Render a view continuously while supervising YAML sources and state slots",
		RunE: func(cmd *cobra.Command, args []string) error {
			if configFile != "" {
				loaded, err := config.LoadFile(configFile)
				if err != nil {
					return err
				}
				cfg = loaded
				cfgErr = nil
				if !cmd.Flags().Changed("template") && !cmd.Flags().Changed("view") {
					tmplName = cfg.ActiveView
				}
				if !cmd.Flags().Changed("interval") {
					interval = cfg.ParseInterval()
				}
				if !opts.rotateSet {
					opts.rotate = cfg.Device.Rotate
				}
				if opts.port == "" && cfg.Device.Port != "" {
					opts.port = cfg.Device.Port
				}
			} else if cfgErr != nil {
				return cfgErr
			}

			if daemon {
				stateDir, err := config.StateDir()
				if err != nil {
					return err
				}
				if err := os.MkdirAll(stateDir, 0o755); err != nil {
					return err
				}
				logPath := filepath.Join(stateDir, "run.log")
				lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
				if err != nil {
					return err
				}
				defer lf.Close()
				exe, err := os.Executable()
				if err != nil {
					return err
				}
				childArgs := make([]string, 0, len(os.Args))
				for _, a := range os.Args[1:] {
					if a == "-d" || a == "--daemon" || a == "--daemon=true" {
						continue
					}
					childArgs = append(childArgs, a)
				}
				c := exec.Command(exe, childArgs...)
				c.Stdout = lf
				c.Stderr = lf
				detachCmd(c)
				if err := c.Start(); err != nil {
					return err
				}
				if opts.jsonOut {
					return emitJSON(map[string]any{"pid": c.Process.Pid, "log": logPath})
				}
				fmt.Printf("started msu2driver run in background (pid=%d, log=%s)\n", c.Process.Pid, logPath)
				return nil
			}

			// Replace any previously running instance unless --no-replace was explicitly requested.
			if !noReplace {
				if stopped, oldPID := stopExistingRun(2500 * time.Millisecond); stopped && !opts.jsonOut {
					fmt.Printf("stopped previous msu2driver run (pid=%d)\n", oldPID)
				}
			}

			lockPath, err := config.LockPath()
			if err != nil {
				return err
			}
			var lock *state.FileLock
			if !noReplace {
				deadline := time.Now().Add(2500 * time.Millisecond)
				for {
					lock, err = state.TryAcquireLock(lockPath)
					if err == nil && lock != nil {
						break
					}
					if time.Now().After(deadline) {
						return fmt.Errorf("could not acquire device lock (another instance may still be running)")
					}
					time.Sleep(50 * time.Millisecond)
				}
			} else {
				lock, err = state.AcquireLock(lockPath)
				if err != nil {
					return err
				}
			}
			defer lock.Release()

			if err := writePIDFile(); err != nil {
				return err
			}
			stopPath, _ := stopFilePath()
			if stopPath != "" {
				_ = os.Remove(stopPath)
			}
			defer clearRunMarkers()

			dev, err := openDevice(opts)
			if err != nil {
				return err
			}
			defer func() {
				if dev != nil {
					_ = dev.Close()
				}
			}()

			bf, err := font.Default()
			if err != nil {
				return err
			}

			var petSel *petpack.Selector
			if len(cfg.Characters) > 0 {
				initChar := cfg.ActiveCharacter
				if charOverride != "" {
					initChar = charOverride
				}
				petSel = petpack.NewSelector(cfg.Characters, initChar, nil)
				if !opts.jsonOut {
					initTheme := cfg.ResolveTheme(themeOverride, petSel.CharacterName())
					fmt.Printf("loaded %d character(s) (active=%s, theme=%s/%s)\n", len(cfg.Characters), petSel.CharacterName(), initTheme.Name, initTheme.Scheme)
				}
			}

			collector := sysmon.New(40)
			slotsDir, _ := config.SlotsDir()
			extraBase, err := parseDataJSON(dataJSON, dataFile)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			activeCharName := cfg.ActiveCharacter
			if petSel != nil {
				activeCharName = petSel.CharacterName()
			}
			initTheme := cfg.ResolveTheme(themeOverride, activeCharName)
			initCtx := sources.ContextInfo{
				Theme:     initTheme.Name,
				Scheme:    initTheme.Scheme,
				View:      tmplName,
				Character: activeCharName,
			}

			srcMgr := sources.New(func(format string, args ...any) {
				fmt.Fprintf(os.Stderr, format+"\n", args...)
			})
			if !once && len(cfg.Sources) > 0 {
				srcMgr.StartWithContext(ctx, cfg.Sources, initCtx)
				defer srcMgr.Stop()
			}

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
			defer signal.Stop(sigCh)

			const sceneSlideDur = 550 * time.Millisecond
			var lastFrame []byte
			var lastSceneKey string
			var prevSceneImg *image.RGBA
			var slideFromImg *image.RGBA
			var slideStart time.Time

			renderOnce := func(force bool) (int, time.Duration, string, error) {
				now := time.Now()
				metrics := collector.Snapshot()
				metrics["NowMs"] = now.UnixMilli()
				for k, v := range extraBase {
					metrics[k] = v
				}
				srcMgr.MergeInto(now, metrics)

				activeTmpl := tmplName
				rotOverride := opts.rotatePtr()

				sendImg := func(img image.Image, src string) (int, time.Duration, string, error) {
					rgb565 := msn.ImageToRGB565(img, msn.PanelWidth, msn.PanelHeight)
					if !force && bytes.Equal(rgb565, lastFrame) {
						return 0, 0, src, nil
					}
					n, dt, err := dev.WriteImage(img, opts.compress)
					if err == nil {
						lastFrame = rgb565
					}
					return n, dt, src, err
				}

				if slotsDir != "" {
					if activeSlots, _ := state.List(slotsDir, false); len(activeSlots) > 0 {
						// Merge slot Data from lowest priority to highest so one-shot pushes override sources.
						for i := len(activeSlots) - 1; i >= 0; i-- {
							s := activeSlots[i]
							for k, v := range s.Data {
								metrics[k] = v
							}
						}
						top := activeSlots[0]
						if top.ImagePath != "" {
							im, err := layout.LoadImageFile(top.ImagePath)
							if err == nil {
								deg := opts.rotate
								if top.Rotate != nil {
									deg = *top.Rotate
								}
								rot := msn.RotateImage(im, deg)
								fit := layout.FitCover(rot, msn.PanelWidth, msn.PanelHeight)
								return sendImg(fit, "slot:"+top.Name+":image")
							}
						}
						if top.Template != "" {
							activeTmpl = top.Template
						}
						if top.Rotate != nil && !opts.rotateSet {
							rotOverride = top.Rotate
						}
					}
				}

				if petSel != nil {
					if ch, ok := metrics["PetCharacter"].(string); ok {
						if petSel.SetCharacter(ch) && !opts.jsonOut {
							fmt.Printf("pet character -> %s\n", ch)
						}
					}
					if mood, ok := metrics["PetMood"].(string); ok {
						if petSel.SetMood(mood) && !opts.jsonOut {
							fmt.Printf("pet mood -> %s (%s)\n", mood, filepath.Base(petSel.ActiveImage()))
						}
					} else {
						petSel.SetMood("idle")
					}
					if imgPath := petSel.ActiveImage(); imgPath != "" {
						if _, explicit := metrics["PetImage"]; !explicit {
							metrics["PetImage"] = imgPath
						}
					}
				}

				curChar := activeCharName
				if petSel != nil {
					curChar = petSel.CharacterName()
				}
				curThemeReq := themeOverride
				if pt, ok := metrics["PetTheme"].(string); ok && pt != "" {
					curThemeReq = pt
				}
				curTheme := cfg.ResolveTheme(curThemeReq, curChar)
				curTheme.ApplyInto(metrics)
				srcMgr.UpdateContext(sources.ContextInfo{
					Theme:     curTheme.Name,
					Scheme:    curTheme.Scheme,
					View:      activeTmpl,
					Character: curChar,
				})

				t, err := loadViewTemplate(cfg, activeTmpl)
				if err != nil {
					return 0, 0, activeTmpl, err
				}

				sceneKey := activeTmpl + "|" + curTheme.Name + "|" + curChar
				if lastSceneKey != "" && sceneKey != lastSceneKey && prevSceneImg != nil {
					slideFromImg = prevSceneImg
					slideStart = now
				}
				lastSceneKey = sceneKey

				savedAlert := metrics["Alert"]
				inSlide := slideFromImg != nil && now.Sub(slideStart) < sceneSlideDur
				if inSlide {
					metrics["DisableImageFade"] = true
				}
				metrics["Alert"] = nil
				baseCanvas, err := t.Render(metrics, bf, rotOverride, false)
				if err != nil {
					return 0, 0, activeTmpl, err
				}
				metrics["Alert"] = savedAlert
				delete(metrics, "DisableImageFade")

				outCanvas := baseCanvas
				if inSlide {
					if slideFromImg.Bounds() == baseCanvas.Bounds() {
						et := layout.EaseInOut(float64(now.Sub(slideStart)) / float64(sceneSlideDur))
						outCanvas = layout.SlideLeft(slideFromImg, baseCanvas, et)
					} else {
						slideFromImg = nil
					}
				} else if slideFromImg != nil {
					slideFromImg = nil
				}
				prevSceneImg = baseCanvas

				deg := t.Rotate
				if rotOverride != nil {
					deg = *rotOverride
				}
				if deg == 0 && (t.Width == msn.PanelHeight && t.Height == msn.PanelWidth) {
					deg = 90
				}
				panel := layout.FitCover(msn.RotateImage(outCanvas, deg), msn.PanelWidth, msn.PanelHeight)
				layout.OverlayEdgeAlert(panel, metrics, "Alert", 2)
				return sendImg(panel, activeTmpl)
			}

			if once {
				time.Sleep(150 * time.Millisecond)
				n, dt, src, err := renderOnce(true)
				if err != nil {
					return err
				}
				if opts.jsonOut {
					return emitJSON(map[string]any{"source": src, "bytes": n, "duration_ms": dt.Milliseconds()})
				}
				fmt.Printf("sent %s (%dB in %s)\n", src, n, dt.Round(time.Millisecond))
				return nil
			}

			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			// Brief head start lets CPU sampler prime and fast poll sources (e.g. daylight) settle before frame 0.
			time.Sleep(220 * time.Millisecond)
			if n, dt, src, err := renderOnce(true); err == nil && !opts.jsonOut {
				fmt.Printf("running on %s (view=%s, first frame %dB in %s)\n", dev.Port(), src, n, dt.Round(time.Millisecond))
			} else if err != nil {
				return err
			}

			backoff := 1500 * time.Millisecond
			var lastStopCheck time.Time
			for {
				select {
				case <-sigCh:
					cancel()
					return nil
				case <-ticker.C:
					now := time.Now()
					if stopPath != "" && now.Sub(lastStopCheck) >= 100*time.Millisecond {
						lastStopCheck = now
						if _, err := os.Stat(stopPath); err == nil {
							return nil
						}
					}
					if dev == nil {
						nd, err := openDevice(opts)
						if err != nil {
							fmt.Fprintf(os.Stderr, "reconnect failed (%v); retrying in %s\n", err, backoff)
							time.Sleep(backoff)
							if backoff < 5*time.Second {
								backoff += time.Second
							}
							continue
						}
						dev = nd
						lastFrame = nil
						backoff = 1500 * time.Millisecond
						fmt.Fprintf(os.Stderr, "reconnected on %s\n", dev.Port())
					}
					if _, _, _, err := renderOnce(false); err != nil {
						fmt.Fprintf(os.Stderr, "frame error (%v); closing and cooling down %s...\n", err, backoff)
						_ = dev.Close()
						dev = nil
						lastFrame = nil
						time.Sleep(backoff)
					}
				}
			}
		},
	}
	cmd.Flags().StringVarP(&tmplName, "view", "t", cfg.ActiveView, "View/template name or YAML path")
	cmd.Flags().StringVar(&tmplName, "template", cfg.ActiveView, "Alias for --view")
	cmd.Flags().StringVar(&charOverride, "character", "", "Override active_character from config.yml")
	cmd.Flags().StringVar(&themeOverride, "theme", "", "Override active_theme (auto, dark, light, or custom)")
	cmd.Flags().StringVar(&configFile, "config", "", "Path to unified config.yml entrypoint")
	cmd.Flags().DurationVar(&interval, "interval", cfg.ParseInterval(), "Refresh interval")
	cmd.Flags().BoolVar(&once, "once", false, "Render and send a single frame then exit")
	cmd.Flags().BoolVarP(&daemon, "daemon", "d", false, "Run detached in the background (logs to state/run.log)")
	cmd.Flags().BoolVar(&noReplace, "no-replace", false, "Fail if another instance holds the device lock instead of replacing it")
	cmd.Flags().StringVar(&dataJSON, "data", "", "Extra JSON data merged into view context")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "JSON file merged into view context")
	return cmd
}

func newStopCmd(opts *rootOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Gracefully stop the running msu2driver instance and its sources",
		RunE: func(cmd *cobra.Command, args []string) error {
			stopped, pid := stopExistingRun(3 * time.Second)
			if opts.jsonOut {
				return emitJSON(map[string]any{"stopped": stopped, "pid": pid})
			}
			if pid == 0 {
				fmt.Println("no running msu2driver instance found")
				return nil
			}
			if stopped {
				fmt.Printf("stopped msu2driver (pid=%d)\n", pid)
				return nil
			}
			return fmt.Errorf("timed out waiting for msu2driver (pid=%d) to exit", pid)
		},
	}
}

func newConfigCmd(opts *rootOpts) *cobra.Command {
	var cfgPath string
	load := func() (config.Config, error) {
		if cfgPath != "" {
			return config.LoadFile(cfgPath)
		}
		return config.Load()
	}
	cc := &cobra.Command{
		Use:   "config",
		Short: "Inspect and validate unified YAML configuration",
	}
	cc.PersistentFlags().StringVar(&cfgPath, "config", "", "Path to config.yml entrypoint")
	cc.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Validate config.yml and all imported YAML files",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := load()
			if err != nil {
				return err
			}
			for name, v := range cfg.Views {
				if _, err := layout.Parse(v.YAML); err != nil {
					return fmt.Errorf("view %q (%s): %w", name, v.Origin, err)
				}
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{
					"valid":      true,
					"files":      cfg.Files,
					"sources":    len(cfg.Sources),
					"characters": len(cfg.Characters),
					"views":      len(cfg.Views),
				})
			}
			fmt.Printf("valid (%d file(s), %d source(s), %d character(s), %d view(s))\n",
				len(cfg.Files), len(cfg.Sources), len(cfg.Characters), len(cfg.Views))
			for _, f := range cfg.Files {
				fmt.Printf("  - %s\n", f)
			}
			return nil
		},
	})
	cc.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print merged configuration and provenance",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := load()
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(cfg)
			}
			fmt.Printf("active_view: %s\nactive_character: %s\nactive_theme: %s\ndevice: baud=%d rotate=%d interval=%s\n",
				cfg.ActiveView, cfg.ActiveCharacter, cfg.ActiveTheme, cfg.Device.BaudRate, cfg.Device.Rotate, cfg.Device.Interval)
			names := make([]string, 0, len(cfg.Sources))
			for k := range cfg.Sources {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				s := cfg.Sources[k]
				fmt.Printf("  source %-12s mode=%-6s enabled=%v pri=%d ttl=%s (%s)\n",
					k, s.Mode, s.IsEnabled(), s.EffectivePriority(), s.TTL, s.Origin)
			}
			cnames := make([]string, 0, len(cfg.Characters))
			for k := range cfg.Characters {
				cnames = append(cnames, k)
			}
			sort.Strings(cnames)
			for _, k := range cnames {
				fmt.Printf("  char   %-12s moods=%d (%s)\n", k, len(cfg.Characters[k].Moods), cfg.Characters[k].Origin)
			}
			vnames := make([]string, 0, len(cfg.Views))
			for k := range cfg.Views {
				vnames = append(vnames, k)
			}
			sort.Strings(vnames)
			for _, k := range vnames {
				fmt.Printf("  view   %-12s (%s)\n", k, cfg.Views[k].Origin)
			}
			return nil
		},
	})
	return cc
}

func newPushCmd(opts *rootOpts) *cobra.Command {
	var imagePath string
	var gifPath string
	var tmplName string
	var dataJSON string
	var dataFile string
	var loop bool
	var slotName string
	var ttl time.Duration
	var priority int

	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push an image, GIF animation, or rendered template to the screen (daemonless-safe)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if slotName != "" && gifPath == "" {
				// Daemonless slot update: write atomically, then push directly if no runner holds the lock.
				slotsDir, err := config.SlotsDir()
				if err != nil {
					return err
				}
				data, err := parseDataJSON(dataJSON, dataFile)
				if err != nil {
					return err
				}
				var exp *time.Time
				if ttl > 0 {
					t := time.Now().UTC().Add(ttl)
					exp = &t
				}
				absImg := imagePath
				if absImg != "" {
					if a, err := filepath.Abs(absImg); err == nil {
						absImg = a
					}
				}
				slot := state.Slot{
					Name:      slotName,
					Priority:  priority,
					Template:  tmplName,
					ImagePath: absImg,
					Rotate:    opts.rotatePtr(),
					Data:      data,
					UpdatedAt: time.Now().UTC(),
					ExpiresAt: exp,
				}
				if err := state.Put(slotsDir, slot); err != nil {
					return err
				}
				lockPath, _ := config.LockPath()
				pushed := false
				if lock, err := state.TryAcquireLock(lockPath); err == nil && lock != nil {
					defer lock.Release()
					if err := pushImmediate(opts, imagePath, tmplName, data, true); err != nil {
						return err
					}
					pushed = true
				}
				if opts.jsonOut {
					return emitJSON(map[string]any{"slot": slot, "pushed": pushed})
				}
				fmt.Printf("updated slot %q (pushed=%v)\n", slotName, pushed)
				return nil
			}

			lockPath, err := config.LockPath()
			if err != nil {
				return err
			}
			lock, err := state.AcquireLock(lockPath)
			if err != nil {
				return err
			}
			defer lock.Release()

			if gifPath != "" {
				return pushGIF(opts, gifPath, loop)
			}
			data, err := parseDataJSON(dataJSON, dataFile)
			if err != nil {
				return err
			}
			return pushImmediate(opts, imagePath, tmplName, data, false)
		},
	}
	cmd.Flags().StringVar(&imagePath, "image", "", "PNG/JPG/GIF image path")
	cmd.Flags().StringVar(&gifPath, "gif", "", "Animated GIF path to stream frame-by-frame")
	cmd.Flags().StringVarP(&tmplName, "template", "t", "", "Template name or YAML path")
	cmd.Flags().StringVar(&dataJSON, "data", "", "JSON object string for template rendering")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "JSON file path for template rendering")
	cmd.Flags().BoolVar(&loop, "loop", false, "Loop animated GIF until Ctrl+C")
	cmd.Flags().StringVar(&slotName, "slot", "", "Write through daemonless slot mailbox instead of waiting for lock")
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "Slot expiration TTL (e.g. 30s, 5m)")
	cmd.Flags().IntVar(&priority, "priority", 10, "Slot priority when multiple slots are active")
	return cmd
}

func pushImmediate(opts *rootOpts, imagePath, tmplName string, data map[string]any, quiet bool) error {
	var img image.Image
	if imagePath != "" {
		im, err := layout.LoadImageFile(imagePath)
		if err != nil {
			return err
		}
		rot := msn.RotateImage(im, opts.rotate)
		img = layout.FitCover(rot, msn.PanelWidth, msn.PanelHeight)
	} else if tmplName != "" {
		t, err := templates.Load(tmplName)
		if err != nil {
			return err
		}
		collector := sysmon.New(10)
		m := collector.Snapshot()
		for k, v := range data {
			m[k] = v
		}
		img, err = t.Render(m, nil, opts.rotatePtr(), true)
		if err != nil {
			return err
		}
	} else {
		return fmt.Errorf("specify --image, --gif, or --template")
	}
	dev, err := openDevice(opts)
	if err != nil {
		return err
	}
	defer dev.Close()
	n, dt, err := dev.WriteImage(img, opts.compress)
	if err != nil {
		return err
	}
	if quiet {
		return nil
	}
	if opts.jsonOut {
		return emitJSON(map[string]any{"port": dev.Port(), "bytes": n, "duration_ms": dt.Milliseconds()})
	}
	fmt.Printf("sent %dB to %s in %s\n", n, dev.Port(), dt.Round(time.Millisecond))
	return nil
}

func pushGIF(opts *rootOpts, path string, loop bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		return err
	}
	if len(g.Image) == 0 {
		return fmt.Errorf("gif has no frames")
	}
	// Composite frames properly.
	bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	canvas := image.NewRGBA(bounds)
	frames := make([]image.Image, 0, len(g.Image))
	delays := make([]time.Duration, 0, len(g.Image))
	for i, src := range g.Image {
		draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
		snap := image.NewRGBA(bounds)
		draw.Draw(snap, bounds, canvas, image.Point{}, draw.Src)
		rot := msn.RotateImage(snap, opts.rotate)
		frames = append(frames, layout.FitCover(rot, msn.PanelWidth, msn.PanelHeight))
		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 0 {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		delays = append(delays, d)
	}

	dev, err := openDevice(opts)
	if err != nil {
		return err
	}
	defer dev.Close()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	for {
		for i, fr := range frames {
			select {
			case <-sigCh:
				return nil
			default:
			}
			_, dt, err := dev.WriteImage(fr, opts.compress)
			if err != nil {
				return err
			}
			if rem := delays[i] - dt; rem > 0 {
				time.Sleep(rem)
			}
		}
		if !loop {
			return nil
		}
	}
}

func newRenderCmd(opts *rootOpts) *cobra.Command {
	var tmplName string
	var outPath string
	var dataJSON string
	var dataFile string
	var applyRotate bool

	cmd := &cobra.Command{
		Use:   "render",
		Short: "Render a template offline to a PNG file for previewing",
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := templates.Load(tmplName)
			if err != nil {
				return err
			}
			collector := sysmon.New(24)
			time.Sleep(120 * time.Millisecond)
			data := collector.Snapshot()
			extra, err := parseDataJSON(dataJSON, dataFile)
			if err != nil {
				return err
			}
			for k, v := range extra {
				data[k] = v
			}
			img, err := t.Render(data, nil, opts.rotatePtr(), applyRotate)
			if err != nil {
				return err
			}
			f, err := os.Create(outPath)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := png.Encode(f, img); err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"output": outPath, "width": img.Bounds().Dx(), "height": img.Bounds().Dy()})
			}
			fmt.Printf("rendered %s (%dx%d)\n", outPath, img.Bounds().Dx(), img.Bounds().Dy())
			return nil
		},
	}
	cmd.Flags().StringVarP(&tmplName, "template", "t", "sys-bars", "Template name or YAML path")
	cmd.Flags().StringVarP(&outPath, "out", "o", "preview.png", "Output PNG path")
	cmd.Flags().StringVar(&dataJSON, "data", "", "JSON object string merged into data")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "JSON file path merged into data")
	cmd.Flags().BoolVar(&applyRotate, "apply-rotate", false, "Apply panel rotation (outputs 160x80)")
	return cmd
}

func newStateCmd(opts *rootOpts) *cobra.Command {
	stateCmd := &cobra.Command{
		Use:   "state",
		Short: "Manage daemonless display slots (for agents and external scripts)",
	}
	var tmplName, imagePath, dataJSON, dataFile string
	var ttl time.Duration
	var priority int

	setCmd := &cobra.Command{
		Use:   "set <slot>",
		Short: "Set or update a display slot atomically",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.SlotsDir()
			if err != nil {
				return err
			}
			data, err := parseDataJSON(dataJSON, dataFile)
			if err != nil {
				return err
			}
			var exp *time.Time
			if ttl > 0 {
				t := time.Now().UTC().Add(ttl)
				exp = &t
			}
			absImg := imagePath
			if absImg != "" {
				if a, err := filepath.Abs(absImg); err == nil {
					absImg = a
				}
			}
			s := state.Slot{
				Name:      args[0],
				Priority:  priority,
				Template:  tmplName,
				ImagePath: absImg,
				Rotate:    opts.rotatePtr(),
				Data:      data,
				ExpiresAt: exp,
			}
			if err := state.Put(dir, s); err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(s)
			}
			fmt.Printf("slot %q saved\n", s.Name)
			return nil
		},
	}
	setCmd.Flags().StringVarP(&tmplName, "template", "t", "", "Template name or path")
	setCmd.Flags().StringVar(&imagePath, "image", "", "Image path to show for this slot")
	setCmd.Flags().StringVar(&dataJSON, "data", "", "JSON object string")
	setCmd.Flags().StringVar(&dataFile, "data-file", "", "JSON file path")
	setCmd.Flags().DurationVar(&ttl, "ttl", 0, "Slot TTL (e.g. 30s, 5m)")
	setCmd.Flags().IntVar(&priority, "priority", 10, "Slot priority")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List active daemonless slots",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.SlotsDir()
			if err != nil {
				return err
			}
			slots, err := state.List(dir, false)
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(slots)
			}
			if len(slots) == 0 {
				fmt.Println("no active slots")
				return nil
			}
			for _, s := range slots {
				exp := "never"
				if s.ExpiresAt != nil {
					exp = time.Until(*s.ExpiresAt).Round(time.Second).String()
				}
				fmt.Printf("  %-14s pri=%-3d tmpl=%-14s ttl=%s\n", s.Name, s.Priority, s.Template, exp)
			}
			return nil
		},
	}

	clearCmd := &cobra.Command{
		Use:   "clear <slot>",
		Short: "Remove a slot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.SlotsDir()
			if err != nil {
				return err
			}
			if err := state.Delete(dir, args[0]); err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"cleared": args[0]})
			}
			fmt.Printf("slot %q cleared\n", args[0])
			return nil
		},
	}

	stateCmd.AddCommand(setCmd, listCmd, clearCmd)
	return stateCmd
}

func newTemplatesCmd(opts *rootOpts) *cobra.Command {
	tc := &cobra.Command{
		Use:   "templates",
		Short: "List, inspect, export, and validate layout templates",
	}
	tc.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List built-in and user templates",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := templates.List()
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(list)
			}
			for _, t := range list {
				fmt.Printf("  %-16s %-7s %dx%d  %s\n", t.Name, t.Source, t.Width, t.Height, t.Description)
			}
			return nil
		},
	})
	tc.AddCommand(&cobra.Command{
		Use:   "show <name-or-path>",
		Short: "Print template YAML source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, _, err := templates.LoadRaw(args[0])
			if err != nil {
				return err
			}
			fmt.Print(string(raw))
			return nil
		},
	})
	tc.AddCommand(&cobra.Command{
		Use:   "validate <name-or-path>",
		Short: "Validate template YAML syntax and widget schema",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := templates.Load(args[0])
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"valid": true, "name": t.Name, "width": t.Width, "height": t.Height})
			}
			fmt.Printf("valid: %s (%dx%d)\n", t.Name, t.Width, t.Height)
			return nil
		},
	})
	var force bool
	exp := &cobra.Command{
		Use:   "export <name>",
		Short: "Export a built-in template to your config directory for customization",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dst, err := templates.Export(args[0], force)
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"exported": dst})
			}
			fmt.Printf("exported to %s\n", dst)
			return nil
		},
	}
	exp.Flags().BoolVar(&force, "force", false, "Overwrite existing file")
	tc.AddCommand(exp)
	return tc
}

func newSkillsCmd(opts *rootOpts) *cobra.Command {
	sc := &cobra.Command{
		Use:   "skills",
		Short: "List or read bundled AI agent skills",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := skills.List()
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(list)
			}
			for _, s := range list {
				fmt.Printf("  %-12s %s\n", s.Name, s.Description)
			}
			return nil
		},
	}
	sc.AddCommand(&cobra.Command{
		Use:   "read <name>",
		Short: "Print SKILL.md for a bundled skill",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			txt, err := skills.Read(args[0])
			if err != nil {
				return err
			}
			fmt.Print(txt)
			return nil
		},
	})
	return sc
}

func newDoctorCmd(opts *rootOpts) *cobra.Command {
	var noProbe bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose USB detection, permissions, font, and device handshake",
		RunE: func(cmd *cobra.Command, args []string) error {
			rep := doctor.Run(opts.port, opts.baudRate, !noProbe)
			if opts.jsonOut {
				return emitJSON(rep)
			}
			fmt.Printf("Platform: %s/%s\n", rep.OS, rep.Arch)
			for _, c := range rep.Checks {
				sym := "✓"
				if c.Status == "warn" {
					sym = "⚠"
				} else if c.Status == "fail" {
					sym = "✗"
				}
				fmt.Printf("  %s %-15s %s\n", sym, c.Name, c.Detail)
				if c.Hint != "" {
					fmt.Printf("    hint: %s\n", c.Hint)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&noProbe, "no-probe", false, "Skip opening serial port for MSN handshake")
	return cmd
}

func newDebugCmd(opts *rootOpts) *cobra.Command {
	dbg := &cobra.Command{
		Use:   "debug",
		Short: "Low-level hardware debugging commands",
	}
	dbg.AddCommand(&cobra.Command{
		Use:   "probe",
		Short: "Handshake, read SFR table, and read touch ADC",
		RunE: func(cmd *cobra.Command, args []string) error {
			dev, err := openDevice(opts)
			if err != nil {
				return err
			}
			defer dev.Close()
			entries, err := dev.ReadSFRTable(0x0100, 256)
			if err != nil {
				return err
			}
			sfrMap := map[string]any{}
			for _, e := range entries {
				v, _ := dev.ReadSFRValue(e)
				sfrMap[e.Name] = v
			}
			adc, _ := dev.ReadADC(9)
			out := map[string]any{
				"port":        dev.Port(),
				"msn_version": dev.Version,
				"sfr":         sfrMap,
				"touch_adc":   adc,
			}
			if opts.jsonOut {
				return emitJSON(out)
			}
			fmt.Printf("Port: %s (MSN version=%d)\n", dev.Port(), dev.Version)
			for k, v := range sfrMap {
				fmt.Printf("  %s: %v\n", k, v)
			}
			fmt.Printf("  touch_adc(ch9): %d\n", adc)
			return nil
		},
	})
	dbg.AddCommand(&cobra.Command{
		Use:   "fill <hex-color>",
		Short: "Fill entire panel with a solid RGB color (e.g. ff0000)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := layout.ParseColor(args[0])
			if err != nil {
				return err
			}
			c565 := msn.RGBTo565(c.R, c.G, c.B)
			dev, err := openDevice(opts)
			if err != nil {
				return err
			}
			defer dev.Close()
			if err := dev.FillColor(0, 0, msn.PanelWidth, msn.PanelHeight, c565); err != nil {
				return err
			}
			fmt.Printf("filled #%02x%02x%02x (0x%04x)\n", c.R, c.G, c.B, c565)
			return nil
		},
	})
	dbg.AddCommand(&cobra.Command{
		Use:   "adc [channel]",
		Short: "Read raw ADC channel (default 9 = touch button)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ch := byte(9)
			if len(args) == 1 {
				v, err := strconv.Atoi(args[0])
				if err != nil || v < 0 || v > 255 {
					return fmt.Errorf("invalid channel %q", args[0])
				}
				ch = byte(v)
			}
			dev, err := openDevice(opts)
			if err != nil {
				return err
			}
			defer dev.Close()
			val, err := dev.ReadADC(ch)
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"channel": ch, "value": val})
			}
			fmt.Printf("adc[%d] = %d\n", ch, val)
			return nil
		},
	})
	dbg.AddCommand(&cobra.Command{
		Use:   "hw-rotate <0..7>",
		Short: "Set hardware LCD_State orientation register directly",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			v, err := strconv.Atoi(args[0])
			if err != nil || v < 0 || v > 7 {
				return fmt.Errorf("direction must be 0..7")
			}
			dev, err := openDevice(opts)
			if err != nil {
				return err
			}
			defer dev.Close()
			if err := dev.SetDirection(byte(v)); err != nil {
				return err
			}
			fmt.Printf("hardware direction set to %d\n", v)
			return nil
		},
	})
	dbg.AddCommand(&cobra.Command{
		Use:   "devices",
		Short: "List detected serial candidate devices",
		RunE: func(cmd *cobra.Command, args []string) error {
			devs, err := serialdev.Discover()
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(devs)
			}
			for _, d := range devs {
				mark := " "
				if d.MatchExact {
					mark = "*"
				}
				fmt.Printf("%s %-16s %04x:%04x %s %s\n", mark, d.Port, d.VID, d.PID, d.Product, d.Serial)
			}
			return nil
		},
	})
	return dbg
}

func newUpdateCmd(opts *rootOpts) *cobra.Command {
	var checkOnly bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update msu2driver in place from GitHub Releases",
		RunE: func(cmd *cobra.Command, args []string) error {
			tag, updated, err := selfupdate.Update(opts.versionName, checkOnly)
			if err != nil {
				return err
			}
			if opts.jsonOut {
				return emitJSON(map[string]any{"current": opts.versionName, "latest": tag, "update_available_or_applied": updated, "check_only": checkOnly})
			}
			if !updated {
				fmt.Printf("already up to date (%s)\n", tag)
			} else if checkOnly {
				fmt.Printf("update available: %s -> %s\n", strings.TrimPrefix(opts.versionName, "v"), tag)
			} else {
				fmt.Printf("updated to %s\n", tag)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Only check whether a newer release exists")
	return cmd
}
