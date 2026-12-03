//go:build darwin && !ios

package main

/*
#include "native.h"
*/
import "C"

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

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
				ui.Image(c, logo).Size(56, 56).Fit(ui.Contain).Label("SnipTick Logo")
			}
			ui.Column(c).Gap(3).Grow(1).Children(func() {
				ui.Text(c, "SnipTick").FontSize(29).Bold()
				ui.Text(c, "拖动截取区域，按空格切换整窗截图，按 Esc 取消。").
					FontSize(12).TextColor(t.TextMuted).Wrap()
			})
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
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "截图成功提示音").FontSize(13).Bold().Grow(1)
			if ui.Switch(c, &a.prefs.CaptureSound).Label("截图成功提示音").Changed() {
				a.status = ""
				a.savePreferences()
			}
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
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() { a.loginItemView(c) })
		if a.status != "" {
			ui.Text(c, a.status).FontSize(12).TextColor(t.Danger).Wrap()
		}
		ui.Divider(c)
		ui.Column(c).Gap(7).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				version := "版本未知"
				if a.version != "" {
					version = "当前版本 " + a.version
				}
				ui.Text(c, version).FontSize(13).Bold().Grow(1)
				checkLabel := "检查更新"
				if a.checking {
					checkLabel = "正在检查…"
				}
				ui.PrimaryButton(c, checkLabel).Disabled(a.checking || a.version == "").OnClick(a.checkForUpdate)
			})
			if a.updateText != "" {
				ui.Text(c, a.updateText).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
			if a.updateURL != "" {
				releaseURL := a.updateURL
				ui.Button(c, "查看 GitHub 发布页").OnClick(func() {
					if err := mygo.Shell.OpenExternal(releaseURL); err != nil {
						a.updateText = "无法打开发布页，请重试。"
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
				a.updateText = "无法读取发布记录。私有仓库需用已获授权的 GitHub CLI 登录。"
			case errors.Is(err, errReleaseVersion):
				a.updateText = "无法识别版本号，请稍后重试。"
			case err != nil:
				a.updateText = "检查更新失败，请检查网络后重试。"
			case tag == "":
				a.updateText = "当前没有可用更新。"
			default:
				a.updateText = "发现新版本 " + tag
				a.updateURL = githubReleasePage + tag
			}
		})
	}(a.version)
}
