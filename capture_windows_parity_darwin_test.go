//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"testing"

	"sniptick/internal/capture"
)

// Decode the Windows encoder's output with the same independent decoder
// and chunk validator that accept our AppKit captures.
func TestWindowsExportImageIO(t *testing.T) {
	const w, h = 1921, 1081
	src := image.NewRGBA(image.Rect(0, 0, w+19, h+3))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = byte(i/4), byte(i/16), byte(i/src.Stride), 255
	}
	data, err := capture.Encode(src.SubImage(image.Rect(9, 1, w+9, h+1)))
	if err != nil {
		t.Fatal(err)
	}
	info := verifyPNGStructure(t, data, w, h)
	if !bytes.Equal(info.chunks["sRGB"], []byte{0}) || info.colorType != 2 || !testVerifyImageIODecodesPNG(data, w, h) {
		t.Fatal("Windows PNG failed ImageIO or sRGB validation")
	}
}
