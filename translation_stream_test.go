//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
	"time"
)

func TestTranslationStreamPacing(t *testing.T) {
	var s translationStream
	now := time.Unix(100, 0)
	text := "👩🏽‍💻é你好，正在翻译这段文字。"
	s.advance(text, now, false)
	if got := text[:s.shown]; got != "👩🏽‍💻" {
		t.Fatalf("first grapheme: %q", got)
	}
	s.advance(text, now.Add(16*time.Millisecond), false)
	if got := text[:s.shown]; got != "👩🏽‍💻é" {
		t.Fatalf("second grapheme: %q", got)
	}
	for i := 2; i <= 70; i++ {
		s.advance(text, now.Add(time.Duration(i)*16*time.Millisecond), false)
	}
	if s.shown != len(text) || len(s.fades) > 0 {
		t.Fatal("stream did not settle")
	}
	before := s.shown
	text += strings.Repeat("新", 24)
	now = now.Add(4 * time.Second)
	s.advance(text, now, false)
	if s.shown <= before || s.shown >= len(text) {
		t.Fatal("idle time caused burst or delay")
	}
	s.advance(text, now.Add(20*time.Millisecond), true)
	s.advance(text, now.Add(20*time.Millisecond+translationCatchUp), true)
	if s.shown != len(text) {
		t.Fatal("final output did not catch up")
	}
	if s.advance(text, now.Add(time.Second), true) {
		t.Fatal("still animating")
	}
}

func TestTranslationStreamLifecycle(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	card := a.transientTranslation()
	card.loading = true
	card.stream = &translationStream{}
	card.result = aiTranslation{HasText: true, Translation: "你好，这是一份正在生成的译文。"}
	view := ui.NewTesterWith(card.translationCardView, translationWindowWidth, 320, ui.TesterOptions{Now: time.Unix(100, 0)})
	if card.visibleTranslation() != "你" {
		t.Fatalf("initial text %q", card.visibleTranslation())
	}
	view.Advance(100 * time.Millisecond)
	got := card.visibleTranslation()
	if len(got) <= len("你") || got == card.result.Translation || len(card.stream.fades) == 0 {
		t.Fatalf("no paced fade: %q", got)
	}
	if !view.HasText(got) {
		t.Fatalf("visible text missing: %v", view.Texts())
	}
	card.finishStream("模型修正后的译文")
	if card.stream != nil {
		t.Fatal("stale prefix retained")
	}
	card.stream = &translationStream{}
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	if card.stream != nil || card.visibleTranslation() != card.result.Translation {
		t.Fatal("reduced motion delayed text")
	}
	card.stream = &translationStream{}
	card.closeTranslationCard()
	if card.stream != nil || card.visibleTranslation() != "" {
		t.Fatal("close retained buffered output")
	}
}

func TestTranslationFadeOnlyChangesNewText(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	card := a.transientTranslation()
	card.loading = true
	card.stream = &translationStream{}
	card.result = aiTranslation{HasText: true, Translation: "口口"}
	v := ui.NewTesterWith(card.translationCardView, translationWindowWidth, 320, ui.TesterOptions{Now: time.Unix(100, 0)})
	v.Advance(100 * time.Millisecond)
	bounds, ok := v.Find("口口")
	if !ok {
		t.Fatalf("missing text: %v", v.Texts())
	}
	ink := func(offset int) int {
		img := v.Image()
		sum := 0
		for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
			for x := int(bounds.X) + offset; x < int(bounds.X)+offset+15; x++ {
				sum += 255 - int(img.RGBAAt(x, y).R)
			}
		}
		return sum
	}
	old, fresh := ink(0), ink(15)
	v.Advance(200 * time.Millisecond)
	if final := ink(15); old == 0 || ink(0) != old || fresh >= final || fresh == 0 {
		t.Fatalf("old %d -> %d, new %d -> %d", old, ink(0), fresh, final)
	}
}
