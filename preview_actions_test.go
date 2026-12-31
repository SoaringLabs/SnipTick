//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
