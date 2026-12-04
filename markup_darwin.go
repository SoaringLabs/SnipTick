//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import "unsafe"

const (
	markupRectangleRed   = 235
	markupRectangleGreen = 55
	markupRectangleBlue  = 65
)

type markupRectangle struct {
	left, top, right, bottom float64
}

type markupShape int

const (
	markupShapeRectangle markupShape = iota
	markupShapeEllipse
)

func (r markupRectangle) empty() bool {
	return !(0 <= r.left && r.left < r.right && r.right <= 1 &&
		0 <= r.top && r.top < r.bottom && r.bottom <= 1)
}

func testMarkedPNG(source []byte, rect markupRectangle, strokeFraction float64, rgb uint32, shape markupShape) []byte {
	if len(source) == 0 || rect.empty() {
		return nil
	}
	var size C.int
	data := C.SNPCopyMarkedPNG(unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)),
		C.double(rect.left), C.double(rect.top), C.double(rect.right), C.double(rect.bottom),
		C.double(strokeFraction), C.uint32_t(rgb), C.int(shape), &size)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}
