package syncmdns

import (
	"errors"
	"math/bits"
	"testing"

	"github.com/libp2p/zeroconf/v2"
)

func TestBonjourName(t *testing.T) {
	for raw, want := range map[string]string{
		`\231\148\187\229\174\164 Mac`:     "画室 Mac",
		`Ethan\226\128\153s \"Mac\" \\123`: `Ethan’s "Mac" \123`,
		"画室 Mac":                           "画室 Mac",
	} {
		if got := DecodeName(raw); got != want {
			t.Errorf("decoded %q as %q, want %q", raw, got, want)
		}
	}
}

func TestBrowseWithOneFamilyUnavailable(t *testing.T) {
	for _, working := range []zeroconf.IPType{zeroconf.IPv4, zeroconf.IPv6, zeroconf.IPv4AndIPv6, 0} {
		var count int
		err := browseFamilies(func(family zeroconf.IPType, entries chan<- *zeroconf.ServiceEntry) error {
			if family&working == 0 {
				return errors.New("unavailable")
			}
			defer close(entries)
			entries <- &zeroconf.ServiceEntry{Port: 4242}
			return nil
		}, func(e *zeroconf.ServiceEntry) {
			if e.Port != 4242 {
				t.Errorf("unexpected entry: %+v", e)
			}
			count++
		})
		if working == 0 {
			if err == nil || count != 0 {
				t.Fatalf("expected both failures, got %v, %d results", err, count)
			}
		} else if err != nil || count != bits.OnesCount8(uint8(working)) {
			t.Fatalf("family %d: %v, %d results", working, err, count)
		}
	}
}
