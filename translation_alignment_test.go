//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAlignmentResponse(t *testing.T) {
	req := aiTranslationRequest{SourceText: "Heading\r\n\r\n• Pin screenshots.\nDouble-click to switch.\n• Drag images.", SourceLanguage: "en", Target: translationTargetZhHant}
	if !strings.Contains(req.prompt(promptTextStream), "[[L1]] Heading\n\n[[L2]] • Pin screenshots.\n[[L3]] Double-click to switch.\n[[L4]] • Drag images.") {
		t.Fatal(req.prompt(promptTextStream))
	}
	raw := "[[L1]] 標題\n\n[[L2-3]] • 釘選。按兩下切換。\n[[L4]] • 拖曳 [1]。"
	want := "標題\n\n• 釘選。按兩下切換。\n• 拖曳 [1]。"
	dec := newAlignmentDecoder(req.SourceText)
	for _, ch := range raw {
		text, _ := dec.push(string(ch), false)
		if !strings.HasPrefix(want, text) {
			t.Fatalf("marker leak: %q", text)
		}
	}
	r, _, err := req.streamedTranslation(raw)
	if err != nil || r.Translation != want || len(r.ranges) != 3 {
		t.Fatalf("%+v, %v", r, err)
	}
	tr := translationController{result: r}
	pair := tr.alignedPair()
	if len(pair.source) != 3 || pair.source[1] != "• Pin screenshots. Double-click to switch." || strings.Join(pair.target, "\n") != want {
		t.Fatalf("pair: %+v", pair)
	}
	prev := writeTranslationClipboard
	defer func() { writeTranslationClipboard = prev }()
	var copied string
	writeTranslationClipboard = func(s string) clipboardResult { copied = s; return clipboardCopied }
	tr.copyCurrentTranslation()
	if copied != want {
		t.Fatalf("clipboard: %q", copied)
	}
}

func TestAlignmentFallback(t *testing.T) {
	for _, raw := range []string{"甲\n乙", "[[L1]] 甲\n[[L1]] 乙", "[[L1]] 甲\n[[L3]] 乙", "[[L1-2]] 甲\n[[L2]] 乙", "[[L2]] 甲\n[[L1]] 乙", "[[L1]] 甲\n乙", "[[L1]] 甲\n[[L3-2]] 乙"} {
		text, ranges := cleanAlignedTranslation("one\ntwo", raw)
		if text != "甲\n乙" || ranges != nil {
			t.Errorf("bad fallback %q: %q %+v", raw, text, ranges)
		}
	}
	if text, ranges := cleanAlignedTranslation("one\ntwo", "[[L1]] 甲 [[L2]] 乙"); text != "甲 乙" || ranges != nil {
		t.Fatal(text, ranges)
	}
	if text, ranges := cleanAlignedTranslation("one\ntwo", "[[L1]] 甲"); text != "甲" || ranges != nil {
		t.Fatal(text, ranges)
	}
	r, err := parseAITranslation(`{"has_text":true,"translation":"[[L1-2]] 合併"}`, aiTranslationRequest{SourceText: "one\ntwo", Target: translationTargetZhHant})
	if err != nil || r.Translation != "合併" || len(r.ranges) != 1 || r.SourceText != "one\ntwo" {
		t.Fatal(r, err)
	}
}

func TestAlignmentLiveHover(t *testing.T) {
	app := snipTick{prefs: defaultPreferences()}
	tr := translationController{owner: &app, manualHeight: 400, showOriginal: true, loading: true}
	tr.result = aiTranslation{HasText: true, SourceText: "First\nSecond\nThird", SourceLanguage: "en"}
	d := newAlignmentDecoder(tr.result.SourceText)
	tr.result.Translation, tr.result.ranges = d.push("[[L1-2]] 一二\n[[L3]] 三", false)
	v := ui.NewTester(tr.translationCardView, translationWindowWidth, 480)
	v.Advance(time.Millisecond)
	for _, tc := range []struct {
		text string
		id   int
	}{{"First Second", -1}, {"一二", 1}, {"Third", 0}, {"三", 0}} {
		box, ok := v.Find(tc.text)
		if !ok {
			t.Fatalf("missing %q in %v", tc.text, v.Texts())
		}
		v.Move(box.X+4, box.Y+4)
		v.Advance(time.Millisecond)
		if tr.comparison.hover != tc.id {
			t.Fatalf("hover %q: %d", tc.text, tr.comparison.hover)
		}
	}
}

func TestAlignmentStreamingAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 1 || !strings.Contains(body.Messages[0].Content, "[[L1]] Intro\n[[L2]] First part\n[[L3]] Second part") {
			t.Error("missing numbered OCR request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{"[", "[L1]] 前言\n[[L2", "-3]", "] 第一部分和第二部分"} {
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", data)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	api := aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: aiCompletions}, client: aiHTTPClient, key: "test"}
	req := aiTranslationRequest{SourceText: "Intro\nFirst part\nSecond part", SourceLanguage: "en", Target: translationTargetZhHans}
	decoder := newAlignmentDecoder(req.SourceText)
	var last string
	req.Progress = func(part string) {
		text, _ := decoder.push(part, false)
		if !strings.HasPrefix(text, last) || strings.Contains(text, "[") {
			t.Fatalf("bad delta %q -> %q", last, text)
		}
		last = text
	}
	r, _, err := api.translateText(context.Background(), aiModel{ID: "test"}, req)
	if err != nil || last != "前言\n第一部分和第二部分" || r.Translation != last || len(r.ranges) != 2 || r.ranges[1].last != 3 {
		t.Fatal(err, last, r)
	}
}
