//go:build (darwin && !ios) || windows

package main

import (
	"bytes"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPreviewPositionSettingsLayoutAndAlignment(t *testing.T) {
	for _, winWidth := range []int{settingsWindowWidth, settingsMinimumWidth} {
		t.Run("width-"+string(rune('0'+winWidth/100)), func(t *testing.T) {
			a := snipTick{
				prefs:        defaultPreferences(),
				prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
				permission:   true,
				registered:   true,
				settingsPage: settingsScreenshot,
			}
			view := ui.NewTester(a.settingsView, winWidth, 640)

			formatSelect, okFormat := view.AccessByRole(ui.RolePopUpButton, localized("Default Save Format"))
			if !okFormat {
				t.Fatal("missing Default Save Format select")
			}
			for _, label := range []string{"Record Screenshot Shortcut", "Record Color Copy Key", "Record Pin Shortcut"} {
				control, found := view.AccessByRole(ui.RoleButton, localized(label))
				if !found || math.Abs(float64(control.Bounds.X-formatSelect.Bounds.X)) > 1 {
					t.Errorf("%s should start at %.1f, got %+v", label, formatSelect.Bounds.X, control.Bounds)
				}
			}
			choose, found := view.AccessByRole(ui.RoleButton, localized("Choose Folder…"))
			if !found || choose.Bounds.X+choose.Bounds.W != formatSelect.Bounds.X+formatSelect.Bounds.W ||
				(winWidth == settingsWindowWidth && choose.Bounds.W != formatSelect.Bounds.W) {
				t.Errorf("folder button %+v should align with format selector %+v", choose.Bounds, formatSelect.Bounds)
			}
			for _, folder := range []string{"A", strings.Repeat("Long folder ", 6)} {
				a.prefs.ScreenshotSaveFolder = filepath.Join("/tmp", folder)
				folderView := ui.NewTester(a.settingsView, winWidth, 640)
				menu, found := folderView.AccessByRole(ui.RoleMenuButton, folder)
				if !found || menu.Bounds.X != choose.Bounds.X || menu.Bounds.W != choose.Bounds.W {
					t.Errorf("folder menu %+v should align with folder button %+v", menu.Bounds, choose.Bounds)
				}
			}
			a.prefs.ScreenshotSaveFolder = ""
			posTitle, okTitle := view.Find(localized("Preview Position"))
			if !okTitle {
				t.Fatal("missing Preview Position title")
			}
			group, okGroup := view.AccessByRole(ui.RoleRadioGroup, localized("Preview Position"))
			if !okGroup {
				t.Fatal("missing Preview Position radio group")
			}

			// Preview Position sits below Default Save Format.
			if posTitle.Y <= formatSelect.Bounds.Y+formatSelect.Bounds.H {
				t.Fatalf("Preview Position (%+v) must sit below Default Save Format (%+v)", posTitle, formatSelect.Bounds)
			}

			// Default Save Format dropdown matches the mini desktop width and aligns flush on both edges.
			if math.Abs(float64(formatSelect.Bounds.W-previewPositionPickerWidth)) > 1 {
				t.Fatalf("Default Save Format width = %.1f; want %.1f", formatSelect.Bounds.W, previewPositionPickerWidth)
			}
			desktopX := group.Bounds.X - previewPositionStageLeft
			desktopY := group.Bounds.Y - previewPositionStageTop
			desktopW := group.Bounds.W + 2*previewPositionStageLeft
			desktopH := group.Bounds.H + previewPositionStageTop + (previewPositionPickerHeight - previewPositionStageTop - previewPositionStageHeight)
			if math.Abs(float64(desktopW-previewPositionPickerWidth)) > 1 || math.Abs(float64(desktopH-previewPositionPickerHeight)) > 1 {
				t.Fatalf("mini desktop bounds = %.1fx%.1f; want %.1fx%.1f", desktopW, desktopH, previewPositionPickerWidth, previewPositionPickerHeight)
			}
			if math.Abs(float64(desktopX-formatSelect.Bounds.X)) > 1 ||
				math.Abs(float64((desktopX+desktopW)-(formatSelect.Bounds.X+formatSelect.Bounds.W))) > 1 {
				t.Fatalf("mini desktop [%.1f..%.1f] must align with Default Save Format select [%.1f..%.1f]",
					desktopX, desktopX+desktopW, formatSelect.Bounds.X, formatSelect.Bounds.X+formatSelect.Bounds.W)
			}
			if desktopX+desktopW > float32(winWidth) || desktopY < 0 {
				t.Fatalf("mini desktop overflowed window width %d: x=%.1f w=%.1f", winWidth, desktopX, desktopW)
			}
			if !view.HasText(localized("Bottom Right")) {
				t.Fatal("expected current corner readout below Preview Position title")
			}
		})
	}
}

func TestPreviewPositionPickerClickPersistsAndUpdatesActiveStack(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "preferences.json")
	now := time.Now()
	older := &previewItem{id: 1, created: now.Add(-2 * time.Second), meta: "Older"}
	newer := &previewItem{id: 2, created: now.Add(-time.Second), meta: "Newer"}
	a := snipTick{
		prefs:        defaultPreferences(),
		prefsPath:    prefsPath,
		permission:   true,
		registered:   true,
		settingsPage: settingsScreenshot,
		previews: previewStack{
			display:  99,
			position: previewPositionBottomRight,
		},
	}
	a.previews.layout([]*previewItem{older, newer}, previewMaxHeight, true, now)

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, 640, ui.TesterOptions{
		Now:         now,
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	for _, corner := range []previewPosition{
		previewPositionTopLeft,
		previewPositionTopRight,
		previewPositionBottomLeft,
		previewPositionBottomRight,
	} {
		radio, found := view.AccessByRole(ui.RoleRadio, localized(corner.labelKey()))
		if !found {
			t.Fatalf("missing radio for corner %s", corner)
		}
		view.ClickAt(radio.Bounds.X+radio.Bounds.W/2, radio.Bounds.Y+radio.Bounds.H/2)

		if a.prefs.PreviewPosition != corner {
			t.Fatalf("prefs.PreviewPosition = %q; want %q", a.prefs.PreviewPosition, corner)
		}
		if a.previews.position != corner {
			t.Fatalf("active stack position = %q; want %q immediately", a.previews.position, corner)
		}
		if a.previews.display != 99 {
			t.Fatalf("changing corner altered screenshot display: got %d, want 99", a.previews.display)
		}
		saved, err := loadPreferences(prefsPath)
		if err != nil || saved.PreviewPosition != corner {
			t.Fatalf("persisted PreviewPosition = %q, %v; want %q", saved.PreviewPosition, err, corner)
		}
		if !view.HasText(localized(corner.labelKey())) {
			t.Fatalf("readout missing %q", localized(corner.labelKey()))
		}
		checkedRadio, _ := view.AccessByRole(ui.RoleRadio, localized(corner.labelKey()))
		if !checkedRadio.Checked {
			t.Fatalf("radio %s should be checked after click", corner)
		}
	}
}

func TestPreviewPositionPickerSmoothGlideAndReduceMotion(t *testing.T) {
	cropDesktop := func(view *ui.Tester) *image.RGBA {
		group, ok := view.AccessByRole(ui.RoleRadioGroup, localized("Preview Position"))
		if !ok {
			t.Fatal("missing Preview Position radio group")
		}
		x0 := int(group.Bounds.X - previewPositionStageLeft)
		y0 := int(group.Bounds.Y - previewPositionStageTop)
		r := image.Rect(x0, y0, x0+int(previewPositionPickerWidth), y0+int(previewPositionPickerHeight))
		src := view.Image().SubImage(r).(*image.RGBA)
		out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		for row := range r.Dy() {
			copy(out.Pix[row*out.Stride:row*out.Stride+r.Dx()*4], src.Pix[row*src.Stride:row*src.Stride+r.Dx()*4])
		}
		return out
	}

	// Normal motion: card glides smoothly across frames before settling at Top Left.
	t.Run("smooth glide", func(t *testing.T) {
		a := snipTick{
			prefs:        defaultPreferences(),
			prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
			permission:   true,
			registered:   true,
			settingsPage: settingsScreenshot,
		}
		view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, 640, ui.TesterOptions{
			Now: time.Now(),
		})
		before := cropDesktop(view)
		topLeft, _ := view.AccessByRole(ui.RoleRadio, localized("Top Left"))
		view.ClickAt(topLeft.Bounds.X+topLeft.Bounds.W/2, topLeft.Bounds.Y+topLeft.Bounds.H/2)
		view.Advance(100 * time.Millisecond)
		mid := cropDesktop(view)
		view.Advance(previewPositionGlideDuration + 100*time.Millisecond)
		settled := cropDesktop(view)

		if bytes.Equal(before.Pix, settled.Pix) {
			t.Fatal("mini desktop did not visually change after switching from Bottom Right to Top Left")
		}
		if bytes.Equal(mid.Pix, before.Pix) || bytes.Equal(mid.Pix, settled.Pix) {
			t.Fatal("card should be mid-glide at 100ms, distinct from both start and settled frames")
		}
	})

	// Reduce Motion: card snaps immediately on click without mid-flight travel.
	t.Run("reduce motion", func(t *testing.T) {
		a := snipTick{
			prefs:        defaultPreferences(),
			prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
			permission:   true,
			registered:   true,
			settingsPage: settingsScreenshot,
		}
		view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, 640, ui.TesterOptions{
			Now:         time.Now(),
			Preferences: ui.Preferences{ReduceMotion: true},
		})
		before := cropDesktop(view)
		topLeft, _ := view.AccessByRole(ui.RoleRadio, localized("Top Left"))
		view.ClickAt(topLeft.Bounds.X+topLeft.Bounds.W/2, topLeft.Bounds.Y+topLeft.Bounds.H/2)
		immediate := cropDesktop(view)
		view.Advance(time.Second)
		later := cropDesktop(view)

		if bytes.Equal(before.Pix, immediate.Pix) {
			t.Fatal("Reduce Motion should immediately update the card to Top Left")
		}
		if !bytes.Equal(immediate.Pix, later.Pix) {
			t.Fatal("Reduce Motion should not continue animating after click")
		}
	})
}

func TestPreviewPositionPickerLightAndDarkThemes(t *testing.T) {
	renderSample := func(dark bool) (uint8, uint8, uint8) {
		a := snipTick{
			prefs:        defaultPreferences(),
			permission:   true,
			registered:   true,
			settingsPage: settingsScreenshot,
		}
		view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, 640, ui.TesterOptions{
			Dark: dark,
		})
		group, ok := view.AccessByRole(ui.RoleRadioGroup, localized("Preview Position"))
		if !ok {
			t.Fatal("missing Preview Position radio group")
		}
		// Sample center wallpaper pixel between the 4 corner slots.
		cx := int(group.Bounds.X + group.Bounds.W/2)
		cy := int(group.Bounds.Y + group.Bounds.H/2)
		px := view.Image().RGBAAt(cx, cy)
		return px.R, px.G, px.B
	}

	lr, lg, lb := renderSample(false)
	dr, dg, db := renderSample(true)
	lightLuma := int(lr) + int(lg) + int(lb)
	darkLuma := int(dr) + int(dg) + int(db)
	if lightLuma <= darkLuma+200 {
		t.Fatalf("expected light mini desktop wallpaper (%d,%d,%d) significantly brighter than dark (%d,%d,%d)",
			lr, lg, lb, dr, dg, db)
	}
}

func TestPreviewPositionLocalizationStrings(t *testing.T) {
	raw, err := os.ReadFile("locales/zh-Hans.lproj/Localizable.strings")
	if err != nil {
		t.Fatalf("read zh-Hans Localizable.strings: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		`"Preview Position" = "截图预览位置";`,
		`"Top Left" = "左上角";`,
		`"Top Right" = "右上角";`,
		`"Bottom Left" = "左下角";`,
		`"Bottom Right" = "右下角";`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("zh-Hans Localizable.strings missing %s", want)
		}
	}
}
