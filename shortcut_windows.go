package main

import (
	"fmt"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// Chords are registered with Windows. Raw input is only subscribed while the
// user has selected a double-tap trigger. No timer polls the keyboard.
var (
	registerHotKey     = user32.NewProc("RegisterHotKey")
	unregisterHotKey   = user32.NewProc("UnregisterHotKey")
	registerRawDevices = user32.NewProc("RegisterRawInputDevices")
	getRawInputData    = user32.NewProc("GetRawInputData")
	getKeyState        = user32.NewProc("GetKeyState")
	setWindowsHook     = user32.NewProc("SetWindowsHookExW")
	unhookWindowsHook  = user32.NewProc("UnhookWindowsHookEx")
	callNextHook       = user32.NewProc("CallNextHookEx")
	setSubclass        = comctl32.NewProc("SetWindowSubclass")
	removeSubclass     = comctl32.NewProc("RemoveWindowSubclass")
	defSubclass        = comctl32.NewProc("DefSubclassProc")
	shortcutCallback   = windows.NewCallback(shortcutMessage)
	recorderCallback   = windows.NewCallback(recorderMessage)
	winShortcuts       struct {
		window, hook uintptr
		slots        [5]hotkeySlot
		recording    modifierTaps
		trigger      modifierTaps
	}
)

const modifierTapInterval = 350 * time.Millisecond

type hotkeySlot struct {
	id  uintptr
	key shortcut
}

type modifierTaps struct {
	down, previous    uint32
	pressed, released time.Time
}

func (m *modifierTaps) input(mod uint32, down bool, now time.Time) bool {
	if mod == 0 {
		*m = modifierTaps{}
		return false
	}
	if down {
		if m.down != 0 {
			*m = modifierTaps{}
			return false
		}
		m.down, m.pressed = mod, now
		return false
	}
	if m.down != mod || now.Sub(m.pressed) > modifierTapInterval {
		*m = modifierTaps{}
		return false
	}
	if m.previous == mod && now.Sub(m.released) <= modifierTapInterval {
		*m = modifierTaps{}
		return true
	}
	*m = modifierTaps{previous: mod, released: now}
	return false
}

func nativeModifiers(m uint32) uintptr {
	var flags uintptr = 0x4000 // MOD_NOREPEAT
	if m&modOption != 0 {
		flags |= 1
	}
	if m&modControl != 0 {
		flags |= 2
	}
	if m&modShift != 0 {
		flags |= 4
	}
	if m&modCommand != 0 {
		flags |= 8
	}
	return flags
}
func registerScreenshotShortcut(s shortcut) int {
	if !setWinShortcut(recordingScreenshot, s) {
		return 1
	}
	return 0
}
func registerTranslationShortcut(s shortcut) bool { return setWinShortcut(recordingTranslation, s) }
func registerPinShortcut(s shortcut) bool         { return setWinShortcut(recordingPins, s) }

func setWinShortcut(target recordingTarget, s shortcut) bool {
	w := &winShortcuts
	slot := &w.slots[target]
	if slot.key == s {
		// Clearing an empty shortcut needs no window or OS registration.
		return true
	}
	if w.window == 0 {
		if app.settings == nil {
			return false
		}
		h := app.settings.NativeHandle()
		if ok, _, _ := setSubclass.Call(h, shortcutCallback, 1, 0); ok == 0 {
			return false
		}
		w.window = h
	}
	next := hotkeySlot{key: s}
	if s.DoubleTap {
		if target != recordingScreenshot || !s.valid() || !subscribeTaps(w.window) {
			return false
		}
	} else if s.valid() {
		// Reserve the new chord before releasing the working one.
		next.id = 0x5310 + 2*uintptr(target)
		if next.id == slot.id {
			next.id++
		}
		if ok, _, _ := registerHotKey.Call(w.window, next.id, nativeModifiers(s.Modifiers), uintptr(s.Key)); ok == 0 {
			return false
		}
	}
	if slot.id != 0 {
		unregisterHotKey.Call(w.window, slot.id)
	}
	if slot.key.DoubleTap && !s.DoubleTap {
		subscribeTaps(0)
	}
	if target == recordingScreenshot {
		w.trigger = modifierTaps{}
	}
	*slot = next
	return true
}

func stopWindowsShortcuts() {
	w := &winShortcuts
	stopRecordingShortcut()
	if w.window == 0 {
		return
	}
	for _, s := range w.slots {
		if s.id != 0 {
			unregisterHotKey.Call(w.window, s.id)
		}
		if s.key.DoubleTap {
			subscribeTaps(0)
		}
	}
	removeSubclass.Call(w.window, shortcutCallback, 1)
	clear(w.slots[:])
	w.window = 0
}

type rawDevice struct {
	page, usage uint16
	flags       uint32
	window      uintptr
}

func subscribeTaps(handle uintptr) bool {
	flags := uint32(0x100) // RIDEV_INPUTSINK
	if handle == 0 {
		flags = 1
	} // RIDEV_REMOVE
	devices := [2]rawDevice{{1, 6, flags, handle}, {1, 2, flags, handle}}
	ok, _, _ := registerRawDevices.Call(uintptr(unsafe.Pointer(&devices[0])), 2, unsafe.Sizeof(devices[0]))
	return ok != 0
}

func shortcutMessage(h, msg, wp, lp, id, ref uintptr) uintptr {
	switch msg {
	case 0x0312: // WM_HOTKEY
		for target, slot := range winShortcuts.slots {
			if slot.id == 0 || slot.id != wp {
				continue
			}
			if app.recording != recordingNone {
				if int(app.recording) == target {
					app.stopRecording()
				} else {
					app.recordingFeedback.conflict = true
					app.settings.Invalidate()
				}
				return 0
			}
			switch recordingTarget(target) {
			case recordingScreenshot:
				app.beginCapture(true, selectionAutomatic)
			case recordingTranslation:
				app.beginCapture(true, selectionTranslate)
			case recordingPins:
				app.togglePins()
			}
			return 0
		}
	case 0xff: // WM_INPUT; DefSubclassProc still owns the raw input buffer.
		if app.recording == recordingNone && !app.capturing && app.prefs.Shortcut.DoubleTap && rawModifierTap(lp) {
			app.beginCapture(true, selectionAutomatic)
		}
	case 0x1e: // WM_TIMECHANGE
		calendarOrWakeChanged()
	}
	r, _, _ := defSubclass.Call(h, msg, wp, lp)
	return r
}

func rawModifierTap(handle uintptr) bool {
	// RAWINPUTHEADER is 24 bytes on both supported 64-bit architectures.
	var raw struct {
		kind, size uint32
		device, wp uintptr
		data       [24]byte
	}
	size := uint32(unsafe.Sizeof(raw))
	n, _, _ := getRawInputData.Call(handle, 0x10000003, uintptr(unsafe.Pointer(&raw)), uintptr(unsafe.Pointer(&size)), unsafe.Offsetof(raw.data))
	if uint32(n) == 0xffffffff || n < 40 {
		return false
	}
	if raw.kind == 0 {
		// Button transitions and wheel events interrupt a chord. Movement does not.
		if raw.data[4]|raw.data[5] != 0 {
			winShortcuts.trigger = modifierTaps{}
		}
		return false
	}
	if raw.kind != 1 {
		return false
	}
	mod := keyModifier(uintptr(raw.data[6]))
	if mod != app.prefs.Shortcut.Modifiers {
		mod = 0
	}
	return winShortcuts.trigger.input(mod, raw.data[2]&1 == 0, time.Now())
}

func keyModifier(key uintptr) uint32 {
	switch key {
	case 0x10, 0xa0, 0xa1:
		return modShift
	case 0x11, 0xa2, 0xa3:
		return modControl
	case 0x12, 0xa4, 0xa5:
		return modOption
	case 0x5b, 0x5c:
		return modCommand
	}
	return 0
}
func heldModifiers() uint32 {
	var m uint32
	for _, k := range [...]uintptr{0x10, 0x11, 0x12, 0x5b, 0x5c} {
		if state, _, _ := getKeyState.Call(k); state&0x8000 != 0 {
			m |= keyModifier(k)
		}
	}
	return m
}

func recordShortcut(handle nativeHandle, target recordingTarget) {
	stopRecordingShortcut()
	// Only intercept messages from our own UI thread, while the recorder is
	// visible. Other applications' shortcuts and text input stay untouched.
	h, _, _ := setWindowsHook.Call(3, recorderCallback, 0, uintptr(windows.GetCurrentThreadId()))
	if h == 0 {
		app.recording = recordingNone
		app.status = localized("Try another shortcut")
		return
	}
	winShortcuts.hook = h
}
func stopRecordingShortcut() {
	if winShortcuts.hook != 0 {
		unhookWindowsHook.Call(winShortcuts.hook)
		winShortcuts.hook = 0
	}
	winShortcuts.recording = modifierTaps{}
	winShortcuts.trigger = modifierTaps{}
}

type winMessage struct {
	hwnd    uintptr
	message uint32
	wp, lp  uintptr
	stamp   uint32
	x, y    int32
	private uint32
}

func recorderMessage(code, wp uintptr, m *winMessage) uintptr {
	if code == 0 && wp == 1 && m != nil && app.recording != recordingNone && mygo.FocusedWindow() == app.settings {
		switch m.message {
		case 0x100, 0x101, 0x104, 0x105:
			down := m.message == 0x100 || m.message == 0x104
			key, repeat := m.wp, m.lp&(1<<30) != 0
			m.message = 0
			if !down || !repeat {
				recordWinKey(key, down)
			}
		}
	}
	ret, _, _ := callNextHook.Call(0, code, wp, uintptr(unsafe.Pointer(m)))
	return ret
}

func keyLabel(key uintptr) string {
	if key >= 'A' && key <= 'Z' || key >= '0' && key <= '9' {
		return string(rune(key))
	}
	if key >= 0x70 && key <= 0x87 {
		return fmt.Sprintf("F%d", key-0x70+1)
	}
	return map[uintptr]string{8: "Backspace", 9: "Tab", 13: "Enter", 32: "Space", 33: "Page Up", 34: "Page Down", 35: "End", 36: "Home", 37: "←", 38: "↑", 39: "→", 40: "↓", 44: "Print Screen", 45: "Insert", 46: "Delete", 186: ";", 187: "=", 188: ",", 189: "-", 190: ".", 191: "/", 192: "`", 219: "[", 220: "\\", 221: "]", 222: "'"}[key]
}

func recordWinKey(key uintptr, down bool) {
	target := app.recording
	if key == 0x1b {
		app.stopRecording()
		return
	}
	mods := heldModifiers()
	feedback := shortcutRecordingFeedback{held: mods}
	mod := keyModifier(key)
	now := time.Now()
	tapped := winShortcuts.recording.input(mod, down, now)
	var next shortcut
	switch {
	case mod != 0 && target == recordingScreenshot && tapped:
		next = shortcut{Modifiers: mod, DoubleTap: true}
	case mod != 0:
		if target == recordingScreenshot && !down && winShortcuts.recording.previous != 0 {
			feedback.pending, feedback.pendingUntil = mod, now.Add(modifierTapInterval)
		}
	case !down:
		return
	case target == recordingColor:
		if label := keyLabel(key); mods == 0 && validColorCopyKey(label) {
			app.stopRecording()
			app.setColorCopyKey(label)
			return
		}
		feedback.invalid = true
	default:
		next = shortcut{Key: uint32(key), Modifiers: mods, Label: keyLabel(key)}
		if !next.valid() {
			feedback.invalid = true
		}
	}
	if next.valid() {
		for other, slot := range winShortcuts.slots {
			if other != int(target) && sameChord(next, slot.key) {
				feedback.conflict = true
				break
			}
		}
		if !feedback.conflict && setWinShortcut(target, next) {
			app.stopRecording()
			switch target {
			case recordingScreenshot:
				app.setShortcut(next)
			case recordingPins:
				app.setPinShortcut(next)
			case recordingTranslation:
				app.setTranslationShortcut(next)
			}
			return
		}
		feedback.conflict = true
	}
	app.recordingFeedback = feedback
	app.settings.Invalidate()
}
