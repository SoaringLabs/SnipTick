//go:build darwin && !ios && !sniptick_release

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testRedactedTranslationImage(t *testing.T) []byte {
	t.Helper()
	const width, height = 920, 320
	const displayedShortSide = 160.0
	source := makeWhiteTestPNG(t, width, height)

	texts := []markupTestText{
		{text: "UPSTREAM TIMEOUT 504", fontFamily: "", originX: 0.08, originY: 0.12, fontSize: 26.0, rgb: 0x20232A},
		{text: "TOKEN SECRET 88421", fontFamily: "", originX: 0.08, originY: 0.58, fontSize: 26.0, rgb: 0x20232A},
	}
	redactions := []redactionTestMark{
		{bounds: normalizedRect{Left: 0.05, Top: 0.50, Right: 0.92, Bottom: 0.92}, style: redactionTestStyleSolid},
	}

	flattened := testComposedPNGWithText(source, displayedShortSide, nil, redactions, texts)
	if len(flattened) == 0 {
		t.Fatal("failed to compose redacted screenshot")
	}
	uploadPNG := testCloudPNGFromPNG(flattened)
	if len(uploadPNG) == 0 {
		t.Fatal("failed to encode cloud translation PNG")
	}

	return uploadPNG
}

func TestTranslationLocalizationsCompleteAndValidPlist(t *testing.T) {
	const stringsPath = "locales/zh-Hans.lproj/Localizable.strings"
	raw, err := os.ReadFile(stringsPath)
	if err != nil {
		t.Fatalf("read %s: %v", stringsPath, err)
	}
	content := string(raw)
	requiredKeys := []string{
		`"Translation" = `,
		`"Translate Text" = `,
		`"Translate Text…" = `,
		`"SnipTick Translation" = `,
		`"SnipTick Dev Translation" = `,
		`"Default Target Language" = `,
		`"Target Language" = `,
		`"Auto" = `,
		`"%s · Auto" = `,
		`"Auto (Follow App Language)" = `,
		`"Auto Detect" = `,
		`"Detecting…" = `,
		`"Translating…" = `,
		`"Pin Translation" = `,
		`"Unpin Translation" = `,
		`"Compare" = `,
		`"Copy Translation" = `,
		`"No translatable text found." = `,
		`"AI Settings" = `,
		`"Open AI Settings" = `,
		`"Open AI Settings…" = `,
		`"Check AI Settings…" = `,
		`"AI Not Configured" = `,
		`"AI Connection Required" = `,
		`"AI Authorization Failed" = `,
		`"AI Quota Reached" = `,
		`"AI Model Unavailable" = `,
		`"Translation Failed" = `,
		`"Connect and verify an AI provider in Settings to translate screenshots." = `,
		`"Your AI connection authorization failed or expired. Check AI settings and try again." = `,
		`"The AI provider reported a usage limit or insufficient quota." = `,
		`"The selected AI model couldn’t process this screenshot. Check AI settings." = `,
		`"Translation timed out or couldn’t connect. Please try again." = `,
		`"Translation sends locally recognized text to your AI provider. If text recognition fails, the selected image is sent instead." = `,
		`"AI Service" = `,
		`"Simplified Chinese" = `,
		`"Traditional Chinese" = `,
		`"English" = `,
		`"Japanese" = `,
		`"Korean" = `,
		`"French" = `,
		`"German" = `,
		`"Spanish" = `,
	}
	for _, want := range requiredKeys {
		if !strings.Contains(content, want) {
			t.Errorf("zh-Hans Localizable.strings missing %s", want)
		}
	}

	if out, err := exec.Command("/usr/bin/plutil", "-lint", stringsPath).CombinedOutput(); err != nil {
		t.Fatalf("plutil -lint %s failed: %v (%s)", stringsPath, err, strings.TrimSpace(string(out)))
	}
}

func TestCodexFailedPreparationCleansDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
read -r account
echo '{"id":2,"result":{"account":{"type":"chatgpt","email":"test@example.org"}}}'
read -r thread
echo '{"id":3,"error":{"message":"unavailable"}}'
read -r wait
`
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p := (aiCodexBackend{email: "test@example.org"}).prepare(aiModel{ID: "test"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := p.detect(ctx, aiModel{}, nil); !errors.Is(err, errAIConnect) {
		t.Fatalf("got %v", err)
	}
	if paths, _ := filepath.Glob(filepath.Join(dir, "sniptick-codex-*")); len(paths) > 0 {
		t.Fatalf("leaked %v", paths)
	}
}
