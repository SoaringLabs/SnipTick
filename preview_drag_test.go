//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestScreenshotDragOffersOriginalPNGAndFile(t *testing.T) {
	item := &previewItem{created: time.Now(), png: testCopyPNG(0, 83, 61)}
	drag := &screenshotDrag{}
	root := filepath.Join(t.TempDir(), "Screenshot Drags")
	data := drag.data(item, root).Snapshot()
	if len(data.Items()) != 1 {
		t.Fatal("image and file must be representations of one drag item")
	}
	png, err := data.Read(transfer.PNG)
	if err != nil || !bytes.Equal(png, item.png) {
		t.Fatalf("PNG representation did not preserve the original bytes: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("a PNG-only destination should not cause the file to be written: %v", err)
	}
	paths, err := data.Files()
	if err != nil || len(paths) != 1 {
		t.Fatalf("file representation = %v, %v", paths, err)
	}
	if filepath.Base(paths[0]) != screenshotFilename(item.created) || filepath.Dir(paths[0]) != drag.directory {
		t.Fatalf("unexpected staged path %q", paths[0])
	}
	drag.finish(transfer.Result{Operation: transfer.Copy})
	saved, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Equal(saved, item.png) {
		t.Fatalf("a successful drop must retain the original file for asynchronous readers: %v", err)
	}
}

func TestThumbnailDragKeepsCardOpenUntilCancel(t *testing.T) {
	now := time.Now()
	item := &previewItem{
		id: 1, created: now.Add(-time.Second), png: testCopyPNG(0, 83, 61),
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 120))),
	}
	height := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: height}}
	view := ui.NewTesterWith(a.previewView, previewWidth, height, ui.TesterOptions{Now: now})
	thumb, ok := view.Find(localized("Screenshot Thumbnail"))
	if !ok {
		t.Fatal("missing thumbnail")
	}
	x, y := thumb.X+thumb.W/2, thumb.Y+thumb.H/2
	view.Press(x, y)
	view.Move(x+120, y)
	if a.previews.exporting != item || item.dragging || item.dragOffset.X != 0 {
		t.Fatal("dragging the thumbnail to the right must start an export without swiping the card")
	}
	view.Move(-10, -10)
	view.Advance(previewLifetime + time.Second)
	a.previews.advance(&a, view.Now())
	if item.pausedAt.IsZero() || !item.leaveAt.IsZero() {
		t.Fatal("card expired while dragging outside the preview")
	}
	view.Key(0, ui.KeyEscape)
	view.Release(-10, -10)
	if a.previews.exporting != nil || !item.leaveAt.IsZero() || !item.pausedAt.IsZero() {
		t.Fatal("cancel must keep the card open and resume its countdown")
	}
}

func TestThumbnailDragExportWorksOnLeftAndTopCorners(t *testing.T) {
	for _, corner := range []previewPosition{previewPositionTopLeft, previewPositionBottomLeft, previewPositionTopRight} {
		t.Run(string(corner), func(t *testing.T) {
			now := time.Now()
			item := &previewItem{
				id: 1, created: now.Add(-time.Second), png: testCopyPNG(0, 83, 61),
				bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 120))),
			}
			height := testPreviewHeight(item)
			a := snipTick{
				prefs:    preferences{PreviewPosition: corner},
				previews: previewStack{items: []*previewItem{item}, height: height, position: corner},
			}
			view := ui.NewTesterWith(a.previewView, previewWidth, height, ui.TesterOptions{Now: now})
			thumb, ok := view.Find(localized("Screenshot Thumbnail"))
			if !ok {
				t.Fatal("missing thumbnail")
			}
			x, y := thumb.X+thumb.W/2, thumb.Y+thumb.H/2
			dx := corner.outwardSign() * 120
			view.Press(x, y)
			view.Move(x+dx, y)
			if a.previews.exporting != item || item.dragging || item.dragOffset.X != 0 {
				t.Fatalf("corner %s: dragging thumbnail outward must start export without swiping card", corner)
			}
			view.Key(0, ui.KeyEscape)
			view.Release(x+dx, y)
			if a.previews.exporting != nil || !item.leaveAt.IsZero() {
				t.Fatalf("corner %s: cancel must keep card open", corner)
			}
		})
	}
}

func TestGlobalImageFileDragSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	prefs, err := loadPreferences(path)
	if err != nil || prefs.DisableImageFileDrag {
		t.Fatalf("old preferences should allow drag: %v", err)
	}
	a := snipTick{prefs: prefs, prefsPath: path, settingsPage: settingsScreenshot, permission: true, registered: true}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	for _, disabled := range []bool{true, false} {
		sw, ok := view.AccessByRole(ui.RoleSwitch, localized("Allow Dragging Images as Files"))
		if !ok || sw.Disabled || sw.Offscreen || sw.Checked != disabled {
			t.Fatalf("unexpected drag switch %+v", sw)
		}
		x, y := sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2
		view.Press(x, y)
		view.Release(x, y)
		view.Advance(time.Second)
		saved, err := loadPreferences(path)
		if err != nil || saved.DisableImageFileDrag != disabled || a.prefs.DisableImageFileDrag != disabled {
			t.Fatalf("disabled=%v: saved %v live %v err %v", disabled, saved.DisableImageFileDrag, a.prefs.DisableImageFileDrag, err)
		}
	}
}

func TestDisabledImageFileDragRestoresThumbnailSwipe(t *testing.T) {
	now := time.Now()
	item := &previewItem{id: 1, created: now.Add(-time.Second), png: testCopyPNG(0, 83, 61), bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 120)))}
	h := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: h}}
	v := ui.NewTesterWith(a.previewView, previewWidth, h, ui.TesterOptions{Now: now})
	a.prefs.DisableImageFileDrag = true
	v.Frame()
	if node, ok := v.AccessByRole(ui.RoleButton, localized("Open Large Screenshot Preview")); !ok || node.Disabled || node.Offscreen {
		t.Fatal("disabled file drag must preserve the accessible preview button")
	}
	thumb, _ := v.Find(localized("Screenshot Thumbnail"))
	x, y := thumb.X+thumb.W/2, thumb.Y+thumb.H/2
	v.Press(x, y)
	v.Advance(60 * time.Millisecond)
	v.Move(x+125, y)
	v.Advance(120 * time.Millisecond)
	v.Release(x+125, y)
	if a.previews.exporting != nil || !item.swipedOut {
		t.Fatalf("thumbnail did not swipe: exporting=%v swiped=%v", a.previews.exporting != nil, item.swipedOut)
	}
}

func TestRecentGridOriginalFileDrag(t *testing.T) {
	now := time.Now()
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 1)
	r := a.recent.items[0]
	a.recent.selectedID = r.record.ID
	v := ui.NewTesterWith(a.settingsView, 940, settingsWindowHeight(), ui.TesterOptions{Now: now})
	for _, disabled := range []bool{false, true, false} {
		a.prefs.DisableImageFileDrag = disabled
		v.Frame()
		var tile ui.Rect
		for _, info := range v.AccessAll() {
			if info.Role == ui.RoleOption {
				tile = info.Bounds
				break
			}
		}
		if tile.W == 0 {
			t.Fatal("missing recent tile")
		}
		x, y := tile.X+tile.W/2, tile.Y+tile.H/3
		v.Press(x, y)
		v.Move(x+65, y)
		item := a.previews.exporting
		if disabled && item != nil {
			t.Fatal("disabled tile exported image")
		}
		if !disabled && (item == nil || !bytes.Equal(item.png, r.pendingPNG) || !item.created.Equal(r.record.CapturedAt)) {
			t.Fatal("recent drag failed to use original screenshot")
		}
		v.Key(0, ui.KeyEscape)
		v.Release(x+65, y)
		if a.previews.exporting != nil {
			t.Fatal("drag left pending")
		}
	}
}

func TestViewerOriginalFileDragAndPan(t *testing.T) {
	item := &previewItem{created: time.Now(), png: testCopyPNG(0, 143, 72)}
	path, err := writeTemporaryScreenshot(t.TempDir(), screenshotDragDirectoryPrefix, item)
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	runOnMainThread(func() { ok = testViewerFileDrag(path, item.png) })
	if !ok {
		t.Fatal("viewer must export file URL + original PNG, preserve pan and respect disabled setting")
	}
}

func TestPinFileDragSwitchAppliesToOpenPin(t *testing.T) {
	now := time.Now()
	a := snipTick{}
	item := &previewItem{created: now, pausedAt: now, pinned: true, png: testCopyPNG(0, 120, 60), width: 120, height: 60, bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 60)))}
	pin := &pinWindow{item: item}
	v := ui.NewTester(func(c *ui.Context) { a.pinView(c, pin) }, previewCardWidth, item.stageHeight()+previewToolbarHeight+1)
	for _, disabled := range []bool{false, true, false} {
		a.prefs.DisableImageFileDrag = disabled
		v.Frame()
		v.Press(120, 70)
		v.Move(180, 70)
		if (a.previews.exporting == item) == disabled {
			t.Fatalf("drag state wrong when disabled=%v", disabled)
		}
		v.Key(0, ui.KeyEscape)
		v.Release(180, 70)
		if a.previews.exporting != nil || !item.pinned {
			t.Fatal("pin state changed after drag")
		}
	}
}

func TestViewerDragCancelAndReopen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	previous, disabled := app.previews.viewing, app.prefs.DisableImageFileDrag
	defer func() {
		SNPFinishViewerDrag(0)
		app.previews.viewing, app.prefs.DisableImageFileDrag = previous, disabled
	}()
	item := &previewItem{created: time.Now(), pinned: true, png: testCopyPNG(0, 177, 81)}
	app.previews.viewing = item
	app.prefs.DisableImageFileDrag = true
	if testBeginViewerDrag() != "" {
		t.Fatal("disabled viewer created an export")
	}
	app.prefs.DisableImageFileDrag = false
	for _, copied := range []bool{false, true} {
		path := testBeginViewerDrag()
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, item.png) || app.previews.exporting != item || testBeginViewerDrag() != "" {
			t.Fatalf("unexpected active viewer drag %q: %v", path, err)
		}
		if copied {
			SNPFinishViewerDrag(1)
			SNPLargePreviewClosed()
			if !app.previews.canUseScreenshot(&app, item) {
				t.Fatal("actions blocked after successful drag")
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal("target cannot read staged file", err)
			}
		} else {
			SNPFinishViewerDrag(0)
			if app.previews.viewing != item {
				t.Fatal("cancel closed viewer")
			}
			deadline := time.Now().Add(2 * time.Second)
			for {
				if _, err := os.Stat(path); os.IsNotExist(err) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("cancelled drag file still exists")
				}
				time.Sleep(time.Millisecond)
			}
		}
		if viewerDrag != nil || app.previews.exporting != nil {
			t.Fatal("viewer drag still active")
		}
	}
}
