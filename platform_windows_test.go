package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"image"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/libp2p/zeroconf/v2"
)

func TestWindowsTapDetectionIgnoresChordsAndRepeats(t *testing.T) {
	type event struct {
		mod  uint32
		down bool
		ms   int
	}
	s := uint32(modShift)
	c := uint32(modControl)
	for _, tc := range []struct {
		name string
		keys []event
		want int
	}{
		{"two presses", []event{{s, true, 1}, {s, false, 29}, {s, true, 70}, {s, false, 80}}, 1},
		{"held down", []event{{s, true, 1}, {s, false, 401}, {s, true, 430}, {s, false, 450}}, 0},
		{"slow", []event{{s, true, 0}, {s, false, 20}, {s, true, 500}, {s, false, 530}}, 0},
		{"other modifier", []event{{s, true, 0}, {s, false, 20}, {c, true, 30}, {c, false, 40}}, 0},
		{"key between taps", []event{{s, true, 0}, {s, false, 5}, {0, true, 10}, {s, true, 15}, {s, false, 20}}, 0},
		{"auto repeat", []event{{s, true, 0}, {s, true, 5}, {s, false, 10}, {s, true, 20}, {s, false, 30}}, 0},
		{"overlap", []event{{c, true, 0}, {s, true, 5}, {s, false, 10}, {c, false, 15}, {c, true, 20}, {c, false, 25}}, 0},
		{"no triple firing", []event{{s, true, 0}, {s, false, 5}, {s, true, 10}, {s, false, 20}, {s, true, 30}, {s, false, 40}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var taps modifierTaps
			got := 0
			for _, e := range tc.keys {
				if taps.input(e.mod, e.down, time.UnixMilli(int64(e.ms))) {
					got++
				}
			}
			if got != tc.want {
				t.Errorf("got %d actions, want %d", got, tc.want)
			}
		})
	}
	for mods, flags := range map[uint32]uintptr{0: 0x4000, modOption | modShift: 0x4005, modControl | modShift: 0x4006, modCommand: 0x4008, modCommand | modControl | modShift | modOption: 0x400f} {
		if got := nativeModifiers(mods); got != flags {
			t.Errorf("flags %x -> %x, want %x", mods, got, flags)
		}
	}
}

func TestWindowsNegativeOriginPanelsAndAnchors(t *testing.T) {
	area := mygo.Rectangle{X: -1920, Y: -1040, Width: 1920, Height: 1000}
	if got := fromTranslation(translationFrame(area)); got != area {
		t.Fatalf("flipped %v to %v", area, got)
	}
	for _, pos := range []previewPosition{previewPositionTopLeft, previewPositionTopRight, previewPositionBottomLeft, previewPositionBottomRight} {
		p := previewFrame(area, 210, pos)
		if !panelRect(p).In(panelRect(area)) || (p.X == area.X+2) != pos.isLeft() || (p.Y == area.Y+2) != pos.isTop() {
			t.Errorf("preview %s: %v", pos, p)
		}
		if !panelRect(pinQueue(area, pos, 220)).In(panelRect(area)) {
			t.Errorf("pin %s outside display", pos)
		}
	}
	start := mygo.Rectangle{X: -1903, Y: -1028, Width: 320, Height: 200}
	p := (&floatingPin{}).snap(start, area)
	if p.X != area.X+10 || p.Y != area.Y+10 {
		t.Errorf("did not snap to work area: %v", p)
	}
	if got := resizePin(start, 640, 400, .25, .5); got.X+160 != start.X+80 || got.Y+200 != start.Y+100 {
		t.Errorf("anchor shifted %v", got)
	}
	large := mygo.Rectangle{X: 100, Y: 100, Width: 4000, Height: 2000 + pinFooter}
	got := fitPin(large, area)
	if !panelRect(got).In(panelRect(area)) || got.Width != (got.Height-pinFooter)*2 {
		t.Errorf("oversize pin distorted or clipped: %v", got)
	}
}

func TestWindowsClippedWindowTargetsKeepZOrder(t *testing.T) {
	screen := image.Rect(-1600, 120, 0, 1020)
	catalog := []visibleWindow{
		{handle: 1, rect: image.Rect(0, 0, 970, 600)},
		{handle: 2, rect: image.Rect(-1800, 200, -1400, 900)},
		{handle: 3, rect: image.Rect(-1510, 0, 120, 550)},
	}
	choices := targets(catalog, screen)
	if len(choices) != 2 || choices[0].Handle != 2 || choices[0].Bounds != image.Rect(0, 80, 200, 780) || choices[1].Bounds != image.Rect(90, 0, 1600, 430) {
		t.Fatalf("unexpected clipping %v", choices)
	}
	if _, occluded := occludedWindow(catalog, 2, screen); occluded {
		t.Error("topmost target marked hidden")
	}
	if _, occluded := occludedWindow(catalog, 3, screen); !occluded {
		t.Error("missed intersecting window")
	}
	if _, occluded := occludedWindow([]visibleWindow{catalog[0], catalog[2]}, 3, screen); occluded {
		t.Error("overlap outside monitor")
	}
}

func TestWindowsDNSServiceRecords(t *testing.T) {
	id := strings.Repeat("e4", 32)
	service := &zeroconf.ServiceEntry{Port: 57671, Text: []string{"id=" + id, "v=1", `name=\231\148\187\229\174\164 Mac`, "icon=desktop"}, AddrIPv4: []net.IP{net.IPv4zero, net.IPv4(192, 168, 7, 21), net.IPv4(224, 0, 0, 1)}, AddrIPv6: []net.IP{net.IPv6loopback, net.ParseIP("fe80::7"), net.ParseIP("fd90::23")}}
	peer, ok := discoveredEntry(service, "")
	if !ok || peer.ID != id || peer.Port != service.Port || peer.Name != "画室 Mac" || !slices.Equal(peer.Addresses, []string{"192.168.7.21", "fd90::23"}) {
		t.Fatalf("peer %+v", peer)
	}
	if _, ok := discoveredEntry(service, id); ok {
		t.Fatal("showed this PC as a peer")
	}
	for _, txt := range [][]string{{"id=" + id, "v=2"}, {"id=1234", "v=1"}, {"id=" + strings.Repeat("z", 64), "v=1"}, {"v=1"}} {
		bad := *service
		bad.Text = txt
		if _, ok := discoveredEntry(&bad, ""); ok {
			t.Errorf("accepted malformed TXT %v", txt)
		}
	}
	empty := *service
	empty.AddrIPv4 = []net.IP{nil, net.IPv4zero}
	empty.AddrIPv6 = nil
	if _, ok := discoveredEntry(&empty, ""); ok {
		t.Fatal("accepted invalid IP")
	}
}

// All pixels come from another in-memory GDI bitmap. No screen or clipboard
// contents are read, including on developer machines that run the full suite.
func TestWindowsGDIReadback(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	src, err := newDesktopReader(image.Rect(0, 0, 119, 93))
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	dst, err := newDesktopReader(image.Rect(7, 13, 118, 92))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.close()
	realDC := dst.screen
	dst.screen = src.dc
	defer func() { dst.screen = realDC }()
	buf := unsafe.Slice((*byte)(src.bits), 119*93*4)
	var previous *image.RGBA
	for tick := range 3 {
		for y := range 93 {
			for x := range 119 {
				i := (y*119 + x) * 4
				buf[i], buf[i+1], buf[i+2], buf[i+3] = byte(x), byte(y), byte(x+y+tick), 0
			}
		}
		got, err := dst.read(0)
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && previous != got {
			t.Fatal("reallocated the destination")
		}
		previous = got
		for y := range 79 {
			for x := range 111 {
				i := got.PixOffset(x, y)
				want := []byte{byte(x + y + 20 + tick), byte(y + 13), byte(x + 7), 255}
				if !bytes.Equal(got.Pix[i:i+4], want) {
					t.Fatalf("pixel (%d, %d) %v, want %v", x, y, got.Pix[i:i+4], want)
				}
			}
		}
	}
}

// Exercise the real PrintWindow path. The only window we ask to paint is
// a non-activating popup owned by this thread, outside the virtual desktop.
// Fill it from another DIB so a successful but empty read cannot pass.
func TestWindowsCoveredWindowPixels(t *testing.T) {
	if os.Getenv("SNIPTICK_WINDOWS_INTEGRATION") != "1" {
		t.Skip("opt-in offscreen window")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const w, h = 96, 64
	src, err := newDesktopReader(image.Rect(0, 0, w, h))
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	buf := unsafe.Slice((*byte)(src.bits), w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			buf[i], buf[i+1], buf[i+2] = byte(x), byte(y), 0xBD
		}
	}
	const (
		wsExNoActivateToolWindow = 0x08000080
		wsPopupVisible           = 0x9000000e // WS_POPUP | WS_VISIBLE | SS_BITMAP
	)
	virtualLeft, _, _ := user32.NewProc("GetSystemMetrics").Call(76)
	left := int(int32(virtualLeft)) - w - 256
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(wsExNoActivateToolWindow,
		uintptr(unsafe.Pointer(wstr("STATIC"))), 0, wsPopupVisible, uintptr(left), 0, w, h, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	// Give the STATIC control the DIB for both its regular paint and
	// its WM_PRINT path. A bitmap can be selected into only one DC.
	selectObject.Call(src.dc, src.old)
	src.old = 0
	send := user32.NewProc("SendMessageW")
	const stmSetImage = 0x172
	send.Call(hwnd, stmSetImage, 0, src.bitmap)
	defer send.Call(hwnd, stmSetImage, 0, 0)
	user32.NewProc("UpdateWindow").Call(hwnd)
	gdiFlush.Call()
	// Start on a fresh goroutine like beginNativeSelection. Calling the
	// callback directly would bypass the native EnumWindows round trip.
	result := make(chan []visibleWindow, 1)
	go func() { result <- getCatalog(hwnd) }()
	catalog := <-result
	index := slices.IndexFunc(catalog, func(w visibleWindow) bool { return w.handle == hwnd })
	if index < 0 {
		t.Fatal("fixture missing from window catalog")
	}
	target := catalog[index]
	frame := target.frame
	clip := frame.Inset(7)
	got, err := readWindow(target, clip)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != clip.Sub(frame.Min) {
		t.Fatalf("clipped window = %v", got.Bounds())
	}
	for p := got.Rect.Min; p.Y < got.Rect.Max.Y; p.Y++ {
		for p.X = got.Rect.Min.X; p.X < got.Rect.Max.X; p.X++ {
			c := got.RGBAAt(p.X, p.Y)
			if c.R != 0xBD || c.G != byte(p.Y) || c.B != byte(p.X) || c.A != 255 {
				t.Fatalf("incorrect window pixel at %v, got %v", p, c)
			}
		}
	}
	for _, change := range []func(*visibleWindow){
		func(v *visibleWindow) { v.protected = true },
		func(v *visibleWindow) { v.pid++ },
		func(v *visibleWindow) { v.frame = v.frame.Add(image.Pt(1, 1)) },
	} {
		stale := target
		change(&stale)
		if img, err := readWindow(stale, frame); err == nil || img != nil {
			t.Error("captured a protected or changed window")
		}
	}
}

func TestWindowsPrivateCredentials(t *testing.T) {
	if os.Getenv("SNIPTICK_WINDOWS_INTEGRATION") != "1" {
		t.Skip("opt-in temporary Windows credential")
	}
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	id := "sniptick-test-" + hex.EncodeToString(suffix[:])
	if _, err := loadAIKey(id); err == nil {
		t.Fatal("expected no test entry")
	}
	t.Cleanup(func() {
		if err := deleteAIKey(id); err != nil {
			t.Error(err)
		}
	})
	for _, secret := range []string{"test-only-中文", "test-only-second"} {
		if err := saveAIKey(id, secret); err != nil {
			t.Fatal(err)
		}
		got, err := loadAIKey(id)
		if err != nil || got != secret {
			t.Fatalf("credential roundtrip failed: %v", err)
		}
	}
	if err := deleteAIKey(id); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAIKey(id); err == nil {
		t.Fatal("deleted entry is still present")
	}
}
