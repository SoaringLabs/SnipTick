//go:build darwin && !ios

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Carbon -framework CoreGraphics -framework ImageIO -framework QuartzCore -framework ScreenCaptureKit -framework CoreMedia -framework CoreVideo -lz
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
	prefs                         preferences
	prefsPath                     string
	settings                      *mygo.Window
	preview                       *mygo.Window
	tray                          *mygo.Tray
	captureItem                   *mygo.MenuItem
	version                       string
	checking                      bool
	lastUpdateCheck               updateCheck
	updateText                    string
	updateWindow                  *mygo.Window
	updateRelease                 releaseManifest
	installingUpdate              bool
	updateProgress                float64
	updateInstallError            bool
	updateNotes                   updateContent
	updateStarted                 time.Time
	updateLinkError               bool
	permission                    bool
	capturing                     bool
	recording                     recordingTarget
	recordingFeedback             shortcutRecordingFeedback
	registered                    bool
	quitting                      bool
	status                        string
	shortcutError                 string
	translationShortcutError      string
	translationShortcutRegistered bool
	pins                          pinManager
	previews                      previewStack
	recent                        recentCapturesController
	language                      string
	settingsPage                  settingsPage
	settingsPageFocus             bool
	choosingSaveFolder            bool
	ai                            aiSettings
	redactionCodex                *aiCodexPreparation
	translation                   *translationController // Only the reusable, unpinned card.
	translationPins               map[*translationController]struct{}
	codexTranslations             map[chan struct{}]struct{}
	deviceSync                    *deviceSyncController

	loginItemStatus  int
	loginItemEnabled bool
	loginItemFailed  bool
}

var app snipTick

func main() {
	if len(os.Args) == 2 && os.Args[1] == ocrWorkerArg {
		runOCRWorker()
		return
	}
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
	mygo.Theme.SetSource(mygo.ThemeSource(app.prefs.Appearance))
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
	a.initRecentCaptures()
	go localOCR.warm()
	a.initDeviceSync()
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
	a.previews.position = a.prefs.PreviewPosition.normalized()
	a.settingsPage = settingsGeneral

	a.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: localized(appDisplayName() + " Settings"), Width: settingsWindowWidth, Height: settingsWindowHeight(), UseContentSize: true,
		MinWidth: 480, MinHeight: 280,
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
		a.refreshLoginItem()
		a.reconcileRecentCaptures(a.currentLocalTime())
		if a.settingsPage == settingsAI && len(a.ai.detected) == 0 {
			a.findCodexAccount()
		}
		a.settings.Invalidate()
	})
	a.settings.OnBlur(func() {
		a.stopRecording()
		a.maskSettingsAPIKey()
	})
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
	a.initPinMenu()
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.captureItem,
		a.pins.visibility, a.pins.closeAll,
		{Label: localized("Recent Captures"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(func() { a.openSettingsPage(settingsRecent) })
		}},
		mygo.Separator(),
		{Label: localized("Settings…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(func() { a.openSettingsPage(settingsGeneral) })
		}},
		{Label: localized("User Guide ↗"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.settings.Update(func() { a.openWebsite("guide/") })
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

	a.installShortcut(a.prefs.Shortcut)
	if a.prefs.PinShortcut.valid() {
		a.installPinShortcut(a.prefs.PinShortcut)
	}
	if a.prefs.TranslationShortcut.valid() {
		a.installTranslationShortcut(a.prefs.TranslationShortcut)
	}
	if pending := a.prefs.PendingShortcut; pending != nil {
		a.setShortcut(*pending)
	}
	if !a.registered {
		a.openSettingsPage(settingsScreenshot)
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.stopRecording()
		a.cancelAIJobs()
		cancelAllRedactionScans()
		a.cancelRedactionAIPreparation()
		a.previews.stopTimer()
		a.shutdownTranslation()
		a.shutdownPins()
		a.shutdownRecentCaptures()
		a.shutdownDeviceSync()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.tray.Destroy() })

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--settings":
			a.showSettings()
		case "--preview-update":
			if isDevelopmentBuild() {
				a.showUpdatePreview()
				return
			}
		case "--update-install-failed":
			a.updateInstallError = true
			a.status = localized("Couldn’t install the update. SnipTick is still on the previous version.")
			a.showSettings()
		}
	}
	a.checkForUpdate(false)
}

func (a *snipTick) openSettingsPage(page settingsPage) {
	a.selectSettingsPage(page)
	a.showSettings()
}

func (a *snipTick) showSettings() {
	a.permission = C.SNPHasCaptureAccess() != 0
	a.refreshLoginItem()
	a.reconcileRecentCaptures(a.currentLocalTime())
	if a.settingsPage == settingsAI {
		a.findCodexAccount()
	}
	if a.settings != nil {
		a.settings.Invalidate()
		a.settings.Show()
	}
}

func (a *snipTick) hideSettings() {
	a.stopRecording()
	a.cancelCodexAuthorization()
	if a.recent.viewingID != "" {
		C.SNPHideLargePreview()
	}
	a.ai.closeForm()
	a.ai.manualID, a.ai.manualModel = "", ""
	a.ai.adding = false
	a.settings.Hide()
}

func (a *snipTick) maskSettingsAPIKey() {
	if a.ai.keyVisible {
		a.ai.keyVisible = false
		a.settings.Invalidate()
	}
}

func (a *snipTick) beginCapture(fromShortcut bool, mode C.SNPSelectionMode) {
	if a.capturing || a.previews.saving != nil || a.previews.exporting != nil || a.previews.systemAction != nil || a.recent.savingID != "" {
		return
	}
	if !a.permission {
		a.permission = C.SNPHasCaptureAccess() != 0
		if !a.permission {
			a.openSettingsPage(settingsGeneral)
			return
		}
	}
	a.stopRecording()
	cancelAllRedactionScans()
	if mode != C.SNPSelectionModeTranslate {
		a.prepareRedactionAI()
	}
	a.capturing = true
	a.setDeviceSyncCapturing(true)
	a.capturePins(true)
	a.captureTranslation(true)
	a.recent.stopOCRTimer()
	C.SNPHideLargePreview()
	if len(a.previews.items) > 0 {
		a.previews.resumeCountdowns(a, time.Now())
		a.preview.Hide()
	}
	C.SNPBeginSelection(C.bool(fromShortcut), mode, C.uintptr_t(a.settings.NativeHandle()), C.char(a.prefs.ColorCopyKey[0]))
	if mode == C.SNPSelectionModeTranslate && a.capturing {
		a.prepareTranslationShortcut()
	}
}

func sameChord(a, b shortcut) bool {
	return a.valid() && !a.DoubleTap && !b.DoubleTap && a.Key == b.Key && a.Modifiers == b.Modifiers
}

func (a *snipTick) installTranslationShortcut(next shortcut) bool {
	if a.translationShortcutRegistered && sameChord(next, a.prefs.TranslationShortcut) {
		a.translationShortcutError = ""
		a.invalidateSettingsIfReady()
		return true
	}
	if next.DoubleTap || sameChord(next, a.prefs.Shortcut) || sameChord(next, a.prefs.PinShortcut) ||
		C.SNPSetTranslationShortcut(C.uint(next.Key), C.uint(next.Modifiers)) != 0 {
		a.translationShortcutError = localized("Shortcut unavailable. Choose another combination for translation.")
		a.invalidateSettingsIfReady()
		return false
	}
	a.translationShortcutRegistered = next.valid()
	a.translationShortcutError = ""
	return true
}

func (a *snipTick) setTranslationShortcut(next shortcut) {
	if a.installTranslationShortcut(next) {
		a.status = ""
		a.prefs.TranslationShortcut = next
		a.savePreferences()
	}
}

//export SNPTranslationShortcutPressed
func SNPTranslationShortcutPressed() {
	app.beginCapture(true, C.SNPSelectionModeTranslate)
}

func (a *snipTick) installShortcut(next shortcut) bool {
	if a.translationShortcutRegistered && sameChord(next, a.prefs.TranslationShortcut) {
		a.shortcutError = localized("Shortcut already in use.")
		a.invalidateSettingsIfReady()
		return false
	}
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
	a.captureItem.SetBadge(next.displayLabel())
	return true
}

func (a *snipTick) savePreferences() {
	if err := savePreferences(a.prefsPath, a.prefs); err != nil {
		log.Printf("save preferences: %v", err)
		a.status = localized("Settings took effect but couldn’t be saved.")
	}
	if a.settings != nil {
		a.settings.Invalidate()
	}
}

func (a *snipTick) setShortcut(next shortcut) {
	if !a.installShortcut(next) {
		return
	}
	a.prefs.Shortcut = next
	a.prefs.PendingShortcut = nil
	a.status = ""
	a.savePreferences()
}

type recordingTarget uint8

const (
	recordingNone recordingTarget = iota
	recordingScreenshot
	recordingColor
	recordingPins
	recordingTranslation
)

func (a *snipTick) setColorCopyKey(key string) {
	if !validColorCopyKey(key) {
		return
	}
	a.prefs.ColorCopyKey = key
	a.status = ""
	a.savePreferences()
}

func (a *snipTick) beginRecording(target recordingTarget) {
	a.recording = target
	a.recordingFeedback = shortcutRecordingFeedback{}
	if target == recordingScreenshot {
		a.shortcutError = ""
	}
	a.status = ""
	C.SNPRecordShortcut(C.uintptr_t(a.settings.NativeHandle()), C.bool(target == recordingColor), C.bool(target == recordingPins || target == recordingTranslation), C.bool(target == recordingTranslation))
	a.settings.Invalidate()
}

func (a *snipTick) stopRecording() {
	if a.recording != recordingNone {
		C.SNPStopRecording()
		a.recording = recordingNone
		a.settings.Invalidate()
	}
}

func (a *snipTick) result(png, thumbPixels []byte, thumbW, thumbH, width, height int, display uint, clipboard clipboardResult, message string) {
	a.finishCapture()
	a.captureTranslation(false)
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
	if clipboard == clipboardCopied && len(png) > 0 {
		a.notifySyncedScreenshot(png)
	}
	shared := a.recordRecentCapture(png, thumbPixels, thumbW, thumbH, width, height)
	a.previews.add(a, png, thumbPixels, thumbW, thumbH, width, height, display, clipboard, shared)
}

type clipboardResult = C.SNPClipboardResult

const (
	clipboardSkipped = C.SNPClipboardSkipped
	clipboardCopied  = C.SNPClipboardCopied
	clipboardFailed  = C.SNPClipboardFailed
)

func writeClipboard(png []byte) clipboardResult {
	res := C.SNPWriteClipboard(unsafe.Pointer(unsafe.SliceData(png)), C.int(len(png)))
	if res == clipboardCopied && len(png) > 0 {
		app.notifySyncedRecopy(png)
	}
	return res
}

//export SNPRecognizedTextCopiedToClipboard
func SNPRecognizedTextCopiedToClipboard(text *C.char) {
	if text == nil {
		return
	}
	app.notifySyncedOCRText(C.GoString(text))
}

//export SNPColorCopiedToClipboard
func SNPColorCopiedToClipboard(text *C.char) {
	if text == nil {
		return
	}
	app.notifySyncedColor(C.GoString(text))
}

//export SNPShortcutPressed
func SNPShortcutPressed() {
	app.beginCapture(true, C.SNPSelectionModeAutomatic)
}

//export SNPShortcutRestoreFailed
func SNPShortcutRestoreFailed(status C.int) {
	log.Printf("restore shortcut %s after menu tracking: OSStatus %d", app.prefs.Shortcut, int(status))
	app.registered = false
	app.captureItem.SetBadge("")
	app.status = fmt.Sprintf(localized("Couldn’t restore %s. Choose a different shortcut."), app.prefs.Shortcut.displayLabel())
	app.settings.Invalidate()
}

//export SNPShortcutRecorded
func SNPShortcutRecorded(key, modifiers C.uint, doubleTap C.bool, label *C.char) {
	target := app.recording
	app.recording = recordingNone
	if target == recordingColor {
		app.setColorCopyKey(C.GoString(label))
		return
	}
	next := shortcut{Key: uint32(key), Modifiers: uint32(modifiers), DoubleTap: bool(doubleTap)}
	if label != nil {
		next.Label = C.GoString(label)
	} else if !next.DoubleTap {
		next.Label = app.prefs.Shortcut.Label
	}
	if target == recordingTranslation {
		app.setTranslationShortcut(next)
		return
	}
	if target == recordingPins {
		app.setPinShortcut(next)
		return
	}
	app.setShortcut(next)
}

//export SNPShortcutRecordCancelled
func SNPShortcutRecordCancelled() {
	app.stopRecording()
}

//export SNPShortcutRecordingChanged
func SNPShortcutRecordingChanged(held, pending C.uint) {
	if app.recording != recordingScreenshot && app.recording != recordingPins && app.recording != recordingTranslation {
		return
	}
	app.recordingFeedback = shortcutRecordingFeedback{
		conflict:     app.recordingFeedback.conflict && held == 0,
		held:         uint32(held),
		pending:      uint32(pending),
		pendingUntil: time.Now().Add(C.SNP_MODIFIER_TAP_INTERVAL_MS * time.Millisecond),
	}
	app.settings.Invalidate()
}

//export SNPShortcutRecordConflict
func SNPShortcutRecordConflict() {
	app.recordingFeedback.conflict = true
	app.settings.Invalidate()
}

//export SNPShortcutRecordInvalid
func SNPShortcutRecordInvalid() {
	app.recordingFeedback.invalid = true
	app.settings.Invalidate()
}

//export SNPSelectionCancelled
func SNPSelectionCancelled() {
	app.finishCapture()
	app.captureTranslation(false)
	app.cancelRedactionAIPreparation()
	app.previews.syncWindow(&app)
}

//export SNPSelectionCompletedForText
func SNPSelectionCompletedForText() {
	app.finishCapture()
	app.captureTranslation(false)
	app.cancelRedactionAIPreparation()
}

//export SNPSelectionCompletedForTranslation
func SNPSelectionCompletedForTranslation(png unsafe.Pointer, pngSize C.int, display C.uint, anchorX, anchorY, anchorW, anchorH, elapsed C.double) {
	started := time.Now().Add(-time.Duration(float64(elapsed) * float64(time.Second)))
	app.finishCapture()
	app.captureTranslation(false)
	var pngBytes []byte
	if png != nil && pngSize > 0 {
		pngBytes = C.GoBytes(png, pngSize)
	}
	if len(pngBytes) > 0 {
		app.presentTranslationCard(started, pngBytes, uint(display), translationRect{
			X: float64(anchorX),
			Y: float64(anchorY),
			W: float64(anchorW),
			H: float64(anchorH),
		})
	}
	app.cancelRedactionAIPreparation()
}

//export SNPSystemCalendarOrWakeChanged
func SNPSystemCalendarOrWakeChanged() {
	app.handleRecentSystemCalendarOrWake()
	app.handleDeviceSyncWake()
}

//export SNPSelectionFinished
func SNPSelectionFinished(png unsafe.Pointer, pngSize C.int, thumb unsafe.Pointer, thumbW, thumbH, width, height C.int, display C.uint, clipboard C.SNPClipboardResult, message *C.char) {
	app.cancelRedactionAIPreparation()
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
