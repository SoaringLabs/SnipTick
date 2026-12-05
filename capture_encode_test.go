//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"testing"
)

func hasPNGChunk(data []byte, chunkType string) bool {
	if len(data) < 8 {
		return false
	}
	for off := 8; off+12 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[off : off+4]))
		if off+12+n > len(data) {
			return false
		}
		if string(data[off+4:off+8]) == chunkType {
			return true
		}
		off += 12 + n
	}
	return false
}

func TestFastPNGMultistripeOpaqueAndSRGB(t *testing.T) {
	const w, h = 1024, 512 // > 128K pixels -> exercises parallel striped deflate
	data := testCopyPNG(0, w, h)
	if len(data) == 0 {
		t.Fatal("testCopyPNG returned empty data")
	}
	if !hasPNGChunk(data, "sRGB") {
		t.Fatal("expected sRGB chunk in sRGB PNG")
	}
	if !testVerifyImageIODecodesPNG(data, w, h) {
		t.Fatal("ImageIO failed to decode fast PNG")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Go png.Decode failed: %v", err)
	}
	if decoded.Bounds() != image.Rect(0, 0, w, h) {
		t.Fatalf("decoded bounds = %v; want %dx%d", decoded.Bounds(), w, h)
	}
	for _, pt := range [][2]int{{0, 0}, {17, 63}, {511, 255}, {1023, 511}} {
		x, y := pt[0], pt[1]
		r, g, b, a := decoded.At(x, y).RGBA()
		wantR := uint8((x*3 + y*5) & 0xFF)
		wantG := uint8((x*7 + y*2) & 0xFF)
		wantB := uint8((x*11 + y*13) & 0xFF)
		if uint8(r>>8) != wantR || uint8(g>>8) != wantG || uint8(b>>8) != wantB || uint8(a>>8) != 255 {
			t.Fatalf("pixel (%d,%d) = (%d,%d,%d,%d); want (%d,%d,%d,255)",
				x, y, r>>8, g>>8, b>>8, a>>8, wantR, wantG, wantB)
		}
	}
}

func TestFastPNGPreservesAlphaAndDisplayP3ICC(t *testing.T) {
	const w, h = 640, 480
	data := testCopyPNG(1, w, h)
	if len(data) == 0 {
		t.Fatal("testCopyPNG returned empty data")
	}
	if !hasPNGChunk(data, "iCCP") {
		t.Fatal("expected iCCP chunk for Display P3 PNG")
	}
	if !testVerifyImageIODecodesPNG(data, w, h) {
		t.Fatal("ImageIO failed to decode Display P3 alpha PNG")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Go png.Decode failed: %v", err)
	}
	nrgba, ok := decoded.(*image.NRGBA)
	if !ok {
		t.Fatalf("decoded type = %T; want *image.NRGBA", decoded)
	}
	transparent := nrgba.NRGBAAt(1, 1)
	if transparent.A != 0 || transparent.R != 0 || transparent.G != 0 || transparent.B != 0 {
		t.Fatalf("transparent pixel = %+v; want all zero", transparent)
	}
	semi := nrgba.NRGBAAt(5, 5)
	if semi.A != 128 {
		t.Fatalf("semi-transparent alpha = %d; want 128", semi.A)
	}
	absDiff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	// Premultiplication at alpha=128 quantizes channels by up to +/-1.
	if absDiff(semi.R, 200) > 1 || absDiff(semi.G, 100) > 1 || absDiff(semi.B, 50) > 1 {
		t.Fatalf("semi-transparent RGB = (%d,%d,%d); want ~(200,100,50)", semi.R, semi.G, semi.B)
	}
}

func TestFastPNGHandlesCroppedSubImage(t *testing.T) {
	data := testCopyPNG(2, 40, 30)
	if len(data) == 0 {
		t.Fatal("testCopyPNG returned empty data")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Go png.Decode failed: %v", err)
	}
	if decoded.Bounds() != image.Rect(0, 0, 40, 30) {
		t.Fatalf("cropped bounds = %v; want 40x30", decoded.Bounds())
	}
	r, g, b, a := decoded.At(20, 15).RGBA()
	if uint8(r>>8) != 0 || uint8(g>>8) < 126 || uint8(g>>8) > 129 || uint8(b>>8) != 255 || uint8(a>>8) != 255 {
		t.Fatalf("cropped center pixel = (%d,%d,%d,%d); want (0,128,255,255)", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestPNGFallsBackToImageIOForNonRGBImages(t *testing.T) {
	data := testCopyPNG(3, 64, 48)
	if len(data) == 0 {
		t.Fatal("testCopyPNG returned empty data")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Go png.Decode failed on fallback PNG: %v", err)
	}
	if decoded.Bounds() != image.Rect(0, 0, 64, 48) {
		t.Fatalf("fallback bounds = %v; want 64x48", decoded.Bounds())
	}
}

func TestThumbnailRGBABypassesPNGAndPreservesAspectRatio(t *testing.T) {
	pixels, tw, th := testCopyThumbnailRGBA(3840, 2160)
	if len(pixels) == 0 {
		t.Fatal("testCopyThumbnailRGBA returned empty data")
	}
	if tw != 583 || th != 328 {
		t.Fatalf("thumbnail dimensions = %dx%d; want 583x328 for a Retina 16:9 preview", tw, th)
	}
	if len(pixels) != tw*th*4 {
		t.Fatalf("thumbnail byte length = %d; want %d", len(pixels), tw*th*4)
	}
	bmp := bitmapFromPremultipliedRGBA(pixels, tw, th)
	if bmp == nil {
		t.Fatal("bitmapFromPremultipliedRGBA returned nil")
	}
	bw, bh := bmp.Size()
	if bw != tw || bh != th {
		t.Fatalf("bitmap size = %dx%d; want %dx%d", bw, bh, tw, th)
	}
}
