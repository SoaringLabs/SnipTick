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
	"strings"
	"sync"
	"unsafe"
)

const dnsServiceErrPolicyDenied = -65570

type nativeSyncClipboard struct{}

func (nativeSyncClipboard) ChangeCount() int64 {
	return int64(C.SNPSilentClipboardChangeCount())
}

func (nativeSyncClipboard) WriteSilentPNG(png []byte, expectedChangeCount int64) bool {
	if len(png) == 0 {
		return false
	}
	return bool(C.SNPSilentClipboardWritePNG(
		unsafe.Pointer(unsafe.SliceData(png)),
		C.size_t(len(png)),
		C.long(expectedChangeCount),
	))
}

func (nativeSyncClipboard) WriteSilentText(text string, expectedChangeCount int64) bool {
	if len(text) == 0 {
		return false
	}
	raw := C.CString(text)
	defer C.free(unsafe.Pointer(raw))
	return bool(C.SNPSilentClipboardWriteText(raw, C.size_t(len(text)), C.long(expectedChangeCount)))
}

var (
	bonjourCallbackMu sync.RWMutex
	bonjourCallbacks  deviceSyncDiscoveryCallbacks
)

type nativeDiscovery struct{}

func (*nativeDiscovery) Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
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

func (*nativeDiscovery) Stop() {
	C.SNPDeviceSyncStopBonjour()
	bonjourCallbackMu.Lock()
	bonjourCallbacks = deviceSyncDiscoveryCallbacks{}
	bonjourCallbackMu.Unlock()
}

func (*nativeDiscovery) Rescan(cb deviceSyncDiscoveryCallbacks) {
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

func localComputerName() string {
	raw := C.SNPCopyLocalComputerName()
	if raw == nil {
		return "Mac"
	}
	defer C.free(unsafe.Pointer(raw))
	return sanitizeDeviceName(C.GoString(raw))
}

func localDeviceIcon() string {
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

func startSyncObservers() { C.SNPDeviceSyncStartLifecycleObservers() }
func stopSyncObservers()  { C.SNPDeviceSyncStopLifecycleObservers() }
