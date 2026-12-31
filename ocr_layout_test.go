//go:build windows || (darwin && !ios && !sniptick_release)

package main

import (
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/winocr"
)

func TestOCRPrivacyGeometry(t *testing.T) {
	text := "🔒 联系 138 0013 8042 或 alex@example.test"
	line := winocr.Line{Text: text, Box: image.Rect(84, 132, 84+10*len([]rune(text)), 152)}
	for i := range []rune(text) {
		line.Centers = append(line.Centers, 89+float32(i)*10)
	}
	source := image.Rect(34, 52, 534, 322)
	masks := windowsRedactions([]winocr.Line{line}, source)
	if len(masks) != 2 {
		t.Fatalf("expected two redactions, got %+v", masks)
	}
	for _, value := range []string{"138 0013 8042", "alex@example.test"} {
		left := float64(50+10*len([]rune(text[:strings.Index(text, value)]))) / 500
		right := left + float64(len(value))/50
		found := false
		for _, m := range masks {
			b := m.Bounds
			if b.Left <= left && b.Left >= left-.02 && b.Right >= right-.001 && b.Top <= 80./270 && b.Bottom >= 100./270 {
				found = true
			}
		}
		if !found {
			t.Errorf("missing complete coverage of %q, expected %.2f..%.2f: %+v", value, left, right, masks)
		}
	}
}

func TestPackagedOCRPrivacy(t *testing.T) {
	root := os.Getenv("SNIPTICK_OCR_TEST_DIR")
	if root == "" {
		t.Skip("requires offline model files")
	}
	e, err := winocr.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	// A fresh Windows account may have no CJK language pack. Render actual
	// text, not the system font's missing-glyph boxes, for both backgrounds.
	font, err := os.ReadFile("assets/windows/SnipTickUI.ttf")
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.RegisterFont(font, "SnipTick UI"); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		bg, ink := ui.RGB(249, 249, 250), ui.RGB(25, 26, 29)
		if dark {
			bg, ink = ink, bg
		}
		img := ui.Render(func(c *ui.Context) {
			theme := *c.Theme()
			theme.Font = "SnipTick UI"
			c.SetTheme(&theme)
			ui.Column(c).Fill().Padding(30, 40).Gap(18).Background(bg).Children(func() {
				for _, text := range []string{"联系邮箱   alex@example.test", "手机号码   138 0013 8042", "最近登录   10.24.8.19", "Ideas worth keeping", "Make space for new ideas"} {
					ui.Text(c, text).FontSize(25).FontWeight(500).TextColor(ink)
				}
			})
		}, 690, 320, 1)
		frame := img.Bounds()
		start := time.Now()
		result, err := e.Recognize(img)
		if err != nil {
			t.Fatal(err)
		}
		masks := windowsRedactions(result.Lines, frame)
		t.Logf("dark=%v %v confidence=%.2f masks=%v\n%s", dark, time.Since(start), result.Confidence, masks, result.Text)
		for _, v := range []string{"联系邮箱", "手机号码", "最近登录", "alex@example.test", "13800138042", "10.24.8.19"} {
			if !strings.Contains(strings.ReplaceAll(result.Text, " ", ""), v) {
				t.Errorf("missing %q", v)
			}
		}
		if !strings.Contains(result.Text, "138 0013 8042") {
			t.Errorf("lost visible digit grouping: %q", result.Text)
		}
		if len(masks) < 3 {
			t.Errorf("expected three private fields, got %d", len(masks))
		}
	}
}
