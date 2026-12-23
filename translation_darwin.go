//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework NaturalLanguage
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

const (
	translationBodyFontSize            = 15
	translationBodyLineHeight          = 1.56
	translationCardWidth               = 512
	translationInitialCardHeight       = 256
	translationMinCardWidth            = 320
	translationWindowWidth             = translationCardWidth + 2*previewPadX
	translationShadowHeight            = previewPadTop + previewPadBottom
	translationHeaderHeight            = 42
	translationFooterHeight            = 40
	translationCardInset               = 9
	translationReadingPadY             = 12
	translationReadingPadX             = 14
	translationMinCardHeight           = 156
	translationMaxCardHeight           = 440
	translationDropdownMinWindowHeight = 320
	translationDismissGuard            = 180 * time.Millisecond
)

type translationController struct {
	timing           *translationTiming
	stream           *translationStream
	owner            *snipTick
	window           *mygo.Window
	png              []byte
	displayID        uint
	anchor           translationRect
	pinned           bool
	hiddenForCapture bool
	openedAt         time.Time

	target         translationTarget // Snapshot the preference for this card only.
	requestID      uint64
	cancel         context.CancelFunc
	loading        bool
	result         aiTranslation
	errKind        translationErrorKind
	modelBadge     string
	showOriginal   bool
	comparison     translationComparison
	bottomAnchored bool

	copiedAt   time.Time
	copyFailed bool

	manualHeight   int
	resizeDrag     *translationResizeDrag
	appliedCardH   int
	appliedWinH    int
	resizeQueued   bool
	dropdownOpened bool
}

func (t *translationController) handle() C.uintptr_t {
	if t.window == nil {
		return 0
	}
	return C.uintptr_t(t.window.NativeHandle())
}

func detectTranslationLanguage(text string) string {
	input := C.CString(text)
	defer C.free(unsafe.Pointer(input))
	language := C.SNPTranslationLanguage(input)
	if language == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(language))
	return canonicalLanguageKey(C.GoString(language))
}

func (t *translationController) cancelTranslationJob() {
	// Invalidate callbacks already queued on the main thread, even on close.
	t.requestID++
	t.timing = nil
	t.stream = nil
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.loading = false
}

func (a *snipTick) transientTranslation() *translationController {
	if a.translation == nil {
		a.translation = &translationController{owner: a}
	}
	return a.translation
}

func (a *snipTick) shutdownTranslation() {
	if a.translation != nil {
		a.translation.destroyTranslation()
		a.translation = nil
	}
	for t := range a.translationPins {
		t.destroyTranslation()
	}
	clear(a.translationPins)
	// Only quit waits for workers. All windows share one deadline, including
	// translations whose cards were already closed.
	if len(a.codexTranslations) > 0 {
		timeout := time.NewTimer(codexInterruptGrace)
		defer timeout.Stop()
		for done := range a.codexTranslations {
			select {
			case <-done:
			case <-timeout.C:
				return
			}
		}
	}
}

func (t *translationController) destroyTranslation() {
	t.cancelTranslationJob()
	if t.window != nil {
		C.SNPDetachTranslationWindow(t.handle())
		w := t.window
		t.window = nil
		w.Destroy()
	}
}

func (t *translationController) closeTranslationCard() {
	t.cancelTranslationJob()
	t.png = nil
	if t.pinned {
		delete(t.owner.translationPins, t)
		// Defer native destruction until the close button or window callback returns.
		if t.window != nil {
			go mygo.RunOnMain(t.destroyTranslation)
		}
	}
	t.pinned = false
	t.hiddenForCapture = false
	t.showOriginal = false
	t.comparison = translationComparison{}
	t.dropdownOpened = false
	t.result = aiTranslation{}
	t.errKind = translationErrNone
	if t.window != nil {
		t.window.Hide()
	}
}

func (t *translationController) dismissUnpinnedTranslationCard() {
	if t.owner.quitting || t.window == nil || !t.window.IsVisible() || t.pinned {
		return
	}
	if time.Since(t.openedAt) < translationDismissGuard {
		return
	}
	t.closeTranslationCard()
}

//export SNPTranslationOutsideClicked
func SNPTranslationOutsideClicked(handle C.uintptr_t) {
	if t := app.translation; t != nil && t.handle() == handle {
		t.dismissUnpinnedTranslationCard()
	}
}

func (a *snipTick) captureTranslation(start bool) {
	if a.translation != nil {
		a.translation.captureCard(start)
	}
	for t := range a.translationPins {
		t.captureCard(start)
	}
}

func (t *translationController) captureCard(start bool) {
	if t.window == nil {
		return
	}
	if start {
		if !t.pinned {
			if t.window.IsVisible() {
				t.closeTranslationCard()
			}
			return
		}
		if t.owner.prefs.HidePinsDuringCapture && t.window.IsVisible() && !t.hiddenForCapture {
			t.hiddenForCapture = true
			t.window.Hide()
		}
		return
	}
	if t.hiddenForCapture {
		t.hiddenForCapture = false
		if t.pinned && len(t.png) > 0 {
			t.window.ShowInactive()
		}
	}
}

func translationVisibleFrame(displayID uint, anchor translationRect) translationRect {
	var x, y, w, h C.double
	C.SNPGetTranslationScreenVisibleFrame(
		C.uint(displayID),
		C.double(anchor.X), C.double(anchor.Y), C.double(anchor.W), C.double(anchor.H),
		&x, &y, &w, &h,
	)
	return translationRect{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}
}

func windowScreenFrame(handle C.uintptr_t) translationRect {
	var x, y, w, h C.double
	C.SNPGetWindowScreenFrame(handle, &x, &y, &w, &h)
	return translationRect{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}
}

// Placement uses the visible card. AppKit frames include the shadow gutter
// and use a bottom-left origin, so resize in card coordinates as well.
func translationWindowFrame(card translationRect) translationRect {
	return translationRect{card.X - previewPadX, card.Y - previewPadBottom, card.W + 2*previewPadX, card.H + translationShadowHeight}
}

func translationContentFrame(window translationRect) translationRect {
	return translationRect{window.X + previewPadX, window.Y + previewPadBottom, window.W - 2*previewPadX, window.H - translationShadowHeight}
}

// Start after desktop capture has been dispatched. A canceled selection
// leaves at most one hidden, empty card and no active Codex preparation.
func (a *snipTick) prepareTranslationShortcut() {
	a.cancelRedactionAIPreparation()
	if conn, ok := a.readyAIConnection(); ok && conn.Protocol == aiCodex {
		a.redactionCodex = (aiCodexBackend{email: conn.Account}).prepareShortcut()
	}
	go localOCR.warm()
	card := a.transientTranslation()
	go mygo.RunOnMain(func() {
		if !a.quitting && a.capturing && a.translation == card && card.window == nil {
			card.ensureTranslationWindow()
		}
	})
}

func (t *translationController) ensureTranslationWindow() {
	if t.window != nil {
		return
	}
	t.appliedCardH = translationInitialCardHeight
	t.appliedWinH = translationInitialCardHeight
	t.window = mygo.NewWindow(mygo.WindowOptions{
		Title:          localized(appDisplayName() + " Translation"),
		Panel:          true,
		Hidden:         true,
		Frameless:      true,
		Transparent:    true,
		DisableResize:  true,
		UseContentSize: true,
		Width:          translationWindowWidth,
		Height:         translationInitialCardHeight + translationShadowHeight,
		Content:        ui.View(t.translationCardView),
	})
	C.SNPConfigureTranslationWindow(t.handle(), previewPadX, previewPadTop, previewPadBottom)
	// New windows always start pinned. Only unpinning needs outside-click monitors.
	C.SNPDetachTranslationWindow(t.handle())
	t.window.OnBlur(func() {
		t.dismissUnpinnedTranslationCard()
	})
	t.window.OnFocus(func() {
		if t.errKind == translationErrNoAI && len(t.png) > 0 && !t.loading {
			if _, ready := t.owner.readyAIConnection(); ready {
				t.startTranslationRequest()
				return
			}
		}
		if t.window != nil {
			t.window.Invalidate()
		}
	})
	t.window.OnClose(func(event *mygo.CloseEvent) {
		if !t.owner.quitting {
			event.PreventDefault()
			t.closeTranslationCard()
		}
	})
}

// Every new selection starts pinned, including one that reuses a temporary
// window. Only an explicit pin toggle should play a sound.
func (t *translationController) prepareTranslationCard(png []byte, displayID uint, anchor translationRect) {
	t.pinTranslation()
	t.manualHeight = 0
	t.bottomAnchored = false
	t.resizeDrag = nil
	// Callers pass read-only screenshot bytes (copied from C, loaded from disk,
	// or owned immutably by previewItem). Share them instead of cloning.
	t.png = png
	t.target = t.owner.prefs.TranslationTarget.normalized()
	t.displayID = displayID
	t.anchor = anchor
	t.hiddenForCapture = false
	t.showOriginal = t.owner.prefs.TranslationShowOriginal
	t.comparison = translationComparison{}
	t.dropdownOpened = false
	t.result = aiTranslation{}
	t.errKind = translationErrNone
	t.copiedAt = time.Time{}
	t.copyFailed = false
	t.openedAt = time.Now()
}

func (a *snipTick) presentTranslationCard(started time.Time, png []byte, displayID uint, anchor translationRect) {
	if a.quitting || len(png) == 0 {
		return
	}
	t := a.transientTranslation()
	t.prepareTranslationCard(png, displayID, anchor)
	// OCR and connection setup can run while AppKit creates and places the
	// card. All result callbacks are serialized on this same main thread.
	t.startTranslationRequestAt(started)
	t.ensureTranslationWindow()
	initialH := translationInitialCardHeight
	t.appliedCardH = initialH
	t.appliedWinH = initialH
	visible := translationVisibleFrame(displayID, anchor)
	card := computeTranslationCardFrame(visible, anchor, translationCardWidth, float64(initialH))
	var pinned []translationRect
	for pin := range a.translationPins {
		if pin != t && pin.window != nil {
			pinned = append(pinned, translationContentFrame(windowScreenFrame(pin.handle())))
		}
	}
	placed := translationWindowFrame(offsetTranslationCard(card, visible, pinned))
	C.SNPSetWindowScreenFrame(t.handle(), C.double(placed.X), C.double(placed.Y), C.double(placed.W), C.double(placed.H))

	t.window.Invalidate()
	t.window.Show()
	t.window.Focus()
}

// Repeated translations of the same selection should leave earlier title bars reachable.
func offsetTranslationCard(card, visible translationRect, pinned []translationRect) translationRect {
	if len(pinned) == 0 || visible.empty() {
		return card
	}
	const step = 44
	// Near the Dock, expanding a short loading card pushes its header up.
	// Reserve that path and stagger horizontally before trying another row.
	grownTop := visible.Y + translationScreenMargin + translationMaxCardHeight
	free := func(next translationRect) bool {
		return !slices.ContainsFunc(pinned, func(r translationRect) bool {
			return r.maxY() > visible.Y && r.Y < visible.maxY() && math.Abs(next.X-r.X) < step &&
				max(r.maxY(), grownTop) > next.maxY()-step && r.maxY() < max(next.maxY(), grownTop)+step
		})
	}
	if free(card) {
		return card
	}
	for distance := float64(step); distance <= max(visible.W, visible.H); distance += step {
		for _, delta := range []float64{-distance, distance} {
			next := card
			next.X += delta
			if next.X >= visible.X+translationScreenMargin && next.maxX() <= visible.maxX()-translationScreenMargin && free(next) {
				return next
			}
			next = card
			next.Y += delta
			if next.Y >= visible.Y+translationScreenMargin && next.maxY() <= visible.maxY()-translationScreenMargin && free(next) {
				return next
			}
		}
	}
	return card
}

func (a *snipTick) screenshotItemScreenAnchor(item *previewItem) (uint, translationRect) {
	if pin := a.pinFor(item); pin != nil && pin.window != nil {
		handle := pin.handle()
		return uint(C.SNPWindowDisplayID(handle)), windowScreenFrame(handle)
	}
	s := &a.previews
	display := s.display
	if a.preview == nil {
		return display, translationRect{}
	}
	winRect := windowScreenFrame(C.uintptr_t(a.preview.NativeHandle()))
	if display == 0 {
		display = uint(C.SNPWindowDisplayID(C.uintptr_t(a.preview.NativeHandle())))
	}
	cardH := float64(item.stageHeight() + 1 + previewToolbarHeight)
	sourceY := 0.0
	if idx := slices.Index(s.items, item); idx >= 0 {
		visual := previewVisualItems(s.items, s.effectivePosition())
		if vIdx := slices.Index(visual, item); vIdx >= 0 {
			tops, _ := previewCardPositions(visual)
			sourceY = float64(tops[vIdx]) - float64(s.scroll.Y) + float64(item.verticalOffset(time.Now()))
		}
	}
	return display, translationRect{
		X: winRect.X + previewPadX,
		Y: winRect.maxY() - sourceY - cardH,
		W: previewCardWidth,
		H: cardH,
	}
}

func (a *snipTick) translateScreenshotItem(item *previewItem) {
	if item == nil || len(item.png) == 0 || !a.previews.canUseScreenshot(a, item) {
		return
	}
	started := time.Now()
	display, anchor := a.screenshotItemScreenAnchor(item)
	a.presentTranslationCard(started, item.png, display, anchor)
}

// translateRecentCapture provides a stable entry point for regression testing
// and for users who want to translate an already captured screenshot. The
// recent grid owns the capture bytes, so load them lazily instead of keeping a
// second copy in the settings view.
func (a *snipTick) translateRecentCapture(item *recentCaptureItem) {
	if a.quitting || a.capturing || item == nil || item.deleting {
		return
	}
	started := time.Now()
	itemID := item.record.ID
	a.loadRecentPNGBytes(item, func(data []byte, err error) {
		if a.quitting || a.capturing || item.deleting || a.recent.indexByID(itemID) < 0 {
			return
		}
		if err != nil || len(data) == 0 {
			a.recent.setFeedback(itemID, recentActionPreview, localized("Couldn’t open screenshot."), true, previewSaveFeedback, a.currentLocalTime())
			a.invalidateSettingsIfReady()
			return
		}
		displayID := uint(0)
		anchor := translationRect{}
		if a.settings != nil {
			handle := C.uintptr_t(a.settings.NativeHandle())
			displayID = uint(C.SNPWindowDisplayID(handle))
			anchor = windowScreenFrame(handle)
		}
		a.presentTranslationCard(started, data, displayID, anchor)
	})
}

var errTranslationJPEGNotSmaller = errors.New("encoded jpeg is not smaller than png")

type limitedBytesWriter struct {
	buf   []byte
	limit int
}

func (w *limitedBytesWriter) grow(need int) {
	if cap(w.buf)-len(w.buf) >= need {
		return
	}
	nextCap := max(cap(w.buf)*2, len(w.buf)+need)
	if nextCap > w.limit {
		nextCap = w.limit
	}
	next := make([]byte, len(w.buf), nextCap)
	copy(next, w.buf)
	w.buf = next
}

func (w *limitedBytesWriter) Write(p []byte) (int, error) {
	if len(w.buf)+len(p) > w.limit {
		return 0, errTranslationJPEGNotSmaller
	}
	w.grow(len(p))
	w.buf = append(w.buf, p...)
	return len(p), nil
}

func (w *limitedBytesWriter) WriteByte(c byte) error {
	if len(w.buf) >= w.limit {
		return errTranslationJPEGNotSmaller
	}
	w.grow(1)
	w.buf = append(w.buf, c)
	return nil
}

func (*limitedBytesWriter) Flush() error { return nil }

func flattenNRGBAOverWhite(img *image.NRGBA) {
	dx, dy := img.Rect.Dx(), img.Rect.Dy()
	rowLen := dx * 4
	for y := 0; y < dy; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+rowLen]
		for i := 0; i < len(row); i += 4 {
			a := row[i+3]
			if a == 255 {
				continue
			}
			if a == 0 {
				row[i], row[i+1], row[i+2], row[i+3] = 255, 255, 255, 255
				continue
			}
			const m = 0xffff
			sa := uint32(a) * 0x101
			bg := 255 * ((m - sa) * 0x101) / m
			row[i] = uint8((bg + uint32(row[i])*sa/0xff) >> 8)
			row[i+1] = uint8((bg + uint32(row[i+1])*sa/0xff) >> 8)
			row[i+2] = uint8((bg + uint32(row[i+2])*sa/0xff) >> 8)
			row[i+3] = 255
		}
	}
}

func flattenRGBAOverWhite(img *image.RGBA) {
	dx, dy := img.Rect.Dx(), img.Rect.Dy()
	rowLen := dx * 4
	for y := 0; y < dy; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+rowLen]
		for i := 0; i < len(row); i += 4 {
			a := row[i+3]
			if a == 255 {
				continue
			}
			if a == 0 {
				row[i], row[i+1], row[i+2], row[i+3] = 255, 255, 255, 255
				continue
			}
			const m = 0xffff
			sa := uint32(a) * 0x101
			bg := 255 * ((m - sa) * 0x101) / m
			row[i] = uint8((bg + uint32(row[i])*0x101) >> 8)
			row[i+1] = uint8((bg + uint32(row[i+1])*0x101) >> 8)
			row[i+2] = uint8((bg + uint32(row[i+2])*0x101) >> 8)
			row[i+3] = 255
		}
	}
}

func flattenPaletteOverWhite(palette color.Palette) {
	for i, c := range palette {
		r, g, b, a := c.RGBA()
		if a == 0xffff {
			continue
		}
		if a == 0 {
			palette[i] = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			continue
		}
		inv := 0xffff - a
		palette[i] = color.RGBA{
			R: uint8((inv + r) >> 8),
			G: uint8((inv + g) >> 8),
			B: uint8((inv + b) >> 8),
			A: 255,
		}
	}
}

// Reuse the first half of the decoded 16-bit pixel buffer. Forward iteration
// reads each source pixel before writing its narrower, opaque JPEG input.
// Passing a 16-bit image straight to jpeg.Encode boxes every pixel via At.
func packTranslationRGBA64(src image.RGBA64Image, pix []byte) *image.RGBA {
	b := src.Bounds()
	dst := &image.RGBA{Pix: pix[:4*b.Dx()*b.Dy()], Stride: 4 * b.Dx(), Rect: b}
	off := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.RGBA64At(x, y)
			white := 0xffff - c.A
			pix[off], pix[off+1], pix[off+2], pix[off+3] = byte((white+c.R)>>8), byte((white+c.G)>>8), byte((white+c.B)>>8), 255
			off += 4
		}
	}
	return dst
}

// flattenTranslationImage composites any transparent pixels onto white in place
// so JPEG encoding avoids allocating an extra RGBA canvas.
func flattenTranslationImage(src image.Image) image.Image {
	switch img := src.(type) {
	case *image.NRGBA:
		flattenNRGBAOverWhite(img)
		// Every pixel now has A == 255, matching premultiplied RGBA layout and
		// taking jpeg.Encode's direct RGBA fast path.
		return &image.RGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}
	case *image.RGBA:
		flattenRGBAOverWhite(img)
		return img
	case *image.Paletted:
		flattenPaletteOverWhite(img.Palette)
		return img
	case *image.Gray, *image.Gray16:
		return img
	case *image.RGBA64:
		return packTranslationRGBA64(img, img.Pix)
	case *image.NRGBA64:
		return packTranslationRGBA64(img, img.Pix)
	default:
		if opaque, ok := src.(interface{ Opaque() bool }); ok && opaque.Opaque() {
			return src
		}
		b := src.Bounds()
		canvas := image.NewRGBA(b)
		draw.Draw(canvas, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
		draw.Draw(canvas, b, src, b.Min, draw.Over)
		return canvas
	}
}

func prepareTranslationImage(pngData []byte) []byte {
	if len(pngData) <= 1 {
		return pngData
	}
	r := bytes.NewReader(pngData)
	cfg, err := png.DecodeConfig(r)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > 1600 {
		return pngData
	}
	r.Reset(pngData)
	src, err := png.Decode(r)
	if err != nil || src.Bounds().Empty() {
		return pngData
	}
	limit := len(pngData) - 1
	out := limitedBytesWriter{
		buf:   make([]byte, 0, min(limit, 64<<10)),
		limit: limit,
	}
	if err := jpeg.Encode(&out, flattenTranslationImage(src), &jpeg.Options{Quality: 82}); err != nil {
		return pngData
	}
	return out.buf
}

// A target change or retry invalidates the output, not the screenshot's source.
func (t *translationController) clearTranslationOutput() {
	t.result = aiTranslation{SourceText: t.result.SourceText, SourceLanguage: t.result.SourceLanguage}
}

func (t *translationController) translationRequest(locale string) aiTranslationRequest {
	reqID := t.requestID
	return aiTranslationRequest{
		TextOnly: t.owner.prefs.TranslationTextOnly,
		Target:   t.target.normalized(), AppLocale: locale,
		SourceLanguage: t.result.SourceLanguage, SourceText: t.result.SourceText,
		SourceReady: func(text, language string) {
			mygo.RunOnMain(func() {
				if t.owner.quitting || t.requestID != reqID {
					return
				}
				if t.timing != nil {
					t.timing.source = time.Now()
				}
				t.result.SourceText = text
				t.result.SourceLanguage = language
				if t.window != nil {
					t.window.Invalidate()
				}
			})
		},
	}
}

func (t *translationController) startTranslationRequest() { t.startTranslationRequestAt(time.Now()) }

func (t *translationController) startTranslationRequestAt(started time.Time) {
	t.cancelTranslationJob()
	t.clearTranslationOutput()
	t.comparison = translationComparison{}
	t.copiedAt = time.Time{}
	t.copyFailed = false
	if len(t.png) == 0 {
		return
	}

	if translationMetricsEnabled() {
		conn, _ := t.owner.readyAIConnection()
		t.timing = &translationTiming{start: started, protocol: conn.Protocol}
	}
	translator, badge, ok := t.owner.currentAITranslator(t.timing)
	if !ok {
		t.timing = nil
		t.loading = false
		t.modelBadge = ""
		if conn, exists := t.owner.aiConnection(t.owner.prefs.ActiveAIConnection); exists {
			t.modelBadge = aiConnectionModelBadge(conn)
		}
		t.errKind = translationErrNoAI
		if t.window != nil {
			t.window.Invalidate()
		}
		return
	}

	reqID := t.requestID
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.loading = true
	t.errKind = translationErrNone
	t.modelBadge = badge
	pngData := t.png // Immutable snapshot retained by the worker until it returns.
	req := t.translationRequest(mygo.App.Locale())
	var decoder *alignmentDecoder
	req.Progress = func(part string) {
		mygo.RunOnMain(func() {
			if t.owner.quitting || t.requestID != reqID {
				return
			}
			if decoder == nil {
				decoder = newAlignmentDecoder(t.result.SourceText)
			}
			t.result.Translation, t.result.ranges = decoder.push(part, false)
			if t.result.Translation == "" {
				return
			}
			t.result.HasText = true
			if t.stream == nil {
				t.stream = &translationStream{}
			}
			t.loading = true
			if t.window != nil {
				t.window.Invalidate()
			}
		})
	}
	if t.window != nil {
		t.window.Invalidate()
	}

	var done chan struct{}
	if conn, ok := t.owner.readyAIConnection(); ok && conn.Protocol == aiCodex {
		done = make(chan struct{})
		if t.owner.codexTranslations == nil {
			t.owner.codexTranslations = make(map[chan struct{}]struct{})
		}
		t.owner.codexTranslations[done] = struct{}{}
	}
	go func() {
		translated, err := translator(ctx, pngData, req)
		if done != nil {
			close(done)
		}
		finished := time.Now()
		mygo.RunOnMain(func() {
			delete(t.owner.codexTranslations, done)
			if t.owner.quitting || t.requestID != reqID {
				return
			}
			if t.timing != nil {
				t.timing.done = finished
			}
			t.cancel = nil
			t.loading = false
			// The final model response can correct the streamed draft.
			if err != nil {
				t.stream = nil
			} else {
				t.finishStream(translated.Translation)
			}
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				t.clearTranslationOutput()
				t.errKind = classifyTranslationError(err)
			} else {
				t.errKind = translationErrNone
				if t.result.SourceLanguage != "" {
					translated.SourceLanguage = t.result.SourceLanguage
				}
				if t.result.SourceText != "" {
					translated.SourceText = t.result.SourceText
				}
				t.result = translated
			}
			if t.window != nil {
				t.window.Invalidate()
			}
		})
	}()
}

func (a *snipTick) setTranslationTarget(next translationTarget) {
	normalized := next.normalized()
	if a.prefs.TranslationTarget.normalized() != normalized {
		a.prefs.TranslationTarget = normalized
		a.status = ""
		a.savePreferences()
	}
}

func (t *translationController) changeTranslationTarget(next translationTarget) {
	t.target = next.normalized()
	t.owner.setTranslationTarget(t.target)
	if t.window != nil && t.window.IsVisible() && len(t.png) > 0 {
		t.startTranslationRequest()
	}
}

var writeTranslationClipboard = func(text string) clipboardResult {
	cStr := C.CString(text)
	defer C.free(unsafe.Pointer(cStr))
	return C.SNPWriteRecognizedScreenshotText(cStr, C.SNPScreenshotClipboardChangeCount())
}

func (t *translationController) copyCurrentTranslation() {
	if t.loading || t.errKind != translationErrNone || !t.result.HasText || t.result.Translation == "" {
		return
	}
	status := writeTranslationClipboard(t.result.Translation)
	if status == C.SNPClipboardCopied {
		t.copiedAt = time.Now()
		t.copyFailed = false
	} else {
		t.copiedAt = time.Now()
		t.copyFailed = true
	}
	if t.window != nil {
		t.window.Invalidate()
	}
}

func (t *translationController) pinTranslation() {
	if t.owner.translationPins == nil {
		t.owner.translationPins = make(map[*translationController]struct{})
	}
	t.owner.translationPins[t] = struct{}{}
	t.owner.translation = nil
	t.pinned = true
	if t.window != nil {
		C.SNPDetachTranslationWindow(t.handle())
	}
}

func (t *translationController) toggleTranslationPin() {
	if !t.pinned {
		if t.owner.translation != t {
			return
		}
		t.pinTranslation()
	} else {
		if old := t.owner.translation; old != nil && old != t {
			old.closeTranslationCard()
			if old.window != nil {
				go mygo.RunOnMain(old.destroyTranslation)
			}
		}
		delete(t.owner.translationPins, t)
		t.owner.translation = t
		t.pinned = false
		if t.window != nil {
			C.SNPConfigureTranslationWindow(t.handle(), previewPadX, previewPadTop, previewPadBottom)
		}
	}
	t.owner.playPinSound(t.pinned)
	if t.window != nil {
		t.window.Invalidate()
	}
}

func localizedLanguageDisplay(code string) string {
	key := languageEnglishLabelKey(code)
	if key == "" {
		return ""
	}
	return localized(key)
}

func translationTargetOptionLabel(target translationTarget, inSettings bool) string {
	if target.normalized() == translationTargetAuto {
		if inSettings {
			return localized("Auto (Follow App Language)")
		}
		return localized("Auto")
	}
	return target.autonym()
}

func (t *translationController) measureDesiredTranslationCardHeight(_ *ui.Context) int {
	width := float64(translationCardWidth)
	displayID, anchor := t.displayID, t.anchor
	if t.window != nil {
		if card := translationContentFrame(windowScreenFrame(t.handle())); !card.empty() {
			displayID, anchor, width = 0, card, card.W
		}
	}
	return t.cardHeightForScreen(width, translationVisibleFrame(displayID, anchor))
}

func (t *translationController) cardHeightForScreen(width float64, visible translationRect) int {
	limit := func(h int) int {
		if visible.empty() {
			return h
		}
		return min(h, max(1, int(visible.H)-2*translationScreenMargin))
	}
	if t.manualHeight > 0 {
		return limit(t.manualHeight)
	}
	const (
		// Both the outer frame and the reading surface have a 1pt border.
		frameInsets = 4
		chrome      = frameInsets + translationHeaderHeight + translationCardInset + 1 + translationFooterHeight
		padY        = float32(2 * translationReadingPadY)
	)

	innerWidth := max(1, float32(width)-frameInsets-2*translationCardInset-2*translationReadingPadX)
	var bodyH float32
	switch {
	case t.loading && !t.result.HasText:
		bodyH = padY + 28
	case t.errKind != translationErrNone:
		_, msgH := ui.ShapeText(t.owner.translationErrorMessage(t.errKind), ui.Font{Size: 12, LineHeight: 1.38}, innerWidth-24).Size()
		bodyH = padY + 20 + 20 + 8 + msgH + 8 + float32(dsCompactControlHeight) + 4
	case !t.result.HasText:
		bodyH = padY + 42
	default:
		transH := t.translationTextHeight(innerWidth)
		bodyH = padY + transH + 2
		if t.loading {
			bodyH += 36
		}
	}

	total := int(math.Ceil(float64(chrome + bodyH)))
	base := limit(min(translationMaxCardHeight, max(translationInitialCardHeight, total)))
	if t.comparison.reveal > 0 {
		expanded := base + (base-chrome)*35/65 + 1
		expanded = limit(max(base, expanded))
		return base + int(math.Round(float64(expanded-base)*float64(t.comparison.reveal)))
	}
	return base
}

// AppKit screen coordinates stay stable while the left or top edge moves.
type translationResizeDrag struct {
	start, visible translationRect
	x, y           float64
}

func (d translationResizeDrag) frame(horizontal, vertical int, x, y float64) translationRect {
	r := d.start
	if horizontal < 0 {
		r.X = clampFloat64(math.Round(d.start.X+x-d.x), min(d.start.X, d.visible.X), d.start.maxX()-translationMinCardWidth)
		r.W = d.start.maxX() - r.X
	} else if horizontal > 0 {
		r.W = clampFloat64(math.Round(d.start.W+x-d.x), translationMinCardWidth, max(d.start.W, d.visible.maxX()-d.start.X))
	}
	if vertical < 0 {
		r.Y = clampFloat64(math.Round(d.start.Y+y-d.y), min(d.start.Y, d.visible.Y), d.start.maxY()-translationMinCardHeight)
		r.H = d.start.maxY() - r.Y
	} else if vertical > 0 {
		r.H = clampFloat64(math.Round(d.start.H+y-d.y), translationMinCardHeight, max(d.start.H, d.visible.maxY()-d.start.Y))
	}
	return r
}

func (t *translationController) translationResizeHandles(c *ui.Context) {
	const edge, corner = 6, 11
	held := false
	handle := func(e ui.Element, horizontal, vertical int, cursor ui.Cursor) {
		_, _, pressed := e.Absolute().Cursor(cursor).AccessHidden(true).Dragged()
		if !pressed || t.window == nil {
			return
		}
		held = true
		// Moving the top or left edge can leave the local pointer stationary.
		// Continue sampling its screen position until the button is released.
		c.AnimationFrame()
		var mx, my C.double
		C.SNPTranslationPointer(&mx, &my)
		x, y := float64(mx), float64(my)
		if t.resizeDrag == nil {
			start := translationContentFrame(windowScreenFrame(t.handle()))
			t.resizeDrag = &translationResizeDrag{start: start, visible: translationVisibleFrame(0, start), x: x, y: y}
		}
		next := t.resizeDrag.frame(horizontal, vertical, x, y)
		if next == t.resizeDrag.start && t.manualHeight == 0 {
			return
		}
		t.manualHeight = int(next.H)
		t.appliedCardH, t.appliedWinH = t.manualHeight, t.manualHeight
		f := translationWindowFrame(next)
		C.SNPSetWindowScreenFrame(t.handle(), C.double(f.X), C.double(f.Y), C.double(f.W), C.double(f.H))
	}
	handle(ui.Box(c).Left(0).Top(corner).Bottom(corner).Width(edge), -1, 0, ui.CursorResizeEW)
	handle(ui.Box(c).Right(0).Top(corner).Bottom(corner).Width(edge), 1, 0, ui.CursorResizeEW)
	handle(ui.Box(c).Top(0).Left(corner).Right(corner).Height(edge), 0, 1, ui.CursorResizeNS)
	handle(ui.Box(c).Bottom(0).Left(corner).Right(corner).Height(edge), 0, -1, ui.CursorResizeNS)
	handle(ui.Box(c).Left(0).Top(0).Size(corner, corner), -1, 1, ui.CursorResizeNWSE)
	handle(ui.Box(c).Right(0).Top(0).Size(corner, corner), 1, 1, ui.CursorResizeNESW)
	handle(ui.Box(c).Left(0).Bottom(0).Size(corner, corner), -1, -1, ui.CursorResizeNESW)
	handle(ui.Box(c).Right(0).Bottom(0).Size(corner, corner), 1, -1, ui.CursorResizeNWSE)
	if !held {
		t.resizeDrag = nil
	}
}

func (t *translationController) syncTranslationWindowSize(wantCardH int, dropdownOpen bool) {
	if t.window == nil {
		return
	}
	wantWinH := wantCardH
	if dropdownOpen && wantWinH < translationDropdownMinWindowHeight {
		wantWinH = translationDropdownMinWindowHeight
	}
	if wantCardH == t.appliedCardH && wantWinH == t.appliedWinH {
		if !t.resizeQueued {
			t.bottomAnchored = false
		}
		return
	}
	t.appliedCardH = wantCardH
	t.appliedWinH = wantWinH
	if t.resizeQueued {
		return
	}
	t.resizeQueued = true
	mygo.RunOnMain(func() {
		t.resizeQueued = false
		if t.owner.quitting || t.window == nil || !t.window.IsVisible() {
			return
		}
		handle := t.handle()
		current := translationContentFrame(windowScreenFrame(handle))
		visible := translationVisibleFrame(0, current)
		if t.bottomAnchored {
			current.Y += float64(t.appliedWinH) - current.H
			t.bottomAnchored = false
		}
		next := translationWindowFrame(resizeTranslationCardFrame(current, visible, current.W, float64(t.appliedWinH)))
		C.SNPSetWindowScreenFrame(handle, C.double(next.X), C.double(next.Y), C.double(next.W), C.double(next.H))
		t.window.Invalidate()
	})
}

func (a *snipTick) translationErrorTitle(kind translationErrorKind) string {
	switch kind {
	case translationErrNoAI:
		return localized("AI Connection Required")
	case translationErrAuth:
		return localized("AI Authorization Failed")
	case translationErrCredit:
		return localized("AI Quota Reached")
	case translationErrModel:
		return localized("AI Model Unavailable")
	default:
		return localized("Translation Failed")
	}
}

func (a *snipTick) translationErrorMessage(kind translationErrorKind) string {
	switch kind {
	case translationErrOCR:
		return localized("Your Mac couldn’t recognize the text. Send Text Only is on, so no image was sent. Try a clearer selection.")
	case translationErrNoAI:
		return localized("Connect and verify an AI provider in Settings to translate screenshots.")
	case translationErrAuth:
		return localized("Your AI connection authorization failed or expired. Check AI settings and try again.")
	case translationErrCredit:
		return localized("The AI provider reported a usage limit or insufficient quota.")
	case translationErrModel:
		return localized("The selected AI model couldn’t process this screenshot. Check AI settings.")
	default:
		return localized("Translation timed out or couldn’t connect. Please try again.")
	}
}

func (t *translationController) openAISettingsFromTranslation() {
	keepOpen := t.pinned
	t.owner.openSettingsPage(settingsAI)
	if !keepOpen {
		t.closeTranslationCard()
	}
}

func (t *translationController) translationCardView(c *ui.Context) {
	theme := applySnipTickTheme(c)
	p := snipTickPalette(c)
	pp := paletteForPreview(theme.Dark)
	c.Root().Background(ui.Transparent)

	if t.stream != nil {
		if c.Preferences().ReduceMotion {
			t.stream = nil
		} else if t.stream.advance(t.result.Translation, c.Now(), !t.loading) {
			c.AnimationFrame()
		} else if !t.loading {
			t.stream = nil
		}
	}
	// TrackScroll publishes the last layout's offset and limit. Only follow
	// new text if the reader was still at the end before this layout.
	state := &t.comparison
	streaming := t.loading || t.stream != nil
	shown := len(t.visibleTranslation())
	if (streaming || state.streaming) && (shown != state.shownBytes || !streaming) && state.target.Y >= state.target.MaxY-0.5 {
		state.target.Y = math.MaxFloat32
	}
	state.streaming, state.shownBytes = streaming, shown
	t.animateComparison(c)
	wantCardH := t.measureDesiredTranslationCardHeight(c)

	canCopy := !t.loading && t.errKind == translationErrNone && t.result.HasText && t.result.Translation != ""
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, t.closeTranslationCard)
	c.OnWindowShortcut(0, ui.KeyEscape, t.closeTranslationCard)
	if canCopy {
		c.OnWindowShortcut(0, ui.KeyEnter, t.copyCurrentTranslation)
		c.OnWindowShortcut(ui.Cmd, ui.KeyC, t.copyCurrentTranslation)
	}

	var dropdownOpenNow bool
	ui.Column(c).FillWidth().Padding(previewPadTop, previewPadX, previewPadBottom, previewPadX).Justify(ui.Start).Children(func() {
		card := ui.Column(c).FillWidth().Height(float32(wantCardH)).Shrink(0).Radius(dsRadiusLG).Clip().
			Background(pp.stageBg)
		applyFloatingCardShadow(c, card, pp, card.Hovered())
		card.Children(func() {
			dropdownOpenNow = t.translationHeaderView(c, p, pp)
			t.translationBodyView(c, p, pp)
			if m := t.timing; m != nil && !m.reported && t.window != nil && t.window.IsVisible() {
				visible := t.visibleTranslation()
				m.frame(time.Now(), visible, !t.loading && visible == t.result.Translation, t.errKind == translationErrNone)
			}
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(pp.toolbarDivider)
			t.translationFooterView(c, p, pp, canCopy)
			if !dropdownOpenNow {
				t.translationResizeHandles(c)
			}
		})
	})

	t.dropdownOpened = dropdownOpenNow
	if t.resizeDrag == nil {
		t.syncTranslationWindowSize(wantCardH, dropdownOpenNow)
	}
}

func (t *translationController) translationHeaderView(c *ui.Context, p dsPalette, pp previewPalette) bool {
	var dropdownOpen bool

	ui.Box(c).FillWidth().Height(translationHeaderHeight).Shrink(0).
		Center().DragWindow().Children(func() {
		// Pin toggle button (left, x=8 y=8)
		pinLabel := localized("Pin Translation")
		if t.pinned {
			pinLabel = localized("Unpin Translation")
		}
		pinBtn := previewCornerButton(c.Key("pin")).Left(8).
			Role(ui.RoleToggleButton).Checked(t.pinned).
			Label(pinLabel).Tooltip(pinLabel).
			Transition(dsColorTransition(dsDurMicro)).OnClick(t.toggleTranslationPin)
		pinBg, pinFg := previewCornerColors(pinBtn, pp)
		pinBorder := pp.overlayBorder
		if t.pinned {
			pinBg, pinBorder, pinFg = p.accent, p.accent, p.accentText
			if pinBtn.Pressed() {
				pinBg = p.accentPressed
			} else if pinBtn.Hovered() {
				pinBg = p.accentHover
			}
		}
		pinBtn.Background(pinBg).Border(1, pinBorder).Shadow(0, 2, 8, 0, pp.overlayShadow).Children(func() {
			drawActionIcon(c, pinBtn, line.Pin(), previewCornerIconSize, pinFg)
		})

		// Language capsule (center): intrinsic 26pt white round pill, entire pill clickable
		sourceLabel := localized("Detecting…")
		switch {
		case t.result.SourceLanguage != "":
			sourceLabel = localizedLanguageDisplay(t.result.SourceLanguage)
		case !t.loading:
			sourceLabel = localized("Auto Detect")
		}

		currentTarget := string(t.target.normalized())
		options := make([]string, len(allTranslationTargets))
		for i, item := range allTranslationTargets {
			options[i] = string(item)
		}
		triggerValue := translationTargetOptionLabel(t.target, false)
		if t.target.normalized() == translationTargetAuto && t.result.HasText && t.result.TargetLanguage != "" {
			resolvedTarget := translationTarget(t.result.TargetLanguage).autonym()
			if resolvedTarget == "" {
				resolvedTarget = localizedLanguageDisplay(t.result.TargetLanguage)
			}
			if resolvedTarget != "" {
				triggerValue = fmt.Sprintf(localized("%s · Auto"), resolvedTarget)
			}
		}

		sel := ui.SelectBase(c.Key("target-lang"), &currentTarget)
		dropdownOpen = sel.Open()
		trigger := sel.Trigger.Label(localized("Target Language")).Value(triggerValue)
		pillBg := pp.overlayBg
		if p.dark {
			pillBg = pp.thumbFrameBg
		}
		switch {
		case trigger.Pressed():
			pillBg = pp.closePressed
		case trigger.Hovered():
			pillBg = pp.closeHover
		}
		pillBorder := pp.overlayBorder
		if dropdownOpen {
			pillBorder = p.accent
		}
		windowWidth, _ := c.Size()
		trigger.Height(26).MaxWidth(windowWidth-2*previewPadX-84).Padding(0, 9, 0, 11).Gap(5).
			Radius(13).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
			Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro)).
			Background(pillBg).Border(1, pillBorder).Shadow(0, 2, 8, 0, pp.overlayShadow).
			Children(func() {
				drawActionIcon(c, trigger, line.Languages(), 14, pp.closeIcon)
				ui.Text(c, sourceLabel).MinWidth(0).Shrink(1).FontSize(12).FontWeight(500).
					TextColor(pp.textMuted).SingleLine().TruncateMiddle()
				ui.Text(c, "→").Shrink(0).FontSize(11).TextColor(p.textTertiary).SingleLine().AccessHidden(true)
				ui.Text(c, triggerValue).MinWidth(0).Shrink(1).FontSize(12).FontWeight(600).
					TextColor(p.textPrimary).SingleLine().TruncateMiddle()
				dsSelectChevron(c, trigger, p, dropdownOpen)
			})
		sel.Popup(func(panel ui.Element) {
			dsSelectPanel(c, panel, trigger, p)
			panel.AttachTo(trigger, ui.AnchorBottom, ui.AnchorTop).MinWidth(168).MaxWidth(240)
			ui.Scroll(c).MaxHeight(236).Children(func() {
				for _, code := range options {
					optTarget := translationTarget(code)
					optText := translationTargetOptionLabel(optTarget, false)
					item := sel.Item(code).Label(optText)
					fg, weight := dsSelectItem(item, p), 450
					if code == currentTarget {
						weight = 600
					}
					item.Children(func() {
						ui.Text(c, optText).Grow(1).MinWidth(0).FontSize(dsTypeControl).
							FontWeight(weight).TextColor(fg).SingleLine()
						if code == currentTarget {
							ui.Icon(c, iconCheck).Size(dsPopoverItemIconSize, dsPopoverItemIconSize).
								Shrink(0).TextColor(p.accent).AccessHidden(true)
						} else {
							ui.Box(c).Size(dsPopoverItemIconSize, dsPopoverItemIconSize).Shrink(0).AccessHidden(true)
						}
					})
				}
			})
		})
		if trigger.Changed() {
			t.changeTranslationTarget(translationTarget(currentTarget))
		}

		// Close button (right, right=8 y=8)
		closeLabel := localized("Close")
		closeBtn := previewCornerButton(c.Key("close")).Right(8).
			Label(closeLabel).Tooltip(closeLabel + " (Esc)").
			Transition(dsColorTransition(dsDurMicro)).OnClick(t.closeTranslationCard)
		closeBg, closeFg := previewCornerColors(closeBtn, pp)
		closeBtn.Background(closeBg).Border(1, pp.overlayBorder).Shadow(0, 2, 8, 0, pp.overlayShadow).Children(func() {
			icon := ui.Icon(c, iconClose).Size(previewCornerIconSize, previewCornerIconSize).TextColor(closeFg).AccessHidden(true)
			dsPressedIcon(closeBtn, icon)
		})
	})

	return dropdownOpen
}

func (t *translationController) translationBodyView(c *ui.Context, p dsPalette, pp previewPalette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).
		PaddingLeft(translationCardInset).PaddingRight(translationCardInset).PaddingBottom(translationCardInset).
		Children(func() {
			ui.Column(c).FillWidth().Grow(1).MinHeight(0).
				Radius(dsRadiusSM).Background(pp.thumbFrameBg).
				Border(1, pp.thumbFrameBorder).Shadow(0, 1, 3, 0, pp.shadowContact).
				Children(func() {
					var pair translationPair
					if t.comparison.reveal > 0 {
						pair = t.comparisonPanes(c, p, pp)
						defer pair.link(c, &t.comparison, p)
					}
					ui.Scroll(c.Key(fmt.Sprint(t.requestID))).TrackScroll(&t.comparison.target).Basis(0).Grow(65).MinHeight(0).FillWidth().
						Radius(dsRadiusSM).Clip().Children(func() {
						ui.Column(c).FillWidth().Padding(translationReadingPadY, translationReadingPadX).Gap(10).Children(func() {
							switch {
							case t.loading && !t.result.HasText:
								t.owner.translationLoadingRow(c, p)
							case t.errKind != translationErrNone:
								t.translationErrorCallout(c, p, t.errKind)
							case !t.result.HasText:
								ui.Row(c).FillWidth().Padding(12, 4).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
									ui.Icon(c, iconAlert).Size(14, 14).Shrink(0).TextColor(p.textTertiary).AccessHidden(true)
									ui.Text(c, localized("No translatable text found.")).FontSize(13).TextColor(p.textSecondary).Wrap()
								})
							default:
								if t.loading {
									t.owner.translationLoadingRow(c, p)
								}
								ui.Column(c.Key("translated-text")).FillWidth().Selectable().Children(func() {
									if pair.target != nil {
										pair.paragraphs(c, p, false)
										if pair.targetOffset > 0 && pair.targetOffset < len(t.visibleTranslation()) {
											t.translationTextFrom(c, p.textPrimary, pair.targetOffset).FillWidth().FontSize(translationBodyFontSize).LineHeight(translationBodyLineHeight).TextColor(p.textPrimary).Wrap()
										}
									} else {
										t.translationText(c, p.textPrimary).FillWidth().FontSize(translationBodyFontSize).LineHeight(translationBodyLineHeight).TextColor(p.textPrimary).Wrap()
									}
								})
							}
						})
					})
				})
		})
}

func (a *snipTick) translationLoadingRow(c *ui.Context, p dsPalette) {
	row := ui.Row(c).Padding(4, 0).Gap(8).AlignItems(ui.Center).Role(ui.RoleStatus)
	// Sparkles plays once per hover. Rearm it between pulses without
	// rebuilding the whole card for each animation frame.
	play := false
	if !c.Preferences().ReduceMotion {
		const cycle = 1500 * time.Millisecond
		const pulse = 800 * time.Millisecond
		start := ui.Local(row, "sparkles-start", c.Now)
		phase := c.Now().Sub(*start) % cycle
		play = phase < pulse
		if play {
			c.After(pulse - phase)
		} else {
			c.After(cycle - phase)
		}
	}
	row.Children(func() {
		line.Sparkles().View(c, line.Options{
			Size: 14, Color: p.accent, Still: true, Hovered: play,
		}).Shrink(0).IgnoreInput(true).AccessHidden(true)
		ui.Text(c, localized("Translating…")).FontSize(12.5).FontWeight(500).TextColor(p.textSecondary).SingleLine()
	})
}

func (t *translationController) translationErrorCallout(c *ui.Context, p dsPalette, kind translationErrorKind) {
	tone := dsToneWarning
	if kind == translationErrAuth || kind == translationErrNetwork {
		tone = dsToneDanger
	}
	fg, bg, border := p.toneColors(tone)
	ui.Column(c).FillWidth().Padding(10, 12).Gap(8).Radius(dsRadiusMD).
		Background(bg).Border(1, border).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconAlert).Size(13, 13).Shrink(0).TextColor(fg).AccessHidden(true)
			ui.Text(c, t.owner.translationErrorTitle(kind)).FontSize(12.5).FontWeight(600).TextColor(p.textPrimary).Wrap()
		})
		ui.Text(c, t.owner.translationErrorMessage(kind)).FontSize(12).LineHeight(1.38).TextColor(p.textSecondary).Wrap()
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if kind == translationErrNoAI {
				dsCompactPrimaryButton(c, localized("Open AI Settings…")).OnClick(t.openAISettingsFromTranslation)
				if _, ready := t.owner.readyAIConnection(); ready {
					dsCompactButton(c, localized("Retry")).OnClick(t.startTranslationRequest)
				}
			} else if kind.needsAISettings() {
				dsCompactPrimaryButton(c, localized("Check AI Settings…")).OnClick(t.openAISettingsFromTranslation)
				if kind.allowsRetry() {
					dsCompactButton(c, localized("Retry")).OnClick(t.startTranslationRequest)
				}
			} else {
				dsCompactPrimaryButton(c, localized("Retry")).OnClick(t.startTranslationRequest)
			}
		})
	})
}

func (t *translationController) translationFooterView(c *ui.Context, p dsPalette, pp previewPalette, canCopy bool) {
	now := c.Now()
	copiedActive := !t.copiedAt.IsZero() && !t.copyFailed && now.Before(t.copiedAt.Add(previewCopyFeedback))
	copyFailActive := !t.copiedAt.IsZero() && t.copyFailed && now.Before(t.copiedAt.Add(previewCopyFeedback))
	if copiedActive || copyFailActive {
		c.After(time.Until(t.copiedAt.Add(previewCopyFeedback)))
	}

	ui.Row(c).FillWidth().Height(translationFooterHeight).Shrink(0).
		PaddingLeft(12).PaddingRight(10).Gap(8).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).
		LinearGradient(ui.LinearGradient{Angle: 180, From: pp.cardTop, To: pp.cardBottom}).
		Children(func() {
			// Left: 6pt status dot + 11.5pt model badge
			badge := t.modelBadge
			dotColor := pp.btnSuccessText
			switch {
			case t.loading:
				dotColor = p.accent
			case t.errKind == translationErrNoAI:
				dotColor = pp.textMuted
				if badge == "" {
					badge = localized("AI Not Configured")
				}
			case t.errKind != translationErrNone:
				dotColor = p.warning
			case !t.result.HasText:
				dotColor = pp.textMuted
			}
			if badge == "" {
				badge = "AI"
			}
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dotColor).AccessHidden(true)
				ui.Text(c, badge).FontSize(11.5).TextColor(pp.textMuted).SingleLine().TruncateMiddle().Tooltip(badge)
			})

			if t.canCompare() {
				t.compareButton(c, p, pp)
			}
			// Right: 70x26 radius7 neutral preview-style Copy button
			copyLabel := localized("Copy")
			btnLabel := copyLabel
			btnTooltip := copyLabel + " (↩)"
			if copiedActive {
				btnLabel = localized("Copied")
			} else if copyFailActive {
				btnLabel = localized("Retry")
				btnTooltip = localized("Clipboard Write Failed")
			}

			btn := ui.ButtonBase(c.Key("copy-translation")).
				Size(previewCopyWidth, previewActionHeight).
				Gap(4).Radius(dsRadiusSM).Shrink(0).Center().
				Label(btnLabel).Tooltip(btnTooltip).Disabled(!canCopy).
				Transition(dsColorTransition(dsDurMicro)).OnClick(t.copyCurrentTranslation)

			switch {
			case copiedActive:
				btn.Background(pp.btnSuccessBg).Border(1, p.successBorder).Cursor(ui.CursorPointer).
					Children(func() {
						check := ui.Icon(c, iconCheck).Size(12, 12).Shrink(0).TextColor(pp.btnSuccessText).AccessHidden(true)
						dsCopyCheck(c, check, t.copiedAt, pp.btnSuccessText)
						ui.Text(c, btnLabel).FontSize(11.5).FontWeight(500).TextColor(pp.btnSuccessText).SingleLine()
					})
			case copyFailActive:
				btn.Background(pp.dangerBg).Border(1, pp.dangerBorder).Cursor(ui.CursorPointer).
					Children(func() {
						ui.Icon(c, iconAlert).Size(12, 12).Shrink(0).TextColor(pp.dangerFg).AccessHidden(true)
						ui.Text(c, btnLabel).FontSize(11.5).FontWeight(500).TextColor(pp.dangerFg).SingleLine()
					})
			case !canCopy:
				btn.Background(pp.btnBg).Border(1, pp.btnBorder).Opacity(0.48).
					Children(func() {
						drawActionIcon(c, btn, line.Copy(), 12, pp.textMuted)
						ui.Text(c, copyLabel).FontSize(11.5).FontWeight(500).TextColor(pp.textMuted).SingleLine()
					})
			default:
				bg, border, fg := pp.btnBg, pp.btnBorder, pp.btnText
				switch {
				case btn.Pressed():
					bg, border, fg = p.accent.Alpha(0.19), p.accent.Alpha(0.28), p.accent
				case btn.Hovered():
					bg, border, fg = p.accent.Alpha(0.12), p.accent.Alpha(0.22), p.accent
				}
				btn.Background(bg).Border(1, border).Cursor(ui.CursorPointer).Children(func() {
					glyph := drawActionIcon(c, btn, line.Copy(), 12, fg)
					dsPressedIcon(btn, glyph)
					ui.Text(c, copyLabel).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
				})
			}
		})
}
