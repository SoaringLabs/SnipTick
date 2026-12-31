//go:build (darwin && !ios) || windows

package main

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDesignSystemPaletteLightDarkHighContrast(t *testing.T) {
	light := snipTickPaletteFor(false, false, false)
	dark := snipTickPaletteFor(true, false, false)
	lightHC := snipTickPaletteFor(false, true, false)
	darkHC := snipTickPaletteFor(true, true, false)
	lightOpaque := snipTickPaletteFor(false, false, true)

	if light.accent != ui.Hex("#5145cd") || dark.accent != ui.Hex("#a5b4fc") {
		t.Fatalf("unexpected brand accents: light=%v dark=%v", light.accent, dark.accent)
	}
	if lightHC.accent != ui.Hex("#3e32b5") || lightHC.textPrimary != ui.Hex("#000000") {
		t.Fatalf("unexpected light high-contrast palette: accent=%v text=%v", lightHC.accent, lightHC.textPrimary)
	}
	if darkHC.accent != ui.Hex("#c7d2fe") || darkHC.textPrimary != ui.Hex("#ffffff") {
		t.Fatalf("unexpected dark high-contrast palette: accent=%v text=%v", darkHC.accent, darkHC.textPrimary)
	}
	if lightHC.hairline.A <= light.hairline.A || darkHC.hairline.A <= dark.hairline.A {
		t.Fatal("high contrast should strengthen hairlines")
	}
	if lightOpaque.surfacePopover.A != 255 {
		t.Fatalf("reduce transparency should make popover surface opaque, got alpha=%d", lightOpaque.surfacePopover.A)
	}
	if dsTypePlaceholder >= dsTypeFormLabel {
		t.Fatalf("placeholder size (%.1f) must be smaller than form label size (%.1f)", dsTypePlaceholder, dsTypeFormLabel)
	}
}

func TestDesignSystemMotionRespectsReduceMotion(t *testing.T) {
	normalPop := dsPopoverTransition(false)
	reducedPop := dsPopoverTransition(true)
	if normalPop.Duration != dsDurSelectOpen || normalPop.ExitDuration != dsDurSelectClose {
		t.Fatalf("popover durations = %v/%v, want %v/%v", normalPop.Duration, normalPop.ExitDuration, dsDurSelectOpen, dsDurSelectClose)
	}
	if normalPop.Enter == nil || normalPop.Enter.Scale == 0 || !normalPop.Enter.Flip {
		t.Fatalf("normal popover enter should scale and flip with anchor, got %+v", normalPop.Enter)
	}
	if reducedPop.Duration != dsDurMicro || reducedPop.Enter.Y != 0 || reducedPop.Enter.Scale != 0 || reducedPop.Exit.Y != 0 || reducedPop.Exit.Scale != 0 {
		t.Fatalf("reduced-motion popover should fade in place over %v, got %+v", dsDurMicro, reducedPop)
	}

	reducedDisc := dsDisclosureTransition(true)
	if reducedDisc.Duration != dsDurMicro || reducedDisc.Enter.Collapse || reducedDisc.Exit.Collapse {
		t.Fatalf("reduced-motion disclosure should not animate collapse/travel, got %+v", reducedDisc)
	}
}

func TestDSSelectKeyboardSemanticsAndInterruptibility(t *testing.T) {
	choices := []string{"Follow System", "简体中文", "English"}
	selected := choices[0]

	view := ui.NewTester(func(c *ui.Context) {
		applySnipTickTheme(c)
		ui.Column(c).Fill().Padding(16).AlignItems(ui.End).Children(func() {
			dsSelect(c, &selected, choices, "Language")
		})
	}, 360, 220)

	trigger, found := view.AccessByRole(ui.RolePopUpButton, "Language")
	if !found || trigger.Bounds.H != dsControlHeight {
		t.Fatalf("expected %vpt popup button for dsSelect, found=%v bounds=%+v", dsControlHeight, found, trigger.Bounds)
	}

	// Open with keyboard and navigate options.
	view.Key(0, ui.KeyTab)
	view.Key(0, ui.KeyDown)
	if !view.HasText("English") {
		t.Fatal("Down arrow should open the select popover")
	}
	if _, found := view.AccessByRole(ui.RoleOption, "English"); !found {
		t.Fatal("expected native RoleOption entries inside the select popover")
	}
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyEnter)
	if selected != "简体中文" {
		t.Fatalf("selected = %q, want 简体中文", selected)
	}

	// Interruptible close -> reopen mid-exit without losing options or state.
	view.Key(0, ui.KeyDown)
	view.Advance(dsDurSelectOpen)
	view.Key(0, ui.KeyEscape)
	view.Advance(dsDurSelectClose / 2)
	view.Key(0, ui.KeyDown)
	view.Advance(dsDurSelectOpen)
	if !view.HasText("English") {
		t.Fatal("reopening mid-exit should restore the select popover cleanly")
	}
	view.Key(0, ui.KeyEnd)
	view.Key(0, ui.KeyEnter)
	if selected != "English" {
		t.Fatalf("End+Enter selected = %q, want English", selected)
	}
}

func TestDSSelectLabeledChoosesFromScrollableModelList(t *testing.T) {
	options := []string{""}
	for i := range 40 {
		options = append(options, fmt.Sprintf("vision-%02d", i))
	}
	selected := ""
	view := ui.NewTesterWith(func(c *ui.Context) {
		choice := selected
		trigger, _ := dsSelectLabeled(c, &choice, options, dsSelectLabels{
			label: "Model", value: "Recommended",
			option: func(id string) string {
				if id == "" {
					return "Automatic"
				}
				return id
			},
		})
		if trigger.Changed() {
			selected = choice
		}
	}, 400, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})

	if err := view.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("vision-01"); err != nil {
		t.Fatal(err)
	}
	if selected != "vision-01" {
		t.Fatalf("clicked model = %q, want vision-01", selected)
	}
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyEnd)
	view.Key(0, ui.KeyEnter)
	if selected != "vision-39" {
		t.Fatalf("keyboard-selected model = %q, want vision-39", selected)
	}
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyHome)
	view.Key(0, ui.KeyEnter)
	if selected != "" {
		t.Fatalf("automatic selection = %q, want empty manual model", selected)
	}
}

func TestAIModelPickerAppliesChoiceWithoutVerification(t *testing.T) {
	conn := aiConnection{ID: "codex", Name: "Codex", Protocol: aiCodex}
	job := &aiJob{}
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{conn}
	a := snipTick{
		prefs: prefs, prefsPath: filepath.Join(t.TempDir(), "preferences.json"),
		permission: true, settingsPage: settingsAI,
		ai: aiSettings{
			jobs: map[string]*aiJob{conn.ID: job},
			modelCatalogs: map[string]*aiModelCatalog{
				conn.ID: {models: []aiModel{
					{ID: "vision-first"},
					{ID: "vision-manual", Effort: "minimal"},
					{ID: "vision-second"},
				}},
			},
		},
	}
	a.finishAIProbe(conn.ID, job, aiModel{ID: "vision-auto", Effort: "low"}, nil)
	if current, ready := a.readyAIConnection(); !ready || current.AutomaticModel != "vision-auto" || current.ManualModel != "" {
		t.Fatalf("initial automatic selection = %+v, ready=%v", current, ready)
	}

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	openPicker := func() {
		t.Helper()
		picker, found := view.AccessByRole(ui.RolePopUpButton, localized("Current Model"))
		if !found || picker.Disabled || picker.Offscreen {
			t.Fatalf("model picker unavailable: %+v", picker)
		}
		view.ClickAt(picker.Bounds.X+picker.Bounds.W/2, picker.Bounds.Y+picker.Bounds.H/2)
	}
	choose := func(option string) {
		t.Helper()
		if err := view.Click(option); err != nil {
			t.Fatal(err)
		}
		if len(a.ai.jobs) != 0 {
			t.Fatalf("choosing %q started a verification job", option)
		}
	}

	openPicker()
	choose("vision-manual")
	if current, ready := a.readyAIConnection(); !ready || current.Model != "vision-manual" || current.Effort != "minimal" {
		t.Fatalf("effective model immediately after picking = %+v, ready=%v", current, ready)
	}
	saved, err := loadPreferences(a.prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if current := saved.AIConnections[0]; current.Model != "vision-manual" || current.ManualModel != "vision-manual" || current.AutomaticModel != "vision-auto" {
		t.Fatalf("saved manual connection = %+v", current)
	}

	openPicker()
	first, foundFirst := view.AccessByRole(ui.RoleOption, "vision-first")
	selected, foundSelected := view.AccessByRole(ui.RoleOption, "vision-manual")
	last, foundLast := view.AccessByRole(ui.RoleOption, "vision-second")
	if !foundFirst || !foundSelected || !foundLast || !selected.Selected ||
		first.PosInSet != 2 || selected.PosInSet != 3 || last.PosInSet != 4 {
		t.Fatalf("expected the selected model in the original order, got positions %d, %d, %d, selected=%v",
			first.PosInSet, selected.PosInSet, last.PosInSet, selected.Selected)
	}
	choose(localized("Automatic Model"))
	saved, err = loadPreferences(a.prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if current := saved.AIConnections[0]; current.Model != "vision-auto" || current.ManualModel != "" || current.Effort != "low" || saved.ActiveAIConnection != conn.ID {
		t.Fatalf("saved automatic connection = %+v, active=%q", current, saved.ActiveAIConnection)
	}
}

func TestAIModelPickerPreservesLegacySelectionOnSaveFailure(t *testing.T) {
	conn := aiConnection{ID: "codex", Protocol: aiCodex, Model: "vision-auto", Effort: "low"}
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{conn}
	prefs.ActiveAIConnection = conn.ID
	a := snipTick{prefs: prefs, prefsPath: t.TempDir()}
	manual := aiModel{ID: "vision-manual", Effort: "minimal"}

	a.selectAIModel(conn.ID, manual)
	if current, ready := a.readyAIConnection(); !ready || current != conn || a.ai.notice == "" {
		t.Fatalf("effective connection after failed save = %+v, ready=%v, notice=%q", current, ready, a.ai.notice)
	}

	a.prefsPath = filepath.Join(a.prefsPath, "preferences.json")
	a.selectAIModel(conn.ID, manual)
	if current, ready := a.readyAIConnection(); !ready || current.Model != manual.ID || current.AutomaticModel != conn.Model || current.AutomaticEffort != conn.Effort {
		t.Fatalf("effective connection after save = %+v, ready=%v", current, ready)
	}
}

func TestAIConnectionOptionAStructureDisclosureSwapAndFocus(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{
		{ID: "codex", Name: "Codex", Protocol: aiCodex, Account: "alex@example.com", Model: "gpt-5.4"},
		{ID: "openai", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1", Model: "gpt-5-mini"},
		{ID: "gemini", Name: "Google Gemini", Protocol: aiGemini, Endpoint: "https://generativelanguage.googleapis.com/v1beta", CheckIssue: aiCheckAuth},
	}
	prefs.ActiveAIConnection = "codex"
	a := snipTick{
		prefs:        prefs,
		prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
		permission:   true,
		settingsPage: settingsAI,
		ai: aiSettings{modelCatalogs: map[string]*aiModelCatalog{
			"codex":  {models: []aiModel{{ID: "codex-alternate"}}},
			"openai": {models: []aiModel{{ID: "openai-alternate"}}},
		}},
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, 640)

	// Current pinned card sits above Other Saved Connections, with aligned trailing menu buttons.
	currentHead, okHead1 := view.Find(localized("Current Connection"))
	othersHead, okHead2 := view.Find(localized("Other Connections"))
	menuCodex, okMenu1 := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" Codex")
	menuOpenAI, okMenu2 := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" OpenAI")
	menuGemini, okMenu3 := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" Google Gemini")
	setOpenAI, okSet := view.AccessByRole(ui.RoleButton, localized("Set as Current")+" OpenAI")
	if !okHead1 || !okHead2 || !okMenu1 || !okMenu2 || !okMenu3 || !okSet {
		t.Fatalf("missing Option A controls: head1=%v head2=%v menus=%v/%v/%v set=%v", okHead1, okHead2, okMenu1, okMenu2, okMenu3, okSet)
	}
	if currentHead.Y >= othersHead.Y || menuCodex.Bounds.Y >= menuOpenAI.Bounds.Y || menuOpenAI.Bounds.Y >= menuGemini.Bounds.Y {
		t.Fatalf("expected current card above other rows: head1=%.1f head2=%.1f codex=%.1f openai=%.1f gemini=%.1f",
			currentHead.Y, othersHead.Y, menuCodex.Bounds.Y, menuOpenAI.Bounds.Y, menuGemini.Bounds.Y)
	}
	if setOpenAI.Bounds.H != dsCompactControlHeight {
		t.Fatalf("Set as Current height = %.1f, want %.1f", setOpenAI.Bounds.H, dsCompactControlHeight)
	}
	if math.Abs(float64(menuCodex.Bounds.X-menuOpenAI.Bounds.X)) > 1 || math.Abs(float64(menuOpenAI.Bounds.X-menuGemini.Bounds.X)) > 1 {
		t.Fatalf("menu buttons should share trailing axis: codex=%.1f openai=%.1f gemini=%.1f",
			menuCodex.Bounds.X, menuOpenAI.Bounds.X, menuGemini.Bounds.X)
	}
	currentPicker, found := view.AccessByRole(ui.RolePopUpButton, localized("Current Model"))
	if !found || currentPicker.Bounds.W != settingsControlWidth || currentPicker.Offscreen || currentPicker.Value != fmt.Sprintf(localized("Automatic · %s"), "gpt-5.4") {
		t.Fatalf("current model select = %+v, found=%v", currentPicker, found)
	}
	view.ClickAt(currentPicker.Bounds.X+currentPicker.Bounds.W/2, currentPicker.Bounds.Y+currentPicker.Bounds.H/2)
	view.Advance(dsDurSelectOpen)
	if !view.HasText(localized("Automatic Model")) || !view.HasText("codex-alternate") || view.HasText("openai-alternate") {
		t.Fatalf("current model select should list options from the current connection, got %v", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	view.Advance(dsDurSelectClose)

	// Inactive non-ready row shows concise warning recovery without Set as Current or false ready.
	if _, found := view.AccessByRole(ui.RoleButton, localized("Set as Current")+" Google Gemini"); found {
		t.Fatal("non-ready connection must not offer Set as Current")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Replace API Key")+" Google Gemini"); !found {
		t.Fatal("non-ready inactive connection must surface direct recovery action")
	}

	// Collapsed other rows keep full endpoint & billing tucked inside the disclosure drawer.
	if view.HasText("https://api.openai.com/v1") {
		t.Fatal("collapsed other row should not show full endpoint before disclosure")
	}

	// Clicking row to inspect details must NEVER activate OpenAI, and reveals safe details + actions.
	if err := view.Click(localized("Inspect Details") + " OpenAI"); err != nil {
		t.Fatal(err)
	}
	view.Advance(dsDurDisclosure)
	if a.prefs.ActiveAIConnection != "codex" {
		t.Fatalf("inspecting details must never switch current connection, got active=%q", a.prefs.ActiveAIConnection)
	}
	picker, hasPicker := view.AccessByRole(ui.RolePopUpButton, localized("Model"))
	if !view.HasText("https://api.openai.com/v1") || !hasPicker || picker.Bounds.W != settingsControlWidth || picker.Value != fmt.Sprintf(localized("Automatic · %s"), "gpt-5-mini") {
		t.Fatal("disclosure drawer should reveal safe endpoint and model mode")
	}
	modelLabel, foundLabel := view.Find(localized("Model"))
	if !foundLabel || math.Abs(float64(modelLabel.Y+modelLabel.H/2-picker.Bounds.Y-picker.Bounds.H/2)) > 1 {
		t.Fatalf("model label should be centered against its dropdown, label=%+v dropdown=%+v", modelLabel, picker.Bounds)
	}
	remove, foundRemove := view.AccessByRole(ui.RoleButton, localized("Remove Connection")+" OpenAI")
	if !foundRemove || remove.Bounds.Y-picker.Bounds.Y-picker.Bounds.H < 20 {
		t.Fatalf("footer should be separated from the dropdown, dropdown=%+v footer=%+v", picker.Bounds, remove.Bounds)
	}
	view.ClickAt(picker.Bounds.X+picker.Bounds.W/2, picker.Bounds.Y+picker.Bounds.H/2)
	view.Advance(dsDurSelectOpen)
	if !view.HasText("openai-alternate") || view.HasText("codex-alternate") {
		t.Fatal("inspected connection should show its own catalog")
	}
	view.Key(0, ui.KeyEscape)
	view.Advance(dsDurSelectClose)

	// Nested Escape semantics: open Specify Model inside drawer -> first Escape closes form, second closes drawer & restores focus.
	if err := view.Click(localized("Specify Model")); err != nil {
		t.Fatal(err)
	}
	if !view.Focused(localized("Model ID")) {
		t.Fatal("opening Specify Model should focus the Model ID input")
	}
	view.Key(0, ui.KeyEscape)
	if _, found := view.AccessByRole(ui.RoleTextField, localized("Model ID")); found {
		t.Fatal("first Escape should close inline Specify Model form")
	}
	if !view.HasText("https://api.openai.com/v1") {
		t.Fatal("closing inline form should keep the inspected drawer open")
	}
	if !view.Focused(localized("Inspect Details") + " OpenAI") {
		t.Fatal("closing inline form should restore focus to the connection row")
	}
	view.Key(0, ui.KeyEscape)
	view.Advance(dsDurFast)
	if view.HasText("https://api.openai.com/v1") {
		t.Fatal("second Escape should collapse the inspected drawer")
	}
	if !view.Focused(localized("Inspect Details") + " OpenAI") {
		t.Fatal("collapsing drawer with Escape should preserve focus on the connection row")
	}

	// Explicit Set as Current swaps OpenAI to the pinned current card and moves focus cleanly.
	if err := view.Click(localized("Set as Current") + " OpenAI"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.ActiveAIConnection != "openai" {
		t.Fatalf("active connection = %q, want openai", a.prefs.ActiveAIConnection)
	}
	menuOpenAIAfter, _ := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" OpenAI")
	menuCodexAfter, _ := view.AccessByRole(ui.RoleMenuButton, localized("Connection Actions")+" Codex")
	if menuOpenAIAfter.Bounds.Y >= menuCodexAfter.Bounds.Y {
		t.Fatalf("after swap, OpenAI should be above Codex: openai=%.1f codex=%.1f", menuOpenAIAfter.Bounds.Y, menuCodexAfter.Bounds.Y)
	}
	if !view.Focused(localized("Connection Actions") + " OpenAI") {
		t.Fatal("switching current connection should move focus logically to the current card menu button")
	}

	// Add Another Connection Escape focus restoration.
	if err := view.Click(localized("Add Connection")); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyEscape)
	if !view.Focused(localized("Add Connection")) {
		t.Fatal("closing Add Connection catalog with Escape should return focus to Add Another Connection")
	}
}

func TestAIConnectionOptionAVerificationCancelRecoveryNoCurrentAndSingle(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{
		{ID: "openai", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1"},
		{ID: "codex", Name: "Codex", Protocol: aiCodex, Account: "alex@example.com", Model: "gpt-5.4"},
	}
	prefs.ActiveAIConnection = "openai"
	canceled := false
	a := snipTick{
		prefs:        prefs,
		prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
		permission:   true,
		settingsPage: settingsAI,
		ai:           aiSettings{jobs: map[string]*aiJob{"openai": {cancel: func() { canceled = true }}}},
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, 600)

	// Active connection verifying stays pinned as Current · Verifying with direct Cancel Verification.
	if _, found := view.Find(localized("Current · Verifying")); !found {
		t.Fatal("active connection must report Current · Verifying while probing")
	}
	if !view.HasText(localized("Unavailable")) || !view.HasText(localized("Verifying with a test image…")) {
		t.Fatal("verifying active card must not show false ready model state")
	}
	if err := view.Click(localized("Cancel Verification") + " OpenAI"); err != nil {
		t.Fatalf("expected direct Cancel Verification on active card: %v", err)
	}
	if !canceled {
		t.Fatal("clicking Cancel Verification should cancel the active probe")
	}
	if a.prefs.ActiveAIConnection != "openai" {
		t.Fatalf("canceling verification must preserve active connection, got %q", a.prefs.ActiveAIConnection)
	}
	if _, found := view.Find(localized("Current · Action needed")); !found {
		t.Fatal("canceled active connection must report Current · Action needed")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Continue Verification")); !found {
		t.Fatal("canceled active connection must offer Continue Verification")
	}

	// Vision failure on active card offers both Retry and Specify Model directly.
	a.prefs.AIConnections[0].CheckIssue = aiCheckVision
	view.Frame()
	if _, found := view.AccessByRole(ui.RoleButton, localized("Retry")); !found {
		t.Fatal("vision failure on active card should offer Retry")
	}
	if _, found := view.AccessByRole(ui.RoleButton, localized("Specify Model")); !found {
		t.Fatal("vision failure on active card should offer Specify Model")
	}

	// Removing active connection enters explicit no-current state with no silent fallback.
	openAIConn, _ := a.aiConnection("openai")
	a.removeAIConnection(openAIConn)
	view.Frame()
	if a.prefs.ActiveAIConnection != "" || !a.prefs.AISelectionRequired {
		t.Fatalf("removing active connection should not silently fall back: active=%q required=%v",
			a.prefs.ActiveAIConnection, a.prefs.AISelectionRequired)
	}
	if !view.HasText(localized("Choose a verified connection below.")) {
		t.Fatal("no-current state should render explicit warning prompt")
	}
	if !view.HasText(localized("Available Connections")) {
		t.Fatal("no-current list should label remaining connections as Available Connections")
	}

	// Selecting the single remaining connection hides the Others section cleanly.
	if err := view.Click(localized("Set as Current") + " Codex"); err != nil {
		t.Fatal(err)
	}
	if view.HasText(localized("Other Connections")) || view.HasText(localized("Available Connections")) {
		t.Fatal("single active connection should omit the Other/Available Connections list")
	}
}

func TestAIConnectionOptionADisambiguationAndNarrow480Stress(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{
		{ID: "oa-1", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1", CheckIssue: aiCheckVision},
		{ID: "oa-2", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1", Model: "gpt-5.4-vision-preview-2026-09", ManualModel: "gpt-5.4-vision-preview-2026-09"},
		{ID: "oa-eu", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://eu-proxy.team.example.com/v1", Model: "gpt-4.1-mini"},
		{ID: "codex-work", Name: "Codex", Protocol: aiCodex, Account: "alex.chen.workspace@long-enterprise-domain.example.org"},
		{ID: "custom-long", Name: "自定义兼容接口 · 多模态审阅专用网关 Enterprise Gateway", Protocol: aiCompletions, Endpoint: "https://vlm-proxy-staging-02.internal.example.net:8443/v1", CheckIssue: aiCheckModelID},
	}
	prefs.ActiveAIConnection = "oa-2"
	a := snipTick{
		prefs:        prefs,
		prefsPath:    filepath.Join(t.TempDir(), "preferences.json"),
		permission:   true,
		settingsPage: settingsAI,
		ai:           aiSettings{jobs: map[string]*aiJob{"codex-work": {cancel: func() {}}}},
	}

	// Verify disambiguation rules: identical name+host uses original persisted ordinal even when peer #2 is active.
	disambigs := aiConnectionDisambiguators(prefs.AIConnections)
	if disambigs["oa-1"].text != fmt.Sprintf(localized("Connection %d"), 1) ||
		disambigs["oa-2"].text != fmt.Sprintf(localized("Connection %d"), 2) {
		t.Fatalf("identical name+host peers must use persisted ordinals: oa-1=%+v oa-2=%+v", disambigs["oa-1"], disambigs["oa-2"])
	}
	if disambigs["oa-eu"].text != "eu-proxy.team.example.com" || !disambigs["oa-eu"].mono {
		t.Fatalf("same-name distinct host must use compact host: got %+v", disambigs["oa-eu"])
	}
	if disambigs["codex-work"].text != "" || disambigs["custom-long"].text != "" {
		t.Fatalf("unique names must not receive disambiguator badges: codex=%+v custom=%+v", disambigs["codex-work"], disambigs["custom-long"])
	}

	// Render at narrow 480pt (content ~308pt) with ReduceMotion on to verify layout & accessibility bounds.
	view := ui.NewTesterWith(a.settingsView, 480, 720, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	if view.HasText("alex.chen.workspace@long-enterprise-domain.example.org") {
		t.Fatal("raw Codex email must never be displayed unmasked")
	}

	// Model and billing fit on one row at 480pt with a long manual model ID.
	modelLbl, okM := view.Find(localized("Current Model"))
	billingLbl, okB := view.Find(localized("Billing"))
	if !okM || !okB || view.HasText("Selection Mode") {
		t.Fatalf("expected only model and billing labels at 480pt, found model=%v billing=%v", okM, okB)
	}
	if math.Abs(float64(modelLbl.Y-billingLbl.Y)) > 1 || billingLbl.X <= modelLbl.X {
		t.Fatalf("expected model and billing on one row at 480pt, model=%+v billing=%+v", modelLbl, billingLbl)
	}
	picker, found := view.AccessByRole(ui.RolePopUpButton, localized("Current Model"))
	if !found || picker.Value != "gpt-5.4-vision-preview-2026-09" || picker.Bounds.X+picker.Bounds.W > billingLbl.X {
		t.Fatalf("manual model select should fit before billing, found=%v picker=%+v", found, picker)
	}

	// All trailing controls stay within 480pt and do not dangle on a broken line.
	for _, roleName := range []struct {
		role ui.Role
		name string
	}{
		{ui.RoleMenuButton, localized("Connection Actions") + " OpenAI · " + fmt.Sprintf(localized("Connection %d"), 2)},
		{ui.RoleMenuButton, localized("Connection Actions") + " OpenAI · " + fmt.Sprintf(localized("Connection %d"), 1)},
		{ui.RoleMenuButton, localized("Connection Actions") + " OpenAI · eu-proxy.team.example.com"},
		{ui.RoleMenuButton, localized("Connection Actions") + " Codex"},
		{ui.RoleMenuButton, localized("Connection Actions") + " 自定义兼容接口 · 多模态审阅专用网关 Enterprise Gateway"},
		{ui.RoleButton, localized("Set as Current") + " OpenAI · eu-proxy.team.example.com"},
		{ui.RoleButton, localized("Cancel Verification") + " Codex"},
		{ui.RoleButton, localized("Specify Model") + " 自定义兼容接口 · 多模态审阅专用网关 Enterprise Gateway"},
	} {
		ctrl, found := view.AccessByRole(roleName.role, roleName.name)
		if !found {
			t.Fatalf("missing control %q at 480pt", roleName.name)
		}
		if ctrl.Bounds.X+ctrl.Bounds.W > 480 {
			t.Errorf("control %q overflowed 480pt window: bounds=%+v", roleName.name, ctrl.Bounds)
		}
	}

	// Expand long custom connection drawer at 480pt: full safe endpoint is reachable within 480pt.
	if err := view.Click(localized("Inspect Details") + " 自定义兼容接口 · 多模态审阅专用网关 Enterprise Gateway"); err != nil {
		t.Fatal(err)
	}
	view.Advance(100 * time.Millisecond)
	if !view.HasText("https://vlm-proxy-staging-02.internal.example.net:8443/v1") {
		t.Fatal("expanded drawer at 480pt must reveal full safe endpoint")
	}
	removeBtn, found := view.AccessByRole(ui.RoleButton, localized("Remove Connection")+" 自定义兼容接口 · 多模态审阅专用网关 Enterprise Gateway")
	if !found || removeBtn.Bounds.X+removeBtn.Bounds.W > 480 {
		t.Fatalf("drawer Remove button should stay within 480pt bounds: found=%v bounds=%+v", found, removeBtn.Bounds)
	}
}

func TestAIFormUniform28ptControlsAndDistinctCancelVsCollapse(t *testing.T) {
	prefs := defaultPreferences()
	prefs.AIConnections = []aiConnection{{ID: "codex", Name: "Codex", Protocol: aiCodex, Account: "alex@example.com", Model: "gpt-5.4"}}
	prefs.ActiveAIConnection = "codex"
	a := snipTick{prefs: prefs, permission: true, settingsPage: settingsAI, ai: aiSettings{adding: true, preset: "Custom API"}}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, 620)

	// Catalog collapse button uses Collapse (not a blue link); inline form uses Cancel (distinct from Collapse).
	collapseBtn, okCollapse := view.AccessByRole(ui.RoleButton, localized("Collapse"))
	cancelBtn, okCancel := view.AccessByRole(ui.RoleButton, localized("Cancel"))
	if !okCollapse || !okCancel {
		t.Fatalf("expected distinct catalog Collapse button (%v) and inline Cancel button (%v)", okCollapse, okCancel)
	}
	if collapseBtn.Bounds.Y >= cancelBtn.Bounds.Y {
		t.Fatalf("expected catalog Collapse above inline Cancel: collapse=%+v cancel=%+v", collapseBtn.Bounds, cancelBtn.Bounds)
	}

	// Uniform 28pt control heights in the form.
	addressField, _ := view.AccessByRole(ui.RoleTextField, localized("API Address"))
	keyField, _ := view.AccessByRole(ui.RoleTextField, localized("API Key"))
	eyeBtn, _ := view.AccessByRole(ui.RoleButton, localized("Show API Key"))
	connectBtn, _ := view.AccessByRole(ui.RoleButton, localized("Connect"))
	for name, rect := range map[string]ui.Rect{
		"API Address":  addressField.Bounds,
		"API Key":      keyField.Bounds,
		"Show API Key": eyeBtn.Bounds,
		"Connect":      connectBtn.Bounds,
	} {
		if rect.H != dsControlHeight {
			t.Errorf("%s height = %.1f, want uniform %.1fpt", name, rect.H, dsControlHeight)
		}
	}
}

func TestGeneralPageNarrowWidthAndPermissionPillHeight(t *testing.T) {
	a := snipTick{
		prefs:        defaultPreferences(),
		language:     settingsLanguageLabel(""),
		version:      "0.3.1",
		settingsPage: settingsGeneral,
		permission:   true,
		registered:   true,
	}
	view := ui.NewTester(a.settingsView, 480, 520)

	website, okLink := view.AccessByRole(ui.RoleLink, localized("Visit the SnipTick website"))
	update, okUpdate := view.AccessByRole(ui.RoleButton, localized("Check for Updates"))
	if !okLink || !okUpdate {
		t.Fatalf("expected app identity controls in narrow 480pt window: link=%v update=%v", okLink, okUpdate)
	}
	if website.Bounds.X+website.Bounds.W > 480 || update.Bounds.X+update.Bounds.W > 480 {
		t.Fatalf("app identity controls overflowed 480pt window: link=%+v update=%+v", website.Bounds, update.Bounds)
	}
	if website.Bounds.H != dsControlHeight || update.Bounds.H != dsControlHeight {
		t.Fatalf("app identity controls should be %.1fpt tall, got link=%.1f update=%.1f", dsControlHeight, website.Bounds.H, update.Bounds.H)
	}
	verText := fmt.Sprintf(localized("Version %s"), formatDisplayVersion(a.version, buildCommit))
	if _, ok := view.Find(verText); !ok {
		t.Fatalf("expected version text %q in General app identity row", verText)
	}
}

func TestSettingsControlWidths(t *testing.T) {
	for _, width := range []int{settingsWindowWidth, settingsMinimumWidth} {
		a := snipTick{prefs: defaultPreferences(), language: settingsLanguageLabel(""), permission: true, settingsPage: settingsGeneral}
		view := ui.NewTester(a.settingsView, width, 640)
		language, ok := view.AccessByRole(ui.RolePopUpButton, localized("Language"))
		update, hasUpdate := view.AccessByRole(ui.RoleButton, localized("Check for Updates"))
		if !ok || !hasUpdate || language.Bounds.W != settingsControlWidth || update.Bounds.W != settingsControlWidth {
			t.Errorf("width %d: language %+v update %+v", width, language.Bounds, update.Bounds)
		}
		a.settingsPage = settingsTranslation
		view = ui.NewTester(a.settingsView, width, 640)
		target, found := view.AccessByRole(ui.RolePopUpButton, localized("Default Target Language"))
		shortcut, hasShortcut := view.AccessByRole(ui.RoleButton, localized("Record Translation Shortcut"))
		if !found || !hasShortcut || target.Bounds.W != settingsControlWidth || target.Bounds.X != shortcut.Bounds.X {
			t.Errorf("width %d: target %+v shortcut %+v", width, target.Bounds, shortcut.Bounds)
		}
	}
}

func TestDSSegmentedKeyboardAndLayout(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		selected := 10
		changes := 0
		view := ui.NewTesterWith(func(c *ui.Context) {
			applySnipTickTheme(c)
			ui.Column(c).Fill().Padding(16).AlignItems(ui.End).Children(func() {
				if dsSegmented(c, &selected, "View", []dsSegment[int]{
					{10, "Follow System"}, {20, "浅色"}, {30, "Dark"},
				}) {
					changes++
				}
			})
		}, 360, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduced}})
		group, ok := view.AccessByRole(ui.RoleRadioGroup, "View")
		if !ok || group.Bounds.H != dsControlHeight || group.Bounds.X+group.Bounds.W != 344 {
			t.Fatalf("unexpected segmented control: %+v", group.Bounds)
		}
		view.Key(0, ui.KeyTab)
		view.Key(0, ui.KeyRight)
		if selected != 20 || changes != 1 {
			t.Fatalf("right arrow: selected=%d changes=%d", selected, changes)
		}
		if after, ok := view.AccessByRole(ui.RoleRadioGroup, "View"); !ok || after.Bounds != group.Bounds {
			t.Fatalf("selection changed control bounds: %+v -> %+v", group.Bounds, after.Bounds)
		}
		view.Key(0, ui.KeyLeft)
		view.Advance(dsDurMicro)
		first, ok := view.AccessByRole(ui.RoleRadio, "Follow System")
		if !ok || !first.Checked || selected != 10 || changes != 2 {
			t.Fatalf("left arrow: selected=%d changes=%d radio=%+v", selected, changes, first)
		}
		view.Key(0, ui.KeyEnd)
		if selected != 30 {
			t.Fatalf("End selected %d", selected)
		}
		view.Key(0, ui.KeyHome)
		if selected != 10 {
			t.Fatalf("Home selected %d", selected)
		}
	}
}
