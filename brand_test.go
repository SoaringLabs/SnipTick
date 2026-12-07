package main

import (
	"bytes"
	"image/color"
	"image/png"
	"math"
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

func TestSettingsFooterRendersLogo(t *testing.T) {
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
			view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{Dark: tc.dark})
			logo, found := view.Find(localized("SnipTick Logo"))
			permission, _ := view.Find(localized("Screen Recording Permission"))
			if !found || logo.Y <= permission.Y || logo.Y+logo.H > float32(settingsWindowHeight()) {
				t.Fatalf("expected the logo in the visible settings footer, got %+v", logo)
			}
			img := view.Image()
			indigoPixels := 0
			for y := int(logo.Y); y < int(logo.Y+logo.H); y++ {
				for x := int(logo.X); x < int(logo.X+logo.W); x++ {
					c := img.RGBAAt(x, y)
					if c.B > 140 && c.B > c.G+40 {
						indigoPixels++
					}
				}
			}
			if indigoPixels < 10 {
				t.Fatalf("expected rendered SnipTick indigo logo in %s settings footer, found %d indigo pixels", tc.name, indigoPixels)
			}
		})
	}
}

func TestSettingsPermissionAndShortcutFeedback(t *testing.T) {
	originalBundleID := appBundleID
	t.Cleanup(func() { appBundleID = originalBundleID })

	for _, tc := range []struct {
		name     string
		bundleID string
	}{
		{name: "release", bundleID: productionBundleID},
		{name: "development", bundleID: productionBundleID + ".dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			appBundleID = tc.bundleID
			a := snipTick{
				prefs: defaultPreferences(), language: settingsLanguageLabel(""),
				version: "0.3.1", permission: true, registered: true,
			}
			height := settingsWindowHeight()
			view := ui.NewTester(a.settingsView, settingsWindowWidth, height)
			visible := func(label string) bool {
				bounds, found := view.Find(localized(label))
				return found && bounds.Y >= 0 && bounds.Y+bounds.H <= float32(height)
			}
			for _, label := range []string{"Screenshot Shortcut", "Play Capture Sound", "Language", "Allowed"} {
				if !visible(label) {
					t.Errorf("expected %q in the visible settings", label)
				}
			}
			shortcutRow, _ := view.Find(localized("Screenshot Shortcut"))
			soundRow, _ := view.Find(localized("Play Capture Sound"))
			if distance := soundRow.Y - shortcutRow.Y; math.Abs(float64(distance-45)) > 1 {
				t.Errorf("expected 44-point rows with a divider, got %.1f points between labels", distance)
			}
			if visible("Launch at Login") == isDevelopmentBuild() {
				t.Error("unexpected visibility for Launch at Login")
			}
			if !visible("Check for Updates") {
				t.Error("expected Check for Updates in the visible footer")
			}

			update, found := view.AccessByRole(ui.RoleButton, localized("Check for Updates"))
			if !found || update.Disabled != isDevelopmentBuild() {
				t.Error("expected the update button enabled only in the release build")
			}
			website, found := view.AccessByRole(ui.RoleLink, localized("Visit the SnipTick website"))
			if !found || website.Disabled || !website.Focusable || website.Offscreen {
				t.Error("expected a visible, keyboard-focusable website link in the footer")
			}
			logo, _ := view.Find(localized("SnipTick Logo"))
			footerCenter := logo.Y + logo.H/2
			if math.Abs(float64(website.Bounds.Y+website.Bounds.H/2-footerCenter)) > 1 {
				t.Error("expected the website link centered vertically with the footer icon")
			}
			version := appDisplayName() + " " + formatDisplayVersion(a.version, buildCommit)
			for _, text := range []string{version, localized("Check for Updates")} {
				box, found := view.Find(text)
				if !found || math.Abs(float64(box.Y+box.H/2-footerCenter)) > 1 {
					t.Errorf("expected %q centered vertically with the footer icon", text)
				}
			}

			permission, _ := view.Find(localized("Screen Recording Permission"))
			permissionCenter := permission.Y + permission.H/2
			// The last row ends half a row below the permission label,
			// followed by the group's one-point border.
			spaceAbove := footerCenter - (permissionCenter + settingsRowHeight/2 + 1)
			// The 12-point group gap and half the 26-point footer row give 25 points.
			if math.Abs(float64(spaceAbove-25)) > 1 {
				t.Errorf("expected the footer immediately after the last group, got %.1f points to its center", spaceAbove)
			}
			view.SetSize(settingsWindowWidth, height+180)
			if resizedLogo, found := view.Find(localized("SnipTick Logo")); !found || math.Abs(float64(resizedLogo.Y-logo.Y)) > 1 {
				t.Errorf("expected the footer to stay at y=%.1f in a taller window, got y=%.1f", logo.Y, resizedLogo.Y)
			}
			view.SetSize(settingsWindowWidth, height)

			if visible("Request Permission") || visible("Open System Settings") {
				t.Error("authorized settings should not show permission actions")
			}

			a.permission = false
			a.shortcutError = "The previous shortcut still works."
			view.Frame()
			for _, label := range []string{"Request Permission", "Open System Settings"} {
				if !visible(label) {
					t.Errorf("expected %q in the visible permission notice", label)
				}
			}
			shortcut, _ := view.Find(localized("Record Screenshot Shortcut"))
			sound, _ := view.Find(localized("Play Capture Sound"))
			feedback, found := view.Find(a.shortcutError)
			if !found || feedback.Y <= shortcut.Y || feedback.Y >= sound.Y {
				t.Error("shortcut error should appear between the shortcut and sound rows")
			}
		})
	}
}

func TestSettingsPendingDoubleTapShowsExplicitActivation(t *testing.T) {
	prefs := defaultPreferences()
	prefs.PendingShortcut = &shortcut{Modifiers: modOption, DoubleTap: true}
	a := snipTick{prefs: prefs, permission: true, registered: true, shortcutNeedsInput: true}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	label := localized("Enable Global Double Tap")

	button, found := view.AccessByRole(ui.RoleButton, label)
	if !found || button.Disabled || button.Offscreen {
		t.Error("the saved double tap should have a visible activation button")
	}
	a.recording = true
	view.Frame()
	if _, found := view.AccessByRole(ui.RoleButton, label); found {
		t.Error("activation should be unavailable while entering a shortcut")
	}
}

func TestSettingsLightSurfaces(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), permission: true}
	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{Dark: false})
	row, found := view.Find(localized("Screenshot Shortcut"))
	if !found {
		t.Fatal("expected screenshot settings")
	}
	y := int(row.Y + row.H/2)
	for _, sample := range []struct {
		name string
		x, y int
		want color.RGBA
	}{
		{"title bar", 120, 12, color.RGBA{0xec, 0xec, 0xef, 0xff}},
		{"window background", 8, y, color.RGBA{0xf5, 0xf5, 0xf7, 0xff}},
		{"settings group", 24, y, color.RGBA{0xff, 0xff, 0xff, 0xff}},
	} {
		if got := view.Image().RGBAAt(sample.x, sample.y); got != sample.want {
			t.Errorf("%s color = %v, want %v", sample.name, got, sample.want)
		}
	}
}
