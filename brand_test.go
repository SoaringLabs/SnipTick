package main

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBrandAssetsValid(t *testing.T) {
	trayImg, err := png.Decode(bytes.NewReader(trayIcon()))
	if err != nil {
		t.Fatalf("decode tray icon PNG: %v", err)
	}
	if b := trayImg.Bounds(); b.Dx() != 36 || b.Dy() != 36 {
		t.Fatalf("tray icon size = %dx%d, want 36x36", b.Dx(), b.Dy())
	}
	opaqueCount := 0
	for y := trayImg.Bounds().Min.Y; y < trayImg.Bounds().Max.Y; y++ {
		for x := trayImg.Bounds().Min.X; x < trayImg.Bounds().Max.X; x++ {
			r, g, b, a := trayImg.At(x, y).RGBA()
			if a > 0x8000 {
				opaqueCount++
				if r > 0x2000 || g > 0x2000 || b > 0x2000 {
					t.Fatalf("tray template pixel (%d,%d) not dark monochrome: r=%#x g=%#x b=%#x", x, y, r, g, b)
				}
			}
		}
	}
	if opaqueCount < 40 {
		t.Fatalf("tray icon opaque pixels = %d, want visible glyph", opaqueCount)
	}

	logo128, err := png.Decode(bytes.NewReader(logoIconPNG))
	if err != nil {
		t.Fatalf("decode embedded logo-128 PNG: %v", err)
	}
	if b := logo128.Bounds(); b.Dx() != 128 || b.Dy() != 128 {
		t.Fatalf("embedded logo size = %dx%d, want 128x128", b.Dx(), b.Dy())
	}

	logoFullBytes, err := os.ReadFile("assets/logo.png")
	if err != nil {
		t.Fatalf("read assets/logo.png: %v", err)
	}
	logoFull, err := png.Decode(bytes.NewReader(logoFullBytes))
	if err != nil {
		t.Fatalf("decode assets/logo.png: %v", err)
	}
	if b := logoFull.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("assets/logo.png size = %dx%d, want 1024x1024", b.Dx(), b.Dy())
	}

	for _, svgPath := range []string{"assets/logo.svg", "assets/tray-icon.svg"} {
		data, err := os.ReadFile(svgPath)
		if err != nil {
			t.Fatalf("read %s: %v", svgPath, err)
		}
		if !strings.Contains(string(data), "<svg") {
			t.Fatalf("%s does not contain <svg", svgPath)
		}
	}

	icns, err := os.ReadFile("assets/AppIcon.icns")
	if err != nil {
		t.Fatalf("read assets/AppIcon.icns: %v", err)
	}
	if len(icns) < 8 || string(icns[:4]) != "icns" {
		t.Fatalf("assets/AppIcon.icns missing icns header")
	}

	car, err := os.ReadFile("assets/Assets.car")
	if err != nil {
		t.Fatalf("read assets/Assets.car: %v", err)
	}
	if len(car) < 8 || string(car[:4]) != "BOMStore"[:4] {
		t.Fatalf("assets/Assets.car missing BOMStore header")
	}

	plist, err := os.ReadFile("Info.plist")
	if err != nil {
		t.Fatalf("read Info.plist: %v", err)
	}
	if !strings.Contains(string(plist), "<key>CFBundleIconFile</key>") ||
		!strings.Contains(string(plist), "<key>CFBundleIconName</key>") ||
		!strings.Contains(string(plist), "<string>AppIcon</string>") {
		t.Fatalf("Info.plist missing CFBundleIconFile/CFBundleIconName AppIcon entries")
	}
}

func TestSettingsHeaderRendersLogo(t *testing.T) {
	if bmp := appLogoBitmap(); bmp == nil {
		t.Fatalf("appLogoBitmap() returned nil")
	}
	a := snipTick{
		prefs:      defaultPreferences(),
		version:    "0.2.0",
		permission: true,
		registered: true,
	}
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{name: "light", dark: false},
		{name: "dark", dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := ui.NewTesterWith(a.settingsView, 470, 497, ui.TesterOptions{Dark: tc.dark})
			img := view.Image()
			indigoPixels := 0
			for y := 20; y < 90; y++ {
				for x := 20; x < 90; x++ {
					c := img.RGBAAt(x, y)
					if c.B > 140 && c.B > c.G+40 {
						indigoPixels++
					}
				}
			}
			if indigoPixels < 100 {
				t.Fatalf("expected rendered SnipTick indigo logo in %s settings header, found %d indigo pixels", tc.name, indigoPixels)
			}
		})
	}
}
