//go:build (darwin && !ios) || windows

package main

import (
	"log"
	"strings"
	"time"
)

// Main-thread, per request. Frame timestamps describe view construction,
// not the compositor's presentation time. Never record translated content.
type translationTiming struct {
	ocr                                      time.Duration // Worker writes before dispatching completion to main.
	start, window, source, first, done, full time.Time
	protocol                                 aiProtocol
	reported                                 bool
}

func (m *translationTiming) frame(now time.Time, visible string, complete bool, success bool) {
	if m.reported {
		return
	}
	if m.window.IsZero() {
		m.window = now
	}
	if m.first.IsZero() && strings.TrimSpace(visible) != "" {
		m.first = now
	}
	if !complete {
		return
	}
	if success && !m.first.IsZero() {
		m.full = now
	}
	m.reported = true
	log.Printf("translation timing: protocol=%s window=%s ocr=%s source_ready=%s first=%s done=%s full=%s success=%t", m.protocol, elapsedSince(m.start, m.window), m.ocr.Round(time.Millisecond), elapsedSince(m.start, m.source), elapsedSince(m.start, m.first), elapsedSince(m.start, m.done), elapsedSince(m.start, m.full), success)
}
