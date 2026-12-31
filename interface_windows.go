package main

import (
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// The Windows 11 snap flyout requires an HTMAXBUTTON hit target. On older
// releases that extra layered child has no function and some software
// compositors draw its empty surface over the maximize glyph.
var hasSnapFlyout = windows.RtlGetVersion().BuildNumber >= 22000

const (
	// A single column has room for full Windows chord names and the longest
	// built-in English choice, including chevron and reset-button insets.
	previewPositionPickerWidth  float32 = 208
	previewPositionPickerHeight float32 = 110

	settingsSidebarWidth  = 164
	settingsMinimumWidth  = 568
	shortcutPopoverWidth  = 296
	customSettingsCaption = true
	captionButtonWidth    = 46
	settingsCaptionWidth  = 3 * captionButtonWidth
)

func initialSettingsPlacement() (int, int, *mygo.Point) {
	work := screenFor(0).WorkArea
	w, h := settingsSizeForWorkArea(work)
	if work.Width <= 0 || work.Height <= 0 {
		return w, h, nil
	}
	return w, h, &mygo.Point{X: work.X + (work.Width-w)/2, Y: work.Y + (work.Height-h)/2}
}

// MyGo centers a new window without shrinking it to fit. On a scaled laptop
// display the usable height can be smaller than the default content box.
// Keep the controls at their usual size and let the existing page scroll.
func settingsSizeForWorkArea(work mygo.Rectangle) (int, int) {
	fit := func(available, preferred, minimum int) int {
		if available <= 0 {
			return preferred
		}
		return max(minimum, min(preferred, available-32))
	}
	return fit(work.Width, settingsWindowWidth, settingsMinimumWidth),
		fit(work.Height, settingsWindowHeight(), settingsMinimumHeight)
}

// Windows preserves the previous logical window size when moving between
// monitors. A normal window can then be taller than the entire work area.
// Measure the client, excluding the invisible resize borders. Preserve a
// user's own placement and Windows snap layouts whenever they already fit.
func fitContentToWorkArea(r, work mygo.Rectangle, minW, minH int) mygo.Rectangle {
	if work.Width <= 0 || work.Height <= 0 || r.Width <= 0 || r.Height <= 0 {
		return r
	}
	fit := func(pos, length, start, span, minimum int) (int, int) {
		if length > span+1 {
			length = max(minimum, span-32)
			pos = min(max(pos, start+16), start+span-length-16)
			return max(start, pos), length
		}
		// Keep at least a piece of the title bar within reach even if
		// the display this window used to be on has been disconnected.
		if pos+length <= start || pos >= start+span {
			pos = start + (span-length)/2
		}
		return pos, length
	}
	r.X, r.Width = fit(r.X, r.Width, work.X, work.Width, minW)
	r.Y, r.Height = fit(r.Y, r.Height, work.Y, work.Height, minH)
	if r.Y+settingsTitleBarHeight <= work.Y {
		r.Y = work.Y
	}
	return r
}

// Wait until dragging or snapping has settled before adjusting the frame.
// No polling runs while the window is stationary.
func watchWorkArea(w *mygo.Window, minW, minH int) {
	const settle = 120 * time.Millisecond
	var timer *time.Timer
	refit := func() {
		if w.IsDestroyed() || !w.IsVisible() || w.IsMaximized() || w.IsMinimized() {
			return
		}
		var gui windows.GUIThreadInfo
		gui.Size = uint32(unsafe.Sizeof(gui))
		if windows.GetGUIThreadInfo(windows.GetCurrentThreadId(), &gui) == nil && uintptr(gui.MoveSize) == w.NativeHandle() {
			timer.Reset(settle)
			return
		}
		work := screenFor(windowDisplay(w.NativeHandle())).WorkArea
		r := w.ContentBounds()
		if next := fitContentToWorkArea(r, work, minW, minH); next != r {
			w.SetContentBounds(next)
		}
	}
	queue := func() {
		if timer == nil {
			timer = time.AfterFunc(settle, func() { mygo.RunOnMain(refit) })
		} else {
			timer.Reset(settle)
		}
	}
	w.OnMove(queue)
	w.OnShow(queue)
	w.OnUnmaximize(queue)
	w.OnRestore(queue)
	off := mygo.Screen.OnDisplaysChanged(queue)
	w.OnClosed(func() {
		off()
		if timer != nil {
			timer.Stop()
		}
	})
}

var captionSymbols = [...]*ui.SVG{
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12"><path d="M1 6.5h10" fill="none" stroke="currentColor"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12"><path d="M1.5 1.5h9v9h-9z" fill="none" stroke="currentColor"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12"><path d="M1.5 3.5h7v7h-7z M3.5 3.5v-2h7v7h-2" fill="none" stroke="currentColor"/></svg>`)),
	ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12"><path d="m1 1 10 10M1 11 11 1" fill="none" stroke="currentColor"/></svg>`)),
}

func (a *snipTick) settingsCaption(c *ui.Context, height float32, ink ui.Color) {
	windowsCaption(c, a.settings, height, ink, a.hideSettings)
}

// Keep the platform hit areas, resize edges and Windows 11 snap flyout. The
// vector buttons don't depend on the optional Segoe icon fonts.
func windowsCaption(c *ui.Context, window *mygo.Window, height float32, ink ui.Color, closeWindow func()) {
	if window == nil {
		return
	}
	ui.Row(c).Absolute().Top(0).Right(0).Height(height).Children(func() {
		zoom := 1
		if window.IsMaximized() {
			zoom = 2
		}
		for _, id := range [...]int{0, zoom, 3} {
			name := localized([...]string{"Minimize", "Maximize", "Restore", "Close"}[id])
			b := ui.ButtonBase(c).Size(captionButtonWidth, height).Center().Label(name).Tooltip(name)
			if id == zoom && hasSnapFlyout {
				b.MaximizeButton()
			}
			switch id {
			case 0:
				b.OnClick(window.Minimize)
			case 1:
				b.OnClick(window.Maximize)
			case 2:
				b.OnClick(window.Unmaximize)
			case 3:
				b.OnClick(closeWindow)
			}
			fg := ink
			if b.Hovered() || b.PressedInside() {
				if id == 3 {
					fg = ui.RGB(255, 255, 255)
					if b.PressedInside() {
						b.Background(ui.RGB(180, 15, 32))
					} else {
						b.Background(ui.RGB(196, 43, 28))
					}
				} else {
					b.Background(ink.Alpha(.09))
				}
			}
			b.Children(func() { ui.Icon(c, captionSymbols[id]).Size(12, 12).TextColor(fg) })
		}
	})
}
