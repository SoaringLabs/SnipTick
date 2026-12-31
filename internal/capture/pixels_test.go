package capture

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func desktop(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Repeated panels, text-like edges and a small noisy thumbnail: screen
	// data is unlike either a single-color fill or a block of random bytes.
	noise := uint32(23)
	for y := range h {
		row := img.Pix[y*img.Stride:]
		for x := range w {
			r, g, b := uint8(242), uint8(243), uint8(248)
			switch {
			case x < 170:
				r, g, b = 224, 225, 233
			case x > w-182 && y%280 < 148:
				noise = 1664525*noise + 1013904223
				r, g, b = byte(noise>>24), byte(noise>>16), byte(noise>>8)
			case y%70 < 2:
				r, g, b = 229, 230, 236
			case y%23 < 10 && x > 220 && x < w-245 && (x*x+y*y+17*x)%13 < 7:
				r, g, b = 30, 31, 39
			}
			row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = r, g, b, 255
		}
	}
	return img
}

func TestSubimageClipboardAndPNG(t *testing.T) {
	src := desktop(420, 202)
	src.SetRGBA(50, 15, color.RGBA{5, 11, 112, 255})
	src.SetRGBA(50, 187, color.RGBA{13, 18, 72, 255})
	r := image.Rect(50, 15, 339, 188)
	crop := src.SubImage(r).(*image.RGBA)
	w, h := r.Dx(), r.Dy()
	block := make([]byte, 40+4*w*h)
	if !DIB(block, crop) || DIB(block[:len(block)-1], crop) {
		t.Fatal("wrong DIB size validation")
	}
	le := binary.LittleEndian
	if le.Uint32(block) != 40 || int(le.Uint32(block[4:])) != w || int(le.Uint32(block[8:])) != h || le.Uint16(block[14:]) != 32 {
		t.Fatal("wrong DIB header")
	}
	if !bytes.Equal(block[40:44], []byte{72, 18, 13, 255}) || !bytes.Equal(block[40+(h-1)*w*4:44+(h-1)*w*4], []byte{112, 11, 5, 255}) {
		t.Fatal("wrong channel order or orientation")
	}
	data, err := Encode(crop)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := Crop(img.(*image.RGBA), img.Bounds()); !bytes.Equal(got.Pix, Crop(src, r).Pix) {
		t.Fatal("PNG did not preserve the selected pixels")
	}
	if _, err = Encode(image.NewRGBA(image.Rectangle{})); err == nil {
		t.Fatal("accepted empty image")
	}
	thumb := Thumbnail(crop, 50, 40)
	if thumb.Bounds() != image.Rect(0, 0, 50, 30) {
		t.Fatal("incorrect fit", thumb.Bounds())
	}
}

func TestAppendWindowsDIB(t *testing.T) {
	const w, h = 816, 520
	img := desktop(w, 2200)
	var native, reference Stitcher
	if native.AppendDIB(nil, w, h) != Invalid || native.AppendDIB(make([]byte, w*h*4), 320, 120) != Invalid {
		t.Fatal("unbounded DIB")
	}
	for _, dy := range []int{0, 0, 47, 143, 340, 340, 635, 660, 850, 920, 1220, 1460, 1640} {
		frame := img.SubImage(image.Rect(0, dy, w, dy+h)).(*image.RGBA)
		data := append([]byte(nil), frame.Pix[:w*h*4]...)
		SwapBGRA(data)
		for i := 3; i < len(data); i += 4 {
			data[i] = 0
		}
		before := bytes.Clone(data)
		want := reference.Append(frame)
		if state := native.AppendDIB(data, w, h); state != want {
			t.Fatalf("at %d got %v vs %v", dy, state, want)
		}
		if !bytes.Equal(data, before) {
			t.Fatal("changed caller's desktop DIB")
		}
		if !bytes.Equal(native.Image().Pix, reference.Image().Pix) {
			t.Fatalf("pixel mismatch at %d", dy)
		}
	}
	if native.Height() != 2160 {
		t.Fatalf("unexpected height %d", native.Height())
	}
	if allocations := testing.AllocsPerRun(40, func() { native.AppendDIB(img.Pix[:w*h*4], w, h) }); allocations != 0 {
		t.Fatal("unexpected per-frame allocation", allocations)
	}
}

func BenchmarkCapture(b *testing.B) {
	for _, dim := range []struct {
		name string
		w, h int
	}{{"HD", 1920, 1080}, {"4K", 3840, 2160}} {
		img := desktop(dim.w, dim.h)
		b.Run(dim.name+"/Encode", func(b *testing.B) {
			b.SetBytes(int64(len(img.Pix)))
			b.ReportAllocs()
			total := 0
			for b.Loop() {
				data, err := Encode(img)
				if err != nil {
					b.Fatal(err)
				}
				total += len(data)
			}
			b.ReportMetric(float64(total)/float64(b.N), "encoded-B/op")
		})
		b.Run(dim.name+"/Thumbnail", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = Thumbnail(img, 624, 328)
			}
		})
		b.Run(dim.name+"/DIB", func(b *testing.B) {
			block := make([]byte, 40+len(img.Pix))
			b.SetBytes(int64(len(img.Pix)))
			b.ReportAllocs()
			for b.Loop() {
				DIB(block, img)
			}
		})
		b.Run(dim.name+"/ScrollStill", func(b *testing.B) {
			var s Stitcher
			s.AppendDIB(img.Pix, dim.w, dim.h)
			b.ReportAllocs()
			for b.Loop() {
				s.AppendDIB(img.Pix, dim.w, dim.h)
			}
		})
	}
}

func TestScrollPixelDoubledRows(t *testing.T) {
	// Windows bitmap-scales legacy apps at 200% DPI. Every row now has
	// a twin, but each adjacent pair can still be a unique scroll anchor.
	const w, h, dy = 816, 520, 142
	src := desktop(w, h+dy)
	for y := 1; y < h+dy; y += 2 {
		copy(src.Pix[y*src.Stride:(y+1)*src.Stride], src.Pix[(y-1)*src.Stride:y*src.Stride])
	}
	var s Stitcher
	for _, off := range []int{0, dy} {
		frame := src.SubImage(image.Rect(0, off, w, off+h)).(*image.RGBA)
		if got := s.Append(frame); got != Added {
			t.Fatalf("offset %d returned %v", off, got)
		}
	}
	if !bytes.Equal(s.Image().Pix, src.Pix) {
		t.Fatal("scroll lost or repeated rows")
	}
}
