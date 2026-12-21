//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "redaction.h"
#include "native.h"
*/
import "C"

import (
	"context"
	"errors"
	"log"
	"unsafe"
)

var activeRedactionCoordinator redactionCoordinator

func cancelAllRedactionScans() {
	activeRedactionCoordinator.cancel(0)
}

func runLocalRedactionOnCGImage(ctx context.Context, imagePtr C.uintptr_t) ([]redactionCandidate, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var size C.size_t
	ptr := C.SNPCopyOCRPNG(imagePtr, &size)
	if ptr == nil {
		return nil, errors.New("couldn't encode selection for local redaction")
	}
	png := C.GoBytes(ptr, C.int(size))
	C.free(ptr)
	result := localOCR.request(ctx, ocrRedact, png)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !result.OK {
		return nil, errors.New("local redaction OCR failed")
	}
	return result.Regions, nil
}

func localRedactionFromPNG(png []byte) ([]redactionCandidate, error) {
	var count C.size_t
	var failed C.bool
	ptr := (*C.SNPRedactionRect)(C.SNPCopyLocalRedactionRectsFromPNG(unsafe.Pointer(unsafe.SliceData(png)), C.size_t(len(png)), &count, &failed))
	if ptr != nil {
		defer C.free(unsafe.Pointer(ptr))
	}
	if bool(failed) {
		return nil, errors.New("local redaction OCR failed")
	}
	if ptr == nil || count == 0 {
		return nil, nil
	}
	raw := unsafe.Slice(ptr, int(count))
	candidates := make([]redactionCandidate, 0, len(raw))
	for _, r := range raw {
		bounds, ok := (normalizedRect{
			Left:   float64(r.left),
			Top:    float64(r.top),
			Right:  float64(r.right),
			Bottom: float64(r.bottom),
		}).clamped()
		if !ok {
			continue
		}
		candidates = append(candidates, redactionCandidate{
			Bounds: bounds,
			Origin: redactionOriginLocal,
		})
	}
	return candidates, nil
}

func runCloudRedactionOnCGImage(
	ctx context.Context,
	imagePtr C.uintptr_t,
	analyzer func(context.Context, []byte) (aiDetection, error),
) ([]redactionCandidate, error) {
	if ctx.Err() != nil {
		C.SNPReleaseCGImage(imagePtr)
		return nil, ctx.Err()
	}
	var pngLen C.size_t
	pngPtr := C.SNPCopyCloudRedactionPNG(imagePtr, &pngLen)
	// Release the full-resolution CGImage immediately once the lightweight PNG is encoded.
	C.SNPReleaseCGImage(imagePtr)
	if pngPtr == nil || pngLen == 0 {
		return nil, errors.New("couldn't encode selection for AI redaction")
	}
	pngBytes := C.GoBytes(pngPtr, C.int(pngLen))
	C.free(pngPtr)

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	detected, err := analyzer(ctx, pngBytes)
	if err != nil {
		return nil, err
	}
	candidates := make([]redactionCandidate, 0, len(detected.Regions))
	for _, region := range detected.Regions {
		bounds, ok := normalizedRectFromAIBox(region.Box)
		if !ok {
			continue
		}
		candidates = append(candidates, redactionCandidate{
			Bounds: bounds,
			Origin: redactionOriginCloud,
			Label:  region.Label,
		})
	}
	return candidates, nil
}

//export SNPStartRedactionScan
func SNPStartRedactionScan(sessionID C.uint64_t, imagePtr C.uintptr_t) C.bool {
	if sessionID == 0 || imagePtr == 0 {
		return C.bool(false)
	}

	// Retain once for the local branch before spawning.
	C.SNPRetainCGImage(imagePtr)
	localFn := func(ctx context.Context) ([]redactionCandidate, error) {
		defer C.SNPReleaseCGImage(imagePtr)
		return runLocalRedactionOnCGImage(ctx, imagePtr)
	}

	// Snapshot preference and verified AI connection on the main thread.
	var cloudFn func(context.Context) ([]redactionCandidate, error)
	if app.prefs.AIRedaction {
		if analyzer, ok := app.currentAIAnalyzer(); ok {
			C.SNPRetainCGImage(imagePtr)
			cloudFn = func(ctx context.Context) ([]redactionCandidate, error) {
				defer analyzer.release()
				return runCloudRedactionOnCGImage(ctx, imagePtr, analyzer.detect)
			}
		}
	}

	cloudStarted := activeRedactionCoordinator.start(uint64(sessionID), localFn, cloudFn, func(res redactionSourceResult) {
		if res.Err != nil {
			log.Printf("redaction source %d failed: %v", res.Source, res.Err)
			C.SNPDeliverRedactionResults(C.uint64_t(res.SessionID), C.int(res.Source), nil, 0, C.bool(true))
			return
		}
		if len(res.Regions) == 0 {
			C.SNPDeliverRedactionResults(C.uint64_t(res.SessionID), C.int(res.Source), nil, 0, C.bool(false))
			return
		}
		native := make([]C.SNPRedactionRect, len(res.Regions))
		for i, reg := range res.Regions {
			native[i] = C.SNPRedactionRect{
				left:   C.double(reg.Bounds.Left),
				top:    C.double(reg.Bounds.Top),
				right:  C.double(reg.Bounds.Right),
				bottom: C.double(reg.Bounds.Bottom),
				origin: C.int(reg.Origin),
			}
		}
		C.SNPDeliverRedactionResults(
			C.uint64_t(res.SessionID),
			C.int(res.Source),
			unsafe.SliceData(native),
			C.size_t(len(native)),
			C.bool(false),
		)
	})
	return C.bool(cloudStarted)
}

//export SNPCancelRedactionScan
func SNPCancelRedactionScan(sessionID C.uint64_t) {
	activeRedactionCoordinator.cancel(uint64(sessionID))
}

//export SNPSensitiveFieldKind
func SNPSensitiveFieldKind(label *C.char) C.int {
	return C.int(sensitiveFieldKind(C.GoString(label)))
}

//export SNPIsSensitiveFieldValue
func SNPIsSensitiveFieldValue(kind C.int, value *C.char) C.bool {
	return C.bool(isSensitiveFieldValue(redactionFieldKind(kind), C.GoString(value)))
}

//export SNPFindSensitiveUTF16Spans
func SNPFindSensitiveUTF16Spans(text *C.char, outCount *C.size_t) *C.SNPSensitiveUTF16Span {
	if outCount != nil {
		*outCount = 0
	}
	if text == nil {
		return nil
	}
	spans := findSensitiveTextSpans(C.GoString(text))
	if len(spans) == 0 {
		return nil
	}
	mem := C.malloc(C.size_t(len(spans)) * C.size_t(unsafe.Sizeof(C.SNPSensitiveUTF16Span{})))
	if mem == nil {
		return nil
	}
	out := unsafe.Slice((*C.SNPSensitiveUTF16Span)(mem), len(spans))
	for i, sp := range spans {
		out[i] = C.SNPSensitiveUTF16Span{
			start:  C.int(sp.UTF16Start),
			length: C.int(sp.UTF16Len),
		}
	}
	if outCount != nil {
		*outCount = C.size_t(len(spans))
	}
	return (*C.SNPSensitiveUTF16Span)(mem)
}

//export SNPFilterRedactionRects
func SNPFilterRedactionRects(
	incoming *C.SNPRedactionRect, incomingCount C.size_t,
	existing *C.SNPRedactionRect, existingCount C.size_t,
	suppressed *C.SNPRedactionRect, suppressedCount C.size_t,
	autoCleared C.bool,
	outCount *C.size_t,
) *C.SNPRedactionRect {
	if outCount != nil {
		*outCount = 0
	}
	if incoming == nil || incomingCount == 0 {
		return nil
	}
	toCandidates := func(ptr *C.SNPRedactionRect, n C.size_t) []redactionCandidate {
		if ptr == nil || n == 0 {
			return nil
		}
		raw := unsafe.Slice(ptr, int(n))
		res := make([]redactionCandidate, 0, len(raw))
		for _, r := range raw {
			res = append(res, redactionCandidate{
				Bounds: normalizedRect{
					Left:   float64(r.left),
					Top:    float64(r.top),
					Right:  float64(r.right),
					Bottom: float64(r.bottom),
				},
				Origin: redactionOrigin(r.origin),
			})
		}
		return res
	}
	var sup []normalizedRect
	if suppressed != nil && suppressedCount > 0 {
		raw := unsafe.Slice(suppressed, int(suppressedCount))
		sup = make([]normalizedRect, 0, len(raw))
		for _, r := range raw {
			sup = append(sup, normalizedRect{
				Left:   float64(r.left),
				Top:    float64(r.top),
				Right:  float64(r.right),
				Bottom: float64(r.bottom),
			})
		}
	}

	filtered := filterAndSplitCandidates(
		toCandidates(incoming, incomingCount),
		toCandidates(existing, existingCount),
		sup,
		bool(autoCleared),
	)
	if len(filtered) == 0 {
		return nil
	}
	mem := C.malloc(C.size_t(len(filtered)) * C.size_t(unsafe.Sizeof(C.SNPRedactionRect{})))
	if mem == nil {
		return nil
	}
	out := unsafe.Slice((*C.SNPRedactionRect)(mem), len(filtered))
	for i, c := range filtered {
		out[i] = C.SNPRedactionRect{
			left:   C.double(c.Bounds.Left),
			top:    C.double(c.Bounds.Top),
			right:  C.double(c.Bounds.Right),
			bottom: C.double(c.Bounds.Bottom),
			origin: C.int(c.Origin),
		}
	}
	if outCount != nil {
		*outCount = C.size_t(len(filtered))
	}
	return (*C.SNPRedactionRect)(mem)
}
