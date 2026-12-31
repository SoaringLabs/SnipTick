//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPinReturnPreservesRemainingWithFloor(t *testing.T) {
	start := time.Now()
	for _, remaining := range []time.Duration{time.Millisecond, 5 * time.Second, 16 * time.Second} {
		item := &previewItem{created: start, pausedAt: start.Add(previewLifetime - remaining), pinned: true}
		now := start.Add(36 * time.Hour)
		item.resumeFromPin(now)
		if item.pinned || !item.pausedAt.IsZero() || item.expiresAt().Sub(now) != max(remaining, 5*time.Second) {
			t.Errorf("return with %v left: %v", remaining, item.expiresAt().Sub(now))
		}
	}
}

func TestPinPreferencesMigrateAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := loadPreferences(path)
	if err != nil || !p.HidePinsDuringCapture || p.PinShortcut.valid() {
		t.Fatalf("unexpected defaults %v %v", p, err)
	}
	p.HidePinsDuringCapture = false
	p.PinShortcut = shortcut{Key: 35, Modifiers: modCommand | modShift, Label: "P"}
	if err = savePreferences(path, p); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPreferences(path)
	if err != nil || loaded.PinShortcut != p.PinShortcut || loaded.HidePinsDuringCapture {
		t.Errorf("pin preferences lost: %v", err)
	}
}

func TestPinSurvivesHistoryCleanup(t *testing.T) {
	before := time.Date(2026, 12, 9, 23, 59, 55, 0, time.Local)
	store := newRecentCaptureStore(t.TempDir())
	data := testCopyPNG(0, 480, 240)
	record, err := store.Save("", before, data, nil, 0, 0, 480, 240, before)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return before }
	a := snipTick{}
	a.recent.store = store
	a.loadRecentPNGBytes(&recentCaptureItem{record: record}, func(png []byte, err error) {
		if err != nil {
			t.Fatal(err)
		}
		i := a.previews.newItem(png, nil, 0, 0, 480, 240, clipboardSkipped, nil, before)
		i.recentID = record.ID
		i.pinned = true
		a.pins.windows = append(a.pins.windows, &pinWindow{item: i, hidden: true})
	})
	store.now = nil
	if _, err := store.ReconcileAndLoad(before.Add(time.Minute), true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(record.PNGPath); !os.IsNotExist(err) {
		t.Fatal("history still on disk")
	}
	p := a.recentPin(record.ID)
	if p == nil || !a.pins.anyHidden() || !bytes.Equal(data, p.item.png) {
		t.Fatal("hidden pin lost original")
	}
	if _, w, h := decodePinPixels(p.item.png, 160); w != 160 || h != 80 {
		t.Fatalf("display bitmap %dx%d", w, h)
	}
	root := t.TempDir()
	path, err := writeTemporaryScreenshot(root, screenshotDragDirectoryPrefix, p.item)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(exported, data) {
		t.Fatal("drag must export original PNG")
	}
	a.removePin(p)
	if a.recentPin(record.ID) != nil {
		t.Fatal("stale pin after removal")
	}
}

func TestPinHoverKeepsImageAndCornersInPlace(t *testing.T) {
	a := snipTick{}
	pixels := image.NewRGBA(image.Rect(0, 0, 624, 312))
	for i := 0; i < len(pixels.Pix); i += 4 {
		pixels.Pix[i] = byte(i / 4)
		pixels.Pix[i+1] = byte(i / pixels.Stride)
		pixels.Pix[i+3] = 255
	}
	item := &previewItem{png: []byte{1}, width: 1200, height: 600, pinned: true, bitmap: ui.NewBitmap(pixels)}
	p := &pinWindow{item: item}
	stage := item.stageHeight()
	view := ui.NewTester(func(c *ui.Context) { a.pinView(c, p) }, previewCardWidth, stage+1+previewToolbarHeight)
	view.Move(-1, -1)
	view.Advance(200 * time.Millisecond)
	actions := []string{"Copy", "Save Screenshot", "More Screenshot Actions"}
	bounds := map[string]ui.Rect{}
	for _, name := range append(actions, "Screenshot Thumbnail", "Pinned", "Dismiss Screenshot Preview") {
		r, ok := view.Find(localized(name))
		if !ok {
			t.Fatalf("missing %s before hover", name)
		}
		if slices.Contains(actions, name) && (int(r.Y) < stage || r.Y+r.H > float32(stage+1+previewToolbarHeight)) {
			t.Fatalf("invalid toolbar action %s: %v", name, r)
		}
		bounds[name] = r
	}
	// Include alternating rows and columns in the sample, away from the handle and corner controls.
	reference := bytes.Clone(view.Image().Pix)
	checkFrame := func() {
		view.Advance(15 * time.Millisecond)
		for name, r := range bounds {
			if b, ok := view.Find(localized(name)); !ok || b != r {
				t.Fatalf("%s moved from %v to %v", name, r, b)
			}
		}
		img := view.Image()
		for y := 40; y < stage-14; y++ {
			start, end := img.PixOffset(16, y), img.PixOffset(previewCardWidth-16, y)
			if !bytes.Equal(reference[start:end], img.Pix[start:end]) {
				t.Fatalf("image pixels changed at row %d during hover", y)
			}
		}
	}
	// Enter through the toolbar, cross the image, and leave the panel.
	for _, y := range []float32{float32(stage + 20), 85, float32(stage + 37), -1} {
		view.Move(100, y)
		for range 12 {
			checkFrame()
		}
	}
}

func TestPinBatchVisibilityAfterNewPin(t *testing.T) {
	older, other, newest := &pinWindow{}, &pinWindow{}, &pinWindow{}
	m := pinManager{windows: []*pinWindow{older, other}}
	var changed []*pinWindow
	apply := func(p *pinWindow, show bool) {
		if p.hidden == show {
			t.Fatal("window state out of sync")
		}
		changed = append(changed, p)
	}
	m.toggleVisibility(apply)
	if !older.hidden || !other.hidden || len(changed) != 2 {
		t.Fatal("failed to hide existing pins")
	}
	m.windows = append(m.windows, newest)
	if newest.hidden || !m.anyHidden() {
		t.Fatal("new pin must be visible without restoring old ones")
	}
	changed = nil
	m.toggleVisibility(apply)
	if m.anyHidden() || len(changed) != 2 || changed[0] != older || changed[1] != other {
		t.Fatal("show all reordered the visible pin")
	}
}

func TestPinCaptureRestoresOnlyTemporarilyHiddenPins(t *testing.T) {
	var p pinWindow
	if !p.captureVisibilityChanges(true, true) || p.captureVisibilityChanges(true, true) {
		t.Fatal("capture should hide the pin exactly once")
	}
	if !p.captureVisibilityChanges(false, false) || p.captureVisibilityChanges(false, true) {
		t.Fatal("changing preferences mid-capture must not lose or repeat restoration")
	}
	if p.captureVisibilityChanges(true, false) || p.captureVisibilityChanges(false, true) {
		t.Fatal("enabling hiding mid-capture must not reorder visible pins")
	}
	p.hidden = true
	if p.captureVisibilityChanges(true, true) || p.captureVisibilityChanges(false, true) {
		t.Fatal("manually hidden pins must remain hidden")
	}
}

func TestPinShortcutFeedbackAndRerecord(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), settingsPage: settingsScreenshot, permission: true, registered: true}
	a.prefs.PinShortcut = shortcut{Key: 35, Modifiers: modCommand | modShift, Label: "P"}
	a.pins.shortcutRegistered = true
	if a.installPinShortcut(a.prefs.Shortcut) || a.pins.shortcutError == "" {
		t.Fatal("expected a pin shortcut conflict")
	}
	v := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	row, ok := v.Find(localized("Show or Hide Pins"))
	feedback, found := v.Find(a.pins.shortcutError)
	next, visible := v.Find(localized("Hide Pins During Capture"))
	if !ok || !found || !visible || feedback.Y <= row.Y || feedback.Y >= next.Y || feedback.Y+feedback.H > float32(settingsWindowHeight()) {
		t.Fatalf("expected visible inline pin feedback, got %v %v %v", row, feedback, next)
	}
	a.setPinShortcut(a.prefs.PinShortcut)
	if a.pins.shortcutError != "" || !a.pins.shortcutRegistered {
		t.Fatal("same key must keep the active binding")
	}
	if !a.installPinShortcut(shortcut{}) {
		t.Fatal("clearing a shortcut before menu setup failed")
	}
}

func TestPinRecentExportTimeAndBoundedThumbnail(t *testing.T) {
	captured := time.Date(2026, 12, 12, 15, 20, 0, 0, time.Local)
	item := previewItem{created: captured.Add(time.Hour), capturedAt: captured, png: testCopyPNG(0, 1600, 800)}
	path, err := writeTemporaryScreenshot(t.TempDir(), screenshotDragDirectoryPrefix, &item)
	if err != nil || filepath.Base(path) != screenshotFilename(captured) {
		t.Fatalf("original capture time lost: %v %v", path, err)
	}
	data, w, h := decodePinPixels(item.png, 2*previewThumbWidth)
	if w != 2*previewThumbWidth || h != previewThumbWidth || len(data) != w*h*4 {
		t.Fatalf("unexpected thumbnail %dx%d, %d bytes", w, h, len(data))
	}
}

// A correctly sized outer window can still show blurry text if the border
// subtracts two pixels from the image. Check the rendered pixels themselves.
func TestPinActualSizePreservesIndividualPixels(t *testing.T) {
	const width, height = 746, 343
	pixels := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			i := pixels.PixOffset(x, y)
			pixels.Pix[i] = byte(x * 173)
			pixels.Pix[i+1] = byte(y * 181)
			pixels.Pix[i+2] = byte(x + y)
			pixels.Pix[i+3] = 255
		}
	}
	a := snipTick{}
	item := &previewItem{width: width, height: height, pinned: true, bitmap: ui.NewBitmap(pixels)}
	p := &pinWindow{item: item}
	for _, dpi := range []float32{1, 1.25, 1.5, 1.75, 2, 2.5} {
		w, h := int(width/dpi)+16, int(height/dpi)+16+previewToolbarHeight+1
		v := ui.NewTester(func(c *ui.Context) { a.pinViewAtScale(c, p, dpi) }, w, h)
		v.SetScale(dpi)
		v.Move(-1, -1)
		v.Advance(time.Second)
		img := v.Image()
		box, ok := v.Find(localized("Screenshot Thumbnail"))
		if !ok {
			t.Fatalf("missing thumbnail at %v", dpi)
		}
		x0, y0 := int((box.X+1)*dpi+0.5), int((box.Y+1)*dpi+0.5)
		if !pixels.Rect.Add(image.Pt(x0, y0)).In(img.Rect) {
			t.Fatalf("image clipped at %v in %v: %v", dpi, img.Rect, box)
		}
		for y := int(dpi * 42); y < height-16; y++ {
			a := pixels.PixOffset(16, y)
			b := img.PixOffset(x0+16, y0+y)
			length := (width - 32) * 4
			if !bytes.Equal(pixels.Pix[a:a+length], img.Pix[b:b+length]) {
				t.Errorf("actual-size image was resampled at %v× on row %d, frame %v bitmap %v start %d,%d", dpi, y, box, img.Rect, x0, y0)
				break
			}
		}
	}
}
