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
	"log"
	"math"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	translationCardWidth               = 384
	translationHeaderHeight            = 40
	translationFooterHeight            = 38
	translationMinCardHeight           = 156
	translationMaxCardHeight           = 440
	translationDropdownMinWindowHeight = 316
	translationDismissGuard            = 180 * time.Millisecond
)

type translationController struct {
	window           *mygo.Window
	png              []byte
	displayID        uint
	anchor           translationRect
	pinned           bool
	hiddenForCapture bool
	openedAt         time.Time

	target       translationTarget // Snapshot the preference for this card only.
	requestID    uint64
	cancel       context.CancelFunc
	loading      bool
	result       aiTranslation
	errKind      translationErrorKind
	modelBadge   string
	showOriginal bool

	copiedAt   time.Time
	copyFailed bool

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

func (a *snipTick) cancelTranslationJob() {
	// Invalidate callbacks already queued on the main thread, even on close.
	a.translation.requestID++
	if a.translation.cancel != nil {
		a.translation.cancel()
		a.translation.cancel = nil
	}
	a.translation.loading = false
}

func (a *snipTick) shutdownTranslation() {
	a.cancelTranslationJob()
	if a.translation.window != nil {
		handle := a.translation.handle()
		C.SNPDetachTranslationWindow(handle)
		a.translation.window.Destroy()
		a.translation.window = nil
	}
}

func (a *snipTick) closeTranslationCard() {
	t := &a.translation
	a.cancelTranslationJob()
	t.png = nil
	t.pinned = false
	t.hiddenForCapture = false
	t.showOriginal = false
	t.dropdownOpened = false
	t.result = aiTranslation{}
	t.errKind = translationErrNone
	if t.window != nil {
		t.window.Hide()
	}
}

func (a *snipTick) dismissUnpinnedTranslationCard() {
	t := &a.translation
	if a.quitting || t.window == nil || !t.window.IsVisible() || t.pinned {
		return
	}
	if time.Since(t.openedAt) < translationDismissGuard {
		return
	}
	a.closeTranslationCard()
}

//export SNPTranslationOutsideClicked
func SNPTranslationOutsideClicked() {
	app.dismissUnpinnedTranslationCard()
}

func (a *snipTick) captureTranslation(start bool) {
	t := &a.translation
	if t.window == nil {
		return
	}
	if start {
		if !t.pinned {
			if t.window.IsVisible() {
				a.closeTranslationCard()
			}
			return
		}
		if a.prefs.HidePinsDuringCapture && t.window.IsVisible() && !t.hiddenForCapture {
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

func (a *snipTick) ensureTranslationWindow() {
	t := &a.translation
	if t.window != nil {
		return
	}
	t.appliedCardH = translationMinCardHeight
	t.appliedWinH = translationMinCardHeight
	t.window = mygo.NewWindow(mygo.WindowOptions{
		Title:          localized(appDisplayName() + " Translation"),
		Panel:          true,
		Hidden:         true,
		Frameless:      true,
		Transparent:    true,
		DisableResize:  true,
		UseContentSize: true,
		Width:          translationCardWidth,
		Height:         translationMinCardHeight,
		Content:        ui.View(a.translationCardView),
	})
	C.SNPConfigureTranslationWindow(t.handle())
	t.window.OnBlur(func() {
		a.dismissUnpinnedTranslationCard()
	})
	t.window.OnFocus(func() {
		if t.errKind == translationErrNoAI && len(t.png) > 0 && !t.loading {
			if _, ready := a.readyAIConnection(); ready {
				a.startTranslationRequest()
				return
			}
		}
		if t.window != nil {
			t.window.Invalidate()
		}
	})
	t.window.OnClose(func(event *mygo.CloseEvent) {
		if !a.quitting {
			event.PreventDefault()
			a.closeTranslationCard()
		}
	})
}

func (a *snipTick) presentTranslationCard(png []byte, displayID uint, anchor translationRect) {
	if a.quitting || len(png) == 0 {
		return
	}
	a.ensureTranslationWindow()
	t := &a.translation
	a.cancelTranslationJob()

	t.png = bytes.Clone(png)
	t.target = a.prefs.TranslationTarget.normalized()
	t.displayID = displayID
	t.anchor = anchor
	t.hiddenForCapture = false
	t.showOriginal = false
	t.dropdownOpened = false
	t.result = aiTranslation{}
	t.errKind = translationErrNone
	t.copiedAt = time.Time{}
	t.copyFailed = false
	t.openedAt = time.Now()
	// Keep pinned state only if an already-visible pinned card is explicitly reused;
	// fresh translation captures open unpinned by default for quick read-and-dismiss.
	if !t.window.IsVisible() {
		t.pinned = false
	}

	initialH := translationMinCardHeight
	t.appliedCardH = initialH
	t.appliedWinH = initialH
	visible := translationVisibleFrame(displayID, anchor)
	placed := computeTranslationCardFrame(visible, anchor, translationCardWidth, float64(initialH))
	C.SNPSetWindowScreenFrame(t.handle(), C.double(placed.X), C.double(placed.Y), C.double(placed.W), C.double(placed.H))

	a.startTranslationRequest()
	t.window.Invalidate()
	t.window.Show()
	t.window.Focus()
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
	display, anchor := a.screenshotItemScreenAnchor(item)
	a.presentTranslationCard(item.png, display, anchor)
}

// translateRecentCapture provides a stable entry point for regression testing
// and for users who want to translate an already captured screenshot. The
// recent grid owns the capture bytes, so load them lazily instead of keeping a
// second copy in the settings view.
func (a *snipTick) translateRecentCapture(item *recentCaptureItem) {
	if a.quitting || a.capturing || item == nil || item.deleting {
		return
	}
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
		a.presentTranslationCard(data, displayID, anchor)
	})
}

func prepareTranslationImage(pngData []byte) []byte {
	if len(pngData) == 0 {
		return pngData
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || max(cfg.Width, cfg.Height) > 1600 {
		return pngData
	}
	src, err := png.Decode(bytes.NewReader(pngData))
	if err != nil || src.Bounds().Empty() {
		return pngData
	}
	b := src.Bounds()
	canvas := image.NewRGBA(b)
	draw.Draw(canvas, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, b, src, b.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 82}); err != nil || out.Len() >= len(pngData) {
		return pngData
	}
	return out.Bytes()
}

func (a *snipTick) startTranslationRequest() {
	t := &a.translation
	a.cancelTranslationJob()
	t.result = aiTranslation{}
	t.showOriginal = false
	t.copiedAt = time.Time{}
	t.copyFailed = false
	if len(t.png) == 0 {
		return
	}

	translator, badge, ok := a.currentAITranslator()
	if !ok {
		t.loading = false
		t.modelBadge = ""
		if conn, exists := a.aiConnection(a.prefs.ActiveAIConnection); exists {
			t.modelBadge = aiConnectionModelBadge(conn)
		}
		t.result = aiTranslation{}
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
	requestBytes := len(pngData)
	startedAt := time.Now()
	req := aiTranslationRequest{
		Target:    t.target.normalized(),
		AppLocale: mygo.App.Locale(),
	}
	req.Progress = func(part string) {
		mygo.RunOnMain(func() {
			if a.quitting || t.requestID != reqID {
				return
			}
			t.result.HasText = true
			t.result.Translation += part
			t.loading = true
			if t.window != nil {
				t.window.Invalidate()
			}
		})
	}
	if t.window != nil {
		t.window.Invalidate()
	}

	go func() {
		translated, err := translator(ctx, pngData, req)
		if translationMetricsEnabled() {
			log.Printf("translation timing: source_bytes=%d elapsed=%s success=%t", requestBytes, time.Since(startedAt).Round(time.Millisecond), err == nil)
		}
		mygo.RunOnMain(func() {
			if a.quitting || t.requestID != reqID {
				return
			}
			t.cancel = nil
			t.loading = false
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				t.result = aiTranslation{}
				t.errKind = classifyTranslationError(err)
			} else {
				t.errKind = translationErrNone
				t.result = translated
			}
			if t.window != nil {
				t.window.Invalidate()
			}
		})
	}()
}

func (a *snipTick) setTranslationTarget(next translationTarget, retranslate bool) {
	normalized := next.normalized()
	if a.prefs.TranslationTarget.normalized() != normalized {
		a.prefs.TranslationTarget = normalized
		a.status = ""
		a.savePreferences()
	}
	if retranslate {
		a.translation.target = normalized
	}
	if retranslate && a.translation.window != nil && a.translation.window.IsVisible() && len(a.translation.png) > 0 {
		a.startTranslationRequest()
	}
}

var writeTranslationClipboard = func(text string) clipboardResult {
	cStr := C.CString(text)
	defer C.free(unsafe.Pointer(cStr))
	return C.SNPWriteRecognizedScreenshotText(cStr, C.SNPScreenshotClipboardChangeCount())
}

func (a *snipTick) copyCurrentTranslation() {
	t := &a.translation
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

func (a *snipTick) toggleTranslationPin() {
	t := &a.translation
	t.pinned = !t.pinned
	a.playPinSound(t.pinned)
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

func (a *snipTick) measureDesiredTranslationCardHeight(c *ui.Context) int {
	t := &a.translation
	const chrome = translationHeaderHeight + 1 + 1 + translationFooterHeight
	const innerWidth = float32(translationCardWidth - 28)

	var bodyH float32
	switch {
	case t.loading && !t.result.HasText:
		bodyH = 74
	case t.errKind != translationErrNone:
		_, msgH := c.MeasureText(innerWidth-26, ui.Span{Text: a.translationErrorMessage(t.errKind), Size: 12.5})
		bodyH = 24 + 22 + msgH*1.22 + 40
	case !t.result.HasText:
		bodyH = 74
	default:
		_, transH := c.MeasureText(innerWidth-4, ui.Span{Text: t.result.Translation, Size: 13.5})
		bodyH = 24 + transH*1.26 + 8
		if t.loading {
			bodyH += 24
		}
		if t.result.SourceText != "" {
			bodyH += 30
			if t.showOriginal {
				_, srcH := c.MeasureText(innerWidth-24, ui.Span{Text: t.result.SourceText, Size: 12})
				bodyH += 8 + 20 + srcH*1.24
			}
		}
	}

	total := int(math.Ceil(float64(chrome + bodyH)))
	visible := translationVisibleFrame(t.displayID, t.anchor)
	maxH := translationMaxCardHeight
	if visible.H > 0 {
		maxH = min(maxH, max(translationMinCardHeight, int(visible.H)-32))
	}
	return max(translationMinCardHeight, min(maxH, total))
}

func (a *snipTick) syncTranslationWindowSize(wantCardH int, dropdownOpen bool) {
	t := &a.translation
	if t.window == nil {
		return
	}
	wantWinH := wantCardH
	if dropdownOpen && wantWinH < translationDropdownMinWindowHeight {
		wantWinH = translationDropdownMinWindowHeight
	}
	if wantCardH == t.appliedCardH && wantWinH == t.appliedWinH {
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
		if a.quitting || t.window == nil || !t.window.IsVisible() {
			return
		}
		handle := t.handle()
		current := windowScreenFrame(handle)
		visible := translationVisibleFrame(t.displayID, current)
		next := resizeTranslationCardFrame(current, visible, translationCardWidth, float64(t.appliedWinH))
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

func (a *snipTick) openAISettingsFromTranslation() {
	keepOpen := a.translation.pinned
	a.openSettingsPage(settingsAI)
	if !keepOpen {
		a.closeTranslationCard()
	}
}

func (a *snipTick) translationCardView(c *ui.Context) {
	theme := applySnipTickTheme(c)
	p := snipTickPalette(c)
	pp := paletteForPreview(theme.Dark)
	c.Root().Background(ui.Transparent)

	t := &a.translation
	wantCardH := a.measureDesiredTranslationCardHeight(c)

	canCopy := !t.loading && t.errKind == translationErrNone && t.result.HasText && t.result.Translation != ""
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, a.closeTranslationCard)
	c.OnWindowShortcut(0, ui.KeyEscape, a.closeTranslationCard)
	if canCopy {
		c.OnWindowShortcut(0, ui.KeyEnter, a.copyCurrentTranslation)
		c.OnWindowShortcut(ui.Cmd, ui.KeyC, a.copyCurrentTranslation)
	}

	var dropdownOpenNow bool
	ui.Column(c).FillWidth().Justify(ui.Start).Children(func() {
		card := ui.Column(c).FillWidth().Height(float32(wantCardH)).Shrink(0).Radius(dsRadiusLG).Clip().
			LinearGradient(ui.LinearGradient{Angle: 180, From: pp.cardTop, To: pp.cardBottom}).
			Border(1, pp.cardBorder)
		card.Children(func() {
			dropdownOpenNow = a.translationHeaderView(c, p)
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(pp.toolbarDivider)
			a.translationBodyView(c, p)
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(pp.toolbarDivider)
			a.translationFooterView(c, p, canCopy)
		})
	})

	t.dropdownOpened = dropdownOpenNow
	a.syncTranslationWindowSize(wantCardH, dropdownOpenNow)
}

func (a *snipTick) translationHeaderView(c *ui.Context, p dsPalette) bool {
	t := &a.translation
	var dropdownOpen bool

	ui.Row(c).FillWidth().Height(translationHeaderHeight).Shrink(0).Padding(0, 8).Gap(6).
		AlignItems(ui.Center).DragWindow().Children(func() {
		// Pin toggle button (left)
		pinLabel := localized("Pin Translation")
		pinIcon := iconPin
		if t.pinned {
			pinLabel = localized("Unpin Translation")
			pinIcon = iconPinFilled
		}
		pinBtn := ui.ButtonBase(c.Key("pin")).Size(26, 26).Shrink(0).Radius(7).Center().
			Cursor(ui.CursorPointer).Label(pinLabel).Tooltip(pinLabel).
			Transition(dsColorTransition(dsDurMicro)).OnClick(a.toggleTranslationPin)
		pinBg, pinFg := ui.Transparent, p.textSecondary
		switch {
		case t.pinned:
			pinBg, pinFg = p.accent, p.accentText
		case pinBtn.Pressed():
			pinBg, pinFg = p.surfaceControlPressed, p.textPrimary
		case pinBtn.Hovered():
			pinBg, pinFg = p.surfaceMeta, p.textPrimary
		}
		pinBtn.Background(pinBg).Children(func() {
			icon := ui.Icon(c, pinIcon).Size(13, 13).TextColor(pinFg).AccessHidden(true)
			dsPressedIcon(pinBtn, icon)
		})

		// Language bar (center): Source -> Target dropdown
		ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			sourceLabel := localized("Detecting…")
			switch {
			case t.result.HasText && t.result.SourceLanguage != "":
				sourceLabel = localizedLanguageDisplay(t.result.SourceLanguage)
			case !t.loading:
				sourceLabel = localized("Auto Detect")
			}
			ui.Text(c, sourceLabel).FontSize(12).FontWeight(500).TextColor(p.textSecondary).
				SingleLine().TruncateMiddle()
			ui.Text(c, "→").FontSize(11.5).TextColor(p.textTertiary).SingleLine().AccessHidden(true)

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
			dsSelectTrigger(trigger, p, dropdownOpen).Children(func() {
				ui.Text(c, triggerValue).FontSize(12).FontWeight(600).TextColor(p.textPrimary).SingleLine()
				dsSelectChevron(c, trigger, p, dropdownOpen)
			})
			sel.Popup(func(panel ui.Element) {
				dsSelectPanel(c, panel, trigger, p)
				panel.MinWidth(156).MaxWidth(240)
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
				a.setTranslationTarget(translationTarget(currentTarget), true)
			}
		})

		// Close button (right)
		closeLabel := localized("Close")
		closeBtn := ui.ButtonBase(c.Key("close")).Size(26, 26).Shrink(0).Radius(7).Center().
			Cursor(ui.CursorPointer).Label(closeLabel).Tooltip(closeLabel + " (Esc)").
			Transition(dsColorTransition(dsDurMicro)).OnClick(a.closeTranslationCard)
		closeBg, closeFg := ui.Transparent, p.textSecondary
		switch {
		case closeBtn.Pressed():
			closeBg, closeFg = p.surfaceControlPressed, p.textPrimary
		case closeBtn.Hovered():
			closeBg, closeFg = p.surfaceMeta, p.textPrimary
		}
		closeBtn.Background(closeBg).Children(func() {
			icon := ui.Icon(c, iconClose).Size(12, 12).TextColor(closeFg).AccessHidden(true)
			dsPressedIcon(closeBtn, icon)
		})
	})

	return dropdownOpen
}

func (a *snipTick) translationBodyView(c *ui.Context, p dsPalette) {
	t := &a.translation
	ui.Scroll(c.Key(fmt.Sprint(t.requestID))).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(12, 14).Gap(10).Children(func() {
			switch {
			case t.loading && !t.result.HasText:
				a.translationLoadingRow(c, p)
			case t.errKind != translationErrNone:
				a.translationErrorCallout(c, p, t.errKind)
			case !t.result.HasText:
				ui.Row(c).FillWidth().Padding(12, 4).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, iconAlert).Size(14, 14).Shrink(0).TextColor(p.textTertiary).AccessHidden(true)
					ui.Text(c, localized("No translatable text found.")).FontSize(13).TextColor(p.textSecondary).Wrap()
				})
			default:
				if t.loading {
					a.translationLoadingRow(c, p)
				}
				opacity := float32(1)
				if t.loading {
					opacity = 0.55
				}
				ui.Column(c.Key("translated-text")).FillWidth().Opacity(opacity).Selectable().Children(func() {
					ui.Text(c, t.result.Translation).FillWidth().FontSize(13.5).LineHeight(1.48).
						TextColor(p.textPrimary).Wrap()
				})

				if strings.TrimSpace(t.result.SourceText) != "" {
					a.translationOriginalSection(c, p)
				}
			}
		})
	})
}

func (a *snipTick) translationLoadingRow(c *ui.Context, p dsPalette) {
	dot := p.accent
	if !c.Preferences().ReduceMotion {
		elapsed := c.Now().UnixMilli() % 1200
		dot = dot.Alpha(0.45 + 0.55*float32(min(elapsed, 1200-elapsed))/600)
		c.After(60 * time.Millisecond)
	}
	ui.Row(c).Padding(4, 0).Gap(8).AlignItems(ui.Center).Role(ui.RoleStatus).Children(func() {
		ui.Box(c).Size(7, 7).Shrink(0).Radius(3.5).Background(dot).AccessHidden(true)
		ui.Text(c, localized("Translating…")).FontSize(12.5).FontWeight(500).TextColor(p.textSecondary).SingleLine()
	})
}

func (a *snipTick) translationOriginalSection(c *ui.Context, p dsPalette) {
	t := &a.translation
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		toggle := ui.ButtonBase(c.Key("toggle-original")).Height(22).Padding(0, 4).Gap(4).Radius(5).
			AlignSelf(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Label(localized("View Original")).Transition(dsColorTransition(dsDurMicro)).
			OnClick(func() {
				t.showOriginal = !t.showOriginal
				if t.window != nil {
					t.window.Invalidate()
				}
			})
		toggleBg, toggleFg := ui.Transparent, p.textSecondary
		if toggle.Hovered() || toggle.Pressed() {
			toggleBg, toggleFg = p.surfaceMeta, p.textPrimary
		}
		deg := float32(-90)
		if t.showOriginal {
			deg = 0
		}
		if !c.Preferences().ReduceMotion {
			deg = toggle.AnimateTo("orig-chevron", deg, ui.Animation{Duration: dsDurFast, Ease: dsEaseOut})
		}
		toggle.Background(toggleBg).Children(func() {
			ui.Icon(c, dsIconChevron).Size(11, 11).Shrink(0).TextColor(toggleFg).Rotate(deg).AccessHidden(true)
			ui.Text(c, localized("View Original")).FontSize(11.5).FontWeight(500).TextColor(toggleFg).SingleLine()
		})

		if t.showOriginal {
			ui.Column(c.Key("original-box")).FillWidth().Padding(8, 10).Radius(dsRadiusSM).
				Background(p.surfaceRecessed).Border(1, p.hairline).Selectable().Children(func() {
				ui.Text(c, t.result.SourceText).FillWidth().FontSize(12).LineHeight(1.42).
					TextColor(p.textSecondary).Wrap()
			})
		}
	})
}

func (a *snipTick) translationErrorCallout(c *ui.Context, p dsPalette, kind translationErrorKind) {
	tone := dsToneWarning
	if kind == translationErrAuth || kind == translationErrNetwork {
		tone = dsToneDanger
	}
	fg, bg, border := p.toneColors(tone)
	ui.Column(c).FillWidth().Padding(10, 12).Gap(8).Radius(dsRadiusMD).
		Background(bg).Border(1, border).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconAlert).Size(13, 13).Shrink(0).TextColor(fg).AccessHidden(true)
			ui.Text(c, a.translationErrorTitle(kind)).FontSize(12.5).FontWeight(600).TextColor(p.textPrimary).Wrap()
		})
		ui.Text(c, a.translationErrorMessage(kind)).FontSize(12).LineHeight(1.38).TextColor(p.textSecondary).Wrap()
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if kind == translationErrNoAI {
				dsCompactPrimaryButton(c, localized("Open AI Settings…")).OnClick(a.openAISettingsFromTranslation)
				if _, ready := a.readyAIConnection(); ready {
					dsCompactButton(c, localized("Retry")).OnClick(a.startTranslationRequest)
				}
			} else if kind.needsAISettings() {
				dsCompactPrimaryButton(c, localized("Check AI Settings…")).OnClick(a.openAISettingsFromTranslation)
				if kind.allowsRetry() {
					dsCompactButton(c, localized("Retry")).OnClick(a.startTranslationRequest)
				}
			} else {
				dsCompactPrimaryButton(c, localized("Retry")).OnClick(a.startTranslationRequest)
			}
		})
	})
}

func (a *snipTick) translationFooterView(c *ui.Context, p dsPalette, canCopy bool) {
	t := &a.translation
	now := c.Now()
	copiedActive := !t.copiedAt.IsZero() && !t.copyFailed && now.Before(t.copiedAt.Add(previewCopyFeedback))
	copyFailActive := !t.copiedAt.IsZero() && t.copyFailed && now.Before(t.copiedAt.Add(previewCopyFeedback))
	if copiedActive || copyFailActive {
		c.After(time.Until(t.copiedAt.Add(previewCopyFeedback)))
	}

	ui.Row(c).FillWidth().Height(translationFooterHeight).Shrink(0).Padding(0, 10, 0, 12).Gap(8).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		// Left: Provider · Model status indicator
		badge := t.modelBadge
		dotColor := p.success
		switch {
		case t.loading:
			dotColor = p.accent
		case t.errKind == translationErrNoAI:
			dotColor = p.textTertiary
			if badge == "" {
				badge = localized("AI Not Configured")
			}
		case t.errKind != translationErrNone:
			dotColor = p.warning
		case !t.result.HasText:
			dotColor = p.textTertiary
		}
		if badge == "" {
			badge = "AI"
		}
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dotColor).AccessHidden(true)
			ui.Text(c, badge).FontSize(11.5).TextColor(p.textTertiary).SingleLine().TruncateMiddle().Tooltip(badge)
		})

		// Right: Copy Translation button
		copyLabel := localized("Copy Translation")
		btn := ui.ButtonBase(c.Key("copy-translation")).Height(dsCompactControlHeight).Padding(0, 10).Gap(5).
			Radius(6).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
			Label(copyLabel).Tooltip(copyLabel + " (↩)").Disabled(!canCopy).
			Transition(dsColorTransition(dsDurMicro)).OnClick(a.copyCurrentTranslation)

		switch {
		case copiedActive:
			btn.Background(p.successSoft).Border(1, p.successBorder).Cursor(ui.CursorPointer)
			btn.Children(func() {
				check := ui.Icon(c, iconCheck).Size(12, 12).Shrink(0).TextColor(p.success).AccessHidden(true)
				dsCopyCheck(c, check, t.copiedAt, p.success)
				ui.Text(c, localized("Copied")).FontSize(11.5).FontWeight(600).TextColor(p.success).SingleLine()
			})
		case copyFailActive:
			btn.Background(p.dangerSoft).Border(1, p.dangerBorder).Cursor(ui.CursorPointer)
			btn.Children(func() {
				ui.Icon(c, iconAlert).Size(12, 12).Shrink(0).TextColor(p.danger).AccessHidden(true)
				ui.Text(c, localized("Clipboard Write Failed")).FontSize(11.5).FontWeight(600).TextColor(p.danger).SingleLine()
			})
		case !canCopy:
			btn.Background(p.surfaceMeta).Border(1, p.hairline).Opacity(0.48)
			btn.Children(func() {
				ui.Icon(c, iconCopy).Size(12, 12).Shrink(0).TextColor(p.textTertiary).AccessHidden(true)
				ui.Text(c, copyLabel).FontSize(11.5).FontWeight(500).TextColor(p.textTertiary).SingleLine()
			})
		default:
			bg, fg := p.accent, p.accentText
			switch {
			case btn.Pressed():
				bg = p.accentPressed
			case btn.Hovered():
				bg = p.accentHover
			}
			btn.Background(bg).Cursor(ui.CursorPointer).Children(func() {
				icon := ui.Icon(c, iconCopy).Size(12, 12).Shrink(0).TextColor(fg).AccessHidden(true)
				dsPressedIcon(btn, icon)
				ui.Text(c, copyLabel).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
			})
		}
	})
}
