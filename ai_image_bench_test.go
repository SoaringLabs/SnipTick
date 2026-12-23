//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type discardAIRoundTripper struct {
	reply string
}

func (rt discardAIRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		n, err := io.Copy(io.Discard, req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		if req.ContentLength > 0 && n != req.ContentLength {
			return nil, fmt.Errorf("body length mismatch: read %d, Content-Length %d", n, req.ContentLength)
		}
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(rt.reply)),
		Request:    req,
	}, nil
}

func benchSyntheticPayload(size int) []byte {
	// Start with a valid PNG signature so aiImageMIME classifies it as image/png.
	buf := make([]byte, size)
	copy(buf, "\x89PNG\r\n\x1a\n")
	for i := 8; i < len(buf); i++ {
		buf[i] = byte((i*31 + 17) & 0xff)
	}
	return buf
}

func benchSyntheticPNG(tb testing.TB, w, h int, kind string) []byte {
	tb.Helper()
	var img image.Image
	switch kind {
	case "opaque-nrgba":
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := m.Pix[y*m.Stride:]
			for x := 0; x < w; x++ {
				off := x * 4
				v := uint8((x*7 + y*13 + (x^y)*3) & 0xff)
				row[off] = v
				row[off+1] = uint8((x*11 + y*5 + (x & y)) & 0xff)
				row[off+2] = uint8((x*3 + y*17 + ((x * y) >> 3)) & 0xff)
				row[off+3] = 255
			}
		}
		img = m
	case "transparent-nrgba":
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := m.Pix[y*m.Stride:]
			for x := 0; x < w; x++ {
				off := x * 4
				row[off] = uint8((x*7 + y*13 + (x^y)*3) & 0xff)
				row[off+1] = uint8((x*11 + y*5) & 0xff)
				row[off+2] = uint8((x*3 + y*17 + ((x * y) >> 3)) & 0xff)
				switch {
				case x < w/5:
					row[off+3] = 0
				case x < w/2:
					row[off+3] = uint8(64 + ((x + y) & 0x7f))
				default:
					row[off+3] = 255
				}
			}
		}
		img = m
	case "paletted-transparent":
		palette := make(color.Palette, 256)
		palette[0] = color.NRGBA{R: 0, G: 0, B: 0, A: 0}
		palette[1] = color.NRGBA{R: 30, G: 120, B: 220, A: 128}
		for i := 2; i < 256; i++ {
			palette[i] = color.RGBA{R: uint8((i * 37) & 0xff), G: uint8((i * 73) & 0xff), B: uint8((i * 19) & 0xff), A: 255}
		}
		m := image.NewPaletted(image.Rect(0, 0, w, h), palette)
		for y := 0; y < h; y++ {
			row := m.Pix[y*m.Stride:]
			for x := 0; x < w; x++ {
				row[x] = uint8((x*5 + y*11 + (x ^ y)) & 0xff)
			}
		}
		img = m
	case "compact-ui":
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := m.Pix[y*m.Stride:]
			bg := uint8(245)
			if y < 64 {
				bg = 230
			}
			for x := 0; x < w; x++ {
				off := x * 4
				row[off], row[off+1], row[off+2], row[off+3] = bg, bg, bg, 255
			}
		}
		img = m
	default:
		tb.Fatalf("unknown synthetic PNG kind %q", kind)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func BenchmarkVisionPrompt(b *testing.B) {
	protocols := []struct {
		name     string
		protocol aiProtocol
		reply    string
	}{
		{
			name:     "responses",
			protocol: aiResponses,
			reply:    `{"status":"completed","output":[{"content":[{"text":"{\"regions\":[]}"}]}]}`,
		},
		{
			name:     "chat",
			protocol: aiCompletions,
			reply:    `{"choices":[{"finish_reason":"stop","message":{"content":"{\"regions\":[]}"}}]}`,
		},
		{
			name:     "gemini",
			protocol: aiGemini,
			reply:    `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"regions\":[]}"}]}}]}`,
		},
		{
			name:     "messages",
			protocol: aiMessages,
			reply:    `{"stop_reason":"end_turn","content":[{"text":"{\"regions\":[]}"}]}`,
		},
	}
	sizes := []struct {
		name  string
		bytes int
	}{
		{"256KiB", 256 << 10},
		{"2MiB", 2 << 20},
		{"8MiB", 8 << 20},
	}

	ctx := context.Background()
	model := aiModel{ID: "gpt-4.1-mini"}

	for _, sz := range sizes {
		payload := benchSyntheticPayload(sz.bytes)
		for _, tc := range protocols {
			b.Run(tc.name+"/"+sz.name, func(b *testing.B) {
				api := aiAPI{
					connection: aiConnection{
						Endpoint: "http://127.0.0.1:18080/v1",
						Protocol: tc.protocol,
					},
					key:    "offline-bench-key",
					client: &http.Client{Transport: discardAIRoundTripper{reply: tc.reply}},
				}
				b.ReportAllocs()
				b.SetBytes(int64(len(payload)))
				b.ResetTimer()
				for b.Loop() {
					if _, _, err := api.visionPrompt(ctx, model, payload, aiPrompt, 750, 850, "privacy_regions", aiSchema); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkPrepareTranslationImage(b *testing.B) {
	cases := []struct {
		name string
		w, h int
		kind string
	}{
		{"OpaqueRGBA_1600x1000", 1600, 1000, "opaque-nrgba"},
		{"TransparentRGBA_1600x1000", 1600, 1000, "transparent-nrgba"},
		{"PalettedTransparent_1600x1000", 1600, 1000, "paletted-transparent"},
		{"CompactUI_1600x1000", 1600, 1000, "compact-ui"},
		{"Oversized_2400x1600", 2400, 1600, "compact-ui"},
	}

	for _, tc := range cases {
		pngBytes := benchSyntheticPNG(b, tc.w, tc.h, tc.kind)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(pngBytes)))
			b.ResetTimer()
			for b.Loop() {
				out := prepareTranslationImage(pngBytes)
				if len(out) == 0 {
					b.Fatal("empty output")
				}
			}
		})
	}
}
