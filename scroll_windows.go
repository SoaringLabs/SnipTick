package main

import (
	"errors"
	"image"
	"math"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"sniptick/internal/capture"
	"sniptick/internal/markup"
)

var (
	setAffinity      = user32.NewProc("SetWindowDisplayAffinity")
	getExtendedStyle = user32.NewProc("GetWindowLongPtrW")
	setWindowRegion  = user32.NewProc("SetWindowRgn")
	createRectRegion = gdi32.NewProc("CreateRectRgn")
	combineRegion    = gdi32.NewProc("CombineRgn")
	scrollProc       uintptr
)

type scrollCapture struct {
	session            *windowsCapture
	display            displayInfo
	area               image.Rectangle
	window             *mygo.Window
	overlay            *markup.ScrollOverlay
	cancel             chan struct{}
	finish             chan markup.ScrollAction
	showPreview        atomic.Bool
	refresh            chan struct{}
	stopped, finishing bool
	expected           int64
	start              time.Time
}

func (s *windowsCapture) startScroll(screen *captureScreen) {
	region := screen.editor.Region
	d := screen.displayInfo
	initial := screen.editor.Source.SubImage(region).(*image.RGBA)
	o := markup.NewScrollOverlay(region, float32(d.ScaleFactor), d.controlArea(), localized)
	c := &scrollCapture{session: s, display: d, area: region.Add(d.physical.Min), cancel: make(chan struct{}), finish: make(chan markup.ScrollAction, 1), refresh: make(chan struct{}, 1), overlay: o}
	s.scroll = c
	o.Perform = c.command
	o.Height = region.Dy()
	c.window = mygo.NewWindow(mygo.WindowOptions{
		Title: localized("Scrolling Screenshot"), Hidden: true, Frameless: true, AlwaysOnTop: true, SkipTaskbar: true, Transparent: true,
		DisableResize: true, DisableMove: true, DisableShadow: true, DisableMinimize: true, DisableMaximize: true,
		Position: &mygo.Point{X: d.Bounds.X, Y: d.Bounds.Y}, Width: d.Bounds.Width, Height: d.Bounds.Height, Content: captureContent(o.View),
	})
	w := c.window
	coverMonitor(w, d.physical)
	hwnd := w.NativeHandle()
	// A composited surface can show live pixels beneath a transparent opening.
	// With the software renderer the surface is opaque, even if exclusion is
	// available. Punch a real hole in that window and keep the dimmed exterior.
	software := opaqueSurface(hwnd)
	setAffinity.Call(hwnd, 0x11)
	var affinity uint32
	getAffinity.Call(hwnd, uintptr(unsafe.Pointer(&affinity)))
	if software || affinity != 0x11 {
		setAffinity.Call(hwnd, 0)
		if !c.cutOut(region) {
			c.stop()
			screen.editor.ResumeAfterScrollFailure(localized("Leave space around the selection for the scroll controls."))
			screen.window.Invalidate()
			return
		}
		if o.Inside {
			o.Preview = ui.Rect{}
			o.Visible = false
		}
		if software {
			o.Backdrop = ui.NewBitmap(screen.editor.Source)
		}
	}
	s.closeScreens()
	b := o.Bar
	w.SetInputRegion([]mygo.Rectangle{{X: int(b.X), Y: int(b.Y), Width: int(math.Ceil(float64(b.W))) + 1, Height: int(b.H) + 1}})
	w.OnClose(func(ev *mygo.CloseEvent) {
		if !c.stopped && !app.quitting {
			ev.PreventDefault()
			c.command(markup.CancelScroll)
		}
	})
	c.showPreview.Store(o.Visible)
	w.OnReadyToShow(func() {
		if c.stopped || activeCapture != s {
			return
		}
		hook, _, _ := setSubclass.Call(hwnd, scrollProc, 0x5343, 0)
		// Mouse wheels are routed to the underlying app. Keep completion keys
		// available even when that app takes focus. Release both on every exit.
		var esc, enter uintptr
		if hook != 0 {
			esc, _, _ = registerHotKey.Call(hwnd, 0x53A0, 0x4000, 0x1b)
			enter, _, _ = registerHotKey.Call(hwnd, 0x53A1, 0x4000, 0x0d)
		}
		if esc != 0 && enter != 0 {
			w.ShowInactive()
		} else {
			w.Show()
		}
		go c.run(initial)
		initial = nil
	})
}
func (c *scrollCapture) cutOut(region image.Rectangle) bool {
	d := c.display
	whole, _, _ := createRectRegion.Call(0, 0, uintptr(d.physical.Dx()), uintptr(d.physical.Dy()))
	hole, _, _ := createRectRegion.Call(uintptr(region.Min.X), uintptr(region.Min.Y), uintptr(region.Max.X), uintptr(region.Max.Y))
	if hole != 0 {
		defer deleteObject.Call(hole)
	}
	if whole == 0 {
		return false
	}
	success := false
	defer func() {
		if !success {
			deleteObject.Call(whole)
		}
	}()
	if hole == 0 {
		return false
	}
	if res, _, _ := combineRegion.Call(whole, whole, hole, 4); res == 0 {
		return false
	}
	// A legacy desktop has to leave room outside the selected pixels for
	// the action bar. Move it before applying the region if necessary.
	bar := &c.overlay.Bar
	r := c.overlay.Region
	if bar.X < r.X+r.W && bar.X+bar.W > r.X && bar.Y < r.Y+r.H && bar.Y+bar.H > r.Y {
		area := d.controlArea()
		switch {
		case r.Y-area.Y >= bar.H+1:
			bar.Y = area.Y
		case area.Y+area.H-r.Y-r.H >= bar.H+1:
			bar.Y = area.Y + area.H - bar.H
		case r.X-area.X >= bar.W+1:
			bar.X = area.X
		case area.X+area.W-r.X-r.W >= bar.W+1:
			bar.X = area.X + area.W - bar.W
		default:
			return false
		}
	}
	ok, _, _ := setWindowRegion.Call(c.window.NativeHandle(), whole, 1)
	success = ok != 0
	return success
}
func scrollHotkey(hwnd, msg, w, l, id, ref uintptr) uintptr {
	if msg == 0x312 && (w == 0x53A0 || w == 0x53A1) {
		if s := activeCapture; s != nil && s.scroll != nil && s.scroll.window.NativeHandle() == hwnd {
			if w == 0x53A0 {
				s.scroll.command(markup.CancelScroll)
			} else {
				s.scroll.command(markup.FinishScroll)
			}
			return 0
		}
	}
	v, _, _ := defSubclass.Call(hwnd, msg, w, l)
	return v
}
func (c *scrollCapture) stop() {
	if c.stopped {
		return
	}
	c.stopped = true
	close(c.cancel)
	hwnd := c.window.NativeHandle()
	unregisterHotKey.Call(hwnd, 0x53A0)
	unregisterHotKey.Call(hwnd, 0x53A1)
	removeSubclass.Call(hwnd, scrollProc, 0x5343)
	c.window.Hide()
	c.window.Destroy()
	c.session.scroll = nil
}
func (c *scrollCapture) command(a markup.ScrollAction) {
	if c.stopped || c.finishing {
		return
	}
	switch a {
	case markup.ToggleScroll:
		if c.overlay.Preview.W != 0 {
			c.overlay.Visible = !c.overlay.Visible
			c.showPreview.Store(c.overlay.Visible)
			if c.overlay.Visible {
				// Also wake the worker at the height limit, when no more frames are read.
				select {
				case c.refresh <- struct{}{}:
				default:
				}
			}
			c.window.Invalidate()
		}
	case markup.CancelScroll:
		app.settings.Update(func() {
			if !c.stopped {
				c.session.cancel()
			}
		})
	default:
		c.finishing = true
		c.expected = clipboardChangeCount()
		c.start = time.Now()
		c.finish <- a
	}
}
func (c *scrollCapture) run(initial *image.RGBA) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fail := func(err error) {
		mygo.RunOnMain(func() {
			if !c.stopped {
				c.session.fail(err)
			}
		})
	}
	reader, err := newDesktopReader(c.area)
	if err != nil {
		fail(err)
		return
	}
	defer reader.close()
	var feed capture.Stitcher
	if feed.Append(initial) != capture.Added {
		fail(errors.New("unsupported scrolling dimensions"))
		return
	}
	initial = nil
	if dwmFlush.Find() == nil {
		dwmFlush.Call()
	}
	scale := min(2., c.display.ScaleFactor)
	pw := int(math.Ceil(float64(c.overlay.Preview.W-17) * scale))
	ph := int(math.Ceil(float64(c.overlay.Preview.H-10) * scale))
	lastResult := capture.Invalid
	var lostSince time.Time
	lastHeight := 0
	previewHeight := 0
	var preview markup.ScrollPreview
	timer := time.NewTimer(0)
	defer timer.Stop()
	idle := 0
	limit := false
	for {
		var finish bool
		var command markup.ScrollAction
		select {
		case <-c.cancel:
			return
		case command = <-c.finish:
			finish = true
		case <-timer.C:
		case <-c.refresh:
		}
		state := capture.Limit
		if !limit {
			raw, err := reader.grab(0)
			if err != nil {
				fail(err)
				return
			}
			state = feed.AppendDIB(raw, c.area.Dx(), c.area.Dy())
			limit = state == capture.Limit
		}
		if finish {
			img := feed.Image()
			mygo.RunOnMain(func() {
				if c.stopped || activeCapture != c.session {
					return
				}
				c.stop()
				if command == markup.AnnotateScroll {
					c.session.annotateLong(img, c.display)
					return
				}
				doc := markup.NewDocument(img, float32(c.display.ScaleFactor))
				doc.Region = img.Bounds()
				c.session.finish(doc, c.display, translationFrame(c.display.WorkArea), markup.Copy, c.expected, c.start)
			})
			return
		}
		if state == capture.Added {
			idle = 0
		} else {
			idle++
		}
		if state == capture.Lost {
			if lostSince.IsZero() {
				lostSince = time.Now()
			}
			if time.Since(lostSince) < 230*time.Millisecond {
				state = capture.Still
			}
		} else {
			lostSince = time.Time{}
		}
		if state == capture.Still {
			state = capture.Added
		}
		show := c.showPreview.Load() && pw > 0 && ph > 0
		height := feed.Height()
		if state != lastResult || height != lastHeight || show && previewHeight != height {
			var pixels *image.RGBA
			if show && previewHeight != height {
				previewHeight = height
				pixels = preview.Tail(feed.Image(), pw, ph)
			}
			maxHeight := feed.MaxHeight()
			mygo.RunOnMain(func() {
				if c.stopped {
					return
				}
				c.overlay.Height = height
				c.overlay.Limit = maxHeight
				c.overlay.State = state
				if pixels != nil {
					if c.overlay.Bitmap == nil {
						c.overlay.Bitmap = ui.NewBitmap(pixels)
					} else {
						c.overlay.Bitmap.Update(pixels)
					}
				}
				c.window.Invalidate()
			})
			lastResult = state
			lastHeight = height
		}

		interval := time.Second / 18
		if idle > 12 {
			interval = 100 * time.Millisecond
		}
		if idle > 40 {
			interval = 180 * time.Millisecond
		}
		if !limit {
			timer.Reset(interval)
		}
	}
}
func (s *windowsCapture) annotateLong(img *image.RGBA, d displayInfo) {
	screen := &captureScreen{displayInfo: d}
	s.screens = []*captureScreen{screen}
	s.active = screen
	screen.editor = s.editor(screen, img, nil, s.styles)
	screen.editor.Long()
	s.open(screen)
}

func init() { scrollProc = windows.NewCallback(scrollHotkey) }
