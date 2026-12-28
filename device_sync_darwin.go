//go:build darwin && !ios

package main

/*
#cgo LDFLAGS: -framework Network -framework SystemConfiguration
#include <stdlib.h>
#include "device_sync_native.h"
*/
import "C"

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/egoist/mygo"
)

const dnsServiceErrPolicyDenied = -65570

type darwinDeviceSyncClipboard struct{}

func (darwinDeviceSyncClipboard) ChangeCount() int64 {
	return int64(C.SNPSilentClipboardChangeCount())
}

func (darwinDeviceSyncClipboard) WriteSilentPNG(png []byte, expectedChangeCount int64) bool {
	if len(png) == 0 {
		return false
	}
	return bool(C.SNPSilentClipboardWritePNG(
		unsafe.Pointer(unsafe.SliceData(png)),
		C.size_t(len(png)),
		C.long(expectedChangeCount),
	))
}

func (darwinDeviceSyncClipboard) WriteSilentText(text string, expectedChangeCount int64) bool {
	if len(text) == 0 {
		return false
	}
	raw := C.CString(text)
	defer C.free(unsafe.Pointer(raw))
	return bool(C.SNPSilentClipboardWriteText(raw, C.size_t(len(text)), C.long(expectedChangeCount)))
}

var (
	bonjourCallbackMu      sync.RWMutex
	bonjourCallbacks       deviceSyncDiscoveryCallbacks
	activeDeviceSyncEngine atomic.Pointer[deviceSyncEngine]
)

type darwinBonjourDiscovery struct{}

func (darwinBonjourDiscovery) Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
	bonjourCallbackMu.Lock()
	bonjourCallbacks = cb
	bonjourCallbackMu.Unlock()

	cID := C.CString(adv.DeviceID)
	cName := C.CString(adv.Name)
	cIcon := C.CString(adv.Icon)
	defer C.free(unsafe.Pointer(cID))
	defer C.free(unsafe.Pointer(cName))
	defer C.free(unsafe.Pointer(cIcon))

	if code := C.SNPDeviceSyncStartBonjour(cID, cName, cIcon, C.int(adv.Port)); code != 0 {
		return fmt.Errorf("bonjour start error %d", int(code))
	}
	return nil
}

func (darwinBonjourDiscovery) Stop() {
	C.SNPDeviceSyncStopBonjour()
	bonjourCallbackMu.Lock()
	bonjourCallbacks = deviceSyncDiscoveryCallbacks{}
	bonjourCallbackMu.Unlock()
}

func (darwinBonjourDiscovery) Rescan(cb deviceSyncDiscoveryCallbacks) {
	// Drain old Bonjour callbacks before installing the next scan's generation.
	C.SNPDeviceSyncStopBrowse()
	bonjourCallbackMu.Lock()
	bonjourCallbacks = cb
	bonjourCallbackMu.Unlock()
	C.SNPDeviceSyncRescanBonjour()
}

//export SNPDeviceSyncPeerUp
func SNPDeviceSyncPeerUp(cID, cName, cIcon, cAddrsCSV *C.char, port C.int) {
	bonjourCallbackMu.RLock()
	fn := bonjourCallbacks.OnPeerUp
	bonjourCallbackMu.RUnlock()
	if fn == nil || cID == nil || cAddrsCSV == nil || port <= 0 {
		return
	}
	rawAddrs := strings.Split(C.GoString(cAddrsCSV), ",")
	addrs := make([]string, 0, len(rawAddrs))
	for _, addr := range rawAddrs {
		addr = strings.TrimSpace(addr)
		if addr != "" {
			addrs = append(addrs, addr)
		}
	}
	if len(addrs) == 0 {
		return
	}
	fn(discoveredPeer{
		ID:        C.GoString(cID),
		Name:      C.GoString(cName),
		Icon:      C.GoString(cIcon),
		Addresses: addrs,
		Port:      int(port),
	})
}

//export SNPDeviceSyncPeerDown
func SNPDeviceSyncPeerDown(cID *C.char) {
	bonjourCallbackMu.RLock()
	fn := bonjourCallbacks.OnPeerDown
	bonjourCallbackMu.RUnlock()
	if fn == nil || cID == nil {
		return
	}
	fn(C.GoString(cID))
}

//export SNPDeviceSyncDiscoveryError
func SNPDeviceSyncDiscoveryError(code C.int) {
	bonjourCallbackMu.RLock()
	fn := bonjourCallbacks.OnError
	bonjourCallbackMu.RUnlock()
	if fn == nil {
		return
	}
	fn(fmt.Errorf("bonjour error %d", int(code)), int(code) == dnsServiceErrPolicyDenied)
}

//export SNPDeviceSyncWillSleep
func SNPDeviceSyncWillSleep() {
	if eng := activeDeviceSyncEngine.Load(); eng != nil {
		go eng.HandleSleep()
	}
}

//export SNPDeviceSyncNetworkChanged
func SNPDeviceSyncNetworkChanged() {
	if eng := activeDeviceSyncEngine.Load(); eng != nil {
		go eng.HandleNetworkChanged()
	}
}

//export SNPDeviceSyncCanSend
func SNPDeviceSyncCanSend(data unsafe.Pointer, size C.size_t, image C.bool) C.bool {
	eng := activeDeviceSyncEngine.Load()
	if eng == nil || !eng.HasActiveSendablePeers() || data == nil || size > deviceSyncMaxImageBytes {
		return false
	}
	// Borrow the native bytes only for validation, before suppressing Universal Clipboard.
	payload := unsafe.Slice((*byte)(data), int(size))
	return C.bool(syncPayloadEligible(payload, bool(image)))
}

func localMacComputerName() string {
	raw := C.SNPCopyLocalComputerName()
	if raw == nil {
		return "Mac"
	}
	defer C.free(unsafe.Pointer(raw))
	return sanitizeDeviceName(C.GoString(raw))
}

func localMacDeviceIcon() string {
	raw := C.SNPCopyLocalDeviceIcon()
	if raw == nil {
		return deviceIconLaptop
	}
	defer C.free(unsafe.Pointer(raw))
	return sanitizeDeviceIcon(C.GoString(raw))
}

func openLocalNetworkPrivacySettings() {
	C.SNPOpenLocalNetworkSettings()
}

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
			LocalName: localMacComputerName(),
			LocalIcon: localMacDeviceIcon(),
		},
	}
	engine := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      ctrl.snapshot.LocalName,
		LocalIcon:      ctrl.snapshot.LocalIcon,
		IdentityStore:  keychainDeviceIdentityStore{},
		Discovery:      darwinBonjourDiscovery{},
		Clipboard:      darwinDeviceSyncClipboard{},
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

	C.SNPDeviceSyncStartLifecycleObservers()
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
	C.SNPDeviceSyncStopLifecycleObservers()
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
