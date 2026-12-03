package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferencesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SnipTick", "preferences.json")
	want := defaultPreferences()
	got, err := loadPreferences(path)
	if err != nil || got != want {
		t.Fatalf("missing file: got %+v, %v, want %+v", got, err, want)
	}

	want.Shortcut = shortcut{Key: 0x16, Modifiers: modControl | modOption, Label: "6"}
	want.CaptureSound = false
	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = loadPreferences(path)
	if err != nil || got != want {
		t.Fatalf("saved settings: got %+v, %v, want %+v", got, err, want)
	}

	want = defaultPreferences()
	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = loadPreferences(path)
	if err != nil || got != want {
		t.Fatalf("replaced settings: got %+v, %v, want %+v", got, err, want)
	}
}

func TestPreferencesRejectInvalidShortcut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"mode":"preview","shortcut":{"key":21,"modifiers":0,"label":"4"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := loadPreferences(path)
	if err == nil || got != defaultPreferences() {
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
}
