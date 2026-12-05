//go:build darwin && !ios

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Carbon -framework CoreGraphics -framework ImageIO -framework QuartzCore -framework ScreenCaptureKit -lz
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"fmt"
	"log"
	"os"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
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
	language    string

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
		app.status = localized("Couldn’t read settings. Defaults are in use.")
	}

	mygo.App.SetLanguages("en", "zh-Hans")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(app.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *snipTick) ready() {
	C.SNPPrepare()
	go pruneScreenshotDragCache()
	go pruneScreenshotActionCache()
	a.version = mygo.App.Version()
	a.permission = C.SNPHasCaptureAccess() != 0
	a.initializeLoginItem()
	a.language = settingsLanguageLabel(mygo.App.ChosenLocale())

	a.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: localized("SnipTick Settings"), Width: 470, Height: 550, UseContentSize: true,
		Hidden: true, DisableResize: true, DisableMinimize: true, DisableMaximize: true,
		DisableFullScreen: true, Content: ui.View(a.settingsView),
	})
	a.preview = mygo.NewWindow(mygo.WindowOptions{
		Title: localized("SnipTick Screenshot Preview"), Panel: true, Hidden: true, Frameless: true,
		Width: previewWidth, Height: previewPlaceholderStage + 1 + previewToolbarHeight, DisableResize: true, DisableMove: true,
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

	a.captureItem = &mygo.MenuItem{Label: localized("Screenshot"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.settings.Update(func() { a.beginCapture(0, C.SNPSelectionModeAutomatic) })
	}}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.captureItem,
		{Label: localized("Settings…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(a.showSettings)
		}},
		mygo.Separator(),
		{Label: localized("Quit SnipTick"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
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

func (a *snipTick) beginCapture(trigger float64, mode C.SNPSelectionMode) {
	if a.capturing || a.previews.saving != nil || a.previews.exporting != nil || a.previews.systemAction != nil {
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
	C.SNPHideLargePreview()
	if len(a.previews.items) > 0 {
		a.previews.resumeCountdowns(a, time.Now())
		a.preview.Hide()
	}
	C.SNPBeginSelection(C.double(trigger), mode, C.uintptr_t(a.settings.NativeHandle()))
}

func (a *snipTick) installShortcut(next shortcut) bool {
	status := C.SNPRegisterShortcut(C.uint(next.Key), C.uint(next.Modifiers))
	if status != 0 {
		log.Printf("register shortcut %s: OSStatus %d", next, int(status))
		if a.registered {
			a.status = fmt.Sprintf(localized("Couldn’t register %s. Your previous shortcut still works."), next.displayLabel())
		} else {
			a.status = fmt.Sprintf(localized("Couldn’t register %s. Choose a different shortcut."), next.displayLabel())
		}
		a.settings.Invalidate()
		return false
	}
	a.registered = true
	a.captureItem.SetLabel(localized("Screenshot") + "    " + next.displayLabel())
	return true
}

func (a *snipTick) savePreferences() {
	if err := savePreferences(a.prefsPath, a.prefs); err != nil {
		log.Printf("save preferences: %v", err)
		a.status = localized("Settings took effect but couldn’t be saved.")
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

func (a *snipTick) result(png, thumbPixels []byte, thumbW, thumbH, width, height int, display uint, clipboard clipboardResult, message string) {
	a.capturing = false
	if message != "" {
		log.Print("capture: ", message)
		a.status = localized("Couldn’t take a screenshot. Try again.")
		a.previews.syncWindow(a)
		a.showSettings()
		return
	}

	if a.prefs.CaptureSound {
		C.SNPPlayCaptureSound()
	}
	a.previews.add(a, png, thumbPixels, thumbW, thumbH, width, height, display, clipboard)
}

type clipboardResult = C.SNPClipboardResult

const (
	clipboardSkipped = C.SNPClipboardSkipped
	clipboardCopied  = C.SNPClipboardCopied
	clipboardFailed  = C.SNPClipboardFailed
)

func writeClipboard(png []byte) clipboardResult {
	return C.SNPWriteClipboard(unsafe.Pointer(unsafe.SliceData(png)), C.int(len(png)))
}

func testCopyPNG(kind, width, height int) []byte {
	var n C.size_t
	ptr := C.SNPCopyTestPNG(C.int(kind), C.int(width), C.int(height), &n)
	if ptr == nil || n == 0 {
		return nil
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(n))
}

func testCopyThumbnailRGBA(width, height int) ([]byte, int, int) {
	var tw, th C.int
	var n C.size_t
	ptr := C.SNPCopyTestThumbnailRGBA(C.int(width), C.int(height), &tw, &th, &n)
	if ptr == nil || n == 0 {
		return nil, 0, 0
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, C.int(n)), int(tw), int(th)
}

func testVerifyImageIODecodesPNG(data []byte, wantWidth, wantHeight int) bool {
	if len(data) == 0 {
		return false
	}
	return C.SNPVerifyImageIODecodesPNG(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), C.int(wantWidth), C.int(wantHeight)) != 0
}

//export SNPShortcutPressed
func SNPShortcutPressed(trigger C.double) {
	app.beginCapture(float64(trigger), C.SNPSelectionModeAutomatic)
}

//export SNPShortcutRestoreFailed
func SNPShortcutRestoreFailed(status C.int) {
	log.Printf("restore shortcut %s after menu tracking: OSStatus %d", app.prefs.Shortcut, int(status))
	app.registered = false
	app.captureItem.SetLabel(localized("Screenshot"))
	app.status = fmt.Sprintf(localized("Couldn’t restore %s. Choose a different shortcut."), app.prefs.Shortcut.displayLabel())
	app.settings.Invalidate()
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
	app.status = localized("Include at least one modifier: ⌘, ⌥, or ⌃.")
	app.settings.Invalidate()
}

//export SNPSelectionCancelled
func SNPSelectionCancelled() {
	app.capturing = false
	app.previews.syncWindow(&app)
}

//export SNPSelectionCompletedForText
func SNPSelectionCompletedForText() {
	app.capturing = false
}

//export SNPSelectionFinished
func SNPSelectionFinished(png unsafe.Pointer, pngSize C.int, thumb unsafe.Pointer, thumbW, thumbH, width, height C.int, display C.uint, clipboard C.SNPClipboardResult, message *C.char) {
	var pngBytes []byte
	if png != nil && pngSize > 0 {
		pngBytes = C.GoBytes(png, pngSize)
	}
	var thumbPixels []byte
	if thumb != nil && thumbW > 0 && thumbH > 0 {
		thumbPixels = C.GoBytes(thumb, thumbW*thumbH*4)
	}
	app.result(pngBytes, thumbPixels, int(thumbW), int(thumbH), int(width), int(height), uint(display), clipboard, C.GoString(message))
}
