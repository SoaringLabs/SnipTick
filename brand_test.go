package main

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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
		prefs:        defaultPreferences(),
		version:      "0.2.0",
		settingsPage: settingsGeneral,
		permission:   true,
		registered:   true,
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
			permission, _ := view.Find(localized("Screen Recording"))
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

func capturePermissionLabels() []string {
	if runtime.GOOS == "windows" {
		return []string{"Couldn’t take a screenshot. Try again."}
	}
	return []string{"Request Permission", "Open System Settings"}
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
			for _, label := range []string{"Screenshot Shortcut", "Copy Color Value", "Capture Sound"} {
				if !visible(label) {
					t.Errorf("expected %q in the visible settings", label)
				}
			}
			shortcutRow, _ := view.Find(localized("Screenshot Shortcut"))
			colorRow, _ := view.Find(localized("Copy Color Value"))
			if distance := colorRow.Y - shortcutRow.Y; math.Abs(float64(distance-45)) > 1 {
				t.Errorf("expected 44-point rows with a divider, got %.1f points between labels", distance)
			}
			if sound, _ := view.Find(localized("Capture Sound")); math.Abs(float64(sound.Y-colorRow.Y-45)) > 1 {
				t.Error("color copy should use a standard shortcut row")
			}
			if err := view.Click(localized("General")); err != nil {
				t.Fatal(err)
			}
			// Measure the settled layout on both sides of the resize, after the tab slides in.
			view.Advance(dsTabPaneTransition(false).Duration)
			for _, label := range []string{"Language", "Allowed"} {
				if !visible(label) {
					t.Errorf("expected %q in General", label)
				}
			}
			login, found := view.AccessByRole(ui.RoleSwitch, localized("Launch at Login"))
			if !found || login.Disabled != isDevelopmentBuild() {
				t.Error("expected a visible login switch, disabled only in Dev")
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
			checkBtn, found := view.Find(localized("Check for Updates"))
			if !found || math.Abs(float64(checkBtn.Y+checkBtn.H/2-footerCenter)) > 1 {
				t.Errorf("expected %q centered vertically with the footer icon", localized("Check for Updates"))
			}
			nameBox, foundName := view.Find("SnipTick")
			versionText := fmt.Sprintf(localized("Version %s"), formatDisplayVersion(a.version, buildCommit))
			verBox, foundVer := view.Find(versionText)
			if !foundName || !foundVer || verBox.Y <= nameBox.Y {
				t.Errorf("expected two-line app identity (SnipTick above %q), got name=%v ver=%v", versionText, nameBox, verBox)
			}
			if _, devBadge := view.Find("Dev"); devBadge != isDevelopmentBuild() {
				t.Errorf("unexpected Dev channel badge visibility: got %v, want %v", devBadge, isDevelopmentBuild())
			}

			permission, _ := view.Find(localized("Screen Recording"))
			application, found := view.Find(localized("Application"))
			if !found || application.Y <= permission.Y || logo.Y <= application.Y {
				t.Error("expected the Application group after system permissions")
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
			for _, label := range capturePermissionLabels() {
				if !visible(label) {
					t.Errorf("expected %q in the visible permission notice", label)
				}
			}
			if err := view.Click(localized("Screenshot")); err != nil {
				t.Fatal(err)
			}
			shortcut, _ := view.Find(localized("Record Screenshot Shortcut"))
			sound, _ := view.Find(localized("Capture Sound"))
			feedback, found := view.Find(a.shortcutError)
			if !found || feedback.Y <= shortcut.Y || feedback.Y >= sound.Y {
				t.Error("shortcut error should appear between the shortcut and sound rows")
			}
		})
	}
}

func TestGeneralAppearanceSegmentsChooseAndSave(t *testing.T) {
	a := snipTick{
		prefs:        defaultPreferences(),
		prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
		settingsPage: settingsGeneral,
		language:     settingsLanguageLabel(""),
		permission:   true,
	}
	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	group, found := view.AccessByRole(ui.RoleRadioGroup, localized("Appearance Mode"))
	language, languageFound := view.Find(localized("Language"))
	appearance, hasAppearance := view.Find(localized("Appearance"))
	if !found || !languageFound || !hasAppearance || group.Bounds.H > dsControlHeight ||
		group.Bounds.X <= appearance.X+appearance.W ||
		math.Abs(float64(group.Bounds.Y+group.Bounds.H/2-appearance.Y-appearance.H/2)) > 1 ||
		math.Abs(float64(appearance.X-language.X)) > 1 || language.Y <= appearance.Y {
		t.Fatalf("expected inline appearance control above language: group=%+v appearance=%+v language=%+v", group.Bounds, appearance, language)
	}
	options := [...]struct {
		label string
		mode  appearanceMode
	}{
		{"Follow System", appearanceSystem},
		{"Light", appearanceLight},
		{"Dark", appearanceDark},
	}
	previousX := float32(0)
	for _, option := range options {
		radio, found := view.AccessByRole(ui.RoleRadio, localized(option.label))
		if !found || radio.Bounds.W <= 0 || radio.Bounds.Y < group.Bounds.Y || radio.Bounds.Y+radio.Bounds.H > group.Bounds.Y+group.Bounds.H || radio.Bounds.X <= previousX || radio.Checked != (option.mode == appearanceSystem) {
			t.Fatalf("unexpected appearance segment %q: %+v", option.label, radio)
		}
		previousX = radio.Bounds.X
	}
	for _, index := range [...]int{2, 1, 0} {
		option := options[index]
		radio, _ := view.AccessByRole(ui.RoleRadio, localized(option.label))
		view.ClickAt(radio.Bounds.X+radio.Bounds.W/2, radio.Bounds.Y+radio.Bounds.H/2)
		selected, _ := view.AccessByRole(ui.RoleRadio, localized(option.label))
		saved, err := loadPreferences(a.prefsPath)
		if !selected.Checked || a.prefs.Appearance != option.mode || err != nil || saved.Appearance != option.mode {
			t.Fatalf("appearance %q not selected and saved: active=%q saved=%q err=%v", option.label, a.prefs.Appearance, saved.Appearance, err)
		}
	}
	systemHeading, hasSystem := view.Find(localized("System"))
	updateButton, hasUpdate := view.AccessByRole(ui.RoleButton, localized("Check for Updates"))
	if err := view.Click(localized("Screenshot")); err != nil {
		t.Fatal(err)
	}
	redactionHeading, hasRedaction := view.Find(localized("Redaction"))
	folderButton, hasFolder := view.AccessByRole(ui.RoleButton, localized("Choose Folder…"))
	if !hasSystem || !hasRedaction || !hasUpdate || !hasFolder ||
		math.Abs(float64(systemHeading.X-redactionHeading.X)) > 1 ||
		math.Abs(float64((updateButton.Bounds.X+updateButton.Bounds.W)-(folderButton.Bounds.X+folderButton.Bounds.W))) > 1 {
		t.Fatalf("General groups must align with Screenshot groups: headings=%+v / %+v, trailing controls=%+v / %+v",
			systemHeading, redactionHeading, updateButton.Bounds, folderButton.Bounds)
	}
}

func TestSettingsDoubleTapUsesShortcutRow(t *testing.T) {
	prefs := defaultPreferences()
	prefs.Shortcut = shortcut{Modifiers: modOption, DoubleTap: true}
	a := snipTick{prefs: prefs, permission: true, registered: true}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	shortcutRow, _ := view.Find(localized("Screenshot Shortcut"))
	colorRow, _ := view.Find(localized("Copy Color Value"))
	if distance := colorRow.Y - shortcutRow.Y; math.Abs(float64(distance-45)) > 1 {
		t.Errorf("double tap should use the ordinary shortcut row, got %.1f points between labels", distance)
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
		{"sidebar background", 8, y, color.RGBA{0xec, 0xec, 0xef, 0xff}},
		{"window background", settingsSidebarWidth + 4, y, color.RGBA{0xf5, 0xf5, 0xf7, 0xff}},
		{"settings group", settingsSidebarWidth + settingsContentInset + 10, y, color.RGBA{0xff, 0xff, 0xff, 0xff}},
	} {
		if got := view.Image().RGBAAt(sample.x, sample.y); got != sample.want {
			t.Errorf("%s color = %v, want %v", sample.name, got, sample.want)
		}
	}
}

func TestSettingsSidebarSelectionHighlight(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduceMotion=%t", reduceMotion), func(t *testing.T) {
			a := snipTick{prefs: defaultPreferences(), permission: true, settingsPage: settingsRecent}
			view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: reduceMotion},
			})
			from, fromFound := view.AccessByRole(ui.RoleTab, localized("Recents"))
			to, toFound := view.AccessByRole(ui.RoleTab, localized("Device Sync"))
			if !fromFound || !toFound {
				t.Fatal("missing sidebar tabs")
			}
			x := int(from.Bounds.X + 3)
			startY := int(from.Bounds.Y + from.Bounds.H/2)
			endY := int(to.Bounds.Y + to.Bounds.H/2)
			initial := view.Image()
			fill := initial.RGBAAt(x, startY)
			if fill == initial.RGBAAt(x, endY) {
				t.Fatal("initial tab has no visible selection highlight")
			}
			if err := view.Click(localized("Device Sync")); err != nil {
				t.Fatal(err)
			}
			if reduceMotion {
				if frame := view.Image(); frame.RGBAAt(x, endY) != fill || frame.RGBAAt(x, startY) == fill {
					t.Fatal("reduced motion should switch the highlight immediately")
				}
				return
			}
			view.Advance(dsDurBase / 3)
			frame := view.Image()
			movingY := -1
			for y := startY; y <= endY; y++ {
				if frame.RGBAAt(x, y) == fill {
					movingY = y
					break
				}
			}
			if movingY <= startY || movingY >= int(to.Bounds.Y) || frame.RGBAAt(x, endY) == fill {
				t.Fatalf("highlight did not slide between the two tabs: fill starts at y=%d", movingY)
			}
			view.Key(0, ui.KeyDown)
			if a.settingsPage != settingsRecent || view.Image().RGBAAt(x, movingY) != fill {
				t.Fatal("keyboard selection interrupted the slide instead of retargeting it")
			}
			view.Advance(dsDurBase + time.Millisecond)
			if frame := view.Image(); frame.RGBAAt(x, startY) != fill || frame.RGBAAt(x, endY) == fill {
				t.Fatal("highlight did not settle on the keyboard-selected tab")
			}
		})
	}
}

func TestAISettingsSidebarAndConnectionForm(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), permission: true}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if err := view.Click(localized("AI")); err != nil {
		t.Fatal(err)
	}
	tab, found := view.AccessByRole(ui.RoleTab, localized("AI"))
	if !found || !tab.Selected {
		t.Fatal("expected the AI sidebar item to be selected")
	}
	view.Key(0, ui.KeyDown)
	if a.settingsPage != settingsDevices {
		t.Fatal("down arrow should move to Device Sync")
	}
	view.Key(0, ui.KeyDown)
	if a.settingsPage != settingsRecent {
		t.Fatal("down arrow should wrap to Recent Captures")
	}
	view.Key(0, ui.KeyUp)
	if a.settingsPage != settingsDevices {
		t.Fatal("up arrow should wrap back to Device Sync")
	}
	view.Key(0, ui.KeyUp)
	if a.settingsPage != settingsAI {
		t.Fatal("up arrow should activate the previous sidebar section")
	}
	if _, found := view.Find(localized("API Address")); found {
		t.Fatal("provider presets should supply the API address")
	}
	if _, found := view.Find(localized("Model ID")); found {
		t.Fatal("automatic setup should not ask for a model ID")
	}
	if err := view.Click(localized("Custom API")); err != nil {
		t.Fatal(err)
	}
	if _, found := view.Find(localized("API Address")); !found {
		t.Fatal("custom providers need an address field")
	}
	if err := view.Click(localized("Connect")); err != nil {
		t.Fatal(err)
	}
	if _, found := view.Find(localized("Enter a valid HTTPS API address. HTTP is allowed for loopback only.")); !found {
		t.Fatal("invalid URLs should show a form-level error")
	}
	view.Key(0, ui.KeyEscape)
	if _, found := view.Find(localized("API Address")); found {
		t.Fatal("Escape should collapse the selected provider form")
	}
	a.prefs.AIConnections = []aiConnection{{ID: "present", Name: "OpenAI", Model: "vision-mini", Protocol: aiResponses}}
	a.prefs.ActiveAIConnection = "present"
	view.Frame()
	if _, found := view.Find(localized("Current")); !found {
		t.Fatal("expected the selected connection to be marked")
	}
	if _, found := view.Find(localized("Current Model")); !found {
		t.Fatal("expected the pinned current card to show structured model specs")
	}
	if _, found := view.Find(fmt.Sprintf(localized("Automatic · %s"), "vision-mini")); !found {
		t.Fatal("expected the selected model ID to be visible without hovering")
	}
	if _, found := view.Find(localized("Provider Billing")); !found {
		t.Fatal("expected the pinned current card to show billing metadata")
	}
	menu, found := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" OpenAI")
	if !found || menu.Bounds.W > 46 {
		t.Fatal("expected a compact connection action menu")
	}
	a.prefs.AIConnections[0].Model = aiEndpointDefault
	view.Frame()
	if _, found := view.Find(localized("Provider Default Model")); !found {
		t.Fatal("expected a user-facing label when the endpoint chooses its own model")
	}

}

func TestAIQuickSetupLayoutAndKeyVisibility(t *testing.T) {
	a := snipTick{
		prefs: defaultPreferences(), permission: true, settingsPage: settingsAI,
		ai: aiSettings{
			detected: []detectedAISubscription{
				{protocol: aiCodex, name: "Codex", account: "alex@example.com"},
				{protocol: aiCodex, name: "Codex", account: "work@example.com"},
			},
		},
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, 600)
	bounds := func(role ui.Role, title string) ui.AccessInfo {
		t.Helper()
		item, found := view.AccessByRole(role, localized(title))
		if !found || item.Bounds.W == 0 || item.Bounds.H == 0 {
			t.Fatalf("expected visible %s, got %+v", title, item.Bounds)
		}
		return item
	}
	local := bounds(ui.RoleButton, "Use Account"+" Codex "+maskedAIAccount("alex@example.com"))
	second := bounds(ui.RoleButton, "Use Account"+" Codex "+maskedAIAccount("work@example.com"))
	openAI := bounds(ui.RoleButton, "OpenAI")
	gemini := bounds(ui.RoleButton, "Google Gemini")
	if local.Bounds.Y >= second.Bounds.Y || second.Bounds.Y >= openAI.Bounds.Y {
		t.Fatal("detected accounts should be listed above the API providers")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Sign In…")); found {
		t.Fatal("a detected Codex account should replace the separate browser sign-in row")
	}
	if _, found := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" Codex"); !found {
		t.Fatal("the detected account should retain a menu for signing in with a different account")
	}
	if openAI.Bounds.Y != gemini.Bounds.Y || openAI.Bounds.X >= gemini.Bounds.X {
		t.Fatal("expected the API catalog to use a two-column grid")
	}
	if view.HasText("alex@example.com") || view.HasText("work@example.com") {
		t.Fatal("detected account identifiers should be masked in the interface")
	}
	if err := view.Click("OpenAI"); err != nil {
		t.Fatal(err)
	}
	a.ai.key = "fixture-key"
	view.Frame()
	key := bounds(ui.RoleTextField, "API Key")
	if _, found := view.AccessByRole(ui.RoleTextField, localized("API Address")); found {
		t.Fatal("a provider preset should only ask for the API key")
	}
	if !key.Password {
		t.Fatal("the API key should start masked")
	}
	if err := view.Click(localized("Show API Key")); err != nil {
		t.Fatal(err)
	}
	if bounds(ui.RoleTextField, "API Key").Password {
		t.Fatal("the visibility button should reveal the draft key")
	}
	if err := view.Click(localized("Screenshot")); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(localized("AI")); err != nil {
		t.Fatal(err)
	}
	view.Advance(200 * time.Millisecond)
	if !bounds(ui.RoleTextField, "API Key").Password || a.ai.key != "fixture-key" {
		t.Fatal("switching pages should preserve the draft and mask it again")
	}
}

func TestAISettingsOmitSavedCodexFromAddConnection(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{{ID: "saved", Name: "Codex", Protocol: aiCodex, Account: "alex@example.com", Model: "vision"}}
	prefs.ActiveAIConnection = "saved"
	a := snipTick{prefs: prefs, permission: true, settingsPage: settingsAI}
	a.ai.setCodexAccount("alex@example.com")
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if err := view.Click(localized("Add Connection")); err != nil {
		t.Fatal(err)
	}
	if view.HasText(localized("Connect a Subscription")) {
		t.Fatal("adding a connection should omit the subscription group when Codex is already saved")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("OpenAI")); !found {
		t.Fatal("the API key catalog should remain available")
	}
	if err := view.Click(localized("Collapse")); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(localized("Add Connection")); err != nil {
		t.Fatal(err)
	}
	a.ai.setCodexAccount("work@example.com")
	view.Frame()
	if _, found := view.AccessByRole(ui.RoleButton, localized("Use Account")+" Codex "+maskedAIAccount("work@example.com")); !found {
		t.Fatal("a different detected Codex account should still be available to add")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Sign In…")); found {
		t.Fatal("a different local account should not cause a separate browser sign-in row")
	}
}

func TestAISettingsCancelsPendingCodexSignIn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job := &codexAccountJob{cancel: cancel, signIn: true}
	a := snipTick{
		prefs: defaultPreferences(), permission: true, settingsPage: settingsAI,
		ai: aiSettings{codexJob: job},
	}
	a.ai.setCodexAccount("alex@example.com")
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if err := view.Click(localized("Cancel Codex Sign-In")); err != nil {
		t.Fatalf("waiting for the browser left no way to cancel: %v", err)
	}
	if ctx.Err() != context.Canceled || a.ai.codexJob != nil {
		t.Fatal("cancel left the browser sign-in running")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Use Account")+" Codex "+maskedAIAccount("alex@example.com")); !found {
		t.Fatal("after cancellation, the original local login should be available again")
	}
	a.finishCodexAccountJob(job, "other@example.com", nil)
	if len(a.ai.detected) != 1 || a.ai.detected[0].account != "alex@example.com" || len(a.prefs.AIConnections) != 0 {
		t.Fatal("a late browser result must not connect after cancellation")
	}
}

func TestAISettingsDistinguishesDetectionAndSignInTimeout(t *testing.T) {
	detection := &codexAccountJob{}
	a := snipTick{
		prefs: defaultPreferences(), permission: true, settingsPage: settingsAI,
		ai: aiSettings{codexJob: detection},
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if _, found := view.AccessByRole(ui.RoleButton, localized("Sign In…")); !found {
		t.Fatal("browser sign-in should be available while no local login is known")
	}

	a.ai.setCodexAccount("alex@example.com")
	signIn := &codexAccountJob{signIn: true}
	a.ai.codexJob = signIn
	a.finishCodexAccountJob(signIn, "", context.DeadlineExceeded)
	view.Frame()
	if len(a.ai.detected) != 1 || a.ai.detected[0].account != "alex@example.com" || a.ai.codexJob != nil {
		t.Fatal("sign-in expiry must preserve the local login and clear the pending job")
	}
	if _, found := view.Find(localized("Codex sign-in timed out. Try again.")); !found {
		t.Fatal("sign-in expiry should explain what happened")
	}
	if _, found := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" Codex"); !found {
		t.Fatal("the local login should still offer alternate sign-in after a timeout")
	}
}

func TestAIConnectionSelectionWaitsForVerificationAndDoesNotFailOver(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{
		{ID: "first", Name: "First", Protocol: aiCodex},
		{ID: "second", Name: "Second", Protocol: aiResponses},
	}
	first, second := &aiJob{}, &aiJob{}
	a := snipTick{
		prefs: prefs, prefsPath: filepath.Join(t.TempDir(), "preferences.json"),
		ai: aiSettings{jobs: map[string]*aiJob{"first": first, "second": second}},
	}
	a.selectAIConnection("first")
	if a.prefs.ActiveAIConnection != "" {
		t.Fatal("an unverified connection must not be selectable")
	}
	a.finishAIProbe("first", first, aiModel{ID: "vision-first"}, nil)
	if a.prefs.ActiveAIConnection != "first" {
		t.Fatal("the first verified connection should become current")
	}
	a.finishAIProbe("second", second, aiModel{ID: "vision-second"}, nil)
	if a.prefs.ActiveAIConnection != "first" {
		t.Fatal("adding a verified connection must not replace the current one")
	}
	connection, _ := a.aiConnection("first")
	a.removeAIConnection(connection)
	late := &aiJob{}
	a.ai.jobs["second"] = late
	a.finishAIProbe("second", late, aiModel{ID: "vision-updated"}, nil)
	saved, err := loadPreferences(a.prefsPath)
	if err != nil || saved.ActiveAIConnection != "" || !saved.AISelectionRequired {
		t.Fatalf("removing the current connection should persist the need for explicit selection: %v", err)
	}
	a.selectAIConnection("second")
	if a.prefs.ActiveAIConnection != "second" || a.prefs.AISelectionRequired {
		t.Fatal("a verified connection should become current on explicit selection")
	}
}

func TestAIConnectionCancellationDiscardsLateResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job := &aiJob{cancel: cancel}
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{{ID: "present", Protocol: aiResponses}}
	a := snipTick{
		prefs: prefs, prefsPath: filepath.Join(t.TempDir(), "preferences.json"),
		ai: aiSettings{jobs: map[string]*aiJob{"present": job}},
	}
	a.cancelAIProbe("present")
	a.finishAIProbe("present", job, aiModel{ID: "late"}, nil)
	saved, err := loadPreferences(a.prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ActiveAIConnection != "" || saved.AIConnections[0].CheckIssue != aiCheckCancelled || saved.AIConnections[0].verified() || ctx.Err() != context.Canceled {
		t.Fatal("canceling must retain the connection as unverified and ignore a late result")
	}
}

func TestScreenshotSettingsShowsAIRedactionToggleAndDisclosure(t *testing.T) {
	a := snipTick{
		prefs:      defaultPreferences(),
		prefsPath:  filepath.Join(t.TempDir(), "preferences.json"),
		permission: true,
		registered: true,
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	toggle, found := view.AccessByRole(ui.RoleSwitch, localized("AI Redaction"))
	if !found || toggle.Offscreen || toggle.Disabled {
		t.Fatalf("expected visible enabled AI Auto-Redaction switch, got found=%v info=%+v", found, toggle)
	}
	if !a.prefs.AIRedaction {
		t.Fatal("AI Auto-Redaction should default on")
	}
	if !view.HasText(localized("Only local detection is active. Once an AI connection is verified, Redact will also send the selection to that provider.")) {
		t.Fatal("expected local-only status until a connection is verified")
	}
	a.prefs.AIConnections = []aiConnection{{ID: "oa", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1", Model: "vision"}}
	a.prefs.ActiveAIConnection = "oa"
	view = ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	disclosure := localized("Redact sends the selection to your verified AI provider to find more sensitive areas. Local detection always runs.")
	if !view.HasText(disclosure) {
		t.Fatalf("expected AI Auto-Redaction disclosure text %q in Screenshot settings", disclosure)
	}
	view.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
	if !view.HasText(localized("AI is off. Redact only uses local detection.")) {
		t.Fatal("expected local-only status after disabling AI")
	}
	if a.prefs.AIRedaction {
		t.Fatal("clicking AI Auto-Redaction switch should turn it off")
	}
	saved, err := loadPreferences(a.prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AIRedaction {
		t.Fatal("turning AI Auto-Redaction off should persist explicit false")
	}
}

func TestSettingsNarrowWindowLayout(t *testing.T) {
	const width = settingsMinimumWidth
	a := snipTick{prefs: defaultPreferences(), settingsPage: settingsGeneral, registered: true}
	view := ui.NewTester(a.settingsView, width, 620)
	for _, name := range capturePermissionLabels() {
		bound, ok := view.Find(localized(name))
		if !ok || bound.X+bound.W > width-settingsContentInset-12 {
			t.Errorf("%s must fit inside the permission notice, got %+v", name, bound)
		}
	}
	a.permission = true
	a.settingsPage = settingsScreenshot
	a.prefs.ScreenshotSaveFolder = "/tmp/Very long folder name for the screenshot collection"
	view = ui.NewTester(a.settingsView, width, 620)
	label, found := view.Find(localized("Default Save Folder"))
	if !found || label.H > 20 {
		t.Errorf("long folder should leave room for a single-line label, got %+v", label)
	}
	a.settingsPage = settingsAI
	view = ui.NewTester(a.settingsView, width, 620)
	first, ok := view.AccessByRole(ui.RoleButton, localized("OpenAI"))
	second, found := view.AccessByRole(ui.RoleButton, localized("Google Gemini"))
	if !ok || !found || second.Bounds.Y < first.Bounds.Y+first.Bounds.H {
		t.Errorf("expected stacked provider tiles, got %+v and %+v", first.Bounds, second.Bounds)
	}
}
