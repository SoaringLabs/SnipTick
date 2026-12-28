//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	settingsWindowWidth        = 880
	settingsTitleBarHeight     = 38
	settingsBodyHeight         = 582
	settingsSidebarWidth       = 144
	settingsContentTopInset    = 16
	settingsContentInset       = 18
	settingsSectionHeaderInset = 10
	settingsSectionGap         = 6
	settingsRowHeight          = 44
	settingsRowGap             = 8
	settingsControlWidth       = previewPositionPickerWidth
	snipTickWebsiteURL         = "https://sniptick.soaring-labs.com/"
)

var settingsLanguageTags = [...]string{"", "zh-Hans", "en"}

var iconResetShortcut = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.2 6.2A5.2 5.2 0 1 1 4.1 11.4M3.2 2.8v3.4h3.4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
))

var iconSaveFolder = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M2.5 3.8h4l1.4 1.5h5.6a1 1 0 0 1 1 1v5.6a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1V4.8a1 1 0 0 1 1-1Z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>`,
))

func settingsLanguageLabels() [3]string {
	return [3]string{localized("Follow System"), "简体中文", "English"}
}

func settingsLanguageLabel(tag string) string {
	matched := i18n.Match([]string{tag}, settingsLanguageTags[1:])
	return settingsLanguageLabels()[slices.Index(settingsLanguageTags[:], matched)]
}

type settingsPage int

const (
	settingsScreenshot settingsPage = iota
	settingsRecent
	settingsAI
	settingsDevices
	settingsGeneral
	settingsTranslation
)

var settingsSections = [...]struct {
	page  settingsPage
	label string
	icon  settingsIcon
}{
	{settingsRecent, "Recents", kubai.Accent("#3987F7").History},
	{settingsGeneral, "General", kubai.Accent("#78859A").Settings},
	{settingsScreenshot, "Screenshot", kubai.Accent("#8654EC").Camera},
	{settingsTranslation, "Translation", kubai.Accent("#0EA5E9").Languages},
	{settingsAI, "AI", kubai.Accent("#FF942E").Sparkles},
	{settingsDevices, "Device Sync", kubai.Accent("#20A997").LaptopSync},
}

func settingsWindowHeight() int {
	return settingsTitleBarHeight + settingsBodyHeight
}

func (a *snipTick) selectSettingsPage(page settingsPage) {
	if a.settingsPage == page {
		return
	}
	if a.settingsPage == settingsRecent && a.recent.viewingID != "" {
		C.SNPHideLargePreview()
	}
	a.stopRecording()
	a.ai.keyVisible = false
	a.settingsPage = page
	if page == settingsRecent {
		a.reconcileRecentCaptures(a.currentLocalTime())
	}
	if page == settingsAI && a.settings != nil {
		a.findCodexAccount()
	}
}

func (a *snipTick) settingsView(c *ui.Context) {
	applySnipTickTheme(c)
	p := snipTickPalette(c)
	c.OnShortcut(ui.Cmd, ui.KeyW, a.hideSettings)
	bar := c.TitleBar()
	titleHeight := max(bar.Height, settingsTitleBarHeight)
	titleInset := max(bar.Left, bar.Right) + 8

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(titleHeight).Shrink(0).Padding(0, titleInset).
			AlignItems(ui.Center).Justify(ui.Center).Background(p.bgChrome).
			BorderWidth(0, 0, 1).BorderColor(p.hairline).DragWindow().Children(func() {
			ui.Text(c, localized(appDisplayName()+" Settings")).FontSize(dsTypeLabel).FontWeight(600).
				TextColor(p.textPrimary).SingleLine()
		})
		a.settingsBody(c)
	})
}

func (a *snipTick) settingsBody(c *ui.Context) {
	type sidebarSelection struct{}

	t := c.Theme()
	p := snipTickPalette(c)
	body := ui.Row(c).Grow(1).AlignItems(ui.Stretch)
	// Only slide on navigation. The initial page must open at its final bounds.
	previous := ui.Local(body, "previous-page", func() settingsPage { return a.settingsPage })
	switched := ui.Local(body, "page-switched", func() bool { return false })
	if *previous != a.settingsPage {
		*previous = a.settingsPage
		*switched = true
	}
	body.Children(func() {
		sidebar := p.bgChrome
		ui.Column(c).Width(settingsSidebarWidth).Shrink(0).Padding(12, 10, 14).Gap(2).Background(sidebar).
			BorderWidth(0, 1, 0, 0).BorderColor(p.hairline).
			Role(ui.RoleTabList).Label(localized("Settings Sections")).FocusGroup(ui.Vertical).Children(func() {
			for index, section := range settingsSections {
				if section.page == settingsGeneral {
					ui.Box(c.Key("recent-separator")).Padding(5, 6, 6).AccessHidden(true).Children(func() {
						ui.Divider(c).Background(p.hairline)
					})
				}
				label := localized(section.label)
				selected := a.settingsPage == section.page
				tab := ui.ButtonBase(c.Key(section.page)).Role(ui.RoleTab).Label(label).AccessSelected(selected).
					FillWidth().MinHeight(30).Padding(4, 6).Gap(4).Radius(dsRadiusSM).
					Justify(ui.Start).AlignItems(ui.Center).
					Transition(dsColorTransition(dsDurFast)).
					OnClick(func() { a.selectSettingsPage(section.page) }).
					OnShortcut(0, ui.KeyUp, func() {
						a.settingsPageFocus = true
						a.selectSettingsPage(settingsSections[(index+len(settingsSections)-1)%len(settingsSections)].page)
					}).
					OnShortcut(0, ui.KeyDown, func() {
						a.settingsPageFocus = true
						a.selectSettingsPage(settingsSections[(index+1)%len(settingsSections)].page)
					})
				if selected && a.settingsPageFocus {
					tab.Focus()
					a.settingsPageFocus = false
				}
				fg, bg, weight := p.textPrimary, ui.Transparent, 500
				switch {
				case selected:
					fg, weight = p.accent, 600
					// Keep the traveling background behind the other tabs' contents.
					tab.ZIndex(-1)
				case tab.Hovered():
					bg = p.surfaceMeta
				}
				tab.Background(bg).Children(func() {
					if selected {
						highlight := ui.Box(c.Key("selection-background")).Absolute().Top(0).Right(0).Bottom(0).Left(0).
							ZIndex(-1).Radius(dsRadiusSM).Background(p.accentSoft).IgnoreInput(true).AccessHidden(true)
						if !c.Preferences().ReduceMotion {
							highlight.Transition(ui.ElementTransition{
								Match: sidebarSelection{}, Duration: dsDurTabSlide, Ease: dsTabSpring,
							})
						}
					}
					drawSettingsIcon(c, tab, section.label, section.icon, 16, 21)
					// Add to the 4pt row gap only before the label, preserving badge spacing.
					ui.Text(c, label).MarginStart(3).Grow(1).MinWidth(0).FontSize(dsTypeLabel).FontWeight(weight).TextColor(fg).Wrap()
					if section.page == settingsRecent && len(a.recent.items) > 0 {
						badgeBg, badgeFg := p.surfaceMeta, p.textSecondary
						if selected {
							badgeBg, badgeFg = p.accentSoft, p.accent
						}
						ui.Row(c).MinWidth(18).Height(17).Shrink(0).Padding(0, 3).Radius(dsRadiusPill).
							Center().Background(badgeBg).AccessHidden(true).Children(func() {
							ui.Text(c, fmt.Sprintf("%d", len(a.recent.items))).FontSize(11).FontWeight(600).
								FontFeatures("tnum").TextColor(badgeFg).SingleLine().AccessHidden(true)
						})
					}
					if section.page == settingsAI {
						dot := a.aiStatusColor(t)
						if dot == t.Accent && !c.Preferences().ReduceMotion {
							elapsed := c.Now().UnixMilli() % 1200
							dot = dot.Alpha(0.55 + 0.45*float32(min(elapsed, 1200-elapsed))/600)
							c.After(60 * time.Millisecond)
						}
						ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dot).
							Transition(dsColorTransition(dsDurFast))
					}
					if section.page == settingsDevices {
						dot := a.deviceSyncStatusColor(t)
						if dot == t.Accent && !c.Preferences().ReduceMotion {
							elapsed := c.Now().UnixMilli() % 1200
							dot = dot.Alpha(0.55 + 0.45*float32(min(elapsed, 1200-elapsed))/600)
							c.After(60 * time.Millisecond)
						}
						ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dot).
							Transition(dsColorTransition(dsDurFast))
					}
				})
			}
		})
		if a.settingsPage == settingsRecent {
			pane := ui.Column(c.Key(a.settingsPage)).Grow(1).MinWidth(0).FillHeight().Role(ui.RoleTabPanel)
			if *switched && !c.Preferences().ReduceMotion {
				pane.Transition(dsTabPaneTransition(false))
			}
			pane.Children(func() {
				a.recentCapturesView(c)
			})
			return
		}
		pane := ui.Scroll(c.Key(a.settingsPage)).Grow(1).MinWidth(0).Role(ui.RoleTabPanel)
		if *switched && !c.Preferences().ReduceMotion {
			pane.Transition(dsTabPaneTransition(false))
		}
		pane.Children(func() {
			content := ui.Column(c).AlignSelf(ui.Stretch).Shrink(0).
				Padding(settingsContentTopInset, settingsContentInset, 18).Gap(10)
			if a.settingsPage == settingsGeneral || a.settingsPage == settingsDevices {
				content.Gap(12)
			}
			content.Children(func() {
				switch a.settingsPage {
				case settingsTranslation:
					a.translationSettingsView(c)
				case settingsAI:
					a.aiSettingsView(c)
				case settingsDevices:
					a.deviceSyncSettingsView(c)
				case settingsGeneral:
					a.generalSettingsView(c)
				default:
					a.screenshotSettingsView(c)
				}
				if a.status != "" && a.settingsPage != settingsAI && a.settingsPage != settingsDevices {
					ui.Text(c, a.status).FontSize(12).TextColor(p.danger).Wrap()
				}
			})
		})
	})
}

func (a *snipTick) screenshotSettingsView(c *ui.Context) {
	settingsGroup(c, localized("Screenshot"), func() {
		a.shortcutSettingsRow(c, recordingScreenshot)
		ui.Divider(c).Background(settingsHairline(c))
		a.shortcutSettingsRow(c, recordingColor)
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Capture Sound"), kubai.Accent("#F46D36").Volume, func(label string) {
			if dsSwitch(c, &a.prefs.CaptureSound).Label(label).Changed() {
				a.status = ""
				a.savePreferences()
			}
		})
		ui.Divider(c).Background(settingsHairline(c))
		a.shortcutSettingsRow(c, recordingPins)
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Hide Pins During Capture"), kubai.Accent("#78859A").EyeOff, func(label string) {
			dsLinkButton(c, localized("About pins ↗"), localized("About pins ↗")).OnClick(func() { a.openWebsite("guide/#pins") })
			if dsSwitch(c, &a.prefs.HidePinsDuringCapture).Label(label).Changed() {
				a.savePreferences()
			}
		})
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Allow Dragging Images as Files"), kubai.Accent("#20A997").Hand, func(label string) {
			enabled := !a.prefs.DisableImageFileDrag
			if dsSwitch(c, &enabled).Label(label).Changed() {
				a.prefs.DisableImageFileDrag = !enabled
				a.savePreferences()
				a.invalidateScreenshotWindows()
			}
		})
		ui.Divider(c).Background(settingsHairline(c))
		a.screenshotSaveFolderSettingsRow(c)
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Default Save Format"), kubai.Accent("#4A8AEC").FileImage, func(label string) {
			formats := []string{screenshotFormatPNG, screenshotFormatJPEG, screenshotFormatTIFF, screenshotFormatWebP}
			if dsSelect(c, &a.prefs.ScreenshotSaveFormat, formats, label).Width(settingsControlWidth).Changed() {
				a.status = ""
				a.savePreferences()
			}
		})
		ui.Divider(c).Background(settingsHairline(c))
		a.previewPositionSettingsRow(c)
	})
	settingsGroup(c, localized("Redaction"), func() {
		a.aiRedactionSettingsRow(c)
	})
}

func (a *snipTick) translationSettingsView(c *ui.Context) {
	p := snipTickPalette(c)
	settingsGroup(c, localized("Translation"), func() {
		a.shortcutSettingsRow(c, recordingTranslation)
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Default Target Language"), kubai.Accent("#0EA5E9").Languages, func(label string) {
			current := string(a.prefs.TranslationTarget.normalized())
			options := make([]string, len(allTranslationTargets))
			for i, item := range allTranslationTargets {
				options[i] = string(item)
			}
			value := translationTargetOptionLabel(a.prefs.TranslationTarget, true)
			trigger, _ := dsSelectLabeled(c, &current, options, dsSelectLabels{
				label: label,
				value: value,
				option: func(code string) string {
					return translationTargetOptionLabel(translationTarget(code), true)
				},
			})
			if trigger.Width(settingsControlWidth).Tooltip(value).Changed() {
				a.setTranslationTarget(translationTarget(current))
			}
		})
	})
	settingsGroup(c, localized("AI Service"), func() {
		conn, ready := a.readyAIConnection()
		name := localized("AI Not Configured")
		if ready {
			name = aiConnectionModelBadge(conn)
		}
		settingsRow(c, name, kubai.Accent("#FF942E").Sparkles, func(string) {
			dsLinkButton(c, localized("AI Settings"), localized("Open AI Settings")).OnClick(func() {
				a.selectSettingsPage(settingsAI)
			})
		})
		if !ready {
			ui.Text(c, localized("Connect and verify an AI provider in Settings to translate screenshots.")).
				Padding(0, 0, 10).FontSize(dsTypeCaption).TextColor(p.textSecondary).Wrap()
		}
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Send Text Only"), kubai.Accent("#26B769").ShieldCheck, func(label string) {
			if dsSwitch(c, &a.prefs.TranslationTextOnly).Label(label).Changed() {
				a.savePreferences()
			}
		})
		description := localized("Translation sends locally recognized text to your AI provider. If text recognition fails, the selected image is sent instead.")
		if a.prefs.TranslationTextOnly {
			description = localized("Your Mac recognizes text locally. Only the recognized text is sent to your AI provider. If recognition fails, translation stops.")
		}
		ui.Text(c, description).
			Padding(0, 0, 10).FontSize(dsTypeCaption).TextColor(p.textSecondary).Wrap()
	})
}

func (a *snipTick) aiRedactionSettingsRow(c *ui.Context) {
	p := snipTickPalette(c)
	ui.Column(c).Children(func() {
		settingsRow(c, localized("AI Redaction"), kubai.Accent("#26B769").ShieldCheck, func(label string) {
			dsLinkButton(c, localized("About redaction ↗"), localized("About redaction ↗")).OnClick(func() { a.openWebsite("guide/#redact") })
			if dsSwitch(c, &a.prefs.AIRedaction).Label(label).Changed() {
				a.status = ""
				a.savePreferences()
			}
		})
		description := localized("AI is off. Redact only uses local detection.")
		if a.prefs.AIRedaction {
			if _, ready := a.readyAIConnection(); ready {
				description = localized("Redact sends the selection to your verified AI provider to find more sensitive areas. Local detection always runs.")
			} else {
				description = localized("Only local detection is active. Once an AI connection is verified, Redact will also send the selection to that provider.")
			}
		}
		ui.Text(c, description).
			Padding(0, 0, 10).FontSize(dsTypeCaption).TextColor(p.textSecondary).Wrap()
	})
}

func (a *snipTick) screenshotSaveFolderSettingsRow(c *ui.Context) {
	p := snipTickPalette(c)
	folder := a.prefs.ScreenshotSaveFolder
	// Keep the folder label on one line in narrow windows.
	width, _ := c.Size()
	available := width - settingsSidebarWidth - 2*(settingsContentInset+settingsCardInset(c)) - 164
	folderWidth := min(settingsControlWidth, max(110, available))
	settingsRow(c, localized("Default Save Folder"), kubai.Accent("#ECA322").Folder, func(string) {
		if folder != "" {
			dsActionMenu(c, filepath.Base(folder), folder, iconSaveFolder, a.choosingSaveFolder, folderWidth,
				dsMenuAction{label: localized("Change Folder…"), run: a.chooseScreenshotSaveFolder},
				dsMenuAction{label: localized("Reset to Default"), run: func() { a.setScreenshotSaveFolder("") }, separatorBefore: true},
			)
			return
		}
		label := localized("Choose Folder…")
		dsButton(c, "").Width(folderWidth).Gap(6).Label(label).Disabled(a.choosingSaveFolder).
			OnClick(a.chooseScreenshotSaveFolder).Children(func() {
			ui.Icon(c, iconSaveFolder).Size(14, 14).Shrink(0).TextColor(p.textSecondary).AccessHidden(true)
			ui.Text(c, label).FontSize(dsTypeControl).FontWeight(500).
				TextColor(p.textPrimary).SingleLine().AccessHidden(true)
		})
	})
}

func (a *snipTick) generalSettingsView(c *ui.Context) {
	if !a.permission {
		a.capturePermissionNotice(c)
	}
	settingsGroup(c, localized("System"), func() {
		settingsRow(c, localized("Appearance"), kubai.Accent("#7565E8").Palette, func(string) {
			a.appearanceControl(c)
		})
		ui.Divider(c).Background(settingsHairline(c))
		a.languageSettingsRow(c)
		ui.Divider(c).Background(settingsHairline(c))
		if isDevelopmentBuild() {
			settingsRow(c, localized("Launch at Login"), kubai.Accent("#F46145").Rocket, func(label string) {
				enabled := false
				dsSwitch(c, &enabled).Label(label).Disabled(true).
					Tooltip(localized("SnipTick Dev doesn’t launch at login."))
			})
		} else {
			a.loginItemView(c)
		}
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Screen Recording"), kubai.Accent("#6B72EA").Monitor, func(string) {
			label, tone := localized("Not Authorized"), dsToneWarning
			if a.permission {
				label, tone = localized("Allowed"), dsToneSuccess
			}
			dsStatusPill(c, label, tone, false, true, false)
		})
	})
	settingsGroup(c, localized("Application"), func() { a.settingsFooter(c) })
}

func settingsCardInset(c *ui.Context) float32 {
	width, _ := c.Size()
	return min(14, max(10, (width-480)/2+10))
}

func settingsGroup(c *ui.Context, label string, content func()) {
	p := snipTickPalette(c)
	ui.Column(c).Gap(settingsSectionGap).Children(func() {
		settingsSectionTitle(c, label).Padding(0, settingsSectionHeaderInset)
		ui.Column(c).Padding(0, settingsCardInset(c)).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Children(content)
	})
}

func settingsSectionTitle(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(dsTypeSection).FontWeight(600).TextColor(snipTickPalette(c).textTertiary)
}

func settingsHairline(c *ui.Context) ui.Color {
	return snipTickPalette(c).hairline
}

func settingsRow(c *ui.Context, label string, icon settingsIcon, controls func(string)) {
	p := snipTickPalette(c)
	row := ui.Row(c).MinHeight(settingsRowHeight).Gap(settingsRowGap).AlignItems(ui.Center)
	row.Children(func() {
		drawSettingsIcon(c, row, label, icon, 20, 26)
		ui.Text(c, label).Grow(1).MinWidth(0).FontSize(dsTypeLabel).FontWeight(500).TextColor(p.textPrimary).Wrap()
		controls(label)
	})
}

func (a *snipTick) shortcutSettingsRow(c *ui.Context, target recordingTarget) {
	p := snipTickPalette(c)
	ui.Column(c).Children(func() {
		selected := a.prefs.selectedShortcut()
		title, label, value := localized("Screenshot Shortcut"), localized("Record Screenshot Shortcut"), selected.displayLabel()
		atDefault := a.registered && selected == defaultScreenshotShortcut()
		if target == recordingTranslation {
			title, label, value = localized("Translation Shortcut"), localized("Record Translation Shortcut"), localized("Not Set")
			atDefault = !a.prefs.TranslationShortcut.valid()
			if !atDefault {
				value = a.prefs.TranslationShortcut.displayLabel()
			}
		}
		if target == recordingPins {
			title, label, value = localized("Show or Hide Pins"), localized("Record Pin Shortcut"), localized("Not Set")
			atDefault = !a.prefs.PinShortcut.valid()
			if !atDefault {
				value = a.prefs.PinShortcut.displayLabel()
			}
		}
		if target == recordingColor {
			title, label, value = localized("Copy Color Value"), localized("Record Color Copy Key"), a.prefs.ColorCopyKey
			atDefault = value == defaultColorCopyKey
		}
		active := a.recording == target
		icon := settingsIcon(kubai.Accent("#676FDB").Keyboard)
		switch target {
		case recordingPins:
			icon = kubai.Accent("#F44D59").Pin
		case recordingColor:
			icon = kubai.Accent("#E95199").Pipette
		}
		settingsRow(c, title, icon, func(string) {
			button := ui.Button(c, value).Width(settingsControlWidth-settingsRowGap-dsControlHeight).Height(dsControlHeight).
				Padding(0, 10).Radius(dsRadiusSM).FontSize(dsTypeControl).FontWeight(500).
				Shrink(0).Transition(dsColorTransition(dsDurMicro)).
				Label(label).OnClick(func() {
				if active {
					a.stopRecording()
				} else {
					a.beginRecording(target)
				}
			})
			if active {
				button.BorderColor(p.accent).TextColor(p.accent).FocusRing(true)
			}
			a.shortcutRecorderPopover(c, button, target)
			resetLabel := localized("Reset to Default")
			ui.Button(c, "").Size(dsControlHeight, dsControlHeight).Padding(0).Radius(dsRadiusSM).Shrink(0).
				Transition(dsColorTransition(dsDurMicro)).Label(resetLabel).Tooltip(resetLabel).
				Disabled(!active && atDefault).OnClick(func() {
				a.stopRecording()
				if target == recordingColor {
					a.setColorCopyKey(defaultColorCopyKey)
				} else if target == recordingTranslation {
					a.setTranslationShortcut(shortcut{})
				} else if target == recordingPins {
					a.setPinShortcut(shortcut{})
				} else {
					a.setShortcut(defaultScreenshotShortcut())
				}
			}).Children(func() {
				ui.Icon(c, iconResetShortcut).Size(13, 13).TextColor(p.textPrimary)
			})
		})
		var feedback string
		switch target {
		case recordingScreenshot:
			feedback = a.shortcutError
		case recordingPins:
			feedback = a.pins.shortcutError
		case recordingTranslation:
			feedback = a.translationShortcutError
		}
		if feedback != "" {
			ui.Text(c, feedback).Padding(0, 0, 8).FontSize(dsTypeCaption).TextColor(p.danger).Wrap()
		}
	})
}

type shortcutRecordingFeedback struct {
	held         uint32
	pending      uint32
	pendingUntil time.Time
	invalid      bool
	conflict     bool
}

func (a *snipTick) shortcutRecorderPopover(c *ui.Context, button ui.Element, target recordingTarget) {
	p := snipTickPalette(c)
	feedback := a.recordingFeedback
	if remaining := time.Until(feedback.pendingUntil); feedback.pending != 0 && remaining > 0 {
		c.After(remaining)
	} else {
		feedback.pending = 0
	}

	prompt, promptColor := localized("Press a shortcut…"), p.textPrimary
	chord, key, tap := "⌘", "S", "⌃"
	switch {
	case feedback.conflict:
		prompt, promptColor = localized("Shortcut already in use."), p.danger
	case feedback.invalid:
		prompt, promptColor = localized("Try another shortcut"), p.danger
	case feedback.pending != 0:
		tap = modifierSymbols(feedback.pending)
		prompt, promptColor = fmt.Sprintf(localized("Press %s again"), tap), p.accent
	case feedback.held != 0:
		chord, key = modifierSymbols(feedback.held), localized("Key")
	}

	// MyGo's dismissal changes this copy so stopRecording can still tear
	// down the native recorder when the user presses outside the popover.
	if target == recordingColor {
		prompt = localized("Press A–Z or 0–9")
		if feedback.invalid {
			prompt = localized("Use one letter or digit only")
		}
	}
	open := a.recording == target
	if ui.PopoverBase(c, button, &open, func(panel ui.Element) {
		panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).AttachedOrigin().AttachEdgeMargin(8).
			MarginTop(6).Width(258).Padding(10).Gap(8).Radius(dsRadiusPopover).
			Background(p.surfacePopover).Border(1, p.hairlineStrong).
			Shadow(0, 1, 2, 0, p.shadowContact).
			Shadow(0, 10, 26, -6, p.shadowPopover).
			Transition(dsPopoverTransition(c.Preferences().ReduceMotion))
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(p.accent).AccessHidden(true)
			ui.Text(c, prompt).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).TextColor(promptColor).SingleLine()
			ui.Button(c, "Esc").Height(22).Padding(0, 6).Radius(dsRadiusXS).FontSize(10.5).Shrink(0).
				Label(localized("Cancel")).OnClick(a.stopRecording)
		})
		if target == recordingColor {
			return
		}
		ui.Row(c).Gap(6).Children(func() {
			shortcutExample(c, localized("Key Combination"), chord, "+", key, feedback.held != 0 && feedback.pending == 0)
			if target == recordingScreenshot {
				shortcutExample(c, localized("Double-Tap Modifier"), tap, "→", tap, feedback.pending != 0)
			}
		})
		ui.Row(c).Padding(2, 2, 0).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized("Modifiers")).Grow(1).FontSize(10.5).TextColor(p.textTertiary)
			for _, modifier := range [...]uint32{modShift, modControl, modOption, modCommand} {
				color := p.textTertiary
				if (feedback.held|feedback.pending)&modifier != 0 {
					color = p.accent
				}
				ui.Text(c, modifierSymbols(modifier)).FontSize(12).TextColor(color)
			}
		})
	}).Dismissed() {
		a.stopRecording()
	}
}

func shortcutExample(c *ui.Context, label, first, separator, second string, active bool) {
	p := snipTickPalette(c)
	background, border, ink := p.surfaceRecessed, ui.Transparent, p.textPrimary
	if active {
		background, border, ink = p.accentSoft, p.accentBorder, p.accent
	}
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(7, 6).Gap(4).AlignItems(ui.Center).
		Radius(dsRadiusSM).Background(background).Border(1, border).
		Transition(dsColorTransition(dsDurMicro)).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			shortcutKeycap(c, first, ink, active)
			ui.Text(c, separator).FontSize(11).TextColor(p.textTertiary)
			shortcutKeycap(c, second, ink, active)
		})
		ui.Text(c, label).FontSize(10.5).TextColor(p.textSecondary).SingleLine()
	})
}

func shortcutKeycap(c *ui.Context, key string, color ui.Color, active bool) {
	p := snipTickPalette(c)
	border := p.borderControl
	if active {
		border = p.accentBorder
	}
	ui.Box(c).MinWidth(22).Height(22).Padding(0, 5).Center().Radius(dsRadiusXS).
		Background(p.surfaceCard).Border(1, border).Children(func() {
		ui.Text(c, key).FontSize(11.5).FontWeight(600).TextColor(color).SingleLine()
	})
}

func (a *snipTick) languageSettingsRow(c *ui.Context) {
	settingsRow(c, localized("Language"), kubai.Accent("#248DE8").Languages, func(label string) {
		choices := settingsLanguageLabels()
		if dsSelect(c, &a.language, choices[:], label).Width(settingsControlWidth).Tooltip(a.language).Changed() {
			tag := settingsLanguageTags[slices.Index(choices[:], a.language)]
			a.settings.Update(func() {
				mygo.App.SetLocale(tag)
				mygo.App.Relaunch("--settings")
			})
		}
	})
}

func (a *snipTick) capturePermissionNotice(c *ui.Context) {
	p := snipTickPalette(c)
	ui.Column(c).Gap(7).Padding(11, 13).Radius(dsRadiusMD).
		Background(p.warningSoft).Border(1, p.warningBorder).
		Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconAlert).Size(13, 13).TextColor(p.warning)
				ui.Text(c, localized("Screen Recording")).FontSize(dsTypeLabel).FontWeight(600).TextColor(p.textPrimary)
			})
			ui.Text(c, fmt.Sprintf(localized("Allow %s to record your screen in System Settings. Reopen the app if prompted."), appDisplayName())).
				FontSize(12).TextColor(p.textSecondary).Wrap()
			ui.Row(c).GapX(8).GapY(8).Wrap().Children(func() {
				dsPrimaryButton(c, localized("Request Permission")).OnClick(func() { C.SNPRequestCaptureAccess() })
				dsButton(c, localized("Open System Settings")).OnClick(func() { C.SNPOpenCaptureSettings() })
				dsLinkButton(c, localized("Permission guide ↗"), localized("Permission guide ↗")).OnClick(func() { a.openWebsite("guide/#install") })
			})
		})
}

func websiteURL(locale, path string) string {
	base := snipTickWebsiteURL
	if locale == "zh-Hans" {
		base += "zh-CN/"
	}
	return base + path
}

func (a *snipTick) openWebsite(path string) {
	message := localized("Couldn’t open the website. Try again.")
	if err := mygo.Shell.OpenExternal(websiteURL(mygo.App.Locale(), path)); err != nil {
		a.status = message
		if path == "guide/" {
			a.openSettingsPage(settingsGeneral)
		}
	} else if a.status == message {
		a.status = ""
	}
	a.settings.Invalidate()
}

func (a *snipTick) settingsFooter(c *ui.Context) {
	p := snipTickPalette(c)
	dev := isDevelopmentBuild()
	ui.Column(c).Padding(12, 0).Gap(4).Children(func() {
		ui.Row(c).MinHeight(dsAppRowMinHeight - 24).GapX(12).GapY(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Row(c).Grow(1).MinWidth(160).Gap(12).AlignItems(ui.Center).Children(func() {
				if logo := appLogoBitmap(); logo != nil {
					ui.Image(c, logo).Size(32, 32).Shrink(0).Fit(ui.Contain).Label(localized("SnipTick Logo"))
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "SnipTick").FontSize(dsTypeLabel).FontWeight(600).TextColor(p.textPrimary).SingleLine()
						if dev {
							dsMetaTag(c, "Dev", true)
						}
					})
					version := localized("Unknown Version")
					if display := formatDisplayVersion(a.version, buildCommit); display != "" {
						version = fmt.Sprintf(localized("Version %s"), display)
					}
					ui.Text(c, version).Font(dsFontMono).FontSize(dsTypeMeta).FontFeatures("tnum").
						TextColor(p.textSecondary).SingleLine().TruncateMiddle().Tooltip(version)
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				dsLinkButton(c, localized("Website ↗"), localized("Visit the SnipTick website")).OnClick(func() {
					a.openWebsite("")
				})
				checkLabel := localized("Check for Updates")
				if a.checking {
					checkLabel = localized("Checking…")
					// Show the pending state even when a fast reply coalesces with the click frame.
					c.After(100 * time.Millisecond)
				}
				button := dsButton(c, checkLabel).Width(settingsControlWidth).
					Disabled(dev || a.checking || a.installingUpdate || a.version == "").
					OnClick(func() { a.checkForUpdate(true) })
				if dev {
					button.Tooltip(localized("Rebuild SnipTick Dev to update it."))
				}
			})
		})
		if a.updateText != "" {
			ui.Text(c, a.updateText).Padding(0, 0, 0, 44).FontSize(dsTypeCaption).TextColor(p.textSecondary).Wrap()
			if a.lastUpdateCheck.err != nil {
				ui.Row(c).Padding(0, 0, 0, 44).Children(func() {
					dsLinkButton(c, localized("Release page ↗"), localized("View GitHub Release")).OnClick(func() {
						if mygo.Shell.OpenExternal(githubLatestRelease) != nil {
							a.updateText = localized("Couldn’t open the release page. Try again.")
							a.settings.Invalidate()
						}
					})
				})
			}
		} else if dev {
			ui.Text(c, localized("Rebuild SnipTick Dev to update it.")).Padding(0, 0, 0, 44).
				FontSize(dsTypeCaption).TextColor(p.textTertiary).Wrap()
		}
	})
}
