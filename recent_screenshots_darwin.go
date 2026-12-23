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
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

const (
	recentTileFootHeight   float32 = 26
	recentTileBorderWidth  float32 = 1.5
	recentTileThumbPad     float32 = 6
	recentFooterMinHeight  float32 = 46
	recentThumbCacheLimit          = 64
	recentThumbConcurrency         = 2
	recentFlushTimeout             = 2 * time.Second
	recentMidnightMargin           = 250 * time.Millisecond
)

var iconRecentSearch = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" xmlns="http://www.w3.org/2000/svg"><circle cx="6.7" cy="6.7" r="5"/><path d="m10.4 10.4 4.1 4.1"/></svg>`))
var iconRecentExpand = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M2 6V2h4m4 0h4v4m0 4v4h-4m-4 0H2v-4"/></svg>`))

var iconRecentClock = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><circle cx="8" cy="8" r="5.8"/><path d="M8 4.8V8l2.2 1.4"/></svg>`,
))
var iconRecentTranslate = ui.MustParseSVG([]byte(
	`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M2.5 3.5h6m-3-1v1m-2 0c.5 2.2 1.7 3.8 3.8 5.1m-1.1-2.2c.8-.7 1.4-1.5 1.8-2.4"/><path d="M9.2 9.2h4.3m-2.15-1.5 2.15 5.8m0 0 .9 2.1m-.9-2.1h-4.3l-.8 2.1"/></svg>`,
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
	pinning      bool
	thumbLoading bool
	thumbFailed  bool
	persistErr   error
	ocrAttempts  int
	ocrRetryAt   time.Time
	ocr          *captureOCR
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
	confirmingClear  bool
	confirmClearFn   func(mygo.MessageOptions) bool
	viewingID        string
	loadingPreviewID string
	previewSeq       uint64
	savingID         string
	copyingID        string
	searchQuery      string
	searchCache      recentSearchCache
	focusSearch      bool

	feedbackID      string
	feedbackKind    recentActionKind
	feedbackFailed  bool
	feedbackText    string
	feedbackAt      time.Time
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

	ocrReadyAt time.Time
	ocrTimer   *time.Timer
	ocrTimerID uint64
	ocrRunning bool

	writer  recentWriteQueue
	writeWG sync.WaitGroup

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
	r.ocrReadyAt = time.Now().Add(recentOCRIdleDelay)
	if r.thumbSem == nil {
		r.thumbSem = make(chan struct{}, recentThumbConcurrency)
	}

	now := a.currentLocalTime()
	r.activeDate = localDateKey(now)
	a.reloadRecentCaptures(now, true)
	a.scheduleRecentMidnightTimer(now)
}

// A burst may outpace disk writes. Keep one FIFO worker, never wait for disk
// on the UI thread, and release completed jobs even while the queue is busy.
type recentWriteQueue struct {
	mu      sync.Mutex
	jobs    []recentPersistJob
	running bool
}

func (q *recentWriteQueue) enqueue(job recentPersistJob, persist func(recentPersistJob)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, job)
	if q.running {
		return
	}
	q.running = true
	go func() {
		for {
			q.mu.Lock()
			if len(q.jobs) == 0 {
				q.jobs = nil
				q.running = false
				q.mu.Unlock()
				return
			}
			next := q.jobs[0]
			q.jobs[0] = recentPersistJob{}
			q.jobs = q.jobs[1:]
			q.mu.Unlock()
			persist(next)
		}
	}()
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
	item, id := job.item, job.id
	go mygo.RunOnMain(func() {
		if a.quitting {
			return
		}
		item.write = nil
		if err != nil {
			if err != errRecentCaptureExpired {
				log.Printf("recent captures: save %s: %v", id, err)
				item.persistErr = err
			}
			// Keep in-session memory bounded if disk write failed permanently.
			if err == errRecentCaptureExpired {
				item.pendingPNG = nil
			}
			a.invalidateSettingsIfReady()
			return
		}
		// A reload may already have published OCR for this saved record.
		if item.record.OCRText != nil {
			record.OCRText = item.record.OCRText
		}
		item.record = record
		item.pendingPNG = nil
		item.persistErr = nil
		a.scheduleRecentOCR()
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
				r.searchCache = recentSearchCache{}
				r.items = nil
				r.selectedID = ""
				a.invalidateSettingsIfReady()
				return
			}
			r.loadErr = ""
			r.applyLoadedRecords(records)
			a.scheduleRecentOCR()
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
			if rec.OCRText == nil {
				// OCR may have finished after the background reload took its snapshot.
				rec.OCRText = prev.record.OCRText
			}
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
	r.searchCache = recentSearchCache{}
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
	year, month, day := now.Date()
	isToday := func(local time.Time) bool {
		y, m, d := local.Date()
		return y == year && m == month && d == day
	}
	inMemoryStale := false
	for _, item := range r.items {
		if !isToday(item.record.CapturedAt.In(loc)) {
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

	r.searchCache = recentSearchCache{}
	if dateChanged {
		r.searchQuery = ""
		r.focusSearch = false
		r.resetSearchPosition()
		r.stopOCRTimer()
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
		if isToday(localAt) {
			item.record.CapturedAt = localAt
			item.record.LocalDate = today
			kept = append(kept, item)
		}
	}
	clear(r.items[len(kept):])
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
	a.recent.stopOCRTimer()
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

// SNPSelectionFinished already copied both buffers into Go memory. Preview,
// history and the background writer share them read-only for their lifetimes.
func (a *snipTick) recordRecentCapture(png, thumbPixels []byte, thumbW, thumbH, width, height int) *captureOCR {
	if len(png) == 0 || width <= 0 || height <= 0 {
		return nil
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

	wasOnLatest := strings.TrimSpace(r.searchQuery) == "" && r.indexByID(r.selectedID) <= 0

	bmp := bitmapFromPremultipliedRGBA(thumbPixels, thumbW, thumbH)
	item := &recentCaptureItem{
		record: recentCaptureRecord{
			ID:         id,
			CapturedAt: now,
			LocalDate:  today,
			Width:      width,
			Height:     height,
			PNGSize:    len(png),
		},
		pendingPNG: png,
		ocr:        &captureOCR{},
		bitmap:     bmp,
	}

	r.items = append([]*recentCaptureItem{item}, r.items...)
	r.searchCache = recentSearchCache{}
	if bmp != nil {
		r.touchThumbLRU(id)
	}
	if wasOnLatest {
		r.selectedID = id
		r.gridScroll.Y = 0
	}

	if r.store != nil {
		r.writeWG.Add(1)
		item.write = &recentCaptureWrite{done: make(chan struct{})}
		job := recentPersistJob{
			item:        item,
			write:       item.write,
			id:          id,
			png:         png,
			thumbPixels: thumbPixels,
			thumbW:      thumbW,
			thumbH:      thumbH,
			width:       width,
			height:      height,
			capturedAt:  now,
		}
		r.writer.enqueue(job, a.persistRecentCaptureJob)
	}

	if r.viewingID != "" {
		a.syncRecentLightboxState(time.Now())
	}
	a.invalidateSettingsIfReady()
	return item.ocr
}

func (r *recentCapturesController) indexByID(id string) int {
	return recentIndexByID(r.items, id)
}

func recentIndexByID(items []*recentCaptureItem, id string) int {
	if id != "" {
		for i, item := range items {
			if item.record.ID == id {
				return i
			}
		}
	}
	return -1
}

// Keep only the current query and short excerpts. Invalidate on list or OCR changes.
type recentSearchCache struct {
	query    string
	items    []*recentCaptureItem
	snippets []recentSnippet
}

type recentSnippet struct {
	context                   []rune
	start, length             int
	clippedLeft, clippedRight bool
}

func (r *recentCapturesController) visibleItems() []*recentCaptureItem {
	query := strings.TrimSpace(r.searchQuery)
	if query == "" {
		r.searchCache = recentSearchCache{}
		return r.items
	}
	if query == r.searchCache.query {
		return r.searchCache.items
	}
	cache := recentSearchCache{query: query}
	needle := strings.ToLower(query)
	length := utf8.RuneCountInString(needle)
	for _, item := range r.items {
		text := item.record.OCRText
		if text == nil {
			continue
		}
		lower := strings.ToLower(*text)
		index := strings.Index(lower, needle)
		if index < 0 {
			continue
		}
		// Lowercasing can change UTF-8 byte lengths. Slice the original at rune boundaries.
		start := utf8.RuneCountInString(lower[:index])
		left, right := max(0, start-12), start+length+20
		excerpt := make([]rune, 0, right-left)
		pos := 0
		clippedRight := false
		for _, ch := range *text {
			if pos >= right {
				clippedRight = true
				break
			}
			if pos >= left {
				if unicode.IsSpace(ch) {
					ch = ' '
				}
				excerpt = append(excerpt, ch)
			}
			pos++
		}
		cache.items = append(cache.items, item)
		cache.snippets = append(cache.snippets, recentSnippet{context: excerpt, start: start - left, length: length, clippedLeft: left > 0, clippedRight: clippedRight})
	}
	r.searchCache = cache
	return cache.items
}

func (r *recentCapturesController) selectedIndex() int {
	return r.selectedIndexIn(r.visibleItems())
}

func (r *recentCapturesController) selectedIndexIn(items []*recentCaptureItem) int {
	if len(items) == 0 {
		return -1
	}
	if idx := recentIndexByID(items, r.selectedID); idx >= 0 {
		return idx
	}
	r.selectedID = items[0].record.ID
	return 0
}

func (r *recentCapturesController) selectedItem() *recentCaptureItem {
	items := r.visibleItems()
	idx := r.selectedIndexIn(items)
	if idx < 0 {
		return nil
	}
	return items[idx]
}

func (r *recentCapturesController) selectIndex(index int, focus, scroll bool) {
	r.selectIndexIn(r.visibleItems(), index, focus, scroll)
}

func (r *recentCapturesController) selectIndexIn(items []*recentCaptureItem, index int, focus, scroll bool) {
	if len(items) == 0 {
		r.selectedID = ""
		return
	}
	clamped := max(0, min(len(items)-1, index))
	r.selectedID = items[clamped].record.ID
	if focus {
		r.restoreFocus = true
	}
	if scroll {
		r.scrollSelected = true
	}
}

func (r *recentCapturesController) navigate(dx, dy, cols int) {
	items := r.visibleItems()
	if len(items) == 0 {
		return
	}
	if cols < 1 {
		cols = 1
	}
	cur := r.selectedIndexIn(items)
	next := cur
	if dx != 0 {
		next = max(0, min(len(items)-1, cur+dx))
	} else if dy < 0 {
		if cur >= cols {
			next = cur - cols
		}
	} else if dy > 0 {
		curRow := cur / cols
		lastRow := (len(items) - 1) / cols
		if curRow < lastRow {
			next = min(len(items)-1, cur+cols)
		}
	}
	r.selectIndexIn(items, next, true, true)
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
	sem := r.thumbSem
	select {
	case sem <- struct{}{}:
	default:
		// Completion invalidates the view. Retry only tiles still near the viewport.
		return
	}
	item.thumbLoading = true
	store := r.store
	rec := item.record
	go func() {
		rgba, err := store.LoadThumbnailRGBA(rec)
		var bmp *ui.Bitmap
		if err == nil && rgba != nil {
			bmp = ui.NewBitmap(rgba)
		}
		mygo.RunOnMain(func() {
			<-sem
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
	r.feedbackAt = now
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
	// The copy button resets before the longer lightbox toast expires.
	delay := duration
	if r.feedbackKind == recentActionCopy && !r.feedbackFailed && duration > previewCopyFeedback {
		delay = previewCopyFeedback
	}
	r.feedbackTimer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.quitting || r.feedbackTimerID != id {
				return
			}
			if delay < duration {
				now := a.currentLocalTime()
				if remaining := r.feedbackUntil.Sub(now); remaining > 0 {
					a.syncRecentLightboxState(now)
					a.scheduleRecentFeedbackReset(remaining)
					a.invalidateSettingsIfReady()
					return
				}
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
		loaded := err == nil && len(data) > 0
		if !loaded {
			log.Printf("recent captures: copy %s: %v", itemID, err)
		}
		copied := loaded && copyFn(data) == clipboardCopied
		feedbackNow := a.currentLocalTime()
		if copied {
			duration := previewCopyFeedback
			if r.viewingID == itemID {
				duration = dsDurToast
			}
			r.setFeedback(itemID, recentActionCopy, localized("Copied"), false, duration, feedbackNow)
			a.scheduleRecentFeedbackReset(duration)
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
	format := a.prefs.ScreenshotSaveFormat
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
			path, err = saveScreenshot(configured, format, capturedAt, parent, data)
		}
		if err != nil {
			log.Printf("recent captures: save %s: %v", itemID, err)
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
	a.deleteRecentItems([]*recentCaptureItem{item})
}

func (a *snipTick) canClearRecent() bool {
	r := &a.recent
	return len(r.items) > 0 && !r.confirmingClear && !r.loading && !a.capturing &&
		r.copyingID == "" && r.savingID == "" && r.viewingID == "" && r.loadingPreviewID == "" &&
		!slices.ContainsFunc(r.items, func(item *recentCaptureItem) bool { return item.deleting })
}

func (a *snipTick) confirmClearRecent() {
	if !a.canClearRecent() {
		return
	}
	r := &a.recent
	// A capture made while the sheet is open is outside the confirmed set.
	items := slices.Clone(r.items)
	opts := mygo.MessageOptions{
		Parent: a.settings, Type: mygo.MessageWarning,
		Message:       fmt.Sprintf(localized("Clear all %d recent screenshots?"), len(items)),
		Detail:        localized("This cannot be undone. Files saved elsewhere will be kept."),
		Buttons:       []string{localized("Cancel"), localized("Clear All")},
		DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}
	if r.confirmClearFn != nil {
		a.finishClearRecent(items, r.confirmClearFn(opts))
		return
	}
	r.confirmingClear = true
	go func() {
		result, err := mygo.Dialog.Message(opts)
		mygo.RunOnMain(func() {
			if a.quitting {
				return
			}
			r.confirmingClear = false
			if err != nil {
				log.Printf("recent captures: confirm clear: %v", err)
			}
			a.finishClearRecent(items, err == nil && result.Button == 1)
			a.invalidateSettingsIfReady()
		})
	}()
}

func (a *snipTick) finishClearRecent(items []*recentCaptureItem, confirmed bool) {
	r := &a.recent
	if !confirmed || a.reconcileRecentCaptures(a.currentLocalTime()) || !a.canClearRecent() {
		return
	}
	r.searchQuery = ""
	r.focusSearch = false
	r.resetSearchPosition()
	r.feedbackKind = recentActionNone
	a.deleteRecentItems(items)
}

// Single and bulk deletion share one worker per action and one UI update.
func (a *snipTick) deleteRecentItems(items []*recentCaptureItem) {
	r := &a.recent
	store := r.store
	type job struct {
		record recentCaptureRecord
		write  *recentCaptureWrite
	}
	jobs := make([]job, 0, len(items))
	for _, item := range items {
		item.deleting = true
		jobs = append(jobs, job{item.record, item.write})
	}
	r.deleteErr = ""
	removed := make(map[string]bool, len(items))
	failed := false
	deleteFiles := func() {
		for _, j := range jobs {
			record := j.record
			if j.write != nil {
				<-j.write.done
				record = j.write.record
			}
			ok := record.PNGPath == ""
			var err error
			if !ok {
				if store == nil {
					err = fmt.Errorf("recent captures storage unavailable")
				} else {
					ok, err = store.Delete(record)
				}
			}
			if err != nil {
				failed = true
				log.Printf("recent captures: delete %s: %v", j.record.ID, err)
			}
			if ok {
				removed[j.record.ID] = true
			}
		}
	}
	finish := func() {
		for _, item := range items {
			item.deleting = false
		}
		if a.quitting {
			return
		}
		if failed {
			r.deleteErr = localized("Couldn’t delete all screenshot files.")
		}
		if len(removed) > 0 {
			visibleIdx := recentIndexByID(r.visibleItems(), r.selectedID)
			// Context menu callbacks can run while the grid iterates the old slice.
			kept := make([]*recentCaptureItem, 0, len(r.items))
			for _, item := range r.items {
				if !removed[item.record.ID] {
					kept = append(kept, item)
				}
			}
			r.items = kept
			r.searchCache = recentSearchCache{}
			r.thumbLRU = slices.DeleteFunc(r.thumbLRU, func(id string) bool { return removed[id] })
			if removed[r.selectedID] {
				r.selectIndex(visibleIdx, true, true)
			}
			if r.loading {
				a.reloadRecentCaptures(a.currentLocalTime(), false)
			}
		}
		a.invalidateSettingsIfReady()
	}
	if a.settings == nil {
		deleteFiles()
		finish()
		return
	}
	r.writeWG.Add(1)
	go func() { deleteFiles(); r.writeWG.Done(); mygo.RunOnMain(finish) }()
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
	total := len(r.visibleItems())
	timeText := item.record.CapturedAt.Format("15:04")
	st := recentLightboxState{
		Title:     fmt.Sprintf(localized("Screenshot at %s"), timeText),
		Specs:     fmt.Sprintf("%d × %d · %d / %d", item.record.Width, item.record.Height, idx+1, total),
		IsLatest:  len(r.items) > 0 && item == r.items[0],
		CanPrev:   idx > 0,
		CanNext:   idx >= 0 && idx < total-1,
		CopyState: C.SNPRecentActionIdle,
		CopyLabel: localized("Copy Image"),
		SaveState: C.SNPRecentActionIdle,
		SaveLabel: localized("Save Screenshot"),
	}
	if now.IsZero() {
		now = time.Now()
	}
	activeFeedback := r.feedbackID == item.record.ID && r.feedbackKind != recentActionNone &&
		(r.feedbackUntil.IsZero() || now.Before(r.feedbackUntil))

	if r.copyingID == item.record.ID {
		st.CopyState = C.SNPRecentActionBusy
	} else if activeFeedback && r.feedbackKind == recentActionCopy {
		if r.feedbackFailed {
			st.CopyLabel = r.feedbackText
			st.CopyState = C.SNPRecentActionError
		} else if now.Before(r.feedbackAt.Add(previewCopyFeedback)) {
			st.CopyLabel = r.feedbackText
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
	items := r.visibleItems()
	idx := recentIndexByID(items, r.viewingID)
	if idx < 0 {
		a.hideRecentLightbox()
		return
	}
	state := a.buildRecentLightboxState(items[idx], idx, now)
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
		items := r.visibleItems()
		idx := recentIndexByID(items, itemID)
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
		defer a.invalidateScreenshotWindows()
		r.selectedID = itemID
		r.scrollSelected = true
		r.restoreFocus = false
		if !a.showNativeRecentLightbox(items[idx], idx, data, time.Now()) {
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
	items := r.visibleItems()
	if r.viewingID == "" || a.capturing || a.settingsPage != settingsRecent {
		return
	}
	cur := r.selectedIndexIn(items)
	if cur < 0 {
		a.hideRecentLightbox()
		return
	}
	var next int
	switch delta {
	case -2:
		next = 0
	case 2:
		next = len(items) - 1
	default:
		next = max(0, min(len(items)-1, cur+delta))
	}
	target := items[next]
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
		items := r.visibleItems()
		idx := recentIndexByID(items, targetID)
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
		if !a.showNativeRecentLightbox(items[idx], idx, data, fbNow) {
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
	a.invalidateScreenshotWindows()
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

func recentRetention(c *ui.Context, p dsPalette) {
	ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
		ui.Icon(c, iconRecentClock).Size(12, 12).TextColor(p.textTertiary).AccessHidden(true)
		ui.Text(c, localized("Cleared daily at midnight")).FontSize(11).TextColor(p.textTertiary).SingleLine()
	})
}

func (r *recentCapturesController) resetSearchPosition() {
	r.gridScroll.Y = 0
	r.restoreFocus = false
	r.scrollSelected = false
}

func (r *recentCapturesController) clearSearch() {
	r.searchQuery = ""
	r.resetSearchPosition()
	r.focusSearch = true
}

func (a *snipTick) recentHeader(c *ui.Context, p dsPalette, count, selected int, narrow bool) {
	r := &a.recent
	header := ui.Row(c).Padding(11, 16).AlignItems(ui.Center).Gap(10).Justify(ui.SpaceBetween)
	if narrow {
		header.Column().AlignItems(ui.Stretch).Padding(9, 12).Gap(7)
	}
	header.Shrink(0).Background(p.bgWindow).BorderWidth(0, 0, 1, 0).BorderColor(p.hairline).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).MinWidth(0).Children(func() {
			ui.Text(c, localized("Recent Captures")).FontSize(13.5).FontWeight(620).TextColor(p.textPrimary).SingleLine()
			if len(r.items) == 0 {
				return
			}
			if strings.TrimSpace(r.searchQuery) != "" {
				ui.Text(c, fmt.Sprintf(localized("Found %d / %d"), count, len(r.items))).Padding(2, 6).Radius(5).Background(p.accentSoft).FontSize(11).FontWeight(600).TextColor(p.accent).SingleLine()
			} else {
				ui.Text(c, fmt.Sprintf(localized("%d / %d"), selected+1, count)).FontSize(dsTypeMeta).FontFeatures("tnum").TextColor(p.textTertiary).SingleLine()
			}
			if narrow || count == 0 || r.feedbackKind != recentActionNone || r.savingID != "" {
				hint := localized("Cleared daily at midnight")
				ui.Row(c).Size(22, 22).Center().Label(hint).Tooltip(hint).Children(func() {
					ui.Icon(c, iconRecentClock).Size(14, 14).TextColor(p.textSecondary).AccessHidden(true)
				})
			}
		})
		if len(r.items) == 0 && r.searchQuery == "" {
			recentRetention(c, p)
			return
		}
		if r.viewingID == "" {
			c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() { r.focusSearch = true; r.restoreFocus = false })
			if r.searchQuery != "" {
				c.OnWindowShortcut(0, ui.KeyEscape, r.clearSearch)
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			r.recentSearchField(c, p, narrow)
			if len(r.items) == 0 {
				return
			}
			disabled := !a.canClearRecent()
			label := localized("Clear All")
			btn := dsGhostButton(c.Key("clearAll"), 28, 9).Label(label).Tooltip(localized("Clear All Recent Screenshots")).Disabled(disabled).Row().Gap(5).Radius(7).Background(p.surfaceControl).Border(1, p.borderControl)
			fg := p.textSecondary
			if disabled {
				btn.Opacity(.5)
			} else if btn.Hovered() || btn.Pressed() {
				fg = p.danger
				btn.Background(p.danger.Alpha(.08)).Border(1, p.danger.Alpha(.3))
			}
			btn.Children(func() {
				drawActionIcon(c, btn, line.Trash(), 13, fg)
				ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
			})
			if btn.Clicked() {
				a.confirmClearRecent()
			}
		})
	})
}

func (r *recentCapturesController) recentSearchField(c *ui.Context, p dsPalette, narrow bool) {
	box := ui.Row(c.Key("search")).Height(28).Radius(7).AlignItems(ui.Center).Shrink(0)
	focused := box.FocusWithin() || r.focusSearch
	if narrow {
		box.Grow(1).Shrink(1).MinWidth(0)
	} else {
		width := float32(248)
		if focused {
			width = 274
		}
		if !c.Preferences().ReduceMotion {
			width = box.Animate("width", width, 180*time.Millisecond)
		}
		box.Width(width)
	}
	box.Children(func() {
		label := localized("Search Screenshot Text")
		field := dsTextInput(c.Key("query"), &r.searchQuery, false, false).Fill().Height(28).Radius(7).Padding(0, 32, 0, 27).
			Label(label).Placeholder(label).OnChange(r.resetSearchPosition).FocusRing(false).Background(p.surfaceControl)
		if r.focusSearch {
			field.Focus(ui.FocusOptions{PreventScroll: true})
			r.focusSearch = false
		}
		color, border := p.textTertiary, p.borderControl
		if focused || r.searchQuery != "" {
			color = p.accent
			border = p.accent.Alpha(.5)
		}
		if focused {
			border = p.accent
			field.Shadow(0, 0, 0, 2.5, p.accentSoft)
		}
		field.Border(1, border)
		ui.Icon(c, iconRecentSearch).Absolute().Left(8).Top(7.5).Size(13, 13).TextColor(color).IgnoreInput(true).AccessHidden(true)
		if r.searchQuery != "" {
			clear := ui.ButtonBase(c.Key("clear")).Absolute().Right(5).Top(5).Size(18, 18).Center().Radius(9).Label(localized("Clear Search")).Tooltip(localized("Clear Search")).Background(p.surfaceMeta)
			clear.Children(func() { ui.Icon(c, iconClose).Size(9, 9).TextColor(p.textSecondary).AccessHidden(true) })
			if clear.Clicked() {
				r.clearSearch()
				field.Focus()
			}
		} else if !focused {
			ui.Text(c, "⌘F").Absolute().Right(6).Top(6).Height(16).Padding(1, 5).Radius(4).Background(p.surfaceMeta).FontSize(10).FontWeight(600).TextColor(p.textTertiary).IgnoreInput(true).AccessHidden(true)
		}
	})
}

func (r *recentCapturesController) noRecentMatches(c *ui.Context, p dsPalette) {
	pending := r.ocrRunning || r.nextOCR(r.activeDate, time.Now()) != nil
	title := localized("No Matching Screenshots")
	detail := fmt.Sprintf(localized("None of today’s %d screenshots contain “%s”."), len(r.items), strings.TrimSpace(r.searchQuery))
	ui.Column(c).Fill().Center().Gap(8).Padding(12).Background(p.surfaceRecessed).Children(func() {
		if pending {
			title = localized("Recognizing Text…")
			detail = localized("Results update as text recognition finishes.")
			ui.Spinner(c).Size(18, 18).TextColor(p.accent)
		} else {
			ui.Box(c).Size(44, 44).Radius(11).Center().Background(p.surfaceCard).Border(1, p.hairline).Children(func() { ui.Icon(c, iconRecentSearch).Size(22, 22).TextColor(p.textTertiary) })
		}
		ui.Text(c, title).Role(ui.RoleStatus).FontSize(14).FontWeight(600).TextColor(p.textPrimary)
		ui.Text(c, detail).MaxWidth(320).FontSize(12).TextColor(p.textSecondary).TextAlign(ui.Center).Wrap().MaxLines(2)
		dsCompactButton(c, localized("Clear Search")).OnClick(r.clearSearch)
	})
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

	items := r.visibleItems()
	selectedIdx := r.selectedIndexIn(items)

	// Let the search field keep text editing and navigation keys while it has focus.
	if len(items) > 0 && r.viewingID == "" && !c.FocusTakesText() {
		c.OnWindowShortcut(0, ui.KeyLeft, func() { r.navigate(-1, 0, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyRight, func() { r.navigate(1, 0, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyUp, func() { r.navigate(0, -1, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyDown, func() { r.navigate(0, 1, r.lastCols) })
		c.OnWindowShortcut(0, ui.KeyHome, func() { r.selectIndex(0, true, true) })
		c.OnWindowShortcut(0, ui.KeyEnd, func() { r.selectIndex(len(items)-1, true, true) })
		c.OnWindowShortcut(0, ui.KeySpace, func() {
			if item := r.selectedItem(); item != nil {
				a.openRecentLargePreview(item)
			}
		})
		c.OnWindowShortcut(ui.Cmd, ui.KeyC, func() {
			if item := r.selectedItem(); item != nil {
				a.copyRecentCapture(item, c.Now())
			}
		})
		c.OnWindowShortcut(ui.Cmd, ui.KeyS, func() {
			if item := r.selectedItem(); item != nil {
				a.saveRecentCapture(item, c.Now())
			}
		})
	}

	ui.Column(c).Fill().Children(func() {
		winW, _ := c.Size()
		a.recentHeader(c, p, len(items), selectedIdx, winW < 720)
		if r.deleteErr != "" {
			ui.Text(c, r.deleteErr).Role(ui.RoleStatus).FontSize(dsTypeCaption).TextColor(p.danger).Wrap()
		}

		ui.Column(c).Grow(1).MinHeight(0).Clip().Children(func() {
			switch {
			case r.loading && len(r.items) == 0:
				a.recentLoadingState(c, p)
			case r.loadErr != "" && len(r.items) == 0:
				a.recentErrorState(c, p)
			case len(r.items) == 0:
				a.recentEmptyState(c, p)
			case len(items) == 0:
				r.noRecentMatches(c, p)
			default:
				a.recentGridViewport(c, p, items, selectedIdx)
				if selectedIdx >= 0 {
					selected := items[selectedIdx]
					a.recentSelectionFooter(c, p, selected, selected == r.items[0], now)
				}
			}
		})
	})
}

func (a *snipTick) recentGridViewport(c *ui.Context, p dsPalette, items []*recentCaptureItem, selectedIdx int) {
	r := &a.recent
	width, _ := c.Size()
	cols := 3
	gap, padX, padY := float32(10), float32(14), float32(12)
	if width < 720 {
		cols = 2
		gap = 8
	}
	if width < 620 {
		padX, padY = 10, 9
	}
	if width >= 940 {
		cols = 4
	}
	r.lastCols = cols
	tileW := (width - settingsSidebarWidth - 2*padX - gap*float32(cols-1)) / float32(cols)
	thumbStageH := float32(math.Round(float64((tileW - 2*recentTileBorderWidth) * 10 / 16)))
	stageBg := ui.Hex("#f0f1f5")
	if p.dark {
		stageBg = ui.Hex("#1e1f25")
	}
	scroll := ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&r.gridScroll).Background(stageBg)
	scroll.Children(func() {
		ui.Grid(c).Columns(cols).Gap(gap).Padding(padY, padX).
			Role(ui.RoleListBox).Label(localized("Recent Captures")).Children(func() {
			for i, item := range items {
				a.recentGridTile(c, p, item, i, len(items), i == selectedIdx, tileW, thumbStageH, cols)
			}
		})
	})
}

func (a *snipTick) recentGridTile(c *ui.Context, p dsPalette, item *recentCaptureItem, index, total int, selected bool, tileW, thumbStageH float32, cols int) {
	r := &a.recent

	timeText := item.record.CapturedAt.Format("15:04")
	isLatest := item == r.items[0]
	accessLabel := fmt.Sprintf("%s, %d × %d px", timeText, item.record.Width, item.record.Height)
	if isLatest {
		accessLabel += ", " + localized("Latest")
	}

	card := ui.ButtonBase(c.Key(item.record.ID)).
		Role(ui.RoleOption).Label(accessLabel).AccessSelected(selected).
		Column().FillWidth().Radius(9).Clip().
		Background(p.surfaceCard).Cursor(ui.CursorPointer)

	if card.InViewMargin(thumbStageH+recentTileFootHeight+12, 0) {
		if item.bitmap == nil {
			a.ensureRecentThumbnail(item)
		} else {
			r.touchThumbLRU(item.record.ID)
		}
	}
	if !a.prefs.DisableImageFileDrag && !item.deleting && item.bitmap != nil {
		a.enableImageDrag(card, func() *previewItem { return a.recentDragItem(item) })
	}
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
	card.OnShortcut(0, ui.KeyEnd, func() { r.selectIndex(total-1, true, true) })
	card.OnShortcut(0, ui.KeySpace, func() { a.openRecentLargePreview(item) })
	card.OnShortcut(0, ui.KeyEnter, func() { a.openRecentLargePreview(item) })
	dsContextMenu(c, card, func(menu *ui.Menu) {
		previewChosen := dsContextMenuItem(menu, localized("Open Large Screenshot Preview"), iconRecentExpand, p.textSecondary).
			Disabled(item.deleting || r.loadingPreviewID != "" || a.capturing).Chosen()
		translateChosen := dsContextMenuItem(menu, localized("Translate Text…"), iconRecentTranslate, p.textSecondary).
			Disabled(item.deleting || r.loadingPreviewID != "" || a.capturing).Chosen()
		copyChosen := dsContextMenuItem(menu, localized("Copy Image"), iconCopy, p.textSecondary).
			Shortcut(ui.Cmd, ui.KeyC).Disabled(item.deleting || r.copyingID != "").Chosen()
		saveChosen := dsContextMenuItem(menu, localized("Save Screenshot"), iconSave, p.textSecondary).
			Shortcut(ui.Cmd, ui.KeyS).Disabled(item.deleting || r.savingID != "" || a.capturing).Chosen()
		menu.Separator()
		deleteChosen := dsContextMenuItem(menu, localized("Delete"), iconClose, p.danger).Danger().
			Disabled(item.deleting || r.copyingID == item.record.ID || r.savingID == item.record.ID ||
				r.loadingPreviewID == item.record.ID).Chosen()
		if deleteChosen {
			a.deleteRecentCapture(item)
			return
		}
		if !previewChosen && !translateChosen && !copyChosen && !saveChosen {
			return
		}
		currentIndex := recentIndexByID(r.visibleItems(), item.record.ID)
		if currentIndex < 0 {
			return
		}
		r.selectIndex(currentIndex, true, true)
		now := a.currentLocalTime()
		if previewChosen {
			a.openRecentLargePreview(item)
		} else if translateChosen {
			a.translateRecentCapture(item)
		} else if copyChosen {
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
	hovered := card.Hovered()
	showZoom := selected || hovered
	reduceMotion := c.Preferences().ReduceMotion
	var hover, reveal float32
	if hovered {
		hover = 1
	}
	if showZoom {
		reveal = 1
	}
	if !reduceMotion {
		hover = card.Animate("hover", hover, dsDurBase)
		reveal = card.Animate("zoomReveal", reveal, dsDurFast)
	}
	if selected {
		borderColor = p.accent
		card.Shadow(0, 0, 0, 2.5+hover*0.5, p.accentSoft)
	} else {
		borderColor = borderColor.Mix(p.accent.Alpha(0.48), hover)
		card.Shadow(0, 1+2*hover, 2+8*hover, 0, p.shadowContact)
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
			pinned := a.recentPin(item.record.ID) != nil
			if showZoom || reveal > 0 || pinned {
				label, icon, bg, ink := localized("Pin Screenshot Preview"), iconPin, p.surfaceControl, p.textPrimary
				if pinned {
					label, icon, bg, ink = localized("Unpin Screenshot Preview"), iconPinFilled, c.Theme().Accent, c.Theme().AccentText
				}
				pin := ui.ButtonBase(c.Key("pin")).Absolute().Top(6).Left(6).Size(24, 24).Radius(12).Center().Label(label).Tooltip(label).Disabled(item.pinning || item.deleting).Shadow(0, 1, 3, 0, p.shadowContact)
				if !pinned {
					pin.Opacity(reveal).IgnoreInput(!showZoom)
				}
				pin.Background(bg).Border(1, p.hairline).Children(func() { ui.Icon(c, icon).Size(13, 13).TextColor(ink) })
				if pin.Clicked() {
					a.settings.Update(func() { a.pinRecent(item) })
				}
			}
			if showZoom || reveal > 0 {
				label := localized("Open Large Screenshot Preview")
				zoom := ui.ButtonBase(c.Key("zoom")).Absolute().Top(6).Right(6).Size(24, 24).
					Radius(6).Center().Shadow(0, 1, 3, 0, p.shadowContact).
					Label(label).Tooltip(label + " (Space)").Opacity(reveal).
					IgnoreInput(!showZoom).AccessHidden(!showZoom)
				bg, stroke, ink := p.surfaceControl, p.hairline, p.textPrimary
				scale := float32(1)
				if zoom.Hovered() {
					bg, stroke, ink = p.surfaceControlHover, p.accent.Alpha(0.48), p.accent
					scale = 1.06
				}
				if zoom.Pressed() {
					bg, scale = p.surfaceControlPressed, 0.94
				}
				if !reduceMotion {
					scale = zoom.Animate("scale", scale, dsDurMicro) * (0.94 + 0.06*reveal)
					zoom.Scale(scale, scale).Transition(dsColorTransition(dsDurMicro))
				}
				zoom.Background(bg).Border(1, stroke).Children(func() {
					ui.Icon(c, iconRecentExpand).Size(12, 12).TextColor(ink).AccessHidden(true)
				})
				if zoom.Clicked() {
					r.selectIndex(index, false, true)
					a.openRecentLargePreview(item)
				}
			}
		})
		if index < len(r.searchCache.snippets) {
			recentMatchRibbon(c, p, r.searchCache.snippets[index], tileW)
		}
		ui.Row(c).FillWidth().Height(recentTileFootHeight).Shrink(0).Padding(0, 8).Gap(6).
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
			} else if hover > 0 {
				ui.Text(c, fmt.Sprintf("%d×%d", item.record.Width, item.record.Height)).
					Font(dsFontMono).FontSize(10).TextColor(p.textTertiary).Opacity(hover).SingleLine().AccessHidden(true)

			}
		})
	})
}

func recentMatchRibbon(c *ui.Context, p dsPalette, snippet recentSnippet, width float32) {
	runes, start, length := snippet.context, snippet.start, snippet.length
	padding := max(0, min(12, (int(width/11)-length-3)/2))
	left := max(0, start-padding)
	before := string(runes[left:start])
	after := string(runes[start+length:])
	if (snippet.clippedLeft || left > 0) && padding > 0 {
		before = "…" + before
	}
	if snippet.clippedRight {
		after += "…"
	}
	ui.Row(c).FillWidth().Height(23).Padding(0, 8).AlignItems(ui.Center).Clip().Background(p.surfaceRecessed).BorderWidth(0, 0, 1, 0).BorderColor(p.hairline).Children(func() {
		ui.RichText(c,
			ui.Span{Text: before},
			ui.Span{Text: string(runes[start : start+length]), Color: p.accent, Weight: 600, Background: p.accentSoft, Radius: 3, PaddingX: 2},
			ui.Span{Text: after},
		).FontSize(11).TextColor(p.textSecondary).MinWidth(0).SingleLine()
	})
}

func recentFooterButton(c *ui.Context, p dsPalette, icon *line.Icon, label, tip string, compact, disabled bool, copiedAt time.Time) ui.Element {
	btn := dsGhostButton(c, 26, 9).Label(label).Tooltip(tip).Disabled(disabled).Row().Gap(5).AlignItems(ui.Center)
	if compact {
		btn.Width(28).Padding(0)
	}
	btn.Radius(0)
	btn.Children(func() {
		if !copiedAt.IsZero() {
			check := ui.Icon(c, iconCheck).Size(13, 13).TextColor(p.success).AccessHidden(true)
			dsCopyCheck(c, check, copiedAt, p.success)
		} else {
			glyph := drawActionIcon(c, btn, icon, 13, p.textPrimary)
			dsPressedIcon(btn, glyph)
		}
		if !compact {
			ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(p.textPrimary).SingleLine()
		}
	})
	return btn
}

func (a *snipTick) recentSelectionFooter(c *ui.Context, p dsPalette, item *recentCaptureItem, isLatest bool, now time.Time) {
	r := &a.recent
	timeText := item.record.CapturedAt.Format("15:04")
	relText := recentRelativeTimeLabel(item.record.CapturedAt, now)
	specsText := fmt.Sprintf("%d × %d · %s", item.record.Width, item.record.Height, formatByteSize(item.record.PNGSize))

	width, _ := c.Size()
	compact := width < 620
	feedback, feedbackColor := "", p.textSecondary
	if r.savingID == item.record.ID {
		feedback = localized("Saving…")
	} else if r.feedbackID == item.record.ID && r.feedbackKind != recentActionNone {
		feedback, feedbackColor = r.feedbackText, p.success
		if r.feedbackFailed {
			feedbackColor = p.danger
		}
	}

	ui.Row(c).Shrink(0).MinHeight(recentFooterMinHeight).Padding(7, 14).Gap(7).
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
			if width < 720 && feedback != "" {
				ui.Text(c, feedback).FontSize(dsTypeCaption).TextColor(feedbackColor).SingleLine()
				return
			}
			ui.Text(c, specsText).Font(dsFontMono).FontSize(10.5).FontFeatures("tnum").
				TextColor(p.textTertiary).SingleLine()
		})

		if width >= 720 {
			if feedback != "" {
				ui.Text(c, feedback).FontSize(dsTypeCaption).TextColor(feedbackColor).SingleLine()
			} else {
				recentRetention(c, p)
			}
		}
		busy := item.deleting || a.capturing
		var copiedAt time.Time
		if r.feedbackID == item.record.ID && r.feedbackKind == recentActionCopy && !r.feedbackFailed && r.copyingID == "" && now.Before(r.feedbackAt.Add(previewCopyFeedback)) {
			copiedAt = r.feedbackAt
		}
		ui.Row(c).Shrink(0).Height(26).Radius(6).Clip().AlignItems(ui.Center).
			Background(p.surfaceControl).Border(1, p.borderControl).Shadow(0, 1, 2, 0, p.shadowContact).Children(func() {
			if recentFooterButton(c.Key("preview"), p, line.Maximize(), localized("Preview"), localized("Open Large Screenshot Preview")+" (Space)", compact, busy || r.loadingPreviewID != "", time.Time{}).Clicked() {
				a.openRecentLargePreview(item)
			}
			ui.Box(c).Width(1).Height(16).Shrink(0).Background(p.borderControl)
			if recentFooterButton(c.Key("copy"), p, line.Copy(), localized("Copy"), localized("Copy Image")+" (⌘C)", compact, busy || r.copyingID != "", copiedAt).Clicked() {
				a.copyRecentCapture(item, c.Now())
			}
			ui.Box(c).Width(1).Height(16).Shrink(0).Background(p.borderControl)
			if recentFooterButton(c.Key("save"), p, line.Download(), localized("Save"), localized("Save Screenshot")+" (⌘S)", compact, busy || r.savingID != "", time.Time{}).Clicked() {
				a.saveRecentCapture(item, c.Now())
			}
		})

	})
}

func (a *snipTick) recentLoadingState(c *ui.Context, p dsPalette) {
	ui.Column(c).Fill().Center().Padding(24).Gap(8).Background(p.surfaceRecessed).Children(func() {
		ui.Spinner(c).Size(18, 18).TextColor(p.accent)
		ui.Text(c, localized("Loading screenshots…")).FontSize(dsTypeLabel).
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
		ui.Text(c, localized("No Screenshots Yet")).FontSize(14).FontWeight(600).TextColor(p.textPrimary)
		ui.Text(c, fmt.Sprintf(
			localized("Press %s to take a screenshot."),
			a.prefs.selectedShortcut().displayLabel(),
		)).MaxWidth(320).TextAlign(ui.Center).FontSize(12).TextColor(p.textSecondary).Wrap()
	})
}
