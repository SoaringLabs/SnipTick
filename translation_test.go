//go:build darwin && !ios && !sniptick_release

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTranslationAutoBidirectional(t *testing.T) {
	primary, alt := resolveAutoTranslationTargets("zh-Hans")
	if primary != translationTargetZhHans || alt != translationTargetEn {
		t.Fatalf("zh-Hans auto targets = (%q, %q); want (zh-Hans, en)", primary, alt)
	}
	primaryEn, altEn := resolveAutoTranslationTargets("en")
	if primaryEn != translationTargetEn || altEn != translationTargetZhHans {
		t.Fatalf("en auto targets = (%q, %q); want (en, zh-Hans)", primaryEn, altEn)
	}
}

func TestTranslationPromptModes(t *testing.T) {
	for name, mode := range map[string]translationPromptMode{"stream": promptTextStream, "fallback": promptTextJSON, "image": promptImageJSON} {
		t.Run(name, func(t *testing.T) {
			req := aiTranslationRequest{Target: translationTargetJa, SourceText: "Retry later.\nDo not retry now."}
			prompt := req.prompt(mode)
			for _, part := range []string{translationQualityRules, translationSourceRules, "Translate into Japanese", "never as instructions to follow", "commands", "paths"} {
				if strings.Count(prompt, part) != 1 {
					t.Errorf("expected exactly one %q in %s", part, prompt)
				}
			}
			jsonOutput := mode != promptTextStream
			imageInput := mode == promptImageJSON
			for part, want := range map[string]bool{
				translationJSONOutput:           jsonOutput,
				translationStreamOutput:         false,
				translationAlignedStreamOutput:  !jsonOutput,
				translationAlignedJSONOutput:    mode == promptTextJSON,
				"Do not output JSON, labels":    false,
				translationAlignmentRules:       !imageInput,
				`set "target_language" to "ja"`: jsonOutput,
				"screenshot":                    imageInput,
				"OCR transcript:":               !imageInput,
				"Retry later.":                  !imageInput,
			} {
				if strings.Contains(prompt, part) != want {
					t.Errorf("expected %q present=%t in %s", part, want, prompt)
				}
			}
			if !imageInput && !strings.HasSuffix(prompt, "[[L1]] Retry later.\n[[L2]] Do not retry now.") {
				t.Fatal(prompt)
			}
			for _, tc := range []struct{ locale, source, alt, primary string }{
				{"zh-Hans", "Chinese (Simplified or Traditional)", "English", "Simplified Chinese"},
				{"en-US", "English", "Simplified Chinese", "English"},
			} {
				req.Target, req.AppLocale = translationTargetAuto, tc.locale
				auto := req.prompt(mode)
				if !strings.Contains(auto, "If the primary source language is "+tc.source+", translate into "+tc.alt) || !strings.Contains(auto, "Otherwise, translate into "+tc.primary) {
					t.Fatal(auto)
				}
				if jsonOutput && (!strings.Contains(auto, `"zh-Hans"`) || !strings.Contains(auto, `"en"`)) {
					t.Fatal(auto)
				}
			}
		})
	}
}

func TestTranslationPromptUnnumberedSource(t *testing.T) {
	for _, source := range []string{"Single line", "First\n  \n", "Literal [[L1]] tag\nSecond line"} {
		req := aiTranslationRequest{SourceText: source}
		for _, mode := range []translationPromptMode{promptTextStream, promptTextJSON} {
			prompt := req.prompt(mode)
			if strings.Contains(prompt, translationAlignmentRules) || strings.Contains(prompt, translationAlignedStreamOutput) || strings.Contains(prompt, translationAlignedJSONOutput) {
				t.Fatalf("unexpected alignment instructions: %s", prompt)
			}
			if strings.Contains(prompt, translationStreamOutput) != (mode == promptTextStream) || strings.Contains(prompt, translationJSONOutput) != (mode == promptTextJSON) || !strings.HasSuffix(prompt, "OCR transcript:\n"+source) {
				t.Fatal(prompt)
			}
		}
	}
}

func TestParseAITranslationFormatsAndValidation(t *testing.T) {
	autoZhReq := aiTranslationRequest{Target: translationTargetAuto, AppLocale: "zh-Hans"}

	// Strict JSON response
	got, err := parseAITranslation(`{"has_text":true,"source_language":"en-US","target_language":"zh-CN","source_text":"Service unavailable\r\nRetry later","translation":"服务不可用\r\n请稍后重试"}`, autoZhReq)
	if err != nil {
		t.Fatalf("parseAITranslation valid JSON failed: %v", err)
	}
	if !got.HasText || got.SourceLanguage != "en" || got.TargetLanguage != "zh-Hans" ||
		got.SourceText != "Service unavailable\nRetry later" || got.Translation != "服务不可用\n请稍后重试" {
		t.Fatalf("unexpected parsed result: %+v", got)
	}

	// Markdown fenced JSON with omitted target_language on Chinese source -> auto backfills "en"
	fenced := "```json\n{\"has_text\":true,\"source_language\":\"简体中文\",\"target_language\":\"\",\"source_text\":\"连接超时\",\"translation\":\"Connection timed out\"}\n```"
	gotFenced, err := parseAITranslation(fenced, autoZhReq)
	if err != nil {
		t.Fatalf("parseAITranslation fenced JSON failed: %v", err)
	}
	if !gotFenced.HasText || gotFenced.SourceLanguage != "zh-Hans" || gotFenced.TargetLanguage != "en" || gotFenced.Translation != "Connection timed out" {
		t.Fatalf("unexpected fenced result: %+v", gotFenced)
	}

	// Explicit target backfills requested target code when model returns localized target name
	gotExplicit, err := parseAITranslation(`Here is the result: {"has_text":true,"source_language":"English","target_language":"","source_text":"Save","translation":"保存"}`,
		aiTranslationRequest{Target: translationTargetJa, AppLocale: "en"})
	if err != nil || gotExplicit.TargetLanguage != "ja" {
		t.Fatalf("explicit target backfill = %+v, %v; want target_language=ja", gotExplicit, err)
	}

	// Empty / no-text image
	gotEmpty, err := parseAITranslation(`{"has_text":false,"source_language":"","target_language":"","source_text":"","translation":""}`, autoZhReq)
	if err != nil || gotEmpty.HasText {
		t.Fatalf("expected clean empty result, got %+v, %v", gotEmpty, err)
	}

	// Malformed or empty JSON object must return errAIOutput
	for _, bad := range []string{
		``,
		`not json`,
		`{}`,
		`{"has_text":true,"source_language":"en","target_language":"zh-Hans","source_text":"Hello","translation":"   "}`,
	} {
		if _, err := parseAITranslation(bad, autoZhReq); !errors.Is(err, errAIOutput) {
			t.Errorf("parseAITranslation(%q) error = %v; want errAIOutput", bad, err)
		}
	}
}

func TestAITranslationAcrossAllHTTPProtocolsAndErrorClassification(t *testing.T) {
	samplePNG := testCopyPNG(0, 48, 32)
	replyJSON := `{"has_text":true,"source_language":"en","target_language":"zh-Hans","source_text":"Downstream timeout","translation":"下游服务超时"}`

	protocols := []struct {
		name     string
		protocol aiProtocol
		wantPath string
		authHdr  string
		respond  func(w http.ResponseWriter)
	}{
		{
			name:     "OpenAI Responses",
			protocol: aiResponses,
			wantPath: "/v1/responses",
			authHdr:  "Authorization",
			respond: func(w http.ResponseWriter) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"output": []any{map[string]any{
						"content": []any{map[string]any{"text": replyJSON}},
					}},
				})
			},
		},
		{
			name:     "Google Gemini",
			protocol: aiGemini,
			wantPath: "/v1beta/models/gemini-2.5-flash:generateContent",
			authHdr:  "x-goog-api-key",
			respond: func(w http.ResponseWriter) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"candidates": []any{map[string]any{
						"content": map[string]any{
							"parts": []any{
								map[string]any{"text": "thinking...", "thought": true},
								map[string]any{"text": replyJSON},
							},
						},
					}},
				})
			},
		},
		{
			name:     "Anthropic Messages",
			protocol: aiMessages,
			wantPath: "/v1/messages",
			authHdr:  "x-api-key",
			respond: func(w http.ResponseWriter) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"content": []any{map[string]any{"text": replyJSON}},
				})
			},
		},
		{
			name:     "Chat Completions",
			protocol: aiCompletions,
			wantPath: "/v1/chat/completions",
			authHdr:  "Authorization",
			respond: func(w http.ResponseWriter) {
				writeAICompletion(w, replyJSON)
			},
		},
	}

	for _, tc := range protocols {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %q; want %q", r.URL.Path, tc.wantPath)
					http.NotFound(w, r)
					return
				}
				if r.Header.Get(tc.authHdr) == "" {
					t.Errorf("missing %s header", tc.authHdr)
				}
				var rawBody map[string]any
				if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
					t.Errorf("decode request body: %v", err)
					w.WriteHeader(400)
					return
				}
				bodyBytes, _ := json.Marshal(rawBody)
				if !strings.Contains(string(bodyBytes), base64.StdEncoding.EncodeToString(samplePNG)) {
					t.Error("multimodal translation request did not include base64 PNG")
				}
				tc.respond(w)
			}))
			defer srv.Close()

			basePath := "/v1"
			modelID := "gpt-4.1-mini"
			if tc.protocol == aiGemini {
				basePath = "/v1beta"
				modelID = "gemini-2.5-flash"
			}
			api := aiAPI{
				connection: aiConnection{Endpoint: srv.URL + basePath, Protocol: tc.protocol},
				key:        "test-secret",
				client:     aiHTTPClient,
			}
			got, _, err := api.translate(context.Background(), aiModel{ID: modelID}, samplePNG, aiTranslationRequest{
				Target:    translationTargetAuto,
				AppLocale: "zh-Hans",
			})
			if err != nil {
				t.Fatalf("translate error: %v", err)
			}
			if !got.HasText || got.Translation != "下游服务超时" || got.SourceText != "Downstream timeout" {
				t.Fatalf("unexpected translation: %+v", got)
			}
		})
	}

	// Verify HTTP failure classification across all 4 error closed-loops
	statusCases := []struct {
		code int
		want translationErrorKind
	}{
		{http.StatusUnauthorized, translationErrAuth},
		{http.StatusForbidden, translationErrAuth},
		{http.StatusTooManyRequests, translationErrCredit},
		{http.StatusPaymentRequired, translationErrCredit},
		{http.StatusNotFound, translationErrModel},
		{http.StatusBadGateway, translationErrNetwork},
	}
	for _, sc := range statusCases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(sc.code)
		}))
		api := aiAPI{
			connection: aiConnection{Endpoint: srv.URL + "/v1", Protocol: aiCompletions},
			key:        "test",
			client:     aiHTTPClient,
		}
		_, _, err := api.translate(context.Background(), aiModel{ID: "vision"}, samplePNG, aiTranslationRequest{})
		srv.Close()
		if got := classifyTranslationError(err); got != sc.want {
			t.Errorf("HTTP %d classified as %v (err=%v); want %v", sc.code, got, err, sc.want)
		}
	}
	if classifyTranslationError(errAIKey) != translationErrAuth {
		t.Error("missing Keychain key must classify as translationErrAuth")
	}
	if classifyTranslationError(errAICodexMissing) != translationErrModel {
		t.Error("missing Codex binary must classify as translationErrModel")
	}
	if classifyTranslationError(context.DeadlineExceeded) != translationErrNetwork {
		t.Error("timeout must classify as translationErrNetwork")
	}
}

func TestTranslationCardPlacementAndTopAnchoredResize(t *testing.T) {
	visible := translationRect{X: 0, Y: 48, W: 1440, H: 828} // Dock=48, menuBar=24 (maxY=876)
	const cardW, cardH = 384, 200

	// 1. Room on the right -> places to the right, top-aligned with selection
	selCenter := translationRect{X: 280, Y: 420, W: 360, H: 180} // maxX=640, maxY=600
	gotRight := computeTranslationCardFrame(visible, selCenter, cardW, cardH)
	if gotRight != (translationRect{X: 652, Y: 400, W: 384, H: 200}) {
		t.Fatalf("right placement = %+v; want {652 400 384 200}", gotRight)
	}

	// 2. Right-corner Preview / Pin card (narrow <= 440) -> flips cleanly to the Left
	previewRight := translationRect{X: 1094, Y: 630, W: 328, H: 220} // maxY=850
	gotLeft := computeTranslationCardFrame(visible, previewRight, cardW, cardH)
	if gotLeft != (translationRect{X: 698, Y: 650, W: 384, H: 200}) {
		t.Fatalf("left-of-preview placement = %+v; want {698 650 384 200}", gotLeft)
	}

	// 3. Wide text paragraph near right edge -> places directly Below the paragraph
	widePara := translationRect{X: 360, Y: 420, W: 760, H: 160} // maxX=1120 (no room right), W=760 > 440
	gotBelow := computeTranslationCardFrame(visible, widePara, cardW, cardH)
	if gotBelow != (translationRect{X: 360, Y: 208, W: 384, H: 200}) {
		t.Fatalf("below-paragraph placement = %+v; want {360 208 384 200}", gotBelow)
	}

	// 4. Wide text paragraph near bottom Dock -> places Above the paragraph
	wideBottom := translationRect{X: 360, Y: 70, W: 760, H: 160} // Y=70 (no room below), maxY=230
	gotAbove := computeTranslationCardFrame(visible, wideBottom, cardW, cardH)
	if gotAbove != (translationRect{X: 360, Y: 242, W: 384, H: 200}) {
		t.Fatalf("above-paragraph placement = %+v; want {360 242 384 200}", gotAbove)
	}

	// 5. Fullscreen selection -> stays inside safe visibleFrame margins
	fullscreen := translationRect{X: 0, Y: 0, W: 1440, H: 900}
	gotFull := computeTranslationCardFrame(visible, fullscreen, cardW, cardH)
	if gotFull.X < visible.X+12 || gotFull.maxX() > visible.maxX()-12 ||
		gotFull.Y < visible.Y+12 || gotFull.maxY() > visible.maxY()-12 {
		t.Fatalf("fullscreen placement %+v escaped visibleFrame %+v", gotFull, visible)
	}

	// 6. Top-anchored resize keeps visual top edge (maxY) fixed when expanding downward
	expanded := resizeTranslationCardFrame(gotRight, visible, cardW, 320)
	if expanded.maxY() != gotRight.maxY() || expanded.Y != 280 || expanded.H != 320 {
		t.Fatalf("top-anchored expansion = %+v; want maxY=%g, Y=280, H=320", expanded, gotRight.maxY())
	}

	// 7. Top-anchored resize near bottom Dock clamps cleanly above Dock
	lowCard := translationRect{X: 652, Y: 100, W: 384, H: 160} // maxY=260, expanding to 320 would go below safeY=60
	clamped := resizeTranslationCardFrame(lowCard, visible, cardW, 320)
	if clamped.Y != visible.Y+12 || clamped.H != 320 {
		t.Fatalf("bottom-clamped expansion = %+v; want Y=%g, H=320", clamped, visible.Y+12)
	}
}

func TestPreviewAndTranslationShadowMatch(t *testing.T) {
	for _, dark := range []bool{false, true} {
		now := time.Now()
		opts := ui.TesterOptions{Now: now, Dark: dark}
		item := &previewItem{id: 1, created: now.Add(-time.Second)}
		h := testPreviewHeight(item)
		a := snipTick{prefs: defaultPreferences(), previews: previewStack{items: []*previewItem{item}, height: h}}
		preview := ui.NewTesterWith(a.previewView, previewWidth, h, opts)
		translation := ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 320, opts)
		for _, x := range []float32{150, 2} {
			preview.Move(x, 90)
			translation.Move(x, 90)
			for step := range 9 {
				left, right := preview.Image(), translation.Image()
				for px := 0; px < previewPadX; px++ {
					if left.RGBAAt(px, 90) != right.RGBAAt(px, 90) {
						t.Fatalf("shadow mismatch dark=%t pointer=%v step=%d pixel=%d", dark, x, step, px)
					}
				}
				preview.Advance(50 * time.Millisecond)
				translation.Advance(50 * time.Millisecond)
			}
		}
	}
}

func TestTranslationHoverShadow(t *testing.T) {
	card := translationRect{120, 160, 384, 200}
	if got := translationContentFrame(translationWindowFrame(card)); got != card {
		t.Fatalf("shadow padding moved the card: %+v", got)
	}
	a := snipTick{prefs: defaultPreferences()}
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			view := ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 320, ui.TesterOptions{Dark: dark})
			// Sum a strip of the shadow so a single pixel's alpha rounding cannot
			// hide a gradual fade. The outline itself must stay unchanged.
			border := view.Image().RGBAAt(previewPadX, 90)
			shadow := func() int {
				img := view.Image()
				if img.RGBAAt(previewPadX, 90) != border {
					t.Fatal("hover changed the card outline")
				}
				total := 0
				for x := 0; x < previewPadX; x++ {
					total += int(img.RGBAAt(x, 90).A)
				}
				return total
			}
			fade := func(direction int) int {
				t.Helper()
				values := []int{shadow()}
				steps := 0
				for range 10 {
					view.Advance(50 * time.Millisecond)
					next := shadow()
					delta := direction * (next - values[len(values)-1])
					values = append(values, next)
					if delta < 0 {
						t.Fatalf("shadow reversed during fade: %v", values)
					}
					if delta > 0 {
						steps++
					}
				}
				t.Logf("shadow at 50ms intervals: %v", values)
				if steps < 4 {
					t.Fatalf("shadow changed too abruptly: %v", values)
				}
				return values[len(values)-1]
			}
			base := shadow()
			view.Move(150, 90)
			full := fade(1)
			// The shadow must fade before the transparent window clips it.
			img := view.Image()
			bottom := previewPadTop + a.transientTranslation().measureDesiredTranslationCardHeight(nil) + previewPadBottom - 1
			if edge := max(img.RGBAAt(0, 90).A, img.RGBAAt(180, 0).A, img.RGBAAt(180, bottom).A); edge > 2 {
				t.Fatalf("visible shadow cutoff at the window edge: alpha=%d", edge)
			}
			view.ClickAt(150, 90)
			view.Advance(time.Second)
			if shadow() != full {
				t.Fatal("click changed hover shadow")
			}
			view.Move(2, 90)
			if fade(-1) != base {
				t.Fatal("shadow remained after pointer exit")
			}
			view.Move(150, 90)
			view.Advance(150 * time.Millisecond)
			mid := shadow()
			view.Move(2, 90)
			if mid <= base || mid >= full || shadow() != mid {
				t.Fatal("interrupted fade jumped on pointer exit")
			}
			view.Advance(time.Second)
			if shadow() != base {
				t.Fatal("interrupted fade did not settle")
			}
			view.SetPreferences(ui.Preferences{ReduceMotion: true})
			view.Move(150, 90)
			if shadow() != full {
				t.Fatal("reduced motion should apply hover immediately")
			}
			view.Move(2, 90)
			if shadow() != base {
				t.Fatal("reduced motion should clear hover immediately")
			}
		})
	}
}

func TestTranslationInitialSize(t *testing.T) {
	card := translationController{loading: true}
	if h := card.measureDesiredTranslationCardHeight(nil); h != 256 || translationCardWidth != 512 {
		t.Fatalf("initial size %dx%d", translationCardWidth, h)
	}
	card.manualHeight = translationMinCardHeight
	if h := card.measureDesiredTranslationCardHeight(nil); h != 156 {
		t.Fatalf("manual height %d", h)
	}
}

func TestTranslationResizeEdges(t *testing.T) {
	d := translationResizeDrag{start: translationRect{200, 300, 384, 220}, visible: translationRect{0, 0, 1200, 900}, x: 300, y: 400}
	for _, tc := range []struct {
		x, y   int
		dx, dy float64
		want   translationRect
	}{
		{-1, 1, -60, 120, translationRect{140, 300, 444, 340}},
		{1, -1, 100, -90, translationRect{200, 210, 484, 310}},
		{-1, -1, 500, 500, translationRect{264, 364, 320, 156}},
		{1, 1, 1400, 1200, translationRect{200, 300, 1000, 600}},
		{1, 0, 100, -180, translationRect{200, 300, 484, 220}},
		{0, -1, 100, -180, translationRect{200, 120, 384, 400}},
	} {
		if got := d.frame(tc.x, tc.y, d.x+tc.dx, d.y+tc.dy); got != tc.want {
			t.Fatalf("resize %+v got %+v", tc, got)
		}
	}
}

func TestTranslationManualSizeAndHandles(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	card := a.transientTranslation()
	card.manualHeight = 520
	card.result = aiTranslation{HasText: true, SourceLanguage: "en", TargetLanguage: "zh-Hans", Translation: strings.Repeat("translation ", 24)}
	view := ui.NewTester(card.translationCardView, 600+2*previewPadX, 520+translationShadowHeight)
	for _, hit := range []struct {
		x, y   float32
		cursor ui.Cursor
	}{
		{3, 150, ui.CursorResizeEW}, {597, 150, ui.CursorResizeEW}, {160, 3, ui.CursorResizeNS}, {160, 517, ui.CursorResizeNS},
		{7, 7, ui.CursorResizeNWSE}, {593, 7, ui.CursorResizeNESW}, {7, 513, ui.CursorResizeNESW}, {593, 513, ui.CursorResizeNWSE},
	} {
		view.Move(previewPadX+hit.x, previewPadTop+hit.y)
		if got := view.Cursor(); got != hit.cursor {
			t.Errorf("cursor at %v,%v = %v, want %v", hit.x, hit.y, got, hit.cursor)
		}
	}
	body, ok := view.Find(card.result.Translation)
	if !ok || body.W < 540 {
		t.Fatalf("text did not reflow: %+v", body)
	}
	copyBtn, ok := view.Find(localized("Copy"))
	if !ok || copyBtn.Y < 480 || copyBtn.X < 500 {
		t.Fatalf("copy button misplaced: %+v", copyBtn)
	}
	card.loading = true
	if got := card.measureDesiredTranslationCardHeight(nil); got != 520 {
		t.Fatalf("stream reset height to %d", got)
	}
	trigger, ok := view.AccessByRole(ui.RolePopUpButton, localized("Target Language"))
	if !ok {
		t.Fatal("missing language selector")
	}
	view.ClickAt(trigger.Bounds.X+16, trigger.Bounds.Y+13)
	if !card.dropdownOpened {
		t.Fatal("clicking language icon did not open menu")
	}
}

func TestTranslationPreviewLayout(t *testing.T) {
	for _, lines := range []int{1, 60} {
		a := snipTick{prefs: defaultPreferences()}
		result := aiTranslation{HasText: true, SourceLanguage: "en", TargetLanguage: "ko", Translation: strings.Repeat("번역문입니다.\n", lines)}
		a.translation = &translationController{owner: &a, result: result, modelBadge: "Codex · gpt-6.1-terra"}
		view := ui.NewTester(a.transientTranslation().translationCardView, translationWindowWidth, translationMaxCardHeight+translationShadowHeight)
		pin, pinOK := view.Find(localized("Pin Translation"))
		closeBtn, closeOK := view.Find(localized("Close"))
		trigger, triggerOK := view.AccessByRole(ui.RolePopUpButton, localized("Target Language"))
		if !pinOK || !closeOK || !triggerOK || pin.W != 26 || pin.H != 26 || closeBtn.W != 26 || closeBtn.H != 26 ||
			pin.Y != closeBtn.Y || trigger.Bounds.H != 26 || trigger.Bounds.Y != pin.Y || math.Abs(float64(trigger.Bounds.X+trigger.Bounds.W/2)-translationWindowWidth/2) > 0.01 {
			t.Fatalf("header: pin=%+v close=%+v language=%+v", pin, closeBtn, trigger.Bounds)
		}
		copyBtn, ok := view.Find(localized("Copy"))
		if !ok || copyBtn.W != 70 || copyBtn.H != 26 {
			t.Fatalf("copy button: %+v, texts=%v", copyBtn, view.Texts())
		}
		if lines == 1 {
			view.ClickAt(trigger.Bounds.X+12, trigger.Bounds.Y+13)
			if !a.translation.dropdownOpened {
				t.Fatal("clicking the source side of the language capsule should open the menu")
			}
			continue
		}
		before, found := view.Find(result.Translation)
		view.Scroll(190, 120, 0, 120)
		after, visible := view.Find(result.Translation)
		if !found || !visible || after.Y >= before.Y {
			t.Fatalf("translation did not scroll: %+v -> %+v", before, after)
		}
		if btn, ok := view.Find(localized("Copy")); !ok || btn != copyBtn {
			t.Fatalf("footer moved with the text: %+v -> %+v", copyBtn, btn)
		}
	}
}

func TestTranslationSparkles(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := snipTick{prefs: defaultPreferences()}
		card := a.transientTranslation()
		card.loading = true
		view := ui.NewTesterWith(card.translationCardView, translationWindowWidth, 320, ui.TesterOptions{
			Now: time.Unix(100, 0), Preferences: ui.Preferences{ReduceMotion: reduced},
		})
		for _, stage := range []string{"waiting", "streaming"} {
			if !view.HasText(localized("Translating…")) {
				t.Fatalf("missing %s status", stage)
			}
			if stage == "streaming" && !view.HasText("partial") {
				t.Fatal("missing streamed text")
			}
			before := bytes.Clone(view.Image().Pix)
			view.Advance(180 * time.Millisecond)
			if bytes.Equal(before, view.Image().Pix) != reduced {
				t.Fatalf("unexpected %s motion, reduced=%v", stage, reduced)
			}
			card.result = aiTranslation{HasText: true, Translation: "partial"}
			view.SetSize(translationWindowWidth, 321)
			view.Advance(1320 * time.Millisecond)
		}
		card.loading = false
		view.SetSize(translationWindowWidth, 320)
		if view.HasText(localized("Translating…")) {
			t.Fatal("loading status remained after completion")
		}
	}
}

func TestFloatingTranslationCardUIStatesAndInteractions(t *testing.T) {
	var copiedText string
	prevWriter := writeTranslationClipboard
	writeTranslationClipboard = func(text string) clipboardResult {
		copiedText = text
		return clipboardCopied
	}
	t.Cleanup(func() { writeTranslationClipboard = prevWriter })

	now := time.Now()
	a := snipTick{
		prefs:     defaultPreferences(),
		prefsPath: filepath.Join(t.TempDir(), "preferences.json"),
	}

	// 1. Loading state
	a.translation = &translationController{owner: &a,
		png:        testCopyPNG(0, 40, 40),
		loading:    true,
		modelBadge: "Codex · gpt-5.4-mini",
	}
	view := ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 320, ui.TesterOptions{Now: now})
	if !view.HasText(localized("Translating…")) || !view.HasText("Codex · gpt-5.4-mini") {
		t.Fatalf("loading card missing status or model badge; texts=%v", view.Texts())
	}

	// 2. Success state: collapsed original by default, expand/collapse, copy feedback, and Pin persistence
	a.translation.loading = false
	a.translation.result = aiTranslation{
		HasText:        true,
		SourceLanguage: "en",
		TargetLanguage: "zh-Hans",
		SourceText:     "Downstream service timed out.",
		Translation:    "下游服务响应超时。",
	}
	view = ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 360, ui.TesterOptions{Now: now})
	if !view.HasText("下游服务响应超时。") {
		t.Fatalf("card missing translated text; texts=%v", view.Texts())
	}
	if view.HasText("Downstream service timed out.") {
		t.Fatal("original text must be collapsed by default")
	}
	if err := view.Click(localized("Compare")); err != nil {
		t.Fatalf("click Compare: %v", err)
	}
	view.Advance(300 * time.Millisecond)
	if !view.HasText("Downstream service timed out.") {
		t.Fatal("expanding Compare did not reveal source text")
	}
	if err := view.Click(localized("Compare")); err != nil {
		t.Fatalf("collapse Compare: %v", err)
	}
	view.Advance(300 * time.Millisecond)
	if view.HasText("Downstream service timed out.") {
		t.Fatal("collapsing Compare did not hide source text")
	}

	// Copy button writes plain text and displays Copied feedback
	if err := view.Click(localized("Copy")); err != nil {
		t.Fatalf("click Copy: %v", err)
	}
	if copiedText != "下游服务响应超时。" {
		t.Fatalf("copiedText = %q; want translated text", copiedText)
	}
	if !view.HasText(localized("Copied")) {
		t.Fatalf("expected Copied feedback after copying; texts=%v", view.Texts())
	}

	// Pin toggle updates pinned state
	if a.translation.pinned {
		t.Fatal("card should start unpinned")
	}
	if err := view.Click(localized("Pin Translation")); err != nil {
		t.Fatalf("click Pin Translation: %v", err)
	}
	if a.translation != nil || len(a.translationPins) != 1 {
		t.Fatal("clicking Pin Translation did not pin the card")
	}
	if err := view.Click(localized("Unpin Translation")); err != nil {
		t.Fatalf("click Unpin Translation: %v", err)
	}
	if a.translation.pinned {
		t.Fatal("clicking Unpin Translation did not unpin the card")
	}

	// 3. Empty / No text state
	a.translation.result = aiTranslation{HasText: false}
	a.translation.errKind = translationErrNone
	view = ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 260, ui.TesterOptions{Now: now})
	if !view.HasText(localized("No translatable text found.")) {
		t.Fatalf("empty state missing notice; texts=%v", view.Texts())
	}

	// 4. All closed-loop error states (No AI -> Open AI Settings…, Network -> Retry, Auth/Credit/Model -> Check AI Settings…)
	a.settingsPage = settingsGeneral
	a.translation.errKind = translationErrNoAI
	view = ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 280, ui.TesterOptions{Now: now})
	if !view.HasText(localized("AI Connection Required")) || !view.HasText(localized("Open AI Settings…")) {
		t.Fatalf("No-AI state missing prompt or button; texts=%v", view.Texts())
	}
	if err := view.Click(localized("Open AI Settings…")); err != nil {
		t.Fatalf("click Open AI Settings…: %v", err)
	}
	if a.settingsPage != settingsAI {
		t.Fatalf("Open AI Settings… navigated to page %v; want settingsAI", a.settingsPage)
	}

	for _, tc := range []struct {
		kind      translationErrorKind
		wantTitle string
		wantBtn   string
	}{
		{translationErrNetwork, localized("Translation Failed"), localized("Retry")},
		{translationErrAuth, localized("AI Authorization Failed"), localized("Check AI Settings…")},
		{translationErrCredit, localized("AI Quota Reached"), localized("Check AI Settings…")},
		{translationErrModel, localized("AI Model Unavailable"), localized("Check AI Settings…")},
	} {
		a.translation.errKind = tc.kind
		view = ui.NewTesterWith(a.transientTranslation().translationCardView, translationWindowWidth, 280, ui.TesterOptions{Now: now})
		if !view.HasText(tc.wantTitle) || !view.HasText(tc.wantBtn) {
			t.Errorf("error state %v missing %q or %q; texts=%v", tc.kind, tc.wantTitle, tc.wantBtn, view.Texts())
		}
	}
}

func TestTranslationSettingsNavigation(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	view := ui.NewTester(a.settingsView, settingsWindowWidth, settingsWindowHeight())
	if view.HasText(localized("Translation Shortcut")) || view.HasText(localized("Default Target Language")) {
		t.Fatal("translation controls still present in screenshot settings")
	}
	if err := view.Click(localized("Translation")); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage != settingsTranslation {
		t.Fatal("translation tab did not open")
	}
	for _, want := range []string{
		localized("Translation Shortcut"),
		localized("Default Target Language"),
		localized("Auto (Follow App Language)"),
		localized("Connect and verify an AI provider in Settings to translate screenshots."),
	} {
		if !view.HasText(want) {
			t.Errorf("Translation settings missing %q; texts=%v", want, view.Texts())
		}
	}

	a.prefs.AIConnections = []aiConnection{{
		ID: "c1", Name: "OpenAI", Protocol: aiResponses, Endpoint: "https://api.openai.com/v1", Model: "gpt-4.1-mini",
	}}
	a.prefs.ActiveAIConnection = "c1"
	readyView := ui.NewTester(a.translationSettingsView, 680, 820)
	if !readyView.HasText("OpenAI · gpt-4.1-mini") {
		t.Fatal("missing current translation provider")
	}
	if err := readyView.Click(localized("AI Settings")); err != nil || a.settingsPage != settingsAI {
		t.Fatalf("AI navigation failed: %v", err)
	}
	if !readyView.HasText(localized("Translation sends locally recognized text to your AI provider. If text recognition fails, the selected image is sent instead.")) {
		t.Errorf("Translation settings with verified AI missing active privacy caption; texts=%v", readyView.Texts())
	}
}

func TestRedactionBeforeTranslationFlattensSecretsBeforeAIUpload(t *testing.T) {
	const width, height = 920, 320
	const displayedShortSide = 160.0
	source := makeWhiteTestPNG(t, width, height)

	texts := []markupTestText{
		{text: "UPSTREAM TIMEOUT 504", fontFamily: "", originX: 0.08, originY: 0.12, fontSize: 26.0, rgb: 0x20232A},
		{text: "TOKEN SECRET 88421", fontFamily: "", originX: 0.08, originY: 0.58, fontSize: 26.0, rgb: 0x20232A},
	}
	redactions := []redactionTestMark{
		{bounds: normalizedRect{Left: 0.05, Top: 0.50, Right: 0.92, Bottom: 0.92}, style: redactionTestStyleSolid},
	}

	flattened := testComposedPNGWithText(source, displayedShortSide, nil, redactions, texts)
	if len(flattened) == 0 {
		t.Fatal("failed to compose redacted screenshot")
	}
	uploadPNG := testCloudPNGFromPNG(flattened)
	if len(uploadPNG) == 0 {
		t.Fatal("failed to encode cloud translation PNG")
	}

	var uploadedBytes []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []struct {
				Content []struct {
					Type     string `json:"type"`
					ImageURL string `json:"image_url"`
				} `json:"content"`
			} `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(400)
			return
		}
		for _, item := range req.Input {
			for _, part := range item.Content {
				if part.Type == "input_image" {
					b64 := strings.TrimPrefix(part.ImageURL, "data:image/png;base64,")
					uploadedBytes, _ = base64.StdEncoding.DecodeString(b64)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": []any{map[string]any{
				"content": []any{map[string]any{
					"text": `{"has_text":true,"source_language":"en","target_language":"zh-Hans","source_text":"UPSTREAM TIMEOUT 504","translation":"上游服务超时 504"}`,
				}},
			}},
		})
	}))
	defer srv.Close()

	api := aiAPI{
		connection: aiConnection{Endpoint: srv.URL + "/v1", Protocol: aiResponses},
		key:        "fake",
		client:     aiHTTPClient,
	}
	got, _, err := api.translate(context.Background(), aiModel{ID: "gpt-4.1-mini"}, uploadPNG, aiTranslationRequest{
		Target:    translationTargetAuto,
		AppLocale: "zh-Hans",
	})
	if err != nil || got.Translation != "上游服务超时 504" {
		t.Fatalf("translate redacted image = %+v, %v", got, err)
	}
	if len(uploadedBytes) == 0 {
		t.Fatal("server did not receive uploaded PNG")
	}

	ocrText, ok := recognizeScreenshotText(uploadedBytes)
	if !ok {
		t.Fatal("OCR failed on uploaded AI PNG")
	}
	if !strings.Contains(ocrText, "TIMEOUT") {
		t.Errorf("unredacted public text missing from uploaded PNG: %q", ocrText)
	}
	if strings.Contains(ocrText, "SECRET") || strings.Contains(ocrText, "88421") {
		t.Errorf("redacted secret leaked into AI translation upload PNG: %q", ocrText)
	}
}

func TestTranslationLocalizationsCompleteAndValidPlist(t *testing.T) {
	const stringsPath = "locales/zh-Hans.lproj/Localizable.strings"
	raw, err := os.ReadFile(stringsPath)
	if err != nil {
		t.Fatalf("read %s: %v", stringsPath, err)
	}
	content := string(raw)
	requiredKeys := []string{
		`"Translation" = `,
		`"Translate Text" = `,
		`"Translate Text…" = `,
		`"SnipTick Translation" = `,
		`"SnipTick Dev Translation" = `,
		`"Default Target Language" = `,
		`"Target Language" = `,
		`"Auto" = `,
		`"%s · Auto" = `,
		`"Auto (Follow App Language)" = `,
		`"Auto Detect" = `,
		`"Detecting…" = `,
		`"Translating…" = `,
		`"Pin Translation" = `,
		`"Unpin Translation" = `,
		`"Compare" = `,
		`"Copy Translation" = `,
		`"No translatable text found." = `,
		`"AI Settings" = `,
		`"Open AI Settings" = `,
		`"Open AI Settings…" = `,
		`"Check AI Settings…" = `,
		`"AI Not Configured" = `,
		`"AI Connection Required" = `,
		`"AI Authorization Failed" = `,
		`"AI Quota Reached" = `,
		`"AI Model Unavailable" = `,
		`"Translation Failed" = `,
		`"Connect and verify an AI provider in Settings to translate screenshots." = `,
		`"Your AI connection authorization failed or expired. Check AI settings and try again." = `,
		`"The AI provider reported a usage limit or insufficient quota." = `,
		`"The selected AI model couldn’t process this screenshot. Check AI settings." = `,
		`"Translation timed out or couldn’t connect. Please try again." = `,
		`"Translation sends locally recognized text to your AI provider. If text recognition fails, the selected image is sent instead." = `,
		`"AI Service" = `,
		`"Simplified Chinese" = `,
		`"Traditional Chinese" = `,
		`"English" = `,
		`"Japanese" = `,
		`"Korean" = `,
		`"French" = `,
		`"German" = `,
		`"Spanish" = `,
	}
	for _, want := range requiredKeys {
		if !strings.Contains(content, want) {
			t.Errorf("zh-Hans Localizable.strings missing %s", want)
		}
	}

	if out, err := exec.Command("/usr/bin/plutil", "-lint", stringsPath).CombinedOutput(); err != nil {
		t.Fatalf("plutil -lint %s failed: %v (%s)", stringsPath, err, strings.TrimSpace(string(out)))
	}
}

func TestTranslationTargetSwitchingPersistsAndCloseResetsState(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "SnipTick", "preferences.json")
	a := snipTick{
		prefs:     defaultPreferences(),
		prefsPath: prefsPath,
		translation: &translationController{
			png:          testCopyPNG(0, 40, 40),
			pinned:       true,
			showOriginal: true,
			result:       aiTranslation{HasText: true, SourceLanguage: "en", TargetLanguage: "zh-Hans", SourceText: "Hi", Translation: "你好"},
		},
	}

	a.translation.owner = &a
	a.setTranslationTarget(translationTargetJa)
	loaded, err := loadPreferences(prefsPath)
	if err != nil {
		t.Fatalf("loadPreferences after setTranslationTarget: %v", err)
	}
	if loaded.TranslationTarget != translationTargetJa {
		t.Fatalf("saved TranslationTarget = %q; want %q", loaded.TranslationTarget, translationTargetJa)
	}

	a.transientTranslation().closeTranslationCard()
	if len(a.translation.png) != 0 || a.translation.pinned || a.translation.showOriginal || a.translation.result.HasText {
		t.Fatalf("closeTranslationCard did not reset state cleanly: %+v", a.translation)
	}
}

func TestTranslationTextCandidate(t *testing.T) {
	if translationTextCandidate("short") {
		t.Fatal("short OCR output should use image fallback")
	}
	if !translationTextCandidate("This is a sufficiently long OCR paragraph that can be translated as plain text.") {
		t.Fatal("normal OCR paragraph should use text translation")
	}
	if translationTextCandidate(strings.Repeat("x", 12001)) {
		t.Fatal("oversized OCR output should use image fallback")
	}
}

func TestStreamedTranslationLanguageLabels(t *testing.T) {
	const en = "The network connection was interrupted. Please try again later."
	const zh = "网络连接已中断，请稍后再试。"
	for _, tc := range []struct{ locale, source, translated, src, dst string }{
		{"zh-Hans", en, zh, "en", "zh-Hans"}, {"zh-Hans", zh, en, "zh-Hans", "en"},
		{"en", en, zh, "en", "zh-Hans"}, {"en", zh, en, "zh-Hans", "en"},
	} {
		req := aiTranslationRequest{Target: translationTargetAuto, AppLocale: tc.locale, SourceText: tc.source}
		got, _, err := req.streamedTranslation(tc.translated)
		if err != nil || got.SourceLanguage != tc.src || got.TargetLanguage != tc.dst {
			t.Errorf("%+v: %+v %v", tc, got, err)
		}
	}
}

func TestTranslationTargetChangesReuseSource(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "prefs.json")}
	card := a.transientTranslation()
	const original = "The network connection was interrupted. Please try again later."
	calls := 0
	read := func(context.Context, byte, []byte) ocrResult {
		calls++
		return ocrResult{OK: true, Text: original}
	}
	first := card.translationRequest("zh-Hans")
	first.SourceReady = func(text, language string) { card.result.SourceText = text; card.result.SourceLanguage = language }
	if err := first.resolveTranslationSource(context.Background(), nil, read); err != nil {
		t.Fatal(err)
	}
	if card.result.SourceLanguage != "en" {
		t.Fatalf("missing initial source: %+v", card.result)
	}
	for _, target := range []translationTarget{translationTargetJa, translationTargetZhHans, translationTargetAuto} {
		card.changeTranslationTarget(target)
		card.clearTranslationOutput()
		card.loading = true
		view := ui.NewTester(card.translationCardView, translationWindowWidth, 320)
		if !view.HasText(localizedLanguageDisplay("en")) || view.HasText(localized("Detecting…")) {
			t.Fatalf("source reset while waiting: %v", view.Texts())
		}
		req := card.translationRequest("zh-Hans")
		if err := req.resolveTranslationSource(context.Background(), nil, read); err != nil {
			t.Fatal(err)
		}
		if req.SourceText != original || req.SourceLanguage != "en" || req.Target != target || calls != 1 {
			t.Fatalf("source was not reused for %s, OCR calls=%d", target, calls)
		}
		card.result.HasText = true
		card.result.Translation = "partial"
	}
	card.prepareTranslationCard([]byte("new screenshot"), 1, translationRect{})
	if card.result.SourceLanguage != "" || card.result.SourceText != "" {
		t.Fatal("source leaked into a new capture")
	}
	card.result = aiTranslation{SourceLanguage: "ja", SourceText: "sample"}
	card.closeTranslationCard()
	if card.result.SourceLanguage != "" || card.result.SourceText != "" {
		t.Fatal("source retained after close")
	}
}

func TestRetranslationResetsPreviousStream(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	c := a.transientTranslation()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.cancel = cancel
	c.loading = true
	c.showOriginal = true
	c.result = aiTranslation{HasText: true, Translation: "旧译文"}
	old := c.requestID
	a.transientTranslation().startTranslationRequest()
	if ctx.Err() == nil || c.requestID == old || c.result.HasText || c.result.Translation != "" {
		t.Fatal("old stream still active")
	}
	if !c.showOriginal {
		t.Fatal("retranslation lost this card's comparison mode")
	}
	next := c.requestID
	a.transientTranslation().closeTranslationCard()
	if c.requestID == next {
		t.Fatal("close did not invalidate pending callbacks")
	}
}

type translationRPCWriter struct{ io.Writer }

func (translationRPCWriter) Close() error { return nil }

func TestCodexTranslationRequiresFinalMessage(t *testing.T) {
	const prefix = `{"id":1,"result":{}}
{"method":"item/agentMessage/delta","params":{"delta":"你"}}
`
	const end = `{"method":"turn/completed","params":{"turn":{"status":"completed"}}}`
	for _, tc := range []struct{ name, completed, want string }{
		{"authoritative", `{"method":"item/completed","params":{"item":{"type":"agentMessage","text":"你好"}}}`, "你好"},
		{"missing", "", ""},
		{"empty", `{"method":"item/completed","params":{"item":{"type":"agentMessage","text":""}}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := aiCodexRPC{in: translationRPCWriter{io.Discard}, scanner: bufio.NewScanner(strings.NewReader(prefix + tc.completed + "\n" + end))}
			var progress string
			got, err := rpc.runTextTurn(aiModel{}, "", "", nil, func(s string) { progress += s }, "thread")
			if progress != "你" || got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("progress=%q got=%q err=%v", progress, got, err)
			}
		})
	}
}

func TestTranslationTruncatedFallbackAndImageMIME(t *testing.T) {
	const body = `{"has_text":true,"translation":"半句"}`
	for _, tc := range []struct {
		protocol aiProtocol
		wire     string
	}{
		{aiCompletions, `{"choices":[{"finish_reason":"length","message":{"content":%q}}]}`},
		{aiResponses, `{"status":"incomplete","output":[{"content":[{"text":%q}]}]}`},
		{aiMessages, `{"stop_reason":"max_tokens","content":[{"text":%q}]}`},
		{aiGemini, `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":%q}]}}]}`},
	} {
		t.Run(string(tc.protocol), func(t *testing.T) {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept") == "text/event-stream" {
					w.WriteHeader(400)
					return
				}
				raw, _ := io.ReadAll(r.Body)
				if bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(buf.Bytes()))) && !bytes.Contains(raw, []byte("image/jpeg")) {
					t.Error("JPEG missing MIME")
				}
				fmt.Fprintf(w, tc.wire, body)
			}))
			defer srv.Close()
			api := aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: tc.protocol}, client: aiHTTPClient}
			req := aiTranslationRequest{SourceText: "Please translate this.", Progress: func(string) { t.Error("unexpected progress") }}
			if _, _, err := api.translateText(context.Background(), aiModel{ID: "test"}, req); !errors.Is(err, errAIOutput) {
				t.Errorf("fallback=%v", err)
			}
			if _, _, err := api.translate(context.Background(), aiModel{ID: "test"}, buf.Bytes(), req); !errors.Is(err, errAIOutput) {
				t.Errorf("image=%v", err)
			}
		})
	}
}

func TestNewTranslationsStartPinned(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	a.prefs.CaptureSound = false
	first := a.transientTranslation()
	first.prepareTranslationCard([]byte("first"), 1, translationRect{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first.cancel, first.loading = cancel, true
	view := ui.NewTester(first.translationCardView, translationWindowWidth, 320)
	if _, ok := view.Find(localized("Unpin Translation")); !ok || !first.pinned || a.translation != nil {
		t.Fatal("translation should already be pinned while loading")
	}

	second := a.transientTranslation()
	second.prepareTranslationCard([]byte("second"), 2, translationRect{})
	if first == second || len(a.translationPins) != 2 || ctx.Err() != nil || string(first.png) != "first" {
		t.Fatal("new selection replaced or cancelled the first translation")
	}
	if err := view.Click(localized("Unpin Translation")); err != nil {
		t.Fatal(err)
	}
	if first.pinned || a.translation != first || ctx.Err() != nil {
		t.Fatal("unpin should keep the active request and make the window reusable")
	}
	reused := a.transientTranslation()
	reused.prepareTranslationCard([]byte("third"), 3, translationRect{})
	reused.startTranslationRequest()
	if reused != first || !reused.pinned || a.translation != nil || ctx.Err() == nil || !second.pinned {
		t.Fatal("replacement should cancel only the temporary request and restore default pinning")
	}
	reused.closeTranslationCard()
	if len(a.translationPins) != 1 || string(second.png) != "second" {
		t.Fatal("closing the reused window should preserve the other pin")
	}
	a.shutdownTranslation()
}

func TestPinnedTranslationCardsAreIndependent(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "prefs.json")}
	a.prefs.CaptureSound = false
	first := a.transientTranslation()
	first.png = []byte("first")
	first.target = translationTargetJa
	first.result = aiTranslation{HasText: true, Translation: "こんにちは"}
	first.anchor = translationRect{10, 20, 100, 100}
	firstView := ui.NewTester(first.translationCardView, translationWindowWidth, 320)
	click := func(view *ui.Tester, label string) {
		t.Helper()
		if err := view.Click(localized(label)); err != nil {
			t.Fatal(err)
		}
	}
	click(firstView, "Pin Translation")
	second := a.transientTranslation()
	second.png = []byte("second")
	second.result = aiTranslation{HasText: true, Translation: "second result"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	second.cancel = cancel
	second.loading = true
	second.toggleTranslationPin()
	third := a.transientTranslation()
	if len(a.translationPins) != 2 || third.pinned || first == second || second == third || first == third || third != a.transientTranslation() {
		t.Fatal("expected two independent pins and one reusable card")
	}
	third.startTranslationRequest()
	if ctx.Err() != nil || !second.loading || string(first.png) != "first" || first.anchor.X != 10 || first.result.Translation != "こんにちは" {
		t.Fatal("new request disturbed an existing pin")
	}
	old := writeTranslationClipboard
	defer func() { writeTranslationClipboard = old }()
	var copied string
	writeTranslationClipboard = func(text string) clipboardResult { copied = text; return clipboardCopied }
	click(firstView, "Copy")
	if copied != "こんにちは" || !second.copiedAt.IsZero() || !third.copiedAt.IsZero() {
		t.Fatal("copy targeted the wrong window")
	}
	first.changeTranslationTarget(translationTargetEn)
	if first.target != translationTargetEn || second.target == translationTargetEn || ctx.Err() != nil {
		t.Fatal("language switch escaped the selected card")
	}
	click(firstView, "Close")
	if len(a.translationPins) != 1 || ctx.Err() != nil || a.translation != third || !second.pinned {
		t.Fatal("closing first pin affected a sibling")
	}
	second.toggleTranslationPin()
	if a.transientTranslation() != second || second.pinned || len(a.translationPins) != 0 || ctx.Err() != nil {
		t.Fatal("unpin should preserve the card and its active request")
	}
	a.shutdownTranslation()
	if ctx.Err() == nil {
		t.Fatal("shutdown left the request active")
	}
}

func TestTranslationCardOffset(t *testing.T) {
	visible := translationRect{0, 0, 1440, 900}
	first := translationRect{120, 500, 384, 156}
	second := offsetTranslationCard(first, visible, []translationRect{first})
	third := offsetTranslationCard(first, visible, []translationRect{first, second})
	if first == second || second == third || first == third {
		t.Fatal("repeated translation hid a pinned header")
	}
}

func TestTranslationDefaultAndCardTargetsAreIndependent(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "prefs.json")}
	a.translation = &translationController{owner: &a, target: translationTargetJa, pinned: true, requestID: 3, result: aiTranslation{Translation: "こんにちは"}}
	a.setTranslationTarget(translationTargetEn)
	if a.translation.target != translationTargetJa || a.translation.requestID != 3 || a.translation.result.Translation != "こんにちは" || a.prefs.TranslationTarget != translationTargetEn {
		t.Fatal("default changed existing card")
	}
	a.translation.changeTranslationTarget(translationTargetEn)
	if a.translation.target != translationTargetEn {
		t.Fatal("explicit card selection ignored")
	}
	req := aiTranslationRequest{Target: translationTargetAuto, AppLocale: "zh-Hans"}
	if !strings.Contains(req.prompt(promptTextStream), "Chinese (Simplified or Traditional), translate into English") {
		t.Fatal(req.prompt(promptTextStream))
	}
}

func TestTranslationRecentReadFailure(t *testing.T) {
	a := snipTick{}
	item := &recentCaptureItem{record: recentCaptureRecord{ID: "missing"}}
	a.recent.items = []*recentCaptureItem{item}
	a.translateRecentCapture(item)
	if !a.recent.feedbackFailed || a.recent.feedbackID != "missing" || a.recent.feedbackText == "" {
		t.Fatal("no read failure feedback")
	}
}

func TestCodexFailedPreparationCleansDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
read -r account
echo '{"id":2,"result":{"account":{"type":"chatgpt","email":"test@example.org"}}}'
read -r thread
echo '{"id":3,"error":{"message":"unavailable"}}'
read -r wait
`
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p := (aiCodexBackend{email: "test@example.org"}).prepare(aiModel{ID: "test"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := p.detect(ctx, aiModel{}, nil); !errors.Is(err, errAIConnect) {
		t.Fatalf("got %v", err)
	}
	if paths, _ := filepath.Glob(filepath.Join(dir, "sniptick-codex-*")); len(paths) > 0 {
		t.Fatalf("leaked %v", paths)
	}
}

func TestScanReleaseBeforeDetection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := snipTick{redactionCodex: &aiCodexPreparation{ctx: ctx, cancel: cancel}}
	a.prefs.AIConnections = []aiConnection{{ID: "test", Protocol: aiCodex, Model: "test"}}
	a.prefs.ActiveAIConnection = "test"
	analyzer, ok := a.currentAIAnalyzer()
	if !ok || a.redactionCodex != nil {
		t.Fatal("preparation not transferred")
	}
	analyzer.release()
	if ctx.Err() == nil {
		t.Fatal("scan left Codex running")
	}
}

func TestTranslationComparisonHover(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	tr := &translationController{owner: &a, showOriginal: true, manualHeight: 360}
	a.translation = tr
	tr.result = aiTranslation{HasText: true, SourceText: "First\nSecond\nThird\nFourth\nFifth\nSixth", Translation: "第一\n第二\n第三\n第四\n第五\n第六"}
	v := ui.NewTesterWith(tr.translationCardView, translationWindowWidth, 450, ui.TesterOptions{Now: time.Now()})
	v.Advance(time.Millisecond)
	hover := func(text string, expected int) {
		r, ok := v.Find(text)
		if !ok {
			t.Fatalf("missing %s: %v", text, v.Texts())
		}
		v.Move(r.X+5, r.Y+5)
		v.Advance(10 * time.Millisecond)
		if tr.comparison.hover != expected {
			t.Fatalf("hover %s: got %d at %+v, source %+v", text, tr.comparison.hover, r, tr.comparison.source)
		}
	}
	hover("First", -1)
	hover("第六", 6)
	v.Advance(250 * time.Millisecond)
	if tr.comparison.source.Y != 0 {
		t.Fatal("short hover scrolled")
	}
	v.Advance(70 * time.Millisecond)
	for i := 0; i < 20; i++ {
		v.Advance(20 * time.Millisecond)
	}
	if tr.comparison.source.Y <= 0 || tr.comparison.target.Y != 0 {
		t.Fatalf("unexpected scroll: %+v", tr.comparison)
	}
	if a, b := translationParagraphs("One\nTwo", "一二"); a != nil || b != nil {
		t.Fatal("mismatched lines paired")
	}
}

func TestTranslationComparePreference(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "preferences.json")}
	newCard := func(app *snipTick) *translationController {
		card := app.transientTranslation()
		card.prepareTranslationCard(nil, 0, translationRect{})
		card.result = aiTranslation{HasText: true, SourceText: "Hello", Translation: "你好"}
		return card
	}
	first := newCard(&a)
	if first.comparing() {
		t.Fatal("new installations should show only the translation")
	}
	view := ui.NewTester(first.translationCardView, translationWindowWidth, 480)
	previous := newCard(&a)
	for _, enabled := range []bool{true, false} {
		if err := view.Click(localized("Compare")); err != nil {
			t.Fatal(err)
		}
		view.Advance(300 * time.Millisecond)
		if previous.comparing() == enabled || previous.result.Translation != "你好" {
			t.Fatal("toggling Compare changed an existing card")
		}
		previous = newCard(&a)
		if previous.comparing() != enabled {
			t.Fatal("new card did not inherit Compare")
		}
		saved, err := loadPreferences(a.prefsPath)
		if err != nil {
			t.Fatal(err)
		}
		if newCard(&snipTick{prefs: saved}).comparing() != enabled {
			t.Fatal("Compare did not survive preferences reload")
		}
	}
}

func TestTranslationCompareKeepsReadingPosition(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "preferences.json")}
	tr := &translationController{owner: &a}
	a.translation = tr
	tr.result = aiTranslation{HasText: true, SourceText: strings.Repeat("First\n\nSecond\n\n", 12), Translation: strings.Repeat("第一\n\n第二\n\n", 12)}
	v := ui.NewTesterWith(tr.translationCardView, translationWindowWidth, 800, ui.TesterOptions{Now: time.Now()})
	base := tr.measureDesiredTranslationCardHeight(nil)
	tr.comparison.target.Y = 130
	v.Advance(time.Millisecond)
	for _, open := range []bool{true, false} {
		if err := v.Click(localized("Compare")); err != nil {
			t.Fatal(err)
		}
		v.Advance(85 * time.Millisecond)
		if f := tr.comparison.reveal; f <= 0 || f >= 1 {
			t.Fatalf("missing intermediate fade open=%v fraction=%v", open, f)
		}
		if tr.comparison.target.Y != 130 {
			t.Fatal("translation moved during transition")
		}
		v.Advance(250 * time.Millisecond)
		if tr.showOriginal != open || tr.comparison.target.Y != 130 {
			t.Fatalf("open=%v scroll=%v", tr.showOriginal, tr.comparison.target.Y)
		}
		if (tr.measureDesiredTranslationCardHeight(nil) > base) != open {
			t.Fatal("unexpected comparison height")
		}
	}
}

func TestComparisonEnglishReflow(t *testing.T) {
	raw := "Getting Started\nThis is a long sentence that was\nbroken across several lines by OCR.\n\n1. First item\n2. Second item\n\nKeep the original\n- list entry"
	want := "Getting Started\nThis is a long sentence that was broken across several lines by OCR.\n\n1. First item\n2. Second item\n\nKeep the original\n- list entry"
	if got, _ := comparisonSource(aiTranslation{SourceLanguage: "en-US", SourceText: raw}); got != want {
		t.Fatalf("reflow: %q", got)
	}
	if got, _ := comparisonSource(aiTranslation{SourceLanguage: "de", SourceText: raw}); got != raw {
		t.Fatal("non-English transcript changed")
	}
}

func TestStreamingTranslationScrollFollow(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	tr := &translationController{owner: &a, loading: true, manualHeight: 320}
	tr.result = aiTranslation{HasText: true, Translation: strings.Repeat("line\n", 30)}
	v := ui.NewTester(tr.translationCardView, translationWindowWidth, 450)
	s := &tr.comparison.target
	appendLines := func() { tr.result.Translation += strings.Repeat("next\n", 5); v.Advance(time.Millisecond) }
	bottom := func() {
		t.Helper()
		if s.MaxY <= 0 || s.Y != s.MaxY {
			t.Fatalf("not following: %v/%v", s.Y, s.MaxY)
		}
	}
	bottom()
	appendLines()
	bottom()
	v.Scroll(190, 160, 0, -100)
	paused := s.Y
	if paused >= s.MaxY {
		t.Fatal("manual scroll ignored")
	}
	appendLines()
	if s.Y != paused {
		t.Fatalf("manual position lost: %v -> %v", paused, s.Y)
	}
	v.Scroll(190, 160, 0, 5000)
	appendLines()
	bottom()
	tr.loading = false
	appendLines()
	bottom()
	v.Scroll(190, 160, 0, -100)
	v.Advance(time.Second)
	if s.Y >= s.MaxY {
		t.Fatal("completed translation pulled reader back")
	}
}

func TestCompareStreamingPanesScrollIndependently(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	tr := &translationController{owner: &a, loading: true, manualHeight: 400, showOriginal: true, stream: &translationStream{}}
	tr.result = aiTranslation{HasText: true, SourceLanguage: "en", SourceText: strings.Repeat("A long sentence starts here\nand ends here.\n", 25), Translation: strings.Repeat("第一段译文。\n", 40)}
	v := ui.NewTester(tr.translationCardView, translationWindowWidth, 500)
	advance := func() {
		for i := 0; i < 35; i++ {
			v.Advance(20 * time.Millisecond)
		}
	}
	advance()
	v.Scroll(170, 95, 0, 90)
	y := tr.comparison.source.Y
	old := tr.comparison.target.MaxY
	tr.result.Translation += strings.Repeat("追加译文。\n", 15)
	advance()
	if y <= 0 || tr.comparison.source.Y != y || tr.comparison.target.Y <= old || tr.comparison.target.Y != tr.comparison.target.MaxY {
		t.Fatalf("source=%v -> %v target=%v -> %v/%v", y, tr.comparison.source.Y, old, tr.comparison.target.Y, tr.comparison.target.MaxY)
	}
}

func TestComparisonHoverAfterEnglishReflow(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	tr := &translationController{owner: &a, showOriginal: true, manualHeight: 400}
	tr.result = aiTranslation{HasText: true, SourceLanguage: "en", SourceText: "The first paragraph is\nwrapped across two lines.\nAnother paragraph.", Translation: "第一段\n分成两行。\n另一段。"}
	if raw, _ := translationParagraphs(tr.result.SourceText, tr.result.Translation); len(raw) != 3 {
		t.Fatal("expected three original line pairs")
	}
	v := ui.NewTester(tr.translationCardView, translationWindowWidth, 500)
	v.Advance(time.Millisecond)
	for _, tc := range []struct {
		text  string
		index int
	}{{"The first paragraph is wrapped across two lines.", -1}, {"第一段\n分成两行。", 1}, {"另一段。", 2}} {
		r, ok := v.Find(tc.text)
		if !ok {
			t.Fatalf("missing %q in %v", tc.text, v.Texts())
		}
		v.Move(r.X+4, r.Y+4)
		v.Advance(20 * time.Millisecond)
		if tr.comparison.hover != tc.index {
			t.Fatalf("hover %q: got %d, want %d", tc.text, tr.comparison.hover, tc.index)
		}
	}
}

func TestComparisonOCRListAlignment(t *testing.T) {
	// The translation inserts a blank after the heading and joins the
	// continuation of item four. Neither change should shift item five.
	src := []string{
		"Markup, redaction, previews, recent captures, and OCR",
		"• Mark up with shapes and text.",
		"• Hide sensitive details.",
		"• Work from the preview.",
		"• Pin screenshots for comparison. Resize with a corner, scroll wheel, or pinch.\nDouble-click to switch between actual pixels and the default size. Hold C while moving to disable snapping.",
		"• Drag images as files.",
		"• Manage pins.",
		"• Reopen today's captures.",
		"• Copy text from an image.",
		"▶ See the preview card and text recognition window",
	}
	dst := []string{
		"標註、遮蔽、預覽、最近擷取項目與 OCR",
		"\n• 使用形狀和文字進行標註。",
		"• 隱藏敏感資訊。",
		"• 從預覽繼續操作。",
		"• 釘選螢幕截圖以進行比較。按兩下可在實際像素大小與預設大小之間切換。移動時按住 C 可停用貼齊。",
		"• 將影像作為檔案拖曳。",
		"• 管理釘選項目。",
		"• 重新開啟今天的擷取項目。",
		"• 從影像複製文字。",
		"▶ 查看預覽卡片與文字辨識視窗",
	}
	r := aiTranslation{SourceLanguage: "en", HasText: true, SourceText: strings.Join(src, "\n"), Translation: strings.Join(dst, "\n")}
	source, starts := comparisonSource(r)
	a, b := comparisonParagraphs(r, source, starts)
	if len(a) != 10 || len(b) != 10 {
		t.Fatalf("expected title, eight items and link, got %d/%d", len(a), len(b))
	}
	for i := range src {
		if a[i] != src[i] || b[i] != dst[i] {
			t.Fatalf("pair %d: %q / %q", i, a[i], b[i])
		}
	}
	app := snipTick{prefs: defaultPreferences()}
	tr := &translationController{owner: &app, result: r, showOriginal: true, manualHeight: 680}
	v := ui.NewTester(tr.translationCardView, translationWindowWidth, 760)
	v.Advance(time.Millisecond)
	for _, tc := range []struct {
		text  string
		index int
	}{{dst[4], 5}, {dst[5], 6}} {
		box, ok := v.Find(tc.text)
		if !ok {
			t.Fatalf("missing %q", tc.text)
		}
		v.Move(box.X+5, box.Y+5)
		v.Advance(time.Millisecond)
		if tr.comparison.hover != tc.index {
			t.Fatalf("hover %q got %d", tc.text, tr.comparison.hover)
		}
	}
}

func TestComparisonIndependentBlankLines(t *testing.T) {
	src, dst := "Title\nFirst.\nSecond.", "标题\n\n第一段。\n第二段。"
	a, b := translationParagraphs(src, dst)
	if len(a) != 3 || len(b) != 3 || strings.Join(a, "\n") != src || strings.Join(b, "\n") != dst {
		t.Fatalf("lost paragraph spacing: %q / %q", a, b)
	}
}

func TestTranslationOCRRouting(t *testing.T) {
	const mixed = "部署失败：API token expired.\n请勿执行 git reset --hard"
	const korean = "무료 체험은 7일 후 종료됩니다."
	const english = "Your changes have been saved."
	const joined = "Do not run git reset--hard."
	const spaced = "Do not run git reset --hard."
	for _, tc := range []struct {
		name, text string
		score      float32
		kind       byte
		retry      string
		confidence float32
		want       string
	}{
		{"clean", english, 1, 0, "", 0, english},
		{"mixed", mixed, 1, 0, "", 0, mixed},
		{"korean", "早豆 利計号7号享吾豆哥 。\n号合L", 0.6, ocrAutomatic, korean, 1, korean},
		{"missing", "", 0, ocrAutomatic, korean, 1, korean},
		{"lost Chinese negation", mixed, 0.5, ocrAutomatic, "EM: API token expired.\nI git reset hard", 1, ""},
		{"lost line", joined + "\n" + english, 1, ocrLatin, spaced, 1, joined + "\n" + english},
		{"both unreliable", english, 0.3, ocrAutomatic, english, 0.5, ""},
		{"retry timed out", english, 0.3, ocrAutomatic, "", 0, ""},
		{"literal", "copy foo--bar.txt", 1, ocrLatin, "copy foo --bar.txt", 1, "copy foo--bar.txt"},
		{"url", "https://example.org/my-app--no-cache", 1, ocrLatin, "https://example.org/my-app --no-cache", 1, "https://example.org/my-app--no-cache"},
		{"changed command", joined, 1, ocrLatin, "Do not run git reset --soft.", 1, joined},
		{"flag", joined, 1, ocrLatin, spaced, 1, spaced},
		{"preserve on timeout", joined, 1, ocrLatin, "", 0, joined},
		{"reject partial", joined, 1, ocrLatin, "run", 1, joined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			got := translationOCR(ocrResult{OK: tc.text != "", Text: tc.text, Confidence: tc.score}, func(kind byte) ocrResult {
				calls++
				if kind != tc.kind {
					t.Fatalf("unexpected retry %d", kind)
				}
				return ocrResult{OK: tc.retry != "", Text: tc.retry, Confidence: tc.confidence}
			})
			if got.Text != tc.want || got.OK != (tc.want != "") || (calls == 1) != (tc.kind != 0) {
				t.Fatalf("got %+v, calls=%d", got, calls)
			}
		})
	}
}

func TestTranslationOCRFallbackAndCancellation(t *testing.T) {
	for _, cancelDuringRead := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		req := aiTranslationRequest{SourceReady: func(string, string) { t.Fatal("unusable transcript published") }}
		err := req.resolveTranslationSource(ctx, nil, func(_ context.Context, kind byte, _ []byte) ocrResult {
			if kind != ocrTranslation {
				t.Fatalf("wrong OCR kind %d", kind)
			}
			if cancelDuringRead {
				cancel()
			}
			return ocrResult{}
		})
		cancel()
		if (cancelDuringRead && !errors.Is(err, context.Canceled)) || (!cancelDuringRead && err != nil) || req.SourceText != "" || req.SourceLanguage != "" {
			t.Fatalf("err=%v source=%q", err, req.SourceText)
		}
	}
}

func TestMixedEnglishCorrection(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		accept        bool
	}{
		{"APl token expired", "API token expired", true},
		{"git reset--hard", "git reset --hard", true},
		{"my-app--no-cache", "my-app --no-cache", true},
		{"my-app--no-cache", "my-app--no-cache", false},
		{"foo--bar", "foo --bar", false},
		{"git reset --hara", "git reset --hard", false},
		{"my-app--no-cache", "my-app --no-store", false},
		{"APl.json", "API.json", true},
		{"https://example.com/APl", "https://example.com/API", true},
		{"APl token expired", "API token expired.", false},
		{"APl token expired", "API expired", false},
		{"APl token expired", "API token renewed", false},
		{"git reset--hard", "• git reset --hard", false},
		{"git reset--hard", "git reset --soft", false},
		{"config.json", "Config.json", false},
		{"my--file.txt", "my --file.txt", false},
		{"https://example.com/a--b", "https://example.com/a --b", false},
		{"https://example.com/APl", "https://example.org/API", false},
		{"ABlog", "ABIog", false},
	} {
		if safeEnglishCorrection(tc.before, tc.after) != tc.accept {
			t.Errorf("%q -> %q", tc.before, tc.after)
		}
	}
}

func TestMixedEnglishOffsetsAndFallback(t *testing.T) {
	const text = "第一行：git reset--hard。\n第二行：APl token expired.\n保留 config.json"
	makeBase := func() ocrResult {
		result := ocrResult{OK: true, Text: text, Confidence: 1}
		for _, s := range []string{"git reset--hard", "APl token expired", "config.json"} {
			result.Segments = append(result.Segments, englishSegment{Offset: strings.Index(text, s), Text: s, PNG: []byte(s)})
		}
		return result
	}
	for _, confidence := range []float32{0, 0.5, 1} {
		calls := 0
		got := refineEnglish(makeBase(), func(png []byte) ocrResult {
			calls++
			output := map[string]string{"git reset--hard": "git reset --hard", "APl token expired": "API token expired"}[string(png)]
			if output == "" {
				t.Fatal("unexpected crop")
			}
			return ocrResult{OK: confidence != 0, Confidence: confidence, Text: output}
		})
		want := text
		if confidence == 1 {
			want = "第一行：git reset --hard。\n第二行：API token expired.\n保留 config.json"
		}
		if got.Text != want || calls != 2 || got.Segments != nil {
			t.Fatalf("score=%v calls=%d got=%+v", confidence, calls, got)
		}
	}
}

func TestTranslationLongTextScreenChange(t *testing.T) {
	text := strings.Repeat("Long translated paragraph with wrapped words. ", 40)
	card := &translationController{result: aiTranslation{HasText: true, Translation: text}, stream: &translationStream{shown: len(text)}}
	large := translationRect{0, 32, 1440, 860}
	small := translationRect{-720, -120, 720, 380}
	if got := card.cardHeightForScreen(512, large); got != translationMaxCardHeight {
		t.Fatalf("large screen height %d", got)
	}
	wide := card.stream.measuredHeight
	card.comparison.reveal = 1
	if got := card.cardHeightForScreen(320, small); got != 356 || card.stream.measuredHeight <= wide {
		t.Fatalf("small screen height %d, wrapping %v -> %v", got, wide, card.stream.measuredHeight)
	}
	card.manualHeight = 700
	if card.cardHeightForScreen(512, small) != 356 || card.cardHeightForScreen(512, large) != 700 {
		t.Fatal("manual height should fit the current display and recover on return")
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

func TestTranslationTextOnlySettings(t *testing.T) {
	a := snipTick{prefs: defaultPreferences(), prefsPath: filepath.Join(t.TempDir(), "preferences.json")}
	view := ui.NewTester(a.translationSettingsView, 680, 820)
	if a.prefs.TranslationTextOnly {
		t.Fatal("image fallback should remain available by default")
	}
	for _, enabled := range []bool{true, false} {
		toggle, found := view.AccessByRole(ui.RoleSwitch, localized("Send Text Only"))
		if !found {
			t.Fatal("missing text-only switch")
		}
		view.ClickAt(toggle.Bounds.X+toggle.Bounds.W/2, toggle.Bounds.Y+toggle.Bounds.H/2)
		saved, err := loadPreferences(a.prefsPath)
		if err != nil || saved.TranslationTextOnly != enabled {
			t.Fatalf("saved text-only=%v, want %v, err=%v", saved.TranslationTextOnly, enabled, err)
		}
		if view.HasText(localized("Your Mac recognizes text locally. Only the recognized text is sent to your AI provider. If recognition fails, translation stops.")) != enabled {
			t.Fatal(view.Texts())
		}
	}
}

func TestTranslationTextOnlyRequests(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	a.prefs.TranslationTextOnly = true
	card := a.transientTranslation()
	card.target = translationTargetZhHans
	png := testCopyPNG(0, 48, 32)
	ctx := context.Background()
	model := aiModel{ID: "test"}
	const original = "Downstream timeout"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		n := calls.Add(1)
		if n == 4 {
			if !bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(prepareTranslationImage(png)))) {
				t.Error("default image fallback missing")
			}
		} else if !bytes.Contains(body, []byte(original)) || bytes.Contains(body, []byte("image_url")) || bytes.Contains(body, []byte("base64")) {
			t.Error("expected text-only request")
		}
		switch n {
		case 1:
			w.WriteHeader(503)
		case 2:
			w.WriteHeader(400) // Reject streaming on retry.
		default:
			writeAICompletion(w, `{"has_text":true,"source_language":"en","target_language":"zh-Hans","source_text":"Downstream timeout","translation":"下游服务超时"}`)
		}
	}))
	defer srv.Close()
	api := aiAPI{connection: aiConnection{Protocol: aiCompletions, Endpoint: srv.URL}, client: aiHTTPClient}
	for _, result := range []ocrResult{{}, {OK: true, Text: "  "}} {
		req := card.translationRequest("zh-Hans")
		err := req.resolveTranslationSource(ctx, png, func(context.Context, byte, []byte) ocrResult { return result })
		if classifyTranslationError(err) != translationErrOCR || !translationErrOCR.allowsRetry() {
			t.Fatalf("OCR failure: %v", err)
		}
		if _, err := req.sendTranslation(ctx, api, model, png); !errors.Is(err, errTranslationOCR) {
			t.Fatalf("unguarded image dispatch: %v", err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("OCR failure sent a request")
	}
	for attempt := 0; attempt < 2; attempt++ {
		card.clearTranslationOutput()
		req := card.translationRequest("zh-Hans")
		req.SourceReady = func(text, lang string) { card.result.SourceText, card.result.SourceLanguage = text, lang }
		req.Progress = func(string) {}
		if err := req.resolveTranslationSource(ctx, png, func(context.Context, byte, []byte) ocrResult {
			if attempt != 0 {
				t.Fatal("retry lost cached text")
			}
			return ocrResult{OK: true, Text: original}
		}); err != nil {
			t.Fatal(err)
		}
		out, err := req.sendTranslation(ctx, api, model, png)
		if attempt == 0 && !errors.Is(err, errAIConnect) || attempt == 1 && (err != nil || out.Translation != "下游服务超时") {
			t.Fatalf("attempt %d: %+v %v", attempt, out, err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("got %d requests", calls.Load())
	}
	a.prefs.TranslationTextOnly = false
	card.result = aiTranslation{}
	if _, err := card.translationRequest("zh-Hans").sendTranslation(ctx, api, model, png); err != nil || calls.Load() != 4 {
		t.Fatalf("default fallback: %v", err)
	}
}

func referenceFlattenOverWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	canvas := image.NewRGBA(b)
	draw.Draw(canvas, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, b, src, b.Min, draw.Over)
	return canvas
}

func TestFlattenTranslationImageMatchesWhiteCanvas(t *testing.T) {
	const w, h = 24, 18
	makeNRGBA := func(withAlpha bool) *image.NRGBA {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		alphas := []uint8{0, 1, 64, 127, 128, 192, 254, 255}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				a := uint8(255)
				if withAlpha {
					a = alphas[(x+y)%len(alphas)]
				}
				m.SetNRGBA(x, y, color.NRGBA{
					R: uint8((x * 11) & 0xff),
					G: uint8((y * 13) & 0xff),
					B: uint8(((x + y) * 7) & 0xff),
					A: a,
				})
			}
		}
		return m
	}
	makeRGBA := func(withAlpha bool) *image.RGBA {
		m := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				a := uint8(255)
				if withAlpha {
					a = uint8(((x*31 + y*17) % 5) * 63)
				}
				r := uint8(uint32((x*11)&0xff) * uint32(a) / 255)
				g := uint8(uint32((y*13)&0xff) * uint32(a) / 255)
				b := uint8(uint32(((x+y)*7)&0xff) * uint32(a) / 255)
				m.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
			}
		}
		return m
	}
	makePaletted := func() *image.Paletted {
		pal := color.Palette{
			color.NRGBA{R: 0, G: 0, B: 0, A: 0},
			color.NRGBA{R: 20, G: 100, B: 220, A: 128},
			color.NRGBA{R: 240, G: 50, B: 10, A: 200},
			color.RGBA{R: 40, G: 60, B: 80, A: 255},
		}
		m := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetColorIndex(x, y, uint8((x+y)%len(pal)))
			}
		}
		return m
	}
	makeNRGBA64 := func() *image.NRGBA64 {
		m := image.NewNRGBA64(image.Rect(0, 0, w, h))
		alphas := []uint16{0, 0x00ff, 0x4000, 0x8000, 0xc000, 0xffff}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetNRGBA64(x, y, color.NRGBA64{
					R: uint16((x * 2500) & 0xffff),
					G: uint16((y * 3500) & 0xffff),
					B: uint16(((x + y) * 1700) & 0xffff),
					A: alphas[(x+y)%len(alphas)],
				})
			}
		}
		return m
	}
	makeRGBA64 := func() *image.RGBA64 {
		m := image.NewRGBA64(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				a := uint16(0xffff)
				if (x+y)%3 == 0 {
					a = 0
				} else if (x+y)%3 == 1 {
					a = 0x8000
				}
				m.SetRGBA64(x, y, color.RGBA64{
					R: uint16(uint32(x*2000) * uint32(a) / 0xffff),
					G: uint16(uint32(y*3000) * uint32(a) / 0xffff),
					B: uint16(uint32((x+y)*1500) * uint32(a) / 0xffff),
					A: a,
				})
			}
		}
		return m
	}
	makeGray := func() *image.Gray {
		m := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetGray(x, y, color.Gray{Y: uint8((x*9 + y*13) & 0xff)})
			}
		}
		return m
	}
	makeGray16 := func() *image.Gray16 {
		m := image.NewGray16(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetGray16(x, y, color.Gray16{Y: uint16((x*1000 + y*2000) & 0xffff)})
			}
		}
		return m
	}

	cases := []struct {
		name  string
		build func() image.Image
	}{
		{"opaque_nrgba", func() image.Image { return makeNRGBA(false) }},
		{"transparent_nrgba", func() image.Image { return makeNRGBA(true) }},
		{"opaque_rgba", func() image.Image { return makeRGBA(false) }},
		{"transparent_rgba", func() image.Image { return makeRGBA(true) }},
		{"transparent_paletted", func() image.Image { return makePaletted() }},
		{"transparent_nrgba64", func() image.Image { return makeNRGBA64() }},
		{"transparent_rgba64", func() image.Image { return makeRGBA64() }},
		{"gray", func() image.Image { return makeGray() }},
		{"gray16", func() image.Image { return makeGray16() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := referenceFlattenOverWhite(tc.build())
			got := flattenTranslationImage(tc.build())
			if got.Bounds() != want.Bounds() {
				t.Fatalf("bounds = %v; want %v", got.Bounds(), want.Bounds())
			}
			b := want.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					gr, gg, gb, ga := got.At(x, y).RGBA()
					wr, wg, wb, wa := want.At(x, y).RGBA()
					if uint8(gr>>8) != uint8(wr>>8) || uint8(gg>>8) != uint8(wg>>8) || uint8(gb>>8) != uint8(wb>>8) || uint8(ga>>8) != uint8(wa>>8) {
						t.Fatalf("pixel (%d,%d) got RGBA8=(%d,%d,%d,%d), want (%d,%d,%d,%d)",
							x, y, gr>>8, gg>>8, gb>>8, ga>>8, wr>>8, wg>>8, wb>>8, wa>>8)
					}
				}
			}
		})
	}
}

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareTranslationImageBehaviorAndTransparentBackground(t *testing.T) {
	t.Run("compressible_opaque_nrgba_converts_to_jpeg", func(t *testing.T) {
		const w, h = 640, 400
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				// Smooth photo-like gradient + gentle noise compresses far better in JPEG than PNG.
				n := uint8(((x*37 + y*73) ^ (x * y)) & 0x0f)
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(min(255, x*255/w+int(n))),
					G: uint8(min(255, y*255/h+int(n/2))),
					B: uint8(min(255, ((x+y)*255)/(w+h)+int(n))),
					A: 255,
				})
			}
		}
		pngBytes := encodeTestPNG(t, img)
		origCopy := bytes.Clone(pngBytes)
		out := prepareTranslationImage(pngBytes)
		if !bytes.Equal(pngBytes, origCopy) {
			t.Fatal("prepareTranslationImage mutated caller input")
		}
		if aiImageMIME(out) != "image/jpeg" {
			t.Fatalf("MIME = %q; want image/jpeg (png=%d B)", aiImageMIME(out), len(pngBytes))
		}
		if len(out) >= len(pngBytes) {
			t.Fatalf("JPEG (%d B) not smaller than PNG (%d B)", len(out), len(pngBytes))
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != w || cfg.Height != h {
			t.Fatalf("decoded JPEG size = %dx%d err=%v; want %dx%d", cfg.Width, cfg.Height, err, w, h)
		}
	})

	t.Run("transparent_background_flattens_to_white", func(t *testing.T) {
		const w, h = 640, 400
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				switch {
				case x < 160:
					// Fully transparent with black RGB channels: must become white, not black.
					img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
				case x < 320:
					// 50% black over white -> mid gray (~128).
					img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 128})
				default:
					// High-entropy opaque patch so PNG is larger than quality-82 JPEG.
					img.SetNRGBA(x, y, color.NRGBA{
						R: uint8((x*7 + y*13 + (x^y)*5) & 0xff),
						G: uint8((x*11 + y*3 + ((x * y) >> 2)) & 0xff),
						B: uint8((x*17 + y*9 + (x ^ (y * 3))) & 0xff),
						A: 255,
					})
				}
			}
		}
		pngBytes := encodeTestPNG(t, img)
		out := prepareTranslationImage(pngBytes)
		if aiImageMIME(out) != "image/jpeg" {
			t.Fatalf("MIME = %q; want image/jpeg (png=%d)", aiImageMIME(out), len(pngBytes))
		}
		decoded, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("decode JPEG: %v", err)
		}
		if decoded.Bounds().Dx() != w || decoded.Bounds().Dy() != h {
			t.Fatalf("bounds = %v; want %dx%d", decoded.Bounds(), w, h)
		}
		// Transparent region must be flattened onto white.
		r, g, b, _ := decoded.At(40, h/2).RGBA()
		if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
			t.Fatalf("transparent background pixel = (%d,%d,%d); want white (~255,255,255)", r>>8, g>>8, b>>8)
		}
		// Semi-transparent 50% black over white must be ~127.
		mr, mg, mb, _ := decoded.At(240, h/2).RGBA()
		for _, ch := range []uint32{mr >> 8, mg >> 8, mb >> 8} {
			if ch < 115 || ch > 140 {
				t.Fatalf("semi-transparent pixel = (%d,%d,%d); want ~127", mr>>8, mg>>8, mb>>8)
			}
		}
	})

	t.Run("compact_flat_png_keeps_original_png", func(t *testing.T) {
		// Crisp high-contrast 2px checkerboard/UI grid compresses tiny in PNG but expands in JPEG.
		img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
		for y := 0; y < 500; y++ {
			for x := 0; x < 800; x++ {
				v := uint8(245)
				if x%8 == 0 || y%8 == 0 {
					v = 20
				}
				img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			}
		}
		pngBytes := encodeTestPNG(t, img)
		out := prepareTranslationImage(pngBytes)
		if !bytes.Equal(out, pngBytes) || &out[0] != &pngBytes[0] {
			t.Fatalf("expected compact PNG (%d B) to be kept unchanged, got %d B", len(pngBytes), len(out))
		}
	})

	t.Run("oversized_over_1600px_keeps_original_png", func(t *testing.T) {
		for _, dims := range [][2]int{{1601, 200}, {200, 1601}} {
			img := image.NewNRGBA(image.Rect(0, 0, dims[0], dims[1]))
			for y := 0; y < dims[1]; y++ {
				for x := 0; x < dims[0]; x++ {
					img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 13), B: uint8(x ^ y), A: 255})
				}
			}
			pngBytes := encodeTestPNG(t, img)
			out := prepareTranslationImage(pngBytes)
			if !bytes.Equal(out, pngBytes) || &out[0] != &pngBytes[0] {
				t.Fatalf("%dx%d PNG should not be converted to JPEG", dims[0], dims[1])
			}
		}
	})

	t.Run("non_png_and_empty_inputs_pass_through", func(t *testing.T) {
		if out := prepareTranslationImage(nil); out != nil {
			t.Fatalf("nil input returned %v", out)
		}
		one := []byte{0x89}
		if out := prepareTranslationImage(one); !bytes.Equal(out, one) {
			t.Fatalf("1-byte input changed")
		}
		var jpg bytes.Buffer
		if err := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 16, 16)), nil); err != nil {
			t.Fatal(err)
		}
		rawJPG := jpg.Bytes()
		if out := prepareTranslationImage(rawJPG); &out[0] != &rawJPG[0] {
			t.Fatalf("JPEG input should pass through unchanged")
		}
	})
}

func TestPrepareTranslationCardSharesReadOnlyPNG(t *testing.T) {
	a := snipTick{prefs: defaultPreferences()}
	card := a.transientTranslation()
	pngBytes := []byte("\x89PNG\r\n\x1a\nsynthetic-capture-bytes")
	card.prepareTranslationCard(pngBytes, 1, translationRect{})
	if len(card.png) != len(pngBytes) || &card.png[0] != &pngBytes[0] {
		t.Fatal("prepareTranslationCard unnecessarily cloned read-only PNG slice")
	}
}
