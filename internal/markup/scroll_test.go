package markup

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/capture"
)

func TestScrollPreviewOwnershipAndTail(t *testing.T) {
	var p ScrollPreview
	src := fixture(469, 2000)
	if p.Tail(nil, 150, 300) != nil || p.Tail(src, 0, 300) != nil {
		t.Fatal("invalid preview")
	}
	var last *image.RGBA
	var snapshot []byte
	for _, bottom := range []int{301, 403, 762, 1682, 1800, 1973} {
		part := src.SubImage(image.Rect(30, 4, 430, bottom)).(*image.RGBA)
		next := p.Tail(part, 100, 200)
		if last != nil && (last == next || !bytes.Equal(last.Pix, snapshot)) {
			t.Fatal("changed a frame still in use")
		}
		tail := part.Rect
		// 400 to 100 pixels. Round the visible height to whole output
		// pixels and keep the last row aligned to the newest content.
		shown := min(200, (tail.Dy()+2)/4)
		tail.Min.Y = max(tail.Min.Y, tail.Max.Y-4*shown)
		want := capture.Thumbnail(part.SubImage(tail), 100, 200)
		if want.Rect != next.Rect || !bytes.Equal(next.Pix, want.Pix) {
			t.Fatalf("tail mismatch at height %d: got %v, want %v", bottom, next.Rect, want.Rect)
		}
		last, snapshot = next, bytes.Clone(next.Pix)
	}
	if allocs := testing.AllocsPerRun(10, func() { p.Tail(src, 100, 200) }); allocs != 0 {
		t.Fatalf("per-frame preview allocations: %v", allocs)
	}
}

func BenchmarkScrollPreview(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 1920, 8300))
	var p ScrollPreview
	p.Tail(src, 368, 900)
	p.Tail(src, 368, 900)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		p.Tail(src, 368, 900)
	}
}

func TestScrollOpeningShowsLiveWindow(t *testing.T) {
	o := NewScrollOverlay(image.Rect(100, 70, 580, 370), 1, rect(0, 0, 800, 500), func(s string) string { return s })
	img := ui.NewTester(o.View, 800, 500).Image()
	if _, _, _, a := img.At(220, 160).RGBA(); a != 0 {
		t.Fatalf("scroll opening is opaque (alpha %d)", a)
	}
	if _, _, _, a := img.At(40, 160).RGBA(); a == 0 {
		t.Fatal("missing exterior shade")
	}
}
