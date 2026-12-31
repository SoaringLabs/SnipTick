package capture

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/adler32"
	"hash/crc32"
	"image"
	"runtime"
	"sync"
)

// A screenshot has three meaningful channels and lots of repeated scanlines.
// image/png's general encoder scores all five PNG filters on every pixel. The
// capture hot path samples each row and only produces the winning filter. A
// few independent deflate blocks share one standards-compliant zlib stream.
type pngStripe struct {
	data        bytes.Buffer
	writer      *flate.Writer
	buf         []byte
	sum         uint32
	transparent bool
	length      int
}

var stripePool = sync.Pool{New: func() any {
	s := new(pngStripe)
	s.writer, _ = flate.NewWriter(&s.data, flate.BestSpeed)
	return s
}}

func (s *pngStripe) reuse() {
	if s.data.Cap() > 2<<20 {
		s.data = bytes.Buffer{}
	}
	if cap(s.buf) > 256<<10 {
		s.buf = nil
	}
	stripePool.Put(s)
}

func (s *pngStripe) compress(img *image.RGBA, top, bottom int, final bool) {
	s.data.Reset()
	s.transparent = false
	s.writer.Reset(&s.data)
	hash := adler32.New()
	lineSize := img.Rect.Dx()*3 + 1
	s.length = (bottom - top) * lineSize
	n := min(s.length, max(lineSize, 65536))
	if cap(s.buf) < n {
		s.buf = make([]byte, n)
	}
	batch := s.buf[:0:n]
	emit := func() {
		// bytes.Buffer and its deflater cannot fail a write.
		_, _ = hash.Write(batch)
		_, _ = s.writer.Write(batch)
		batch = batch[:0]
	}
	for y := top; y < bottom; y++ {
		if len(batch)+lineSize > cap(batch) {
			emit()
		}
		off := len(batch)
		batch = batch[:off+lineSize]
		row := batch[off:]
		start := (y - img.Rect.Min.Y) * img.Stride
		src := img.Pix[start : start+4*img.Rect.Dx()]
		var prev []byte
		if y > img.Rect.Min.Y {
			prev = img.Pix[start-img.Stride : start-img.Stride+len(src)]
		}
		if !encodeRow(row, src, prev) {
			s.transparent = true
			return
		}
	}
	emit()
	s.sum = hash.Sum32()
	if final {
		_ = s.writer.Close()
	} else {
		// Z_SYNC_FLUSH ends on a byte boundary with BFINAL=0. The next
		// compressor starts with an empty history and never references ours.
		_ = s.writer.Flush()
	}
}

func delta(a, b byte) int {
	d := int(int8(a - b))
	if d < 0 {
		return -d
	}
	return d
}

// Check every alpha byte in the same pass as the RGB filter. An additional
// sequential Opaque call would read 32 MiB before the first 4K row could
// be compressed. A single non-opaque pixel selects the lossless fallback.
func encodeRow(dst, src, prev []byte) bool {
	alpha := byte(255)
	// Hash-free, bounded sampling. Prefer Up when neighboring rows are
	// identical and Sub on gradients. Leave already-compressible flat regions
	// and fine text alone when differencing does not give a clear win.
	step := max(1, len(src)/(4*48)) * 4
	var left, up, samples int
	for i := 5; i < len(src); i += step {
		samples++
		left += delta(src[i], src[i-4])
		if prev != nil {
			up += delta(src[i], prev[i])
		}
	}
	switch {
	case prev != nil && up < samples*10 && up <= left:
		dst[0] = 2
		dst = dst[1:]
		for len(dst) >= 3 && len(src) >= 4 && len(prev) >= 4 {
			alpha &= src[3]
			dst[0], dst[1], dst[2] = src[0]-prev[0], src[1]-prev[1], src[2]-prev[2]
			dst, src, prev = dst[3:], src[4:], prev[4:]
		}
	case left > 0 && left < samples*6:
		dst[0] = 1
		dst = dst[1:]
		var r, g, b byte
		for len(dst) >= 3 && len(src) >= 4 {
			alpha &= src[3]
			dst[0], dst[1], dst[2] = src[0]-r, src[1]-g, src[2]-b
			r, g, b = src[0], src[1], src[2]
			dst, src = dst[3:], src[4:]
		}
	default:
		dst[0] = 0
		dst = dst[1:]
		for len(dst) >= 3 && len(src) >= 4 {
			alpha &= src[3]
			dst[0], dst[1], dst[2] = src[0], src[1], src[2]
			dst, src = dst[3:], src[4:]
		}
	}
	return alpha == 255
}

func appendPNGChunk(data []byte, kind string, body []byte) []byte {
	be := binary.BigEndian
	data = be.AppendUint32(data, uint32(len(body)))
	pos := len(data)
	data = append(data, kind...)
	data = append(data, body...)
	return be.AppendUint32(data, crc32.ChecksumIEEE(data[pos:]))
}

// The Adler-32 of two concatenated filtered scanline sequences. The second
// sequence starts with A=1 and must include the old A in every partial sum.
func concatAdler(a, b uint32, n int) uint32 {
	const mod = 65521
	low := (uint64(a&65535) + uint64(b&65535) + mod - 1) % mod
	high := (uint64(a>>16) + uint64(b>>16) + (uint64(a&65535)+mod-1)*uint64(n)) % mod
	return uint32(high<<16 | low)
}

func encodeOpaque(img *image.RGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	const maxWorkers = 4
	workers := min(h, maxWorkers, max(1, runtime.GOMAXPROCS(0)-1), 1+(w*h-1)/(512<<10))
	var parts [maxWorkers]*pngStripe
	var group sync.WaitGroup
	for i := range workers {
		s := stripePool.Get().(*pngStripe)
		parts[i] = s
		y := img.Rect.Min.Y + i*h/workers
		end := img.Rect.Min.Y + (i+1)*h/workers
		if i == workers-1 {
			s.compress(img, y, end, true)
		} else {
			group.Go(func() { s.compress(img, y, end, false) })
		}
	}
	group.Wait()
	// Size the persistent PNG exactly. A full-size output buffer per screenshot
	// would stay alive in history and the preview long after the encoder exits.
	n := 6
	sum := uint32(1)
	for _, s := range parts[:workers] {
		if s.transparent {
			for _, r := range parts[:workers] {
				r.reuse()
			}
			return nil
		}
		n += s.data.Len()
		sum = concatAdler(sum, s.sum, s.length)
	}
	out := make([]byte, 0, 8+25+13+12+n+12)
	out = append(out, "\x89PNG\r\n\x1a\n"...)
	be := binary.BigEndian
	var ihdr [13]byte
	be.PutUint32(ihdr[:], uint32(w))
	be.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 2
	out = appendPNGChunk(out, "IHDR", ihdr[:])
	out = appendPNGChunk(out, "sRGB", []byte{0})
	out = be.AppendUint32(out, uint32(n))
	pos := len(out)
	out = append(out, "IDAT\x78\x01"...)
	for _, s := range parts[:workers] {
		out = append(out, s.data.Bytes()...)
		s.reuse()
	}
	out = be.AppendUint32(out, sum)
	out = be.AppendUint32(out, crc32.ChecksumIEEE(out[pos:]))
	return appendPNGChunk(out, "IEND", nil)
}
