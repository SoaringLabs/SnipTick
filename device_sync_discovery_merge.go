package main

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"
)

func normalizeDiscoveredIP(ip net.IP) (addr string, isV4 bool, ok bool) {
	if ip.To16() == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() {
		return "", false, false
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4.String(), true, true
	}
	if ip.IsLinkLocalUnicast() {
		return "", false, false
	}
	return ip.String(), false, true
}

func normalizeDiscoveredAddr(raw string) (addr string, isV4 bool, ok bool) {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return "", false, false
	}
	return normalizeDiscoveredIP(ip)
}

type peerRoundState struct {
	name string
	icon string
	port int
	v4   []string
	v6   []string
}

// discoveredPeerRound merges valid addresses for each peer seen within a single
// browse round, keeping IPv4 addresses ahead of IPv6 addresses without aliasing
// returned slices.
type discoveredPeerRound struct {
	peers map[string]*peerRoundState
}

func (r *discoveredPeerRound) Merge(peer discoveredPeer) (merged discoveredPeer, ok bool, changed bool) {
	if peer.ID == "" || peer.Port < 1 || peer.Port > 65535 {
		return discoveredPeer{}, false, false
	}
	state := r.peers[peer.ID]
	if state == nil || state.port != peer.Port {
		// A new listener must not inherit addresses from the old port.
		state = &peerRoundState{port: peer.Port}
	}
	for _, raw := range peer.Addresses {
		addr, isV4, valid := normalizeDiscoveredAddr(raw)
		if !valid {
			continue
		}
		ok = true
		family := &state.v6
		if isV4 {
			family = &state.v4
		}
		if !slices.Contains(*family, addr) {
			*family = append(*family, addr)
			changed = true
		}
	}
	if !ok {
		return discoveredPeer{}, false, false
	}
	if peer.Name != "" && peer.Name != state.name {
		state.name = peer.Name
		changed = true
	}
	if peer.Icon != "" && peer.Icon != state.icon {
		state.icon = peer.Icon
		changed = true
	}
	if r.peers == nil {
		r.peers = make(map[string]*peerRoundState)
	}
	r.peers[peer.ID] = state

	merged = discoveredPeer{
		ID:        peer.ID,
		Name:      state.name,
		Icon:      state.icon,
		Addresses: slices.Concat(state.v4, state.v6),
		Port:      state.port,
	}
	return merged, true, changed
}

func browseDiscoveredPeers(
	ctx context.Context,
	cb deviceSyncDiscoveryCallbacks,
	browseRound func(ctx context.Context, found func(discoveredPeer)) error,
	roundTimeout, peerExpiry, retryDelay time.Duration,
	now func() time.Time,
) {
	lastSeen := make(map[string]time.Time)
	for ctx.Err() == nil {
		scan, stop := context.WithTimeout(ctx, roundTimeout)
		var round discoveredPeerRound
		err := browseRound(scan, func(peer discoveredPeer) {
			if ctx.Err() != nil {
				return
			}
			merged, ok, changed := round.Merge(peer)
			if !ok {
				return
			}
			lastSeen[merged.ID] = now()
			if changed && ctx.Err() == nil && cb.OnPeerUp != nil {
				cb.OnPeerUp(merged)
			}
		})
		failed := scan.Err() == nil && err != nil
		stop()
		if ctx.Err() != nil {
			return
		}
		if failed && cb.OnError != nil {
			cb.OnError(err, false)
		}
		current := now()
		for id, seen := range lastSeen {
			if current.Sub(seen) >= peerExpiry {
				delete(lastSeen, id)
				if cb.OnPeerDown != nil {
					cb.OnPeerDown(id)
				}
			}
		}
		if failed {
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}
