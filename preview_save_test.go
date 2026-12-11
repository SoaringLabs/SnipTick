//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/riff"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func TestScreenshotFilename(t *testing.T) {
	capturedAt := time.Date(2026, time.December, 4, 20, 15, 9, 0, time.Local)
	if got, want := screenshotFilename(capturedAt), "SnipTick 2026-12-04 20.15.09.png"; got != want {
		t.Fatalf("filename = %q, want %q", got, want)
	}
}

func TestScreenshotExportFilenameUsesSelectedFormat(t *testing.T) {
	capturedAt := time.Date(2026, time.December, 4, 20, 15, 9, 0, time.Local)
	for _, tc := range []struct{ format, extension string }{
		{screenshotFormatPNG, ".png"},
		{screenshotFormatJPEG, ".jpeg"},
		{screenshotFormatTIFF, ".tiff"},
		{screenshotFormatWebP, ".webp"},
		{"", ".png"},
	} {
		want := "SnipTick 2026-12-04 20.15.09" + tc.extension
		if got := screenshotExportFilename(capturedAt, tc.format); got != want {
			t.Errorf("filename for %q = %q, want %q", tc.format, got, want)
		}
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

func TestScreenshotDefaultSaveFormatSelectPersistsSelection(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "preferences.json")}
	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	label := localized("Default Save Format")
	trigger, found := view.AccessByRole(ui.RolePopUpButton, label)
	if !found || trigger.Value != screenshotFormatPNG || trigger.Bounds.H != dsControlHeight {
		t.Fatalf("expected the Design System Select with PNG default, got %+v", trigger)
	}
	view.ClickAt(trigger.Bounds.X+trigger.Bounds.W/2, trigger.Bounds.Y+trigger.Bounds.H/2)
	view.Advance(dsDurSelectOpen)
	for _, format := range []string{screenshotFormatPNG, screenshotFormatJPEG, screenshotFormatTIFF, screenshotFormatWebP} {
		if _, found := view.AccessByRole(ui.RoleOption, format); !found {
			t.Errorf("missing format option %q", format)
		}
	}
	if err := view.Click(screenshotFormatWebP); err != nil {
		t.Fatal(err)
	}
	trigger, _ = view.AccessByRole(ui.RolePopUpButton, label)
	saved, err := loadPreferences(a.prefsPath)
	if err != nil || trigger.Value != screenshotFormatWebP || saved.ScreenshotSaveFormat != screenshotFormatWebP {
		t.Fatalf("WebP should be selected and persisted: control=%q saved=%q err=%v", trigger.Value, saved.ScreenshotSaveFormat, err)
	}
}

func TestSaveScreenshotPreservesOriginalPNG(t *testing.T) {
	data := testCopyPNG(0, 83, 61)
	path := filepath.Join(t.TempDir(), "截图.png")
	if err := os.WriteFile(path, []byte("old contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeScreenshotExport(path, data); err != nil {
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

func TestSaveScreenshotExportsMatchingFormatAndDimensions(t *testing.T) {
	const width, height = 83, 61
	data := testCopyPNG(0, width, height)
	for _, tc := range []struct {
		extension string
		format    string
	}{
		{"jpg", "jpeg"}, {"JPEG", "jpeg"}, {"tif", "tiff"}, {"tiff", "tiff"}, {"webp", "webp"},
	} {
		t.Run(tc.extension, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "截图."+tc.extension)
			if err := writeScreenshotExport(path, data); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			decoded, format, err := image.Decode(file)
			if err != nil {
				t.Fatal(err)
			}
			if format != tc.format || decoded.Bounds().Size() != image.Pt(width, height) {
				t.Fatalf("saved %s at %v, want %s at %d × %d", format, decoded.Bounds(), tc.format, width, height)
			}
		})
	}
}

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

func TestSaveScreenshotLeavesDestinationIntactOnExportFailure(t *testing.T) {
	for _, ext := range []string{"jpg", "webp", "bmp"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "original."+ext)
			original := []byte("original contents")
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := writeScreenshotExport(path, []byte("invalid PNG")); err == nil {
				t.Fatal("expected the export to fail")
			}
			saved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, original) {
				t.Fatalf("original was changed: %q, %v", saved, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("failed export left a temporary file: %v, %v", entries, err)
			}
		})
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
