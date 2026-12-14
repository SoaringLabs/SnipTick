package main

import (
	"bytes"
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const placeholderCardHeight = previewPlaceholderStage + 1 + previewToolbarHeight

func testPreviewHeight(items ...*previewItem) int {
	_, height := previewCardPositions(items)
	return height
}

func TestPreviewImageFitsWideAndTallCards(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		sourceW, sourceH       int
		imageW, imageH, stageH int
	}{
		{"landscape", 583, 328, 292, 164, 180},
		{"banner", 624, 78, 312, 39, 112},
		{"portrait", 152, 328, 76, 164, 180},
		{"small", 16, 22, 16, 22, 112},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := &previewItem{
				id: 1, created: time.Now().Add(-time.Second),
				png:    []byte{1},
				bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, tc.sourceW, tc.sourceH))),
			}
			h := testPreviewHeight(item)
			a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
			view := ui.NewTester(a.previewView, previewWidth, h)
			thumb, ok := view.Find(localized("Screenshot Thumbnail"))
			if !ok || int(thumb.W) != tc.imageW-2 || int(thumb.H) != tc.imageH-2 {
				t.Fatalf("framed image bounds = %v; want %dx%d", thumb, tc.imageW-2, tc.imageH-2)
			}
			copyButton, ok := view.Find(localized("Copy"))
			if !ok || int(copyButton.Y) < previewPadTop+tc.stageH || int(copyButton.Y+copyButton.H) > h-previewPadBottom {
				t.Fatalf("Copy control is outside the toolbar: %v", copyButton)
			}
			saveButton, ok := view.Find(localized("Save Screenshot"))
			if !ok || saveButton.Y != copyButton.Y || saveButton.X < copyButton.X+copyButton.W ||
				saveButton.X+saveButton.W > previewPadX+previewCardWidth {
				t.Fatalf("Save control is outside the toolbar or overlaps Copy: %v", saveButton)
			}
		})
	}
}

func TestPreviewSaveFeedbackStaysWithItsCard(t *testing.T) {
	now := time.Now()
	first := &previewItem{id: 1, created: now.Add(-time.Second), png: []byte{1}}
	second := &previewItem{id: 2, created: first.created, png: []byte{1}, saveFeedbackAt: now, saveFailed: true}
	h := testPreviewHeight(first, second)
	a := snipTick{previews: previewStack{items: []*previewItem{first, second}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})

	save, saveFound := view.Find(localized("Save Screenshot"))
	failure, failureFound := view.Find(localized("Save Failed"))
	if !saveFound || !failureFound || failure.Y <= save.Y {
		t.Fatal("only the lower card should show the save error")
	}
	second.saveFailed = false
	view.Frame()
	if !view.HasText(localized("Saved")) {
		t.Fatal("save success was not shown")
	}
	view.Advance(previewSaveFeedback)
	if view.HasText(localized("Saved")) || view.HasText(localized("Save Failed")) {
		t.Fatal("save feedback did not reset")
	}
}

func TestPreviewClipboardFeedbackKeepsActionsAndCornersInPlace(t *testing.T) {
	start := time.Now()
	item := &previewItem{
		id: 1, created: start.Add(-time.Second), png: []byte{1},
		meta: "3383 × 2160 · 399 KB",
	}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: start})
	bounds := func(label string) ui.Rect {
		t.Helper()
		rect, ok := view.Find(localized(label))
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return rect
	}
	pin, closeButton := bounds("Pin"), bounds("Dismiss Screenshot Preview")
	if pin.Y != closeButton.Y || pin.W != closeButton.W || pin.H != closeButton.H ||
		pin.X-previewPadX != previewPadX+previewCardWidth-closeButton.X-closeButton.W {
		t.Fatalf("corner controls are not symmetric: pin %v, close %v", pin, closeButton)
	}
	copyButton, saveButton, moreButton := bounds("Copy"), bounds("Save Screenshot"), bounds("More Screenshot Actions")
	meta := bounds(item.meta)
	if meta.W < 120 || copyButton.X+copyButton.W+1 != saveButton.X || copyButton.Y != saveButton.Y ||
		saveButton.X+saveButton.W+1 != moreButton.X || saveButton.Y != moreButton.Y {
		t.Fatalf("metadata or grouped action bounds: metadata %v, copy %v, save %v, more %v", meta, copyButton, saveButton, moreButton)
	}

	// A skipped automatic copy protects a newer clipboard item.
	item.setCopyFeedback(start, clipboardSkipped, false)
	view.Frame()
	if view.HasText(localized("Clipboard Write Failed")) || bounds("Copy") != copyButton {
		t.Fatal("skipped auto-copy should be neutral")
	}
	item.setCopyFeedback(view.Now(), clipboardCopied, false)
	view.Frame()
	if bounds("Copied") != copyButton {
		t.Fatal("automatic copy feedback should stay inside the Copy segment")
	}
	view.Advance(previewInitialCopyFeedback + previewInitialCopyFade)
	if bounds("Copy") != copyButton {
		t.Fatal("the Copy segment should return to its original position")
	}

	item.setCopyFeedback(view.Now(), clipboardFailed, false)
	view.Advance(previewInitialCopyFeedback)
	message := bounds("Clipboard Write Failed")
	if message.Y <= pin.Y+pin.H || message.Y+message.H >= copyButton.Y || bounds("Retry") != copyButton {
		t.Fatalf("expected persistent failure near the bottom of the stage with a retry action: %v", message)
	}
	if err := view.Click(localized("Pin")); err != nil {
		t.Fatal(err)
	}
	if !item.pinned || bounds("Pinned") != pin {
		t.Fatal("copy failure should leave the pin independently operable")
	}

	item.setCopyFeedback(view.Now(), clipboardCopied, true)
	view.Frame()
	if view.HasText(localized("Clipboard Write Failed")) || bounds("Copied") != copyButton {
		t.Fatal("successful retry should replace the error with in-place confirmation")
	}
	view.Advance(previewCopyFeedback + previewCopyFade)
	if bounds("Copy") != copyButton || bounds("Save Screenshot") != saveButton ||
		bounds("More Screenshot Actions") != moreButton || bounds(item.meta) != meta {
		t.Fatal("manual copy feedback moved an action or the metadata")
	}
}

func TestPreviewStackKeepsScrollAnchorWhenDifferentHeightCardLeaves(t *testing.T) {
	start := time.Now()
	banner := &previewItem{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 624, 78)))}
	tall := &previewItem{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 152, 328)))}
	third, fourth := &previewItem{}, &previewItem{}
	var s previewStack
	s.layout([]*previewItem{banner, tall, third, fourth}, 300, false, start)
	tops, _ := previewCardPositions(s.items)
	s.scroll.Y = float32(tops[1] + 20)
	s.layout([]*previewItem{tall, third, fourth}, 300, false, start.Add(time.Second))
	if want := float32(previewPadTop + 20); s.scroll.Y != want {
		t.Fatalf("scroll offset = %v; want %v to keep the tall card anchored", s.scroll.Y, want)
	}
}

func TestPreviewStackExpiresEachCardAfterTwentySeconds(t *testing.T) {
	const lifetime = 20 * time.Second
	start := time.Now()
	first := &previewItem{created: start}
	second := &previewItem{created: start.Add(5 * time.Second)}
	// Suppress preview window updates while exercising the stack lifecycle.
	a := snipTick{capturing: true}
	s := &a.previews
	s.layout([]*previewItem{first, second}, previewMaxHeight, true, second.created)

	deadline := first.created.Add(lifetime)
	s.advance(&a, deadline.Add(-time.Millisecond))
	if !first.leaveAt.IsZero() {
		t.Fatal("first preview started dismissing before 20 seconds")
	}
	s.advance(&a, deadline)
	if !first.leaveAt.Equal(deadline) {
		t.Fatal("first preview is still active at 20 seconds")
	}
	if !second.leaveAt.IsZero() {
		t.Fatal("first preview's deadline also dismissed the newer preview")
	}
	s.advance(&a, deadline.Add(previewExit))
	if len(s.items) != 1 || s.items[0] != second {
		t.Fatal("only the newer preview should remain after the first exit animation")
	}
	deadline = second.created.Add(lifetime)
	s.advance(&a, deadline)
	if !second.leaveAt.Equal(deadline) {
		t.Fatal("newer preview is still active at its own 20-second deadline")
	}
}

func TestPreviewHoverFreezesRingAndOnlyItsOwnDeadline(t *testing.T) {
	start := time.Now()
	first := &previewItem{id: 1, created: start}
	second := &previewItem{id: 2, created: start}
	h := testPreviewHeight(first, second)
	a := snipTick{previews: previewStack{items: []*previewItem{first, second}, height: h}}
	s := &a.previews
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: start.Add(4 * time.Second)})

	// Read the lower card's ring pixels without requiring an exact color.
	closeLabel := localized("Dismiss Screenshot Preview")
	firstClose, ok := view.Find(closeLabel)
	if !ok {
		t.Fatal("missing close button")
	}
	y := int(firstClose.Y) + placeholderCardHeight + previewGap
	ring := view.Image().Rect
	ring.Min.X, ring.Min.Y = int(firstClose.X), y
	ring.Max.X, ring.Max.Y = ring.Min.X+int(firstClose.W), ring.Min.Y+int(firstClose.H)
	ringTint := func() int {
		pixel := view.Image().RGBAAt(ring.Min.X+ring.Dx()/2-8, ring.Min.Y+ring.Dy()/2+7)
		return int(pixel.B) - int(pixel.G)
	}
	beforeTint := ringTint()

	// Move over the card, not its close button.
	secondY := float32(previewPadTop + placeholderCardHeight + previewGap + placeholderCardHeight/2)
	view.Move(previewPadX+36, secondY)
	if !first.pausedAt.IsZero() || !second.pausedAt.Equal(view.Now()) {
		t.Fatalf("expected only the hovered second card to pause")
	}

	if view.HasText("Paused") || view.HasText("已暂停") {
		t.Fatal("hovering should not add a pause label")
	}
	if pausedTint := ringTint(); pausedTint <= 0 || pausedTint >= beforeTint {
		t.Fatalf("paused ring tint = %d; want weaker accent than %d", pausedTint, beforeTint)
	}
	paused := view.Image().SubImage(ring).(*image.RGBA)
	view.Advance(17 * time.Second)
	after := view.Image().SubImage(ring).(*image.RGBA)
	for row := range ring.Dy() {
		from := row * paused.Stride
		width := ring.Dx() * 4
		if !bytes.Equal(paused.Pix[from:from+width], after.Pix[from:from+width]) {
			t.Fatal("the paused countdown ring changed while hovered")
		}
	}

	s.advance(&a, view.Now())
	if first.leaveAt.IsZero() || !second.leaveAt.IsZero() {
		t.Fatal("only the unhovered card should expire")
	}
	view.Move(1, 1)
	if !second.pausedAt.IsZero() {
		t.Fatal("moving outside the card should resume its countdown")
	}
	if resumedTint := ringTint(); resumedTint != beforeTint {
		t.Fatalf("resumed ring tint = %d; want %d", resumedTint, beforeTint)
	}
	deadline := view.Now().Add(16 * time.Second)
	a.capturing = true // Stack updates run without a native preview window in this test.
	s.advance(&a, deadline.Add(-time.Millisecond))
	if !second.leaveAt.IsZero() {
		t.Fatal("hovered card expired before its remaining time elapsed")
	}
	s.advance(&a, deadline)
	if !second.leaveAt.Equal(deadline) {
		t.Fatal("hovered card did not expire after its remaining time elapsed")
	}
}

func TestPreviewPinPreservesRemainingTimeAcrossCaptureAndSave(t *testing.T) {
	start := time.Now()
	pinned := &previewItem{created: start}
	other := &previewItem{created: start}
	a := snipTick{capturing: true, previews: previewStack{items: []*previewItem{pinned, other}}}
	s := &a.previews
	pinAt := start.Add(7 * time.Second)
	s.togglePin(&a, pinned, pinAt, false)

	s.saving = pinned
	s.updateCountdown(pinned, pinAt.Add(time.Second), false)
	s.saving = nil
	s.updateCountdown(pinned, pinAt.Add(2*time.Second), false)
	s.resumeCountdowns(&a, pinAt.Add(3*time.Second))
	s.advance(&a, start.Add(previewLifetime))
	if !pinned.pinned || !pinned.pausedAt.Equal(pinAt) || !pinned.leaveAt.IsZero() {
		t.Fatal("save completion, capture, or the expiration timer resumed the pinned card")
	}
	if other.leaveAt.IsZero() {
		t.Fatal("pinning one card kept another card alive")
	}

	unpinAt := start.Add(2 * previewLifetime)
	s.togglePin(&a, pinned, unpinAt, true)
	s.advance(&a, unpinAt)
	if pinned.pinned || pinned.pausedAt.IsZero() {
		t.Fatal("unpin should preserve the hover pause until the pointer leaves")
	}
	pointerLeft := unpinAt.Add(time.Second)
	s.updateCountdown(pinned, pointerLeft, false)
	deadline := pointerLeft.Add(previewLifetime - pinAt.Sub(start))
	s.advance(&a, deadline.Add(-time.Millisecond))
	if !pinned.leaveAt.IsZero() {
		t.Fatal("unpinned card expired before its original remaining time elapsed")
	}
	s.advance(&a, deadline)
	if !pinned.leaveAt.Equal(deadline) {
		t.Fatal("unpinned card did not expire at the resumed deadline")
	}
}

func TestPreviewPinControlAndManualDismissal(t *testing.T) {
	now := time.Now()
	item := &previewItem{id: 1, created: now.Add(-time.Second), png: []byte{1}}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})

	if err := view.Click(localized("Pin")); err != nil {
		t.Fatal(err)
	}
	if !item.pinned || !view.HasText(localized("Pinned")) {
		t.Fatal("Pin click did not show the pinned state")
	}
	if err := view.Click(localized("Pinned")); err != nil {
		t.Fatal(err)
	}
	if item.pinned {
		t.Fatal("clicking the pinned control did not unpin")
	}
	if err := view.Click(localized("Pin")); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(localized("Dismiss Screenshot Preview")); err != nil {
		t.Fatal(err)
	}
	if !item.pinned || item.leaveAt.IsZero() {
		t.Fatal("the close button should dismiss a pinned card")
	}
}

func TestPreviewEscapeDismissesTheStackWhileHovered(t *testing.T) {
	start := time.Now()
	first := &previewItem{id: 1, created: start}
	second := &previewItem{id: 2, created: start}
	h := testPreviewHeight(first, second)
	a := snipTick{previews: previewStack{items: []*previewItem{first, second}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: start.Add(time.Second)})
	view.Move(previewPadX+36, previewPadTop+placeholderCardHeight/2)
	if first.pausedAt.IsZero() {
		t.Fatal("the first card should be paused before Escape")
	}
	view.Key(0, ui.KeyEscape)
	if first.leaveAt.IsZero() || second.leaveAt.IsZero() {
		t.Fatal("Escape should dismiss both cards, including the hovered one")
	}
}

func TestPreviewCountdownResumesWhenCaptureHidesPanel(t *testing.T) {
	start := time.Now()
	item := &previewItem{created: start}
	a := snipTick{previews: previewStack{items: []*previewItem{item}}}
	item.setCountdownPaused(start.Add(3*time.Second), true)
	a.previews.resumeCountdowns(&a, start.Add(8*time.Second))
	if !item.pausedAt.IsZero() || !item.expiresAt().Equal(start.Add(25*time.Second)) {
		t.Fatalf("hidden card did not resume with its remaining time")
	}
}

func TestPreviewCountdownRingDrainsAroundClickableCloseButton(t *testing.T) {
	start := time.Now()
	item := &previewItem{id: 1, created: start}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: start.Add(time.Second)})
	closeLabel := localized("Dismiss Screenshot Preview")
	button, ok := view.Find(closeLabel)
	if !ok {
		t.Fatal("close button is missing")
	}
	x, y := int(button.X+button.W/2), int(button.Y+button.H/2)
	ringTint := func(dx, dy int) int {
		pixel := view.Image().RGBAAt(x+dx, y+dy)
		return int(pixel.B) - int(pixel.G)
	}
	rightBefore, leftBefore := ringTint(7, -8), ringTint(-8, 7)
	if rightBefore < 25 || leftBefore < 25 {
		t.Fatalf("the ring should start near full: right tint=%d, left tint=%d", rightBefore, leftBefore)
	}

	view.Advance(9 * time.Second)
	rightAfter, leftAfter := ringTint(7, -8), ringTint(-8, 7)
	if rightAfter >= rightBefore-20 || leftAfter != leftBefore {
		t.Fatalf("halfway through, the ring should have drained on the right: right %d -> %d, left %d -> %d",
			rightBefore, rightAfter, leftBefore, leftAfter)
	}
	if err := view.Click(closeLabel); err != nil {
		t.Fatal(err)
	}
	if item.leaveAt.IsZero() {
		t.Fatal("the close button should still dismiss the preview")
	}
}

func TestPreviewStackFollowsNewestAndScrolls(t *testing.T) {
	now := time.Now()
	a := snipTick{}
	s := &a.previews
	for id := range uint64(5) {
		item := &previewItem{
			id: id, created: now.Add(-time.Second),
			dimensions: fmt.Sprintf("%d × 48", 100+id),
		}
		s.layout(append(s.items, item), previewMaxHeight, true, now)
	}
	wantBottom := float32(testPreviewHeight(s.items...) - previewMaxHeight)
	if s.height != previewMaxHeight || s.scroll.Y != wantBottom {
		t.Fatalf("viewport height and scroll = %d, %v; want %d, %v", s.height, s.scroll.Y, previewMaxHeight, wantBottom)
	}
	view := ui.NewTesterWith(a.previewView, previewWidth, s.height, ui.TesterOptions{Now: now.Add(time.Second)})
	view.Move(150, 100)
	view.Scroll(150, 100, 0, -1000)
	if s.scroll.Y != 0 {
		t.Fatalf("scroll to oldest = %v, want 0", s.scroll.Y)
	}
	view.Scroll(150, 100, 0, 1000)
	if s.scroll.Y != wantBottom || s.scroll.MaxY != wantBottom {
		t.Fatalf("scroll to newest = %v/%v; want %v", s.scroll.Y, s.scroll.MaxY, wantBottom)
	}
}

func TestPreviewStackInsertionStartsExistingCardInPlace(t *testing.T) {
	now := time.Now()
	first, second := &previewItem{}, &previewItem{}
	var s previewStack
	s.layout([]*previewItem{first}, previewMaxHeight, true, now)
	s.layout([]*previewItem{first, second}, previewMaxHeight, true, now)
	if got := first.verticalOffset(now); got != placeholderCardHeight+previewGap {
		t.Errorf("starting offset = %v; want one row", got)
	}
	if got := first.verticalOffset(now.Add(previewEnter)); got != 0 {
		t.Errorf("final offset = %v; want 0", got)
	}
}

func TestPreviewFadesInFromRightAndBackOut(t *testing.T) {
	now := time.Now()
	item := &previewItem{id: 1, created: now}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
	midY := previewPadTop + placeholderCardHeight/2
	leftEdge := func() int {
		img := view.Image()
		for x := range previewWidth {
			if img.RGBAAt(x, midY).A > 60 {
				return x
			}
		}
		return previewWidth
	}
	hasVisiblePixel := func() bool {
		img := view.Image()
		for x := range previewWidth {
			if img.RGBAAt(x, midY).A > 12 {
				return true
			}
		}
		return false
	}
	if hasVisiblePixel() {
		t.Fatalf("entry should start transparent")
	}
	view.Advance(55 * time.Millisecond)
	entering := leftEdge()
	view.Advance(previewEnter)
	atRest := leftEdge()
	if entering <= atRest || entering >= previewPadX+previewSlide || atRest < previewPadX-1 || atRest > previewPadX+1 {
		t.Fatalf("entry did not move left: entering=%d, at rest=%d (padX=%d)", entering, atRest, previewPadX)
	}

	item.leaveAt = view.Now()
	view.Frame()
	view.Advance(55 * time.Millisecond)
	exiting := leftEdge()
	view.Advance(previewExit)
	if exiting <= atRest || exiting >= previewPadX+previewSlide || hasVisiblePixel() {
		t.Fatalf("exit did not move right and fade away: exiting=%d, visible=%v", exiting, hasVisiblePixel())
	}
}

func TestShouldDismissSwipeHeuristics(t *testing.T) {
	cases := []struct {
		name      string
		offsetX   float32
		velocityX float32
		want      bool
	}{
		{"slow drag past threshold", 90, 0, true},
		{"quick short right flick", 24, 320, true},
		{"small slow nudge snaps back", 35, 40, false},
		{"dragged far then pulled back left", 110, -240, false},
		{"drag left snaps back", -25, -100, false},
	}
	for _, tc := range cases {
		projected := ui.Project(tc.offsetX, tc.velocityX)
		if got := shouldDismissSwipe(tc.offsetX, tc.velocityX, projected); got != tc.want {
			t.Errorf("%s: shouldDismissSwipe(%.0f, %.0f, %.0f) = %v; want %v",
				tc.name, tc.offsetX, tc.velocityX, projected, got, tc.want)
		}
	}
}

func TestPreviewSwipeRightDismissAndSnapBack(t *testing.T) {
	newCardView := func() (*previewItem, *ui.Tester) {
		now := time.Now()
		item := &previewItem{
			id: 1, created: now.Add(-time.Second), png: []byte{1}, dimensions: "800 × 600",
			bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 120))),
		}
		h := testPreviewHeight(item)
		a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
		view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
		return item, view
	}

	toolbarY := float32(previewPadTop + 120 + 2*previewStagePadding + 1 + previewToolbarHeight/2)

	// 1. Small slow drag right should snap back and stay open.
	item, view := newCardView()
	view.Press(60, toolbarY)
	view.Advance(100 * time.Millisecond)
	view.Move(92, toolbarY)
	view.Advance(250 * time.Millisecond)
	view.Release(92, toolbarY)
	if !item.leaveAt.IsZero() {
		t.Fatalf("small slow drag should not dismiss")
	}
	if item.dragOffset.X != 0 {
		t.Fatalf("small slow drag target offset = %v; want 0", item.dragOffset.X)
	}

	// 2. Deliberate drag right from the toolbar background should dismiss cleanly.
	item, view = newCardView()
	view.Press(60, toolbarY)
	view.Advance(60 * time.Millisecond)
	view.Move(170, toolbarY)
	view.Advance(120 * time.Millisecond)
	view.Release(170, toolbarY)
	if item.leaveAt.IsZero() || !item.swipedOut {
		t.Fatalf("deliberate drag right did not dismiss: leaveAt=%v swipedOut=%v", item.leaveAt, item.swipedOut)
	}

	// 3. Quick short flick right should smartly recognize dismiss intent.
	item, view = newCardView()
	view.Press(120, toolbarY)
	view.Advance(16 * time.Millisecond)
	view.Move(140, toolbarY)
	view.Advance(16 * time.Millisecond)
	view.Move(162, toolbarY)
	view.Advance(16 * time.Millisecond)
	view.Release(162, toolbarY)
	if item.leaveAt.IsZero() || !item.swipedOut {
		t.Fatalf("quick right flick did not dismiss: leaveAt=%v swipedOut=%v offset=%v", item.leaveAt, item.swipedOut, item.dragOffset.X)
	}

	// 4. Drag far right, pause, then flick back left (changed mind) should cancel and snap back.
	item, view = newCardView()
	view.Press(60, toolbarY)
	view.Advance(60 * time.Millisecond)
	view.Move(190, toolbarY)
	view.Advance(140 * time.Millisecond)
	view.Move(172, toolbarY)
	view.Advance(16 * time.Millisecond)
	view.Move(152, toolbarY)
	view.Advance(16 * time.Millisecond)
	view.Release(152, toolbarY)
	if !item.leaveAt.IsZero() {
		t.Fatalf("drag right then flick left should cancel dismissal")
	}
}

func TestNativePreviewFramePlacementAllFourCorners(t *testing.T) {
	type rect struct{ x, y, w, h float64 }
	cases := []struct {
		name string
		area rect
		w, h int
		pos  previewPosition
		want rect
	}{
		{"primary bottom-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomRight, rect{1078, 50, 360, 220}},
		{"primary bottom-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomLeft, rect{2, 50, 360, 220}},
		{"primary top-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopRight, rect{1078, 653, 360, 220}},
		{"primary top-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopLeft, rect{2, 653, 360, 220}},
		{"secondary negative bottom-left", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionBottomLeft, rect{-1918, -98, 360, 220}},
		{"secondary negative top-right", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionTopRight, rect{-362, 733, 360, 220}},
		{"tight area clamps to min origin", rect{10, 20, 300, 180}, 360, 220, previewPositionTopLeft, rect{10, 20, 360, 220}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, w, h := testPreviewFrame(tc.area.x, tc.area.y, tc.area.w, tc.area.h, tc.w, tc.h, tc.pos)
			got := rect{x, y, w, h}
			if got != tc.want {
				t.Fatalf("frame = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func TestPreviewTopCornersStackNewestAtTopReflowAndScroll(t *testing.T) {
	for _, corner := range []previewPosition{previewPositionTopLeft, previewPositionTopRight} {
		t.Run(string(corner), func(t *testing.T) {
			now := time.Now()
			first := &previewItem{id: 1, created: now.Add(-2 * time.Second), meta: "100 × 48"}
			second := &previewItem{id: 2, created: now.Add(-time.Second), meta: "200 × 48"}
			a := snipTick{
				prefs:    preferences{PreviewPosition: corner},
				previews: previewStack{position: corner},
			}
			s := &a.previews

			// Insertion at top starts existing card at its prior top position (negative offset) and glides downward.
			s.layout([]*previewItem{first}, previewMaxHeight, true, now)
			s.layout([]*previewItem{first, second}, previewMaxHeight, true, now)
			if got := first.verticalOffset(now); got != -(placeholderCardHeight + previewGap) {
				t.Fatalf("starting offset for existing card = %v; want %v", got, -(placeholderCardHeight + previewGap))
			}
			if got := first.verticalOffset(now.Add(previewEnter)); got != 0 {
				t.Fatalf("final offset = %v; want 0", got)
			}

			// Visual rendering puts newest (second) above oldest (first).
			view := ui.NewTesterWith(a.previewView, previewWidth, s.height, ui.TesterOptions{Now: now.Add(time.Second)})
			newestRect, okNew := view.Find(second.meta)
			oldestRect, okOld := view.Find(first.meta)
			if !okNew || !okOld || newestRect.Y >= oldestRect.Y {
				t.Fatalf("top corner should place newest above oldest: newest=%+v oldest=%+v", newestRect, oldestRect)
			}

			// Overflowing stack keeps scroll anchored at top (0) for newest, and supports scrolling down to oldest.
			for id := uint64(3); id <= 5; id++ {
				item := &previewItem{
					id: id, created: now.Add(-time.Second),
					meta: fmt.Sprintf("%d × 48", 100*id),
				}
				s.layout(append(s.items, item), previewMaxHeight, true, now)
			}
			wantMax := float32(testPreviewHeight(s.items...) - previewMaxHeight)
			if s.height != previewMaxHeight || s.scroll.Y != 0 || s.scroll.MaxY != wantMax {
				t.Fatalf("top stack height/scroll = %d, %v/%v; want %d, 0/%v", s.height, s.scroll.Y, s.scroll.MaxY, previewMaxHeight, wantMax)
			}

			scrollView := ui.NewTesterWith(a.previewView, previewWidth, s.height, ui.TesterOptions{Now: now.Add(time.Second)})
			scrollView.Move(150, 100)
			scrollView.Scroll(150, 100, 0, 1000)
			if s.scroll.Y != wantMax {
				t.Fatalf("scroll down to oldest = %v; want %v", s.scroll.Y, wantMax)
			}
			scrollView.Scroll(150, 100, 0, -1000)
			if s.scroll.Y != 0 {
				t.Fatalf("scroll back up to newest = %v; want 0", s.scroll.Y)
			}
		})
	}
}

func TestPreviewTopStackKeepsScrollAnchorWhenCardLeaves(t *testing.T) {
	start := time.Now()
	oldest := &previewItem{id: 1}
	second := &previewItem{id: 2}
	tall := &previewItem{id: 3, bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 152, 328)))}
	newest := &previewItem{id: 4, bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 624, 78)))}
	s := previewStack{position: previewPositionTopLeft}
	// Visual order is [newest, tall, second, oldest].
	s.layout([]*previewItem{oldest, second, tall, newest}, 300, true, start)
	tops, _ := previewCardPositions(previewVisualItems(s.items, previewPositionTopLeft))
	s.scroll.Y = float32(tops[1] + 20)
	// Remove newest (visual index 0); tall becomes visual index 0 and must stay anchored at +20.
	s.layout([]*previewItem{oldest, second, tall}, 300, false, start.Add(time.Second))
	if want := float32(previewPadTop + 20); s.scroll.Y != want {
		t.Fatalf("top-stack scroll offset = %v; want %v", s.scroll.Y, want)
	}
}

func TestPreviewImmediateCornerSwitchReordersAndPreservesDisplay(t *testing.T) {
	now := time.Now()
	a := snipTick{
		prefs:    defaultPreferences(),
		previews: previewStack{display: 77, position: previewPositionBottomRight},
	}
	s := &a.previews
	for id := uint64(1); id <= 5; id++ {
		item := &previewItem{id: id, created: now.Add(-time.Second), meta: fmt.Sprintf("Shot %d", id)}
		s.layout(append(s.items, item), previewMaxHeight, true, now)
	}
	wantMax := float32(testPreviewHeight(s.items...) - previewMaxHeight)
	if s.scroll.Y != wantMax {
		t.Fatalf("bottom-right initial scroll = %v; want %v", s.scroll.Y, wantMax)
	}

	// Switch to top-left immediately: newest moves to top, scroll snaps to 0, display stays 77, no bogus reflow.
	s.applyPosition(previewPositionTopLeft, previewMaxHeight, now.Add(time.Second))
	if s.display != 77 || s.position != previewPositionTopLeft || s.scroll.Y != 0 {
		t.Fatalf("after switching to top-left: display=%d pos=%q scroll=%v", s.display, s.position, s.scroll.Y)
	}
	for _, item := range s.items {
		if item.reflowFrom != 0 {
			t.Fatalf("switching vertical edge left non-zero reflow offset %v", item.reflowFrom)
		}
	}

	// Switch back to bottom-right immediately: newest returns to bottom, scroll snaps to MaxY.
	s.applyPosition(previewPositionBottomRight, previewMaxHeight, now.Add(2*time.Second))
	if s.display != 77 || s.position != previewPositionBottomRight || s.scroll.Y != wantMax {
		t.Fatalf("after switching back to bottom-right: display=%d pos=%q scroll=%v (want %v)", s.display, s.position, s.scroll.Y, wantMax)
	}
}

func TestPreviewLeftCornersSlideInFromLeftAndOutToLeft(t *testing.T) {
	for _, corner := range []previewPosition{previewPositionTopLeft, previewPositionBottomLeft} {
		t.Run(string(corner), func(t *testing.T) {
			now := time.Now()
			item := &previewItem{id: 1, created: now}
			h := testPreviewHeight(item)
			a := snipTick{
				prefs:    preferences{PreviewPosition: corner},
				previews: previewStack{items: []*previewItem{item}, height: h, position: corner},
			}
			view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
			midY := previewPadTop + placeholderCardHeight/2
			rightEdge := func() int {
				img := view.Image()
				for x := previewWidth - 1; x >= 0; x-- {
					if img.RGBAAt(x, midY).A > 60 {
						return x
					}
				}
				return -1
			}
			hasVisiblePixel := func() bool {
				img := view.Image()
				for x := range previewWidth {
					if img.RGBAAt(x, midY).A > 12 {
						return true
					}
				}
				return false
			}
			if hasVisiblePixel() {
				t.Fatal("entry should start transparent")
			}
			view.Advance(55 * time.Millisecond)
			entering := rightEdge()
			view.Advance(previewEnter)
			atRest := rightEdge()
			if entering >= atRest || entering <= previewPadX+previewCardWidth-previewSlide {
				t.Fatalf("left corner entry did not move right from left edge: entering=%d, atRest=%d", entering, atRest)
			}

			item.leaveAt = view.Now()
			view.Frame()
			view.Advance(55 * time.Millisecond)
			exiting := rightEdge()
			view.Advance(previewExit)
			if exiting >= atRest || hasVisiblePixel() {
				t.Fatalf("left corner exit did not move left and fade away: exiting=%d, atRest=%d, visible=%v", exiting, atRest, hasVisiblePixel())
			}
		})
	}
}

func TestPreviewSwipeLeftDismissAndSnapBackOnLeftCorners(t *testing.T) {
	for _, corner := range []previewPosition{previewPositionTopLeft, previewPositionBottomLeft} {
		t.Run(string(corner), func(t *testing.T) {
			newCardView := func() (*previewItem, *ui.Tester) {
				now := time.Now()
				item := &previewItem{
					id: 1, created: now.Add(-time.Second), png: []byte{1}, dimensions: "800 × 600",
					bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 120))),
				}
				h := testPreviewHeight(item)
				a := snipTick{
					prefs:    preferences{PreviewPosition: corner},
					previews: previewStack{items: []*previewItem{item}, height: h, position: corner},
				}
				view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
				return item, view
			}

			toolbarY := float32(previewPadTop + 120 + 2*previewStagePadding + 1 + previewToolbarHeight/2)

			// 1. Deliberate drag LEFT (outward) from toolbar background dismisses cleanly.
			item, view := newCardView()
			view.Press(150, toolbarY)
			view.Advance(60 * time.Millisecond)
			view.Move(30, toolbarY)
			view.Advance(120 * time.Millisecond)
			view.Release(30, toolbarY)
			if item.leaveAt.IsZero() || !item.swipedOut || item.swipeDir != -1 {
				t.Fatalf("deliberate drag left did not dismiss: leaveAt=%v swipedOut=%v dir=%v offset=%v", item.leaveAt, item.swipedOut, item.swipeDir, item.dragOffset.X)
			}

			// 2. Quick short flick LEFT dismisses cleanly.
			item, view = newCardView()
			view.Press(150, toolbarY)
			view.Advance(16 * time.Millisecond)
			view.Move(130, toolbarY)
			view.Advance(16 * time.Millisecond)
			view.Move(108, toolbarY)
			view.Advance(16 * time.Millisecond)
			view.Release(108, toolbarY)
			if item.leaveAt.IsZero() || !item.swipedOut {
				t.Fatalf("quick left flick did not dismiss: leaveAt=%v swipedOut=%v offset=%v", item.leaveAt, item.swipedOut, item.dragOffset.X)
			}

			// 3. Dragging RIGHT (inward) must snap back and NOT dismiss.
			item, view = newCardView()
			view.Press(60, toolbarY)
			view.Advance(60 * time.Millisecond)
			view.Move(190, toolbarY)
			view.Advance(120 * time.Millisecond)
			view.Release(190, toolbarY)
			if !item.leaveAt.IsZero() || item.dragOffset.X != 0 {
				t.Fatalf("inward drag right on left corner should not dismiss: leaveAt=%v offset=%v", item.leaveAt, item.dragOffset.X)
			}

			// 4. Drag far left then flick back right cancels dismissal.
			item, view = newCardView()
			view.Press(150, toolbarY)
			view.Advance(60 * time.Millisecond)
			view.Move(20, toolbarY)
			view.Advance(140 * time.Millisecond)
			view.Move(38, toolbarY)
			view.Advance(16 * time.Millisecond)
			view.Move(60, toolbarY)
			view.Advance(16 * time.Millisecond)
			view.Release(60, toolbarY)
			if !item.leaveAt.IsZero() {
				t.Fatal("drag left then flick right should cancel dismissal")
			}
		})
	}
}

func TestPreviewPinWorksInTopLeftCorner(t *testing.T) {
	now := time.Now()
	older := &previewItem{id: 1, created: now.Add(-2 * time.Second), png: []byte{1}, meta: "Older"}
	newer := &previewItem{id: 2, created: now.Add(-time.Second), png: []byte{1}, meta: "Newer"}
	h := testPreviewHeight(older, newer)
	a := snipTick{
		prefs:    preferences{PreviewPosition: previewPositionTopLeft},
		previews: previewStack{items: []*previewItem{older, newer}, height: h, position: previewPositionTopLeft},
	}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
	// First Pin button in visual order belongs to the newest (top) card.
	if err := view.Click(localized("Pin")); err != nil {
		t.Fatal(err)
	}
	if !newer.pinned || older.pinned {
		t.Fatalf("expected top (newest) card pinned in top-left corner: newer=%v older=%v", newer.pinned, older.pinned)
	}
}
