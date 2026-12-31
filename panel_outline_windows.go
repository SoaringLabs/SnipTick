package main

import (
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const noRedirectionBitmap = 0x00200000 // WS_EX_NOREDIRECTIONBITMAP

func opaqueSurface(hwnd uintptr) bool {
	style, _, _ := getExtendedStyle.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE (-20)
	return style&noRedirectionBitmap == 0
}

var createRoundRegion = gdi32.NewProc("CreateRoundRectRgn")

type roundedPanel struct {
	rect     image.Rectangle
	diameter int
}

// DirectComposition blends all pixels, including soft shadows. GDI has no
// alpha channel on a plain client surface. In that case cut out the actual
// gaps between cards so the desktop is visible and clickable through them.
type panelOutline struct {
	window        *mygo.Window
	scale         float64
	current, last []roundedPanel
	posted        bool
}

func beginPanelOutline(c *ui.Context, w *mygo.Window) *panelOutline {
	if w == nil || w.IsDestroyed() {
		return nil
	}
	outline := *ui.Local(c.Root(), "software-panel-clip", func() *panelOutline {
		if !opaqueSurface(w.NativeHandle()) {
			return nil
		}
		return &panelOutline{window: w}
	})
	if outline != nil {
		dpi, _, _ := getDPIForWindow.Call(w.NativeHandle())
		outline.scale = float64(max(96, dpi)) / 96
		outline.current = outline.current[:0]
	}
	return outline
}

func (m *panelOutline) add(r ui.Rect, radius float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	px := func(x float32) int { return int(math.Round(float64(x) * m.scale)) }
	box := image.Rect(px(r.X), px(r.Y), px(r.X+r.W), px(r.Y+r.H))
	if !box.Empty() {
		m.current = append(m.current, roundedPanel{box, min(px(2*radius), box.Dx(), box.Dy())})
	}
}

func (m *panelOutline) submit() {
	if m.posted || len(m.current) == 0 || slices.Equal(m.current, m.last) {
		return
	}
	// SetWindowRgn can send synchronous window-position messages. Never do
	// this during layout, and coalesce any intervening animation frames.
	m.posted = true
	m.window.Update(func() {
		m.posted = false
		if m.window.IsDestroyed() || len(m.current) == 0 || slices.Equal(m.current, m.last) {
			return
		}
		// Update always schedules another frame. A GDI resource failure must
		// not become a busy loop. Try again on the next geometry change.
		m.last = append(m.last[:0], m.current...)
		region := buildPanelRegion(m.current)
		if region == 0 {
			return
		}
		if ok, _, _ := setWindowRegion.Call(m.window.NativeHandle(), region, 1); ok == 0 {
			deleteObject.Call(region)
			return
		}
		// Windows takes ownership on success.
	})
}

func buildPanelRegion(panels []roundedPanel) uintptr {
	var whole uintptr
	for _, p := range panels {
		r, d := p.rect, uintptr(p.diameter)
		shape, _, _ := createRoundRegion.Call(uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Max.X+1), uintptr(r.Max.Y+1), d, d)
		if shape == 0 {
			if whole != 0 {
				deleteObject.Call(whole)
			}
			return 0
		}
		if whole == 0 {
			whole = shape
			continue
		}
		res, _, _ := combineRegion.Call(whole, whole, shape, 2) // RGN_OR
		deleteObject.Call(shape)
		if res == 0 {
			deleteObject.Call(whole)
			return 0
		}
	}
	return whole
}
