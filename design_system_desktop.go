//go:build (darwin && !ios) || windows

package main

import (
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	dsTypeLabel       float32 = 13
	dsTypeFormLabel   float32 = 12.5
	dsTypeControl     float32 = 12.5
	dsTypeInput       float32 = 12.5
	dsTypeInputMono   float32 = 12
	dsTypePlaceholder float32 = 12
	dsTypeMeta        float32 = 11.5
	dsTypeSection     float32 = 11.5
	dsTypeBadge       float32 = 11
	dsTypeCaption     float32 = 11

	dsRadiusXS      float32 = 5
	dsRadiusSM      float32 = 7
	dsRadiusMD      float32 = 10
	dsRadiusPopover float32 = 11
	dsRadiusLG      float32 = 14
	dsRadiusPill    float32 = 999

	dsControlHeight        float32 = 28
	dsCompactControlHeight float32 = 26
	dsSelectMinWidth       float32 = 132
	dsPopoverItemGap       float32 = 10
	dsPopoverItemIconSize  float32 = 12
	dsMetaTagHeight        float32 = 20
	dsStatusPillHeight     float32 = 22
	dsAppRowMinHeight      float32 = 58
	dsRailActionMinWidth   float32 = 96

	dsDurMicro        = motionReducedMS * time.Millisecond
	dsDurSelectClose  = motionPanelCloseMS * time.Millisecond
	dsDurFast         = 130 * time.Millisecond
	dsDurSelectOpen   = motionPanelOpenMS * time.Millisecond
	dsDurBase         = 160 * time.Millisecond
	dsDurDisclosure   = 360 * time.Millisecond
	dsDurPanelExit    = motionToolbarExitMS * time.Millisecond
	dsDurPanelEnter   = 220 * time.Millisecond
	dsDurToast        = motionToastHoldMS * time.Millisecond
	dsDurHoldCopy     = 960 * time.Millisecond
	dsDurHoldAutoCopy = 1800 * time.Millisecond
	dsDurFadeCopy     = 240 * time.Millisecond
)

var (
	dsEaseOut = ui.CubicBezier(0.2, 0.85, 0.3, 1)

	dsIconChevron = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M4.2 6.2 8 10l3.8-3.8" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	))
	dsIconMore = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><circle cx="4" cy="8" r="1.2" fill="currentColor"/><circle cx="8" cy="8" r="1.2" fill="currentColor"/><circle cx="12" cy="8" r="1.2" fill="currentColor"/></svg>`,
	))
)

type dsTone uint8

const (
	dsToneNeutral dsTone = iota
	dsToneAccent
	dsToneSuccess
	dsToneWarning
	dsToneDanger
)

type dsPalette struct {
	dark bool

	accent        ui.Color
	accentHover   ui.Color
	accentPressed ui.Color
	accentSoft    ui.Color
	accentBorder  ui.Color
	accentText    ui.Color

	bgWindow              ui.Color
	bgChrome              ui.Color
	surfaceCard           ui.Color
	surfaceRecessed       ui.Color
	surfaceControl        ui.Color
	surfaceControlHover   ui.Color
	surfaceControlPressed ui.Color
	surfacePopover        ui.Color
	surfaceMeta           ui.Color

	hairline       ui.Color
	hairlineStrong ui.Color
	borderControl  ui.Color

	textPrimary     ui.Color
	textSecondary   ui.Color
	textTertiary    ui.Color
	textPlaceholder ui.Color

	success       ui.Color
	successSoft   ui.Color
	successBorder ui.Color
	warning       ui.Color
	warningSoft   ui.Color
	warningBorder ui.Color
	danger        ui.Color
	dangerSoft    ui.Color
	dangerBorder  ui.Color

	focus         ui.Color
	shadowContact ui.Color
	shadowPopover ui.Color
}

func snipTickAccentHex(dark bool) ui.Color {
	accent := uint32(snipTickAccentLight)
	if dark {
		accent = snipTickAccentDark
	}
	return ui.RGB(uint8(accent>>16), uint8(accent>>8), uint8(accent))
}

func snipTickPaletteFor(dark, highContrast, reduceTransparency bool) dsPalette {
	var p dsPalette
	if dark {
		p = dsPalette{
			dark:                  true,
			accent:                snipTickAccentHex(true),
			accentHover:           ui.Hex("#bac6fd"),
			accentPressed:         ui.Hex("#c7d2fe"),
			accentSoft:            ui.RGBA(165, 180, 252, 0.15),
			accentBorder:          ui.RGBA(165, 180, 252, 0.38),
			accentText:            ui.Hex("#161622"),
			bgWindow:              ui.Hex("#1c1c20"),
			bgChrome:              ui.Hex("#232329"),
			surfaceCard:           ui.Hex("#27272e"),
			surfaceRecessed:       ui.Hex("#202026"),
			surfaceControl:        ui.Hex("#31313a"),
			surfaceControlHover:   ui.Hex("#3a3a45"),
			surfaceControlPressed: ui.Hex("#434350"),
			surfacePopover:        ui.RGBA(38, 39, 47, 0.97),
			surfaceMeta:           ui.RGBA(255, 255, 255, 0.08),
			hairline:              ui.RGBA(255, 255, 255, 0.09),
			hairlineStrong:        ui.RGBA(255, 255, 255, 0.14),
			borderControl:         ui.RGBA(255, 255, 255, 0.16),
			textPrimary:           ui.Hex("#f3f4f8"),
			textSecondary:         ui.Hex("#a5a8b6"),
			textTertiary:          ui.Hex("#a8acbd"),
			textPlaceholder:       ui.Hex("#a0a4b6"),
			success:               ui.Hex("#4ade80"),
			successSoft:           ui.RGBA(74, 222, 128, 0.14),
			successBorder:         ui.RGBA(74, 222, 128, 0.30),
			warning:               ui.Hex("#fbbf24"),
			warningSoft:           ui.RGBA(251, 191, 36, 0.15),
			warningBorder:         ui.RGBA(251, 191, 36, 0.34),
			danger:                ui.Hex("#ff9a9a"),
			dangerSoft:            ui.RGBA(248, 113, 113, 0.15),
			dangerBorder:          ui.RGBA(248, 113, 113, 0.34),
			focus:                 ui.Hex("#a5b4fc"),
			shadowContact:         ui.RGBA(0, 0, 0, 0.38),
			shadowPopover:         ui.RGBA(0, 0, 0, 0.55),
		}
		if reduceTransparency {
			p.surfacePopover = ui.Hex("#26272f")
		}
		if highContrast {
			p.accent = ui.Hex("#c7d2fe")
			p.focus = ui.Hex("#c7d2fe")
			p.surfacePopover = ui.Hex("#26272f")
			p.hairline = ui.RGBA(255, 255, 255, 0.28)
			p.hairlineStrong = ui.RGBA(255, 255, 255, 0.38)
			p.borderControl = ui.RGBA(255, 255, 255, 0.44)
			p.textPrimary = ui.Hex("#ffffff")
			p.textSecondary = ui.Hex("#d4d7e3")
			p.textTertiary = ui.Hex("#adb0c0")
			p.textPlaceholder = ui.Hex("#a4a7b8")
		}
		return p
	}

	p = dsPalette{
		dark:                  false,
		accent:                snipTickAccentHex(false),
		accentHover:           ui.Hex("#4338b8"),
		accentPressed:         ui.Hex("#372ca0"),
		accentSoft:            ui.RGBA(81, 69, 205, 0.10),
		accentBorder:          ui.RGBA(81, 69, 205, 0.32),
		accentText:            ui.Hex("#ffffff"),
		bgWindow:              ui.Hex("#f5f5f7"),
		bgChrome:              ui.Hex("#ececef"),
		surfaceCard:           ui.Hex("#ffffff"),
		surfaceRecessed:       ui.Hex("#f6f6f9"),
		surfaceControl:        ui.Hex("#ffffff"),
		surfaceControlHover:   ui.Hex("#f3f3f7"),
		surfaceControlPressed: ui.Hex("#e9e9ef"),
		surfacePopover:        ui.RGBA(255, 255, 255, 0.97),
		surfaceMeta:           ui.RGBA(22, 22, 27, 0.055),
		hairline:              ui.RGBA(17, 17, 24, 0.085),
		hairlineStrong:        ui.RGBA(17, 17, 24, 0.13),
		borderControl:         ui.RGBA(17, 17, 24, 0.155),
		textPrimary:           ui.Hex("#16161b"),
		textSecondary:         ui.Hex("#565866"),
		textTertiary:          ui.Hex("#656877"),
		textPlaceholder:       ui.Hex("#656877"),
		success:               ui.Hex("#0f6d39"),
		successSoft:           ui.RGBA(22, 138, 74, 0.11),
		successBorder:         ui.RGBA(22, 138, 74, 0.24),
		warning:               ui.Hex("#8a4d00"),
		warningSoft:           ui.RGBA(196, 114, 0, 0.12),
		warningBorder:         ui.RGBA(196, 114, 0, 0.30),
		danger:                ui.Hex("#b11e2d"),
		dangerSoft:            ui.RGBA(209, 44, 56, 0.10),
		dangerBorder:          ui.RGBA(209, 44, 56, 0.28),
		focus:                 ui.Hex("#5145cd"),
		shadowContact:         ui.RGBA(17, 17, 24, 0.08),
		shadowPopover:         ui.RGBA(17, 17, 24, 0.18),
	}
	if reduceTransparency {
		p.surfacePopover = ui.Hex("#ffffff")
	}
	if highContrast {
		p.accent = ui.Hex("#3e32b5")
		p.focus = ui.Hex("#3e32b5")
		p.surfacePopover = ui.Hex("#ffffff")
		p.hairline = ui.RGBA(17, 17, 24, 0.24)
		p.hairlineStrong = ui.RGBA(17, 17, 24, 0.34)
		p.borderControl = ui.RGBA(17, 17, 24, 0.40)
		p.textPrimary = ui.Hex("#000000")
		p.textSecondary = ui.Hex("#30313a")
		p.textTertiary = ui.Hex("#4e505e")
		p.textPlaceholder = ui.Hex("#555766")
	}
	return p
}

func snipTickPalette(c *ui.Context) dsPalette {
	prefs := c.Preferences()
	return snipTickPaletteFor(c.Theme().Dark, prefs.HighContrast, prefs.ReduceTransparency)
}

func (p dsPalette) toneColors(tone dsTone) (fg, bg, border ui.Color) {
	switch tone {
	case dsToneAccent:
		return p.accent, p.accentSoft, p.accentBorder
	case dsToneSuccess:
		return p.success, p.successSoft, p.successBorder
	case dsToneWarning:
		return p.warning, p.warningSoft, p.warningBorder
	case dsToneDanger:
		return p.danger, p.dangerSoft, p.dangerBorder
	default:
		return p.textSecondary, p.surfaceMeta, p.hairline
	}
}

func applySnipTickTheme(c *ui.Context) *ui.Theme {
	p := snipTickPalette(c)
	t := *c.Theme()
	if desktopFont != "" {
		t.Font = desktopFont
	}
	t.Accent = p.accent
	t.AccentHover = p.accentHover
	t.AccentPressed = p.accentPressed
	t.AccentText = p.accentText
	t.Background = p.bgWindow
	t.Surface = p.surfaceControl
	t.SurfaceHover = p.surfaceControlHover
	t.SurfacePressed = p.surfaceControlPressed
	t.Border = p.borderControl
	t.Text = p.textPrimary
	t.TextMuted = p.textSecondary
	t.Success = p.success
	t.Warning = p.warning
	t.Danger = p.danger
	t.Focus = p.focus
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Radius = dsRadiusSM
	if p.dark {
		t.Selection = p.accent.Alpha(0.38)
	} else {
		t.Selection = p.accent.Alpha(0.24)
	}
	c.SetTheme(&t)
	return &t
}

func dsColorTransition(dur time.Duration) ui.ElementTransition {
	return ui.ElementTransition{Duration: dur, Ease: dsEaseOut, Colors: true}
}

func dsPopoverTransition(reduceMotion bool) ui.ElementTransition {
	if reduceMotion {
		return ui.ElementTransition{
			Duration:     dsDurMicro,
			Ease:         ui.Linear,
			ExitDuration: dsDurMicro,
			ExitEase:     ui.Linear,
			Enter:        &ui.Motion{Opacity: 0},
			Exit:         &ui.Motion{Opacity: 0},
		}
	}
	return ui.ElementTransition{
		Duration:     dsDurSelectOpen,
		Ease:         dsPanelSpring,
		ExitDuration: dsDurSelectClose,
		ExitEase:     dsPanelClose,
		Enter:        &ui.Motion{Y: -motionPanelTravel, Scale: motionPanelScale, Opacity: 0, Flip: true},
		Exit:         &ui.Motion{Y: -motionPanelExitTravel, Scale: motionPanelExitScale, Opacity: 0, Flip: true},
	}
}

func dsDisclosureTransition(reduceMotion bool) ui.ElementTransition {
	if reduceMotion {
		return ui.ElementTransition{
			Duration:     dsDurMicro,
			Ease:         ui.Linear,
			ExitDuration: dsDurMicro,
			ExitEase:     ui.Linear,
			Enter:        &ui.Motion{Opacity: 0},
			Exit:         &ui.Motion{Opacity: 0},
		}
	}
	return ui.ElementTransition{
		Duration:     dsDurDisclosure,
		Ease:         dsExpandSpring,
		ExitDuration: dsDurCollapse,
		ExitEase:     dsPanelClose,
		Position:     true,
		Enter:        &ui.Motion{Y: -4, Opacity: 0},
		Exit:         &ui.Motion{Collapse: true, Y: -3, Opacity: 0},
	}
}

func dsTabPaneTransition(reduceMotion bool) ui.ElementTransition {
	if reduceMotion {
		return ui.ElementTransition{Duration: -1}
	}
	return ui.ElementTransition{
		Duration: 180 * time.Millisecond,
		Ease:     ui.CubicBezier(.22, 1, .36, 1),
		Enter:    &ui.Motion{Y: 4, Opacity: 0},
	}
}

func dsMetaTag(c *ui.Context, text string, accent bool) {
	p := snipTickPalette(c)
	bg, fg := p.surfaceMeta, p.textSecondary
	if accent {
		bg, fg = p.accentSoft, p.accent
	}
	ui.Row(c).Height(dsMetaTagHeight).Shrink(0).Padding(0, 7).Radius(dsRadiusXS).
		AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Text(c, text).FontSize(dsTypeBadge).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func dsStatusPill(c *ui.Context, text string, tone dsTone, rail, withDot, withCheck bool) ui.Element {
	p := snipTickPalette(c)
	fg, bg, border := p.toneColors(tone)
	height := dsStatusPillHeight
	padX := float32(9)
	fontSize := dsTypeBadge
	if rail {
		height = dsCompactControlHeight
		padX = 10
		fontSize = 11.5
	}
	pill := ui.Row(c).Height(height).Shrink(0).Padding(0, padX).Gap(5).Radius(dsRadiusPill).
		AlignItems(ui.Center).Justify(ui.Center).Background(bg).Border(1, border)
	if rail {
		pill.MinWidth(dsRailActionMinWidth)
	}
	return pill.Children(func() {
		if withDot {
			ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(fg).AccessHidden(true)
		}
		if withCheck {
			ui.Icon(c, iconCheck).Size(11, 11).TextColor(fg).AccessHidden(true)
		}
		ui.Text(c, text).FontSize(fontSize).FontWeight(550).TextColor(fg).SingleLine()
	})
}

func dsButton(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Height(dsControlHeight).Padding(0, 11).Radius(dsRadiusSM).
		FontSize(12).FontWeight(500).Shrink(0).Transition(dsColorTransition(dsDurMicro))
}

func dsPrimaryButton(c *ui.Context, label string) ui.Element {
	return ui.PrimaryButton(c, label).Height(dsControlHeight).Padding(0, 11).Radius(dsRadiusSM).
		FontSize(12).FontWeight(600).Shrink(0).Transition(dsColorTransition(dsDurMicro))
}

func dsCompactButton(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).Height(dsCompactControlHeight).Padding(0, 9).Radius(6).
		FontSize(11.5).FontWeight(500).Shrink(0).Transition(dsColorTransition(dsDurMicro))
}

func dsCompactPrimaryButton(c *ui.Context, label string) ui.Element {
	return ui.PrimaryButton(c, label).Height(dsCompactControlHeight).Padding(0, 9).Radius(6).
		FontSize(11.5).FontWeight(600).Shrink(0).Transition(dsColorTransition(dsDurMicro))
}

func dsGhostButton(c *ui.Context, height, padX float32) ui.Element {
	p := snipTickPalette(c)
	btn := ui.ButtonBase(c).Height(height).Padding(0, padX).Radius(6).Shrink(0).
		Center().Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro))
	bg := ui.Transparent
	switch {
	case btn.Pressed():
		bg = p.surfaceControlPressed
	case btn.Hovered():
		bg = p.surfaceMeta
	}
	return btn.Background(bg)
}

var externalArrow = ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12"><path d="M2 10l8-8M3.5 2H10v6.5" stroke="currentColor" stroke-linejoin="round" stroke-linecap="round" stroke-width="1.35" fill="none"/></svg>`))

func dsLinkButton(c *ui.Context, text, accessLabel string) ui.Element {
	p := snipTickPalette(c)
	btn := ui.ButtonBase(c).Role(ui.RoleLink).Label(accessLabel).
		Height(dsControlHeight).Padding(0, 8).Radius(dsRadiusSM).Shrink(0).
		Center().Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro))
	bg := ui.Transparent
	switch {
	case btn.Pressed():
		bg = p.accentSoft.Alpha(0.22)
	case btn.Hovered():
		bg = p.accentSoft
	}
	return btn.Background(bg).Children(func() {
		if base, external := strings.CutSuffix(text, " ↗"); runtime.GOOS == "windows" && external {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, base).FontSize(12).FontWeight(500).TextColor(p.accent).SingleLine()
				ui.Icon(c, externalArrow).Size(10, 10).TextColor(p.accent).AccessHidden(true)
			})
			return
		}
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(p.accent).SingleLine()
	})
}

func dsTextInput(c *ui.Context, value *string, mono, monoPlaceholder bool) ui.Element {
	p := snipTickPalette(c)
	field := ui.TextInput(c, value).Height(dsControlHeight).Padding(0, 9).Radius(dsRadiusSM).
		PlaceholderColor(p.textPlaceholder)
	if *value == "" {
		field.FontSize(dsTypePlaceholder)
		if mono && monoPlaceholder {
			field.Font(dsFontMono)
		}
	} else if mono {
		field.FontSize(dsTypeInputMono).Font(dsFontMono)
	} else {
		field.FontSize(dsTypeInput)
	}
	return field
}

func dsProviderIcon(c *ui.Context, id string, boxSize, iconSize float32) ui.Element {
	p := snipTickPalette(c)
	logo := aiProviderLogos[id]
	if logo == nil {
		logo = customAPIIcon
	}
	return ui.Row(c).Size(boxSize, boxSize).Shrink(0).Radius(dsRadiusSM).Center().AccessHidden(true).
		Background(p.surfaceRecessed).Border(1, p.hairline).Children(func() {
		ui.Image(c, logo).Size(iconSize, iconSize).Fit(ui.Contain).TextColor(p.textPrimary).AccessHidden(true)
	})
}

type dsSegment[T comparable] struct {
	value T
	label string
}

// dsSegmented presents mutually exclusive values as one keyboard tab stop.
// Use stable, distinct values so translated labels never determine identity.
func dsSegmented[T comparable](c *ui.Context, selected *T, label string, options []dsSegment[T]) bool {
	p := snipTickPalette(c)
	changed := false
	var offset, targetX, targetWidth float32
	track := ui.RadioGroup(c, func() {
		for _, option := range options {
			textWidth, _ := c.MeasureText(0, ui.Span{Text: option.label, Size: dsTypeControl, Weight: 500})
			width := max(float32(44), float32(math.Ceil(float64(textWidth)))+20)
			item := ui.RadioBase(c.Key(option.value), selected, option.value).Label(option.label).
				Center().Width(width).Radius(dsRadiusXS).Cursor(ui.CursorPointer)
			if item.Changed() {
				changed = true
			}
			fg := p.textSecondary
			switch {
			case *selected == option.value:
				targetX, targetWidth = offset, width
				fg = p.textPrimary
			case item.Pressed():
				item.Background(p.surfaceControlPressed)
				fg = p.textPrimary
			case item.Hovered():
				item.Background(p.surfaceMeta)
				fg = p.textPrimary
			}
			item.Children(func() {
				ui.Text(c, option.label).FontSize(dsTypeControl).FontWeight(500).TextColor(fg).SingleLine().AccessHidden(true)
			})
			offset += width
		}
	}).Row().Label(label).Height(dsControlHeight).Shrink(0).AlignItems(ui.Stretch).
		Padding(2).Gap(0).Radius(dsRadiusSM).Background(p.surfaceControl).Border(1, p.borderControl)
	if targetWidth > 0 {
		if c.Direction() == ui.RightToLeft {
			targetX = offset - targetX - targetWidth
		}
		dsSegmentHighlight(c, track, targetX, targetWidth, p)
	}
	return changed
}

func dsSelectTrigger(trigger ui.Element, p dsPalette, open bool) ui.Element {
	trigger.Height(dsControlHeight).MinWidth(dsSelectMinWidth).Padding(0, 9, 0, 10).Gap(8).
		Radius(dsRadiusSM).Shrink(0).Justify(ui.SpaceBetween).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro))

	bg, border := p.surfaceControl, p.borderControl
	switch {
	case trigger.Pressed():
		bg = p.surfaceControlPressed
	case trigger.Hovered():
		bg = p.surfaceControlHover
	}
	if open {
		border = p.accent
	}
	return trigger.Background(bg).Border(1, border)
}

func dsSelectChevron(c *ui.Context, trigger ui.Element, p dsPalette, open bool) {
	chevronDeg := float32(0)
	if open {
		chevronDeg = 180
	}
	chevronDeg = trigger.AnimateTo("chevron", chevronDeg, ui.Animation{Duration: dsDurFast, Ease: dsEaseOut})
	ui.Icon(c, dsIconChevron).Size(12, 12).Shrink(0).TextColor(p.textTertiary).
		Rotate(chevronDeg).AccessHidden(true)
}

func dsSelectPanel(c *ui.Context, panel, trigger ui.Element, p dsPalette) {
	panel.AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).AttachedOrigin().AttachEdgeMargin(8).
		MarginTop(5).Transition(dsPopoverTransition(c.Preferences().ReduceMotion))
	dsPopoverSurface(panel, p)
}

func dsPopoverSurface(panel ui.Element, p dsPalette) {
	panel.Padding(4).Radius(9).
		Background(p.surfacePopover).Border(1, p.hairlineStrong).
		Shadow(0, 1, 2, 0, p.shadowContact).
		Shadow(0, 10, 26, -6, p.shadowPopover)
}

func dsPopoverItemLayout(item ui.Element) {
	item.Padding(6, 8).Gap(dsPopoverItemGap).Radius(6).AlignItems(ui.Center).FontSize(dsTypeControl)
}

func dsSelectItem(item ui.Element, p dsPalette) ui.Color {
	dsPopoverItemLayout(item)
	item.Justify(ui.SpaceBetween).Cursor(ui.CursorPointer)
	if item.Highlighted() {
		item.Background(p.accentSoft)
		return p.accent
	}
	return p.textPrimary
}

func dsSelect(c *ui.Context, selected *string, options []string, label string) ui.Element {
	trigger, _ := dsSelectLabeled(c, selected, options, dsSelectLabels{label: label, value: *selected})
	return trigger
}

type dsSelectLabels struct {
	label, value, status string
	option               func(string) string
}

func dsSelectLabeled(c *ui.Context, selected *string, options []string, labels dsSelectLabels) (ui.Element, bool) {
	p := snipTickPalette(c)
	sel := ui.SelectBase(c, selected)
	trigger := dsSelectTrigger(sel.Trigger.Label(labels.label).Value(labels.value), p, sel.Open())
	trigger.Children(func() {
		ui.Text(c, labels.value).Grow(1).MinWidth(0).TruncateMiddle().FontSize(dsTypeControl).FontWeight(500).
			TextColor(p.textPrimary).SingleLine()
		dsSelectChevron(c, trigger, p, sel.Open())
	})

	sel.Popup(func(panel ui.Element) {
		winW, _ := c.Size()
		dsSelectPanel(c, panel, trigger, p)
		panel.MaxWidth(min(420, winW-16))
		ui.Scroll(c).MaxHeight(240).Children(func() {
			for _, opt := range options {
				text := opt
				if labels.option != nil {
					text = labels.option(opt)
				}
				item := sel.Item(opt).Label(text)
				fg, weight := dsSelectItem(item, p), 450
				if opt == *selected {
					weight = 600
				}
				item.Children(func() {
					ui.Text(c, text).MinWidth(0).Shrink(1).TruncateMiddle().Tooltip(text).
						FontSize(dsTypeControl).FontWeight(weight).TextColor(fg).SingleLine()
					if opt == *selected {
						ui.Icon(c, iconCheck).Size(dsPopoverItemIconSize, dsPopoverItemIconSize).Shrink(0).TextColor(p.accent).AccessHidden(true)
					} else {
						ui.Box(c).Size(dsPopoverItemIconSize, dsPopoverItemIconSize).Shrink(0).AccessHidden(true)
					}
				})
			}
		})
		if labels.status != "" {
			ui.Text(c, labels.status).Role(ui.RoleStatus).Padding(4, 8, 6).FontSize(dsTypeCaption).
				TextColor(p.textSecondary).MinWidth(0).Wrap()
		}
	})
	return trigger, sel.Open()
}

type dsMenuAction struct {
	label           string
	run             func()
	separatorBefore bool
}

func dsContextMenuItem(menu *ui.Menu, label string, icon *ui.SVG, iconColor ui.Color) *ui.MenuItem {
	return menu.Item(label).Content(func(content ui.MenuItemContent) {
		c := content.Context
		ui.Row(c).AlignItems(ui.Center).Gap(dsPopoverItemGap).MinWidth(0).Children(func() {
			color := iconColor
			if content.Disabled {
				color = content.Muted
			}
			ui.Icon(c, icon).Size(dsPopoverItemIconSize, dsPopoverItemIconSize).Shrink(0).
				TextColor(color).AccessHidden(true)
			ui.Text(c, label).Grow(1).MinWidth(0).FontSize(dsTypeControl).FontWeight(450).
				TextColor(content.Text).SingleLine().TruncateMiddle().AccessHidden(true)
		})
	})
}

func dsContextMenu(c *ui.Context, target ui.Element, build func(*ui.Menu)) {
	dsStyledMenu(c, func(opts ui.PopoverMenuOptions) { target.PopoverMenu(build, opts) })
}

func dsMenuButton(c *ui.Context, target ui.Element, build func(*ui.Menu)) {
	dsStyledMenu(c, func(opts ui.PopoverMenuOptions) {
		target.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
			At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
			Panel: opts.Panel, Item: opts.Item,
		})
	})
}

func dsStyledMenu(c *ui.Context, attach func(ui.PopoverMenuOptions)) {
	p := snipTickPalette(c)
	theme := c.Theme()
	menuTheme := *theme
	menuTheme.Accent = p.surfaceControlHover
	menuTheme.AccentText = p.textPrimary
	menuTheme.FontSize = dsTypeControl
	c.SetTheme(&menuTheme)
	attach(ui.PopoverMenuOptions{
		Panel: func(panel ui.Element) {
			panel.MinWidth(dsSelectMinWidth)
			dsPopoverSurface(panel, p)
			if !c.Preferences().ReduceMotion {
				panel.Transition(dsPopoverTransition(false))
			}
		},
		Item: dsPopoverItemLayout,
	})
	c.SetTheme(theme)
}

func dsActionMenu(c *ui.Context, label, tooltip string, icon *ui.SVG, disabled bool, width float32, actions ...dsMenuAction) {
	p := snipTickPalette(c)
	group := ui.Row(c).Width(width).Shrink(0)
	open := ui.Local(group, "open", func() bool { return false })
	group.Children(func() {
		menu := ui.MenuBase(c, open)
		trigger := dsSelectTrigger(menu.Trigger.Label(label).Tooltip(tooltip).Disabled(disabled), p, menu.Open()).
			MinWidth(0).Width(width)
		trigger.Children(func() {
			ui.Icon(c, icon).Size(14, 14).Shrink(0).TextColor(p.textSecondary).AccessHidden(true)
			ui.Text(c, label).Grow(1).MinWidth(0).FontSize(dsTypeControl).FontWeight(500).
				TextColor(p.textPrimary).SingleLine().TruncateMiddle().AccessHidden(true)
			dsSelectChevron(c, trigger, p, menu.Open())
		})
		menu.Popup(func(panel ui.Element) {
			panel.Label(label)
			dsSelectPanel(c, panel, trigger, p)
			for _, action := range actions {
				if action.separatorBefore {
					ui.Divider(c).Background(p.hairline)
				}
				item := menu.Item().Label(action.label)
				fg := dsSelectItem(item, p)
				item.Children(func() {
					ui.Text(c, action.label).FontSize(dsTypeControl).FontWeight(450).
						TextColor(fg).SingleLine().AccessHidden(true)
				})
				if item.Clicked() {
					action.run()
				}
			}
		})
	})
}
