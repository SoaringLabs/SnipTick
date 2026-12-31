package markup

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/capture"
)

func TestDetectionAfterRecroppingNeverExposesPreviousMasks(t *testing.T) {
	crop := image.Rect(11, 9, 470, 203)
	masks := []image.Rectangle{image.Rect(1, 7, 101, 55), image.Rect(233, 79, 371, 174)}
	makeFrame := func(c color.RGBA) *Document {
		src := fixture(488, 225)
		d := NewDocument(src, 1.5)
		for i, r := range masks {
			draw.Draw(src, r, image.NewUniform(c), image.Point{}, draw.Src)
			d.Add(Mark{Tool: Redact, A: r.Min, B: r.Max, Style: Style{Solid: i == 0}, Automatic: i == 1})
		}
		d.Region = crop
		frozen := d.Freeze()
		d.Marks[0].Tool = Select
		return frozen
	}
	a, b := makeFrame(color.RGBA{255, 0, 0, 255}), makeFrame(color.RGBA{0, 255, 255, 255})
	b.Marks = append(b.Marks, Mark{Tool: Text, A: pt(130, 22), B: pt(312, 42), Text: "Local note", Style: DefaultStyles().Tools[Text]})
	for _, limit := range []int{1600, 271, 79} {
		before, after := a.DetectionImage(limit), b.DetectionImage(limit)
		if before == nil || after == nil || before.Rect != after.Rect || !bytes.Equal(before.Pix, after.Pix) {
			t.Fatalf("masked pixels or local note affected AI input at limit %d", limit)
		}
		if limit == 1600 && (before.Rect.Size() != crop.Size() || before.RGBAAt(120, 88) != a.Source.RGBAAt(120+crop.Min.X, 88+crop.Min.Y)) {
			t.Fatal("public pixels or crop geometry changed")
		}
	}
	if a.Marks[1].Style.Solid || a.Source.RGBAAt(240, 90).R != 255 {
		t.Fatal("preparing the request changed the user's mask style or image")
	}
}

func TestExportAcrossTileEdges(t *testing.T) {
	src := fixture(2370, 1430)
	d := NewDocument(src, 1.25)
	d.Region = image.Rect(48, 51, 2350, 1420)
	styles := DefaultStyles().Tools
	for _, m := range []Mark{
		{Tool: Rectangle, A: pt(960, 1020), B: pt(1260, 1224)},
		{Tool: Rectangle, A: pt(2244, 1300), B: pt(2330, 1410)},
		{Tool: Ellipse, A: pt(1002, 1002), B: pt(1360, 1260)},
		{Tool: Arrow, A: pt(80, 1024), B: pt(1290, 1024)},
		{Tool: Arrow, A: pt(1414, 1130), B: pt(1016, 802)},
		{Tool: Pen, A: pt(990, 788), B: pt(1400, 912), Points: []image.Point{pt(990, 808), pt(1062, 788), pt(1220, 912), pt(1400, 878)}},
		{Tool: Text, A: pt(980, 166), B: pt(1290, 270), Text: "Export over a tile"},
	} {
		m.Style = styles[m.Tool]
		d.Add(m)
	}
	dst := d.Freeze().Export()
	source := capture.Crop(src, d.Region)
	view := transform{x: -float32(d.Region.Min.X), y: -float32(d.Region.Min.Y), zoom: 1}
	bitmap := ui.NewBitmap(source)
	want := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.ImageRegion(bitmap, ui.Rect{}, r, ui.ImageOptions{})
			for _, m := range d.Marks {
				d.paintMark(p, view, m)
			}
		})
	}, d.Region.Dx(), d.Region.Dy(), 1)
	// The rasterizer may round control points differently after translation,
	// but no pixels beyond the antialiased perimeter may be lost at a seam.
	var changed, large int
	for y := range dst.Rect.Dy() {
		for x := range dst.Rect.Dx() {
			a, b := dst.RGBAAt(x, y), want.RGBAAt(x, y)
			if a == b {
				continue
			}
			changed++
			if abs(int(a.R)-int(b.R)) > 9 || abs(int(a.G)-int(b.G)) > 9 || abs(int(a.B)-int(b.B)) > 9 {
				if large < 3 {
					t.Logf("at %d,%d got %v, want %v", x, y, a, b)
				}
				large++
			}
		}
	}
	if large > 8 || changed > 320 {
		t.Errorf("tiled output diverged from a single pass at %d pixels (%d substantial)", changed, large)
	}
}

func TestExportPrivacyBlockSampling(t *testing.T) {
	src := fixture(811, 509)
	for _, r := range []image.Rectangle{image.Rect(41, 55, 807, 494), image.Rect(41, 55, 44, 59), image.Rect(41, 55, 42, 60), image.Rect(41, 56, 249, 88)} {
		d := NewDocument(src, 1.5)
		d.Region = image.Rect(11, 17, 808, 508)
		d.Add(Mark{Tool: Redact, A: r.Min, B: r.Max})
		got := d.Export()
		expected := capture.Crop(src, d.Region)
		blocks := mosaic(src, r)
		bounds := r.Sub(d.Region.Min)
		if blocks == nil {
			draw.Draw(expected, bounds, image.NewUniform(color.RGBA{24, 26, 32, 255}), image.Point{}, draw.Src)
		} else {
			for y := range r.Dy() {
				for x := range r.Dx() {
					expected.SetRGBA(bounds.Min.X+x, bounds.Min.Y+y, blocks.RGBAAt(x*blocks.Rect.Dx()/r.Dx(), y*blocks.Rect.Dy()/r.Dy()))
				}
			}
		}
		if !bytes.Equal(got.Pix, expected.Pix) {
			t.Errorf("incorrect block sampling at %s", r)
		}
	}
}

func BenchmarkExport4K(b *testing.B) {
	src := fixture(3840, 2160)
	styles := DefaultStyles().Tools
	for _, tc := range []struct {
		name string
		mark Mark
	}{
		{"smallRectangle", Mark{Tool: Rectangle, A: pt(1000, 965), B: pt(1230, 1140)}},
		{"longArrow", Mark{Tool: Arrow, A: pt(110, 1020), B: pt(3700, 1310)}},
		{"largeRectangle", Mark{Tool: Rectangle, A: pt(210, 86), B: pt(3670, 2080)}},
		{"diagonal", Mark{Tool: Arrow, A: pt(210, 86), B: pt(3670, 2080)}},
		{"largeEllipse", Mark{Tool: Ellipse, A: pt(210, 86), B: pt(3670, 2080)}},
		{"largePen", Mark{Tool: Pen, A: pt(210, 86), B: pt(3670, 2080), Points: []image.Point{pt(210, 86), pt(240, 1980), pt(2234, 1410), pt(3670, 2080)}}},
		{"largeMask", Mark{Tool: Redact, A: pt(18, 40), B: pt(3790, 2054)}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			d := NewDocument(src, 1.25)
			d.Region = src.Rect
			m := tc.mark
			m.Style = styles[m.Tool]
			d.Add(m)
			b.ReportAllocs()
			for b.Loop() {
				_ = d.Export()
			}
		})
	}
}

func TestStraightLineFollowsBothEndpoints(t *testing.T) {
	src := fixture(780, 510)
	d := NewDocument(src, 1.25)
	d.Region = image.Rect(8, 5, 770, 506)
	for _, ends := range [][2]image.Point{
		{pt(35, 40), pt(695, 420)}, {pt(725, 39), pt(35, 432)}, {pt(698, 419), pt(63, 43)},
		{pt(491, 439), pt(491, 59)}, {pt(160, 208), pt(690, 208)},
	} {
		a, b := ends[0], ends[1]
		d.Marks = []Mark{{Tool: Arrow, A: a, B: b, Style: Style{RGB: 0xeb3741, Width: 4, Heads: 0}}}
		output := d.Export()
		for _, n := range []int{0, 1, 2, 3, 4} {
			at := a.Add(b.Sub(a).Mul(n).Div(4)).Sub(d.Region.Min)
			c := output.RGBAAt(at.X, at.Y)
			if c.R < 220 || c.G > 90 {
				t.Errorf("missing %v -> %v at %v: %v", a, b, at, c)
			}
		}
		if a.X != b.X && a.Y != b.Y {
			corner := pt((a.X+b.X)/2, min(a.Y, b.Y))
			if got := output.RGBAAt(corner.X-d.Region.Min.X, corner.Y-d.Region.Min.Y); got != src.RGBAAt(corner.X, corner.Y) {
				t.Errorf("unexpected axis-aligned line at %v", corner)
			}
		}
	}
}

func TestLargePathsMatchPreview(t *testing.T) {
	// A nonzero crop origin catches applying a display offset twice.
	const w, h = 1440, 880
	src := image.NewRGBA(image.Rect(0, 0, w+75, h+93))
	draw.Draw(src, src.Bounds(), image.White, image.Point{}, draw.Src)
	d := NewDocument(src, 1.25)
	d.Region = image.Rect(41, 60, w+41, h+60)
	style := Style{RGB: 0x171b24, Width: 4}
	view := transform{x: -41, y: -60, zoom: 1}
	for _, name := range []string{"line", "arrow", "two-head", "reverse", "rect", "ellipse", "pen"} {
		t.Run(name, func(t *testing.T) {
			m := Mark{Tool: Arrow, A: pt(83, 109), B: pt(1390, 898), Style: style}
			switch name {
			case "arrow":
				m.Style.Heads = 1
			case "two-head":
				m.Style.Heads = 2
			case "reverse":
				m.A, m.B = m.B, m.A
				m.Style.Heads = 1
			case "rect":
				m.Tool = Rectangle
			case "ellipse":
				m.Tool = Ellipse
			case "pen":
				m.Tool = Pen
				m.Points = []image.Point{m.A, pt(394, 755), pt(466, 180), pt(805, 845), pt(860, 166), m.B}
			}
			d.Marks = []Mark{m}
			result := d.Export()
			preview := ui.Render(func(c *ui.Context) {
				ui.Box(c).Fill().Background(ui.RGB(255, 255, 255)).Draw(func(p *ui.Painter, _ ui.Rect) { d.paintMark(p, view, m) })
			}, w, h, 1)
			saveFixture(t, "preview-"+name, preview)
			saveFixture(t, "output-"+name, result)
			// Compare actual ink, independently of different antialiasing kernels.
			// A complete stroke cannot disappear or shift even one source pixel.
			coverage := func(a, b *image.RGBA) (ink, miss int) {
				for y := range h {
					for x := range w {
						if a.Pix[y*a.Stride+4*x] > 135 {
							continue
						}
						ink++
						if b.Pix[y*b.Stride+4*x] > 232 {
							miss++
						}
					}
				}
				return
			}
			outInk, missing := coverage(result, preview)
			uiInk, extra := coverage(preview, result)
			t.Logf("weighted pixels export=%d preview=%d, unmatched=%d and %d", outInk, uiInk, missing, extra)
			if min(outInk, uiInk) < 1600 || max(outInk, uiInk) > min(outInk, uiInk)*108/100 || missing+extra > max(outInk, uiInk)/200 {
				t.Error("differing stroke geometry")
			}
		})
	}
}

func TestVectorExportClipsAndPreservesOrder(t *testing.T) {
	src := fixture(1380, 1080)
	d := NewDocument(src, 2)
	d.Region = image.Rect(320, 212, 1170, 921)
	frame := Mark{Tool: Rectangle, A: pt(390, 244), B: pt(1280, 934), Style: Style{Width: 2, RGB: 0x5145cd}}
	d.Add(frame)
	pen := Mark{Tool: Arrow, A: pt(40, 0), B: pt(1350, 914), Style: Style{Width: 4, RGB: 0xeb3741}}
	d.Add(pen)
	mask := Mark{Tool: Redact, A: pt(580, 312), B: pt(710, 580), Style: Style{Solid: true}}
	d.Add(mask)
	d.Add(pen)
	result := d.Export()
	check := func(p image.Point, want color.RGBA) {
		t.Helper()
		if b := result.RGBAAt(p.X-d.Region.Min.X, p.Y-d.Region.Min.Y); b != want {
			t.Errorf("%s: got %v, want %v", p, b, want)
		}
	}
	check(pt(411, 245), color.RGBA{81, 69, 205, 255})
	check(pt(391, 246), color.RGBA{235, 55, 65, 255})
	check(pt(640, 419), color.RGBA{24, 26, 32, 255})
	check(pt(390, 400), color.RGBA{81, 69, 205, 255})
	check(pt(735, 789), src.RGBAAt(735, 789))
}
