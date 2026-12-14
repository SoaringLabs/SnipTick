//go:build darwin && !ios && !sniptick_release

package main

import (
	"os"
	"strings"
	"testing"
)

func TestColorPickerFormattingAndGeometry(t *testing.T) {
	if errMsg := testColorPickerFormattingAndGeometry(); errMsg != "" {
		t.Fatal(errMsg)
	}
}

func TestColorPickerSamplingSRGBAndPerformance(t *testing.T) {
	if errMsg := testColorPickerSamplingSRGBAndPerformance(); errMsg != "" {
		t.Fatal(errMsg)
	}
}

func TestColorPickerChromaticStyleAndLoupe(t *testing.T) {
	var errMsg string
	runOnMainThread(func() {
		errMsg = testColorPickerChromaticStyle()
	})
	if errMsg != "" {
		t.Fatal(errMsg)
	}
}

func TestColorPickerSelectionInteractions(t *testing.T) {
	prevHistoryCount := len(app.recent.items)
	prevPreviewCount := len(app.previews.items)
	app.capturing = true

	var errMsg string
	runOnMainThread(func() {
		errMsg = testColorPickerSelectionInteractions()
	})
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if app.capturing {
		t.Fatal("app.capturing stayed true after copying color with C")
	}
	if len(app.recent.items) != prevHistoryCount {
		t.Fatalf("color copy wrote %d recent history items; want 0", len(app.recent.items)-prevHistoryCount)
	}
	if len(app.previews.items) != prevPreviewCount {
		t.Fatalf("color copy created %d screenshot previews; want 0", len(app.previews.items)-prevPreviewCount)
	}
}

func TestColorPickerLocalizationEntries(t *testing.T) {
	raw, err := os.ReadFile("locales/zh-Hans.lproj/Localizable.strings")
	if err != nil {
		t.Fatalf("read zh-Hans Localizable.strings: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		`"12× Zoom" = "12× 放大";`,
		`"%@ to copy" = "按 %@ 复制";`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("zh-Hans Localizable.strings missing %s", want)
		}
	}
}
