//go:build (darwin && !ios) || windows

package main

import (
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	recentOCRIdleDelay   = 300 * time.Millisecond
	recentOCRMaxAttempts = 3
)

func (a *snipTick) finishCapture() {
	a.capturing = false
	a.setDeviceSyncCapturing(false)
	a.capturePins(false)
	a.recent.ocrReadyAt = time.Now().Add(recentOCRIdleDelay)
	a.scheduleRecentOCR()
}

func (r *recentCapturesController) stopOCRTimer() {
	if r.ocrTimer != nil {
		r.ocrTimer.Stop()
		r.ocrTimer = nil
		r.ocrTimerID++
	}
}

// Prefer ready captures over delayed retries, oldest first within the ready set.
func (r *recentCapturesController) nextOCR(today string, now time.Time) *recentCaptureItem {
	var waiting *recentCaptureItem
	for _, item := range slices.Backward(r.items) {
		if item.ocrAttempts >= recentOCRMaxAttempts || item.deleting || item.record.OCRText != nil ||
			item.record.PNGPath == "" || item.record.LocalDate != today {
			continue
		}
		if !item.ocrRetryAt.After(now) {
			return item
		}
		if waiting == nil || item.ocrRetryAt.Before(waiting.ocrRetryAt) {
			waiting = item
		}
	}
	return waiting
}

func (r *recentCapturesController) finishOCR(item *recentCaptureItem, text string, err error, now time.Time) {
	item.ocrAttempts++
	if err == nil {
		item.record.OCRText = &text
		r.searchCache = recentSearchCache{}
		item.ocrRetryAt = time.Time{}
		return
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, errRecentCaptureExpired) {
		item.ocrAttempts = recentOCRMaxAttempts
		return
	}
	if item.ocrAttempts < recentOCRMaxAttempts {
		item.ocrRetryAt = now.Add(time.Second << (item.ocrAttempts - 1))
	}
}

func (a *snipTick) scheduleRecentOCR() {
	r := &a.recent
	if a.capturing || a.quitting || r.store == nil || r.ocrRunning {
		return
	}
	// A newly saved capture can be ready earlier than a scheduled retry.
	r.stopOCRTimer()
	item := r.nextOCR(localDateKey(a.currentLocalTime()), time.Now())
	if item == nil {
		return
	}
	readyAt := r.ocrReadyAt
	if item.ocrRetryAt.After(readyAt) {
		readyAt = item.ocrRetryAt
	}
	if delay := time.Until(readyAt); delay > 0 {
		timerID := r.ocrTimerID
		r.ocrTimer = time.AfterFunc(delay, func() {
			mygo.RunOnMain(func() {
				if r.ocrTimerID == timerID {
					r.ocrTimer = nil
					a.scheduleRecentOCR()
				}
			})
		})
		return
	}

	r.ocrRunning = true
	if item.ocr == nil {
		item.ocr = &captureOCR{}
	}
	store, record, shared := r.store, item.record, item.ocr
	go func() {
		text, ok := shared.read(func() (string, bool) { return recognizeRecentScreenshotText(record.PNGPath) })
		var err error
		if !ok {
			err = errors.New("text recognition failed")
		} else {
			err = store.WriteOCRText(record, text, a.currentLocalTime())
			if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errRecentCaptureExpired) {
				log.Printf("recent captures: write OCR %s: %v", record.ID, err)
			}
		}
		mygo.RunOnMain(func() {
			r.ocrRunning = false
			if a.quitting {
				return
			}
			searching := strings.TrimSpace(r.searchQuery) != ""
			if idx := r.indexByID(record.ID); idx >= 0 && r.items[idx] == item &&
				record.LocalDate == localDateKey(a.currentLocalTime()) {
				r.finishOCR(item, text, err, time.Now())
				if err == nil && r.viewingID != "" && searching {
					a.syncRecentLightboxState(time.Now())
				}
			}
			a.scheduleRecentOCR()
			if searching {
				a.invalidateSettingsIfReady()
			}
		})
	}()
}

// Only the preview and history entry for this exact capture share recognition.
// Keep the result, never the image, and let a failed request be retried.
type captureOCR struct {
	mu   sync.Mutex
	text *string
}

func (c *captureOCR) read(recognize func() (string, bool)) (string, bool) {
	if c == nil {
		return recognize()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.text != nil {
		return *c.text, true
	}
	text, ok := recognize()
	if ok {
		c.text = &text
	}
	return text, ok
}
