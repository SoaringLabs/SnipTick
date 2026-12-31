package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
)

// Use the final fitted size to preserve the pointer anchor, particularly
// when switching to actual size or moving to a smaller monitor.
func sizePinInArea(r, area mygo.Rectangle, width, height int, x, y float64) mygo.Rectangle {
	if area.Width <= 8 || area.Height <= pinFooter+8 || width <= 0 || height <= pinFooter {
		return r
	}
	area.X += 4
	area.Y += 4
	area.Width -= 8
	area.Height -= 8
	fit := fitPin(mygo.Rectangle{Width: width, Height: height}, area)
	return fitPin(resizePin(r, fit.Width, fit.Height, x, y), area)
}

func refitPins() {
	interruptPinGestures()
	for handle, p := range floatingPins {
		if p.returning {
			continue
		}
		r := p.destination
		fit := sizePinInArea(r, screenFor(windowDisplay(handle)).WorkArea, r.Width, r.Height, 0, 0)
		if fit.Width != r.Width || fit.Height != r.Height {
			p.actual = false
		}
		p.move(fit, pinMovement, nil)
	}
}

// Like AppKit, ease only the 8-point magnetic correction over 85 ms.
// Ordinary motion remains 1:1 and schedules no timer. One active correction
// follows the latest pointer position, even if the drag ends mid-animation.
func (p *floatingPin) dragTo(g *pinGesture, r, area mygo.Rectangle, free bool) {
	base := keepPinReachable(r, area)
	target := base
	if !free {
		target = p.snap(r, area)
	}
	p.destination = target
	sx, sy := target.X != base.X, target.Y != base.Y
	if sx != g.snapX || sy != g.snapY {
		g.offset = mygo.Point{}
		if sx != g.snapX {
			g.offset.X = max(-8, min(8, p.applied.X-target.X))
		}
		if sy != g.snapY {
			g.offset.Y = max(-8, min(8, p.applied.Y-target.Y))
		}
		g.snapX, g.snapY = sx, sy
		g.snapAt = time.Now()
		if mygo.Theme.Preferences().ReduceMotion {
			g.offset = mygo.Point{}
		}
	}
	p.applySnap(g)
}

func (p *floatingPin) applySnap(g *pinGesture) {
	r := p.destination
	if g.offset != (mygo.Point{}) {
		left := float64(1 - easeOut(time.Now(), g.snapAt, 85*time.Millisecond))
		dx, dy := int(math.Round(float64(g.offset.X)*left)), int(math.Round(float64(g.offset.Y)*left))
		r.X += dx
		r.Y += dy
		if dx == 0 && dy == 0 {
			g.offset = mygo.Point{}
		} else if !g.ticking {
			g.ticking = true
			id := p.anim
			time.AfterFunc(time.Second/90, func() {
				mygo.RunOnMain(func() {
					g.ticking = false
					if id == p.anim && !app.quitting {
						p.applySnap(g)
					}
				})
			})
		}
	}
	p.place(r)
}

// DirectComposition surfaces fade in the view itself. Only software windows
// use WS_EX_LAYERED, so toggling a pin never resets a GPU swap chain.
func nativePinOpacity(h nativeHandle) float32 {
	if p := floatingPins[h]; p != nil && !p.software {
		return p.alpha
	}
	return 1
}

func (p *floatingPin) applyAlpha(alpha float32) {
	p.alpha = alpha
	if p.software {
		p.window.SetOpacity(float64(alpha))
	} else {
		p.window.Invalidate()
	}
}

func (p *floatingPin) showInOrder(h uintptr) {
	p.window.ShowInactive()
	var above uintptr
	order := ^uint64(0)
	for other, q := range floatingPins {
		if !q.hidden && !q.returning && q.order > p.order && q.order < order {
			above, order = other, q.order
		}
	}
	if above != 0 {
		// SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
		setWindowPos.Call(h, above, 0, 0, 0, 0, 0x13)
	}
}

func setPinVisible(handle nativeHandle, show, immediate bool) {
	p := floatingPins[handle]
	if p == nil {
		return
	}
	p.fade++
	id := p.fade
	p.hidden = !show
	if !show {
		p.cancelDrag()
	}
	start, end := p.alpha, float32(0)
	if show {
		end = 1
	}
	if immediate || start == end {
		if !show {
			p.window.Hide()
		}
		p.applyAlpha(end)
		if show {
			p.showInOrder(handle)
		}
		return
	}
	if show {
		p.applyAlpha(start)
		p.showInOrder(handle)
	}
	duration := motionPanelCloseMS * time.Millisecond
	if mygo.Theme.Preferences().ReduceMotion {
		duration = motionReducedMS * time.Millisecond
	}
	at := time.Now()
	var tick func()
	tick = func() {
		if p.fade != id || app.quitting {
			return
		}
		t := easeOut(time.Now(), at, duration)
		if t >= 1 {
			if !show {
				p.window.Hide()
			}
			p.applyAlpha(end)
			return
		}
		p.applyAlpha(start + (end-start)*t)
		time.AfterFunc(time.Second/90, func() { mygo.RunOnMain(tick) })
	}
	time.AfterFunc(0, func() { mygo.RunOnMain(tick) })
}
