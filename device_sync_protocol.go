package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	deviceSyncServiceType = "_sniptick._tcp"
	deviceSyncALPN        = "sniptick-sync/1"
	devicePairALPN        = "sniptick-pair/1"
	deviceSyncProtoVer    = 1

	deviceSyncMaxControlBytes   = 64 * 1024
	deviceSyncMaxMetaBytes      = 4 * 1024
	deviceSyncMaxTextBytes      = 2 * 1024 * 1024
	deviceSyncMaxImageBytes     = 32 * 1024 * 1024
	deviceSyncMaxNameRunes      = 64
	deviceSyncHandshakeTimeout  = 10 * time.Second
	deviceSyncControlTimeout    = 10 * time.Second
	deviceSyncTransferTimeout   = 20 * time.Second
	deviceSyncPairingTimeout    = 90 * time.Second
	deviceSyncKeepaliveInterval = 10 * time.Second
	deviceSyncReadIdleTimeout   = 28 * time.Second
)

const (
	deviceIconLaptop = "laptop"
	deviceIconStudio = "studio"
	deviceIconMini   = "mini"
	deviceIconIMac   = "imac"
)

const (
	syncSourceScreenshot = "screenshot"
	syncSourceRecopy     = "recopy"
	syncSourceOCR        = "ocr"
	syncSourceColor      = "color"

	syncContentPNG  = "image/png"
	syncContentText = "text/plain"
)

const (
	msgPairHello     uint8 = 1
	msgPairConfirm   uint8 = 2
	msgPairReject    uint8 = 3
	msgPairAck       uint8 = 4
	msgSyncHello     uint8 = 10
	msgSyncPing      uint8 = 11
	msgSyncPong      uint8 = 12
	msgSyncClipboard uint8 = 13
	msgSyncPaused    uint8 = 14
	msgSyncUnpair    uint8 = 15
)

var (
	pngMagicHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

	errSyncUntrustedPeer    = errors.New("untrusted peer")
	errSyncSelfConnect      = errors.New("cannot connect to self")
	errSyncInvalidCert      = errors.New("invalid peer certificate")
	errSyncFrameTooLarge    = errors.New("frame exceeds size limit")
	errSyncInvalidInput     = errors.New("invalid sync payload")
	errSyncRateLimited      = errors.New("rate limited")
	errSyncIdentityNotFound = errors.New("sync identity not found")
	errSyncIdentityCorrupt  = errors.New("sync identity corrupted")
)

type pairedDevice struct {
	ID        string `json:"id"`
	PublicKey string `json:"public_key"`
	Name      string `json:"name"`
	Icon      string `json:"icon,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
	PairedAt  int64  `json:"paired_at,omitempty"`
}

func (d pairedDevice) decodedPublicKey() (ed25519.PublicKey, bool) {
	raw, err := base64.StdEncoding.DecodeString(d.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}
	pub := ed25519.PublicKey(raw)
	if deviceIDFromPublicKey(pub) != d.ID {
		return nil, false
	}
	return pub, true
}

func sanitizeDeviceName(raw string) string {
	var b strings.Builder
	b.Grow(min(len(raw), deviceSyncMaxNameRunes*3))
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		if r == utf8.RuneError || unicode.IsControl(r) {
			continue
		}
		if count >= deviceSyncMaxNameRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	name := strings.TrimSpace(b.String())
	if name == "" {
		return "Mac"
	}
	return name
}

func sanitizeDeviceIcon(icon string) string {
	switch icon {
	case deviceIconStudio, deviceIconMini, deviceIconIMac:
		return icon
	default:
		return deviceIconLaptop
	}
}

func sanitizePairedDevices(list []pairedDevice) []pairedDevice {
	if len(list) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(list))
	out := make([]pairedDevice, 0, len(list))
	for _, dev := range list {
		raw, err := base64.StdEncoding.DecodeString(dev.PublicKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			continue
		}
		expectedID := deviceIDFromPublicKey(ed25519.PublicKey(raw))
		if dev.ID != "" && dev.ID != expectedID {
			continue
		}
		if _, dup := seen[expectedID]; dup {
			continue
		}
		seen[expectedID] = struct{}{}
		out = append(out, pairedDevice{
			ID:        expectedID,
			PublicKey: base64.StdEncoding.EncodeToString(raw),
			Name:      sanitizeDeviceName(dev.Name),
			Icon:      sanitizeDeviceIcon(dev.Icon),
			Paused:    dev.Paused,
			PairedAt:  dev.PairedAt,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func deviceIDFromPublicKey(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

type deviceIdentity struct {
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
	id         string
	cert       tls.Certificate
}

func generateDeviceIdentity() (*deviceIdentity, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	return newDeviceIdentityFromSeed(seed)
}

func newDeviceIdentityFromSeed(seed []byte) (*deviceIdentity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("invalid ed25519 seed length")
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	id := deviceIDFromPublicKey(pub)

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: id,
		},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &deviceIdentity{
		privateKey: priv,
		publicKey:  pub,
		id:         id,
		cert: tls.Certificate{
			Certificate: [][]byte{der},
			PrivateKey:  priv,
			Leaf:        leaf,
		},
	}, nil
}

func (id *deviceIdentity) seed() []byte {
	return bytes.Clone(id.privateKey.Seed())
}

func verifySelfSignedEd25519Cert(rawCerts [][]byte, now time.Time) (ed25519.PublicKey, string, error) {
	if len(rawCerts) != 1 {
		return nil, "", errSyncInvalidCert
	}
	cert, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return nil, "", errSyncInvalidCert
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return nil, "", errSyncInvalidCert
	}
	pub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, "", errSyncInvalidCert
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return nil, "", errSyncInvalidCert
	}
	peerID := deviceIDFromPublicKey(pub)
	if cert.Subject.CommonName != peerID {
		return nil, "", errSyncInvalidCert
	}
	return pub, peerID, nil
}

func extractVerifiedPeerFromState(cs tls.ConnectionState) (ed25519.PublicKey, string, error) {
	if len(cs.PeerCertificates) != 1 {
		return nil, "", errSyncInvalidCert
	}
	pub, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, "", errSyncInvalidCert
	}
	return pub, deviceIDFromPublicKey(pub), nil
}

func canonicalPeerContext(pubA, pubB ed25519.PublicKey) []byte {
	first, second := pubA, pubB
	if bytes.Compare(pubA, pubB) > 0 {
		first, second = pubB, pubA
	}
	ctx := make([]byte, 0, len("sniptick-pair-sas-v1\x00")+len(first)+len(second))
	ctx = append(ctx, "sniptick-pair-sas-v1\x00"...)
	ctx = append(ctx, first...)
	ctx = append(ctx, second...)
	return ctx
}

// derivePairingSAS derives a 6-digit Short Authentication String and a session-bound
// confirmation key from TLS 1.3 ExportKeyingMaterial (RFC 8446 / RFC 5705) and both
// peers' verified Ed25519 public keys using standard HKDF-SHA256.
func derivePairingSAS(cs tls.ConnectionState, localPub, remotePub ed25519.PublicKey) (code string, confirmKey []byte, err error) {
	if !cs.HandshakeComplete || cs.Version != tls.VersionTLS13 {
		return "", nil, errors.New("pairing requires completed TLS 1.3 session")
	}
	if len(localPub) != ed25519.PublicKeySize || len(remotePub) != ed25519.PublicKeySize {
		return "", nil, errors.New("invalid peer public keys")
	}
	ctx := canonicalPeerContext(localPub, remotePub)
	exported, err := cs.ExportKeyingMaterial("EXPERIMENTAL-sniptick-pair-sas-v1", ctx, 32)
	if err != nil {
		return "", nil, err
	}
	sasBytes, err := hkdf.Key(sha256.New, exported, ctx, "sniptick-sas-digits-v1", 8)
	if err != nil {
		return "", nil, err
	}
	confirmKey, err = hkdf.Key(sha256.New, exported, ctx, "sniptick-pair-confirm-v1", 32)
	if err != nil {
		return "", nil, err
	}
	num := binary.BigEndian.Uint64(sasBytes) % 1000000
	return fmt.Sprintf("%06d", num), confirmKey, nil
}

func computePairConfirmTag(confirmKey []byte, pub ed25519.PublicKey) ([]byte, error) {
	return hkdf.Key(sha256.New, confirmKey, pub, "sniptick-confirm-tag-v1", 32)
}

func verifyPairConfirmTag(confirmKey []byte, remotePub ed25519.PublicKey, tagB64 string) bool {
	got, err := base64.StdEncoding.DecodeString(tagB64)
	if err != nil || len(got) != 32 {
		return false
	}
	want, err := computePairConfirmTag(confirmKey, remotePub)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

type pairHelloPayload struct {
	ProtocolVersion int    `json:"protocol_version"`
	Name            string `json:"name"`
	Icon            string `json:"icon"`
}

type pairConfirmPayload struct {
	ConfirmTag string `json:"confirm_tag"`
}

type pairRejectPayload struct {
	Reason string `json:"reason,omitempty"`
}

type syncHelloPayload struct {
	ProtocolVersion int    `json:"protocol_version"`
	Name            string `json:"name"`
	Icon            string `json:"icon"`
}

type syncClipboardMeta struct {
	Seq         uint64 `json:"seq"`
	CreatedAtMS int64  `json:"created_at_ms"`
	SourceKind  string `json:"source_kind"`
	ContentType string `json:"content_type"`
}

// Only suppress Universal Clipboard for content the LAN transport accepts.
func syncPayloadEligible(payload []byte, image bool) bool {
	if image {
		return validateSyncClipboardPayload(syncSourceScreenshot, syncContentPNG, payload) == nil
	}
	return validateSyncClipboardPayload(syncSourceOCR, syncContentText, payload) == nil
}

func validateSyncClipboardPayload(sourceKind, contentType string, payload []byte) error {
	switch sourceKind {
	case syncSourceScreenshot, syncSourceRecopy:
		if contentType != syncContentPNG {
			return errSyncInvalidInput
		}
		if len(payload) <= len(pngMagicHeader) || len(payload) > deviceSyncMaxImageBytes {
			return errSyncInvalidInput
		}
		if !bytes.HasPrefix(payload, pngMagicHeader) {
			return errSyncInvalidInput
		}
		return nil
	case syncSourceOCR, syncSourceColor:
		if contentType != syncContentText {
			return errSyncInvalidInput
		}
		if len(payload) == 0 || len(payload) > deviceSyncMaxTextBytes {
			return errSyncInvalidInput
		}
		if !utf8.Valid(payload) {
			return errSyncInvalidInput
		}
		return nil
	default:
		return errSyncInvalidInput
	}
}

func encodeSyncClipboardBody(meta syncClipboardMeta, payload []byte) ([]byte, error) {
	if err := validateSyncClipboardPayload(meta.SourceKind, meta.ContentType, payload); err != nil {
		return nil, err
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if len(metaBytes) > deviceSyncMaxMetaBytes {
		return nil, errSyncFrameTooLarge
	}
	body := make([]byte, 2+len(metaBytes)+len(payload))
	binary.BigEndian.PutUint16(body[:2], uint16(len(metaBytes)))
	copy(body[2:], metaBytes)
	copy(body[2+len(metaBytes):], payload)
	return body, nil
}

func decodeSyncClipboardBody(body []byte) (syncClipboardMeta, []byte, error) {
	if len(body) < 2 {
		return syncClipboardMeta{}, nil, errSyncInvalidInput
	}
	metaLen := int(binary.BigEndian.Uint16(body[:2]))
	if metaLen == 0 || metaLen > deviceSyncMaxMetaBytes || 2+metaLen > len(body) {
		return syncClipboardMeta{}, nil, errSyncInvalidInput
	}
	var meta syncClipboardMeta
	if err := json.Unmarshal(body[2:2+metaLen], &meta); err != nil {
		return syncClipboardMeta{}, nil, errSyncInvalidInput
	}
	payload := body[2+metaLen:]
	if err := validateSyncClipboardPayload(meta.SourceKind, meta.ContentType, payload); err != nil {
		return syncClipboardMeta{}, nil, err
	}
	return meta, payload, nil
}

func maxFrameSizeForType(msgType uint8) int {
	if msgType == msgSyncClipboard {
		return 2 + deviceSyncMaxMetaBytes + deviceSyncMaxImageBytes
	}
	return deviceSyncMaxControlBytes
}

func writeSyncFrame(w io.Writer, msgType uint8, payload []byte) error {
	if len(payload) > maxFrameSizeForType(msgType) {
		return errSyncFrameTooLarge
	}
	var hdr [5]byte
	hdr[0] = msgType
	binary.BigEndian.PutUint32(hdr[1:5], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func writeSyncJSONFrame(w io.Writer, msgType uint8, v any) error {
	var data []byte
	if v != nil {
		var err error
		data, err = json.Marshal(v)
		if err != nil {
			return err
		}
	}
	return writeSyncFrame(w, msgType, data)
}

func readSyncFrameHeader(r io.Reader) (uint8, int, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, err
	}
	msgType := hdr[0]
	length := binary.BigEndian.Uint32(hdr[1:5])
	if int64(length) > int64(maxFrameSizeForType(msgType)) {
		return 0, 0, errSyncFrameTooLarge
	}
	return msgType, int(length), nil
}

func readSyncFrameBody(r io.Reader, length int) ([]byte, error) {
	if length == 0 {
		return nil, nil
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func readSyncFrame(r io.Reader) (uint8, []byte, error) {
	msgType, length, err := readSyncFrameHeader(r)
	if err != nil {
		return 0, nil, err
	}
	body, err := readSyncFrameBody(r, length)
	if err != nil {
		return 0, nil, err
	}
	return msgType, body, nil
}

type syncSlidingWindowLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string][]time.Time
}

func newSyncSlidingWindowLimiter(limit int, window time.Duration) *syncSlidingWindowLimiter {
	return &syncSlidingWindowLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string][]time.Time),
	}
}

func (l *syncSlidingWindowLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	if len(l.entries) > 256 {
		for k, times := range l.entries {
			if len(times) == 0 || times[len(times)-1].Before(cutoff) {
				delete(l.entries, k)
			}
		}
	}
	times := l.entries[key]
	keep := times[:0]
	for _, ts := range times {
		if !ts.Before(cutoff) {
			keep = append(keep, ts)
		}
	}
	if len(keep) >= l.limit {
		l.entries[key] = keep
		return false
	}
	l.entries[key] = append(keep, now)
	return true
}
