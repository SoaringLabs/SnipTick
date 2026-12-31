package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sync"

	"sniptick/internal/capture"
	"sniptick/internal/winocr"
)

// The app process never loads inference libraries. A short-lived worker owns
// both sessions and releases their entire working set after the idle grace.
var localEngine = sync.OnceValue(func() *winocr.Engine {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	engine, _ := winocr.Open(filepath.Join(filepath.Dir(exe), "OCR"))
	return engine
})

func performOCR(kind byte, data []byte) ocrResult {
	if kind == ocrFile {
		var err error
		data, err = os.ReadFile(string(data))
		if err != nil {
			return ocrResult{}
		}
	}
	if kind < ocrText || kind > ocrEnglish {
		return ocrResult{}
	}
	conf, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !capture.ValidSize(conf.Width, conf.Height) {
		return ocrResult{}
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return ocrResult{}
	}
	img, ok := decoded.(*image.RGBA)
	if !ok {
		img = image.NewRGBA(decoded.Bounds())
		draw.Draw(img, img.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	var result winocr.Result
	if engine := localEngine(); engine != nil {
		result, err = engine.Recognize(img)
		if err != nil {
			return ocrResult{}
		}
	} else {
		// On machines without the VC runtime, use the on-device Windows language
		// packs where the OS exposes them to this process.
		result, err = systemOCR(img)
		if err != nil {
			return ocrResult{}
		}
	}
	if kind == ocrRedact {
		return ocrResult{OK: true, Regions: windowsRedactions(result.Lines, img.Rect)}
	}
	return ocrResult{OK: true, Text: result.Text, Confidence: result.Confidence}
}
