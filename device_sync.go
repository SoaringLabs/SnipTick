package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type deviceSyncPeerStatus uint8

const (
	devicePeerOffline deviceSyncPeerStatus = iota
	devicePeerReconnecting
	devicePeerOnline
)

type deviceSyncPairingDirection uint8

const (
	devicePairingOutgoing deviceSyncPairingDirection = iota
	devicePairingIncoming
)

type deviceSyncPairingState uint8

const (
	devicePairingVerifying deviceSyncPairingState = iota
	devicePairingRejected
	devicePairingFailed
)

type deviceSyncAdvertisement struct {
	DeviceID string
	Name     string
	Icon     string
	Port     int
}

type discoveredPeer struct {
	ID         string
	Name       string
	Icon       string
	Addresses  []string
	Port       int
	LastSeenAt time.Time
}

type deviceSyncDiscoveryCallbacks struct {
	OnPeerUp   func(peer discoveredPeer)
	OnPeerDown func(peerID string)
	OnError    func(err error, permissionDenied bool)
}

type deviceSyncDiscovery interface {
	Start(adv deviceSyncAdvertisement, cb deviceSyncDiscoveryCallbacks) error
	Stop()
	Rescan(deviceSyncDiscoveryCallbacks)
}

type deviceSyncIdentityStore interface {
	LoadSeed() ([]byte, error)
	SaveSeed(seed []byte) error
}

type deviceSyncClipboard interface {
	ChangeCount() int64
	WriteSilentPNG(png []byte, expectedChangeCount int64) bool
	WriteSilentText(text string, expectedChangeCount int64) bool
}

type deviceSyncNoticeTone uint8

const (
	deviceNoticeNeutral deviceSyncNoticeTone = iota
	deviceNoticeSuccess
	deviceNoticeWarning
)

type deviceSyncNotice struct {
	Tone             deviceSyncNoticeTone
	MessageKey       string
	MessageArg       string
	PermissionDenied bool
	RetryAction      bool
}

type deviceSyncPeerView struct {
	ID       string
	Name     string
	Icon     string
	Status   deviceSyncPeerStatus
	Paused   bool
	PairedAt int64
}

type deviceSyncNearbyView struct {
	ID   string
	Name string
	Icon string
}

type deviceSyncPairingView struct {
	Direction       deviceSyncPairingDirection
	State           deviceSyncPairingState
	PeerID          string
	PeerName        string
	PeerIcon        string
	Code            string
	LocalConfirmed  bool
	RemoteConfirmed bool
}

type deviceSyncSnapshot struct {
	Enabled          bool
	LocalDeviceID    string
	LocalName        string
	LocalIcon        string
	Scanning         bool
	PermissionDenied bool
	PairedDevices    []deviceSyncPeerView
	NearbyDevices    []deviceSyncNearbyView
	OutgoingPairing  *deviceSyncPairingView
	IncomingPairing  *deviceSyncPairingView
	JustPairedID     string
	Notice           *deviceSyncNotice
}

type deviceSyncConfig struct {
	LocalName        string
	LocalIcon        string
	ListenAddr       string // default ":0"; tests use "127.0.0.1:0"
	IdentityStore    deviceSyncIdentityStore
	Discovery        deviceSyncDiscovery
	Clipboard        deviceSyncClipboard
	InitialEnabled   bool
	InitialPeers     []pairedDevice
	OnPersistPeers   func(*deviceSyncEngine)
	OnStateChange    func()
	CanApplyIncoming func() bool // optional guard (e.g., not mid-capture)
	Clock            func() time.Time
	PairingTimeout   time.Duration
	Keepalive        time.Duration
	ReadIdleTimeout  time.Duration
	ReconnectBase    time.Duration
	ReconnectMax     time.Duration
	DialJitter       time.Duration
}

type outboundClipboardItem struct {
	seq         uint64
	createdAtMS int64
	sourceKind  string
	contentType string
	payload     []byte
}

type activePeerSession struct {
	id            uint64
	peerID        string
	conn          *tls.Conn
	outbound      bool
	ready         bool // protected by engine.mu; peer hello received
	establishedAt time.Time
	cancel        context.CancelFunc
	writeMu       sync.Mutex
	sendMu        sync.Mutex
	pending       *outboundClipboardItem
	sendWake      chan struct{}
	lastRecvSeq   uint64
	closed        atomic.Bool
}

func (s *activePeerSession) writeFrame(msgType uint8, payload []byte, timeout time.Duration) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(timeout))
	return writeSyncFrame(s.conn, msgType, payload)
}

func (s *activePeerSession) writeJSONFrame(msgType uint8, v any, timeout time.Duration) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(timeout))
	return writeSyncJSONFrame(s.conn, msgType, v)
}

func (s *activePeerSession) enqueue(item outboundClipboardItem) {
	if s.closed.Load() {
		return
	}
	s.sendMu.Lock()
	s.pending = &item
	s.sendMu.Unlock()
	select {
	case s.sendWake <- struct{}{}:
	default:
	}
}

func (s *activePeerSession) takePending() (outboundClipboardItem, bool) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.pending == nil {
		return outboundClipboardItem{}, false
	}
	item := *s.pending
	s.pending = nil
	return item, true
}

func (s *activePeerSession) close() {
	if s.closed.CompareAndSwap(false, true) {
		s.cancel()
		_ = s.conn.Close()
	}
}

type activePairingSession struct {
	id              uint64
	direction       deviceSyncPairingDirection
	state           deviceSyncPairingState
	peerID          string
	peerPub         ed25519.PublicKey
	peerName        string
	peerIcon        string
	code            string
	confirmKey      []byte
	localConfirmed  bool
	remoteConfirmed bool
	conn            *tls.Conn
	writeMu         sync.Mutex
	timer           *time.Timer
	done            chan struct{}
	closed          atomic.Bool
}

func (p *activePairingSession) writeJSON(msgType uint8, v any) error {
	if p.conn == nil {
		return io.EOF
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(deviceSyncControlTimeout))
	return writeSyncJSONFrame(p.conn, msgType, v)
}

func (p *activePairingSession) closeConn() {
	if p.closed.CompareAndSwap(false, true) {
		if p.timer != nil {
			p.timer.Stop()
		}
		if p.conn != nil {
			_ = p.conn.Close()
		}
		close(p.done)
	}
}

type deviceSyncEngine struct {
	cfg deviceSyncConfig

	// Lock hierarchy (strict DAG, never inverted):
	//   lifecycleMu -> Discovery (e.g. Bonjour serial queue) -> mu
	//   lifecycleMu -> mu
	// Discovery callbacks ONLY acquire mu (never lifecycleMu).
	lifecycleMu sync.Mutex

	mu               sync.Mutex
	closed           bool
	sleeping         bool
	enabled          bool
	scanning         bool
	permissionDenied bool
	networkGen       uint64
	identity         *deviceIdentity
	listener         net.Listener
	listenPort       int
	listenCancel     context.CancelFunc
	peers            map[string]pairedDevice
	peerOrder        []string
	discovered       map[string]discoveredPeer
	sessions         map[string]*activePeerSession
	reconnecting     map[string]bool
	dialCancel       map[string]context.CancelFunc
	pairing          *activePairingSession
	justPairedID     string
	justPairedTimer  *time.Timer
	notice           *deviceSyncNotice
	nextSessionID    uint64
	nextOutboundSeq  uint64
	applyGen         uint64
	scanTimer        *time.Timer

	activeSendable atomic.Int32

	pairIPRate   *syncSlidingWindowLimiter
	pairAllRate  *syncSlidingWindowLimiter
	peerClipRate *syncSlidingWindowLimiter
}

func newDeviceSyncEngine(cfg deviceSyncConfig) *deviceSyncEngine {
	cfg.LocalName = sanitizeDeviceName(cfg.LocalName)
	cfg.LocalIcon = sanitizeDeviceIcon(cfg.LocalIcon)
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":0"
	}
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	if cfg.PairingTimeout <= 0 {
		cfg.PairingTimeout = deviceSyncPairingTimeout
	}
	if cfg.Keepalive <= 0 {
		cfg.Keepalive = deviceSyncKeepaliveInterval
	}
	if cfg.ReadIdleTimeout <= 0 {
		cfg.ReadIdleTimeout = deviceSyncReadIdleTimeout
	}
	if cfg.ReconnectBase <= 0 {
		cfg.ReconnectBase = 500 * time.Millisecond
	}
	if cfg.ReconnectMax <= 0 {
		cfg.ReconnectMax = 15 * time.Second
	}
	if cfg.DialJitter <= 0 {
		cfg.DialJitter = 450 * time.Millisecond
	}

	e := &deviceSyncEngine{
		cfg:          cfg,
		enabled:      cfg.InitialEnabled,
		peers:        make(map[string]pairedDevice),
		discovered:   make(map[string]discoveredPeer),
		sessions:     make(map[string]*activePeerSession),
		reconnecting: make(map[string]bool),
		dialCancel:   make(map[string]context.CancelFunc),
		pairIPRate:   newSyncSlidingWindowLimiter(6, time.Minute),
		pairAllRate:  newSyncSlidingWindowLimiter(12, time.Minute),
		peerClipRate: newSyncSlidingWindowLimiter(25, 10*time.Second),
	}
	for _, dev := range sanitizePairedDevices(cfg.InitialPeers) {
		e.peers[dev.ID] = dev
		e.peerOrder = append(e.peerOrder, dev.ID)
	}
	return e
}

func (e *deviceSyncEngine) updateSendableCountLocked() {
	if e.closed || !e.enabled || e.sleeping {
		e.activeSendable.Store(0)
		return
	}
	var count int32
	for peerID, sess := range e.sessions {
		if dev, ok := e.peers[peerID]; ok && !dev.Paused && sess.ready {
			count++
		}
	}
	e.activeSendable.Store(count)
}

func (e *deviceSyncEngine) HasActiveSendablePeers() bool {
	return e.activeSendable.Load() > 0
}

func (e *deviceSyncEngine) Start() error {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return errors.New("engine closed")
	}
	enabled := e.enabled
	e.mu.Unlock()

	if !enabled {
		e.emitState()
		return nil
	}
	err := e.startNetworkingWithLifecycleLock()
	if err != nil {
		// Keep preferences intact on disk, but reflect inactive state and recoverable error in memory.
		e.mu.Lock()
		e.enabled = false
		e.updateSendableCountLocked()
		e.mu.Unlock()
		e.emitState()
	}
	return err
}

func (e *deviceSyncEngine) ensureIdentityLocked() (*deviceIdentity, error) {
	if e.identity != nil {
		return e.identity, nil
	}
	if e.cfg.IdentityStore != nil {
		seed, err := e.cfg.IdentityStore.LoadSeed()
		switch {
		case err == nil:
			if len(seed) != ed25519.SeedSize {
				return nil, errSyncIdentityCorrupt
			}
			id, err := newDeviceIdentityFromSeed(seed)
			if err != nil {
				return nil, errSyncIdentityCorrupt
			}
			e.identity = id
			return id, nil
		case errors.Is(err, errSyncIdentityNotFound):
			id, err := generateDeviceIdentity()
			if err != nil {
				return nil, err
			}
			if err := e.cfg.IdentityStore.SaveSeed(id.seed()); err != nil {
				return nil, err
			}
			e.identity = id
			return id, nil
		default:
			// Never overwrite an existing Keychain entry or run with an ephemeral identity.
			return nil, err
		}
	}
	id, err := generateDeviceIdentity()
	if err != nil {
		return nil, err
	}
	e.identity = id
	return id, nil
}

func (e *deviceSyncEngine) setIdentityErrorNoticeLocked(err error) {
	msg := "Couldn’t access the device sync identity in Keychain. Unlock Keychain or check permissions and try again."
	if errors.Is(err, errSyncIdentityCorrupt) {
		msg = "The saved device sync identity in Keychain appears damaged. Existing data was not overwritten."
	}
	e.notice = &deviceSyncNotice{
		Tone:        deviceNoticeWarning,
		MessageKey:  msg,
		RetryAction: true,
	}
}

func (e *deviceSyncEngine) discoveryCallbacksForGen(gen uint64) deviceSyncDiscoveryCallbacks {
	return deviceSyncDiscoveryCallbacks{
		OnPeerUp: func(peer discoveredPeer) {
			e.handlePeerDiscovered(gen, peer)
		},
		OnPeerDown: func(peerID string) {
			e.handlePeerLost(gen, peerID)
		},
		OnError: func(err error, permissionDenied bool) {
			e.handleDiscoveryError(gen, err, permissionDenied)
		},
	}
}

// startNetworkingWithLifecycleLock requires e.lifecycleMu and MUST NOT be called with e.mu held.
func (e *deviceSyncEngine) startNetworkingWithLifecycleLock() error {
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping {
		e.mu.Unlock()
		return nil
	}
	if e.listener != nil {
		e.mu.Unlock()
		return nil
	}
	id, err := e.ensureIdentityLocked()
	if err != nil {
		e.setIdentityErrorNoticeLocked(err)
		e.updateSendableCountLocked()
		e.mu.Unlock()
		e.emitState()
		return err
	}
	ln, err := net.Listen("tcp", e.cfg.ListenAddr)
	if err != nil {
		e.notice = &deviceSyncNotice{
			Tone:        deviceNoticeWarning,
			MessageKey:  "Couldn’t start LAN device sync listener. Try again.",
			RetryAction: true,
		}
		e.updateSendableCountLocked()
		e.mu.Unlock()
		e.emitState()
		return err
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		e.mu.Unlock()
		return errors.New("unexpected listener address")
	}
	e.networkGen++
	gen := e.networkGen
	ctx, cancel := context.WithCancel(context.Background())
	e.listener = ln
	e.listenPort = tcpAddr.Port
	e.listenCancel = cancel
	e.permissionDenied = false
	e.updateSendableCountLocked()

	disc := e.cfg.Discovery
	adv := deviceSyncAdvertisement{
		DeviceID: id.id,
		Name:     e.cfg.LocalName,
		Icon:     e.cfg.LocalIcon,
		Port:     e.listenPort,
	}

	go e.acceptLoop(ctx, ln, id)

	for _, peerID := range e.peerOrder {
		peer := e.peers[peerID]
		if !peer.Paused {
			if _, ok := e.discovered[peerID]; ok {
				e.scheduleDialLocked(peerID, false)
			}
		}
	}
	e.mu.Unlock()

	// Start discovery outside e.mu so synchronous discovery callbacks (including immediate PolicyDenied)
	// can safely acquire e.mu without deadlocking.
	if disc != nil {
		if err := disc.Start(adv, e.discoveryCallbacksForGen(gen)); err != nil {
			log.Printf("device sync: start discovery: %v", err)
		}
	}

	e.emitState()
	return nil
}

// stopNetworkingWithLifecycleLock requires e.lifecycleMu and MUST NOT be called with e.mu held.
func (e *deviceSyncEngine) stopNetworkingWithLifecycleLock() {
	e.mu.Lock()
	e.networkGen++
	if e.listenCancel != nil {
		e.listenCancel()
		e.listenCancel = nil
	}
	if e.listener != nil {
		_ = e.listener.Close()
		e.listener = nil
		e.listenPort = 0
	}
	if e.scanTimer != nil {
		e.scanTimer.Stop()
		e.scanTimer = nil
	}
	e.scanning = false
	var pairingToClose *activePairingSession
	if e.pairing != nil {
		pairingToClose = e.pairing
		e.pairing = nil
	}
	for peerID, cancel := range e.dialCancel {
		cancel()
		delete(e.dialCancel, peerID)
	}
	for peerID := range e.reconnecting {
		delete(e.reconnecting, peerID)
	}
	sessionsToClose := make([]*activePeerSession, 0, len(e.sessions))
	for peerID, sess := range e.sessions {
		sessionsToClose = append(sessionsToClose, sess)
		delete(e.sessions, peerID)
	}
	clear(e.discovered)
	e.updateSendableCountLocked()
	disc := e.cfg.Discovery
	e.mu.Unlock()

	// Close sessions and stop discovery outside e.mu so any in-flight discovery callback
	// sees the bumped networkGen, drops cleanly, and never deadlocks with Stop().
	if pairingToClose != nil {
		go func() {
			_ = pairingToClose.writeJSON(msgPairReject, pairRejectPayload{Reason: "disabled"})
			pairingToClose.closeConn()
		}()
	}
	for _, sess := range sessionsToClose {
		sess.close()
	}
	if disc != nil {
		disc.Stop()
	}
}

func (e *deviceSyncEngine) SetEnabled(enabled bool) error {
	e.lifecycleMu.Lock()
	changed, err := e.setEnabledLocked(enabled)
	e.lifecycleMu.Unlock()
	if changed {
		e.persist()
		e.emitState()
	}
	return err
}

func (e *deviceSyncEngine) setEnabledLocked(enabled bool) (bool, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return false, nil
	}
	if e.enabled == enabled && (!enabled || e.listener != nil) {
		e.mu.Unlock()
		return false, nil
	}
	prevEnabled := e.enabled
	e.enabled = enabled
	e.notice = nil
	e.permissionDenied = false
	e.mu.Unlock()

	var err error
	if enabled {
		err = e.startNetworkingWithLifecycleLock()
		if err != nil {
			e.mu.Lock()
			e.enabled = prevEnabled
			e.updateSendableCountLocked()
			e.mu.Unlock()
			e.emitState()
			return false, err
		}
	} else {
		e.stopNetworkingWithLifecycleLock()
	}

	return true, nil
}

func (e *deviceSyncEngine) Rescan() { e.refreshDiscovery(true) }

func (e *deviceSyncEngine) HandleNetworkChanged() { e.refreshDiscovery(false) }

func (e *deviceSyncEngine) refreshDiscovery(manual bool) {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.listener == nil {
		e.mu.Unlock()
		return
	}
	// Keep authenticated sessions, but never dial addresses from the previous scan.
	e.networkGen++
	gen := e.networkGen
	clear(e.discovered)
	for id, cancel := range e.dialCancel {
		cancel()
		delete(e.dialCancel, id)
	}
	clear(e.reconnecting)
	e.scanning = manual
	if e.scanTimer != nil {
		e.scanTimer.Stop()
		e.scanTimer = nil
	}
	if manual {
		e.scanTimer = time.AfterFunc(800*time.Millisecond, func() {
			e.mu.Lock()
			if e.networkGen == gen {
				e.scanning = false
			}
			e.mu.Unlock()
			e.emitState()
		})
	}
	e.mu.Unlock()
	if disc := e.cfg.Discovery; disc != nil {
		disc.Rescan(e.discoveryCallbacksForGen(gen))
	}
	e.emitState()
}

func (e *deviceSyncEngine) HandleSleep() {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()

	e.mu.Lock()
	if e.closed || e.sleeping {
		e.mu.Unlock()
		return
	}
	e.sleeping = true
	e.mu.Unlock()

	e.stopNetworkingWithLifecycleLock()
	e.emitState()
}

func (e *deviceSyncEngine) HandleWake() {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	wasSleeping := e.sleeping
	e.sleeping = false
	enabled := e.enabled
	hadListener := e.listener != nil
	e.mu.Unlock()

	if enabled {
		if !wasSleeping && hadListener {
			e.stopNetworkingWithLifecycleLock()
		}
		if err := e.startNetworkingWithLifecycleLock(); err != nil {
			log.Printf("device sync: wake restart: %v", err)
		}
		return
	}
	e.emitState()
}

func (e *deviceSyncEngine) Close() {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	if e.justPairedTimer != nil {
		e.justPairedTimer.Stop()
		e.justPairedTimer = nil
	}
	e.mu.Unlock()

	e.stopNetworkingWithLifecycleLock()
}

func (e *deviceSyncEngine) ListenPort() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.listenPort
}

func (e *deviceSyncEngine) DeviceID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.identity == nil {
		return ""
	}
	return e.identity.id
}

func (e *deviceSyncEngine) DismissNotice() {
	e.mu.Lock()
	if e.notice == nil {
		e.mu.Unlock()
		return
	}
	e.notice = nil
	e.mu.Unlock()
	e.emitState()
}

func (e *deviceSyncEngine) Snapshot() deviceSyncSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

func (e *deviceSyncEngine) snapshotLocked() deviceSyncSnapshot {
	snap := deviceSyncSnapshot{
		Enabled:          e.enabled,
		LocalName:        e.cfg.LocalName,
		LocalIcon:        e.cfg.LocalIcon,
		Scanning:         e.scanning,
		PermissionDenied: e.permissionDenied,
		JustPairedID:     e.justPairedID,
	}
	if e.identity != nil {
		snap.LocalDeviceID = e.identity.id
	}
	if e.notice != nil {
		n := *e.notice
		snap.Notice = &n
	}
	for _, id := range e.peerOrder {
		dev, ok := e.peers[id]
		if !ok {
			continue
		}
		st := devicePeerOffline
		if e.enabled && !e.sleeping && !dev.Paused {
			if sess := e.sessions[id]; sess != nil && sess.ready {
				st = devicePeerOnline
			} else if e.reconnecting[id] {
				st = devicePeerReconnecting
			}
		}
		snap.PairedDevices = append(snap.PairedDevices, deviceSyncPeerView{
			ID:       dev.ID,
			Name:     dev.Name,
			Icon:     dev.Icon,
			Status:   st,
			Paused:   dev.Paused,
			PairedAt: dev.PairedAt,
		})
	}
	for _, disc := range e.discovered {
		if e.identity != nil && disc.ID == e.identity.id {
			continue
		}
		if _, paired := e.peers[disc.ID]; paired {
			continue
		}
		snap.NearbyDevices = append(snap.NearbyDevices, deviceSyncNearbyView{
			ID:   disc.ID,
			Name: disc.Name,
			Icon: disc.Icon,
		})
	}
	slices.SortFunc(snap.NearbyDevices, func(a, b deviceSyncNearbyView) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.ID, b.ID)
	})
	if e.pairing != nil {
		pv := &deviceSyncPairingView{
			Direction:       e.pairing.direction,
			State:           e.pairing.state,
			PeerID:          e.pairing.peerID,
			PeerName:        e.pairing.peerName,
			PeerIcon:        e.pairing.peerIcon,
			Code:            e.pairing.code,
			LocalConfirmed:  e.pairing.localConfirmed,
			RemoteConfirmed: e.pairing.remoteConfirmed,
		}
		if e.pairing.direction == devicePairingOutgoing {
			snap.OutgoingPairing = pv
		} else {
			snap.IncomingPairing = pv
		}
	}
	return snap
}

func (e *deviceSyncEngine) persistenceSnapshot() (bool, []pairedDevice) {
	e.mu.Lock()
	defer e.mu.Unlock()
	peers := make([]pairedDevice, 0, len(e.peerOrder))
	for _, id := range e.peerOrder {
		if dev, ok := e.peers[id]; ok {
			peers = append(peers, dev)
		}
	}
	return e.enabled, peers
}

func (e *deviceSyncEngine) persist() {
	if e.cfg.OnPersistPeers != nil {
		// Read the latest state at the serialized write site, never before dispatch.
		e.cfg.OnPersistPeers(e)
	}
}

func (e *deviceSyncEngine) emitState() {
	if e.cfg.OnStateChange != nil {
		e.cfg.OnStateChange()
	}
}

func (e *deviceSyncEngine) handlePeerDiscovered(gen uint64, peer discoveredPeer) {
	if peer.ID == "" || peer.Port <= 0 || len(peer.Addresses) == 0 {
		return
	}
	peer.Name = sanitizeDeviceName(peer.Name)
	peer.Icon = sanitizeDeviceIcon(peer.Icon)
	peer.LastSeenAt = e.cfg.Clock()

	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.networkGen != gen {
		e.mu.Unlock()
		return
	}
	if e.identity != nil && peer.ID == e.identity.id {
		e.mu.Unlock()
		return
	}
	e.discovered[peer.ID] = peer
	if saved, paired := e.peers[peer.ID]; paired {
		if !saved.Paused && e.sessions[peer.ID] == nil {
			e.scheduleDialLocked(peer.ID, false)
		}
	}
	e.mu.Unlock()
	e.emitState()
}

func (e *deviceSyncEngine) handlePeerLost(gen uint64, peerID string) {
	if peerID == "" {
		return
	}
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.networkGen != gen {
		e.mu.Unlock()
		return
	}
	delete(e.discovered, peerID)
	if cancel := e.dialCancel[peerID]; cancel != nil {
		cancel()
		delete(e.dialCancel, peerID)
	}
	delete(e.reconnecting, peerID)
	e.mu.Unlock()
	e.emitState()
}

func (e *deviceSyncEngine) handleDiscoveryError(gen uint64, err error, permissionDenied bool) {
	if err == nil && !permissionDenied {
		return
	}
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.networkGen != gen {
		e.mu.Unlock()
		return
	}
	if permissionDenied {
		e.permissionDenied = true
		e.notice = &deviceSyncNotice{
			Tone:             deviceNoticeWarning,
			MessageKey:       "Local Network permission is needed to discover and sync with nearby devices.",
			PermissionDenied: true,
		}
	}
	e.mu.Unlock()
	e.emitState()
}

func (e *deviceSyncEngine) isTrustedPeer(peerID string, pub ed25519.PublicKey) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	dev, ok := e.peers[peerID]
	if !ok {
		return false
	}
	expectedPub, valid := dev.decodedPublicKey()
	return valid && subtle.ConstantTimeCompare(pub, expectedPub) == 1
}

func (e *deviceSyncEngine) serverTLSConfig(id *deviceIdentity) *tls.Config {
	baseVerify := func(requireTrusted bool) func([][]byte, [][]*x509.Certificate) error {
		return func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			pub, peerID, err := verifySelfSignedEd25519Cert(rawCerts, e.cfg.Clock())
			if err != nil {
				return err
			}
			if peerID == id.id {
				return errSyncSelfConnect
			}
			if requireTrusted && !e.isTrustedPeer(peerID, pub) {
				return errSyncUntrustedPeer
			}
			return nil
		}
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{id.cert},
		ClientAuth:   tls.RequireAnyClientCert,
		NextProtos:   []string{deviceSyncALPN, devicePairALPN},
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			offersPair := slices.Contains(hello.SupportedProtos, devicePairALPN)
			offersSync := slices.Contains(hello.SupportedProtos, deviceSyncALPN)
			if !offersPair && !offersSync {
				return nil, errors.New("unsupported ALPN")
			}
			requireTrusted := offersSync && !offersPair
			return &tls.Config{
				MinVersion:            tls.VersionTLS13,
				MaxVersion:            tls.VersionTLS13,
				Certificates:          []tls.Certificate{id.cert},
				ClientAuth:            tls.RequireAnyClientCert,
				NextProtos:            []string{deviceSyncALPN, devicePairALPN},
				VerifyPeerCertificate: baseVerify(requireTrusted),
			}, nil
		},
		VerifyPeerCertificate: baseVerify(true),
	}
}

func (e *deviceSyncEngine) clientTLSConfig(id *deviceIdentity, alpn string, expectedPub ed25519.PublicKey, expectedPeerID string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		MaxVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{id.cert},
		InsecureSkipVerify: true,
		NextProtos:         []string{alpn},
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			pub, peerID, err := verifySelfSignedEd25519Cert(rawCerts, e.cfg.Clock())
			if err != nil {
				return err
			}
			if peerID == id.id {
				return errSyncSelfConnect
			}
			if expectedPeerID != "" && peerID != expectedPeerID {
				return errSyncUntrustedPeer
			}
			if len(expectedPub) == ed25519.PublicKeySize && subtle.ConstantTimeCompare(pub, expectedPub) != 1 {
				return errSyncUntrustedPeer
			}
			return nil
		},
	}
}

func (e *deviceSyncEngine) acceptLoop(ctx context.Context, ln net.Listener, id *deviceIdentity) {
	tlsCfg := e.serverTLSConfig(id)
	for {
		rawConn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Temporary() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return
		}
		go e.handleIncomingConn(ctx, rawConn, tlsCfg)
	}
}

func (e *deviceSyncEngine) handleIncomingConn(ctx context.Context, rawConn net.Conn, tlsCfg *tls.Config) {
	remoteIP := ""
	if host, _, err := net.SplitHostPort(rawConn.RemoteAddr().String()); err == nil {
		remoteIP = host
	}
	tlsConn := tls.Server(rawConn, tlsCfg)
	_ = tlsConn.SetDeadline(time.Now().Add(deviceSyncHandshakeTimeout))
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = tlsConn.Close()
		return
	}
	_ = tlsConn.SetDeadline(time.Time{})

	cs := tlsConn.ConnectionState()
	peerPub, peerID, err := extractVerifiedPeerFromState(cs)
	if err != nil {
		_ = tlsConn.Close()
		return
	}

	switch cs.NegotiatedProtocol {
	case devicePairALPN:
		e.handleIncomingPairing(tlsConn, cs, peerPub, peerID, remoteIP)
	case deviceSyncALPN:
		e.handleIncomingSync(tlsConn, peerPub, peerID)
	default:
		_ = tlsConn.Close()
	}
}

func (e *deviceSyncEngine) handleIncomingPairing(conn *tls.Conn, cs tls.ConnectionState, peerPub ed25519.PublicKey, peerID, remoteIP string) {
	now := e.cfg.Clock()
	if !e.pairIPRate.allow(remoteIP, now) || !e.pairAllRate.allow("global", now) {
		_ = writeSyncJSONFrame(conn, msgPairReject, pairRejectPayload{Reason: "rate_limited"})
		_ = conn.Close()
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(deviceSyncControlTimeout))
	msgType, body, err := readSyncFrame(conn)
	if err != nil || msgType != msgPairHello {
		_ = conn.Close()
		return
	}
	var hello pairHelloPayload
	if err := json.Unmarshal(body, &hello); err != nil || hello.ProtocolVersion != deviceSyncProtoVer {
		_ = conn.Close()
		return
	}
	peerName := sanitizeDeviceName(hello.Name)
	peerIcon := sanitizeDeviceIcon(hello.Icon)

	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.identity == nil {
		e.mu.Unlock()
		_ = writeSyncJSONFrame(conn, msgPairReject, pairRejectPayload{Reason: "disabled"})
		_ = conn.Close()
		return
	}
	// An offline or paused peer may have unpaired without notifying us.
	// Retain local trust until both sides confirm the new session.
	if e.pairing != nil && e.pairing.state == devicePairingVerifying {
		e.mu.Unlock()
		_ = writeSyncJSONFrame(conn, msgPairReject, pairRejectPayload{Reason: "busy"})
		_ = conn.Close()
		return
	}
	code, confirmKey, err := derivePairingSAS(cs, e.identity.publicKey, peerPub)
	if err != nil {
		e.mu.Unlock()
		_ = conn.Close()
		return
	}
	e.nextSessionID++
	sess := &activePairingSession{
		id:         e.nextSessionID,
		direction:  devicePairingIncoming,
		state:      devicePairingVerifying,
		peerID:     peerID,
		peerPub:    bytes.Clone(peerPub),
		peerName:   peerName,
		peerIcon:   peerIcon,
		code:       code,
		confirmKey: confirmKey,
		conn:       conn,
		done:       make(chan struct{}),
	}
	e.pairing = sess
	e.notice = nil
	sess.timer = time.AfterFunc(e.cfg.PairingTimeout, func() {
		e.expirePairing(sess.id)
	})
	localHello := pairHelloPayload{
		ProtocolVersion: deviceSyncProtoVer,
		Name:            e.cfg.LocalName,
		Icon:            e.cfg.LocalIcon,
	}
	e.mu.Unlock()

	if err := sess.writeJSON(msgPairHello, localHello); err != nil {
		e.abortPairingSession(sess.id, false, false)
		return
	}
	e.emitState()
	e.runPairingReadLoop(sess)
}

func (e *deviceSyncEngine) StartPairing(peerID string) error {
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping {
		e.mu.Unlock()
		return errors.New("device sync is disabled")
	}
	if _, paired := e.peers[peerID]; paired {
		e.mu.Unlock()
		return errors.New("peer is already paired")
	}
	if e.pairing != nil && e.pairing.state == devicePairingVerifying {
		e.mu.Unlock()
		return errors.New("another pairing session is active")
	}
	disc, ok := e.discovered[peerID]
	if !ok {
		e.mu.Unlock()
		return errors.New("peer not found on LAN")
	}
	id, err := e.ensureIdentityLocked()
	if err != nil {
		e.mu.Unlock()
		return err
	}
	e.notice = nil
	e.nextSessionID++
	sess := &activePairingSession{
		id:        e.nextSessionID,
		direction: devicePairingOutgoing,
		state:     devicePairingVerifying,
		peerID:    disc.ID,
		peerName:  disc.Name,
		peerIcon:  disc.Icon,
		done:      make(chan struct{}),
	}
	e.pairing = sess
	sess.timer = time.AfterFunc(e.cfg.PairingTimeout, func() {
		e.expirePairing(sess.id)
	})
	e.mu.Unlock()
	e.emitState()

	go e.dialAndRunOutgoingPairing(sess, id, disc)
	return nil
}

func (e *deviceSyncEngine) dialAndRunOutgoingPairing(sess *activePairingSession, id *deviceIdentity, disc discoveredPeer) {
	ctx, cancel := context.WithTimeout(context.Background(), deviceSyncHandshakeTimeout)
	defer cancel()

	tlsCfg := e.clientTLSConfig(id, devicePairALPN, nil, disc.ID)
	conn, err := dialPeerAddresses(ctx, disc.Addresses, disc.Port, tlsCfg)
	if err != nil {
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}

	cs := conn.ConnectionState()
	peerPub, peerID, err := extractVerifiedPeerFromState(cs)
	if err != nil || peerID != disc.ID {
		_ = conn.Close()
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}
	code, confirmKey, err := derivePairingSAS(cs, id.publicKey, peerPub)
	if err != nil {
		_ = conn.Close()
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}

	e.mu.Lock()
	if e.pairing != sess || sess.closed.Load() {
		e.mu.Unlock()
		_ = conn.Close()
		return
	}
	sess.conn = conn
	sess.peerPub = bytes.Clone(peerPub)
	sess.code = code
	sess.confirmKey = confirmKey
	localHello := pairHelloPayload{
		ProtocolVersion: deviceSyncProtoVer,
		Name:            e.cfg.LocalName,
		Icon:            e.cfg.LocalIcon,
	}
	e.mu.Unlock()

	if err := sess.writeJSON(msgPairHello, localHello); err != nil {
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(deviceSyncControlTimeout))
	msgType, body, err := readSyncFrame(conn)
	if err != nil {
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}
	if msgType == msgPairReject {
		e.markOutgoingPairingFailed(sess.id, devicePairingRejected)
		return
	}
	if msgType != msgPairHello {
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}
	var remoteHello pairHelloPayload
	if err := json.Unmarshal(body, &remoteHello); err != nil || remoteHello.ProtocolVersion != deviceSyncProtoVer {
		e.markOutgoingPairingFailed(sess.id, devicePairingFailed)
		return
	}

	e.mu.Lock()
	if e.pairing != sess {
		e.mu.Unlock()
		sess.closeConn()
		return
	}
	sess.peerName = sanitizeDeviceName(remoteHello.Name)
	sess.peerIcon = sanitizeDeviceIcon(remoteHello.Icon)
	e.mu.Unlock()
	e.emitState()

	e.runPairingReadLoop(sess)
}

func (e *deviceSyncEngine) runPairingReadLoop(sess *activePairingSession) {
	defer sess.closeConn()
	for {
		_ = sess.conn.SetReadDeadline(time.Now().Add(e.cfg.PairingTimeout + 5*time.Second))
		msgType, body, err := readSyncFrame(sess.conn)
		if err != nil {
			e.handlePairingDisconnected(sess.id)
			return
		}
		switch msgType {
		case msgPairConfirm:
			var payload pairConfirmPayload
			if err := json.Unmarshal(body, &payload); err != nil {
				e.handlePairingRejected(sess.id, true)
				return
			}
			if !verifyPairConfirmTag(sess.confirmKey, sess.peerPub, payload.ConfirmTag) {
				_ = sess.writeJSON(msgPairReject, pairRejectPayload{Reason: "invalid_tag"})
				e.handlePairingRejected(sess.id, true)
				return
			}
			completed := e.markPairingConfirmed(sess.id, false)
			if completed {
				_ = sess.writeJSON(msgPairAck, struct{}{})
				// Give the remote side a brief moment to read our final confirm/ack.
				_ = sess.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
				_, _, _ = readSyncFrame(sess.conn)
				return
			}
		case msgPairAck:
			e.mu.Lock()
			done := e.pairing != sess
			e.mu.Unlock()
			if done {
				return
			}
		case msgPairReject:
			e.handlePairingRejected(sess.id, true)
			return
		default:
			e.handlePairingRejected(sess.id, true)
			return
		}
	}
}

func (e *deviceSyncEngine) ConfirmPairing() error {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.state != devicePairingVerifying || sess.conn == nil || len(sess.confirmKey) == 0 || e.identity == nil {
		e.mu.Unlock()
		return errors.New("no active pairing session ready to confirm")
	}
	if sess.localConfirmed {
		e.mu.Unlock()
		return nil
	}
	tag, err := computePairConfirmTag(sess.confirmKey, e.identity.publicKey)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	sessID := sess.id
	e.mu.Unlock()

	if err := sess.writeJSON(msgPairConfirm, pairConfirmPayload{
		ConfirmTag: base64.StdEncoding.EncodeToString(tag),
	}); err != nil {
		e.handlePairingDisconnected(sessID)
		return err
	}
	completed := e.markPairingConfirmed(sessID, true)
	if completed {
		_ = sess.writeJSON(msgPairAck, struct{}{})
	}
	return nil
}

func (e *deviceSyncEngine) CancelPairing() {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil {
		e.mu.Unlock()
		return
	}
	wasIncoming := sess.direction == devicePairingIncoming
	peerName := sess.peerName
	e.pairing = nil
	if wasIncoming {
		e.notice = &deviceSyncNotice{
			Tone:       deviceNoticeNeutral,
			MessageKey: "Declined pairing request from “%s”.",
			MessageArg: peerName,
		}
	}
	e.mu.Unlock()

	go func() {
		_ = sess.writeJSON(msgPairReject, pairRejectPayload{Reason: "cancelled"})
		sess.closeConn()
	}()
	e.emitState()
}

func (e *deviceSyncEngine) markPairingConfirmed(sessID uint64, local bool) bool {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID || sess.state != devicePairingVerifying {
		e.mu.Unlock()
		return false
	}
	if local {
		sess.localConfirmed = true
	} else {
		sess.remoteConfirmed = true
	}
	if !sess.localConfirmed || !sess.remoteConfirmed {
		e.mu.Unlock()
		e.emitState()
		return false
	}

	// Mutual confirmation complete on the authenticated TLS 1.3 session: persist trust!
	dev := pairedDevice{
		ID:        sess.peerID,
		PublicKey: base64.StdEncoding.EncodeToString(sess.peerPub),
		Name:      sess.peerName,
		Icon:      sess.peerIcon,
		Paused:    false,
		PairedAt:  e.cfg.Clock().Unix(),
	}
	if _, exists := e.peers[dev.ID]; !exists {
		e.peerOrder = append([]string{dev.ID}, e.peerOrder...)
	}
	e.peers[dev.ID] = dev
	e.pairing = nil
	e.justPairedID = dev.ID
	if e.justPairedTimer != nil {
		e.justPairedTimer.Stop()
	}
	justID := dev.ID
	e.justPairedTimer = time.AfterFunc(3*time.Second, func() {
		e.mu.Lock()
		if e.justPairedID == justID {
			e.justPairedID = ""
		}
		e.mu.Unlock()
		e.emitState()
	})
	e.notice = &deviceSyncNotice{
		Tone:       deviceNoticeSuccess,
		MessageKey: "Paired with “%s”. SnipTick clipboard items now sync directly.",
		MessageArg: dev.Name,
	}
	if _, ok := e.discovered[dev.ID]; ok {
		// Stagger simultaneous post-pair dials just like reconnects.
		if cancel := e.dialCancel[dev.ID]; cancel != nil {
			cancel()
			delete(e.dialCancel, dev.ID)
		}
		e.scheduleDialLocked(dev.ID, false)
	}
	e.mu.Unlock()

	e.persist()
	e.emitState()
	return true
}

func (e *deviceSyncEngine) markOutgoingPairingFailed(sessID uint64, state deviceSyncPairingState) {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID {
		e.mu.Unlock()
		return
	}
	sess.state = state
	e.mu.Unlock()
	sess.closeConn()
	e.emitState()
}

func (e *deviceSyncEngine) handlePairingRejected(sessID uint64, fromRemote bool) {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID {
		e.mu.Unlock()
		return
	}
	if sess.direction == devicePairingOutgoing {
		sess.state = devicePairingRejected
	} else {
		name := sess.peerName
		e.pairing = nil
		if fromRemote {
			e.notice = &deviceSyncNotice{
				Tone:       deviceNoticeWarning,
				MessageKey: "“%s” cancelled the pairing request.",
				MessageArg: name,
			}
		}
	}
	e.mu.Unlock()
	sess.closeConn()
	e.emitState()
}

func (e *deviceSyncEngine) handlePairingDisconnected(sessID uint64) {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID || sess.state != devicePairingVerifying {
		e.mu.Unlock()
		return
	}
	if sess.direction == devicePairingOutgoing {
		sess.state = devicePairingRejected
	} else {
		name := sess.peerName
		e.pairing = nil
		e.notice = &deviceSyncNotice{
			Tone:       deviceNoticeWarning,
			MessageKey: "“%s” cancelled the pairing request.",
			MessageArg: name,
		}
	}
	e.mu.Unlock()
	sess.closeConn()
	e.emitState()
}

func (e *deviceSyncEngine) abortPairingSession(sessID uint64, notify bool, rejected bool) {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID {
		e.mu.Unlock()
		return
	}
	if sess.direction == devicePairingOutgoing && rejected {
		sess.state = devicePairingRejected
	} else {
		e.pairing = nil
	}
	e.mu.Unlock()
	sess.closeConn()
	if notify {
		e.emitState()
	}
}

func (e *deviceSyncEngine) expirePairing(sessID uint64) {
	e.mu.Lock()
	sess := e.pairing
	if sess == nil || sess.id != sessID || sess.state != devicePairingVerifying {
		e.mu.Unlock()
		return
	}
	if sess.direction == devicePairingOutgoing {
		sess.state = devicePairingRejected
	} else {
		name := sess.peerName
		e.pairing = nil
		e.notice = &deviceSyncNotice{
			Tone:       deviceNoticeWarning,
			MessageKey: "Pairing with “%s” timed out.",
			MessageArg: name,
		}
	}
	e.mu.Unlock()
	go func() {
		_ = sess.writeJSON(msgPairReject, pairRejectPayload{Reason: "timeout"})
		sess.closeConn()
	}()
	e.emitState()
}

func (e *deviceSyncEngine) SetPeerPaused(peerID string, paused bool) {
	e.mu.Lock()
	dev, ok := e.peers[peerID]
	if !ok || dev.Paused == paused {
		e.mu.Unlock()
		return
	}
	dev.Paused = paused
	e.peers[peerID] = dev
	var toClose *activePeerSession
	if paused {
		if cancel := e.dialCancel[peerID]; cancel != nil {
			cancel()
			delete(e.dialCancel, peerID)
		}
		delete(e.reconnecting, peerID)
		if sess := e.sessions[peerID]; sess != nil {
			delete(e.sessions, peerID)
			toClose = sess
		}
	} else if e.enabled && !e.sleeping {
		if _, found := e.discovered[peerID]; found {
			e.scheduleDialLocked(peerID, true)
		}
	}
	e.updateSendableCountLocked()
	e.mu.Unlock()

	if toClose != nil {
		go func() {
			_ = toClose.writeFrame(msgSyncPaused, nil, time.Second)
			toClose.close()
		}()
	}
	e.persist()
	e.emitState()
}

func (e *deviceSyncEngine) forgetPeerLocked(peerID string) {
	// A late confirmation from an in-progress re-pair must not undo an unpair.
	if pending := e.pairing; pending != nil && pending.peerID == peerID {
		e.pairing = nil
		go pending.closeConn()
	}
	delete(e.peers, peerID)
	e.peerOrder = slices.DeleteFunc(e.peerOrder, func(id string) bool { return id == peerID })
	if cancel := e.dialCancel[peerID]; cancel != nil {
		cancel()
		delete(e.dialCancel, peerID)
	}
	delete(e.reconnecting, peerID)
	delete(e.sessions, peerID)
	e.updateSendableCountLocked()
}

func (e *deviceSyncEngine) UnpairPeer(peerID string) {
	e.mu.Lock()
	dev, ok := e.peers[peerID]
	if !ok {
		e.mu.Unlock()
		return
	}
	toClose := e.sessions[peerID]
	e.forgetPeerLocked(peerID)
	e.notice = &deviceSyncNotice{
		Tone:       deviceNoticeNeutral,
		MessageKey: "Unpaired from “%s” and disconnected.",
		MessageArg: dev.Name,
	}
	e.mu.Unlock()

	if toClose != nil {
		go func() {
			_ = toClose.writeFrame(msgSyncUnpair, nil, time.Second)
			toClose.close()
		}()
	}
	e.persist()
	e.emitState()
}

func (e *deviceSyncEngine) handleRemoteUnpair(sess *activePeerSession) {
	peerID := sess.peerID
	e.mu.Lock()
	if e.sessions[peerID] != sess {
		e.mu.Unlock()
		return
	}
	dev, ok := e.peers[peerID]
	if !ok {
		e.mu.Unlock()
		return
	}
	toClose := e.sessions[peerID]
	e.forgetPeerLocked(peerID)
	e.notice = &deviceSyncNotice{
		Tone:       deviceNoticeNeutral,
		MessageKey: "“%s” unpaired from this device.",
		MessageArg: dev.Name,
	}
	e.mu.Unlock()

	if toClose != nil {
		toClose.close()
	}
	e.persist()
	e.emitState()
}

func (e *deviceSyncEngine) scheduleDialLocked(peerID string, immediate bool) {
	e.scheduleDialAfterLocked(peerID, immediate, 0)
}

func (e *deviceSyncEngine) scheduleDialAfterLocked(peerID string, immediate bool, minDelay time.Duration) {
	if e.closed || !e.enabled || e.sleeping || e.identity == nil {
		return
	}
	dev, ok := e.peers[peerID]
	if !ok || dev.Paused || e.sessions[peerID] != nil {
		return
	}
	if _, found := e.discovered[peerID]; !found {
		return
	}
	if existing := e.dialCancel[peerID]; existing != nil {
		if !immediate {
			return
		}
		existing()
		delete(e.dialCancel, peerID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.dialCancel[peerID] = cancel
	e.reconnecting[peerID] = true
	initialDelay := time.Duration(0)
	if !immediate && e.identity.id > peerID {
		initialDelay = e.cfg.DialJitter
	}
	go e.dialLoop(ctx, peerID, max(initialDelay, minDelay))
}

func (e *deviceSyncEngine) dialLoop(ctx context.Context, peerID string, initialDelay time.Duration) {
	if initialDelay > 0 {
		timer := time.NewTimer(initialDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	backoff := e.cfg.ReconnectBase
	attempts := 0
	for {
		e.mu.Lock()
		if ctx.Err() != nil || e.closed || !e.enabled || e.sleeping || e.identity == nil {
			e.mu.Unlock()
			e.emitState()
			return
		}
		dev, ok := e.peers[peerID]
		disc, found := e.discovered[peerID]
		alreadyConnected := e.sessions[peerID] != nil
		id := e.identity
		if !ok || dev.Paused || !found || alreadyConnected {
			delete(e.reconnecting, peerID)
			if e.dialCancel[peerID] != nil {
				delete(e.dialCancel, peerID)
			}
			e.mu.Unlock()
			e.emitState()
			return
		}

		e.mu.Unlock()
		expectedPub, validPub := dev.decodedPublicKey()
		if !validPub {
			return
		}

		dialCtx, cancel := context.WithTimeout(ctx, deviceSyncHandshakeTimeout)
		tlsCfg := e.clientTLSConfig(id, deviceSyncALPN, expectedPub, peerID)
		conn, err := dialPeerAddresses(dialCtx, disc.Addresses, disc.Port, tlsCfg)
		cancel()
		if err == nil {
			e.registerSyncSession(ctx, conn, peerID, true)
			return
		}

		attempts++
		if attempts >= 2 {
			// Drop visual status from "Reconnecting..." to "Offline" while still retrying quietly.
			e.mu.Lock()
			if ctx.Err() == nil && e.reconnecting[peerID] {
				delete(e.reconnecting, peerID)
				e.mu.Unlock()
				e.emitState()
			} else {
				e.mu.Unlock()
			}
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, e.cfg.ReconnectMax)
	}
}

func (e *deviceSyncEngine) handleIncomingSync(conn *tls.Conn, peerPub ed25519.PublicKey, peerID string) {
	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping {
		e.mu.Unlock()
		_ = conn.Close()
		return
	}
	dev, ok := e.peers[peerID]
	if !ok {
		e.mu.Unlock()
		_ = conn.Close()
		return
	}
	expectedPub, valid := dev.decodedPublicKey()
	if !valid || subtle.ConstantTimeCompare(peerPub, expectedPub) != 1 {
		e.mu.Unlock()
		_ = conn.Close()
		return
	}
	if dev.Paused {
		e.mu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
		_ = writeSyncFrame(conn, msgSyncPaused, nil)
		_ = conn.Close()
		return
	}
	e.mu.Unlock()

	e.registerSyncSession(context.Background(), conn, peerID, false)
}

func (e *deviceSyncEngine) registerSyncSession(dialCtx context.Context, conn *tls.Conn, peerID string, outbound bool) {
	ctx, cancel := context.WithCancel(context.Background())

	e.mu.Lock()
	if dialCtx.Err() != nil || e.closed || !e.enabled || e.sleeping || e.identity == nil {
		e.mu.Unlock()
		cancel()
		_ = conn.Close()
		return
	}
	dev, ok := e.peers[peerID]
	if !ok || dev.Paused {
		e.mu.Unlock()
		cancel()
		_ = conn.Close()
		return
	}

	// Deterministic tie-breaking if both sides dialed simultaneously.
	// Only reject a non-canonical duplicate within the simultaneous-dial collision window;
	// an older session is replaced immediately so recovery after sleep/restart is instant.
	canonicalOutbound := e.identity.id < peerID
	now := e.cfg.Clock()
	if existing := e.sessions[peerID]; existing != nil {
		existingCanonical := existing.outbound == canonicalOutbound
		newCanonical := outbound == canonicalOutbound
		if existingCanonical && !newCanonical && now.Sub(existing.establishedAt) < 3*time.Second {
			e.mu.Unlock()
			cancel()
			_ = conn.Close()
			return
		}
		existing.close()
	}

	e.nextSessionID++
	sess := &activePeerSession{
		id:            e.nextSessionID,
		peerID:        peerID,
		conn:          conn,
		outbound:      outbound,
		establishedAt: now,
		cancel:        cancel,
		sendWake:      make(chan struct{}, 1),
	}
	e.sessions[peerID] = sess
	e.reconnecting[peerID] = true
	if dialCancel := e.dialCancel[peerID]; dialCancel != nil {
		dialCancel()
		delete(e.dialCancel, peerID)
	}
	e.updateSendableCountLocked()
	hello := syncHelloPayload{
		ProtocolVersion: deviceSyncProtoVer,
		Name:            e.cfg.LocalName,
		Icon:            e.cfg.LocalIcon,
	}
	e.mu.Unlock()

	e.emitState()

	go e.syncWriteLoop(ctx, sess, hello)
	go e.syncReadLoop(ctx, sess)
}

func (e *deviceSyncEngine) syncWriteLoop(ctx context.Context, sess *activePeerSession, hello syncHelloPayload) {
	defer sess.close()

	if err := sess.writeJSONFrame(msgSyncHello, hello, deviceSyncControlTimeout); err != nil {
		return
	}

	ticker := time.NewTicker(e.cfg.Keepalive)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-sess.sendWake:
			for {
				item, ok := sess.takePending()
				if !ok {
					break
				}
				body, err := encodeSyncClipboardBody(syncClipboardMeta{
					Seq:         item.seq,
					CreatedAtMS: item.createdAtMS,
					SourceKind:  item.sourceKind,
					ContentType: item.contentType,
				}, item.payload)
				if err != nil {
					continue
				}
				if err := sess.writeFrame(msgSyncClipboard, body, deviceSyncTransferTimeout); err != nil {
					return
				}
			}
		case <-ticker.C:
			if err := sess.writeFrame(msgSyncPing, nil, deviceSyncControlTimeout); err != nil {
				return
			}
		}
	}
}

func (e *deviceSyncEngine) syncReadLoop(ctx context.Context, sess *activePeerSession) {
	remotePaused := false
	remoteUnpaired := false
	defer func() {
		sess.close()
		if remoteUnpaired {
			e.handleRemoteUnpair(sess)
			return
		}
		e.handleSessionClosed(sess, remotePaused)
	}()

	for {
		if ctx.Err() != nil {
			return
		}
		_ = sess.conn.SetReadDeadline(time.Now().Add(e.cfg.ReadIdleTimeout))
		msgType, length, err := readSyncFrameHeader(sess.conn)
		if err != nil {
			return
		}

		// Snapshot clipboard changeCount and apply generation BEFORE reading
		// multi-megabyte clipboard payloads so local copies or faster peer
		// deliveries arriving while transfer is in flight are never overwritten.
		var startChangeCount int64
		var startApplyGen uint64
		if msgType == msgSyncClipboard {
			if e.cfg.Clipboard != nil {
				startChangeCount = e.cfg.Clipboard.ChangeCount()
			}
			e.mu.Lock()
			startApplyGen = e.applyGen
			e.mu.Unlock()
			_ = sess.conn.SetReadDeadline(time.Now().Add(deviceSyncTransferTimeout))
		}

		body, err := readSyncFrameBody(sess.conn, length)
		if err != nil {
			return
		}

		switch msgType {
		case msgSyncHello:
			var hello syncHelloPayload
			if err := json.Unmarshal(body, &hello); err != nil || hello.ProtocolVersion != deviceSyncProtoVer {
				return
			}
			e.mu.Lock()
			if e.sessions[sess.peerID] != sess || sess.ready {
				e.mu.Unlock()
				return
			}
			sess.ready = true
			delete(e.reconnecting, sess.peerID)
			e.updateSendableCountLocked()
			e.mu.Unlock()
			e.updatePeerMetadata(sess.peerID, hello.Name, hello.Icon)
			e.emitState()
		case msgSyncPing:
			if err := sess.writeFrame(msgSyncPong, nil, deviceSyncControlTimeout); err != nil {
				return
			}
		case msgSyncPong:
			// Keepalive acknowledged.
		case msgSyncPaused:
			remotePaused = true
			return
		case msgSyncUnpair:
			remoteUnpaired = true
			return
		case msgSyncClipboard:
			if !e.peerClipRate.allow(sess.peerID, e.cfg.Clock()) {
				return
			}
			meta, payload, err := decodeSyncClipboardBody(body)
			if err != nil {
				return
			}
			if meta.Seq == 0 || meta.Seq <= sess.lastRecvSeq {
				// Out-of-order or replayed item: drop silently.
				continue
			}
			sess.lastRecvSeq = meta.Seq
			e.applyIncomingClipboard(sess, meta, payload, startChangeCount, startApplyGen)
		default:
			return
		}
	}
}

func (e *deviceSyncEngine) applyIncomingClipboard(sess *activePeerSession, meta syncClipboardMeta, payload []byte, startChangeCount int64, startApplyGen uint64) {
	if e.cfg.Clipboard == nil {
		return
	}
	if e.cfg.CanApplyIncoming != nil && !e.cfg.CanApplyIncoming() {
		return
	}

	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || e.sessions[sess.peerID] != sess || !sess.ready {
		e.mu.Unlock()
		return
	}
	dev, ok := e.peers[sess.peerID]
	if !ok || dev.Paused {
		e.mu.Unlock()
		return
	}
	if e.applyGen != startApplyGen {
		// Another sync item completed while this transfer was in flight.
		e.mu.Unlock()
		return
	}
	e.applyGen++
	e.mu.Unlock()

	switch meta.ContentType {
	case syncContentPNG:
		_ = e.cfg.Clipboard.WriteSilentPNG(payload, startChangeCount)
	case syncContentText:
		_ = e.cfg.Clipboard.WriteSilentText(string(payload), startChangeCount)
	}
}

func (e *deviceSyncEngine) updatePeerMetadata(peerID, name, icon string) {
	cleanName := sanitizeDeviceName(name)
	cleanIcon := sanitizeDeviceIcon(icon)
	e.mu.Lock()
	dev, ok := e.peers[peerID]
	if !ok || (dev.Name == cleanName && dev.Icon == cleanIcon) {
		e.mu.Unlock()
		return
	}
	dev.Name = cleanName
	dev.Icon = cleanIcon
	e.peers[peerID] = dev
	e.mu.Unlock()

	e.persist()
	e.emitState()
}

func (e *deviceSyncEngine) handleSessionClosed(sess *activePeerSession, remotePaused bool) {
	e.mu.Lock()
	if e.sessions[sess.peerID] == sess {
		delete(e.sessions, sess.peerID)
		delete(e.reconnecting, sess.peerID)
		e.updateSendableCountLocked()
		dev, ok := e.peers[sess.peerID]
		if ok && !dev.Paused && e.enabled && !e.sleeping && !remotePaused {
			if _, found := e.discovered[sess.peerID]; found {
				// A peer which unpaired offline may reject us after TLS connects.
				// Avoid a tight reconnect loop while awaiting a new pairing.
				var delay time.Duration
				if !sess.ready {
					delay = e.cfg.ReconnectBase
				}
				e.scheduleDialAfterLocked(sess.peerID, false, delay)
			}
		}
	}
	e.mu.Unlock()
	e.emitState()
}

// BroadcastClipboard sends a SnipTick-originated clipboard item to all currently
// online, non-paused paired peers. Offline and paused peers are skipped (no backfill).
func (e *deviceSyncEngine) BroadcastClipboard(sourceKind, contentType string, payload []byte) {
	// Zero-allocation fast path when sync is disabled or no online non-paused peers exist.
	if len(payload) == 0 || e.activeSendable.Load() == 0 {
		return
	}
	if err := validateSyncClipboardPayload(sourceKind, contentType, payload); err != nil {
		return
	}

	e.mu.Lock()
	if e.closed || !e.enabled || e.sleeping || len(e.sessions) == 0 {
		e.mu.Unlock()
		return
	}
	targets := make([]*activePeerSession, 0, len(e.sessions))
	for peerID, sess := range e.sessions {
		if dev, ok := e.peers[peerID]; ok && !dev.Paused && sess.ready {
			targets = append(targets, sess)
		}
	}
	if len(targets) == 0 {
		e.mu.Unlock()
		return
	}
	e.nextOutboundSeq++
	seq := e.nextOutboundSeq
	createdAtMS := e.cfg.Clock().UnixMilli()
	e.mu.Unlock()

	item := outboundClipboardItem{
		seq:         seq,
		createdAtMS: createdAtMS,
		sourceKind:  sourceKind,
		contentType: contentType,
		payload:     bytes.Clone(payload),
	}
	for _, sess := range targets {
		sess.enqueue(item)
	}
}

func (e *deviceSyncEngine) BroadcastScreenshot(png []byte) {
	e.BroadcastClipboard(syncSourceScreenshot, syncContentPNG, png)
}

func (e *deviceSyncEngine) BroadcastRecopy(png []byte) {
	e.BroadcastClipboard(syncSourceRecopy, syncContentPNG, png)
}

func (e *deviceSyncEngine) BroadcastOCRText(text string) {
	e.BroadcastClipboard(syncSourceOCR, syncContentText, []byte(text))
}

func (e *deviceSyncEngine) BroadcastColor(text string) {
	e.BroadcastClipboard(syncSourceColor, syncContentText, []byte(text))
}

func dialPeerAddresses(ctx context.Context, addresses []string, port int, tlsCfg *tls.Config) (*tls.Conn, error) {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	var lastErr error
	for _, host := range addresses {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		target := net.JoinHostPort(host, fmt.Sprintf("%d", port))
		rawConn, err := dialer.DialContext(ctx, "tcp", target)
		if err != nil {
			lastErr = err
			continue
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = tlsConn.Close()
			lastErr = err
			continue
		}
		return tlsConn, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no peer addresses")
	}
	return nil, lastErr
}
