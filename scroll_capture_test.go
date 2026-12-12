//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"
)

const scrollWidth, scrollHeight = 160, 240

func scrollDocument(rows int) []byte {
	doc := make([]byte, rows*scrollWidth*4)
	r := rand.New(rand.NewPCG(42, 90))
	for i := 0; i < len(doc); i += 4 {
		doc[i], doc[i+1], doc[i+2], doc[i+3] = byte(r.Uint32()), byte(r.Uint32()), byte(r.Uint32()), 255
	}
	return doc
}

func TestScrollStitchPixelsAndRecovery(t *testing.T) {
	const row, stride = scrollWidth * 4, scrollWidth*4 + 32
	doc := scrollDocument(1200)
	var frames []byte
	for _, offset := range []int{0, 0, 1, 84, 197, 164, 197, 710, 315, 401} {
		for y := 0; y < scrollHeight; y++ {
			p := (y + offset) * row
			frames = append(frames, doc[p:p+row]...)
			frames = append(frames, make([]byte, stride-row)...)
		}
	}
	got, heights, _ := testScrollStitch(frames, scrollWidth, scrollHeight, stride)
	if !slices.Equal(heights, []int{240, 240, 241, 324, 437, 437, 437, 437, 555, 641}) || !bytes.Equal(got, doc[:641*row]) {
		t.Fatalf("duplicate, reverse, lost or recovered frames changed output, heights %v", heights)
	}
}

func TestScrollStitchStickyBarsAndWhitespace(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(1000)
	for y := 0; y < 1000; y++ {
		if y%24 < 13 {
			clear(doc[y*row : (y+1)*row])
		}
	}
	var frames []byte
	for _, offset := range []int{0, 53, 143, 216, 320} {
		frame := bytes.Clone(doc[offset*row : (offset+scrollHeight)*row])
		copy(frame, doc[:22*row])
		copy(frame[(scrollHeight-24)*row:], doc[976*row:])
		frames = append(frames, frame...)
	}
	want := bytes.Clone(doc[:560*row])
	copy(want[536*row:], doc[976*row:])
	got, heights, _ := testScrollStitch(frames, scrollWidth, scrollHeight, row)
	if !bytes.Equal(got, want) {
		t.Fatalf("fixed header/footer or whitespace broke stitching, heights %v", heights)
	}
}

func TestScrollStitchAmbiguityAndLimit(t *testing.T) {
	const row = scrollWidth * 4
	pattern := bytes.Repeat(scrollDocument(12), 22)
	frames := append(bytes.Clone(pattern[:240*row]), pattern[5*row:245*row]...)
	got, heights, _ := testScrollStitch(frames, scrollWidth, scrollHeight, row)
	if !bytes.Equal(got, pattern[:240*row]) {
		t.Fatalf("ambiguous periodic content extended image %v", heights)
	}
	doc := scrollDocument(16800)
	frames = nil
	for y := 0; y <= 16200; y += 120 {
		frames = append(frames, doc[y*row:(y+scrollHeight)*row]...)
	}
	got, heights, result := testScrollStitch(frames, scrollWidth, scrollHeight, row)
	if result != 3 || !bytes.Equal(got, doc[:16320*row]) {
		t.Fatalf("expected last valid image at length limit, result %d, heights %v", result, heights)
	}
}

func TestScrollStitchSmallAnimation(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(scrollHeight)
	withCaret := bytes.Clone(doc)
	for y := 30; y < 48; y++ {
		clear(withCaret[y*row+80 : y*row+96])
	}
	got, _, result := testScrollStitch(append(bytes.Clone(doc), withCaret...), scrollWidth, scrollHeight, row)
	if result != 1 || !bytes.Equal(got, doc) {
		t.Fatalf("caret movement should leave capture idle, result %d", result)
	}
}

func TestScrollPreviewPlacementTailAndRecovery(t *testing.T) {
	var failure int
	runOnMainThread(func() { failure = testScrollPresentation() })
	if failure != 0 {
		t.Fatalf("native scroll presentation check %d failed", failure)
	}
}
