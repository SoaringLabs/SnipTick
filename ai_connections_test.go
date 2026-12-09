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
