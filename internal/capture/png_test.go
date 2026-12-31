package capture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"sync"
	"testing"
)

func checkRGB(t *testing.T, src *image.RGBA, data []byte) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	decoded, ok := img.(*image.RGBA)
	if !ok || decoded.Rect != src.Rect.Sub(src.Rect.Min) {
		t.Fatalf("decoded as %T, bounds %v (source %v)", img, img.Bounds(), src.Rect)
	}
	n := src.Rect.Dx() * 4
	for y := 0; y < src.Rect.Dy(); y++ {
		if !bytes.Equal(src.Pix[y*src.Stride:y*src.Stride+n], decoded.Pix[y*decoded.Stride:y*decoded.Stride+n]) {
			t.Fatalf("pixel mismatch at row %d of %v", y, src.Rect)
		}
	}
}
func TestPNGStripeBoundaries(t *testing.T) {
	// Includes an unaligned origin, a padded stride, a long image, a scanline
	// larger than the staging buffer, and incompressible pixels at every seam.
	for _, dim := range []image.Point{{1, 1}, {1, 329}, {611, 1}, {22003, 27}, {97, 16213}, {1367, 791}, {2001, 1081}, {3840, 2160}} {
		raw := desktop(dim.X+7, dim.Y+6)
		raw.Rect = raw.Rect.Add(image.Pt(-94, 47))
		src := raw.SubImage(image.Rectangle{Min: image.Pt(-91, 48), Max: dim.Add(image.Pt(-91, 48))}).(*image.RGBA)
		if dim.X == 2001 {
			_, _ = rand.New(rand.NewSource(51)).Read(raw.Pix)
			for i := 3; i < len(raw.Pix); i += 4 {
				raw.Pix[i] = 255
			}
		}
		for x := range dim.X {
			src.SetRGBA(x+src.Rect.Min.X, src.Rect.Min.Y, color.RGBA{byte(x), byte(x * 2), byte(x * 3), 255})
		}
		data, err := Encode(src)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) < 46 || string(data[37:41]) != "sRGB" || data[25] != 2 || cap(data) != len(data) {
			t.Fatalf("opaque PNG header or allocation %d/%d", len(data), cap(data))
		}
		checkRGB(t, src, data)
	}
}
func TestPNGPoolOwnership(t *testing.T) {
	src := desktop(1075, 573)
	var group sync.WaitGroup
	var outputs [8][]byte
	for i := range outputs {
		group.Go(func() {
			var err error
			outputs[i], err = Encode(src)
			if err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for i, data := range outputs {
		checkRGB(t, src, data)
		clear(outputs[i])
	}
}
func TestPNGPreservesAlpha(t *testing.T) {
	src := desktop(8, 7)
	src.SetRGBA(4, 2, color.RGBA{A: 63})
	src.SetRGBA(6, 3, color.RGBA{})
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for y := range 7 {
		for x := range 8 {
			if c := color.RGBAModel.Convert(img.At(x, y)); c != src.RGBAAt(x, y) {
				t.Fatalf("alpha mismatch %d,%d: %v", x, y, c)
			}
		}
	}
}

// A transparent pixel may come after already-compressed bands. A fallback
// must discard the whole RGB stream and leave all writers safe to reuse.
func TestLateTransparentPixelInAnyStripe(t *testing.T) {
	const w, h = 1711, 938
	outer := desktop(w+11, h+7)
	src := outer.SubImage(image.Rect(3, 5, w+3, h+5)).(*image.RGBA)
	for i := 1; i <= 4; i++ {
		x, y := src.Rect.Max.X-1, src.Rect.Min.Y+i*h/4-1
		c := src.RGBAAt(x, y)
		src.SetRGBA(x, y, color.RGBA{A: 63})
		data, err := Encode(src)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, alpha := img.At(w-1, i*h/4-1).RGBA(); alpha != 63*257 {
			t.Fatalf("stripe %d lost alpha, got %d", i, alpha)
		}
		src.SetRGBA(x, y, c)
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	checkRGB(t, src, data)
}
