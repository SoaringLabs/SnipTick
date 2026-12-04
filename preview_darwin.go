//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	previewCardWidth = 328
	previewPadX      = 16
	previewPadTop    = 10
	previewPadBottom = 18
	previewWidth     = previewCardWidth + previewPadX*2
	previewRowHeight = 94
	previewGap       = 10
	previewMaxHeight = 384
	previewFadeSize  = 52

	previewLifetime            = 20 * time.Second
	previewCopyFeedback        = 1400 * time.Millisecond
	previewSlide               = 28
	previewEnter               = 230 * time.Millisecond
	previewExit                = 180 * time.Millisecond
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
	cardBorderHover  ui.Color
	cardHighlight    ui.Color
	shadowContact    ui.Color
	shadowAmbient    ui.Color
	shadowHover      ui.Color
	stageBg          ui.Color
	stageBorder      ui.Color
	stageInset       ui.Color
	thumbFrameBg     ui.Color
	thumbFrameBorder ui.Color
	thumbFrameShadow ui.Color
	textPrimary      ui.Color
	textMuted        ui.Color
	successBg        ui.Color
	successFg        ui.Color
	dangerBg         ui.Color
	dangerFg         ui.Color
	btnBg            ui.Color
	btnBorder        ui.Color
	btnText          ui.Color
	btnSuccessBg     ui.Color
	btnSuccessBorder ui.Color
	btnSuccessText   ui.Color
	closeHover       ui.Color
	closePressed     ui.Color
	closeIcon        ui.Color
	closeIconHover   ui.Color
	keycapBg         ui.Color
	keycapBorder     ui.Color
	keycapText       ui.Color
}

func paletteForPreview(dark bool) previewPalette {
	if dark {
		return previewPalette{
			cardTop:          ui.RGBA(46, 47, 54, 0.96),
			cardBottom:       ui.RGBA(34, 35, 41, 0.96),
			cardBorder:       ui.RGBA(255, 255, 255, 0.14),
			cardBorderHover:  ui.RGBA(255, 255, 255, 0.22),
			cardHighlight:    ui.RGBA(255, 255, 255, 0.10),
			shadowContact:    ui.RGBA(0, 0, 0, 0.45),
			shadowAmbient:    ui.RGBA(0, 0, 0, 0.52),
			shadowHover:      ui.RGBA(0, 0, 0, 0.64),
			stageBg:          ui.RGB(21, 22, 27),
			stageBorder:      ui.RGBA(255, 255, 255, 0.08),
			stageInset:       ui.RGBA(0, 0, 0, 0.40),
			thumbFrameBg:     ui.RGB(28, 30, 36),
			thumbFrameBorder: ui.RGBA(255, 255, 255, 0.12),
			thumbFrameShadow: ui.RGBA(0, 0, 0, 0.48),
			textPrimary:      ui.RGB(244, 245, 248),
			textMuted:        ui.RGB(154, 162, 177),
			successBg:        ui.RGBA(52, 211, 153, 0.16),
			successFg:        ui.RGB(52, 211, 153),
			dangerBg:         ui.RGBA(248, 113, 113, 0.16),
			dangerFg:         ui.RGB(248, 113, 113),
			btnBg:            ui.RGBA(255, 255, 255, 0.09),
			btnBorder:        ui.RGBA(255, 255, 255, 0.11),
			btnText:          ui.RGB(241, 245, 249),
			btnSuccessBg:     ui.RGBA(52, 211, 153, 0.17),
			btnSuccessBorder: ui.RGBA(52, 211, 153, 0.34),
			btnSuccessText:   ui.RGB(110, 231, 183),
			closeHover:       ui.RGBA(255, 255, 255, 0.12),
			closePressed:     ui.RGBA(255, 255, 255, 0.18),
			closeIcon:        ui.RGB(142, 149, 164),
			closeIconHover:   ui.RGB(241, 245, 249),
			keycapBg:         ui.RGBA(255, 255, 255, 0.06),
			keycapBorder:     ui.RGBA(255, 255, 255, 0.10),
			keycapText:       ui.RGB(154, 162, 177),
		}
	}
	return previewPalette{
		cardTop:          ui.RGBA(255, 255, 255, 0.97),
		cardBottom:       ui.RGBA(247, 248, 252, 0.96),
		cardBorder:       ui.RGBA(15, 23, 42, 0.11),
		cardBorderHover:  ui.RGBA(15, 23, 42, 0.18),
		cardHighlight:    ui.RGBA(255, 255, 255, 0.95),
		shadowContact:    ui.RGBA(15, 23, 42, 0.08),
		shadowAmbient:    ui.RGBA(15, 23, 42, 0.15),
		shadowHover:      ui.RGBA(15, 23, 42, 0.21),
		stageBg:          ui.RGB(232, 236, 242),
		stageBorder:      ui.RGBA(15, 23, 42, 0.07),
		stageInset:       ui.RGBA(15, 23, 42, 0.07),
		thumbFrameBg:     ui.RGB(255, 255, 255),
		thumbFrameBorder: ui.RGBA(15, 23, 42, 0.10),
		thumbFrameShadow: ui.RGBA(15, 23, 42, 0.15),
		textPrimary:      ui.RGB(17, 24, 39),
		textMuted:        ui.RGB(100, 116, 139),
		successBg:        ui.RGBA(22, 163, 74, 0.13),
		successFg:        ui.RGB(21, 128, 61),
		dangerBg:         ui.RGBA(220, 38, 38, 0.12),
		dangerFg:         ui.RGB(185, 28, 28),
		btnBg:            ui.RGBA(15, 23, 42, 0.055),
		btnBorder:        ui.RGBA(15, 23, 42, 0.09),
		btnText:          ui.RGB(30, 41, 59),
		btnSuccessBg:     ui.RGBA(22, 163, 74, 0.13),
		btnSuccessBorder: ui.RGBA(22, 163, 74, 0.28),
		btnSuccessText:   ui.RGB(21, 128, 61),
		closeHover:       ui.RGBA(15, 23, 42, 0.08),
		closePressed:     ui.RGBA(15, 23, 42, 0.14),
		closeIcon:        ui.RGB(148, 163, 184),
		closeIconHover:   ui.RGB(51, 65, 85),
		keycapBg:         ui.RGBA(15, 23, 42, 0.045),
		keycapBorder:     ui.RGBA(15, 23, 42, 0.085),
		keycapText:       ui.RGB(100, 116, 139),
	}
}

type previewItem struct {
	id                                     uint64
	png                                    []byte
	bitmap                                 *ui.Bitmap
	width, height                          int
	dimensions                             string
	meta                                   string
	copied                                 bool
	created, leaveAt, reflowAt, recopiedAt time.Time
	reflowFrom                             float32
	dragOffset                             ui.Point
	dragging                               bool
	swipedOut                              bool
	swipeStartOpacity                      float32
}

type previewStack struct {
	items   []*previewItem
	nextID  uint64
	display uint
	height  int
	scroll  ui.ScrollState
	timer   *time.Timer
	timerID uint64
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

func (s *previewStack) add(a *snipTick, png, thumbPixels []byte, thumbW, thumbH, width, height int, display uint, copied bool) {
	now := time.Now()
	s.nextID++
	dimensions := fmt.Sprintf("%d × %d", width, height)
	meta := dimensions + " px"
	if len(png) > 0 {
		meta = fmt.Sprintf("%s · %s", dimensions, formatByteSize(len(png)))
	}
	item := &previewItem{
		id:         s.nextID,
		png:        png,
		bitmap:     bitmapFromPremultipliedRGBA(thumbPixels, thumbW, thumbH),
		width:      width,
		height:     height,
		dimensions: dimensions,
		meta:       meta,
		copied:     copied,
		created:    now,
	}
	s.display = display
	next := append(slices.Clone(s.items), item)
	s.layout(next, s.heightLimit(), true, now)
	s.syncWindow(a)
	s.schedule(a, now)
}

func previewContentHeight(count int) int {
	if count == 0 {
		return 0
	}
	return previewPadTop + count*previewRowHeight + (count-1)*previewGap + previewPadBottom
}

func (s *previewStack) heightLimit() int {
	return int(C.SNPPreviewHeightLimit(C.uint(s.display), previewMaxHeight))
}

func (s *previewStack) layout(next []*previewItem, limit int, followBottom bool, now time.Time) {
	const stride = previewRowHeight + previewGap
	oldHeight, oldScroll := s.height, s.scroll.Y
	oldMax := float32(previewContentHeight(len(s.items)) - oldHeight)
	newHeight := min(previewContentHeight(len(next)), limit)
	newMax := float32(previewContentHeight(len(next)) - newHeight)
	newScroll := min(oldScroll, newMax)
	if followBottom || oldScroll >= oldMax-1 {
		newScroll = newMax
	} else {
		startIndex := max(0, int(oldScroll-previewPadTop)/stride)
		for oldIndex := startIndex; oldIndex < len(s.items); oldIndex++ {
			newIndex := slices.Index(next, s.items[oldIndex])
			if newIndex >= 0 {
				newScroll = min(newMax, max(0, oldScroll+float32((newIndex-oldIndex)*stride)))
				break
			}
		}
	}
	// The panel is anchored to the bottom of the display. Compute each
	// card's old position relative to that edge before the viewport resizes.
	for newIndex, item := range next {
		oldIndex := slices.Index(s.items, item)
		if oldIndex < 0 {
			continue
		}
		oldY := float32(previewPadTop+oldIndex*stride-oldHeight) - oldScroll + item.verticalOffset(now)
		newY := float32(previewPadTop+newIndex*stride-newHeight) - newScroll
		item.reflowAt, item.reflowFrom = now, oldY-newY
	}
	s.items, s.height, s.scroll.Y = next, newHeight, newScroll
}

func (s *previewStack) syncWindow(a *snipTick) {
	if a.capturing {
		return
	}
	if len(s.items) == 0 {
		if a.preview.IsVisible() {
			a.preview.Hide()
		}
		a.preview.Invalidate()
		return
	}
	C.SNPPlacePreview(C.uintptr_t(a.preview.NativeHandle()), C.uint(s.display), previewWidth, C.int(s.height))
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
		} else {
			expireAt := item.expiresAt()
			if item.dragging && !expireAt.After(now) {
				expireAt = now.Add(250 * time.Millisecond)
			}
			pick(expireAt)
		}
		if !item.recopiedAt.IsZero() {
			resetAt := item.recopiedAt.Add(previewCopyFeedback)
			if resetAt.After(now) {
				pick(resetAt)
			}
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
		if item.leaveAt.IsZero() && !item.dragging && !now.Before(item.expiresAt()) {
			item.leaveAt = now
		}
		if !item.recopiedAt.IsZero() && !now.Before(item.recopiedAt.Add(previewCopyFeedback)) {
			item.recopiedAt = time.Time{}
		}
		next = append(next, item)
	}
	if len(next) < len(s.items) {
		s.layout(next, s.heightLimit(), false, now)
		s.syncWindow(a)
	} else if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}

func (s *previewStack) dismiss(a *snipTick, item *previewItem) {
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

func (s *previewStack) dismissBySwipe(a *snipTick, item *previewItem, now time.Time, startOpacity float32) {
	if !item.leaveAt.IsZero() {
		return
	}
	item.leaveAt = now
	item.swipedOut = true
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

func (s *previewStack) copy(a *snipTick, item *previewItem) {
	now := time.Now()
	item.copied = writeClipboard(item.png)
	if item.copied {
		item.recopiedAt = now
	} else {
		item.recopiedAt = time.Time{}
	}
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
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
	return p.created.Add(previewLifetime)
}

func (p *previewItem) drawCountdown(painter *ui.Painter, bounds ui.Rect, track, accent ui.Color, reduceMotion bool) {
	const stroke = 1.5
	cx, cy := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	var ring ui.Path
	ring.Circle(cx, cy, bounds.W/2-2)
	painter.StrokePath(&ring, stroke, track)

	now := painter.Now()
	if !p.leaveAt.IsZero() {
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
	if p.leaveAt.IsZero() {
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

func fittedThumbnailSize(item *previewItem, maxW, maxH float32) (float32, float32) {
	var w, h float32
	if item.bitmap != nil {
		w, h = ui.ImageSize(item.bitmap)
	}
	if w <= 0 || h <= 0 {
		w, h = float32(item.width), float32(item.height)
	}
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	scale := min(maxW/w, maxH/h)
	return max(8, w*scale), max(8, h*scale)
}

func (a *snipTick) previewView(c *ui.Context) {
	s := &a.previews
	p := paletteForPreview(applySnipTickTheme(c).Dark)
	c.Root().Background(ui.Transparent)
	c.OnShortcut(0, ui.KeyEscape, func() { s.dismissAll(a) })
	c.OnShortcut(ui.Cmd, ui.KeyC, func() {
		for _, item := range slices.Backward(s.items) {
			if item.leaveAt.IsZero() {
				s.copy(a, item)
				return
			}
		}
	})

	var newestActiveID uint64
	for _, item := range slices.Backward(s.items) {
		if item.leaveAt.IsZero() {
			newestActiveID = item.id
			break
		}
	}

	viewportH := float32(max(s.height, previewRowHeight+previewPadTop+previewPadBottom))
	fadeTop := s.scroll.Y > 1
	fadeBottom := s.scroll.MaxY > 1 && s.scroll.Y < s.scroll.MaxY-1

	viewport := ui.Box(c).Fill().Clip()
	if fadeTop || fadeBottom {
		black := ui.RGB(0, 0, 0)
		var stops []ui.GradientStop
		if fadeTop {
			topStop := min(float32(previewFadeSize)/viewportH, 0.24)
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
			bottomStop := max(1-min(float32(28)/viewportH, 0.14), 0.78)
			stops = append(stops,
				ui.GradientStop{Color: black, At: bottomStop},
				ui.GradientStop{Color: ui.Transparent, At: 1},
			)
		} else {
			stops = append(stops, ui.GradientStop{Color: black, At: 1})
		}
		viewport.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: stops})
	}

	viewport.Children(func() {
		ui.Scroll(c).Fill().TrackScroll(&s.scroll).Scrollbars(false).Children(func() {
			ui.Column(c).
				PaddingTop(previewPadTop).
				PaddingBottom(previewPadBottom).
				PaddingLeft(previewPadX).
				PaddingRight(previewPadX).
				Gap(previewGap).
				Children(func() {
					for _, item := range s.items {
						a.previewCard(c.Key(item.id), item, p, item.id == newestActiveID)
					}
				})
		})
	})
}

func (a *snipTick) previewCard(c *ui.Context, item *previewItem, p previewPalette, isNewest bool) {
	s, now := &a.previews, c.Now()
	accent := c.Theme().Accent
	reduceMotion := c.Preferences().ReduceMotion
	entryOpacity := easeOut(now, item.created, previewEnter)
	x := previewSlide * (1 - entryOpacity)
	y := item.verticalOffset(now)

	card := ui.Row(c).
		Width(previewCardWidth).
		Height(previewRowHeight).
		Shrink(0).
		PaddingTop(8).
		PaddingBottom(8).
		PaddingLeft(8).
		PaddingRight(11).
		Gap(12).
		AlignItems(ui.Center).
		Radius(16).
		LinearGradient(ui.LinearGradient{Angle: 180, From: p.cardTop, To: p.cardBottom}).
		InsetShadow(0, 1, 0, 0, p.cardHighlight)

	vx, _, _ := card.DragEnded()
	card.Draggable(&item.dragOffset, ui.DraggableOptions{
		Axis:   ui.Horizontal,
		Bounds: &ui.Rect{X: 0, W: previewWidth},
		Snap: func(projected ui.Point) ui.Point {
			if !item.leaveAt.IsZero() {
				if item.swipedOut {
					return ui.Point{X: previewWidth}
				}
				return ui.Point{}
			}
			if shouldDismissSwipe(item.dragOffset.X, vx, projected.X) {
				startOpacity := entryOpacity * dragFadeOpacity(item.dragOffset.X)
				s.dismissBySwipe(a, item, now, startOpacity)
				return ui.Point{X: previewWidth}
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
			x += previewSlide * exit
			opacity *= 1 - exit
		}
	} else if dragX > 0 {
		opacity *= dragFadeOpacity(dragX)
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

	if (card.Hovered() || item.dragging) && !leaving {
		card.Border(1, p.cardBorderHover).
			Shadow(0, 1, 2, 0, p.shadowContact).
			Shadow(0, 8, 22, -2, p.shadowHover)
	} else {
		card.Border(1, p.cardBorder).
			Shadow(0, 1, 2, 0, p.shadowContact).
			Shadow(0, 6, 18, -3, p.shadowAmbient)
	}

	justRecopied := !item.recopiedAt.IsZero() && now.Before(item.recopiedAt.Add(previewCopyFeedback))

	card.Children(func() {
		// Left: Recessed preview stage with aspect-fitted miniature frame.
		// Kept non-interactive so dragging right from the thumbnail smoothly swipes the card.
		stage := ui.Box(c).
			Size(112, 76).
			Shrink(0).
			Radius(10).
			Center().
			Padding(5).
			Background(p.stageBg).
			Border(1, p.stageBorder).
			InsetShadow(0, 1, 3, 0, p.stageInset)

		stage.Children(func() {
			if item.bitmap != nil {
				fw, fh := fittedThumbnailSize(item, 100, 64)
				ui.Box(c).
					Size(fw, fh).
					Radius(5).
					Background(p.thumbFrameBg).
					Border(1, p.thumbFrameBorder).
					Shadow(0, 1, 4, 0, p.thumbFrameShadow).
					Children(func() {
						ui.Box(c).Fill().Radius(4).Clip().Children(func() {
							ui.Image(c, item.bitmap).Fill().Fit(ui.Cover).Label(localized("Screenshot Thumbnail"))
						})
					})
			} else {
				ui.Icon(c, iconImagePlaceholder).Size(22, 22).TextColor(p.textMuted.Alpha(0.55))
			}
		})

		// Right: Status header, metadata, and compact action bar.
		ui.Column(c).Grow(1).FillHeight().Justify(ui.SpaceBetween).PaddingTop(1).PaddingBottom(1).Children(func() {
			// Top block: status + dismiss button, followed by dimensions/size.
			ui.Column(c).Gap(3).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).Children(func() {
						badgeBg, badgeFg, statusIcon, statusText := p.successBg, p.successFg, iconCheck, localized("Copied to Clipboard")
						if !item.copied {
							badgeBg, badgeFg, statusIcon, statusText = p.dangerBg, p.dangerFg, iconAlert, localized("Copy Failed")
						}
						ui.Box(c).Size(16, 16).Radius(8).Center().Background(badgeBg).Shrink(0).Children(func() {
							ui.Icon(c, statusIcon).Size(10, 10).TextColor(badgeFg)
						})
						ui.Text(c, statusText).FontSize(12.5).FontWeight(600).TextColor(p.textPrimary).SingleLine()
					})

					closeBtn := ui.ButtonBase(c).
						Size(22, 22).
						Radius(11).
						Center().
						Shrink(0).
						MarginRight(-4).
						Cursor(ui.CursorPointer).
						Label(localized("Dismiss Screenshot Preview")).
						Tooltip(localized("Close")).
						OnClick(func() { s.dismiss(a, item) })

					closeBg := ui.Transparent
					closeFg := p.closeIcon
					if closeBtn.Pressed() {
						closeBg = p.closePressed
						closeFg = p.closeIconHover
					} else if closeBtn.Hovered() {
						closeBg = p.closeHover
						closeFg = p.closeIconHover
					}
					closeBtn.Background(closeBg).
						Draw(func(painter *ui.Painter, bounds ui.Rect) {
							item.drawCountdown(painter, bounds, p.closeIcon.Alpha(0.28), accent, reduceMotion)
						}).
						Children(func() {
							ui.Icon(c, iconClose).Size(11, 11).TextColor(closeFg)
						})
				})

				meta := item.meta
				if meta == "" {
					meta = item.dimensions + " px"
					if len(item.png) > 0 {
						meta = fmt.Sprintf("%s · %s", item.dimensions, formatByteSize(len(item.png)))
					}
				}
				ui.Text(c, meta).
					FontSize(11).
					FontFeatures("tnum").
					TextColor(p.textMuted).
					SingleLine()
			})

			// Bottom action row: tactile Copy pill + subtle ⌘C hint on newest card.
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				copyBtn := ui.ButtonBase(c).
					Height(25).
					PaddingLeft(9).
					PaddingRight(10).
					Gap(5).
					Radius(8).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Label(localized("Copy")).
					OnClick(func() { s.copy(a, item) })

				btnBg, btnBorder, btnFg := p.btnBg, p.btnBorder, p.btnText
				btnIcon, btnLabel := iconCopy, localized("Copy")
				if justRecopied {
					btnBg, btnBorder, btnFg = p.btnSuccessBg, p.btnSuccessBorder, p.btnSuccessText
					btnIcon, btnLabel = iconCheck, localized("Copied")
				} else if copyBtn.Pressed() {
					btnBg, btnBorder, btnFg = accent.Alpha(0.19), accent.Alpha(0.45), accent
				} else if copyBtn.Hovered() {
					btnBg, btnBorder, btnFg = accent.Alpha(0.10), accent.Alpha(0.30), accent
				}

				copyBtn.Background(btnBg).Border(1, btnBorder).Children(func() {
					ui.Icon(c, btnIcon).Size(11.5, 11.5).TextColor(btnFg)
					ui.Text(c, btnLabel).FontSize(11.5).FontWeight(500).TextColor(btnFg).SingleLine()
				})

				if isNewest {
					ui.Box(c).
						Height(20).
						PaddingLeft(6).
						PaddingRight(6).
						Radius(6).
						Center().
						Background(p.keycapBg).
						Border(1, p.keycapBorder).
						Children(func() {
							ui.Text(c, "⌘C").FontSize(10).FontWeight(500).TextColor(p.keycapText).SingleLine()
						})
				}
			})
		})
	})
}
