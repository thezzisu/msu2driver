package touch

import (
	"testing"
	"time"
)

func TestDetectorGestures(t *testing.T) {
	d := New(DefaultConfig())
	base := time.Unix(1000, 0)

	// Warm up baseline at ~3800.
	for i := 0; i < 3; i++ {
		if ev := d.Update(base.Add(time.Duration(i)*100*time.Millisecond), 3800); ev != EventNone {
			t.Fatalf("unexpected warmup event: %v", ev)
		}
	}

	// Single tap.
	t1 := base.Add(500 * time.Millisecond)
	if ev := d.Update(t1, 3600); ev != EventNone {
		t.Fatalf("expected none on press, got %v", ev)
	}
	if ev := d.Update(t1.Add(80*time.Millisecond), 3795); ev != EventNone {
		t.Fatalf("expected deferred single tap, got %v", ev)
	}
	if ev := d.Tick(t1.Add(200 * time.Millisecond)); ev != EventNone {
		t.Fatalf("too early for single tap, got %v", ev)
	}
	if ev := d.Tick(t1.Add(450 * time.Millisecond)); ev != EventSingleTap {
		t.Fatalf("expected single_tap, got %v", ev)
	}

	// Double tap.
	t2 := base.Add(2 * time.Second)
	d.Update(t2, 3550)
	d.Update(t2.Add(60*time.Millisecond), 3800)
	d.Update(t2.Add(180*time.Millisecond), 3550)
	if ev := d.Update(t2.Add(240*time.Millisecond), 3800); ev != EventDoubleTap {
		t.Fatalf("expected double_tap, got %v", ev)
	}
	if ev := d.Tick(t2.Add(700 * time.Millisecond)); ev != EventNone {
		t.Fatalf("expected none after double_tap, got %v", ev)
	}

	// Long press.
	t3 := base.Add(4 * time.Second)
	d.Update(t3, 3550)
	if ev := d.Update(t3.Add(400*time.Millisecond), 3550); ev != EventNone {
		t.Fatalf("too early for long_press, got %v", ev)
	}
	if ev := d.Update(t3.Add(750*time.Millisecond), 3550); ev != EventLongPress {
		t.Fatalf("expected long_press, got %v", ev)
	}
	if ev := d.Update(t3.Add(900*time.Millisecond), 3800); ev != EventNone {
		t.Fatalf("expected none on release after long_press, got %v", ev)
	}
}
