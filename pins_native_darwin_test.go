//go:build darwin && !ios && !sniptick_release

package main

import (
	"testing"
)

func TestPinPlacementAndSnapping(t *testing.T) {
	var result int
	runOnMainThread(func() { result = testPinGeometry() })
	if result != 0 {
		t.Fatalf("native geometry case %d failed", result)
	}
}
