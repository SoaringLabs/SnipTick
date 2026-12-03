package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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

func TestPreviewCountdownRingDrainsAroundClickableCloseButton(t *testing.T) {
	start := time.Now()
	item := &previewItem{id: 1, created: start, copied: true}
	h := previewContentHeight(1)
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
	rightBefore, leftBefore := ringTint(6, -7), ringTint(-7, 6)
	if rightBefore < 25 || leftBefore < 25 {
		t.Fatalf("the ring should start near full: right tint=%d, left tint=%d", rightBefore, leftBefore)
	}

	view.Advance(9 * time.Second)
	rightAfter, leftAfter := ringTint(6, -7), ringTint(-7, 6)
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
			copied: true, dimensions: fmt.Sprintf("%d × 48", 100+id),
		}
		s.layout(append(s.items, item), previewMaxHeight, true, now)
	}
	wantBottom := float32(previewContentHeight(5) - previewMaxHeight)
	if s.height != previewMaxHeight || s.scroll.Y != wantBottom {
		t.Fatalf("viewport height and scroll = %d, %v; want %d, %v", s.height, s.scroll.Y, previewMaxHeight, wantBottom)
	}
	view := ui.NewTesterWith(a.previewView, previewWidth, s.height, ui.TesterOptions{Now: now.Add(time.Second)})
	view.Move(150, 100)
	view.Scroll(150, 100, 0, -500)
	if s.scroll.Y != 0 {
		t.Fatalf("scroll to oldest = %v, want 0", s.scroll.Y)
	}
	view.Scroll(150, 100, 0, 500)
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
	if got := first.verticalOffset(now); got != previewRowHeight+previewGap {
		t.Errorf("starting offset = %v; want one row", got)
	}
	if got := first.verticalOffset(now.Add(previewEnter)); got != 0 {
		t.Errorf("final offset = %v; want 0", got)
	}
}

func TestPreviewFadesInFromRightAndBackOut(t *testing.T) {
	now := time.Now()
	item := &previewItem{id: 1, created: now, copied: true}
	h := previewContentHeight(1)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
	midY := previewPadTop + previewRowHeight/2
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
		item := &previewItem{id: 1, created: now.Add(-time.Second), copied: true, dimensions: "800 × 600"}
		h := previewContentHeight(1)
		a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
		view := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
		return item, view
	}

	midY := float32(previewPadTop + previewRowHeight/2)

	// 1. Small slow drag right should snap back and stay open.
	item, view := newCardView()
	view.Press(60, midY)
	view.Advance(100 * time.Millisecond)
	view.Move(92, midY)
	view.Advance(250 * time.Millisecond)
	view.Release(92, midY)
	if !item.leaveAt.IsZero() {
		t.Fatalf("small slow drag should not dismiss")
	}
	if item.dragOffset.X != 0 {
		t.Fatalf("small slow drag target offset = %v; want 0", item.dragOffset.X)
	}

	// 2. Deliberate drag right from thumbnail area should dismiss cleanly.
	item, view = newCardView()
	view.Press(60, midY)
	view.Advance(60 * time.Millisecond)
	view.Move(170, midY)
	view.Advance(120 * time.Millisecond)
	view.Release(170, midY)
	if item.leaveAt.IsZero() || !item.swipedOut {
		t.Fatalf("deliberate drag right did not dismiss: leaveAt=%v swipedOut=%v", item.leaveAt, item.swipedOut)
	}

	// 3. Quick short flick right should smartly recognize dismiss intent.
	item, view = newCardView()
	view.Press(120, midY)
	view.Advance(16 * time.Millisecond)
	view.Move(140, midY)
	view.Advance(16 * time.Millisecond)
	view.Move(162, midY)
	view.Advance(16 * time.Millisecond)
	view.Release(162, midY)
	if item.leaveAt.IsZero() || !item.swipedOut {
		t.Fatalf("quick right flick did not dismiss: leaveAt=%v swipedOut=%v offset=%v", item.leaveAt, item.swipedOut, item.dragOffset.X)
	}

	// 4. Drag far right, pause, then flick back left (changed mind) should cancel and snap back.
	item, view = newCardView()
	view.Press(60, midY)
	view.Advance(60 * time.Millisecond)
	view.Move(190, midY)
	view.Advance(140 * time.Millisecond)
	view.Move(172, midY)
	view.Advance(16 * time.Millisecond)
	view.Move(152, midY)
	view.Advance(16 * time.Millisecond)
	view.Release(152, midY)
	if !item.leaveAt.IsZero() {
		t.Fatalf("drag right then flick left should cancel dismissal")
	}
}
