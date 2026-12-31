//go:build (darwin && !ios) || windows

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestDeviceSyncSettingsUIStatesAndUnpairConfirmation(t *testing.T) {
	a := snipTick{
		prefs:        defaultPreferences(),
		settingsPage: settingsDevices,
		deviceSync: &deviceSyncController{
			snapshot: deviceSyncSnapshot{
				Enabled:   false,
				LocalName: "Test MacBook Pro",
				LocalIcon: deviceIconLaptop,
			},
		},
	}

	// 1. Default-off empty state in light mode
	view := ui.NewTester(func(c *ui.Context) {
		a.settingsView(c)
	}, settingsWindowWidth, settingsWindowHeight())

	if !view.HasText(localized("Device Sync")) {
		t.Fatal("expected Device Sync sidebar tab")
	}
	if !view.HasText(localized("LAN Device Sync Is Off")) {
		t.Fatal("expected default-off onboarding card")
	}
	if !view.HasText(localized("Turn On & Search Nearby Devices")) {
		t.Fatal("expected Turn On & Search Nearby Devices primary button")
	}
	if !view.HasText(localized("How Sync Works")) {
		t.Fatal("expected sync rules summary section")
	}

	// 2. Populated multi-device state with incoming request + inline outgoing pairing + dark mode
	unpairConfirmed := false
	a.deviceSync.confirmUnpairFn = func(opts mygo.MessageOptions) bool {
		unpairConfirmed = true
		return true
	}
	a.deviceSync.discoveryOpen = true
	a.deviceSync.snapshot = deviceSyncSnapshot{
		Enabled:   true,
		LocalName: "Test MacBook Pro",
		LocalIcon: deviceIconLaptop,
		PairedDevices: []deviceSyncPeerView{
			{ID: "peer-studio", Name: "Studio Mac", Icon: deviceIconStudio, Status: devicePeerOnline, Paused: false},
			{ID: "peer-mini", Name: "Desk Mac mini", Icon: deviceIconMini, Status: devicePeerOnline, Paused: true},
			{ID: "peer-air", Name: "Living Room Air", Icon: deviceIconLaptop, Status: devicePeerOffline, Paused: false},
		},
		NearbyDevices: []deviceSyncNearbyView{
			{ID: "peer-new", Name: "Lab MacBook Pro", Icon: deviceIconLaptop},
		},
		OutgoingPairing: &deviceSyncPairingView{
			Direction:       devicePairingOutgoing,
			State:           devicePairingVerifying,
			PeerID:          "peer-new",
			PeerName:        "Lab MacBook Pro",
			PeerIcon:        deviceIconLaptop,
			Code:            "482915",
			LocalConfirmed:  false,
			RemoteConfirmed: false,
		},
		Notice: &deviceSyncNotice{
			Tone:             deviceNoticeWarning,
			MessageKey:       "Local Network permission is needed to discover and sync with nearby devices.",
			PermissionDenied: true,
		},
	}

	darkView := ui.NewTester(func(c *ui.Context) {
		theme := *c.Theme()
		theme.Dark = true
		c.SetTheme(&theme)
		a.settingsView(c)
	}, settingsWindowWidth, settingsWindowHeight())

	for _, want := range []string{
		"Studio Mac",
		"Desk Mac mini",
		"Living Room Air",
		"Lab MacBook Pro",
		localized("Online"),
		localized("Paused"),
		localized("Offline"),
		localized("Verify 6-Digit Code on Both Devices"),
		localized("Open System Settings"),
	} {
		if !darkView.HasText(want) {
			t.Fatalf("expected text %q in populated dark Device Sync view", want)
		}
	}

	// 3. Unpair confirmation flow removes peer only when confirmed
	a.confirmUnpairDevice(a.deviceSync.snapshot.PairedDevices[0])
	if !unpairConfirmed {
		t.Fatal("expected unpair confirmation dialog to be invoked")
	}
	if len(a.deviceSync.snapshot.PairedDevices) != 2 {
		t.Fatalf("expected 2 paired devices after confirmed unpair, got %d", len(a.deviceSync.snapshot.PairedDevices))
	}

	// 4. Singular English labels (1 nearby Mac found, 1 device · 1 online) and Keychain Retry notice
	a.deviceSync.discoveryOpen = false
	a.deviceSync.snapshot = deviceSyncSnapshot{
		Enabled:   true,
		LocalName: "Test MacBook Pro",
		LocalIcon: deviceIconLaptop,
		PairedDevices: []deviceSyncPeerView{
			{ID: "peer-studio", Name: "Studio Mac", Icon: deviceIconStudio, Status: devicePeerOnline},
		},
		NearbyDevices: []deviceSyncNearbyView{
			{ID: "peer-one", Name: "Nearby Air", Icon: deviceIconLaptop},
		},
		Notice: &deviceSyncNotice{
			Tone:        deviceNoticeWarning,
			MessageKey:  "Couldn’t access the device sync identity in Keychain. Unlock Keychain or check permissions and try again.",
			RetryAction: true,
		},
	}
	singularView := ui.NewTester(func(c *ui.Context) {
		a.settingsView(c)
	}, settingsWindowWidth, settingsWindowHeight())

	for _, want := range []string{
		localized("1 nearby device found"),
		fmt.Sprintf(localized("1 device · %d online"), 1),
		localized("Retry"),
	} {
		if !singularView.HasText(want) {
			t.Fatalf("expected singular/retry text %q in Device Sync view", want)
		}
	}
}

func TestDeviceSyncMoreButtonPrimaryClick(t *testing.T) {
	peer := deviceSyncPeerView{ID: "test", Name: "Test Mac", Status: devicePeerOnline}
	asked := false
	a := snipTick{
		prefs: defaultPreferences(), settingsPage: settingsDevices,
		deviceSync: &deviceSyncController{
			snapshot:        deviceSyncSnapshot{Enabled: true, PairedDevices: []deviceSyncPeerView{peer}},
			confirmUnpairFn: func(mygo.MessageOptions) bool { asked = true; return false },
		},
	}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if view.HasText(localized("Pause")) {
		t.Fatal("pause should only be available in the device menu")
	}
	if err := view.Click(fmt.Sprintf(localized("More actions for %s"), peer.Name)); err != nil {
		t.Fatal(err)
	}
	if !view.HasText(localized("Pause sync with this device")) || !view.HasText(localized("Unpair…")) {
		t.Fatal("primary click did not open device actions")
	}
	if err := view.Click(localized("Unpair…")); err != nil {
		t.Fatal(err)
	}
	if !asked || len(a.deviceSync.snapshot.PairedDevices) != 1 {
		t.Fatal("canceling the confirmation must keep the device paired")
	}

	a.deviceSync.snapshot.PairedDevices[0].Paused = true
	view = ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if view.HasText(localized("Resume")) || !view.HasText(localized("Paused")) {
		t.Fatal("paused device should show its status without a resume button")
	}
	if err := view.Click(fmt.Sprintf(localized("More actions for %s"), peer.Name)); err != nil {
		t.Fatal(err)
	}
	if !view.HasText(localized("Resume sync with this device")) || !view.HasText(localized("Unpair…")) {
		t.Fatal("paused device menu should offer resume and unpair")
	}
}

func TestDeviceSyncNetworkRefreshDoesNotWaitForUI(t *testing.T) {
	ctrl := &deviceSyncController{}
	uiQueue := make(chan func())
	rendered := false
	e := newDeviceSyncEngine(deviceSyncConfig{InitialEnabled: true, ListenAddr: "127.0.0.1:0", OnStateChange: func() {
		ctrl.queueRefresh(func(f func()) { uiQueue <- f }, func() { rendered = true })
	}})
	defer e.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := e.Start(); err != nil {
			t.Error(err)
			return
		}
		e.HandleNetworkChanged()
		if err := e.SetEnabled(false); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("lifecycle blocked on UI")
	}
	select {
	case f := <-uiQueue:
		f()
	case <-time.After(time.Second):
		t.Fatal("missing UI update")
	}
	if !rendered || e.Snapshot().Enabled {
		t.Fatal("expected refresh after shutdown")
	}
}

func TestDeviceSyncFailedPairingSuggestsOtherDirection(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), settingsPage: settingsDevices,
		deviceSync: &deviceSyncController{snapshot: deviceSyncSnapshot{
			Enabled:         true,
			OutgoingPairing: &deviceSyncPairingView{PeerID: "pc", PeerName: "Office PC", State: devicePairingFailed},
		}},
	}
	view := ui.NewTester(a.settingsView, settingsMinimumWidth, settingsWindowHeight())
	if view.HasText(localized("Verifying")) || view.HasText(localized("Same LAN · Ready to pair")) {
		t.Fatal("failed connection still claims pairing is in progress or ready")
	}
	message := fmt.Sprintf(localized("Couldn’t connect to “%s”. Check that both devices are on the same LAN. If retrying fails, close this request and start pairing from the other device."), "Office PC")
	if !view.HasText(message) || !view.HasText(localized("Retry Pairing")) {
		t.Fatal("expected recovery instructions and retry action")
	}
}
