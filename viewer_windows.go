package main

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"sniptick/internal/capture"
)

type recentActionState uint8

const (
	recentStateIdle recentActionState = iota
	recentStateBusy
	recentStateSuccess
	recentStateError
)

type imageViewer struct {
	window          *mygo.Window
	recent          bool
	state           recentLightboxState
	png             []byte
	bitmap          *ui.Bitmap
	display         uint
	screenScale     float32
	zoom, minimum   float32
	stage, picture  ui.Rect
	x, y            float32
	dragging, moved bool
	feedback        string
	until           time.Time
}

var currentViewer *imageViewer

func (v *imageViewer) close() {
	if currentViewer != v {
		return
	}
	currentViewer = nil
	if !v.recent && !v.window.IsDestroyed() {
		v.window.Hide()
		v.window.Destroy()
	}
	largePreviewClosed()
}
func hideNativeRecentLightbox() {
	if currentViewer != nil && currentViewer.recent {
		currentViewer.close()
	}
}
func hideLargePreview() {
	if currentViewer != nil {
		currentViewer.close()
	}
}
func showRecentLightbox(owner nativeHandle, data []byte, state recentLightboxState) bool {
	if app.settings == nil || app.settings.NativeHandle() != owner {
		return false
	}
	return openImageViewer(data, windowDisplay(owner), true, state)
}
func updateRecentLightbox(state recentLightboxState) {
	if v := currentViewer; v != nil && v.recent {
		v.state = state
		v.window.Invalidate()
	}
}
func showLargePreview(data []byte, display uint) bool {
	return openImageViewer(data, display, false, recentLightboxState{})
}

func openImageViewer(data []byte, display uint, recent bool, state recentLightboxState) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !capture.ValidSize(cfg.Width, cfg.Height) {
		return false
	}
	d := screenFor(display)
	v := &imageViewer{display: display, screenScale: max(1, float32(d.ScaleFactor)), recent: recent, png: data, state: state}
	if recent {
		v.window = app.settings
	} else {
		b := d.Bounds
		v.window = mygo.NewWindow(mygo.WindowOptions{
			Title: localized("SnipTick Screenshot Preview"), Width: b.Width, Height: b.Height, Position: &mygo.Point{X: b.X, Y: b.Y}, Transparent: true,
			Hidden: true, Frameless: true, DisableShadow: true, AlwaysOnTop: true, DisableResize: true, DisableMove: true, DisableMaximize: true, DisableMinimize: true,
			SkipTaskbar: true, Content: ui.View(v.view),
		})
		if info, ok := describeDisplay(d); ok {
			coverMonitor(v.window, info.physical)
		}
		v.window.OnClose(func(event *mygo.CloseEvent) {
			if !app.quitting {
				event.PreventDefault()
				app.settings.Update(v.close)
			}
		})
		v.window.OnBlur(func() {
			if currentViewer == v && app.previews.exporting == nil && app.previews.saving == nil {
				app.settings.Update(v.close)
			}
		})
		v.window.OnReadyToShow(func() {
			if currentViewer == v {
				v.window.Show()
				v.window.Focus()
			}
		})
	}
	currentViewer = v
	v.window.Invalidate()
	go func() {
		bitmap, err := ui.DecodeBitmap(data)
		mygo.RunOnMain(func() {
			if currentViewer != v || app.quitting {
				return
			}
			if err != nil {
				v.close()
				return
			}
			v.bitmap = bitmap
			v.window.Invalidate()
		})
	}()
	return true
}

func (v *imageViewer) layout(w, h float32) {
	stage := ui.Rect{X: 30, Y: 48, W: max(1, w-60), H: max(1, h-96)}
	if v.recent {
		stage = ui.Rect{X: 46, Y: 60, W: max(1, w-92), H: max(1, h-124)}
	}
	if v.bitmap == nil {
		v.stage = stage
		return
	}
	iw, ih := v.bitmap.Size()
	fit := min(1/v.screenScale, stage.W/float32(iw), stage.H/float32(ih))
	if v.stage != stage || v.zoom == 0 || v.minimum != fit {
		v.stage = stage
		v.minimum = fit
		v.zoom = fit
		v.picture = ui.Rect{X: stage.X, Y: stage.Y, W: float32(iw) * fit, H: float32(ih) * fit}
		v.clamp()
	}
}
func (v *imageViewer) clamp() {
	bound := func(x, w, s, n float32) float32 {
		if w <= n {
			return s + (n-w)/2
		}
		return max(s+n-w, min(x, s))
	}
	v.picture.X = bound(v.picture.X, v.picture.W, v.stage.X, v.stage.W)
	v.picture.Y = bound(v.picture.Y, v.picture.H, v.stage.Y, v.stage.H)
}
func (v *imageViewer) atFit() bool { return v.zoom <= v.minimum+.0001 }
func (v *imageViewer) zoomTo(z, x, y float32) {
	if v.bitmap == nil || v.zoom <= 0 {
		return
	}
	z = max(v.minimum, min(10/v.screenScale, z))
	ratio := z / v.zoom
	r := v.picture
	v.picture = ui.Rect{X: x - (x-r.X)*ratio, Y: y - (y-r.Y)*ratio, W: r.W * ratio, H: r.H * ratio}
	v.zoom = z
	v.clamp()
}
func (v *imageViewer) center(z float32) { v.zoomTo(z, v.stage.X+v.stage.W/2, v.stage.Y+v.stage.H/2) }
func (v *imageViewer) toggle(x, y float32) {
	z := v.minimum
	if v.atFit() {
		z = 1 / v.screenScale
		if z <= v.minimum+.0001 {
			z *= 2
		}
	}
	v.zoomTo(z, x, y)
}
func (v *imageViewer) copy() {
	if v.recent {
		app.copyRecentLightbox()
		return
	}
	text := "Copied"
	if writeClipboard(v.png) != clipboardCopied {
		text = "Couldn’t Copy"
	}
	v.feedback = localized(text)
	v.until = time.Now().Add(time.Second)
	v.window.Invalidate()
}
func (v *imageViewer) save() {
	if v.recent {
		app.saveRecentLightbox()
	} else if item := app.previews.viewing; item != nil {
		app.previews.save(&app, item)
	}
}
func (v *imageViewer) step(delta int) {
	if v.recent {
		app.settings.Update(func() {
			if currentViewer == v {
				app.stepRecentLightbox(delta)
			}
		})
	}
}
func (v *imageViewer) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputScroll:
		if ev.Mods&ui.Ctrl != 0 || !ev.Precise && v.atFit() {
			v.zoomTo(v.zoom*float32(math.Exp(-float64(ev.DY)*.004)), ev.X, ev.Y)
		} else {
			v.picture.X -= ev.DX
			v.picture.Y -= ev.DY
			v.clamp()
		}
	case ui.InputZoom:
		v.zoomTo(v.zoom*ev.Scale, ev.X, ev.Y)
	case ui.InputPointerDown:
		if ev.Button == 1 {
			app.settings.Update(v.close)
			return true
		}
		v.dragging = true
		v.moved = false
		v.x = ev.X
		v.y = ev.Y
	case ui.InputPointerMove:
		if !v.dragging {
			return false
		}
		dx, dy := ev.X-v.x, ev.Y-v.y
		if !v.moved && dx*dx+dy*dy < 9 {
			return true
		}
		v.moved = true
		v.x, v.y = ev.X, ev.Y
		v.picture.X += dx
		v.picture.Y += dy
		v.clamp()
	case ui.InputPointerUp:
		if v.dragging && !ev.Canceled && !v.moved {
			if v.picture.Contains(ev.X, ev.Y) {
				v.toggle(ev.X, ev.Y)
			} else {
				app.settings.Update(v.close)
			}
		}
		v.dragging = false
	default:
		return false
	}
	return true
}
func (v *imageViewer) dragSource(el ui.Element) {
	if app.prefs.DisableImageFileDrag {
		return
	}
	d := &screenshotDrag{}
	var item *previewItem
	el.DragDataFrom(func() transfer.Data {
		if currentViewer != v || app.previews.exporting != nil || app.previews.saving != nil || app.recent.savingID != "" || app.prefs.DisableImageFileDrag {
			return transfer.Data{}
		}
		item = app.previews.viewing
		if v.recent {
			idx := app.recent.indexByID(app.recent.viewingID)
			if idx < 0 {
				return transfer.Data{}
			}
			item = &previewItem{png: v.png, created: app.recent.items[idx].record.CapturedAt, pinned: true, pausedAt: time.Now()}
		}
		if item == nil {
			return transfer.Data{}
		}
		app.previews.exporting = item
		dir, _ := screenshotDragCacheDirectory()
		return d.data(item, dir)
	}, transfer.DragOptions{Done: func(result transfer.Result) {
		d.finish(result)
		if app.previews.exporting == item {
			app.previews.exporting = nil
		}
		if currentViewer == v && !v.recent && !v.window.IsFocused() {
			v.close()
		}
	}})
}
func (v *imageViewer) view(c *ui.Context) {
	applySnipTickTheme(c)
	w, h := c.Size()
	v.layout(w, h)
	close := func() { app.settings.Update(v.close) }
	c.OnShortcut(0, ui.KeyEscape, close)
	c.OnShortcut(ui.Ctrl, ui.KeyW, close)
	c.OnShortcut(ui.Ctrl, ui.KeyC, v.copy)
	c.OnShortcut(ui.Ctrl, ui.KeyS, v.save)
	c.OnShortcut(ui.Ctrl, ui.Key0, func() { v.center(v.minimum) })
	c.OnShortcut(ui.Ctrl, ui.Key1, func() { v.center(1 / v.screenScale) })
	c.OnShortcut(ui.Ctrl, ui.KeyEqual, func() { v.center(v.zoom * 1.25) })
	c.OnShortcut(ui.Ctrl, ui.KeyMinus, func() { v.center(v.zoom / 1.25) })
	if v.recent {
		for key, delta := range map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1, ui.KeyHome: -2, ui.KeyEnd: 2} {
			c.OnShortcut(0, key, func() { v.step(delta) })
		}
	} else {
		c.OnShortcut(0, ui.KeySpace, close)
	}
	bg := ui.RGBA(0, 0, 0, .76)
	if v.recent {
		bg = ui.RGB(24, 24, 28)
	}
	surface := ui.Box(c.Key("image-viewer")).Fill().Focusable().AutoFocus().FocusRing(false).Background(bg).HandleInput(v.input)
	if !v.atFit() {
		surface.Cursor(ui.CursorGrab)
	}
	surface.Draw(func(p *ui.Painter, r ui.Rect) {
		if v.bitmap == nil {
			return
		}
		p.Clip(v.stage, 0, func() {
			p.ImageRegion(v.bitmap, ui.Rect{}, v.picture, ui.ImageOptions{})
		})
	})
	if v.bitmap == nil {
		ui.Box(c).Absolute().Fill().Center().IgnoreInput(true).Children(func() { ui.Text(c, localized("Preparing Screenshot…")).TextColor(ui.RGB(240, 240, 242)) })
	} else if v.atFit() {
		r := v.picture
		pic := ui.ButtonBase(c.Key("image")).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Label(localized("Zoom In")).Cursor(ui.CursorPointer)
		pic.ObserveInput(func(ev ui.InputEvent) {
			switch ev.Kind {
			case ui.InputPointerDown:
				v.x, v.y = r.X+ev.X, r.Y+ev.Y
			case ui.InputScroll, ui.InputZoom:
				ev.X += r.X
				ev.Y += r.Y
				v.input(ev)
			}
		})
		pic.OnClick(func() { v.toggle(v.x, v.y) })
		v.dragSource(pic)
	}
	if v.recent {
		v.bars(c, w, h)
	} else {
		v.button(c, ui.Rect{X: w - 48, Y: 16, W: 32, H: 30}, "×", false, false, close)
		for i, txt := range []string{"−", fmt.Sprintf("%d%%", int(math.Round(float64(v.zoom*v.screenScale*100)))), "+"} {
			v.button(c, ui.Rect{X: w/2 - 86 + float32(i)*58, Y: h - 40, W: 54, H: 28}, txt, false, false, func() {
				switch i {
				case 0:
					v.center(v.zoom / 1.25)
				case 1:
					v.center(v.minimum)
				case 2:
					v.center(v.zoom * 1.25)
				}
			})
		}
	}
	text := v.state.ToastText
	if until := v.until.Sub(c.Now()); until > 0 {
		text = v.feedback
		c.After(until)
	}
	if text != "" {
		ui.Box(c).Absolute().Bottom(64).Left(0).Width(w).Height(32).Center().IgnoreInput(true).Children(func() {
			ui.Text(c, text).FontSize(13).FontWeight(550).Padding(7, 15).Radius(9).TextColor(ui.RGB(248, 248, 251)).Background(ui.RGBA(34, 34, 38, .95))
		})
	}
}
func (v *imageViewer) button(c *ui.Context, r ui.Rect, label string, accent, disabled bool, clicked func()) {
	el := ui.ButtonBase(c).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Radius(6).Center().Label(label).Disabled(disabled)
	color := ui.RGBA(255, 255, 255, .105)
	ink := ui.RGB(248, 248, 252)
	if !v.recent {
		color = ui.RGBA(42, 42, 48, .94)
	}
	if accent {
		color = ui.RGB(81, 69, 205)
	}
	if el.Hovered() && !disabled {
		color = color.Mix(ink, .14)
	}
	if el.Pressed() {
		color = color.Mix(ink, .21)
	}
	if disabled {
		ink = ink.Alpha(.36)
	}
	el.Background(color).OnClick(clicked).Children(func() {
		size := float32(12.5)
		if label == "×" || label == "−" || label == "+" || label == "‹" || label == "›" {
			size = 20
		}
		ui.Text(c, label).FontSize(size).FontWeight(550).TextColor(ink).SingleLine()
	})
}
func (v *imageViewer) bars(c *ui.Context, w, h float32) {
	s := v.state
	bar := c.TitleBar()
	right := max(float32(14), bar.Right+8)
	if v.recent {
		right = max(right, settingsCaptionWidth+8)
		defer app.settingsCaption(c, 44, ui.RGB(249, 249, 252))
	}
	ui.Row(c).Absolute().Top(0).Left(0).Width(w).Height(44).Padding(0, right+184, 0, 14).AlignItems(ui.Center).Gap(9).Background(ui.RGB(35, 35, 41)).DragWindow().Children(func() {
		if s.IsLatest {
			ui.Text(c, localized("Latest")).FontSize(11).FontWeight(600).Padding(2, 5).Radius(5).TextColor(ui.RGB(190, 193, 255)).Background(ui.RGBA(165, 180, 252, .14))
		}
		ui.Text(c, s.Title).FontSize(13).FontWeight(600).TextColor(ui.RGB(249, 249, 252)).SingleLine()
		if w > 695 {
			ui.Text(c, s.Specs).FontSize(12).TextColor(ui.RGB(185, 185, 192)).SingleLine()
		}
	})
	v.button(c, ui.Rect{X: w - right - 184, Y: 9, W: 54, H: 26}, localized("Fit"), v.atFit(), false, func() { v.center(v.minimum) })
	v.button(c, ui.Rect{X: w - right - 128, Y: 9, W: 61, H: 26}, "100%", !v.atFit(), false, func() { v.center(1 / v.screenScale) })
	v.button(c, ui.Rect{X: w - right - 58, Y: 9, W: 58, H: 26}, localized("Close"), false, false, func() { app.settings.Update(v.close) })
	v.button(c, ui.Rect{X: 9, Y: h/2 - 15, W: 30, H: 30}, "‹", false, !s.CanPrev, func() { v.step(-1) })
	v.button(c, ui.Rect{X: w - 39, Y: h/2 - 15, W: 30, H: 30}, "›", false, !s.CanNext, func() { v.step(1) })
	ui.Row(c).Absolute().Bottom(0).Left(0).Width(w).Height(48).Background(ui.RGB(35, 35, 41)).AlignItems(ui.Center).Padding(0, 14).Children(func() {
		if w >= 650 {
			ui.Text(c, localized("← → Navigate · Click image to zoom · Esc to close")).FontSize(11.5).TextColor(ui.RGB(185, 185, 192)).SingleLine()
		}
	})
	v.button(c, ui.Rect{X: w - 250, Y: h - 38, W: 124, H: 28}, s.SaveLabel, false, s.SaveState == recentStateBusy, v.save)
	v.button(c, ui.Rect{X: w - 118, Y: h - 38, W: 104, H: 28}, s.CopyLabel, true, s.CopyState == recentStateBusy, v.copy)
}
func renderRecentViewer(c *ui.Context) bool {
	if v := currentViewer; v != nil && v.recent {
		v.view(c)
		return true
	}
	return false
}

type screenshotTextWindow struct {
	window                 *mygo.Window
	image                  *ui.Bitmap
	split                  float32
	text, status, feedback string
	focus                  bool
}

func showScreenshotText(data []byte, img *ui.Bitmap, d displayInfo) {
	work := d.WorkArea
	w := max(490, min(860, work.Width-32))
	h := max(320+settingsTitleBarHeight, min(540+settingsTitleBarHeight, work.Height-32))
	t := &screenshotTextWindow{image: img, split: float32(w) * .46, status: localized("Recognizing Text…")}
	t.window = mygo.NewWindow(mygo.WindowOptions{
		Title: localized("Screenshot Text"), Width: w, Height: h, UseContentSize: true, MinWidth: 490, MinHeight: 320 + settingsTitleBarHeight,
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true,
		Position: &mygo.Point{X: work.X + (work.Width-w)/2, Y: work.Y + (work.Height-h)/2},
		Hidden:   true, Content: ui.View(t.view),
	})
	watchWorkArea(t.window, 490, 320+settingsTitleBarHeight)
	t.window.OnReadyToShow(func() { t.window.Show() })
	ctx, cancel := context.WithCancel(context.Background())
	t.window.OnClosed(cancel)
	go func() {
		defer cancel()
		result := localOCR.request(ctx, ocrText, data)
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || t.window.IsDestroyed() || app.quitting {
				return
			}
			switch {
			case !result.OK:
				t.status = localized("Couldn’t Recognize Text")
			case strings.TrimSpace(result.Text) == "":
				t.status = localized("No Text Found")
			default:
				t.status = ""
				t.text = result.Text
				t.focus = true
			}
			t.window.Invalidate()
		})
	}()
}
func (t *screenshotTextWindow) view(c *ui.Context) {
	applySnipTickTheme(c)
	p := snipTickPalette(c)
	closeWindow := func() { t.window.Update(t.window.Close) }
	c.OnShortcut(ui.Ctrl, ui.KeyW, closeWindow)
	ui.Column(c).Fill().Children(func() {
		height := desktopTitleBar(c, localized("Screenshot Text"), p)
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { t.panes(c, p) })
		windowsCaption(c, t.window, height, p.textPrimary, closeWindow)
	})
}

func (t *screenshotTextWindow) panes(c *ui.Context, p dsPalette) {
	ui.Split(c, &t.split, func() {
		ui.Box(c).Fill().Background(p.surfaceCard).Padding(16).Center().Children(func() {
			ui.Image(c, t.image).Fill().Fit(ui.Contain).Label(localized("Screenshot"))
		})
	}, func() {
		ui.Column(c).Fill().Background(p.surfaceCard).Children(func() {
			if t.status != "" {
				ui.Box(c).Grow(1).Center().Children(func() { ui.Text(c, t.status).FontSize(13).TextColor(p.textSecondary).Wrap() })
			} else {
				field := ui.TextArea(c, &t.text).Grow(1).Padding(15, 19).Radius(0).FontSize(14).TextColor(p.textPrimary).Background(p.surfaceCard).Border(0, ui.Color{}).FocusRing(false).NoShadow().Label(localized("Recognized Text"))
				if t.focus {
					field.Focus()
					t.focus = false
				}
				if field.Changed() {
					t.feedback = ""
				}
			}
			ui.Row(c).Height(49).Shrink(0).AlignItems(ui.Center).Padding(0, 16).BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).Children(func() {
				ui.Text(c, t.feedback).FontSize(12).TextColor(p.textSecondary).SingleLine()
				ui.Spacer(c).Grow(1)
				dsCompactButton(c, localized("Copy All")).Disabled(t.text == "").OnClick(func() {
					t.feedback = localized("Text Not Copied")
					if writeRecognizedText(t.text, clipboardChangeCount()) == clipboardCopied {
						t.feedback = localized("Text Copied")
					}
				})
			})
		})
	}).Fill().SplitGap(1).SplitLimits(ui.SplitLimits{FirstMin: 200, SecondMin: 280})
}
