package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Run a real stdio child so the fallback exercises os/exec, not a mock timer.
func TestTranslationAppServerHelper(t *testing.T) {
	mode := os.Getenv("SNIPTICK_TEST_CODEX_MODE")
	if mode == "" {
		return
	}
	in := json.NewDecoder(os.Stdin)
	for {
		var req struct {
			Method string
			ID     json.RawMessage
			Params struct{ ThreadID, TurnID string }
		}
		if in.Decode(&req) != nil {
			return
		}
		switch req.Method {
		case "thread/start":
			fmt.Printf(`{"id":%s,"result":{"thread":{"id":"th"}}}`+"\n", req.ID)
		case "turn/start":
			if mode == "delayed" {
				if err := os.WriteFile("starting", nil, 0600); err != nil {
					os.Exit(4)
				}
				time.Sleep(80 * time.Millisecond)
			}
			fmt.Printf(`{"id":%s,"result":{"turn":{"id":"tr"}}}`+"\n", req.ID)
			fmt.Fprintln(os.Stdout, `{"method":"item/agentMessage/delta","params":{"delta":"partial"}}`)
		case "turn/interrupt":
			if req.Params.ThreadID != "th" || req.Params.TurnID != "tr" {
				os.Exit(2)
			}
			if err := os.WriteFile("interrupted", req.ID, 0600); err != nil {
				os.Exit(3)
			}
			fmt.Printf(`{"id":%s,"result":{}}`+"\n", req.ID)
			fmt.Fprintln(os.Stdout, `{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"other","status":"interrupted"}}}`)
			if mode != "stalled" {
				fmt.Fprintln(os.Stdout, `{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tr","status":"interrupted"}}}`)
			}
			time.Sleep(5 * time.Second)
		}
	}
}

func TestCodexTranslationInterrupt(t *testing.T) {
	for _, mode := range []string{"text", "image", "prepared", "delayed", "stalled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTranslationAppServerHelper$")
			cmd.Env = append(os.Environ(), "SNIPTICK_TEST_CODEX_MODE="+mode)
			cmd.Dir = t.TempDir()
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			r := &aiCodexRPC{ctx: ctx, cmd: cmd, in: in, scanner: bufio.NewScanner(out), dir: t.TempDir()}
			r.configureCancellation()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			requestCtx, stopRequest := context.WithCancel(context.Background())
			defer stopRequest()
			if mode != "prepared" {
				defer r.close()
			}
			done := make(chan error, 1)
			go func() {
				if mode == "prepared" {
					opened := make(chan aiCodexPreparedConnection, 1)
					opened <- aiCodexPreparedConnection{rpc: r, threadID: "th"}
					prepared := aiCodexPreparation{ctx: ctx, cancel: cancel, opened: opened}
					_, _, err := prepared.translateText(requestCtx, aiModel{}, aiTranslationRequest{SourceText: "sample"})
					done <- err
					return
				}
				if mode == "image" {
					_, err := r.runVisionTurn(aiModel{}, []byte("sample"), true, "", "", nil)
					done <- err
					return
				}
				_, err := r.runTextTurn(aiModel{}, "", "", nil, nil, "th")
				done <- err
			}()
			deadline := time.Now().Add(3 * time.Second)
			for {
				if turn := r.active.Load(); turn != nil {
					if mode == "delayed" {
						if _, err := os.Stat(filepath.Join(cmd.Dir, "starting")); err == nil {
							break
						}
					} else {
						select {
						case <-turn.ready:
						case <-time.After(3 * time.Second):
							t.Fatal("no start reply")
						}
						break
					}
				}
				if time.Now().After(deadline) {
					t.Fatal("turn did not start")
				}
				time.Sleep(time.Millisecond)
			}
			start := time.Now()
			if mode == "prepared" {
				stopRequest()
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("child did not stop")
			}
			elapsed := time.Since(start)
			if _, err := os.Stat(filepath.Join(cmd.Dir, "interrupted")); err != nil {
				t.Fatal("no targeted interrupt received")
			}
			if (elapsed >= codexInterruptGrace) != (mode == "stalled") {
				t.Fatalf("unexpected cancellation time: %v", elapsed)
			}
		})
	}
}
