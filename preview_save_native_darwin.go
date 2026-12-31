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
	"github.com/egoist/mygo"
	"runtime/cgo"
	"time"
	"unsafe"
)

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

func encodeNativeScreenshot(path string, png []byte, contentType string) error {
	tempPath := C.CString(path)
	imageType := C.CString(contentType)
	defer C.free(unsafe.Pointer(tempPath))
	defer C.free(unsafe.Pointer(imageType))
	if C.SNPEncodeScreenshotExport(unsafe.Pointer(unsafe.SliceData(png)), C.size_t(len(png)), tempPath, imageType) == 0 {
		return fmt.Errorf("could not encode screenshot as %s", contentType)
	}
	return nil
}

func openScreenshotFolder(options mygo.OpenDialogOptions) ([]string, error) {
	return mygo.Dialog.Open(options)
}
