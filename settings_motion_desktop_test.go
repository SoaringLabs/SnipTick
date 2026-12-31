//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"bytes"
	"image/color"
	"testing"
	"time"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo/ui"
)

func TestCameraMotion(t *testing.T) {
	m := settingsMotion{player: kubai.Camera()}
	now := time.Now()
	idle := m.frame(now, false, false)
	if m.frame(now, true, false) != idle || !m.player.Running() {
		t.Fatal("hover start")
	}
	mid := m.frame(now.Add(150*time.Millisecond), false, false)
	if bytes.Equal(mid.Image(26, 26, color.Black).Pix, idle.Image(26, 26, color.Black).Pix) {
		t.Fatal("no visible motion")
	}
	end := m.frame(now.Add(time.Second), false, false)
	if m.player.Running() || end != m.frame(now.Add(2*time.Second), false, false) {
		t.Fatal("not settled")
	}
	if m.frame(now.Add(3*time.Second), true, true) == end || m.player.Running() {
		t.Fatal("reduced motion")
	}
}

func TestCameraInSidebar(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), settingsPage: settingsGeneral, permission: true, registered: true}
	v := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	tab, ok := v.Find(localized("Screenshot"))
	if !ok {
		t.Fatal("missing tab")
	}
	y := int(tab.Y + tab.H/2)
	// Sample the colored lens within the 13pt sidebar slot. Icon would
	// flatten the entire image to a single foreground mask.
	sample := func() []byte {
		im := v.Image()
		var pixels []byte
		for j := y - 4; j <= y+4; j++ {
			for x := 18; x <= 26; x++ {
				p := im.RGBAAt(x, j)
				if int(p.B)-int(p.G) > 40 && p.R > p.G {
					pixels = append(pixels, p.R, p.G, p.B)
				}
			}
		}
		return pixels
	}
	// Sample the trailing padding, away from the animated icon and label.
	x := settingsSidebarWidth - 14
	background := v.Image().RGBAAt(x, y)
	idle := sample()
	if len(idle) == 0 {
		t.Fatal("missing camera color", tab)
	}
	v.Move(50, float32(y))
	v.Advance(150 * time.Millisecond)
	if got := v.Image().RGBAAt(x, y); got != background {
		t.Errorf("hover changed tab background from %v to %v", background, got)
	}
	mid := sample()
	if bytes.Equal(idle, mid) {
		t.Fatal("camera did not move")
	}
	v.Move(200, 40)
	v.Advance(600 * time.Millisecond)
	if !bytes.Equal(idle, sample()) {
		t.Fatal("camera did not return to idle")
	}
}

func TestSettingsRowMotion(t *testing.T) {
	for _, tc := range []struct {
		page  settingsPage
		label string
	}{
		{settingsGeneral, "Language"},
		{settingsScreenshot, "Capture Sound"},
		{settingsScreenshot, "Screenshot Shortcut"},
		{settingsScreenshot, "Default Save Format"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := snipTick{prefs: defaultPreferences(), settingsPage: tc.page, permission: true, registered: true}
			v := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
			label, ok := v.Find(localized(tc.label))
			if !ok {
				t.Fatal("missing row")
			}
			y := int(label.Y + label.H/2)
			sample := func() []byte {
				im := v.Image()
				var result []byte
				for j := y - 12; j <= y+12; j++ {
					for x := int(label.X) - 30; x < int(label.X)-3; x++ {
						p := im.RGBAAt(x, j)
						result = append(result, p.R, p.G, p.B)
					}
				}
				return result
			}
			idle := sample()
			v.Move(label.X+4, float32(y))
			v.Advance(150 * time.Millisecond)
			if bytes.Equal(idle, sample()) {
				t.Error("no animation on row hover")
			}
			v.Move(130, 30)
			v.Advance(600 * time.Millisecond)
			if !bytes.Equal(idle, sample()) {
				t.Error("icon did not settle")
			}
		})
	}
}

func BenchmarkSettingsCameraFrame(b *testing.B) {
	m := settingsMotion{player: kubai.Camera()}
	now := time.Now()
	for i := 0; b.Loop(); i++ {
		m.frame(now.Add(time.Duration(i)*time.Second/60), i%60 < 30, false)
	}
}

func TestRecentFooterIconMotion(t *testing.T) {
	for _, width := range []int{580, 940} {
		now := time.Now()
		a, _ := testRecentAppWithClock(t, &now)
		a.recent.items = testMakeRecentItems(t, now, 1)
		a.recent.selectedID = a.recent.items[0].record.ID
		v := ui.NewTesterWith(a.settingsView, width, settingsWindowHeight(), ui.TesterOptions{Now: now})
		for _, label := range []string{"Preview", "Copy", "Save"} {
			button, ok := v.AccessByRole(ui.RoleButton, localized(label))
			if !ok {
				t.Fatalf("%d: missing %s", width, label)
			}
			b := button.Bounds
			if width < 620 && b.W != 28 {
				t.Fatalf("%s compact width %g", label, b.W)
			}
			// Sample the icon only, excluding text and the button border.
			sample := func() []byte {
				im := v.Image()
				var pixels []byte
				for y := int(b.Y) + 5; y < int(b.Y+b.H)-5; y++ {
					for x := int(b.X) + 7; x < int(b.X)+22; x++ {
						p := im.RGBAAt(x, y)
						if max(p.R, p.G, p.B)-min(p.R, p.G, p.B) > 45 {
							t.Fatalf("%d: %s should use the neutral foreground", width, label)
						}
						pixels = append(pixels, p.R, p.G, p.B)
					}
				}
				return pixels
			}
			idle := sample()
			v.Move(b.X+b.W/2, b.Y+b.H/2)
			v.Advance(130 * time.Millisecond)
			mid := sample()
			v.Advance(180 * time.Millisecond)
			if bytes.Equal(mid, sample()) {
				t.Errorf("%d: %s did not animate", width, label)
			}
			v.Move(1, 1)
			v.Advance(600 * time.Millisecond)
			if !bytes.Equal(idle, sample()) {
				t.Errorf("%d: %s did not settle", width, label)
			}
		}
	}
}
