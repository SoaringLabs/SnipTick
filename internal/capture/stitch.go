package capture

import (
	"image"
	"math/bits"
)

// Keep in sync with scroll_stitch_darwin.m. Store only one canvas, two
// sets of row signatures and bounded voting scratch, never a frame backlog.
const (
	bands           = 12
	samples         = 8
	maxScrollPixels = 32 << 20
	maxSide         = 16383
)

type ScrollResult uint8

const (
	Added ScrollResult = iota
	Still
	Lost
	Limit
	Invalid
)

type rowSignature struct {
	band   [bands]uint32
	raw    uint32
	detail uint16
}

type Stitcher struct {
	canvas            image.RGBA
	previous, current []rowSignature
	index, votes      []int
}

func (s *Stitcher) MaxHeight() int {
	if s.canvas.Stride == 0 {
		return 0
	}
	return min(maxSide, maxScrollPixels/(s.canvas.Stride/4))
}
func (s *Stitcher) Height() int { return s.canvas.Rect.Dy() }

// Image returns a borrowed view. It remains valid until the next Append.
func (s *Stitcher) Image() *image.RGBA { return &s.canvas }

func CanStitch(w, h int) bool {
	return w >= 64 && h >= 64 && w <= maxSide && h <= maxSide && w*h <= maxScrollPixels
}

func (s *Stitcher) Append(src *image.RGBA) ScrollResult { return s.appendFrame(src, false) }

// AppendDIB samples a borrowed top-down Windows DIB in place. Only the new
// rows at a verified seam need channel conversion, none on a still screen.
func (s *Stitcher) AppendDIB(pix []byte, w, h int) ScrollResult {
	if !CanStitch(w, h) || len(pix) != w*h*4 {
		return Invalid
	}
	return s.appendFrame(&image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, true)
}
func (s *Stitcher) appendFrame(src *image.RGBA, bgra bool) ScrollResult {
	if src == nil {
		return Invalid
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if !CanStitch(w, h) || src.Stride < 4*w || (s.Height() > 0 && (w*4 != s.canvas.Stride || h != len(s.current))) {
		return Invalid
	}
	if s.Height() == 0 {
		s.canvas.Stride = 4 * w
		s.previous = make([]rowSignature, h)
		s.current = make([]rowSignature, h)
		s.index = make([]int, 1<<bits.Len(uint(h*4-1)))
		s.votes = make([]int, 2*h+1)
	}
	sampleRows(s.current, src, bgra)
	delta, seam := h, 0
	if s.Height() > 0 {
		delta, seam = s.offset()
	}
	if delta == 0 {
		return Still
	}
	if delta < 0 {
		return Lost
	}
	height := s.Height() + delta
	if height > s.MaxHeight() {
		return Limit
	}
	n := height * s.canvas.Stride
	if n > cap(s.canvas.Pix) {
		target := min(s.MaxHeight()*s.canvas.Stride, max(n, cap(s.canvas.Pix)*3/2))
		pix := make([]byte, n, target)
		copy(pix, s.canvas.Pix[:(height-h+seam)*s.canvas.Stride])
		s.canvas.Pix = pix
	} else {
		s.canvas.Pix = s.canvas.Pix[:n]
	}
	// Replacing the tail at a verified seam preserves the first header and
	// most recent footer, even when both stay put during the scroll.
	tail := s.canvas.Pix[(height-h+seam)*s.canvas.Stride:]
	if bgra { // AppendDIB validates the tight stride.
		CopyBGRA(tail, src.Pix[seam*src.Stride:])
	} else if src.Stride == s.canvas.Stride {
		copy(tail, src.Pix[seam*src.Stride:])
	} else {
		for y := seam; y < h; y++ {
			copy(tail, src.Pix[y*src.Stride:y*src.Stride+s.canvas.Stride])
			tail = tail[s.canvas.Stride:]
		}
	}
	s.canvas.Rect = image.Rect(0, 0, w, height)
	s.current, s.previous = s.previous, s.current
	return Added
}

// Sampling bands independently tolerates hover changes and blinking carets.
// Ignore scrollbars. If any text edges are present, let only details vote.
func sampleRows(rows []rowSignature, src *image.RGBA, bgra bool) {
	red, blue := 0, 2
	if bgra {
		red, blue = 2, 0
	}
	w := src.Rect.Dx()
	var columns [bands * samples]int
	for i := range columns {
		columns[i] = 4 * ((4 + i) * w / (8 + bands*samples))
	}
	detail := false
	for y := range rows {
		r := &rows[y]
		r.detail = 0
		r.raw = 2166136261
		row := src.Pix[y*src.Stride : y*src.Stride+w*4]
		for b := range bands {
			hash := uint32(2166136261)
			prior := 0
			for i := range samples {
				k := columns[b*samples+i]
				p := row[k : k+3]
				v := (int(p[0]) + 2*int(p[1]) + int(p[2])) / 4
				if i != 0 && abs(v-prior) >= 24 {
					r.detail |= 1 << b
					detail = true
				}
				prior = v
				hash = (hash ^ (uint32(p[red]) | uint32(p[1])<<8 | uint32(p[blue])<<16)) * 16777619
			}
			r.band[b] = hash
			r.raw = (r.raw ^ hash) * 16777619
		}
	}
	if detail {
		for i := range rows {
			for b := range bands {
				if rows[i].detail&(1<<b) == 0 {
					rows[i].band[b] = 0
				}
			}
		}
	}
}
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (s *Stitcher) offset() (int, int) {
	last, next := s.previous, s.current
	h := len(last)
	changes, changed := 0, 0
	var moving uint16
	for y := range h {
		before := changed
		for b := range bands {
			if last[y].band[b] != next[y].band[b] {
				changed++
				moving |= 1 << b
			}
		}
		if before != changed {
			changes++
		}
	}
	if changed <= max(9, h/6) {
		return 0, 0
	}
	var stationary [2]uint16
	clear(s.votes)
	mask := uint32(len(s.index) - 1)
	for b := range bands {
		clear(s.index)
		for y := range h {
			// Windows can bitmap-scale one source row into several adjacent
			// rows. Vote once at the start of each run, still rejecting hashes
			// that occur in separate runs (ambiguous repeated content).
			hash := last[y].band[b]
			if hash == 0 || y > 0 && hash == last[y-1].band[b] {
				continue
			}
			slot := (hash ^ (hash >> 16)) & mask
			if s.index[slot] != 0 {
				s.index[slot] = -1
			} else {
				s.index[slot] = y + 1
			}
		}
		for y := range h {
			hash := next[y].band[b]
			if hash == 0 || y > 0 && hash == next[y-1].band[b] {
				continue
			}
			from := s.index[(hash^(hash>>16))&mask] - 1
			if from < 0 || hash != last[from].band[b] {
				continue
			}
			if from != y {
				s.votes[h+from-y]++
			} else if y >= h/6 && y < h/3 {
				stationary[0] |= 1 << b
			} else if y >= 2*h/3 && y < 5*h/6 {
				stationary[1] |= 1 << b
			}
		}
	}
	best, second, dy := 0, 0, 0
	for i, v := range s.votes {
		if v > best {
			second, best, dy = best, v, i-h
		} else if v > second {
			second = v
		}
	}
	count := bits.OnesCount16
	if best == 0 && changes < h/2 && changed <= h*bands/16 && count(stationary[0]|stationary[1]) >= 2 {
		return 0, 0
	}
	stable := count(stationary[0] & stationary[1] & moving)
	if changes < 2*h/3 && stable >= 2 && stable*2 >= count(moving) {
		return 0, 0
	}
	if best < max(5, changes/32) || second*2 >= best || dy > 2*h/3 {
		return -1, 0
	}
	// Local video playback mustn't be mistaken for scrolling.
	fixed := 0
	for b := range bands {
		if moving&(1<<b) == 0 {
			continue
		}
		n := 0
		for y := h / 12; y < h-h/12; y++ {
			hash := next[y].band[b]
			if next[y].detail&(1<<b) == 0 || hash != last[y].band[b] || (y+dy >= 0 && y+dy < h && hash == last[y+dy].band[b]) {
				continue
			}
			n++
			if n >= max(4, h/32) {
				fixed++
				break
			}
		}
	}
	if fixed >= 2 && fixed*2 > count(moving) {
		return 0, 0
	}
	if dy < 0 {
		overlap := h + dy
		good, bad := 0, 0
		for y := overlap / 8; y < overlap-overlap/8; y++ {
			for b := range bands {
				v := last[y].band[b]
				if v == 0 || v == next[y].band[b] {
					continue
				}
				if v == next[y-dy].band[b] {
					good++
				} else {
					bad++
				}
			}
		}
		if good >= max(5, overlap/32) && good > bad {
			return 0, 0
		}
		return -1, 0
	}
	return findSeam(last, next, dy)
}

func findSeam(last, next []rowSignature, dy int) (int, int) {
	const segments = 12
	overlap := len(next) - dy
	var yes, no [segments]int
	var columns uint16
	for y := range overlap {
		i := y * segments / overlap
		for b := range bands {
			v := next[y].band[b]
			if v == last[y].band[b] {
				continue
			}
			if v == last[y+dy].band[b] {
				yes[i]++
				columns |= 1 << b
			} else {
				no[i]++
			}
		}
	}
	supported, matches, misses, dist, seam := 0, 0, 0, overlap, 0
	for i := range segments {
		matches += yes[i]
		misses += no[i]
		if yes[i] < 2 || yes[i] < 2*no[i] {
			continue
		}
		supported++
		if i == 0 || i == segments-1 {
			continue
		}
		y := (2*i + 1) * overlap / (2 * segments)
		if d := abs(y - overlap/2); d < dist {
			dist, seam = d, y
		}
	}
	if supported < 3 || dist == overlap || bits.OnesCount16(columns) < 2 || matches < max(6, overlap/8) || matches*2 < misses {
		return -1, 0
	}
	// Prefer a whole run of identical rows, including low contrast colors.
	run := 0
	dist = overlap
	for y := overlap / 8; y < overlap-overlap/8; y++ {
		if next[y].raw == last[y+dy].raw {
			run++
		} else {
			run = 0
		}
		if d := abs(y - 2 - overlap/2); run >= 6 && d < dist {
			dist, seam = d, y-2
		}
	}
	return dy, seam
}
