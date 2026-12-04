//go:build darwin && !ios

package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

func screenshotFilename(capturedAt time.Time) string {
	return capturedAt.Format("SnipTick 2006-01-02 15.04.05") + ".png"
}

func (s *previewStack) save(a *snipTick, item *previewItem) {
	if s.saving != nil || a.capturing || !item.leaveAt.IsZero() || len(item.png) == 0 {
		return
	}
	s.saving = item
	now := time.Now()
	s.updateCountdown(item, now, false)
	s.schedule(a, now)
	a.preview.Invalidate()

	home, _ := os.UserHomeDir()
	directory := filepath.Join(home, "Downloads")
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		directory = home
	}
	options := mygo.SaveDialogOptions{
		Title:             localized("Save Screenshot as PNG"),
		DefaultPath:       filepath.Join(directory, screenshotFilename(item.created)),
		ButtonLabel:       localized("Save"),
		Filters:           []mygo.FileFilter{{Extensions: []string{"png"}}},
		CreateDirectories: true,
	}
	go func() {
		path, err := mygo.Dialog.Save(options)
		if err == nil && path != "" {
			err = writeScreenshotPNG(path, item.png)
		}
		if err != nil {
			log.Printf("save screenshot: %v", err)
		}
		mygo.RunOnMain(func() {
			if a.quitting {
				return
			}
			s.saving = nil
			now := time.Now()
			s.updateCountdown(item, now, false)
			if path != "" || err != nil {
				item.saveFeedbackAt = now
				item.saveFailed = err != nil
			}
			s.schedule(a, now)
			a.preview.Invalidate()
		})
	}()
}

func writeScreenshotPNG(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".sniptick-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	// Replace the selected destination only after the complete PNG is written.
	return os.Rename(file.Name(), path)
}
