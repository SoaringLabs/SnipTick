//go:build (darwin && !ios) || windows

package main

import (
	"github.com/egoist/mygo"
	"log"
	"sync/atomic"
)

var activeDeviceSyncEngine atomic.Pointer[deviceSyncEngine]

type deviceSyncController struct {
	engine           *deviceSyncEngine
	snapshot         deviceSyncSnapshot
	discoveryOpen    bool
	confirmingUnpair bool
	confirmUnpairFn  func(mygo.MessageOptions) bool
	capturing        atomic.Bool
	quitting         atomic.Bool
	refreshPending   atomic.Bool
}

// Coalesce callbacks without making Bonjour or a lifecycle transition wait for the UI.
// The UI reads the current snapshot when it runs, not a queued (possibly stale) one.
func (ctrl *deviceSyncController) queueRefresh(runOnMain func(func()), refresh func()) {
	if ctrl.refreshPending.Swap(true) {
		return
	}
	go runOnMain(func() {
		ctrl.refreshPending.Store(false)
		refresh()
	})
}

func (a *snipTick) initDeviceSync() {
	ctrl := &deviceSyncController{
		snapshot: deviceSyncSnapshot{
			Enabled:   a.prefs.DeviceSyncEnabled,
			LocalName: localComputerName(),
			LocalIcon: localDeviceIcon(),
		},
	}
	engine := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      ctrl.snapshot.LocalName,
		LocalIcon:      ctrl.snapshot.LocalIcon,
		IdentityStore:  nativeIdentityStore{},
		Discovery:      &nativeDiscovery{},
		Clipboard:      nativeSyncClipboard{},
		InitialEnabled: a.prefs.DeviceSyncEnabled,
		InitialPeers:   a.prefs.PairedDevices,
		CanApplyIncoming: func() bool {
			return !ctrl.quitting.Load() && !ctrl.capturing.Load()
		},
		OnPersistPeers: func(engine *deviceSyncEngine) {
			mygo.RunOnMain(func() {
				if a.quitting || a.deviceSync != ctrl {
					return
				}
				a.prefs.DeviceSyncEnabled, a.prefs.PairedDevices = engine.persistenceSnapshot()
				a.savePreferences()
			})
		},
		OnStateChange: func() {
			ctrl.queueRefresh(mygo.RunOnMain, func() {
				if a.quitting || a.deviceSync != ctrl {
					return
				}
				ctrl.snapshot = ctrl.engine.Snapshot()
				if ctrl.snapshot.JustPairedID != "" {
					ctrl.discoveryOpen = false
				}
				a.invalidateSettingsIfReady()
			})
		},
	})
	ctrl.engine = engine
	ctrl.snapshot = engine.Snapshot()
	a.deviceSync = ctrl
	activeDeviceSyncEngine.Store(engine)

	startSyncObservers()
	if err := engine.Start(); err != nil {
		log.Printf("device sync: start: %v", err)
	}
	ctrl.snapshot = engine.Snapshot()
}

func (a *snipTick) setDeviceSyncCapturing(active bool) {
	if a.deviceSync != nil {
		a.deviceSync.capturing.Store(active)
	}
}

func (a *snipTick) shutdownDeviceSync() {
	if a.deviceSync != nil {
		a.deviceSync.quitting.Store(true)
	}
	activeDeviceSyncEngine.Store(nil)
	stopSyncObservers()
	if a.deviceSync != nil && a.deviceSync.engine != nil {
		a.deviceSync.engine.Close()
	}
}

func (a *snipTick) handleDeviceSyncWake() {
	if eng := activeDeviceSyncEngine.Load(); eng != nil {
		go eng.HandleWake()
	}
}

func (a *snipTick) notifySyncedScreenshot(png []byte) {
	if a.deviceSync != nil && a.deviceSync.engine != nil && len(png) > 0 {
		a.deviceSync.engine.BroadcastScreenshot(png)
	}
}

func (a *snipTick) notifySyncedRecopy(png []byte) {
	if a.deviceSync != nil && a.deviceSync.engine != nil && len(png) > 0 {
		a.deviceSync.engine.BroadcastRecopy(png)
	}
}

func (a *snipTick) notifySyncedOCRText(text string) {
	if a.deviceSync != nil && a.deviceSync.engine != nil && text != "" {
		a.deviceSync.engine.BroadcastOCRText(text)
	}
}

func (a *snipTick) notifySyncedColor(text string) {
	if a.deviceSync != nil && a.deviceSync.engine != nil && text != "" {
		a.deviceSync.engine.BroadcastColor(text)
	}
}
