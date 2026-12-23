package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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

func referenceVisionBody(
	conn aiConnection,
	m aiModel,
	png []byte,
	prompt string,
	responsesTokens, otherTokens int,
	schemaName string,
	schema map[string]any,
) map[string]any {
	img := base64.StdEncoding.EncodeToString(png)
	mime := aiImageMIME(png)
	imageURL := "data:" + mime + ";base64," + img
	body := map[string]any{"model": m.ID}
	switch conn.Protocol {
	case aiResponses:
		body["store"] = false
		body["max_output_tokens"] = responsesTokens
		body["input"] = []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "input_text", "text": prompt},
			map[string]any{"type": "input_image", "image_url": imageURL},
		}}}
		if schemaName != "" && schema != nil {
			body["text"] = map[string]any{"format": map[string]any{"type": "json_schema", "name": schemaName, "strict": true, "schema": schema}}
		}
		if strings.HasPrefix(m.ID, "gpt-6") {
			body["reasoning"] = map[string]string{"effort": "none"}
		}
	case aiGemini:
		delete(body, "model")
		body["contents"] = []any{map[string]any{"parts": []any{
			map[string]any{"text": prompt},
			map[string]any{"inline_data": map[string]string{"mime_type": mime, "data": img}},
		}}}
		body["generationConfig"] = map[string]any{"responseMimeType": "application/json", "maxOutputTokens": otherTokens}
	case aiMessages:
		body["max_tokens"] = otherTokens
		body["messages"] = []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": mime, "data": img}},
			map[string]any{"type": "text", "text": prompt},
		}}}
	default:
		if m.ID == aiEndpointDefault {
			delete(body, "model")
		}
		body["max_tokens"] = otherTokens
		body["messages"] = []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": prompt},
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": imageURL}},
		}}}
		if conn.Endpoint == "https://api.deepseek.com" {
			body["response_format"] = map[string]string{"type": "json_object"}
			body["thinking"] = map[string]string{"type": "disabled"}
		}
	}
	return body
}

func TestVisionPromptProtocolPayloadsAndContentLength(t *testing.T) {
	pngSample := append([]byte("\x89PNG\r\n\x1a\n"), []byte("png-body-0123456789")...)
	jpegSample := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, []byte("jpeg-body-abc")...)
	specialPrompt := "Line 1 \"quoted\" \\ <tag> & '中文'\nLine 2"

	cases := []struct {
		name            string
		conn            aiConnection
		model           aiModel
		img             []byte
		prompt          string
		responsesTokens int
		otherTokens     int
		schemaName      string
		schema          map[string]any
		wantPath        string
		reply           string
		httpRoundTrip   bool
	}{
		{
			name:            "responses_schema_png",
			conn:            aiConnection{Protocol: aiResponses},
			model:           aiModel{ID: "gpt-4.1-mini"},
			img:             pngSample,
			prompt:          specialPrompt,
			responsesTokens: 750,
			otherTokens:     850,
			schemaName:      "privacy_regions",
			schema:          aiSchema,
			wantPath:        "/responses",
			reply:           `{"status":"completed","output":[{"content":[{"text":"ok"}]}]}`,
			httpRoundTrip:   true,
		},
		{
			name:            "responses_gpt6_jpeg_no_schema",
			conn:            aiConnection{Protocol: aiResponses},
			model:           aiModel{ID: "gpt-6-mini"},
			img:             jpegSample,
			prompt:          specialPrompt,
			responsesTokens: 1024,
			otherTokens:     2048,
			wantPath:        "/responses",
			reply:           `{"status":"completed","output":[{"content":[{"text":"ok"}]}]}`,
			httpRoundTrip:   true,
		},
		{
			name:            "gemini_png",
			conn:            aiConnection{Protocol: aiGemini},
			model:           aiModel{ID: "gemini-2.5-flash"},
			img:             pngSample,
			prompt:          specialPrompt,
			responsesTokens: 750,
			otherTokens:     4096,
			wantPath:        "/models/gemini-2.5-flash:generateContent",
			reply:           `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`,
			httpRoundTrip:   true,
		},
		{
			name:            "messages_jpeg",
			conn:            aiConnection{Protocol: aiMessages},
			model:           aiModel{ID: "claude-sonnet-4"},
			img:             jpegSample,
			prompt:          specialPrompt,
			responsesTokens: 750,
			otherTokens:     4096,
			wantPath:        "/messages",
			reply:           `{"stop_reason":"end_turn","content":[{"text":"ok"}]}`,
			httpRoundTrip:   true,
		},
		{
			name:            "chat_completions_default_model",
			conn:            aiConnection{Protocol: aiCompletions},
			model:           aiModel{ID: aiEndpointDefault},
			img:             pngSample,
			prompt:          specialPrompt,
			responsesTokens: 750,
			otherTokens:     850,
			wantPath:        "/chat/completions",
			reply:           `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}]}`,
			httpRoundTrip:   true,
		},
		{
			name:            "chat_completions_deepseek_payload",
			conn:            aiConnection{Protocol: aiCompletions, Endpoint: "https://api.deepseek.com"},
			model:           aiModel{ID: "deepseek-chat"},
			img:             jpegSample,
			prompt:          specialPrompt,
			responsesTokens: 750,
			otherTokens:     850,
			wantPath:        "/chat/completions",
			httpRoundTrip:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantRefBytes, err := json.Marshal(referenceVisionBody(tc.conn, tc.model, tc.img, tc.prompt, tc.responsesTokens, tc.otherTokens, tc.schemaName, tc.schema))
			if err != nil {
				t.Fatal(err)
			}
			var wantObj any
			if err := json.Unmarshal(wantRefBytes, &wantObj); err != nil {
				t.Fatal(err)
			}

			verifyJSON := func(gotBytes []byte) {
				t.Helper()
				var gotObj any
				if err := json.Unmarshal(gotBytes, &gotObj); err != nil {
					t.Fatalf("invalid streamed JSON: %v\n%s", err, string(gotBytes))
				}
				if !reflect.DeepEqual(gotObj, wantObj) {
					t.Fatalf("streamed JSON mismatch:\ngot:  %#v\nwant: %#v", gotObj, wantObj)
				}
			}

			if !tc.httpRoundTrip {
				api := aiAPI{connection: tc.conn}
				gotPath, payload, err := api.buildVisionPayload(tc.model, tc.img, tc.prompt, tc.responsesTokens, tc.otherTokens, tc.schemaName, tc.schema)
				if err != nil {
					t.Fatal(err)
				}
				if gotPath != tc.wantPath {
					t.Fatalf("path = %q; want %q", gotPath, tc.wantPath)
				}
				raw, err := io.ReadAll(payload.newReader())
				if err != nil {
					t.Fatal(err)
				}
				if int64(len(raw)) != payload.contentLength() {
					t.Fatalf("len=%d != contentLength=%d", len(raw), payload.contentLength())
				}
				verifyJSON(raw)
				return
			}

			var gotBody []byte
			var gotCL int64
			var gotTE []string
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotCL = r.ContentLength
				gotTE = slices.Clone(r.TransferEncoding)
				var err error
				gotBody, err = io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read body: %v", err)
					w.WriteHeader(500)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tc.reply)
			}))
			defer srv.Close()

			conn := tc.conn
			conn.Endpoint = srv.URL
			api := aiAPI{connection: conn, key: "offline-key", client: aiHTTPClient}
			out, _, err := api.visionPrompt(context.Background(), tc.model, tc.img, tc.prompt, tc.responsesTokens, tc.otherTokens, tc.schemaName, tc.schema)
			if err != nil {
				t.Fatalf("visionPrompt error: %v", err)
			}
			if out != "ok" {
				t.Fatalf("out = %q; want ok", out)
			}
			if gotPath != tc.wantPath {
				t.Fatalf("path = %q; want %q", gotPath, tc.wantPath)
			}
			if gotCL != int64(len(gotBody)) || len(gotTE) != 0 {
				t.Fatalf("expected fixed Content-Length=%d without chunking, got ContentLength=%d TransferEncoding=%v", len(gotBody), gotCL, gotTE)
			}
			verifyJSON(gotBody)
		})
	}
}

type replayCheckingTransport struct {
	reply    string
	first    []byte
	replayed []byte
	gotCL    int64
}

func (rt *replayCheckingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.gotCL = req.ContentLength
	var err error
	rt.first, err = io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	if req.GetBody == nil {
		return nil, errors.New("missing req.GetBody")
	}
	replayBody, err := req.GetBody()
	if err != nil {
		return nil, err
	}
	rt.replayed, err = io.ReadAll(replayBody)
	_ = replayBody.Close()
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(rt.reply)),
		Request:    req,
	}, nil
}

func TestVisionPayloadReaderSmallReadsAndGetBodyReplay(t *testing.T) {
	for _, imgLen := range []int{0, 1, 2, 3, 4, 5, 6, 7, 37, 257} {
		img := make([]byte, imgLen)
		for i := range img {
			img[i] = byte((i*29 + 7) & 0xff)
		}
		payload := &visionPayload{
			prefix: []byte(`{"data":"`),
			image:  img,
			suffix: []byte(`"}`),
		}
		want := `{"data":"` + base64.StdEncoding.EncodeToString(img) + `"}`
		if payload.contentLength() != int64(len(want)) {
			t.Fatalf("len=%d: contentLength=%d, want %d", imgLen, payload.contentLength(), len(want))
		}
		for _, chunkSize := range []int{1, 2, 3, 4, 5, 7, 13, 64, 4096} {
			r := payload.newReader()
			if n, err := r.Read(nil); n != 0 || err != nil {
				t.Fatalf("len=%d chunk=%d zero read: n=%d err=%v", imgLen, chunkSize, n, err)
			}
			var out bytes.Buffer
			buf := make([]byte, chunkSize)
			for {
				n, err := r.Read(buf)
				if n > 0 {
					out.Write(buf[:n])
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("len=%d chunk=%d read err: %v", imgLen, chunkSize, err)
				}
			}
			if out.String() != want {
				t.Fatalf("len=%d chunk=%d output mismatch: got %q want %q", imgLen, chunkSize, out.String(), want)
			}
			_ = r.Close()
		}
	}

	rt := &replayCheckingTransport{reply: `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}]}`}
	api := aiAPI{
		connection: aiConnection{Endpoint: "http://127.0.0.1:18080/v1", Protocol: aiCompletions},
		key:        "offline",
		client:     &http.Client{Transport: rt},
	}
	img := append([]byte("\x89PNG\r\n\x1a\n"), []byte("replay-payload-bytes")...)
	if _, _, err := api.visionPrompt(context.Background(), aiModel{ID: "test"}, img, "prompt", 100, 100, "", nil); err != nil {
		t.Fatalf("visionPrompt failed: %v", err)
	}
	if rt.gotCL != int64(len(rt.first)) || !bytes.Equal(rt.first, rt.replayed) {
		t.Fatalf("GetBody replay mismatch: cl=%d first=%d replayed=%d", rt.gotCL, len(rt.first), len(rt.replayed))
	}
}
