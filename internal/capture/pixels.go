// Package capture contains the pixel-space editing and export pipeline used
// by the Windows capture surface. It has no dependency on a window server.
package capture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math/bits"
	"sync"

	xdraw "golang.org/x/image/draw"
)

// MaxPixels bounds both the long screenshot canvas and clipboard conversions.
const MaxPixels = 64 << 20

func ValidSize(w, h int) bool { return w > 0 && h > 0 && w <= MaxPixels/h }

func Crop(src *image.RGBA, r image.Rectangle) *image.RGBA {
	r = r.Intersect(src.Bounds())
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(img, img.Bounds(), src, r.Min, draw.Src)
	return img
}

func ScaledSize(w, h, mw, mh int) (int, int) {
	if w < 1 || h < 1 || mw < 1 || mh < 1 {
		return 0, 0
	}
	if w <= mw && h <= mh {
		return w, h
	}
	if w*mh > h*mw {
		return mw, max(1, (h*mw+w/2)/w)
	}
	return max(1, (w*mh+h/2)/h), mh
}

func Thumbnail(src image.Image, mw, mh int) *image.RGBA {
	b := src.Bounds()
	w, h := ScaledSize(b.Dx(), b.Dy(), mw, mh)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	}
	return dst
}

// CopyBGRA converts one row or an entire contiguous screenshot in a single
// pass. The same primitive handles both directions. The source may equal
// the destination. Desktop DIB alpha is reserved, so always emit opaque pixels.
func CopyBGRA(dst, src []byte) {
	// On x64 and arm64 each conversion is a byte swap and a rotate.
	swizzle := func(v uint32) uint32 { return bits.RotateLeft32(bits.ReverseBytes32(v), -8) | 0xff000000 }
	le := binary.LittleEndian
	// Four independent pixels per loop let the CPU overlap loads and stores.
	for len(src) >= 16 && len(dst) >= 16 {
		a, b, c, d := le.Uint32(src), le.Uint32(src[4:]), le.Uint32(src[8:]), le.Uint32(src[12:])
		le.PutUint32(dst, swizzle(a))
		le.PutUint32(dst[4:], swizzle(b))
		le.PutUint32(dst[8:], swizzle(c))
		le.PutUint32(dst[12:], swizzle(d))
		dst, src = dst[16:], src[16:]
	}
	for len(src) >= 4 && len(dst) >= 4 {
		le.PutUint32(dst, swizzle(le.Uint32(src)))
		dst, src = dst[4:], src[4:]
	}
}
func SwapBGRA(pix []byte) { CopyBGRA(pix, pix) }

type encoderPool struct{ pool sync.Pool }

func (s *encoderPool) Get() *png.EncoderBuffer  { v, _ := s.pool.Get().(*png.EncoderBuffer); return v }
func (s *encoderPool) Put(v *png.EncoderBuffer) { s.pool.Put(v) }

var pngPool encoderPool

func Encode(img image.Image) ([]byte, error) {
	b := img.Bounds()
	if !ValidSize(b.Dx(), b.Dy()) {
		return nil, errors.New("invalid screenshot dimensions")
	}
	if img, ok := img.(*image.RGBA); ok && b.Dx() <= 65536 {
		if data := encodeOpaque(img); data != nil {
			return data, nil
		}
	}
	var out bytes.Buffer
	// A new buffer per image avoids aliasing a live preview or history write.
	out.Grow(min(2<<20, b.Dx()*b.Dy()/3))
	e := png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &pngPool}
	if err := e.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// DecodeClipboardPNG prepares the bitmap fallback for a synced screenshot.
// The original PNG is offered separately to applications that support it.
func DecodeClipboardPNG(data []byte) *image.RGBA {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !ValidSize(cfg.Width, cfg.Height) {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if rgba, ok := img.(*image.RGBA); ok {
		// image/png decodes opaque truecolor directly into RGBA.
		return rgba
	}
	// CF_DIB discards alpha. Composite window shadows and transparent
	// corners onto white before converting to opaque BGRA.
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Over)
	return rgba
}

// DIB writes an opaque bottom-up CF_DIB into an already allocated transfer
// block. It honors subimage origins and strides without copying a whole screen.
func DIB(dest []byte, src *image.RGBA) bool {
	r := src.Bounds()
	w, h := r.Dx(), r.Dy()
	if !ValidSize(w, h) || len(dest) != 40+w*h*4 {
		return false
	}
	clear(dest[:40])
	le := binary.LittleEndian
	le.PutUint32(dest, 40)
	le.PutUint32(dest[4:], uint32(w))
	le.PutUint32(dest[8:], uint32(h))
	le.PutUint16(dest[12:], 1)
	le.PutUint16(dest[14:], 32)
	le.PutUint32(dest[20:], uint32(w*h*4))
	row := w * 4
	for y := 0; y < h; y++ {
		start := src.PixOffset(r.Min.X, r.Max.Y-1-y)
		s := src.Pix[start : start+row]
		dst := dest[40+y*row : 40+(y+1)*row]
		CopyBGRA(dst, s)
	}
	return true
}
