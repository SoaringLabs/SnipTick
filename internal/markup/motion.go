package markup

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Match the unit-mass response and the fixed cut-off used by motion_darwin.h.
// Only the visual layer moves. The canvas keeps the final hit targets.
type spring struct {
	duration           time.Duration
	stiffness, damping float64
	scale              float32
}

var (
	toolbarSpring = spring{400 * time.Millisecond, 360, 21.5, .925}
	stripSpring   = spring{320 * time.Millisecond, 380, 22, .93}
	selectSpring  = spring{290 * time.Millisecond, 400, 22, .86}
	releaseSpring = spring{320 * time.Millisecond, 420, 20, .895}
)

func (s spring) progress(dt time.Duration) float32 {
	if dt >= s.duration {
		return 1
	}
	if dt <= 0 {
		return 0
	}
	return float32((ui.SpringOptions{Mass: 1, Stiffness: s.stiffness, Damping: s.damping}).Progress(dt))
}

type controlAnimation struct {
	tool                        Tool
	popup                       controlKind
	toolbarAt, stripAt, popupAt time.Time
	released                    control
	releasedAt                  time.Time
}

func (e *Editor) toolbarLayers(c *ui.Context, s palette) {
	if !e.ready {
		return
	}
	now := c.Now()
	a := &e.motion
	if a.released.kind != none && a.releasedAt.IsZero() {
		a.releasedAt = now
	}
	if a.toolbarAt.IsZero() {
		a.toolbarAt = now
	}
	if e.tool != a.tool {
		a.stripAt = now
		a.tool = e.tool
	}
	if e.popup != a.popup {
		a.popupAt = now
		a.popup = e.popup
	}
	// Each surface can animate independently without re-laying out the image or
	// changing the location of the annotation under the pointer.
	for i := 0; i < len(e.controls); {
		header := e.controls[i]
		j := i + 1
		for j < len(e.controls) && e.controls[j].kind != surface {
			j++
		}
		group := e.controls[i:j]
		i = j
		r := header.box
		start, motion, dy := a.toolbarAt, toolbarSpring, float32(-9)
		if e.toolbar.Y < e.view.box(e.Region).Y {
			dy = 9
		}
		switch header.id {
		case 2:
			start, motion, dy = a.stripAt, stripSpring, -7
			if r.Y < e.toolbar.Y {
				dy = 7
			}
		case 3:
			dy = -7
		case 4:
			// The search field is a native text input. Fade it with the panel
			// without moving the caret or its IME candidate position.
			start, motion, dy = a.popupAt, stripSpring, 0
			motion.scale = 1
		}
		layer := ui.Box(c.Key([2]int{-1, header.id})).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).PassThrough().IgnoreInput(true)
		elapsed := max(time.Duration(0), now.Sub(start))
		if !c.Preferences().ReduceMotion {
			if elapsed < motion.duration {
				left := 1 - motion.progress(elapsed)
				k := 1 - (1-motion.scale)*left
				layer.Scale(k, k).Translate(0, dy*left)
				c.Invalidate()
			}
		}
		if opacity := panelOpacity(elapsed, motion, c.Preferences().ReduceMotion); opacity < 1 {
			layer.Opacity(opacity)
			c.Invalidate()
		}
		layer.Draw(func(p *ui.Painter, _ ui.Rect) { e.drawGroup(p, s, group) })
	}
	if e.hover.title != "" && e.drag.kind == idle && e.popup == none {
		ui.Box(c.Key("tool-hint")).Absolute().Left(0).Top(0).Size(e.width, e.height).PassThrough().IgnoreInput(true).
			Draw(func(p *ui.Painter, _ ui.Rect) { e.drawHint(p, s) })
	}
}

func panelOpacity(elapsed time.Duration, motion spring, reduced bool) float32 {
	duration := motion.duration * 2 / 9
	if reduced {
		duration = 120 * time.Millisecond
	}
	return min(1, max(0, float32(elapsed)/float32(duration)))
}
func (e *Editor) paintButton(p *ui.Painter, b control, fg ui.Color, s palette) {
	if p.Preferences().ReduceMotion {
		drawSymbol(p, b, fg, s)
		return
	}
	scale := float32(1)
	if e.drag.kind == buttonPress && e.drag.target.same(b) && !b.disabled {
		scale = releaseSpring.scale
	} else if e.motion.released.same(b) && !e.motion.releasedAt.IsZero() {
		motion := releaseSpring
		if b.kind == toolButton && b.selected {
			motion = selectSpring
		}
		dt := p.Now().Sub(e.motion.releasedAt)
		if dt >= 0 && dt < motion.duration {
			scale = motion.scale + (1-motion.scale)*motion.progress(dt)
			p.AnimationFrame()
		}
	}
	if scale == 1 {
		drawSymbol(p, b, fg, s)
		return
	}
	p.Transform(ui.Scaling(scale, scale), b.box.X+b.box.W/2, b.box.Y+b.box.H/2, func() { drawSymbol(p, b, fg, s) })
}
