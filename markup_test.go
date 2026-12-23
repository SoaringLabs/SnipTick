//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
)

var mainThreadTasks = make(chan func())

func init() {
	runtime.LockOSThread()
}

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == ocrWorkerArg {
		runOCRWorker()
		return
	}
	exitCode := make(chan int, 1)
	go func() {
		exitCode <- m.Run()
	}()
	for {
		select {
		case fn := <-mainThreadTasks:
			fn()
		case code := <-exitCode:
			os.Exit(code)
		}
	}
}

func runOnMainThread(fn func()) {
	done := make(chan struct{})
	mainThreadTasks <- func() {
		defer close(done)
		fn()
	}
	<-done
}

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

func makeWhiteTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func countNonWhitePixelsInRect(img image.Image, rect image.Rectangle) int {
	b := img.Bounds().Intersect(rect)
	count := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.R < 245 || c.G < 245 || c.B < 245 {
				count++
			}
		}
	}
	return count
}

func TestComposedPNGTextDrawsAtRetinaScaleAndClipsToBounds(t *testing.T) {
	// 800x400 Retina pixels displayed at 400x200 points (pixelsPerPoint = 2.0).
	const width, height = 800, 400
	const displayedShortSide = 200.0
	source := makeWhiteTestPNG(t, width, height)

	text := markupTestText{
		text:       "SNIPTICK 24PT",
		fontFamily: "",
		originX:    0.10,
		originY:    0.15,
		fontSize:   24.0,
		rgb:        0x20232A,
	}
	composed := testComposedPNGWithText(source, displayedShortSide, nil, nil, []markupTestText{text})
	if len(composed) == 0 {
		t.Fatal("testComposedPNGWithText returned nil")
	}
	img, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, width, height) {
		t.Fatalf("bounds = %v; want %dx%d", img.Bounds(), width, height)
	}

	// Text starts at (80, 60) in pixels; at 24pt * 2x = 48px tall it must render ink in top-left band
	// and leave the bottom half completely untouched (verifying top-left origin, not flipped bottom-left).
	topInk := countNonWhitePixelsInRect(img, image.Rect(70, 50, 520, 140))
	if topInk < 400 {
		t.Fatalf("expected substantial rendered text ink in top band, got %d pixels", topInk)
	}
	bottomInk := countNonWhitePixelsInRect(img, image.Rect(0, 220, width, height))
	if bottomInk != 0 {
		t.Fatalf("unexpected ink in lower half (possible Y-origin inversion): %d pixels", bottomInk)
	}

	// Double font size (48pt) should cover significantly more ink pixels than 24pt.
	bigText := text
	bigText.fontSize = 48.0
	bigComposed := testComposedPNGWithText(source, displayedShortSide, nil, nil, []markupTestText{bigText})
	bigImg, err := png.Decode(bytes.NewReader(bigComposed))
	if err != nil {
		t.Fatal(err)
	}
	bigInk := countNonWhitePixelsInRect(bigImg, image.Rect(70, 50, width, 260))
	if bigInk <= topInk*2 {
		t.Fatalf("expected 48pt text (%d px) to scale visibly larger than 24pt (%d px)", bigInk, topInk)
	}

	// Clipping near bottom-right corner must succeed without failing or corrupting unrelated corners.
	edgeText := markupTestText{
		text:       "Clipped Edge Label 文字裁剪",
		fontFamily: "",
		originX:    0.85,
		originY:    0.90,
		fontSize:   28.0,
		rgb:        0x5145CD,
	}
	edgeComposed := testComposedPNGWithText(source, displayedShortSide, nil, nil, []markupTestText{edgeText})
	if len(edgeComposed) == 0 || !testVerifyImageIODecodesPNG(edgeComposed, width, height) {
		t.Fatal("edge-clipped text export failed or produced invalid PNG")
	}
	edgeImg, err := png.Decode(bytes.NewReader(edgeComposed))
	if err != nil {
		t.Fatal(err)
	}
	if got := countNonWhitePixelsInRect(edgeImg, image.Rect(0, 0, 200, 200)); got != 0 {
		t.Fatalf("edge-clipped text leaked into top-left region: %d pixels", got)
	}

	// Invalid coordinates / font size / short side must be rejected cleanly.
	for _, bad := range []markupTestText{
		{text: "", originX: 0.1, originY: 0.1, fontSize: 24, rgb: 0x20232A},
		{text: "bad", originX: -0.1, originY: 0.1, fontSize: 24, rgb: 0x20232A},
		{text: "bad", originX: 1.2, originY: 0.1, fontSize: 24, rgb: 0x20232A},
		{text: "bad", originX: 0.1, originY: 0.1, fontSize: 0, rgb: 0x20232A},
	} {
		if got := testComposedPNGWithText(source, displayedShortSide, nil, nil, []markupTestText{bad}); got != nil {
			t.Errorf("accepted invalid text annotation %+v", bad)
		}
	}
}

func TestComposedPNGTextFallbackRendersMixedLatinAndCJK(t *testing.T) {
	const width, height = 800, 240
	const displayedShortSide = 120.0
	source := makeWhiteTestPNG(t, width, height)

	// Helvetica lacks CJK glyphs; CoreText font fallback must still render both Latin and CJK runs cleanly.
	mixed := markupTestText{
		text:       "Hello 世界标注",
		fontFamily: "Helvetica",
		originX:    0.05,
		originY:    0.20,
		fontSize:   28.0,
		rgb:        0x20232A,
	}
	composed := testComposedPNGWithText(source, displayedShortSide, nil, nil, []markupTestText{mixed})
	if len(composed) == 0 {
		t.Fatal("failed to compose mixed Latin+CJK text with Helvetica")
	}
	img, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	// Left band covers "Hello", right band covers "世界标注".
	latinInk := countNonWhitePixelsInRect(img, image.Rect(35, 30, 180, 140))
	cjkInk := countNonWhitePixelsInRect(img, image.Rect(180, 30, 520, 140))
	if latinInk < 150 {
		t.Fatalf("expected Latin ink pixels in left band, got %d", latinInk)
	}
	if cjkInk < 300 {
		t.Fatalf("expected CJK fallback ink pixels in right band, got %d", cjkInk)
	}

	// Verify Display P3 + alpha preservation with text compositing.
	p3 := testCopyPNG(1, 320, 200)
	p3Composed := testComposedPNGWithText(p3, 100.0, nil, nil, []markupTestText{
		{text: "P3 中文", fontFamily: "", originX: 0.2, originY: 0.3, fontSize: 20, rgb: 0x5145CD},
	})
	if !hasPNGChunk(p3Composed, "iCCP") || !testVerifyImageIODecodesPNG(p3Composed, 320, 200) {
		t.Fatal("text compositing lost Display P3 profile or failed ImageIO decode")
	}
}

func TestComposedPNGTextRespectsRedactionPrivacyAndOCR(t *testing.T) {
	const width, height = 900, 320
	const displayedShortSide = 160.0
	source := makeWhiteTestPNG(t, width, height)

	// Place visible public text at top and redacted text at bottom.
	texts := []markupTestText{
		{text: "VISIBLE LABEL 42", fontFamily: "", originX: 0.08, originY: 0.12, fontSize: 26.0, rgb: 0x20232A},
		{text: "SECRET TOKEN 99", fontFamily: "", originX: 0.08, originY: 0.58, fontSize: 26.0, rgb: 0x20232A},
	}
	redactions := []redactionTestMark{
		{bounds: normalizedRect{Left: 0.05, Top: 0.50, Right: 0.90, Bottom: 0.92}, style: redactionTestStyleSolid},
	}
	composed := testComposedPNGWithText(source, displayedShortSide, nil, redactions, texts)
	if len(composed) == 0 {
		t.Fatal("failed to compose text with redaction")
	}

	ocrText, ok := recognizeScreenshotText(composed)
	if !ok {
		t.Fatal("OCR failed on flattened text+redaction PNG")
	}
	if !strings.Contains(ocrText, "VISIBLE") {
		t.Errorf("OCR did not read unredacted typed text: %q", ocrText)
	}
	if strings.Contains(ocrText, "SECRET") || strings.Contains(ocrText, "TOKEN") {
		t.Errorf("OCR leaked text covered by solid redaction: %q", ocrText)
	}
}

func TestMarkupToolbarRightAlignment(t *testing.T) {
	screen := image.Pt(1440, 900)
	toolbar := image.Pt(400, 44)
	visible := image.Rect(0, 24, 1440, 850)
	cases := []struct {
		name      string
		visible   image.Rectangle
		selection image.Rectangle
		want      image.Point
	}{
		{"below selection", visible, image.Rect(300, 120, 900, 440), image.Pt(500, 448)},
		{"narrow selection with room", visible, image.Rect(800, 120, 900, 440), image.Pt(500, 448)},
		{"narrow selection near left edge", visible, image.Rect(70, 120, 170, 440), image.Pt(12, 448)},
		{"left Dock", image.Rect(80, 24, 1440, 900), image.Rect(100, 120, 380, 440), image.Pt(92, 448)},
		{"above selection near bottom and right Dock", image.Rect(0, 24, 1320, 900), image.Rect(760, 600, 1360, 885), image.Pt(908, 548)},
		{"inside fullscreen selection", visible, image.Rect(0, 0, 1440, 900), image.Pt(1028, 790)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y := testMarkupToolbarOrigin(screen, tc.visible, tc.selection, toolbar)
			if x != float64(tc.want.X) || y != float64(tc.want.Y) {
				t.Errorf("toolbar origin = (%g, %g), want %v", x, y, tc.want)
			}
		})
	}
}

func TestFontPickerPlacementPrefersOutsideSelectionAndClampsFullscreen(t *testing.T) {
	// Centered selection with room below the text strip -> popup must open outside selection.
	x, y, w, h, ok := testFontPickerPlacement(
		1440, 900,
		300, 120, 600, 320, // selection
		420, 486, 320, 32,  // text strip below toolbar
		425, 490, 104, 24,  // family button anchor
		236, 288,           // popup size
	)
	if !ok {
		t.Fatal("font picker placement returned empty frame")
	}
	if y < 440 {
		t.Fatalf("expected popup outside below selection (y>=440), got rect (%.1f, %.1f, %.1f, %.1f)", x, y, w, h)
	}
	if x < 12 || x+w > 1440-12 || y < 12 || y+h > 900-12 {
		t.Fatalf("popup exceeded screen margins: (%.1f, %.1f, %.1f, %.1f)", x, y, w, h)
	}

	// Selection near bottom with toolbar+strip above selection -> popup should open above or beside, outside selection.
	x2, y2, w2, h2, ok := testFontPickerPlacement(
		1440, 900,
		300, 450, 600, 420, // selection near bottom
		420, 360, 320, 32,  // text strip above toolbar
		425, 364, 104, 24,
		236, 288,
	)
	if !ok {
		t.Fatal("font picker placement returned empty frame for bottom selection")
	}
	if y2+h2 > 450.5 && x2+w2 > 300.5 && x2 < 899.5 {
		t.Fatalf("expected popup outside bottom selection, got (%.1f, %.1f, %.1f, %.1f)", x2, y2, w2, h2)
	}

	// Fullscreen selection -> popup must still clamp safely within visible screen bounds.
	x3, y3, w3, h3, ok := testFontPickerPlacement(
		1280, 720,
		0, 0, 1280, 720,
		460, 660, 320, 32,
		465, 664, 104, 24,
		236, 288,
	)
	if !ok {
		t.Fatal("font picker placement returned empty frame for fullscreen")
	}
	if x3 < 12 || x3+w3 > 1280-12 || y3 < 12 || y3+h3 > 720-12 {
		t.Fatalf("fullscreen popup exceeded screen bounds: (%.1f, %.1f, %.1f, %.1f)", x3, y3, w3, h3)
	}
}

func TestNativeMarkupRegionMoveUsesFinalCrop(t *testing.T) {
	var failure string
	runOnMainThread(func() {
		failure = testMarkupRegionMove()
	})
	if failure != "" {
		t.Fatal(failure)
	}
}

func TestSelectionSizeBadgePlacement(t *testing.T) {
	screen := image.Pt(1440, 900)
	badge := image.Pt(84, 22)
	visible := image.Rect(0, 24, 1440, 850)

	cases := []struct {
		name       string
		visible    image.Rectangle
		selection  image.Rectangle
		avoid      image.Rectangle
		wantInside bool
		check      func(t *testing.T, r image.Rectangle)
	}{
		{
			name:       "outside above top-left",
			visible:    visible,
			selection:  image.Rect(300, 120, 900, 440),
			wantInside: false,
			check: func(t *testing.T, r image.Rectangle) {
				if r.Min != image.Pt(300, 90) {
					t.Errorf("badge origin = %v; want (300, 90)", r.Min)
				}
			},
		},
		{
			name:       "near menu bar falls back inside top-left",
			visible:    visible,
			selection:  image.Rect(300, 24, 900, 440),
			wantInside: true,
			check: func(t *testing.T, r image.Rectangle) {
				if r.Min != image.Pt(308, 32) {
					t.Errorf("badge origin = %v; want (308, 32)", r.Min)
				}
			},
		},
		{
			name:       "fullscreen clears menu bar and left Dock",
			visible:    image.Rect(80, 24, 1440, 900),
			selection:  image.Rect(0, 0, 1440, 900),
			wantInside: true,
			check: func(t *testing.T, r image.Rectangle) {
				if r.Min.X < 88 || r.Min.Y < 30 {
					t.Errorf("fullscreen badge %v overlapped left Dock or menu bar", r)
				}
			},
		},
		{
			name:       "avoids toolbar flipped above narrow bottom selection",
			visible:    visible,
			selection:  image.Rect(500, 620, 660, 880),
			avoid:      image.Rect(260, 568, 660, 612),
			wantInside: true,
			check: func(t *testing.T, r image.Rectangle) {
				if r.Min != image.Pt(508, 628) {
					t.Errorf("badge origin = %v; want (508, 628)", r.Min)
				}
			},
		},
		{
			name:       "tiny selection under menu bar avoids toolbar below and lands beside",
			visible:    visible,
			selection:  image.Rect(100, 24, 136, 44),
			avoid:      image.Rect(12, 52, 412, 96),
			wantInside: false,
			check: func(t *testing.T, r image.Rectangle) {
				if r.Min.X != 144 {
					t.Errorf("tiny selection badge = %v; want beside right edge at x=144", r)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, w, h, inside, ok := testSizeBadgeFrame(screen, tc.visible, tc.selection, badge, tc.avoid)
			if !ok {
				t.Fatal("testSizeBadgeFrame returned empty frame")
			}
			if inside != tc.wantInside {
				t.Errorf("inside = %v; want %v (frame=(%g,%g,%g,%g))", inside, tc.wantInside, x, y, w, h)
			}
			r := image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+w)), int(math.Round(y+h)))
			if !tc.avoid.Empty() && r.Overlaps(tc.avoid) {
				t.Errorf("badge %v overlaps avoid rect %v", r, tc.avoid)
			}
			tc.check(t, r)
		})
	}
}

func TestNativeSelectionAndMarkupSizeBadge(t *testing.T) {
	var failure string
	runOnMainThread(func() {
		failure = testMarkupSizeBadge()
	})
	if failure != "" {
		t.Fatal(failure)
	}
}

func TestNativeTextMarkupInteractionsKeyRoutingAndChronologicalUndo(t *testing.T) {
	var msg string
	var ok bool
	runOnMainThread(func() {
		msg, ok = testTextMarkupInteractions()
	})
	if !ok {
		t.Fatalf("native text markup interaction checks failed: %s", msg)
	}
}

func TestPathMarkupExportsAtRetinaScaleWithoutHandles(t *testing.T) {
	source := testCopyPNG(0, 400, 200)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []markupShape{markupShapeLine, markupShapeArrow, markupShapeDoubleArrow, markupShapePen} {
		// Draw right to left above the midline, with 2 image pixels per point.
		mark := markupTestOutline{markupRectangle{0.9, 0.25, 0.1, 0.25}, 2, testMarkupRed, shape}
		data := testComposedPNGWithText(source, 100, []markupTestOutline{mark}, nil, nil)
		result, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for _, pt := range []image.Point{{200, 50}, {40, 44}, {360, 44}, {200, 150}, {62, 56}, {338, 56}} {
			want := color.NRGBAModel.Convert(original.At(pt.X, pt.Y))
			if pt.X == 200 && pt.Y == 50 || pt.X == 62 && (shape == markupShapeArrow || shape == markupShapeDoubleArrow) || pt.X == 338 && shape == markupShapeDoubleArrow {
				want = color.NRGBA{0xeb, 0x37, 0x41, 255}
			}
			if got := color.NRGBAModel.Convert(result.At(pt.X, pt.Y)); got != want {
				t.Errorf("shape %d at %v: got %v, want %v", shape, pt, got, want)
			}
		}
	}
}

func TestNativeMarkupCompositionCOWParityAndSafety(t *testing.T) {
	if failure := testMarkupCompositionCOW(); failure != "" {
		t.Fatal(failure)
	}
}
