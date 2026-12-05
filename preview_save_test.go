//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScreenshotFilename(t *testing.T) {
	capturedAt := time.Date(2026, time.December, 4, 20, 15, 9, 0, time.Local)
	if got, want := screenshotFilename(capturedAt), "SnipTick 2026-12-04 20.15.09.png"; got != want {
		t.Fatalf("filename = %q, want %q", got, want)
	}
}

func TestSaveScreenshotPreservesOriginalPNG(t *testing.T) {
	data := testCopyPNG(0, 83, 61)
	path := filepath.Join(t.TempDir(), "截图.png")
	if err := os.WriteFile(path, []byte("old contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeScreenshotPNG(path, data); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, data) {
		t.Fatal("saved bytes differ from the original PNG")
	}
	image, err := png.Decode(bytes.NewReader(saved))
	if err != nil {
		t.Fatal(err)
	}
	if b := image.Bounds(); b.Dx() != 83 || b.Dy() != 61 {
		t.Fatalf("saved dimensions = %v, want 83 × 61", b)
	}
}

func TestSaveScreenshotCleansUpAfterFailedReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.png")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeScreenshotPNG(path, []byte("screenshot")); err == nil {
		t.Fatal("expected an error replacing a directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "existing.png" || !entries[0].IsDir() {
		t.Fatalf("failed save modified the destination or left a temp file: %v", entries)
	}
}
