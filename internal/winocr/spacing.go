package winocr

import (
	"image"
	"strings"
	"unicode"
)

// The bilingual recognizer often joins adjacent English words, even when
// a space is clearly visible. Only restore a boundary where the source has
// a wide run of paper between two recognized characters. Keep each center
// in sync so privacy rectangles still index the original screenshot.
func restoreWordGaps(src *image.RGBA, line Line) Line {
	if len(line.Centers) < 2 || line.Box.Dx() < 8 || !line.Box.In(src.Rect) {
		return line
	}
	chars := []rune(line.Text)
	if len(chars) != len(line.Centers) {
		return line
	}
	hasWestern := false
	for _, ch := range chars {
		if unicode.Is(unicode.Latin, ch) || decimal(ch) {
			hasWestern = true
			break
		}
	}
	if !hasWestern {
		return line
	}
	// Code and addresses often use a monospaced face. Its spacing on either
	// side of punctuation is not an instruction to split a token.
	address := strings.ContainsAny(line.Text, "@/\\_")
	b := line.Box
	var bins [32]int
	lightness := func(p []byte) int { return (int(p[0])*54 + int(p[1])*183 + int(p[2])*19) >> 8 }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		p := src.Pix[src.PixOffset(b.Min.X, y):]
		for i := 0; i < b.Dx()*4; i += 4 {
			bins[lightness(p[i:])>>3]++
		}
	}
	mode := 0
	for k, v := range bins {
		if v > bins[mode] {
			mode = k
		}
	}
	if bins[mode]*3 < b.Dx()*b.Dy() {
		return line
	}
	paper := mode*8 + 4
	// Scale the contrast cutoff for subdued, dark-mode secondary labels.
	cutoff := 0
	for i, n := range bins {
		if n*50 >= b.Dx()*b.Dy() {
			cutoff = max(cutoff, absDiff(i, mode)*8)
		}
	}
	if cutoff < 32 {
		return line
	}
	cutoff = max(18, cutoff*27/100)
	ink := make([]bool, b.Dx())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := src.Pix[src.PixOffset(b.Min.X, y):]
		for i := range ink {
			if !ink[i] && absDiff(lightness(row[i*4:]), paper) >= cutoff {
				ink[i] = true
			}
		}
	}
	minGap := max(2, (b.Dy()*21+50)/100)
	var centers []float32
	var result strings.Builder
	index, from := 1, 0
	for x := 0; x < len(ink); {
		if ink[x] {
			x++
			continue
		}
		start := x
		for x < len(ink) && !ink[x] {
			x++
		}
		if start == 0 || x == len(ink) || x-start < minGap {
			continue
		}
		mid := float32(start+x)/2 + float32(b.Min.X)
		for index < len(chars) && line.Centers[index] < mid {
			index++
		}
		if index == len(chars) {
			break
		}
		if index <= from || mid <= line.Centers[index-1] {
			continue
		}
		a, z := chars[index-1], chars[index]
		if unicode.IsSpace(a) || unicode.IsSpace(z) {
			continue
		}
		western := func(r rune) bool { return unicode.Is(unicode.Latin, r) || decimal(r) }
		switch {
		case unicode.Is(unicode.Han, a) && western(z):
			if x-start < minGap*2 {
				continue
			}
		case address:
			continue
		case decimal(a) && decimal(z):
			// Do not infer a space from the side bearings around a narrow "1".
			// A real gap and a full group on both sides are required. Dotted
			// addresses and mixed alphanumeric identifiers remain intact.
			// CTC centers snap to discrete steps. With a full-width digit
			// on each side they can be a step closer than the visible ink.
			minAdvance := float32(b.Dy()) * .625
			if a == '1' || z == '1' {
				minAdvance = float32(b.Dy()) * .75
			}
			if x-start < max(minGap, (b.Dy()+2)/4) || line.Centers[index]-line.Centers[index-1] < minAdvance || !numberBoundary(chars, index) {
				continue
			}
		case (a == '·' || a == '•') && western(z):
		case unicode.In(a, unicode.Latin) && unicode.In(z, unicode.Latin):
			if line.Centers[index]-line.Centers[index-1] < float32(x-start)+1 {
				continue
			}
		default:
			continue
		}
		if centers == nil {
			centers = make([]float32, 0, len(chars)+4)
		}
		centers = append(centers, line.Centers[from:index]...)
		centers = append(centers, mid)
		result.WriteString(string(chars[from:index]))
		result.WriteByte(' ')
		from = index
	}
	if from != 0 {
		line.Centers = append(centers, line.Centers[from:]...)
		result.WriteString(string(chars[from:]))
		line.Text = result.String()
	}
	return line
}
func absDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}

func decimal(v rune) bool { return v >= '0' && v <= '9' }
func numberBoundary(chars []rune, index int) bool {
	// Restrict the search to plausible phone / decimal groups.
	start, end := index, index
	for start > 0 && decimal(chars[start-1]) && index-start <= 19 {
		start--
	}
	for end < len(chars) && decimal(chars[end]) && end-start <= 19 {
		end++
	}
	if end-start > 19 || index-start < 3 || end-index < 3 {
		return false
	}
	identifier := func(v rune) bool { return unicode.Is(unicode.Latin, v) || v == '.' || v == '-' || v == '_' }
	return !(start > 0 && identifier(chars[start-1]) || end < len(chars) && identifier(chars[end]))
}
