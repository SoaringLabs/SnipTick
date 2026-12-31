//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework CoreML -framework Vision
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"github.com/egoist/mygo/ui"
	"unsafe"
)

func clipboardChangeCount() int64 { return int64(C.SNPScreenshotClipboardChangeCount()) }
func writeRecognizedText(result string, changeCount int64) clipboardResult {
	text := C.CString(result)
	defer C.free(unsafe.Pointer(text))
	return C.SNPWriteRecognizedScreenshotText(text, C.long(changeCount))
}
func openScreenshotAction(handle nativeHandle, path string, share bool, anchor ui.Rect) {
	nativePath := C.CString(path)
	defer C.free(unsafe.Pointer(nativePath))
	if share {
		C.SNPShareScreenshot(nativePath, handle,
			C.double(anchor.X), C.double(anchor.Y), C.double(anchor.W), C.double(anchor.H))
	} else {
		C.SNPOpenScreenshotInPreview(nativePath)
	}
}

//export SNPScreenshotSystemActionFinished
func SNPScreenshotSystemActionFinished(keepFile C.int, failed C.int) {
	app.previews.finishScreenshotSystemAction(&app, keepFile != 0, failed != 0)
}
