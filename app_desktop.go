//go:build (darwin && !ios) || windows

package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

// All app state belongs to the main thread. The capture backend encodes PNG data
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
	updateBusy                    bool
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
	if handlePlatformArguments(os.Args) {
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
	if !configureDesktop(&app) {
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.Theme.SetSource(mygo.ThemeSource(app.prefs.Appearance))
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(app.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *snipTick) ready() {
	a.settingsPage = prepareDesktop()
	go pruneScreenshotDragCache()
	go pruneScreenshotActionCache()
	a.initRecentCaptures()
	go localOCR.warm()
	a.version = desktopVersion()
	a.permission = hasCaptureAccess()
	if isDevelopmentBuild() {
		disableDevLogin()
	} else {
		a.initializeLoginItem()
	}
	a.language = settingsLanguageLabel(mygo.App.ChosenLocale())
	a.previews.position = a.prefs.PreviewPosition.normalized()

	width, height, position := initialSettingsPlacement()
	a.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: localized(appDisplayName() + " Settings"), Width: width, Height: height, Position: position, UseContentSize: true,
		MinWidth: settingsMinimumWidth, MinHeight: settingsMinimumHeight,
		TitleBarStyle: mygo.TitleBarHidden,
		Hidden:        true, HideWindowButtons: customSettingsCaption, DisableMinimize: !customSettingsCaption, DisableMaximize: !customSettingsCaption,
		DisableFullScreen: true, Content: ui.View(a.settingsView),
	})
	a.preview = mygo.NewWindow(mygo.WindowOptions{
		Title: localized(appDisplayName() + " Screenshot Preview"), Panel: true, Hidden: true, Frameless: true,
		Width: previewWidth, Height: previewPlaceholderStage + 1 + previewToolbarHeight, DisableResize: true, DisableMove: true,
		Transparent: true, DisableShadow: true,
		Content: ui.View(a.previewView),
	})
	a.initDeviceSync()
	a.settings.OnFocus(func() {
		a.permission = hasCaptureAccess()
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
		a.settings.Update(func() { a.beginCapture(false, selectionAutomatic) })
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
		stopNativeSelection()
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
	a.permission = hasCaptureAccess()
	a.refreshLoginItem()
	a.reconcileRecentCaptures(a.currentLocalTime())
	if a.settingsPage == settingsAI {
		a.findCodexAccount()
	}
	if a.settings != nil {
		a.settings.Invalidate()
		if customSettingsCaption && a.settings.IsMinimized() {
			a.settings.Restore()
		}
		a.settings.Show()
	}
}

func (a *snipTick) hideSettings() {
	a.stopRecording()
	a.cancelCodexAuthorization()
	if a.recent.viewingID != "" {
		hideLargePreview()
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

func (a *snipTick) beginCapture(fromShortcut bool, mode selectionMode) {
	if a.capturing || a.previews.saving != nil || a.previews.exporting != nil || a.previews.systemAction != nil || a.recent.savingID != "" {
		return
	}
	if !a.permission {
		a.permission = hasCaptureAccess()
		if !a.permission {
			a.openSettingsPage(settingsGeneral)
			return
		}
	}
	a.stopRecording()
	cancelAllRedactionScans()
	if mode != selectionTranslate {
		a.prepareRedactionAI()
	}
	a.capturing = true
	a.setDeviceSyncCapturing(true)
	a.capturePins(true)
	a.captureTranslation(true)
	a.recent.stopOCRTimer()
	hideLargePreview()
	if len(a.previews.items) > 0 {
		a.previews.resumeCountdowns(a, time.Now())
		a.preview.Hide()
	}
	beginNativeSelection(fromShortcut, mode, nativeHandle(a.settings.NativeHandle()), a.prefs.ColorCopyKey[0])
	if mode == selectionTranslate && a.capturing {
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
		!registerTranslationShortcut(next) {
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

func (a *snipTick) installShortcut(next shortcut) bool {
	if a.translationShortcutRegistered && sameChord(next, a.prefs.TranslationShortcut) {
		a.shortcutError = localized("Shortcut already in use.")
		a.invalidateSettingsIfReady()
		return false
	}
	status := registerScreenshotShortcut(next)
	if status != 0 {
		log.Printf("register shortcut %s: status %d", next, int(status))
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
	recordShortcut(nativeHandle(a.settings.NativeHandle()), target)
	a.settings.Invalidate()
}

func (a *snipTick) stopRecording() {
	if a.recording != recordingNone {
		stopRecordingShortcut()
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
		playCaptureSound()
	}
	if clipboard == clipboardCopied && len(png) > 0 {
		a.notifySyncedScreenshot(png)
	}
	shared := a.recordRecentCapture(png, thumbPixels, thumbW, thumbH, width, height)
	a.previews.add(a, png, thumbPixels, thumbW, thumbH, width, height, display, clipboard, shared)
}

func cancelSelection() {
	app.finishCapture()
	app.captureTranslation(false)
	app.cancelRedactionAIPreparation()
	app.previews.syncWindow(&app)
}
func finishSelectionForText() {
	app.finishCapture()
	app.captureTranslation(false)
	app.cancelRedactionAIPreparation()
}
func calendarOrWakeChanged() {
	app.handleRecentSystemCalendarOrWake()
	app.handleDeviceSyncWake()
}
