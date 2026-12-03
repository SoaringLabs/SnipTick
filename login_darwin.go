//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework ServiceManagement
#include "login.h"
*/
import "C"

import "github.com/egoist/mygo/ui"

func (a *snipTick) refreshLoginItem() {
	a.loginItemStatus = int(C.SNPLoginItemStatus())
	a.loginItemEnabled = a.loginItemStatus == C.SNPLoginEnabled ||
		a.loginItemStatus == C.SNPLoginRequiresApproval
}

func (a *snipTick) loginItemView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "登录时启动").FontSize(13).Bold().Grow(1)
		if ui.Switch(c, &a.loginItemEnabled).Label("登录时启动").Disabled(a.loginItemStatus == C.SNPLoginNotInstalled).Changed() {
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
		ui.Text(c, "将 SnipTick 移到「应用程序」后可设置登录时启动。").FontSize(12).TextColor(t.TextMuted).Wrap()
	case C.SNPLoginUnavailable:
		ui.Text(c, "暂时无法读取系统登录项。可尝试重新开启。").FontSize(12).TextColor(t.TextMuted).Wrap()
	case C.SNPLoginRequiresApproval:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "请在系统设置中允许启动。").FontSize(12).TextColor(t.TextMuted).Grow(1)
			ui.Button(c, "打开登录项").OnClick(func() { C.SNPOpenLoginItemSettings() })
		})
	}
	if a.loginItemFailed {
		ui.Text(c, "无法更改登录时启动设置，请重试。").FontSize(12).TextColor(t.Danger).Wrap()
	}
}

func (a *snipTick) initializeLoginItem() {
	a.loginItemFailed = C.SNPInitializeLoginItem() == 0
	a.refreshLoginItem()
}
