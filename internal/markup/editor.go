package markup

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/capture"
)

type Action uint8

const (
	Cancel Action = iota
	Copy
	Recognize
	Translate
	Scroll
	CopyColor
	Scan
	StopScan
)

type Window struct {
	Bounds image.Rectangle
	Handle uintptr
}
type Options struct {
	WorkArea      ui.Rect // Display-local DIPs available to controls. Zero uses the full canvas.
	DefaultFont   string
	DPI           float32
	Styles        Styles
	ColorKey      byte
	TranslateOnly bool
	Windows       []Window
	Text          func(string) string
	Fonts         func() []string
	Perform       func(Action)
	OnSelect      func(handle uintptr)
	Hover         func()
}
type gestureKind uint8

const (
	idle gestureKind = iota
	selecting
	moving
	resizing
	drawing
	moveMark
	resizeMark
	pan
	navigate
	buttonPress
)

type gesture struct {
	kind                gestureKind
	handle              int
	start, last, origin image.Point
	x, y                float32
	frame               image.Rectangle
	state               edit
	target              control
	moved               bool
}
type editorText struct {
	index  int
	text   string
	anchor image.Point
	style  Style
	focus  bool
}
type Editor struct {
	receipt   bool
	receiptOK bool
	*Document
	Options
	bitmap                                  *ui.Bitmap
	masks                                   map[image.Rectangle]*ui.Bitmap
	view                                    transform
	width, height                           float32
	cursorX, cursorY                        float32
	cursor                                  image.Point
	hoverWindow                             Window
	selectedWindow                          uintptr
	active, ready, space, forceRegion, done bool
	format                                  int
	drag                                    gesture
	tool                                    Tool
	draft                                   Mark
	typing                                  *editorText
	focus                                   bool
	long, mapVisible                        bool
	viewport, mini, toolbar, strip          ui.Rect
	controls                                []control
	hover                                   control
	hoverAt                                 time.Time
	motion                                  controlAnimation
	popup                                   controlKind
	search                                  string
	fonts                                   []string
	fontIndex, firstRow                     int
	alert                                   string
	alertEnd                                time.Time
	scanning, scanned                       bool
	Color                                   string
	scanWarning                             string
	delayed                                 []scanBatch
}

func New(img *image.RGBA, opts Options) *Editor {
	if opts.DPI <= 0 {
		opts.DPI = 1
	}
	if opts.ColorKey == 0 {
		opts.ColorKey = 'C'
	}
	if opts.Text == nil {
		opts.Text = func(v string) string { return v }
	}
	opts.Styles.Validate()
	e := &Editor{Document: NewDocument(img, opts.DPI), Options: opts, bitmap: ui.NewBitmap(img), active: true, focus: true}
	e.Document.defaultFont = opts.DefaultFont
	e.view.zoom = 1 / opts.DPI
	return e
}
func (e *Editor) IsReady() bool             { return e.ready }
func (e *Editor) IsLong() bool              { return e.long }
func (e *Editor) ActiveTool() Tool          { return e.tool }
func (e *Editor) SetActive(active bool)     { e.active = active }
func (e *Editor) SetPoint(x, y float32)     { e.hoverAtPoint(x, y) }
func (e *Editor) Candidate() uintptr        { return e.hoverWindow.Handle }
func (e *Editor) Point() (float32, float32) { return e.cursorX, e.cursorY }
func (e *Editor) Long() {
	e.ready = true
	e.long = true
	e.mapVisible = true
	e.Region = e.Source.Rect
	e.view.zoom = 0
	e.active = true
	e.focus = true
}

// CompositeWindow patches occluded pixels on the capture worker. The UI
// continues to display its immutable snapshot until this one is ready.
func CompositeWindow(desktop *image.RGBA, region image.Rectangle, window *image.RGBA) *image.RGBA {
	if window == nil || region.Size() != window.Rect.Size() || region.Empty() || !region.In(desktop.Rect) {
		return nil
	}
	src := capture.Crop(desktop, desktop.Rect)
	draw.Draw(src, region.Sub(desktop.Rect.Min), window, window.Rect.Min, draw.Src)
	return src
}
func (e *Editor) SetWindowSource(img *image.RGBA) {
	if img == nil || e.selectedWindow == 0 || img.Rect != e.Source.Rect {
		return
	}
	e.Source = img
	e.bitmap = ui.NewBitmap(img)
	e.masks = nil
}
func (e *Editor) Notice(text string) {
	e.alert = text
	e.alertEnd = time.Now().Add(2400 * time.Millisecond)
}
func (e *Editor) do(action Action) {
	if e.done {
		return
	}
	if action != StopScan && action != Scan {
		if action != Cancel {
			e.endText(true)
		}
		if action == Scroll && !e.canScroll() {
			return
		}
		if e.long && action == Translate {
			return
		}
		e.done = true
	}
	if e.Perform != nil {
		e.Perform(action)
	}
}
func (e *Editor) Activate(tool Tool) {
	e.endText(true)
	e.popup = none
	if tool == e.tool {
		tool = Select
	}
	e.tool = tool
	e.Document.Selected = -1
	e.focus = true
	if tool == Redact && !e.scanned && !e.scanning {
		e.scanning = true
		e.do(Scan)
	}
}
func (e *Editor) canScroll() bool {
	return !e.long && e.selectedWindow == 0 && e.tool == Select && e.typing == nil && !e.hasVisibleMarkup() && capture.CanStitch(e.Region.Dx(), e.Region.Dy())
}

type scanBatch struct {
	areas    []image.Rectangle
	feedback string
	final    bool
}

// Accept results during a temporary drag so canceling the drag can still
// apply them. A committed crop drops the batch in resetScan.
func (e *Editor) AcceptsScan(region image.Rectangle) bool {
	return e.scanning && !e.done && (region == e.Region || e.drag.kind != idle && region == e.drag.frame)
}
func (e *Editor) ScanComplete(areas []image.Rectangle, feedback string) {
	e.ScanBatch(areas, feedback, true)
}
func (e *Editor) ScanBatch(areas []image.Rectangle, feedback string, final bool) {
	if e.done || !e.scanning {
		return
	}
	// Don't change selection indices or the undo history under a drag.
	if e.drag.kind != idle {
		e.delayed = append(e.delayed, scanBatch{areas, feedback, final})
		return
	}
	e.AutoMasks(areas, e.Styles.Tools[Redact])
	if final {
		e.scanning = false
		e.scanned = true
		e.scanWarning = feedback
		if feedback != "" {
			e.Notice(feedback)
		}
	}
}
func (e *Editor) flushScan() {
	batches := e.delayed
	e.delayed = nil
	for _, b := range batches {
		e.ScanBatch(b.areas, b.feedback, b.final)
	}
}
func (e *Editor) resetScan() {
	e.delayed = nil
	e.scanWarning = ""
	if e.scanning {
		e.do(StopScan)
	}
	e.scanning = false
	e.scanned = false
	if e.tool == Redact {
		e.scanning = true
		e.do(Scan)
	}
}
func (e *Editor) Lock(r image.Rectangle, handle uintptr) {
	r = r.Intersect(e.Source.Rect)
	if minSize(r) < max(2, round(e.Options.DPI*2)) {
		e.do(Cancel)
		return
	}
	e.Region = r
	e.ready = true
	e.selectedWindow = handle
	e.drag = gesture{}
	if e.OnSelect != nil {
		e.OnSelect(handle)
	}
	if e.TranslateOnly {
		e.do(Translate)
	}
}

func (e *Editor) hoverAtPoint(x, y float32) {
	e.cursorX, e.cursorY = x, y
	e.cursor = clipPoint(e.view.pixel(x, y), e.Source.Rect)
	if !e.ready && e.drag.kind == idle {
		e.hoverWindow = Window{}
		if e.forceRegion || e.TranslateOnly {
			return
		}
		rect := e.Source.Rect
		edge := max(1, round(e.Options.DPI*2))
		if !e.cursor.In(rect.Inset(edge)) {
			e.hoverWindow = Window{Bounds: rect}
			return
		}
		for _, w := range e.Windows {
			if e.cursor.In(w.Bounds) {
				e.hoverWindow = w
				break
			}
		}
	}
}

func clipPoint(p image.Point, r image.Rectangle) image.Point {
	return pt(clamp(p.X, r.Min.X, r.Max.X), clamp(p.Y, r.Min.Y, r.Max.Y))
}
func translateIn(r, limit image.Rectangle, delta image.Point) image.Point {
	return pt(clamp(delta.X, min(0, limit.Min.X-r.Min.X), max(0, limit.Max.X-r.Max.X)),
		clamp(delta.Y, min(0, limit.Min.Y-r.Min.Y), max(0, limit.Max.Y-r.Max.Y)))
}
func edgeHit(p image.Point, r image.Rectangle, t int) int {
	if !p.In(r.Inset(-t - 1)) {
		return -1
	}
	left, right := abs(p.X-r.Min.X) <= t, abs(p.X-r.Max.X) <= t
	top, bottom := abs(p.Y-r.Min.Y) <= t, abs(p.Y-r.Max.Y) <= t
	if left && right {
		left = p.X < r.Min.X+r.Dx()/2
		right = !left
	}
	if top && bottom {
		top = p.Y < r.Min.Y+r.Dy()/2
		bottom = !top
	}
	switch {
	case left && top:
		return 0
	case right && top:
		return 2
	case right && bottom:
		return 4
	case left && bottom:
		return 6
	case top:
		return 1
	case right:
		return 3
	case bottom:
		return 5
	case left:
		return 7
	}
	return -1
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func resize(r image.Rectangle, handle int, delta image.Point, limit image.Rectangle, low int) image.Rectangle {
	if handle == 0 || handle == 6 || handle == 7 {
		r.Min.X = clamp(r.Min.X+delta.X, limit.Min.X, r.Max.X-low)
	}
	if handle == 2 || handle == 3 || handle == 4 {
		r.Max.X = clamp(r.Max.X+delta.X, r.Min.X+low, limit.Max.X)
	}
	if handle == 0 || handle == 1 || handle == 2 {
		r.Min.Y = clamp(r.Min.Y+delta.Y, limit.Min.Y, r.Max.Y-low)
	}
	if handle == 4 || handle == 5 || handle == 6 {
		r.Max.Y = clamp(r.Max.Y+delta.Y, r.Min.Y+low, limit.Max.Y)
	}
	return r
}

func (e *Editor) hitMark(p image.Point) (int, int) {
	t := max(2, round(6/e.view.zoom))
	if e.Document.Selected >= 0 {
		i := e.Document.Selected
		m := e.Marks[i]
		if m.Tool == Arrow {
			for j, q := range []image.Point{m.A, m.B} {
				if abs(p.X-q.X) <= t && abs(p.Y-q.Y) <= t {
					return i, j
				}
			}
		} else if m.Tool != Pen && m.Tool != Text {
			if h := edgeHit(p, m.Bounds(), t); h >= 0 {
				return i, h
			}
		}
	}
	for i := len(e.Marks) - 1; i >= 0; i-- {
		m := e.Marks[i]
		if m.Hit(p, t+round(float32(m.Style.Width)*e.Options.DPI/2)) {
			return i, -1
		}
	}
	return -1, -1
}
func (e *Editor) edge() int {
	if e.long || e.selectedWindow != 0 || !e.ready {
		return -1
	}
	return edgeHit(e.cursor, e.Region, max(2, round(5/e.view.zoom)))
}
func (e *Editor) down(ev ui.InputEvent) {
	if ev.Button == 1 {
		e.do(Cancel)
		return
	}
	if ev.Button != 0 && ev.Button != 2 {
		return
	}
	if !e.active {
		e.active = true
		if e.Hover != nil {
			e.Hover()
		}
	}
	e.hoverAtPoint(ev.X, ev.Y)
	p := e.cursor
	g := gesture{origin: p, start: p, last: p, x: ev.X, y: ev.Y, frame: e.Region, handle: -1}
	if !e.ready {
		g.kind = selecting
		e.drag = g
		return
	}
	if b := e.button(ev.X, ev.Y); b.kind != none {
		g.kind = buttonPress
		g.target = b
		e.drag = g
		return
	}
	if e.popup != none {
		e.popup = none
		e.focus = true
		return
	}
	e.endText(true)
	if e.long && e.mapVisible && inRect(e.mini, ev.X, ev.Y) {
		e.moveToMini(ev.X, ev.Y)
		g.kind = navigate
		e.drag = g
		return
	}
	if e.long && (e.space || ev.Button == 2) {
		g.kind = pan
		e.drag = g
		return
	}
	if h := e.edge(); h >= 0 {
		g.kind = resizing
		g.handle = h
		e.drag = g
		e.Document.Selected = -1
		return
	}
	if !p.In(e.Region) || e.long && !inRect(e.viewport, ev.X, ev.Y) {
		e.Document.Selected = -1
		if !e.long && e.selectedWindow == 0 && len(e.Marks) == 0 {
			g.kind = selecting
			e.drag = g
			e.forceRegion = true
		}
		return
	}
	if i, h := e.hitMark(p); i >= 0 && ev.Mods&ui.Alt == 0 {
		m := e.Marks[i]
		e.Document.Selected = i
		e.tool = m.Tool
		if m.Tool == Text && ev.Clicks >= 2 {
			e.beginText(m.A, i)
			return
		}
		g.kind = moveMark
		g.state = e.snapshot()
		if h >= 0 {
			g.kind = resizeMark
			g.handle = h
		}
		e.drag = g
		return
	}
	e.Document.Selected = -1
	switch e.tool {
	case Text:
		e.beginText(p, -1)
		return
	case Select:
		if e.long {
			g.kind = pan
		} else if e.selectedWindow == 0 {
			g.kind = moving
		} else if ev.Clicks >= 2 {
			e.do(Copy)
			return
		}
		if ev.Clicks >= 2 && !e.long {
			e.do(Copy)
			return
		}
	default:
		g.kind = drawing
		e.draft = Mark{Tool: e.tool, A: p, B: p, Style: e.Styles.Tools[e.tool]}
		if e.tool == Pen {
			e.draft.Points = []image.Point{p}
		}
	}
	e.drag = g
}

func (e *Editor) move(ev ui.InputEvent) {
	if !e.active && e.drag.kind == idle {
		e.active = true
		if e.Hover != nil {
			e.Hover()
		}
	}
	e.hoverAtPoint(ev.X, ev.Y)
	g := &e.drag
	if g.kind == idle || g.kind == buttonPress {
		b := e.button(ev.X, ev.Y)
		if !e.hover.same(b) {
			e.hover = b
			e.hoverAt = ev.Time
		}
		return
	}
	p := e.cursor
	delta := p.Sub(g.start)
	if !g.moved && abs(delta.X)+abs(delta.Y) < max(1, round(2/e.view.zoom)) && g.kind != navigate {
		return
	}
	g.moved = true
	switch g.kind {
	case selecting:
		if e.space && !e.Region.Empty() {
			d := translateIn(e.Region, e.Source.Rect, p.Sub(g.last))
			e.Region = e.Region.Add(d)
			g.origin = g.origin.Add(d)
		} else {
			e.Region = image.Rect(g.origin.X, g.origin.Y, p.X, p.Y)
		}
	case resizing:
		e.Region = resize(g.frame, g.handle, delta, e.Source.Rect, max(2, round(2*e.Options.DPI)))
	case moving:
		e.Region = g.frame.Add(translateIn(g.frame, e.Source.Rect, delta))
	case pan:
		e.view.x += ev.X - g.x
		e.view.y += ev.Y - g.y
		e.clampLong()
		g.x, g.y = ev.X, ev.Y
	case navigate:
		e.moveToMini(ev.X, ev.Y)
	case moveMark, resizeMark:
		i := e.Document.Selected
		if i < 0 || i >= len(g.state.marks) {
			return
		}
		m := g.state.marks[i]
		if g.kind == moveMark {
			m = m.moved(translateIn(m.Bounds(), e.Region, delta))
		} else if m.Tool == Arrow {
			anchor, end := m.A, m.B
			if g.handle == 0 {
				anchor, end = end, anchor
			}
			q := clipPoint(end.Add(delta), e.Region)
			if ev.Mods&ui.Shift != 0 {
				q = constrainLine(anchor, q, e.Region)
			}
			if q != anchor {
				if g.handle == 0 {
					m.A = q
				} else {
					m.B = q
				}
			}
		} else {
			r := resize(m.Bounds(), g.handle, delta, e.Region, 2)
			m.A, m.B = r.Min, r.Max
		}
		m.Automatic = false
		e.Marks[i] = m
	case drawing:
		m := &e.draft
		q := clipPoint(p, e.Region)
		if ev.Mods&ui.Shift != 0 {
			switch m.Tool {
			case Arrow:
				q = constrainLine(m.A, q, e.Region)
			case Ellipse:
				q = constrainCircle(m.A, q, e.Region)
			}
		}
		if m.Tool == Pen {
			if q != m.Points[len(m.Points)-1] {
				m.Points = append(m.Points, q)
				m.A = pt(min(m.A.X, q.X), min(m.A.Y, q.Y))
				m.B = pt(max(m.B.X, q.X), max(m.B.Y, q.Y))
			}
		} else {
			m.B = q
		}
	}
	g.last = p
}

// Apply the same scale to both axes when a snapped endpoint hits the
// selection. Clamping separately would silently turn 45° into a free angle.
func constrainLine(a, b image.Point, region image.Rectangle) image.Point {
	delta := b.Sub(a)
	dx, dy := float64(delta.X), float64(delta.Y)
	angle := math.Round(math.Atan2(dy, dx)*4/math.Pi) * math.Pi / 4
	length := math.Hypot(dx, dy)
	x, y := math.Cos(angle)*length, math.Sin(angle)*length
	k := float64(1)
	limit := func(origin, lo, hi int, travel float64) {
		if travel > 1e-3 {
			k = min(k, float64(hi-origin)/travel)
		}
		if travel < -1e-3 {
			k = min(k, float64(lo-origin)/travel)
		}
	}
	limit(a.X, region.Min.X, region.Max.X, x)
	limit(a.Y, region.Min.Y, region.Max.Y, y)
	return a.Add(pt(int(math.Round(x*k)), int(math.Round(y*k))))
}
func constrainCircle(a, b image.Point, region image.Rectangle) image.Point {
	dx, dy := b.X-a.X, b.Y-a.Y
	sx, sy := sign(dx), sign(dy)
	mx, my := region.Max.X-a.X, region.Max.Y-a.Y
	if sx < 0 || dx == 0 && mx == 0 {
		sx = -1
		mx = a.X - region.Min.X
	}
	if sy < 0 || dy == 0 && my == 0 {
		sy = -1
		my = a.Y - region.Min.Y
	}
	side := min(max(abs(dx), abs(dy)), mx, my)
	return a.Add(pt(side*sx, side*sy))
}
func sign(x int) int {
	if x < 0 {
		return -1
	}
	return 1
}
func (e *Editor) up(ev ui.InputEvent) {
	if e.drag.kind == idle {
		return
	}
	if !ev.Canceled {
		e.move(ev)
	}
	g := e.drag
	e.drag = gesture{}
	defer e.flushScan()
	if ev.Canceled {
		// A focus change can deliver Space-up to another application.
		// The next gesture must start as a fresh selection or resize.
		e.space = false
		if g.kind == moveMark || g.kind == resizeMark {
			e.Marks = g.state.marks
		}
		e.Region = g.frame
		e.draft = Mark{}
		return
	}
	switch g.kind {
	case selecting:
		if g.moved {
			if !e.ready {
				e.Lock(e.Region, 0)
			} else if minSize(e.Region) < 2 {
				e.Region = g.frame
			} else {
				e.resetScan()
			}
		} else if !e.hoverWindow.Bounds.Empty() && !e.ready {
			e.Lock(e.hoverWindow.Bounds, e.hoverWindow.Handle)
		}
	case moving, resizing:
		if e.Region != g.frame {
			e.resetScan()
			e.masks = nil
		}
	case moveMark, resizeMark:
		if g.moved {
			e.remember(g.state)
			e.masks = nil
		}
	case drawing:
		m := e.draft
		e.draft = Mark{}
		if g.moved && (minSize(m.Bounds()) >= 2 || m.Tool == Arrow && m.A != m.B || m.Tool == Pen && len(m.Points) > 1) {
			e.Add(m)
		}
	case buttonPress:
		b := e.button(ev.X, ev.Y)
		if b.same(g.target) && !b.disabled {
			e.motion.released = b
			e.motion.releasedAt = time.Time{}
			e.press(b)
		}
	}
}
func (e *Editor) key(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputKeyUp {
		if ev.Key == ui.KeySpace {
			e.space = false
			return true
		}
		return false
	}
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	key, mods := ev.Key, ev.Mods
	if key == ui.KeyUnknown {
		key = ev.PhysicalKey
	}
	if key == ui.KeyEscape {
		if e.popup != none {
			e.popup = none
			e.focus = true
		} else if e.typing != nil {
			e.endText(false)
		} else {
			e.do(Cancel)
		}
		return true
	}
	if e.popup != none {
		return e.popupKey(key)
	}
	if e.typing != nil {
		return false
	}
	if key == ui.KeySpace && !ev.Repeat {
		if !e.ready && e.drag.kind == idle && !e.TranslateOnly {
			e.forceRegion = !e.forceRegion
			e.hoverAtPoint(e.cursorX, e.cursorY)
		}
		e.space = true
		return true
	}
	if !e.ready {
		if e.drag.kind != idle || ev.Repeat || mods&^ui.Shift != 0 {
			return false
		}
		if key == ui.KeyTab {
			e.format = (e.format + 1) % 3
			if mods&ui.Shift != 0 {
				e.format = (e.format + 1) % 3
			}
			return true
		}
		if mods == 0 && e.active && matchesKey(key, e.ColorKey) {
			e.Color = e.formattedColor()
			e.do(CopyColor)
			return true
		}
		return false
	}
	if e.drag.kind != idle {
		return false
	}
	// Both Enter and Ctrl+Enter confirm a completed selection on Windows.
	// Keep confirmation below the text, menu and drag guards: a key release
	// lost as the previous overlay closed must not strand the next capture.
	if key == ui.KeyEnter && mods&ui.Alt == 0 {
		e.do(Copy)
		return true
	}
	if mods&ui.Ctrl != 0 {
		switch key {
		case ui.KeyZ, ui.KeyY:
			e.Undo(key == ui.KeyY || mods&ui.Shift != 0)
			e.masks = nil
		case ui.KeyC:
			e.do(Copy)
		case ui.KeyT:
			e.do(Translate)
		case ui.KeyA:
			if e.selectedWindow == 0 && !e.long {
				e.Region = e.Source.Rect
				e.resetScan()
			}
		case ui.Key0:
			if e.long {
				e.fit(false)
			}
		case ui.Key1:
			if e.long {
				e.fit(true)
			}
		case ui.KeyEqual, ui.KeyMinus:
			k := float32(1.25)
			if key == ui.KeyMinus {
				k = .8
			}
			if e.long {
				e.zoomBy(k, e.width/2, e.height/2)
			}
		default:
			return false
		}
		return true
	}
	switch key {
	case ui.KeyBackspace, ui.KeyDelete:
		e.Delete()
		e.masks = nil
	case ui.KeyLeft, ui.KeyRight, ui.KeyDown, ui.KeyUp, ui.KeyPageDown, ui.KeyPageUp, ui.KeyHome, ui.KeyEnd:
		return e.nudge(key, mods&ui.Shift != 0)
	default:
		return false
	}
	return true
}
func matchesKey(key ui.Key, ch byte) bool {
	if ch >= 'a' && ch <= 'z' {
		ch -= 'a' - 'A'
	}
	if ch >= 'A' && ch <= 'Z' {
		return key == ui.KeyA+ui.Key(ch-'A')
	}
	return ch >= '0' && ch <= '9' && key == ui.Key0+ui.Key(ch-'0')
}
func (e *Editor) nudge(key ui.Key, shift bool) bool {
	delta := image.Point{}
	step := 1
	if shift {
		step = 10
	}
	switch key {
	case ui.KeyLeft:
		delta.X = -step
	case ui.KeyRight:
		delta.X = step
	case ui.KeyUp:
		delta.Y = -step
	case ui.KeyDown:
		delta.Y = step
	}
	if i := e.Document.Selected; i >= 0 && delta != (image.Point{}) {
		m := e.Marks[i]
		e.remember(e.snapshot())
		e.Marks[i] = m.moved(translateIn(m.Bounds(), e.Region, delta))
		e.Marks[i].Automatic = false
	} else if e.long {
		switch key {
		case ui.KeyPageDown:
			e.view.y -= e.viewport.H * .9
		case ui.KeyPageUp:
			e.view.y += e.viewport.H * .9
		case ui.KeyHome:
			e.view.y = e.viewport.Y
		case ui.KeyEnd:
			e.view.y = e.viewport.Y + e.viewport.H - float32(e.Region.Dy())*e.view.zoom
		default:
			e.view.y -= float32(delta.Y) * 25
			e.view.x -= float32(delta.X) * 25
		}
		e.clampLong()
	} else if e.selectedWindow == 0 && delta != (image.Point{}) {
		e.Region = e.Region.Add(translateIn(e.Region, e.Source.Rect, delta))
		e.resetScan()
	} else {
		return false
	}
	return true
}
func (e *Editor) Input(ev ui.InputEvent) bool {
	if e.done {
		return true
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		e.down(ev)
	case ui.InputPointerMove:
		e.move(ev)
	case ui.InputPointerUp:
		e.up(ev)
	case ui.InputScroll:
		if e.popup != none {
			e.scrollPopup(ev.DY)
			return true
		}
		if !e.long {
			return false
		}
		if ev.Mods&ui.Ctrl != 0 {
			e.zoomBy(float32(math.Exp(-float64(ev.DY)*.004)), ev.X, ev.Y)
		} else {
			e.view.x -= ev.DX
			e.view.y -= ev.DY
			e.clampLong()
		}
	case ui.InputZoom:
		if e.long {
			e.zoomBy(ev.Scale, ev.X, ev.Y)
		}
	default:
		return e.key(ev)
	}
	return true
}
func (e *Editor) formattedColor() string {
	p := e.samplePoint()
	c := e.Source.RGBAAt(p.X, p.Y)
	return ColorString(c.R, c.G, c.B, e.format)
}
func ColorString(r, g, b byte, format int) string {
	switch format {
	case 1:
		return fmt.Sprintf("rgb(%d, %d, %d)", r, g, b)
	case 2:
		x, y, z := float64(r)/255, float64(g)/255, float64(b)/255
		high, low := max(x, y, z), min(x, y, z)
		d := high - low
		l := (high + low) / 2
		h, s := 0., 0.
		if d > 0 {
			s = d / (1 - math.Abs(2*l-1))
			switch high {
			case x:
				h = (y - z) / d
			case y:
				h = 2 + (z-x)/d
			case z:
				h = 4 + (x-y)/d
			}
		}
		return fmt.Sprintf("hsl(%d, %d%%, %d%%)", (int(math.Round(h*60))+360)%360, int(math.Round(s*100)), int(math.Round(l*100)))
	}
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}
func (e *Editor) beginText(at image.Point, index int) {
	t := &editorText{index: index, anchor: at, style: e.Styles.Tools[Text], focus: true}
	if index >= 0 {
		t.style = e.Marks[index].Style
		t.text = e.Marks[index].Text
	}
	e.typing = t
}
func (e *Editor) endText(commit bool) {
	t := e.typing
	if t == nil {
		return
	}
	e.typing = nil
	e.focus = true
	if !commit {
		return
	}
	if strings.TrimSpace(t.text) == "" {
		if t.index >= 0 {
			e.Document.Selected = t.index
			e.Delete()
		}
		return
	}
	m := Mark{Tool: Text, A: t.anchor, B: t.anchor.Add(pt(max(1, e.Region.Max.X-t.anchor.X), max(1, round(float32(t.style.Size)*1.35*e.Options.DPI)))), Text: t.text, Style: t.style}
	if t.index >= 0 {
		e.remember(e.snapshot())
		e.Marks[t.index] = m
		e.Document.Selected = t.index
	} else {
		e.Add(m)
	}
}
func (e *Editor) updateStyle(editStyle func(*Style)) {
	style := e.currentStyle()
	editStyle(&style)
	e.Styles.Tools[e.tool] = style
	if e.typing != nil {
		e.typing.style = style
		return
	}
	if i := e.Document.Selected; i >= 0 && e.Marks[i].Tool == e.tool {
		e.remember(e.snapshot())
		e.Marks[i].Style = style
	} else if e.tool == Redact && slices.ContainsFunc(e.Marks, func(m Mark) bool { return m.Automatic }) {
		e.remember(e.snapshot())
		for i := range e.Marks {
			if e.Marks[i].Automatic {
				e.Marks[i].Style = style
			}
		}
	}
}
func (e *Editor) currentStyle() Style {
	if e.typing != nil {
		return e.typing.style
	}
	if i := e.Document.Selected; i >= 0 && e.Marks[i].Tool == e.tool {
		return e.Marks[i].Style
	}
	return e.Styles.Tools[e.tool]
}
