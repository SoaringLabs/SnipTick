//go:build (darwin && !ios) || windows

package main

import (
	_ "embed"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/update/mist.png
var updateMistPNG []byte

//go:embed assets/update/mist-dark.png
var updateMistDarkPNG []byte

var updateMist = sync.OnceValue(func() *ui.Bitmap { b, _ := ui.DecodeBitmap(updateMistPNG); return b })
var updateMistDark = sync.OnceValue(func() *ui.Bitmap { b, _ := ui.DecodeBitmap(updateMistDarkPNG); return b })

const (
	updateHeaderHeight = 132
	updateDuration     = 850 * time.Millisecond
)

var updateFade = ui.CubicBezier(0, 0, 0.58, 1)

func (a *snipTick) updateHeader(c *ui.Context) {
	if a.updateStarted.IsZero() {
		a.updateStarted = c.Now()
	}
	elapsed := c.Now().Sub(a.updateStarted)
	opacity := float32(1)
	if !c.Preferences().ReduceMotion && elapsed < updateDuration {
		opacity = updateFade(float32(max(0, elapsed)) / float32(updateDuration))
		c.AnimationFrame()
	}
	palette := snipTickPalette(c)
	scene := updateMist
	titleColor, versionColor := ui.Hex("#191c2e"), ui.Hex("#484e6e")
	if palette.dark {
		scene = updateMistDark
		titleColor, versionColor = palette.textPrimary, palette.textSecondary
	}
	ui.Row(c).Height(updateHeaderHeight).Shrink(0).DragWindow().Padding(46, 26, 22, 20).Gap(12).AlignItems(ui.Center).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, palette.surfaceCard, 0)
			if img := scene(); img != nil && opacity > 0 {
				p.ImageRegion(img, ui.Rect{}, r, ui.ImageOptions{Tint: ui.RGBA(255, 255, 255, opacity)})
			}
			p.Line(r.X+26, r.Y+r.H-0.5, r.X+r.W-26, r.Y+r.H-0.5, 1, titleColor.Alpha(.06))
		}).Children(func() {
		if logo := appLogoBitmap(); logo != nil {
			ui.Image(c, logo).Size(64, 64).Shrink(0).Fit(ui.Contain).Label(localized("SnipTick Logo"))
		}
		prefix, suffix, _ := strings.Cut(localized("SnipTick %s Update"), "%s")
		ui.RichText(c,
			ui.Span{Text: prefix, Size: 21, Weight: 600, Color: titleColor},
			ui.Span{Text: strings.TrimPrefix(a.updateRelease.Tag, "v"), Size: 21, Weight: 500, Color: versionColor},
			ui.Span{Text: suffix, Size: 21, Weight: 600, Color: titleColor},
		).Grow(1).MinWidth(0).Wrap().MaxLines(2)
	})
}
