package markup

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func fixture(w, h int) *image.RGBA {
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			src.SetRGBA(i, j, color.RGBA{byte(200 + i%30), byte(205 + j%40), byte(210 + i%30), 255})
		}
	}
	return src
}
func saveFixture(t *testing.T, name string, img image.Image) {
	t.Helper()
	if out := os.Getenv("SNIPTICK_TEST_ART"); out != "" {
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
func TestCaptureFlow(t *testing.T) {
	src := fixture(960, 640)
	var result []Action
	e := New(src, Options{Styles: DefaultStyles(), Perform: func(a Action) { result = append(result, a) }})
	tt := ui.NewTester(e.View, 960, 640)
	tt.Move(229, 186)
	saveFixture(t, "loupe", tt.Image())
	drag := func(x, y, u, v float32) { tt.Press(x, y); tt.Move(u, v); tt.Release(u, v) }
	drag(88, 68, 805, 482)
	if !e.ready || e.Region != image.Rect(88, 68, 805, 482) {
		t.Fatalf("selection %v ready %v", e.Region, e.ready)
	}
	press := func(k controlKind, id int) {
		t.Helper()
		for _, b := range e.controls {
			if b.kind == k && b.id == id {
				tt.ClickAt(b.box.X+b.box.W/2, b.box.Y+b.box.H/2)
				return
			}
		}
		t.Fatalf("button %v id %v missing", k, id)
	}
	press(toolButton, int(Rectangle))
	if e.tool != Rectangle {
		t.Fatalf("button missed, tool %v", e.tool)
	}
	press(strokeButton, 4)
	drag(140, 105, 660, 410)
	press(toolButton, int(Arrow))
	press(colorButton, 0x2488E8)
	drag(692, 400, 282, 190)
	press(toolButton, int(Text))
	tt.ClickAt(238, 135)
	tt.Type("SnipTick 截图")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.typing != nil || len(e.Marks) != 3 || e.Marks[2].Text != "SnipTick 截图" {
		t.Fatalf("text edit: typing %+v marks %+v", e.typing, e.Marks)
	}
	saveFixture(t, "annotated", tt.Image())
	press(toolButton, int(Redact))
	e.ScanComplete([]image.Rectangle{image.Rect(180, 250, 300, 278)}, "")
	tt.Frame()
	press(solidButton, 1)
	drag(322, 250, 350, 300)
	if len(e.Marks) != 5 {
		t.Fatalf("marks %+v", e.Marks)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if len(e.Marks) != 4 {
		t.Fatalf("undo count %d", len(e.Marks))
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyZ)
	if len(e.Marks) != 5 {
		t.Fatalf("redo count %d", len(e.Marks))
	}
	drag(805, 482, 850, 510)
	if e.Region.Max != pt(850, 510) || e.Marks[0].A != pt(140, 105) {
		t.Fatalf("resize displaced marks %+v", e.Document)
	}
	tt.Advance(time.Second)
	saveFixture(t, "masks", tt.Image())
	tt.SetDark(true)
	saveFixture(t, "masks-dark", tt.Image())
	out := e.Freeze().Export()
	if out.Bounds().Size() != e.Region.Size() {
		t.Fatal(out.Bounds())
	}
	if c := out.RGBAAt(325-88, 270-68); c != (color.RGBA{24, 26, 32, 255}) {
		t.Fatalf("mask %v", c)
	}
	if c := out.RGBAAt(142-88, 220-68); c.R < 220 || c.G > 70 {
		t.Fatalf("stroke color %v", c)
	}
	if got, want := out.RGBAAt(25, 25), src.RGBAAt(88+25, 68+25); got != want {
		t.Fatalf("background changed %v vs %v", got, want)
	}
	saveFixture(t, "export", out)
	tt.Key(ui.Ctrl, ui.KeyC)
	if result[len(result)-1] != Copy {
		t.Fatalf("actions %v", result)
	}
}
func TestLongCaptureMasksAndZoom(t *testing.T) {
	src := fixture(560, 2400)
	sensitive := image.Rect(92, 48, 450, 132)
	draw.Draw(src, sensitive, image.NewUniform(color.RGBA{255, 0, 10, 255}), image.Point{}, draw.Src)
	e := New(src, Options{Styles: DefaultStyles(), DPI: 1.5})
	e.Long()
	e.Add(Mark{Tool: Redact, A: sensitive.Min, B: sensitive.Max, Style: Style{Solid: true}})
	tt := ui.NewTester(e.View, 980, 700)
	tt.Scroll(200, 320, 0, 260)
	if e.view.y >= e.viewport.Y {
		t.Fatal("could not scroll")
	}
	mini := e.mini
	tt.ClickAt(mini.X+mini.W/2, mini.Y+5)
	tt.Advance(500 * time.Millisecond)
	img := tt.Image()
	if col := img.RGBAAt(round(mini.X+mini.W*.5), round(mini.Y+mini.H*90/2400)); col.R > 120 {
		t.Fatalf("minimap leaked source %v", col)
	}
	saveFixture(t, "long", img)
	a := e.Freeze().Export()
	tt.Key(ui.Ctrl, ui.Key0)
	tt.Key(ui.Ctrl, ui.KeyMinus)
	tt.Key(ui.Ctrl, ui.Key1)
	b := e.Freeze().Export()
	if !bytes.Equal(a.Pix, b.Pix) || a.Bounds() != src.Bounds() {
		t.Fatal("zoom affected output")
	}
}
func TestMaskCroppingAndHistory(t *testing.T) {
	src := fixture(400, 160)
	d := NewDocument(src, 1)
	d.Region = image.Rect(5, 9, 334, 120)
	d.AutoMasks([]image.Rectangle{image.Rect(65, 55, 215, 98)}, Style{})
	d.Region.Min = pt(214, 40)
	got := d.Freeze().Export()
	if got.RGBAAt(0, 21) != (color.RGBA{24, 26, 32, 255}) {
		t.Fatal("partial mosaic left raw pixel")
	}
	d.Region = src.Bounds()
	d.RemoveAuto()
	if len(d.Marks) != 0 {
		t.Fatal(d.Marks)
	}
	d.Undo(false)
	if len(d.Marks) != 1 {
		t.Fatal("couldn't undo removal")
	}
}
func TestColorAndSelectionKeyboard(t *testing.T) {
	e := New(fixture(500, 350), Options{ColorKey: '7', DPI: 1.25})
	tt := ui.NewTester(e.View, 400, 280)
	tt.Move(52.5, 44.5)
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Shift, ui.Key7)
	if e.done {
		t.Fatal("modified copy key fired")
	}
	tt.Key(0, ui.Key7)
	if e.Color != "rgb(205, 220, 215)" {
		t.Fatal(e.Color)
	}
	for _, tc := range []struct {
		r, g, b byte
		s       string
	}{{255, 0, 0, "hsl(0, 100%, 50%)"}, {0, 128, 255, "hsl(210, 100%, 50%)"}, {0, 0, 0, "hsl(0, 0%, 0%)"}} {
		if got := ColorString(tc.r, tc.g, tc.b, 2); got != tc.s {
			t.Fatalf("want %s got %s", tc.s, got)
		}
	}
}

func TestClearAndRestoreNeverRescans(t *testing.T) {
	requests := 0
	e := New(fixture(720, 440), Options{Perform: func(a Action) {
		if a == Scan {
			requests++
		}
	}})
	e.Lock(image.Rect(60, 45, 660, 300), 0)
	e.Activate(Redact)
	first, second := image.Rect(80, 60, 280, 80), image.Rect(84, 120, 255, 144)
	e.ScanBatch([]image.Rectangle{first}, "", false)
	if e.redactionStatus() != "Auto 1 · Scanning…" {
		t.Fatal(e.redactionStatus())
	}
	e.press(control{kind: autoButton})
	if e.redactionStatus() != "Auto cleared" {
		t.Fatal(e.redactionStatus())
	}
	e.Add(Mark{Tool: Redact, A: pt(110, 100), B: pt(149, 148), Style: Style{Solid: true}})
	e.ScanComplete([]image.Rectangle{second}, "")
	if len(e.Marks) != 1 || len(e.cleared) != 2 || e.Document.Selected != 0 {
		t.Fatalf("late result replaced manual edits: %+v", e.Document)
	}
	if got := e.Freeze().Export().RGBAAt(50, 68); got != (color.RGBA{24, 26, 32, 255}) {
		t.Fatalf("manual mask missing from export %v", got)
	}
	e.press(control{kind: autoButton, id: 1})
	if len(e.Marks) != 3 || e.Marks[0].Bounds() != first || e.Marks[1].Bounds() != second || e.Document.Selected != 2 || requests != 1 {
		t.Fatalf("wrong restoration: %+v scans %d", e.Document, requests)
	}
	if e.redactionStatus() != "Auto 2 · Manual 1" {
		t.Fatal(e.redactionStatus())
	}
	e.Undo(false)
	if len(e.Marks) != 1 || len(e.cleared) != 2 || e.Document.Selected != 0 {
		t.Fatal("undo restore")
	}
	e.Undo(true)
	e.Marks[0].A.X++
	e.Undo(false)
	e.RestoreAuto()
	if e.Marks[0].Bounds() != first {
		t.Fatal("restored masks mutated the undo snapshot")
	}
	e.press(control{kind: autoButton})
	e.press(control{kind: autoButton, id: 1})
	e.Activate(Redact)
	e.Activate(Redact)
	if requests != 1 {
		t.Fatal("restoring or switching tools started a duplicate scan")
	}
}
func TestDetectionDuringDragAndNonDestructiveScroll(t *testing.T) {
	src := fixture(620, 489)
	e := New(src, Options{})
	e.Lock(image.Rect(55, 44, 547, 354), 0)
	tt := ui.NewTester(e.View, 620, 489)
	if !e.canScroll() {
		t.Fatal("new selection must allow scrolling")
	}
	e.Activate(Redact)
	if e.canScroll() {
		t.Fatal("active tool must suppress scrolling")
	}
	tt.Press(190, 164)
	tt.Move(344, 191)
	e.ScanComplete([]image.Rectangle{image.Rect(120, 95, 290, 120)}, "")
	if len(e.Marks) != 0 || len(e.delayed) != 1 {
		t.Fatal("scan interrupted a drag")
	}
	tt.Release(344, 191)
	if len(e.Marks) != 2 || e.Marks[0].Automatic || !e.Marks[1].Automatic {
		t.Fatal(e.Marks)
	}
	e.Undo(false)
	if len(e.Marks) != 1 || e.Marks[0].Automatic {
		t.Fatal("undo lost user edit")
	}
	e.Activate(Redact)
	if e.canScroll() {
		t.Fatal("scroll would discard the drawing")
	}
	e.Undo(false)
	if !e.canScroll() {
		t.Fatal("scroll didn't return after undo")
	}
	e.Activate(Redact)
	e.press(control{kind: autoButton, disabled: true})
	if e.scanning {
		t.Fatal("disabled restore requested another scan")
	}
}

func TestToolbarKeyboardAndTransition(t *testing.T) {
	for _, reduced := range []bool{true, false} {
		e := New(fixture(760, 504), Options{})
		tt := ui.NewTesterWith(e.View, 760, 504, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduced}})
		tt.Press(56, 69)
		tt.Move(693, 360)
		tt.Release(693, 360)
		initial := e.toolbar
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if e.tool != Rectangle {
			t.Fatalf("Tab and Space failed to activate first tool, got %d, reduced=%v", e.tool, reduced)
		}
		tt.Advance(420 * time.Millisecond)
		if e.toolbar != initial {
			t.Fatal("spring changed pointer targets")
		}
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyEscape)
		if !e.done {
			t.Fatal("escape was lost with keyboard focus in toolbar")
		}
	}
}

func TestCompositeWindowPreservesFrozenDesktop(t *testing.T) {
	src, window := fixture(440, 310), fixture(260, 111)
	window.SetRGBA(4, 6, color.RGBA{42, 99, 136, 255})
	img := CompositeWindow(src, image.Rect(62, 72, 302, 171), window.SubImage(image.Rect(4, 6, 244, 105)).(*image.RGBA))
	if img == nil || img.RGBAAt(62, 72) != window.RGBAAt(4, 6) || img.RGBAAt(61, 72) != src.RGBAAt(61, 72) || src.RGBAAt(62, 72) == window.RGBAAt(4, 6) {
		t.Fatal("window replacement changed desktop pixels")
	}
	if CompositeWindow(src, image.Rect(-1, 2, 259, 113), window) != nil || CompositeWindow(src, src.Rect, window) != nil {
		t.Fatal("accepted a stale or out-of-bounds window capture")
	}
}

func TestToolbarVisualStates(t *testing.T) {
	for _, dark := range []bool{false, true} {
		s := scheme(dark)
		confirm := s.visual(control{kind: copyButton}, false, false, false)
		if confirm.fill != s.accent || confirm.glyph.A != 255 {
			t.Fatal("confirm has no solid accent")
		}
		ctrl := control{kind: toolButton, selected: true}
		base := s.visual(ctrl, false, false, false)
		hover := s.visual(ctrl, true, false, false)
		press := s.visual(ctrl, true, true, false)
		hc := s.visual(ctrl, false, false, true)
		if base.glyph != s.accent || base.fill.A == 0 || base.fill.A >= hover.fill.A || hover.fill.A >= press.fill.A || hc.border.A <= base.border.A || hc.width <= base.width {
			t.Fatal("toolbar contrast or selected states")
		}
		ctrl.disabled = true
		if disabled := s.visual(ctrl, true, true, true); disabled.fill.A != 0 || disabled.border.A != 0 || disabled.glyph.A > 80 {
			t.Fatal("disabled tool showed interaction")
		}
	}
}

func TestConstrainedShapesAtSelectionEdges(t *testing.T) {
	r := image.Rect(10, 20, 110, 120)
	if q := constrainCircle(pt(15, 25), pt(65, 27), r); q != pt(65, 75) {
		t.Fatal(q)
	}
	if q := constrainCircle(pt(110, 110), pt(110, 30), r); q != pt(30, 30) {
		t.Fatal(q)
	}
	if q := constrainCircle(pt(33, 107), pt(10, 110), r); q != pt(20, 120) {
		t.Fatal(q)
	}
	for _, end := range []image.Point{{110, 75}, {60, 20}, {95, 120}, {44, 103}} {
		a := pt(72, 48)
		q := constrainLine(a, end, r)
		delta := q.Sub(a)
		if !q.In(r.Inset(-1)) || delta.X != 0 && delta.Y != 0 && abs(delta.X) != abs(delta.Y) {
			t.Fatalf("free angle at %+v -> %+v", end, q)
		}
	}
}

func TestSelectionResumesAfterFocusLoss(t *testing.T) {
	var actions []Action
	e := New(fixture(960, 640), Options{Styles: DefaultStyles(), Perform: func(a Action) { actions = append(actions, a) }})
	tt := ui.NewTester(e.View, 960, 640)
	tt.Frame()
	tt.Press(90, 100)
	tt.Move(127, 117)
	tt.KeyDown(ui.KeySpace)
	tt.Move(160, 135)
	if !e.space {
		t.Fatal("space press did not reach the canvas")
	}
	// The OS cancels pointer capture and delivers the key release to a
	// different application. The next drag must not inherit move mode.
	tt.SetFocused(false)
	tt.SetFocused(true)
	if e.drag.kind != idle || e.ready || len(actions) != 0 || !e.Region.Empty() {
		t.Fatalf("cancel left %v ready=%v drag=%v actions=%v", e.Region, e.ready, e.drag.kind, actions)
	}
	tt.Press(90, 100)
	tt.Move(127, 117)
	tt.Move(500, 350)
	tt.Release(836, 443)
	if !e.ready || e.Region != image.Rect(90, 100, 836, 443) {
		t.Fatalf("retry captured %v, space=%v", e.Region, e.space)
	}
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 1 || actions[0] != Copy {
		t.Fatalf("confirmation after activation: %v", actions)
	}
}

func TestConfirmationAfterTranslationShortcut(t *testing.T) {
	for _, mods := range []ui.Modifiers{0, ui.Ctrl, ui.Shift} {
		var actions []Action
		e := New(fixture(960, 640), Options{Styles: DefaultStyles(), Perform: func(a Action) { actions = append(actions, a) }})
		tt := ui.NewTester(e.View, 960, 640)
		tt.Frame()
		tt.Key(mods, ui.KeyEnter)
		tt.Press(90, 100)
		tt.Move(836, 443)
		tt.Key(mods, ui.KeyEnter)
		tt.Release(836, 443)
		if len(actions) != 0 || !e.ready {
			t.Fatalf("premature confirmation with %v", mods)
		}
		tt.Key(ui.Alt, ui.KeyEnter)
		if len(actions) != 0 {
			t.Fatal("Alt+Enter must not copy")
		}
		tt.Key(mods, ui.KeyEnter)
		tt.Key(0, ui.KeyEnter)
		if len(actions) != 1 || actions[0] != Copy {
			t.Errorf("confirmation with %v produced %v", mods, actions)
		}
	}
}

func TestToolbarRespectsWorkArea(t *testing.T) {
	// 3600 × 2034 display at 200%, with a 96-pixel taskbar.
	e := New(image.NewRGBA(image.Rect(0, 0, 3600, 2034)), Options{DPI: 2, WorkArea: rect(0, 0, 1800, 969)})
	e.ready = true
	e.width, e.height = 1800, 1017
	for _, r := range []image.Rectangle{image.Rect(1065, 126, 2910, 1905), image.Rect(735, 645, 2736, 1896), e.Source.Bounds()} {
		e.Region = r
		e.layoutControls()
		if e.toolbar.Y < 0 || e.toolbar.Y+e.toolbar.H > 969 {
			t.Errorf("toolbar %v behind taskbar for %v", e.toolbar, r)
		}
		if bar := NewScrollOverlay(r, e.Options.DPI, e.WorkArea, e.Text).Bar; bar != e.toolbar {
			t.Errorf("scroll controls moved from %v to %v", e.toolbar, bar)
		}
		if float32(r.Min.Y)/e.Options.DPI >= e.toolbar.H+20 && e.toolbar.Y+e.toolbar.H > float32(r.Min.Y)/e.Options.DPI {
			t.Errorf("room above %v was ignored", r)
		}
	}
}
