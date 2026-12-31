//go:build (darwin && !ios) || windows

package main

import (
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	screenshotDragRetention       = time.Hour
	screenshotDragDirectoryPrefix = "drag-"
)

type screenshotDrag struct {
	directory string
}

func (a *snipTick) enableThumbnailDrag(thumbnail ui.Element, item *previewItem) {
	a.enableImageDrag(thumbnail, func() *previewItem { return item })
}

// Resolve the original only after the drag threshold, never while laying out the grid.
func (a *snipTick) recentDragItem(r *recentCaptureItem) *previewItem {
	if r == nil || r.deleting || a.prefs.DisableImageFileDrag {
		return nil
	}
	data := r.pendingPNG
	if len(data) == 0 && a.recent.store != nil {
		var err error
		data, err = a.recent.store.ReadPNG(r.record)
		if err != nil {
			log.Printf("read original for drag: %v", err)
			return nil
		}
	}
	if len(data) == 0 {
		return nil
	}
	// This transient source has no preview countdown.
	return &previewItem{created: r.record.CapturedAt, png: data, pinned: true, pausedAt: time.Now()}
}

func (a *snipTick) enableImageDrag(thumbnail ui.Element, source func() *previewItem) {
	if a.prefs.DisableImageFileDrag {
		return
	}
	s := &a.previews
	drag := &screenshotDrag{}
	var item *previewItem
	thumbnail.DragDataFrom(func() transfer.Data {
		if a.prefs.DisableImageFileDrag {
			return transfer.Data{}
		}
		original := source()
		now := time.Now()
		if original == nil || !s.beginScreenshotDrag(a, original, now) {
			return transfer.Data{}
		}
		item = original
		root, err := screenshotDragCacheDirectory()
		if err != nil {
			log.Printf("prepare screenshot drag file: %v", err)
		}
		return drag.data(item, root)
	}, transfer.DragOptions{Done: func(result transfer.Result) {
		drag.finish(result)
		if item == nil || s.exporting != item {
			return
		}
		s.exporting = nil
		if !a.quitting {
			now := time.Now()
			s.updateCountdown(item, now, false)
			s.schedule(a, now)
			a.invalidateScreenshotWindows()
		}
	}})
}

func (s *previewStack) beginScreenshotDrag(a *snipTick, item *previewItem, now time.Time) bool {
	if a.prefs.DisableImageFileDrag || !s.canUseScreenshot(a, item) || (item.pausedAt.IsZero() && !now.Before(item.expiresAt())) {
		return false
	}
	s.exporting = item
	a.invalidateScreenshotWindows()
	s.updateCountdown(item, now, false)
	s.schedule(a, now)
	return true
}

func (d *screenshotDrag) data(item *previewItem, root string) transfer.Data {
	png := transfer.Lazy(transfer.PNG, func() ([]byte, error) { return item.png, nil })
	if root == "" {
		return transfer.New(transfer.NewItem(png))
	}
	file := transfer.Lazy(transfer.FileList, func() ([]byte, error) {
		path, err := writeTemporaryScreenshot(root, screenshotDragDirectoryPrefix, item)
		if err != nil {
			return nil, err
		}
		d.directory = filepath.Dir(path)
		fileURL := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
		if filepath.VolumeName(path) != "" {
			fileURL.Path = "/" + fileURL.Path
		}
		return []byte(fileURL.String()), nil
	})
	return transfer.New(transfer.NewItem(png, file))
}

func (d *screenshotDrag) finish(result transfer.Result) {
	if result.Err != nil {
		log.Printf("drag screenshot: %v", result.Err)
	}
	if d.directory == "" {
		return
	}
	if result.Operation == transfer.Copy {
		// A drop target can open the file asynchronously after the session ends.
		now := time.Now()
		if err := os.Chtimes(d.directory, now, now); err != nil {
			log.Printf("refresh screenshot drag cache age: %v", err)
		}
		time.AfterFunc(screenshotDragRetention, func() { removeTemporaryScreenshot(d.directory) })
		return
	}
	go removeTemporaryScreenshot(d.directory)
}

func screenshotDragCacheDirectory() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, appBundleID, "ScreenshotDrags"), nil
}

func pruneScreenshotDragCache() {
	root, err := screenshotDragCacheDirectory()
	if err != nil {
		return
	}
	pruneTemporaryScreenshots(root, screenshotDragDirectoryPrefix, screenshotDragRetention)
}

func writeTemporaryScreenshot(root, prefix string, item *previewItem) (string, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	directory, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", err
	}
	path := filepath.Join(directory, screenshotFilename(item.exportTime()))
	if err := writeScreenshotPNG(path, item.png); err != nil {
		removeTemporaryScreenshot(directory)
		return "", err
	}
	return path, nil
}

func pruneTemporaryScreenshots(root, prefix string, retention time.Duration) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(root, entry.Name())
		remaining := time.Until(info.ModTime().Add(retention))
		if remaining <= 0 {
			removeTemporaryScreenshot(path)
		} else {
			time.AfterFunc(remaining, func() { removeTemporaryScreenshot(path) })
		}
	}
}

func removeTemporaryScreenshot(directory string) {
	if err := os.RemoveAll(directory); err != nil {
		log.Printf("remove temporary screenshot: %v", err)
	}
}
