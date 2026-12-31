//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework NaturalLanguage
#include <stdlib.h>
#include "native.h"
*/
import "C"

import "unsafe"

func detectTranslationLanguage(text string) string {
	input := C.CString(text)
	defer C.free(unsafe.Pointer(input))
	language := C.SNPTranslationLanguage(input)
	if language == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(language))
	return canonicalLanguageKey(C.GoString(language))
}

//export SNPTranslationOutsideClicked
func SNPTranslationOutsideClicked(handle C.uintptr_t) {
	if t := app.translation; t != nil && t.handle() == handle {
		t.dismissUnpinnedTranslationCard()
	}
}

func translationVisibleFrame(displayID uint, anchor translationRect) translationRect {
	var x, y, w, h C.double
	C.SNPGetTranslationScreenVisibleFrame(
		C.uint(displayID),
		C.double(anchor.X), C.double(anchor.Y), C.double(anchor.W), C.double(anchor.H),
		&x, &y, &w, &h,
	)
	return translationRect{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}
}

func windowScreenFrame(handle C.uintptr_t) translationRect {
	var x, y, w, h C.double
	C.SNPGetWindowScreenFrame(handle, &x, &y, &w, &h)
	return translationRect{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}
}

var writeTranslationClipboard = func(text string) clipboardResult {
	cStr := C.CString(text)
	defer C.free(unsafe.Pointer(cStr))
	return C.SNPWriteTranslationText(cStr, C.SNPScreenshotClipboardChangeCount())
}

func detachTranslationWindow(handle nativeHandle) { C.SNPDetachTranslationWindow(handle) }
func configureTranslationWindow(handle nativeHandle) {
	C.SNPConfigureTranslationWindow(handle, previewPadX, previewPadTop, previewPadBottom)
}
func setWindowScreenFrame(handle nativeHandle, f translationRect) {
	C.SNPSetWindowScreenFrame(handle, C.double(f.X), C.double(f.Y), C.double(f.W), C.double(f.H))
}
func translationPointer() (float64, float64) {
	var x, y C.double
	C.SNPTranslationPointer(&x, &y)
	return float64(x), float64(y)
}
