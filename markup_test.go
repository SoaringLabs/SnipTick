//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

const testMarkupRed = 0xeb3741

func TestMarkedPNGDrawsAnUnfilledRectangleAtFullResolution(t *testing.T) {
	const width, height = 200, 160
	source := testCopyPNG(0, width, height)
	marked := testMarkedPNG(source, markupRectangle{left: 0.2, top: 0.125, right: 0.6, bottom: 0.375}, 2.0/height, testMarkupRed, markupShapeRectangle)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	if result.Bounds() != image.Rect(0, 0, width, height) || !hasPNGChunk(marked, "sRGB") {
		t.Fatalf("marked screenshot has bounds %v and sRGB=%t", result.Bounds(), hasPNGChunk(marked, "sRGB"))
	}
	ink := color.NRGBA{R: markupRectangleRed, G: markupRectangleGreen, B: markupRectangleBlue, A: 255}
	for _, point := range []image.Point{{X: 75, Y: 20}, {X: 75, Y: 59}, {X: 40, Y: 39}, {X: 119, Y: 39}} {
		if got := color.NRGBAModel.Convert(result.At(point.X, point.Y)); got != ink {
			t.Errorf("outline at %v = %v; want %v", point, got, ink)
		}
	}
	for _, point := range []image.Point{{X: 75, Y: 19}, {X: 75, Y: 60}, {X: 75, Y: 39}, {X: 75, Y: 120}} {
		got := color.NRGBAModel.Convert(result.At(point.X, point.Y))
		want := color.NRGBAModel.Convert(original.At(point.X, point.Y))
		if got != want {
			t.Errorf("untouched pixel at %v = %v; want %v", point, got, want)
		}
	}
}

func TestMarkedPNGPreservesWideGamutAndTransparency(t *testing.T) {
	const width, height = 160, 120
	source := testCopyPNG(1, width, height)
	marked := testMarkedPNG(source, markupRectangle{left: 0.25, top: 0.25, right: 1, bottom: 1}, 2.0/height, testMarkupRed, markupShapeRectangle)
	if !hasPNGChunk(marked, "iCCP") || !testVerifyImageIODecodesPNG(marked, width, height) {
		t.Fatal("marked screenshot lost its Display P3 profile or could not be decoded by ImageIO")
	}
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []image.Point{{X: 1, Y: 1}, {X: 5, Y: 5}} {
		if got, want := result.At(point.X, point.Y), original.At(point.X, point.Y); got != want {
			t.Errorf("unmarked alpha pixel at %v = %v; want %v", point, got, want)
		}
	}
	if _, _, _, alpha := result.At(width-1, height-1).RGBA(); alpha != 0xffff {
		t.Errorf("outline at the lower right edge has alpha %#x; want opaque", alpha)
	}
}

func TestMarkedPNGRejectsMissingImageOrInvalidRectangle(t *testing.T) {
	valid := markupRectangle{left: 0.1, top: 0.2, right: 0.7, bottom: 0.9}
	if testMarkedPNG([]byte("invalid PNG"), valid, 0.02, testMarkupRed, markupShapeRectangle) != nil {
		t.Fatal("accepted an invalid source PNG")
	}
	source := testCopyPNG(0, 40, 30)
	for _, rect := range []markupRectangle{
		{},
		{left: 0.2, top: 0.3, right: 0.2, bottom: 0.5},
		{left: -0.2, top: 0.3, right: 0.4, bottom: 0.5},
		{left: 0.2, top: 0.3, right: 0.4, bottom: 1.1},
	} {
		if testMarkedPNG(source, rect, 0.02, testMarkupRed, markupShapeRectangle) != nil {
			t.Errorf("accepted invalid rectangle %+v", rect)
		}
	}
	for _, strokeFraction := range []float64{0, -0.02, math.NaN(), math.Inf(1)} {
		if testMarkedPNG(source, valid, strokeFraction, testMarkupRed, markupShapeRectangle) != nil {
			t.Errorf("accepted invalid stroke fraction %v", strokeFraction)
		}
	}
}

func TestMarkedPNGPreservesSixteenBitChannels(t *testing.T) {
	source := image.NewNRGBA64(image.Rect(0, 0, 40, 28))
	pixel := color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff}
	source.SetNRGBA64(1, 1, pixel)
	var data bytes.Buffer
	if err := png.Encode(&data, source); err != nil {
		t.Fatal(err)
	}
	marked := testMarkedPNG(data.Bytes(), markupRectangle{left: 0.25, top: 0.25, right: 0.75, bottom: 0.75}, 2.0/28, testMarkupRed, markupShapeRectangle)
	result, err := png.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBA64Model.Convert(result.At(1, 1)); got != pixel {
		t.Errorf("unmarked sixteen-bit pixel = %v; want %v", got, pixel)
	}
}

func TestMarkedPNGUsesChosenColorAndScaledStroke(t *testing.T) {
	const width, height = 200, 160
	const displayedShortSide = 80.0
	source := testCopyPNG(0, width, height)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	rect := markupRectangle{left: 0.2, top: 0.125, right: 0.6, bottom: 0.375}
	for _, preset := range []struct {
		name       string
		points     float64
		rgb        uint32
		wantPixels int
		wantColor  color.NRGBA
	}{
		{"thin blue", 1, 0x2488e8, 2, color.NRGBA{R: 36, G: 136, B: 232, A: 255}},
		{"medium green", 2, 0x28a662, 4, color.NRGBA{R: 40, G: 166, B: 98, A: 255}},
		{"thick white", 4, 0xffffff, 8, color.NRGBA{R: 255, G: 255, B: 255, A: 255}},
		{"thin red", 1, testMarkupRed, 2, color.NRGBA{R: 235, G: 55, B: 65, A: 255}},
		{"medium amber", 2, 0xf4b52c, 4, color.NRGBA{R: 244, G: 181, B: 44, A: 255}},
		{"thick black", 4, 0x20232a, 8, color.NRGBA{R: 32, G: 35, B: 42, A: 255}},
	} {
		t.Run(preset.name, func(t *testing.T) {
			data := testMarkedPNG(source, rect, preset.points/displayedShortSide, preset.rgb, markupShapeRectangle)
			marked, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			const x, top = 75, 20
			for y := top; y < top+preset.wantPixels; y++ {
				if got := color.NRGBAModel.Convert(marked.At(x, y)); got != preset.wantColor {
					t.Errorf("stroke pixel at (%d, %d) = %v; want %v", x, y, got, preset.wantColor)
				}
			}
			for _, y := range []int{top - 1, top + preset.wantPixels} {
				got := color.NRGBAModel.Convert(marked.At(x, y))
				want := color.NRGBAModel.Convert(original.At(x, y))
				if got != want {
					t.Errorf("unmarked pixel at (%d, %d) = %v; want %v", x, y, got, want)
				}
			}
		})
	}
}

func TestMarkedPNGDrawsCircleAndEllipseOutlines(t *testing.T) {
	const width, height = 200, 160
	source := testCopyPNG(0, width, height)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		name   string
		bounds image.Rectangle
	}{
		{"circle", image.Rect(40, 40, 120, 120)},
		{"ellipse", image.Rect(40, 40, 160, 100)},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			const strokePixels = 4
			const greenRGB = 0x28a662
			green := color.NRGBA{R: 40, G: 166, B: 98, A: 255}
			bounds := fixture.bounds
			rect := markupRectangle{
				left:   float64(bounds.Min.X) / width,
				top:    float64(bounds.Min.Y) / height,
				right:  float64(bounds.Max.X) / width,
				bottom: float64(bounds.Max.Y) / height,
			}
			data := testMarkedPNG(source, rect, float64(strokePixels)/height, greenRGB, markupShapeEllipse)
			marked, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if marked.Bounds() != original.Bounds() {
				t.Fatalf("bounds = %v; want %v", marked.Bounds(), original.Bounds())
			}
			center := bounds.Min.Add(image.Pt(bounds.Dx()/2, bounds.Dy()/2))
			for _, point := range []image.Point{
				image.Pt(center.X, bounds.Min.Y+1), image.Pt(center.X, bounds.Max.Y-2),
				image.Pt(bounds.Min.X+1, center.Y), image.Pt(bounds.Max.X-2, center.Y),
			} {
				if got := color.NRGBAModel.Convert(marked.At(point.X, point.Y)); got != green {
					t.Errorf("outline pixel at %v = %v; want %v", point, got, green)
				}
			}
			for _, point := range []image.Point{
				center, bounds.Min, bounds.Max.Sub(image.Pt(1, 1)),
				image.Pt(center.X, bounds.Min.Y-1), image.Pt(center.X, bounds.Min.Y+strokePixels+1),
			} {
				got := color.NRGBAModel.Convert(marked.At(point.X, point.Y))
				want := color.NRGBAModel.Convert(original.At(point.X, point.Y))
				if got != want {
					t.Errorf("untouched pixel at %v = %v; want %v", point, got, want)
				}
			}
		})
	}
}

func TestMarkedPNGCompositesMixedOutlinesInDrawingOrder(t *testing.T) {
	const width, height = 200, 160
	source := testCopyPNG(0, width, height)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	red := color.NRGBA{R: 235, G: 55, B: 65, A: 255}
	green := color.NRGBA{R: 40, G: 166, B: 98, A: 255}
	blue := color.NRGBA{R: 36, G: 136, B: 232, A: 255}
	first := markupTestOutline{markupRectangle{0.1, 0.125, 0.6, 0.625}, 4.0 / height, testMarkupRed, markupShapeRectangle}
	second := markupTestOutline{markupRectangle{0.3, 0.375, 0.7, 0.875}, 8.0 / height, 0x28a662, markupShapeEllipse}
	third := markupTestOutline{markupRectangle{0.75, 0.1, 0.9, 0.375}, 2.0 / height, 0x2488e8, markupShapeRectangle}
	for _, test := range []struct {
		name     string
		outlines []markupTestOutline
		overlap  color.NRGBA
	}{
		{"ellipse over rectangle", []markupTestOutline{first, second, third}, green},
		{"rectangle over ellipse", []markupTestOutline{second, first, third}, red},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := png.Decode(bytes.NewReader(testMarkedPNGWithOutlines(source, test.outlines...)))
			if err != nil {
				t.Fatal(err)
			}
			for _, sample := range []struct {
				x, y int
				want color.Color
			}{
				{30, 23, red}, {30, 24, original.At(30, 24)},
				{100, 134, green}, {100, 129, original.At(100, 129)},
				{160, 17, blue}, {160, 18, original.At(160, 18)},
				{62, 98, test.overlap}, {100, 100, original.At(100, 100)},
			} {
				got := color.NRGBAModel.Convert(result.At(sample.x, sample.y))
				want := color.NRGBAModel.Convert(sample.want)
				if got != want {
					t.Errorf("pixel (%d, %d) = %v; want %v", sample.x, sample.y, got, want)
				}
			}
		})
	}
}
