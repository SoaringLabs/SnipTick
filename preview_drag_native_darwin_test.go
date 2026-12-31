//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"os"
	"testing"
	"time"
)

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
