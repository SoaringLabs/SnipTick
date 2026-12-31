//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"
)

func TestRecentCaptureStoreRoundTripPreservesComposedPNGAndMetadata(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	t1 := time.Date(2026, time.December, 9, 10, 15, 0, 0, loc)
	t2 := time.Date(2026, time.December, 9, 14, 42, 30, 0, loc)

	root := filepath.Join(t.TempDir(), "RecentCaptures")
	store := newRecentCaptureStore(root)

	basePNG := testCopyPNG(0, 120, 80)
	composedPNG := testComposedPNG(
		basePNG,
		[]markupTestOutline{{
			bounds:         markupRectangle{left: 0.1, top: 0.1, right: 0.5, bottom: 0.5},
			strokeFraction: 0.03,
			rgb:            markupRectangleRed,
			shape:          markupShapeRectangle,
		}},
		[]redactionTestMark{{
			bounds: normalizedRect{Left: 0.55, Top: 0.2, Right: 0.9, Bottom: 0.7},
			style:  redactionTestStyleSolid,
		}},
	)
	if len(composedPNG) == 0 || bytes.Equal(composedPNG, basePNG) {
		t.Fatal("expected distinct composed PNG with baked-in annotation and redaction")
	}
	thumbPixels, thumbW, thumbH := testCopyThumbnailRGBA(120, 80)

	rec1, err := store.Save("", t1, basePNG, thumbPixels, thumbW, thumbH, 120, 80, t1)
	if err != nil {
		t.Fatalf("save first capture: %v", err)
	}
	rec2, err := store.Save("", t2, composedPNG, thumbPixels, thumbW, thumbH, 120, 80, t2)
	if err != nil {
		t.Fatalf("save composed capture: %v", err)
	}

	// Simulate quit and reopen on the same local date using a fresh store instance.
	reopened := newRecentCaptureStore(root)
	loaded, err := reopened.ReconcileAndLoad(t2.Add(20*time.Minute), true)
	if err != nil {
		t.Fatalf("reopen load: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("loaded %d records, want 2", len(loaded))
	}
	// Latest-first ordering.
	if loaded[0].ID != rec2.ID || loaded[1].ID != rec1.ID {
		t.Fatalf("order = [%s, %s], want [%s, %s]", loaded[0].ID, loaded[1].ID, rec2.ID, rec1.ID)
	}
	if !loaded[0].CapturedAt.Equal(t2) || loaded[0].Width != 120 || loaded[0].Height != 80 || loaded[0].PNGSize != len(composedPNG) {
		t.Fatalf("unexpected reloaded metadata: %+v", loaded[0])
	}
	if loaded[0].ThumbPath == "" || loaded[0].ThumbWidth <= 0 || loaded[0].ThumbHeight <= 0 {
		t.Fatalf("expected persisted thumbnail metadata, got %+v", loaded[0])
	}

	gotComposed, err := reopened.ReadPNG(loaded[0])
	if err != nil {
		t.Fatalf("read stored composed PNG: %v", err)
	}
	if !bytes.Equal(gotComposed, composedPNG) {
		t.Fatal("reloaded PNG bytes differ from finalized composed PNG")
	}
	if !testVerifyImageIODecodesPNG(gotComposed, 120, 80) {
		t.Fatal("ImageIO could not decode stored composed PNG")
	}

	thumbRGBA, err := reopened.LoadThumbnailRGBA(loaded[0])
	if err != nil || thumbRGBA == nil {
		t.Fatalf("load thumbnail: %v", err)
	}
	if thumbRGBA.Bounds().Dx() > recentCaptureThumbMaxW || thumbRGBA.Bounds().Dy() > recentCaptureThumbMaxH {
		t.Fatalf("thumbnail exceeds bounds: %v", thumbRGBA.Bounds())
	}
}
