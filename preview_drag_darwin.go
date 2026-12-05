//go:build darwin && !ios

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
	s := &a.previews
	drag := &screenshotDrag{}
	started := false
	thumbnail.DragDataFrom(func() transfer.Data {
		now := time.Now()
		if !s.beginScreenshotDrag(a, item, now) {
			return transfer.Data{}
		}
		started = true
		root, err := screenshotDragCacheDirectory()
		if err != nil {
			log.Printf("prepare screenshot drag file: %v", err)
		}
		return drag.data(item, root)
	}, transfer.DragOptions{Done: func(result transfer.Result) {
		drag.finish(result)
		if !started || s.exporting != item {
			return
		}
		s.exporting = nil
		if !a.quitting {
			now := time.Now()
			s.updateCountdown(item, now, false)
			s.schedule(a, now)
			if a.preview != nil {
				a.preview.Invalidate()
			}
		}
	}})
}

func (s *previewStack) beginScreenshotDrag(a *snipTick, item *previewItem, now time.Time) bool {
	if !s.canUseScreenshot(a, item) || (item.pausedAt.IsZero() && !now.Before(item.expiresAt())) {
		return false
	}
	s.exporting = item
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
		fileURL := url.URL{Scheme: "file", Path: path}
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
	return filepath.Join(cache, "dev.sniptick.mac", "ScreenshotDrags"), nil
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
	path := filepath.Join(directory, screenshotFilename(item.created))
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
