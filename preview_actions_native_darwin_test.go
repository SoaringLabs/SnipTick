//go:build darwin && !ios && !sniptick_release

package main

import "testing"

func TestNativePreviewFramePlacementAllFourCorners(t *testing.T) {
	type rect struct{ x, y, w, h float64 }
	cases := []struct {
		name string
		area rect
		w, h int
		pos  previewPosition
		want rect
	}{
		{"primary bottom-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomRight, rect{1078, 50, 360, 220}},
		{"primary bottom-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionBottomLeft, rect{2, 50, 360, 220}},
		{"primary top-right", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopRight, rect{1078, 653, 360, 220}},
		{"primary top-left", rect{0, 48, 1440, 827}, 360, 220, previewPositionTopLeft, rect{2, 653, 360, 220}},
		{"secondary negative bottom-left", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionBottomLeft, rect{-1918, -98, 360, 220}},
		{"secondary negative top-right", rect{-1920, -100, 1920, 1055}, 360, 220, previewPositionTopRight, rect{-362, 733, 360, 220}},
		{"tight area clamps to min origin", rect{10, 20, 300, 180}, 360, 220, previewPositionTopLeft, rect{10, 20, 360, 220}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, w, h := testPreviewFrame(tc.area.x, tc.area.y, tc.area.w, tc.area.h, tc.w, tc.h, tc.pos)
			got := rect{x, y, w, h}
			if got != tc.want {
				t.Fatalf("frame = %+v; want %+v", got, tc.want)
			}
		})
	}
}
