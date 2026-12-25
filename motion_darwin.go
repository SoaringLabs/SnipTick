//go:build darwin && !ios

package main

/*
#include "motion_darwin.h"
*/
import "C"

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Unit mass, zero initial velocity. Keep spring overshoot for geometry only.
func dsSpring(duration time.Duration, stiffness, damping float64) ui.Easing {
	spring := ui.SpringOptions{Mass: 1, Stiffness: stiffness, Damping: damping}
	return func(progress float32) float32 {
		if progress <= 0 {
			return 0
		}
		if progress >= 1 {
			return 1
		}
		return float32(spring.Progress(time.Duration(float64(duration) * float64(progress))))
	}
}

const (
	dsDurCollapse = 210 * time.Millisecond
	dsDurTabSlide = 320 * time.Millisecond
	dsDurSwitch   = 280 * time.Millisecond
	dsDurConfirm  = C.SNPCopyMS * time.Millisecond
)

var (
	dsPanelSpring   = dsSpring(dsDurSelectOpen, C.SNPPanelK, C.SNPPanelDamping)
	dsExpandSpring  = dsSpring(dsDurDisclosure, 350, 24)
	dsTabSpring     = dsSpring(dsDurTabSlide, 390, 27)
	dsSwitchSpring  = dsSpring(dsDurSwitch, 420, 22)
	dsConfirmSpring = dsSpring(dsDurConfirm, C.SNPCopyK, C.SNPCopyDamping)
	dsPanelClose    = ui.CubicBezier(.4, 0, .8, .65)
	dsReleaseSpring = dsSpring(C.SNPReleaseMS*time.Millisecond, C.SNPReleaseK, C.SNPReleaseDamping)
	dsPressEase     = ui.CubicBezier(.3, 0, .6, 1)
	dsHaloEase      = ui.CubicBezier(.16, 1, .3, 1)
)

// SwitchBase retains the standard keyboard, accessibility and binding behavior.
func dsSwitch(c *ui.Context, on *bool) ui.Element {
	t := c.Theme()
	sw := ui.SwitchBase(c, on).Size(t.Space(9), t.Space(5)).Radius(t.Space(2.5))
	var target float32
	if *on {
		target = 1
	}
	pos := sw.AnimateTo("knob", target, ui.Animation{Duration: dsDurSwitch, Ease: dsSwitchSpring})
	fraction := max(float32(0), min(float32(1), pos))
	sw.Background(t.Border.Mix(t.Text, .15).Mix(t.Accent, fraction))
	if c.Direction() == ui.RightToLeft {
		pos = 1 - pos
	}
	inset := t.Space(.5)
	return sw.Draw(func(p *ui.Painter, r ui.Rect) {
		d := r.H - 2*inset
		width := d * (1 + .12*4*fraction*(1-fraction))
		knob := ui.Rect{X: r.X + inset + pos*(r.W-r.H) + (d-width)/2, Y: r.Y + inset, W: width, H: d}
		p.Shadow(knob, d/2, 0, 1, 3, 0, ui.RGBA(0, 0, 0, .25))
		p.Fill(knob, ui.RGB(255, 255, 255), d/2)
	})
}

func dsCopyCheck(c *ui.Context, icon ui.Element, started time.Time, color ui.Color) {
	elapsed := c.Now().Sub(started)
	if c.Preferences().ReduceMotion || elapsed < 0 || elapsed >= dsDurConfirm {
		return
	}
	c.AnimationFrame()
	t := float32(elapsed) / float32(dsDurConfirm)
	scale := C.SNPCopyScale + (1-C.SNPCopyScale)*dsConfirmSpring(t)
	icon.Scale(scale, scale)
	halo := dsHaloEase(t)
	icon.DrawOver(func(p *ui.Painter, r ui.Rect) {
		d := r.H * (.92 + .46*halo)
		p.Stroke(ui.Rect{X: r.X + (r.W-d)/2, Y: r.Y + (r.H-d)/2, W: d, H: d}, color.Alpha(.48*(1-halo)), d/2, 1)
	})
}

// Keep hit testing on the original button. Only its visual child compresses.
func dsPressedIcon(button, icon ui.Element) {
	target := float32(0)
	a := ui.Animation{Duration: C.SNPReleaseMS * time.Millisecond, Ease: dsReleaseSpring}
	if button.PressedInside() {
		target = 1
		a = ui.Animation{Duration: C.SNPPressMS * time.Millisecond, Ease: dsPressEase}
	}
	p := button.AnimateTo("press", target, a)
	scale := 1 - (1-C.SNPPressScale)*p
	icon.Scale(scale, scale).Translate(0, .8*p)
}

func dsToolbarExit(row ui.Element, elapsed time.Duration) {
	progress := dsPanelClose(min(1, max(0, float32(elapsed)/float32(dsDurPanelExit))))
	scale := 1 - (1-C.SNPToolbarExitScale)*progress
	row.Scale(scale, scale).Translate(0, C.SNPToolbarExitTravel*progress)
}

// Keep the highlight on the track so changes of selection and theme don't
// replace the animating element. The labels and hit areas stay stationary.
func dsSegmentHighlight(c *ui.Context, track ui.Element, x, width float32, palette dsPalette) {
	slide := ui.Animation{Duration: dsDurTabSlide, Ease: dsTabSpring}
	left := track.AnimateTo("selection-x", x, slide)
	span := track.AnimateTo("selection-width", width, slide)
	// Inactive windows may not receive display ticks. Paint the target
	// immediately while keeping the animation channels in sync.
	if c.WindowActive() {
		x, width = left, span
	}
	highContrast := c.Preferences().HighContrast
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		const inset = 3
		x0 := max(float32(0), min(x, r.W-2*inset-width))
		thumb := ui.Rect{X: r.X + inset + x0, Y: r.Y + inset, W: width, H: r.H - 2*inset}
		p.Fill(thumb, palette.accentSoft, dsRadiusXS)
		if highContrast {
			p.Stroke(thumb, palette.accent, dsRadiusXS, 1)
		}
	})
}
