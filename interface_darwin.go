//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	settingsWindowWidth    = 640
	settingsTitleBarHeight = 38
	settingsBodyHeight     = 462
	settingsSidebarWidth   = 136
	settingsContentInset   = 18
	settingsRowHeight      = 44
	snipTickWebsiteURL     = "https://sniptick.soaring-labs.com/"
)

var settingsLanguageTags = [...]string{"", "zh-Hans", "en"}

var iconResetShortcut = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.2 6.2A5.2 5.2 0 1 1 4.1 11.4M3.2 2.8v3.4h3.4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
))

func settingsLanguageLabels() [3]string {
	return [3]string{localized("Follow System"), "简体中文", "English"}
}

func settingsLanguageLabel(tag string) string {
	matched := i18n.Match([]string{tag}, settingsLanguageTags[1:])
	return settingsLanguageLabels()[slices.Index(settingsLanguageTags[:], matched)]
}

func applySnipTickTheme(c *ui.Context) *ui.Theme {
	accent := uint32(C.SNP_ACCENT_LIGHT)
	if c.Theme().Dark {
		accent = C.SNP_ACCENT_DARK
	}
	t := c.Theme().WithAccent(ui.RGB(uint8(accent>>16), uint8(accent>>8), uint8(accent)))
	if c.Preferences().HighContrast {
		t.Focus = t.Accent
	}
	c.SetTheme(t)
	return t
}

type settingsPage int

const (
	settingsScreenshot settingsPage = iota
	settingsAI
	settingsSystem
)

func settingsWindowHeight() int {
	return settingsTitleBarHeight + settingsBodyHeight
}

func (a *snipTick) selectSettingsPage(page settingsPage) {
	if a.settingsPage == page {
		return
	}
	a.stopRecording()
	a.ai.keyVisible = false
	a.settingsPage = page
	if page == settingsAI && a.settings != nil {
		a.findCodexAccount()
	}
}

func (a *snipTick) settingsView(c *ui.Context) {
	t := applySnipTickTheme(c)
	titleColor := ui.Hex("#25252a")
	if t.Dark {
		t.Background = ui.Hex("#1c1c20")
		t.Surface = ui.Hex("#28282e")
		t.TextMuted = ui.Hex("#9898a2")
	} else {
		titleColor = ui.Hex("#ececef")
		t.Background = ui.Hex("#f5f5f7")
		t.Surface = ui.RGB(255, 255, 255)
		t.TextMuted = ui.Hex("#6e6e73")
	}
	c.SetTheme(t)
	c.OnShortcut(ui.Cmd, ui.KeyW, a.hideSettings)
	bar := c.TitleBar()
	titleHeight := max(bar.Height, settingsTitleBarHeight)
	titleInset := max(bar.Left, bar.Right) + 8

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(titleHeight).Shrink(0).Padding(0, titleInset).
			AlignItems(ui.Center).Justify(ui.Center).Background(titleColor).
			BorderWidth(0, 0, 1).BorderColor(settingsHairline(c)).DragWindow().Children(func() {
			ui.Text(c, localized(appDisplayName()+" Settings")).FontSize(13).FontWeight(600).SingleLine()
		})
		a.settingsBody(c)
	})
}

func (a *snipTick) settingsBody(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		sidebar := ui.Hex("#ebebf0")
		if t.Dark {
			sidebar = ui.Hex("#222227")
		}
		ui.Column(c).Width(settingsSidebarWidth).Shrink(0).Padding(14, 10).Gap(2).Background(sidebar).
			BorderWidth(0, 1, 0, 0).BorderColor(settingsHairline(c)).
			Role(ui.RoleTabList).Label(localized("Settings Sections")).FocusGroup(ui.Vertical).Children(func() {
			sections := []string{"Screenshot", "AI Connections", "System"}
			for page, label := range sections {
				p := settingsPage(page)
				selected := a.settingsPage == p
				tab := ui.ButtonBase(c.Key(label)).Role(ui.RoleTab).Label(localized(label)).AccessSelected(selected).
					FillWidth().MinHeight(30).Padding(4, 8).Gap(7).Radius(7).
					Justify(ui.Start).AlignItems(ui.Center).
					Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true}).
					OnClick(func() { a.selectSettingsPage(p) }).
					OnShortcut(0, ui.KeyUp, func() {
						a.settingsPageFocus = true
						a.selectSettingsPage(settingsPage((page + len(sections) - 1) % len(sections)))
					}).
					OnShortcut(0, ui.KeyDown, func() {
						a.settingsPageFocus = true
						a.selectSettingsPage(settingsPage((page + 1) % len(sections)))
					})
				if selected && a.settingsPageFocus {
					tab.Focus()
					a.settingsPageFocus = false
				}
				fg, bg, weight := t.Text, sidebar, 500
				switch {
				case selected:
					fg, bg, weight = t.Accent, sidebar.Mix(t.Accent, 0.10), 600
				case tab.Hovered():
					bg = sidebar.Mix(t.Text, 0.045)
				}
				tab.Background(bg).Children(func() {
					ui.Text(c, localized(label)).Grow(1).MinWidth(0).FontSize(13).FontWeight(weight).TextColor(fg).Wrap()
					if p == settingsAI {
						dot := a.aiStatusColor(t)
						if dot == t.Accent && !c.Preferences().ReduceMotion {
							elapsed := c.Now().UnixMilli() % 1200
							dot = dot.Alpha(0.55 + 0.45*float32(min(elapsed, 1200-elapsed))/600)
							c.After(60 * time.Millisecond)
						}
						ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dot).
							Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true})
					}
				})
			}
		})
		pane := ui.Scroll(c.Key(a.settingsPage)).Grow(1).MinWidth(0).Role(ui.RoleTabPanel)
		if !c.Preferences().ReduceMotion {
			pane.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{X: 4, Opacity: 0.25}})
		}
		pane.Children(func() {
			ui.Column(c).AlignSelf(ui.Stretch).Shrink(0).Padding(16, settingsContentInset).Gap(10).Children(func() {
				switch a.settingsPage {
				case settingsAI:
					a.aiSettingsView(c)
				case settingsSystem:
					a.systemSettingsView(c)
				default:
					a.screenshotSettingsView(c)
				}
				if a.status != "" && a.settingsPage != settingsAI {
					ui.Text(c, a.status).FontSize(12).TextColor(t.Danger).Wrap()
				}
			})
		})
	})
}

func (a *snipTick) screenshotSettingsView(c *ui.Context) {
	settingsGroup(c, localized("Screenshot"), func() {
		a.shortcutSettingsRow(c)
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("Play Capture Sound"), func(label string) {
			if ui.Switch(c, &a.prefs.CaptureSound).Label(label).Changed() {
				a.status = ""
				a.savePreferences()
			}
		})
	})
}

func (a *snipTick) systemSettingsView(c *ui.Context) {
	t := c.Theme()
	if !a.permission {
		a.capturePermissionNotice(c)
	}
	settingsGroup(c, localized("System"), func() {
		a.languageSettingsRow(c)
		ui.Divider(c).Background(settingsHairline(c))
		if !isDevelopmentBuild() {
			a.loginItemView(c)
			ui.Divider(c).Background(settingsHairline(c))
		}
		settingsRow(c, localized("Screen Recording Permission"), func(string) {
			label, color := localized("Not Authorized"), t.Warning
			if a.permission {
				label, color = localized("Allowed"), t.Success
			}
			ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(3, 8).Radius(10).
				Background(t.Surface.Mix(color, 0.12)).Children(func() {
				ui.Box(c).Size(5, 5).Radius(3).Background(color)
				ui.Text(c, label).FontSize(11).TextColor(color.Mix(t.Text, 0.52))
			})
		})
	})
	settingsGroup(c, localized("Application"), func() { a.settingsFooter(c) })
}

func settingsGroup(c *ui.Context, label string, content func()) {
	t := c.Theme()
	ui.Column(c).Gap(5).Children(func() {
		ui.Text(c, label).Padding(0, 10).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
		ui.Column(c).Padding(0, 12).Radius(10).Background(t.Surface).Border(1, settingsHairline(c)).Children(content)
	})
}

func settingsHairline(c *ui.Context) ui.Color {
	t := c.Theme()
	if c.Preferences().HighContrast {
		return t.Border
	}
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.075)
	}
	return ui.RGBA(0, 0, 0, 0.07)
}

func settingsRow(c *ui.Context, label string, controls func(string)) {
	ui.Row(c).MinHeight(settingsRowHeight).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).FontSize(13).FontWeight(500).Wrap()
		controls(label)
	})
}

func (a *snipTick) shortcutSettingsRow(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Children(func() {
		selected := a.prefs.selectedShortcut()
		settingsRow(c, localized("Screenshot Shortcut"), func(string) {
			button := ui.Button(c, selected.displayLabel()).MinWidth(96).Height(26).Padding(0, 10).
				Label(localized("Record Screenshot Shortcut")).OnClick(func() {
				if a.recording {
					a.stopRecording()
				} else {
					a.beginRecording()
				}
			})
			if a.recording {
				button.BorderColor(t.Accent).TextColor(t.Accent).FocusRing(true)
				a.shortcutRecorderPopover(c, button)
			}
			defaultKey := defaultScreenshotShortcut()
			resetLabel := localized("Reset to Default")
			ui.Button(c, "").Size(26, 26).Padding(0).Label(resetLabel).Tooltip(resetLabel).
				Disabled(!a.recording && a.registered && selected == defaultKey).OnClick(func() {
				a.stopRecording()
				a.setShortcut(defaultKey)
			}).Children(func() {
				ui.Icon(c, iconResetShortcut).Size(13, 13).TextColor(t.Text)
			})
		})
		if a.shortcutError != "" {
			ui.Text(c, a.shortcutError).Padding(0, 0, 7).FontSize(12).TextColor(t.Danger).Wrap()
		}
	})
}

type shortcutRecordingFeedback struct {
	held         uint32
	pending      uint32
	pendingUntil time.Time
	invalid      bool
}

func (a *snipTick) shortcutRecorderPopover(c *ui.Context, button ui.Element) {
	t := c.Theme()
	feedback := a.recordingFeedback
	if remaining := time.Until(feedback.pendingUntil); feedback.pending != 0 && remaining > 0 {
		c.After(remaining)
	} else {
		feedback.pending = 0
	}

	prompt, promptColor := localized("Press a shortcut…"), t.Text
	chord, key, tap := "⌘", "S", "⌃"
	switch {
	case feedback.invalid:
		prompt, promptColor = localized("Try another shortcut"), t.Danger
	case feedback.pending != 0:
		tap = modifierSymbols(feedback.pending)
		prompt, promptColor = fmt.Sprintf(localized("Press %s again"), tap), t.Accent
	case feedback.held != 0:
		chord, key = modifierSymbols(feedback.held), localized("Key")
	}

	// MyGo's dismissal changes this copy so stopRecording can still tear
	// down the native recorder when the user presses outside the popover.
	open := a.recording
	if ui.PopoverBase(c, button, &open, func(panel ui.Element) {
		panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).MarginTop(6).
			Width(250).Padding(9).Gap(7).Radius(11).Background(t.Surface).
			Border(1, t.Border).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, 0.2))
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c).Size(5, 5).Radius(3).Background(t.Accent)
			ui.Text(c, prompt).Grow(1).FontSize(12).FontWeight(600).TextColor(promptColor)
			ui.Button(c, "Esc").Height(22).Padding(0, 5).FontSize(11).
				Label(localized("Cancel")).OnClick(a.stopRecording)
		})
		ui.Row(c).Gap(6).Children(func() {
			shortcutExample(c, localized("Key Combination"), chord, "+", key, feedback.held != 0 && feedback.pending == 0)
			shortcutExample(c, localized("Double-Tap Modifier"), tap, "→", tap, feedback.pending != 0)
		})
		ui.Row(c).Padding(2, 2, 0).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized("Modifiers")).Grow(1).FontSize(10).TextColor(t.TextMuted)
			for _, modifier := range [...]uint32{modShift, modControl, modOption, modCommand} {
				color := t.TextMuted
				if (feedback.held|feedback.pending)&modifier != 0 {
					color = t.Accent
				}
				ui.Text(c, modifierSymbols(modifier)).FontSize(12).TextColor(color)
			}
		})
	}).Dismissed() {
		a.stopRecording()
	}
}

func shortcutExample(c *ui.Context, label, first, separator, second string, active bool) {
	t := c.Theme()
	background, ink := t.Surface.Mix(t.Text, 0.05), t.Text
	if active {
		background, ink = t.Surface.Mix(t.Accent, 0.1), t.Accent
	}
	ui.Column(c).Grow(1).Basis(0).Padding(6, 4).Gap(3).AlignItems(ui.Center).
		Radius(6).Background(background).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			shortcutKeycap(c, first, ink)
			ui.Text(c, separator).FontSize(11).TextColor(t.TextMuted)
			shortcutKeycap(c, second, ink)
		})
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func shortcutKeycap(c *ui.Context, key string, color ui.Color) {
	t := c.Theme()
	ui.Box(c).MinWidth(21).Height(21).Padding(0, 4).Center().Radius(4).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, key).FontSize(12).FontWeight(600).TextColor(color).SingleLine()
	})
}

func (a *snipTick) languageSettingsRow(c *ui.Context) {
	settingsRow(c, localized("Language"), func(label string) {
		choices := settingsLanguageLabels()
		if ui.Select(c, &a.language, choices[:]).Label(label).MinWidth(118).
			Height(26).Padding(0, 10).FontSize(12).Changed() {
			tag := settingsLanguageTags[slices.Index(choices[:], a.language)]
			a.settings.Update(func() {
				mygo.App.SetLocale(tag)
				mygo.App.Relaunch("--settings")
			})
		}
	})
}

func (a *snipTick) capturePermissionNotice(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(7).Padding(11, 12).Radius(10).
		Background(t.Background.Mix(t.Warning, 0.12)).Border(1, t.Background.Mix(t.Warning, 0.35)).
		Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconAlert).Size(13, 13).TextColor(t.Warning.Mix(t.Text, 0.40))
				ui.Text(c, localized("Screen Recording Permission")).FontSize(13).Bold()
			})
			ui.Text(c, fmt.Sprintf(localized("Allow %s to record your screen in System Settings. Reopen the app if prompted."), appDisplayName())).
				FontSize(12).TextColor(t.TextMuted).Wrap()
			ui.Row(c).Gap(8).Children(func() {
				ui.PrimaryButton(c, localized("Request Permission")).OnClick(func() { C.SNPRequestCaptureAccess() })
				ui.Button(c, localized("Open System Settings")).OnClick(func() { C.SNPOpenCaptureSettings() })
			})
		})
}

func (a *snipTick) settingsFooter(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(5).Padding(0, 4).Children(func() {
		ui.Row(c).Gap(7).MinHeight(26).AlignItems(ui.Center).Children(func() {
			if logo := appLogoBitmap(); logo != nil {
				ui.Image(c, logo).Size(22, 22).Fit(ui.Contain).Label(localized("SnipTick Logo"))
			}
			version := localized("Unknown Version")
			if display := formatDisplayVersion(a.version, buildCommit); display != "" {
				version = fmt.Sprintf("%s %s", appDisplayName(), display)
			}
			ui.Text(c, version).Grow(1).FontSize(12).TextColor(t.TextMuted).Wrap()
			ui.Link(c, localized("Website ↗"), "").FontSize(12).Label(localized("Visit the SnipTick website")).OnClick(func() {
				url := snipTickWebsiteURL
				if mygo.App.Locale() == "zh-Hans" {
					url += "zh-CN/"
				}
				message := localized("Couldn’t open the website. Try again.")
				if err := mygo.Shell.OpenExternal(url); err != nil {
					a.status = message
				} else if a.status == message {
					a.status = ""
				}
				a.settings.Invalidate()
			})
			checkLabel := localized("Check for Updates")
			if a.checking {
				checkLabel = localized("Checking…")
				// Show the pending state even when a fast reply coalesces with the click frame.
				c.After(100 * time.Millisecond)
			}
			dev := isDevelopmentBuild()
			button := ui.Button(c, checkLabel).Height(26).Padding(0, 10).FontSize(12).
				Disabled(dev || a.checking || a.installingUpdate || a.version == "").
				OnClick(func() { a.checkForUpdate(true) })
			if dev {
				button.Tooltip(localized("Rebuild SnipTick Dev to update it."))
			}
		})
		if a.updateText != "" {
			ui.Text(c, a.updateText).FontSize(12).TextColor(t.TextMuted).Wrap()
		}
	})
}
