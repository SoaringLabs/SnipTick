package winocr

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	root := os.Getenv("SNIPTICK_OCR_TEST_DIR")
	if root == "" {
		t.Skip("run with the packaged OCR runtime")
	}
	engine, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	return engine
}
func TestPackagedRuntime(t *testing.T) {
	e := testEngine(t)
	for i, m := range []*model{&e.detector, &e.recognizer} {
		w, h := 128, 96
		if i == 1 {
			w, h = 320, 48
		}
		err := e.run(m, make([]float32, w*h*3), [4]int64{1, 3, int64(h), int64(w)}, func(shape []int64, out []float32) error {
			t.Log("output", shape, "alphabet", len(e.chars))
			if i == 1 && shape[len(shape)-1] != int64(len(e.chars)) {
				t.Fatalf("recognizer alphabet mismatch %d vs %v", len(e.chars), shape)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadScreenshot(t *testing.T) {
	e := testEngine(t)
	f, err := os.Open("../../docs/images/screenshot-text.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Rect, src, src.Bounds().Min, draw.Src)
	start := time.Now()
	r, err := e.Recognize(rgba)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recognition %v, %.2f, %d boxes\n%s", time.Since(start), r.Confidence, len(r.Lines), r.Text)
	for _, phrase := range []string{"Weekend Notes", "Ideas worth keeping", "Copy All", "Make space for new ideas", "Screenshot Text"} {
		if !strings.Contains(strings.ToLower(r.Text), strings.ToLower(phrase)) {
			t.Errorf("missing %q", phrase)
		}
	}
}

func TestWordGapAndGlyphCenters(t *testing.T) {
	for _, dark := range []bool{false, true} {
		foreground, background := color.Black, color.White
		if dark {
			foreground, background = background, foreground
		}
		src := image.NewRGBA(image.Rect(10, 20, 68, 40))
		draw.Draw(src, src.Rect, image.NewUniform(background), image.Point{}, draw.Src)
		for _, x := range []int{12, 21, 38, 47} {
			draw.Draw(src, image.Rect(x, 23, x+7, 37), image.NewUniform(foreground), image.Point{}, draw.Src)
		}
		before := Line{Box: src.Rect, Text: "GoUI", Centers: []float32{15, 24, 41, 50}}
		result := restoreWordGaps(src, before)
		if result.Text != "Go UI" || len(result.Centers) != 5 || result.Centers[3] != 41 || result.Centers[4] != 50 || result.Centers[2] != 33 {
			t.Fatal(result)
		}
		for _, value := range []string{"g@ui", "Go_U", "截图翻译", "Go U", "1234"} {
			before.Text = value
			if got := restoreWordGaps(src, before); got.Text != value {
				t.Errorf("unwanted space in %q", got.Text)
			}
		}
	}
}

func TestVisibleDigitSpacing(t *testing.T) {
	for _, tc := range []struct {
		text string
		gap  int
		want string
	}{
		{"13800138042", 7, "138 00138042"},
		{"13800138042", 3, "13800138042"},
		{"13100138042", 7, "13100138042"},
		{"13810138042", 7, "13810138042"},
		{"ref00138042", 7, "ref00138042"},
	} {
		src := image.NewRGBA(image.Rect(0, 0, 172, 26))
		draw.Draw(src, src.Rect, image.White, image.Point{}, draw.Src)
		line := Line{Text: tc.text, Box: src.Rect}
		x := 5
		for i := range tc.text {
			if i == 3 {
				x += tc.gap - 3
			}
			draw.Draw(src, image.Rect(x, 4, x+10, 22), image.Black, image.Point{}, draw.Src)
			line.Centers = append(line.Centers, float32(x+5))
			x += 13
		}
		if got := restoreWordGaps(src, line); got.Text != tc.want || len(got.Centers) != len(tc.want) {
			t.Errorf("gap=%d: got %q, want %q", tc.gap, got.Text, tc.want)
		}
	}
}

func TestDigitBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text string
		at   int
		want bool
	}{
		{"手机号码13800138042", 7, true}, {"手机号码13800138042", 11, true},
		{"a13800138042", 4, false}, {"012.3344556677", 8, false}, {"1234", 2, false},
		{"12345678901234567890", 10, false}, {"123-45678900", 7, false},
	} {
		if numberBoundary([]rune(tc.text), tc.at) != tc.want {
			t.Error(tc.text, tc.at)
		}
	}
}

func TestSystemWordSpacing(t *testing.T) {
	for _, tt := range []struct {
		raw, want string
		boxes     []image.Rectangle
	}{
		{"截 图 测 试 67890", "截图测试 67890", []image.Rectangle{image.Rect(110, 563, 224, 673), image.Rect(232, 567, 336, 673), image.Rect(344, 565, 452, 675), image.Rect(460, 565, 574, 675), image.Rect(614, 569, 964, 661)}},
		{"Windows 1 1", "Windows 11", []image.Rectangle{image.Rect(640, 91, 1178, 185), image.Rect(1226, 93, 1266, 183), image.Rect(1298, 93, 1338, 183)}},
		{"1 1", "1 1", []image.Rectangle{image.Rect(0, 0, 40, 90), image.Rect(110, 0, 150, 90)}},
		{"Hello World 12345", "Hello World 12345", []image.Rectangle{image.Rect(120, 331, 414, 425), image.Rect(454, 331, 806, 425), image.Rect(858, 333, 1200, 425)}},
		{"123 456", "123 456", []image.Rectangle{image.Rect(0, 0, 180, 90), image.Rect(202, 0, 382, 90)}},
		{"截 图", "截 图", nil},
	} {
		if got := SystemLineText(tt.raw, tt.boxes); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

func TestMixedScriptAndCapitalGaps(t *testing.T) {
	// Bold glyphs can occupy more than half of a tightly cropped line.
	for _, test := range []struct {
		text, want string
		sep        int
	}{
		{"试6", "试 6", 8}, {"d1", "d 1", 10}, {"UP", "UP", 5}, {"A1", "A1", 5},
	} {
		width := 40 + test.sep
		img := image.NewRGBA(image.Rect(0, 0, width, 20))
		draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
		for _, x := range []int{2, 20 + test.sep} {
			draw.Draw(img, image.Rect(x, 1, x+18, 19), image.Black, image.Point{}, draw.Src)
		}
		line := Line{Text: test.text, Box: img.Rect, Centers: []float32{11, float32(29 + test.sep)}}
		if got := restoreWordGaps(img, line); got.Text != test.want || len(got.Centers) != len([]rune(test.want)) {
			t.Errorf("got %v, want %q with aligned centers", got, test.want)
		}
	}
}
