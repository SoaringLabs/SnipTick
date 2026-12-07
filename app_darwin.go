//go:build darwin && !ios

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Carbon -framework CoreGraphics -framework ImageIO -framework QuartzCore -framework ScreenCaptureKit -lz
#include <stdlib.h>
#include "native.h"
#include "login.h"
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
	prefs              preferences
	prefsPath          string
	settings           *mygo.Window
	preview            *mygo.Window
	tray               *mygo.Tray
	captureItem        *mygo.MenuItem
	version            string
	checking           bool
	updateText         string
	updateWindow       *mygo.Window
	updateRelease      githubRelease
	installingUpdate   bool
	updateProgress     float64
	updateInstallError bool
	updateNotes        string
	updateLinkError    bool
	permission         bool
	capturing          bool
	recording          bool
	registered         bool
	shortcutNeedsInput bool
	quitting           bool
	status             string
	shortcutError      string
	previews           previewStack
	language           string

	loginItemStatus  int
	loginItemEnabled bool
	loginItemFailed  bool
}

var app snipTick

func main() {
	if len(os.Args) == 5 && os.Args[1] == "--install-staged-update" {
		if err := finishStagedUpdate(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			log.Printf("finish update: %v", err)
		}
		return
	}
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
	if isDevelopmentBuild() {
		// Remove any login item registered by earlier development builds.
		if C.SNPLoginItemStatus() != C.SNPLoginNotInstalled && C.SNPSetLoginItemEnabled(0) == 0 {
			log.Print("could not disable the SnipTick Dev login item")
		}
	} else {
		a.initializeLoginItem()
	}
	a.language = settingsLanguageLabel(mygo.App.ChosenLocale())

	a.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: localized(appDisplayName() + " Settings"), Width: settingsWindowWidth, Height: settingsWindowHeight(), UseContentSize: true,
		MinWidth: 400, MinHeight: 260,
		TitleBarStyle: mygo.TitleBarHidden,
		Hidden:        true, DisableMinimize: true, DisableMaximize: true,
		DisableFullScreen: true, Content: ui.View(a.settingsView),
	})
	a.preview = mygo.NewWindow(mygo.WindowOptions{
		Title: localized(appDisplayName() + " Screenshot Preview"), Panel: true, Hidden: true, Frameless: true,
		Width: previewWidth, Height: previewPlaceholderStage + 1 + previewToolbarHeight, DisableResize: true, DisableMove: true,
		Transparent: true, DisableShadow: true,
		Content: ui.View(a.previewView),
	})
	a.settings.OnFocus(func() {
		a.permission = C.SNPHasCaptureAccess() != 0
		a.refreshShortcutPermission()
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
		a.settings.Update(func() { a.beginCapture(false, C.SNPSelectionModeAutomatic) })
	}}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.captureItem,
		{Label: localized("Settings…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(a.showSettings)
		}},
		mygo.Separator(),
		{Label: localized("Quit " + appDisplayName()), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID: appBundleID + ".capture", Icon: trayIcon(), IconIsTemplate: true,
		ToolTip: appDisplayName(), Menu: menu,
	})
	if err != nil {
		log.Fatal(err)
	}

	if current := a.prefs.Shortcut; !current.DoubleTap ||
		(a.prefs.PendingShortcut != nil && bool(C.SNPHasShortcutInputAccess())) {
		a.installShortcut(current)
	}
	a.refreshShortcutPermission()
	if !a.registered {
		a.showSettings()
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.stopRecording()
		a.previews.stopTimer()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.tray.Destroy() })

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--settings":
			a.showSettings()
		case "--update-install-failed":
			a.updateInstallError = true
			a.status = localized("Couldn’t install the update. SnipTick is still on the previous version.")
			a.showSettings()
		}
	}
	a.checkForUpdate(false)
}

func (a *snipTick) showSettings() {
	a.permission = C.SNPHasCaptureAccess() != 0
	a.refreshShortcutPermission()
	a.refreshLoginItem()
	a.settings.Invalidate()
	a.settings.Show()
}

func (a *snipTick) hideSettings() {
	a.stopRecording()
	a.settings.Hide()
}

func (a *snipTick) beginCapture(fromShortcut bool, mode C.SNPSelectionMode) {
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
	C.SNPBeginSelection(C.bool(fromShortcut), mode, C.uintptr_t(a.settings.NativeHandle()))
}

func (a *snipTick) installShortcut(next shortcut) bool {
	status := C.SNPRegisterShortcut(C.uint(next.Key), C.uint(next.Modifiers), C.bool(next.DoubleTap))
	if status != 0 {
		log.Printf("register shortcut %s: OSStatus %d", next, int(status))
		if a.registered {
			a.shortcutError = fmt.Sprintf(localized("Couldn’t register %s. Your previous shortcut still works."), next.displayLabel())
		} else {
			a.shortcutError = fmt.Sprintf(localized("Couldn’t register %s. Choose a different shortcut."), next.displayLabel())
		}
		a.settings.Invalidate()
		return false
	}
	a.registered = true
	a.shortcutError = ""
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
	if next.DoubleTap && !bool(C.SNPHasShortcutInputAccess()) {
		// Keep the working binding until the saved double tap can replace it.
		a.prefs.PendingShortcut = &next
		a.shortcutNeedsInput = true
		a.shortcutError = ""
		a.status = ""
		a.savePreferences()
		return
	}
	if !a.installShortcut(next) {
		return
	}
	a.prefs.Shortcut = next
	a.prefs.PendingShortcut = nil
	a.shortcutNeedsInput = false
	a.status = ""
	a.savePreferences()
}

func (a *snipTick) refreshShortcutPermission() {
	next := a.prefs.selectedShortcut()
	wasWaiting := a.shortcutNeedsInput
	a.shortcutNeedsInput = next.DoubleTap && !bool(C.SNPHasShortcutInputAccess())
	if next.DoubleTap && !a.shortcutNeedsInput && !a.recording &&
		(wasWaiting || !a.registered || a.prefs.PendingShortcut != nil) {
		if a.prefs.PendingShortcut != nil {
			a.setShortcut(next)
		} else {
			a.installShortcut(next)
		}
	}
}

func (a *snipTick) enableGlobalDoubleTap() {
	a.refreshShortcutPermission()
	if a.shortcutNeedsInput {
		C.SNPRequestShortcutInputAccess()
	}
}

func (a *snipTick) beginRecording() {
	a.recording = true
	a.shortcutError = ""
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

//export SNPShortcutPressed
func SNPShortcutPressed() {
	app.beginCapture(true, C.SNPSelectionModeAutomatic)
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
func SNPShortcutRecorded(key, modifiers C.uint, doubleTap C.bool, label *C.char) {
	app.recording = false
	next := shortcut{Key: uint32(key), Modifiers: uint32(modifiers), DoubleTap: bool(doubleTap)}
	if label != nil {
		next.Label = C.GoString(label)
	} else if !next.DoubleTap {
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
	app.status = localized("Use a modifier with another key, or press ⇧, ⌃, ⌥, or ⌘ twice.")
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
