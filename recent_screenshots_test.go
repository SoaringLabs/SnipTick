//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func testRecentAppWithClock(t *testing.T, now *time.Time) (*snipTick, *recentCaptureStore) {
	t.Helper()
	store := newRecentCaptureStore(filepath.Join(t.TempDir(), "RecentCaptures"))
	a := &snipTick{
		prefs:        defaultPreferences(),
		permission:   true,
		registered:   true,
		settingsPage: settingsRecent,
	}
	a.recent.store = store
	a.recent.activeDate = localDateKey(*now)
	a.recent.nowFn = func() time.Time { return *now }
	return a, store
}

func testMakeRecentItems(t *testing.T, now time.Time, count int) []*recentCaptureItem {
	t.Helper()
	items := make([]*recentCaptureItem, count)
	for i := range count {
		capturedAt := now.Add(-time.Duration(i*7) * time.Minute)
		w, h := 1290, 888
		switch i % 3 {
		case 1:
			w, h = 1600, 600
		case 2:
			w, h = 540, 960
		}
		pngBytes := testCopyPNG(0, 64, 40)
		bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 40)))
		items[i] = &recentCaptureItem{
			record: recentCaptureRecord{
				ID:         fmt.Sprintf("cap-test-%02d", i),
				CapturedAt: capturedAt,
				LocalDate:  localDateKey(capturedAt),
				Width:      w,
				Height:     h,
				PNGSize:    len(pngBytes),
			},
			pendingPNG: pngBytes,
			bitmap:     bmp,
		}
	}
	return items
}

func TestRecentCapturesNamespaceIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	prev := appBundleID
	t.Cleanup(func() { appBundleID = prev })

	appBundleID = productionBundleID
	prodDir, err := recentCapturesDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(prodDir) != "RecentCaptures" || filepath.Base(filepath.Dir(prodDir)) != "SnipTick" {
		t.Fatalf("unexpected production recent captures dir: %s", prodDir)
	}

	appBundleID = productionBundleID + ".dev"
	devDir, err := recentCapturesDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(devDir) != "RecentCaptures" || filepath.Base(filepath.Dir(devDir)) != "SnipTick Dev" {
		t.Fatalf("unexpected dev recent captures dir: %s", devDir)
	}
	if prodDir == devDir {
		t.Fatalf("prod and dev recent captures dirs collided: %s", prodDir)
	}
}

func TestRecentCaptureOCRMetadataSurvivesReloadAndExpiresWithImage(t *testing.T) {
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.Local)
	store := newRecentCaptureStore(t.TempDir())
	data := testCopyPNG(0, 64, 40)
	first, err := store.Save("cap-ocr-text", now, data, nil, 0, 0, 64, 40, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save("cap-ocr-empty", now.Add(time.Second), data, nil, 0, 0, 64, 40, now)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.ReconcileAndLoad(now, false)
	if err != nil || len(loaded) != 2 || loaded[0].OCRText != nil || loaded[1].OCRText != nil {
		t.Fatalf("existing records should load as pending OCR: %v, %v", loaded, err)
	}

	want := "Checkout 订单"
	if err := store.WriteOCRText(first, want, now); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteOCRText(second, "", now); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.ReconcileAndLoad(now, false)
	if err != nil || len(loaded) != 2 || loaded[0].ID != second.ID || loaded[1].ID != first.ID ||
		loaded[0].OCRText == nil || *loaded[0].OCRText != "" || loaded[1].OCRText == nil || *loaded[1].OCRText != want {
		t.Fatalf("expected unrecognized and recognized records to round trip: %v, %v", loaded, err)
	}
	got, err := store.ReadPNG(loaded[1])
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("writing OCR changed the saved image: %v", err)
	}
	if removed, err := store.Delete(first); !removed || err != nil {
		t.Fatalf("delete failed: %t, %v", removed, err)
	}
	if err := store.WriteOCRText(first, want, now); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("late OCR should not recreate deleted metadata: %v", err)
	}
	tomorrow := now.AddDate(0, 0, 1)
	if err := store.WriteOCRText(second, want, tomorrow); !errors.Is(err, errRecentCaptureExpired) {
		t.Fatalf("late OCR should not write an expired capture: %v", err)
	}
	loaded, err = store.ReconcileAndLoad(tomorrow, true)
	if err != nil || len(loaded) != 0 {
		t.Fatalf("expected midnight cleanup to include OCR metadata: %v, %v", loaded, err)
	}
}

func TestRecentCapturesUISearchUsesOCRForFilteringAndLightbox(t *testing.T) {
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.Local)
	a, _ := testRecentAppWithClock(t, &now)
	r := &a.recent
	r.items = testMakeRecentItems(t, now, 4)
	r.items[1].record.OCRText = new("Checkout 订单")
	r.items[2].record.OCRText = new("发票")
	r.items[3].record.OCRText = new("Different CHECKOUT")

	var states []recentLightboxState
	r.lightboxShowFn = func(_ []byte, state recentLightboxState) bool {
		states = append(states, state)
		return true
	}
	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Now: now, Preferences: ui.Preferences{ReduceMotion: true},
	})
	search, found := view.AccessByRole(ui.RoleTextField, localized("Search Screenshot Text"))
	if !found {
		t.Fatal("missing search field")
	}
	view.ClickAt(search.Bounds.X+12, search.Bounds.Y+search.Bounds.H/2)
	view.Type("  checkout ")
	if got := r.visibleItems(); !slices.Equal(got, []*recentCaptureItem{r.items[1], r.items[3]}) {
		t.Fatalf("expected two case-insensitive matches, got %v", got)
	}
	view.Key(0, ui.KeyRight)
	if r.selectedItem() != r.items[1] {
		t.Fatal("editing the search field moved the gallery selection")
	}
	clickButton := func(label string) {
		t.Helper()
		btn, ok := view.AccessByRole(ui.RoleButton, localized(label))
		if !ok {
			t.Fatalf("missing %s button", label)
		}
		view.ClickAt(btn.Bounds.X+btn.Bounds.W/2, btn.Bounds.Y+btn.Bounds.H/2)
	}
	var copied bool
	var saved *recentCaptureItem
	r.copyFn = func([]byte) clipboardResult { copied = true; return clipboardCopied }
	r.saveFn = func(item *recentCaptureItem, _ []byte) (bool, error) { saved = item; return true, nil }
	clickButton("Copy")
	if !copied || r.feedbackID != r.items[1].record.ID {
		t.Fatal("copy did not target the first matching screenshot")
	}
	clickButton("Save")
	if saved != r.items[1] {
		t.Fatal("save did not target the first matching screenshot")
	}
	clickButton("Preview")
	a.stepRecentLightbox(1)
	if len(states) != 2 || !states[0].CanNext || states[0].IsLatest ||
		!states[1].CanPrev || states[1].CanNext || r.viewingID != r.items[3].record.ID {
		t.Fatalf("lightbox should navigate only search results: %+v", states)
	}
	a.recentLargePreviewClosed()
	view.Frame()
	clear, found := view.AccessByRole(ui.RoleButton, localized("Clear Search"))
	if !found {
		t.Fatal("missing inline clear action")
	}
	view.ClickAt(clear.Bounds.X+9, clear.Bounds.Y+9)
	view.Type("发票")
	if got := r.visibleItems(); !slices.Equal(got, []*recentCaptureItem{r.items[2]}) {
		t.Fatalf("expected one Chinese match after clearing the first search, got %v", got)
	}
	view.Type("随机")
	if !view.HasText(localized("No Matching Screenshots")) {
		t.Fatal("missing empty search result feedback")
	}
	view.Key(0, ui.KeyEscape)
	if r.searchQuery != "" {
		t.Fatal("Escape should clear the search")
	}
	view.SetSize(480, 500)
	view.Key(ui.Cmd, ui.KeyF)
	view.Type("发票")
	clickButton("Save")
	if saved != r.items[2] {
		t.Fatal("compact save button did not target the matching screenshot")
	}
	clickButton("Open Large Screenshot Preview")
	if r.viewingID != r.items[2].record.ID {
		t.Fatal("tile preview did not open the matching screenshot")
	}
}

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

func TestRecentCaptureReconcileDoesNotDecodeFullPNGsOnLoad(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, loc)
	root := filepath.Join(t.TempDir(), "RecentCaptures")
	dayDir := filepath.Join(root, "day-2026-12-09")
	if err := os.MkdirAll(dayDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Non-PNG placeholder bytes prove ReconcileAndLoad stats metadata without decoding full PNGs.
	pngBytes := []byte("not-decoded-on-startup")
	if err := os.WriteFile(filepath.Join(dayDir, "cap-lazy.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	meta := recentCaptureMetadata{
		Version:    recentCaptureFormatVersion,
		ID:         "cap-lazy",
		CapturedAt: now,
		LocalDate:  "2026-12-09",
		Width:      3840,
		Height:     2160,
		PNGSize:    len(pngBytes),
		PNGFile:    "cap-lazy.png",
	}
	raw, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dayDir, "cap-lazy.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store := newRecentCaptureStore(root)
	loaded, err := store.ReconcileAndLoad(now, true)
	if err != nil {
		t.Fatalf("ReconcileAndLoad: %v", err)
	}
	if len(loaded) != 1 || loaded[0].ID != "cap-lazy" || loaded[0].Width != 3840 || loaded[0].Height != 2160 {
		t.Fatalf("unexpected lazy-loaded record: %+v", loaded)
	}
}

func TestRecentCaptureMidnightRolloverPreservesExportsAndUnrelatedFiles(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	beforeMidnight := time.Date(2026, time.December, 9, 23, 59, 45, 0, loc)
	afterMidnight := time.Date(2026, time.December, 10, 0, 0, 1, 0, loc)

	root := filepath.Join(t.TempDir(), "RecentCaptures")
	store := newRecentCaptureStore(root)

	pngBytes := testCopyPNG(0, 96, 64)
	rec, err := store.Save("", beforeMidnight, pngBytes, nil, 0, 0, 96, 64, beforeMidnight)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate user exporting a PNG to an external folder.
	exportPath := filepath.Join(t.TempDir(), screenshotFilename(beforeMidnight))
	if err := writeScreenshotPNG(exportPath, pngBytes); err != nil {
		t.Fatal(err)
	}

	// Plant unrelated files and orphan temp files inside root and day dir.
	unrelatedRootFile := filepath.Join(root, "keep-me.txt")
	unrelatedRootDir := filepath.Join(root, "user-notes")
	orphanTempRoot := filepath.Join(root, ".tmp-recent-leftover")
	if err := os.WriteFile(unrelatedRootFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(unrelatedRootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphanTempRoot, []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	unrelatedDayFile := filepath.Join(filepath.Dir(rec.PNGPath), "keep-me.txt")
	if err := os.WriteFile(unrelatedDayFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Roll over to next local date.
	loaded, err := store.ReconcileAndLoad(afterMidnight, true)
	if err != nil {
		t.Fatalf("midnight reconcile: %v", err)
	}
	if len(loaded) != 0 {
		t.Fatalf("expected 0 records after midnight rollover, got %d", len(loaded))
	}
	if _, err := os.Stat(rec.PNGPath); !os.IsNotExist(err) {
		t.Fatalf("expected yesterday capture %s to be deleted, stat err=%v", rec.PNGPath, err)
	}
	if _, err := os.Stat(unrelatedDayFile); err != nil {
		t.Fatalf("unrelated file inside yesterday's date directory was touched: %v", err)
	}
	if _, err := os.Stat(orphanTempRoot); !os.IsNotExist(err) {
		t.Fatalf("expected orphan temp file to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(unrelatedRootFile); err != nil {
		t.Fatalf("unrelated file in root was touched: %v", err)
	}
	if _, err := os.Stat(unrelatedRootDir); err != nil {
		t.Fatalf("unrelated directory in root was touched: %v", err)
	}
	exportedData, err := os.ReadFile(exportPath)
	if err != nil || !bytes.Equal(exportedData, pngBytes) {
		t.Fatalf("exported PNG was affected by rollover: err=%v equal=%v", err, bytes.Equal(exportedData, pngBytes))
	}
}

func TestRecentCaptureStoreUsesCurrentDateForQueuedWritesAndReads(t *testing.T) {
	before := time.Date(2026, time.December, 9, 23, 59, 59, 0, time.UTC)
	after := before.Add(2 * time.Second)
	store := newRecentCaptureStore(t.TempDir())
	store.now = func() time.Time { return after }
	pngBytes := testCopyPNG(0, 48, 32)
	if _, err := store.Save("", before, pngBytes, nil, 0, 0, 48, 32, before); !errors.Is(err, errRecentCaptureExpired) {
		t.Fatalf("queued capture crossing midnight should expire, got %v", err)
	}
	today, err := store.Save("", after, pngBytes, nil, 0, 0, 48, 32, after)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.ReconcileAndLoad(before, true)
	if err != nil || len(loaded) != 1 || loaded[0].ID != today.ID {
		t.Fatalf("queued reconcile should preserve the new day's capture, got %v, %v", loaded, err)
	}
}

func TestRecentCaptureContextMenuDeletesManagedFilesAfterPendingWrite(t *testing.T) {
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, time.UTC)
	a, store := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 2)
	target, other := a.recent.items[0], a.recent.items[1]
	a.recent.selectedID = other.record.ID
	otherRecord, err := store.Save(other.record.ID, other.record.CapturedAt, other.pendingPNG, nil, 0, 0, other.record.Width, other.record.Height, now)
	if err != nil {
		t.Fatal(err)
	}
	other.record = otherRecord
	other.pendingPNG = nil

	export := filepath.Join(t.TempDir(), "export.png")
	if err := os.WriteFile(export, target.pendingPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := store.Delete(recentCaptureRecord{ID: target.record.ID, PNGPath: export}); removed || err == nil {
		t.Fatalf("unmanaged path accepted: removed=%v err=%v", removed, err)
	}

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{Now: now})
	label := fmt.Sprintf("%s, %d × %d px, %s", target.record.CapturedAt.Format("15:04"),
		target.record.Width, target.record.Height, localized("Latest"))
	if err := view.RightClick(label); err != nil {
		t.Fatal(err)
	}
	if _, found := view.AccessByRole(ui.RoleMenuItem, localized("Delete")); !found {
		t.Fatal("delete action was not rendered in the window")
	}

	// The disk worker may finish before the UI receives its persistence callback.
	write := &recentCaptureWrite{done: make(chan struct{})}
	target.write = write
	targetRecord := target.record
	targetPNG := target.pendingPNG
	var saveErr error
	go func() {
		write.record, saveErr = store.Save(targetRecord.ID, targetRecord.CapturedAt, targetPNG, nil, 0, 0,
			targetRecord.Width, targetRecord.Height, now)
		close(write.done)
	}()
	if err := view.ChooseMenuItem(localized("Delete")); err != nil {
		t.Fatal(err)
	}
	<-write.done
	if saveErr != nil || write.record.ThumbPath == "" {
		t.Fatalf("fixture did not persist: %v", saveErr)
	}
	if len(a.recent.items) != 1 || a.recent.selectedItem() != other {
		t.Fatal("delete should remove the right-clicked capture and preserve the other selection")
	}
	for _, path := range []string{write.record.PNGPath, write.record.ThumbPath, filepath.Join(filepath.Dir(write.record.PNGPath), targetRecord.ID+".json")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("managed capture file was not deleted: %s: %v", path, err)
		}
	}
	if exported, err := os.ReadFile(export); err != nil || !bytes.Equal(exported, targetPNG) {
		t.Fatalf("exported copy changed: %v", err)
	}
	reloaded, err := newRecentCaptureStore(store.root).ReconcileAndLoad(now, true)
	if err != nil || len(reloaded) != 1 || reloaded[0].ID != otherRecord.ID {
		t.Fatalf("history after restart = %v, err = %v", reloaded, err)
	}
}

func TestRecentCaptureContextMenuEntranceRespectsReduceMotion(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduceMotion=%t", reduceMotion), func(t *testing.T) {
			now := time.Date(2026, time.December, 9, 16, 42, 0, 0, time.UTC)
			a, _ := testRecentAppWithClock(t, &now)
			a.recent.items = testMakeRecentItems(t, now, 1)
			view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
				Now: now, Preferences: ui.Preferences{ReduceMotion: reduceMotion},
			})
			item := a.recent.items[0].record
			label := fmt.Sprintf("%s, %d × %d px, %s", item.CapturedAt.Format("15:04"), item.Width, item.Height, localized("Latest"))
			bounds, ok := view.Find(label)
			if !ok {
				t.Fatal("missing screenshot tile")
			}
			x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
			view.Move(x, y)
			view.Advance(time.Second)
			view.RightClickAt(x, y)
			for _, key := range []ui.Key{ui.KeyC, ui.KeyS} {
				if _, found := view.Find(ui.ShortcutText(ui.Cmd, key)); !found {
					t.Fatalf("missing displayed shortcut %v", key)
				}
			}
			opening := bytes.Clone(view.Image().Pix)
			view.Advance(dsDurSelectOpen + time.Millisecond)
			if unchanged := bytes.Equal(opening, view.Image().Pix); unchanged != reduceMotion {
				t.Fatalf("menu frames stayed unchanged = %v, want %v", unchanged, reduceMotion)
			}
		})
	}
}

func TestRecentCaptureContextMenuRowsMatchSelect(t *testing.T) {
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, time.UTC)
	options := ui.TesterOptions{Now: now, Preferences: ui.Preferences{ReduceMotion: true}}
	labels := []string{localized("Copy Image"), localized("Save Screenshot")}
	selected := labels[0]
	selectView := ui.NewTesterWith(func(c *ui.Context) {
		applySnipTickTheme(c)
		dsSelect(c, &selected, labels, "Test select")
	}, 360, 220, options)
	if err := selectView.Click("Test select"); err != nil {
		t.Fatal(err)
	}
	selectView.Advance(dsDurSelectOpen)

	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 1)
	menuView := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), options)
	for _, info := range menuView.AccessAll() {
		if info.Role == ui.RoleOption {
			b := info.Bounds
			menuView.RightClickAt(b.X+b.W/2, b.Y+b.H/2)
			break
		}
	}

	for _, label := range labels {
		option, hasOption := selectView.AccessByRole(ui.RoleOption, label)
		item, hasItem := menuView.AccessByRole(ui.RoleMenuItem, label)
		if !hasOption || !hasItem || option.Bounds.H != item.Bounds.H {
			t.Fatalf("%q: select option=%+v, context menu item=%+v", label, option.Bounds, item.Bounds)
		}
	}
}

func TestRecentCaptureOrphanTempAndCorruptMetadataHandling(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 15, 0, 0, 0, loc)
	root := filepath.Join(t.TempDir(), "RecentCaptures")
	store := newRecentCaptureStore(root)

	pngBytes := testCopyPNG(0, 80, 60)
	validRec, err := store.Save("", now, pngBytes, nil, 0, 0, 80, 60, now)
	if err != nil {
		t.Fatal(err)
	}

	dayDir := filepath.Dir(validRec.PNGPath)
	// Orphan temp file, uncommitted managed PNG, corrupt JSON, path-traversal JSON, and unrelated file.
	for name, content := range map[string][]byte{
		".tmp-recent-partial.png": []byte("partial"),
		"cap-uncommitted.png":     []byte("orphan"),
		"cap-corrupt.json":        []byte("{not-json"),
		"cap-traversal.json":      []byte(`{"version":1,"id":"cap-traversal","captured_at":"2026-12-09T15:00:00+08:00","local_date":"2026-12-09","width":10,"height":10,"png_size":5,"png_file":"../secret.png"}`),
		"unrelated.txt":           []byte("stay"),
	} {
		if err := os.WriteFile(filepath.Join(dayDir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	loaded, err := store.ReconcileAndLoad(now, true)
	if err != nil {
		t.Fatalf("reconcile with corrupt/orphan files: %v", err)
	}
	if len(loaded) != 1 || loaded[0].ID != validRec.ID {
		t.Fatalf("expected only valid record to load, got %+v", loaded)
	}
	for _, removed := range []string{".tmp-recent-partial.png", "cap-uncommitted.png", "cap-corrupt.json", "cap-traversal.json"} {
		if _, err := os.Stat(filepath.Join(dayDir, removed)); !os.IsNotExist(err) {
			t.Fatalf("expected managed orphan/corrupt %s to be cleaned up, err=%v", removed, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dayDir, "unrelated.txt")); err != nil {
		t.Fatalf("unrelated file inside day dir should stay untouched: %v", err)
	}
}

func TestRecentCaptureTimeZoneChangeReconciliation(t *testing.T) {
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	utc := time.UTC

	// Capture 1: 2026-12-09 01:30 +08:00 (= 2026-12-08 17:30 UTC -> yesterday in UTC)
	earlyCapture := time.Date(2026, time.December, 9, 1, 30, 0, 0, shanghai)
	// Capture 2: 2026-12-09 10:00 +08:00 (= 2026-12-09 02:00 UTC -> still today in UTC)
	lateCapture := time.Date(2026, time.December, 9, 10, 0, 0, 0, shanghai)

	root := filepath.Join(t.TempDir(), "RecentCaptures")
	store := newRecentCaptureStore(root)
	pngBytes := testCopyPNG(0, 64, 48)

	if _, err := store.Save("", earlyCapture, pngBytes, nil, 0, 0, 64, 48, earlyCapture); err != nil {
		t.Fatal(err)
	}
	lateRec, err := store.Save("", lateCapture, pngBytes, nil, 0, 0, 64, 48, lateCapture)
	if err != nil {
		t.Fatal(err)
	}

	// Switch timezone to UTC at 2026-12-09 08:00 UTC.
	nowUTC := time.Date(2026, time.December, 9, 8, 0, 0, 0, utc)
	loaded, err := store.ReconcileAndLoad(nowUTC, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].ID != lateRec.ID {
		t.Fatalf("expected only capture still on today's UTC date to remain, got %+v", loaded)
	}
	if got := loaded[0].CapturedAt.Format("15:04"); got != "02:00" {
		t.Fatalf("reconciled local time = %q, want 02:00", got)
	}
}

func TestRecentCaptureOnlyValidConfirmedResultsAreRecorded(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 0, 0, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.prefs.CaptureSound = false
	a.recent.store = nil // exercise in-memory capture recording deterministically

	pngBytes := testCopyPNG(0, 90, 60)

	// Failed capture with error message must NOT be recorded.
	a.result(pngBytes, nil, 0, 0, 90, 60, 0, clipboardSkipped, "capture failed")
	if len(a.recent.items) != 0 {
		t.Fatalf("failed capture should not be recorded, got %d", len(a.recent.items))
	}

	// Skipped clipboard does NOT make a confirmed screenshot invalid.
	a.result(pngBytes, nil, 0, 0, 90, 60, 0, clipboardSkipped, "")
	if len(a.recent.items) != 1 {
		t.Fatalf("expected skipped-clipboard capture recorded, got %d", len(a.recent.items))
	}

	// Failed clipboard write does NOT make a confirmed screenshot invalid.
	now = now.Add(time.Minute)
	a.result(pngBytes, nil, 0, 0, 90, 60, 0, clipboardFailed, "")
	if len(a.recent.items) != 2 {
		t.Fatalf("expected failed-clipboard capture recorded, got %d", len(a.recent.items))
	}

	// Invalid / empty payloads are ignored.
	a.recordRecentCapture(nil, nil, 0, 0, 90, 60)
	a.recordRecentCapture(pngBytes, nil, 0, 0, 0, 60)
	if len(a.recent.items) != 2 {
		t.Fatalf("invalid capture payload should not be recorded, got %d", len(a.recent.items))
	}

	// Cancel / pre-confirm OCR callbacks must not record anything on global app.
	prevItems := app.recent.items
	t.Cleanup(func() { app.recent.items = prevItems })
	app.recent.items = nil
	SNPSelectionCancelled()
	SNPSelectionCompletedForText()
	if len(app.recent.items) != 0 {
		t.Fatalf("cancel/OCR callbacks must not add recent captures, got %d", len(app.recent.items))
	}
}

func TestRecentCaptureSelectionFollowsLatestOnlyWhenOnLatest(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 0, 0, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.store = nil
	pngBytes := testCopyPNG(0, 64, 48)

	// Capture 1 -> selected automatically.
	a.recordRecentCapture(pngBytes, nil, 0, 0, 64, 48)
	firstID := a.recent.items[0].record.ID
	if a.recent.selectedID != firstID {
		t.Fatalf("selected = %q, want first %q", a.recent.selectedID, firstID)
	}

	// Capture 2 while user is still on latest -> advances to Capture 2.
	now = now.Add(time.Minute)
	a.recordRecentCapture(pngBytes, nil, 0, 0, 64, 48)
	secondID := a.recent.items[0].record.ID
	if a.recent.selectedID != secondID {
		t.Fatalf("selected = %q, want new latest %q", a.recent.selectedID, secondID)
	}

	// User manually selects older Capture 1 (index 1).
	a.recent.selectIndex(1, false, false)
	if a.recent.selectedID != firstID {
		t.Fatalf("manual selection = %q, want %q", a.recent.selectedID, firstID)
	}

	// Capture 3 arrives -> user's older selection stays anchored!
	now = now.Add(time.Minute)
	a.recordRecentCapture(pngBytes, nil, 0, 0, 64, 48)
	if a.recent.selectedID != firstID || a.recent.selectedIndex() != 2 {
		t.Fatalf("expected older selection preserved at index 2, got id=%q idx=%d", a.recent.selectedID, a.recent.selectedIndex())
	}
}

func TestRecentCapturesUIGrid4x3AndDockedFooter(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 14)
	a.recent.selectedID = a.recent.items[0].record.ID

	view := ui.NewTesterWith(a.settingsView, 940, settingsWindowHeight(), ui.TesterOptions{
		Now:         now,
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	previousY := float32(-1)
	for i, label := range []string{"Recents", "General", "Screenshot", "AI"} {
		tab, found := view.AccessByRole(ui.RoleTab, localized(label))
		if !found || tab.Bounds.Y <= previousY || tab.Selected != (i == 0) {
			t.Fatalf("unexpected sidebar tab %q: %+v", label, tab)
		}
		if tab.Bounds.H > 30 {
			t.Errorf("sidebar tab %q wraps: height is %g pt", label, tab.Bounds.H)
		}
		previousY = tab.Bounds.Y
	}

	// The header shows the count and the footer shows retention.
	if !view.HasText(fmt.Sprintf(localized("%d / %d"), 1, 14)) {
		t.Fatalf("missing count header %q", fmt.Sprintf(localized("%d / %d"), 1, 14))
	}
	if !view.HasText(localized("Cleared daily at midnight")) {
		t.Fatal("missing retention policy text in footer")
	}

	// Collect all rendered option tiles and verify 4 columns and 3 full unclipped rows above docked footer.
	var tiles []ui.AccessInfo
	for _, info := range view.AccessAll() {
		if info.Role == ui.RoleOption {
			tiles = append(tiles, info)
		}
	}
	if len(tiles) != 14 {
		t.Fatalf("rendered %d grid options, want 14", len(tiles))
	}
	if a.recent.lastCols != 4 {
		t.Fatalf("desktop live columns = %d, want 4", a.recent.lastCols)
	}
	// Row 1 (0..3), Row 2 (4..7), Row 3 (8..11) share Y within each row and step X left-to-right.
	for row := range 3 {
		baseY := tiles[row*4].Bounds.Y
		if height := tiles[row*4].Bounds.H; height != tiles[0].Bounds.H {
			t.Fatalf("row %d is clipped: tile height %gpt, want %gpt", row, height, tiles[0].Bounds.H)
		}
		for col := 1; col < 4; col++ {
			cur := tiles[row*4+col].Bounds
			prev := tiles[row*4+col-1].Bounds
			if cur.Y != baseY || cur.X <= prev.X {
				t.Fatalf("row %d col %d misaligned: cur=%+v prev=%+v baseY=%v", row, col, cur, prev, baseY)
			}
		}
	}
	for _, label := range []string{"Preview", "Save", "Copy"} {
		if _, found := view.AccessByRole(ui.RoleButton, localized(label)); !found {
			t.Fatalf("missing docked footer action %q", label)
		}
	}
	item := a.recent.items[0].record
	specs := fmt.Sprintf("%d × %d · %s", item.Width, item.Height, formatByteSize(item.PNGSize))
	footer, found := view.Find(specs)
	if !found || tiles[11].Bounds.Y+tiles[11].Bounds.H >= footer.Y {
		t.Fatalf("docked footer metadata missing or overlaps the third row: %+v", footer)
	}
	if view.HasText("⌘C") {
		t.Fatal("unexpected copy shortcut hint in grid")
	}
}

func TestRecentCapturesUIKeyboardNavigationLiveColumnsPreviewAndActions(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 10)
	a.recent.selectedID = a.recent.items[0].record.ID

	var previewCalls int
	var copiedBytes []byte
	var savedBytes []byte
	a.recent.previewFn = func(png []byte, _ uint) bool {
		previewCalls++
		return len(png) > 0
	}
	a.recent.copyFn = func(png []byte) clipboardResult {
		copiedBytes = append([]byte(nil), png...)
		return clipboardCopied
	}
	a.recent.saveFn = func(_ *recentCaptureItem, png []byte) (bool, error) {
		savedBytes = append([]byte(nil), png...)
		return true, nil
	}

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Now:         now,
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	if a.recent.lastCols != 3 {
		t.Fatalf("default live columns = %d, want 3", a.recent.lastCols)
	}

	// Four-direction keyboard navigation on the default three-column layout.
	view.Key(0, ui.KeyRight)
	if a.recent.selectedIndex() != 1 {
		t.Fatalf("after Right: index = %d, want 1", a.recent.selectedIndex())
	}
	view.Key(0, ui.KeyDown)
	if a.recent.selectedIndex() != 4 {
		t.Fatalf("after Down (3 cols): index = %d, want 4", a.recent.selectedIndex())
	}
	view.Key(0, ui.KeyLeft)
	if a.recent.selectedIndex() != 3 {
		t.Fatalf("after Left: index = %d, want 3", a.recent.selectedIndex())
	}
	view.Key(0, ui.KeyUp)
	if a.recent.selectedIndex() != 0 {
		t.Fatalf("after Up (3 cols): index = %d, want 0", a.recent.selectedIndex())
	}

	view.SetSize(520, settingsWindowHeight())
	if a.recent.lastCols != 2 {
		t.Fatalf("narrow live columns = %d, want 2", a.recent.lastCols)
	}

	view.SetSize(940, settingsWindowHeight())
	if a.recent.lastCols != 4 {
		t.Fatalf("wide live columns = %d, want 4", a.recent.lastCols)
	}
	view.SetSize(settingsWindowWidth, settingsWindowHeight())

	// Down follows the grid after returning to the default width.
	view.Key(0, ui.KeyDown)
	if a.recent.selectedIndex() != 3 {
		t.Fatalf("after Down (3 cols): index = %d, want 3", a.recent.selectedIndex())
	}

	// Space launches native dark full-image preview, and close restores selection & focus!
	view.Key(0, ui.KeySpace)
	if previewCalls != 1 || a.recent.viewingID != a.recent.items[3].record.ID {
		t.Fatalf("Space preview: calls=%d viewingID=%q", previewCalls, a.recent.viewingID)
	}
	a.recentLargePreviewClosed()
	view.Frame()
	if a.recent.viewingID != "" || a.recent.selectedIndex() != 3 {
		t.Fatalf("after Escape/close: viewingID=%q idx=%d, want empty & 3", a.recent.viewingID, a.recent.selectedIndex())
	}

	// Double-click on tile 1 selects it and opens preview.
	var tiles []ui.AccessInfo
	for _, info := range view.AccessAll() {
		if info.Role == ui.RoleOption {
			tiles = append(tiles, info)
		}
	}
	tile1 := tiles[1].Bounds
	cx, cy := tile1.X+tile1.W/2, tile1.Y+tile1.H/2
	view.ClickAt(cx, cy)
	view.ClickAt(cx, cy)
	if a.recent.selectedIndex() != 1 || previewCalls != 2 {
		t.Fatalf("double-click tile 1: idx=%d previewCalls=%d, want 1 & 2", a.recent.selectedIndex(), previewCalls)
	}
	a.recentLargePreviewClosed()
	view.Frame()

	// The keyboard shortcut copies the selected capture and shows temporary feedback.
	view.Key(ui.Cmd, ui.KeyC)
	if !bytes.Equal(copiedBytes, a.recent.items[1].pendingPNG) {
		t.Fatal("copied bytes did not match selected screenshot PNG")
	}
	if !view.HasText(localized("Copied")) {
		t.Fatal("expected Copied feedback in the footer")
	}
	view.Advance(previewCopyFeedback + 50*time.Millisecond)
	if view.HasText(localized("Copied")) {
		t.Fatal("expected copy feedback to reset after its duration")
	}

	// Context actions operate on the right-clicked capture, including when it is not selected.
	tile2 := tiles[2].Bounds
	view.RightClickAt(tile2.X+tile2.W/2, tile2.Y+tile2.H/2)
	if got := view.Menu(); !slices.Equal(got, []string{localized("Open Large Screenshot Preview"), localized("Translate Text…"), localized("Copy Image"), localized("Save Screenshot"), "-", localized("Delete")}) {
		t.Fatalf("unexpected capture menu: %v", got)
	}
	if err := view.ChooseMenuItem(localized("Save Screenshot")); err != nil {
		t.Fatal(err)
	}
	if a.recent.selectedIndex() != 2 || !bytes.Equal(savedBytes, a.recent.items[2].pendingPNG) {
		t.Fatal("save did not select and export the right-clicked capture")
	}
	if _, found := view.Find(localized("Saved")); !found {
		t.Fatal("expected Saved feedback in the footer")
	}
	view.Advance(previewSaveFeedback + 50*time.Millisecond)
	if _, found := view.Find(localized("Saved")); found {
		t.Fatal("expected save feedback to reset after its duration")
	}
}

func TestRecentCapturesEmptyLoadingAndErrorStatesAndThemes(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, loc)

	for _, dark := range []bool{false, true} {
		a, _ := testRecentAppWithClock(t, &now)
		view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
			Now:         now,
			Dark:        dark,
			Preferences: ui.Preferences{ReduceMotion: true},
		})
		if !view.HasText(localized("No Screenshots Yet")) {
			t.Fatalf("dark=%v: expected empty state heading", dark)
		}

		a.recent.loading = true
		view.Frame()
		if !view.HasText(localized("Loading screenshots…")) {
			t.Fatalf("dark=%v: expected loading state", dark)
		}

		a.recent.loading = false
		a.recent.loadErr = localized("Couldn’t load recent captures.")
		view.Frame()
		if !view.HasText(localized("Couldn’t load recent captures.")) || !view.HasText(localized("Retry")) {
			t.Fatalf("dark=%v: expected error state with Retry button", dark)
		}
	}
}

func TestRecentCapturesUncroppedAspectFit(t *testing.T) {
	for _, tc := range []struct {
		name         string
		srcW, srcH   int
		stageW       float32
		stageH       float32
		wantMaxRatio float64
	}{
		{"wide banner", 1600, 200, 109, 65, 8.0},
		{"tall portrait", 240, 1200, 109, 65, 0.2},
		{"standard", 1290, 888, 109, 65, 1290.0 / 888.0},
		{"small", 24, 24, 109, 65, 1.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h := recentFitThumbRect(tc.srcW, tc.srcH, tc.stageW, tc.stageH)
			if w <= 0 || h <= 0 || w > tc.stageW || h > tc.stageH {
				t.Fatalf("fitted rect %.1fx%.1f out of stage %.1fx%.1f", w, h, tc.stageW, tc.stageH)
			}
			tw, th := fitThumbnailDimensions(tc.srcW, tc.srcH, recentCaptureThumbMaxW, recentCaptureThumbMaxH)
			if tw <= 0 || th <= 0 || tw > recentCaptureThumbMaxW || th > recentCaptureThumbMaxH {
				t.Fatalf("disk thumb %dx%d out of max %dx%d", tw, th, recentCaptureThumbMaxW, recentCaptureThumbMaxH)
			}
		})
	}
}

func TestRecentCapturesReconcileBeforeUseAndErrorFeedbackOnMissingFile(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 23, 59, 50, 0, loc)
	a, store := testRecentAppWithClock(t, &now)

	pngBytes := testCopyPNG(0, 72, 48)
	rec, err := store.Save("", now, pngBytes, nil, 0, 0, 72, 48, now)
	if err != nil {
		t.Fatal(err)
	}
	a.recent.items = []*recentCaptureItem{{record: rec}}
	a.recent.selectedID = rec.ID

	var copyCalls, previewCalls int
	a.recent.copyFn = func([]byte) clipboardResult { copyCalls++; return clipboardCopied }
	a.recent.previewFn = func([]byte, uint) bool { previewCalls++; return true }
	a.recent.saveFn = func(*recentCaptureItem, []byte) (bool, error) { return true, nil }

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Now:         now,
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	// Delete the underlying PNG while keeping the item in memory to test missing-file resilience.
	if err := os.Remove(rec.PNGPath); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Cmd, ui.KeyC)
	if copyCalls != 0 || !view.HasText(localized("Clipboard Write Failed")) {
		t.Fatalf("missing PNG copy should show error feedback without writing clipboard: copyCalls=%d", copyCalls)
	}
	view.Key(ui.Cmd, ui.KeyS)
	if !view.HasText(localized("Save Failed")) {
		t.Fatal("missing PNG save should show Save Failed feedback")
	}
	view.Key(0, ui.KeySpace)
	if previewCalls != 0 || !view.HasText(localized("Couldn’t open screenshot.")) {
		t.Fatalf("missing PNG preview should show error feedback without opening viewer: previewCalls=%d", previewCalls)
	}

	// Advance past local midnight; next render/use reconciles immediately to empty state.
	now = time.Date(2026, time.December, 10, 0, 0, 2, 0, loc)
	a.recent.store = nil // avoid spawning async goroutine during headless Tester frame
	view.Frame()
	if len(a.recent.items) != 0 || a.recent.selectedID != "" || !view.HasText(localized("No Screenshots Yet")) {
		t.Fatalf("expected midnight reconcile to clear items and show empty state: items=%d selected=%q", len(a.recent.items), a.recent.selectedID)
	}
}

func TestRecentCapturesLightboxSteppingActionsAndFocusReturn(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 16, 42, 0, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 5)
	// Give each item unique PNG bytes so stepping and actions prove exact byte handoff.
	for i, item := range a.recent.items {
		item.pendingPNG = testCopyPNG(i%3, 64+i*4, 40+i*2)
	}
	a.recent.selectedID = a.recent.items[0].record.ID

	var shownPNGs [][]byte
	var shownStates []recentLightboxState
	var syncedStates []recentLightboxState
	var hideCalls int
	var copiedBytes []byte
	var savedItemID string
	var savedBytes []byte

	a.recent.lightboxShowFn = func(png []byte, state recentLightboxState) bool {
		shownPNGs = append(shownPNGs, append([]byte(nil), png...))
		shownStates = append(shownStates, state)
		return len(png) > 0
	}
	a.recent.lightboxSyncFn = func(state recentLightboxState) {
		syncedStates = append(syncedStates, state)
	}
	a.recent.lightboxHideFn = func() {
		hideCalls++
	}
	a.recent.copyFn = func(png []byte) clipboardResult {
		copiedBytes = append([]byte(nil), png...)
		return clipboardCopied
	}
	a.recent.saveFn = func(item *recentCaptureItem, png []byte) (bool, error) {
		savedItemID = item.record.ID
		savedBytes = append([]byte(nil), png...)
		return true, nil
	}

	view := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{
		Now:         now,
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	// Open lightbox on index 0 via Space.
	view.Key(0, ui.KeySpace)
	if len(shownStates) != 1 || a.recent.viewingID != a.recent.items[0].record.ID {
		t.Fatalf("open lightbox: shown=%d viewingID=%q", len(shownStates), a.recent.viewingID)
	}
	st0 := shownStates[0]
	if !st0.IsLatest || st0.CanPrev || !st0.CanNext {
		t.Fatalf("initial lightbox bounds wrong: %+v", st0)
	}
	wantTitle0 := fmt.Sprintf(localized("Screenshot at %s"), a.recent.items[0].record.CapturedAt.Format("15:04"))
	if st0.Title != wantTitle0 || !strings.Contains(st0.Specs, "1 / 5") {
		t.Fatalf("initial lightbox metadata = (%q, %q), want (%q, *1 / 5*)", st0.Title, st0.Specs, wantTitle0)
	}
	if !bytes.Equal(shownPNGs[0], a.recent.items[0].pendingPNG) {
		t.Fatal("initial lightbox PNG bytes mismatch")
	}

	// Step Next (+1): updates image, metadata, and underlying selected grid tile WITHOUT hiding or stealing focus.
	a.stepRecentLightbox(1)
	if hideCalls != 0 {
		t.Fatalf("arrow step should not hide lightbox, hideCalls=%d", hideCalls)
	}
	if a.recent.restoreFocus {
		t.Fatal("arrow step must not restore focus back to grid while lightbox stays open")
	}
	if a.recent.viewingID != a.recent.items[1].record.ID || a.recent.selectedID != a.recent.items[1].record.ID {
		t.Fatalf("after step +1: viewing=%q selected=%q, want %q", a.recent.viewingID, a.recent.selectedID, a.recent.items[1].record.ID)
	}
	st1 := shownStates[len(shownStates)-1]
	if st1.IsLatest || !st1.CanPrev || !st1.CanNext || !strings.Contains(st1.Specs, "2 / 5") {
		t.Fatalf("step +1 lightbox metadata wrong: %+v", st1)
	}
	if !bytes.Equal(shownPNGs[len(shownPNGs)-1], a.recent.items[1].pendingPNG) {
		t.Fatal("step +1 PNG bytes mismatch")
	}

	// Step End (+2) jumps to last item; stepping past end is a no-op.
	a.stepRecentLightbox(2)
	if a.recent.viewingID != a.recent.items[4].record.ID || a.recent.selectedIndex() != 4 {
		t.Fatalf("after End: viewing=%q idx=%d, want last", a.recent.viewingID, a.recent.selectedIndex())
	}
	stEnd := shownStates[len(shownStates)-1]
	if !stEnd.CanPrev || stEnd.CanNext || !strings.Contains(stEnd.Specs, "5 / 5") {
		t.Fatalf("End lightbox metadata wrong: %+v", stEnd)
	}
	prevShownCount := len(shownStates)
	a.stepRecentLightbox(1)
	if len(shownStates) != prevShownCount {
		t.Fatal("stepping past last capture should be a no-op")
	}

	// Step Prev (-1) twice to index 2, then run Copy Image and Save Screenshot from inside the lightbox.
	a.stepRecentLightbox(-1)
	a.stepRecentLightbox(-1)
	if a.recent.viewingID != a.recent.items[2].record.ID || a.recent.selectedIndex() != 2 {
		t.Fatalf("expected index 2, got viewing=%q idx=%d", a.recent.viewingID, a.recent.selectedIndex())
	}

	syncedStates = nil
	a.copyRecentLightbox()
	if !bytes.Equal(copiedBytes, a.recent.items[2].pendingPNG) {
		t.Fatal("lightbox copy did not use exact PNG bytes for viewed capture")
	}
	if len(syncedStates) == 0 || syncedStates[len(syncedStates)-1].CopyLabel != localized("Copied") {
		t.Fatalf("lightbox copy did not sync Copied state: %+v", syncedStates)
	}

	syncedStates = nil
	a.saveRecentLightbox()
	if savedItemID != a.recent.items[2].record.ID || !bytes.Equal(savedBytes, a.recent.items[2].pendingPNG) {
		t.Fatalf("lightbox save did not hand off exact capture: id=%q want=%q", savedItemID, a.recent.items[2].record.ID)
	}
	if a.recent.viewingID != a.recent.items[2].record.ID {
		t.Fatalf("lightbox save changed viewed capture to %q", a.recent.viewingID)
	}
	if len(syncedStates) == 0 || syncedStates[len(syncedStates)-1].SaveLabel != localized("Saved") {
		t.Fatalf("lightbox save did not sync Saved state: %+v", syncedStates)
	}

	// Step Home (-2) back to latest, then step to index 3 and close (Esc): selection stays at 3 and focus restores!
	a.stepRecentLightbox(-2)
	if a.recent.selectedIndex() != 0 || !shownStates[len(shownStates)-1].IsLatest {
		t.Fatalf("Home step did not return to latest: idx=%d", a.recent.selectedIndex())
	}
	a.stepRecentLightbox(1)
	a.stepRecentLightbox(1)
	a.stepRecentLightbox(1)
	a.recentLargePreviewClosed()
	if a.recent.viewingID != "" || a.recent.selectedIndex() != 3 || !a.recent.restoreFocus || !a.recent.scrollSelected {
		t.Fatalf("after close: viewing=%q idx=%d restoreFocus=%v scroll=%v", a.recent.viewingID, a.recent.selectedIndex(), a.recent.restoreFocus, a.recent.scrollSelected)
	}
	view.Frame()
	if a.recent.restoreFocus {
		t.Fatal("expected grid frame to consume restoreFocus on selected tile")
	}
}

func TestRecentCapturesLightboxRejectsStaleCaptureAfterMidnight(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, time.December, 9, 23, 59, 50, 0, loc)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.store = nil
	a.recent.items = testMakeRecentItems(t, now, 3)
	a.recent.selectedID = a.recent.items[0].record.ID

	var showCalls, hideCalls, copyCalls, saveCalls int
	a.recent.lightboxShowFn = func([]byte, recentLightboxState) bool {
		showCalls++
		return true
	}
	a.recent.lightboxHideFn = func() {
		hideCalls++
	}
	a.recent.copyFn = func([]byte) clipboardResult {
		copyCalls++
		return clipboardCopied
	}
	a.recent.saveFn = func(*recentCaptureItem, []byte) (bool, error) {
		saveCalls++
		return true, nil
	}

	a.openRecentLargePreview(a.recent.items[0])
	if showCalls != 1 || a.recent.viewingID == "" {
		t.Fatalf("expected lightbox open before midnight: showCalls=%d viewingID=%q", showCalls, a.recent.viewingID)
	}

	// Cross local midnight while lightbox is open: stepping must reconcile, close lightbox, and never load stale PNG.
	now = time.Date(2026, time.December, 10, 0, 0, 2, 0, loc)
	a.stepRecentLightbox(1)
	if hideCalls != 1 || a.recent.viewingID != "" || len(a.recent.items) != 0 || showCalls != 1 {
		t.Fatalf("midnight step should close lightbox without loading stale capture: hide=%d viewing=%q items=%d show=%d",
			hideCalls, a.recent.viewingID, len(a.recent.items), showCalls)
	}

	// Copy/save/open after midnight must also remain no-ops on stale captures.
	a.copyRecentLightbox()
	a.saveRecentLightbox()
	if copyCalls != 0 || saveCalls != 0 {
		t.Fatalf("stale copy/save ran after midnight: copy=%d save=%d", copyCalls, saveCalls)
	}
}

func TestRecentCapturesZhHansLocalizationStrings(t *testing.T) {
	raw, err := os.ReadFile("locales/zh-Hans.lproj/Localizable.strings")
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	required := map[string]string{
		"Recent Captures":                "最近截图",
		"Recents":                        "最近截图",
		"AI":                             "AI 连接",
		"Cleared daily at midnight":      "每天 0 点清空",
		"%d / %d":                        "第 %d / %d 张",
		"Latest":                         "最新",
		"Save Screenshot":                "保存截图",
		"Copy Image":                     "复制图片",
		"No Screenshots Yet":             "今天还没有截图",
		"Loading screenshots…":           "正在加载最近截图…",
		"Couldn’t load recent captures.": "无法加载最近截图。",
		"Screenshot at %s":               "%s 的截图",
		"Fit to Window":                  "适应窗口",
		"Actual Pixels":                  "实际像素",
		"Close":                          "关闭",
		"Zoom Mode":                      "缩放模式",
		"Previous Capture (Newer)":       "上一张（更新）",
		"Next Capture (Older)":           "下一张（更早）",
		"← → Navigate · Click image to zoom · Esc to close": "← → 切换 · 点击图片缩放 · Esc 关闭",
	}
	for en, zh := range required {
		pair := fmt.Sprintf("%q = %q;", en, zh)
		if !strings.Contains(content, pair) {
			t.Errorf("missing zh-Hans localization entry: %s", pair)
		}
	}
}

func TestRecentTileHoverAndZoom(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduceMotion=%t", reduced), func(t *testing.T) {
			now := time.Date(2026, 12, 9, 16, 42, 0, 0, time.UTC)
			a, _ := testRecentAppWithClock(t, &now)
			a.recent.items = testMakeRecentItems(t, now, 2)
			a.recent.lightboxShowFn = func([]byte, recentLightboxState) bool { return true }
			view := ui.NewTesterWith(a.settingsView, 880, 620, ui.TesterOptions{Now: now, Preferences: ui.Preferences{ReduceMotion: reduced}})
			item := a.recent.items[1].record
			b, ok := view.Find(fmt.Sprintf("%s, %d × %d px", item.CapturedAt.Format("15:04"), item.Width, item.Height))
			if !ok {
				t.Fatal("missing second tile")
			}
			view.Advance(time.Second)
			checkMotion := func() {
				t.Helper()
				view.Advance(30 * time.Millisecond)
				frame := bytes.Clone(view.Image().Pix)
				view.Advance(dsDurBase)
				if bytes.Equal(frame, view.Image().Pix) != reduced {
					t.Fatal("unexpected hover animation")
				}
			}
			view.Move(b.X+b.W/2, b.Y+b.H/2)
			checkMotion()
			x, y := b.X+b.W-19, b.Y+19
			view.Move(x, y)
			checkMotion()
			view.ClickAt(x, y)
			if a.recent.viewingID != item.ID {
				t.Fatal("hover preview did not open the hovered screenshot")
			}
		})
	}
}

func TestRecentOCRRetryScheduling(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	day := localDateKey(now)
	r := recentCapturesController{items: testMakeRecentItems(t, now, 2)}
	fresh, old := r.items[0], r.items[1]
	for _, item := range r.items {
		item.record.PNGPath = item.record.ID + ".png"
	}
	transient := errors.New("temporary failure")
	r.finishOCR(old, "", transient, now)
	if r.nextOCR(day, now) != fresh {
		t.Fatal("retry blocked a ready capture")
	}
	r.finishOCR(fresh, "", nil, now)
	for _, delay := range []time.Duration{time.Second, 2 * time.Second} {
		next := r.nextOCR(day, now)
		if next != old || !next.ocrRetryAt.Equal(now.Add(delay)) {
			t.Fatalf("wrong retry after %v", delay)
		}
		now = now.Add(delay)
		r.finishOCR(old, "", transient, now)
	}
	if r.nextOCR(day, now) != nil {
		t.Fatal("retry limit exceeded")
	}
	for _, err := range []error{os.ErrNotExist, errRecentCaptureExpired} {
		old.ocrAttempts = 0
		r.finishOCR(old, "", err, now)
		if r.nextOCR(day, now) != nil {
			t.Fatal("deleted or expired capture requeued")
		}
	}
}

func TestRecentSearchCacheLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	a, _ := testRecentAppWithClock(t, &now)
	r := &a.recent
	r.store = nil
	r.items = testMakeRecentItems(t, now, 2)
	r.searchQuery = "checkout"
	if len(r.visibleItems()) != 0 {
		t.Fatal("pending OCR matched")
	}
	r.finishOCR(r.items[0], "", errors.New("transient"), now)
	r.finishOCR(r.items[0], "İ中文 Checkout 订单", nil, now.Add(time.Second))
	if len(r.visibleItems()) != 1 {
		t.Fatal("stale empty results after retry")
	}
	s := r.searchCache.snippets[0]
	if string(s.context[s.start:s.start+s.length]) != "Checkout" {
		t.Fatal("incorrect Unicode highlight")
	}
	if allocs := testing.AllocsPerRun(50, func() { r.visibleItems() }); allocs != 0 {
		t.Fatalf("cached filter allocations: %v", allocs)
	}
	r.searchQuery = "订单"
	if len(r.visibleItems()) != 1 || r.searchCache.query != "订单" {
		t.Fatal("query change not applied")
	}
	a.deleteRecentCapture(r.items[0])
	if len(r.visibleItems()) != 0 {
		t.Fatal("deleted result remained cached")
	}
	r.focusSearch = true
	r.gridScroll.Y = 30
	now = now.AddDate(0, 0, 1)
	a.reconcileRecentCaptures(now)
	a.stopRecentMidnightTimer()
	r.items = testMakeRecentItems(t, now, 1)
	if r.searchQuery != "" || r.focusSearch || r.gridScroll.Y != 0 || r.searchCache.query != "" || len(r.visibleItems()) != 1 {
		t.Fatal("stale search after midnight")
	}
}

func TestRecentSlowCopyKeepsFullFeedback(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local)
	a, _ := testRecentAppWithClock(t, &now)
	a.recent.items = testMakeRecentItems(t, now, 1)
	item := a.recent.items[0]
	a.recent.viewingID = item.record.ID
	a.recent.lightboxSyncFn = func(recentLightboxState) {}
	a.recent.copyFn = func([]byte) clipboardResult {
		now = now.Add(1100 * time.Millisecond)
		return clipboardCopied
	}
	a.copyRecentCapture(item, now)
	if !a.recent.feedbackAt.Equal(now) {
		t.Fatal("copy feedback started before the clipboard write completed")
	}
	state := func(after time.Duration) recentLightboxState {
		return a.buildRecentLightboxState(item, 0, now.Add(after))
	}
	if state(previewCopyFeedback-time.Millisecond).CopyLabel != localized("Copied") {
		t.Fatal("success label disappeared early")
	}
	if st := state(previewCopyFeedback); st.CopyLabel != localized("Copy Image") || st.ToastText != localized("Copied") {
		t.Fatal("copy button should reset while toast remains visible")
	}
	if state(dsDurToast).ToastText != "" {
		t.Fatal("toast did not expire")
	}
}

func TestRecentClearAllFromSearch(t *testing.T) {
	now := time.Date(2026, 12, 9, 16, 42, 0, 0, time.UTC)
	a, store := testRecentAppWithClock(t, &now)
	r := &a.recent
	r.items = testMakeRecentItems(t, now, 3)
	var paths []string
	for _, item := range r.items {
		rec, err := store.Save(item.record.ID, item.record.CapturedAt, item.pendingPNG, nil, 0, 0, item.record.Width, item.record.Height, now)
		if err != nil {
			t.Fatal(err)
		}
		item.record = rec
		item.pendingPNG = nil
		item.record.OCRText = new("hidden")
		paths = append(paths, rec.PNGPath, rec.ThumbPath, filepath.Join(filepath.Dir(rec.PNGPath), rec.ID+".json"))
	}
	r.items[1].record.OCRText = new("match")
	r.searchQuery = "match"
	r.thumbLRU = []string{r.items[1].record.ID}
	confirmed := false
	calls := 0
	r.confirmClearFn = func(o mygo.MessageOptions) bool {
		calls++
		if !strings.Contains(o.Message, "3") || o.DefaultButton != 0 || o.CancelButton != 0 || !slices.Equal(o.DestructiveButtons, []int{1}) {
			t.Fatalf("unsafe confirmation: %+v", o)
		}
		return confirmed
	}
	for _, width := range []int{620, settingsWindowWidth} {
		v := ui.NewTesterWith(a.settingsView, width, settingsWindowHeight(), ui.TesterOptions{Now: now})
		btn, ok := v.AccessByRole(ui.RoleButton, localized("Clear All"))
		field, found := v.AccessByRole(ui.RoleTextField, localized("Search Screenshot Text"))
		if !ok || !found || field.Bounds.W < 100 || field.Bounds.X+field.Bounds.W > btn.Bounds.X || btn.Bounds.X+btn.Bounds.W > float32(width) {
			t.Fatalf("width %v: search %+v clear %+v", width, field.Bounds, btn.Bounds)
		}
		v.ClickAt(btn.Bounds.X+10, btn.Bounds.Y+10)
		if !confirmed {
			if calls != 1 || len(r.items) != 3 || r.searchQuery != "match" || len(r.visibleItems()) != 1 {
				t.Fatal("cancel changed search or history")
			}
			confirmed = true
		}
	}
	if calls != 2 || len(r.items) != 0 || r.selectedID != "" || r.searchQuery != "" || len(r.thumbLRU) != 0 {
		t.Fatal("clear did not reset history")
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("file remains: %s (%v)", path, err)
		}
	}
	v := ui.NewTesterWith(a.settingsView, settingsWindowWidth, settingsWindowHeight(), ui.TesterOptions{Now: now})
	if _, ok := v.AccessByRole(ui.RoleButton, localized("Clear All")); ok {
		t.Fatal("clear visible for empty list")
	}
}

func TestRecentClearKeepsNewCapturesAndFailedItems(t *testing.T) {
	now := time.Date(2026, 12, 9, 16, 42, 0, 0, time.UTC)
	a, _ := testRecentAppWithClock(t, &now)
	items := testMakeRecentItems(t, now, 3)
	export := filepath.Join(t.TempDir(), "export.png")
	if err := os.WriteFile(export, items[1].pendingPNG, 0600); err != nil {
		t.Fatal(err)
	}
	items[1].record.PNGPath = export
	a.recent.items = items[1:]
	a.recent.confirmClearFn = func(mygo.MessageOptions) bool { a.recent.items = items; return true }
	a.confirmClearRecent()
	if !slices.Equal(a.recent.items, items[:2]) || a.recent.deleteErr == "" {
		t.Fatal("new capture or failed item lost")
	}
	if _, err := os.Stat(export); err != nil {
		t.Fatal(err)
	}
}

func TestRecentCaptureSharesImmutableBuffers(t *testing.T) {
	now := time.Now()
	a, _ := testRecentAppWithClock(t, &now)
	// Hold the write in the queue so we can inspect it before persistence.
	a.recent.writer.running = true
	data := testCopyPNG(0, 90, 60)
	thumb := []byte{10, 20, 30, 255}
	shared := a.recordRecentCapture(data, thumb, 1, 1, 90, 60)
	preview := a.previews.newItem(data, thumb, 1, 1, 90, 60, clipboardSkipped, shared, now)
	if len(a.recent.writer.jobs) == 1 {
		job := a.recent.writer.jobs[0]
		defer a.recent.writeWG.Done()
		if &job.png[0] != &preview.png[0] || &job.item.pendingPNG[0] != &preview.png[0] || &job.thumbPixels[0] != &thumb[0] {
			t.Fatal("preview, history and writer should share the Go-owned capture buffers")
		}
		job.item.pendingPNG = nil
		if !bytes.Equal(job.png, data) || !bytes.Equal(preview.png, data) {
			t.Fatal("dropping history reference invalidated queued or preview data")
		}
	} else {
		t.Fatal("capture not queued")
	}
}

func TestRecentReconcileSameDateAfterZoneChange(t *testing.T) {
	// The date of "now" stays the same, but the earlier capture moves to yesterday.
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	var a snipTick
	defer a.stopRecentMidnightTimer()
	a.recent.activeDate = localDateKey(now)
	items := []*recentCaptureItem{
		{record: recentCaptureRecord{ID: "keep", CapturedAt: now}},
		{record: recentCaptureRecord{ID: "expire", CapturedAt: now.Add(-11 * time.Hour)}},
	}
	a.recent.items = items
	loc := time.FixedZone("UTC-5", -5*3600)
	if !a.reconcileRecentCaptures(now.In(loc)) || len(a.recent.items) != 1 || a.recent.items[0].record.ID != "keep" || a.recent.items[0].record.CapturedAt.Location() != loc {
		t.Fatal("expected only the capture still belonging to the local day")
	}
	if items[1] != nil {
		t.Fatal("expired capture still retained in backing array")
	}
}

func TestRecentWriteBurstStaysSerial(t *testing.T) {
	var q recentWriteQueue
	const count = 128
	release := make(chan struct{})
	started := make(chan int, count)
	persist := func(job recentPersistJob) { started <- job.width; <-release }
	for i := range count {
		q.enqueue(recentPersistJob{width: i}, persist)
	}
	first := <-started
	q.mu.Lock()
	queued := len(q.jobs)
	q.mu.Unlock()
	close(release)
	if first != 0 || queued != count-1 {
		t.Fatalf("first=%d queued=%d", first, queued)
	}
	for i := 1; i < count; i++ {
		select {
		case got := <-started:
			if got != i {
				t.Fatalf("write %d ran at %d", got, i)
			}
		case <-time.After(time.Second):
			t.Fatal("writer stalled")
		}
	}
}

func TestRecentThumbnailBackpressureAndSelection(t *testing.T) {
	now := time.Now()
	a, _ := testRecentAppWithClock(t, &now)
	r := &a.recent
	r.thumbSem = make(chan struct{}, 1)
	r.thumbSem <- struct{}{}
	item := &recentCaptureItem{record: recentCaptureRecord{ThumbPath: "unread"}}
	a.ensureRecentThumbnail(item)
	if item.thumbLoading || item.thumbFailed {
		t.Fatal("saturated loader must defer work until the next frame")
	}
	r.selectedID = "0"
	for i := 0; i <= recentThumbCacheLimit; i++ {
		r.touchThumbLRU(fmt.Sprint(i))
	}
	if len(r.thumbLRU) != recentThumbCacheLimit || !slices.Contains(r.thumbLRU, "0") || slices.Contains(r.thumbLRU, "1") {
		t.Fatal("cache must keep selection and evict the oldest other entry")
	}
}

func TestRecentGridTouchesOnlyNearbyThumbnails(t *testing.T) {
	now := time.Date(2026, 12, 9, 18, 0, 0, 0, time.UTC)
	a, _ := testRecentAppWithClock(t, &now)
	r := &a.recent
	r.items = testMakeRecentItems(t, now, 100)
	r.selectedID = r.items[0].record.ID
	view := ui.NewTesterWith(a.settingsView, 940, settingsWindowHeight(), ui.TesterOptions{Now: now, Preferences: ui.Preferences{ReduceMotion: true}})
	view.Frame()
	first, last := r.items[0].record.ID, r.items[len(r.items)-1].record.ID
	if !slices.Contains(r.thumbLRU, first) || slices.Contains(r.thumbLRU, last) || len(r.thumbLRU) >= recentThumbCacheLimit {
		t.Fatalf("unexpected initial thumbnail set: %v", r.thumbLRU)
	}
	r.gridScroll.Y = r.gridScroll.MaxY
	view.Frame()
	if !slices.Contains(r.thumbLRU, last) {
		t.Fatalf("bottom of list missing after scroll: %v", r.thumbLRU)
	}
}
