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
