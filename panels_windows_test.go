package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// The real window backend must run on the original process thread. Keep it
// out of other tests, including tests using the headless UI renderer.
const panelProbeArg = "--sniptick-test-hidden-panels"

func TestWindowsPinQueueReservesAnimatedAndHiddenSlots(t *testing.T) {
	old := floatingPins
	defer func() { floatingPins = old }()
	area := mygo.Rectangle{X: -1680, Y: 32, Width: 1680, Height: 914}
	for _, pos := range []previewPosition{previewPositionTopLeft, previewPositionTopRight, previewPositionBottomLeft, previewPositionBottomRight} {
		floatingPins = map[uintptr]*floatingPin{}
		first := pinTarget(area, pos, 210)
		for i := 1; i <= 8; i++ {
			target := pinTarget(area, pos, 210)
			if !panelRect(target).In(panelRect(area)) || panelRect(target).Overlaps(panelRect(pinQueue(area, pos, 210))) {
				t.Fatalf("%v slot %d overlaps queue or leaves screen: %v", pos, i, target)
			}
			for _, other := range floatingPins {
				if panelRect(other.destination).Inset(-previewGap).Overlaps(panelRect(target)) {
					t.Fatalf("%v slot %d overlaps reserved position: %v, %v", pos, i, target, other.destination)
				}
			}
			floatingPins[uintptr(i)] = &floatingPin{destination: target, hidden: i%2 == 1}
		}
		floatingPins[1].returning = true
		if got := pinTarget(area, pos, 210); got != first {
			t.Fatalf("freed position was not reused: %v, want %v", got, first)
		}
	}
}

func TestWindowsRefitAfterRemovingMonitor(t *testing.T) {
	old := mygo.Rectangle{X: -2981, Y: -473, Width: 1680, Height: 840 + pinFooter}
	laptop := mygo.Rectangle{X: 0, Y: 32, Width: 1100, Height: 586}
	next := sizePinInArea(old, laptop, old.Width, old.Height, 0, 0)
	if !panelRect(next).In(panelRect(laptop).Inset(4)) || next.Width != 2*(next.Height-pinFooter) {
		t.Fatalf("refitted card clipped or distorted: %v", next)
	}
	if got := sizePinInArea(next, laptop, next.Width, next.Height, .5, .5); got != next {
		t.Fatalf("repeated display event moved the pin: %v -> %v", next, got)
	}
}

func TestWindowsHiddenPanelPositioning(t *testing.T) {
	if os.Getenv("SNIPTICK_WINDOWS_INTEGRATION") != "1" {
		t.Skip("opt-in hidden MyGo window")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, panelProbeArg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("positioning: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

func verifyHiddenPanelPositions() error {
	// Geometry alone misses a backend veto of WM_WINDOWPOSCHANGING.
	// The probe never shows the panel or reads any desktop pixels.
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "SnipTick window test", Panel: true, Hidden: true, Frameless: true,
		Transparent: true, DisableShadow: true, DisableMove: true, DisableResize: true,
		Width: previewWidth, Height: 180, Content: ui.View(func(*ui.Context) {}),
	})
	app.preview = w
	defer w.Destroy()
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return fmt.Errorf("no interactive displays")
	}
	for _, d := range displays {
		info, ok := describeDisplay(d)
		if !ok {
			return fmt.Errorf("no display bounds for %d", d.ID)
		}
		fmt.Printf("display %d scale %.2f logical %v physical %v\n", d.ID, d.ScaleFactor, d.Bounds, info.physical)
		for _, pos := range []previewPosition{previewPositionTopLeft, previewPositionTopRight, previewPositionBottomLeft, previewPositionBottomRight} {
			height := min(218, d.WorkArea.Height)
			placePreview(w.NativeHandle(), uint(d.ID), height, pos)
			want, got := previewFrame(d.WorkArea, height, pos), w.Bounds()
			fmt.Printf("display %d %s wanted %v observed %v\n", d.ID, pos, want, got)
			near := func(x, y int) bool { return x >= y-1 && x <= y+1 }
			if !near(want.X, got.X) || !near(want.Y, got.Y) || !near(want.Width, got.Width) || !near(want.Height, got.Height) {
				return fmt.Errorf("panel did not reach requested corner")
			}
			if w.IsMovable() || w.IsVisible() {
				return fmt.Errorf("placement changed panel state")
			}
		}
		coverMonitor(w, info.physical)
		var frame pixelRect
		getWindowRect.Call(w.NativeHandle(), uintptr(unsafe.Pointer(&frame)))
		if frame.rect() != info.physical || w.IsMovable() {
			return fmt.Errorf("monitor cover %v want %v", frame, info.physical)
		}
		if err := verifyHiddenPinGestures(w, d); err != nil {
			return fmt.Errorf("display %d pin: %w", d.ID, err)
		}
	}
	return nil
}

// Send real window messages to the MyGo child. Do not move the system
// pointer. A queued mouse event must work even if the cursor moved since.
func verifyHiddenPinGestures(w *mygo.Window, d mygo.Display) error {
	a := d.WorkArea
	if a.Width < 540 || a.Height < 370 {
		return nil
	}
	h := w.NativeHandle()
	attachNativePin(h, uint(d.ID), previewPositionBottomRight, 0, 0, 710, 380, 160)
	defer detachPin(h)
	p := floatingPins[h]
	if p == nil || p.child == 0 {
		return fmt.Errorf("could not attach gesture handler")
	}
	var class [64]uint16
	windows.GetClassName(windows.HWND(p.child), &class[0], int32(len(class)))
	if name := windows.UTF16ToString(class[:]); name != "MyGoSurface" {
		return fmt.Errorf("mouse handler attached to %s instead of the content surface", name)
	}
	p.anim++
	positionFixedPanel(w, mygo.Rectangle{X: a.X + 90, Y: a.Y + 110, Width: previewCardWidth, Height: 160 + pinFooter})
	base := w.Bounds()
	send := user32.NewProc("SendMessageW")
	point := func(x, y int) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	px := func(n int) int { return int(math.Round(float64(n) * d.ScaleFactor)) }
	event := func(msg, buttons uintptr, x, y int) {
		send.Call(p.child, msg, buttons, point(px(x), px(y)))
	}
	event(0x201, 1, 155, 12)
	if p.drag == nil || p.drag.resize {
		return fmt.Errorf("title handle press missed at (155,12) on %x", p.child)
	}
	event(0x200, 1, 204, -13)
	event(0x200, 0, 15, 80) // positioning can generate a hover before the up
	event(0x202, 0, 155, 12)
	moved := w.Bounds()
	if p.drag != nil || math.Abs(float64(moved.X-base.X-49)) > 2 || math.Abs(float64(moved.Y-base.Y+25)) > 2 {
		return fmt.Errorf("drag %v to %v", base, moved)
	}
	event(0x201, 1, 5, 5)
	event(0x200, 1, -36, -15)
	event(0x202, 0, 5, 5)
	resized := w.Bounds()
	if p.drag != nil || resized.Width <= moved.Width || resized.Height <= moved.Height ||
		math.Abs(float64(resized.X+resized.Width-moved.X-moved.Width)) > 2 ||
		math.Abs(float64(resized.Y+resized.Height-moved.Y-moved.Height)) > 2 {
		return fmt.Errorf("corner resize %v to %v", moved, resized)
	}
	var bounds pixelRect
	getWindowRect.Call(h, uintptr(unsafe.Pointer(&bounds)))
	mid := point(int(bounds.Left+bounds.Right)/2, int(bounds.Top+bounds.Bottom)/2)
	send.Call(p.child, 0x20a, 120<<16, mid)
	zoomed := w.Bounds()
	if zoomed.Width <= resized.Width || zoomed.Height <= resized.Height ||
		math.Abs(float64(2*(zoomed.X-resized.X)+zoomed.Width-resized.Width)) > 4 {
		return fmt.Errorf("wheel zoom %v to %v", resized, zoomed)
	}
	for range 2 {
		event(0x201, 1, 150, 80)
		event(0x202, 0, 150, 80)
	}
	if !p.actual || w.IsMovable() || w.IsVisible() {
		return fmt.Errorf("double click did not switch to full size")
	}
	fmt.Printf("display %d pin drag %v resize %v zoom %v and double click passed\n", d.ID, moved, resized, zoomed)
	return nil
}
