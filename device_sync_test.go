package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type memIdentityStore struct {
	mu   sync.Mutex
	seed []byte
}

func (s *memIdentityStore) LoadSeed() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.seed) == 0 {
		return nil, errSyncIdentityNotFound
	}
	return bytes.Clone(s.seed), nil
}

func (s *memIdentityStore) SaveSeed(seed []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seed = bytes.Clone(seed)
	return nil
}

type clipboardEvent struct {
	kind string
	data []byte
}

type mockSyncClipboard struct {
	mu          sync.Mutex
	changeCount int64
	lastKind    string
	lastData    []byte
	events      []clipboardEvent
	onCheck     func() // optional hook triggered when ChangeCount is read (for in-flight race tests)
}

func (c *mockSyncClipboard) ChangeCount() int64 {
	c.mu.Lock()
	count := c.changeCount
	hook := c.onCheck
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return count
}

func (c *mockSyncClipboard) WriteSilentPNG(png []byte, expectedChangeCount int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.changeCount != expectedChangeCount {
		return false
	}
	c.changeCount++
	c.lastKind = syncContentPNG
	c.lastData = bytes.Clone(png)
	c.events = append(c.events, clipboardEvent{kind: syncContentPNG, data: bytes.Clone(png)})
	return true
}

func (c *mockSyncClipboard) WriteSilentText(text string, expectedChangeCount int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.changeCount != expectedChangeCount {
		return false
	}
	c.changeCount++
	c.lastKind = syncContentText
	c.lastData = []byte(text)
	c.events = append(c.events, clipboardEvent{kind: syncContentText, data: []byte(text)})
	return true
}

func (c *mockSyncClipboard) simulateLocalCopy(text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changeCount++
	c.lastKind = syncContentText
	c.lastData = []byte(text)
}

func (c *mockSyncClipboard) snapshotEvents() []clipboardEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.events)
}

func (c *mockSyncClipboard) lastText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastKind != syncContentText {
		return ""
	}
	return string(c.lastData)
}

// memDiscoveryHub simulates a shared local network for multi-node localhost tests.
type memDiscoveryHub struct {
	mu    sync.Mutex
	nodes map[*memDiscoveryClient]deviceSyncAdvertisement
}

func newMemDiscoveryHub() *memDiscoveryHub {
	return &memDiscoveryHub{
		nodes: make(map[*memDiscoveryClient]deviceSyncAdvertisement),
	}
}

func (h *memDiscoveryHub) newClient() *memDiscoveryClient {
	return &memDiscoveryClient{hub: h}
}

type memDiscoveryClient struct {
	hub    *memDiscoveryHub
	mu     sync.Mutex
	active bool
	cb     deviceSyncDiscoveryCallbacks
}

func (c *memDiscoveryClient) Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
	c.mu.Lock()
	c.active = true
	c.cb = cb
	c.mu.Unlock()

	c.hub.mu.Lock()
	existing := make([]struct {
		client *memDiscoveryClient
		adv    deviceSyncAdvertisement
	}, 0, len(c.hub.nodes))
	for other, otherAdv := range c.hub.nodes {
		if other != c {
			existing = append(existing, struct {
				client *memDiscoveryClient
				adv    deviceSyncAdvertisement
			}{other, otherAdv})
		}
	}
	c.hub.nodes[c] = adv
	c.hub.mu.Unlock()

	selfPeer := discoveredPeer{
		ID:        adv.DeviceID,
		Name:      adv.Name,
		Icon:      adv.Icon,
		Addresses: []string{"127.0.0.1"},
		Port:      adv.Port,
	}
	for _, entry := range existing {
		entry.client.notifyUp(selfPeer)
		c.notifyUp(discoveredPeer{
			ID:        entry.adv.DeviceID,
			Name:      entry.adv.Name,
			Icon:      entry.adv.Icon,
			Addresses: []string{"127.0.0.1"},
			Port:      entry.adv.Port,
		})
	}
	return nil
}

func (c *memDiscoveryClient) Stop() {
	c.mu.Lock()
	c.active = false
	c.cb = deviceSyncDiscoveryCallbacks{}
	c.mu.Unlock()

	c.hub.mu.Lock()
	adv, existed := c.hub.nodes[c]
	delete(c.hub.nodes, c)
	others := make([]*memDiscoveryClient, 0, len(c.hub.nodes))
	for other := range c.hub.nodes {
		others = append(others, other)
	}
	c.hub.mu.Unlock()

	if existed {
		for _, other := range others {
			other.notifyDown(adv.DeviceID)
		}
	}
}

func (c *memDiscoveryClient) Rescan(cb deviceSyncDiscoveryCallbacks) {
	c.mu.Lock()
	c.cb = cb
	c.mu.Unlock()
	c.hub.mu.Lock()
	peers := make([]discoveredPeer, 0, len(c.hub.nodes))
	for other, adv := range c.hub.nodes {
		if other != c {
			peers = append(peers, discoveredPeer{
				ID:        adv.DeviceID,
				Name:      adv.Name,
				Icon:      adv.Icon,
				Addresses: []string{"127.0.0.1"},
				Port:      adv.Port,
			})
		}
	}
	c.hub.mu.Unlock()
	for _, peer := range peers {
		c.notifyUp(peer)
	}
}

func (c *memDiscoveryClient) notifyUp(peer discoveredPeer) {
	c.mu.Lock()
	active, fn := c.active, c.cb.OnPeerUp
	c.mu.Unlock()
	if active && fn != nil {
		go fn(peer)
	}
}

func (c *memDiscoveryClient) notifyDown(peerID string) {
	c.mu.Lock()
	active, fn := c.active, c.cb.OnPeerDown
	c.mu.Unlock()
	if active && fn != nil {
		go fn(peerID)
	}
}

type testSyncNode struct {
	name          string
	engine        *deviceSyncEngine
	clipboard     *mockSyncClipboard
	idStore       *memIdentityStore
	persistedMu   sync.Mutex
	persistedOn   bool
	persistedList []pairedDevice
}

func newTestSyncNode(t *testing.T, hub *memDiscoveryHub, name, icon string, enabled bool, idStore *memIdentityStore, initialPeers []pairedDevice) *testSyncNode {
	t.Helper()
	if idStore == nil {
		idStore = &memIdentityStore{}
	}
	node := &testSyncNode{
		name:      name,
		clipboard: &mockSyncClipboard{},
		idStore:   idStore,
	}
	node.engine = newDeviceSyncEngine(deviceSyncConfig{
		LocalName:       name,
		LocalIcon:       icon,
		ListenAddr:      "127.0.0.1:0",
		IdentityStore:   idStore,
		Discovery:       hub.newClient(),
		Clipboard:       node.clipboard,
		InitialEnabled:  enabled,
		InitialPeers:    initialPeers,
		PairingTimeout:  5 * time.Second,
		Keepalive:       2 * time.Second,
		ReadIdleTimeout: 6 * time.Second,
		ReconnectBase:   40 * time.Millisecond,
		ReconnectMax:    200 * time.Millisecond,
		DialJitter:      30 * time.Millisecond,
		OnPersistPeers: func(engine *deviceSyncEngine) {
			node.persistedMu.Lock()
			node.persistedOn, node.persistedList = engine.persistenceSnapshot()
			node.persistedMu.Unlock()
		},
	})
	if err := node.engine.Start(); err != nil {
		t.Fatalf("start node %s: %v", name, err)
	}
	t.Cleanup(func() { node.engine.Close() })
	return node
}

func (n *testSyncNode) persistedPeers() []pairedDevice {
	n.persistedMu.Lock()
	defer n.persistedMu.Unlock()
	return slices.Clone(n.persistedList)
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func pairNodes(t *testing.T, a, b *testSyncNode) {
	t.Helper()
	beforeA := len(a.engine.Snapshot().PairedDevices)
	beforeB := len(b.engine.Snapshot().PairedDevices)
	waitForCondition(t, 2*time.Second, "A discovers B", func() bool {
		return slices.ContainsFunc(a.engine.Snapshot().NearbyDevices, func(n deviceSyncNearbyView) bool {
			return n.ID == b.engine.DeviceID()
		})
	})
	if err := a.engine.StartPairing(b.engine.DeviceID()); err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	var codeA, codeB string
	waitForCondition(t, 2*time.Second, "both sides derive 6-digit SAS", func() bool {
		sa := a.engine.Snapshot()
		sb := b.engine.Snapshot()
		if sa.OutgoingPairing != nil && len(sa.OutgoingPairing.Code) == 6 &&
			sb.IncomingPairing != nil && len(sb.IncomingPairing.Code) == 6 {
			codeA = sa.OutgoingPairing.Code
			codeB = sb.IncomingPairing.Code
			return true
		}
		return false
	})
	if codeA != codeB {
		t.Fatalf("SAS code mismatch between legitimate peers: A=%q B=%q", codeA, codeB)
	}
	if err := a.engine.ConfirmPairing(); err != nil {
		t.Fatalf("A confirm: %v", err)
	}
	// Only A confirmed: neither side must persist trust yet.
	time.Sleep(40 * time.Millisecond)
	if len(a.engine.Snapshot().PairedDevices) != beforeA || len(b.engine.Snapshot().PairedDevices) != beforeB {
		t.Fatalf("trust persisted before mutual confirmation: A=%d (was %d) B=%d (was %d)",
			len(a.engine.Snapshot().PairedDevices), beforeA, len(b.engine.Snapshot().PairedDevices), beforeB)
	}
	if err := b.engine.ConfirmPairing(); err != nil {
		t.Fatalf("B confirm: %v", err)
	}
	waitForCondition(t, 3*time.Second, "A and B paired and online", func() bool {
		return peerStatus(a.engine.Snapshot(), b.engine.DeviceID()) == devicePeerOnline &&
			peerStatus(b.engine.Snapshot(), a.engine.DeviceID()) == devicePeerOnline
	})
}

func peerStatus(snap deviceSyncSnapshot, peerID string) deviceSyncPeerStatus {
	for _, dev := range snap.PairedDevices {
		if dev.ID == peerID {
			return dev.Status
		}
	}
	return devicePeerOffline
}

func validTestPNG(tag string) []byte {
	return append(bytes.Clone(pngMagicHeader), []byte("IHDR-test-png-"+tag)...)
}

func TestDeviceSyncDefaultOffAndToggleLifecycle(t *testing.T) {
	prefs := defaultPreferences()
	if prefs.DeviceSyncEnabled {
		t.Fatal("DeviceSyncEnabled must default to false")
	}
	if len(prefs.PairedDevices) != 0 {
		t.Fatalf("PairedDevices must default empty, got %d", len(prefs.PairedDevices))
	}

	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "MacBook Pro A", deviceIconLaptop, false, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac Studio B", deviceIconStudio, true, nil, nil)

	if nodeA.engine.ListenPort() != 0 {
		t.Fatalf("disabled node opened listener on port %d", nodeA.engine.ListenPort())
	}
	time.Sleep(40 * time.Millisecond)
	if len(nodeB.engine.Snapshot().NearbyDevices) != 0 {
		t.Fatalf("disabled node should not be visible on LAN, B saw %+v", nodeB.engine.Snapshot().NearbyDevices)
	}

	if err := nodeA.engine.SetEnabled(true); err != nil {
		t.Fatalf("enable A: %v", err)
	}
	if nodeA.engine.ListenPort() == 0 {
		t.Fatal("enabled node did not bind a TCP port")
	}
	waitForCondition(t, 2*time.Second, "B discovers A after enable", func() bool {
		return len(nodeB.engine.Snapshot().NearbyDevices) == 1
	})

	if err := nodeA.engine.SetEnabled(false); err != nil {
		t.Fatalf("disable A: %v", err)
	}
	if nodeA.engine.ListenPort() != 0 {
		t.Fatal("disabling node did not close listener")
	}
	waitForCondition(t, 2*time.Second, "B removes A after disable", func() bool {
		return len(nodeB.engine.Snapshot().NearbyDevices) == 0
	})
}

func TestDeviceSyncPairingMutualConfirmAndRestartPersistence(t *testing.T) {
	hub := newMemDiscoveryHub()
	idStoreA := &memIdentityStore{}
	idStoreB := &memIdentityStore{}

	nodeA := newTestSyncNode(t, hub, "MacBook Pro A", deviceIconLaptop, true, idStoreA, nil)
	nodeB := newTestSyncNode(t, hub, "Mac Studio B", deviceIconStudio, true, idStoreB, nil)

	pairNodes(t, nodeA, nodeB)

	peersA := nodeA.persistedPeers()
	peersB := nodeB.persistedPeers()
	if len(peersA) != 1 || len(peersB) != 1 {
		t.Fatalf("expected 1 persisted peer each, got A=%d B=%d", len(peersA), len(peersB))
	}

	// Shut down both nodes and restart from persisted identity + paired peers.
	nodeA.engine.Close()
	nodeB.engine.Close()

	nodeA2 := newTestSyncNode(t, hub, "MacBook Pro A", deviceIconLaptop, true, idStoreA, peersA)
	nodeB2 := newTestSyncNode(t, hub, "Mac Studio B", deviceIconStudio, true, idStoreB, peersB)

	waitForCondition(t, 3*time.Second, "restarted nodes auto-reconnect", func() bool {
		return peerStatus(nodeA2.engine.Snapshot(), nodeB2.engine.DeviceID()) == devicePeerOnline &&
			peerStatus(nodeB2.engine.Snapshot(), nodeA2.engine.DeviceID()) == devicePeerOnline
	})

	nodeA2.engine.BroadcastColor("#5145CD")
	waitForCondition(t, 2*time.Second, "B2 receives color after restart", func() bool {
		return nodeB2.clipboard.lastText() == "#5145CD"
	})
}

func TestDeviceSyncPairingRejectCancelAndTimeout(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, true, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconMini, true, nil, nil)

	waitForCondition(t, 2*time.Second, "A discovers B", func() bool {
		return len(nodeA.engine.Snapshot().NearbyDevices) == 1
	})

	// 1. Remote rejects incoming pairing.
	if err := nodeA.engine.StartPairing(nodeB.engine.DeviceID()); err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	waitForCondition(t, 2*time.Second, "B receives pairing request", func() bool {
		return nodeB.engine.Snapshot().IncomingPairing != nil
	})
	nodeB.engine.CancelPairing()
	waitForCondition(t, 2*time.Second, "A sees rejected state", func() bool {
		p := nodeA.engine.Snapshot().OutgoingPairing
		return p != nil && p.State == devicePairingRejected
	})
	if len(nodeA.engine.Snapshot().PairedDevices) != 0 || len(nodeB.engine.Snapshot().PairedDevices) != 0 {
		t.Fatal("rejected pairing must not persist trust")
	}
	nodeA.engine.CancelPairing()

	// 2. Initiator cancels after local confirm (remote hasn't confirmed).
	if err := nodeA.engine.StartPairing(nodeB.engine.DeviceID()); err != nil {
		t.Fatalf("StartPairing #2: %v", err)
	}
	waitForCondition(t, 2*time.Second, "both verifying #2", func() bool {
		return nodeA.engine.Snapshot().OutgoingPairing != nil &&
			len(nodeA.engine.Snapshot().OutgoingPairing.Code) == 6 &&
			nodeB.engine.Snapshot().IncomingPairing != nil
	})
	nodeA.engine.CancelPairing()
	waitForCondition(t, 2*time.Second, "B clears cancelled request", func() bool {
		return nodeB.engine.Snapshot().IncomingPairing == nil
	})
	if len(nodeA.engine.Snapshot().PairedDevices) != 0 || len(nodeB.engine.Snapshot().PairedDevices) != 0 {
		t.Fatal("cancelled pairing must not persist trust")
	}

	// 3. Pairing timeout clears session without trusting.
	shortNode := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      "Short Timeout Mac",
		LocalIcon:      deviceIconLaptop,
		ListenAddr:     "127.0.0.1:0",
		IdentityStore:  &memIdentityStore{},
		Discovery:      hub.newClient(),
		Clipboard:      &mockSyncClipboard{},
		InitialEnabled: true,
		PairingTimeout: 120 * time.Millisecond,
	})
	if err := shortNode.Start(); err != nil {
		t.Fatalf("start shortNode: %v", err)
	}
	defer shortNode.Close()

	waitForCondition(t, 2*time.Second, "shortNode discovers B", func() bool {
		return slices.ContainsFunc(shortNode.Snapshot().NearbyDevices, func(n deviceSyncNearbyView) bool {
			return n.ID == nodeB.engine.DeviceID()
		})
	})
	if err := shortNode.StartPairing(nodeB.engine.DeviceID()); err != nil {
		t.Fatalf("StartPairing timeout case: %v", err)
	}
	waitForCondition(t, 2*time.Second, "shortNode pairing times out", func() bool {
		p := shortNode.Snapshot().OutgoingPairing
		return p != nil && p.State == devicePairingRejected
	})
	if len(shortNode.Snapshot().PairedDevices) != 0 {
		t.Fatal("timed-out pairing must not persist trust")
	}
}

func TestDeviceSyncTrustBoundariesUnpairAndMITMDetection(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, true, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)
	rogue := newTestSyncNode(t, hub, "Rogue Mac", deviceIconLaptop, true, nil, nil)

	pairNodes(t, nodeA, nodeB)

	// 1. Untrusted rogue peer dialing nodeA on sync ALPN must be rejected at TLS handshake.
	rogueID, err := generateDeviceIdentity()
	if err != nil {
		t.Fatalf("generate rogue identity: %v", err)
	}
	dialCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		MaxVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{rogueID.cert},
		InsecureSkipVerify: true,
		NextProtos:         []string{deviceSyncALPN},
	}
	conn, err := dialPeerAddresses(dialCtx, []string{"127.0.0.1"}, nodeA.engine.ListenPort(), tlsCfg)
	if err == nil {
		// In TLS 1.3, server alert after client Finished may surface on the first read.
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, _, readErr := readSyncFrame(conn)
		_ = conn.Close()
		if readErr == nil {
			t.Fatal("untrusted rogue peer was accepted on sync ALPN")
		}
	}

	// 2. Active MITM proxy between rogue and nodeA on pairing ALPN produces different 6-digit SAS codes.
	mitmID, err := generateDeviceIdentity()
	if err != nil {
		t.Fatalf("generate mitm identity: %v", err)
	}
	mitmLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("mitm listen: %v", err)
	}
	defer mitmLn.Close()

	clientSideCodeCh := make(chan string, 1)
	serverSideCodeCh := make(chan string, 1)
	go func() {
		rawIn, err := mitmLn.Accept()
		if err != nil {
			return
		}
		defer rawIn.Close()
		// MITM terminates TLS with client (rogue) using mitmID cert.
		srvIn := tls.Server(rawIn, &tls.Config{
			MinVersion:   tls.VersionTLS13,
			MaxVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{mitmID.cert},
			ClientAuth:   tls.RequireAnyClientCert,
			NextProtos:   []string{devicePairALPN},
		})
		if err := srvIn.Handshake(); err != nil {
			return
		}
		// MITM opens separate TLS connection to nodeA using mitmID cert.
		rawOut, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", nodeA.engine.ListenPort()))
		if err != nil {
			return
		}
		defer rawOut.Close()
		cliOut := tls.Client(rawOut, &tls.Config{
			MinVersion:         tls.VersionTLS13,
			MaxVersion:         tls.VersionTLS13,
			Certificates:       []tls.Certificate{mitmID.cert},
			InsecureSkipVerify: true,
			NextProtos:         []string{devicePairALPN},
		})
		if err := cliOut.Handshake(); err != nil {
			return
		}
		// Relay PairHello from client -> server.
		mt, body, err := readSyncFrame(srvIn)
		if err != nil {
			return
		}
		_ = writeSyncFrame(cliOut, mt, body)
		mt2, body2, err := readSyncFrame(cliOut)
		if err != nil {
			return
		}
		_ = writeSyncFrame(srvIn, mt2, body2)

		pubA, _, _ := extractVerifiedPeerFromState(cliOut.ConnectionState())
		codeServerLeg, _, _ := derivePairingSAS(cliOut.ConnectionState(), mitmID.publicKey, pubA)
		serverSideCodeCh <- codeServerLeg
		time.Sleep(150 * time.Millisecond)
	}()

	// Client (rogue) dials MITM believing it is pairing.
	go func() {
		raw, err := net.Dial("tcp", mitmLn.Addr().String())
		if err != nil {
			return
		}
		defer raw.Close()
		cli := tls.Client(raw, &tls.Config{
			MinVersion:         tls.VersionTLS13,
			MaxVersion:         tls.VersionTLS13,
			Certificates:       []tls.Certificate{rogueID.cert},
			InsecureSkipVerify: true,
			NextProtos:         []string{devicePairALPN},
		})
		if err := cli.Handshake(); err != nil {
			return
		}
		_ = writeSyncJSONFrame(cli, msgPairHello, pairHelloPayload{ProtocolVersion: deviceSyncProtoVer, Name: "Rogue", Icon: deviceIconLaptop})
		_, _, _ = readSyncFrame(cli)
		peerPub, _, _ := extractVerifiedPeerFromState(cli.ConnectionState())
		codeClientLeg, _, _ := derivePairingSAS(cli.ConnectionState(), rogueID.publicKey, peerPub)
		clientSideCodeCh <- codeClientLeg
	}()

	var codeClient, codeServer string
	select {
	case codeClient = <-clientSideCodeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for MITM client SAS")
	}
	select {
	case codeServer = <-serverSideCodeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for MITM server SAS")
	}
	if codeClient == codeServer {
		t.Fatalf("MITM proxy unexpectedly yielded matching SAS code %q", codeClient)
	}
	nodeA.engine.CancelPairing()

	// 3. Unpair disconnects and permanently revokes trust.
	_ = rogue
	nodeA.engine.UnpairPeer(nodeB.engine.DeviceID())
	waitForCondition(t, 2*time.Second, "both sides remove unpaired device", func() bool {
		return len(nodeA.engine.Snapshot().PairedDevices) == 0 &&
			len(nodeB.engine.Snapshot().PairedDevices) == 0
	})
	nodeA.engine.BroadcastColor("#112233")
	time.Sleep(80 * time.Millisecond)
	if nodeB.clipboard.lastText() == "#112233" {
		t.Fatal("unpaired peer must not receive clipboard updates")
	}
}

func TestDeviceSyncMultiDeviceBidirectionalAndNoRelay(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, true, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)
	nodeC := newTestSyncNode(t, hub, "Mac C", deviceIconIMac, true, nil, nil)

	// Pair A <-> B and A <-> C independently (B and C are NOT paired).
	pairNodes(t, nodeA, nodeB)
	pairNodes(t, nodeA, nodeC)

	// 1. All 4 SnipTick sources from A fan out to both B and C.
	shotPNG := validTestPNG("shot-1")
	nodeA.engine.BroadcastScreenshot(shotPNG)
	waitForCondition(t, 2*time.Second, "B and C receive screenshot", func() bool {
		eb, ec := nodeB.clipboard.snapshotEvents(), nodeC.clipboard.snapshotEvents()
		return len(eb) == 1 && bytes.Equal(eb[0].data, shotPNG) &&
			len(ec) == 1 && bytes.Equal(ec[0].data, shotPNG)
	})

	recopyPNG := validTestPNG("recopy-2")
	nodeA.engine.BroadcastRecopy(recopyPNG)
	waitForCondition(t, 2*time.Second, "B and C receive recopy", func() bool {
		eb, ec := nodeB.clipboard.snapshotEvents(), nodeC.clipboard.snapshotEvents()
		return len(eb) == 2 && bytes.Equal(eb[1].data, recopyPNG) &&
			len(ec) == 2 && bytes.Equal(ec[1].data, recopyPNG)
	})

	nodeA.engine.BroadcastOCRText("OCR 识别结果 SNIPTICK-115")
	waitForCondition(t, 2*time.Second, "B and C receive OCR text", func() bool {
		return nodeB.clipboard.lastText() == "OCR 识别结果 SNIPTICK-115" &&
			nodeC.clipboard.lastText() == "OCR 识别结果 SNIPTICK-115"
	})

	nodeA.engine.BroadcastColor("#5145CD")
	waitForCondition(t, 2*time.Second, "B and C receive color", func() bool {
		return nodeB.clipboard.lastText() == "#5145CD" &&
			nodeC.clipboard.lastText() == "#5145CD"
	})

	// 2. Bidirectional from B -> A MUST NOT relay/forward to C!
	countCBefore := len(nodeC.clipboard.snapshotEvents())
	fromB := validTestPNG("from-B-only")
	nodeB.engine.BroadcastScreenshot(fromB)
	waitForCondition(t, 2*time.Second, "A receives screenshot from B", func() bool {
		ea := nodeA.clipboard.snapshotEvents()
		return len(ea) == 1 && bytes.Equal(ea[0].data, fromB)
	})
	time.Sleep(120 * time.Millisecond)
	if len(nodeC.clipboard.snapshotEvents()) != countCBefore {
		t.Fatalf("node A must NOT relay B's content to C: C events went from %d to %d",
			countCBefore, len(nodeC.clipboard.snapshotEvents()))
	}

	// 3. Regular local clipboard copy (not from SnipTick) must not sync.
	countBBefore := len(nodeB.clipboard.snapshotEvents())
	nodeA.clipboard.simulateLocalCopy("regular Cmd+C copy")
	time.Sleep(100 * time.Millisecond)
	if len(nodeB.clipboard.snapshotEvents()) != countBBefore {
		t.Fatal("regular local clipboard change must not trigger sync")
	}
}

func TestDeviceSyncPauseResumeDisconnectReconnectNoBackfill(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, true, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)
	nodeC := newTestSyncNode(t, hub, "Mac C", deviceIconMini, true, nil, nil)

	pairNodes(t, nodeA, nodeB)
	pairNodes(t, nodeA, nodeC)

	// Pause B on A: B stops receiving/sending, C remains active.
	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), true)
	waitForCondition(t, 2*time.Second, "B disconnected when paused", func() bool {
		return peerStatus(nodeA.engine.Snapshot(), nodeB.engine.DeviceID()) == devicePeerOffline &&
			peerStatus(nodeB.engine.Snapshot(), nodeA.engine.DeviceID()) == devicePeerOffline
	})

	nodeA.engine.BroadcastOCRText("while-B-paused")
	waitForCondition(t, 2*time.Second, "C still receives while B paused", func() bool {
		return nodeC.clipboard.lastText() == "while-B-paused"
	})
	nodeB.engine.BroadcastColor("#DEAD00")
	time.Sleep(100 * time.Millisecond)
	if nodeB.clipboard.lastText() == "while-B-paused" {
		t.Fatal("paused device B must not receive items")
	}
	if nodeA.clipboard.lastText() == "#DEAD00" {
		t.Fatal("A must not receive items from paused device B")
	}

	// Resume B: auto-reconnects without backfilling "while-B-paused".
	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), false)
	waitForCondition(t, 3*time.Second, "A and B reconnect after resume", func() bool {
		return peerStatus(nodeA.engine.Snapshot(), nodeB.engine.DeviceID()) == devicePeerOnline &&
			peerStatus(nodeB.engine.Snapshot(), nodeA.engine.DeviceID()) == devicePeerOnline
	})
	time.Sleep(100 * time.Millisecond)
	if nodeB.clipboard.lastText() == "while-B-paused" {
		t.Fatal("resuming B must NOT backfill items sent while paused")
	}
	nodeA.engine.BroadcastOCRText("after-resume")
	waitForCondition(t, 2*time.Second, "B receives new item after resume", func() bool {
		return nodeB.clipboard.lastText() == "after-resume"
	})

	// Sleep / offline disconnect -> send while offline -> wake auto-reconnect -> NO backfill!
	nodeB.engine.HandleSleep()
	waitForCondition(t, 2*time.Second, "A detects B offline", func() bool {
		return peerStatus(nodeA.engine.Snapshot(), nodeB.engine.DeviceID()) == devicePeerOffline
	})
	nodeA.engine.BroadcastOCRText("missed-during-sleep")
	waitForCondition(t, 2*time.Second, "C receives during B sleep", func() bool {
		return nodeC.clipboard.lastText() == "missed-during-sleep"
	})

	nodeB.engine.HandleWake()
	waitForCondition(t, 3*time.Second, "A and B auto-reconnect after wake", func() bool {
		return peerStatus(nodeA.engine.Snapshot(), nodeB.engine.DeviceID()) == devicePeerOnline &&
			peerStatus(nodeB.engine.Snapshot(), nodeA.engine.DeviceID()) == devicePeerOnline
	})
	time.Sleep(100 * time.Millisecond)
	if nodeB.clipboard.lastText() == "missed-during-sleep" {
		t.Fatal("reconnecting after offline/sleep must NOT backfill missed items")
	}
	nodeA.engine.BroadcastOCRText("fresh-after-wake")
	waitForCondition(t, 2*time.Second, "B receives fresh item after wake", func() bool {
		return nodeB.clipboard.lastText() == "fresh-after-wake"
	})
}

func TestDeviceSyncInFlightClipboardProtectionAndOutOfOrder(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, true, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)

	pairNodes(t, nodeA, nodeB)

	// 1. Simulate a newer local clipboard update occurring WHILE the network frame is in flight.
	nodeB.clipboard.mu.Lock()
	nodeB.clipboard.onCheck = func() {
		// Triggered right after receiver snapshots startChangeCount before payload finishes:
		// local user copies newer text onto Mac B's clipboard.
		nodeB.clipboard.simulateLocalCopy("newer local copy")
	}
	nodeB.clipboard.mu.Unlock()

	nodeA.engine.BroadcastScreenshot(validTestPNG("stale-in-flight"))
	time.Sleep(150 * time.Millisecond)

	nodeB.clipboard.mu.Lock()
	nodeB.clipboard.onCheck = nil
	nodeB.clipboard.mu.Unlock()

	if nodeB.clipboard.lastText() != "newer local copy" {
		t.Fatalf("in-flight transfer overwrote newer local clipboard: got %q", nodeB.clipboard.lastText())
	}
	if len(nodeB.clipboard.snapshotEvents()) != 0 {
		t.Fatalf("stale in-flight transfer should have been skipped, got %d writes", len(nodeB.clipboard.snapshotEvents()))
	}

	// 2. Out-of-order and replayed sequence numbers are rejected.
	nodeA.engine.mu.Lock()
	sessA := nodeA.engine.sessions[nodeB.engine.DeviceID()]
	nodeA.engine.mu.Unlock()
	if sessA == nil {
		t.Fatal("expected active session from A to B")
	}

	sendSeq := func(seq uint64, text string) {
		body, err := encodeSyncClipboardBody(syncClipboardMeta{
			Seq:         seq,
			CreatedAtMS: time.Now().UnixMilli(),
			SourceKind:  syncSourceColor,
			ContentType: syncContentText,
		}, []byte(text))
		if err != nil {
			t.Fatalf("encode seq %d: %v", seq, err)
		}
		if err := sessA.writeFrame(msgSyncClipboard, body, 2*time.Second); err != nil {
			t.Fatalf("write seq %d: %v", seq, err)
		}
	}

	sendSeq(10, "#101010")
	waitForCondition(t, 2*time.Second, "B accepts seq 10", func() bool {
		return nodeB.clipboard.lastText() == "#101010"
	})
	sendSeq(8, "#080808")  // out-of-order older seq -> must be ignored
	sendSeq(10, "#AAAAAA") // duplicate seq -> must be ignored
	time.Sleep(120 * time.Millisecond)
	if nodeB.clipboard.lastText() != "#101010" {
		t.Fatalf("out-of-order or replay sequence overwrote clipboard: got %q", nodeB.clipboard.lastText())
	}
	sendSeq(11, "#111111")
	waitForCondition(t, 2*time.Second, "B accepts higher seq 11", func() bool {
		return nodeB.clipboard.lastText() == "#111111"
	})
}

func TestDeviceSyncValidationRateLimitingAndPreferences(t *testing.T) {
	// Input validation
	if err := validateSyncClipboardPayload(syncSourceScreenshot, syncContentPNG, []byte("not-a-png")); err == nil {
		t.Fatal("expected invalid PNG magic header to be rejected")
	}
	if err := validateSyncClipboardPayload(syncSourceColor, syncContentPNG, validTestPNG("wrong-type")); err == nil {
		t.Fatal("expected mismatched sourceKind/contentType to be rejected")
	}
	if err := validateSyncClipboardPayload(syncSourceOCR, syncContentText, []byte{0xff, 0xfe}); err == nil {
		t.Fatal("expected invalid UTF-8 text to be rejected")
	}
	if err := validateSyncClipboardPayload("unknown", syncContentText, []byte("abc")); err == nil {
		t.Fatal("expected unknown sourceKind to be rejected")
	}
	if err := validateSyncClipboardPayload(syncSourceOCR, syncContentText, make([]byte, deviceSyncMaxTextBytes+1)); err == nil {
		t.Fatal("expected oversize text to be rejected")
	}

	// Name & icon sanitization
	if got := sanitizeDeviceName("  \x00\n" + strings.Repeat("a", 80)); len(got) != deviceSyncMaxNameRunes {
		t.Fatalf("sanitized name len = %d, want %d", len(got), deviceSyncMaxNameRunes)
	}
	if got := sanitizeDeviceName(" \t\r\n "); got != "Mac" {
		t.Fatalf("empty sanitized name = %q, want Mac", got)
	}
	if got := sanitizeDeviceIcon("evil"); got != deviceIconLaptop {
		t.Fatalf("unknown icon = %q, want %q", got, deviceIconLaptop)
	}

	// Rate limiter
	limiter := newSyncSlidingWindowLimiter(3, time.Minute)
	base := time.Now()
	for i := 0; i < 3; i++ {
		if !limiter.allow("peer-1", base.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("call %d should be allowed", i)
		}
	}
	if limiter.allow("peer-1", base.Add(10*time.Second)) {
		t.Fatal("4th call within window should be rate-limited")
	}
	if !limiter.allow("peer-1", base.Add(61*time.Second)) {
		t.Fatal("call after window expiry should be allowed")
	}

	// Preferences persistence and sanitization
	id, err := generateDeviceIdentity()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	validPubB64 := base64.StdEncoding.EncodeToString(id.publicKey)
	dir := t.TempDir()
	path := filepath.Join(dir, "preferences.json")
	prefs := defaultPreferences()
	prefs.DeviceSyncEnabled = true
	prefs.PairedDevices = []pairedDevice{
		{ID: id.id, PublicKey: validPubB64, Name: "Studio\nMac", Icon: deviceIconStudio, Paused: true, PairedAt: 1700000000},
		{ID: id.id, PublicKey: validPubB64, Name: "Duplicate", Icon: deviceIconLaptop},
		{ID: "wrong-id", PublicKey: validPubB64, Name: "Mismatched"},
		{ID: "corrupt", PublicKey: "!!!not-base64!!!", Name: "Corrupt"},
	}
	if err := savePreferences(path, prefs); err != nil {
		t.Fatalf("savePreferences: %v", err)
	}
	loaded, err := loadPreferences(path)
	if err != nil {
		t.Fatalf("loadPreferences: %v", err)
	}
	if !loaded.DeviceSyncEnabled {
		t.Fatal("expected DeviceSyncEnabled=true after reload")
	}
	if len(loaded.PairedDevices) != 1 {
		t.Fatalf("expected 1 sanitized paired device, got %d (%+v)", len(loaded.PairedDevices), loaded.PairedDevices)
	}
	got := loaded.PairedDevices[0]
	if got.ID != id.id || got.Name != "StudioMac" || got.Icon != deviceIconStudio || !got.Paused {
		t.Fatalf("unexpected sanitized paired device: %+v", got)
	}

	// Verify expired certificate rejected
	_, _, err = verifySelfSignedEd25519Cert([][]byte{id.cert.Certificate[0]}, time.Now().Add(400*24*time.Hour))
	if err == nil {
		t.Fatal("expected expired certificate to be rejected")
	}
	// Verify valid certificate accepted
	pub, peerID, err := verifySelfSignedEd25519Cert([][]byte{id.cert.Certificate[0]}, time.Now())
	if err != nil || peerID != id.id || !bytes.Equal(pub, ed25519.PublicKey(id.publicKey)) {
		t.Fatalf("expected valid certificate to pass, err=%v peerID=%q", err, peerID)
	}
	// Verify TLS cert is standard X.509 Ed25519
	cert, err := x509.ParseCertificate(id.cert.Certificate[0])
	if err != nil || cert.PublicKeyAlgorithm != x509.Ed25519 {
		t.Fatalf("expected X.509 Ed25519 certificate, err=%v alg=%v", err, cert.PublicKeyAlgorithm)
	}
}

type syncCallbackDiscovery struct {
	mu         sync.Mutex
	onStart    func(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error
	onStop     func(lastCB deviceSyncDiscoveryCallbacks)
	lastCB     deviceSyncDiscoveryCallbacks
	startCount int
	stopCount  int
}

func (d *syncCallbackDiscovery) Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
	d.mu.Lock()
	d.startCount++
	d.lastCB = cb
	fn := d.onStart
	d.mu.Unlock()
	if fn != nil {
		return fn(adv, cb)
	}
	return nil
}

func (d *syncCallbackDiscovery) Stop() {
	d.mu.Lock()
	d.stopCount++
	cb := d.lastCB
	fn := d.onStop
	d.mu.Unlock()
	if fn != nil {
		fn(cb)
	}
}

func (d *syncCallbackDiscovery) Rescan(cb deviceSyncDiscoveryCallbacks) {
	d.mu.Lock()
	d.lastCB = cb
	d.mu.Unlock()
}

func TestDeviceSyncDiscoverySyncCallbacksNoDeadlockAndStaleInvalidation(t *testing.T) {
	var staleCB deviceSyncDiscoveryCallbacks
	peer1 := discoveredPeer{
		ID:        "1111111111111111111111111111111111111111111111111111111111111111",
		Name:      "Sync Peer 1",
		Icon:      deviceIconStudio,
		Addresses: []string{"127.0.0.1"},
		Port:      54321,
	}
	stalePeer := discoveredPeer{
		ID:        "2222222222222222222222222222222222222222222222222222222222222222",
		Name:      "Stale Ghost Mac",
		Icon:      deviceIconLaptop,
		Addresses: []string{"127.0.0.1"},
		Port:      54322,
	}

	disc := &syncCallbackDiscovery{
		onStart: func(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error {
			staleCB = cb
			// Synchronously fire PolicyDenied and PeerUp right inside Start()
			// (mirrors Bonjour dispatch_sync calling back on the same call stack).
			cb.OnError(errors.New("bonjour error -65570"), true)
			cb.OnPeerUp(peer1)
			return nil
		},
		onStop: func(cb deviceSyncDiscoveryCallbacks) {
			// Synchronously fire callbacks during Stop() — must not deadlock and must be dropped!
			if cb.OnPeerUp != nil {
				cb.OnPeerUp(stalePeer)
			}
			if cb.OnPeerDown != nil {
				cb.OnPeerDown(peer1.ID)
			}
		},
	}

	eng := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      "Local Mac",
		LocalIcon:      deviceIconLaptop,
		ListenAddr:     "127.0.0.1:0",
		IdentityStore:  &memIdentityStore{},
		Discovery:      disc,
		Clipboard:      &mockSyncClipboard{},
		InitialEnabled: false,
	})
	defer eng.Close()

	done := make(chan error, 1)
	go func() {
		done <- eng.SetEnabled(true)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SetEnabled(true) failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetEnabled(true) deadlocked on synchronous discovery callbacks")
	}

	snap := eng.Snapshot()
	if !snap.PermissionDenied || snap.Notice == nil || !snap.Notice.PermissionDenied {
		t.Fatalf("expected PolicyDenied notice from synchronous Start callback, got %+v", snap)
	}
	if len(snap.NearbyDevices) != 1 || snap.NearbyDevices[0].ID != peer1.ID {
		t.Fatalf("expected peer1 from synchronous Start callback, got %+v", snap.NearbyDevices)
	}

	// Disable synchronously while Stop() fires callbacks back into the engine.
	stopDone := make(chan error, 1)
	go func() {
		stopDone <- eng.SetEnabled(false)
	}()
	select {
	case err := <-stopDone:
		if err != nil {
			t.Fatalf("SetEnabled(false) failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetEnabled(false) deadlocked on synchronous Stop callbacks")
	}

	// Late stale callbacks after disable must be dropped cleanly.
	staleCB.OnPeerUp(stalePeer)
	staleCB.OnError(errors.New("late stale error"), true)
	snapAfterStop := eng.Snapshot()
	if len(snapAfterStop.NearbyDevices) != 0 {
		t.Fatalf("stale callback leaked peer after disable: %+v", snapAfterStop.NearbyDevices)
	}
	if snapAfterStop.PermissionDenied || snapAfterStop.Notice != nil {
		t.Fatalf("stale error leaked notice after disable: %+v", snapAfterStop)
	}

	// Re-enable cleanly on a new generation; old generation callbacks must STILL be ignored!
	disc.mu.Lock()
	disc.onStart = nil
	disc.onStop = nil
	disc.mu.Unlock()
	if err := eng.SetEnabled(true); err != nil {
		t.Fatalf("re-enable failed: %v", err)
	}
	staleCB.OnPeerUp(stalePeer)
	staleCB.OnError(errors.New("stale gen error"), true)
	snapReenabled := eng.Snapshot()
	if len(snapReenabled.NearbyDevices) != 0 {
		t.Fatalf("old-generation callback leaked peer after re-enable: %+v", snapReenabled.NearbyDevices)
	}
	if snapReenabled.PermissionDenied || snapReenabled.Notice != nil {
		t.Fatalf("old-generation error leaked notice after re-enable: %+v", snapReenabled)
	}
}

type faultyIdentityStore struct {
	mu        sync.Mutex
	seed      []byte
	loadErr   error
	saveErr   error
	saveCalls int
}

func (s *faultyIdentityStore) LoadSeed() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return nil, s.loadErr
	}
	if len(s.seed) == 0 {
		return nil, errSyncIdentityNotFound
	}
	return bytes.Clone(s.seed), nil
}

func (s *faultyIdentityStore) SaveSeed(seed []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveCalls++
	if s.saveErr != nil {
		return s.saveErr
	}
	s.seed = bytes.Clone(seed)
	return nil
}

func TestDeviceSyncIdentityStoreSafetyAndRecovery(t *testing.T) {
	existing, err := generateDeviceIdentity()
	if err != nil {
		t.Fatalf("generate existing identity: %v", err)
	}

	// 1. Transient Keychain error must NEVER overwrite existing identity or start networking.
	store1 := &faultyIdentityStore{
		seed:    existing.seed(),
		loadErr: errors.New("OSStatus -25308 interaction not allowed"),
	}
	eng1 := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      "Mac 1",
		LocalIcon:      deviceIconLaptop,
		ListenAddr:     "127.0.0.1:0",
		IdentityStore:  store1,
		Clipboard:      &mockSyncClipboard{},
		InitialEnabled: false,
	})
	defer eng1.Close()

	if err := eng1.SetEnabled(true); err == nil {
		t.Fatal("expected SetEnabled(true) to fail when Keychain returns transient error")
	}
	if store1.saveCalls != 0 {
		t.Fatalf("transient LoadSeed error must NOT overwrite identity, saveCalls=%d", store1.saveCalls)
	}
	if eng1.ListenPort() != 0 || eng1.DeviceID() != "" {
		t.Fatalf("engine must not network on Keychain error: port=%d id=%q", eng1.ListenPort(), eng1.DeviceID())
	}
	snap1 := eng1.Snapshot()
	if snap1.Enabled || snap1.Notice == nil || !snap1.Notice.RetryAction {
		t.Fatalf("expected disabled state with recoverable Retry notice, got %+v", snap1)
	}

	// Unlock Keychain -> retry succeeds with original identity preserved and zero overwrites.
	store1.mu.Lock()
	store1.loadErr = nil
	store1.mu.Unlock()
	if err := eng1.SetEnabled(true); err != nil {
		t.Fatalf("recovery SetEnabled(true) failed: %v", err)
	}
	if eng1.DeviceID() != existing.id || store1.saveCalls != 0 || eng1.ListenPort() == 0 {
		t.Fatalf("expected original identity %q restored without overwrite: got id=%q saveCalls=%d port=%d",
			existing.id, eng1.DeviceID(), store1.saveCalls, eng1.ListenPort())
	}

	// 2. Corrupt seed must NEVER overwrite existing Keychain entry or start networking.
	store2 := &faultyIdentityStore{seed: []byte("short-corrupt-seed")}
	eng2 := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      "Mac 2",
		LocalIcon:      deviceIconLaptop,
		ListenAddr:     "127.0.0.1:0",
		IdentityStore:  store2,
		Clipboard:      &mockSyncClipboard{},
		InitialEnabled: false,
	})
	defer eng2.Close()

	if err := eng2.SetEnabled(true); !errors.Is(err, errSyncIdentityCorrupt) {
		t.Fatalf("expected errSyncIdentityCorrupt, got %v", err)
	}
	if store2.saveCalls != 0 || eng2.ListenPort() != 0 || !bytes.Equal(store2.seed, []byte("short-corrupt-seed")) {
		t.Fatalf("corrupt seed must not be overwritten or used for networking: saveCalls=%d port=%d", store2.saveCalls, eng2.ListenPort())
	}

	// 3. SaveSeed failure on errSyncIdentityNotFound must NEVER run with an ephemeral identity.
	store3 := &faultyIdentityStore{saveErr: errors.New("OSStatus -25293 auth failed")}
	eng3 := newDeviceSyncEngine(deviceSyncConfig{
		LocalName:      "Mac 3",
		LocalIcon:      deviceIconLaptop,
		ListenAddr:     "127.0.0.1:0",
		IdentityStore:  store3,
		Clipboard:      &mockSyncClipboard{},
		InitialEnabled: false,
	})
	defer eng3.Close()

	if err := eng3.SetEnabled(true); err == nil {
		t.Fatal("expected SetEnabled(true) to fail when SaveSeed fails")
	}
	if eng3.DeviceID() != "" || eng3.ListenPort() != 0 || eng3.Snapshot().Enabled {
		t.Fatalf("SaveSeed failure must not run with ephemeral identity: id=%q port=%d enabled=%v",
			eng3.DeviceID(), eng3.ListenPort(), eng3.Snapshot().Enabled)
	}
	if snap := eng3.Snapshot(); snap.Notice == nil || !snap.Notice.RetryAction {
		t.Fatalf("expected recoverable Retry notice on SaveSeed failure, got %+v", snap)
	}

	// Once Keychain is writable, retry succeeds and persists a single identity.
	store3.mu.Lock()
	store3.saveErr = nil
	store3.mu.Unlock()
	if err := eng3.SetEnabled(true); err != nil {
		t.Fatalf("recovery after SaveSeed failure failed: %v", err)
	}
	if eng3.DeviceID() == "" || eng3.ListenPort() == 0 || len(store3.seed) != ed25519.SeedSize {
		t.Fatalf("expected persisted identity after recovery: id=%q port=%d seedLen=%d",
			eng3.DeviceID(), eng3.ListenPort(), len(store3.seed))
	}
}

func TestDeviceSyncBroadcastZeroAllocWhenInactive(t *testing.T) {
	largePNG := make([]byte, 4*1024*1024)
	copy(largePNG, pngMagicHeader)

	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, false, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)

	// 1. Disabled engine -> 0 allocations.
	if allocs := testing.AllocsPerRun(20, func() {
		nodeA.engine.BroadcastScreenshot(largePNG)
	}); allocs != 0 {
		t.Fatalf("disabled BroadcastScreenshot allocated %.1f times, want 0", allocs)
	}

	// 2. Enabled engine with 0 paired peers -> 0 allocations.
	if err := nodeA.engine.SetEnabled(true); err != nil {
		t.Fatalf("enable A: %v", err)
	}
	if allocs := testing.AllocsPerRun(20, func() {
		nodeA.engine.BroadcastScreenshot(largePNG)
	}); allocs != 0 {
		t.Fatalf("unpaired BroadcastScreenshot allocated %.1f times, want 0", allocs)
	}

	// 3. Paired peer paused -> 0 allocations.
	pairNodes(t, nodeA, nodeB)
	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), true)
	waitForCondition(t, 2*time.Second, "B paused", func() bool {
		return !nodeA.engine.HasActiveSendablePeers()
	})
	if allocs := testing.AllocsPerRun(20, func() {
		nodeA.engine.BroadcastScreenshot(largePNG)
	}); allocs != 0 {
		t.Fatalf("paused-only BroadcastScreenshot allocated %.1f times, want 0", allocs)
	}

	// 4. Paired peer offline (asleep) -> 0 allocations.
	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), false)
	waitForCondition(t, 2*time.Second, "B reconnected", func() bool {
		return nodeA.engine.HasActiveSendablePeers()
	})
	nodeB.engine.HandleSleep()
	waitForCondition(t, 2*time.Second, "A detects B offline", func() bool {
		return !nodeA.engine.HasActiveSendablePeers()
	})
	if allocs := testing.AllocsPerRun(20, func() {
		nodeA.engine.BroadcastScreenshot(largePNG)
	}); allocs != 0 {
		t.Fatalf("offline-only BroadcastScreenshot allocated %.1f times, want 0", allocs)
	}
}

func TestDeviceSyncHasActiveSendablePeersTransitions(t *testing.T) {
	hub := newMemDiscoveryHub()
	nodeA := newTestSyncNode(t, hub, "Mac A", deviceIconLaptop, false, nil, nil)
	nodeB := newTestSyncNode(t, hub, "Mac B", deviceIconStudio, true, nil, nil)

	if nodeA.engine.HasActiveSendablePeers() {
		t.Fatal("disabled node must report HasActiveSendablePeers=false")
	}
	if err := nodeA.engine.SetEnabled(true); err != nil {
		t.Fatalf("enable A: %v", err)
	}
	if nodeA.engine.HasActiveSendablePeers() {
		t.Fatal("unpaired node must report HasActiveSendablePeers=false")
	}

	pairNodes(t, nodeA, nodeB)
	if !nodeA.engine.HasActiveSendablePeers() || !nodeB.engine.HasActiveSendablePeers() {
		t.Fatal("online paired nodes must report HasActiveSendablePeers=true")
	}

	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), true)
	waitForCondition(t, 2*time.Second, "paused clears HasActiveSendablePeers", func() bool {
		return !nodeA.engine.HasActiveSendablePeers() && !nodeB.engine.HasActiveSendablePeers()
	})

	nodeA.engine.SetPeerPaused(nodeB.engine.DeviceID(), false)
	waitForCondition(t, 2*time.Second, "resumed restores HasActiveSendablePeers", func() bool {
		return nodeA.engine.HasActiveSendablePeers() && nodeB.engine.HasActiveSendablePeers()
	})

	nodeA.engine.UnpairPeer(nodeB.engine.DeviceID())
	waitForCondition(t, 2*time.Second, "unpair clears HasActiveSendablePeers", func() bool {
		return !nodeA.engine.HasActiveSendablePeers() && !nodeB.engine.HasActiveSendablePeers()
	})
}

func TestDeviceSyncDelayedSaveCannotRestoreRemovedPeer(t *testing.T) {
	queued := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var saved []pairedDevice
	first := true
	e := newDeviceSyncEngine(deviceSyncConfig{
		OnPersistPeers: func(engine *deviceSyncEngine) {
			if first {
				first = false
				close(queued)
				<-release
			}
			_, saved = engine.persistenceSnapshot()
		},
	})
	defer e.Close()
	e.peers["B"] = pairedDevice{ID: "B", Name: "Old"}
	e.peerOrder = []string{"B"}
	go func() {
		defer close(done)
		e.updatePeerMetadata("B", "New", deviceIconLaptop)
	}()
	<-queued
	e.UnpairPeer("B")
	close(release)
	<-done
	if len(saved) != 0 {
		t.Fatal("delayed metadata save restored a revoked peer")
	}
}

func TestDeviceSyncRePairAfterOneSidedRemoval(t *testing.T) {
	for _, mode := range []string{"paused", "offline"} {
		t.Run(mode, func(t *testing.T) {
			hub := newMemDiscoveryHub()
			a := newTestSyncNode(t, hub, "A", deviceIconLaptop, true, nil, nil)
			b := newTestSyncNode(t, hub, "B", deviceIconStudio, true, nil, nil)
			pairNodes(t, a, b)
			id := b.engine.DeviceID()
			if mode == "paused" {
				a.engine.SetPeerPaused(id, true)
			} else {
				b.engine.HandleSleep()
			}
			waitForCondition(t, 2*time.Second, "disconnect", func() bool { return !a.engine.HasActiveSendablePeers() && !b.engine.HasActiveSendablePeers() })
			a.engine.UnpairPeer(id)
			if mode == "offline" {
				// Discovery loss is asynchronous and independent of socket closure.
				// Verify the old listener is gone before advertising the new port.
				waitForCondition(t, 2*time.Second, "sleep removes old address", func() bool {
					return len(a.engine.Snapshot().NearbyDevices) == 0
				})
				b.engine.HandleWake()
			}
			if len(b.engine.Snapshot().PairedDevices) != 1 {
				t.Fatal("expected stale pairing on B")
			}
			pairNodes(t, a, b)
			if len(b.engine.Snapshot().PairedDevices) != 1 {
				t.Fatal("duplicate pairing")
			}
			a.engine.BroadcastColor("#123456")
			waitForCondition(t, 2*time.Second, "transfer after re-pair", func() bool { return b.clipboard.lastText() == "#123456" })
		})
	}
}

func TestDeviceSyncScanInvalidatesPreviousNetwork(t *testing.T) {
	disc := &syncCallbackDiscovery{}
	e := newDeviceSyncEngine(deviceSyncConfig{InitialEnabled: true, ListenAddr: "127.0.0.1:0", Discovery: disc})
	defer e.Close()
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	peer := discoveredPeer{ID: "B", Name: "B", Port: 1234, Addresses: []string{"192.168.0.2"}}
	for _, refresh := range []func(){e.Rescan, e.HandleNetworkChanged} {
		old := disc.lastCB
		old.OnPeerUp(peer)
		if len(e.Snapshot().NearbyDevices) != 1 {
			t.Fatal("missing peer")
		}
		refresh()
		old.OnPeerUp(peer)
		if len(e.Snapshot().NearbyDevices) != 0 {
			t.Fatal("stale discovery survived refresh")
		}
		disc.lastCB.OnPeerUp(peer)
		old.OnPeerDown(peer.ID)
		if len(e.Snapshot().NearbyDevices) != 1 {
			t.Fatal("stale removal hid rediscovered peer")
		}
	}
}

func TestDeviceSyncUniversalClipboardFallback(t *testing.T) {
	png := make([]byte, deviceSyncMaxImageBytes+1)
	copy(png, pngMagicHeader)
	txt := make([]byte, deviceSyncMaxTextBytes+1)
	for _, tc := range []struct {
		payload []byte
		image   bool
	}{{png, true}, {txt, false}} {
		if syncPayloadEligible(tc.payload, tc.image) || !syncPayloadEligible(tc.payload[:len(tc.payload)-1], tc.image) {
			t.Fatalf("incorrect LAN eligibility at %d bytes", len(tc.payload)-1)
		}
	}
	if syncPayloadEligible([]byte("invalid PNG"), true) || syncPayloadEligible([]byte{0xff}, false) {
		t.Fatal("invalid payload suppressed Universal Clipboard")
	}
}
