//go:build darwin && !ios

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// Windows does not compile the AppKit headers. Catch a designer changing a
// spring, distance or color on only one of the two desktop implementations.
func TestDesktopMotionAndAccentMatchAppKit(t *testing.T) {
	values := map[string]float64{
		"SNPPanelOpenMS": motionPanelOpenMS, "SNPPanelCloseMS": motionPanelCloseMS,
		"SNPPanelK": motionPanelK, "SNPPanelDamping": motionPanelDamping,
		"SNPPanelScale": motionPanelScale, "SNPPanelTravel": motionPanelTravel,
		"SNPPanelExitScale": motionPanelExitScale, "SNPPanelExitTravel": motionPanelExitTravel,
		"SNPReducedMS": motionReducedMS, "SNPCopyMS": motionCopyMS, "SNPCopyK": motionCopyK,
		"SNPCopyDamping": motionCopyDamping, "SNPCopyScale": motionCopyScale,
		"SNPPressMS": motionPressMS, "SNPReleaseMS": motionReleaseMS, "SNPReleaseK": motionReleaseK,
		"SNPReleaseDamping": motionReleaseDamping, "SNPPressScale": motionPressScale,
		"SNPToolbarExitMS": motionToolbarExitMS, "SNPToolbarExitTravel": motionToolbarExitTravel,
		"SNPToolbarExitScale": motionToolbarExitScale, "SNPToastHoldMS": motionToastHoldMS,
		"SNP_ACCENT_LIGHT": snipTickAccentLight, "SNP_ACCENT_DARK": snipTickAccentDark,
	}
	for _, file := range []string{"motion_darwin.h", "native.h"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			parts := strings.Fields(line)
			if len(parts) < 3 || parts[0] != "#define" {
				continue
			}
			got, ok := values[parts[1]]
			if !ok {
				continue
			}
			want, err := strconv.ParseFloat(parts[2], 64)
			if strings.HasPrefix(parts[2], "0x") {
				var color uint64
				color, err = strconv.ParseUint(parts[2], 0, 32)
				want = float64(color)
			}
			if err != nil || got != want {
				t.Errorf("%s %s: AppKit %s, desktop %v", file, parts[1], parts[2], got)
			}
			delete(values, parts[1])
		}
	}
	for name := range values {
		t.Errorf("missing AppKit token %s", name)
	}
}
