//go:build darwin && !ios

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"runtime"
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
		release, err := findUpdate(ctx, version, updateManifestURL)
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
	a.updateRelease, a.updateNotes = release, notes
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
	if a.updateWindow == nil {
		a.updateWindow = mygo.NewWindow(mygo.WindowOptions{
			Title: localized("SnipTick Update"), Width: 510, Height: 410,
			MinWidth: 400, MinHeight: 310, UseContentSize: true,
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

	ui.Column(c).Fill().Padding(22, 24).Gap(14).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if logo := appLogoBitmap(); logo != nil {
				ui.Image(c, logo).Size(42, 42).Fit(ui.Contain).Label(localized("SnipTick Logo"))
			}
			ui.Text(c, fmt.Sprintf(localized("New version available: %s"), a.updateRelease.Tag)).
				Grow(1).FontSize(21).Bold().Wrap()
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(0, 8, 0, 0).Children(func() {
			if a.updateNotes == "" {
				ui.Text(c, localized("Release notes are available on GitHub.")).TextColor(theme.TextMuted).Wrap()
			} else {
				markdown.View(c, a.updateNotes, nil)
			}
		})
		ui.Divider(c)
		if a.updateInstallError {
			ui.Text(c, localized("Couldn’t install the update. SnipTick is still on the previous version.")).TextColor(theme.Danger).Wrap()
		}
		if a.updateLinkError {
			ui.Text(c, localized("Couldn’t open the release page. Try again.")).TextColor(theme.Danger).Wrap()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			asset, canInstall := a.updateRelease.macOSAsset(runtime.GOARCH)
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

func (a *snipTick) installRelease(asset releaseAsset) {
	if a.installingUpdate || a.checking {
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
		err := stageReleaseUpdate(ctx, tag, version, asset, func(progress float64) {
			a.updateWindow.Update(func() { a.updateProgress = progress })
		})
		a.updateWindow.Update(func() {
			if err == nil {
				mygo.App.Quit()
				return
			}
			log.Printf("update: %v", err)
			a.installingUpdate, a.updateInstallError = false, true
			a.settings.Invalidate()
			a.showUpdateWindow()
		})
	}()
}
