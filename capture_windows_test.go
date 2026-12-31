package main

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"sniptick/internal/capture"
	"sniptick/internal/markup"
)

// Exercise the Windows encoder rather than importing a PNG from a Mac bundle.
func testCopyPNG(kind, width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			i := y*img.Stride + x*4
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(kind*42+x*11), byte(y*13+kind), byte(x^y), 255
		}
	}
	b, err := capture.Encode(img)
	if err != nil {
		panic(err)
	}
	return b
}

func testRedactedTranslationImage(t *testing.T) []byte {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, 920, 320))
	draw.Draw(src, src.Rect, image.White, image.Point{}, draw.Src)
	doc := markup.NewDocument(src, 1)
	doc.Region = src.Rect
	style := markup.Style{Size: 42, RGB: 0x20232A}
	doc.Add(markup.Mark{Tool: markup.Text, A: image.Pt(65, 34), B: image.Pt(860, 116), Style: style, Text: "UPSTREAM TIMEOUT 504"})
	doc.Add(markup.Mark{Tool: markup.Text, A: image.Pt(65, 172), B: image.Pt(860, 254), Style: style, Text: "TOKEN SECRET 88421"})
	before, err := capture.Encode(doc.Export())
	if err != nil {
		t.Fatal(err)
	}
	// A negative OCR result after masking is meaningful only if the same
	// engine could first read the private string in the unmasked fixture.
	if raw, ok := recognizeScreenshotText(before); !ok || !strings.Contains(raw, "SECRET") || !strings.Contains(raw, "88421") {
		t.Fatalf("unmasked control could not be read: %q", raw)
	}
	doc.Add(markup.Mark{Tool: markup.Redact, A: image.Pt(41, 148), B: image.Pt(880, 284), Style: markup.Style{Solid: true}})
	mask := doc.Export()
	if mask.RGBAAt(190, 198) != (color.RGBA{24, 26, 32, 255}) {
		t.Fatal("mask did not cover the lower line")
	}
	out, err := capture.Encode(mask)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
