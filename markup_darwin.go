//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

const (
	previewRectangleStrokeRatio = 0.0125
	previewRectangleRed         = 235
	previewRectangleGreen       = 55
	previewRectangleBlue        = 65
)

type previewRectangle struct {
	left, top, right, bottom float64
}

func (r previewRectangle) empty() bool {
	return !(0 <= r.left && r.left < r.right && r.right <= 1 &&
		0 <= r.top && r.top < r.bottom && r.bottom <= 1)
}

func markedPNG(source []byte, rect previewRectangle) []byte {
	if len(source) == 0 || rect.empty() {
		return nil
	}
	const color = previewRectangleRed<<16 | previewRectangleGreen<<8 | previewRectangleBlue
	var size C.int
	data := C.SNPCopyMarkedPNG(unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)),
		C.double(rect.left), C.double(rect.top), C.double(rect.right), C.double(rect.bottom),
		previewRectangleStrokeRatio, color, &size)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}

func (s *previewStack) copy(a *snipTick, item *previewItem) {
	if item.copying || !item.leaveAt.IsZero() {
		return
	}
	s.copyRequestID++
	requestID := s.copyRequestID
	rect := item.markup
	if rect.empty() {
		s.finishCopy(a, item, writeClipboard(item.png))
		return
	}

	item.copying = true
	item.recopiedAt = time.Time{}
	if a.preview != nil {
		a.preview.Invalidate()
	}
	changeCount := C.SNPClipboardChangeCount()
	source := item.png
	go func() {
		png := markedPNG(source, rect)
		mygo.RunOnMain(func() {
			item.copying = false
			if a.quitting || !item.leaveAt.IsZero() {
				return
			}
			if a.capturing || requestID != s.copyRequestID || item.markup != rect {
				if a.preview != nil {
					a.preview.Invalidate()
				}
				return
			}
			copied := len(png) > 0 && C.SNPWriteClipboardIfUnchanged(
				unsafe.Pointer(unsafe.SliceData(png)), C.int(len(png)), changeCount) != 0
			s.finishCopy(a, item, copied)
		})
	}()
}

func (s *previewStack) finishCopy(a *snipTick, item *previewItem, copied bool) {
	now := time.Now()
	item.copied = copied
	item.recopiedAt = time.Time{}
	if copied {
		item.recopiedAt = now
	}
	if a.preview != nil {
		a.preview.Invalidate()
	}
	s.schedule(a, now)
}
