//go:build (darwin && !ios) || windows

package main

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUpdateHeaderMotion(t *testing.T) {
	a := &snipTick{updateRelease: releaseManifest{Tag: "v0.5.3"}}
	v := ui.NewTester(a.updateHeader, 588, updateHeaderHeight)
	pixels := func() []byte { return bytes.Clone(v.Image().Pix) }
	initial := pixels()
	v.Advance(updateDuration / 2)
	moving := pixels()
	v.Advance(updateDuration / 2)
	end := pixels()
	v.Advance(time.Second)
	if bytes.Equal(initial, moving) || bytes.Equal(moving, end) || !bytes.Equal(end, pixels()) {
		t.Fatal("expected a single fade and stable final frame")
	}
	a.updateStarted = time.Time{}
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	v.Frame()
	if !bytes.Equal(end, pixels()) {
		t.Fatal("reduced motion should show the completed scene immediately")
	}
}

func TestUpdateWindowFitsIntroduction(t *testing.T) {
	notes := parseUpdateContent("简介。\n### 新增\n- **标题。** 描述\n### 改进\n- 改进一\n- 改进二")
	short := notes.windowHeight()
	notes.intro = strings.Repeat("更长的更新简介。", 20)
	if notes.windowHeight() <= short {
		t.Fatal("long introductions must receive additional body space")
	}
	notes.intro = strings.Repeat("Long introduction. ", 100)
	if notes.windowHeight() != 620 {
		t.Fatal("very long notes should scroll at the maximum initial height")
	}
}

func TestDownloadedUpdateDoesNotInterruptWork(t *testing.T) {
	for name, busy := range map[string]func(*snipTick){
		"capture": func(a *snipTick) { a.capturing = true },
		"save":    func(a *snipTick) { a.previews.saving = &previewItem{} },
		"export":  func(a *snipTick) { a.previews.exporting = &previewItem{} },
		"share":   func(a *snipTick) { a.previews.systemAction = &screenshotSystemAction{} },
		"recent":  func(a *snipTick) { a.recent.savingID = "capture" },
		"quit":    func(a *snipTick) { a.quitting = true },
	} {
		t.Run(name, func(t *testing.T) {
			a := &snipTick{installingUpdate: true}
			if a.updateBlocked() {
				t.Fatal("an idle app should allow installation")
			}
			busy(a) // Work can start while the installer is downloading.
			update := &stagedUpdate{cmd: exec.Command("must-not-start")}
			if err := a.launchUpdate(update); !errors.Is(err, errUpdateBusy) {
				t.Fatalf("attempted to start update during %s: %v", name, err)
			}
		})
	}
}
