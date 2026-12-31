package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	modCommand = 1 << 8
	modShift   = 1 << 9
	modOption  = 1 << 11
	modControl = 1 << 12
)

type shortcut struct {
	Key       uint32 `json:"key"`
	Modifiers uint32 `json:"modifiers"`
	Label     string `json:"label"`
	DoubleTap bool   `json:"double_tap,omitempty"`
}

func isDevelopmentBuild() bool { return appBundleID != productionBundleID }

func appDisplayName() string {
	if isDevelopmentBuild() {
		return "SnipTick Dev"
	}
	return "SnipTick"
}

func defaultScreenshotShortcut() shortcut {
	key := shortcut{Key: 0x15, Modifiers: modOption | modShift, Label: "4"}
	if runtime.GOOS == "windows" {
		key.Key = '4'
	}
	if isDevelopmentBuild() {
		key.Modifiers |= modControl
	}
	return key
}

func (s shortcut) valid() bool {
	const known = modCommand | modShift | modOption | modControl
	if s.Modifiers == 0 || s.Modifiers & ^uint32(known) != 0 {
		return false
	}
	if s.DoubleTap {
		return s.Modifiers&(s.Modifiers-1) == 0 && s.Key == 0 && s.Label == ""
	}
	return (s.Key <= 127 || (runtime.GOOS == "windows" && s.Key <= 254)) && s.Label != ""
}

func (s shortcut) String() string {
	keys := modifierSymbols(s.Modifiers)
	if s.DoubleTap {
		return keys + " " + keys
	}
	return keys + s.Label
}

func modifierSymbols(modifiers uint32) string {
	var keys string
	if modifiers&modControl != 0 {
		keys += "⌃"
	}
	if modifiers&modOption != 0 {
		keys += "⌥"
	}
	if modifiers&modShift != 0 {
		keys += "⇧"
	}
	if modifiers&modCommand != 0 {
		keys += "⌘"
	}
	return keys
}

type appearanceMode string

const (
	appearanceSystem appearanceMode = ""
	appearanceLight  appearanceMode = "light"
	appearanceDark   appearanceMode = "dark"
)

const (
	screenshotFormatPNG  = "PNG"
	screenshotFormatJPEG = "JPEG"
	screenshotFormatTIFF = "TIFF"
	screenshotFormatWebP = "WebP"
)

type previewPosition string

const (
	previewPositionTopLeft     previewPosition = "top-left"
	previewPositionTopRight    previewPosition = "top-right"
	previewPositionBottomLeft  previewPosition = "bottom-left"
	previewPositionBottomRight previewPosition = "bottom-right"
)

func (p previewPosition) normalized() previewPosition {
	switch p {
	case previewPositionTopLeft, previewPositionTopRight, previewPositionBottomLeft, previewPositionBottomRight:
		return p
	default:
		return previewPositionBottomRight
	}
}

func (p previewPosition) isTop() bool {
	return p == previewPositionTopLeft || p == previewPositionTopRight
}

func (p previewPosition) isLeft() bool {
	return p == previewPositionTopLeft || p == previewPositionBottomLeft
}

func (p previewPosition) labelKey() string {
	switch p.normalized() {
	case previewPositionTopLeft:
		return "Top Left"
	case previewPositionTopRight:
		return "Top Right"
	case previewPositionBottomLeft:
		return "Bottom Left"
	default:
		return "Bottom Right"
	}
}

const defaultColorCopyKey = "C"

func validColorCopyKey(key string) bool {
	return len(key) == 1 && (key[0] >= 'A' && key[0] <= 'Z' || key[0] >= '0' && key[0] <= '9')
}

type preferences struct {
	ColorCopyKey            string            `json:"color_copy_key"`
	Shortcut                shortcut          `json:"shortcut"`
	PendingShortcut         *shortcut         `json:"pending_shortcut,omitempty"`
	DisableImageFileDrag    bool              `json:"disable_image_file_drag,omitempty"`
	HidePinsDuringCapture   bool              `json:"hide_pins_during_capture"`
	TranslationShortcut     shortcut          `json:"translation_shortcut,omitzero"`
	PinShortcut             shortcut          `json:"pin_shortcut,omitzero"`
	CaptureSound            bool              `json:"capture_sound"`
	Appearance              appearanceMode    `json:"appearance,omitempty"`
	AIRedaction             bool              `json:"ai_redaction"`
	ScreenshotSaveFolder    string            `json:"screenshot_save_folder,omitempty"`
	ScreenshotSaveFormat    string            `json:"screenshot_save_format,omitempty"`
	PreviewPosition         previewPosition   `json:"preview_position,omitempty"`
	AIConnections           []aiConnection    `json:"ai_connections,omitempty"`
	ActiveAIConnection      string            `json:"active_ai_connection,omitempty"`
	AISelectionRequired     bool              `json:"ai_selection_required,omitempty"`
	TranslationShowOriginal bool              `json:"translation_show_original,omitempty"`
	TranslationTextOnly     bool              `json:"translation_text_only,omitempty"`
	TranslationTarget       translationTarget `json:"translation_target,omitempty"`
	DeviceSyncEnabled       bool              `json:"device_sync_enabled,omitempty"`
	PairedDevices           []pairedDevice    `json:"paired_devices,omitempty"`
}

func (p preferences) selectedShortcut() shortcut {
	if p.PendingShortcut != nil {
		return *p.PendingShortcut
	}
	return p.Shortcut
}

func defaultPreferences() preferences {
	return preferences{
		Shortcut:              defaultScreenshotShortcut(),
		ColorCopyKey:          defaultColorCopyKey,
		CaptureSound:          true,
		HidePinsDuringCapture: true,
		AIRedaction:           true,
		ScreenshotSaveFormat:  screenshotFormatPNG,
		PreviewPosition:       previewPositionBottomRight,
		TranslationTarget:     translationTargetAuto,
	}
}

// Keep screenshots and device-specific shortcuts out of Windows roaming profiles.
func applicationDataDir() (string, error) {
	if runtime.GOOS == "windows" {
		return os.UserCacheDir()
	}
	return os.UserConfigDir()
}
func preferencesPath() (string, error) {
	base, err := applicationDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appDisplayName(), "preferences.json"), nil
}

func recentCapturesDirectory() (string, error) {
	base, err := applicationDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appDisplayName(), "RecentCaptures"), nil
}

func loadPreferences(path string) (preferences, error) {
	prefs := defaultPreferences()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	if err := json.Unmarshal(data, &prefs); err != nil {
		return defaultPreferences(), err
	}
	if !validColorCopyKey(prefs.ColorCopyKey) {
		prefs.ColorCopyKey = defaultColorCopyKey
	}
	if !prefs.Shortcut.valid() {
		return defaultPreferences(), fmt.Errorf("invalid saved settings at %s", path)
	}
	if pending := prefs.PendingShortcut; pending != nil && (!pending.DoubleTap || !pending.valid()) {
		prefs.PendingShortcut = nil
	}
	if !prefs.TranslationShortcut.valid() || prefs.TranslationShortcut.DoubleTap {
		prefs.TranslationShortcut = shortcut{}
	}
	if !prefs.PinShortcut.valid() || prefs.PinShortcut.DoubleTap {
		prefs.PinShortcut = shortcut{}
	}
	switch prefs.Appearance {
	case appearanceLight, appearanceDark:
	default:
		prefs.Appearance = appearanceSystem
	}
	switch prefs.ScreenshotSaveFormat {
	case screenshotFormatJPEG, screenshotFormatTIFF, screenshotFormatWebP:
	default:
		prefs.ScreenshotSaveFormat = screenshotFormatPNG
	}
	prefs.PreviewPosition = prefs.PreviewPosition.normalized()
	prefs.TranslationTarget = prefs.TranslationTarget.normalized()
	prefs.PairedDevices = sanitizePairedDevices(prefs.PairedDevices)
	return prefs, nil
}

func savePreferences(path string, prefs preferences) error {
	if path == "" {
		return errors.New("missing preferences path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".preferences-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(prefs)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
