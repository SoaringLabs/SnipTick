package winocr

import (
	"cmp"
	"errors"
	"image"
	"image/draw"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"
)

type Line struct {
	Box   image.Rectangle
	Text  string
	Score float32
	// Horizontal CTC character centers in original image coordinates.
	Centers []float32
}
type Result struct {
	Text       string
	Lines      []Line
	Confidence float32
}

const (
	maxBoxes      = 1500
	maxTileWidth  = 1920
	maxTileHeight = 1344
	tileOverlap   = 104
)

func (e *Engine) Recognize(src *image.RGBA) (Result, error) {
	if src == nil || src.Rect.Empty() {
		return Result{}, errors.New("empty OCR source")
	}
	r := src.Bounds()
	var boxes []image.Rectangle
	for _, y := range splits(r.Min.Y, r.Max.Y, maxTileHeight) {
		for _, x := range splits(r.Min.X, r.Max.X, maxTileWidth) {
			roi := image.Rect(x, y, min(r.Max.X, x+maxTileWidth), min(r.Max.Y, y+maxTileHeight))
			found, err := e.detect(src, roi)
			if err != nil {
				return Result{}, err
			}
			for _, box := range found {
				boxes = mergeBox(boxes, box)
				if len(boxes) >= maxBoxes {
					break
				}
			}
			if len(boxes) >= maxBoxes {
				break
			}
		}
		if len(boxes) >= maxBoxes {
			break
		}
	}
	if len(boxes) == 0 && r.Dy() <= 120 && r.Dx() >= 12 {
		boxes = append(boxes, r)
	}
	result, err := e.recognizeBoxes(src, boxes)
	if err != nil {
		return Result{}, err
	}
	return Assemble(result), nil
}

// Share a band at every boundary so letters near a tile edge have context.
func splits(a, b, size int) []int {
	starts := []int{a}
	for a+size < b {
		a += size - tileOverlap
		starts = append(starts, a)
	}
	return starts
}
func mergeBox(boxes []image.Rectangle, r image.Rectangle) []image.Rectangle {
	for i, b := range boxes {
		inter := r.Intersect(b)
		if inter.Empty() {
			continue
		}
		ia := inter.Dx() * inter.Dy()
		n, m := r.Dx()*r.Dy(), b.Dx()*b.Dy()
		if ia*5 >= min(n, m)*3 {
			if n > m {
				boxes[i] = r
			}
			return boxes
		}
		// A long line may have been cut by a vertical tile boundary.
		if inter.Dy()*4 >= max(r.Dy(), b.Dy())*3 && inter.Dx() >= tileOverlap/2 {
			boxes[i] = r.Union(b)
			return boxes
		}
	}
	return append(boxes, r)
}

func pixels(src *image.RGBA, area image.Rectangle, w, h, stride int, out []float32) {
	tmp := image.NewRGBA(image.Rect(0, 0, w, h))
	if area.Dx() == w && area.Dy() == h {
		draw.Draw(tmp, tmp.Rect, src, area.Min, draw.Src)
	} else {
		xdraw.ApproxBiLinear.Scale(tmp, tmp.Rect, src, area, draw.Src, nil)
	}
	n := stride * h
	for y := range h {
		row := tmp.Pix[y*tmp.Stride:]
		off := y * stride
		for x := range w {
			p := row[x*4 : x*4+3]
			out[off+x] = float32(p[2])*(2./255) - 1
			out[n+off+x] = float32(p[1])*(2./255) - 1
			out[2*n+off+x] = float32(p[0])*(2./255) - 1
		}
	}
}

func (e *Engine) detect(src *image.RGBA, area image.Rectangle) ([]image.Rectangle, error) {
	// Keep fine desktop type readable. Very wide or tall selections are tiled
	// above, instead of shrinking a whole page to thumbnail resolution.
	longer := max(area.Dx(), area.Dy())
	scale := min(2.25, 1280./float64(longer), max(1., 896./float64(longer)))
	side := func(n int) int { return max(32, 32*int(math.Round(float64(n)*scale/32))) }
	w, h := side(area.Dx()), side(area.Dy())
	input := make([]float32, 3*w*h)
	pixels(src, area, w, h, w, input)
	var boxes []image.Rectangle
	err := e.run(&e.detector, input, [4]int64{1, 3, int64(h), int64(w)}, func(shape []int64, output []float32) error {
		if len(shape) != 4 || shape[0] != 1 || shape[1] != 1 || shape[2] != int64(h) || shape[3] != int64(w) {
			return errors.New("invalid detector output")
		}
		boxes = components(output, w, h, area)
		return nil
	})
	return boxes, err
}

// The detection head predicts shrunken text interiors. Walk connected pixels
// once and expand by a fraction of area/perimeter, not a fixed pixel count.
// Area and score filters reject isolated antialiasing noise.
func components(prob []float32, w, h int, area image.Rectangle) []image.Rectangle {
	const threshold = .30
	seen := make([]byte, w*h)
	stack := make([]int, 0, 2048)
	boxes := make([]image.Rectangle, 0, 32)
	for idx, v := range prob {
		if v < threshold || seen[idx] != 0 {
			continue
		}
		stack = append(stack[:0], idx)
		seen[idx] = 1
		left, top, right, bottom := w, h, 0, 0
		var score float32
		for next := 0; next < len(stack); next++ {
			k := stack[next]
			x, y := k%w, k/w
			left = min(left, x)
			right = max(right, x+1)
			top = min(top, y)
			bottom = max(bottom, y+1)
			score += prob[k]
			for a := max(0, y-1); a <= min(h-1, y+1); a++ {
				for b := max(0, x-1); b <= min(w-1, x+1); b++ {
					j := a*w + b
					if seen[j] == 0 && prob[j] >= threshold {
						seen[j] = 1
						stack = append(stack, j)
					}
				}
			}
		}
		width, height := right-left, bottom-top
		if width < 3 || height < 2 || len(stack) < 9 || score < float32(len(stack))*.5 {
			continue
		}
		d := float64(width*height) * 1.55 / (2 * float64(width+height))
		dx := max(1, int(math.Round(d)))
		dy := max(1, int(math.Round(d*.86)))
		x0, y0 := max(0, left-dx), max(0, top-dy)
		x1, y1 := min(w, right+dx), min(h, bottom+dy)
		r := image.Rect(x0*area.Dx()/w, y0*area.Dy()/h, (x1*area.Dx()+w-1)/w, (y1*area.Dy()+h-1)/h)
		if r.Dx() < 3 || r.Dy() < 4 {
			continue
		}
		boxes = append(boxes, r.Add(area.Min))
		if len(boxes) >= maxBoxes {
			break
		}
	}
	return boxes
}

func (e *Engine) recognizeBoxes(src *image.RGBA, boxes []image.Rectangle) ([]Line, error) {
	const height = 48
	width := func(b image.Rectangle) int { return min(2304, (b.Dx()*height+b.Dy()-1)/b.Dy()) }
	slices.SortFunc(boxes, func(a, b image.Rectangle) int { return cmp.Compare(width(a), width(b)) })
	lines := make([]Line, 0, len(boxes))
	for len(boxes) > 0 {
		// Dynamically bound the batch so the CTC result and intermediate
		// activations do not balloon when a line spans an entire monitor.
		count := 1
		for count < min(6, len(boxes)) && width(boxes[count])*(count+1) <= 3072 {
			count++
		}
		batch := boxes[:count]
		boxes = boxes[count:]
		w := max(320, (width(batch[count-1])+7)&^7)
		stride := w * height * 3
		values := make([]float32, count*stride)
		for i, r := range batch {
			pixels(src, r, width(r), height, w, values[i*stride:(i+1)*stride])
		}
		err := e.run(&e.recognizer, values, [4]int64{int64(count), 3, height, int64(w)}, func(shape []int64, output []float32) error {
			if len(shape) != 3 || int(shape[0]) != count || int(shape[2]) != len(e.chars) {
				return errors.New("invalid recognizer output")
			}
			n := len(output) / count
			for i, box := range batch {
				detected := decode(e.chars, output[i*n:(i+1)*n], box, float32(w)/float32(width(box)))
				if detected.Text != "" && detected.Score >= .46 {
					lines = append(lines, restoreWordGaps(src, detected))
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return lines, nil
}

func decode(chars []string, out []float32, box image.Rectangle, padding float32) Line {
	var text strings.Builder
	line := Line{Box: box}
	prev := 0
	classes := len(chars)
	steps := len(out) / classes
	for i := range steps {
		row := out[i*classes : (i+1)*classes]
		k := 0
		score := row[0]
		for j, s := range row {
			if s > score {
				score = s
				k = j
			}
		}
		if k != 0 && k != prev {
			x := min(1, (float32(i)+.5)*padding/float32(steps))
			c := chars[k]
			if text.Len() != 0 || strings.TrimSpace(c) != "" {
				text.WriteString(c)
				for range c {
					line.Centers = append(line.Centers, float32(box.Min.X)+x*float32(box.Dx()))
					line.Score += score
				}
			}
		}
		prev = k
	}
	if len(line.Centers) > 0 {
		line.Score /= float32(len(line.Centers))
	}
	line.Text = strings.TrimRightFunc(text.String(), unicode.IsSpace)
	line.Centers = line.Centers[:utf8.RuneCountInString(line.Text)]
	return line
}

// Assemble orders independently detected runs into visual rows. Avoid
// comparing with a non-transitive Y tolerance in the sorting predicate.
func Assemble(lines []Line) Result {
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.Box.Min.Y+a.Box.Max.Y, b.Box.Min.Y+b.Box.Max.Y) })
	var out strings.Builder
	var score float32
	var chars int
	for i := 0; i < len(lines); {
		first := lines[i].Box
		j := i + 1
		for j < len(lines) {
			other := lines[j].Box
			if other.Min.Y+other.Max.Y-first.Min.Y-first.Max.Y > min(first.Dy(), other.Dy())*2/3 {
				break
			}
			j++
		}
		slices.SortStableFunc(lines[i:j], func(a, b Line) int { return cmp.Compare(a.Box.Min.X, b.Box.Min.X) })
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		for k, run := range lines[i:j] {
			if k > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(run.Text)
			count := utf8.RuneCountInString(run.Text)
			score += run.Score * float32(count)
			chars += count
		}
		i = j
	}
	return Result{Text: out.String(), Lines: lines, Confidence: score / float32(max(1, chars))}
}
