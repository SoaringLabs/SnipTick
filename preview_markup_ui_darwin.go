//go:build darwin && !ios

package main

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

const previewMarkupMinDragDIP = 2

var iconRectangle = ui.MustParseSVG([]byte(
	`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><rect x="2.75" y="3.5" width="10.5" height="9" rx="1.6"/></svg>`,
))

func (p *previewItem) sourceImageSize() (float32, float32) {
	if p.bitmap != nil {
		if w, h := ui.ImageSize(p.bitmap); w > 0 && h > 0 {
			return w, h
		}
	}
	if p.width > 0 && p.height > 0 {
		return float32(p.width), float32(p.height)
	}
	return 0, 0
}

func containedImageRect(box ui.Rect, srcW, srcH float32) ui.Rect {
	if box.W <= 0 || box.H <= 0 || srcW <= 0 || srcH <= 0 {
		return ui.Rect{}
	}
	scale := min(box.W/srcW, box.H/srcH)
	w := srcW * scale
	h := srcH * scale
	return ui.Rect{
		X: box.X + (box.W-w)/2,
		Y: box.Y + (box.H-h)/2,
		W: w,
		H: h,
	}
}

func clampUnit(v float64) float64 {
	return min(1, max(0, v))
}

func normalizeImagePoint(x, y, width, height float32) ui.Point {
	if width <= 0 || height <= 0 {
		return ui.Point{}
	}
	return ui.Point{
		X: float32(clampUnit(float64(x) / float64(width))),
		Y: float32(clampUnit(float64(y) / float64(height))),
	}
}

func normalizedRectangle(a, b ui.Point) previewRectangle {
	ax, ay := clampUnit(float64(a.X)), clampUnit(float64(a.Y))
	bx, by := clampUnit(float64(b.X)), clampUnit(float64(b.Y))
	return previewRectangle{
		left:   min(ax, bx),
		top:    min(ay, by),
		right:  max(ax, bx),
		bottom: max(ay, by),
	}
}

func rectangleMeetsMinSize(rect previewRectangle, displayW, displayH float32) bool {
	if rect.empty() || displayW <= 0 || displayH <= 0 {
		return false
	}
	w := float32(rect.right-rect.left) * displayW
	h := float32(rect.bottom-rect.top) * displayH
	return w >= previewMarkupMinDragDIP && h >= previewMarkupMinDragDIP
}

func drawPreviewRectangle(painter *ui.Painter, bounds ui.Rect, rect previewRectangle) {
	if rect.empty() || bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	stroke := float32(math.Max(1, float64(min(bounds.W, bounds.H))*previewRectangleStrokeRatio))
	color := ui.RGB(previewRectangleRed, previewRectangleGreen, previewRectangleBlue)
	dst := ui.Rect{
		X: bounds.X + float32(rect.left)*bounds.W,
		Y: bounds.Y + float32(rect.top)*bounds.H,
		W: float32(rect.right-rect.left) * bounds.W,
		H: float32(rect.bottom-rect.top) * bounds.H,
	}
	painter.Clip(bounds, 0, func() {
		painter.Stroke(dst, color, 0, stroke)
	})
}

func (p *previewItem) cancelMarkupDraft() {
	p.drawingMarkup = false
	p.markupAnchor = ui.Point{}
	p.markupDraft = previewRectangle{}
}

func (p *previewItem) endMarkupMode() {
	p.annotating = false
	p.cancelMarkupDraft()
}

func (p *previewItem) hasUncopiedMarkup() bool {
	return !p.markup.empty() && p.recopiedAt.IsZero()
}

func (s *previewStack) toggleMarkup(item *previewItem) {
	if item.bitmap == nil || !item.leaveAt.IsZero() {
		return
	}
	if item.annotating {
		item.endMarkupMode()
		return
	}
	for _, other := range s.items {
		if other != item {
			other.endMarkupMode()
		}
	}
	item.annotating = true
	item.cancelMarkupDraft()
	s.activeID = item.id
}

func (s *previewStack) clearMarkup(a *snipTick, item *previewItem, now time.Time) {
	hadRect := !item.markup.empty()
	item.markup = previewRectangle{}
	item.endMarkupMode()
	if hadRect {
		item.recopiedAt = time.Time{}
		item.hadMarkup = true
		s.schedule(a, now)
	}
	s.activeID = item.id
}

func (s *previewStack) cancelActiveMarkup() bool {
	canceled := false
	for _, item := range s.items {
		if item.leaveAt.IsZero() && (item.annotating || item.drawingMarkup) {
			item.endMarkupMode()
			canceled = true
		}
	}
	return canceled
}

func (s *previewStack) copyTarget() *previewItem {
	for _, item := range s.items {
		if item.leaveAt.IsZero() && (item.annotating || item.drawingMarkup) {
			return item
		}
	}
	if s.activeID != 0 {
		for _, item := range s.items {
			if item.id == s.activeID && item.leaveAt.IsZero() {
				return item
			}
		}
	}
	for _, item := range slices.Backward(s.items) {
		if item.leaveAt.IsZero() {
			return item
		}
	}
	return nil
}

func (a *snipTick) previewMarkupOverlay(c *ui.Context, item *previewItem, innerW, innerH float32, leaving bool) {
	srcW, srcH := item.sourceImageSize()
	imgRect := containedImageRect(ui.Rect{W: innerW, H: innerH}, srcW, srcH)
	if imgRect.W <= 0 || imgRect.H <= 0 {
		return
	}

	s, now := &a.previews, c.Now()
	interactive := item.annotating && !leaving && !a.capturing && !c.WindowHidden()
	if !interactive {
		if item.drawingMarkup {
			item.cancelMarkupDraft()
			c.Invalidate()
		}
		if item.markup.empty() {
			return
		}
	}

	overlay := ui.Box(c).
		Absolute().
		Left(imgRect.X).
		Top(imgRect.Y).
		Size(imgRect.W, imgRect.H)

	if interactive {
		overlay.
			Cursor(ui.CursorCrosshair).
			Label(localized("Draw Rectangle on Screenshot"))

		px, py, _ := overlay.PointerPosition()
		dx, dy, held := overlay.Dragged()
		canceled := overlay.PressCanceled()
		_, _, _ = overlay.DragEnded()

		switch {
		case held:
			cur := normalizeImagePoint(px, py, imgRect.W, imgRect.H)
			if !item.drawingMarkup {
				item.drawingMarkup = true
				item.markupAnchor = normalizeImagePoint(px-dx, py-dy, imgRect.W, imgRect.H)
				s.activeID = item.id
				if dx != 0 || dy != 0 {
					item.markupDraft = normalizedRectangle(item.markupAnchor, cur)
				} else {
					item.markupDraft = previewRectangle{}
				}
			} else {
				item.markupDraft = normalizedRectangle(item.markupAnchor, cur)
			}
		case canceled:
			if item.drawingMarkup {
				item.cancelMarkupDraft()
				c.Invalidate()
			}
		case item.drawingMarkup:
			if rectangleMeetsMinSize(item.markupDraft, imgRect.W, imgRect.H) {
				item.markup = item.markupDraft
				item.recopiedAt = time.Time{}
				item.hadMarkup = true
				s.activeID = item.id
				s.schedule(a, now)
			}
			item.cancelMarkupDraft()
			c.Invalidate()
		}
	} else {
		overlay.IgnoreInput(true)
	}

	activeRect := item.markup
	if item.drawingMarkup && !item.markupDraft.empty() {
		activeRect = item.markupDraft
	}
	if !activeRect.empty() {
		overlay.Draw(func(painter *ui.Painter, bounds ui.Rect) {
			drawPreviewRectangle(painter, bounds, activeRect)
		})
	}
}

func (a *snipTick) previewMarkupControls(c *ui.Context, item *previewItem, p previewPalette, accent ui.Color) {
	s, now := &a.previews, c.Now()
	disabled := item.bitmap == nil
	hasRect := !item.markup.empty()

	tooltip := localized("Draw Rectangle")
	switch {
	case item.annotating:
		tooltip = localized("Stop Drawing Rectangle")
	case hasRect:
		tooltip = localized("Redraw Rectangle")
	}

	rectBtn := ui.ButtonBase(c).
		Height(26).Shrink(0).
		PaddingLeft(7).PaddingRight(8).Gap(4).
		Radius(7).Center().
		Disabled(disabled).
		Checked(item.annotating).
		Label(localized("Rectangle")).
		Tooltip(tooltip).
		OnClick(func() { s.toggleMarkup(item) })
	if !disabled {
		rectBtn.Cursor(ui.CursorPointer)
	}

	bg, border, fg, iconFg := p.btnBg, p.btnBorder, p.btnText, p.btnText
	switch {
	case disabled:
		rectBtn.Opacity(0.45)
	case item.annotating:
		bg, border, fg, iconFg = p.markupBg, p.markupBorder, p.markupText, p.markupText
		if rectBtn.Pressed() {
			bg = p.markupBgPressed
		}
	case rectBtn.Pressed():
		bg, border, fg, iconFg = accent.Alpha(0.19), accent.Alpha(0.45), accent, accent
	case rectBtn.Hovered():
		bg, border, fg, iconFg = accent.Alpha(0.12), accent.Alpha(0.32), accent, accent
	case hasRect:
		iconFg = p.markupText
		border = p.markupBorder
	}

	rectBtn.Background(bg).Border(1, border).Children(func() {
		ui.Icon(c, iconRectangle).Size(12, 12).TextColor(iconFg)
		ui.Text(c, localized("Rectangle")).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})

	if hasRect {
		clearBtn := ui.ButtonBase(c).
			Height(26).Shrink(0).
			PaddingLeft(7).PaddingRight(7).
			Radius(7).Center().
			Cursor(ui.CursorPointer).
			Label(localized("Clear Rectangle")).
			Tooltip(localized("Clear Rectangle")).
			OnClick(func() { s.clearMarkup(a, item, now) })

		cBg, cBorder, cFg := p.btnBg, p.btnBorder, p.textMuted
		switch {
		case clearBtn.Pressed():
			cBg, cBorder, cFg = p.markupBg, p.markupBorder, p.markupText
		case clearBtn.Hovered():
			cBg, cBorder, cFg = p.btnBg, p.cardBorderHover, p.btnText
		}
		clearBtn.Background(cBg).Border(1, cBorder).Children(func() {
			ui.Text(c, localized("Clear")).FontSize(11.5).FontWeight(500).TextColor(cFg).SingleLine()
		})
	} else if item.annotating {
		cancelBtn := ui.ButtonBase(c).
			Height(26).Shrink(0).
			PaddingLeft(7).PaddingRight(7).
			Radius(7).Center().
			Cursor(ui.CursorPointer).
			Label(localized("Cancel Rectangle")).
			Tooltip(localized("Cancel")).
			OnClick(func() { item.endMarkupMode() })

		cBg, cBorder, cFg := p.btnBg, p.btnBorder, p.textMuted
		switch {
		case cancelBtn.Pressed():
			cBg, cBorder, cFg = accent.Alpha(0.19), accent.Alpha(0.45), accent
		case cancelBtn.Hovered():
			cBg, cBorder, cFg = p.btnBg, p.cardBorderHover, p.btnText
		}
		cancelBtn.Background(cBg).Border(1, cBorder).Children(func() {
			ui.Text(c, localized("Cancel")).FontSize(11.5).FontWeight(500).TextColor(cFg).SingleLine()
		})
	}
}
