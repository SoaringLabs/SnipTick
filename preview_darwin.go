//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

const (
	previewCardWidth        = 328
	previewPadX             = 16
	previewPadTop           = 10
	previewPadBottom        = 18
	previewWidth            = previewCardWidth + previewPadX*2
	previewGap              = 10
	previewMaxHeight        = 488
	previewFadeSize         = 52
	previewStagePadding     = 8
	previewStageMinHeight   = 112
	previewStageMaxHeight   = 180
	previewPlaceholderStage = 148
	previewToolbarHeight    = 40
	previewActionHeight     = dsCompactControlHeight
	previewCopyWidth        = 70
	previewSaveWidth        = 62
	previewThumbWidth       = previewCardWidth - 2*previewStagePadding
	previewThumbHeight      = previewStageMaxHeight - 2*previewStagePadding

	previewLifetime            = 20 * time.Second
	previewCopyFeedback        = dsDurHoldCopy
	previewCopyFade            = dsDurFadeCopy
	previewSaveFeedback        = 3 * time.Second
	previewInitialCopyFeedback = dsDurHoldAutoCopy
	previewInitialCopyFade     = 300 * time.Millisecond
	previewCopyFailurePulse    = 200 * time.Millisecond
	previewSlide               = 28
	previewEnter               = dsDurPanelEnter
	previewExit                = dsDurPanelExit
	previewSwipeExit           = 210 * time.Millisecond
	previewSwipeDismissDist    = 84
	previewSwipeDismissProject = 115
	previewSwipeFlickMinDist   = 18
	previewSwipeFlickMinVel    = 220
	previewSwipeCancelVel      = -180
)

var (
	iconCheck = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.5 6.5 11.5 12.5 5"/></svg>`,
	))
	iconAlert = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.75"/><path d="M8 5.2v3.3"/><circle cx="8" cy="11.1" r="0.6" fill="currentColor" stroke="none"/></svg>`,
	))
	iconCopy = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect x="5.75" y="5.75" width="7.5" height="7.5" rx="1.6"/><path d="M3.75 10.25h-.5a1.5 1.5 0 0 1-1.5-1.5v-5.5a1.5 1.5 0 0 1 1.5-1.5h5.5a1.5 1.5 0 0 1 1.5 1.5v.5"/></svg>`,
	))
	iconSave = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2v8m-3-3 3 3 3-3M2.5 11v1.5A1.5 1.5 0 0 0 4 14h8a1.5 1.5 0 0 0 1.5-1.5V11"/></svg>`,
	))
	iconPin = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="m9.5 2 4.5 4.5-2.5.8-2 2 .1 2.7L4 6.4l2.7.1 2-2 .8-2.5ZM6.8 9.2 3 13"/></svg>`,
	))
	iconPinFilled = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor"><path d="M5 1.75h6a.75.75 0 0 1 .32 1.43l-.99.47v3.2l1.5 1.5a.75.75 0 0 1-.53 1.28H8.75v3.7L8 15l-.75-1.67v-3.7H4.7a.75.75 0 0 1-.53-1.28l1.5-1.5v-3.2l-.99-.47A.75.75 0 0 1 5 1.75Z"/></svg>`,
	))
	iconClose = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M4.5 4.5 11.5 11.5M11.5 4.5 4.5 11.5"/></svg>`,
	))
	iconImagePlaceholder = ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2.75" y="3.75" width="14.5" height="12.5" rx="2.2"/><circle cx="7.2" cy="8" r="1.2"/><path d="m17.2 13-3.7-3.7a1.2 1.2 0 0 0-1.7 0L5.5 15.6"/></svg>`,
	))
)

type previewPalette struct {
	cardTop          ui.Color
	cardBottom       ui.Color
	cardBorder       ui.Color
	floatingBorder   ui.Color
	floatingContact  ui.Color
	cardHighlight    ui.Color
	shadowContact    ui.Color
	shadowAmbient    ui.Color
	shadowHover      ui.Color
	stageBg          ui.Color
	toolbarDivider   ui.Color
	stageInset       ui.Color
	thumbFrameBg     ui.Color
	thumbFrameBorder ui.Color
	thumbFrameShadow ui.Color
	textMuted        ui.Color
	overlayBg        ui.Color
	overlayBorder    ui.Color
	overlayShadow    ui.Color
	countdownTrack   ui.Color
	dangerBg         ui.Color
	dangerBorder     ui.Color
	dangerFg         ui.Color
	btnBg            ui.Color
	btnBorder        ui.Color
	btnText          ui.Color
	btnSuccessBg     ui.Color
	btnSuccessText   ui.Color
	closeHover       ui.Color
	closePressed     ui.Color
	closeIcon        ui.Color
	closeIconHover   ui.Color
}

func paletteForPreview(dark bool) previewPalette {
	if dark {
		return previewPalette{
			cardTop:          ui.RGBA(44, 46, 54, 0.97),
			cardBottom:       ui.RGBA(33, 34, 41, 0.97),
			cardBorder:       ui.RGBA(255, 255, 255, 0.14),
			floatingBorder:   ui.RGBA(255, 255, 255, 0.08),
			floatingContact:  ui.RGBA(0, 0, 0, 0.20),
			cardHighlight:    ui.RGBA(255, 255, 255, 0.10),
			shadowContact:    ui.RGBA(0, 0, 0, 0.45),
			shadowAmbient:    ui.RGBA(0, 0, 0, 0.26),
			shadowHover:      ui.RGBA(0, 0, 0, 0.54),
			stageBg:          ui.RGB(21, 23, 28),
			toolbarDivider:   ui.RGBA(255, 255, 255, 0.08),
			stageInset:       ui.RGBA(0, 0, 0, 0.40),
			thumbFrameBg:     ui.RGB(28, 30, 36),
			thumbFrameBorder: ui.RGBA(255, 255, 255, 0.12),
			thumbFrameShadow: ui.RGBA(0, 0, 0, 0.48),
			textMuted:        ui.RGB(154, 162, 177),
			overlayBg:        ui.RGBA(22, 24, 31, 0.86),
			overlayBorder:    ui.RGBA(255, 255, 255, 0.16),
			overlayShadow:    ui.RGBA(0, 0, 0, 0.45),
			countdownTrack:   ui.RGBA(255, 255, 255, 0.20),
			dangerBg:         ui.RGBA(48, 22, 26, 0.92),
			dangerBorder:     ui.RGBA(248, 113, 113, 0.40),
			dangerFg:         ui.RGB(252, 165, 165),
			btnBg:            ui.RGBA(255, 255, 255, 0.09),
			btnBorder:        ui.RGBA(255, 255, 255, 0.11),
			btnText:          ui.RGB(241, 245, 249),
			btnSuccessBg:     ui.RGBA(52, 211, 153, 0.17),
			btnSuccessText:   ui.RGB(110, 231, 183),
			closeHover:       ui.RGBA(34, 37, 46, 0.94),
			closePressed:     ui.RGBA(45, 49, 61, 0.98),
			closeIcon:        ui.RGB(203, 213, 225),
			closeIconHover:   ui.RGB(255, 255, 255),
		}
	}
	return previewPalette{
		cardTop:          ui.RGBA(255, 255, 255, 0.98),
		cardBottom:       ui.RGBA(247, 248, 252, 0.97),
		cardBorder:       ui.RGBA(15, 23, 42, 0.11),
		floatingBorder:   ui.RGBA(15, 23, 42, 0.07),
		floatingContact:  ui.RGBA(15, 23, 42, 0.035),
		cardHighlight:    ui.RGBA(255, 255, 255, 0.95),
		shadowContact:    ui.RGBA(15, 23, 42, 0.08),
		shadowAmbient:    ui.RGBA(15, 23, 42, 0.10),
		shadowHover:      ui.RGBA(15, 23, 42, 0.25),
		stageBg:          ui.RGB(230, 234, 240),
		toolbarDivider:   ui.RGBA(15, 23, 42, 0.07),
		stageInset:       ui.RGBA(15, 23, 42, 0.07),
		thumbFrameBg:     ui.RGB(255, 255, 255),
		thumbFrameBorder: ui.RGBA(15, 23, 42, 0.10),
		thumbFrameShadow: ui.RGBA(15, 23, 42, 0.15),
		textMuted:        ui.RGB(100, 116, 139),
		overlayBg:        ui.RGBA(255, 255, 255, 0.90),
		overlayBorder:    ui.RGBA(15, 23, 42, 0.14),
		overlayShadow:    ui.RGBA(15, 23, 42, 0.16),
		countdownTrack:   ui.RGBA(15, 23, 42, 0.14),
		dangerBg:         ui.RGBA(254, 242, 242, 0.95),
		dangerBorder:     ui.RGBA(220, 38, 38, 0.28),
		dangerFg:         ui.RGB(185, 28, 28),
		btnBg:            ui.RGBA(15, 23, 42, 0.055),
		btnBorder:        ui.RGBA(15, 23, 42, 0.09),
		btnText:          ui.RGB(30, 41, 59),
		btnSuccessBg:     ui.RGBA(22, 163, 74, 0.13),
		btnSuccessText:   ui.RGB(21, 128, 61),
		closeHover:       ui.RGBA(255, 255, 255, 0.98),
		closePressed:     ui.RGB(241, 245, 249),
		closeIcon:        ui.RGB(71, 85, 105),
		closeIconHover:   ui.RGB(15, 23, 42),
	}
}

type previewItem struct {
	recentID                   string
	ocr                        *captureOCR
	id                         uint64
	png                        []byte
	bitmap                     *ui.Bitmap
	width, height              int
	dimensions                 string
	meta                       string
	clipboard                  clipboardResult
	copyFeedbackAt             time.Time
	copyFeedbackManual         bool
	pinned                     bool
	created, leaveAt, reflowAt time.Time
	capturedAt                 time.Time
	saveFeedbackAt             time.Time
	saveFailed                 bool
	actionFeedback             string
	actionFeedbackUntil        time.Time
	actionFailed               bool
	pausedAt                   time.Time
	pausedDuration             time.Duration
	reflowFrom                 float32
	dragOffset                 ui.Point
	dragging                   bool
	swipedOut                  bool
	swipeDir                   float32
	swipeStartOpacity          float32
}

type previewStack struct {
	items        []*previewItem
	saving       *previewItem
	viewing      *previewItem
	exporting    *previewItem
	reading      *previewItem
	systemAction *screenshotSystemAction
	nextID       uint64
	display      uint
	position     previewPosition
	height       int
	scroll       ui.ScrollState
	timer        *time.Timer
	timerID      uint64
}

func (p previewPosition) native() C.SNPPreviewPosition {
	switch p.normalized() {
	case previewPositionBottomLeft:
		return C.SNPPreviewPositionBottomLeft
	case previewPositionTopRight:
		return C.SNPPreviewPositionTopRight
	case previewPositionTopLeft:
		return C.SNPPreviewPositionTopLeft
	default:
		return C.SNPPreviewPositionBottomRight
	}
}

func (p previewPosition) outwardSign() float32 {
	if p.isLeft() {
		return -1
	}
	return 1
}

func previewVisualItems(items []*previewItem, pos previewPosition) []*previewItem {
	if !pos.isTop() || len(items) <= 1 {
		return items
	}
	ordered := slices.Clone(items)
	slices.Reverse(ordered)
	return ordered
}

func (s *previewStack) effectivePosition() previewPosition {
	return s.position.normalized()
}

func (a *snipTick) previewPosition() previewPosition {
	if a.previews.position != "" {
		return a.previews.position.normalized()
	}
	return a.prefs.PreviewPosition.normalized()
}

func (a *snipTick) setPreviewPosition(pos previewPosition) {
	pos = pos.normalized()
	if a.prefs.PreviewPosition == pos && a.previews.position == pos {
		return
	}
	a.prefs.PreviewPosition = pos
	a.status = ""
	a.savePreferences()
	a.previews.setPosition(a, pos, time.Now())
}

func bitmapFromPremultipliedRGBA(pixels []byte, width, height int) *ui.Bitmap {
	if width <= 0 || height <= 0 || len(pixels) != width*height*4 {
		return nil
	}
	return ui.NewBitmap(&image.RGBA{
		Pix:    pixels,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	})
}

func (s *previewStack) add(a *snipTick, png, thumbPixels []byte, thumbW, thumbH, width, height int, display uint, clipboard clipboardResult, shared *captureOCR) {
	now := time.Now()
	item := s.newItem(png, thumbPixels, thumbW, thumbH, width, height, clipboard, shared, now)
	item.recentID = a.recentID(shared)
	s.enqueue(a, item, display, now)
}

func (s *previewStack) newItem(png, thumbPixels []byte, thumbW, thumbH, width, height int, clipboard clipboardResult, shared *captureOCR, now time.Time) *previewItem {
	s.nextID++
	dimensions := fmt.Sprintf("%d × %d", width, height)
	meta := dimensions + " px"
	if len(png) > 0 {
		meta = fmt.Sprintf("%s · %s", dimensions, formatByteSize(len(png)))
	}
	item := &previewItem{
		ocr:        shared,
		id:         s.nextID,
		png:        png,
		bitmap:     bitmapFromPremultipliedRGBA(thumbPixels, thumbW, thumbH),
		width:      width,
		height:     height,
		dimensions: dimensions,
		meta:       meta,
		created:    now,
	}
	item.setCopyFeedback(now, clipboard, false)
	return item
}

func (s *previewStack) enqueue(a *snipTick, item *previewItem, display uint, now time.Time) {
	s.display = display
	if a.prefs.PreviewPosition != "" {
		s.position = a.prefs.PreviewPosition.normalized()
	}
	next := append(slices.Clone(s.items), item)
	s.layout(next, s.heightLimit(), true, now)
	s.syncWindow(a)
	s.schedule(a, now)
}

func (s *previewStack) applyPosition(pos previewPosition, limit int, now time.Time) {
	pos = pos.normalized()
	oldPos := s.effectivePosition()
	s.position = pos
	if len(s.items) == 0 {
		return
	}
	if oldPos.isTop() != pos.isTop() {
		s.layout(s.items, limit, true, now)
		for _, item := range s.items {
			item.reflowFrom = 0
		}
	}
	if oldPos.isLeft() != pos.isLeft() {
		for _, item := range s.items {
			if item.leaveAt.IsZero() && !item.dragging {
				item.dragOffset = ui.Point{}
			}
		}
	}
}

func (s *previewStack) setPosition(a *snipTick, pos previewPosition, now time.Time) {
	s.applyPosition(pos, s.heightLimit(), now)
	if len(s.items) > 0 && a.preview != nil && a.preview.IsVisible() {
		s.syncWindow(a)
	}
}

func previewCardPositions(items []*previewItem) ([]int, int) {
	if len(items) == 0 {
		return nil, 0
	}
	tops := make([]int, len(items))
	y := previewPadTop
	for i, item := range items {
		tops[i] = y
		y += item.stageHeight() + 1 + previewToolbarHeight + previewGap
	}
	return tops, y - previewGap + previewPadBottom
}

func (s *previewStack) heightLimit() int {
	return int(C.SNPPreviewHeightLimit(C.uint(s.display), previewMaxHeight))
}

func (s *previewStack) layout(next []*previewItem, limit int, followNewest bool, now time.Time) {
	pos := s.effectivePosition()
	oldVisual := previewVisualItems(s.items, pos)
	newVisual := previewVisualItems(next, pos)
	oldTops, oldContentHeight := previewCardPositions(oldVisual)
	newTops, newContentHeight := previewCardPositions(newVisual)
	oldHeight, oldScroll := s.height, s.scroll.Y
	oldMax := float32(oldContentHeight - oldHeight)
	newHeight := min(newContentHeight, limit)
	newMax := float32(newContentHeight - newHeight)
	newScroll := min(oldScroll, newMax)

	followEdge := followNewest
	if pos.isTop() {
		followEdge = followEdge || oldScroll <= 1
	} else {
		followEdge = followEdge || oldScroll >= oldMax-1
	}
	if followEdge {
		if pos.isTop() {
			newScroll = 0
		} else {
			newScroll = newMax
		}
	} else {
		for i, item := range oldVisual {
			if i+1 < len(oldTops) && float32(oldTops[i+1]) <= oldScroll {
				continue
			}
			if j := slices.Index(newVisual, item); j >= 0 {
				newScroll = min(newMax, max(0, oldScroll+float32(newTops[j]-oldTops[i])))
				break
			}
		}
	}

	// Preserve each card's position relative to the display's anchored edge
	// as the viewport resizes, then animate to its new position.
	for i, item := range newVisual {
		if j := slices.Index(oldVisual, item); j >= 0 {
			var oldY, newY float32
			if pos.isTop() {
				oldY = float32(oldTops[j]) - oldScroll + item.verticalOffset(now)
				newY = float32(newTops[i]) - newScroll
			} else {
				oldY = float32(oldTops[j]-oldHeight) - oldScroll + item.verticalOffset(now)
				newY = float32(newTops[i]-newHeight) - newScroll
			}
			item.reflowAt, item.reflowFrom = now, oldY-newY
		}
	}
	s.items, s.height = next, newHeight
	s.scroll.Y, s.scroll.MaxY = newScroll, newMax
}

func (s *previewStack) syncWindow(a *snipTick) {
	if a.capturing || a.preview == nil {
		return
	}
	if len(s.items) == 0 {
		if a.preview.IsVisible() {
			a.preview.Hide()
		}
		a.preview.Invalidate()
		return
	}
	C.SNPPlacePreview(C.uintptr_t(a.preview.NativeHandle()), C.uint(s.display), previewWidth, C.int(s.height), s.effectivePosition().native())
	a.preview.Invalidate()
	if !a.preview.IsVisible() {
		a.preview.ShowInactive()
	}
}

func (s *previewStack) stopTimer() {
	s.timerID++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (s *previewStack) schedule(a *snipTick, now time.Time) {
	s.stopTimer()
	if a.preview == nil {
		return
	}
	var next time.Time
	pick := func(at time.Time) {
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	for _, item := range s.items {
		if !item.leaveAt.IsZero() {
			pick(item.leaveAt.Add(item.exitDuration()))
		} else if item.pausedAt.IsZero() {
			pick(item.expiresAt())
		}
	}
	if next.IsZero() {
		return
	}
	id := s.timerID
	delay := max(0, next.Sub(now))
	s.timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if !a.quitting && s.timerID == id {
				s.advance(a, time.Now())
			}
		})
	})
}

func (s *previewStack) advance(a *snipTick, now time.Time) {
	var next []*previewItem
	for _, item := range s.items {
		if !item.leaveAt.IsZero() && !now.Before(item.leaveAt.Add(item.exitDuration())) {
			continue
		}
		if item.leaveAt.IsZero() && item.pausedAt.IsZero() && !now.Before(item.expiresAt()) {
			item.leaveAt = now
		}
		next = append(next, item)
	}
	if len(next) < len(s.items) {
		s.layout(next, s.heightLimit(), false, now)
		// Expiry updates a visible stack without surfacing a hidden preview.
		if a.preview != nil && a.preview.IsVisible() {
			s.syncWindow(a)
		}
	} else if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (s *previewStack) dismiss(a *snipTick, item *previewItem) {
	if p := a.pinFor(item); p != nil {
		a.closePin(p)
		return
	}
	if !item.leaveAt.IsZero() {
		return
	}
	now := time.Now()
	item.leaveAt = now
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (s *previewStack) dismissBySwipe(a *snipTick, item *previewItem, now time.Time, startOpacity, dir float32) {
	if !item.leaveAt.IsZero() {
		return
	}
	item.leaveAt = now
	item.swipedOut = true
	item.swipeDir = dir
	item.swipeStartOpacity = max(0.15, startOpacity)
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (s *previewStack) dismissAll(a *snipTick) {
	now := time.Now()
	for _, item := range s.items {
		if item.leaveAt.IsZero() {
			item.leaveAt = now
		}
	}
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (p *previewItem) setCopyFeedback(now time.Time, result clipboardResult, manual bool) {
	p.copyFeedbackAt = now
	p.copyFeedbackManual = manual
	p.clipboard = result
}

func (s *previewStack) copy(a *snipTick, item *previewItem, now time.Time) {
	item.setCopyFeedback(now, writeClipboard(item.png), true)
	if w := a.screenshotWindow(item); w != nil {
		w.Invalidate()
	}
}

func (s *previewStack) openLargePreview(a *snipTick, item *previewItem, now time.Time) {
	if a.preview == nil || !s.canUseScreenshot(a, item) {
		return
	}
	s.viewing = item
	defer a.invalidateScreenshotWindows()
	display := s.display
	if p := a.pinFor(item); p != nil {
		display = uint(C.SNPWindowDisplayID(p.handle()))
	}
	if C.SNPShowLargePreview(unsafe.Pointer(unsafe.SliceData(item.png)), C.size_t(len(item.png)), C.uint(display)) == 0 {
		s.viewing = nil
		return
	}
	s.updateCountdown(item, now, false)
	s.schedule(a, now)
}

//export SNPLargePreviewClosed
func SNPLargePreviewClosed() {
	s := &app.previews
	item := s.viewing
	s.viewing = nil
	if item != nil && !app.quitting {
		now := time.Now()
		s.updateCountdown(item, now, false)
		app.invalidateScreenshotWindows()
		s.schedule(&app, now)
	}
	app.recentLargePreviewClosed()
}

func easeOut(now, start time.Time, duration time.Duration) float32 {
	progress := min(1, max(0, float32(now.Sub(start))/float32(duration)))
	rest := 1 - progress
	return 1 - rest*rest*rest
}

func (p *previewItem) verticalOffset(now time.Time) float32 {
	return p.reflowFrom * (1 - easeOut(now, p.reflowAt, previewEnter))
}

func (p *previewItem) expiresAt() time.Time {
	return p.created.Add(previewLifetime + p.pausedDuration)
}

func (p *previewItem) setCountdownPaused(now time.Time, paused bool) bool {
	wasPaused := !p.pausedAt.IsZero()
	if paused == wasPaused {
		return false
	}
	if paused {
		if !p.leaveAt.IsZero() || !now.Before(p.expiresAt()) {
			return false
		}
		p.pausedAt = now
	} else {
		p.pausedDuration += now.Sub(p.pausedAt)
		p.pausedAt = time.Time{}
	}
	return true
}

func (s *previewStack) resumeCountdowns(a *snipTick, now time.Time) {
	for _, item := range s.items {
		s.updateCountdown(item, now, false)
	}
	s.schedule(a, now)
}

func (s *previewStack) updateCountdown(item *previewItem, now time.Time, interacting bool) bool {
	return item.setCountdownPaused(now, interacting || item.pinned || s.saving == item || s.viewing == item || s.exporting == item ||
		s.reading == item || (s.systemAction != nil && s.systemAction.item == item))
}

func (s *previewStack) togglePin(a *snipTick, item *previewItem, now time.Time, interacting bool) {
	if !item.leaveAt.IsZero() || (item.pausedAt.IsZero() && !now.Before(item.expiresAt())) {
		return
	}
	if a.preview != nil && len(item.png) > 0 {
		a.preview.Update(func() {
			if p := a.pinFor(item); p != nil {
				a.returnPin(p)
			} else if slices.Contains(s.items, item) {
				a.attachPin(item, s.display)
			}
		})
		return
	}
	item.pinned = !item.pinned
	s.updateCountdown(item, now, interacting)
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (p *previewItem) drawCountdown(painter *ui.Painter, bounds ui.Rect, track, accent ui.Color, reduceMotion bool) {
	if p.pinned {
		return
	}
	const stroke = 1.75
	cx, cy := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	var ring ui.Path
	ring.Circle(cx, cy, bounds.W/2-2.25)
	painter.StrokePath(&ring, stroke, track)

	now := painter.Now()
	if !p.pausedAt.IsZero() {
		now = p.pausedAt
		accent = accent.Alpha(0.55)
	} else if !p.leaveAt.IsZero() {
		now = p.leaveAt
	}
	remaining := min(previewLifetime, p.expiresAt().Sub(now))
	if remaining <= 0 {
		return
	}

	elapsed := 1 - float32(remaining)/float32(previewLifetime)
	// Circle starts at three o'clock. Rotate the arc so it drains from the top.
	painter.Transform(ui.Rotation(-90), cx, cy, func() {
		painter.StrokePath(ring.Trim(elapsed, 1), stroke, accent)
	})
	if p.leaveAt.IsZero() && p.pausedAt.IsZero() {
		if reduceMotion {
			painter.After(min(remaining, time.Second))
		} else {
			painter.AnimationFrameRate(15)
		}
	}
}

func (p *previewItem) exitDuration() time.Duration {
	if p.swipedOut {
		return previewSwipeExit
	}
	return previewExit
}

func dragFadeOpacity(dragX float32) float32 {
	if dragX <= 0 {
		return 1
	}
	return 1 - min(0.72, dragX/180)
}

func shouldDismissSwipe(offsetX, velocityX, projectedX float32) bool {
	if velocityX < previewSwipeCancelVel {
		return false
	}
	if offsetX >= previewSwipeDismissDist && projectedX >= 48 {
		return true
	}
	return offsetX >= previewSwipeFlickMinDist &&
		velocityX >= previewSwipeFlickMinVel &&
		projectedX >= previewSwipeDismissProject
}

func formatByteSize(n int) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (p *previewItem) exportTime() time.Time {
	if !p.capturedAt.IsZero() {
		return p.capturedAt
	}
	return p.created
}

func (p *previewItem) thumbnailSize() (width, height float32) {
	if p.bitmap == nil {
		return 0, 0
	}
	w, h := ui.ImageSize(p.bitmap)
	if w <= 0 || h <= 0 {
		w, h = float32(p.width), float32(p.height)
	}
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	scale := min(1, previewThumbWidth/w, previewThumbHeight/h)
	return max(6, float32(math.Round(float64(w*scale)))), max(6, float32(math.Round(float64(h*scale))))
}

func (p *previewItem) stageHeight() int {
	_, h := p.thumbnailSize()
	if h == 0 {
		return previewPlaceholderStage
	}
	return max(previewStageMinHeight, int(h)+2*previewStagePadding)
}

func (a *snipTick) previewView(c *ui.Context) {
	s := &a.previews
	pos := a.previewPosition()
	p := paletteForPreview(applySnipTickTheme(c).Dark)
	c.Root().Background(ui.Transparent)
	c.OnShortcut(0, ui.KeyEscape, func() {
		if s.exporting == nil {
			s.dismissAll(a)
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyC, func() {
		for _, item := range slices.Backward(s.items) {
			if item.leaveAt.IsZero() {
				s.copy(a, item, c.Now())
				return
			}
		}
	})

	viewportH := float32(max(s.height, 1))
	fadeTop := s.scroll.Y > 1
	fadeBottom := s.scroll.MaxY > 1 && s.scroll.Y < s.scroll.MaxY-1

	viewport := ui.Box(c).Fill().Clip()
	if fadeTop || fadeBottom {
		black := ui.RGB(0, 0, 0)
		topFadeSize, topFadeCap := float32(previewFadeSize), float32(0.24)
		bottomFadeSize, bottomFadeCap := float32(28), float32(0.14)
		if pos.isTop() {
			topFadeSize, topFadeCap = 28, 0.14
			bottomFadeSize, bottomFadeCap = previewFadeSize, 0.24
		}
		var stops []ui.GradientStop
		if fadeTop {
			topStop := min(topFadeSize/viewportH, topFadeCap)
			stops = append(stops,
				ui.GradientStop{Color: ui.Transparent, At: 0},
				ui.GradientStop{Color: black.Alpha(0.32), At: topStop * 0.35},
				ui.GradientStop{Color: black.Alpha(0.78), At: topStop * 0.72},
				ui.GradientStop{Color: black, At: topStop},
			)
		} else {
			stops = append(stops, ui.GradientStop{Color: black, At: 0})
		}
		if fadeBottom {
			bottomStop := max(1-min(bottomFadeSize/viewportH, bottomFadeCap), 1-bottomFadeCap)
			stops = append(stops,
				ui.GradientStop{Color: black, At: bottomStop},
				ui.GradientStop{Color: black.Alpha(0.78), At: bottomStop + (1-bottomStop)*0.28},
				ui.GradientStop{Color: black.Alpha(0.32), At: bottomStop + (1-bottomStop)*0.65},
				ui.GradientStop{Color: ui.Transparent, At: 1},
			)
		} else {
			stops = append(stops, ui.GradientStop{Color: black, At: 1})
		}
		viewport.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: stops})
	}

	visual := previewVisualItems(s.items, pos)
	viewport.Children(func() {
		ui.Scroll(c).Fill().TrackScroll(&s.scroll).Scrollbars(false).Children(func() {
			ui.Column(c).
				PaddingTop(previewPadTop).
				PaddingBottom(previewPadBottom).
				PaddingLeft(previewPadX).
				PaddingRight(previewPadX).
				Gap(previewGap).
				Children(func() {
					for _, item := range visual {
						a.previewCard(c.Key(item.id), item, p, pos)
					}
				})
		})
	})
}

var floatingCardEase = ui.CubicBezier(0.37, 0, 0.63, 1)

// Keep the outline and shadow footprint fixed inside the preview gutters.
// AnimateTo handles interrupted fades and the system Reduce Motion preference.
func applyFloatingCardShadow(c *ui.Context, card ui.Element, p previewPalette, active bool) {
	var target float32
	if active {
		target = 1
	}
	hover := card.AnimateTo("floating-card-hover", target, ui.Animation{
		Duration: 360 * time.Millisecond, Ease: floatingCardEase,
	})
	border := p.floatingBorder
	if c.Preferences().HighContrast {
		border = snipTickPalette(c).hairline
	}
	card.Border(1, border).
		Shadow(0, 1, 2, 0, p.floatingContact).
		Shadow(0, 4, 12, -3, p.shadowAmbient.Mix(p.shadowHover, hover))
}

func (a *snipTick) previewCard(c *ui.Context, item *previewItem, p previewPalette, pos previewPosition) {
	s, now := &a.previews, c.Now()
	dir := pos.outwardSign()
	accent := c.Theme().Accent
	reduceMotion := c.Preferences().ReduceMotion
	entryOpacity := easeOut(now, item.created, previewEnter)
	x := dir * previewSlide * (1 - entryOpacity)
	y := item.verticalOffset(now)

	stageHeight := float32(item.stageHeight())
	card := ui.Box(c).
		Width(previewCardWidth).
		Height(stageHeight+1+previewToolbarHeight).
		Shrink(0).
		Radius(dsRadiusLG).
		LinearGradient(ui.LinearGradient{Angle: 180, From: p.cardTop, To: p.cardBottom}).
		InsetShadow(0, 1, 0, 0, p.cardHighlight)

	dragBounds := &ui.Rect{X: 0, W: previewWidth}
	if dir < 0 {
		dragBounds = &ui.Rect{X: -previewWidth, W: previewWidth}
	}
	vx, _, _ := card.DragEnded()
	card.Draggable(&item.dragOffset, ui.DraggableOptions{
		Axis:   ui.Horizontal,
		Bounds: dragBounds,
		Snap: func(projected ui.Point) ui.Point {
			if !item.leaveAt.IsZero() {
				if item.swipedOut {
					swipeDir := item.swipeDir
					if swipeDir == 0 {
						swipeDir = dir
					}
					return ui.Point{X: swipeDir * previewWidth}
				}
				return ui.Point{}
			}
			outwardOffset := dir * item.dragOffset.X
			if shouldDismissSwipe(outwardOffset, dir*vx, dir*projected.X) {
				startOpacity := entryOpacity * dragFadeOpacity(outwardOffset)
				s.dismissBySwipe(a, item, now, startOpacity, dir)
				return ui.Point{X: dir * previewWidth}
			}
			return ui.Point{}
		},
	})

	dragX := card.DragOffset().X
	item.dragging = card.Dragging()
	leaving := !item.leaveAt.IsZero()

	opacity := entryOpacity
	if leaving {
		exit := easeOut(now, item.leaveAt, item.exitDuration())
		if item.swipedOut {
			opacity = item.swipeStartOpacity * (1 - exit)
		} else {
			x += dir * previewSlide * exit
			opacity *= 1 - exit
		}
	} else if outwardDrag := dir * dragX; outwardDrag > 0 {
		opacity *= dragFadeOpacity(outwardDrag)
	}

	if (!leaving && entryOpacity < 1) || (leaving && now.Before(item.leaveAt.Add(item.exitDuration()))) || y != 0 {
		c.AnimationFrame()
	}
	if reduceMotion {
		x, y = 0, 0
	}

	card.Translate(x, y).Opacity(opacity).IgnoreInput(leaving)
	if item.dragging {
		card.Cursor(ui.CursorGrabbing)
	}
	if len(item.png) > 0 && s.saving == nil {
		// Blank stage space still opens the viewer on a click.
		card.OnClick(func() {
			_, y, over := card.PointerPosition()
			if over && y >= 0 && y < stageHeight {
				s.openLargePreview(a, item, c.Now())
			}
		})
	}

	hovered := card.Hovered()
	if !a.capturing && !leaving && s.updateCountdown(item, now, hovered || item.dragging) {
		s.schedule(a, now)
	}

	applyFloatingCardShadow(c, card, p, (hovered || item.dragging) && !leaving)

	card.Children(func() {
		ui.Column(c).Fill().Radius(14).Clip().Children(func() {
			stage := ui.Box(c).
				FillWidth().
				Height(stageHeight).
				Shrink(0).
				Center().
				Background(p.stageBg).
				InsetShadow(0, 1, 3, 0, p.stageInset)
			if len(item.png) > 0 && s.saving == nil && !item.dragging {
				stage.Cursor(ui.CursorPointer)
			}
			stage.Children(func() {
				a.previewThumbnail(c, item, p)
				previewStatus(c, item, p)
				a.previewPinButton(c, item, p, hovered)
				a.previewCloseButton(c, item, p, accent, reduceMotion)
			})

			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(p.toolbarDivider)
			a.previewToolbar(c, item, p, accent)
		})
	})
}

func (a *snipTick) previewThumbnail(c *ui.Context, item *previewItem, p previewPalette) {
	s := &a.previews
	open := func() { s.openLargePreview(a, item, c.Now()) }
	w, h := item.thumbnailSize()
	if w == 0 || h == 0 {
		placeholder := ui.Box(c)
		if len(item.png) > 0 {
			placeholder = ui.ButtonBase(c).PassThrough().
				Label(localized("Open Large Screenshot Preview")).
				Disabled(s.saving != nil).
				OnClick(open)
		}
		placeholder.Fill().Center().Children(func() {
			ui.Icon(c, iconImagePlaceholder).Size(28, 28).TextColor(p.textMuted.Alpha(0.45))
		})
		return
	}

	radius := float32(6)
	if min(w, h) < 32 {
		radius = 4
	}
	thumbnail := ui.Box(c)
	if len(item.png) > 0 && !a.prefs.DisableImageFileDrag {
		thumbnail = ui.ButtonBase(c).
			Label(localized("Open Large Screenshot Preview")).
			Disabled(s.saving != nil).
			OnClick(open)
		if s.saving == nil && s.viewing == nil && !a.capturing {
			a.enableThumbnailDrag(thumbnail, item)
		}
	}
	thumbnail.Size(w, h).Radius(radius).
		Background(p.thumbFrameBg).
		Border(1, p.thumbFrameBorder).
		Shadow(0, 2, 8, 0, p.thumbFrameShadow).
		Children(func() {
			// A sibling keeps the image's pointer path on the swipeable card.
			if len(item.png) > 0 && a.prefs.DisableImageFileDrag {
				ui.ButtonBase(c).Absolute().Top(0).Left(0).Size(w, h).PassThrough().
					Label(localized("Open Large Screenshot Preview")).Disabled(s.saving != nil).OnClick(open)
			}
			ui.Box(c).Fill().Radius(radius).Clip().Children(func() {
				ui.Image(c, item.bitmap).Fill().Fit(ui.Contain).Label(localized("Screenshot Thumbnail"))
			})
		})
}

func previewStatus(c *ui.Context, item *previewItem, p previewPalette) {
	label, failed := item.actionFeedback, item.actionFailed
	if !item.actionFeedbackUntil.IsZero() {
		if remaining := item.actionFeedbackUntil.Sub(c.Now()); remaining > 0 {
			c.After(remaining)
		} else {
			label = ""
		}
	}
	if label == "" && item.clipboard == clipboardFailed {
		label, failed = localized("Clipboard Write Failed"), true
	}
	if label == "" {
		return
	}
	background, border, foreground := p.overlayBg, p.overlayBorder, p.btnText
	if failed {
		background, border, foreground = p.dangerBg, p.dangerBorder, p.dangerFg
	}
	ui.Box(c).Absolute().Bottom(8).Left(0).Right(0).Center().IgnoreInput(true).
		Children(func() {
			ui.Row(c).Height(22).PaddingLeft(7).PaddingRight(8).Gap(4).
				AlignItems(ui.Center).Radius(11).
				Background(background).Border(1, border).Shadow(0, 2, 8, 0, p.overlayShadow).
				Children(func() {
					if failed {
						ui.Icon(c, iconAlert).Size(10, 10).TextColor(foreground)
					}
					ui.Text(c, label).FontSize(10.5).FontWeight(600).TextColor(foreground).SingleLine()
				})
		})
}

const previewCornerIconSize = 13

func previewCornerButton(c *ui.Context) ui.Element {
	return ui.ButtonBase(c).Absolute().Top(8).Size(26, 26).Radius(13).
		Center().Shrink(0).Cursor(ui.CursorPointer)
}

func previewCornerColors(button ui.Element, p previewPalette) (bg, fg ui.Color) {
	switch {
	case button.Pressed():
		return p.closePressed, p.closeIconHover
	case button.Hovered():
		return p.closeHover, p.closeIconHover
	default:
		return p.overlayBg, p.closeIcon
	}
}

func (a *snipTick) previewCloseButton(c *ui.Context, item *previewItem, p previewPalette, accent ui.Color, reduceMotion bool) {
	closeBtn := previewCornerButton(c).Right(8).
		Label(localized("Dismiss Screenshot Preview")).
		Tooltip(localized("Close")).
		OnClick(func() { a.previews.dismiss(a, item) })

	bg, fg := previewCornerColors(closeBtn, p)
	closeBtn.Background(bg).Border(1, p.overlayBorder).Shadow(0, 2, 8, 0, p.overlayShadow).
		Draw(func(painter *ui.Painter, bounds ui.Rect) {
			item.drawCountdown(painter, bounds, p.countdownTrack, accent, reduceMotion)
		}).
		Children(func() {
			ui.Icon(c, iconClose).Size(previewCornerIconSize, previewCornerIconSize).TextColor(fg)
		})
}

func (a *snipTick) previewToolbar(c *ui.Context, item *previewItem, p previewPalette, accent ui.Color) {
	row := ui.Row(c).FillWidth().Height(previewToolbarHeight).Shrink(0)
	// A swipe already tracks the pointer. Only animate a passive dismissal.
	if !item.leaveAt.IsZero() && !item.swipedOut && !c.Preferences().ReduceMotion {
		dsToolbarExit(row, c.Now().Sub(item.leaveAt))
	}
	row.PaddingLeft(12).PaddingRight(10).Gap(8).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Children(func() {
			meta := item.meta
			if meta == "" && item.dimensions != "" {
				meta = item.dimensions + " px"
			}
			ui.Text(c, meta).
				Grow(1).Shrink(1).MinWidth(0).
				FontSize(11).FontFeatures("tnum").TextColor(p.textMuted).
				SingleLine().TruncateMiddle()

			ui.Row(c).Height(previewActionHeight).Shrink(0).Radius(7).Clip().
				Background(p.btnBg).Border(1, p.btnBorder).
				Children(func() {
					a.previewCopyButton(c, item, p, accent)
					ui.Box(c).Width(1).FillHeight().Shrink(0).Background(p.btnBorder)
					a.previewSaveButton(c, item, p, accent)
					if len(item.png) > 0 {
						ui.Box(c).Width(1).FillHeight().Shrink(0).Background(p.btnBorder)
						a.previewMoreButton(c, item, p)
					}
				})
		})
}

func (a *snipTick) previewPinButton(c *ui.Context, item *previewItem, p previewPalette, hovered bool) {
	label, tooltip := localized("Pin"), localized("Pin Screenshot Preview")
	if item.pinned {
		label, tooltip = localized("Pinned"), localized("Unpin Screenshot Preview")
	}
	button := previewCornerButton(c).Left(8).
		Role(ui.RoleToggleButton).Checked(item.pinned).
		Label(label).Tooltip(tooltip).
		OnClick(func() { a.previews.togglePin(a, item, c.Now(), hovered || item.dragging) })

	bg, fg := previewCornerColors(button, p)
	border := p.overlayBorder
	if item.pinned {
		theme := c.Theme()
		bg, border, fg = theme.Accent, theme.Accent, theme.AccentText
		if button.Pressed() {
			bg = theme.AccentPressed
		} else if button.Hovered() {
			bg = theme.AccentHover
		}
	}
	button.Background(bg).Border(1, border).Shadow(0, 2, 8, 0, p.overlayShadow).
		Children(func() { drawActionIcon(c, button, line.Pin(), previewCornerIconSize, fg) })
}

func previewActionButton(c *ui.Context, width float32) ui.Element {
	return ui.ButtonBase(c).FillHeight().Width(width).Shrink(0).
		FocusRingOffset(-1).Gap(4).Center().Cursor(ui.CursorPointer)
}

func previewActionColors(button ui.Element, p previewPalette, accent ui.Color) (bg, fg ui.Color) {
	switch {
	case button.Pressed():
		return accent.Alpha(0.19), accent
	case button.Hovered():
		return accent.Alpha(0.12), accent
	default:
		return ui.Transparent, p.btnText
	}
}

func (p *previewItem) copyConfirmation(c *ui.Context) float32 {
	if p.clipboard != clipboardCopied {
		return 0
	}
	hold, fade := previewInitialCopyFeedback, previewInitialCopyFade
	if p.copyFeedbackManual {
		hold, fade = previewCopyFeedback, previewCopyFade
	}
	fadeAt := p.copyFeedbackAt.Add(hold)
	now := c.Now()
	switch {
	case now.Before(fadeAt):
		c.After(fadeAt.Sub(now))
		return 1
	case c.Preferences().ReduceMotion || !now.Before(fadeAt.Add(fade)):
		return 0
	default:
		c.AnimationFrame()
		return 1 - easeOut(now, fadeAt, fade)
	}
}

func (a *snipTick) previewCopyButton(c *ui.Context, item *previewItem, p previewPalette, accent ui.Color) {
	button := previewActionButton(c, previewCopyWidth).
		Disabled(len(item.png) == 0).
		OnClick(func() { a.previews.copy(a, item, c.Now()) })
	bg, fg := previewActionColors(button, p, accent)
	label := localized("Copy")
	var feedback *ui.SVG
	switch {
	case item.clipboard == clipboardFailed:
		bg, fg, label, feedback = p.dangerBg, p.dangerFg, localized("Retry"), iconAlert
		if item.copyFeedbackManual && !c.Preferences().ReduceMotion &&
			c.Now().Before(item.copyFeedbackAt.Add(previewCopyFailurePulse)) {
			pulse := 1 - easeOut(c.Now(), item.copyFeedbackAt, previewCopyFailurePulse)
			bg = bg.Mix(p.dangerBorder, 0.5*pulse)
			c.AnimationFrame()
		}
	default:
		if confirmation := item.copyConfirmation(c); confirmation > 0 {
			successBg := p.btnSuccessBg
			if !item.copyFeedbackManual {
				successBg = successBg.Alpha(0.72)
			}
			bg = bg.Mix(successBg, confirmation)
			if confirmation > 0.5 {
				label, feedback, fg = localized("Copied"), iconCheck, p.btnSuccessText
			}
		}
	}
	button.Label(label).Background(bg).Children(func() {
		if feedback == nil {
			glyph := drawActionIcon(c, button, line.Copy(), 12, fg)
			dsPressedIcon(button, glyph)
		} else {
			glyph := ui.Icon(c, feedback).Size(12, 12).TextColor(fg)
			if feedback == iconCheck {
				dsCopyCheck(c, glyph, item.copyFeedbackAt, fg)
			} else {
				dsPressedIcon(button, glyph)
			}
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func (a *snipTick) previewSaveButton(c *ui.Context, item *previewItem, p previewPalette, accent ui.Color) {
	saveLabel := localized("Save Screenshot")
	button := previewActionButton(c, previewSaveWidth).
		Tooltip(saveLabel).
		Disabled(a.previews.saving != nil || a.recent.savingID != "" || a.previews.systemAction != nil || len(item.png) == 0).
		OnClick(func() { a.previews.save(a, item) })

	bg, fg := previewActionColors(button, p, accent)
	label := localized("Save")
	var feedback *ui.SVG
	remaining := item.saveFeedbackAt.Add(previewSaveFeedback).Sub(c.Now())
	if remaining > 0 {
		c.After(remaining)
		if item.saveFailed {
			bg, fg, feedback, label = p.dangerBg, p.dangerFg, iconAlert, localized("Failed")
			saveLabel = localized("Save Failed")
		} else {
			bg, fg, feedback, label = p.btnSuccessBg, p.btnSuccessText, iconCheck, localized("Saved")
			saveLabel = label
		}
	}
	button.Label(saveLabel).Background(bg).Children(func() {
		if feedback == nil {
			drawActionIcon(c, button, line.Download(), 12, fg)
		} else {
			ui.Icon(c, feedback).Size(12, 12).TextColor(fg)
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}
