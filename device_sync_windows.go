package main

import (
	"context"
	"encoding/hex"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/libp2p/zeroconf/v2"
)

var syncOwner atomic.Uintptr
var syncObservers []func()

func startSyncObservers() {
	syncOwner.Store(app.settings.NativeHandle())
	syncObservers = []func(){
		mygo.Power.OnSuspend(func() {
			if e := activeDeviceSyncEngine.Load(); e != nil {
				go e.HandleSleep()
			}
		}),
		mygo.Power.OnResume(calendarOrWakeChanged),
		mygo.Network.OnChanged(func(mygo.NetworkStatus) {
			if e := activeDeviceSyncEngine.Load(); e != nil {
				go e.HandleNetworkChanged()
			}
		}),
	}
}
func stopSyncObservers() {
	syncOwner.Store(0)
	for _, off := range syncObservers {
		off()
	}
	syncObservers = nil
}
func localComputerName() string {
	name, _ := os.Hostname()
	if name == "" {
		return "PC"
	}
	return sanitizeDeviceName(name)
}
func localDeviceIcon() string {
	// The v1 protocol uses the iMac icon for a monitor. Keep the device
	// identity stable when a laptop switches between battery and AC power.
	var status struct {
		AC, Battery, Percentage, Saver byte
		Remaining, Full                uint32
	}
	if ok, _, _ := kernel32.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&status))); ok != 0 && status.Battery == 128 {
		return deviceIconIMac
	}
	return deviceIconLaptop
}

func openLocalNetworkPrivacySettings() { _ = mygo.Shell.OpenExternal("ms-settings:network-status") }

// The engine serializes Start, Rescan and Stop. Only discovery is specific to
// Windows. Pairing, identity verification and the transfer protocol are shared.
type nativeDiscovery struct {
	server *zeroconf.Server
	cancel context.CancelFunc
	adv    deviceSyncAdvertisement
}

func (d *nativeDiscovery) Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
	d.Stop()
	d.adv = adv
	name := adv.Name
	for len(name) > 250 {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	txt := []string{"v=1", "id=" + adv.DeviceID, "name=" + name, "icon=" + adv.Icon}
	server, err := zeroconf.Register("SnipTick-"+adv.DeviceID[:min(len(adv.DeviceID), 16)], deviceSyncServiceType, "local.", adv.Port, txt, nil, zeroconf.TTL(60))
	if err != nil {
		return err
	}
	d.server = server
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	go browseSnipTick(ctx, adv.DeviceID, cb)
	return nil
}

func (d *nativeDiscovery) Stop() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	if d.server != nil {
		d.server.Shutdown()
		d.server = nil
	}
}
func (d *nativeDiscovery) Rescan(cb deviceSyncDiscoveryCallbacks) {
	if err := d.Start(d.adv, cb); err != nil && cb.OnError != nil {
		cb.OnError(err, false)
	}
}

func discoveredEntry(e *zeroconf.ServiceEntry, localID string) (discoveredPeer, bool) {
	var peer discoveredPeer
	if e == nil || e.Port < 1 || e.Port > 65535 {
		return peer, false
	}
	var version string
	for _, entry := range e.Text {
		key, v, _ := strings.Cut(entry, "=")
		switch key {
		case "id":
			peer.ID = v
		case "v":
			version = v
		case "name":
			peer.Name = sanitizeDeviceName(v)
		case "icon":
			peer.Icon = sanitizeDeviceIcon(v)
		}
	}
	if version != "1" || len(peer.ID) != 64 || peer.ID == localID {
		return peer, false
	}
	if _, err := hex.DecodeString(peer.ID); err != nil {
		return peer, false
	}
	for _, addrs := range [][]net.IP{e.AddrIPv4, e.AddrIPv6} {
		for _, ip := range addrs {
			if ip.To16() == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() || ip.To4() == nil && ip.IsLinkLocalUnicast() {
				continue
			}
			peer.Addresses = append(peer.Addresses, ip.String())
		}
	}
	peer.Port = e.Port
	return peer, len(peer.Addresses) > 0
}

func browseSnipTick(ctx context.Context, localID string, cb deviceSyncDiscoveryCallbacks) {
	// The resolver coalesces repeats per browse. Refresh before the service
	// expires, and remove a vanished peer only after two missed refreshes.
	lastSeen := make(map[string]time.Time)
	for ctx.Err() == nil {
		scan, stop := context.WithTimeout(ctx, 30*time.Second)
		entries := make(chan *zeroconf.ServiceEntry, 8)
		done := make(chan error, 1)
		go func() { done <- zeroconf.Browse(scan, deviceSyncServiceType, "local.", entries) }()
		var err error
	loop:
		for {
			select {
			case entry, ok := <-entries:
				if !ok {
					entries = nil
					continue
				}
				if peer, valid := discoveredEntry(entry, localID); valid && ctx.Err() == nil {
					lastSeen[peer.ID] = time.Now()
					if cb.OnPeerUp != nil {
						cb.OnPeerUp(peer)
					}
				}
			case err = <-done:
				break loop
			}
		}
		failed := scan.Err() == nil && err != nil
		stop()
		if ctx.Err() != nil {
			return
		}
		if failed && cb.OnError != nil {
			cb.OnError(err, false)
		}
		for id, seen := range lastSeen {
			if time.Since(seen) >= 65*time.Second {
				delete(lastSeen, id)
				if cb.OnPeerDown != nil {
					cb.OnPeerDown(id)
				}
			}
		}
		if failed {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}
}
