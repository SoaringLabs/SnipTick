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
	"github.com/egoist/mygo"
	"log"
	"time"
	"unsafe"
)

type nativeHandle = C.uintptr_t
type selectionMode = C.SNPSelectionMode

const (
	selectionAutomatic = C.SNPSelectionModeAutomatic
	selectionTranslate = C.SNPSelectionModeTranslate
)

// AppKit owns the native selection lifecycle until process exit.
func stopNativeSelection() {}
func prepareDesktop() settingsPage {
	C.SNPPrepare()
	return settingsGeneral
}
func hasCaptureAccess() bool { return C.SNPHasCaptureAccess() != 0 }
func beginNativeSelection(fromShortcut bool, mode selectionMode, settings nativeHandle, colorKey byte) {
	C.SNPBeginSelection(C.bool(fromShortcut), mode, settings, C.char(colorKey))
}
func registerScreenshotShortcut(next shortcut) int {
	return int(C.SNPRegisterShortcut(C.uint(next.Key), C.uint(next.Modifiers), C.bool(next.DoubleTap)))
}
func registerTranslationShortcut(next shortcut) bool {
	return C.SNPSetTranslationShortcut(C.uint(next.Key), C.uint(next.Modifiers)) == 0
}
func recordShortcut(window nativeHandle, target recordingTarget) {
	C.SNPRecordShortcut(window, C.bool(target == recordingColor), C.bool(target == recordingPins || target == recordingTranslation), C.bool(target == recordingTranslation))
}
func stopRecordingShortcut() { C.SNPStopRecording() }
func playCaptureSound()      { C.SNPPlayCaptureSound() }
func disableDevLogin() {
	if C.SNPLoginItemStatus() != C.SNPLoginNotInstalled && C.SNPSetLoginItemEnabled(0) == 0 {
		log.Print("could not disable the SnipTick Dev login item")
	}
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
func SNPSelectionCancelled() { cancelSelection() }

//export SNPSelectionCompletedForText
func SNPSelectionCompletedForText() { finishSelectionForText() }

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
func SNPSystemCalendarOrWakeChanged() { calendarOrWakeChanged() }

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

//export SNPTranslationShortcutPressed
func SNPTranslationShortcutPressed() {
	app.beginCapture(true, C.SNPSelectionModeTranslate)
}

func desktopVersion() string          { return mygo.App.Version() }
func configureDesktop(*snipTick) bool { return true }
