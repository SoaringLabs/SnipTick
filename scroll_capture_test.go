//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"math/rand/v2"
	"os"
	"slices"
	"sniptick/internal/capture"
	"strings"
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
	got, heights, _ := testScrollStitch(t, frames, scrollWidth, scrollHeight, stride)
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
	got, heights, _ := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if !bytes.Equal(got, want) {
		t.Fatalf("fixed header/footer or whitespace broke stitching, heights %v", heights)
	}
}

func TestScrollStitchAmbiguityAndLimit(t *testing.T) {
	const row = scrollWidth * 4
	pattern := bytes.Repeat(scrollDocument(12), 22)
	frames := append(bytes.Clone(pattern[:240*row]), pattern[5*row:245*row]...)
	got, heights, _ := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if !bytes.Equal(got, pattern[:240*row]) {
		t.Fatalf("ambiguous periodic content extended image %v", heights)
	}
	doc := scrollDocument(16800)
	frames = nil
	for y := 0; y <= 16200; y += 120 {
		frames = append(frames, doc[y*row:(y+scrollHeight)*row]...)
	}
	got, heights, result := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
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
	got, _, result := testScrollStitch(t, append(bytes.Clone(doc), withCaret...), scrollWidth, scrollHeight, row)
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

func TestScrollMarkupEditorLayoutInteractionAndFullResExport(t *testing.T) {
	var failure string
	runOnMainThread(func() { failure = testScrollMarkupEditor() })
	if failure != "" {
		t.Fatalf("native scroll markup editor check failed: %s", failure)
	}
}

func TestScrollMarkupLocalizationsPresent(t *testing.T) {
	raw, err := os.ReadFile("locales/zh-Hans.lproj/Localizable.strings")
	if err != nil {
		t.Fatalf("read zh-Hans Localizable.strings: %v", err)
	}
	content := string(raw)
	for _, key := range []string{
		`"Annotate" =`,
		`"Annotate Long Screenshot" =`,
		`"Long Screenshot Markup" =`,
		`"Long Screenshot Navigator" =`,
		`"Pan and Select" =`,
		`"Fit" =`,
		`"Fit to Width" =`,
	} {
		if !strings.Contains(content, key) {
			t.Errorf("zh-Hans Localizable.strings missing %s", key)
		}
	}
}

func TestScrollStitchFeed(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(600)
	for _, scenario := range []string{"fixed-columns", "hover", "video", "playing-in-place", "combined"} {
		t.Run(scenario, func(t *testing.T) {
			start := bytes.Clone(doc[:scrollHeight*row])
			delta := 32
			if scenario == "playing-in-place" {
				delta = 0
			}
			next := bytes.Clone(doc[delta*row : (delta+scrollHeight)*row])
			for y := 0; y < scrollHeight; y++ {
				i := y * row
				if scenario == "fixed-columns" || scenario == "combined" {
					copy(next[i:i+40*4], start[i:i+40*4])
					copy(next[i+120*4:i+row], start[i+120*4:i+row])
				}
				if (scenario == "hover" || scenario == "combined") && y >= 68 && y < 148 {
					for x := 40; x < 120; x++ {
						next[i+x*4] ^= 4
					}
				}
				if (scenario == "video" || scenario == "playing-in-place" || scenario == "combined") && y >= 76 && y < 136 {
					copy(next[i+40*4:i+120*4], doc[i+320*row+40*4:i+320*row+120*4])
				}
			}
			_, heights, result := testScrollStitch(t, append(start, next...), scrollWidth, scrollHeight, row)
			if heights[1] != scrollHeight+delta || result == 2 {
				t.Fatalf("scroll %d px: result=%d, heights=%v", delta, result, heights)
			}
		})
	}
}

// A moving gradient in a media card can produce more row votes than the text.
func TestScrollStitchFeedGradient(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(420)
	var frames []byte
	for i, delta := range []int{0, 32} {
		frame := bytes.Clone(doc[delta*row : (delta+scrollHeight)*row])
		for y := 48 - delta; y < 190-delta; y++ {
			for x := 0; x < scrollWidth; x++ {
				v := byte(y + delta + i*48 + x/16)
				p := frame[y*row+x*4:]
				p[0], p[1], p[2] = v, v, v
			}
		}
		frames = append(frames, frame...)
	}
	got, heights, result := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 0 || heights[1] != 272 || !bytes.Equal(got[190*row:], doc[190*row:272*row]) {
		t.Fatalf("moving gradient displaced feed, result=%d heights=%v", result, heights)
	}
	card := got[48*row : 190*row]
	if !bytes.Equal(card, frames[48*row:190*row]) && !bytes.Equal(card, frames[(scrollHeight+16)*row:(scrollHeight+158)*row]) {
		t.Fatal("seam split the animated card across two playback frames")
	}
}

func TestScrollStitchRejectsUnrelatedFrameWithMovingWidget(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(720)
	next := bytes.Clone(doc[480*row:])
	copy(next[96*row:144*row], doc[128*row:176*row])
	got, _, result := testScrollStitch(t, append(bytes.Clone(doc[:240*row]), next...), scrollWidth, scrollHeight, row)
	if result != 2 || !bytes.Equal(got, doc[:240*row]) {
		t.Fatalf("unrelated frame accepted, result=%d", result)
	}
}

func TestScrollStitchStationaryFeedWithPanningMedia(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(800)
	for _, card := range []struct{ top, height int }{{60, 104}, {24, 104}, {112, 104}, {40, 160}, {24, 192}} {
		var frames []byte
		for step := 0; step < 5; step++ {
			frame := bytes.Clone(doc[:scrollHeight*row])
			start := 300 + step*16
			copy(frame[card.top*row:(card.top+card.height)*row], doc[start*row:])
			frames = append(frames, frame...)
		}
		got, heights, result := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
		if result != 1 || !bytes.Equal(got, frames[:scrollHeight*row]) {
			t.Errorf("stationary feed with card %+v: result=%d heights=%v", card, result, heights)
		}
	}
}

func TestScrollStitchBeyondPreviousFrameAndReturn(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(800)
	var frames []byte
	for _, y := range []int{0, 100, 200, 300, 200, 100, 0} {
		frames = append(frames, doc[y*row:(y+scrollHeight)*row]...)
	}
	got, _, result := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 2 || !bytes.Equal(got, doc[:540*row]) {
		t.Fatal("overshoot must preserve the last match")
	}
	for _, y := range []int{300, 350} {
		frames = append(frames, doc[y*row:(y+scrollHeight)*row]...)
	}
	got, _, result = testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 0 || !bytes.Equal(got, doc[:590*row]) {
		t.Fatal("return to last match did not resume cleanly")
	}
}

func TestScrollStitchAnimatedCardEdges(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(480)
	frame := bytes.Clone(doc[:scrollHeight*row])
	for y := 20; y < 90; y++ {
		for _, x := range []int{10, 148} {
			copy(frame[y*row+x*4:y*row+(x+2)*4], doc[(y+240)*row+x*4:])
		}
	}
	got, _, result := testScrollStitch(t, append(bytes.Clone(doc[:scrollHeight*row]), frame...), scrollWidth, scrollHeight, row)
	if result != 1 || !bytes.Equal(got, doc[:scrollHeight*row]) {
		t.Fatalf("animated card edges interrupted capture, result=%d", result)
	}
}

func TestScrollStitchFalseReverseMatchAndRecovery(t *testing.T) {
	const row = scrollWidth * 4
	doc := scrollDocument(800)
	start := doc[80*row : 320*row]
	jump := bytes.Clone(doc[480*row : 720*row])
	// A repeated card suggests a 32 px reverse scroll on an unrelated page.
	copy(jump[96*row:144*row], start[64*row:112*row])
	frames := append(bytes.Clone(start), jump...)
	got, _, result := testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 2 || !bytes.Equal(got, start) {
		t.Errorf("false reverse match should signal lost alignment, result=%d", result)
	}

	frames = append(frames, start...)
	frames = append(frames, doc[48*row:288*row]...)
	got, _, result = testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 1 || !bytes.Equal(got, start) {
		t.Errorf("genuine reverse scroll should stay idle, result=%d", result)
	}
	frames = append(frames, doc[120*row:360*row]...)
	got, _, result = testScrollStitch(t, frames, scrollWidth, scrollHeight, row)
	if result != 0 || !bytes.Equal(got, doc[80*row:360*row]) {
		t.Errorf("capture did not resume from last good frame, result=%d", result)
	}
}

// Exercise the same feed on AppKit and the Windows engine. Comparing every
// output byte catches a misplaced seam that a size-only test would miss.
func testScrollStitch(t *testing.T, frames []byte, w, h, stride int) ([]byte, []int, int) {
	t.Helper()
	want, heights, result := testNativeScrollStitch(frames, w, h, stride)
	var stitch capture.Stitcher
	var got capture.ScrollResult
	for i, height := range heights {
		frame := &image.RGBA{Pix: frames[i*h*stride : (i+1)*h*stride], Stride: stride, Rect: image.Rect(0, 0, w, h)}
		got = stitch.Append(frame)
		if stitch.Height() != height {
			t.Fatalf("frame %d Windows height %d, Mac %d", i, stitch.Height(), height)
		}
	}
	if int(got) != result || !bytes.Equal(stitch.Image().Pix, want) {
		t.Fatalf("scroll output differs on Windows, status %v vs %d", got, result)
	}
	return want, heights, result
}
