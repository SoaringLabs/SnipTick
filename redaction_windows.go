package main

import (
	"context"
	"errors"
	"image"
	"math"

	"github.com/egoist/mygo"
	"sniptick/internal/capture"
	"sniptick/internal/markup"
)

var activeRedactionCoordinator redactionCoordinator
var nextWindowsScan uint64

func cancelAllRedactionScans() { activeRedactionCoordinator.cancel(0) }
func (s *windowsCapture) cancelScan() {
	if s.scanID != 0 {
		activeRedactionCoordinator.cancel(s.scanID)
		s.scanID = 0
	}
}
func (s *windowsCapture) scan(screen *captureScreen) {
	s.cancelScan()
	e := screen.editor
	region := e.Region
	if region.Empty() {
		return
	}
	source := e.Source.SubImage(region).(*image.RGBA)
	nextWindowsScan++
	id := nextWindowsScan
	s.scanID = id
	local := func(ctx context.Context) ([]redactionCandidate, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := capture.Encode(source)
		if err != nil {
			return nil, err
		}
		result := localOCR.request(ctx, ocrRedact, data)
		if !result.OK {
			return nil, errors.New("offline recognition unavailable")
		}
		return result.Regions, nil
	}
	var cloud func(context.Context) ([]redactionCandidate, error)
	if app.prefs.AIRedaction {
		if analyzer, ok := app.currentAIAnalyzer(); ok {
			frozen := e.Freeze()
			cloud = func(ctx context.Context) ([]redactionCandidate, error) {
				defer analyzer.release()
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				img := frozen.DetectionImage(1600)
				if img == nil {
					return nil, errors.New("empty redaction selection")
				}
				data, err := capture.Encode(img)
				if err != nil {
					return nil, err
				}
				if err = ctx.Err(); err != nil {
					return nil, err
				}
				detected, err := analyzer.detect(ctx, data)
				if err != nil {
					return nil, err
				}
				var out []redactionCandidate
				for _, r := range detected.Regions {
					if bounds, ok := normalizedRectFromAIBox(r.Box); ok {
						out = append(out, redactionCandidate{Bounds: bounds, Origin: redactionOriginCloud, Label: r.Label})
					}
				}
				return out, nil
			}
		}
	}
	remaining := 1
	if cloud != nil {
		remaining++
	}
	// Track already offered areas, even if deleted while another source was
	// running. A later cloud response must not restore a dismissed mask.
	var offered []normalizedRect
	var notice string
	activeRedactionCoordinator.start(id, local, cloud, func(res redactionSourceResult) {
		mygo.RunOnMain(func() {
			if !s.live(screen) || s.scanID != id || screen.editor != e || !e.AcceptsScan(region) {
				return
			}
			remaining--
			if res.Err != nil {
				if res.Source == redactionScanSourceCloud {
					notice = localized("Cloud unavailable")
				} else {
					notice = localized("Local recognition unavailable. Check masks manually.")
				}
			}
			var existing []redactionCandidate
			for _, m := range e.Marks {
				if m.Tool != markup.Redact {
					continue
				}
				b := m.Bounds().Intersect(region).Sub(region.Min)
				if b.Empty() {
					continue
				}
				w, h := float64(region.Dx()), float64(region.Dy())
				existing = append(existing, redactionCandidate{Origin: redactionOriginManual, Bounds: normalizedRect{Left: float64(b.Min.X) / w, Top: float64(b.Min.Y) / h, Right: float64(b.Max.X) / w, Bottom: float64(b.Max.Y) / h}})
			}
			filtered := filterAndSplitCandidates(res.Regions, existing, offered, false)
			var boxes []image.Rectangle
			for _, r := range filtered {
				b := r.Bounds
				offered = append(offered, b)
				w, h := float64(region.Dx()), float64(region.Dy())
				px := image.Rect(int(math.Floor(b.Left*w)), int(math.Floor(b.Top*h)), int(math.Ceil(b.Right*w)), int(math.Ceil(b.Bottom*h)))
				boxes = append(boxes, px.Add(region.Min).Intersect(region))
			}
			if remaining > 0 {
				e.ScanBatch(boxes, "", false)
			} else {
				e.ScanComplete(boxes, notice)
				s.cancelScan()
			}
			screen.window.Invalidate()
		})
	})
}
