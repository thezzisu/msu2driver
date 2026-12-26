package touch

import "time"

// Event describes a debounced gesture recognized from raw capacitive ADC readings.
type Event int

const (
	EventNone Event = iota
	EventSingleTap
	EventDoubleTap
	EventLongPress
)

func (e Event) String() string {
	switch e {
	case EventSingleTap:
		return "single_tap"
	case EventDoubleTap:
		return "double_tap"
	case EventLongPress:
		return "long_press"
	default:
		return "none"
	}
}

// Config configures the dynamic-baseline ADC touch gesture detector.
type Config struct {
	PressDrop      float64       // baseline - adc >= PressDrop enters pressed state
	ReleaseDrop    float64       // baseline - adc < ReleaseDrop exits pressed state
	LongPressAfter time.Duration // held duration to emit EventLongPress
	DoubleTapGap   time.Duration // max wait after release for a second tap
	WarmupSamples  int           // initial idle samples to establish baseline
}

// DefaultConfig returns tuned defaults for the CH32x035 MSU2_MINI ADC9 pad (~3790-3802 idle).
func DefaultConfig() Config {
	return Config{
		PressDrop:      110,
		ReleaseDrop:    55,
		LongPressAfter: 700 * time.Millisecond,
		DoubleTapGap:   320 * time.Millisecond,
		WarmupSamples:  3,
	}
}

// Detector tracks a floating ADC baseline and emits single-tap, double-tap, and long-press events.
type Detector struct {
	cfg           Config
	baseline      float64
	samples       int
	pressed       bool
	pressStart    time.Time
	longFired     bool
	pendingSingle bool
	releaseAt     time.Time
}

// New creates a Detector with the supplied config (zero fields use defaults).
func New(cfg Config) *Detector {
	def := DefaultConfig()
	if cfg.PressDrop <= 0 {
		cfg.PressDrop = def.PressDrop
	}
	if cfg.ReleaseDrop <= 0 {
		cfg.ReleaseDrop = def.ReleaseDrop
	}
	if cfg.LongPressAfter <= 0 {
		cfg.LongPressAfter = def.LongPressAfter
	}
	if cfg.DoubleTapGap <= 0 {
		cfg.DoubleTapGap = def.DoubleTapGap
	}
	if cfg.WarmupSamples <= 0 {
		cfg.WarmupSamples = def.WarmupSamples
	}
	return &Detector{cfg: cfg}
}

// Baseline returns the current tracked idle ADC baseline.
func (d *Detector) Baseline() float64 {
	return d.baseline
}

// Update feeds one raw ADC reading measured at time now and returns any completed gesture.
func (d *Detector) Update(now time.Time, raw uint16) Event {
	val := float64(raw)
	if val == 0 {
		return d.Tick(now)
	}
	if d.samples < d.cfg.WarmupSamples {
		if d.samples == 0 {
			d.baseline = val
		} else {
			d.baseline = (d.baseline*float64(d.samples) + val) / float64(d.samples+1)
		}
		d.samples++
		return EventNone
	}

	drop := d.baseline - val
	if !d.pressed {
		if drop >= d.cfg.PressDrop {
			d.pressed = true
			d.pressStart = now
			d.longFired = false
			return EventNone
		}
		// Gently track slow ambient capacitance drift only when clearly unpressed.
		if drop < d.cfg.ReleaseDrop && drop > -d.cfg.PressDrop {
			d.baseline = d.baseline*0.95 + val*0.05
		}
		return d.Tick(now)
	}

	// Currently pressed.
	if !d.longFired && now.Sub(d.pressStart) >= d.cfg.LongPressAfter {
		d.longFired = true
		d.pendingSingle = false
		return EventLongPress
	}
	if drop < d.cfg.ReleaseDrop {
		d.pressed = false
		if d.longFired {
			d.longFired = false
			return EventNone
		}
		if d.pendingSingle && now.Sub(d.releaseAt) <= d.cfg.DoubleTapGap {
			d.pendingSingle = false
			return EventDoubleTap
		}
		d.pendingSingle = true
		d.releaseAt = now
	}
	return EventNone
}

// Tick flushes a pending single-tap event once the double-tap window expires.
func (d *Detector) Tick(now time.Time) Event {
	if d.pendingSingle && !d.pressed && now.Sub(d.releaseAt) > d.cfg.DoubleTapGap {
		d.pendingSingle = false
		return EventSingleTap
	}
	return EventNone
}
