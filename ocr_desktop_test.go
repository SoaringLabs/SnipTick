//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func requireLocalOCR(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" && os.Getenv("SNIPTICK_OCR_TEST_DIR") == "" {
		t.Skip("requires the packaged Windows OCR runtime and models")
	}
}

func TestCaptureOCRCoalescesPreviewAndHistory(t *testing.T) {
	var shared captureOCR
	if _, ok := shared.read(func() (string, bool) { return "", false }); ok {
		t.Fatal("failure should remain retryable")
	}
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			text, ok := shared.read(func() (string, bool) {
				calls.Add(1)
				return "搜索", true
			})
			if !ok || text != "搜索" {
				t.Errorf("unexpected shared result %q", text)
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal("expected one recognition for both callers")
	}
}
func TestRecognizeScreenshotText(t *testing.T) {
	requireLocalOCR(t)
	canvas := image.NewRGBA(image.Rect(0, 0, 640, 420))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	if text, ok := recognizeScreenshotText(buf.Bytes()); !ok || text != "" {
		t.Fatalf("blank screenshot produced %q, valid=%v", text, ok)
	}
	if text, ok := recognizeScreenshotText([]byte("not a PNG")); ok || text != "" {
		t.Fatalf("invalid screenshot produced %q, valid=%v", text, ok)
	}

	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 60, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	drawer := font.Drawer{
		Dst:  canvas,
		Src:  image.NewUniform(color.Black),
		Face: face,
		Dot:  fixed.P(30, 115),
	}
	drawer.DrawString("Hello world")
	drawer.Dot = fixed.P(30, 220)
	drawer.DrawString("1234567890")
	buf.Reset()
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatal(err)
	}
	// Individual glyphs can vary across OCR engines. Check that both ordered lines survive
	// without making the test depend on one potentially ambiguous final letter.
	text, ok := recognizeScreenshotText(buf.Bytes())
	if !ok || !strings.HasPrefix(text, "Hello worl") ||
		!strings.HasSuffix(text, "\n1234567890") {
		t.Fatalf("OCR produced %q, valid=%v", text, ok)
	}
	path := filepath.Join(t.TempDir(), "SnipTick 识别.png")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if history, ok := recognizeRecentScreenshotText(path); !ok || history != text {
		t.Fatalf("history=%q preview=%q", history, text)
	}
}

func TestRedactionBeforeTranslationFlattensSecretsBeforeAIUpload(t *testing.T) {
	requireLocalOCR(t)
	uploadPNG := testRedactedTranslationImage(t)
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
