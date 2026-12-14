//go:build darwin && !ios

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const appearancePreviewRowWidth = 572

func (a *snipTick) appearanceSettingsView(c *ui.Context) {
	p := snipTickPalette(c)
	prefs := c.Preferences()
	light := snipTickPaletteFor(false, prefs.HighContrast, prefs.ReduceTransparency)
	dark := snipTickPaletteFor(true, prefs.HighContrast, prefs.ReduceTransparency)
	options := [...]struct {
		mode  appearanceMode
		label string
	}{
		{appearanceSystem, "Follow System"},
		{appearanceLight, "Light"},
		{appearanceDark, "Dark"},
	}
	ui.RadioGroup(c, func() {
		for _, option := range options {
			label := localized(option.label)
			tile := ui.RadioBase(c.Key(option.label), &a.prefs.Appearance, option.mode).
				Column().Grow(1).Basis(0).MinWidth(0).Gap(7).AlignItems(ui.Center).Radius(dsRadiusSM).Label(label)
			if tile.Changed() {
				a.status = ""
				if a.settings != nil {
					mygo.Theme.SetSource(mygo.ThemeSource(a.prefs.Appearance))
				}
				a.savePreferences()
			}
			selected := a.prefs.Appearance == option.mode
			border, textColor, weight := p.borderControl, p.textSecondary, 500
			switch {
			case selected:
				border, textColor, weight = p.accent, p.accent, 600
			case tile.Hovered():
				border, textColor = p.hairlineStrong, p.textPrimary
			}
			tile.Children(func() {
				const radius = 8
				preview := ui.Box(c).FillWidth().Height(72).Radius(radius).AccessHidden(true)
				if selected {
					preview.Shadow(0, 0, 0, 2, p.accentSoft)
				} else {
					preview.Shadow(0, 1, 2, 0, p.shadowContact)
				}
				preview.Draw(func(painter *ui.Painter, rect ui.Rect) {
					painter.Clip(rect, radius, func() {
						switch option.mode {
						case appearanceLight:
							drawAppearanceWindow(painter, rect, light)
						case appearanceDark:
							drawAppearanceWindow(painter, rect, dark)
						default:
							drawAppearanceWindow(painter, rect, light)
							half := rect.W / 2
							painter.Clip(ui.Rect{X: rect.X + half, Y: rect.Y, W: rect.W - half, H: rect.H}, 0, func() {
								drawAppearanceWindow(painter, rect, dark)
							})
							painter.Fill(ui.Rect{X: rect.X + half, Y: rect.Y, W: 1, H: rect.H}, dark.hairlineStrong, 0)
						}
					})
					painter.Stroke(rect, border, radius, 1.5)
				})
				ui.Text(c, label).FontSize(dsTypeControl).FontWeight(weight).TextColor(textColor).
					TextAlign(ui.Center).Wrap().AccessHidden(true)
			})
		}
	}).Row().AlignItems(ui.Start).AlignSelf(ui.Center).FillWidth().MaxWidth(appearancePreviewRowWidth).
		Gap(10).Padding(12, 0, 11).Label(localized("Appearance Mode"))
}

// Draw a small settings window without scaling or recoloring a captured bitmap.
func drawAppearanceWindow(painter *ui.Painter, rect ui.Rect, p dsPalette) {
	fill := func(x, y, w, h float32, color ui.Color, radius float32) {
		painter.Fill(ui.Rect{X: rect.X + x, Y: rect.Y + y, W: w, H: h}, color, radius)
	}
	const titleHeight = 11
	sidebar := rect.W * 0.30
	fill(0, 0, rect.W, rect.H, p.bgWindow, 0)
	fill(0, 0, rect.W, titleHeight, p.bgChrome, 0)
	fill(0, titleHeight, sidebar, rect.H-titleHeight, p.bgChrome, 0)
	fill(0, titleHeight-1, rect.W, 1, p.hairline, 0)
	fill(sidebar-1, titleHeight, 1, rect.H-titleHeight, p.hairline, 0)
	for i, color := range [...]ui.Color{ui.Hex("#ff5f57"), ui.Hex("#febc2e").Alpha(0.45), ui.Hex("#28c840").Alpha(0.45)} {
		fill(5+float32(i)*6, 4, 3.5, 3.5, color, 2)
	}

	line, faint := p.textPrimary.Alpha(0.21), p.textPrimary.Alpha(0.10)
	rowWidth := max(0, sidebar-8)
	fill(4, 16, rowWidth*0.8, 5.5, faint, 2)
	fill(4, 23, rowWidth, 1, p.hairline, 0)
	fill(4, 26, rowWidth, 7, p.accentSoft, 2.5)
	fill(7, 28, rowWidth*0.58, 3, p.accent, 1.5)
	fill(4, 36, rowWidth*0.8, 5.5, faint, 2)

	contentX := sidebar + 6
	cardWidth := max(0, rect.W-contentX-6)
	for _, card := range [...]ui.Rect{{Y: 16, H: 17}, {Y: 37, H: 14}} {
		box := ui.Rect{X: rect.X + contentX, Y: rect.Y + card.Y, W: cardWidth, H: card.H}
		painter.Fill(box, p.surfaceCard, 3.5)
		painter.Stroke(box, p.hairline, 3.5, 1)
	}
	lineWidth := max(0, cardWidth-27)
	fill(contentX+5, 20, lineWidth*0.68, 3, line, 1.5)
	fill(contentX+5, 25, lineWidth*0.44, 3, faint, 1.5)
	fill(contentX+5, 42.5, lineWidth*0.68, 3, line, 1.5)
	controlX := max(contentX+5, rect.W-23)
	fill(controlX, 21, 12, 7, p.accent, 4)
	fill(controlX+6, 22, 5, 5, p.accentText, 3)
	fill(controlX-5, 41, 17, 6, faint, 2)
}
