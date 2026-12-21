package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func validProbeReply(t *testing.T) string {
	t.Helper()
	_, expected, err := aiSample()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(aiDetection{Regions: []aiRegion{{
		Label: "email", Box: []int{expected.Min.X, expected.Min.Y, expected.Max.X, expected.Max.Y},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

func writeAICompletion(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{
		map[string]any{"message": map[string]string{"content": content}},
	}})
}

func TestAISelectionRequiresUsableRegions(t *testing.T) {
	good := validProbeReply(t)
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake" {
			t.Error("missing API authorization")
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"text-fast","input_modalities":["text"]},{"id":"fast-vision","input_modalities":["image"]},{"id":"mini-vision","input_modalities":["image"]}]}`)
		case "/v1/chat/completions":
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Content []struct {
						Type     string
						ImageURL struct{ URL string } `json:"image_url"`
					}
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			calls = append(calls, req.Model)
			if len(req.Messages) != 1 || len(req.Messages[0].Content) != 2 {
				t.Error("expected a text prompt and image")
				w.WriteHeader(400)
				return
			}
			encoded := strings.TrimPrefix(req.Messages[0].Content[1].ImageURL.URL, "data:image/png;base64,")
			png, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
				t.Error("request did not contain a PNG")
			}
			if req.Model == "fast-vision" {
				writeAICompletion(w, `{"regions":[]}`)
				return
			}
			writeAICompletion(w, good)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	backend := aiAPI{connection: aiConnection{Endpoint: srv.URL + "/v1", Protocol: aiCompletions}, key: "fake", client: aiHTTPClient}
	got, err := chooseAIModel(context.Background(), backend, "")
	if got.ID != "mini-vision" || err != nil {
		t.Fatalf("choose = %q, %v", got.ID, err)
	}
	if !slices.Equal(calls, []string{"fast-vision", "mini-vision"}) {
		t.Errorf("unexpected probes: %v", calls)
	}
}

func TestAISelectionWithoutDiscovery(t *testing.T) {
	good := validProbeReply(t)
	for _, tc := range []struct {
		name, manual, required, want string
		err                          error
	}{
		{name: "gateway default", want: aiEndpointDefault},
		{name: "model required", required: "vision-x", err: errAIModelID},
		{name: "explicit model", manual: "vision-x", required: "vision-x", want: "vision-x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					http.NotFound(w, r)
					return
				}
				var data map[string]any
				if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
					w.WriteHeader(400)
					return
				}
				model, _ := data["model"].(string)
				if model != tc.required {
					w.WriteHeader(400)
					return
				}
				writeAICompletion(w, good)
			}))
			defer srv.Close()
			got, err := chooseAIModel(context.Background(), aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: aiCompletions}, client: aiHTTPClient}, tc.manual)
			if got.ID != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("got %q, %v; want %q, %v", got.ID, err, tc.want, tc.err)
			}
		})
	}
}

func TestAISelectableModels(t *testing.T) {
	vision := aiModel{ID: "vision-pro", CapabilityKnown: true, Image: true, Effort: "minimal"}
	models := []aiModel{
		vision,
		{ID: "text-fast", CapabilityKnown: true},
		{ID: "gateway-model"},
		{ID: "vision-pro"},
		{ID: "embedding-v2"},
		{ID: aiEndpointDefault},
		{},
	}
	want := []aiModel{{ID: "gateway-model"}, vision}
	if got := aiSelectableModels(models); !slices.Equal(got, want) {
		t.Fatalf("selectable models = %v, want %v", got, want)
	}
}

func TestAIResponseValidationAndCredentialRedirect(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"regions":null}`, `{"regions":[{"label":"email","box":[48,1,1001,4]}]}`,
		`{"regions":[{"label":"email","box":[15,60,90]}]}`,
	} {
		if _, err := parseAIDetection(raw); !errors.Is(err, errAIOutput) {
			t.Errorf("expected invalid output error for %s, got %v", raw, err)
		}
	}
	if _, err := parseAIDetection(`{"regions":[]}`); err != nil {
		t.Errorf("empty real detections should be valid: %v", err)
	}
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirected request to a different server")
	}))
	defer dst.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL, http.StatusTemporaryRedirect)
	}))
	defer src.Close()
	backend := aiAPI{connection: aiConnection{Endpoint: src.URL, Protocol: aiCompletions}, key: "fake", client: aiHTTPClient}
	if _, err := backend.models(context.Background()); !errors.Is(err, errAIConnect) {
		t.Errorf("unexpected redirect error: %v", err)
	}
}

func TestAIStreamTextEmitsDeltasAndBuildsTranslation(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"世界\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	var parts []string
	api := aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: aiCompletions}, key: "fake", client: aiHTTPClient}
	got, _, err := api.streamText(context.Background(), aiModel{ID: "test"}, aiTranslationRequest{Target: translationTargetZhHans, SourceText: "hello", Progress: func(part string) { parts = append(parts, part) }})
	if err != nil {
		t.Fatal(err)
	}
	if got.Translation != "你好世界" || !slices.Equal(parts, []string{"你好", "世界"}) {
		t.Fatalf("got=%q parts=%v", got.Translation, parts)
	}
	if body["stream"] != true {
		t.Fatalf("request stream=%v", body["stream"])
	}
}

func TestAIStreamTextOtherProtocolsEmitsDeltas(t *testing.T) {
	for _, tc := range []struct {
		name     string
		protocol aiProtocol
		path     string
	}{
		{"responses", aiResponses, "/responses"},
		{"gemini", aiGemini, "/models/test:streamGenerateContent"},
		{"anthropic", aiMessages, "/messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Path, tc.path) {
					t.Errorf("path=%s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if tc.protocol == aiResponses {
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"流\"}\n\n")
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"式\"}\n\n")
				} else if tc.protocol == aiGemini {
					fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"流\"}]}}]}\n\n")
					fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"式\"}]}}]}\n\n")
				} else {
					fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"流\"}}\n\n")
					fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"式\"}}\n\n")
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer srv.Close()
			var got string
			api := aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: tc.protocol}, key: "fake", client: aiHTTPClient}
			out, _, err := api.streamTextOther(context.Background(), aiModel{ID: "test"}, aiTranslationRequest{Target: translationTargetZhHans, SourceText: "hello", Progress: func(part string) { got += part }})
			if err != nil || out.Translation != "流式" || got != "流式" {
				t.Fatalf("out=%q got=%q err=%v", out.Translation, got, err)
			}
		})
	}
}

func TestTranslationStreamTerminals(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		protocol                aiProtocol
		chunk, success, failure string
	}{
		{"responses", aiResponses, `{"type":"response.output_text.delta","delta":"hello"}`, `{"type":"response.completed","response":{"status":"completed"}}`, `{"type":"response.failed","response":{"status":"failed"}}`},
		{"chat", aiCompletions, `{"choices":[{"delta":{"content":"hello"}}]}`, `{"choices":[{"finish_reason":"stop"}]}`, `{"choices":[{"finish_reason":"length"}]}`},
		{"gemini", aiGemini, `{"candidates":[{"content":{"parts":[{"text":"hel"},{"text":"lo"}]}}]}`, `{"candidates":[{"finishReason":"STOP"}]}`, `{"candidates":[{"finishReason":"MAX_TOKENS"}]}`},
		{"messages", aiMessages, `{"type":"content_block_delta","delta":{"text":"hello"}}`, `{"type":"message_stop"}`, `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`},
	} {
		for name, end := range map[string]string{"complete": tc.success, "failed": tc.failure, "truncated": "", "error": `{"error":{"message":"failed"}}`, "incomplete": `{"type":"response.incomplete"}`} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: %s\n\n", tc.chunk)
					if end != "" {
						fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", end)
					}
				}))
				defer srv.Close()
				api := aiAPI{connection: aiConnection{Protocol: tc.protocol, Endpoint: srv.URL}, key: "fake", client: aiHTTPClient}
				var partial string
				got, _, err := api.translateText(context.Background(), aiModel{ID: "test"}, aiTranslationRequest{Target: translationTargetEn, SourceText: "你好", Progress: func(s string) { partial += s }})
				if calls.Load() != 1 || partial != "hello" {
					t.Fatalf("requests=%d partial=%q", calls.Load(), partial)
				}
				if name == "complete" {
					if err != nil || got.Translation != "hello" {
						t.Fatalf("%+v %v", got, err)
					}
				} else if err == nil || got.HasText || got.Translation != "" {
					t.Fatalf("accepted partial result: %+v", got)
				}
			})
		}
	}
}

func TestTranslationNonStreamingFallback(t *testing.T) {
	for _, status := range []int{200, 400} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				w.Header().Set("Content-Type", "application/json")
				if body["stream"] == true {
					w.WriteHeader(status)
					fmt.Fprint(w, `{}`)
					return
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, `{"has_text":true,"source_language":"en","target_language":"zh-Hans","source_text":"Hello","translation":"你好"}`)
			}))
			defer srv.Close()
			api := aiAPI{connection: aiConnection{Endpoint: srv.URL, Protocol: aiCompletions}, key: "fake", client: aiHTTPClient}
			out, _, err := api.translateText(context.Background(), aiModel{ID: "test"}, aiTranslationRequest{Target: translationTargetZhHans, SourceText: "Hello", Progress: func(string) { t.Error("unexpected partial") }})
			if err != nil || out.Translation != "你好" {
				t.Fatalf("fallback failed %v", err)
			}
		})
	}
}
