//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func initialSettingsPlacement() (int, int, *mygo.Point) {
	return settingsWindowWidth, settingsWindowHeight(), nil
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

// AppKit owns this overlay on macOS.
func renderRecentViewer(*ui.Context) bool { return false }

const (
	dsFontMono                          = "SF Mono, Menlo, monospace"
	desktopFont                         = ""
	previewPositionPickerWidth  float32 = 144
	previewPositionPickerHeight float32 = 90
	settingsSidebarWidth                = 144
	settingsCaptionWidth                = 0
	settingsMinimumWidth                = 480
	shortcutPopoverWidth                = 258
	customSettingsCaption               = false
)

func (*snipTick) settingsCaption(*ui.Context, float32, ui.Color) {}
