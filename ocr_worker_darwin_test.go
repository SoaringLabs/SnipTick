//go:build darwin && !ios && !sniptick_release

package main

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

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

func TestLocalOCRWorkerHandlesTextAndRedaction(t *testing.T) {
	path := "docs/images/webhook-capture.png"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fromFile, ok := recognizeRecentScreenshotText(path)
	if !ok || fromFile == "" {
		t.Fatal("gallery recognition failed")
	}
	fromPreview, ok := recognizeScreenshotText(data)
	if !ok || fromPreview != fromFile {
		t.Fatal("preview and gallery results differ")
	}
	want, err := localRedactionFromPNG(data)
	if err != nil {
		t.Fatal(err)
	}
	result := localOCR.request(context.Background(), ocrRedact, data)
	if !result.OK || len(result.Regions) != len(want) {
		t.Fatalf("got %d regions, want %d", len(result.Regions), len(want))
	}
	for i, region := range result.Regions {
		if region != want[i] {
			t.Fatalf("region %d changed in transit", i)
		}
	}
}
