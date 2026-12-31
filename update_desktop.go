//go:build (darwin && !ios) || windows

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

//go:embed testdata/update-preview.md
var updatePreviewBody string

type updateCheck struct {
	release releaseManifest
	err     error
	retryAt time.Time
}

func (a *snipTick) showUpdatePreview() {
	release := releaseManifest{Tag: "v0.4.0", Body: updatePreviewBody}
	a.presentUpdate(release, releaseNotes(release, mygo.App.Locale()))
}

func (a *snipTick) checkForUpdate(manual bool) {
	if isDevelopmentBuild() || a.checking || a.installingUpdate || a.version == "" {
		return
	}
	if time.Now().Before(a.lastUpdateCheck.retryAt) {
		if manual {
			a.showUpdateCheckResult(true)
			a.settings.Invalidate()
		}
		return
	}
	a.checking = true
	a.updateText = ""
	a.settings.Invalidate()

	version := a.version
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		release, err := desktopUpdate(ctx, version)
		cooldown := 30 * time.Second
		if err != nil {
			cooldown = time.Minute
		}
		result := updateCheck{release: release, err: err, retryAt: time.Now().Add(cooldown)}
		a.settings.Update(func() {
			if a.quitting {
				return
			}
			a.checking = false
			a.lastUpdateCheck = result
			a.showUpdateCheckResult(manual)
		})
	}()
}

func (a *snipTick) showUpdateCheckResult(manual bool) {
	result := a.lastUpdateCheck
	if result.release.Tag != "" {
		a.presentUpdate(result.release, releaseNotes(result.release, mygo.App.Locale()))
	} else if manual {
		a.updateText = updateCheckMessage(result.err)
	}
}

func (a *snipTick) presentUpdate(release releaseManifest, notes string) {
	a.updateText = fmt.Sprintf(localized("New version available: %s"), release.Tag)
	a.updateRelease, a.updateNotes = release, parseUpdateContent(notes)
	a.updateLinkError = false
	a.showUpdateWindow()
}

func updateCheckMessage(err error) string {
	switch {
	case errors.Is(err, errReleaseUnavailable):
		return localized("No release is available right now. Try again later.")
	case errors.Is(err, errReleaseVersion):
		return localized("Couldn’t read the version number. Try again later.")
	case err != nil:
		return localized("Couldn’t check for updates. Try again later.")
	default:
		return localized("You’re up to date.")
	}
}

func (a *snipTick) showUpdateWindow() {
	a.updateStarted = time.Time{}
	if a.updateWindow == nil {
		a.updateWindow = mygo.NewWindow(mygo.WindowOptions{
			Title: localized("SnipTick Update"), Width: 588, Height: a.updateNotes.windowHeight(), TitleBarStyle: mygo.TitleBarHidden,
			MinWidth: 460, MinHeight: 365, UseContentSize: true,
			Hidden: true, DisableMinimize: true, DisableFullScreen: true,
			Content: ui.View(a.updateView),
		})
		a.updateWindow.OnClose(func(event *mygo.CloseEvent) {
			if !a.quitting {
				event.PreventDefault()
				a.updateWindow.Hide()
			}
		})
	} else {
		a.updateWindow.Invalidate()
	}
	if a.capturing || a.recording != recordingNone {
		a.updateWindow.ShowInactive()
	} else {
		a.updateWindow.Show()
	}
}

func (a *snipTick) updateView(c *ui.Context) {
	theme := applySnipTickTheme(c)
	dismiss := func() { a.updateWindow.Hide() }
	c.OnShortcut(0, ui.KeyEscape, dismiss)
	c.OnShortcut(ui.Cmd, ui.KeyW, dismiss)

	palette := snipTickPalette(c)
	footer := palette.bgChrome
	if !palette.dark {
		footer = ui.Hex("#f5f5f8")
	}
	ui.Column(c).Fill().Background(palette.surfaceCard).Children(func() {
		a.updateHeader(c)
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			a.updateNotes.view(c, palette)
		})
		ui.Divider(c)
		ui.Column(c).Shrink(0).Padding(15, 26).Gap(8).Background(footer).Children(func() {
			if a.updateBusy {
				ui.Text(c, localized("Finish your current capture or save, then retry the update.")).TextColor(theme.Danger).Wrap()
			} else if a.updateInstallError {
				ui.Text(c, localized("Couldn’t install the update. SnipTick is still on the previous version.")).TextColor(theme.Danger).Wrap()
			}
			if a.updateLinkError {
				ui.Text(c, localized("Couldn’t open the release page. Try again.")).TextColor(theme.Danger).Wrap()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				asset, canInstall := a.updateRelease.desktopAsset()
				preview := isDevelopmentBuild()
				openRelease := func() {
					a.updateLinkError = mygo.Shell.OpenExternal(githubReleasePage+a.updateRelease.Tag) != nil
					a.updateWindow.Invalidate()
				}
				if preview || canInstall {
					ui.Link(c, localized("Release page ↗"), "").FontSize(12).
						TextColor(theme.TextMuted).Label(localized("View GitHub Release")).
						Disabled(preview || a.installingUpdate).OnClick(openRelease)
				}
				ui.Spacer(c).Grow(1)
				ui.Button(c, localized("Later")).Disabled(a.installingUpdate).OnClick(dismiss)
				if preview || canInstall {
					a.updateButton(c, theme, asset)
				} else {
					ui.PrimaryButton(c, localized("View GitHub Release")).OnClick(openRelease)
				}
			})
		})
	})
}

func (a *snipTick) updateButton(c *ui.Context, theme *ui.Theme, asset releaseAsset) {
	const width, height = 100, 30
	if !a.installingUpdate {
		ui.PrimaryButton(c, localized("Update")).Size(width, height).Disabled(isDevelopmentBuild()).OnClick(func() {
			a.installRelease(asset)
		})
		return
	}

	c.After(100 * time.Millisecond)
	text := localized("Installing…")
	label := text
	if a.updateProgress < 1 {
		percent := int(a.updateProgress * 100)
		text = fmt.Sprintf("%d%%", percent)
		label = fmt.Sprintf(localized("Downloading update… %d%%"), percent)
	}
	ui.Progress(c, a.updateProgress).Size(width, height).Background(theme.SurfacePressed).
		TextColor(theme.Accent.Mix(theme.Surface, 0.55)).AlignItems(ui.Center).Justify(ui.Center).
		Label(label).Children(func() {
		ui.Text(c, text).TextColor(theme.Text).FontSize(13).Bold()
	})
}

type stagedUpdate struct {
	cmd     *exec.Cmd
	cleanup func()
}

var errUpdateBusy = errors.New("capture or save in progress")

func (a *snipTick) updateBlocked() bool {
	return a.quitting || a.capturing || a.previews.saving != nil || a.previews.exporting != nil ||
		a.previews.systemAction != nil || a.recent.savingID != ""
}

// The download may outlast a user action. Recheck on the UI thread in
// the same callback that starts the installer and quits the application.
func (a *snipTick) launchUpdate(update *stagedUpdate) error {
	if a.updateBlocked() {
		return errUpdateBusy
	}
	if err := update.cmd.Start(); err != nil {
		return err
	}
	_ = update.cmd.Process.Release()
	return nil
}

func (a *snipTick) installRelease(asset releaseAsset) {
	if a.installingUpdate || a.checking {
		return
	}
	a.updateBusy = a.updateBlocked()
	if a.updateBusy {
		a.updateWindow.Invalidate()
		return
	}
	a.installingUpdate, a.updateInstallError, a.updateLinkError = true, false, false
	a.updateProgress = 0
	a.updateWindow.Invalidate()
	a.settings.Invalidate()

	tag, version := a.updateRelease.Tag, a.version
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		update, err := stageReleaseUpdate(ctx, tag, version, asset, func(progress float64) {
			a.updateWindow.Update(func() { a.updateProgress = progress })
		})
		a.updateWindow.Update(func() {
			if err == nil {
				err = a.launchUpdate(update)
				if err == nil {
					mygo.App.Quit()
					return
				}
				go update.cleanup()
			}
			if a.quitting {
				return
			}
			a.updateBusy = errors.Is(err, errUpdateBusy)
			log.Printf("update: %v", err)
			a.installingUpdate, a.updateInstallError = false, !a.updateBusy
			a.settings.Invalidate()
			if a.updateBusy {
				a.updateWindow.Invalidate()
				return
			}
			a.showUpdateWindow()
		})
	}()
}

// Approximate CJK glyphs as two Latin characters for initial window sizing.
func estimatedUpdateLines(text string, columns int) int {
	units := 0
	for _, r := range text {
		units++
		if r > 127 {
			units++
		}
	}
	return max(1, (units+columns-1)/columns)
}

func (notes updateContent) windowHeight() int {
	if notes.markdown != "" {
		return 480
	}
	// Estimate wrapping at the initial width. Scrolling handles longer notes and resizing.
	h := updateHeaderHeight + 61
	if notes.intro != "" {
		h += 18 + 21*estimatedUpdateLines(notes.intro, 78)
	}
	for _, group := range notes.sections {
		h += 36
		for _, item := range group.items {
			h += 8 + 22*estimatedUpdateLines(item.detail, 66)
			if item.title != "" {
				h += 26
			}
		}
	}
	return min(620, max(365, h))
}

func (notes updateContent) view(c *ui.Context, p dsPalette) {
	ui.Column(c).FillWidth().Padding(0, 26).Children(func() {
		if notes.intro != "" {
			ui.Text(c, notes.intro).MarginTop(18).FontSize(13.5).LineHeight(1.55).Wrap().TextColor(p.textSecondary)
		}
		if len(notes.sections) == 0 {
			ui.Column(c).Padding(22, 0).Children(func() {
				if notes.markdown != "" {
					markdown.View(c, notes.markdown, nil)
				} else {
					ui.Text(c, localized("Release notes are available on GitHub.")).TextColor(p.textSecondary).Wrap()
				}
			})
		}
		column := float32(60)
		for _, section := range notes.sections {
			width, _ := c.MeasureText(0, ui.Span{Text: section.name, Size: 12, Weight: 600})
			column = min(98, max(column, width+21))
		}
		for i, section := range notes.sections {
			if i > 0 {
				ui.Divider(c)
			}
			ui.Row(c).AlignItems(ui.Start).Padding(21, 0).Gap(15).Children(func() {
				fg, bg := p.textSecondary, p.surfaceMeta
				switch section.name {
				case "New", "新增":
					fg, bg = p.accent, p.accentSoft
				case "Fixed", "修复":
					fg, bg = p.success, p.successSoft
				}
				ui.Column(c).Width(column).Shrink(0).AlignItems(ui.Start).Children(func() {
					ui.Text(c, section.name).FontSize(12).FontWeight(600).TextColor(fg).Background(bg).Radius(14).Padding(5, 9).Wrap()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(9).Children(func() {
					for j, item := range section.items {
						entry := ui.Column(c).Gap(4)
						if j > 0 && item.title != "" {
							entry.MarginTop(8)
						}
						entry.Children(func() {
							if item.title != "" {
								ui.Text(c, item.title).FontSize(15).Bold().Wrap().TextColor(p.textPrimary)
							}
							if item.detail != "" {
								ui.Row(c).AlignItems(ui.Start).Gap(10).Children(func() {
									if item.title == "" {
										ui.Box(c).Size(4, 4).Shrink(0).Radius(2).MarginTop(9).Background(p.textTertiary)
									}
									ui.Text(c, item.detail).Grow(1).MinWidth(0).FontSize(13.5).LineHeight(1.55).Wrap().TextColor(p.textSecondary)
								})
							}
						})
					}
				})
			})
		}
	})
}
