//go:build (darwin && !ios) || windows

package main

import (
	"bytes"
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
