//go:build darwin && !ios && !sniptick_release

package main

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

// Measure only the synchronous history insertion, after the native copy and
// before persistence. Payload sizes match the PNG profile's synthetic images.
func BenchmarkRecordRecentCapture(b *testing.B) {
	for _, kib := range []int{32, 10816, 52861, 70480} {
		b.Run(fmt.Sprintf("%dKiB", kib), func(b *testing.B) {
			data := make([]byte, kib<<10)
			for i := range data {
				data[i] = byte(i)
			}
			b.ReportAllocs()
			for b.Loop() {
				var a snipTick
				a.recordRecentCapture(data, nil, 0, 0, 5856, 3080)
				runtime.KeepAlive(a.recent.items)
			}
		})
	}
}

func BenchmarkReconcileRecentCaptures(b *testing.B) {
	for _, n := range []int{0, 100, 1000} {
		b.Run(fmt.Sprintf("%dItems", n), func(b *testing.B) {
			var a snipTick
			now := time.Now()
			for range n {
				a.recent.items = append(a.recent.items, &recentCaptureItem{record: recentCaptureRecord{CapturedAt: now}})
			}
			b.ReportAllocs()
			for b.Loop() {
				a.reconcileRecentCaptures(now)
			}
		})
	}
}
