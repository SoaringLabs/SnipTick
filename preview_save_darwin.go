//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework UniformTypeIdentifiers
#include <stdint.h>
#include <stdlib.h>

void SNPShowScreenshotSavePanel(uintptr_t parent, const char *folder, const char *name,
                                const char *title, const char *prompt, const char *formatLabel, uintptr_t completion);
int SNPEncodeScreenshotExport(const void *png, size_t size, const char *path, const char *type);
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

const webPContentType = "org.webmproject.webp"

func screenshotFilename(capturedAt time.Time) string {
	return screenshotExportFilename(capturedAt, screenshotFormatPNG)
}

func screenshotExportFilename(capturedAt time.Time, format string) string {
	ext := ".png"
	switch format {
	case screenshotFormatJPEG:
		ext = ".jpeg"
	case screenshotFormatTIFF:
		ext = ".tiff"
	case screenshotFormatWebP:
		ext = ".webp"
	}
	return capturedAt.Format("SnipTick 2006-01-02 15.04.05") + ext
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

type screenshotSaveResult struct {
	path string
	err  error
}

//export SNPScreenshotSavePanelFinished
func SNPScreenshotSavePanelFinished(completion C.uintptr_t, path *C.char, failed C.int) {
	result := screenshotSaveResult{path: C.GoString(path)}
	if failed != 0 {
		result.err = errors.New("could not open screenshot save panel")
	}
	cgo.Handle(completion).Value().(chan screenshotSaveResult) <- result
}

func saveScreenshot(configuredFolder, format string, capturedAt time.Time, parent *mygo.Window, png []byte) (string, error) {
	folder := C.CString(screenshotSaveFolder(configuredFolder))
	name := C.CString(screenshotExportFilename(capturedAt, format))
	defer C.free(unsafe.Pointer(folder))
	defer C.free(unsafe.Pointer(name))
	resultCh := make(chan screenshotSaveResult, 1)
	completion := cgo.NewHandle(resultCh)
	defer completion.Delete()
	presented := false
	mygo.RunOnMain(func() {
		title := C.CString(localized("Save Screenshot"))
		prompt := C.CString(localized("Save"))
		formatLabel := C.CString(localized("Format:"))
		defer C.free(unsafe.Pointer(title))
		defer C.free(unsafe.Pointer(prompt))
		defer C.free(unsafe.Pointer(formatLabel))
		var handle C.uintptr_t
		if parent != nil {
			handle = C.uintptr_t(parent.NativeHandle())
		}
		presented = true
		C.SNPShowScreenshotSavePanel(handle, folder, name, title, prompt, formatLabel, C.uintptr_t(completion))
	})
	if !presented {
		return "", nil
	}
	result := <-resultCh
	if result.err != nil || result.path == "" {
		return result.path, result.err
	}
	return result.path, writeScreenshotExport(result.path, png)
}

func (s *previewStack) save(a *snipTick, item *previewItem) {
	if s.saving != nil || a.recent.savingID != "" || a.capturing || !item.leaveAt.IsZero() || len(item.png) == 0 {
		return
	}
	s.saving = item
	now := time.Now()
	s.updateCountdown(item, now, false)
	s.schedule(a, now)
	a.invalidateScreenshotWindows()

	configured := a.prefs.ScreenshotSaveFolder
	format := a.prefs.ScreenshotSaveFormat
	capturedAt := item.exportTime()
	go func() {
		path, err := saveScreenshot(configured, format, capturedAt, nil, item.png)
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
			a.invalidateScreenshotWindows()
		})
	}()
}

func writeScreenshotPNG(path string, data []byte) error {
	return writeScreenshotFile(path, data, "")
}

func writeScreenshotExport(path string, png []byte) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return writeScreenshotPNG(path, png)
	case ".jpg", ".jpeg":
		return writeScreenshotFile(path, png, "public.jpeg")
	case ".tif", ".tiff":
		return writeScreenshotFile(path, png, "public.tiff")
	case ".webp":
		return writeScreenshotFile(path, png, webPContentType)
	default:
		return fmt.Errorf("unsupported screenshot extension %q", filepath.Ext(path))
	}
}

func writeScreenshotFile(path string, png []byte, contentType string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".sniptick-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	var writeErr error
	switch contentType {
	case "":
		_, writeErr = file.Write(png)
	case webPContentType:
		writeErr = encodeScreenshotWebP(file, png)
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if contentType != "" && contentType != webPContentType {
		tempPath := C.CString(file.Name())
		imageType := C.CString(contentType)
		defer C.free(unsafe.Pointer(tempPath))
		defer C.free(unsafe.Pointer(imageType))
		if C.SNPEncodeScreenshotExport(unsafe.Pointer(unsafe.SliceData(png)), C.size_t(len(png)), tempPath, imageType) == 0 {
			return fmt.Errorf("could not encode screenshot as %s", contentType)
		}
	}
	// Replace the selected destination only after the complete image is written.
	return os.Rename(file.Name(), path)
}
