//go:build (darwin && !ios) || windows

package main

import (
	"math"
	"time"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo/ui"
)

const (
	previewPositionPickerRadius float32 = 7

	previewPositionStageTop    float32 = 9.5
	previewPositionStageLeft   float32 = 4
	previewPositionStageWidth  float32 = previewPositionPickerWidth - 8
	previewPositionStageHeight float32 = previewPositionPickerHeight - 18

	previewPositionSlotWidth  float32 = 55
	previewPositionSlotHeight float32 = 32
	previewPositionSlotRadius float32 = 3.5

	previewPositionGlideDuration = 320 * time.Millisecond
)

var previewPositionOrder = [...]previewPosition{
	previewPositionTopLeft,
	previewPositionTopRight,
	previewPositionBottomLeft,
	previewPositionBottomRight,
}

var previewPositionGlideEase = ui.CubicBezier(0.22, 1.04, 0.36, 1)

func previewPositionSlotOrigin(pos previewPosition) (x, y float32) {
	pos = pos.normalized()
	if !pos.isLeft() {
		x = previewPositionStageWidth - previewPositionSlotWidth
	}
	if !pos.isTop() {
		y = previewPositionStageHeight - previewPositionSlotHeight
	}
	return x, y
}

type miniDesktopPalette struct {
	screenBorder    ui.Color
	screenHighlight ui.Color
	screenShadow    ui.Color

	wpA     ui.Color
	wpB     ui.Color
	wpC     ui.Color
	wpGlow1 ui.Color
	wpGlow2 ui.Color
	wpGlow3 ui.Color
	wpWave1 ui.Color
	wpWave2 ui.Color
	wpWave3 ui.Color

	menubarBg     ui.Color
	menubarBorder ui.Color
	menubarInk    ui.Color

	dockBg     ui.Color
	dockBorder ui.Color
	dockShadow ui.Color

	slotBg          ui.Color
	slotBorder      ui.Color
	slotHoverBg     ui.Color
	slotHoverBorder ui.Color

	cardTop        ui.Color
	cardBottom     ui.Color
	cardBorder     ui.Color
	cardRing       ui.Color
	cardAccent     ui.Color
	cardShadow     ui.Color
	cardShadowLift ui.Color
	stageBg        ui.Color
	divider        ui.Color
	pillBg         ui.Color
	pillFg         ui.Color
	successBg      ui.Color
	successFg      ui.Color
	closeBg        ui.Color
	closeFg        ui.Color
	moreDot        ui.Color
}

func paletteForMiniDesktop(dark, highContrast, reduceTransparency bool) miniDesktopPalette {
	var p miniDesktopPalette
	if dark {
		p = miniDesktopPalette{
			screenBorder:    ui.RGBA(255, 255, 255, 0.16),
			screenHighlight: ui.RGBA(255, 255, 255, 0.12),
			screenShadow:    ui.RGBA(0, 0, 0, 0.45),

			wpA:     ui.Hex("#151824"),
			wpB:     ui.Hex("#1c2238"),
			wpC:     ui.Hex("#252946"),
			wpGlow1: ui.RGBA(129, 140, 248, 0.28),
			wpGlow2: ui.RGBA(167, 139, 250, 0.18),
			wpGlow3: ui.RGBA(56, 189, 248, 0.16),
			wpWave1: ui.RGBA(165, 180, 252, 0.14),
			wpWave2: ui.RGBA(99, 102, 241, 0.14),
			wpWave3: ui.RGBA(255, 255, 255, 0.05),

			menubarBg:     ui.RGBA(18, 20, 30, 0.58),
			menubarBorder: ui.RGBA(255, 255, 255, 0.08),
			menubarInk:    ui.RGBA(240, 243, 255, 0.60),

			dockBg:     ui.RGBA(34, 37, 52, 0.62),
			dockBorder: ui.RGBA(255, 255, 255, 0.16),
			dockShadow: ui.RGBA(0, 0, 0, 0.42),

			slotBg:          ui.RGBA(255, 255, 255, 0.07),
			slotBorder:      ui.RGBA(255, 255, 255, 0.36),
			slotHoverBg:     ui.RGBA(165, 180, 252, 0.20),
			slotHoverBorder: ui.RGBA(165, 180, 252, 0.82),

			cardTop:        ui.RGBA(46, 48, 57, 0.98),
			cardBottom:     ui.RGBA(34, 35, 43, 0.98),
			cardBorder:     ui.RGBA(255, 255, 255, 0.16),
			cardRing:       ui.RGBA(165, 180, 252, 0.44),
			cardAccent:     ui.Hex("#a5b4fc"),
			cardShadow:     ui.RGBA(0, 0, 0, 0.52),
			cardShadowLift: ui.RGBA(0, 0, 0, 0.66),
			stageBg:        ui.Hex("#16181f"),
			divider:        ui.RGBA(255, 255, 255, 0.09),
			pillBg:         ui.RGBA(255, 255, 255, 0.12),
			pillFg:         ui.RGBA(241, 245, 249, 0.52),
			successBg:      ui.RGBA(52, 211, 153, 0.20),
			successFg:      ui.Hex("#6ee7b7"),
			closeBg:        ui.RGBA(28, 30, 39, 0.92),
			closeFg:        ui.Hex("#cbd5e1"),
			moreDot:        ui.RGBA(165, 168, 182, 0.48),
		}
		if reduceTransparency {
			p.menubarBg = ui.Hex("#161823")
			p.dockBg = ui.Hex("#242838")
		}
		if highContrast {
			p.screenBorder = ui.RGBA(255, 255, 255, 0.38)
			p.slotBorder = ui.RGBA(255, 255, 255, 0.62)
			p.cardRing = ui.Hex("#c7d2fe")
		}
		return p
	}

	p = miniDesktopPalette{
		screenBorder:    ui.RGBA(17, 17, 24, 0.14),
		screenHighlight: ui.RGBA(255, 255, 255, 0.65),
		screenShadow:    ui.RGBA(21, 38, 80, 0.14),

		wpA:     ui.Hex("#e8eef9"),
		wpB:     ui.Hex("#d0dcf3"),
		wpC:     ui.Hex("#c0cae9"),
		wpGlow1: ui.RGBA(122, 134, 226, 0.36),
		wpGlow2: ui.RGBA(235, 198, 214, 0.44),
		wpGlow3: ui.RGBA(139, 186, 238, 0.38),
		wpWave1: ui.RGBA(255, 255, 255, 0.38),
		wpWave2: ui.RGBA(114, 126, 218, 0.16),
		wpWave3: ui.RGBA(81, 69, 205, 0.10),

		menubarBg:     ui.RGBA(255, 255, 255, 0.58),
		menubarBorder: ui.RGBA(17, 17, 24, 0.06),
		menubarInk:    ui.RGBA(22, 24, 38, 0.58),

		dockBg:     ui.RGBA(255, 255, 255, 0.56),
		dockBorder: ui.RGBA(255, 255, 255, 0.72),
		dockShadow: ui.RGBA(17, 24, 48, 0.14),

		slotBg:          ui.RGBA(255, 255, 255, 0.14),
		slotBorder:      ui.RGBA(255, 255, 255, 0.78),
		slotHoverBg:     ui.RGBA(255, 255, 255, 0.46),
		slotHoverBorder: ui.RGBA(81, 69, 205, 0.78),

		cardTop:        ui.RGBA(255, 255, 255, 0.98),
		cardBottom:     ui.RGBA(247, 248, 252, 0.98),
		cardBorder:     ui.RGBA(15, 23, 42, 0.13),
		cardRing:       ui.RGBA(81, 69, 205, 0.34),
		cardAccent:     ui.Hex("#5145cd"),
		cardShadow:     ui.RGBA(15, 23, 42, 0.22),
		cardShadowLift: ui.RGBA(15, 23, 42, 0.30),
		stageBg:        ui.Hex("#e5e9f1"),
		divider:        ui.RGBA(15, 23, 42, 0.08),
		pillBg:         ui.RGBA(15, 23, 42, 0.08),
		pillFg:         ui.RGBA(22, 22, 27, 0.46),
		successBg:      ui.RGBA(15, 109, 57, 0.14),
		successFg:      ui.Hex("#0f6d39"),
		closeBg:        ui.RGBA(255, 255, 255, 0.92),
		closeFg:        ui.Hex("#64748b"),
		moreDot:        ui.RGBA(86, 88, 102, 0.45),
	}
	if reduceTransparency {
		p.menubarBg = ui.Hex("#f4f6fb")
		p.dockBg = ui.Hex("#eef2fa")
	}
	if highContrast {
		p.screenBorder = ui.RGBA(17, 17, 24, 0.34)
		p.slotBorder = ui.RGBA(255, 255, 255, 0.94)
		p.cardRing = ui.Hex("#3e32b5")
	}
	return p
}

func (a *snipTick) previewPositionSettingsRow(c *ui.Context) {
	p := snipTickPalette(c)
	current := a.prefs.PreviewPosition.normalized()
	title := localized("Preview Position")
	cornerLabel := localized(current.labelKey())

	row := ui.Row(c).Padding(10, 0).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween)
	row.Children(func() {
		drawSettingsIcon(c, row, title, kubai.Accent("#13A7C1").PictureInPicture, 20, 26)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(dsTypeLabel).FontWeight(500).TextColor(p.textPrimary).Wrap()
			ui.Text(c, cornerLabel).FontSize(12).TextColor(p.textSecondary).SingleLine()
		})
		a.previewPositionPicker(c, title, current)
	})
}

func (a *snipTick) previewPositionPicker(c *ui.Context, groupLabel string, current previewPosition) {
	prefs := c.Preferences()
	dp := paletteForMiniDesktop(c.Theme().Dark, prefs.HighContrast, prefs.ReduceTransparency)

	desktop := ui.Box(c.Key("preview-position-desktop")).
		Size(previewPositionPickerWidth, previewPositionPickerHeight).
		Shrink(0).
		Radius(previewPositionPickerRadius).
		Shadow(0, 1, 5, 0, dp.screenShadow)

	targetX, targetY := previewPositionSlotOrigin(current)
	glide := ui.Animation{Duration: previewPositionGlideDuration, Ease: previewPositionGlideEase}
	cardX := desktop.AnimateTo("preview-card-x", targetX, glide)
	cardY := desktop.AnimateTo("preview-card-y", targetY, glide)
	moving := !prefs.ReduceMotion && (math.Abs(float64(cardX-targetX)) > 0.4 || math.Abs(float64(cardY-targetY)) > 0.4)
	liftTarget := float32(0)
	if moving {
		// An accessibility press can change the selection without a display-link tick.
		c.After(time.Second / 60)
		liftTarget = 1
	}
	lift := desktop.AnimateTo("preview-card-lift", liftTarget, ui.Animation{Duration: 160 * time.Millisecond, Ease: dsEaseOut})
	if prefs.ReduceMotion {
		cardX, cardY, lift = targetX, targetY, 0
	}

	desktop.Draw(func(painter *ui.Painter, rect ui.Rect) {
		drawMiniDesktopBackground(painter, rect, dp)
	})

	desktop.Children(func() {
		selected := current
		stage := ui.RadioGroup(c, func() {
			for _, corner := range previewPositionOrder {
				sx, sy := previewPositionSlotOrigin(corner)
				isSelected := corner == current
				label := localized(corner.labelKey())

				slot := ui.RadioBase(c.Key(corner), &selected, corner).
					Absolute().
					Left(sx).
					Top(sy).
					Size(previewPositionSlotWidth, previewPositionSlotHeight).
					Radius(previewPositionSlotRadius).
					Label(label)
				if !isSelected {
					slot.Cursor(ui.CursorPointer)
				}
				if slot.Changed() {
					a.setPreviewPosition(selected)
					if !prefs.ReduceMotion && a.settings != nil {
						// Ensure the final frame is painted even when the window loses focus.
						time.AfterFunc(previewPositionGlideDuration+time.Second/30, a.settings.Invalidate)
					}
				}

				hovered := slot.Hovered()
				slot.Draw(func(painter *ui.Painter, rect ui.Rect) {
					if isSelected {
						return
					}
					if hovered {
						painter.Fill(rect, dp.slotHoverBg, previewPositionSlotRadius)
						painter.Stroke(rect, dp.slotHoverBorder, previewPositionSlotRadius, 1)
					} else {
						painter.Fill(rect, dp.slotBg, previewPositionSlotRadius)
						painter.StrokeDashed(rect, dp.slotBorder, previewPositionSlotRadius, 1)
					}
				})
			}
		})
		stage.Absolute().
			Top(previewPositionStageTop).
			Left(previewPositionStageLeft).
			Size(previewPositionStageWidth, previewPositionStageHeight).
			Label(groupLabel)

		// Floating miniature SnipTick preview card glides over the 4 corner slots.
		ui.Box(c.Key("preview-position-card")).
			Absolute().
			Top(previewPositionStageTop+cardY).
			Left(previewPositionStageLeft+cardX).
			Size(previewPositionSlotWidth, previewPositionSlotHeight).
			IgnoreInput(true).
			AccessHidden(true).
			Draw(func(painter *ui.Painter, rect ui.Rect) {
				drawMiniPreviewCard(painter, rect, dp, lift)
			})
	})
}

func drawMiniDesktopBackground(painter *ui.Painter, rect ui.Rect, p miniDesktopPalette) {
	painter.Clip(rect, previewPositionPickerRadius, func() {
		// Base diagonal wallpaper gradient.
		painter.FillGradient(rect, ui.LinearGradient{
			Angle: 140,
			Stops: []ui.GradientStop{
				{Color: p.wpA, At: 0},
				{Color: p.wpB, At: 0.52},
				{Color: p.wpC, At: 1},
			},
		}, 0)

		// Ambient color orbs matching the compact HTML wallpaper.
		painter.FillRadialGradient(rect, ui.RadialGradient{
			Center: ui.Point{X: 0.76, Y: 0.22},
			Radius: rect.W * 0.58,
			Stops:  []ui.GradientStop{{Color: p.wpGlow1, At: 0}, {Color: ui.Transparent, At: 1}},
		}, 0)
		painter.FillRadialGradient(rect, ui.RadialGradient{
			Center: ui.Point{X: 0.22, Y: 0.84},
			Radius: rect.W * 0.62,
			Stops:  []ui.GradientStop{{Color: p.wpGlow2, At: 0}, {Color: ui.Transparent, At: 1}},
		}, 0)
		painter.FillRadialGradient(rect, ui.RadialGradient{
			Center: ui.Point{X: 0.46, Y: 0.48},
			Radius: rect.W * 0.52,
			Stops:  []ui.GradientStop{{Color: p.wpGlow3, At: 0}, {Color: ui.Transparent, At: 1}},
		}, 0)

		// Layered silk waves scaled from the 320x200 artwork to rect.
		sx, sy := rect.W/320, rect.H/200
		pt := func(x, y float32) (float32, float32) {
			return rect.X + x*sx, rect.Y + y*sy
		}

		var wave2 ui.Path
		x0, y0 := pt(-20, 132)
		wave2.MoveTo(x0, y0)
		c1x, c1y := pt(58, 94)
		c2x, c2y := pt(134, 156)
		ex, ey := pt(224, 108)
		wave2.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		c1x, c1y = pt(268, 84)
		c2x, c2y = pt(304, 94)
		ex, ey = pt(340, 78)
		wave2.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		lx, ly := pt(340, 210)
		wave2.LineTo(lx, ly)
		lx, ly = pt(-20, 210)
		wave2.LineTo(lx, ly)
		wave2.Close()
		painter.FillPath(&wave2, p.wpWave2)

		var wave1 ui.Path
		x0, y0 = pt(-20, 156)
		wave1.MoveTo(x0, y0)
		c1x, c1y = pt(72, 118)
		c2x, c2y = pt(162, 178)
		ex, ey = pt(256, 132)
		wave1.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		c1x, c1y = pt(292, 114)
		c2x, c2y = pt(318, 118)
		ex, ey = pt(340, 112)
		wave1.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		lx, ly = pt(340, 210)
		wave1.LineTo(lx, ly)
		lx, ly = pt(-20, 210)
		wave1.LineTo(lx, ly)
		wave1.Close()
		painter.FillPath(&wave1, p.wpWave1)

		var wave3 ui.Path
		x0, y0 = pt(-10, 72)
		wave3.MoveTo(x0, y0)
		c1x, c1y = pt(80, 42)
		c2x, c2y = pt(168, 96)
		ex, ey = pt(258, 58)
		wave3.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		c1x, c1y = pt(292, 44)
		c2x, c2y = pt(314, 48)
		ex, ey = pt(336, 40)
		wave3.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		lx, ly = pt(336, 0)
		wave3.LineTo(lx, ly)
		lx, ly = pt(-10, 0)
		wave3.LineTo(lx, ly)
		wave3.Close()
		painter.FillPath(&wave3, p.wpWave3)

		// Top macOS Menu Bar.
		const barH = float32(6.5)
		barRect := ui.Rect{X: rect.X, Y: rect.Y, W: rect.W, H: barH}
		painter.Fill(barRect, p.menubarBg, 0)
		painter.Fill(ui.Rect{X: rect.X, Y: rect.Y + barH - 0.5, W: rect.W, H: 0.5}, p.menubarBorder, 0)

		barMidY := rect.Y + barH/2
		var appleDot ui.Path
		appleDot.Circle(rect.X+4.8, barMidY, 1.2)
		painter.FillPath(&appleDot, p.menubarInk)
		painter.Fill(ui.Rect{X: rect.X + 8.5, Y: barMidY - 0.7, W: 8, H: 1.4}, p.menubarInk.Alpha(0.9), 0.7)
		painter.Fill(ui.Rect{X: rect.X + 19, Y: barMidY - 0.7, W: 5.5, H: 1.4}, p.menubarInk.Alpha(0.62), 0.7)
		painter.Fill(ui.Rect{X: rect.X + 27, Y: barMidY - 0.7, W: 4.5, H: 1.4}, p.menubarInk.Alpha(0.62), 0.7)

		var statusDot1, statusDot2 ui.Path
		statusDot1.Circle(rect.X+rect.W-17.5, barMidY, 0.85)
		statusDot2.Circle(rect.X+rect.W-13.5, barMidY, 0.85)
		painter.FillPath(&statusDot1, p.menubarInk.Alpha(0.65))
		painter.FillPath(&statusDot2, p.menubarInk.Alpha(0.65))
		painter.Fill(ui.Rect{X: rect.X + rect.W - 10.5, Y: barMidY - 0.7, W: 7, H: 1.4}, p.menubarInk.Alpha(0.82), 0.7)

		// Bottom macOS Dock.
		const (
			dockW     = float32(27)
			dockH     = float32(5)
			dockRad   = float32(2.5)
			dockInset = float32(2)
		)
		dockRect := ui.Rect{
			X: rect.X + (rect.W-dockW)/2,
			Y: rect.Y + rect.H - dockH - dockInset,
			W: dockW,
			H: dockH,
		}
		painter.Shadow(dockRect, dockRad, 0, 0.8, 2.5, 0, p.dockShadow)
		painter.Fill(dockRect, p.dockBg, dockRad)
		painter.Stroke(dockRect, p.dockBorder, dockRad, 0.5)

		dockColors := [...]ui.Color{
			ui.Hex("#5b8def").Alpha(0.88),
			ui.Hex("#7c6cf0").Alpha(0.88),
			ui.Hex("#3ec58a").Alpha(0.88),
			ui.Hex("#f59e4c").Alpha(0.88),
			ui.Hex("#ec6d8e").Alpha(0.88),
		}
		const iconSize = float32(2.6)
		const iconGap = float32(1.8)
		totalIconsW := float32(len(dockColors))*iconSize + float32(len(dockColors)-1)*iconGap
		iconX := dockRect.X + (dockRect.W-totalIconsW)/2
		iconY := dockRect.Y + (dockRect.H-iconSize)/2
		for i, col := range dockColors {
			painter.Fill(ui.Rect{X: iconX + float32(i)*(iconSize+iconGap), Y: iconY, W: iconSize, H: iconSize}, col, 0.8)
		}
	})

	// Outer bezel + subtle inner top highlight.
	painter.Stroke(ui.Rect{X: rect.X + 0.5, Y: rect.Y + 0.5, W: rect.W - 1, H: rect.H - 1}, p.screenHighlight, previewPositionPickerRadius-0.5, 0.5)
	painter.Stroke(rect, p.screenBorder, previewPositionPickerRadius, 1)
}

func drawMiniPreviewCard(painter *ui.Painter, rect ui.Rect, p miniDesktopPalette, lift float32) {
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	scale := 1 + 0.045*lift

	draw := func() {
		const cardRadius = previewPositionSlotRadius
		shadowColor := p.cardShadow.Mix(p.cardShadowLift, lift)
		painter.Shadow(rect, cardRadius, 0, 2+2*lift, 6+4*lift, -1, shadowColor)

		ringColor := p.cardRing.Mix(p.cardAccent, lift*0.8)
		ringWidth := float32(0.8) + 0.4*lift
		ringRect := ui.Rect{X: rect.X - 0.5, Y: rect.Y - 0.5, W: rect.W + 1, H: rect.H + 1}
		painter.Stroke(ringRect, ringColor, cardRadius+0.5, ringWidth)

		painter.Clip(rect, cardRadius, func() {
			painter.FillGradient(rect, ui.LinearGradient{
				Angle: 180,
				From:  p.cardTop,
				To:    p.cardBottom,
			}, 0)

			// Miniature screenshot stage.
			const (
				padX     = float32(1.5)
				padTop   = float32(1.5)
				toolbarH = float32(7.5)
			)
			stageRect := ui.Rect{
				X: rect.X + padX,
				Y: rect.Y + padTop,
				W: rect.W - 2*padX,
				H: rect.H - padTop - toolbarH - 1.5,
			}
			painter.Fill(stageRect, p.stageBg, 2.2)

			// Crisp captured mini window inside the stage.
			shotRect := ui.Rect{
				X: stageRect.X + 1.2,
				Y: stageRect.Y + 1.2,
				W: stageRect.W - 2.4,
				H: stageRect.H - 2.4,
			}
			painter.Clip(shotRect, 1.5, func() {
				painter.FillGradient(shotRect, ui.LinearGradient{
					Angle: 180,
					From:  ui.Hex("#fafbff"),
					To:    ui.Hex("#f2f4fa"),
				}, 0)

				// Captured window title bar & traffic lights.
				topBarH := shotRect.H * 0.21
				painter.Fill(ui.Rect{X: shotRect.X, Y: shotRect.Y, W: shotRect.W, H: topBarH}, ui.Hex("#eef1f8"), 0)
				painter.Fill(ui.Rect{X: shotRect.X, Y: shotRect.Y + topBarH, W: shotRect.W, H: 0.4}, ui.Hex("#e2e6f0"), 0)
				dotY := shotRect.Y + topBarH/2
				for i, col := range [...]ui.Color{ui.Hex("#ff5f57"), ui.Hex("#febc2e"), ui.Hex("#28c840")} {
					var dot ui.Path
					dot.Circle(shotRect.X+2.6+float32(i)*2.2, dotY, 0.7)
					painter.FillPath(&dot, col)
				}
				painter.Fill(ui.Rect{
					X: shotRect.X + shotRect.W*0.38,
					Y: dotY - 0.55,
					W: shotRect.W * 0.25,
					H: 1.1,
				}, ui.Hex("#cbd3e6"), 0.55)

				// Left scenic thumbnail inside the captured screenshot.
				photoRect := ui.Rect{
					X: shotRect.X + 2.6,
					Y: shotRect.Y + topBarH + 1.6,
					W: shotRect.W * 0.37,
					H: shotRect.H - topBarH - 3.2,
				}
				painter.Clip(photoRect, 1.4, func() {
					painter.FillGradient(photoRect, ui.LinearGradient{
						Angle: 135,
						Stops: []ui.GradientStop{
							{Color: ui.Hex("#e0e7ff"), At: 0},
							{Color: ui.Hex("#c7d2fe"), At: 0.55},
							{Color: ui.Hex("#a5b4fc"), At: 1},
						},
					}, 0)
					var sun ui.Path
					sun.Circle(photoRect.X+photoRect.W*0.74, photoRect.Y+photoRect.H*0.30, 1.5)
					painter.FillPath(&sun, ui.Hex("#fef3c7").Alpha(0.95))

					var mtn1 ui.Path
					mtn1.MoveTo(photoRect.X, photoRect.Y+photoRect.H*0.80)
					mtn1.LineTo(photoRect.X+photoRect.W*0.31, photoRect.Y+photoRect.H*0.43)
					mtn1.LineTo(photoRect.X+photoRect.W*0.55, photoRect.Y+photoRect.H*0.70)
					mtn1.LineTo(photoRect.X+photoRect.W*0.71, photoRect.Y+photoRect.H*0.50)
					mtn1.LineTo(photoRect.X+photoRect.W, photoRect.Y+photoRect.H*0.83)
					mtn1.LineTo(photoRect.X+photoRect.W, photoRect.Y+photoRect.H)
					mtn1.LineTo(photoRect.X, photoRect.Y+photoRect.H)
					mtn1.Close()
					painter.FillPath(&mtn1, ui.Hex("#6366f1").Alpha(0.58))

					var mtn2 ui.Path
					mtn2.MoveTo(photoRect.X+photoRect.W*0.24, photoRect.Y+photoRect.H)
					mtn2.LineTo(photoRect.X+photoRect.W*0.57, photoRect.Y+photoRect.H*0.57)
					mtn2.LineTo(photoRect.X+photoRect.W, photoRect.Y+photoRect.H)
					mtn2.Close()
					painter.FillPath(&mtn2, ui.Hex("#4338ca").Alpha(0.46))
				})
				painter.Stroke(photoRect, ui.RGBA(81, 69, 205, 0.18), 1.4, 0.4)

				// Right UI skeleton & indigo SnipTick annotation highlight.
				rightX := photoRect.X + photoRect.W + 2.5
				rightW := max(0, shotRect.X+shotRect.W-rightX-2.5)
				painter.Fill(ui.Rect{X: rightX, Y: photoRect.Y + 0.5, W: rightW * 0.58, H: 1.4}, ui.Hex("#3b3f54").Alpha(0.72), 0.7)
				painter.Fill(ui.Rect{X: rightX, Y: photoRect.Y + 3.0, W: rightW * 0.94, H: 1.0}, ui.Hex("#94a3b8").Alpha(0.55), 0.5)
				painter.Fill(ui.Rect{X: rightX, Y: photoRect.Y + 5.1, W: rightW * 0.78, H: 1.0}, ui.Hex("#94a3b8").Alpha(0.42), 0.5)

				highlightRect := ui.Rect{
					X: rightX,
					Y: photoRect.Y + photoRect.H - 4.8,
					W: rightW,
					H: 4.6,
				}
				painter.Fill(highlightRect, ui.RGBA(81, 69, 205, 0.08), 1.2)
				painter.Stroke(highlightRect, ui.Hex("#5145cd"), 1.2, 0.6)
				painter.Fill(ui.Rect{X: highlightRect.X + 1.8, Y: highlightRect.Y + 1.8, W: highlightRect.W * 0.34, H: 1.0}, ui.Hex("#5145cd").Alpha(0.82), 0.5)
				painter.Fill(ui.Rect{X: highlightRect.X + highlightRect.W - 6.8, Y: highlightRect.Y + 1.3, W: 5.0, H: 2.0}, ui.Hex("#5145cd").Alpha(0.24), 1.0)
			})

			// Miniature close badge at top-right of stage.
			closeCenterX := stageRect.X + stageRect.W - 3.6
			closeCenterY := stageRect.Y + 3.6
			var closeCircle ui.Path
			closeCircle.Circle(closeCenterX, closeCenterY, 2.2)
			painter.FillPath(&closeCircle, p.closeBg)
			cross := new(ui.Path).MoveTo(closeCenterX-0.9, closeCenterY-0.9).LineTo(closeCenterX+0.9, closeCenterY+0.9).
				MoveTo(closeCenterX+0.9, closeCenterY-0.9).LineTo(closeCenterX-0.9, closeCenterY+0.9)
			painter.StrokePath(cross, 0.65, p.closeFg)

			// Miniature action toolbar at bottom of card.
			toolbarY := rect.Y + rect.H - toolbarH
			painter.Fill(ui.Rect{X: rect.X, Y: toolbarY, W: rect.W, H: 0.5}, p.divider, 0)

			btnH := float32(4.4)
			btnY := toolbarY + (toolbarH-btnH)/2 + 0.2
			copiedBtn := ui.Rect{X: rect.X + 2.5, Y: btnY, W: 14, H: btnH}
			painter.Fill(copiedBtn, p.successBg, 1.3)
			painter.Fill(ui.Rect{X: copiedBtn.X + 2.2, Y: copiedBtn.Y + 1.7, W: 9.2, H: 1.0}, p.successFg.Alpha(0.85), 0.5)

			saveBtn := ui.Rect{X: copiedBtn.X + copiedBtn.W + 1.8, Y: btnY, W: 10.5, H: btnH}
			painter.Fill(saveBtn, p.pillBg, 1.3)
			painter.Fill(ui.Rect{X: saveBtn.X + 2.2, Y: saveBtn.Y + 1.7, W: 6.1, H: 1.0}, p.pillFg.Alpha(0.85), 0.5)

			moreY := toolbarY + toolbarH/2 + 0.2
			for i := range 3 {
				var dot ui.Path
				dot.Circle(rect.X+rect.W-7.5+float32(i)*2.1, moreY, 0.6)
				painter.FillPath(&dot, p.moreDot)
			}
		})

		painter.Stroke(rect, p.cardBorder, cardRadius, 0.75)
	}

	if lift > 0.001 {
		painter.Transform(ui.Scaling(scale, scale), cx, cy, draw)
	} else {
		draw()
	}
}
