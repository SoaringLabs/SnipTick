//go:build darwin && !ios && !sniptick_release

package main

import "testing"

func TestWindowCatalogSelectsVisibleSettings(t *testing.T) {
	settings := windowCatalogTestWindow{id: 1, ownProcess: true}
	otherApp := windowCatalogTestWindow{id: 2}
	preview := windowCatalogTestWindow{id: 3, ownProcess: true}
	overlay := windowCatalogTestWindow{id: 4, layer: 20, ownProcess: true}

	for _, tc := range []struct {
		name    string
		windows []windowCatalogTestWindow
		want    uint32
	}{
		{"Settings alone", []windowCatalogTestWindow{settings}, settings.id},
		{"Settings above another app", []windowCatalogTestWindow{settings, otherApp}, settings.id},
		{"Settings below another app", []windowCatalogTestWindow{otherApp, settings}, otherApp.id},
		{"Settings below internal windows", []windowCatalogTestWindow{overlay, preview, settings, otherApp}, settings.id},
		{"hidden Settings", []windowCatalogTestWindow{overlay, preview, otherApp}, otherApp.id},
		{"internal windows only", []windowCatalogTestWindow{overlay, preview}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := testFrontWindow(tc.windows, settings.id); got != tc.want {
				t.Fatalf("front selectable window = %d, want %d", got, tc.want)
			}
		})
	}
}
