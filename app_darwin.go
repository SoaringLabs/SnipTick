//go:build darwin && !ios

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Carbon -framework CoreGraphics -framework ImageIO -framework QuartzCore -framework ScreenCaptureKit
#include "native.h"
*/
import "C"

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// All app state belongs to the main thread. ScreenCaptureKit encodes PNG data
// on its completion queue, then reports the result back on the main thread.
type snipTick struct {
	prefs       preferences
	prefsPath   string
	settings    *mygo.Window
	preview     *mygo.Window
	tray        *mygo.Tray
	captureItem *mygo.MenuItem
	version     string
	checking    bool
	updateText  string
	updateURL   string
	permission  bool
	capturing   bool
	recording   bool
	registered  bool
	quitting    bool
	status      string
	previews    previewStack

	loginItemStatus  int
	loginItemEnabled bool
	loginItemFailed  bool
}

var app snipTick

func main() {
	app.prefs = defaultPreferences()
	var err error
	app.prefsPath, err = preferencesPath()
	if err == nil {
		app.prefs, err = loadPreferences(app.prefsPath)
	}
	if err != nil {
		log.Printf("preferences: %v", err)
		app.status = "无法读取设置，已使用默认值。"
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(app.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *snipTick) ready() {
	C.SNPPrepare()
	a.version = mygo.App.Version()
	a.permission = C.SNPHasCaptureAccess() != 0
	a.initializeLoginItem()

	a.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: "SnipTick 设置", Width: 470, Height: 460, UseContentSize: true,
		Hidden: true, DisableResize: true, DisableMinimize: true, DisableMaximize: true,
		DisableFullScreen: true, Content: ui.View(a.settingsView),
	})
	a.preview = mygo.NewWindow(mygo.WindowOptions{
		Title: "SnipTick 截图预览", Panel: true, Hidden: true, Frameless: true,
		Width: previewWidth, Height: previewRowHeight, DisableResize: true, DisableMove: true,
		Transparent: true, DisableShadow: true,
		Content: ui.View(a.previewView),
	})
	a.settings.OnFocus(func() {
		a.permission = C.SNPHasCaptureAccess() != 0
		a.refreshLoginItem()
		a.settings.Invalidate()
	})
	a.settings.OnBlur(a.stopRecording)
	a.settings.OnClose(func(event *mygo.CloseEvent) {
		if !a.quitting {
			event.PreventDefault()
			a.hideSettings()
		}
	})
	a.preview.OnClose(func(event *mygo.CloseEvent) {
		if !a.quitting {
			event.PreventDefault()
			a.previews.dismissAll(a)
		}
	})

	a.captureItem = &mygo.MenuItem{Label: "区域截图", Click: func(*mygo.MenuItem, *mygo.Window) {
		a.settings.Update(func() { a.beginCapture(0, false) })
	}}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.captureItem,
		{Label: "整窗截图", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(func() { a.beginCapture(0, true) })
		}},
		{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(a.showSettings)
		}},
		mygo.Separator(),
		{Label: "关于 SnipTick", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(func() { C.SNPShowAbout() })
		}},
		{Label: "退出 SnipTick", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID: "dev.sniptick.mac.capture", Icon: trayIcon(), IconIsTemplate: true,
		ToolTip: "SnipTick", Menu: menu,
	})
	if err != nil {
		log.Fatal(err)
	}

	if !a.installShortcut(a.prefs.Shortcut) {
		a.showSettings()
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.stopRecording()
		a.previews.stopTimer()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.tray.Destroy() })

	if len(os.Args) > 1 && os.Args[1] == "--settings" {
		a.showSettings()
	}
}

func (a *snipTick) showSettings() {
	a.permission = C.SNPHasCaptureAccess() != 0
	a.refreshLoginItem()
	a.settings.Invalidate()
	a.settings.Show()
}

func (a *snipTick) hideSettings() {
	a.stopRecording()
	a.settings.Hide()
}

func (a *snipTick) beginCapture(trigger float64, windowMode bool) {
	if a.capturing {
		return
	}
	if !a.permission {
		a.permission = C.SNPHasCaptureAccess() != 0
		if !a.permission {
			a.showSettings()
			return
		}
	}
	a.stopRecording()
	a.capturing = true
	mode := 0
	if windowMode {
		mode = 1
	}
	C.SNPBeginSelection(C.double(trigger), C.int(mode))
	if len(a.previews.items) > 0 {
		a.preview.Hide()
	}
}

func (a *snipTick) installShortcut(next shortcut) bool {
	status := C.SNPRegisterShortcut(C.uint(next.Key), C.uint(next.Modifiers))
	if status != 0 {
		log.Printf("register shortcut %s: OSStatus %d", next, int(status))
		if a.registered {
			a.status = fmt.Sprintf("无法注册 %s，原快捷键仍可用。", next)
		} else {
			a.status = fmt.Sprintf("无法注册 %s，请设置其他快捷键。", next)
		}
		a.settings.Invalidate()
		return false
	}
	a.registered = true
	a.captureItem.SetLabel("区域截图    " + next.String())
	return true
}

func (a *snipTick) savePreferences() {
	if err := savePreferences(a.prefsPath, a.prefs); err != nil {
		log.Printf("save preferences: %v", err)
		a.status = "设置已生效，但无法保存到下次启动。"
	}
	a.settings.Invalidate()
}

func (a *snipTick) setShortcut(next shortcut) {
	if !a.installShortcut(next) {
		return
	}
	a.prefs.Shortcut = next
	a.status = ""
	a.savePreferences()
}

func (a *snipTick) beginRecording() {
	a.recording = true
	a.status = ""
	C.SNPRecordShortcut(C.uintptr_t(a.settings.NativeHandle()))
	a.settings.Invalidate()
}

func (a *snipTick) stopRecording() {
	if a.recording {
		C.SNPStopRecording()
		a.recording = false
		a.settings.Invalidate()
	}
}

func (a *snipTick) result(png, thumbnail []byte, width, height int, display uint, message string) {
	a.capturing = false
	if message != "" {
		log.Print("capture: ", message)
		a.status = "截图失败，请重试。"
		a.previews.syncWindow(a)
		a.showSettings()
		return
	}

	copied := writeClipboard(png)
	a.previews.add(a, png, thumbnail, width, height, display, copied)
}

func writeClipboard(png []byte) bool {
	return len(png) > 0 && C.SNPWriteClipboard(unsafe.Pointer(unsafe.SliceData(png)), C.int(len(png))) != 0
}

//export SNPShortcutPressed
func SNPShortcutPressed(trigger C.double) {
	app.beginCapture(float64(trigger), false)
}

//export SNPShortcutRecorded
func SNPShortcutRecorded(key, modifiers C.uint, label *C.char) {
	app.recording = false
	next := shortcut{Key: uint32(key), Modifiers: uint32(modifiers), Label: C.GoString(label)}
	if label == nil {
		next.Label = app.prefs.Shortcut.Label
	}
	app.setShortcut(next)
}

//export SNPShortcutRecordCancelled
func SNPShortcutRecordCancelled() {
	app.recording = false
	app.status = ""
	app.settings.Invalidate()
}

//export SNPShortcutRecordInvalid
func SNPShortcutRecordInvalid() {
	app.status = "请同时按住 ⌘、⌥ 或 ⌃ 中的至少一个键。"
	app.settings.Invalidate()
}

//export SNPSelectionCancelled
func SNPSelectionCancelled() {
	app.capturing = false
	app.previews.syncWindow(&app)
}

//export SNPSelectionFinished
func SNPSelectionFinished(png unsafe.Pointer, pngSize C.int, thumb unsafe.Pointer, thumbSize, width, height C.int, display C.uint, message *C.char) {
	app.result(C.GoBytes(png, pngSize), C.GoBytes(thumb, thumbSize), int(width), int(height), uint(display), C.GoString(message))
}

func trayIcon() []byte {
	icon := image.NewRGBA(image.Rect(0, 0, 36, 36))
	ink := color.RGBA{A: 255}
	for y := 5; y < 31; y++ {
		for x := 5; x < 31; x++ {
			dx, dy := min(x-5, 30-x), min(y-5, 30-y)
			corner := dx < 3 && dy < 10 || dy < 3 && dx < 10
			crosshair := (x == 17 || x == 18) && y >= 12 && y <= 23 ||
				(y == 17 || y == 18) && x >= 12 && x <= 23
			if corner || crosshair {
				icon.SetRGBA(x, y, ink)
			}
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, icon)
	return out.Bytes()
}
