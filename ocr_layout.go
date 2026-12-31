//go:build windows || (darwin && !ios && !sniptick_release)

package main

import (
	"image"
	"math"
	"sniptick/internal/winocr"
	"strings"
	"unicode/utf16"
)

// Candidate boxes use the same normalized coordinates and sensitive-field
// rules as Vision on macOS. Models identify text, never make policy decisions.
func windowsRedactions(lines []winocr.Line, frame image.Rectangle) []redactionCandidate {
	var out []redactionCandidate
	add := func(r image.Rectangle) {
		r = r.Intersect(frame).Sub(frame.Min)
		if r.Empty() {
			return
		}
		w, h := float64(frame.Dx()), float64(frame.Dy())
		out = append(out, redactionCandidate{Bounds: normalizedRect{Left: float64(r.Min.X) / w, Right: float64(r.Max.X) / w, Top: float64(r.Min.Y) / h, Bottom: float64(r.Max.Y) / h}, Origin: redactionOriginLocal})
	}
	for i, l := range lines {
		box := l.Box
		for _, span := range findSensitiveTextSpans(l.Text) {
			// The recognizer exposes character centers. Round outward at both
			// ends, allowing for the first and last strokes and UTF-16 surrogates.
			area := box
			units, start, end := 0, -1, -1
			for n, v := range []rune(l.Text) {
				if units == span.UTF16Start {
					start = n
				}
				units += utf16.RuneLen(v)
				if units == span.UTF16Start+span.UTF16Len {
					end = n + 1
					break
				}
			}
			if start >= 0 && end > start && end <= len(l.Centers) {
				pad := max(2, box.Dy()/5)
				if start > 0 {
					area.Min.X = max(box.Min.X, int(math.Floor(float64(l.Centers[start]+l.Centers[start-1])/2))-pad)
				}
				if end < len(l.Centers) {
					area.Max.X = min(box.Max.X, int(math.Ceil(float64(l.Centers[end-1]+l.Centers[end])/2))+pad)
				}
			}
			add(area.Inset(-1))
		}
		kind := sensitiveFieldKind(l.Text)
		if kind == redactionFieldUnknown {
			continue
		}
		// A form label and its value frequently arrive as two independent runs.
		for _, candidate := range lines[i+1 : min(i+7, len(lines))] {
			b := candidate.Box
			sameRow := min(box.Max.Y, b.Max.Y)-max(box.Min.Y, b.Min.Y) >= min(box.Dy(), b.Dy())/2 && b.Min.X >= box.Max.X-4
			below := b.Min.Y >= box.Max.Y-4 && b.Min.Y <= box.Max.Y+box.Dy()*2 && math.Abs(float64(b.Min.X-box.Min.X)) < float64(box.Dy()*2)
			if !sameRow && !below {
				continue
			}
			if sensitiveFieldKind(candidate.Text) != redactionFieldUnknown {
				break
			}
			if isSensitiveFieldValue(kind, strings.TrimSpace(candidate.Text)) {
				add(b.Inset(-1))
			}
			break
		}
	}
	return filterAndSplitCandidates(out, nil, nil, false)
}
