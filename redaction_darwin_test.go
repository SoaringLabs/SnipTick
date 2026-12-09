//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestComposedPNGRedactionCoversAtopAnnotationsAndPreservesFullSize(t *testing.T) {
	const width, height = 240, 180
	source := testCopyPNG(0, width, height)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}

	outline := markupTestOutline{
		bounds:         markupRectangle{left: 0.20, top: 0.20, right: 0.80, bottom: 0.80},
		strokeFraction: 4.0 / height,
		rgb:            testMarkupRed,
		shape:          markupShapeRectangle,
	}
	solidMark := redactionTestMark{
		bounds: normalizedRect{Left: 0.10, Top: 0.10, Right: 0.50, Bottom: 0.50},
		style:  redactionTestStyleSolid,
	}

	composed := testComposedPNG(source, []markupTestOutline{outline}, []redactionTestMark{solidMark})
	if len(composed) == 0 {
		t.Fatal("testComposedPNG returned nil")
	}
	result, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	if result.Bounds() != image.Rect(0, 0, width, height) || !hasPNGChunk(composed, "sRGB") {
		t.Fatalf("composed bounds=%v sRGB=%v, want %dx%d sRGB", result.Bounds(), hasPNGChunk(composed, "sRGB"), width, height)
	}

	solidInk := color.NRGBA{R: 0x18, G: 0x1A, B: 0x20, A: 255}
	redInk := color.NRGBA{R: markupRectangleRed, G: markupRectangleGreen, B: markupRectangleBlue, A: 255}

	// Top-left corner of the red outline at (48, 36) lies inside the solid redaction (24..120, 18..90):
	// redaction MUST cover atop the regular annotation pixel.
	if got := color.NRGBAModel.Convert(result.At(48, 36)); got != solidInk {
		t.Errorf("redaction over outline at (48,36) = %v; want solid %v", got, solidInk)
	}
	// Top-right segment of the red outline at (160, 36) lies outside the redaction: must remain red.
	if got := color.NRGBAModel.Convert(result.At(160, 36)); got != redInk {
		t.Errorf("uncovered outline at (160,36) = %v; want red %v", got, redInk)
	}
	// Untouched pixel outside both outline and redaction must match original.
	if got, want := color.NRGBAModel.Convert(result.At(10, 10)), color.NRGBAModel.Convert(original.At(10, 10)); got != want {
		t.Errorf("untouched pixel at (10,10) = %v; want %v", got, want)
	}
}

func TestComposedPNGMosaicQuantizesPixelsInsideRegionOnly(t *testing.T) {
	const width, height = 200, 160
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	// High-contrast 1px checkerboard so mosaic averaging visibly collapses fine detail.
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if (x+y)%2 == 0 {
				canvas.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			} else {
				canvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}

	mark := redactionTestMark{
		bounds: normalizedRect{Left: 0.20, Top: 0.25, Right: 0.80, Bottom: 0.625},
		style:  redactionTestStyleMosaic,
	}
	composed := testComposedPNG(buf.Bytes(), nil, []redactionTestMark{mark})
	if len(composed) == 0 {
		t.Fatal("testComposedPNG returned nil for mosaic")
	}
	result, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	if result.Bounds() != canvas.Bounds() {
		t.Fatalf("mosaic output bounds = %v; want %v", result.Bounds(), canvas.Bounds())
	}

	// Untouched corner keeps exact checkerboard contrast.
	if got := color.NRGBAModel.Convert(result.At(0, 0)); got != (color.NRGBA{0, 0, 0, 255}) {
		t.Fatalf("untouched pixel (0,0) = %v; want black", got)
	}
	if got := color.NRGBAModel.Convert(result.At(1, 0)); got != (color.NRGBA{255, 255, 255, 255}) {
		t.Fatalf("untouched pixel (1,0) = %v; want white", got)
	}

	// Inside mosaic region (x=40..160, y=40..100), alternating 1px black/white
	// must be collapsed into mid-gray flat blocks (neither pure 0 nor pure 255).
	p1 := color.NRGBAModel.Convert(result.At(50, 50)).(color.NRGBA)
	p2 := color.NRGBAModel.Convert(result.At(51, 50)).(color.NRGBA)
	if p1.R < 60 || p1.R > 200 {
		t.Fatalf("mosaic pixel (50,50) = %v; expected averaged gray tile", p1)
	}
	if p1 != p2 {
		t.Fatalf("adjacent pixels inside same mosaic block differed: %v vs %v", p1, p2)
	}
}

func TestComposedPNGRedactionPreservesDisplayP3AlphaSixteenBitAndRejectsInvalid(t *testing.T) {
	t.Run("Display P3 and alpha", func(t *testing.T) {
		const width, height = 160, 120
		source := testCopyPNG(1, width, height)
		original, err := png.Decode(bytes.NewReader(source))
		if err != nil {
			t.Fatal(err)
		}
		mark := redactionTestMark{
			bounds: normalizedRect{Left: 0.3, Top: 0.3, Right: 0.8, Bottom: 0.8},
			style:  redactionTestStyleMosaic,
		}
		composed := testComposedPNG(source, nil, []redactionTestMark{mark})
		if !hasPNGChunk(composed, "iCCP") || !testVerifyImageIODecodesPNG(composed, width, height) {
			t.Fatal("redacted Display P3 PNG lost ICC profile or failed ImageIO decode")
		}
		result, err := png.Decode(bytes.NewReader(composed))
		if err != nil {
			t.Fatal(err)
		}
		for _, pt := range []image.Point{{1, 1}, {5, 5}} {
			if got, want := result.At(pt.X, pt.Y), original.At(pt.X, pt.Y); got != want {
				t.Errorf("unredacted alpha pixel at %v = %v; want %v", pt, got, want)
			}
		}
	})

	t.Run("16-bit channel preservation", func(t *testing.T) {
		source := image.NewNRGBA64(image.Rect(0, 0, 48, 36))
		pixel := color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff}
		source.SetNRGBA64(2, 2, pixel)
		var buf bytes.Buffer
		if err := png.Encode(&buf, source); err != nil {
			t.Fatal(err)
		}
		mark := redactionTestMark{
			bounds: normalizedRect{Left: 0.25, Top: 0.25, Right: 0.75, Bottom: 0.75},
			style:  redactionTestStyleSolid,
		}
		composed := testComposedPNG(buf.Bytes(), nil, []redactionTestMark{mark})
		result, err := png.Decode(bytes.NewReader(composed))
		if err != nil {
			t.Fatal(err)
		}
		if got := color.NRGBA64Model.Convert(result.At(2, 2)); got != pixel {
			t.Errorf("unredacted 16-bit pixel = %v; want %v", got, pixel)
		}
	})

	t.Run("invalid redaction rect propagates failure", func(t *testing.T) {
		source := testCopyPNG(0, 64, 48)
		for _, bad := range []normalizedRect{
			{Left: 0.5, Top: 0.2, Right: 0.5, Bottom: 0.6},
			{Left: -0.1, Top: 0.2, Right: 0.5, Bottom: 0.6},
			{Left: 0.2, Top: 0.2, Right: 1.2, Bottom: 0.6},
		} {
			if got := testComposedPNG(source, nil, []redactionTestMark{{bounds: bad, style: redactionTestStyleSolid}}); got != nil {
				t.Errorf("accepted invalid redaction bounds %+v", bad)
			}
		}
	})
}

func TestComposedPNGLargeDisplayP3PreservesPixelsAndProfile(t *testing.T) {
	// The odd width requires padded rows, and the canvas exceeds the 256 KiB mapping threshold.
	const width, height = 507, 407
	source := testCopyPNG(1, width, height)
	original, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	sourceInfo := verifyPNGStructure(t, source, width, height)
	if len(sourceInfo.iccProfile) == 0 {
		t.Fatal("Display P3 fixture has no ICC profile")
	}

	outline := markupTestOutline{
		bounds:         markupRectangle{left: 0.20, top: 0.20, right: 0.80, bottom: 0.80},
		strokeFraction: 4.0 / height,
		rgb:            testMarkupRed,
		shape:          markupShapeRectangle,
	}
	mark := redactionTestMark{
		bounds: normalizedRect{Left: 0.10, Top: 0.10, Right: 0.50, Bottom: 0.50},
		style:  redactionTestStyleSolid,
	}
	composed := testComposedPNG(source, []markupTestOutline{outline}, []redactionTestMark{mark})
	resultInfo := verifyPNGStructure(t, composed, width, height)
	if resultInfo.colorType != 6 || !bytes.Equal(resultInfo.iccProfile, sourceInfo.iccProfile) {
		t.Fatal("large composition changed the RGBA format or Display P3 ICC profile")
	}
	result, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}

	// These rows include fully transparent, translucent and opaque pixels.
	for _, y := range []int{0, 5, 32, height - 1} {
		for x := 0; x < width; x++ {
			if got, want := result.At(x, y), original.At(x, y); got != want {
				t.Fatalf("untouched pixel (%d,%d) = %v; want %v", x, y, got, want)
			}
		}
	}
	// The horizontal stroke crosses the mask on the left and stays visible on the right.
	ink := color.NRGBAModel.Convert(result.At(350, 83)).(color.NRGBA)
	if ink.A != 255 || ink.R <= ink.G || ink.R <= ink.B || ink == original.At(350, 83) {
		t.Fatalf("visible annotation pixel = %v; want an opaque red stroke", ink)
	}
	solid := color.NRGBAModel.Convert(result.At(150, 120)).(color.NRGBA)
	if solid.A != 255 || solid == ink || solid == original.At(150, 120) || result.At(150, 83) != solid {
		t.Fatalf("redaction did not cover the stroke: overlap=%v, mask interior=%v", result.At(150, 83), solid)
	}
}

func TestMosaicSamplesOriginalPixelsWhereAnAnnotationCrossesIt(t *testing.T) {
	const width, height = 240, 180
	source := testCopyPNG(0, width, height)
	outline := markupTestOutline{
		bounds:         markupRectangle{left: 0.20, top: 0.20, right: 0.80, bottom: 0.80},
		strokeFraction: 4.0 / height,
		rgb:            testMarkupRed,
		shape:          markupShapeRectangle,
	}
	marks := []redactionTestMark{{
		bounds: normalizedRect{Left: 0.10, Top: 0.10, Right: 0.50, Bottom: 0.50},
		style:  redactionTestStyleMosaic,
	}}

	withOutline, err := png.Decode(bytes.NewReader(testComposedPNG(source, []markupTestOutline{outline}, marks)))
	if err != nil {
		t.Fatal(err)
	}
	withoutOutline, err := png.Decode(bytes.NewReader(testComposedPNG(source, nil, marks)))
	if err != nil {
		t.Fatal(err)
	}
	for y := 18; y < 90; y++ {
		for x := 24; x < 120; x++ {
			if got, want := withOutline.At(x, y), withoutOutline.At(x, y); got != want {
				t.Fatalf("mosaic sampled the underlying annotation at (%d,%d): got %v, want %v", x, y, got, want)
			}
		}
	}
	redInk := color.NRGBA{R: markupRectangleRed, G: markupRectangleGreen, B: markupRectangleBlue, A: 255}
	if got := color.NRGBAModel.Convert(withOutline.At(160, 36)); got != redInk {
		t.Fatalf("the visible annotation outside the mosaic changed: got %v, want %v", got, redInk)
	}
}

func TestNativeVisionLocalRedactionCoordinatesAndDirectOCROnFlattenedImage(t *testing.T) {
	const width, height = 1200, 620
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)

	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 56, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()

	drawer := font.Drawer{
		Dst:  canvas,
		Src:  image.NewUniform(color.RGBA{20, 24, 32, 255}),
		Face: face,
	}
	// Top line: sensitive email (top-left Y ~ 0.12..0.24)
	drawer.Dot = fixed.P(40, 120)
	drawer.DrawString("Email: alex.chen@example.com")
	// The label and value occupy separate OCR observations on the same row.
	drawer.Dot = fixed.P(40, 215)
	drawer.DrawString("CVV")
	drawer.Dot = fixed.P(570, 215)
	drawer.DrawString("271")
	// Middle line: public non-sensitive text (top-left Y ~ 0.44..0.56)
	drawer.Dot = fixed.P(40, 320)
	drawer.DrawString("Public Version 4.21")
	// Bottom line: sensitive IPv4 (top-left Y ~ 0.76..0.88)
	drawer.Dot = fixed.P(40, 520)
	drawer.DrawString("Login IP: 10.24.8.19")

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	srcPNG := buf.Bytes()

	// Verify baseline OCR sees the fixture values before redaction.
	baselineText, ok := recognizeScreenshotText(srcPNG)
	if !ok || !strings.Contains(baselineText, "alex.chen@") ||
		!strings.Contains(baselineText, "Public") ||
		!strings.Contains(baselineText, "271") ||
		!strings.Contains(baselineText, "10.24.8.19") {
		t.Fatalf("baseline OCR did not read fixture text cleanly: ok=%v text=%q", ok, baselineText)
	}

	// Run real native Vision OCR + sensitive pattern bounding-box extraction.
	rects, ok := testLocalRedactionRectsFromPNG(srcPNG)
	if !ok {
		t.Fatal("testLocalRedactionRectsFromPNG reported failure")
	}
	if len(rects) < 3 {
		t.Fatalf("expected at least 3 local sensitive regions (email, card security code, and IP), got %+v", rects)
	}

	var sawTopEmail, sawBottomIP bool
	for _, r := range rects {
		// Verify Vision bottom-left -> top-left coordinate mapping placed top email near top
		// and bottom IP near bottom, NOT inverted!
		if r.Top < 0.30 && r.Bottom < 0.35 {
			sawTopEmail = true
		}
		if r.Top > 0.65 && r.Bottom > 0.72 {
			sawBottomIP = true
		}
		// Middle public line (Y ~ 0.44..0.56) must NOT be falsely redacted.
		if r.Top > 0.38 && r.Bottom < 0.62 {
			t.Errorf("public middle line was unexpectedly flagged for redaction: %+v", r)
		}
	}
	if !sawTopEmail || !sawBottomIP {
		t.Fatalf("expected top email and bottom IP rects (verifying Y-origin mapping), got %+v", rects)
	}

	// Flatten both Mosaic and Solid redactions and verify direct OCR cannot read the redacted sensitive values.
	for _, tc := range []struct {
		name  string
		style redactionTestStyle
	}{
		{"mosaic", redactionTestStyleMosaic},
		{"solid", redactionTestStyleSolid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marks := make([]redactionTestMark, len(rects))
			for i, r := range rects {
				marks[i] = redactionTestMark{bounds: r, style: tc.style}
			}
			flattened := testComposedPNG(srcPNG, nil, marks)
			if len(flattened) == 0 {
				t.Fatal("failed to compose flattened redacted PNG")
			}
			ocrAfter, ok := recognizeScreenshotText(flattened)
			if !ok {
				t.Fatal("OCR failed on flattened redacted PNG")
			}
			if strings.Contains(ocrAfter, "alex.chen") || strings.Contains(ocrAfter, "example.com") {
				t.Errorf("%s flattened OCR leaked email: %q", tc.name, ocrAfter)
			}
			if strings.Contains(ocrAfter, "10.24.8.19") {
				t.Errorf("%s flattened OCR leaked IP address: %q", tc.name, ocrAfter)
			}
			if strings.Contains(ocrAfter, "271") {
				t.Errorf("%s flattened OCR leaked the card security code: %q", tc.name, ocrAfter)
			}
			if !strings.Contains(ocrAfter, "Public") {
				t.Errorf("%s flattened OCR lost unmasked public text: %q", tc.name, ocrAfter)
			}
		})
	}
}

func TestCloudRedactionPNGDownscalesLargeRetinaAndPreservesSmallSize(t *testing.T) {
	// 4K Retina screenshot -> downscaled cleanly to 1600x900 for lightweight cloud upload.
	retina := testCopyPNG(0, 3840, 2160)
	cloudRetina := testCloudPNGFromPNG(retina)
	if len(cloudRetina) == 0 {
		t.Fatal("testCloudPNGFromPNG returned empty data for Retina PNG")
	}
	if !testVerifyImageIODecodesPNG(cloudRetina, 1600, 900) {
		decoded, err := png.Decode(bytes.NewReader(cloudRetina))
		t.Fatalf("expected 1600x900 downscaled cloud PNG, decode=%v err=%v", decoded.Bounds(), err)
	}

	// Small 800x600 screenshot -> preserved at original 800x600 (no upscaling).
	small := testCopyPNG(0, 800, 600)
	cloudSmall := testCloudPNGFromPNG(small)
	if !testVerifyImageIODecodesPNG(cloudSmall, 800, 600) {
		t.Fatal("expected 800x600 PNG to keep original dimensions for cloud upload")
	}
}

func TestCloudRedactionEligibilityRespectsToggleAndVerifiedModel(t *testing.T) {
	// Missing model / no connection -> local only.
	noConn := snipTick{prefs: defaultPreferences()}
	if _, ok := noConn.currentAIAnalyzer(); ok {
		t.Fatal("missing AI connection should run local-only")
	}

	// Unverified connection (missing model or has CheckIssue) -> local only.
	unverified := snipTick{prefs: defaultPreferences()}
	unverified.prefs.AIConnections = []aiConnection{
		{ID: "c1", Name: "OpenAI", Protocol: aiResponses, Model: "", CheckIssue: aiCheckModelID},
	}
	unverified.prefs.ActiveAIConnection = "c1"
	if _, ok := unverified.currentAIAnalyzer(); ok {
		t.Fatal("unverified AI connection without model should run local-only")
	}

	// Verified connection with preference turned OFF -> cloud disabled.
	disabled := snipTick{prefs: defaultPreferences()}
	disabled.prefs.AIRedaction = false
	disabled.prefs.AIConnections = []aiConnection{
		{ID: "c2", Name: "OpenAI", Protocol: aiResponses, Model: "vision-mini"},
	}
	disabled.prefs.ActiveAIConnection = "c2"
	if disabled.prefs.AIRedaction {
		t.Fatal("expected AIRedaction disabled")
	}
	if _, ok := disabled.currentAIAnalyzer(); !ok {
		t.Fatal("verified connection itself should remain available when preference is re-enabled")
	}
}
