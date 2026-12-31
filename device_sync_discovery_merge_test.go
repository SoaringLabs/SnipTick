package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDiscoveredPeerRoundOutOfOrderAndDuplicates(t *testing.T) {
	peerID := strings.Repeat("a1", 32)

	t.Run("ipv4_then_ipv6", func(t *testing.T) {
		var round discoveredPeerRound
		firstIn := discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      54321,
			Addresses: []string{"192.168.1.10"},
		}
		first, ok, changed := round.Merge(firstIn)
		if !ok || !changed || !slices.Equal(first.Addresses, []string{"192.168.1.10"}) {
			t.Fatalf("first merge = (%+v, %v, %v), want immediate IPv4", first, ok, changed)
		}
		// Mutating both caller input and returned slice must not alias internal state.
		firstIn.Addresses[0] = "10.0.0.99"
		first.Addresses[0] = "10.0.0.88"

		second, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      54321,
			Addresses: []string{"fd90::23"},
		})
		if !ok || !changed || !slices.Equal(second.Addresses, []string{"192.168.1.10", "fd90::23"}) {
			t.Fatalf("second merge = (%+v, %v, %v), want IPv4 before IPv6", second, ok, changed)
		}

		// Duplicate address forms (same v4, mapped v4, uncanonical v6) must not re-emit.
		dup, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      54321,
			Addresses: []string{"::ffff:192.168.1.10", "fd90:0000::0023", "fe80::1", "127.0.0.1"},
		})
		if !ok || changed || !slices.Equal(dup.Addresses, []string{"192.168.1.10", "fd90::23"}) {
			t.Fatalf("duplicate merge = (%+v, %v, %v), want ok=true changed=false", dup, ok, changed)
		}
	})

	t.Run("ipv6_then_ipv4", func(t *testing.T) {
		var round discoveredPeerRound
		first, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "Office PC",
			Icon:      deviceIconIMac,
			Port:      54321,
			Addresses: []string{"fd90::23"},
		})
		if !ok || !changed || !slices.Equal(first.Addresses, []string{"fd90::23"}) {
			t.Fatalf("first merge = (%+v, %v, %v), want immediate IPv6", first, ok, changed)
		}
		savedFirst := slices.Clone(first.Addresses)

		second, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "Office PC",
			Icon:      deviceIconIMac,
			Port:      54321,
			Addresses: []string{"192.168.1.10", "192.168.1.11"},
		})
		if !ok || !changed || !slices.Equal(second.Addresses, []string{"192.168.1.10", "192.168.1.11", "fd90::23"}) {
			t.Fatalf("second merge = (%+v, %v, %v), want IPv4 prioritized", second, ok, changed)
		}
		if !slices.Equal(first.Addresses, savedFirst) {
			t.Fatalf("earlier emitted slice mutated to %v, want %v", first.Addresses, savedFirst)
		}
	})

	t.Run("port_change_replaces_stale_addresses", func(t *testing.T) {
		var round discoveredPeerRound
		if _, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40001,
			Addresses: []string{"192.168.1.10", "fd90::10"},
		}); !ok || !changed {
			t.Fatal("initial merge failed")
		}

		// Listener restarted on a new port; drop addresses from the old port.
		rebound, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40002,
			Addresses: []string{"fd90::20"},
		})
		if !ok || !changed || rebound.Port != 40002 || !slices.Equal(rebound.Addresses, []string{"fd90::20"}) {
			t.Fatalf("rebound merge = (%+v, %v, %v), want port 40002 with only new address", rebound, ok, changed)
		}

		// IPv4 for the new port arrives next and is prioritized ahead of the new port's IPv6.
		merged, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40002,
			Addresses: []string{"192.168.1.20"},
		})
		if !ok || !changed || merged.Port != 40002 || !slices.Equal(merged.Addresses, []string{"192.168.1.20", "fd90::20"}) {
			t.Fatalf("post-rebound merge = (%+v, %v, %v), want [192.168.1.20 fd90::20]", merged, ok, changed)
		}
	})

	t.Run("invalid_addresses_ignored_without_clobbering", func(t *testing.T) {
		var round discoveredPeerRound
		if _, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40001,
			Addresses: []string{"192.168.1.10"},
		}); !ok || !changed {
			t.Fatal("initial merge failed")
		}
		if _, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40002,
			Addresses: []string{"", "not-an-ip", "0.0.0.0", "::", "127.0.0.1", "::1", "224.0.0.251", "ff02::fb", "fe80::1"},
		}); ok || changed {
			t.Fatalf("accepted invalid-only update: ok=%v changed=%v", ok, changed)
		}
		// Existing peer state on port 40001 must remain intact.
		got, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "画室 Mac",
			Icon:      deviceIconLaptop,
			Port:      40001,
			Addresses: []string{"fd90::10"},
		})
		if !ok || !changed || got.Port != 40001 || !slices.Equal(got.Addresses, []string{"192.168.1.10", "fd90::10"}) {
			t.Fatalf("state after invalid update = (%+v, %v, %v)", got, ok, changed)
		}
	})

	t.Run("metadata_update_and_empty_preservation", func(t *testing.T) {
		var round discoveredPeerRound
		if _, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "Old Name",
			Icon:      deviceIconLaptop,
			Port:      5000,
			Addresses: []string{"192.168.1.10"},
		}); !ok || !changed {
			t.Fatal("initial merge failed")
		}
		// Empty metadata on a duplicate entry must not erase existing name/icon or trigger re-emit.
		kept, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Port:      5000,
			Addresses: []string{"192.168.1.10"},
		})
		if !ok || changed || kept.Name != "Old Name" || kept.Icon != deviceIconLaptop {
			t.Fatalf("empty metadata merge = (%+v, %v, %v), want preserved metadata and changed=false", kept, ok, changed)
		}
		// Updated name/icon triggers a callback with merged addresses intact.
		renamed, ok, changed := round.Merge(discoveredPeer{
			ID:        peerID,
			Name:      "New Name",
			Icon:      deviceIconStudio,
			Port:      5000,
			Addresses: []string{"192.168.1.10"},
		})
		if !ok || !changed || renamed.Name != "New Name" || renamed.Icon != deviceIconStudio {
			t.Fatalf("renamed merge = (%+v, %v, %v), want updated metadata and changed=true", renamed, ok, changed)
		}
	})
}

func TestBrowseDiscoveredPeersRoundsExpiryAndCancel(t *testing.T) {
	peerID := strings.Repeat("b2", 32)
	now := time.Date(2026, 12, 31, 22, 0, 0, 0, time.UTC)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var ups []discoveredPeer
	var downs []string
	var errs []error
	roundNum := 0

	browseDiscoveredPeers(ctx, deviceSyncDiscoveryCallbacks{
		OnPeerUp: func(peer discoveredPeer) {
			// Verify no slice aliasing by mutating the delivered copy after recording it.
			ups = append(ups, discoveredPeer{
				ID:        peer.ID,
				Name:      peer.Name,
				Icon:      peer.Icon,
				Port:      peer.Port,
				Addresses: slices.Clone(peer.Addresses),
			})
			peer.Addresses[0] = "mutated"
		},
		OnPeerDown: func(id string) {
			downs = append(downs, id)
		},
		OnError: func(err error, _ bool) {
			errs = append(errs, err)
			cancel() // Interrupt the retry delay as soon as the error is delivered.
		},
	}, func(_ context.Context, found func(discoveredPeer)) error {
		roundNum++
		switch roundNum {
		case 1:
			// Round 1: v4 arrives first, then unreachable v6, then duplicate v4 later in the round.
			found(discoveredPeer{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.10"}})
			found(discoveredPeer{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"fd90::1"}})
			now = now.Add(20 * time.Second)
			found(discoveredPeer{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.10"}})
			now = now.Add(10 * time.Second)
			return nil
		case 2:
			// Round 2: new round drops stale fd90::1; only new IPv4 is seen.
			found(discoveredPeer{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.11"}})
			now = now.Add(30 * time.Second)
			return nil
		case 3:
			// Round 3: peer not seen, elapsed since lastSeen is 60s (< 65s) -> still alive.
			now = now.Add(30 * time.Second)
			return nil
		case 4:
			// Round 4: peer was still alive after Round 3 (60s < 65s); now elapsed becomes 90s (>= 65s).
			if len(downs) != 0 {
				t.Fatalf("peer expired early after 60s: %v", downs)
			}
			now = now.Add(30 * time.Second)
			return nil
		case 5:
			// Round 5: browse error while scan is active -> OnError fires, then cancel during retry.
			return errors.New("mdns unavailable")
		default:
			cancel()
			return nil
		}
	}, time.Second, 65*time.Second, time.Hour, func() time.Time { return now })

	if len(ups) != 3 {
		t.Fatalf("got %d OnPeerUp calls, want 3: %+v", len(ups), ups)
	}
	if !slices.Equal(ups[0].Addresses, []string{"192.168.1.10"}) {
		t.Fatalf("ups[0] = %+v, want [192.168.1.10]", ups[0])
	}
	if !slices.Equal(ups[1].Addresses, []string{"192.168.1.10", "fd90::1"}) {
		t.Fatalf("ups[1] = %+v, want [192.168.1.10 fd90::1]", ups[1])
	}
	if !slices.Equal(ups[2].Addresses, []string{"192.168.1.11"}) {
		t.Fatalf("ups[2] after round reset = %+v, want [192.168.1.11] without stale addresses", ups[2])
	}
	if !slices.Equal(downs, []string{peerID}) {
		t.Fatalf("downs = %v, want [%s]", downs, peerID)
	}
	if len(errs) != 1 || errs[0].Error() != "mdns unavailable" {
		t.Fatalf("errs = %v, want [mdns unavailable]", errs)
	}
}

func TestDiscoveredPeerMergePreservesIPv4InEngine(t *testing.T) {
	hub := newMemDiscoveryHub()
	pc := newTestSyncNode(t, hub, "Office PC", deviceIconIMac, true, nil, nil)
	peerID := strings.Repeat("c3", 32)

	var round discoveredPeerRound
	for _, incoming := range []discoveredPeer{
		{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 57671, Addresses: []string{"192.168.7.21"}},
		{ID: peerID, Name: "画室 Mac", Icon: deviceIconLaptop, Port: 57671, Addresses: []string{"fd90::23"}},
	} {
		merged, ok, changed := round.Merge(incoming)
		if !ok || !changed {
			t.Fatalf("merge failed for %+v", incoming)
		}
		pc.engine.handlePeerDiscovered(pc.engine.networkGen, merged)
	}

	pc.engine.mu.Lock()
	got := pc.engine.discovered[peerID]
	pc.engine.mu.Unlock()
	if !slices.Equal(got.Addresses, []string{"192.168.7.21", "fd90::23"}) {
		t.Fatalf("engine discovered addresses = %v, want IPv4 kept ahead of IPv6", got.Addresses)
	}
}

func TestBrowseDiscoveredPeersDuplicateRefreshesLastSeenAndMidRoundCancel(t *testing.T) {
	peerID := strings.Repeat("d4", 32)

	t.Run("duplicate_refreshes_lastSeen", func(t *testing.T) {
		now := time.Date(2026, 12, 31, 22, 10, 0, 0, time.UTC)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var upCount int
		var downs []string
		roundNum := 0
		browseDiscoveredPeers(ctx, deviceSyncDiscoveryCallbacks{
			OnPeerUp:   func(discoveredPeer) { upCount++ },
			OnPeerDown: func(id string) { downs = append(downs, id) },
		}, func(_ context.Context, found func(discoveredPeer)) error {
			roundNum++
			switch roundNum {
			case 1:
				// Initial discovery at t=0, duplicate at t=25s (must refresh lastSeen without OnPeerUp).
				found(discoveredPeer{ID: peerID, Name: "Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.10"}})
				now = now.Add(25 * time.Second)
				found(discoveredPeer{ID: peerID, Name: "Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.10"}})
				now = now.Add(5 * time.Second) // t=30s
				return nil
			case 2:
				// Silent round ending at t=85s: 60s since duplicate (< 65s), so peer must stay up.
				now = now.Add(55 * time.Second) // t=85s
				return nil
			case 3:
				// Peer must still be alive after Round 2 (60s since duplicate < 65s).
				if len(downs) != 0 {
					t.Fatalf("duplicate arrival did not refresh lastSeen; expired early: %v", downs)
				}
				// Next silent round ending at t=95s: 70s since duplicate (>= 65s) -> OnPeerDown.
				now = now.Add(10 * time.Second) // t=95s
				return nil
			default:
				cancel()
				return nil
			}
		}, time.Second, 65*time.Second, time.Second, func() time.Time { return now })

		if upCount != 1 {
			t.Fatalf("got %d OnPeerUp calls, want 1 (duplicate should not re-emit)", upCount)
		}
		if !slices.Equal(downs, []string{peerID}) {
			t.Fatalf("downs = %v, want [%s]", downs, peerID)
		}
	})

	t.Run("cancel_mid_round_stops_callbacks", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var upCount, downCount, errCount int
		browseDiscoveredPeers(ctx, deviceSyncDiscoveryCallbacks{
			OnPeerUp:   func(discoveredPeer) { upCount++ },
			OnPeerDown: func(string) { downCount++ },
			OnError:    func(error, bool) { errCount++ },
		}, func(_ context.Context, found func(discoveredPeer)) error {
			found(discoveredPeer{ID: peerID, Name: "Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"192.168.1.10"}})
			cancel()
			found(discoveredPeer{ID: peerID, Name: "Mac", Icon: deviceIconLaptop, Port: 5000, Addresses: []string{"fd90::1"}})
			return errors.New("canceled")
		}, time.Second, 0, time.Second, time.Now)

		if upCount != 1 || downCount != 0 || errCount != 0 {
			t.Fatalf("callbacks after mid-round cancel: up=%d down=%d err=%d, want 1/0/0", upCount, downCount, errCount)
		}
	})
}
