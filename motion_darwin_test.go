//go:build darwin && !ios

package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMotionSpringEndpointsAndOvershoot(t *testing.T) {
	for name, ease := range map[string]ui.Easing{
		"panel": dsPanelSpring, "selection": dsTabSpring, "switch": dsSwitchSpring,
		"expand": dsExpandSpring, "confirm": dsConfirmSpring, "release": dsReleaseSpring,
	} {
		if ease(0) != 0 || ease(1) != 1 {
			t.Errorf("%s must settle on its target", name)
		}
		var peak float32
		for i := 0; i <= 100; i++ {
			peak = max(peak, ease(float32(i)/100))
		}
		if name == "selection" && peak > 1.06 {
			t.Errorf("sidebar highlight overshoots by %.1f%%, want at most 6%%", (peak-1)*100)
		}
		if !(peak > 1 && peak < 1.2) {
			t.Errorf("%s unexpected overshoot %v", name, peak)
		}
	}
}

func TestMotionSwitchReversalAndReducedMotion(t *testing.T) {
	on := false
	v := ui.NewTester(func(c *ui.Context) {
		applySnipTickTheme(c)
		dsSwitch(c, &on).Label("Test switch")
	}, 80, 44)
	pixels := func() []byte { return bytes.Clone(v.Image().Pix) }
	initial := pixels()
	on = true
	v.Frame()
	v.Advance(70 * time.Millisecond)
	v.Frame() // Sample the exact reversal time between display refreshes.
	moving := pixels()
	if bytes.Equal(moving, initial) {
		t.Fatal("switch never moved")
	}
	on = false
	v.Frame()
	if !bytes.Equal(moving, pixels()) {
		t.Fatal("switch jumped on reversal")
	}
	v.Advance(dsDurSwitch)
	if !bytes.Equal(initial, pixels()) {
		t.Fatal("interrupted switch did not return to off")
	}
	on = true
	v.Frame()
	v.Advance(50 * time.Millisecond)
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	v.Frame()
	settled := pixels()
	v.Advance(dsDurSwitch)
	if bytes.Equal(initial, settled) || !bytes.Equal(settled, pixels()) {
		t.Fatal("reduced motion must snap to on")
	}
}
