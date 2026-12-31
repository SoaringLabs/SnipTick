package main

import (
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/egoist/mygo"
	"sniptick/internal/winocr"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case ocrWorkerArg:
			// A Go test executable lives in a temporary directory. Only the
			// test worker accepts an alternate location for packaged models.
			if dir := os.Getenv("SNIPTICK_OCR_TEST_DIR"); dir != "" {
				localEngine = sync.OnceValue(func() *winocr.Engine {
					engine, err := winocr.Open(dir)
					if err != nil {
						fmt.Fprintln(os.Stderr, err)
						os.Exit(1)
					}
					return engine
				})
			}
			runOCRWorker()
			return
		case panelProbeArg:
			if os.Getenv("SNIPTICK_WINDOWS_INTEGRATION") == "1" {
				result := fmt.Errorf("window test did not run")
				mygo.App.SetName("SnipTick Window Test")
				mygo.App.WhenReady(func() {
					result = verifyHiddenPanelPositions()
					mygo.App.Quit()
				})
				if err := mygo.App.Run(); err != nil {
					result = err
				}
				if result != nil {
					fmt.Fprintln(os.Stderr, result)
					os.Exit(1)
				}
				return
			}
		}
	}
	os.Exit(m.Run())
}
