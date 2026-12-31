package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDevelopmentPreferencesAreSeparate(t *testing.T) {
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("LocalAppData", config)
	t.Setenv("AppData", config)
	previousID := appBundleID
	t.Cleanup(func() { appBundleID = previousID })

	appBundleID = productionBundleID
	prodPath, err := preferencesPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.Dir(prodPath)) != "SnipTick" {
		t.Fatalf("production preferences moved to %s", prodPath)
	}
	prod := defaultPreferences()
	prod.CaptureSound = false
	if err := savePreferences(prodPath, prod); err != nil {
		t.Fatal(err)
	}

	appBundleID = "dev.sniptick.mac.dev"
	devPath, err := preferencesPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.Dir(devPath)) != "SnipTick Dev" {
		t.Fatalf("unexpected development preferences path %s", devPath)
	}
	dev, err := loadPreferences(devPath)
	if err != nil {
		t.Fatal(err)
	}
	if !dev.CaptureSound || dev.Shortcut == prod.Shortcut {
		t.Fatalf("unexpected development defaults: %+v", dev)
	}
	dev.Shortcut = shortcut{Key: 0x16, Modifiers: modControl | modOption, Label: "6"}
	if err := savePreferences(devPath, dev); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPreferences(devPath); err != nil || !reflect.DeepEqual(got, dev) {
		t.Fatalf("saved development preferences = %+v, %v; want %+v", got, err, dev)
	}

	appBundleID = productionBundleID
	if got, err := loadPreferences(prodPath); err != nil || !reflect.DeepEqual(got, prod) {
		t.Fatalf("production preferences changed to %+v, %v; want %+v", got, err, prod)
	}
}

func TestPreferencesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SnipTick", "preferences.json")
	want := defaultPreferences()
	got, err := loadPreferences(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("missing file: got %+v, %v, want %+v", got, err, want)
	}

	want.Shortcut = shortcut{Key: 0x16, Modifiers: modControl | modOption, Label: "6"}
	want.CaptureSound = false
	want.Appearance = appearanceDark
	want.ScreenshotSaveFolder = filepath.Join(t.TempDir(), "截图 Archives")
	want.ScreenshotSaveFormat = screenshotFormatWebP
	want.PreviewPosition = previewPositionTopLeft
	want.TranslationTarget = translationTargetJa
	want.ActiveAIConnection = "test"
	want.AIConnections = []aiConnection{{ID: "test", Name: "Service", Protocol: aiCompletions, Endpoint: "https://example.test/v1", Model: "vision-mini"}}
	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = loadPreferences(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("saved settings: got %+v, %v, want %+v", got, err, want)
	}

	want = defaultPreferences()
	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = loadPreferences(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("replaced settings: got %+v, %v, want %+v", got, err, want)
	}
}

func TestPreferencesRejectInvalidShortcut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"mode":"preview","shortcut":{"key":21,"modifiers":0,"label":"4"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	if err == nil || !reflect.DeepEqual(got, defaultPreferences()) {
		t.Fatalf("invalid shortcut: got %+v, %v, want defaults and an error", got, err)
	}
}

func TestPreferencesKeepShortcutFromOldResultModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"mode":"preview","shortcut":{"key":25,"modifiers":6144,"label":"9"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	want := shortcut{Key: 25, Modifiers: modControl | modOption, Label: "9"}
	if err != nil || got.Shortcut != want {
		t.Fatalf("legacy preferences: got %+v, %v, want %+v", got, err, want)
	}
	if !got.CaptureSound {
		t.Fatal("legacy preferences should use the default capture sound setting")
	}
	if !got.AIRedaction {
		t.Fatal("legacy preferences missing ai_redaction should default to enabled")
	}
	if got.ScreenshotSaveFolder != "" {
		t.Fatalf("legacy preferences should use the default save folder, got %q", got.ScreenshotSaveFolder)
	}
	if got.ScreenshotSaveFormat != screenshotFormatPNG {
		t.Fatalf("legacy preferences should save PNG by default, got %q", got.ScreenshotSaveFormat)
	}
	if got.PreviewPosition != previewPositionBottomRight {
		t.Fatalf("legacy preferences should place previews at bottom-right by default, got %q", got.PreviewPosition)
	}
	if got.Appearance != appearanceSystem {
		t.Fatalf("legacy preferences should follow the system appearance, got %q", got.Appearance)
	}
}

func TestUnsupportedScreenshotSaveFormatFallsBackToPNG(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	prefs := defaultPreferences()
	prefs.ScreenshotSaveFormat = "unsupported"
	prefs.CaptureSound = false
	if err := savePreferences(path, prefs); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	if err != nil || got.ScreenshotSaveFormat != screenshotFormatPNG || got.CaptureSound {
		t.Fatalf("invalid format should fall back to PNG and keep other preferences: %+v, %v", got, err)
	}
}

func TestPreferencesRoundTripScreenshotShortcutKinds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value shortcut
		label string
	}{
		{"shift combo", shortcut{Key: 0, Modifiers: modShift, Label: "A"}, "⇧A"},
		{"double shift", shortcut{Modifiers: modShift, DoubleTap: true}, "⇧ ⇧"},
		{"double control", shortcut{Modifiers: modControl, DoubleTap: true}, "⌃ ⌃"},
		{"double option", shortcut{Modifiers: modOption, DoubleTap: true}, "⌥ ⌥"},
		{"double command", shortcut{Modifiers: modCommand, DoubleTap: true}, "⌘ ⌘"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "preferences.json")
			want := defaultPreferences()
			want.Shortcut = tc.value
			if err := savePreferences(path, want); err != nil {
				t.Fatal(err)
			}
			got, err := loadPreferences(path)
			if err != nil || !reflect.DeepEqual(got, want) || got.Shortcut.String() != tc.label {
				t.Fatalf("loadPreferences = %+v, %v; want %+v with label %q", got, err, want, tc.label)
			}
		})
	}
}

func TestDoubleTapRequiresOneModifier(t *testing.T) {
	for _, invalid := range []shortcut{
		{DoubleTap: true},
		{Modifiers: modShift | modOption, DoubleTap: true},
		{Modifiers: modOption, Key: 1, DoubleTap: true},
		{Modifiers: modOption, Label: "A", DoubleTap: true},
		{Modifiers: 1 << 30, DoubleTap: true},
	} {
		if invalid.valid() {
			t.Errorf("accepted invalid double tap %+v", invalid)
		}
	}
}

func TestPendingShortcutPersistsAlongsideActiveShortcut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	active := shortcut{Key: 1, Modifiers: modCommand, Label: "S"}
	pending := shortcut{Modifiers: modOption, DoubleTap: true}
	want := preferences{Shortcut: active, PendingShortcut: &pending, CaptureSound: false}

	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	if err != nil || got.Shortcut != active || got.selectedShortcut() != pending || got.CaptureSound {
		t.Fatalf("loadPreferences = %+v, %v; want active %v and selected %v", got, err, active, pending)
	}
}

func TestInvalidPendingShortcutPreservesActiveShortcut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	want := defaultPreferences()
	want.CaptureSound = false
	bad := shortcut{Key: 1, Modifiers: modCommand, Label: "S"}
	want.PendingShortcut = &bad

	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	want.PendingShortcut = nil
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("loadPreferences = %+v, %v; want %+v", got, err, want)
	}
}

func TestAIRedactionPreferenceMigrationAndExplicitFalsePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"shortcut":{"key":21,"modifiers":2560,"label":"4"},"capture_sound":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPreferences(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.AIRedaction {
		t.Fatal("existing stored preferences without ai_redaction should default to true")
	}

	loaded.AIRedaction = false
	if err := savePreferences(path, loaded); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == "" || !containsSubstring(string(raw), `"ai_redaction":false`) {
		t.Fatalf("expected explicit false persisted in JSON, got %s", string(raw))
	}
	reloaded, err := loadPreferences(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.AIRedaction {
		t.Fatal("explicit false ai_redaction must remain false across reload")
	}

	reloaded.AIRedaction = true
	if err := savePreferences(path, reloaded); err != nil {
		t.Fatal(err)
	}
	reloadedTrue, err := loadPreferences(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloadedTrue.AIRedaction {
		t.Fatal("explicit true ai_redaction must remain true across reload")
	}
}

func containsSubstring(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestColorCopyKeyPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	for _, key := range []string{"A", "Z", "0", "9", "", "Tab", "⌘C", " ", "你", "a"} {
		p := defaultPreferences()
		p.CaptureSound = false
		p.ColorCopyKey = key
		if err := savePreferences(path, p); err != nil {
			t.Fatal(err)
		}
		got, err := loadPreferences(path)
		if err != nil {
			t.Fatal(err)
		}
		want := "C"
		switch key {
		case "A", "Z", "0", "9":
			want = key
		}
		if got.ColorCopyKey != want || got.CaptureSound || got.Shortcut != p.Shortcut {
			t.Errorf("key %q got %q or changed unrelated settings", key, got.ColorCopyKey)
		}
	}
	if err := os.WriteFile(path, []byte(`{"capture_sound":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPreferences(path); err != nil || got.ColorCopyKey != "C" || got.CaptureSound {
		t.Fatal("legacy preferences must default to C")
	}
}

func TestPreviewPositionPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")

	// Missing file defaults to bottom-right.
	got, err := loadPreferences(path)
	if err != nil || got.PreviewPosition != previewPositionBottomRight {
		t.Fatalf("missing file preview position = %q, %v; want %q", got.PreviewPosition, err, previewPositionBottomRight)
	}

	// All four valid corners round-trip cleanly.
	for _, corner := range []previewPosition{
		previewPositionTopLeft,
		previewPositionTopRight,
		previewPositionBottomLeft,
		previewPositionBottomRight,
	} {
		p := defaultPreferences()
		p.PreviewPosition = corner
		if err := savePreferences(path, p); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadPreferences(path)
		if err != nil || loaded.PreviewPosition != corner {
			t.Fatalf("corner %q round-trip = %q, %v", corner, loaded.PreviewPosition, err)
		}
	}

	// Invalid values fall back to bottom-right without disturbing other settings.
	for _, invalid := range []previewPosition{"", "center", "TOP-LEFT", "unknown"} {
		p := defaultPreferences()
		p.CaptureSound = false
		p.PreviewPosition = invalid
		if err := savePreferences(path, p); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadPreferences(path)
		if err != nil || loaded.PreviewPosition != previewPositionBottomRight || loaded.CaptureSound {
			t.Fatalf("invalid position %q loaded %+v, %v; want bottom-right and preserved capture_sound", invalid, loaded, err)
		}
	}
}

func TestTranslationTargetPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")

	got, err := loadPreferences(path)
	if err != nil || got.TranslationTarget != translationTargetAuto {
		t.Fatalf("missing file translation target = %q, %v; want %q", got.TranslationTarget, err, translationTargetAuto)
	}

	for _, target := range allTranslationTargets {
		p := defaultPreferences()
		p.TranslationTarget = target
		if err := savePreferences(path, p); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadPreferences(path)
		if err != nil || loaded.TranslationTarget != target {
			t.Fatalf("target %q round-trip = %q, %v", target, loaded.TranslationTarget, err)
		}
	}

	for _, tc := range []struct {
		raw  translationTarget
		want translationTarget
	}{
		{"", translationTargetAuto},
		{"AUTO", translationTargetAuto},
		{"zh-CN", translationTargetZhHans},
		{"zh-TW", translationTargetZhHant},
		{"en-US", translationTargetEn},
		{"unknown-lang", translationTargetAuto},
	} {
		p := defaultPreferences()
		p.CaptureSound = false
		p.TranslationTarget = tc.raw
		if err := savePreferences(path, p); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadPreferences(path)
		if err != nil || loaded.TranslationTarget != tc.want || loaded.CaptureSound {
			t.Fatalf("raw target %q loaded %+v, %v; want %q and preserved capture_sound", tc.raw, loaded, err, tc.want)
		}
	}
}
