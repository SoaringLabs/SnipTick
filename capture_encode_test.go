//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand"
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

// CoreGraphics CGBitmapInfo constants matching Apple's CGImage.h.
const (
	cgAlphaNone               uint32 = 0
	cgAlphaPremultipliedLast  uint32 = 1
	cgAlphaPremultipliedFirst uint32 = 2
	cgAlphaLast               uint32 = 3
	cgAlphaFirst              uint32 = 4
	cgAlphaNoneSkipLast       uint32 = 5
	cgAlphaNoneSkipFirst      uint32 = 6

	cgBitmapFloatComponents   uint32 = 1 << 8
	cgBitmapByteOrderDefault  uint32 = 0 << 12
	cgBitmapByteOrder16Little uint32 = 1 << 12
	cgBitmapByteOrder32Little uint32 = 2 << 12
	cgBitmapByteOrder32Big    uint32 = 4 << 12
)

type parsedPNGInfo struct {
	width         int
	height        int
	bitDepth      uint8
	colorType     uint8
	chunks        map[string][]byte
	iccProfile    []byte
	framingBytes  int
	idatByteCount int
}

// verifyPNGStructure is an independent pure-Go PNG/RFC-2083/RFC-1950 structural oracle.
func verifyPNGStructure(t testing.TB, data []byte, wantW, wantH int) parsedPNGInfo {
	t.Helper()
	sig := []byte{137, 80, 78, 71, 13, 10, 26, 10}
	if len(data) < len(sig)+25+12 || !bytes.Equal(data[:8], sig) {
		t.Fatalf("invalid PNG signature or truncated file (len=%d)", len(data))
	}
	info := parsedPNGInfo{chunks: make(map[string][]byte)}
	var idat bytes.Buffer
	chunkIndex := 0
	off := 8
	sawIEND := false
	for off < len(data) {
		if off+12 > len(data) {
			t.Fatalf("truncated PNG chunk header at offset %d", off)
		}
		length := binary.BigEndian.Uint32(data[off : off+4])
		if length > 0x7FFFFFFF {
			t.Fatalf("PNG chunk length %d exceeds RFC 2083 31-bit maximum", length)
		}
		if off+12+int(length) > len(data) {
			t.Fatalf("PNG chunk at offset %d overflows file (len=%d, total=%d)", off, length, len(data))
		}
		chunkType := string(data[off+4 : off+8])
		payload := data[off+8 : off+8+int(length)]
		wantCRC := binary.BigEndian.Uint32(data[off+8+int(length) : off+12+int(length)])
		gotCRC := crc32.ChecksumIEEE(data[off+4 : off+8+int(length)])
		if gotCRC != wantCRC {
			t.Fatalf("chunk %q CRC mismatch: got %#08x, want %#08x", chunkType, gotCRC, wantCRC)
		}
		if chunkIndex == 0 && chunkType != "IHDR" {
			t.Fatalf("first PNG chunk = %q; want IHDR", chunkType)
		}
		switch chunkType {
		case "IHDR":
			if len(payload) != 13 {
				t.Fatalf("IHDR length = %d; want 13", len(payload))
			}
			info.width = int(binary.BigEndian.Uint32(payload[0:4]))
			info.height = int(binary.BigEndian.Uint32(payload[4:8]))
			info.bitDepth = payload[8]
			info.colorType = payload[9]
			if payload[10] != 0 || payload[11] != 0 || payload[12] != 0 {
				t.Fatalf("unexpected IHDR compression/filter/interlace: %v", payload[10:13])
			}
		case "IDAT":
			idat.Write(payload)
			info.idatByteCount += len(payload)
		case "iCCP":
			nul := bytes.IndexByte(payload, 0)
			if nul <= 0 || nul+2 >= len(payload) {
				t.Fatalf("malformed iCCP chunk (len=%d)", len(payload))
			}
			if payload[nul+1] != 0 {
				t.Fatalf("unsupported iCCP compression method %d", payload[nul+1])
			}
			zr, err := zlib.NewReader(bytes.NewReader(payload[nul+2:]))
			if err != nil {
				t.Fatalf("iCCP zlib header invalid: %v", err)
			}
			profile, err := io.ReadAll(zr)
			_ = zr.Close()
			if err != nil || len(profile) == 0 {
				t.Fatalf("iCCP zlib inflate failed: err=%v len=%d", err, len(profile))
			}
			info.iccProfile = profile
			info.chunks[chunkType] = payload
		case "IEND":
			if length != 0 {
				t.Fatalf("IEND length = %d; want 0", length)
			}
			sawIEND = true
		default:
			info.chunks[chunkType] = payload
		}
		if chunkType != "IDAT" {
			info.framingBytes += 12 + int(length)
		} else {
			info.framingBytes += 12
		}
		off += 12 + int(length)
		chunkIndex++
		if sawIEND && off != len(data) {
			t.Fatalf("trailing %d bytes after IEND", len(data)-off)
		}
	}
	info.framingBytes += 8 // PNG signature
	if !sawIEND {
		t.Fatal("missing IEND chunk")
	}
	if info.width != wantW || info.height != wantH {
		t.Fatalf("IHDR dimensions = %dx%d; want %dx%d", info.width, info.height, wantW, wantH)
	}
	// Independently verify RFC 1950 zlib stream & Adler-32 trailer.
	zbytes := idat.Bytes()
	if len(zbytes) < 6 {
		t.Fatalf("IDAT zlib stream too short (%d bytes)", len(zbytes))
	}
	if (uint16(zbytes[0])*256+uint16(zbytes[1]))%31 != 0 {
		t.Fatalf("invalid zlib header checksum: %#02x %#02x", zbytes[0], zbytes[1])
	}
	zr, err := zlib.NewReader(bytes.NewReader(zbytes))
	if err != nil {
		t.Fatalf("zlib.NewReader failed: %v", err)
	}
	raw, err := io.ReadAll(zr)
	closeErr := zr.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("zlib inflate/Adler-32 verification failed: read=%v close=%v", err, closeErr)
	}
	if info.bitDepth == 8 && (info.colorType == 2 || info.colorType == 6) {
		bpp := 3
		if info.colorType == 6 {
			bpp = 4
		}
		wantRaw := info.height * (1 + info.width*bpp)
		if len(raw) != wantRaw {
			t.Fatalf("inflated scanline byte count = %d; want %d", len(raw), wantRaw)
		}
	}
	return info
}

func expectedUnpremul(c, a uint8) uint8 {
	if a == 0 {
		return 0
	}
	if a == 255 {
		return c
	}
	v := (uint32(c)*255 + uint32(a>>1)) / uint32(a)
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func TestFastPNGAll32BitLayoutsAndStridePadding(t *testing.T) {
	type layoutCase struct {
		name     string
		info     uint32
		rOff     int
		gOff     int
		bOff     int
		aOff     int
		opaque   bool
		premul   bool
		wantType uint8
	}
	cases := []layoutCase{
		{"32Little_NoneSkipFirst", cgBitmapByteOrder32Little | cgAlphaNoneSkipFirst, 2, 1, 0, -1, true, false, 2},
		{"32Little_PremulFirst", cgBitmapByteOrder32Little | cgAlphaPremultipliedFirst, 2, 1, 0, 3, false, true, 6},
		{"32Little_First", cgBitmapByteOrder32Little | cgAlphaFirst, 2, 1, 0, 3, false, false, 6},
		{"32Little_NoneSkipLast", cgBitmapByteOrder32Little | cgAlphaNoneSkipLast, 3, 2, 1, -1, true, false, 2},
		{"32Little_PremulLast", cgBitmapByteOrder32Little | cgAlphaPremultipliedLast, 3, 2, 1, 0, false, true, 6},
		{"32Little_Last", cgBitmapByteOrder32Little | cgAlphaLast, 3, 2, 1, 0, false, false, 6},
		{"32Big_NoneSkipLast", cgBitmapByteOrder32Big | cgAlphaNoneSkipLast, 0, 1, 2, -1, true, false, 2},
		{"32Big_PremulLast", cgBitmapByteOrder32Big | cgAlphaPremultipliedLast, 0, 1, 2, 3, false, true, 6},
		{"32Big_Last", cgBitmapByteOrder32Big | cgAlphaLast, 0, 1, 2, 3, false, false, 6},
		{"32Big_NoneSkipFirst", cgBitmapByteOrder32Big | cgAlphaNoneSkipFirst, 1, 2, 3, -1, true, false, 2},
		{"32Big_PremulFirst", cgBitmapByteOrder32Big | cgAlphaPremultipliedFirst, 1, 2, 3, 0, false, true, 6},
		{"32Big_First", cgBitmapByteOrder32Big | cgAlphaFirst, 1, 2, 3, 0, false, false, 6},
		{"Default_NoneSkipLast", cgBitmapByteOrderDefault | cgAlphaNoneSkipLast, 0, 1, 2, -1, true, false, 2},
		{"Default_PremulLast", cgBitmapByteOrderDefault | cgAlphaPremultipliedLast, 0, 1, 2, 3, false, true, 6},
		{"Default_NoneSkipFirst", cgBitmapByteOrderDefault | cgAlphaNoneSkipFirst, 1, 2, 3, -1, true, false, 2},
		{"Default_PremulFirst", cgBitmapByteOrderDefault | cgAlphaPremultipliedFirst, 1, 2, 3, 0, false, true, 6},
	}

	dims := []struct {
		name string
		w, h int
		pad  int
	}{
		{"single_stripe_padded", 67, 53, 20},
		{"multi_stripe_odd_padded", 513, 257, 12},
	}

	for _, d := range dims {
		for _, tc := range cases {
			t.Run(d.name+"/"+tc.name, func(t *testing.T) {
				bpr := d.w*4 + d.pad
				// Exact minimum required length: (h-1)*bpr + w*4 (no trailing padding on last row).
				buf := make([]byte, (d.h-1)*bpr+d.w*4)
				for y := 0; y < d.h; y++ {
					row := buf[y*bpr:]
					for x := 0; x < d.w; x++ {
						r := uint8((x*17 + y*31 + 7) & 0xFF)
						g := uint8((x*23 + y*13 + 53) & 0xFF)
						b := uint8((x*41 + y*7 + 199) & 0xFF)
						a := uint8(255)
						if !tc.opaque {
							switch (x + y) % 7 {
							case 0:
								a = 0
							case 1:
								a = 1
							case 2:
								a = 127
							case 3:
								a = 128
							case 4:
								a = 254
							default:
								a = 255
							}
							if tc.premul && (x+y)%13 != 0 {
								r = uint8((uint32(r)*uint32(a) + 127) / 255)
								g = uint8((uint32(g)*uint32(a) + 127) / 255)
								b = uint8((uint32(b)*uint32(a) + 127) / 255)
							}
							// Deliberately leave some pixels with c > a when (x+y)%13 == 0 to verify clamp-to-255.
						}
						px := row[x*4 : x*4+4]
						px[0], px[1], px[2], px[3] = 0xAA, 0xBB, 0xCC, 0xDD
						px[tc.rOff] = r
						px[tc.gOff] = g
						px[tc.bOff] = b
						if tc.aOff >= 0 {
							px[tc.aOff] = a
						}
					}
					if y < d.h-1 {
						for p := d.w * 4; p < bpr; p++ {
							row[p] = 0xEE // poison stride padding bytes
						}
					}
				}

				data := testCopyCustomPNG(customPNGSpec{
					pixels:         buf,
					width:          d.w,
					height:         d.h,
					bytesPerRow:    bpr,
					bitmapInfo:     tc.info,
					colorSpaceKind: 0,
				})
				if len(data) == 0 {
					t.Fatal("testCopyCustomPNG returned empty data")
				}
				info := verifyPNGStructure(t, data, d.w, d.h)
				if info.colorType != tc.wantType {
					t.Fatalf("IHDR colorType = %d; want %d", info.colorType, tc.wantType)
				}
				if !testVerifyImageIODecodesPNG(data, d.w, d.h) {
					t.Fatal("ImageIO failed to decode PNG")
				}
				decoded, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("png.Decode failed: %v", err)
				}
				// Verify every pixel on single-stripe and dense stride+boundary grid on multi-stripe.
				stepY, stepX := 1, 1
				if d.w*d.h > 10000 {
					stepY, stepX = 7, 11
				}
				checkPoint := func(x, y int) {
					px := buf[y*bpr+x*4 : y*bpr+x*4+4]
					wantR, wantG, wantB := px[tc.rOff], px[tc.gOff], px[tc.bOff]
					wantA := uint8(255)
					if !tc.opaque {
						wantA = px[tc.aOff]
						if tc.premul {
							wantR = expectedUnpremul(wantR, wantA)
							wantG = expectedUnpremul(wantG, wantA)
							wantB = expectedUnpremul(wantB, wantA)
						}
					}
					got := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
					if got != (color.NRGBA{R: wantR, G: wantG, B: wantB, A: wantA}) {
						t.Fatalf("pixel (%d,%d) = %+v; want (%d,%d,%d,%d)", x, y, got, wantR, wantG, wantB, wantA)
					}
				}
				for y := 0; y < d.h; y += stepY {
					for x := 0; x < d.w; x += stepX {
						checkPoint(x, y)
					}
				}
				// Always verify all four corners and stripe boundary rows.
				for _, y := range []int{0, 1, d.h/8 - 1, d.h / 8, d.h/2 - 1, d.h / 2, d.h - 2, d.h - 1} {
					if y >= 0 && y < d.h {
						for _, x := range []int{0, 1, d.w / 2, d.w - 2, d.w - 1} {
							if x >= 0 && x < d.w {
								checkPoint(x, y)
							}
						}
					}
				}
			})
		}
	}
}

func TestFastPNGPremultipliedAlphaExhaustive65536AndRoundTripBound(t *testing.T) {
	// Exhaustively verify all 256x256 (c, a) pairs through native FastPNGData -> Go png.Decode.
	const w, h = 256, 256
	buf := make([]byte, w*h*4)
	for a := 0; a < 256; a++ {
		for c := 0; c < 256; c++ {
			off := (a*w + c) * 4
			buf[off+0] = uint8(c)       // B
			buf[off+1] = uint8(255 - c) // G (exercises c > a clamping too)
			buf[off+2] = uint8(c)       // R
			buf[off+3] = uint8(a)       // A
		}
	}
	data := testCopyCustomPNG(customPNGSpec{
		pixels:         buf,
		width:          w,
		height:         h,
		bytesPerRow:    w * 4,
		bitmapInfo:     cgBitmapByteOrder32Little | cgAlphaPremultipliedFirst,
		colorSpaceKind: 1, // Display P3
	})
	info := verifyPNGStructure(t, data, w, h)
	if _, ok := info.chunks["iCCP"]; !ok {
		t.Fatal("expected iCCP chunk for Display P3")
	}
	// Document counterexample to baseline's hardcoded NSMutableData capacity (idatLen + 256):
	// Display P3 framing (signature + IHDR + iCCP + IDAT header/CRC + IEND) always exceeds 256 bytes.
	if info.framingBytes <= 256 {
		t.Fatalf("Display P3 framingBytes = %d; expected > 256 (baseline capacity under-allocation witness)", info.framingBytes)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	nrgba, ok := decoded.(*image.NRGBA)
	if !ok {
		t.Fatalf("decoded type = %T; want *image.NRGBA", decoded)
	}
	for a := 0; a < 256; a++ {
		for c := 0; c < 256; c++ {
			got := nrgba.NRGBAAt(c, a)
			wantR := expectedUnpremul(uint8(c), uint8(a))
			wantG := expectedUnpremul(uint8(255-c), uint8(a))
			wantB := expectedUnpremul(uint8(c), uint8(a))
			if got != (color.NRGBA{R: wantR, G: wantG, B: wantB, A: uint8(a)}) {
				t.Fatalf("premul(c=%d, a=%d): got %+v; want (%d,%d,%d,%d)", c, a, got, wantR, wantG, wantB, a)
			}
		}
	}
	// Verify counterexample to naive "+/-1 round-trip" claim for small alpha:
	// At a=1, straight u=128 premultiplies to c=1, which unpremultiplies to 255 (error=127).
	c1 := uint8((128*1 + 127) / 255)
	if got := nrgba.NRGBAAt(int(c1), 1).R; got != 255 {
		t.Fatalf("a=1 counterexample: premul(128,1)=%d -> unpremul=%d; want 255", c1, got)
	}
	// Verify tight bound |u' - u| <= ceil(127/a) across all (u, a) in [0..255] x [1..255].
	for a := 1; a <= 255; a++ {
		maxErr := (127 + a - 1) / a
		for u := 0; u <= 255; u++ {
			premulC := uint8((u*a + 127) / 255)
			gotU := int(nrgba.NRGBAAt(int(premulC), a).R)
			diff := gotU - u
			if diff < 0 {
				diff = -diff
			}
			if diff > maxErr {
				t.Fatalf("round-trip bound violated for u=%d a=%d: got=%d diff=%d > ceil(127/a)=%d", u, a, gotU, diff, maxErr)
			}
		}
	}
}

func TestFastPNGHighEntropyMultiChunkExactPixelEquality(t *testing.T) {
	const w, h = 1024, 768
	rng := rand.New(rand.NewSource(42))
	buf := make([]byte, w*h*4)
	rng.Read(buf)
	data := testCopyCustomPNG(customPNGSpec{
		pixels:         buf,
		width:          w,
		height:         h,
		bytesPerRow:    w * 4,
		bitmapInfo:     cgBitmapByteOrder32Little | cgAlphaFirst, // straight BGRA -> lossless exact round-trip
		colorSpaceKind: 1,                                        // Display P3
	})
	info := verifyPNGStructure(t, data, w, h)
	// At most eight stripes each fit 64 KiB plus one 256 KiB overflow chunk.
	// Exceeding that combined capacity forces a second overflow chunk in at least one stripe.
	const oneOverflowCapacity = 8 * (64 + 256) * 1024
	if compressedBytes := info.idatByteCount - 6; compressedBytes <= oneOverflowCapacity {
		t.Fatalf("compressed stripes occupy %d bytes; need more than %d to exercise a second overflow chunk",
			compressedBytes, oneOverflowCapacity)
	}
	if _, ok := info.chunks["iCCP"]; !ok {
		t.Fatal("expected iCCP chunk")
	}
	if !testVerifyImageIODecodesPNG(data, w, h) {
		t.Fatal("ImageIO failed to decode multi-chunk high-entropy PNG")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	nrgba, ok := decoded.(*image.NRGBA)
	if !ok {
		t.Fatalf("decoded type = %T; want *image.NRGBA", decoded)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 4
			want := color.NRGBA{R: buf[off+2], G: buf[off+1], B: buf[off+0], A: buf[off+3]}
			if got := nrgba.NRGBAAt(x, y); got != want {
				t.Fatalf("high-entropy pixel (%d,%d) = %+v; want %+v", x, y, got, want)
			}
		}
	}
}

func TestFastPNGCroppedSubImagePropertyMatrix(t *testing.T) {
	const fullW, fullH = 700, 600
	const bpr = fullW*4 + 24
	buf := make([]byte, fullH*bpr)
	for y := 0; y < fullH; y++ {
		for x := 0; x < fullW; x++ {
			off := y*bpr + x*4
			buf[off+0] = uint8((x*13 + y*3 + 11) & 0xFF) // B
			buf[off+1] = uint8((x*5 + y*19 + 47) & 0xFF) // G
			buf[off+2] = uint8((x*29 + y*7 + 83) & 0xFF) // R
			buf[off+3] = 255
		}
	}
	crops := []struct {
		name       string
		x, y, w, h int
	}{
		{"top_left_1x1", 0, 0, 1, 1},
		{"bottom_right_exact_1x1", fullW - 1, fullH - 1, 1, 1},
		{"bottom_right_block", fullW - 43, fullH - 37, 43, 37},
		{"thin_vertical_strip", 311, 17, 1, 200},
		{"thin_horizontal_strip", 19, 411, 200, 1},
		{"multi_stripe_interior", 93, 117, 513, 321},
	}
	for _, c := range crops {
		t.Run(c.name, func(t *testing.T) {
			data := testCopyCustomPNG(customPNGSpec{
				pixels:         buf,
				width:          fullW,
				height:         fullH,
				bytesPerRow:    bpr,
				bitmapInfo:     cgBitmapByteOrder32Little | cgAlphaNoneSkipFirst,
				colorSpaceKind: 0,
				cropX:          c.x,
				cropY:          c.y,
				cropW:          c.w,
				cropH:          c.h,
			})
			verifyPNGStructure(t, data, c.w, c.h)
			if !testVerifyImageIODecodesPNG(data, c.w, c.h) {
				t.Fatal("ImageIO failed to decode cropped PNG")
			}
			decoded, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("png.Decode failed: %v", err)
			}
			stepY, stepX := 1, 1
			if c.w*c.h > 10000 {
				stepY, stepX = 5, 7
			}
			for y := 0; y < c.h; y += stepY {
				for x := 0; x < c.w; x += stepX {
					off := (c.y+y)*bpr + (c.x+x)*4
					want := color.NRGBA{R: buf[off+2], G: buf[off+1], B: buf[off+0], A: 255}
					got := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
					if got != want {
						t.Fatalf("cropped (%d,%d) -> parent (%d,%d): got %+v; want %+v", x, y, c.x+x, c.y+y, got, want)
					}
				}
			}
		})
	}
}

func TestFastPNGRejects16BitInput(t *testing.T) {
	const w, h = 24, 16
	if data := testCopyCustomPNG(customPNGSpec{
		pixels: make([]byte, w*h*8), width: w, height: h, bytesPerRow: w * 8,
		bitmapInfo: cgBitmapByteOrder16Little | cgAlphaPremultipliedLast, colorSpaceKind: 5,
	}); len(data) != 0 {
		t.Fatalf("fast encoder returned %d bytes for a 16-bit image", len(data))
	}
}

func TestFastPNGFallbacksAndColorSpaces(t *testing.T) {
	t.Run("device_rgb_unnamed_colorspace", func(t *testing.T) {
		const w, h = 32, 24
		buf := make([]byte, w*h*4)
		for i := range buf {
			buf[i] = uint8(i*7 + 3)
		}
		data := testCopyCustomPNG(customPNGSpec{
			pixels: buf, width: w, height: h, bytesPerRow: w * 4,
			bitmapInfo: cgBitmapByteOrder32Little | cgAlphaNoneSkipFirst, colorSpaceKind: 3,
		})
		info := verifyPNGStructure(t, data, w, h)
		if _, ok := info.chunks["sRGB"]; ok {
			t.Fatal("unexpected sRGB chunk on DeviceRGB image")
		}
	})
	t.Run("generic_rgb_linear_iccp", func(t *testing.T) {
		const w, h = 32, 24
		buf := make([]byte, w*h*4)
		data := testCopyCustomPNG(customPNGSpec{
			pixels: buf, width: w, height: h, bytesPerRow: w * 4,
			bitmapInfo: cgBitmapByteOrder32Little | cgAlphaNoneSkipFirst, colorSpaceKind: 2,
		})
		info := verifyPNGStructure(t, data, w, h)
		if _, ok := info.chunks["iCCP"]; !ok {
			t.Fatal("expected iCCP chunk for GenericRGBLinear")
		}
	})
	t.Run("fallback_16bit_rgba", func(t *testing.T) {
		const w, h = 24, 16
		buf := make([]byte, w*h*8)
		for i := 0; i < len(buf); i += 2 {
			binary.LittleEndian.PutUint16(buf[i:], uint16((i*257)&0xFFFF))
		}
		data := testCopyCustomPNG(customPNGSpec{
			allowImageIOFallback: true,
			pixels:               buf, width: w, height: h, bytesPerRow: w * 8,
			bitmapInfo: cgBitmapByteOrder16Little | cgAlphaPremultipliedLast, colorSpaceKind: 5,
		})
		info := verifyPNGStructure(t, data, w, h)
		if info.bitDepth != 16 {
			t.Fatalf("16-bit fallback bitDepth = %d; want 16", info.bitDepth)
		}
	})
	t.Run("fallback_24bit_rgb", func(t *testing.T) {
		const w, h = 24, 16
		buf := make([]byte, w*h*3)
		for i := range buf {
			buf[i] = uint8(i*13 + 5)
		}
		data := testCopyCustomPNG(customPNGSpec{
			allowImageIOFallback: true,
			pixels:               buf, width: w, height: h, bytesPerRow: w * 3,
			bitmapInfo: cgAlphaNone, colorSpaceKind: 7,
		})
		verifyPNGStructure(t, data, w, h)
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("png.Decode 24-bit fallback failed: %v", err)
		}
		got := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA)
		want := color.NRGBA{R: buf[0], G: buf[1], B: buf[2], A: 255}
		if got != want {
			t.Fatalf("24-bit pixel (0,0) = %+v; want %+v", got, want)
		}
	})
	t.Run("fallback_float32_rgba", func(t *testing.T) {
		const w, h = 16, 12
		buf := make([]byte, w*h*16)
		data := testCopyCustomPNG(customPNGSpec{
			allowImageIOFallback: true,
			pixels:               buf, width: w, height: h, bytesPerRow: w * 16,
			bitmapInfo: cgBitmapFloatComponents | cgAlphaPremultipliedLast, colorSpaceKind: 6,
		})
		verifyPNGStructure(t, data, w, h)
	})
	t.Run("marked_opaque_preserves_rgb_color_type", func(t *testing.T) {
		source := testCopyPNG(0, 128, 96)
		marked := testMarkedPNG(source, markupRectangle{left: 0.2, top: 0.2, right: 0.8, bottom: 0.8}, 2.0/96, 0xeb3741, markupShapeRectangle)
		info := verifyPNGStructure(t, marked, 128, 96)
		if info.colorType != 2 {
			t.Fatalf("marked opaque screenshot colorType = %d; want 2 (RGB)", info.colorType)
		}
	})
}

func FuzzFastPNG(f *testing.F) {
	// Curated historical-invariant seeds: 1x1, odd dimensions, stride padding, premul alpha,
	// Display P3 iCCP, and multi-stripe boundary.
	f.Add(uint16(1), uint16(1), uint8(0), uint8(0), uint8(0), []byte{10, 20, 30, 255})
	f.Add(uint16(17), uint16(13), uint8(1), uint8(1), uint8(12), []byte{0, 0, 0, 0, 50, 100, 150, 128, 255, 200, 100, 255})
	f.Add(uint16(65), uint16(65), uint8(2), uint8(0), uint8(4), []byte{255, 0, 128, 1, 200, 100, 50, 128})
	f.Add(uint16(513), uint16(257), uint8(0), uint8(1), uint8(8), []byte{1, 2, 3, 255, 250, 240, 230, 255})

	layouts := []struct {
		info           uint32
		r, g, b, a     int
		opaque, premul bool
	}{
		{cgBitmapByteOrder32Little | cgAlphaNoneSkipFirst, 2, 1, 0, -1, true, false},
		{cgBitmapByteOrder32Little | cgAlphaPremultipliedFirst, 2, 1, 0, 3, false, true},
		{cgBitmapByteOrder32Little | cgAlphaFirst, 2, 1, 0, 3, false, false},
		{cgBitmapByteOrder32Big | cgAlphaNoneSkipLast, 0, 1, 2, -1, true, false},
		{cgBitmapByteOrder32Big | cgAlphaPremultipliedLast, 0, 1, 2, 3, false, true},
		{cgBitmapByteOrder32Big | cgAlphaLast, 0, 1, 2, 3, false, false},
	}

	f.Fuzz(func(t *testing.T, rawW, rawH uint16, layoutIdx, csIdx, pad uint8, seed []byte) {
		w := int(rawW%520) + 1
		h := int(rawH%270) + 1
		// Keep fuzz inputs bounded so each execution stays fast while still reaching multi-stripe (>128K px).
		if w*h > 150000 {
			h = 150000 / w
			if h < 1 {
				h = 1
			}
		}
		lay := layouts[int(layoutIdx)%len(layouts)]
		csKind := int(csIdx % 3) // sRGB, Display P3, GenericRGBLinear
		bpr := w*4 + int(pad%32)
		buf := make([]byte, (h-1)*bpr+w*4)
		if len(seed) == 0 {
			seed = []byte{0x12, 0x34, 0x56, 0xFF}
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				base := (y*w + x) * 4
				off := y*bpr + x*4
				for k := 0; k < 4; k++ {
					buf[off+k] = seed[(base+k)%len(seed)] ^ uint8((x*3+y*5+k*11)&0xFF)
				}
			}
		}
		data := testCopyCustomPNG(customPNGSpec{
			pixels:         buf,
			width:          w,
			height:         h,
			bytesPerRow:    bpr,
			bitmapInfo:     lay.info,
			colorSpaceKind: csKind,
		})
		if len(data) == 0 {
			t.Fatalf("empty PNG for %dx%d layout=%d cs=%d", w, h, layoutIdx, csKind)
		}
		verifyPNGStructure(t, data, w, h)
		if !testVerifyImageIODecodesPNG(data, w, h) {
			t.Fatalf("ImageIO failed to decode %dx%d PNG", w, h)
		}
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("png.Decode failed: %v", err)
		}
		// Spot-check corners + center + stripe boundary pixels against exact spec.
		for _, pt := range [][2]int{
			{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}, {w / 2, h / 2}, {w / 3, h / 3},
		} {
			x, y := pt[0], pt[1]
			px := buf[y*bpr+x*4 : y*bpr+x*4+4]
			wantR, wantG, wantB := px[lay.r], px[lay.g], px[lay.b]
			wantA := uint8(255)
			if !lay.opaque {
				wantA = px[lay.a]
				if lay.premul {
					wantR = expectedUnpremul(wantR, wantA)
					wantG = expectedUnpremul(wantG, wantA)
					wantB = expectedUnpremul(wantB, wantA)
				}
			}
			got := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
			if got != (color.NRGBA{R: wantR, G: wantG, B: wantB, A: wantA}) {
				t.Fatalf("pixel (%d,%d) mismatch: got %+v, want (%d,%d,%d,%d)", x, y, got, wantR, wantG, wantB, wantA)
			}
		}
	})
}
