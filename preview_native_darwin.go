//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import "unsafe"

func (p previewPosition) native() C.SNPPreviewPosition {
	switch p.normalized() {
	case previewPositionBottomLeft:
		return C.SNPPreviewPositionBottomLeft
	case previewPositionTopRight:
		return C.SNPPreviewPositionTopRight
	case previewPositionTopLeft:
		return C.SNPPreviewPositionTopLeft
	default:
		return C.SNPPreviewPositionBottomRight
	}
}

func previewHeightLimit(display uint) int {
	return int(C.SNPPreviewHeightLimit(C.uint(display), previewMaxHeight))
}
func placePreview(handle nativeHandle, display uint, height int, pos previewPosition) {
	C.SNPPlacePreview(handle, C.uint(display), previewWidth, C.int(height), pos.native())
}
func windowDisplay(handle nativeHandle) uint { return uint(C.SNPWindowDisplayID(handle)) }
func showLargePreview(data []byte, display uint) bool {
	return C.SNPShowLargePreview(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.uint(display)) != 0
}
func hideLargePreview() { C.SNPHideLargePreview() }

//export SNPLargePreviewClosed
func SNPLargePreviewClosed() { largePreviewClosed() }
