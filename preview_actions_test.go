//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestRecognizeScreenshotText(t *testing.T) {
	canvas := image.NewRGBA(image.Rect(0, 0, 640, 420))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	if text, ok := recognizeScreenshotText(buf.Bytes()); !ok || text != "" {
		t.Fatalf("blank screenshot produced %q, valid=%v", text, ok)
	}
	if text, ok := recognizeScreenshotText([]byte("not a PNG")); ok || text != "" {
		t.Fatalf("invalid screenshot produced %q, valid=%v", text, ok)
	}

	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 60, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	drawer := font.Drawer{
		Dst:  canvas,
		Src:  image.NewUniform(color.Black),
		Face: face,
		Dot:  fixed.P(30, 115),
	}
	drawer.DrawString("Hello world")
	drawer.Dot = fixed.P(30, 220)
	drawer.DrawString("1234567890")
	buf.Reset()
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	// Vision may vary by macOS version. Check that both ordered lines survive
	// without making the test depend on one potentially ambiguous final letter.
	if text, ok := recognizeScreenshotText(buf.Bytes()); !ok || !strings.HasPrefix(text, "Hello worl") ||
		!strings.HasSuffix(text, "\n1234567890") {
		t.Fatalf("OCR produced %q, valid=%v", text, ok)
	}
}

func TestTemporaryScreenshotPreservesEachCard(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	first := &previewItem{created: now, png: testCopyPNG(0, 80, 60)}
	second := &previewItem{created: now, png: testCopyPNG(1, 80, 60)}
	firstPath, err := writeTemporaryScreenshot(root, screenshotActionDirectoryPrefix, first)
	if err != nil {
		t.Fatal(err)
	}
	secondPath, err := writeTemporaryScreenshot(root, screenshotActionDirectoryPrefix, second)
	if err != nil {
		t.Fatal(err)
	}
	if firstPath == secondPath {
		t.Fatal("screenshots taken in the same second must have distinct file paths")
	}
	for path, item := range map[string]*previewItem{firstPath: first, secondPath: second} {
		if filepath.Base(path) != screenshotFilename(now) ||
			!strings.HasPrefix(filepath.Base(filepath.Dir(path)), screenshotActionDirectoryPrefix) {
			t.Fatalf("unexpected temporary path %q", path)
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, item.png) {
			t.Fatalf("temporary file did not preserve the original screenshot: %v", err)
		}
	}
}

func TestPreviewMoreMenuKeepsScreenshotActionsTogether(t *testing.T) {
	now := time.Now()
	item := &previewItem{id: 1, created: now.Add(-time.Second), png: testCopyPNG(0, 60, 40)}
	height := testPreviewHeight(item)
	a := snipTick{previews: previewStack{items: []*previewItem{item}, height: height}}
	view := ui.NewTesterWith(a.previewView, previewWidth, height, ui.TesterOptions{Now: now})
	if err := view.Click(localized("More Screenshot Actions")); err != nil {
		t.Fatal(err)
	}
	want := []string{localized("Copy Text"), localized("Translate Text…"), localized("Open in Preview"), localized("Share…")}
	if got := view.Menu(); !reflect.DeepEqual(got, want) {
		t.Fatalf("More menu = %q, want %q", got, want)
	}
}

func TestNativePreviewFramePlacementAllFourCorners(t *testing.T) {
	type rect struct{ x, y, w, h float64 }
	cases := []struct {
		name string
		area rect
		w, h int
		pos  previewPosition
		want rect
	}{
		{"primary bottom-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomRight, rect{1078, 50, 360, 220}},
		{"primary bottom-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomLeft, rect{2, 50, 360, 220}},
		{"primary top-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopRight, rect{1078, 653, 360, 220}},
		{"primary top-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopLeft, rect{2, 653, 360, 220}},
		{"secondary negative bottom-left", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionBottomLeft, rect{-1918, -98, 360, 220}},
		{"secondary negative top-right", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionTopRight, rect{-362, 733, 360, 220}},
		{"tight area clamps to min origin", rect{10, 20, 300, 180}, 360, 220, previewPositionTopLeft, rect{10, 20, 360, 220}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, w, h := testPreviewFrame(tc.area.x, tc.area.y, tc.area.w, tc.area.h, tc.w, tc.h, tc.pos)
			got := rect{x, y, w, h}
			if got != tc.want {
				t.Fatalf("frame = %+v; want %+v", got, tc.want)
			}
		})
	}
}
