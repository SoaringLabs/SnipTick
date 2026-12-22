//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// Run alone in a fresh process. Use only the synthetic fixture and a
// verified Dev connection. Never persist the test's connection selection.
func TestTranslationCardLatency(t *testing.T) {
	protocol := os.Getenv("SNIPTICK_EVAL_CARD")
	if protocol == "" {
		t.Skip("live card evaluation disabled")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := loadPreferences(filepath.Join(dir, "SnipTick Dev", "preferences.json"))
	if err != nil {
		t.Fatal("Dev preferences unavailable")
	}
	prefs.ActiveAIConnection = ""
	for _, conn := range prefs.AIConnections {
		if string(conn.Protocol) == protocol && conn.verified() {
			if prefs.ActiveAIConnection != "" {
				t.Fatal("ambiguous protocol")
			}
			prefs.ActiveAIConnection = conn.ID
		}
	}
	if prefs.ActiveAIConnection == "" {
		t.Fatal("no verified connection")
	}
	prefs.TranslationTarget = translationTargetZhHans
	data := evalScreenshot(t, "Save changes")
	t.Setenv("SNIPTICK_TRANSLATION_METRICS", "1")
	runOnMainThread(func() {
		appBundleID = productionBundleID + ".dev"
		app.prefs = prefs
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		mygo.App.OnWindowAllClosed(func() {})
		mygo.App.WhenReady(func() {
			go func() {
				defer mygo.App.Quit()
				for i := 0; i < 2; i++ {
					if os.Getenv("SNIPTICK_EVAL_SHORTCUT") == "1" {
						mygo.RunOnMain(func() {
							app.capturing = true
							app.prepareTranslationShortcut()
						})
						time.Sleep(750 * time.Millisecond)
					}
					var card *translationController
					mygo.RunOnMain(func() {
						app.capturing = false
						card = app.transientTranslation()
						app.presentTranslationCard(time.Now(), data, 0, translationRect{})
						app.cancelRedactionAIPreparation()
					})
					deadline := time.Now().Add(aiTranslationTimeout + 5*time.Second)
					for {
						time.Sleep(20 * time.Millisecond)
						var finished bool
						mygo.RunOnMain(func() {
							finished = card.timing != nil && card.timing.reported
							if finished || time.Now().After(deadline) {
								if !finished || card.errKind != translationErrNone || card.timing.full.IsZero() || card.result.SourceText != "Save changes" {
									t.Errorf("pass %d invalid result, error kind %v, loading=%t visible=%t timing=%+v", i+1, card.errKind, card.loading, card.window.IsVisible(), card.timing)
								}
								card.destroyTranslation()
								delete(app.translationPins, card)
								finished = true
							}
						})
						if finished {
							break
						}
					}
				}
			}()
		})
		if err := mygo.App.Run(); err != nil {
			t.Error(err)
		}
	})
}

func TestTranslationTimingFrames(t *testing.T) {
	start := time.Unix(1, 0)
	m := translationTiming{start: start}
	m.frame(start, "", false, true)
	m.frame(start.Add(time.Millisecond), " \n", false, true)
	if !m.first.IsZero() || m.reported {
		t.Fatal("loading/whitespace counted as translation")
	}
	first := start.Add(2 * time.Millisecond)
	m.frame(first, "保", false, true)
	m.done = first.Add(time.Millisecond)
	full := m.done.Add(90 * time.Millisecond)
	m.frame(full, "保存", true, true)
	m.frame(full.Add(time.Second), "保存", true, true)
	if !m.reported || m.window != start || m.first != first || m.full != full {
		t.Fatalf("wrong frame offsets: %+v", m)
	}
	failed := translationTiming{start: start, done: first}
	failed.frame(first, "", true, false)
	if !failed.reported || !failed.first.IsZero() || !failed.full.IsZero() {
		t.Fatal("failure recorded as visible output")
	}
}

func TestTranslationTimingInvalidation(t *testing.T) {
	card := translationController{timing: &translationTiming{}}
	card.cancelTranslationJob()
	if card.timing != nil {
		t.Fatal("stale timing retained across requests")
	}
}

// The fake app server records control messages only. Neither this test nor
// cancellation during a shortcut selection may start a translation turn.
func TestShortcutCodexPreparation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		name := "cancel"
		if confirm {
			name = "confirm"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			t.Setenv("PATH", dir)
			t.Setenv("TRACE", dir)
			script := `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
echo ready > "$TRACE/ready"
read -r account || exit
echo "$account" > "$TRACE/account"
echo '{"id":2,"result":{"account":{"type":"chatgpt","email":"test@example.org"}}}'
read -r thread || exit
echo "$thread" > "$TRACE/thread"
echo '{"id":3,"result":{"thread":{"id":"fresh"}}}'
read -r turn && echo unexpected > "$TRACE/turn"
`
			if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			backend := aiCodexBackend{email: "test@example.org"}
			a := snipTick{redactionCodex: backend.prepareShortcut()}
			defer a.cancelRedactionAIPreparation()
			waitFor := func(condition func() bool) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for !condition() {
					if time.Now().After(deadline) {
						t.Fatal("preparation did not settle")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			exists := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
			waitFor(func() bool { return exists("ready") })
			if exists("account") {
				t.Fatal("read account before selection")
			}
			if confirm {
				conn := aiConnection{Protocol: aiCodex, Account: backend.email, Model: "selected-model"}
				other := conn
				other.Account = "other@example.org"
				if a.takePreparedCodex(other) != nil {
					t.Fatal("account mismatch consumed preparation")
				}
				p := a.takePreparedCodex(conn)
				if p == nil || a.takePreparedCodex(conn) != nil {
					t.Fatal("expected one transfer")
				}
				defer p.cancel()
				select {
				case result := <-p.opened:
					if result.err != nil {
						t.Fatal(result.err)
					}
					result.rpc.close()
					data, err := os.ReadFile(filepath.Join(dir, "thread"))
					if err != nil || result.threadID != "fresh" || !strings.Contains(string(data), `"model":"selected-model"`) {
						t.Fatal("wrong thread or model")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("missing prepared thread")
				}
			} else {
				a.cancelRedactionAIPreparation()
			}
			waitFor(func() bool { paths, _ := filepath.Glob(filepath.Join(dir, "sniptick-codex-*")); return len(paths) == 0 })
			if exists("turn") || (!confirm && (exists("account") || exists("thread"))) {
				t.Fatal("unexpected provider request")
			}
		})
	}
}

// TestMatchedTranslation compares the same transcription and requested effort.
// Only synthetic fixtures are logged. The saved connection is never changed.
func TestMatchedTranslation(t *testing.T) {
	if os.Getenv("SNIPTICK_EVAL_PAIR") != "1" {
		t.Skip("live paired evaluation disabled")
	}
	old := appBundleID
	appBundleID = productionBundleID + ".dev"
	defer func() { appBundleID = old }()
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := loadPreferences(filepath.Join(dir, "SnipTick Dev", "preferences.json"))
	if err != nil {
		t.Fatal("Dev preferences unavailable")
	}
	get := func(protocol aiProtocol) aiConnection {
		var c aiConnection
		for _, v := range prefs.AIConnections {
			if v.verified() && v.Protocol == protocol {
				if c.ID != "" {
					t.Fatal("ambiguous connection")
				}
				c = v
			}
		}
		if c.ID == "" {
			t.Fatal("missing connection")
		}
		return c
	}
	cc := get(aiCodex)
	ac := get(aiResponses)
	b := aiCodexBackend{email: cc.Account}
	backend, err := aiBackendFor(ac)
	if err != nil {
		t.Fatal("Dev Responses key unavailable")
	}
	api := backend.(aiAPI)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	models, err := b.models(ctx)
	if err != nil {
		t.Fatal("Codex model lookup failed")
	}
	list, err := api.models(ctx)
	if err != nil {
		t.Fatal("Responses model lookup failed")
	}
	var model aiModel
	for _, m := range models {
		for _, a := range list {
			if m.ID == a.ID && m.Effort != "" {
				t.Logf("common %s %s", m.ID, m.Effort)
				if m.ID == cc.Model || (model.ID == "" && m.ID == ac.Model) {
					model = m
				}
			}
		}
	}
	if model.ID == "" {
		t.Fatal("no shared selected model")
	}
	t.Logf("pair model=%s effort=%s", model.ID, model.Effort)
	fixtures := []struct{ name, text string }{
		{"button", "Save changes"},
		{"paragraph", "Turning off sync won't delete files already on this Mac. Only new changes will stop syncing. If you turn sync back on within 30 days, you can resume where you left off."},
		{"article", "Getting started\nSelect a window or drag to capture part of your screen. Press Return to copy the original image to the clipboard. You can also pin a screenshot above other windows.\nBefore sharing\nCheck for private information, including names, addresses and account numbers. The original file won't be overwritten unless you explicitly choose Replace.\nTroubleshooting\nIf the preview is missing, check your display settings. To reset the position, choose a different corner. Changes take effect immediately.\nIf the upload fails, wait 30 seconds before trying again. Files over 2.5 MB are rejected, not queued. Run git status --short in /tmp/demo to check for local changes. Do not run git reset --hard."},
	}
	for round := 0; round < 3; round++ {
		for i, f := range fixtures {
			for j := 0; j < 2; j++ {
				protocol := aiCodex
				if (round+i+j)%2 == 1 {
					protocol = aiResponses
				}
				runMatchedTranslation(t, protocol, round+1, f.name, f.text, model, b, api)
			}
		}
	}
}

func runMatchedTranslation(t *testing.T, protocol aiProtocol, round int, name, source string, m aiModel, b aiCodexBackend, api aiAPI) {
	ctx, cancel := context.WithTimeout(context.Background(), aiTranslationTimeout)
	defer cancel()
	req := aiTranslationRequest{Target: translationTargetZhHans, AppLocale: "zh-CN", SourceLanguage: "en", SourceText: source}
	decoder := newAlignmentDecoder(source)
	var first, initAt, accountAt, threadAt time.Time
	req.Progress = func(s string) {
		text, _ := decoder.push(s, false)
		if first.IsZero() && strings.TrimSpace(text) != "" {
			first = time.Now()
		}
	}
	var result aiTranslation
	var err error
	start := time.Now()
	if protocol == aiCodex {
		rpc, e := newAICodexRPC(ctx)
		if e != nil {
			t.Fatal("Codex startup failed")
		}
		defer rpc.close()
		initAt = time.Now()
		if b.checkAccount(rpc) != nil {
			t.Fatal("Codex account mismatch")
		}
		accountAt = time.Now()
		id, e := rpc.startThread(m, aiTranslationBaseInstructions)
		if e != nil {
			t.Fatal("Codex thread failure")
		}
		threadAt = time.Now()
		result, _, err = rpc.translateText(m, req, id)
	} else {
		endpoint, e := normalizeAIEndpoint(api.connection.Endpoint)
		if e != nil {
			t.Fatal("invalid endpoint")
		}
		// The app normally uses the API provider's default effort. Match
		// Codex explicitly for this comparison only.
		body, e := json.Marshal(map[string]any{
			"model": m.ID, "reasoning": map[string]string{"effort": m.Effort},
			"instructions": aiTranslationBaseInstructions,
			"store":        false, "stream": true, "max_output_tokens": 4096,
			"input": []any{map[string]any{
				"role":    "user",
				"content": []any{map[string]string{"type": "input_text", "text": req.prompt(promptTextStream)}},
			}},
		})
		if e != nil {
			t.Fatal(e)
		}
		request, e := http.NewRequestWithContext(ctx, "POST", endpoint+"/responses", bytes.NewReader(body))
		if e != nil {
			t.Fatal("invalid request")
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "text/event-stream")
		request.Header.Set("Authorization", "Bearer "+api.key)
		res, e := api.client.Do(request)
		if e != nil {
			t.Fatal("Responses request failed")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("Responses status %d", res.StatusCode)
		}
		result, _, err = api.readTranslationStream(ctx, res, req)
	}
	done := time.Now()
	if err != nil || first.IsZero() || result.Translation == "" {
		t.Fatalf("invalid stream %s %s: %v", protocol, name, err)
	}
	t.Logf("sample %d %s %s first=%d done=%d init=%s account=%s thread=%s output=%q", round, name, protocol, first.Sub(start).Milliseconds(), done.Sub(start).Milliseconds(), elapsedSince(start, initAt), elapsedSince(initAt, accountAt), elapsedSince(accountAt, threadAt), result.Translation)
}
