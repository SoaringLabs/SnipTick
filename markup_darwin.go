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

type markupTestOutline struct {
	bounds         markupRectangle
	strokeFraction float64
	rgb            uint32
	shape          markupShape
}

func testMarkedPNG(source []byte, rect markupRectangle, strokeFraction float64, rgb uint32, shape markupShape) []byte {
	return testMarkedPNGWithOutlines(source, markupTestOutline{rect, strokeFraction, rgb, shape})
}

func testMarkedPNGWithOutlines(source []byte, outlines ...markupTestOutline) []byte {
	if len(source) == 0 || len(outlines) == 0 {
		return nil
	}
	marks := make([]C.SNPMarkupTestOutline, len(outlines))
	for i, outline := range outlines {
		bounds := outline.bounds
		if bounds.empty() {
			return nil
		}
		marks[i] = C.SNPMarkupTestOutline{
			left: C.double(bounds.left), top: C.double(bounds.top),
			right: C.double(bounds.right), bottom: C.double(bounds.bottom),
			strokeFraction: C.double(outline.strokeFraction), rgb: C.uint32_t(outline.rgb), shape: C.int(outline.shape),
		}
	}
	var size C.int
	data := C.SNPCopyMarkedPNG(unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)),
		unsafe.SliceData(marks), C.size_t(len(marks)), &size)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}
