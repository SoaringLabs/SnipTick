//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework ServiceManagement
#include "login.h"
*/
import "C"

import (
	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo/ui"
)

func (a *snipTick) refreshLoginItem() {
	a.loginItemStatus = int(C.SNPLoginItemStatus())
	a.loginItemEnabled = a.loginItemStatus == C.SNPLoginEnabled ||
		a.loginItemStatus == C.SNPLoginRequiresApproval
}

func (a *snipTick) loginItemView(c *ui.Context) {
	t := c.Theme()
	settingsRow(c, localized("Launch at Login"), kubai.Accent("#F46145").Rocket, func(label string) {
		if dsSwitch(c, &a.loginItemEnabled).Label(label).Disabled(a.loginItemStatus == C.SNPLoginNotInstalled).Changed() {
			var enabled C.int
			if a.loginItemEnabled {
				enabled = 1
			}
			a.loginItemFailed = C.SNPSetLoginItemEnabled(enabled) == 0
			a.refreshLoginItem()
			a.settings.Invalidate()
		}
	})
	switch a.loginItemStatus {
	case C.SNPLoginNotInstalled:
		ui.Text(c, localized("Move SnipTick to Applications to launch it at login.")).Padding(0, 0, 7).FontSize(12).TextColor(t.TextMuted).Wrap()
	case C.SNPLoginUnavailable:
		ui.Text(c, localized("Couldn’t read the login item status. Try turning it on again.")).Padding(0, 0, 7).FontSize(12).TextColor(t.TextMuted).Wrap()
	case C.SNPLoginRequiresApproval:
		ui.Row(c).Gap(8).Padding(0, 0, 7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized("Allow SnipTick in System Settings.")).FontSize(12).TextColor(t.TextMuted).Grow(1).Wrap()
			ui.Button(c, localized("Open Login Items")).OnClick(func() { C.SNPOpenLoginItemSettings() })
		})
	}
	if a.loginItemFailed {
		ui.Text(c, localized("Couldn’t change the login item. Try again.")).Padding(0, 0, 7).FontSize(12).TextColor(t.Danger).Wrap()
	}
}

func (a *snipTick) initializeLoginItem() {
	a.loginItemFailed = C.SNPInitializeLoginItem() == 0
	a.refreshLoginItem()
}
