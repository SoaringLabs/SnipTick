package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/sfnt"
	"sniptick/internal/markup"
)

func TestWindowsUILanguages(t *testing.T) {
	old, wasChinese, font, mono := windowsStrings, windowsChinese, desktopFont, dsFontMono
	t.Cleanup(func() { windowsStrings, windowsChinese, desktopFont, dsFontMono = old, wasChinese, font, mono })
	setWindowsLocale(true)
	if len(windowsStrings) < 400 {
		t.Fatalf("incomplete strings table: %d", len(windowsStrings))
	}
	for k := range windowsStrings {
		if strings.Contains(localized(k), " Mac") {
			t.Errorf("Mac terminology in %s", k)
		}
	}
	prepareWindowsFonts()
	t.Log("UI family:", desktopFont)
	if desktopFont == "" {
		t.Fatal("no font for Chinese UI")
	}
	if localized("Screenshot") != "截图" {
		t.Errorf("translation for Screenshot = %q", localized("Screenshot"))
	}
	glyph := func(text string) []byte {
		return ui.Render(func(c *ui.Context) { applySnipTickTheme(c); ui.Text(c, text).FontSize(22) }, 80, 48, 1).Pix
	}
	if bytes.Equal(glyph("截图"), glyph("翻译")) {
		t.Error("Chinese text rendered as missing glyphs")
	}
	// Both the inline input and the offscreen export must resolve the same
	// fallback. Testing the UI alone misses empty glyphs burned into the PNG.
	render := func(text string) ([]byte, []byte) {
		src := image.NewRGBA(image.Rect(0, 0, 428, 212))
		e := markup.New(src, markup.Options{DefaultFont: desktopFont, Styles: markup.DefaultStyles()})
		e.Lock(image.Rect(3, 4, 400, 136), 0)
		e.Activate(markup.Text)
		v := ui.NewTester(e.View, 428, 212)
		v.ClickAt(28, 22)
		v.Type(text)
		v.Frame()
		input := bytes.Clone(v.Image().Pix)
		v.Key(0, ui.KeyEnter)
		v.Frame()
		if len(e.Marks) != 1 || e.Marks[0].Text != text {
			t.Fatalf("inline edit lost text %q", text)
		}
		return input, e.Freeze().Export().Pix
	}
	a, b := render("QA 截图")
	c, d := render("QA 翻译")
	if bytes.Equal(a, c) || bytes.Equal(b, d) {
		t.Errorf("annotation missing script support, equal input=%v export=%v", bytes.Equal(a, c), bytes.Equal(b, d))
	}
	for _, width := range []int{settingsMinimumWidth, settingsWindowWidth} {
		for i, page := range []settingsPage{settingsGeneral, settingsScreenshot, settingsTranslation, settingsAI, settingsDevices} {
			a := snipTick{prefs: defaultPreferences(), language: settingsLanguageLabel("zh-Hans"), permission: true, registered: true, settingsPage: page}
			view := ui.NewTester(a.settingsView, width, settingsWindowHeight())
			if !view.HasText(localized("Screenshot")) {
				t.Fatalf("missing localized sidebar at %d", width)
			}
			if out := os.Getenv("SNIPTICK_TEST_ART"); out != "" && width == settingsWindowWidth {
				f, err := os.Create(filepath.Join(out, []string{"zh-general", "zh-screenshot", "zh-translation", "zh-ai", "zh-devices"}[i]+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(f, view.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
		}
	}
}
func TestWindowsShortcutNames(t *testing.T) {
	for _, test := range []struct {
		chord shortcut
		want  string
	}{
		{shortcut{Modifiers: modOption | modShift, Label: "4"}, "Alt+Shift+4"},
		{shortcut{Modifiers: modCommand | modControl, Label: "A"}, "Ctrl+Win+A"},
	} {
		if got := test.chord.displayLabel(); got != test.want {
			t.Errorf("shortcut %q want %q", got, test.want)
		}
	}
	for key := range readCatalog(windowsCatalog) {
		if _, ok := winCopy[key]; ok {
			continue
		}
		if strings.Contains(windowsEnglish(key), " Mac") {
			t.Errorf("Mac in Windows copy: %q", key)
		}
	}
}

func TestWindowsBundledFontCoversLanguagePicker(t *testing.T) {
	font, err := sfnt.Parse(fallbackUI)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	check := func(text string) {
		for _, r := range text {
			if r <= 32 {
				continue
			}
			if i, err := font.GlyphIndex(&buf, r); err != nil || i == 0 {
				t.Errorf("missing U+%04X %q (%v)", r, r, err)
			}
		}
	}
	for _, target := range allTranslationTargets {
		check(target.autonym())
	}
	check("閱讀對照，螢幕擷取。エクスポートを確認。화면을 캡처하고 번역합니다. Français Straße Español")
}

func TestWindowsEnglishFallback(t *testing.T) {
	old, wasChinese, font, mono := windowsStrings, windowsChinese, desktopFont, dsFontMono
	t.Cleanup(func() { windowsStrings, windowsChinese, desktopFont, dsFontMono = old, wasChinese, font, mono })
	setWindowsLocale(false)
	prepareWindowsFonts()
	glyph := func(s string) []byte {
		return ui.Render(func(c *ui.Context) { applySnipTickTheme(c); ui.Text(c, s).FontSize(22) }, 64, 48, 1).Pix
	}
	for _, pair := range [][2]string{{"漢", "體"}, {"日", "語"}, {"한", "어"}, {"注", "释"}} {
		if bytes.Equal(glyph(pair[0]), glyph(pair[1])) {
			t.Errorf("UI fallback lost glyphs %q (%s)", pair, desktopFont)
		}
	}
}
