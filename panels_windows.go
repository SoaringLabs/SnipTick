package main

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"time"
	"unsafe"

	"sniptick/internal/capture"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	monitorFromWindow = user32.NewProc("MonitorFromWindow")
	monitorFromPoint  = user32.NewProc("MonitorFromPoint")
	clientToScreen    = user32.NewProc("ClientToScreen")
	doubleClickTime   = user32.NewProc("GetDoubleClickTime")
	systemMetrics     = user32.NewProc("GetSystemMetrics")
	findWindowEx      = user32.NewProc("FindWindowExW")
	getDPIForWindow   = user32.NewProc("GetDpiForWindow")
	setCapture        = user32.NewProc("SetCapture")
	releaseCapture    = user32.NewProc("ReleaseCapture")
)

func windowDisplay(handle nativeHandle) uint {
	h, _, _ := monitorFromWindow.Call(handle, 2)
	return uint(h)
}

func screenFor(id uint) mygo.Display {
	if !mygo.App.IsReady() {
		return mygo.Display{}
	}
	if id != 0 {
		for _, d := range mygo.Screen.Displays() {
			if uint(d.ID) == id {
				return d
			}
		}
	}
	return mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
}
func previewHeightLimit(display uint) int {
	h := screenFor(display).WorkArea.Height
	if h <= 0 {
		return previewMaxHeight
	}
	return max(1, min(previewMaxHeight, h-32, max(256, h*68/100)))
}

func previewFrame(area mygo.Rectangle, height int, pos previewPosition) mygo.Rectangle {
	p := pos.normalized()
	dx, dy := max(0, area.Width-previewWidth-2), max(0, area.Height-height-2)
	if p.isLeft() {
		dx = max(0, min(2, area.Width-previewWidth))
	}
	if p.isTop() {
		dy = max(0, min(2, area.Height-height))
	}
	return mygo.Rectangle{X: area.X + dx, Y: area.Y + dy, Width: previewWidth, Height: height}
}

// MyGo applies DisableMove to WM_WINDOWPOSCHANGING, including changes
// requested by SetBounds. Enable positioning only for our synchronous move.
// A preview must never acquire a system drag area or steal keyboard focus.
func positionFixedPanel(w *mygo.Window, frame mygo.Rectangle) {
	w.SetMovable(true)
	defer w.SetMovable(false)
	w.SetBounds(frame)
}

func placePreview(handle nativeHandle, display uint, height int, pos previewPosition) {
	w := app.preview
	if w == nil || w.NativeHandle() != handle {
		return
	}
	r := previewFrame(screenFor(display).WorkArea, height, pos)
	if w.Bounds() != r {
		positionFixedPanel(w, r)
	}
	w.SetAlwaysOnTop(true)
}

// The shared placement algorithm uses a positive-up Y axis. Reflect the
// desktop once, preserving negative display origins and each display's DIPs.
func translationFrame(r mygo.Rectangle) translationRect {
	return translationRect{X: float64(r.X), Y: -float64(r.Y + r.Height), W: float64(r.Width), H: float64(r.Height)}
}
func fromTranslation(r translationRect) mygo.Rectangle {
	return mygo.Rectangle{X: int(math.Round(r.X)), Y: int(math.Round(-r.Y - r.H)), Width: int(math.Round(r.W)), Height: int(math.Round(r.H))}
}
func translationVisibleFrame(display uint, anchor translationRect) translationRect {
	if display == 0 && !anchor.empty() && mygo.App.IsReady() {
		r := fromTranslation(anchor)
		display = uint(mygo.Screen.DisplayNearestPoint(mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2}).ID)
	}
	return translationFrame(screenFor(display).WorkArea)
}
func windowScreenFrame(handle nativeHandle) translationRect {
	if w := windowsWindow(handle); w != nil {
		return translationFrame(w.Bounds())
	}
	return translationRect{}
}
func setWindowScreenFrame(handle nativeHandle, frame translationRect) {
	if w := windowsWindow(handle); w != nil {
		w.SetBounds(fromTranslation(frame))
	}
}
func translationPointer() (float64, float64) {
	p := mygo.Screen.CursorScreenPoint()
	return float64(p.X), -float64(p.Y)
}
func configureTranslationWindow(handle nativeHandle) {
	if w := windowsWindow(handle); w != nil {
		w.SetAlwaysOnTop(true)
	}
}
func detachTranslationWindow(handle nativeHandle) {
	// The shared OnBlur handler owns outside clicks. A pinned translation
	// stays above other apps and must not be demoted on pinning.
	if w := windowsWindow(handle); w != nil && !app.quitting {
		w.SetAlwaysOnTop(true)
	}
}

func decodePinPixels(data []byte, size int) ([]byte, int, int) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size <= 0 || !capture.ValidSize(cfg.Width, cfg.Height) {
		return nil, 0, 0
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0
	}
	out := capture.Thumbnail(img, size, size)
	return out.Pix, out.Rect.Dx(), out.Rect.Dy()
}

type floatingPin struct {
	window                    *mygo.Window
	child                     uintptr
	width, height, stage      int
	actual, returning, hidden bool
	anim                      int
	destination, applied      mygo.Rectangle
	order                     uint64
	fade                      int
	alpha                     float32
	software                  bool
	drag                      *pinGesture
	lastDown                  time.Time
	lastPoint                 mygo.Point
	consumeUp                 bool
}
type pinGesture struct {
	frame             mygo.Rectangle
	start             mygo.Point
	display           displayInfo
	resize, left, top bool
	snapX, snapY      bool
	offset            mygo.Point
	snapAt            time.Time
	ticking           bool
}

var (
	floatingPins  = map[uintptr]*floatingPin{}
	pinCallback   = windows.NewCallback(pinMessage)
	pinFrontOrder uint64
)

func nativePinActualScale(handle nativeHandle) float32 {
	if p := floatingPins[handle]; p != nil && p.actual {
		dpi, _, _ := getDPIForWindow.Call(handle)
		return float32(dpi) / 96
	}
	return 0
}

const pinFooter = previewToolbarHeight + 1
const pinMovement = 200 * time.Millisecond

func fitPin(r, area mygo.Rectangle) mygo.Rectangle {
	factor := min(1.0, float64(area.Width)/float64(max(1, r.Width)), float64(area.Height-pinFooter)/float64(max(1, r.Height-pinFooter)))
	r.Width = max(1, int(math.Round(float64(r.Width)*factor)))
	r.Height = max(1, int(math.Round(float64(r.Height-pinFooter)*factor))+pinFooter)
	r.X = area.X + max(0, min(r.X-area.X, area.Width-r.Width))
	r.Y = area.Y + max(0, min(r.Y-area.Y, area.Height-r.Height))
	return r
}
func pinQueue(area mygo.Rectangle, pos previewPosition, height int) mygo.Rectangle {
	x, y := area.X+area.Width-previewCardWidth-18, area.Y+area.Height-height-20
	if pos.isLeft() {
		x = area.X + 18
	}
	if pos.isTop() {
		y = area.Y + 12
	}
	return mygo.Rectangle{X: x, Y: y, Width: previewCardWidth, Height: height}
}
func panelRect(r mygo.Rectangle) image.Rectangle {
	return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
}
func pinTarget(area mygo.Rectangle, corner previewPosition, height int) mygo.Rectangle {
	first := pinQueue(area, corner, height)
	dx, dy := -previewCardWidth-previewGap, -height-previewGap
	if corner.isLeft() {
		dx = -dx
	}
	if corner.isTop() {
		dy = -dy
	}
	best, lowest := first, math.MaxInt
	for row := 0; row <= area.Height/(height+previewGap); row++ {
		for col := 1; col <= max(1, (area.Width-26)/(previewCardWidth+previewGap)-1); col++ {
			r := first
			r.X += col * dx
			r.Y += row * dy
			r = fitPin(r, area)
			cost := 0
			for _, p := range floatingPins {
				if p.returning {
					continue
				}
				// Reserve the whole destination, even while the preceding
				// card is still flying in or is temporarily hidden.
				hit := panelRect(p.destination).Inset(-previewGap).Intersect(panelRect(r))
				cost += hit.Dx() * hit.Dy()
			}
			if cost < lowest {
				best, lowest = r, cost
			}
			if cost == 0 {
				return r
			}
		}
	}
	return best
}

func attachNativePin(handle nativeHandle, display uint, corner previewPosition, sourceY int, source nativeHandle, w, height, stage int) {
	win := windowsWindow(handle)
	if win == nil {
		return
	}
	area := screenFor(display).WorkArea
	dst := pinTarget(area, corner, stage+pinFooter)
	pinFrontOrder++
	p := &floatingPin{window: win, width: w, height: height, stage: stage, alpha: 1, order: pinFrontOrder, software: opaqueSurface(handle)}
	floatingPins[handle] = p
	win.SetAlwaysOnTop(true)
	// GW_CHILD can return MyGoCaption, which never receives content gestures.
	p.child, _, _ = findWindowEx.Call(handle, 0, uintptr(unsafe.Pointer(wstr("MyGoSurface"))), 0)
	if p.child == 0 {
		p.child = handle
	}
	setSubclass.Call(p.child, pinCallback, 2, handle)
	start := pinQueue(area, corner, stage+pinFooter)
	if source != 0 && app.preview != nil {
		origin := app.preview.Bounds()
		start.X = origin.X + previewPadX
		start.Y = origin.Y + sourceY
	}
	p.place(start)
	p.move(dst, pinMovement, nil)
}

func (p *floatingPin) place(r mygo.Rectangle) {
	if p.applied != r {
		p.applied = r
		positionFixedPanel(p.window, r)
	}
}

func (p *floatingPin) move(end mygo.Rectangle, duration time.Duration, done func()) {
	p.anim++
	id := p.anim
	start := p.window.Bounds()
	p.applied, p.destination = start, end
	if mygo.Theme.Preferences().ReduceMotion || p.hidden || start == end {
		duration = 0
	}
	at := time.Now()
	var tick func()
	tick = func() {
		if p.anim != id || app.quitting {
			return
		}
		if time.Since(at) >= duration {
			p.place(end)
			if done != nil {
				done()
			}
			return
		}
		t := float64(easeOut(time.Now(), at, duration))
		lerp := func(a, b int) int { return a + int(math.Round(float64(b-a)*t)) }
		p.place(mygo.Rectangle{X: lerp(start.X, end.X), Y: lerp(start.Y, end.Y), Width: lerp(start.Width, end.Width), Height: lerp(start.Height, end.Height)})
		time.AfterFunc(time.Second/90, func() { mygo.RunOnMain(tick) })
	}
	// Even an instant return must finish after the click handler leaves.
	time.AfterFunc(0, func() { mygo.RunOnMain(tick) })
}

func detachPin(handle nativeHandle) {
	if p := floatingPins[handle]; p != nil {
		p.anim++
		p.fade++
		p.cancelDrag()
		removeSubclass.Call(p.child, pinCallback, 2)
		delete(floatingPins, handle)
	}
}
func (p *floatingPin) cancelDrag() {
	p.lastDown = time.Time{}
	p.consumeUp = false
	if p.drag != nil {
		p.drag = nil
		releaseCapture.Call()
	}
}
func interruptPinGestures() {
	for _, p := range floatingPins {
		p.cancelDrag()
		// Finish a manual hide before a new screen grab, even when the
		// pin manager already considers this card hidden.
		if p.hidden && p.window.IsVisible() {
			p.fade++
			p.window.Hide()
			p.alpha = 0
		}
	}
}
func closeNativePin(handle nativeHandle) {
	if p := floatingPins[handle]; p != nil {
		p.returning = true
		if !p.hidden && !mygo.Theme.Preferences().ReduceMotion {
			r := p.window.Bounds()
			p.move(resizePin(r, int(float64(r.Width)*motionPanelExitScale), int(float64(r.Height)*motionPanelExitScale), .5, .5), motionPanelCloseMS*time.Millisecond, nil)
		}
		setPinVisible(handle, false, false)
	}
}
func returnNativePin(handle nativeHandle, display uint, corner previewPosition) {
	p := floatingPins[handle]
	if p == nil {
		return
	}
	p.cancelDrag()
	p.returning = true
	p.move(pinQueue(screenFor(display).WorkArea, corner, p.stage+pinFooter), pinMovement, func() { pinReturned(handle) })
}

func resizePin(r mygo.Rectangle, width, height int, x, y float64) mygo.Rectangle {
	r.X += int(math.Round(float64(r.Width-width) * x))
	r.Y += int(math.Round(float64(r.Height-height) * y))
	r.Width, r.Height = width, height
	return r
}
func resetPin(handle nativeHandle) {
	if p := floatingPins[handle]; p != nil {
		p.actual = false
		target := sizePinInArea(p.window.Bounds(), screenFor(windowDisplay(handle)).WorkArea, previewCardWidth, p.stage+pinFooter, .5, .5)
		p.move(target, pinMovement, nil)
	}
}
func (p *floatingPin) zoom(r mygo.Rectangle, area mygo.Rectangle, scale, x, y float64) {
	p.anim++
	p.actual = false
	scale = max(scale, 256/float64(r.Width), 90/float64(max(1, r.Height-pinFooter)))
	p.destination = sizePinInArea(r, area, int(math.Round(float64(r.Width)*scale)), int(math.Round(float64(r.Height-pinFooter)*scale))+pinFooter, x, y)
	p.place(p.destination)
}

func (p *floatingPin) snap(r, area mygo.Rectangle) mygo.Rectangle {
	x, y := 9, 9
	near := func(axis *int, values ...int) {
		for _, v := range values {
			if v*v < (*axis)*(*axis) {
				*axis = v
			}
		}
	}
	for _, other := range floatingPins {
		if p == other || other.hidden || other.returning {
			continue
		}
		o := other.applied
		if !panelRect(o).Inset(-24).Overlaps(panelRect(r)) {
			continue
		}
		near(&x, o.X-r.X, o.X+o.Width-r.X-r.Width, o.X+o.Width+10-r.X, o.X-10-r.X-r.Width)
		near(&y, o.Y-r.Y, o.Y+o.Height-r.Y-r.Height, o.Y+o.Height+10-r.Y, o.Y-10-r.Y-r.Height)
	}
	if x == 9 {
		near(&x, area.X+10-r.X, area.X+area.Width-10-r.X-r.Width)
	}
	if y == 9 {
		near(&y, area.Y+10-r.Y, area.Y+area.Height-10-r.Y-r.Height)
	}
	if x != 9 {
		r.X += x
	}
	if y != 9 {
		r.Y += y
	}
	return keepPinReachable(r, area)
}

func keepPinReachable(r, area mygo.Rectangle) mygo.Rectangle {
	r.X = max(area.X-r.Width+60, min(r.X, area.X+area.Width-60))
	r.Y = max(area.Y, min(r.Y, area.Y+area.Height-r.Height))
	return r
}

// WM_MOUSEWHEEL uses screen pixels. Button and move messages use signed
// client pixels, including negative positions while we hold mouse capture.
// GetCursorPos can be several messages ahead of a queued press or drag.
func pinPointer(hwnd, msg, lp uintptr, d displayInfo) (mygo.Point, displayInfo) {
	raw := struct{ X, Y int32 }{int32(int16(lp)), int32(int16(lp >> 16))}
	if msg != 0x20a {
		clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&raw)))
	}
	pixel := image.Pt(int(raw.X), int(raw.Y))
	if !pixel.In(d.physical) {
		monitor, _, _ := monitorFromPoint.Call(uintptr(uint32(raw.X))|uintptr(uint32(raw.Y))<<32, 2)
		if info, ok := describeDisplay(screenFor(uint(monitor))); ok {
			d = info
		} else {
			return mygo.Screen.CursorScreenPoint(), displayInfo{Display: screenFor(windowDisplay(hwnd))}
		}
	}
	delta := pixel.Sub(d.physical.Min)
	return mygo.Point{
		X: d.Bounds.X + int(math.Floor(float64(delta.X)/d.ScaleFactor)),
		Y: d.Bounds.Y + int(math.Floor(float64(delta.Y)/d.ScaleFactor)),
	}, d
}

// MyGo's surface class may deliver two down/up pairs without CS_DBLCLKS.
// Respect the user's double-click time and distance in that case too.
func (p *floatingPin) doubleClick(point mygo.Point, native bool) bool {
	now := time.Now()
	double := native
	if !double && !p.lastDown.IsZero() {
		limit, _, _ := doubleClickTime.Call()
		if now.Sub(p.lastDown) <= time.Duration(limit)*time.Millisecond {
			width, _, _ := systemMetrics.Call(36) // SM_CXDOUBLECLK
			height, _, _ := systemMetrics.Call(37)
			dx, dy := point.X-p.lastPoint.X, point.Y-p.lastPoint.Y
			double = dx >= -int(width)/2 && dx <= int(width)/2 && dy >= -int(height)/2 && dy <= int(height)/2
		}
	}
	p.lastPoint, p.lastDown = point, now
	if double {
		p.lastDown = time.Time{}
	}
	return double
}

func pinMessage(hwnd, msg, wp, lp, id, handle uintptr) uintptr {
	p := floatingPins[handle]
	if p != nil && !p.returning && !p.hidden {
		switch msg {
		case 0x201, 0x203, 0x20a:
			point, display := pinPointer(hwnd, msg, lp, displayInfo{})
			r := p.window.Bounds()
			x, y := point.X-r.X, point.Y-r.Y
			w, h := r.Width, r.Height
			if msg == 0x20a && w > 0 && h > 0 {
				p.lastDown = time.Time{}
				t := max(-.4, min(.4, float64(int16(wp>>16))/1500))
				p.zoom(r, display.WorkArea, math.Exp(t), float64(x)/float64(w), float64(y)/float64(h))
				return 0
			}
			pinFrontOrder++
			p.order = pinFrontOrder
			corner := min(x, w-x) < 9 && min(y, h-y) < 9
			imageArea := y < h-pinFooter && (y > 36 || x > 38 && x < w-38)
			handleArea := x > 38 && x < w-38 && y < 24
			background := y > h-pinFooter && x > 38 && x < w-179
			p.consumeUp = false
			if !imageArea || corner {
				p.lastDown = time.Time{}
			} else if p.doubleClick(point, msg == 0x203) {
				p.consumeUp = true
				if p.actual {
					resetPin(handle)
					return 0
				}
				p.actual = true
				k := max(1., display.ScaleFactor)
				target := sizePinInArea(r, display.WorkArea, max(256, int(float64(p.width)/k)+16), max(90, int(float64(p.height)/k)+16)+pinFooter, .5, .5)
				p.move(target, pinMovement, nil)
				return 0
			}
			if corner || background || handleArea || app.prefs.DisableImageFileDrag && imageArea {
				p.anim++
				p.destination, p.applied = r, r
				p.drag = &pinGesture{frame: r, start: point, display: display, resize: corner, left: x < w/2, top: y < h/2}
				setCapture.Call(hwnd)
				return 0
			}
		case 0x200:
			if g := p.drag; g != nil {
				if wp&1 == 0 { // A generated hover is not a drag (MK_LBUTTON).
					return 0
				}
				now, display := pinPointer(hwnd, msg, lp, g.display)
				g.display = display
				dx, dy := now.X-g.start.X, now.Y-g.start.Y
				if dx*dx+dy*dy > 16 {
					p.lastDown = time.Time{}
				}
				r := g.frame
				if g.resize {
					ax, ay := 0., 0.
					if g.left {
						dx = -dx
						ax = 1
					}
					if g.top {
						dy = -dy
						ay = 1
					}
					w, h := r.Width, r.Height-pinFooter
					factor := 1 + float64(dx*w+dy*h)/float64(w*w+h*h)
					p.zoom(r, screenFor(windowDisplay(handle)).WorkArea, factor, ax, ay)
				} else {
					r.X += dx
					r.Y += dy
					area := display.WorkArea
					if r.Width > area.Width || r.Height > area.Height {
						fit := fitPin(r, area)
						r = resizePin(r, fit.Width, fit.Height, float64(now.X-r.X)/float64(r.Width), float64(now.Y-r.Y)/float64(r.Height))
						p.actual = false
					}
					alt, _, _ := getKeyState.Call(0x12)
					p.dragTo(g, r, area, alt&0x8000 != 0)
				}
				return 0
			}
		case 0x202, 0x215, 0x1f:
			if msg == 0x202 && p.consumeUp {
				p.consumeUp = false
				return 0
			}
			if p.drag != nil {
				p.drag = nil
				if msg != 0x215 {
					releaseCapture.Call()
					return 0
				}
			}
		}
	}
	r, _, _ := defSubclass.Call(hwnd, msg, wp, lp)
	return r
}
