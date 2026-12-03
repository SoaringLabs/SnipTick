//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import "github.com/egoist/mygo/ui"

func (a *snipTick) settingsView(c *ui.Context) {
	t := c.Theme()
	c.OnShortcut(ui.Cmd, ui.KeyW, a.hideSettings)

	ui.Column(c).Fill().Padding(24, 26).Gap(17).Children(func() {
		ui.Column(c).Gap(3).Children(func() {
			ui.Text(c, "SnipTick").FontSize(29).Bold()
			ui.Text(c, "拖动截取区域，按空格切换整窗截图，按 Esc 取消。").
				FontSize(12).TextColor(t.TextMuted).Wrap()
		})
		ui.Divider(c)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "截图快捷键").FontSize(13).Bold().Grow(1)
			label := a.prefs.Shortcut.String()
			if a.recording {
				label = "请按下组合键…"
			}
			ui.Button(c, label).Width(138).Label("录制截图快捷键").OnClick(func() {
				if a.recording {
					a.stopRecording()
				} else {
					a.beginRecording()
				}
			})
			ui.Button(c, "恢复默认").Disabled(!a.recording && a.registered && a.prefs.Shortcut == defaultShortcut).
				OnClick(func() {
					a.stopRecording()
					a.setShortcut(defaultShortcut)
				})
		})
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() {
			ui.Text(c, "屏幕截图权限").FontSize(13).Bold()
			if a.permission {
				ui.Text(c, "已授权").FontSize(12).TextColor(t.Success)
			} else {
				ui.Text(c, "在系统设置中允许 SnipTick 读取屏幕。授权后如有系统提示，请重新打开应用。").
					FontSize(12).TextColor(t.TextMuted).Wrap()
				ui.Row(c).Gap(8).Children(func() {
					ui.PrimaryButton(c, "请求授权").OnClick(func() { C.SNPRequestCaptureAccess() })
					ui.Button(c, "打开系统设置").OnClick(func() { C.SNPOpenCaptureSettings() })
				})
			}
		})
		if a.status != "" {
			ui.Text(c, a.status).FontSize(12).TextColor(t.Danger).Wrap()
		}
	})
}
