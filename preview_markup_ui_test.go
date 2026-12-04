package main

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func solidTestBitmap(w, h int, c color.RGBA) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	return ui.NewBitmap(img)
}

func hasMarkupRedPixel(img *image.RGBA, r image.Rectangle) bool {
	b := r.Intersect(img.Bounds())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := img.RGBAAt(x, y)
			if px.A > 180 && int(px.R) >= 180 && int(px.R)-int(px.G) >= 90 && int(px.R)-int(px.B) >= 80 {
				return true
			}
		}
	}
	return false
}

func TestPreviewMarkupDrawRedrawClearAndLetterboxClipping(t *testing.T) {
	now := time.Now()
	// 624x78 banner fits inside a 310x37 inner box as a 296x37 contained image,
	// leaving 7 DIPs of horizontal letterbox on each side.
	item := &previewItem{
		id:         1,
		created:    now.Add(-500 * time.Millisecond),
		copied:     true,
		width:      624,
		height:     78,
		dimensions: "624 × 78",
		meta:       "624 × 78 · 18 KB",
		bitmap:     solidTestBitmap(624, 78, color.RGBA{R: 225, G: 235, B: 245, A: 255}),
	}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})

	if !view.HasText(localized("Copied")) {
		t.Fatal("expected initial auto-copy badge before editing")
	}
	if _, ok := view.Find(localized("Rectangle")); !ok {
		t.Fatal("Rectangle button should be discoverable in toolbar")
	}

	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	if !item.annotating {
		t.Fatal("clicking Rectangle should enter rectangle drawing mode")
	}
	if info, ok := view.Access(localized("Rectangle")); !ok || !info.Checked {
		t.Fatalf("Rectangle button should report active/checked state, got ok=%v info=%+v", ok, info)
	}
	if _, ok := view.Find(localized("Cancel")); !ok {
		t.Fatal("Cancel control should appear while annotating with no rectangle yet")
	}
	if view.HasText(localized("Copied")) {
		t.Fatal("initial Copied badge should not show once user enters rectangle mode")
	}

	thumb, ok := view.Find(localized("Screenshot Thumbnail"))
	if !ok {
		t.Fatal("missing thumbnail")
	}
	srcW, srcH := item.sourceImageSize()
	imgRect := containedImageRect(thumb, srcW, srcH)
	if imgRect.X <= thumb.X+4 {
		t.Fatalf("expected horizontal contain letterbox in banner thumbnail: thumb=%v img=%v", thumb, imgRect)
	}

	// Hover inside real image -> crosshair; hover letterbox & stage -> not crosshair.
	view.Move(imgRect.X+imgRect.W/2, imgRect.Y+imgRect.H/2)
	if got := view.Cursor(); got != ui.CursorCrosshair {
		t.Fatalf("cursor over real image = %v; want CursorCrosshair", got)
	}
	view.Move(thumb.X+2, thumb.Y+thumb.H/2)
	if got := view.Cursor(); got == ui.CursorCrosshair {
		t.Fatal("cursor over contain letterbox should not be CursorCrosshair")
	}
	view.Move(previewPadX+4, thumb.Y+thumb.H/2)
	if got := view.Cursor(); got == ui.CursorCrosshair {
		t.Fatal("cursor over stage background should not be CursorCrosshair")
	}

	// Drag in reverse direction (bottom-right to past top-left into letterbox/stage).
	startX := imgRect.X + imgRect.W*0.75
	startY := imgRect.Y + imgRect.H*0.80
	outsideX := thumb.X - 10
	outsideY := thumb.Y - 10
	view.Press(startX, startY)
	view.Move(outsideX, outsideY)
	if !item.drawingMarkup || item.markupDraft.empty() {
		t.Fatalf("expected active draft while dragging, drawing=%v draft=%+v", item.drawingMarkup, item.markupDraft)
	}

	// Verify live red outline appears inside the real image and never bleeds into the left letterbox.
	imgBounds := image.Rect(int(imgRect.X), int(imgRect.Y), int(imgRect.X+imgRect.W), int(imgRect.Y+imgRect.H))
	leftLetterbox := image.Rect(int(thumb.X), int(thumb.Y), int(imgRect.X)-1, int(thumb.Y+thumb.H))
	if !hasMarkupRedPixel(view.Image(), imgBounds) {
		t.Fatal("expected live red rectangle outline inside real thumbnail image while dragging")
	}
	if hasMarkupRedPixel(view.Image(), leftLetterbox) {
		t.Fatal("live red rectangle outline bled into contain letterbox")
	}

	view.Release(outsideX, outsideY)
	if item.drawingMarkup {
		t.Fatal("drawing state should clear on pointer release")
	}
	if item.markup.empty() {
		t.Fatal("expected committed rectangle after drag release")
	}
	if math.Abs(item.markup.left-0) > 1e-6 || math.Abs(item.markup.top-0) > 1e-6 ||
		math.Abs(item.markup.right-0.75) > 0.03 || math.Abs(item.markup.bottom-0.80) > 0.06 {
		t.Fatalf("committed rectangle = %+v; want clamped reverse drag ~[0,0,0.75,0.80]", item.markup)
	}
	if _, ok := view.Find(localized("Not Copied")); !ok {
		t.Fatal("expected Not Copied badge for unsaved rectangle")
	}
	if _, ok := view.Find(localized("Copied")); ok {
		t.Fatal("initial Copied badge must not remain once unsaved rectangle is added")
	}
	if !hasMarkupRedPixel(view.Image(), imgBounds) {
		t.Fatal("committed red outline should stay visible after drawing")
	}

	// Exit Rectangle mode: outline must remain visible.
	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	if item.annotating {
		t.Fatal("clicking active Rectangle should exit draw mode")
	}
	if !hasMarkupRedPixel(view.Image(), imgBounds) {
		t.Fatal("committed red outline should remain visible after exiting draw mode")
	}

	// Simulate an earlier copy, then verify a stray single click does not overwrite the rectangle.
	item.recopiedAt = view.Now()
	savedRect := item.markup
	view.Frame()
	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	view.ClickAt(imgRect.X+imgRect.W*0.5, imgRect.Y+imgRect.H*0.5)
	if item.markup != savedRect || item.recopiedAt.IsZero() {
		t.Fatalf("stray click should preserve existing rectangle and recopiedAt: rect=%+v recopiedAt=%v", item.markup, item.recopiedAt)
	}

	// Now redraw a second rectangle and verify recopiedAt resets.
	x1, y1 := imgRect.X+imgRect.W*0.15, imgRect.Y+imgRect.H*0.15
	x2, y2 := imgRect.X+imgRect.W*0.50, imgRect.Y+imgRect.H*0.75
	view.Press(x1, y1)
	view.Move(x2, y2)
	view.Release(x2, y2)
	if !item.recopiedAt.IsZero() {
		t.Fatal("redrawing rectangle must reset recopiedAt so copied feedback is not stale")
	}
	if math.Abs(item.markup.left-0.15) > 0.03 || math.Abs(item.markup.right-0.50) > 0.03 {
		t.Fatalf("redrawn rectangle = %+v; want ~[0.15..0.50]", item.markup)
	}

	// Clear rectangle via Clear button.
	if err := view.Click(localized("Clear")); err != nil {
		t.Fatal(err)
	}
	if !item.markup.empty() || item.annotating {
		t.Fatalf("Clear should remove markup and exit draw mode: markup=%+v annotating=%v", item.markup, item.annotating)
	}
	if view.HasText(localized("Not Copied")) {
		t.Fatal("Not Copied badge should disappear after clearing rectangle")
	}
	if hasMarkupRedPixel(view.Image(), imgBounds) {
		t.Fatal("red outline pixels should disappear after Clear")
	}
}

func TestPreviewMarkupAvoidsSwipeConflictAndPreservesNormalSwipe(t *testing.T) {
	now := time.Now()
	first := &previewItem{
		id:         1,
		created:    now.Add(-time.Second),
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 230, G: 235, B: 240, A: 255}),
	}
	second := &previewItem{
		id:         2,
		created:    now.Add(-time.Second),
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 230, G: 235, B: 240, A: 255}),
	}
	h := testPreviewHeight(first, second)
	a := snipTick{previews: previewStack{items: []*previewItem{first, second}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})

	// Enter Rectangle mode on the first card.
	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	if !first.annotating || second.annotating {
		t.Fatalf("only first card should be annotating: first=%v second=%v", first.annotating, second.annotating)
	}

	thumb, ok := view.Find(localized("Screenshot Thumbnail"))
	if !ok {
		t.Fatal("missing thumbnail")
	}
	midY := thumb.Y + thumb.H*0.5

	// Perform a fast horizontal right flick over the first thumbnail (would normally swipe-dismiss).
	view.Press(thumb.X+24, midY-16)
	view.Advance(16 * time.Millisecond)
	view.Move(thumb.X+90, midY+16)
	view.Advance(16 * time.Millisecond)
	view.Move(thumb.X+150, midY+24)
	view.Advance(16 * time.Millisecond)
	view.Release(thumb.X+150, midY+24)

	if !first.leaveAt.IsZero() || first.swipedOut || first.dragOffset.X != 0 {
		t.Fatalf("drawing on image must not swipe-dismiss card: leaveAt=%v swipedOut=%v dragOffset=%v",
			first.leaveAt, first.swipedOut, first.dragOffset)
	}
	if first.markup.empty() {
		t.Fatal("horizontal right drag while annotating should commit a rectangle")
	}

	// Normal mode card (second card) must still swipe-dismiss normally while first is annotating.
	cardH := float32(first.stageHeight() + 1 + previewToolbarHeight)
	secondMidY := float32(previewPadTop) + cardH + previewGap + cardH/2
	view.Press(60, secondMidY)
	view.Advance(60 * time.Millisecond)
	view.Move(170, secondMidY)
	view.Advance(120 * time.Millisecond)
	view.Release(170, secondMidY)
	if second.leaveAt.IsZero() || !second.swipedOut {
		t.Fatalf("second card in normal mode should swipe-dismiss: leaveAt=%v swipedOut=%v", second.leaveAt, second.swipedOut)
	}
	if !first.leaveAt.IsZero() {
		t.Fatal("swiping second card must not dismiss first card")
	}

	// Exiting Rectangle mode on the first card restores normal swipe-dismiss over its thumbnail.
	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	if first.annotating {
		t.Fatal("expected first card to leave annotating mode")
	}
	view.Press(thumb.X+24, midY)
	view.Advance(60 * time.Millisecond)
	view.Move(thumb.X+160, midY)
	view.Advance(120 * time.Millisecond)
	view.Release(thumb.X+160, midY)
	if first.leaveAt.IsZero() || !first.swipedOut {
		t.Fatalf("normal swipe-dismiss over marked thumbnail failed after leaving Rectangle mode: leaveAt=%v swipedOut=%v",
			first.leaveAt, first.swipedOut)
	}
}

func TestPreviewMarkupEscapeAndCancelPress(t *testing.T) {
	now := time.Now()
	item := &previewItem{
		id:         1,
		created:    now.Add(-time.Second),
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
		markup:     previewRectangle{left: 0.2, top: 0.2, right: 0.6, bottom: 0.6},
		recopiedAt: now.Add(-100 * time.Millisecond),
	}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})

	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	thumb, ok := view.Find(localized("Screenshot Thumbnail"))
	if !ok {
		t.Fatal("missing thumbnail")
	}

	// System press cancel mid-drag must preserve existing committed rectangle and recopiedAt.
	view.Press(thumb.X+20, thumb.Y+20)
	view.Move(thumb.X+120, thumb.Y+80)
	if !item.drawingMarkup {
		t.Fatal("expected drawingMarkup during drag")
	}
	view.CancelPress()
	if item.drawingMarkup {
		t.Fatal("CancelPress should end drawingMarkup")
	}
	wantRect := previewRectangle{left: 0.2, top: 0.2, right: 0.6, bottom: 0.6}
	if item.markup != wantRect {
		t.Fatalf("CancelPress modified committed markup: got %+v want %+v", item.markup, wantRect)
	}
	if item.recopiedAt.IsZero() {
		t.Fatal("CancelPress should not clear recopiedAt")
	}

	// First Escape exits Rectangle mode without dismissing; second Escape dismisses stack.
	view.Key(0, ui.KeyEscape)
	if item.annotating {
		t.Fatal("Escape while annotating should exit Rectangle mode")
	}
	if !item.leaveAt.IsZero() {
		t.Fatal("Escape while annotating should not dismiss card")
	}
	view.Key(0, ui.KeyEscape)
	if item.leaveAt.IsZero() {
		t.Fatal("second Escape in normal mode should dismiss stack")
	}
}

func TestPreviewMarkupCountdownResumesAfterAbandonedEdit(t *testing.T) {
	start := time.Now()
	first := &previewItem{
		id:         1,
		created:    start,
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
	}
	second := &previewItem{
		id:         2,
		created:    start,
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
	}
	h := testPreviewHeight(first, second)
	a := snipTick{previews: previewStack{items: []*previewItem{first, second}, height: h}}
	s := &a.previews
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: start.Add(2 * time.Second)})

	if err := view.Click(localized("Rectangle")); err != nil {
		t.Fatal(err)
	}
	thumb, ok := view.Find(localized("Screenshot Thumbnail"))
	if !ok {
		t.Fatal("missing thumbnail")
	}

	// Start dragging inside the thumbnail and move outside the card: countdown must stay paused while dragging.
	view.Press(thumb.X+30, thumb.Y+30)
	view.Move(1, 1)
	if first.pausedAt.IsZero() {
		t.Fatal("countdown should remain paused while actively dragging a rectangle outside card bounds")
	}
	if !second.pausedAt.IsZero() {
		t.Fatal("other card's countdown should not pause while editing first card")
	}
	view.Advance(3 * time.Second)

	// Release outside card (abandon edit while Rectangle mode stays active): countdown must resume immediately.
	view.Release(1, 1)
	if !first.pausedAt.IsZero() {
		t.Fatal("countdown must resume immediately after releasing outside card so abandoned edits do not stall forever")
	}
	if first.markup.empty() {
		t.Fatal("clamped drag to outside card should still commit its rectangle")
	}

	// Advance past remaining lifetime and confirm card expires cleanly.
	a.capturing = true
	deadline := first.expiresAt()
	s.advance(&a, deadline)
	if first.leaveAt.IsZero() {
		t.Fatal("abandoned annotated card should expire once remaining lifetime elapses")
	}
	if first.annotating {
		t.Fatal("expiring card should exit annotating mode")
	}

	// Panel hide via resumeCountdowns clears transient annotating state while preserving committed markup.
	second.annotating = true
	second.markup = previewRectangle{left: 0.1, top: 0.1, right: 0.5, bottom: 0.5}
	second.setCountdownPaused(start.Add(3*time.Second), true)
	s.resumeCountdowns(&a, start.Add(6*time.Second))
	if second.annotating || !second.pausedAt.IsZero() || second.markup.empty() {
		t.Fatalf("resumeCountdowns should end edit mode, resume timer, and keep committed markup: annotating=%v pausedAt=%v markup=%+v",
			second.annotating, second.pausedAt, second.markup)
	}
}

func TestPreviewMarkupCopyTargetAndBusyUI(t *testing.T) {
	now := time.Now()
	first := &previewItem{
		id:         1,
		created:    now.Add(-2 * time.Second),
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		meta:       "400 × 240 · 42 KB",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
	}
	second := &previewItem{
		id:         2,
		created:    now.Add(-time.Second),
		copied:     true,
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		meta:       "400 × 240 · 58 KB",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
	}
	s := previewStack{items: []*previewItem{first, second}}
	if got := s.copyTarget(); got != second {
		t.Fatalf("default copyTarget = %v; want newest card", got)
	}
	s.toggleMarkup(first)
	if got := s.copyTarget(); got != first {
		t.Fatalf("copyTarget while editing older card = %v; want active first card", got)
	}
	first.endMarkupMode()
	if got := s.copyTarget(); got != first {
		t.Fatalf("copyTarget after editing older card = %v; want last active first card", got)
	}
	first.leaveAt = now
	if got := s.copyTarget(); got != second {
		t.Fatalf("copyTarget when active card is leaving = %v; want fallback newest card", got)
	}

	// Verify Copy busy state and dark/light rendering without touching system clipboard.
	busyItem := &previewItem{
		id:         3,
		created:    now.Add(-300 * time.Millisecond),
		copied:     true,
		copying:    true,
		markup:     previewRectangle{left: 0.1, top: 0.2, right: 0.8, bottom: 0.8},
		width:      400,
		height:     240,
		dimensions: "400 × 240",
		meta:       "400 × 240 · 64 KB",
		bitmap:     solidTestBitmap(400, 240, color.RGBA{R: 220, G: 225, B: 230, A: 255}),
	}
	h := testPreviewHeight(busyItem)
	a := snipTick{previews: previewStack{items: []*previewItem{busyItem}, height: h}}
	for _, dark := range []bool{false, true} {
		view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now, Dark: dark})
		if !view.HasText(localized("Copying…")) {
			t.Fatalf("dark=%v: expected Copying… busy text on Copy button", dark)
		}
		if info, ok := view.Access(localized("Copying…")); !ok || !info.Busy || !info.Disabled {
			t.Fatalf("dark=%v: Copy button should report Busy and Disabled while copying, got ok=%v info=%+v", dark, ok, info)
		}
		if _, ok := view.Find(localized("Copied")); ok {
			t.Fatalf("dark=%v: initial Copied badge should hide while actively copying", dark)
		}
		if _, ok := view.Find(localized("Not Copied")); ok {
			t.Fatalf("dark=%v: Not Copied badge should hide while actively copying", dark)
		}
		cardLeft, cardRight := float32(previewPadX), float32(previewPadX+previewCardWidth)
		for _, name := range []string{localized("Rectangle"), localized("Clear"), localized("Copying…")} {
			r, ok := view.Find(name)
			if !ok {
				t.Fatalf("dark=%v: missing toolbar control %q", dark, name)
			}
			if r.X < cardLeft || r.X+r.W > cardRight {
				t.Fatalf("dark=%v: toolbar control %q overflows card [%v, %v]: %v", dark, name, cardLeft, cardRight, r)
			}
		}
	}
}
