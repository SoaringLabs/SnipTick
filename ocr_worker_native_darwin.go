//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func performOCR(kind byte, data []byte) ocrResult {
	var text *C.char
	switch kind {
	case ocrBilingual, ocrAutomatic, ocrLatin, ocrEnglish, ocrText, ocrFile:
		mode := C.int(C.SNPTextBilingual)
		if kind == ocrAutomatic {
			mode = C.SNPTextAutomatic
		} else if kind == ocrLatin {
			mode = C.SNPTextLatin
		} else if kind == ocrEnglish {
			mode = C.SNPTextEnglish
		}
		var segments *C.char
		var output **C.char
		if kind == ocrBilingual {
			output = &segments
		}
		var confidence C.float
		if kind == ocrFile {
			path := C.CString(string(data))
			defer C.free(unsafe.Pointer(path))
			text = C.SNPCopyRecognizedRecentScreenshotText(path, &segments)
		} else {
			score := &confidence
			if kind == ocrText {
				score, output = nil, &segments
			}
			text = C.SNPCopyTranslationOCR(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), mode, score, output)
		}
		if text == nil {
			return ocrResult{}
		}
		defer C.free(unsafe.Pointer(text))
		result := ocrResult{OK: true, Text: C.GoString(text), Confidence: float32(confidence)}
		if segments != nil {
			defer C.free(unsafe.Pointer(segments))
			if json.Unmarshal([]byte(C.GoString(segments)), &result.Segments) != nil {
				result.Segments = nil
			}
		}
		return result
	case ocrRedact:
		regions, err := localRedactionFromPNG(data)
		return ocrResult{OK: err == nil, Regions: regions}
	default:
		return ocrResult{}
	}
}

//export SNPWorkerRecognizeSelection
func SNPWorkerRecognizeSelection(bytes unsafe.Pointer, size C.size_t) *C.char {
	text, ok := recognizeScreenshotText(unsafe.Slice((*byte)(bytes), int(size)))
	if !ok {
		return nil
	}
	return C.CString(text)
}
