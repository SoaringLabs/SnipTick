//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import "testing"

func TestTranslationCardOffset(t *testing.T) {
	visible := translationRect{0, 0, 1440, 900}
	first := translationRect{120, 500, 384, 156}
	second := offsetTranslationCard(first, visible, []translationRect{first})
	third := offsetTranslationCard(first, visible, []translationRect{first, second})
	if first == second || second == third || first == third {
		t.Fatal("repeated translation hid a pinned header")
	}
}

func TestTranslationRepeatedLongCardsAtDock(t *testing.T) {
	screen := translationRect{-1440, -220, 1440, 900}
	start := translationRect{-524, -208, 512, 256}
	var pins []translationRect
	for i := 0; i < 4; i++ {
		next := offsetTranslationCard(start, screen, pins)
		grown := resizeTranslationCardFrame(next, screen, next.W, translationMaxCardHeight)
		if grown.X < screen.X+translationScreenMargin || grown.maxX() > screen.maxX()-translationScreenMargin || grown.Y < screen.Y+translationScreenMargin || grown.maxY() > screen.maxY()-translationScreenMargin {
			t.Fatalf("offscreen: %+v", grown)
		}
		for _, pin := range pins {
			if grown == pin {
				t.Fatalf("expanded card covered pin: %+v", pin)
			}
		}
		pins = append(pins, grown)
	}
}

func TestTranslationStackedDisplaysAndNarrowScreen(t *testing.T) {
	screen := translationRect{0, 900, 536, 860}
	start := translationRect{12, 912, 512, 256}
	below := translationRect{12, 200, 512, 440}
	if got := offsetTranslationCard(start, screen, []translationRect{below}); got != start {
		t.Fatalf("pin on another display displaced card: %+v", got)
	}
	next := offsetTranslationCard(start, screen, []translationRect{start})
	if next.maxY() < start.Y+translationMaxCardHeight+translationHeaderHeight || next.maxY() > screen.maxY()-translationScreenMargin {
		t.Fatalf("no horizontal space, expected distinct header after growth: %+v", next)
	}
}

// Expanding the source pane can take a card all the way to the upper
// screen margin. New translations start collapsed even if Compare is on.
func TestTranslationCompareDoesNotCoverPinnedHeader(t *testing.T) {
	screen := translationRect{-1440, -900, 1440, 870}
	start := translationRect{-592, -356, 512, translationInitialCardHeight}
	expand := func(r translationRect) translationRect {
		height := r.H + float64(translationOriginalHeight(int(r.H)))
		r.Y += height - r.H
		return resizeTranslationCardFrame(r, screen, r.W, height)
	}
	first := expand(start)
	if first.maxY() != screen.maxY()-translationScreenMargin || first.H != 343 {
		t.Fatalf("fixture did not hit the upper margin: %+v", first)
	}
	for _, startX := range []float64{start.X, -1370, -976} {
		start.X = startX
		var pins []translationRect
		for i := 0; i < 8; i++ {
			card := expand(offsetTranslationCard(start, screen, pins))
			pins = append(pins, card)
			for j, pin := range pins {
				left, right := pin.X, pin.maxX()
				for _, newer := range pins[j+1:] {
					if newer.X < pin.X {
						left = max(left, newer.maxX())
					} else {
						right = min(right, newer.X)
					}
				}
				if right-left < translationHeaderHeight {
					t.Fatalf("header %d buried after compare: %+v", j, pins)
				}
			}
		}
	}
}
