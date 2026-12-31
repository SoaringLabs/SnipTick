package main

import (
	"errors"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// The Windows client uses the same MyGo views and settings as the Mac.
// Keep OS handles and physical pixels out of their layout calculations.
const productionBundleID = "dev.sniptick.windows"

type nativeHandle = uintptr
type selectionMode uint8

const (
	selectionAutomatic selectionMode = iota
	selectionTranslate
)

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	kernel32       = windows.NewLazySystemDLL("kernel32.dll")
	gdi32          = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi         = windows.NewLazySystemDLL("dwmapi.dll")
	shell32        = windows.NewLazySystemDLL("shell32.dll")
	comctl32       = windows.NewLazySystemDLL("comctl32.dll")
	windowsVersion = "0.6.2" // Overridden by the packager.
)

func configureDesktop(a *snipTick) bool {
	mygo.App.SetName(appDisplayName())
	mygo.App.SetVersion(windowsVersion)
	return claimInstance()
}

func desktopVersion() string { return windowsVersion }

func prepareDesktop() settingsPage {
	initWindowsLocale()
	prepareWindowsFonts()
	go pruneStagedInstallers()
	// Let a first launch introduce the shortcut and tray, even when Windows
	// puts a new notification icon into the overflow menu.
	_, err := os.Stat(app.prefsPath)
	first := app.prefsPath != "" && errors.Is(err, os.ErrNotExist)
	if first {
		app.savePreferences()
	}
	roInit := runtimeAPI.NewProc("RoInitialize")
	hr, _, _ := roInit.Call(0)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		currentShare.close()
		stopWindowsShortcuts()
		if !hrFailed(hr) {
			runtimeAPI.NewProc("RoUninitialize").Call()
		}
	})
	mygo.Screen.OnDisplaysChanged(func() {
		stopNativeSelection()
		refitPins()
		if app.preview != nil && len(app.previews.items) > 0 {
			app.previews.syncWindow(&app)
		}
	})
	mygo.Power.OnLockScreen(stopNativeSelection)
	mygo.Power.OnUnlockScreen(calendarOrWakeChanged)
	mygo.App.WhenReady(func() {
		if app.settings == nil {
			return
		}
		watchWorkArea(app.settings, settingsMinimumWidth, settingsMinimumHeight)
		listenForLaunches(&app)
		app.tray.OnClick(func() { app.settings.Update(func() { app.beginCapture(false, selectionAutomatic) }) })
		if len(os.Args) > 1 && os.Args[1] == "--capture" {
			app.beginCapture(false, selectionAutomatic)
		} else if first && len(os.Args) == 1 && !mygo.App.WasOpenedAtLogin() {
			app.openSettingsPage(settingsScreenshot)
		}
	})
	// Start and the installer pass --settings. Pick the page before the
	// first layout so both entry points teach the same capture shortcut
	// without briefly showing General.
	if first {
		return settingsScreenshot
	}
	return settingsGeneral
}

func hasCaptureAccess() bool {
	// GDI works on the current interactive desktop without a permission prompt.
	// A secure desktop or a locked session can still reject an individual grab.
	return true
}

func (a *snipTick) capturePermissionNotice(c *ui.Context) {
	p := snipTickPalette(c)
	ui.Column(c).Padding(11, 13).Radius(dsRadiusMD).Background(p.warningSoft).Border(1, p.warningBorder).Children(func() {
		ui.Text(c, localized("Couldn’t take a screenshot. Try again.")).TextColor(p.warning).Wrap()
	})
}

func disableDevLogin() {
	if mygo.App.OpenAtLogin() {
		_ = mygo.App.SetOpenAtLogin(false)
	}
}
func (a *snipTick) initializeLoginItem() { a.refreshLoginItem() }
func (a *snipTick) refreshLoginItem() {
	a.loginItemEnabled = mygo.App.IsReady() && mygo.App.OpenAtLogin()
}

func (a *snipTick) loginItemView(c *ui.Context) {
	settingsRow(c, localized("Launch at Login"), kubai.Accent("#F46145").Rocket, func(label string) {
		if dsSwitch(c, &a.loginItemEnabled).Label(label).Changed() {
			a.loginItemFailed = mygo.App.SetOpenAtLogin(a.loginItemEnabled) != nil
			a.refreshLoginItem()
			a.settings.Invalidate()
		}
	})
	if a.loginItemFailed {
		ui.Text(c, localized("Couldn’t change the login item. Try again.")).Padding(0, 0, 7).FontSize(12).TextColor(c.Theme().Danger).Wrap()
	}
}

func liveLocalTime(base time.Time) time.Time {
	// Go caches time.Local. A laptop crossing a time zone must still prune
	// history at the new local midnight.
	var tz windows.Timezoneinformation
	mode, err := windows.GetTimeZoneInformation(&tz)
	if err != nil {
		return base.Local()
	}
	bias, name := tz.Bias+tz.StandardBias, windows.UTF16ToString(tz.StandardName[:])
	if mode == 2 {
		bias = tz.Bias + tz.DaylightBias
		name = windows.UTF16ToString(tz.DaylightName[:])
	}
	if _, offset := base.Zone(); offset == -int(bias)*60 {
		return base
	}
	return base.In(time.FixedZone(name, -int(bias)*60))
}

var playSoundW = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")

func playPinAudio(data []byte, _ bool) {
	if len(data) == 0 {
		return
	}
	// Synchronous playback on a worker keeps SND_MEMORY alive for the
	// complete sound. Never block a capture or the window message pump.
	go func() {
		playSoundW.Call(uintptr(unsafe.Pointer(&data[0])), 0, 0x0004|0x0002)
		runtime.KeepAlive(data)
	}()
}
func playCaptureSound() {
	go func() {
		// Honor the user's Windows sound scheme and mute state.
		name, _ := windows.UTF16PtrFromString("SystemNotification")
		if ok, _, _ := playSoundW.Call(uintptr(unsafe.Pointer(name)), 0, 0x10000|0x0002); ok == 0 {
			playPinAudio(pinSound, true)
		}
	}()
}

func windowsWindow(handle uintptr) *mygo.Window {
	for _, w := range mygo.Windows() {
		if w.NativeHandle() == handle {
			return w
		}
	}
	return nil
}

// Only for OS-owned memory returned by Win32, never for a Go heap pointer.
func nativePointer(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}
