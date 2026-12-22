//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	_ "embed"
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/pin.wav
var pinSound []byte

//go:embed assets/unpin.wav
var unpinSound []byte

func (a *snipTick) playPinSound(pinned bool) {
	if !a.prefs.CaptureSound {
		return
	}
	data := unpinSound
	if pinned {
		data = pinSound
	}
	C.SNPPlayPinSound(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.bool(pinned))
}

type pinManager struct {
	windows              []*pinWindow
	visibility, closeAll *mygo.MenuItem
	direct               bool
	shortcutError        string
	shortcutRegistered   bool
}

type pinWindow struct {
	item              *previewItem
	window            *mygo.Window
	hidden, returning bool
	hiddenForCapture  bool
	detail            *ui.Bitmap
	targetPixels      int
	loading           bool
}

func (p *pinWindow) handle() C.uintptr_t { return C.uintptr_t(p.window.NativeHandle()) }

func (a *snipTick) initPinMenu() {
	a.pins.visibility = &mygo.MenuItem{Label: localized("Hide All Pins"), Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.settings.Update(a.togglePins) }}
	a.pins.closeAll = &mygo.MenuItem{Label: localized("Close All Pins"), Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) {
		a.settings.Update(func() {
			if a.capturing {
				return
			}
			for _, p := range slices.Clone(a.pins.windows) {
				a.closePin(p)
			}
		})
	}}
}

func (a *snipTick) refreshPins() {
	m := &a.pins
	if m.visibility != nil {
		m.visibility.SetVisible(len(m.windows) > 0)
		m.closeAll.SetVisible(len(m.windows) > 0)
		title := "Hide All Pins"
		if m.anyHidden() {
			title = "Show All Pins"
		}
		m.visibility.SetLabel(localized(title))
	}
	a.invalidateSettingsIfReady()
}

func (m *pinManager) anyHidden() bool {
	return slices.ContainsFunc(m.windows, func(p *pinWindow) bool { return p.hidden })
}

func (a *snipTick) togglePins() {
	if a.capturing || a.quitting {
		return
	}
	a.pins.toggleVisibility(func(p *pinWindow, show bool) {
		C.SNPSetPinVisible(p.handle(), C.bool(show), false)
	})
	a.refreshPins()
}

// In a mixed group the next toggle reveals just the previously hidden pins.
func (m *pinManager) toggleVisibility(apply func(*pinWindow, bool)) {
	show := m.anyHidden()
	for _, p := range m.windows {
		if p.returning || p.hidden != show {
			continue
		}
		p.hidden = !show
		apply(p, show)
	}
}

// Keep manually hidden pins out of capture restoration, including mixed groups.
func (a *snipTick) capturePins(start bool) {
	if start {
		C.SNPInterruptPinGestures()
	}
	for _, p := range a.pins.windows {
		if p.captureVisibilityChanges(start, a.prefs.HidePinsDuringCapture) {
			C.SNPSetPinVisible(p.handle(), C.bool(!start), C.bool(start))
		}
	}
	if !start {
		a.invalidateScreenshotWindows()
	}
}

func (p *pinWindow) captureVisibilityChanges(start, hide bool) bool {
	if start {
		if p.hidden || p.hiddenForCapture || !hide {
			return false
		}
		p.hiddenForCapture = true
		return true
	}
	restore := p.hiddenForCapture && !p.hidden
	p.hiddenForCapture = false
	return restore
}

func (a *snipTick) invalidateScreenshotWindows() {
	if a.quitting {
		return
	}
	if a.preview != nil {
		a.preview.Invalidate()
	}
	for _, p := range a.pins.windows {
		if p.window != nil {
			p.window.Invalidate()
		}
	}
}

func (a *snipTick) shutdownPins() {
	for _, p := range a.pins.windows {
		C.SNPDetachPin(p.handle())
	}
	a.pins.windows = nil
}

func (a *snipTick) installPinShortcut(s shortcut) bool {
	capture := a.prefs.Shortcut
	conflict := s.valid() && !capture.DoubleTap && s.Key == capture.Key && s.Modifiers == capture.Modifiers
	if s.DoubleTap || conflict || (a.translationShortcutRegistered && sameChord(s, a.prefs.TranslationShortcut)) || C.SNPSetPinShortcut(C.uint(s.Key), C.uint(s.Modifiers)) != 0 {
		a.pins.shortcutError = localized("Choose another key combination for pins.")
		a.invalidateSettingsIfReady()
		return false
	}
	badge := ""
	if s.valid() {
		badge = s.displayLabel()
	}
	a.pins.shortcutRegistered = s.valid()
	a.pins.shortcutError = ""
	if a.pins.visibility != nil {
		a.pins.visibility.SetBadge(badge)
	}
	return true
}

func (a *snipTick) setPinShortcut(s shortcut) {
	if a.pins.shortcutRegistered && s.Key == a.prefs.PinShortcut.Key && s.Modifiers == a.prefs.PinShortcut.Modifiers {
		a.pins.shortcutError = ""
		a.invalidateSettingsIfReady()
		return
	}
	if a.installPinShortcut(s) {
		a.status = ""
		a.prefs.PinShortcut = s
		a.savePreferences()
	}
}

//export SNPTogglePins
func SNPTogglePins() { app.togglePins() }

//export SNPRequestPin
func SNPRequestPin() { app.pins.direct = true }

func (a *snipTick) pinFor(item *previewItem) *pinWindow {
	for _, p := range a.pins.windows {
		if p.item == item {
			return p
		}
	}
	return nil
}

func (a *snipTick) recentPin(id string) *pinWindow {
	for _, p := range a.pins.windows {
		if id != "" && p.item.recentID == id {
			return p
		}
	}
	return nil
}

func (a *snipTick) pinCapture(png, pixels []byte, tw, th, w, h int, display uint, clipboard clipboardResult, shared *captureOCR) {
	item := a.previews.newItem(png, pixels, tw, th, w, h, clipboard, shared, time.Now())
	item.recentID = a.recentID(shared)
	a.previews.syncWindow(a)
	a.attachPin(item, display)
}

func (a *snipTick) recentID(ocr *captureOCR) string {
	if ocr != nil {
		for _, i := range a.recent.items {
			if i.ocr == ocr {
				return i.record.ID
			}
		}
	}
	return ""
}

func (a *snipTick) pinRecent(r *recentCaptureItem) {
	id := r.record.ID
	if p := a.recentPin(id); p != nil {
		a.returnPin(p)
		return
	}
	if r.deleting || r.pinning {
		return
	}
	for _, i := range a.previews.items {
		if i.recentID == id && i.leaveAt.IsZero() {
			a.attachPin(i, a.previews.display)
			return
		}
	}
	r.pinning = true
	a.loadRecentPNGBytes(r, func(data []byte, err error) {
		r.pinning = false
		if err != nil || len(data) == 0 {
			a.recent.setFeedback(id, recentActionPreview, localized("Couldn’t load recent captures."), true, previewSaveFeedback, time.Now())
			a.invalidateSettingsIfReady()
			return
		}
		if r.deleting || a.recent.indexByID(id) < 0 || a.recentPin(id) != nil {
			return
		}
		item := a.previews.newItem(data, nil, 0, 0, r.record.Width, r.record.Height, clipboardSkipped, r.ocr, time.Now())
		item.recentID = id
		item.capturedAt = r.record.CapturedAt
		item.bitmap = r.bitmap
		if item.ocr == nil {
			item.ocr = &captureOCR{text: r.record.OCRText}
		}
		attach := func() {
			if !a.quitting && !r.deleting && a.recent.indexByID(id) >= 0 {
				a.attachPin(item, uint(C.SNPWindowDisplayID(C.uintptr_t(a.settings.NativeHandle()))))
			}
		}
		if item.bitmap != nil {
			attach()
			return
		}
		// Establish a bounded thumbnail and stable return size before allowing zoom.
		r.pinning = true
		go func() {
			pixels, w, h := decodePinPixels(data, 2*previewThumbWidth)
			mygo.RunOnMain(func() {
				r.pinning = false
				if a.quitting {
					return
				}
				item.bitmap = bitmapFromPremultipliedRGBA(pixels, w, h)
				if item.bitmap == nil {
					a.recent.setFeedback(id, recentActionPreview, localized("Couldn’t load recent captures."), true, previewSaveFeedback, time.Now())
					a.invalidateSettingsIfReady()
					return
				}
				attach()
			})
		}()
	})
}

func (a *snipTick) attachPin(item *previewItem, display uint) {
	if a.quitting || a.capturing || a.pinFor(item) != nil || len(item.png) == 0 || !item.leaveAt.IsZero() {
		return
	}
	if prior := a.recentPin(item.recentID); prior != nil {
		return
	}
	s := &a.previews
	now := time.Now()
	var sourceWindow C.uintptr_t
	sourceY := 0
	if index := slices.Index(s.items, item); index >= 0 {
		sourceWindow = C.uintptr_t(a.preview.NativeHandle())
		visual := previewVisualItems(s.items, s.effectivePosition())
		tops, _ := previewCardPositions(visual)
		sourceY = tops[slices.Index(visual, item)] - int(s.scroll.Y) + int(item.verticalOffset(now))
		next := slices.Delete(slices.Clone(s.items), index, index+1)
		s.layout(next, s.heightLimit(), false, now)
	}
	item.pinned = true
	if item.pausedAt.IsZero() {
		item.pausedAt = now
	}
	item.dragOffset = ui.Point{}
	item.dragging = false
	p := &pinWindow{item: item}
	h := item.stageHeight()
	p.window = mygo.NewWindow(mygo.WindowOptions{
		Title: localized("Pinned"), Panel: true, Hidden: true, Frameless: true,
		Transparent: true, DisableMove: true, DisableResize: true,
		Width: previewCardWidth, Height: h + 1 + previewToolbarHeight,
		Content: ui.View(func(c *ui.Context) { a.pinView(c, p) }),
	})
	p.window.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.closePin(p)
		}
	})
	a.pins.windows = append(a.pins.windows, p)
	C.SNPAttachPin(p.handle(), C.uint(display), a.previewPosition().native(), C.int(sourceY), sourceWindow, C.int(item.width), C.int(item.height), C.int(h))
	p.window.ShowInactive()
	a.playPinSound(true)
	s.syncWindow(a)
	s.schedule(a, now)
	a.refreshPins()
}

func (a *snipTick) removePin(p *pinWindow) {
	idx := slices.Index(a.pins.windows, p)
	if idx < 0 {
		return
	}
	a.pins.windows = slices.Delete(a.pins.windows, idx, idx+1)
	a.refreshPins()
}

func (a *snipTick) closePin(p *pinWindow) {
	if a.pinFor(p.item) == nil {
		return
	}
	p.item.leaveAt = time.Now()
	a.removePin(p)
	C.SNPClosePin(p.handle())
	time.AfterFunc(185*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if !a.quitting {
				C.SNPDetachPin(p.handle())
				p.window.Destroy()
			}
		})
	})
}

func (a *snipTick) returnPin(p *pinWindow) {
	if p.returning || a.capturing {
		return
	}
	p.returning = true
	a.playPinSound(false)
	p.window.Invalidate()
	display := a.previews.display
	if len(a.previews.items) == 0 {
		display = uint(C.SNPWindowDisplayID(p.handle()))
	}
	C.SNPReturnPin(p.handle(), C.uint(display), a.previewPosition().native())
}

func (i *previewItem) resumeFromPin(now time.Time) {
	i.pinned = false
	i.setCountdownPaused(now, false)
	if delta := now.Add(5 * time.Second).Sub(i.expiresAt()); delta > 0 {
		i.pausedDuration += delta
	}
	i.reflowFrom = 0
}

//export SNPPinReturned
func SNPPinReturned(handle C.uintptr_t) {
	if app.quitting {
		return
	}
	for _, p := range app.pins.windows {
		if p.handle() != handle || !p.returning {
			continue
		}
		s := &app.previews
		if len(s.items) == 0 {
			s.display = uint(C.SNPWindowDisplayID(handle))
		}
		app.removePin(p)
		now := time.Now()
		p.item.resumeFromPin(now)
		s.layout(append(slices.Clone(s.items), p.item), s.heightLimit(), true, now)
		s.syncWindow(&app)
		s.schedule(&app, now)
		C.SNPDetachPin(handle)
		p.window.Destroy()
		return
	}
}

func (a *snipTick) screenshotWindow(item *previewItem) *mygo.Window {
	if p := a.pinFor(item); p != nil {
		return p.window
	}
	return a.preview
}

func decodePinPixels(data []byte, size int) ([]byte, int, int) {
	var w, h C.int
	ptr := C.SNPPinPixels(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.int(size), &w, &h)
	if ptr == nil {
		return nil, 0, 0
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, w*h*4), int(w), int(h)
}

// Decode only the pixels needed at the current zoom. Do not keep a decoded original per pin.
func (p *pinWindow) requestDetail(a *snipTick, size int) {
	if p.loading || p.window == nil || p.returning || !p.item.leaveAt.IsZero() {
		return
	}
	if p.item.bitmap != nil {
		bw, bh := ui.ImageSize(p.item.bitmap)
		if size <= int(max(bw, bh))+1 {
			p.detail = nil
			p.targetPixels = 0
			return
		}
	}
	size = min((size+255)/256*256, max(p.item.width, p.item.height))
	if size == p.targetPixels {
		return
	}
	p.targetPixels = size
	p.loading = true
	data := p.item.png
	go func() {
		pixels, w, h := decodePinPixels(data, size)
		mygo.RunOnMain(func() {
			p.loading = false
			if a.quitting || a.pinFor(p.item) == nil || len(pixels) == 0 {
				return
			}
			bmp := bitmapFromPremultipliedRGBA(pixels, w, h)
			if p.item.bitmap == nil {
				p.item.bitmap = bmp
			} else {
				p.detail = bmp
			}
			p.window.Invalidate()
		})
	}()
}

func (a *snipTick) pinView(c *ui.Context, p *pinWindow) {
	theme := applySnipTickTheme(c)
	palette := paletteForPreview(theme.Dark)
	c.Root().Background(ui.Transparent)
	w, h := c.Size()
	stage := h - previewToolbarHeight - 1
	item := p.item
	card := ui.Column(c).FillWidth().Shrink(0).Radius(dsRadiusLG).Clip().
		LinearGradient(ui.LinearGradient{Angle: 180, From: palette.cardTop, To: palette.cardBottom}).
		Border(1, palette.cardBorder)
	card.Height(h)
	card.Children(func() {
		ui.Box(c).FillWidth().Height(stage).Shrink(0).Center().Background(palette.stageBg).InsetShadow(0, 1, 3, 0, palette.stageInset).Children(func() {
			if item.width > 0 && item.height > 0 {
				scale := min((w-16)/float32(item.width), (stage-16)/float32(item.height))
				iw, ih := max(1, scale*float32(item.width)), max(1, scale*float32(item.height))
				p.requestDetail(a, int(math.Ceil(float64(max(iw, ih)*2))))
				bmp := item.bitmap
				if p.detail != nil {
					bmp = p.detail
				}
				if bmp != nil {
					thumb := ui.ButtonBase(c).Size(iw, ih).Radius(6).Clip().Label(localized("Screenshot Thumbnail")).Border(1, palette.thumbFrameBorder).Background(palette.thumbFrameBg)
					if a.prefs.DisableImageFileDrag {
						thumb.Cursor(ui.CursorGrab)
					} else {
						a.enableThumbnailDrag(thumb, item)
					}
					thumb.Children(func() { ui.Image(c, bmp).Fill().Fit(ui.Contain) })
				}
			}
			previewStatus(c, item, palette)
			a.previewPinButton(c, item, palette, true)
			a.previewCloseButton(c, item, palette, theme.Accent, c.Preferences().ReduceMotion)
			if !a.prefs.DisableImageFileDrag {
				_, _, inside := c.Root().PointerPosition()
				var reveal float32
				if inside && !p.returning {
					reveal = 1
				}
				if !c.Preferences().ReduceMotion {
					reveal = card.AnimateTo("pin-handle", reveal, ui.Animation{Duration: 150 * time.Millisecond, Ease: dsEaseOut})
				}
				ui.Box(c).Absolute().Top(0).Left(38).Right(38).Height(24).Center().
					Cursor(ui.CursorGrab).Opacity(reveal).Children(func() {
					ui.Box(c).Width(36).Height(4).Radius(2).Background(palette.textMuted)
				})
			}
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(palette.toolbarDivider)
		a.previewToolbar(c, item, palette, theme.Accent)
		// Match the native 9-point resize targets without covering either button.
		ui.Box(c).Absolute().Left(0).Top(0).Size(9, 9).Cursor(ui.CursorResizeNWSE)
		ui.Box(c).Absolute().Right(0).Top(0).Size(9, 9).Cursor(ui.CursorResizeNESW)
		ui.Box(c).Absolute().Left(0).Bottom(0).Size(9, 9).Cursor(ui.CursorResizeNESW)
		ui.Box(c).Absolute().Right(0).Bottom(0).Size(9, 9).Cursor(ui.CursorResizeNWSE)
	})
}
