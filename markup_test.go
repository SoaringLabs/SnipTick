//go:build darwin && !ios

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestMarkedPNGDrawsAnUnfilledRectangleAtFullResolution(t *testing.T) {
	const width, height = 200, 160
	source := testCopyPNG(0, width, height)
	marked := testMarkedPNG(source, markupRectangle{left: 0.2, top: 0.125, right: 0.6, bottom: 0.375})
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	if result.Bounds() != image.Rect(0, 0, width, height) || !hasPNGChunk(marked, "sRGB") {
		t.Fatalf("marked screenshot has bounds %v and sRGB=%t", result.Bounds(), hasPNGChunk(marked, "sRGB"))
	}
	ink := color.NRGBA{R: markupRectangleRed, G: markupRectangleGreen, B: markupRectangleBlue, A: 255}
	for _, point := range []image.Point{{X: 75, Y: 20}, {X: 75, Y: 59}, {X: 40, Y: 39}, {X: 119, Y: 39}} {
		if got := color.NRGBAModel.Convert(result.At(point.X, point.Y)); got != ink {
			t.Errorf("outline at %v = %v; want %v", point, got, ink)
		}
	}
	for _, point := range []image.Point{{X: 75, Y: 19}, {X: 75, Y: 60}, {X: 75, Y: 39}, {X: 75, Y: 120}} {
		got := color.NRGBAModel.Convert(result.At(point.X, point.Y))
		want := color.NRGBAModel.Convert(original.At(point.X, point.Y))
		if got != want {
			t.Errorf("untouched pixel at %v = %v; want %v", point, got, want)
		}
	}
}

func TestMarkedPNGPreservesWideGamutAndTransparency(t *testing.T) {
	const width, height = 160, 120
	source := testCopyPNG(1, width, height)
	marked := testMarkedPNG(source, markupRectangle{left: 0.25, top: 0.25, right: 1, bottom: 1})
	if !hasPNGChunk(marked, "iCCP") || !testVerifyImageIODecodesPNG(marked, width, height) {
		t.Fatal("marked screenshot lost its Display P3 profile or could not be decoded by ImageIO")
	}
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []image.Point{{X: 1, Y: 1}, {X: 5, Y: 5}} {
		if got, want := result.At(point.X, point.Y), original.At(point.X, point.Y); got != want {
			t.Errorf("unmarked alpha pixel at %v = %v; want %v", point, got, want)
		}
	}
	if _, _, _, alpha := result.At(width-1, height-1).RGBA(); alpha != 0xffff {
		t.Errorf("outline at the lower right edge has alpha %#x; want opaque", alpha)
	}
}

func TestMarkedPNGRejectsMissingImageOrInvalidRectangle(t *testing.T) {
	valid := markupRectangle{left: 0.1, top: 0.2, right: 0.7, bottom: 0.9}
	if testMarkedPNG([]byte("invalid PNG"), valid) != nil {
		t.Fatal("accepted an invalid source PNG")
	}
	source := testCopyPNG(0, 40, 30)
	for _, rect := range []markupRectangle{
		{},
		{left: 0.2, top: 0.3, right: 0.2, bottom: 0.5},
		{left: -0.2, top: 0.3, right: 0.4, bottom: 0.5},
		{left: 0.2, top: 0.3, right: 0.4, bottom: 1.1},
	} {
		if testMarkedPNG(source, rect) != nil {
			t.Errorf("accepted invalid rectangle %+v", rect)
		}
	}
}

func TestMarkedPNGPreservesSixteenBitChannels(t *testing.T) {
	source := image.NewNRGBA64(image.Rect(0, 0, 40, 28))
	pixel := color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff}
	source.SetNRGBA64(1, 1, pixel)
	var data bytes.Buffer
	if err := png.Encode(&data, source); err != nil {
		t.Fatal(err)
	}
	marked := testMarkedPNG(data.Bytes(), markupRectangle{left: 0.25, top: 0.25, right: 0.75, bottom: 0.75})
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBA64Model.Convert(result.At(1, 1)); got != pixel {
		t.Errorf("unmarked sixteen-bit pixel = %v; want %v", got, pixel)
	}
}
