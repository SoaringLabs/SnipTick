// Package syncmdns adapts the Windows zeroconf browser to Bonjour services.
package syncmdns

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/libp2p/zeroconf/v2"
)

// Browse keeps working on single-stack networks. The default dual-stack client
// requires both multicast sockets to open, even if only one is usable.
func Browse(ctx context.Context, service string, found func(*zeroconf.ServiceEntry)) error {
	return browseFamilies(func(family zeroconf.IPType, entries chan<- *zeroconf.ServiceEntry) error {
		return zeroconf.Browse(ctx, service, "local.", entries, zeroconf.SelectIPTraffic(family))
	}, found)
}

func browseFamilies(browse func(zeroconf.IPType, chan<- *zeroconf.ServiceEntry) error, found func(*zeroconf.ServiceEntry)) error {
	// Each browser closes its own channel on shutdown, except on setup failure.
	// Keep callbacks serialized so both browsers share one peer expiry clock.
	v4, v6 := make(chan *zeroconf.ServiceEntry), make(chan *zeroconf.ServiceEntry)
	done := make(chan error, 2)
	go func() { done <- browse(zeroconf.IPv4, v4) }()
	go func() { done <- browse(zeroconf.IPv6, v6) }()
	var results []error
	for len(results) < 2 {
		select {
		case entry, ok := <-v4:
			if !ok {
				v4 = nil
				continue
			}
			found(entry)
		case entry, ok := <-v6:
			if !ok {
				v6 = nil
				continue
			}
			found(entry)
		case err := <-done:
			results = append(results, err)
		}
	}
	if results[0] != nil && results[1] != nil {
		return errors.Join(results...)
	}
	return nil
}

// DecodeName reverses the DNS presentation escapes used by zeroconf for
// non-ASCII TXT bytes, quotes and backslashes. Decimal escapes are UTF-8 bytes.
func DecodeName(s string) string {
	var name strings.Builder
	for {
		before, tail, ok := strings.Cut(s, `\`)
		name.WriteString(before)
		if !ok || len(tail) == 0 {
			break
		}
		if len(tail) >= 3 {
			if b, err := strconv.ParseUint(tail[:3], 10, 8); err == nil {
				name.WriteByte(byte(b))
				s = tail[3:]
				continue
			}
		}
		name.WriteByte(tail[0])
		s = tail[1:]
	}
	return name.String()
}
