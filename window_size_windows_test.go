package main

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWindowsSettingsOnScaledLaptop(t *testing.T) {
	for _, tc := range []struct{ workW, workH, wantW, wantH int }{
		{0, 0, 880, 620},
		{1920, 1040, 880, 620},
		{1093, 574, 880, 542}, // 1366×768, 125%, with the taskbar excluded
		{853, 438, 821, 406},
		{640, 340, 608, 308},
		{591, 310, settingsMinimumWidth, settingsMinimumHeight},
	} {
		w, h := settingsSizeForWorkArea(mygo.Rectangle{X: -tc.workW, Y: 40, Width: tc.workW, Height: tc.workH})
		if w != tc.wantW || h != tc.wantH {
			t.Fatalf("work area %dx%d gave %dx%d", tc.workW, tc.workH, w, h)
		}
		a := snipTick{prefs: defaultPreferences(), permission: true, registered: true, settingsPage: settingsScreenshot}
		tester := ui.NewTester(a.settingsView, w, h)
		record, ok := tester.AccessByRole(ui.RoleButton, localized("Record Screenshot Shortcut"))
		b := record.Bounds
		if !ok || b.H < 24 || b.X < settingsSidebarWidth || b.X+b.W > float32(w) || b.Y+b.H > float32(h) || b.Y < settingsTitleBarHeight {
			t.Errorf("shortcut inaccessible at %dx%d: %+v", w, h, b)
		}
	}
}

func TestWindowsContentFitsAfterMovingToASmallerMonitor(t *testing.T) {
	work := mygo.Rectangle{X: -960, Y: 20, Width: 960, Height: 580}
	normal := mygo.Rectangle{X: -920, Y: 40, Width: 880, Height: 620}
	got := fitContentToWorkArea(normal, work, settingsMinimumWidth, settingsMinimumHeight)
	want := mygo.Rectangle{X: -920, Y: 36, Width: 880, Height: 548}
	if got != want {
		t.Fatalf("150%% monitor: got %v, want %v", got, want)
	}
	for _, frame := range []mygo.Rectangle{
		got, work, {X: -960, Y: 20, Width: 610, Height: 580},
		{X: -940, Y: 22, Width: 890, Height: 512},
	} {
		if next := fitContentToWorkArea(frame, work, settingsMinimumWidth, settingsMinimumHeight); next != frame {
			t.Fatalf("disturbed a fitting or snapped window: %v -> %v", frame, next)
		}
	}
	for _, frame := range []mygo.Rectangle{
		{X: 280, Y: -100, Width: 700, Height: 380},
		{X: -1490, Y: 1000, Width: 1230, Height: 750},
		{X: -853, Y: -436, Width: 680, Height: 540},
	} {
		next := fitContentToWorkArea(frame, work, settingsMinimumWidth, settingsMinimumHeight)
		if !panelRect(next).In(panelRect(work)) {
			t.Fatalf("window no longer reachable after unplugging a display: %v -> %v", frame, next)
		}
	}
}
