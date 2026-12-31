package main

import (
	"encoding/json"
	"errors"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"sniptick/internal/capture"
	"sniptick/internal/markup"
)

// The session, editor and windows are main-thread owned. Each asynchronous
// response checks identity before it can affect this or a subsequent capture.
var activeCapture *windowsCapture
var windowReadSlots = make(chan struct{}, 2)

type windowsCapture struct {
	owner     uintptr
	key       byte
	translate bool
	screens   []*captureScreen
	active    *captureScreen
	catalog   []visibleWindow
	styles    markup.Styles
	scroll    *scrollCapture
	scanID    uint64
	waiting   bool
	pending   func()
}
type captureScreen struct {
	displayInfo
	window *mygo.Window
	editor *markup.Editor
}

func loadMarkupStyles(path string) markup.Styles {
	styles := markup.DefaultStyles()
	if path != "" {
		if data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "markup.json")); err == nil {
			if json.Unmarshal(data, &styles) != nil {
				styles = markup.DefaultStyles()
			}
		}
	}
	styles.Validate()
	return styles
}
func persistMarkupStyles(styles markup.Styles) {
	if app.prefsPath == "" {
		return
	}
	dir := filepath.Dir(app.prefsPath)
	data, err := json.Marshal(styles)
	if err != nil {
		return
	}
	go func() {
		if os.MkdirAll(dir, 0700) == nil {
			_ = writeAtomicPrivateFile(dir, "markup.json", data)
		}
	}()
}

func beginNativeSelection(_ bool, mode selectionMode, settings nativeHandle, key byte) {
	if activeCapture != nil {
		return
	}
	s := &windowsCapture{owner: settings, key: key, translate: mode == selectionTranslate}
	activeCapture = s
	var displays []displayInfo
	mouse := cursorPixels()
	for _, d := range mygo.Screen.Displays() {
		if display, ok := describeDisplay(d); ok {
			if mouse.In(display.physical) {
				displays = append([]displayInfo{display}, displays...)
			} else {
				displays = append(displays, display)
			}
		}
	}
	path := app.prefsPath
	go func() {
		// Drain hide/position changes for the preview, translations and pins before
		// taking an immutable snapshot. Never wait for DWM on the event thread.
		if dwmFlush.Find() == nil {
			dwmFlush.Call()
		}
		catalog := getCatalog(settings)
		styles := loadMarkupStyles(path)
		var screens []*captureScreen
		for _, d := range displays {
			img, err := capturePixels(d.physical, 0)
			if err != nil {
				continue
			}
			screen := &captureScreen{displayInfo: d}
			screen.editor = s.editor(screen, img, targets(catalog, d.physical), styles)
			screens = append(screens, screen)
		}
		mygo.RunOnMain(func() {
			if activeCapture != s || app.quitting {
				return
			}
			if len(screens) == 0 {
				s.fail(errors.New("no screen could be captured"))
				return
			}
			s.screens = screens
			s.active = screens[0]
			s.catalog = catalog
			s.styles = styles
			mouse := cursorPixels()
			for _, screen := range screens {
				if mouse.In(screen.physical) {
					s.active = screen
				}
			}
			for _, screen := range screens {
				p := mouse.Sub(screen.physical.Min)
				screen.editor.SetActive(screen == s.active)
				screen.editor.SetPoint(float32(float64(p.X)/screen.ScaleFactor), float32(float64(p.Y)/screen.ScaleFactor))
				s.open(screen)
			}
		})
	}()
}
func (s *windowsCapture) editor(screen *captureScreen, src *image.RGBA, targets []markup.Window, styles markup.Styles) *markup.Editor {
	return markup.New(src, markup.Options{
		WorkArea: screen.controlArea(),
		DPI:      float32(screen.ScaleFactor), DefaultFont: desktopFont, Styles: styles, ColorKey: s.key, TranslateOnly: s.translate, Windows: targets, Text: localized, Fonts: localFontFamilies,
		Hover:    func() { s.activate(screen) },
		OnSelect: func(h uintptr) { s.selected(screen, h) },
		Perform:  func(a markup.Action) { s.action(screen, a) },
	})
}
func (s *windowsCapture) open(screen *captureScreen) {
	b := screen.Bounds
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: localized("Screenshot"), Position: &mygo.Point{X: b.X, Y: b.Y}, Width: b.Width, Height: b.Height,
		Hidden: true, Frameless: true, AlwaysOnTop: true, SkipTaskbar: true, DisableMove: true, DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true, DisableShadow: true,
		Content: captureContent(screen.editor.View),
	})
	screen.window = w
	// Set the exact physical display bounds. Conversion of the right/bottom
	// edges to integer DIPs would otherwise leave a one-pixel gap at 125%.
	coverMonitor(w, screen.physical)
	w.OnReadyToShow(func() {
		if !s.live(screen) {
			return
		}
		if screen == s.active {
			w.Show()
			w.Focus()
		} else if !s.active.editor.IsReady() {
			w.ShowInactive()
		}
	})
	w.OnClose(func(ev *mygo.CloseEvent) {
		if s.live(screen) && !app.quitting {
			ev.PreventDefault()
			app.settings.Update(func() {
				if s.live(screen) {
					s.cancel()
				}
			})
		}
	})
}

var setWindowPos = user32.NewProc("SetWindowPos")

func coverMonitor(w *mygo.Window, r image.Rectangle) {
	const swpNoActivate = 0x10
	// MyGo also applies the movement lock to native SetWindowPos calls.
	w.SetMovable(true)
	defer w.SetMovable(false)
	setWindowPos.Call(w.NativeHandle(), ^uintptr(0), uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), swpNoActivate)
}
func (s *windowsCapture) live(screen *captureScreen) bool {
	return activeCapture == s && !app.quitting && screen.window != nil && !screen.window.IsDestroyed()
}
func (s *windowsCapture) activate(screen *captureScreen) {
	if !s.live(screen) || s.active == screen || s.active.editor.IsReady() {
		return
	}
	old := s.active
	s.active = screen
	old.editor.SetActive(false)
	old.window.Invalidate()
	screen.editor.SetActive(true)
	screen.window.Update(func() {
		if s.live(screen) && s.active == screen && !screen.window.IsFocused() {
			screen.window.Focus()
		}
	})
}
func (s *windowsCapture) selected(screen *captureScreen, h uintptr) {
	if !s.live(screen) {
		return
	}
	s.active = screen
	for _, x := range s.screens {
		if x != screen && x.window != nil {
			x.window.Hide()
			x.window.Destroy()
			x.window = nil
			x.editor = nil
		}
	}
	s.screens = []*captureScreen{screen}
	if h == 0 {
		return
	}
	target, covered := occludedWindow(s.catalog, h, screen.physical)
	if target.handle == 0 || target.protected {
		s.waiting = true
		app.settings.Update(func() {
			if s.live(screen) {
				s.fail(errors.New("window unavailable for capture"))
			}
		})
		return
	}
	if !covered {
		return
	}
	// PrintWindow can block in another process. Limit concurrency and observe
	// a deadline without ever blocking the UI thread or queuing stale exports.
	s.waiting = true
	type response struct {
		img *image.RGBA
		err error
	}
	done := make(chan response, 1)
	desktop, region := screen.editor.Source, screen.editor.Region
	select {
	case windowReadSlots <- struct{}{}:
		go func() {
			defer func() { <-windowReadSlots }()
			img, err := readWindow(target, screen.physical)
			if err == nil {
				img = markup.CompositeWindow(desktop, region, img)
				if img == nil {
					err = errors.New("selected window changed")
				}
			}
			done <- response{img, err}
		}()
	default:
		done <- response{err: errors.New("window capture still busy")}
	}
	go func() {
		var res response
		select {
		case res = <-done:
		case <-time.After(1500 * time.Millisecond):
			res.err = errors.New("window didn't respond")
		}
		mygo.RunOnMain(func() {
			if !s.live(screen) {
				return
			}
			if res.err != nil {
				s.fail(res.err)
				return
			}
			screen.editor.SetWindowSource(res.img)
			screen.window.Invalidate()
			s.waiting = false
			if pending := s.pending; pending != nil {
				s.pending = nil
				pending()
			}
		})
	}()
}

func (s *windowsCapture) action(screen *captureScreen, action markup.Action) {
	if !s.live(screen) {
		return
	}
	expected := clipboardChangeCount()
	started := time.Now()
	run := func() {
		if !s.live(screen) {
			return
		}
		e := screen.editor
		switch action {
		case markup.Cancel:
			s.cancel()
		case markup.Scan:
			s.scan(screen)
		case markup.StopScan:
			s.cancelScan()
		case markup.Scroll:
			s.startScroll(screen)
		case markup.CopyColor:
			res := putText(s.owner, e.Color, expected)
			if res == clipboardCopied {
				app.notifySyncedColor(e.Color)
			}
			e.ColorReceipt(res == clipboardCopied)
			screen.window.Invalidate()
			time.AfterFunc(440*time.Millisecond, func() {
				mygo.RunOnMain(func() {
					if s.live(screen) {
						s.cancel()
					}
				})
			})
		default:
			doc := e.Freeze()
			anchor := screen.anchor(doc.Region)
			if e.IsLong() {
				anchor = translationFrame(screen.WorkArea)
			}
			s.closeScreens()
			s.finish(doc, screen.displayInfo, anchor, action, expected, started)
		}
	}
	// Defer teardown past the event callback, including an automatic translation
	// that can complete during the initial mouse-up.
	app.settings.Update(func() {
		if !s.live(screen) {
			return
		}
		if s.waiting && action != markup.Cancel && action != markup.StopScan {
			s.pending = run
			return
		}
		run()
	})
}
func (screen *captureScreen) anchor(r image.Rectangle) translationRect {
	d := screen.ScaleFactor
	return translationFrame(mygo.Rectangle{X: screen.Bounds.X + int(math.Round(float64(r.Min.X)/d)), Y: screen.Bounds.Y + int(math.Round(float64(r.Min.Y)/d)), Width: int(math.Round(float64(r.Dx()) / d)), Height: int(math.Round(float64(r.Dy()) / d))})
}
func (s *windowsCapture) closeScreens() {
	s.cancelScan()
	if s.active != nil && s.active.editor != nil {
		next := s.active.editor.Styles
		if s.styles.Tools != next.Tools || !slices.Equal(s.styles.Recent, next.Recent) {
			persistMarkupStyles(next)
		}
		s.styles = next
	}
	for _, screen := range s.screens {
		if screen.window != nil {
			screen.window.Hide()
			screen.window.Destroy()
			screen.window = nil
		}
		screen.editor = nil
	}
	s.screens = nil
	s.active = nil
	s.catalog = nil
	s.pending = nil
}
func (s *windowsCapture) cancel() {
	if activeCapture != s {
		return
	}
	activeCapture = nil
	if s.scroll != nil {
		s.scroll.stop()
	}
	s.closeScreens()
	if !app.quitting {
		cancelSelection()
	}
}
func stopNativeSelection() {
	if s := activeCapture; s != nil {
		s.cancel()
	}
}
func (s *windowsCapture) fail(err error) {
	if activeCapture != s {
		return
	}
	activeCapture = nil
	if s.scroll != nil {
		s.scroll.stop()
	}
	s.closeScreens()
	app.cancelRedactionAIPreparation()
	app.result(nil, nil, 0, 0, 0, 0, 0, clipboardFailed, err.Error())
}
func (s *windowsCapture) finish(doc *markup.Document, d displayInfo, anchor translationRect, action markup.Action, expected int64, started time.Time) {
	if activeCapture != s {
		return
	}
	go func() {
		img := doc.Export()
		if img == nil {
			mygo.RunOnMain(func() { s.fail(errors.New("empty selection")) })
			return
		}
		var data []byte
		var err error
		var thumb *image.RGBA
		result := clipboardSkipped
		if action == markup.Copy {
			data, thumb, result, err = encodeAndCopy(s.owner, img, expected, s.valid)
		} else {
			data, err = capture.Encode(img)
		}
		if err != nil {
			mygo.RunOnMain(func() { s.fail(err) })
			return
		}
		var bitmap *ui.Bitmap
		if action == markup.Recognize {
			bitmap = ui.NewBitmap(img)
		}
		mygo.RunOnMain(func() {
			if activeCapture != s || app.quitting {
				return
			}
			activeCapture = nil
			app.cancelRedactionAIPreparation()
			switch action {
			case markup.Recognize:
				finishSelectionForText()
				showScreenshotText(data, bitmap, d)
			case markup.Translate:
				app.finishCapture()
				app.captureTranslation(false)
				app.presentTranslationCard(started, data, uint(d.ID), anchor)
			default:
				app.result(data, thumb.Pix, thumb.Rect.Dx(), thumb.Rect.Dy(), img.Rect.Dx(), img.Rect.Dy(), uint(d.ID), result, "")
			}
		})
	}()
}
func (s *windowsCapture) valid() bool {
	ok := false
	mygo.RunOnMain(func() { ok = activeCapture == s && !app.quitting })
	return ok
}

type logFont struct {
	Height, Width, Escapement, Orientation, Weight                                     int32
	Italic, Underline, StrikeOut, Charset, OutPrecision, ClipPrecision, Quality, Pitch byte
	Face                                                                               [32]uint16
}

var (
	enumFonts    = gdi32.NewProc("EnumFontFamiliesExW")
	fontCallback = windows.NewCallback(func(font *logFont, _ uintptr, _ uintptr, ptr *map[string]bool) uintptr {
		name := windows.UTF16ToString(font.Face[:])
		if name != "" && !strings.HasPrefix(name, "@") {
			(*ptr)[name] = true
		}
		return 1
	})
	cachedFontNames []string
)

func localFontFamilies() []string {
	if cachedFontNames != nil {
		return cachedFontNames
	}
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer releaseDC.Call(0, dc)
	var f logFont
	f.Charset = 1
	names := map[string]bool{}
	enumFonts.Call(dc, uintptr(unsafe.Pointer(&f)), fontCallback, uintptr(unsafe.Pointer(&names)), 0)
	for name := range names {
		cachedFontNames = append(cachedFontNames, name)
	}
	slices.Sort(cachedFontNames)
	return cachedFontNames
}
