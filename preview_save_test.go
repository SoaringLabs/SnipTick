//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestScreenshotFilename(t *testing.T) {
	capturedAt := time.Date(2026, time.December, 4, 20, 15, 9, 0, time.Local)
	if got, want := screenshotFilename(capturedAt), "SnipTick 2026-12-04 20.15.09.png"; got != want {
		t.Fatalf("filename = %q, want %q", got, want)
	}
}

func TestScreenshotSaveFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	downloads := filepath.Join(home, "Downloads")
	custom := filepath.Join(home, "截图 Archives")
	for _, dir := range []string{downloads, custom} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(home, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		configured string
		want       string
	}{
		{"existing folder", custom, custom},
		{"default", "", downloads},
		{"missing folder", filepath.Join(home, "missing"), downloads},
		{"path is a file", file, downloads},
		{"relative path", ".", downloads},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := screenshotSaveFolder(tc.configured); got != tc.want {
				t.Fatalf("save folder = %q, want %q", got, tc.want)
			}
		})
	}
	if err := os.Remove(downloads); err != nil {
		t.Fatal(err)
	}
	if got := screenshotSaveFolder(""); got != home {
		t.Fatalf("save folder without Downloads = %q, want %q", got, home)
	}
}

func TestScreenshotSaveFolderSettingsControl(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if _, found := view.AccessByRole(ui.RoleButton, localized("Choose Folder…")); !found {
		t.Fatal("expected a direct Choose Folder button with no folder configured")
	}

	const folderName = "截图 Archives"
	a.prefs.ScreenshotSaveFolder = filepath.Join(t.TempDir(), folderName)
	view.Frame()
	trigger, found := view.AccessByRole(ui.RoleMenuButton, folderName)
	if !found || trigger.Bounds.H != dsControlHeight {
		t.Fatalf("expected a %vpt folder menu button, found=%v bounds=%+v", dsControlHeight, found, trigger.Bounds)
	}
	if err := view.Click(folderName); err != nil {
		t.Fatal(err)
	}
	view.Advance(dsDurSelectOpen)
	for _, action := range []string{localized("Change Folder…"), localized("Reset to Default")} {
		if _, found := view.AccessByRole(ui.RoleMenuItem, action); !found {
			t.Fatalf("expected %q as an accessible action in the save folder menu", action)
		}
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
