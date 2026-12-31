//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import "unsafe"

// AppKit fades the complete panel, including its shadow.
func nativePinOpacity(nativeHandle) float32     { return 1 }
func nativePinActualScale(nativeHandle) float32 { return 0 }

func decodePinPixels(data []byte, size int) ([]byte, int, int) {
	var w, h C.int
	ptr := C.SNPPinPixels(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.int(size), &w, &h)
	if ptr == nil {
		return nil, 0, 0
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, w*h*4), int(w), int(h)
}

// Decode only the pixels needed at the current zoom. Do not keep a decoded original per pin.

func playPinAudio(data []byte, pinned bool) {
	C.SNPPlayPinSound(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.bool(pinned))
}
func setPinVisible(handle nativeHandle, show, immediate bool) {
	C.SNPSetPinVisible(handle, C.bool(show), C.bool(immediate))
}
func interruptPinGestures()         { C.SNPInterruptPinGestures() }
func detachPin(handle nativeHandle) { C.SNPDetachPin(handle) }
func resetPin(handle nativeHandle)  { C.SNPResetPin(handle) }
func registerPinShortcut(s shortcut) bool {
	return C.SNPSetPinShortcut(C.uint(s.Key), C.uint(s.Modifiers)) == 0
}
func attachNativePin(handle nativeHandle, display uint, position previewPosition, sourceY int, sourceWindow nativeHandle, w, height, h int) {
	C.SNPAttachPin(handle, C.uint(display), position.native(), C.int(sourceY), sourceWindow, C.int(w), C.int(height), C.int(h))
}
func closeNativePin(handle nativeHandle) { C.SNPClosePin(handle) }
func returnNativePin(handle nativeHandle, display uint, position previewPosition) {
	C.SNPReturnPin(handle, C.uint(display), position.native())
}

//export SNPPinReturned
func SNPPinReturned(handle C.uintptr_t) { pinReturned(handle) }

//export SNPTogglePins
func SNPTogglePins() { app.togglePins() }
