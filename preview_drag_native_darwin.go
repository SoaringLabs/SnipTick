//go:build darwin && !ios

package main

// #include <stdbool.h>
import "C"

import (
	"github.com/egoist/mygo/transfer"
	"log"
	"path/filepath"
	"time"
)

//export SNPImageDragEnabled
func SNPImageDragEnabled() C.bool { return C.bool(!app.prefs.DisableImageFileDrag) }

// The native viewers use the same short-lived export directory as MyGo.
// Keep the drag alive even if the panel resigns key during the drop.
var viewerDrag *screenshotDrag

//export SNPBeginViewerDrag
func SNPBeginViewerDrag(recent C.int) *C.char {
	s := &app.previews
	if app.quitting || app.capturing || app.prefs.DisableImageFileDrag || s.exporting != nil {
		return nil
	}
	item := s.viewing
	if recent != 0 {
		r := &app.recent
		idx := r.indexByID(r.viewingID)
		if idx < 0 {
			return nil
		}
		item = app.recentDragItem(r.items[idx])
	}
	if item == nil || len(item.png) == 0 {
		return nil
	}
	root, err := screenshotDragCacheDirectory()
	if err != nil {
		return nil
	}
	path, err := writeTemporaryScreenshot(root, screenshotDragDirectoryPrefix, item)
	if err != nil {
		log.Printf("stage viewer drag: %v", err)
		return nil
	}
	viewerDrag = &screenshotDrag{directory: filepath.Dir(path)}
	s.exporting = item
	app.invalidateScreenshotWindows()
	return C.CString(path)
}

//export SNPFinishViewerDrag
func SNPFinishViewerDrag(copied C.int) {
	if viewerDrag == nil {
		return
	}
	result := transfer.Result{}
	if copied != 0 {
		result.Operation = transfer.Copy
	}
	viewerDrag.finish(result)
	viewerDrag = nil
	s := &app.previews
	item := s.exporting
	s.exporting = nil
	app.invalidateScreenshotWindows()
	if !app.quitting && item != nil {
		now := time.Now()
		s.updateCountdown(item, now, false)
		s.schedule(&app, now)
	}
}
