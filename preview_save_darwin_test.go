//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"golang.org/x/image/riff"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveScreenshotWebPPreservesPixelsAndWideGamutProfile(t *testing.T) {
	const width, height = 91, 71
	data := testCopyPNG(1, width, height)
	wantProfile := verifyPNGStructure(t, data, width, height).iccProfile
	if len(wantProfile) == 0 {
		t.Fatal("expected a Display P3 profile in fixture")
	}
	path := filepath.Join(t.TempDir(), "透明.webp")
	if err := writeScreenshotExport(path, data); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	output, format, err := image.Decode(bytes.NewReader(saved))
	if err != nil || format != "webp" {
		t.Fatalf("decode WebP: format=%q err=%v", format, err)
	}
	if output.Bounds() != source.Bounds() {
		t.Fatalf("output bounds %v, want %v", output.Bounds(), source.Bounds())
	}
	for y := range height {
		for x := range width {
			want := color.NRGBAModel.Convert(source.At(x, y))
			got := color.NRGBAModel.Convert(output.At(x, y))
			if got != want {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
	_, chunks, err := riff.NewReader(bytes.NewReader(saved))
	if err != nil {
		t.Fatal(err)
	}
	for {
		id, _, payload, err := chunks.Next()
		if err != nil {
			t.Fatalf("find WebP ICCP: %v", err)
		}
		if string(id[:]) == "ICCP" {
			got, err := io.ReadAll(payload)
			if err != nil || !bytes.Equal(got, wantProfile) {
				t.Fatalf("embedded ICC profile mismatch: %v", err)
			}
			break
		}
	}
}
