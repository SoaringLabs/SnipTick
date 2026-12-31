//go:build (darwin && !ios) || windows

package main

import (
	_ "embed"
	"math"
	"slices"
	"time"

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
	playPinAudio(data, pinned)
}

type pinManager struct {
	windows              []*pinWindow
	visibility, closeAll *mygo.MenuItem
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

func (p *pinWindow) handle() nativeHandle { return nativeHandle(p.window.NativeHandle()) }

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
		setPinVisible(p.handle(), show, false)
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
		interruptPinGestures()
	}
	for _, p := range a.pins.windows {
		if p.captureVisibilityChanges(start, a.prefs.HidePinsDuringCapture) {
			setPinVisible(p.handle(), !start, start)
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
		detachPin(p.handle())
	}
	a.pins.windows = nil
}

func (a *snipTick) installPinShortcut(s shortcut) bool {
	capture := a.prefs.Shortcut
	conflict := s.valid() && !capture.DoubleTap && s.Key == capture.Key && s.Modifiers == capture.Modifiers
	if s.DoubleTap || conflict || (a.translationShortcutRegistered && sameChord(s, a.prefs.TranslationShortcut)) || !registerPinShortcut(s) {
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
				a.attachPin(item, windowDisplay(nativeHandle(a.settings.NativeHandle())))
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
	var sourceWindow nativeHandle
	sourceY := 0
	if index := slices.Index(s.items, item); index >= 0 {
		sourceWindow = nativeHandle(a.preview.NativeHandle())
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
	attachNativePin(p.handle(), display, a.previewPosition(), sourceY, sourceWindow, item.width, item.height, h)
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
	closeNativePin(p.handle())
	time.AfterFunc(185*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if !a.quitting {
				detachPin(p.handle())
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
		display = windowDisplay(p.handle())
	}
	returnNativePin(p.handle(), display, a.previewPosition())
}

func (i *previewItem) resumeFromPin(now time.Time) {
	i.pinned = false
	i.setCountdownPaused(now, false)
	if delta := now.Add(5 * time.Second).Sub(i.expiresAt()); delta > 0 {
		i.pausedDuration += delta
	}
	i.reflowFrom = 0
}

func pinReturned(handle nativeHandle) {
	if app.quitting {
		return
	}
	for _, p := range app.pins.windows {
		if p.handle() != handle || !p.returning {
			continue
		}
		s := &app.previews
		if len(s.items) == 0 {
			s.display = windowDisplay(handle)
		}
		app.removePin(p)
		now := time.Now()
		p.item.resumeFromPin(now)
		s.layout(append(slices.Clone(s.items), p.item), s.heightLimit(), true, now)
		s.syncWindow(&app)
		s.schedule(&app, now)
		detachPin(handle)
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
	var actualScale float32
	if p.window != nil {
		actualScale = nativePinActualScale(p.handle())
	}
	a.pinViewAtScale(c, p, actualScale)
}

func (a *snipTick) pinViewAtScale(c *ui.Context, p *pinWindow, actualScale float32) {
	theme := applySnipTickTheme(c)
	palette := paletteForPreview(theme.Dark)
	c.Root().Background(ui.Transparent)
	w, h := c.Size()
	if outline := beginPanelOutline(c, p.window); outline != nil {
		outline.add(ui.Rect{W: w, H: h}, dsRadiusLG)
		outline.submit()
	}
	stage := h - previewToolbarHeight - 1
	item := p.item
	card := ui.Column(c).FillWidth().Shrink(0).Radius(dsRadiusLG).Clip().
		LinearGradient(ui.LinearGradient{Angle: 180, From: palette.cardTop, To: palette.cardBottom}).
		Border(1, palette.cardBorder)
	card.Height(h)
	if p.window != nil {
		if alpha := nativePinOpacity(p.handle()); alpha < 1 {
			card.Opacity(alpha)
		}
	}
	card.Children(func() {
		ui.Box(c).FillWidth().Height(stage).Shrink(0).Center().Background(palette.stageBg).InsetShadow(0, 1, 3, 0, palette.stageInset).Children(func() {
			if item.width > 0 && item.height > 0 {
				scale := min((w-16)/float32(item.width), (stage-16)/float32(item.height))
				iw, ih := max(1, scale*float32(item.width)), max(1, scale*float32(item.height))
				// A DIP window has integer edges. At fractional DPI the
				// source pixel count can fall between them. Center the exact
				// image inside the padding, also for pins smaller than the
				// minimum toolbar width.
				if actualScale > 0 {
					pw, ph := float32(item.width)/actualScale, float32(item.height)/actualScale
					if pw <= w-14 && ph <= stage-14 {
						iw, ih = pw, ph
					}
				}
				p.requestDetail(a, int(math.Ceil(float64(max(iw, ih)*max(2, actualScale)))))
				bmp := item.bitmap
				if p.detail != nil {
					bmp = p.detail
				}
				if bmp != nil {
					// Border is inside a MyGo box. Keep it outside the image
					// so an actual-size pin never filters two pixels away.
					thumb := ui.ButtonBase(c).Size(iw+2, ih+2).Radius(6).Clip().Label(localized("Screenshot Thumbnail")).Border(1, palette.thumbFrameBorder).Background(palette.thumbFrameBg)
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
