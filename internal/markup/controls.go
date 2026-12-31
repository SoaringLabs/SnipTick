package markup

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/capture"
)

type controlKind int

const (
	none controlKind = iota
	surface
	divider
	toolButton
	undoButton
	ocrButton
	translateButton
	scrollButton
	cancelButton
	copyButton
	mapButton
	strokeButton
	headButton
	colorButton
	solidButton
	autoButton
	deleteButton
	familyButton
	sizeButton
	popupItem
	fitButton
	widthButton
	minusButton
	plusButton
	zoomButton
)

type control struct {
	kind               controlKind
	id                 int
	box                ui.Rect
	title, caption     string
	selected, disabled bool
}

func (a control) same(b control) bool { return a.kind == b.kind && a.id == b.id }
func (e *Editor) button(x, y float32) control {
	for i := len(e.controls) - 1; i >= 0; i-- {
		b := e.controls[i]
		if inRect(b.box, x, y) {
			return b
		}
	}
	return control{}
}
func (e *Editor) add(kind controlKind, id int, box ui.Rect, title, caption string, selected, disabled bool) {
	e.controls = append(e.controls, control{kind, id, box, title, caption, selected, disabled})
}

var toolLabels = [7]string{"Pan and Select", "Draw Rectangle", "Draw Circle", "Line or Arrow", "Freehand Pen", "Redact", "Add Text"}
var stopLabels = [7]string{"Pan and Select", "Stop Drawing Rectangle", "Stop Drawing Circle", "Line or Arrow", "Freehand Pen", "Stop Redacting", "Stop Adding Text"}

func (e *Editor) controlArea() ui.Rect {
	if e.WorkArea.W > 0 && e.WorkArea.H > 0 {
		return e.WorkArea
	}
	return rect(0, 0, e.width, e.height)
}

// Use the monitor work area for controls only. The selection can include
// the taskbar, and may fill the whole display.
func toolbarBounds(r, area ui.Rect, w, h float32) ui.Rect {
	x := max(area.X+4, min(area.X+area.W-12-w, max(area.X+12, r.X+r.W-w)))
	y := r.Y + r.H + 8
	if y+h > area.Y+area.H-12 {
		y = r.Y - h - 8
		if y < area.Y+12 {
			y = min(area.Y+area.H-12-h, r.Y+r.H-h-16)
		}
	}
	return rect(x, max(area.Y+4, y), w, h)
}

func (e *Editor) layoutControls() {
	e.controls = e.controls[:0]
	e.toolbar = ui.Rect{}
	e.strip = ui.Rect{}
	if !e.ready || e.drag.kind == selecting || e.drag.kind == resizing || e.drag.kind == moving || e.drag.kind == drawing {
		return
	}
	r := e.view.box(e.Region)
	showScroll := !e.long && e.selectedWindow == 0
	w := float32(419)
	if !showScroll && !e.long {
		w -= 33
	}
	area := e.controlArea()
	scale := min(float32(1), max(.2, (area.W-8)/w))
	w *= scale
	h := 38 * scale
	e.toolbar = toolbarBounds(r, area, w, h)
	if e.long {
		e.toolbar.X = area.X + (area.W-w)/2
		e.toolbar.Y = area.Y + area.H - h - 16
	}
	x, y := e.toolbar.X, e.toolbar.Y
	e.add(surface, 1, e.toolbar, "", "", false, true)
	x += 5 * scale
	slot := func(k controlKind, id int, label string, selected, disabled bool) {
		e.add(k, id, rect(x, y+4*scale, 30*scale, 30*scale), e.Text(label), "", selected, disabled)
		x += 33 * scale
	}
	sep := func() {
		x += 2 * scale
		e.add(divider, 1, rect(x, y+11*scale, 1, 16*scale), "", "", false, true)
		x += 6 * scale
	}
	tool := func(t Tool) {
		title := toolLabels[t]
		if e.tool == t {
			title = stopLabels[t]
		}
		slot(toolButton, int(t), title, e.tool == t, false)
		if t == Redact {
			if status := e.redactionStatus(); status != "" {
				e.controls[len(e.controls)-1].title += " · " + status
			}
		}
	}
	for t := Rectangle; t <= Text; t++ {
		tool(t)
	}
	slot(undoButton, 0, "Undo Last Markup", false, !e.CanUndo() && e.typing == nil)
	sep()
	if e.long {
		tool(Select)
		slot(mapButton, 0, "Toggle Long Screenshot Preview", e.mapVisible, false)
	}
	slot(ocrButton, 0, "Recognize Text", false, false)
	if !e.long {
		slot(translateButton, 0, "Translate Text", false, false)
		if showScroll {
			title := "Scrolling Screenshot"
			if !capture.CanStitch(e.Region.Dx(), e.Region.Dy()) {
				title = "Select a larger area to scroll"
			} else if !e.canScroll() {
				title = "Start scrolling before adding markup"
			}
			slot(scrollButton, 0, title, false, !e.canScroll())
		}
	}
	sep()
	slot(cancelButton, 0, "Cancel Screenshot", false, false)
	slot(copyButton, 0, "Copy Screenshot", true, false)
	if e.long {
		e.layoutZoom()
	}
	if e.tool != Select {
		e.layoutStyle()
	}
	if e.popup != none {
		e.layoutPopup()
	}
}

func (e *Editor) redactionStatus() string {
	auto, manual := e.redactionCounts()
	switch {
	case len(e.cleared) > 0:
		return e.Text("Auto cleared")
	case e.scanning && auto > 0:
		return fmt.Sprintf(e.Text("Auto %d · Scanning…"), auto)
	case e.scanning:
		return e.Text("Scanning…")
	case e.scanWarning != "":
		return e.scanWarning
	case manual > 0 && auto > 0:
		return fmt.Sprintf(e.Text("Auto %d · Manual %d"), auto, manual)
	case manual > 0:
		return fmt.Sprintf(e.Text("Manual %d"), manual)
	case auto > 0:
		return fmt.Sprintf(e.Text("Auto %d"), auto)
	case e.scanned:
		return e.Text("No redactions suggested")
	}
	return ""
}
func (e *Editor) layoutStyle() {
	style := e.currentStyle()
	anchor := e.toolbar.X
	for _, b := range e.controls {
		if b.kind == toolButton && b.id == int(e.tool) {
			anchor = b.box.X - 5
			break
		}
	}
	next := len(e.controls)
	e.add(surface, 2, ui.Rect{}, "", "", false, true)
	x := float32(5)
	add := func(kind controlKind, id int, width float32, title, text string, on, disabled bool) {
		e.add(kind, id, rect(x, 4, width, 26), e.Text(title), text, on, disabled)
		x += width + 3
	}
	sep := func() { e.add(divider, 2, rect(x+2, 9, 1, 16), "", "", false, true); x += 8 }
	if e.tool == Redact {
		auto, _ := e.redactionCounts()
		for i, name := range []string{"Mosaic", "Solid"} {
			add(solidButton, i, 26, name, "", style.Solid == (i == 1), false)
		}
		sep()
		if i := e.Document.Selected; i >= 0 && i < len(e.Marks) && e.Marks[i].Tool == Redact {
			add(deleteButton, 0, 26, "Remove Selected Redaction", "", false, false)
		}
		if len(e.cleared) > 0 {
			add(autoButton, 1, 26, "Restore Automatic Redactions", "", false, false)
		} else {
			add(autoButton, 0, 26, "Clear Automatic Redactions", "", false, auto == 0)
		}
	} else {
		if e.tool == Text {
			name := style.Family
			if name == "" {
				name = e.Text("System Font")
			}
			add(familyButton, 0, 121, "Font Family", name, e.popup == familyButton, false)
			add(sizeButton, 0, 51, "Font Size", strconv.Itoa(style.Size), e.popup == sizeButton, false)
			sep()
		} else {
			if e.tool == Arrow {
				for i, n := range []string{"Straight Line", "Single Arrow", "Double Arrow"} {
					add(headButton, i, 28, n, "", i == style.Heads, false)
				}
				sep()
			}
			for i, v := range []int{1, 2, 4} {
				add(strokeButton, v, 26, []string{"Thin Stroke", "Medium Stroke", "Thick Stroke"}[i], "", v == style.Width, false)
			}
			sep()
		}
		palette := colors
		if e.tool == Text {
			palette = textColors
		}
		names := map[uint32]string{0xEB3741: "Red", 0x2488E8: "Blue", 0x28A662: "Green", 0xF4B52C: "Amber", 0x20232A: "Black", 0xFFFFFF: "White", 0x5145CD: "Indigo"}
		for _, c := range palette {
			add(colorButton, int(c), 24, names[c], "", c == style.RGB, false)
		}
	}
	w := x + 2
	area := e.controlArea()
	k := min(float32(1), max(.25, (area.W-8)/w))
	w *= k
	x = max(area.X+4, min(anchor, area.X+area.W-w-12))
	y := e.toolbar.Y + e.toolbar.H + 6
	if e.toolbar.Y < e.view.box(e.Region).Y || y+34 > area.Y+area.H-12 || e.long {
		y = e.toolbar.Y - 40
	}
	if y < area.Y+4 {
		y = e.toolbar.Y + e.toolbar.H + 6
	}
	e.strip = rect(x, y, w, 34)
	e.controls[next].box = e.strip
	for i := next + 1; i < len(e.controls); i++ {
		b := &e.controls[i].box
		b.X = x + b.X*k
		b.W *= k
		b.Y += y
	}
}

func (e *Editor) layoutZoom() {
	area := e.controlArea()
	w := min(float32(292), area.W-24)
	x := area.X + (area.W-w)/2
	e.add(surface, 3, rect(x, area.Y+12, w, 34), "", "", false, true)
	x += 4
	for _, b := range []struct {
		k             controlKind
		name, caption string
		w             float32
	}{
		{fitButton, "Fit", e.Text("Fit"), 46},
		{widthButton, "Fit to Width", e.Text("Fit to Width"), 94},
		{minusButton, "Zoom Out", "", 29},
		{zoomButton, "Actual Size", fmt.Sprintf("%.0f%%", e.view.zoom*e.Options.DPI*100), 64},
		{plusButton, "Zoom In", "", 29},
	} {
		e.add(b.k, 0, rect(x, area.Y+16, b.w, 26), e.Text(b.name), b.caption, false, false)
		x += b.w + 4
	}
}

var sizes = []string{"8", "10", "12", "14", "16", "18", "20", "22", "24", "28", "32", "36", "40", "48", "56", "64", "72", "96", "120", "144"}

func (e *Editor) popupRows() []string {
	if e.popup == sizeButton {
		return sizes
	}
	all := make([]string, 0, len(e.fonts)+6)
	all = append(all, e.Text("System Font"))
	search := strings.ToLower(strings.TrimSpace(e.search))
	for _, list := range [][]string{e.Styles.Recent, e.fonts} {
		for _, f := range list {
			if f != "" && (search == "" || strings.Contains(strings.ToLower(f), search)) && !slices.Contains(all[:min(6, len(all))], f) {
				all = append(all, f)
			}
		}
	}
	if search != "" {
		all = all[1:]
	}
	return all
}
func (e *Editor) popupBounds() ui.Rect {
	w := float32(244)
	dx := float32(4)
	if e.popup == sizeButton {
		w = 86
		dx = 130
	}
	area := e.controlArea()
	x := max(area.X+4, min(area.X+area.W-w-8, e.strip.X+dx))
	top, bottom := min(e.strip.Y, e.toolbar.Y), max(e.strip.Y+e.strip.H, e.toolbar.Y+e.toolbar.H)
	y := bottom + 6
	h := min(float32(262), max(top-area.Y-12, area.Y+area.H-bottom-12))
	if y+h > area.Y+area.H-6 {
		y = top - h - 6
	}
	return rect(x, max(area.Y+4, y), w, max(80, h))
}
func (e *Editor) visibleRows() int { return max(1, int((e.popupBounds().H-42)/27)) }
func (e *Editor) layoutPopup() {
	r := e.popupBounds()
	e.add(surface, 4, r, "", "", false, true)
	rows := e.popupRows()
	e.firstRow = clamp(e.firstRow, 0, len(rows)-e.visibleRows())
	for i := e.firstRow; i < min(e.firstRow+e.visibleRows(), len(rows)); i++ {
		e.add(popupItem, i, rect(r.X+5, r.Y+36+float32(i-e.firstRow)*27, r.W-10, 26), rows[i], rows[i], i == e.fontIndex, false)
	}
}
func (e *Editor) scrollPopup(dy float32) {
	if dy == 0 {
		return
	}
	e.firstRow = clamp(e.firstRow+sign(int(math.Copysign(1, float64(dy))))*max(1, abs(round(dy/27))), 0, len(e.popupRows())-e.visibleRows())
}
func (e *Editor) popupKey(k ui.Key) bool {
	rows := e.popupRows()
	switch k {
	case ui.KeyEscape:
		e.popup = none
		e.focus = true
	case ui.KeyUp, ui.KeyDown:
		delta := 1
		if k == ui.KeyUp {
			delta = -1
		}
		e.fontIndex = clamp(e.fontIndex+delta, 0, len(rows)-1)
		e.firstRow = clamp(e.firstRow, e.fontIndex-e.visibleRows()+1, e.fontIndex)
	case ui.KeyEnter:
		if e.popup == sizeButton && e.search != "" {
			e.choose(e.search)
		} else if e.fontIndex >= 0 && e.fontIndex < len(rows) {
			e.choose(rows[e.fontIndex])
		}
	default:
		return false
	}
	return true
}
func (e *Editor) choose(value string) {
	e.updateStyle(func(s *Style) {
		if e.popup == sizeButton {
			if n, err := strconv.Atoi(value); err == nil {
				s.Size = clamp(n, 8, 144)
			}
		} else {
			if value == e.Text("System Font") {
				value = ""
			}
			s.Family = value
			e.Styles.Remember(value)
		}
	})
	e.popup = none
	e.focus = true
	if e.typing != nil {
		e.typing.focus = true
	}
}
func (e *Editor) press(b control) {
	if b.disabled {
		return
	}
	if b.kind != popupItem && b.kind != familyButton && b.kind != sizeButton {
		e.popup = none
	}
	switch b.kind {
	case toolButton:
		e.Activate(Tool(b.id))
	case undoButton:
		if e.typing != nil {
			e.endText(false)
		} else {
			e.Undo(false)
			e.masks = nil
		}
	case mapButton:
		e.mapVisible = !e.mapVisible
		e.layoutLong()
	case ocrButton:
		e.do(Recognize)
	case translateButton:
		e.do(Translate)
	case scrollButton:
		e.do(Scroll)
	case cancelButton:
		e.do(Cancel)
	case copyButton:
		e.do(Copy)
	case strokeButton, headButton, colorButton, solidButton:
		e.updateStyle(func(s *Style) {
			switch b.kind {
			case strokeButton:
				s.Width = b.id
			case headButton:
				s.Heads = b.id
			case colorButton:
				s.RGB = uint32(b.id)
			case solidButton:
				s.Solid = b.id == 1
			}
		})
	case deleteButton:
		e.Delete()
		e.masks = nil
	case autoButton:
		if len(e.cleared) > 0 {
			e.RestoreAuto()
		} else {
			e.RemoveAuto()
		}
		e.masks = nil
	case familyButton, sizeButton:
		if e.popup == b.kind {
			e.popup = none
			break
		}
		if b.kind == familyButton && e.fonts == nil && e.Fonts != nil {
			e.fonts = e.Fonts()
		}
		e.popup = b.kind
		e.search = ""
		e.fontIndex = 0
		e.firstRow = 0
		if e.popup == sizeButton {
			e.fontIndex = max(0, slices.Index(sizes, b.caption))
			e.firstRow = max(0, e.fontIndex-3)
		}
	case popupItem:
		e.choose(b.caption)
	case fitButton:
		e.fit(false)
	case widthButton:
		e.fit(true)
	case minusButton:
		e.zoomBy(.8, e.width/2, e.height/2)
	case plusButton:
		e.zoomBy(1.25, e.width/2, e.height/2)
	case zoomButton:
		e.zoomBy(1/(e.view.zoom*e.Options.DPI), e.width/2, e.height/2)
	}
}
func (e *Editor) layoutLong() {
	area := e.controlArea()
	w := area.W - 40
	if e.mapVisible && area.W >= 650 {
		w -= 164
	}
	e.viewport = rect(area.X+20, area.Y+58, max(10, w), max(10, area.H-166))
	e.mini = ui.Rect{}
	if e.mapVisible && area.W >= 650 {
		k := min(float32(136)/float32(e.Region.Dx()), e.viewport.H/float32(e.Region.Dy()))
		mw, mh := float32(e.Region.Dx())*k, float32(e.Region.Dy())*k
		e.mini = rect(area.X+area.W-90-mw/2, e.viewport.Y+(e.viewport.H-mh)/2, mw, mh)
	}
	if e.view.zoom == 0 {
		e.fit(true)
	}
	e.clampLong()
}
func (e *Editor) fit(width bool) {
	z := e.viewport.W / float32(e.Region.Dx())
	if !width {
		z = min(z, e.viewport.H/float32(e.Region.Dy()))
	}
	e.view = transform{x: e.viewport.X, y: e.viewport.Y, zoom: z}
	e.clampLong()
}
func (e *Editor) clampLong() {
	clip := func(offset, length, origin, span float32) float32 {
		if length < span {
			return origin + (span-length)/2
		}
		return max(origin+span-length, min(origin, offset))
	}
	e.view.x = clip(e.view.x, float32(e.Region.Dx())*e.view.zoom, e.viewport.X, e.viewport.W)
	e.view.y = clip(e.view.y, float32(e.Region.Dy())*e.view.zoom, e.viewport.Y, e.viewport.H)
}
func (e *Editor) zoomBy(k, x, y float32) {
	if k <= 0 || e.view.zoom <= 0 {
		return
	}
	minScale := min(e.viewport.W/float32(e.Region.Dx()), e.viewport.H/float32(e.Region.Dy()))
	z := max(minScale, min(max(8/e.Options.DPI, minScale), e.view.zoom*k))
	ratio := z / e.view.zoom
	e.view = transform{x: x - (x-e.view.x)*ratio, y: y - (y-e.view.y)*ratio, zoom: z}
	e.clampLong()
}
func (e *Editor) moveToMini(x, y float32) {
	if e.mini.H <= 0 {
		return
	}
	qx := max(0, min(1, (x-e.mini.X)/e.mini.W))
	qy := max(0, min(1, (y-e.mini.Y)/e.mini.H))
	e.view.x = e.viewport.X + e.viewport.W/2 - qx*e.view.zoom*float32(e.Region.Dx())
	e.view.y = e.viewport.Y + e.viewport.H/2 - qy*e.view.zoom*float32(e.Region.Dy())
	e.clampLong()
}
func (e *Editor) drawMini(p *ui.Painter, s palette) {
	r := e.mini
	if r.H <= 0 {
		return
	}
	panel(p, inset(r, -6), 9, s)
	view := transform{x: r.X, y: r.Y, zoom: r.W / float32(e.Region.Dx())}
	p.Clip(r, 3, func() {
		p.ImageRegion(e.bitmap, ui.Rect{}, r, ui.ImageOptions{})
		for _, m := range e.Marks {
			if m.Tool != Redact {
				e.paintMark(p, view, m)
			}
		}
		// Never show a reduced, unredacted version, even during a resize.
		for _, m := range e.Marks {
			if m.Tool == Redact {
				p.Fill(inset(view.box(m.Bounds()), -1.5), rgb(solidRGB), 0)
			}
		}
		if e.draft.Tool == Redact {
			p.Fill(inset(view.box(e.draft.Bounds()), -1.5), rgb(solidRGB), 0)
		}
		v := e.viewport
		a := e.view.pixel(v.X, v.Y)
		b := e.view.pixel(v.X+v.W, v.Y+v.H)
		visible := view.box(image.Rectangle{Min: a, Max: b}.Intersect(e.Region))
		boxShade(p, r, visible, ui.RGBA(20, 20, 24, .32))
		p.Stroke(visible, rgb(0xffffff), 2, 3)
		p.Stroke(visible, s.accent, 2, 1.8)
	})
}
func (e *Editor) drawGroup(p *ui.Painter, s palette, group []control) {
	for _, b := range group {
		r := b.box
		switch b.kind {
		case surface:
			panel(p, r, 9, s)
			continue
		case divider:
			p.Fill(r, s.rule, 0)
			continue
		}
		hot := e.hover.same(b)
		pressed := e.drag.kind == buttonPress && e.drag.target.same(b) && inRect(r, e.cursorX, e.cursorY)
		fg := s.buttonBackground(p, b, hot, pressed)
		e.paintButton(p, b, fg, s)
		if b.kind == toolButton && b.id == int(Redact) && len(e.cleared) == 0 && (e.scanning || e.scanWarning != "") {
			dot := rgb(0xB45309)
			if s.dark {
				dot = rgb(0xFBBF24)
			}
			if e.scanning {
				dot = s.accent
				if !p.Preferences().ReduceMotion {
					dot = dot.Alpha(.69 + .31*float32(math.Cos(float64(p.Now().UnixMilli()%1300)*math.Pi/650)))
					p.AnimationFrameRate(24)
				}
			}
			p.Fill(rect(r.X+r.W-8, r.Y+3, 5, 5), dot, 3)
		}
	}
}
func (e *Editor) drawHint(p *ui.Painter, s palette) {
	if e.button(e.cursorX, e.cursorY).same(e.hover) {
		wait := 480*time.Millisecond - p.Now().Sub(e.hoverAt)
		if wait > 0 {
			p.After(wait)
			return
		}
		r := e.hover.box
		title := e.button(e.cursorX, e.cursorY).title
		w, _ := p.MeasureText(0, ui.Span{Text: title, Size: 12})
		w += 16
		area := e.controlArea()
		y := r.Y - 35
		if y < area.Y+4 {
			y = r.Y + r.H + 9
		}
		tip := rect(max(area.X+4, min(area.X+area.W-4-w, r.X+r.W/2-w/2)), y, w, 24)
		panel(p, tip, 6, s)
		label(p, tip, title, 12, 400, s.ink)
	}
}
