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

func isScreenshotSaveFolder(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func screenshotSaveFolder(configured string) string {
	if isScreenshotSaveFolder(configured) {
		return configured
	}
	home, _ := os.UserHomeDir()
	if downloads := filepath.Join(home, "Downloads"); isScreenshotSaveFolder(downloads) {
		return downloads
	}
	return home
}

func (a *snipTick) chooseScreenshotSaveFolder() {
	if a.choosingSaveFolder {
		return
	}
	a.choosingSaveFolder = true
	a.settings.Invalidate()
	configured := a.prefs.ScreenshotSaveFolder
	options := mygo.OpenDialogOptions{
		Parent:            a.settings,
		Title:             localized("Default Save Folder"),
		ButtonLabel:       localized("Choose"),
		Directory:         true,
		CreateDirectories: true,
	}
	go func() {
		options.DefaultPath = screenshotSaveFolder(configured)
		paths, err := mygo.Dialog.Open(options)
		mygo.RunOnMain(func() {
			a.choosingSaveFolder = false
			if a.quitting {
				return
			}
			if err != nil {
				log.Printf("choose screenshot save folder: %v", err)
				a.status = localized("Couldn’t choose a save folder. Try again.")
			} else if len(paths) > 0 {
				a.setScreenshotSaveFolder(paths[0])
				return
			}
			a.settings.Invalidate()
		})
	}()
}

func (a *snipTick) setScreenshotSaveFolder(folder string) {
	a.prefs.ScreenshotSaveFolder = folder
	a.status = ""
	a.savePreferences()
}

func saveScreenshotDialogOptions(configured string, capturedAt time.Time, parent *mygo.Window) mygo.SaveDialogOptions {
	return mygo.SaveDialogOptions{
		Parent:            parent,
		Title:             localized("Save Screenshot as PNG"),
		ButtonLabel:       localized("Save"),
		DefaultPath:       filepath.Join(screenshotSaveFolder(configured), screenshotFilename(capturedAt)),
		Filters:           []mygo.FileFilter{{Extensions: []string{"png"}}},
		CreateDirectories: true,
	}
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

	configured := a.prefs.ScreenshotSaveFolder
	capturedAt := item.created
	go func() {
		options := saveScreenshotDialogOptions(configured, capturedAt, nil)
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
