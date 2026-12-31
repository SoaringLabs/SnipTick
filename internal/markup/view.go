package markup

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (e *Editor) View(c *ui.Context) {
	e.width, e.height = c.Size()
	if e.space && !c.WindowActive() {
		e.space = false
	}
	if e.long {
		e.layoutLong()
	} else {
		e.viewport = rect(0, 0, e.width, e.height)
	}
	e.layoutControls()
	s := scheme(c.Theme().Dark)
	if c.Preferences().ReduceTransparency || c.Preferences().HighContrast {
		s.paper.A = 255
	}
	e.measureLabels(c)
	canvas := ui.Box(c.Key("canvas")).Fill().Focusable().FocusRing(false).Cursor(e.pointer()).Label(e.Text("Screenshot")).HandleInput(e.Input)
	if e.focus && e.typing == nil && e.popup == none {
		canvas.Focus()
		e.focus = false
	}
	canvas.Draw(func(p *ui.Painter, r ui.Rect) { e.paint(p, r, s) })
	e.toolbarLayers(c, s)
	if e.typing != nil {
		e.textField(c, s)
	}
	if e.popup != none {
		e.popupField(c, s)
	}
	// Expose individual actions to assistive technologies while letting the
	// canvas own raw pointer capture (including releases outside the window).
	for _, b := range e.controls {
		if b.title == "" || b.kind == popupItem {
			continue
		}
		r := b.box
		el := ui.ButtonBase(c.Key([2]int{int(b.kind), b.id})).Absolute().Top(r.Y).Left(r.X).Size(r.W, r.H).Label(b.title).Disabled(b.disabled).PassThrough().Radius(6).FocusRingColor(s.accent).FocusRingOffset(1)
		if el.Focused() {
			c.OnShortcut(0, ui.KeyEscape, func() { e.do(Cancel) })
			c.OnShortcut(ui.Ctrl, ui.KeyC, func() { e.do(Copy) })
			c.OnShortcut(ui.Ctrl, ui.KeyZ, func() { e.Undo(false); e.masks = nil })
		}
		if el.Clicked() {
			e.press(b)
		}
	}
}
func (e *Editor) pointer() ui.Cursor {
	if e.button(e.cursorX, e.cursorY).kind != none {
		return ui.CursorPointer
	}
	if e.drag.kind == pan || e.drag.kind == moving || e.drag.kind == moveMark {
		return ui.CursorGrabbing
	}
	if !e.ready {
		return ui.CursorCrosshair
	}
	if e.long && e.space {
		return ui.CursorGrab
	}
	h := e.edge()
	if h < 0 {
		if i, j := e.hitMark(e.cursor); i >= 0 {
			if j < 0 {
				return ui.CursorMove
			}
			h = j
		}
	}
	if h >= 0 {
		return []ui.Cursor{ui.CursorResizeNWSE, ui.CursorResizeNS, ui.CursorResizeNESW, ui.CursorResizeEW}[h%4]
	}
	if e.tool == Text {
		return ui.CursorText
	}
	if e.tool != Select {
		return ui.CursorCrosshair
	}
	if e.long {
		return ui.CursorGrab
	}
	if e.cursor.In(e.Region) && e.selectedWindow == 0 {
		return ui.CursorMove
	}
	return ui.CursorDefault
}

func (e *Editor) measureLabels(c *ui.Context) {
	for i := range e.Marks {
		m := &e.Marks[i]
		if m.Tool != Text || m.Text == "" {
			continue
		}
		limit := float32(max(1, e.Source.Rect.Max.X-m.A.X))
		span := ui.Span{Text: m.Text, Size: float32(m.Style.Size) * e.Options.DPI, Font: e.family(m.Style)}
		w, h := c.MeasureText(limit, span)
		m.B = m.A.Add(pt(min(int(limit), max(1, int(math.Ceil(float64(w)))+2)), max(1, round(h)+1)))
	}
}

func (e *Editor) textField(c *ui.Context, s palette) {
	t := e.typing
	v := e.view
	x, y := v.point(t.anchor)
	size := max(4, float32(t.style.Size)*v.zoom*e.Options.DPI)
	avail := max(float32(18), min(e.width-x, float32(e.Region.Max.X-t.anchor.X)*v.zoom))
	width, h := c.MeasureText(avail, ui.Span{Text: t.text + " ", Size: size, Font: e.family(t.style)})
	width = min(avail, max(size*3, width+size*.5))
	h = max(18, min(e.height-y, max(size*1.45, h+4)))
	field := ui.TextInput(c.Key(t), &t.text).Multiline(true).Absolute().Left(x-3).Top(y-2).Size(width+6, h+4).Padding(2, 3).Radius(3).
		Font(e.family(t.style)).FontSize(size).TextColor(rgb(t.style.RGB)).CaretColor(s.accent).Background(ui.Color{}).Border(1, s.accent).FocusRing(false).NoShadow().
		Label(e.Text("Add Text on Screenshot")).OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape {
			e.endText(false)
			return true
		}
		if k.Key == ui.KeyEnter && k.Mods&(ui.Alt|ui.Shift) == 0 {
			t.text = k.Text()
			e.endText(true)
			return true
		}
		return false
	})
	if t.focus && e.popup == none {
		field.Focus()
		t.focus = false
	}
}
func (e *Editor) popupField(c *ui.Context, s palette) {
	r := e.popupBounds()
	placeholder := e.Text("Search local fonts")
	if e.popup == sizeButton {
		placeholder = fmt.Sprint(e.currentStyle().Size)
	}
	field := ui.TextInput(c.Key(e.popup), &e.search).Absolute().Top(r.Y+5).Left(r.X+5).Size(r.W-10, 26).Padding(0, 7).FontSize(12).Radius(5).
		Placeholder(placeholder).Label(placeholder).AutoFocus().OnTextKey(func(k ui.TextKey) bool { e.search = k.Text(); return e.popupKey(k.Key) })
	field.Opacity(panelOpacity(c.Now().Sub(e.motion.popupAt), stripSpring, c.Preferences().ReduceMotion))
	if field.Changed() {
		e.firstRow = 0
		e.fontIndex = 0
		c.Invalidate()
	}
}
func (e *Editor) paint(p *ui.Painter, screen ui.Rect, s palette) {
	if e.long {
		p.Fill(screen, rgb(0x222329), 0)
		if !s.dark {
			p.Fill(screen, rgb(0xECECF0), 0)
		}
		p.Shadow(e.viewport, 4, 0, 3, 15, 0, ui.RGBA(0, 0, 0, .16))
	}
	r := e.view.box(e.Region)
	p.Clip(e.viewport, 0, func() {
		p.ImageRegion(e.bitmap, ui.Rect{}, e.view.box(e.Source.Rect), ui.ImageOptions{})
		if !e.ready {
			if e.drag.kind != selecting || !e.drag.moved {
				r = e.view.box(e.hoverWindow.Bounds)
			}
			if !e.active {
				r = ui.Rect{}
			}
		}
		if !e.long {
			boxShade(p, screen, r, ui.RGBA(0, 0, 0, .23))
		}
		if r.W > 0 && r.H > 0 {
			if e.ready {
				p.Clip(r, 0, func() { e.artwork(p, s) })
			}
			if !e.long {
				p.Stroke(inset(r, -1), s.accent, 0, 1.5)
				if e.ready && e.selectedWindow == 0 && e.drag.kind != moving {
					handles(p, r, e.edge(), s)
				}
			}
		}
	})
	if !e.long && r.W > 0 && r.H > 0 && e.active {
		e.sizeBadge(p, r, s)
	}
	if !e.ready && e.active && e.drag.kind == idle {
		if e.receipt {
			e.paintReceipt(p, s)
		} else {
			e.loupe(p, s)
		}
	}
	if e.long && e.mapVisible {
		e.drawMini(p, s)
	}
	if e.alert != "" {
		if left := e.alertEnd.Sub(p.Now()); left > 0 {
			w, _ := p.MeasureText(0, ui.Span{Text: e.alert, Size: 13})
			w = min(e.width-16, w+30)
			r := rect((e.width-w)/2, 54, w, 32)
			panel(p, r, 9, s)
			label(p, r, e.alert, 13, 500, s.ink)
			p.After(left)
		} else {
			e.alert = ""
		}
	}
}
func (e *Editor) sizeBadge(p *ui.Painter, r ui.Rect, s palette) {
	region := e.Region
	if !e.ready && !e.drag.moved {
		region = e.hoverWindow.Bounds
	}
	text := fmt.Sprintf("%d × %d", region.Dx(), region.Dy())
	w, _ := p.MeasureText(0, ui.Span{Text: text, Size: 12, Weight: 550})
	w += 16
	x := min(max(r.X, 8), max(8, e.width-w-8))
	y := r.Y - 30
	if y < 8 {
		y = r.Y + 8
		x = min(e.width-w-8, x+8)
	}
	bounds := rect(x, y, w, 22)
	if inRect(inset(e.toolbar, -4), x+w/2, y+11) {
		bounds.Y = max(8, r.Y+8)
	}
	p.Shadow(bounds, 6, 0, 1, 4, 0, ui.RGBA(0, 0, 0, .16))
	p.Fill(bounds, ui.RGBA(24, 24, 28, .86), 6)
	label(p, bounds, text, 12, 550, rgb(0xffffff))
}
func (e *Editor) artwork(p *ui.Painter, s palette) {
	for i, m := range e.Marks {
		if m.Tool == Redact || e.typing != nil && e.typing.index == i {
			continue
		}
		e.paintMark(p, e.view, m)
	}
	if e.draft.Tool != Select {
		e.paintMark(p, e.view, e.draft)
	}
	if len(e.masks) > len(e.Marks)+4 {
		e.masks = nil
	}
	for i, m := range e.Marks {
		if m.Tool != Redact {
			continue
		}
		area := m.Bounds().Intersect(e.Region)
		if area.Empty() {
			continue
		}
		r := e.view.box(area)
		if m.Style.Solid || area != m.Bounds() || i == e.Document.Selected && (e.drag.kind == moveMark || e.drag.kind == resizeMark) {
			p.Fill(r, rgb(solidRGB), 0)
			continue
		}
		if e.masks == nil {
			e.masks = make(map[image.Rectangle]*ui.Bitmap)
		}
		tile, ok := e.masks[area]
		if !ok {
			if img := mosaic(e.Source, area); img != nil {
				tile = ui.NewBitmap(img).Pixelated()
			}
			e.masks[area] = tile
		}
		if tile == nil {
			p.Fill(r, rgb(solidRGB), 0)
		} else {
			p.ImageRegion(tile, ui.Rect{}, r, ui.ImageOptions{})
		}
	}
	if e.draft.Tool == Redact {
		p.Fill(e.view.box(e.draft.Bounds()), rgb(solidRGB), 0)
	}
	if i := e.Document.Selected; i >= 0 && i < len(e.Marks) && e.typing == nil && e.drag.kind != drawing {
		m := e.Marks[i]
		dot := func(x, y float32) {
			r := rect(x-3.5, y-3.5, 7, 7)
			p.Fill(r, rgb(0xffffff), 4)
			p.Stroke(r, s.accent, 4, 1.25)
		}
		if m.Tool == Arrow {
			dot(e.view.point(m.A))
			dot(e.view.point(m.B))
		} else {
			r := inset(e.view.box(m.Bounds()), -2.5)
			p.StrokeDashed(r, s.accent, 2, 1)
			if m.Tool != Pen && m.Tool != Text {
				for _, x := range []float32{r.X, r.X + r.W} {
					for _, y := range []float32{r.Y, r.Y + r.H} {
						dot(x, y)
					}
				}
			}
		}
	}
}
func (e *Editor) samplePoint() image.Point {
	r := e.Source.Rect
	return pt(clamp(int(math.Floor(float64(e.cursorX/e.view.zoom))), r.Min.X, r.Max.X-1), clamp(int(math.Floor(float64(e.cursorY/e.view.zoom))), r.Min.Y, r.Max.Y-1))
}
func (e *Editor) loupe(p *ui.Painter, s palette) {
	x, y := e.cursorX+18, e.cursorY+18
	if x+148 > e.width-10 {
		x = e.cursorX - 166
	}
	if y+152 > e.height-10 {
		y = e.cursorY - 170
	}
	x = max(8, min(x, e.width-156))
	y = max(8, min(y, e.height-160))
	r := rect(x, y, 148, 152)
	panel(p, r, 12, s)
	grid := rect(x+8, y+8, 132, 96)
	bounds := e.Source.Rect
	pos := e.samplePoint()
	p.Clip(grid, 6, func() {
		for row := range 8 {
			for col := range 11 {
				c := e.Source.RGBAAt(clamp(pos.X+col-5, bounds.Min.X, bounds.Max.X-1), clamp(pos.Y+row-4, bounds.Min.Y, bounds.Max.Y-1))
				cell := rect(grid.X+12*float32(col), grid.Y+12*float32(row), 12, 12)
				p.Fill(cell, ui.RGB(c.R, c.G, c.B), 0)
			}
		}
		for col := 1; col < 11; col++ {
			k := grid.X + 12*float32(col)
			p.Line(k, grid.Y, k, grid.Y+96, .6, ui.RGBA(0, 0, 0, .15))
		}
		for row := 1; row < 8; row++ {
			k := grid.Y + 12*float32(row)
			p.Line(grid.X, k, grid.X+132, k, .6, ui.RGBA(0, 0, 0, .15))
		}
		cell := rect(grid.X+60, grid.Y+48, 12, 12)
		p.Stroke(inset(cell, -1.5), ui.RGBA(0, 0, 0, .75), 1, 3)
		p.Stroke(inset(cell, -.5), rgb(0xffffff), 1, 1.5)
	})
	p.Stroke(inset(grid, -1), s.rule, 7, 1)
	c := e.Source.RGBAAt(pos.X, pos.Y)
	swatch := rect(x+7, y+110, 17, 17)
	p.Fill(swatch, ui.RGB(c.R, c.G, c.B), 4)
	p.Stroke(swatch, s.rule, 4, 1)
	value := ColorString(c.R, c.G, c.B, e.format)
	size := float32(12.5)
	if w, _ := p.MeasureText(0, ui.Span{Text: value, Size: size, Weight: 600}); w > 110 {
		size *= 110 / w
	}
	label(p, rect(x+27, y+108, 115, 20), value, size, 600, s.ink)
	hint := strings.ReplaceAll(e.Text("%@ to copy"), "%@", strings.ToUpper(string(e.ColorKey)))
	label(p, rect(x+6, y+129, 65, 17), hint, 10, 500, s.muted)
	label(p, rect(x+71, y+129, 72, 17), fmt.Sprintf("%d, %d", pos.X, pos.Y), 10, 400, s.muted)
}

func (e *Editor) ColorReceipt(ok bool) { e.receipt = true; e.receiptOK = ok }
func (e *Editor) paintReceipt(p *ui.Painter, s palette) {
	text := e.Text("Copied") + "  " + e.Color
	fg := s.ink
	if !e.receiptOK {
		text = e.Text("Couldn’t copy color. Try again.")
		fg = rgb(0xD0343A)
	}
	w, _ := p.MeasureText(0, ui.Span{Text: text, Size: 13, Weight: 550})
	w += 52
	r := rect(max(8, min(e.cursorX+18, e.width-w-8)), max(8, min(e.cursorY+18, e.height-44)), w, 36)
	panel(p, r, 12, s)
	pos := e.samplePoint()
	c := e.Source.RGBAAt(pos.X, pos.Y)
	p.Fill(rect(r.X+10, r.Y+9, 18, 18), ui.RGB(c.R, c.G, c.B), 5)
	label(p, rect(r.X+30, r.Y, r.W-36, r.H), text, 13, 550, fg)
}
