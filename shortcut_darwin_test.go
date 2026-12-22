//go:build darwin && !ios && !sniptick_release

package main

import (
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Quartz flags and the virtual key codes emitted by macOS for these modifiers.
const (
	tapLeftOption  = 58
	tapRightOption = 61
	tapLeftCommand = 55
	tapLeftShift   = 56
	tapLeftControl = 59

	tapFlagShift       = 1 << 17
	tapFlagControl     = 1 << 18
	tapFlagOption      = 1 << 19
	tapFlagCommand     = 1 << 20
	tapRightOptionSide = 0x40
	tapLeftOptionSide  = 0x20
)

func tapFlagEvent(milliseconds int, key uint16, flags uint64) modifierTapEvent {
	return modifierTapEvent{elapsed: time.Duration(milliseconds) * time.Millisecond, key: key, flags: flags}
}

func TestNativeDoubleTapModifiers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		key      uint16
		flags    uint64
		modifier uint32
	}{
		{"shift", tapLeftShift, tapFlagShift, modShift},
		{"control", tapLeftControl, tapFlagControl, modControl},
		{"option", tapLeftOption, tapFlagOption | tapLeftOptionSide, modOption},
		{"right option", tapRightOption, tapFlagOption | tapRightOptionSide, modOption},
		{"command", tapLeftCommand, tapFlagCommand, modCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []modifierTapEvent{
				tapFlagEvent(0, tc.key, tc.flags),
				tapFlagEvent(40, tc.key, 0),
				tapFlagEvent(180, tc.key, tc.flags),
				tapFlagEvent(220, tc.key, 0),
				tapFlagEvent(310, tc.key, tc.flags),
				tapFlagEvent(340, tc.key, 0),
			}
			for _, count := range []int{1, 2, 3} {
				if got := testModifierTapEvents(events[:count]); len(got) != 0 {
					t.Fatalf("triggered before the second release: %v", got)
				}
			}
			if got := testModifierTapEvents(events); !slices.Equal(got, []uint32{tc.modifier}) {
				t.Fatalf("double tap followed by a third tap matched %v, want one trigger for %d", got, tc.modifier)
			}
		})
	}
}

func TestNativeDoubleTapRejectsInterruptedGestures(t *testing.T) {
	down := tapFlagEvent(0, tapLeftOption, tapFlagOption|tapLeftOptionSide)
	up := tapFlagEvent(50, tapLeftOption, 0)
	secondDown := tapFlagEvent(120, tapLeftOption, tapFlagOption|tapLeftOptionSide)
	secondUp := tapFlagEvent(160, tapLeftOption, 0)

	for _, tc := range []struct {
		name   string
		events []modifierTapEvent
	}{
		{"hold on first tap", []modifierTapEvent{down, tapFlagEvent(400, tapLeftOption, 0), tapFlagEvent(500, tapLeftOption, tapFlagOption), tapFlagEvent(550, tapLeftOption, 0)}},
		{"hold on second tap", []modifierTapEvent{down, up, secondDown, tapFlagEvent(500, tapLeftOption, 0)}},
		{"slow pair", []modifierTapEvent{down, up, tapFlagEvent(450, tapLeftOption, tapFlagOption), tapFlagEvent(510, tapLeftOption, 0)}},
		{"missing release", []modifierTapEvent{down, secondDown, secondUp}},
		{"different modifiers", []modifierTapEvent{down, up, tapFlagEvent(120, tapLeftCommand, tapFlagCommand), tapFlagEvent(160, tapLeftCommand, 0)}},
		{"different sides", []modifierTapEvent{down, up, tapFlagEvent(120, tapRightOption, tapFlagOption|tapRightOptionSide), tapFlagEvent(160, tapRightOption, 0)}},
		{"modifier chord", []modifierTapEvent{down, tapFlagEvent(20, tapLeftShift, tapFlagOption|tapFlagShift), up, secondDown, secondUp}},
		{"held opposite side", []modifierTapEvent{tapFlagEvent(0, tapLeftOption, tapFlagOption|tapLeftOptionSide|tapRightOptionSide), up, secondDown, secondUp}},
		{"interruption while held", []modifierTapEvent{down, {interrupted: true}, up, secondDown, secondUp}},
		{"interruption between taps", []modifierTapEvent{down, up, {interrupted: true}, secondDown, secondUp}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := testModifierTapEvents(tc.events); len(got) != 0 {
				t.Errorf("unexpected shortcut match %v", got)
			}
		})
	}
}

func TestBackgroundModifierTapRejectsInputSinceFirstPress(t *testing.T) {
	startedAt := 2 * time.Second
	now := startedAt + 250*time.Millisecond
	if testInputAgeInterruptsModifierTap(startedAt, now, time.Second) {
		t.Error("activity from before the gesture should not interrupt it")
	}
	if !testInputAgeInterruptsModifierTap(startedAt, now, 100*time.Millisecond) {
		t.Error("ordinary input during the gesture should interrupt it")
	}
	if !testInputAgeInterruptsModifierTap(startedAt, now, 250*time.Millisecond) {
		t.Error("input at the first press should interrupt the gesture")
	}
	if !testInputAgeInterruptsModifierTap(startedAt, startedAt-time.Millisecond, time.Second) {
		t.Error("a gesture with a non-monotonic timestamp should be rejected")
	}
}

func TestTranslationShortcutPreferencesAndConflicts(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "preferences.json")}
	if a.prefs.TranslationShortcut.valid() {
		t.Fatal("unexpected default binding")
	}
	previous := shortcut{Key: 17, Modifiers: modCommand | modShift, Label: "T"}
	a.prefs.TranslationShortcut = previous
	a.prefs.PinShortcut = shortcut{Key: 35, Modifiers: modCommand | modShift, Label: "P"}
	a.translationShortcutRegistered = true
	for _, candidate := range []shortcut{a.prefs.Shortcut, a.prefs.PinShortcut, {Modifiers: modOption, DoubleTap: true}} {
		a.setTranslationShortcut(candidate)
		if a.translationShortcutError == "" || !a.translationShortcutRegistered || a.prefs.TranslationShortcut != previous {
			t.Fatal("conflict replaced existing shortcut")
		}
	}
	view := ui.NewTester(a.translationSettingsView, 680, 960)
	if !view.HasText(localized("Translation Shortcut")) || !view.HasText(a.translationShortcutError) {
		t.Fatal("missing shortcut or inline error")
	}
	if a.installShortcut(previous) || a.installPinShortcut(previous) {
		t.Fatal("another action accepted the translation shortcut")
	}
	a.setTranslationShortcut(previous)
	saved, err := loadPreferences(a.prefsPath)
	if err != nil || saved.TranslationShortcut != previous || a.translationShortcutError != "" {
		t.Fatalf("failed to retain shortcut: %v", err)
	}
	a.setTranslationShortcut(shortcut{})
	saved, err = loadPreferences(a.prefsPath)
	if err != nil || saved.TranslationShortcut.valid() || a.translationShortcutRegistered || saved.Shortcut != a.prefs.Shortcut || saved.PinShortcut != a.prefs.PinShortcut {
		t.Fatalf("reset affected other shortcuts: %v", err)
	}
}
