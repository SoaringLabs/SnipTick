//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"fmt"
	"log"
	"math"
	"slices"
	"sync"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	recentGridGap          float32 = 8
	recentGridViewportPad  float32 = 9
	recentPanePadTop       float32 = 12
	recentPanePadX         float32 = 14
	recentPanePadBottom    float32 = 10
	recentTileFootHeight   float32 = 22
	recentTileBorderWidth  float32 = 1.5
	recentTileThumbPad     float32 = 4
	recentFooterMinHeight  float32 = 46
	recentThumbCacheLimit          = 64
	recentThumbConcurrency         = 2
	recentFlushTimeout             = 2 * time.Second
	recentMidnightMargin           = 250 * time.Millisecond
)

var iconRecentClock = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><circle cx="8" cy="8" r="5.8"/><path d="M8 4.8V8l2.2 1.4"/></svg>`,
))

type recentActionKind uint8

const (
	recentActionNone recentActionKind = iota
	recentActionCopy
	recentActionSave
	recentActionPreview
)

type recentCaptureItem struct {
	record       recentCaptureRecord
	pendingPNG   []byte
	write        *recentCaptureWrite
	deleting     bool
	bitmap       *ui.Bitmap
	thumbLoading bool
	thumbFailed  bool
	persistErr   error
}

type recentCaptureWrite struct {
	done   chan struct{}
	record recentCaptureRecord
}

type recentPersistJob struct {
	item        *recentCaptureItem
	write       *recentCaptureWrite
	id          string
	png         []byte
	thumbPixels []byte
	thumbW      int
	thumbH      int
	width       int
	height      int
	capturedAt  time.Time
}

type recentLightboxState struct {
	Title      string
	Specs      string
	IsLatest   bool
	CanPrev    bool
	CanNext    bool
	CopyState  C.SNPRecentActionState
	CopyLabel  string
	SaveState  C.SNPRecentActionState
	SaveLabel  string
	ToastText  string
	ToastError bool
}

type recentCapturesController struct {
	store            *recentCaptureStore
	items            []*recentCaptureItem
	selectedID       string
	activeDate       string
	loading          bool
	loadErr          string
	deleteErr        string
	viewingID        string
	loadingPreviewID string
	previewSeq       uint64
	savingID         string
	copyingID        string

	feedbackID      string
	feedbackKind    recentActionKind
	feedbackFailed  bool
	feedbackText    string
	feedbackUntil   time.Time
	feedbackTimer   *time.Timer
	feedbackTimerID uint64

	restoreFocus   bool
	scrollSelected bool
	gridScroll     ui.ScrollState
	lastCols       int

	midnightTimer   *time.Timer
	midnightTimerID uint64
	reconcileGen    uint64

	writeOnce sync.Once
	writeCh   chan recentPersistJob
	writeWG   sync.WaitGroup

	thumbSem chan struct{}
	thumbLRU []string

	// Injectable hooks for deterministic unit & UI testing.
	nowFn          func() time.Time
	copyFn         func(png []byte) clipboardResult
	previewFn      func(png []byte, displayID uint) bool
	lightboxShowFn func(png []byte, state recentLightboxState) bool
	lightboxSyncFn func(state recentLightboxState)
	lightboxHideFn func()
	saveFn         func(item *recentCaptureItem, png []byte) (saved bool, err error)
}

var (
	tzCacheMu   sync.Mutex
	tzCacheName string
	tzCacheLoc  *time.Location
)

func liveMacOSLocalTime(base time.Time) time.Time {
	var nameBuf [128]C.char
	offset := int(C.SNPCurrentTimeZoneOffsetSeconds(&nameBuf[0], C.size_t(len(nameBuf))))
	name := C.GoString(&nameBuf[0])

	var loc *time.Location
	if name != "" {
		tzCacheMu.Lock()
		if tzCacheName == name && tzCacheLoc != nil {
			loc = tzCacheLoc
		}
		tzCacheMu.Unlock()
		if loc == nil {
			if loaded, err := time.LoadLocation(name); err == nil {
				tzCacheMu.Lock()
				tzCacheName = name
				tzCacheLoc = loaded
				tzCacheMu.Unlock()
				loc = loaded
			}
		}
	}
	if loc == nil {
		if name == "" {
			name = "Local"
		}
		loc = time.FixedZone(name, offset)
	}
	return base.In(loc)
}

func (a *snipTick) currentLocalTime() time.Time {
	if a.recent.nowFn != nil {
		return a.recent.nowFn()
	}
	return liveMacOSLocalTime(time.Now())
}

func (a *snipTick) invalidateSettingsIfReady() {
	if a.settings != nil && !a.quitting {
		a.settings.Invalidate()
	}
}

func (a *snipTick) initRecentCaptures() {
	dir, err := recentCapturesDirectory()
	if err != nil {
		log.Printf("recent captures directory: %v", err)
		a.recent.loadErr = localized("Couldn’t access recent captures storage.")
		return
	}
	store := newRecentCaptureStore(dir)
	store.now = a.currentLocalTime
	a.initRecentCapturesWithStore(store)
}

func (a *snipTick) initRecentCapturesWithStore(store *recentCaptureStore) {
	r := &a.recent
	r.store = store
	if r.thumbSem == nil {
		r.thumbSem = make(chan struct{}, recentThumbConcurrency)
	}
	r.ensureWriter(a)

	now := a.currentLocalTime()
	r.activeDate = localDateKey(now)
	a.reloadRecentCaptures(now, true)
	a.scheduleRecentMidnightTimer(now)
}

func (r *recentCapturesController) ensureWriter(a *snipTick) {
	r.writeOnce.Do(func() {
		r.writeCh = make(chan recentPersistJob, 32)
		go func() {
			for job := range r.writeCh {
				a.persistRecentCaptureJob(job)
			}
		}()
	})
}

func (a *snipTick) persistRecentCaptureJob(job recentPersistJob) {
	defer a.recent.writeWG.Done()
	store := a.recent.store
	if store == nil {
		close(job.write.done)
		return
	}
	now := a.currentLocalTime()
	record, err := store.Save(
		job.id,
		job.capturedAt,
		job.png,
		job.thumbPixels,
		job.thumbW,
		job.thumbH,
		job.width,
		job.height,
		now,
	)
	job.write.record = record
	close(job.write.done)
	// Quit waits for disk writes on the main thread. UI feedback must not block that flush.
	go mygo.RunOnMain(func() {
		if a.quitting {
			return
		}
		job.item.write = nil
		if err != nil {
			if err != errRecentCaptureExpired {
				log.Printf("recent captures: save %s: %v", job.id, err)
				job.item.persistErr = err
			}
			// Keep in-session memory bounded if disk write failed permanently.
			if err == errRecentCaptureExpired {
				job.item.pendingPNG = nil
			}
			a.invalidateSettingsIfReady()
			return
		}
		job.item.record = record
		job.item.pendingPNG = nil
		job.item.persistErr = nil
		a.invalidateSettingsIfReady()
	})
}

func (a *snipTick) reloadRecentCaptures(now time.Time, cleanOrphans bool) {
	r := &a.recent
	if r.store == nil {
		return
	}
	r.reconcileGen++
	gen := r.reconcileGen
	r.loading = true
	r.loadErr = ""
	r.activeDate = localDateKey(now)
	store := r.store
	a.invalidateSettingsIfReady()

	go func() {
		records, err := store.ReconcileAndLoad(now, cleanOrphans)
		mygo.RunOnMain(func() {
			if a.quitting || r.reconcileGen != gen {
				return
			}
			r.loading = false
			if err != nil {
				log.Printf("recent captures: load: %v", err)
				r.loadErr = localized("Couldn’t load recent captures.")
				r.items = nil
				r.selectedID = ""
				a.invalidateSettingsIfReady()
				return
			}
			r.loadErr = ""
			r.applyLoadedRecords(records)
			if r.viewingID != "" {
				if r.indexByID(r.viewingID) < 0 {
					a.hideRecentLightbox()
				} else {
					a.syncRecentLightboxState(time.Now())
				}
			}
			a.invalidateSettingsIfReady()
		})
	}()
}

func (r *recentCapturesController) applyLoadedRecords(records []recentCaptureRecord) {
	existingByID := make(map[string]*recentCaptureItem, len(r.items))
	for _, item := range r.items {
		existingByID[item.record.ID] = item
	}
	prevSelectedID := r.selectedID
	next := make([]*recentCaptureItem, 0, len(records))
	seen := make(map[string]struct{}, len(records))
	for _, rec := range records {
		seen[rec.ID] = struct{}{}
		if prev, ok := existingByID[rec.ID]; ok {
			prev.record = rec
			next = append(next, prev)
		} else {
			next = append(next, &recentCaptureItem{record: rec})
		}
	}
	// Preserve any in-flight capture whose background disk write hasn't finished yet for today.
	for _, prev := range r.items {
		if prev.pendingPNG != nil && prev.record.LocalDate == r.activeDate {
			if _, ok := seen[prev.record.ID]; !ok {
				next = append(next, prev)
			}
		}
	}
	slices.SortFunc(next, func(a, b *recentCaptureItem) int {
		if !a.record.CapturedAt.Equal(b.record.CapturedAt) {
			if a.record.CapturedAt.After(b.record.CapturedAt) {
				return -1
			}
			return 1
		}
		if a.record.ID > b.record.ID {
			return -1
		}
		if a.record.ID < b.record.ID {
			return 1
		}
		return 0
	})
	r.items = next
	if len(r.items) == 0 {
		r.selectedID = ""
		return
	}
	if prevSelectedID != "" && r.indexByID(prevSelectedID) >= 0 {
		r.selectedID = prevSelectedID
	} else {
		r.selectedID = r.items[0].record.ID
	}
}

func (a *snipTick) reconcileRecentCaptures(now time.Time) bool {
	r := &a.recent
	today := localDateKey(now)
	loc := now.Location()
	dateChanged := r.activeDate != "" && r.activeDate != today

	// Also detect timezone changes that move any in-memory item off today's local date.
	inMemoryStale := false
	for _, item := range r.items {
		if localDateKey(item.record.CapturedAt.In(loc)) != today {
			inMemoryStale = true
			break
		}
	}

	if !dateChanged && !inMemoryStale {
		if r.activeDate == "" {
			r.activeDate = today
		}
		return false
	}

	r.activeDate = today
	r.deleteErr = ""
	r.previewSeq++
	r.loadingPreviewID = ""
	if r.viewingID != "" {
		a.hideRecentLightbox()
	}

	// Keep only items that still belong to today's local date in the current timezone.
	kept := r.items[:0]
	for _, item := range r.items {
		localAt := item.record.CapturedAt.In(loc)
		if localDateKey(localAt) == today {
			item.record.CapturedAt = localAt
			item.record.LocalDate = today
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		r.items = nil
		r.selectedID = ""
		r.thumbLRU = nil
		r.gridScroll.Y = 0
		r.feedbackID = ""
		r.feedbackKind = recentActionNone
	} else {
		r.items = kept
		if r.indexByID(r.selectedID) < 0 {
			r.selectedID = r.items[0].record.ID
		}
	}

	if r.store != nil {
		a.reloadRecentCaptures(now, true)
	}
	a.scheduleRecentMidnightTimer(now)
	a.invalidateSettingsIfReady()
	return true
}

func (a *snipTick) handleRecentSystemCalendarOrWake() {
	if a.quitting {
		return
	}
	now := a.currentLocalTime()
	// Update displayed timestamps for all items to the new local timezone even if date didn't change.
	loc := now.Location()
	for _, item := range a.recent.items {
		item.record.CapturedAt = item.record.CapturedAt.In(loc)
	}
	if !a.reconcileRecentCaptures(now) {
		a.scheduleRecentMidnightTimer(now)
		if a.recent.viewingID != "" {
			a.syncRecentLightboxState(time.Now())
		}
		a.invalidateSettingsIfReady()
	}
}

func (a *snipTick) stopRecentMidnightTimer() {
	r := &a.recent
	r.midnightTimerID++
	if r.midnightTimer != nil {
		r.midnightTimer.Stop()
		r.midnightTimer = nil
	}
}

func (a *snipTick) scheduleRecentMidnightTimer(now time.Time) {
	r := &a.recent
	a.stopRecentMidnightTimer()
	if a.quitting {
		return
	}
	target := nextLocalMidnight(now).Add(recentMidnightMargin)
	delay := max(time.Second, target.Sub(now))
	id := r.midnightTimerID
	r.midnightTimer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.quitting || r.midnightTimerID != id {
				return
			}
			current := a.currentLocalTime()
			a.reconcileRecentCaptures(current)
			a.scheduleRecentMidnightTimer(current)
		})
	})
}

func (a *snipTick) shutdownRecentCaptures() {
	a.stopRecentMidnightTimer()
	a.stopRecentFeedbackTimer()
	if a.recent.viewingID != "" {
		a.hideRecentLightbox()
	}
	done := make(chan struct{})
	go func() {
		a.recent.writeWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(recentFlushTimeout):
		log.Print("recent captures: timed out flushing pending writes before quit")
	}
}

func (a *snipTick) recordRecentCapture(png, thumbPixels []byte, thumbW, thumbH, width, height int) {
	if len(png) == 0 || width <= 0 || height <= 0 {
		return
	}
	now := a.currentLocalTime()
	a.reconcileRecentCaptures(now)

	r := &a.recent
	today := localDateKey(now)
	r.activeDate = today
	r.loadErr = ""

	var id string
	if r.store != nil {
		id = r.store.nextID(now)
	} else {
		id = fmt.Sprintf("%s%s-%04d", recentCaptureIDPrefix, now.UTC().Format("20060102T150405.000000000"), len(r.items)+1)
	}

	wasOnLatest := len(r.items) == 0 || r.selectedID == "" || r.selectedIndex() == 0

	var bmp *ui.Bitmap
	if thumbW > 0 && thumbH > 0 && len(thumbPixels) == thumbW*thumbH*4 {
		thumbCopy := slices.Clone(thumbPixels)
		bmp = bitmapFromPremultipliedRGBA(thumbCopy, thumbW, thumbH)
	}

	pngCopy := slices.Clone(png)
	item := &recentCaptureItem{
		record: recentCaptureRecord{
			ID:         id,
			CapturedAt: now,
			LocalDate:  today,
			Width:      width,
			Height:     height,
			PNGSize:    len(pngCopy),
		},
		pendingPNG: pngCopy,
		bitmap:     bmp,
	}

	r.items = append([]*recentCaptureItem{item}, r.items...)
	if bmp != nil {
		r.touchThumbLRU(id)
	}
	if wasOnLatest {
		r.selectedID = id
		r.gridScroll.Y = 0
	}

	if r.store != nil {
		r.ensureWriter(a)
		var thumbJobPixels []byte
		if len(thumbPixels) > 0 {
			thumbJobPixels = slices.Clone(thumbPixels)
		}
		r.writeWG.Add(1)
		item.write = &recentCaptureWrite{done: make(chan struct{})}
		job := recentPersistJob{
			item:        item,
			write:       item.write,
			id:          id,
			png:         pngCopy,
			thumbPixels: thumbJobPixels,
			thumbW:      thumbW,
			thumbH:      thumbH,
			width:       width,
			height:      height,
			capturedAt:  now,
		}
		select {
		case r.writeCh <- job:
		default:
			// Never block normal capture if the persistence queue is momentarily full.
			go a.persistRecentCaptureJob(job)
		}
	}

	if r.viewingID != "" {
		a.syncRecentLightboxState(time.Now())
	}
	a.invalidateSettingsIfReady()
}

func (r *recentCapturesController) indexByID(id string) int {
	if id == "" {
		return -1
	}
	for i, item := range r.items {
		if item.record.ID == id {
			return i
		}
	}
	return -1
}

func (r *recentCapturesController) selectedIndex() int {
	if len(r.items) == 0 {
		return -1
	}
	if idx := r.indexByID(r.selectedID); idx >= 0 {
		return idx
	}
	r.selectedID = r.items[0].record.ID
	return 0
}

func (r *recentCapturesController) selectedItem() *recentCaptureItem {
	idx := r.selectedIndex()
	if idx < 0 || idx >= len(r.items) {
		return nil
	}
	return r.items[idx]
}

func (r *recentCapturesController) selectIndex(index int, focus, scroll bool) {
	if len(r.items) == 0 {
		r.selectedID = ""
		return
	}
	clamped := max(0, min(len(r.items)-1, index))
	r.selectedID = r.items[clamped].record.ID
	if focus {
		r.restoreFocus = true
	}
	if scroll {
		r.scrollSelected = true
	}
}

func (r *recentCapturesController) navigate(dx, dy, cols int) {
	if len(r.items) == 0 {
		return
	}
	if cols < 1 {
		cols = 1
	}
	cur := r.selectedIndex()
	if cur < 0 {
		cur = 0
	}
	next := cur
	if dx != 0 {
		next = max(0, min(len(r.items)-1, cur+dx))
	} else if dy < 0 {
		if cur >= cols {
			next = cur - cols
		}
	} else if dy > 0 {
		curRow := cur / cols
		lastRow := (len(r.items) - 1) / cols
		if curRow < lastRow {
			next = min(len(r.items)-1, cur+cols)
		}
	}
	r.selectIndex(next, true, true)
}

func (r *recentCapturesController) touchThumbLRU(id string) {
	if idx := slices.Index(r.thumbLRU, id); idx >= 0 {
		r.thumbLRU = slices.Delete(r.thumbLRU, idx, idx+1)
	}
	r.thumbLRU = append(r.thumbLRU, id)
	for len(r.thumbLRU) > recentThumbCacheLimit {
		evictID := r.thumbLRU[0]
		r.thumbLRU = r.thumbLRU[1:]
		if evictID == r.selectedID {
			r.thumbLRU = append(r.thumbLRU, evictID)
			if len(r.thumbLRU) <= recentThumbCacheLimit+1 {
				break
			}
			continue
		}
		if idx := r.indexByID(evictID); idx >= 0 {
			r.items[idx].bitmap = nil
		}
	}
}

func (a *snipTick) ensureRecentThumbnail(item *recentCaptureItem) {
	r := &a.recent
	if item == nil || item.bitmap != nil || item.thumbLoading || item.thumbFailed || r.store == nil {
		return
	}
	if item.record.ThumbPath == "" && item.record.PNGPath == "" {
		return
	}
	if r.thumbSem == nil {
		r.thumbSem = make(chan struct{}, recentThumbConcurrency)
	}
	item.thumbLoading = true
	store := r.store
	rec := item.record
	sem := r.thumbSem
	go func() {
		sem <- struct{}{}
		rgba, err := store.LoadThumbnailRGBA(rec)
		<-sem
		var bmp *ui.Bitmap
		if err == nil && rgba != nil {
			bmp = ui.NewBitmap(rgba)
		}
		mygo.RunOnMain(func() {
			item.thumbLoading = false
			if a.quitting {
				return
			}
			if bmp != nil {
				item.bitmap = bmp
				r.touchThumbLRU(item.record.ID)
			} else {
				item.thumbFailed = true
			}
			a.invalidateSettingsIfReady()
		})
	}()
}

func (a *snipTick) loadRecentPNGBytes(item *recentCaptureItem, done func(data []byte, err error)) {
	if item == nil {
		done(nil, fmt.Errorf("missing screenshot"))
		return
	}
	if len(item.pendingPNG) > 0 {
		done(item.pendingPNG, nil)
		return
	}
	store := a.recent.store
	rec := item.record
	if store == nil {
		done(nil, fmt.Errorf("storage unavailable"))
		return
	}
	if a.settings == nil {
		data, err := store.ReadPNG(rec)
		done(data, err)
		return
	}
	go func() {
		data, err := store.ReadPNG(rec)
		mygo.RunOnMain(func() {
			if a.quitting {
				return
			}
			done(data, err)
		})
	}()
}

func (r *recentCapturesController) setFeedback(itemID string, kind recentActionKind, text string, failed bool, duration time.Duration, now time.Time) {
	r.feedbackID = itemID
	r.feedbackKind = kind
	r.feedbackText = text
	r.feedbackFailed = failed
	r.feedbackUntil = now.Add(duration)
}

func (a *snipTick) stopRecentFeedbackTimer() {
	r := &a.recent
	r.feedbackTimerID++
	if r.feedbackTimer != nil {
		r.feedbackTimer.Stop()
		r.feedbackTimer = nil
	}
}

func (a *snipTick) scheduleRecentFeedbackReset(duration time.Duration) {
	a.stopRecentFeedbackTimer()
	r := &a.recent
	if a.quitting || r.viewingID == "" || a.settings == nil || duration <= 0 {
		return
	}
	id := r.feedbackTimerID
	r.feedbackTimer = time.AfterFunc(duration, func() {
		mygo.RunOnMain(func() {
			if a.quitting || r.feedbackTimerID != id {
				return
			}
			r.feedbackKind = recentActionNone
			r.feedbackID = ""
			r.feedbackText = ""
			r.feedbackFailed = false
			if r.viewingID != "" {
				a.syncRecentLightboxState(time.Now())
			}
			a.invalidateSettingsIfReady()
		})
	})
}

func (a *snipTick) copyRecentCapture(item *recentCaptureItem, frameNow time.Time) {
	if a.reconcileRecentCaptures(a.currentLocalTime()) {
		return
	}
	r := &a.recent
	if item == nil || item.deleting || r.indexByID(item.record.ID) < 0 || r.copyingID != "" {
		return
	}
	copyFn := r.copyFn
	if copyFn == nil {
		copyFn = writeClipboard
	}
	itemID := item.record.ID
	r.copyingID = itemID
	if r.viewingID == itemID {
		a.syncRecentLightboxState(frameNow)
	}
	a.loadRecentPNGBytes(item, func(data []byte, err error) {
		r.copyingID = ""
		a.reconcileRecentCaptures(a.currentLocalTime())
		if a.quitting || r.indexByID(itemID) < 0 {
			return
		}
		feedbackNow := frameNow
		if feedbackNow.IsZero() {
			feedbackNow = time.Now()
		}
		if err != nil || len(data) == 0 {
			log.Printf("recent captures: copy %s: %v", itemID, err)
			r.setFeedback(itemID, recentActionCopy, localized("Clipboard Write Failed"), true, previewSaveFeedback, feedbackNow)
			a.scheduleRecentFeedbackReset(previewSaveFeedback)
			a.syncRecentLightboxState(feedbackNow)
			a.invalidateSettingsIfReady()
			return
		}
		if copyFn(data) == clipboardCopied {
			r.setFeedback(itemID, recentActionCopy, localized("Copied"), false, previewCopyFeedback, feedbackNow)
			a.scheduleRecentFeedbackReset(previewCopyFeedback)
		} else {
			r.setFeedback(itemID, recentActionCopy, localized("Clipboard Write Failed"), true, previewSaveFeedback, feedbackNow)
			a.scheduleRecentFeedbackReset(previewSaveFeedback)
		}
		a.syncRecentLightboxState(feedbackNow)
		a.invalidateSettingsIfReady()
	})
}

func (a *snipTick) saveRecentCapture(item *recentCaptureItem, frameNow time.Time) {
	if a.reconcileRecentCaptures(a.currentLocalTime()) {
		return
	}
	r := &a.recent
	if item == nil || item.deleting || r.indexByID(item.record.ID) < 0 || r.savingID != "" || a.capturing || a.previews.saving != nil {
		return
	}
	itemID := item.record.ID
	r.savingID = itemID
	if r.viewingID == itemID {
		a.syncRecentLightboxState(frameNow)
	}
	a.invalidateSettingsIfReady()

	if r.saveFn != nil {
		saveFn := r.saveFn
		a.loadRecentPNGBytes(item, func(data []byte, err error) {
			if a.quitting {
				r.savingID = ""
				return
			}
			a.reconcileRecentCaptures(a.currentLocalTime())
			feedbackNow := frameNow
			if feedbackNow.IsZero() {
				feedbackNow = time.Now()
			}
			if r.indexByID(itemID) < 0 {
				r.savingID = ""
				a.invalidateSettingsIfReady()
				return
			}
			if err != nil || len(data) == 0 {
				r.savingID = ""
				r.setFeedback(itemID, recentActionSave, localized("Save Failed"), true, previewSaveFeedback, feedbackNow)
				a.scheduleRecentFeedbackReset(previewSaveFeedback)
				a.syncRecentLightboxState(feedbackNow)
				a.invalidateSettingsIfReady()
				return
			}
			saved, saveErr := saveFn(item, data)
			r.savingID = ""
			if saveErr != nil {
				r.setFeedback(itemID, recentActionSave, localized("Save Failed"), true, previewSaveFeedback, feedbackNow)
				a.scheduleRecentFeedbackReset(previewSaveFeedback)
			} else if saved {
				r.setFeedback(itemID, recentActionSave, localized("Saved"), false, previewSaveFeedback, feedbackNow)
				a.scheduleRecentFeedbackReset(previewSaveFeedback)
			}
			a.syncRecentLightboxState(feedbackNow)
			a.invalidateSettingsIfReady()
		})
		return
	}

	configured := a.prefs.ScreenshotSaveFolder
	capturedAt := item.record.CapturedAt
	parent := a.settings
	pendingPNG := item.pendingPNG
	store := r.store
	rec := item.record

	go func() {
		var data []byte
		var err error
		if len(pendingPNG) > 0 {
			data = pendingPNG
		} else if store != nil {
			data, err = store.ReadPNG(rec)
		} else {
			err = fmt.Errorf("storage unavailable")
		}
		var path string
		if err == nil {
			options := saveScreenshotDialogOptions(configured, capturedAt, parent)
			path, err = mygo.Dialog.Save(options)
			if err == nil && path != "" {
				err = writeScreenshotPNG(path, data)
			}
		}
		if err != nil {
			log.Printf("recent captures: save PNG %s: %v", itemID, err)
		}
		mygo.RunOnMain(func() {
			r.savingID = ""
			if a.quitting {
				return
			}
			a.reconcileRecentCaptures(a.currentLocalTime())
			feedbackNow := time.Now()
			if err != nil {
				r.setFeedback(itemID, recentActionSave, localized("Save Failed"), true, previewSaveFeedback, feedbackNow)
				a.scheduleRecentFeedbackReset(previewSaveFeedback)
			} else if path != "" {
				r.setFeedback(itemID, recentActionSave, localized("Saved"), false, previewSaveFeedback, feedbackNow)
				a.scheduleRecentFeedbackReset(previewSaveFeedback)
			}
			a.syncRecentLightboxState(feedbackNow)
			a.invalidateSettingsIfReady()
		})
	}()
}

func (a *snipTick) deleteRecentCapture(item *recentCaptureItem) {
	if a.reconcileRecentCaptures(a.currentLocalTime()) {
		return
	}
	r := &a.recent
	if item == nil || item.deleting || r.indexByID(item.record.ID) < 0 ||
		r.copyingID == item.record.ID || r.savingID == item.record.ID ||
		r.viewingID == item.record.ID || r.loadingPreviewID == item.record.ID {
		return
	}
	item.deleting = true
	r.deleteErr = ""
	store, record, write := r.store, item.record, item.write
	id := record.ID
	deleteFiles := func() (bool, error) {
		if write != nil {
			<-write.done
			record = write.record
		}
		if record.PNGPath == "" {
			return true, nil
		}
		if store == nil {
			return false, fmt.Errorf("recent captures storage unavailable")
		}
		return store.Delete(record)
	}
	finish := func(removed bool, err error) {
		item.deleting = false
		if a.quitting {
			return
		}
		if err != nil {
			log.Printf("recent captures: delete %s: %v", id, err)
			r.deleteErr = localized("Couldn’t delete all screenshot files.")
		}
		if removed {
			if idx := r.indexByID(id); idx >= 0 {
				// A menu choice can run while the grid is iterating over the old slice.
				r.items = slices.Concat(r.items[:idx], r.items[idx+1:])
				if r.selectedID == id {
					r.selectIndex(idx, true, true)
				}
			}
			if idx := slices.Index(r.thumbLRU, id); idx >= 0 {
				r.thumbLRU = slices.Delete(r.thumbLRU, idx, idx+1)
			}
			if r.loading {
				// Ignore a reload that may have read the record before its files were removed.
				a.reloadRecentCaptures(a.currentLocalTime(), false)
			}
		}
		a.invalidateSettingsIfReady()
	}
	if a.settings == nil {
		finish(deleteFiles())
		return
	}
	r.writeWG.Add(1)
	go func() {
		removed, err := deleteFiles()
		r.writeWG.Done()
		mygo.RunOnMain(func() { finish(removed, err) })
	}()
}

func withCLightboxState(st recentLightboxState, fn func(*C.SNPRecentLightboxState)) {
	cTitle := C.CString(st.Title)
	cSpecs := C.CString(st.Specs)
	cCopy := C.CString(st.CopyLabel)
	cSave := C.CString(st.SaveLabel)
	var cToast *C.char
	if st.ToastText != "" {
		cToast = C.CString(st.ToastText)
	}
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cSpecs))
		C.free(unsafe.Pointer(cCopy))
		C.free(unsafe.Pointer(cSave))
		if cToast != nil {
			C.free(unsafe.Pointer(cToast))
		}
	}()
	cs := C.SNPRecentLightboxState{
		title:      cTitle,
		specs:      cSpecs,
		isLatest:   C.bool(st.IsLatest),
		canPrev:    C.bool(st.CanPrev),
		canNext:    C.bool(st.CanNext),
		copyState:  st.CopyState,
		copyLabel:  cCopy,
		saveState:  st.SaveState,
		saveLabel:  cSave,
		toastText:  cToast,
		toastError: C.bool(st.ToastError),
	}
	fn(&cs)
}

func (a *snipTick) buildRecentLightboxState(item *recentCaptureItem, idx int, now time.Time) recentLightboxState {
	r := &a.recent
	total := len(r.items)
	timeText := item.record.CapturedAt.Format("15:04")
	st := recentLightboxState{
		Title:     fmt.Sprintf(localized("Screenshot at %s"), timeText),
		Specs:     fmt.Sprintf("%d × %d · %d / %d", item.record.Width, item.record.Height, idx+1, total),
		IsLatest:  idx == 0,
		CanPrev:   idx > 0,
		CanNext:   idx >= 0 && idx < total-1,
		CopyState: C.SNPRecentActionIdle,
		CopyLabel: localized("Copy Image"),
		SaveState: C.SNPRecentActionIdle,
		SaveLabel: localized("Save PNG"),
	}
	if now.IsZero() {
		now = time.Now()
	}
	activeFeedback := r.feedbackID == item.record.ID && r.feedbackKind != recentActionNone &&
		(r.feedbackUntil.IsZero() || now.Before(r.feedbackUntil))

	if r.copyingID == item.record.ID {
		st.CopyState = C.SNPRecentActionBusy
	} else if activeFeedback && r.feedbackKind == recentActionCopy {
		st.CopyLabel = r.feedbackText
		if r.feedbackFailed {
			st.CopyState = C.SNPRecentActionError
		} else {
			st.CopyState = C.SNPRecentActionSuccess
		}
		st.ToastText = r.feedbackText
		st.ToastError = r.feedbackFailed
	}

	if r.savingID == item.record.ID {
		st.SaveState = C.SNPRecentActionBusy
		st.SaveLabel = localized("Saving…")
	} else if activeFeedback && r.feedbackKind == recentActionSave {
		st.SaveLabel = r.feedbackText
		if r.feedbackFailed {
			st.SaveState = C.SNPRecentActionError
		} else {
			st.SaveState = C.SNPRecentActionSuccess
		}
		st.ToastText = r.feedbackText
		st.ToastError = r.feedbackFailed
	}

	if activeFeedback && r.feedbackKind == recentActionPreview {
		st.ToastText = r.feedbackText
		st.ToastError = r.feedbackFailed
	}
	return st
}

func (a *snipTick) showNativeRecentLightbox(item *recentCaptureItem, idx int, data []byte, now time.Time) bool {
	r := &a.recent
	state := a.buildRecentLightboxState(item, idx, now)
	if r.lightboxShowFn != nil {
		return r.lightboxShowFn(data, state)
	}
	if r.previewFn != nil {
		var displayID uint
		if a.settings != nil {
			displayID = uint(C.SNPWindowDisplayID(C.uintptr_t(a.settings.NativeHandle())))
		}
		return r.previewFn(data, displayID)
	}
	if a.settings == nil {
		return false
	}
	var ok bool
	withCLightboxState(state, func(cs *C.SNPRecentLightboxState) {
		ok = C.SNPShowRecentLightbox(
			C.uintptr_t(a.settings.NativeHandle()),
			unsafe.Pointer(unsafe.SliceData(data)),
			C.size_t(len(data)),
			cs,
		) != 0
	})
	return ok
}

func (a *snipTick) syncRecentLightboxState(now time.Time) {
	r := &a.recent
	if r.viewingID == "" {
		return
	}
	idx := r.indexByID(r.viewingID)
	if idx < 0 {
		a.hideRecentLightbox()
		return
	}
	state := a.buildRecentLightboxState(r.items[idx], idx, now)
	if r.lightboxSyncFn != nil {
		r.lightboxSyncFn(state)
		return
	}
	if r.lightboxShowFn != nil || r.previewFn != nil {
		return
	}
	withCLightboxState(state, func(cs *C.SNPRecentLightboxState) {
		C.SNPUpdateRecentLightboxState(cs)
	})
}

func (a *snipTick) hideRecentLightbox() {
	r := &a.recent
	r.previewSeq++
	r.loadingPreviewID = ""
	if r.viewingID == "" {
		return
	}
	if r.lightboxHideFn != nil {
		r.viewingID = ""
		r.lightboxHideFn()
		return
	}
	if r.lightboxShowFn != nil || r.previewFn != nil {
		a.recentLargePreviewClosed()
		return
	}
	C.SNPHideRecentLightbox()
}

func (a *snipTick) openRecentLargePreview(item *recentCaptureItem) {
	now := a.currentLocalTime()
	if a.reconcileRecentCaptures(now) {
		return
	}
	r := &a.recent
	if item == nil || item.deleting || r.indexByID(item.record.ID) < 0 {
		return
	}
	if localDateKey(item.record.CapturedAt.In(now.Location())) != localDateKey(now) {
		return
	}
	if a.capturing || a.previews.viewing != nil || r.viewingID != "" || r.loadingPreviewID != "" {
		return
	}
	itemID := item.record.ID
	r.previewSeq++
	seq := r.previewSeq
	r.loadingPreviewID = itemID
	a.loadRecentPNGBytes(item, func(data []byte, err error) {
		if r.loadingPreviewID == itemID {
			r.loadingPreviewID = ""
		}
		a.reconcileRecentCaptures(a.currentLocalTime())
		if a.quitting || a.capturing || a.settingsPage != settingsRecent || r.previewSeq != seq {
			return
		}
		idx := r.indexByID(itemID)
		if idx < 0 {
			return
		}
		if err != nil || len(data) == 0 {
			log.Printf("recent captures: preview %s: %v", itemID, err)
			r.setFeedback(itemID, recentActionPreview, localized("Couldn’t open screenshot."), true, previewSaveFeedback, a.currentLocalTime())
			a.invalidateSettingsIfReady()
			return
		}
		r.viewingID = itemID
		r.selectedID = itemID
		r.scrollSelected = true
		r.restoreFocus = false
		if !a.showNativeRecentLightbox(r.items[idx], idx, data, time.Now()) {
			r.viewingID = ""
			r.setFeedback(itemID, recentActionPreview, localized("Couldn’t open screenshot."), true, previewSaveFeedback, a.currentLocalTime())
		}
		a.invalidateSettingsIfReady()
	})
}

func (a *snipTick) stepRecentLightbox(delta int) {
	now := a.currentLocalTime()
	if a.reconcileRecentCaptures(now) {
		return
	}
	r := &a.recent
	if r.viewingID == "" || len(r.items) == 0 || a.capturing || a.settingsPage != settingsRecent {
		return
	}
	cur := r.selectedIndex()
	if cur < 0 {
		cur = r.indexByID(r.viewingID)
	}
	if cur < 0 {
		a.hideRecentLightbox()
		return
	}
	var next int
	switch delta {
	case -2:
		next = 0
	case 2:
		next = len(r.items) - 1
	default:
		next = max(0, min(len(r.items)-1, cur+delta))
	}
	target := r.items[next]
	if target.deleting || localDateKey(target.record.CapturedAt.In(now.Location())) != localDateKey(now) {
		return
	}
	targetID := target.record.ID
	if targetID == r.selectedID && targetID == r.viewingID && r.loadingPreviewID == "" {
		return
	}

	// Update underlying grid selection & scroll position immediately without stealing lightbox focus.
	r.selectedID = targetID
	r.scrollSelected = true
	r.restoreFocus = false
	a.invalidateSettingsIfReady()

	r.previewSeq++
	seq := r.previewSeq
	r.loadingPreviewID = targetID
	a.loadRecentPNGBytes(target, func(data []byte, err error) {
		if r.loadingPreviewID == targetID {
			r.loadingPreviewID = ""
		}
		a.reconcileRecentCaptures(a.currentLocalTime())
		if a.quitting || a.capturing || a.settingsPage != settingsRecent || r.previewSeq != seq || r.viewingID == "" {
			return
		}
		idx := r.indexByID(targetID)
		if idx < 0 {
			return
		}
		if err != nil || len(data) == 0 {
			log.Printf("recent captures: step preview %s: %v", targetID, err)
			fbNow := time.Now()
			r.setFeedback(r.viewingID, recentActionPreview, localized("Couldn’t open screenshot."), true, previewSaveFeedback, fbNow)
			a.scheduleRecentFeedbackReset(previewSaveFeedback)
			a.syncRecentLightboxState(fbNow)
			a.invalidateSettingsIfReady()
			return
		}
		r.viewingID = targetID
		fbNow := time.Now()
		if !a.showNativeRecentLightbox(r.items[idx], idx, data, fbNow) {
			r.setFeedback(r.viewingID, recentActionPreview, localized("Couldn’t open screenshot."), true, previewSaveFeedback, fbNow)
			a.scheduleRecentFeedbackReset(previewSaveFeedback)
			a.syncRecentLightboxState(fbNow)
		}
		a.invalidateSettingsIfReady()
	})
}

func (a *snipTick) copyRecentLightbox() {
	if a.reconcileRecentCaptures(a.currentLocalTime()) {
		return
	}
	r := &a.recent
	if r.viewingID == "" {
		return
	}
	idx := r.indexByID(r.viewingID)
	if idx < 0 {
		return
	}
	a.copyRecentCapture(r.items[idx], time.Now())
}

func (a *snipTick) saveRecentLightbox() {
	if a.reconcileRecentCaptures(a.currentLocalTime()) {
		return
	}
	r := &a.recent
	if r.viewingID == "" {
		return
	}
	idx := r.indexByID(r.viewingID)
	if idx < 0 {
		return
	}
	a.saveRecentCapture(r.items[idx], time.Now())
}

//export SNPRecentLightboxStep
func SNPRecentLightboxStep(delta C.int) {
	app.stepRecentLightbox(int(delta))
}

//export SNPRecentLightboxCopy
func SNPRecentLightboxCopy() {
	app.copyRecentLightbox()
}

//export SNPRecentLightboxSave
func SNPRecentLightboxSave() {
	app.saveRecentLightbox()
}

func (a *snipTick) recentLargePreviewClosed() {
	r := &a.recent
	r.previewSeq++
	r.loadingPreviewID = ""
	if r.viewingID == "" {
		return
	}
	r.viewingID = ""
	if a.quitting {
		return
	}
	r.restoreFocus = true
	r.scrollSelected = true
	if a.settings != nil && a.settings.IsVisible() {
		a.settings.Focus()
		a.settings.Invalidate()
	}
}

func recentGridColumns(gridWidth float32) int {
	switch {
	case gridWidth >= 632:
		return max(4, int((gridWidth+recentGridGap)/(120+recentGridGap)))
	case gridWidth >= 420:
		return 4
	case gridWidth >= 290:
		return 3
	default:
		return 2
	}
}

func recentRelativeTimeLabel(capturedAt, now time.Time) string {
	d := now.Sub(capturedAt)
	if d < time.Minute {
		return localized("Just now")
	}
	if d < time.Hour {
		return fmt.Sprintf(localized("%d min ago"), int(d/time.Minute))
	}
	if d < 4*time.Hour {
		return fmt.Sprintf(localized("%d hr ago"), int(d/time.Hour))
	}
	return localized("Earlier today")
}

func recentFitThumbRect(srcW, srcH int, stageW, stageH float32) (float32, float32) {
	if srcW <= 0 || srcH <= 0 || stageW <= 0 || stageH <= 0 {
		return 0, 0
	}
	scale := min(float32(1), stageW/float32(srcW), stageH/float32(srcH))
	w := max(float32(6), float32(math.Round(float64(float32(srcW)*scale))))
	h := max(float32(6), float32(math.Round(float64(float32(srcH)*scale))))
	return w, h
}

func (a *snipTick) recentCapturesView(c *ui.Context) {
	p := snipTickPalette(c)
	r := &a.recent
	now := a.currentLocalTime()
	// Reconcile before displaying if the day rolled over while the window stayed open.
	a.reconcileRecentCaptures(now)

	// Schedule refresh for active action feedback expiry or relative time updates.
	frameNow := c.Now()
	if r.feedbackKind != recentActionNone {
		if remaining := r.feedbackUntil.Sub(frameNow); remaining > 0 {
			c.After(remaining)
		} else {
			r.feedbackKind = recentActionNone
			r.feedbackID = ""
			r.feedbackText = ""
			r.feedbackFailed = false
		}
	}
	if len(r.items) > 0 {
		c.After(time.Minute)
	}

	winW, _ := c.Size()
	paneW := max(float32(240), winW-settingsSidebarWidth)
	// Inner width of the grid viewport inside gallery-card (1px border + 9px viewport padding each side).
	gridW := max(float32(180), paneW-2*recentPanePadX-2-2*recentGridViewportPad)
	cols := recentGridColumns(gridW)
	r.lastCols = cols
	tileW := (gridW - float32(cols-1)*recentGridGap) / float32(cols)
	thumbStageH := max(float32(48), float32(math.Round(float64((tileW-2*recentTileBorderWidth)*10/16))))

	selectedIdx := r.selectedIndex()
	selectedItem := r.selectedItem()

	// Keyboard navigation & shortcuts for Recent Captures (window-level fallback when not consumed by sidebar/focused controls).
	if len(r.items) > 0 && r.viewingID == "" {
		c.OnWindowShortcut(0, ui.KeyLeft, func() { r.navigate(-1, 0, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyRight, func() { r.navigate(1, 0, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyUp, func() { r.navigate(0, -1, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyDown, func() { r.navigate(0, 1, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyHome, func() { r.selectIndex(0, true, true) })
		c.OnWindowShortcut(0, ui.KeyEnd, func() { r.selectIndex(len(r.items)-1, true, true) })
		c.OnWindowShortcut(0, ui.KeySpace, func() {
			if !c.FocusTakesText() {
				if item := r.selectedItem(); item != nil {
					a.openRecentLargePreview(item)
				}
			}
		})
		c.OnWindowShortcut(ui.Cmd, ui.KeyC, func() {
			if !c.FocusTakesText() {
				if item := r.selectedItem(); item != nil {
					a.copyRecentCapture(item, c.Now())
				}
			}
		})
		c.OnWindowShortcut(ui.Cmd, ui.KeyS, func() {
			if item := r.selectedItem(); item != nil {
				a.saveRecentCapture(item, c.Now())
			}
		})
	}

	ui.Column(c).Fill().Padding(recentPanePadTop, recentPanePadX, recentPanePadBottom, recentPanePadX).Gap(8).Children(func() {
		// Header: Title + count/position on left, retention policy note on right.
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Baseline).Gap(8).MinWidth(0).Children(func() {
				ui.Text(c, localized("Recent Captures")).FontSize(15).FontWeight(650).
					TextColor(p.textPrimary).SingleLine()
				if len(r.items) > 0 && selectedIdx >= 0 {
					ui.Text(c, fmt.Sprintf(localized("%d / %d"), selectedIdx+1, len(r.items))).
						FontSize(dsTypeMeta).FontWeight(500).FontFeatures("tnum").
						TextColor(p.textTertiary).SingleLine()
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(5).Shrink(0).Children(func() {
				ui.Icon(c, iconRecentClock).Size(12, 12).Shrink(0).TextColor(p.textTertiary).AccessHidden(true)
				ui.Text(c, localized("Saved locally only, cleared daily at 00:00")).
					FontSize(dsTypeMeta).TextColor(p.textTertiary).SingleLine()
			})
		})

		if r.deleteErr != "" {
			ui.Text(c, r.deleteErr).Role(ui.RoleStatus).FontSize(dsTypeCaption).TextColor(p.danger).Wrap()
		}

		// Main Gallery Card: Scrollable grid viewport + docked selection footer.
		ui.Column(c).Grow(1).MinHeight(0).Radius(dsRadiusMD).Clip().
			Background(p.surfaceCard).Border(1, p.hairline).
			Shadow(0, 1, 2, 0, p.shadowContact).Children(func() {
			switch {
			case r.loading && len(r.items) == 0:
				a.recentLoadingState(c, p)
			case r.loadErr != "" && len(r.items) == 0:
				a.recentErrorState(c, p)
			case len(r.items) == 0:
				a.recentEmptyState(c, p)
			default:
				a.recentGridViewport(c, p, cols, tileW, thumbStageH, selectedIdx)
				if selectedItem != nil {
					a.recentSelectionFooter(c, p, selectedItem, selectedIdx == 0, now)
				}
			}
		})
	})
}

func (a *snipTick) recentGridViewport(c *ui.Context, p dsPalette, cols int, tileW, thumbStageH float32, selectedIdx int) {
	r := &a.recent
	stageBg := ui.Hex("#f0f1f5")
	if p.dark {
		stageBg = p.surfaceRecessed
	}
	scroll := ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&r.gridScroll).Background(stageBg)
	scroll.Children(func() {
		ui.Grid(c).Columns(cols).Gap(recentGridGap).Padding(recentGridViewportPad).
			Role(ui.RoleListBox).Label(localized("Recent Captures")).Children(func() {
			for i, item := range r.items {
				a.recentGridTile(c, p, item, i, i == selectedIdx, tileW, thumbStageH, cols)
			}
		})
	})
}

func (a *snipTick) recentGridTile(c *ui.Context, p dsPalette, item *recentCaptureItem, index int, selected bool, tileW, thumbStageH float32, cols int) {
	r := &a.recent
	if item.bitmap == nil && !item.thumbLoading && !item.thumbFailed {
		a.ensureRecentThumbnail(item)
	}

	timeText := item.record.CapturedAt.Format("15:04")
	isLatest := index == 0
	accessLabel := fmt.Sprintf("%s, %d × %d px", timeText, item.record.Width, item.record.Height)
	if isLatest {
		accessLabel += ", " + localized("Latest")
	}

	card := ui.ButtonBase(c.Key(item.record.ID)).
		Role(ui.RoleOption).Label(accessLabel).AccessSelected(selected).
		Column().FillWidth().Radius(8).Clip().
		Background(p.surfaceCard).Cursor(ui.CursorPointer).
		Transition(dsColorTransition(dsDurMicro))

	if card.Clicked() {
		r.selectIndex(index, true, true)
	}
	if card.DoubleClicked() {
		r.selectIndex(index, true, true)
		a.openRecentLargePreview(item)
	}
	card.OnShortcut(0, ui.KeyLeft, func() { r.navigate(-1, 0, cols) })
	card.OnShortcut(0, ui.KeyRight, func() { r.navigate(1, 0, cols) })
	card.OnShortcut(0, ui.KeyUp, func() { r.navigate(0, -1, cols) })
	card.OnShortcut(0, ui.KeyDown, func() { r.navigate(0, 1, cols) })
	card.OnShortcut(0, ui.KeyHome, func() { r.selectIndex(0, true, true) })
	card.OnShortcut(0, ui.KeyEnd, func() { r.selectIndex(len(r.items)-1, true, true) })
	card.OnShortcut(0, ui.KeySpace, func() { a.openRecentLargePreview(item) })
	card.OnShortcut(0, ui.KeyEnter, func() { a.openRecentLargePreview(item) })
	dsContextMenu(c, card, func(menu *ui.Menu) {
		copyChosen := dsContextMenuItem(menu, localized("Copy Image"), iconCopy, p.textSecondary).
			Shortcut(ui.Cmd, ui.KeyC).Disabled(item.deleting || r.copyingID != "").Chosen()
		saveChosen := dsContextMenuItem(menu, localized("Save PNG"), iconSave, p.textSecondary).
			Shortcut(ui.Cmd, ui.KeyS).Disabled(item.deleting || r.savingID != "" || a.capturing).Chosen()
		menu.Separator()
		deleteChosen := dsContextMenuItem(menu, localized("Delete"), iconClose, p.danger).Danger().
			Disabled(item.deleting || r.copyingID == item.record.ID || r.savingID == item.record.ID ||
				r.loadingPreviewID == item.record.ID).Chosen()
		if deleteChosen {
			a.deleteRecentCapture(item)
			return
		}
		if !copyChosen && !saveChosen {
			return
		}
		currentIndex := r.indexByID(item.record.ID)
		if currentIndex < 0 {
			return
		}
		r.selectIndex(currentIndex, true, true)
		now := a.currentLocalTime()
		if copyChosen {
			a.copyRecentCapture(item, now)
		} else {
			a.saveRecentCapture(item, now)
		}
	})

	if selected {
		if r.restoreFocus {
			card.Focus()
			r.restoreFocus = false
		}
		if r.scrollSelected {
			card.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
			r.scrollSelected = false
		}
	}

	borderColor := ui.RGBA(17, 17, 24, 0.11)
	if p.dark {
		borderColor = ui.RGBA(255, 255, 255, 0.12)
	}
	switch {
	case selected:
		borderColor = p.accent
		card.Shadow(0, 0, 0, 2, p.accentSoft)
	case card.Hovered():
		borderColor = p.accent.Alpha(0.48)
		card.Shadow(0, 2, 6, 0, p.shadowContact)
	default:
		card.Shadow(0, 1, 2, 0, p.shadowContact)
	}
	card.Border(recentTileBorderWidth, borderColor)

	thumbBg := ui.Hex("#f4f5f9")
	thumbFrameBorder := ui.RGBA(17, 17, 24, 0.08)
	if p.dark {
		thumbBg = ui.Hex("#1d1e24")
		thumbFrameBorder = ui.RGBA(255, 255, 255, 0.10)
	}
	if selected {
		if p.dark {
			thumbBg = ui.Hex("#242534")
		} else {
			thumbBg = ui.Hex("#fafaff")
		}
	}

	innerStageW := max(float32(16), tileW-2*recentTileBorderWidth-2*recentTileThumbPad)
	innerStageH := max(float32(16), thumbStageH-2*recentTileThumbPad)

	card.Children(func() {
		// Uncropped thumbnail stage (16:10 aspect ratio).
		ui.Box(c).FillWidth().Height(thumbStageH).Shrink(0).Padding(recentTileThumbPad).
			Center().Background(thumbBg).
			BorderWidth(0, 0, 1, 0).BorderColor(p.hairline).Children(func() {
			if item.bitmap != nil {
				imgW, imgH := recentFitThumbRect(item.record.Width, item.record.Height, innerStageW, innerStageH)
				if imgW > 0 && imgH > 0 {
					ui.Box(c).Size(imgW, imgH).Radius(3).Clip().
						Border(1, thumbFrameBorder).Shadow(0, 1, 2, 0, p.shadowContact).Children(func() {
						ui.Image(c, item.bitmap).Fill().Fit(ui.Contain).AccessHidden(true)
					})
				} else {
					ui.Image(c, item.bitmap).Fill().Fit(ui.Contain).AccessHidden(true)
				}
			} else {
				ui.Icon(c, iconImagePlaceholder).Size(20, 20).TextColor(p.textTertiary.Alpha(0.6)).AccessHidden(true)
			}
		})

		// Compact tile footer: time only + Latest pill on index 0.
		ui.Row(c).FillWidth().Height(recentTileFootHeight).Shrink(0).Padding(0, 7).Gap(4).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Background(p.surfaceCard).Children(func() {
			timeColor, timeWeight := p.textSecondary, 550
			if selected {
				timeColor, timeWeight = p.accent, 650
			}
			ui.Text(c, timeText).FontSize(11).FontWeight(timeWeight).FontFeatures("tnum").
				TextColor(timeColor).SingleLine().AccessHidden(true)
			if isLatest {
				ui.Row(c).Height(15).Shrink(0).Padding(0, 4).Radius(4).Center().
					Background(p.accentSoft).AccessHidden(true).Children(func() {
					ui.Text(c, localized("Latest")).FontSize(9.5).FontWeight(650).
						TextColor(p.accent).SingleLine().AccessHidden(true)
				})
			}
		})
	})
}

func (a *snipTick) recentSelectionFooter(c *ui.Context, p dsPalette, item *recentCaptureItem, isLatest bool, now time.Time) {
	r := &a.recent
	timeText := item.record.CapturedAt.Format("15:04")
	relText := recentRelativeTimeLabel(item.record.CapturedAt, now)
	specsText := fmt.Sprintf("%d × %d · %s", item.record.Width, item.record.Height, formatByteSize(item.record.PNGSize))

	ui.Row(c).Shrink(0).MinHeight(recentFooterMinHeight).Padding(7, 10).Gap(10).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Background(p.surfaceCard).BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).MinWidth(0).Children(func() {
				if isLatest {
					ui.Row(c).Height(17).Shrink(0).Padding(0, 5).Radius(5).Center().
						Background(p.accentSoft).Children(func() {
						ui.Text(c, localized("Latest")).FontSize(10.5).FontWeight(600).
							TextColor(p.accent).SingleLine()
					})
				}
				ui.Text(c, timeText).FontSize(12.5).FontWeight(620).FontFeatures("tnum").
					TextColor(p.textPrimary).SingleLine()
				ui.Text(c, "· "+relText).FontSize(dsTypeMeta).TextColor(p.textSecondary).
					MinWidth(0).SingleLine()
			})
			ui.Text(c, specsText).Font(dsFontMono).FontSize(10.5).FontFeatures("tnum").
				TextColor(p.textTertiary).SingleLine()
		})

		switch {
		case r.savingID == item.record.ID:
			ui.Text(c, localized("Saving…")).FontSize(dsTypeCaption).TextColor(p.textSecondary).SingleLine()
		case r.feedbackID == item.record.ID && r.feedbackKind != recentActionNone:
			color := p.success
			if r.feedbackFailed {
				color = p.danger
			}
			ui.Text(c, r.feedbackText).FontSize(dsTypeCaption).TextColor(color).SingleLine()
		}
	})
}

func (a *snipTick) recentLoadingState(c *ui.Context, p dsPalette) {
	ui.Column(c).Fill().Center().Padding(24).Gap(8).Background(p.surfaceRecessed).Children(func() {
		ui.Spinner(c).Size(18, 18).TextColor(p.accent)
		ui.Text(c, localized("Loading recent captures…")).FontSize(dsTypeLabel).
			FontWeight(500).TextColor(p.textSecondary)
	})
}

func (a *snipTick) recentErrorState(c *ui.Context, p dsPalette) {
	ui.Column(c).Fill().Center().Padding(24).Gap(10).Background(p.surfaceRecessed).Children(func() {
		ui.Icon(c, iconAlert).Size(22, 22).TextColor(p.danger).AccessHidden(true)
		ui.Text(c, a.recent.loadErr).FontSize(dsTypeLabel).FontWeight(600).TextColor(p.textPrimary)
		dsButton(c, localized("Retry")).OnClick(func() {
			a.reloadRecentCaptures(a.currentLocalTime(), false)
		})
	})
}

func (a *snipTick) recentEmptyState(c *ui.Context, p dsPalette) {
	ui.Column(c).Fill().Center().Padding(28).Gap(8).Background(p.surfaceRecessed).Children(func() {
		ui.Box(c).Size(44, 44).Radius(11).Center().Background(p.surfaceCard).Border(1, p.hairline).
			AccessHidden(true).Children(func() {
			ui.Icon(c, iconImagePlaceholder).Size(22, 22).TextColor(p.textTertiary).AccessHidden(true)
		})
		ui.Text(c, localized("No Captures Today")).FontSize(14).FontWeight(600).TextColor(p.textPrimary)
		ui.Text(c, fmt.Sprintf(
			localized("Confirmed screenshots appear here and stay on this Mac until 00:00. Press %s to take one."),
			a.prefs.selectedShortcut().displayLabel(),
		)).MaxWidth(320).TextAlign(ui.Center).FontSize(12).TextColor(p.textSecondary).Wrap()
	})
}
