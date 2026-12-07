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
}
