//go:build (darwin && !ios) || windows

package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
)

const (
	translationFade    = 150 * time.Millisecond
	translationCatchUp = 90 * time.Millisecond
)

// Byte offsets into the received text. Only the unrevealed tail is segmented
// again when a chunk arrives. A frame can reveal several graphemes at once.
type translationStream struct {
	received, shown               int
	pending                       []int
	last, deadline                time.Time
	credit                        float64
	fades                         []translationFadeRun
	measuredBytes                 int
	measuredHeight, measuredWidth float32
}

type translationFadeRun struct {
	start, end int
	at         time.Time
}

// A provider can correct its draft at completion. Keep the animation only
// when all text already on screen is still a prefix of the final answer.
func (t *translationController) finishStream(final string) {
	if t.stream == nil {
		return
	}
	if !strings.HasPrefix(final, t.visibleTranslation()) {
		t.stream = nil
	} else if final != t.result.Translation {
		t.stream.received = -1
	}
}

func (s *translationStream) advance(text string, now time.Time, done bool) bool {
	wake := len(text) != s.received && len(s.pending) == 0 && len(s.fades) == 0
	if len(text) != s.received {
		if len(s.pending) == 0 {
			s.last = now
		}
		s.received = len(text)
		s.pending = s.pending[:0]
		var splitter segmenter.Segmenter
		if splitter.InitWithString(text[s.shown:]) != nil {
			s.shown = len(text)
			s.fades = nil
			return false
		}
		it := splitter.GraphemeIterator()
		for it.Next() {
			g := it.Grapheme()
			s.pending = append(s.pending, s.shown+g.OffsetInBytes+g.LengthInBytes)
		}
	}
	for len(s.fades) > 0 && now.Sub(s.fades[0].at) >= translationFade {
		s.fades = s.fades[1:]
	}
	n := len(s.pending)
	if n > 0 {
		// Never accumulate a burst of credit while waiting for the network.
		elapsed := max(0, now.Sub(s.last).Seconds())
		rate := max(14.0, float64(n)/0.135)
		if done {
			if s.deadline.IsZero() {
				s.deadline = now.Add(translationCatchUp)
			}
			if !now.Before(s.deadline) {
				s.credit = float64(n)
			} else {
				rate = max(rate, float64(n)/s.deadline.Sub(s.last).Seconds())
			}
		}
		s.credit += elapsed * rate
		count := min(n, int(s.credit))
		s.credit -= float64(count)
		if wake {
			count = max(1, count)
		}
		// Avoid replaying a large backlog after a pause or a backgrounded window.
		count = max(count, n-40)
		if count > 0 {
			start := s.shown
			s.shown = s.pending[count-1]
			s.pending = s.pending[count:]
			if start != 0 || count > 1 {
				s.fades = append(s.fades, translationFadeRun{start, s.shown, now})
			}
		}
	}
	s.last = now
	if len(s.pending) == 0 {
		s.credit = 0
	}
	return len(s.pending) > 0 || len(s.fades) > 0
}

func (t *translationController) visibleTranslation() string {
	if t.stream != nil {
		return t.result.Translation[:t.stream.shown]
	}
	return t.result.Translation
}

// At a fixed width, opacity-only frames
// cannot change wrapping, so reuse the preceding measurement.
func (t *translationController) translationTextHeight(width float32) float32 {
	text := t.visibleTranslation()
	s := t.stream
	if s != nil && s.measuredBytes == len(text) && s.measuredWidth == width && s.measuredHeight > 0 {
		return s.measuredHeight
	}
	_, height := ui.ShapeText(text, ui.Font{Size: translationBodyFontSize, LineHeight: translationBodyLineHeight}, width).Size()
	if s != nil {
		s.measuredBytes = len(text)
		s.measuredWidth, s.measuredHeight = width, height
	}
	return height
}

func (t *translationController) translationText(c *ui.Context, color ui.Color) ui.Element {
	return t.translationTextFrom(c, color, 0)
}

func (t *translationController) translationTextFrom(c *ui.Context, color ui.Color, offset int) ui.Element {
	text := t.visibleTranslation()
	if t.stream == nil || len(t.stream.fades) == 0 {
		return ui.Text(c, text[offset:])
	}
	fades := t.stream.fades
	spans := make([]ui.Span, 0, len(fades)+1)
	if fades[0].start > offset {
		spans = append(spans, ui.Span{Text: text[offset:fades[0].start]})
	}
	for _, run := range fades {
		if run.end <= offset {
			continue
		}
		progress := min(1, max(0, float32(c.Now().Sub(run.at))/float32(translationFade)))
		alpha := 1 - 0.8*(1-progress)*(1-progress)
		spans = append(spans, ui.Span{Text: text[max(offset, run.start):run.end], Color: color.Alpha(alpha)})
	}
	return ui.RichText(c, spans...)
}
