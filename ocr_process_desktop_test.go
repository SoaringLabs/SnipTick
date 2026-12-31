//go:build ((darwin && !ios) || windows) && !sniptick_release

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Respond twice, then leave the third read hanging like an OCR operation
// on a very long document. The test needs no OCR model or real user content.
func TestOCRWorkerCancelsOnlyTheActiveJob(t *testing.T) {
	if os.Getenv("SNIPTICK_TEST_OCR_PIPE") == "1" {
		var input [6]byte
		for range 2 {
			if _, err := io.ReadFull(os.Stdin, input[:]); err != nil {
				os.Exit(1)
			}
			if json.NewEncoder(os.Stdout).Encode(ocrResult{OK: true, Text: "fixture"}) != nil {
				os.Exit(1)
			}
		}
		time.Sleep(time.Minute)
		os.Exit(1)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestOCRWorkerCancelsOnlyTheActiveJob$")
	cmd.Env = append(os.Environ(), "SNIPTICK_TEST_OCR_PIPE=1")
	hideWorkerConsole(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	worker := &ocrProcess{cmd: cmd, input: input, output: json.NewDecoder(output)}
	defer worker.stop()
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		result, err := worker.execute(ocrJob{ctx: ctx, kind: ocrText, data: []byte{1}})
		cancel()
		if err != nil || result.Text != "fixture" {
			t.Fatalf("a completed request affected the next one: %+v, %v", result, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	defer timer.Stop()
	start := time.Now()
	result, err := worker.execute(ocrJob{ctx: ctx, kind: ocrText, data: []byte{2}})
	if !errors.Is(err, context.Canceled) || result.OK || time.Since(start) > 5*time.Second {
		t.Fatalf("cancelled worker occupied the queue for %s: %v", time.Since(start), err)
	}
}
