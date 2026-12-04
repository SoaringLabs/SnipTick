//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

var settingsLanguageTags = [...]string{"", "zh-Hans", "en"}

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

func (a *snipTick) settingsView(c *ui.Context) {
	t := applySnipTickTheme(c)
	c.OnShortcut(ui.Cmd, ui.KeyW, a.hideSettings)

	ui.Column(c).Fill().Padding(24, 26).Gap(17).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if logo := appLogoBitmap(); logo != nil {
				ui.Image(c, logo).Size(56, 56).Fit(ui.Contain).Label(localized("SnipTick Logo"))
			}
			ui.Column(c).Gap(3).Grow(1).Children(func() {
				ui.Text(c, "SnipTick").FontSize(29).Bold()
				ui.Text(c, localized("Click to capture a window, drag to select an area, or press Esc to cancel.")).
					FontSize(12).TextColor(t.TextMuted).Wrap()
			})
		})
		ui.Divider(c)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			label := localized("Language")
			ui.Text(c, label).FontSize(13).Bold().Grow(1)
			choices := settingsLanguageLabels()
			if ui.Select(c, &a.language, choices[:]).Label(label).Width(148).Changed() {
				tag := settingsLanguageTags[slices.Index(choices[:], a.language)]
				a.settings.Update(func() {
					mygo.App.SetLocale(tag)
					mygo.App.Relaunch("--settings")
				})
			}
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized("Screenshot Shortcut")).FontSize(13).Bold().Grow(1)
			label := a.prefs.Shortcut.displayLabel()
			if a.recording {
				label = localized("Press a shortcut…")
			}
			ui.Button(c, label).Width(138).Label(localized("Record Screenshot Shortcut")).OnClick(func() {
				if a.recording {
					a.stopRecording()
				} else {
					a.beginRecording()
				}
			})
			ui.Button(c, localized("Reset to Default")).Disabled(!a.recording && a.registered && a.prefs.Shortcut == defaultShortcut).
				OnClick(func() {
					a.stopRecording()
					a.setShortcut(defaultShortcut)
				})
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized("Play Capture Sound")).FontSize(13).Bold().Grow(1)
			if ui.Switch(c, &a.prefs.CaptureSound).Label(localized("Play Capture Sound")).Changed() {
				a.status = ""
				a.savePreferences()
			}
		})
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() {
			ui.Text(c, localized("Screen Recording Permission")).FontSize(13).Bold()
			if a.permission {
				ui.Text(c, localized("Allowed")).FontSize(12).TextColor(t.Success)
			} else {
				ui.Text(c, localized("Allow SnipTick to record your screen in System Settings. Reopen the app if prompted.")).
					FontSize(12).TextColor(t.TextMuted).Wrap()
				ui.Row(c).Gap(8).Children(func() {
					ui.PrimaryButton(c, localized("Request Permission")).OnClick(func() { C.SNPRequestCaptureAccess() })
					ui.Button(c, localized("Open System Settings")).OnClick(func() { C.SNPOpenCaptureSettings() })
				})
			}
		})
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() { a.loginItemView(c) })
		if a.status != "" {
			ui.Text(c, a.status).FontSize(12).TextColor(t.Danger).Wrap()
		}
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				version := localized("Unknown Version")
				if display := formatDisplayVersion(a.version, buildCommit); display != "" {
					version = fmt.Sprintf(localized("Version %s"), display)
				}
				ui.Text(c, version).FontSize(13).Bold().Grow(1)
				checkLabel := localized("Check for Updates")
				if a.checking {
					checkLabel = localized("Checking…")
				}
				ui.PrimaryButton(c, checkLabel).Disabled(a.checking || a.version == "").OnClick(a.checkForUpdate)
			})
			if a.updateText != "" {
				ui.Text(c, a.updateText).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
			if a.updateURL != "" {
				releaseURL := a.updateURL
				ui.Button(c, localized("View GitHub Release")).OnClick(func() {
					if err := mygo.Shell.OpenExternal(releaseURL); err != nil {
						a.updateText = localized("Couldn’t open the release page. Try again.")
						a.settings.Invalidate()
					}
				})
			}
		})
	})
}

func (a *snipTick) checkForUpdate() {
	if a.checking {
		return
	}
	a.checking = true
	a.updateText, a.updateURL = "", ""
	a.settings.Invalidate()
	go func(version string) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tag, err := findUpdate(ctx, version, githubReleaseAPI, authenticatedLatestRelease)
		a.settings.Update(func() {
			if a.quitting {
				return
			}
			a.checking = false
			switch {
			case errors.Is(err, errReleaseAccess):
				a.updateText = localized("Couldn’t read releases. For a private repository, sign in to GitHub CLI with an account that has access.")
			case errors.Is(err, errReleaseVersion):
				a.updateText = localized("Couldn’t read the version number. Try again later.")
			case err != nil:
				a.updateText = localized("Couldn’t check for updates. Check your connection and try again.")
			case tag == "":
				a.updateText = localized("You’re up to date.")
			default:
				a.updateText = fmt.Sprintf(localized("New version available: %s"), tag)
				a.updateURL = githubReleasePage + tag
			}
		})
	}(a.version)
}
