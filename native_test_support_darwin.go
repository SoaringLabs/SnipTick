//go:build darwin && !ios && !sniptick_release

package main

/*
#cgo CFLAGS: -DSNP_ENABLE_TEST_SUPPORT=1
#include <stdlib.h>
#include "native.h"
#include "scroll_capture.h"
#include "redaction.h"
int SNPTestScrollMarkupEditor(char *errBuf, size_t errBufSize);
*/
import "C"

import (
	"image"
	"time"
	"unsafe"
)

type windowCatalogTestWindow struct {
	id         uint32
	layer      int
	ownProcess bool
}

func testFrontWindow(windows []windowCatalogTestWindow, settingsID uint32) uint32 {
	native := make([]C.SNPWindowCatalogTestWindow, len(windows))
	for i, window := range windows {
		native[i].windowID = C.uint32_t(window.id)
		native[i].layer = C.int(window.layer)
		native[i].ownProcess = C.bool(window.ownProcess)
	}
	return uint32(C.SNPTestFrontWindow(unsafe.SliceData(native), C.size_t(len(native)), C.uint32_t(settingsID)))
}

type modifierTapEvent struct {
	elapsed     time.Duration
	key         uint16
	flags       uint64
	interrupted bool
}

func testModifierTapEvents(events []modifierTapEvent) []uint32 {
	native := make([]C.SNPModifierTapTestEvent, len(events))
	for i, event := range events {
		native[i].timestamp = C.uint64_t(event.elapsed.Nanoseconds())
		native[i].key = C.ushort(event.key)
		native[i].flags = C.uint64_t(event.flags)
		native[i].interrupted = C.bool(event.interrupted)
	}
	C.SNPTestModifierTapEvents(unsafe.SliceData(native), C.size_t(len(native)))
	var matches []uint32
	for _, event := range native {
		if event.matchedModifier != 0 {
			matches = append(matches, uint32(event.matchedModifier))
		}
	}
	return matches
}

func testInputAgeInterruptsModifierTap(startedAt, now, inputAge time.Duration) bool {
	return bool(C.SNPTestInputAgeInterruptsModifierTap(C.uint64_t(startedAt.Nanoseconds()),
		C.double(now.Seconds()), C.double(inputAge.Seconds())))
}

func testCopyPNG(kind, width, height int) []byte {
	var n C.size_t
	ptr := C.SNPCopyTestPNG(C.int(kind), C.int(width), C.int(height), &n)
	if ptr == nil || n == 0 {
		return nil
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(n))
}

func testCopyThumbnailRGBA(width, height int) ([]byte, int, int) {
	var tw, th C.int
	var n C.size_t
	ptr := C.SNPCopyTestThumbnailRGBA(C.int(width), C.int(height), &tw, &th, &n)
	if ptr == nil || n == 0 {
		return nil, 0, 0
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(n)), int(tw), int(th)
}

func testVerifyImageIODecodesPNG(data []byte, wantWidth, wantHeight int) bool {
	if len(data) == 0 {
		return false
	}
	return C.SNPVerifyImageIODecodesPNG(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.int(wantWidth), C.int(wantHeight)) != 0
}

type customPNGSpec struct {
	pixels               []byte
	width                int
	height               int
	bytesPerRow          int
	bitmapInfo           uint32
	colorSpaceKind       int
	cropX                int
	cropY                int
	cropW                int
	cropH                int
	allowImageIOFallback bool
}

func testCopyCustomPNG(spec customPNGSpec) []byte {
	if len(spec.pixels) == 0 {
		return nil
	}
	var n C.size_t
	ptr := C.SNPCopyCustomTestPNG(
		unsafe.Pointer(unsafe.SliceData(spec.pixels)),
		C.size_t(len(spec.pixels)),
		C.int(spec.width),
		C.int(spec.height),
		C.int(spec.bytesPerRow),
		C.uint32_t(spec.bitmapInfo),
		C.int(spec.colorSpaceKind),
		C.int(spec.cropX),
		C.int(spec.cropY),
		C.int(spec.cropW),
		C.int(spec.cropH),
		C.bool(spec.allowImageIOFallback),
		&n,
	)
	if ptr == nil || n == 0 {
		return nil
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(n))
}

type pngEncodeBenchResult struct {
	PrePhysBytes              uint64 `json:"pre_phys_bytes"`
	PeakPhysBytes             uint64 `json:"peak_phys_bytes"`
	PostPhysBytes             uint64 `json:"post_phys_bytes"`
	MallocMaxInUseBytes       uint64 `json:"malloc_max_in_use_bytes"`
	MallocAllocatedAfterBytes uint64 `json:"malloc_allocated_after_bytes"`
	MallocInUseAfterBytes     uint64 `json:"malloc_in_use_after_bytes"`
	TotalNanos                uint64 `json:"total_nanos"`
	MinIterNanos              uint64 `json:"min_iter_nanos"`
	MaxIterNanos              uint64 `json:"max_iter_nanos"`
	PNGBytes                  uint64 `json:"png_bytes"`
	Verified                  bool   `json:"verified"`
}

func testBenchmarkPNGEncode(pattern, width, height, iterations int, withMarkupRect bool) (pngEncodeBenchResult, bool) {
	var raw C.SNPPNGBenchmarkResult
	ok := bool(C.SNPBenchmarkPNGEncode(C.int(pattern), C.int(width), C.int(height), C.int(iterations), C.bool(withMarkupRect), &raw))
	if !ok {
		return pngEncodeBenchResult{}, false
	}
	return pngEncodeBenchResult{
		PrePhysBytes:              uint64(raw.prePhysBytes),
		PeakPhysBytes:             uint64(raw.peakPhysBytes),
		PostPhysBytes:             uint64(raw.postPhysBytes),
		MallocMaxInUseBytes:       uint64(raw.mallocMaxInUseBytes),
		MallocAllocatedAfterBytes: uint64(raw.mallocAllocatedAfterBytes),
		MallocInUseAfterBytes:     uint64(raw.mallocInUseAfterBytes),
		TotalNanos:                uint64(raw.totalNanos),
		MinIterNanos:              uint64(raw.minIterNanos),
		MaxIterNanos:              uint64(raw.maxIterNanos),
		PNGBytes:                  uint64(raw.pngBytes),
		Verified:                  bool(raw.verified),
	}, true
}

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
	markupShapeLine
	markupShapeArrow
	markupShapeDoubleArrow
	markupShapePen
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

type redactionTestStyle int

const (
	redactionTestStyleMosaic redactionTestStyle = 0
	redactionTestStyleSolid  redactionTestStyle = 1
)

type redactionTestMark struct {
	bounds normalizedRect
	style  redactionTestStyle
}

func testComposedPNG(source []byte, outlines []markupTestOutline, redactions []redactionTestMark) []byte {
	if len(source) == 0 {
		return nil
	}
	var cOutlines *C.SNPMarkupTestOutline
	if len(outlines) > 0 {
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
		cOutlines = unsafe.SliceData(marks)
	}
	var cRedactions *C.SNPRedactionTestMark
	if len(redactions) > 0 {
		rmarks := make([]C.SNPRedactionTestMark, len(redactions))
		for i, rm := range redactions {
			rmarks[i] = C.SNPRedactionTestMark{
				left: C.double(rm.bounds.Left), top: C.double(rm.bounds.Top),
				right: C.double(rm.bounds.Right), bottom: C.double(rm.bounds.Bottom),
				style: C.int(rm.style),
			}
		}
		cRedactions = unsafe.SliceData(rmarks)
	}
	var size C.int
	data := C.SNPCopyComposedPNG(
		unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)),
		cOutlines, C.size_t(len(outlines)),
		cRedactions, C.size_t(len(redactions)),
		&size,
	)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}

func testLocalRedactionRectsFromPNG(source []byte) ([]normalizedRect, bool) {
	if len(source) == 0 {
		return nil, false
	}
	var count C.size_t
	var failed C.bool
	ptr := C.SNPCopyLocalRedactionRectsFromPNG(unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)), &count, &failed)
	if ptr != nil {
		defer C.free(ptr)
	}
	if bool(failed) {
		return nil, false
	}
	if ptr == nil || count == 0 {
		return nil, true
	}
	raw := unsafe.Slice((*C.SNPRedactionRect)(ptr), int(count))
	out := make([]normalizedRect, len(raw))
	for i, r := range raw {
		out[i] = normalizedRect{
			Left:   float64(r.left),
			Top:    float64(r.top),
			Right:  float64(r.right),
			Bottom: float64(r.bottom),
		}
	}
	return out, true
}

func testCloudPNGFromPNG(source []byte) []byte {
	if len(source) == 0 {
		return nil
	}
	var size C.size_t
	ptr := C.SNPCopyTestCloudPNGFromPNG(unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)), &size)
	if ptr == nil || size == 0 {
		return nil
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(size))
}

type markupTestText struct {
	text       string
	fontFamily string
	originX    float64
	originY    float64
	fontSize   float64
	rgb        uint32
}

func testComposedPNGWithText(source []byte, imageShortSide float64, outlines []markupTestOutline, redactions []redactionTestMark, texts []markupTestText) []byte {
	if len(source) == 0 {
		return nil
	}
	var cOutlines *C.SNPMarkupTestOutline
	if len(outlines) > 0 {
		marks := make([]C.SNPMarkupTestOutline, len(outlines))
		for i, outline := range outlines {
			bounds := outline.bounds
			if outline.shape < markupShapeLine && bounds.empty() {
				return nil
			}
			marks[i] = C.SNPMarkupTestOutline{
				left: C.double(bounds.left), top: C.double(bounds.top),
				right: C.double(bounds.right), bottom: C.double(bounds.bottom),
				strokeFraction: C.double(outline.strokeFraction), rgb: C.uint32_t(outline.rgb), shape: C.int(outline.shape),
			}
		}
		cOutlines = unsafe.SliceData(marks)
	}
	var cRedactions *C.SNPRedactionTestMark
	if len(redactions) > 0 {
		rmarks := make([]C.SNPRedactionTestMark, len(redactions))
		for i, rm := range redactions {
			rmarks[i] = C.SNPRedactionTestMark{
				left: C.double(rm.bounds.Left), top: C.double(rm.bounds.Top),
				right: C.double(rm.bounds.Right), bottom: C.double(rm.bounds.Bottom),
				style: C.int(rm.style),
			}
		}
		cRedactions = unsafe.SliceData(rmarks)
	}
	var cTexts *C.SNPMarkupTestText
	var cStrings []*C.char
	if len(texts) > 0 {
		tmarks := make([]C.SNPMarkupTestText, len(texts))
		for i, tm := range texts {
			cText := C.CString(tm.text)
			cFamily := C.CString(tm.fontFamily)
			cStrings = append(cStrings, cText, cFamily)
			tmarks[i] = C.SNPMarkupTestText{
				text:       cText,
				fontFamily: cFamily,
				originX:    C.double(tm.originX),
				originY:    C.double(tm.originY),
				fontSize:   C.double(tm.fontSize),
				rgb:        C.uint32_t(tm.rgb),
			}
		}
		cTexts = unsafe.SliceData(tmarks)
	}
	defer func() {
		for _, s := range cStrings {
			C.free(unsafe.Pointer(s))
		}
	}()

	var size C.int
	data := C.SNPCopyComposedPNGWithText(
		unsafe.Pointer(unsafe.SliceData(source)), C.size_t(len(source)),
		C.double(imageShortSide),
		cOutlines, C.size_t(len(outlines)),
		cRedactions, C.size_t(len(redactions)),
		cTexts, C.size_t(len(texts)),
		&size,
	)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}

func testMarkupToolbarOrigin(screen image.Point, visible, selection image.Rectangle, toolbar image.Point) (x, y float64) {
	var cx, cy C.double
	C.SNPTestMarkupToolbarOrigin(
		C.double(screen.X), C.double(screen.Y),
		C.double(visible.Min.X), C.double(visible.Min.Y), C.double(visible.Dx()), C.double(visible.Dy()),
		C.double(selection.Min.X), C.double(selection.Min.Y), C.double(selection.Dx()), C.double(selection.Dy()),
		C.double(toolbar.X), C.double(toolbar.Y), &cx, &cy,
	)
	return float64(cx), float64(cy)
}

func testFontPickerPlacement(screenW, screenH, selX, selY, selW, selH, stripX, stripY, stripW, stripH, anchorX, anchorY, anchorW, anchorH, popupW, popupH float64) (x, y, w, h float64, ok bool) {
	var cx, cy, cw, ch C.double
	ok = bool(C.SNPTestFontPickerPlacement(
		C.double(screenW), C.double(screenH),
		C.double(selX), C.double(selY), C.double(selW), C.double(selH),
		C.double(stripX), C.double(stripY), C.double(stripW), C.double(stripH),
		C.double(anchorX), C.double(anchorY), C.double(anchorW), C.double(anchorH),
		C.double(popupW), C.double(popupH),
		&cx, &cy, &cw, &ch,
	))
	return float64(cx), float64(cy), float64(cw), float64(ch), ok
}

func testMarkupRegionMove() string {
	buf := make([]C.char, 512)
	if C.SNPTestMarkupRegionMove(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testMarkupCompositionCOW() string {
	buf := make([]C.char, 512)
	if C.SNPTestMarkupCompositionCOW(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testSizeBadgeFrame(screen image.Point, visible, selection image.Rectangle, badge image.Point, avoid image.Rectangle) (x, y, w, h float64, inside, ok bool) {
	var cx, cy, cw, ch C.double
	var cInside C.bool
	ok = bool(C.SNPTestSizeBadgeFrame(
		C.double(screen.X), C.double(screen.Y),
		C.double(visible.Min.X), C.double(visible.Min.Y), C.double(visible.Dx()), C.double(visible.Dy()),
		C.double(selection.Min.X), C.double(selection.Min.Y), C.double(selection.Dx()), C.double(selection.Dy()),
		C.double(badge.X), C.double(badge.Y),
		C.double(avoid.Min.X), C.double(avoid.Min.Y), C.double(avoid.Dx()), C.double(avoid.Dy()),
		&cx, &cy, &cw, &ch, &cInside,
	))
	return float64(cx), float64(cy), float64(cw), float64(ch), bool(cInside), ok
}

func testMarkupSizeBadge() string {
	buf := make([]C.char, 512)
	if C.SNPTestMarkupSizeBadge(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testTextMarkupInteractions() (string, bool) {
	buf := make([]C.char, 512)
	rc := C.SNPTestTextMarkupInteractions(unsafe.SliceData(buf), C.size_t(len(buf)))
	if rc == 0 {
		return "", true
	}
	return C.GoString(unsafe.SliceData(buf)), false
}

func testScrollStitch(frames []byte, width, height, stride int) ([]byte, []int, int) {
	count := len(frames) / (height * stride)
	out := make([]byte, min(16383, count*height)*width*4)
	heights := make([]C.int, count)
	result := C.SNPTestScrollStitch((*C.uint8_t)(&frames[0]), C.int(count), C.int(width), C.int(height),
		C.int(stride), &heights[0], (*C.uint8_t)(&out[0]), C.int(len(out)))
	sizes := make([]int, count)
	for i, h := range heights {
		sizes[i] = int(h)
	}
	return out[:sizes[count-1]*width*4], sizes, int(result)
}

func testScrollPresentation() int {
	return int(C.SNPTestScrollPresentation())
}

func testScrollMarkupEditor() string {
	buf := make([]C.char, 512)
	if C.SNPTestScrollMarkupEditor(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testColorPickerFormattingAndGeometry() string {
	buf := make([]C.char, 512)
	if C.SNPTestColorPickerFormattingAndGeometry(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testColorPickerSamplingSRGBAndPerformance() string {
	buf := make([]C.char, 512)
	if C.SNPTestColorPickerSamplingSRGBAndPerformance(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testColorPickerChromaticStyle() string {
	buf := make([]C.char, 512)
	if C.SNPTestColorPickerChromaticStyle(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testColorPickerSelectionInteractions() string {
	buf := make([]C.char, 512)
	if C.SNPTestColorPickerSelectionInteractions(unsafe.SliceData(buf), C.size_t(len(buf))) == 0 {
		return ""
	}
	return C.GoString(unsafe.SliceData(buf))
}

func testPreviewFrame(areaX, areaY, areaW, areaH float64, width, height int, pos previewPosition) (x, y, w, h float64) {
	var cx, cy, cw, ch C.double
	C.SNPTestPreviewFrame(
		C.double(areaX), C.double(areaY), C.double(areaW), C.double(areaH),
		C.int(width), C.int(height), pos.native(),
		&cx, &cy, &cw, &ch,
	)
	return float64(cx), float64(cy), float64(cw), float64(ch)
}

func testPinSize(png []byte, limit int) (int, int) {
	var w, h C.int
	ptr := C.SNPPinPixels(unsafe.Pointer(unsafe.SliceData(png)), C.size_t(len(png)), C.int(limit), &w, &h)
	C.free(ptr)
	return int(w), int(h)
}

func testPinGeometry() int { return int(C.SNPTestPinGeometry()) }

func testViewerFileDrag(path string, png []byte) bool {
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	return bool(C.SNPTestViewerFileDrag(name, unsafe.Pointer(unsafe.SliceData(png)), C.size_t(len(png))))
}

func testBeginViewerDrag() string {
	path := SNPBeginViewerDrag(0)
	if path == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(path))
	return C.GoString(path)
}
