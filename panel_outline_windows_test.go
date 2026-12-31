package main

import (
	"image"
	"math"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

func TestGDIClipCoversCardPixelsButNotGutters(t *testing.T) {
	getBox := gdi32.NewProc("GetRgnBox")
	in := gdi32.NewProc("PtInRegion")
	for _, scale := range []float64{1, 1.25, 1.5, 1.75, 2} {
		m := panelOutline{scale: scale}
		m.add(ui.Rect{X: 16, Y: 10, W: 328, H: 181}, dsRadiusLG)
		m.add(ui.Rect{X: 16, Y: 201, W: 328, H: 195}, dsRadiusLG)
		h := buildPanelRegion(m.current)
		if h == 0 {
			t.Fatal("could not allocate region")
		}
		var box pixelRect
		getBox.Call(h, uintptr(unsafe.Pointer(&box)))
		px := func(dip int) int { return int(math.Round(float64(dip) * scale)) }
		want := image.Rect(px(16), px(10), px(344), px(396))
		if box.rect() != want {
			t.Errorf("scale %.2f: full bounds %v, want %v", scale, box.rect(), want)
		}
		for _, p := range []struct {
			x, y   int
			inside bool
		}{
			{16, 10, false}, {25, 19, true}, {180, 10, true}, {180, 190, true}, {85, 196, false}, {85, 202, true}, {345, 240, false}, {343, 260, true}, {325, 395, true}, {152, 396, false},
		} {
			hit, _, _ := in.Call(h, uintptr(px(p.x)), uintptr(px(p.y)))
			if (hit != 0) != p.inside {
				t.Errorf("scale %.2f hit (%d,%d)=%t", scale, p.x, p.y, hit != 0)
			}
		}
		deleteObject.Call(h)
	}
}

func TestGDIMovingCardsAndLanguagePopup(t *testing.T) {
	in := gdi32.NewProc("PtInRegion")
	m := panelOutline{scale: 1}
	m.add(ui.Rect{X: -38, Y: -45, W: 328, H: 162}, dsRadiusLG)
	m.add(ui.Rect{X: 72, Y: 15, W: 168, H: 246}, dsRadiusMD)
	m.add(ui.Rect{}, dsRadiusMD)
	if len(m.current) != 2 {
		t.Fatal("invalid panel geometry")
	}
	h := buildPanelRegion(m.current)
	if h == 0 {
		t.Fatal("no region")
	}
	defer deleteObject.Call(h)
	for _, p := range []struct {
		x, y   int
		inside bool
	}{{0, 0, true}, {88, 252, true}, {236, 245, true}, {64, 200, false}, {80, 266, false}, {312, 24, false}} {
		hit, _, _ := in.Call(h, uintptr(p.x), uintptr(p.y))
		if (hit != 0) != p.inside {
			t.Errorf("hit (%d,%d)=%t", p.x, p.y, hit != 0)
		}
	}
}
