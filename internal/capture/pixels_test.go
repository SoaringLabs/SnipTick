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

func TestDecodeClipboardPNG(t *testing.T) {
	encodePNG := func(t *testing.T, img image.Image) []byte {
		t.Helper()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	t.Run("opaque", func(t *testing.T) {
		src := image.NewRGBA(image.Rect(0, 0, 4, 3))
		for y := range 3 {
			for x := range 4 {
				src.SetRGBA(x, y, color.RGBA{byte(10 + x*30), byte(20 + y*40), 180, 255})
			}
		}
		data, err := Encode(src)
		if err != nil {
			t.Fatal(err)
		}
		got := DecodeClipboardPNG(data)
		if got == nil || got.Bounds() != src.Bounds() || !bytes.Equal(got.Pix, src.Pix) {
			t.Fatalf("opaque decode mismatch: got %v", got)
		}
	})

	t.Run("fully_transparent", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
		src.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 0})
		src.SetNRGBA(1, 0, color.NRGBA{200, 100, 50, 0})
		src.SetNRGBA(2, 1, color.NRGBA{10, 20, 30, 0})
		got := DecodeClipboardPNG(encodePNG(t, src))
		if got == nil || got.Bounds() != src.Bounds() {
			t.Fatalf("unexpected bounds: %v", got)
		}
		want := color.RGBA{255, 255, 255, 255}
		for y := range 2 {
			for x := range 3 {
				if c := got.RGBAAt(x, y); c != want {
					t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, c, want)
				}
			}
		}
	})

	t.Run("semi_transparent_over_white", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
		src.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 0})
		src.SetNRGBA(1, 0, color.NRGBA{200, 100, 50, 128})
		src.SetNRGBA(2, 0, color.NRGBA{13, 11, 37, 255})
		src.SetNRGBA(0, 1, color.NRGBA{0, 0, 0, 128})
		src.SetNRGBA(1, 1, color.NRGBA{199, 100, 50, 128})
		src.SetNRGBA(2, 1, color.NRGBA{255, 255, 255, 64})
		got := DecodeClipboardPNG(encodePNG(t, src))
		if got == nil || got.Bounds() != src.Bounds() {
			t.Fatalf("unexpected bounds: %v", got)
		}
		cases := []struct {
			x, y int
			want color.RGBA
		}{
			{0, 0, color.RGBA{255, 255, 255, 255}},
			{1, 0, color.RGBA{228, 177, 152, 255}},
			{2, 0, color.RGBA{13, 11, 37, 255}},
			{0, 1, color.RGBA{127, 127, 127, 255}},
			{1, 1, color.RGBA{227, 177, 152, 255}},
			{2, 1, color.RGBA{255, 255, 255, 255}},
		}
		for _, tc := range cases {
			if c := got.RGBAAt(tc.x, tc.y); c != tc.want {
				t.Fatalf("pixel (%d,%d) = %v, want %v", tc.x, tc.y, c, tc.want)
			}
		}
	})

	t.Run("paletted_transparency", func(t *testing.T) {
		palette := color.Palette{
			color.NRGBA{0, 0, 0, 0},
			color.NRGBA{200, 100, 50, 128},
			color.NRGBA{12, 34, 56, 255},
		}
		src := image.NewPaletted(image.Rect(0, 0, 3, 1), palette)
		src.SetColorIndex(0, 0, 0)
		src.SetColorIndex(1, 0, 1)
		src.SetColorIndex(2, 0, 2)
		data := encodePNG(t, src)
		if !bytes.Contains(data, []byte("tRNS")) {
			t.Fatal("expected paletted PNG with tRNS chunk")
		}
		got := DecodeClipboardPNG(data)
		if got == nil || got.Bounds() != src.Bounds() {
			t.Fatalf("unexpected bounds: %v", got)
		}
		if c := got.RGBAAt(0, 0); c != (color.RGBA{255, 255, 255, 255}) {
			t.Fatalf("transparent palette pixel = %v, want white", c)
		}
		if c := got.RGBAAt(1, 0); c != (color.RGBA{228, 177, 152, 255}) {
			t.Fatalf("semi-transparent palette pixel = %v, want {228 177 152 255}", c)
		}
		if c := got.RGBAAt(2, 0); c != (color.RGBA{12, 34, 56, 255}) {
			t.Fatalf("opaque palette pixel = %v, want {12 34 56 255}", c)
		}
	})

	t.Run("corrupt_and_truncated", func(t *testing.T) {
		valid, err := Encode(desktop(8, 8))
		if err != nil {
			t.Fatal(err)
		}
		badCRC := bytes.Clone(valid)
		badCRC[len(badCRC)-1] ^= 0xff
		headerOnly := bytes.Clone(valid[:33]) // Signature + IHDR only, passes DecodeConfig but fails Decode.
		for name, raw := range map[string][]byte{
			"nil":         nil,
			"empty":       {},
			"garbage":     []byte("not a png"),
			"half":        valid[:len(valid)/2],
			"header_only": headerOnly,
			"bad_crc":     badCRC,
		} {
			if got := DecodeClipboardPNG(raw); got != nil {
				t.Errorf("%s: decoded non-nil image %v", name, got.Bounds())
			}
		}
	})

	t.Run("oversized", func(t *testing.T) {
		makeIHDR := func(w, h uint32) []byte {
			out := append([]byte(nil), "\x89PNG\r\n\x1a\n"...)
			var ihdr [13]byte
			binary.BigEndian.PutUint32(ihdr[0:4], w)
			binary.BigEndian.PutUint32(ihdr[4:8], h)
			ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
			out = appendPNGChunk(out, "IHDR", ihdr[:])
			return appendPNGChunk(out, "IEND", nil)
		}
		for _, dim := range [][2]uint32{{8192, 8193}, {10000, 10000}, {MaxPixels + 1, 1}} {
			raw := makeIHDR(dim[0], dim[1])
			cfg, err := png.DecodeConfig(bytes.NewReader(raw))
			if err != nil || cfg.Width != int(dim[0]) || cfg.Height != int(dim[1]) {
				t.Fatalf("invalid synthetic header for %v: cfg=%+v err=%v", dim, cfg, err)
			}
			if ValidSize(cfg.Width, cfg.Height) || DecodeClipboardPNG(raw) != nil {
				t.Fatalf("accepted oversized PNG %dx%d", dim[0], dim[1])
			}
		}
	})
}
