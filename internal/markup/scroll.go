package markup

import (
	"fmt"
	"image"
	"math"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"sniptick/internal/capture"
)

type ScrollAction uint8

const (
	FinishScroll ScrollAction = iota
	AnnotateScroll
	CancelScroll
	ToggleScroll
)

// A transparent opening shows the actual scrolling application. Software
// surfaces can reuse the editor's frozen exterior behind the shade.
type ScrollOverlay struct {
	Region, Bar, Preview ui.Rect
	Visible, Inside      bool
	Bitmap               *ui.Bitmap
	Backdrop             *ui.Bitmap
	Height, Limit        int
	State                capture.ScrollResult
	Text                 func(string) string
	Perform              func(ScrollAction)
	hover, down          int
}

func NewScrollOverlay(region image.Rectangle, scale float32, screenW, screenH int, text func(string) string) *ScrollOverlay {
	r := (transform{zoom: 1 / scale}).box(region)
	w, h := float32(screenW), float32(screenH)
	bw := min(float32(419), w-16)
	x := max(8, min(w-bw-12, r.X+r.W-bw))
	y := r.Y + r.H + 8
	if y+38 > h-12 {
		y = r.Y - 46
		if y < 12 {
			y = min(h-50, r.Y+r.H-54)
		}
	}
	bar := rect(x, max(4, y), bw, 38)
	o := &ScrollOverlay{Bar: bar, Region: r, Text: text, hover: -1, down: -1}
	right, left := w-(r.X+r.W)-14, r.X-14
	mw := min(float32(201), max(right, left))
	mx := r.X + r.W + 10
	if left >= 201 || left > right && right < 201 {
		if right < 201 {
			mx = r.X - mw - 10
		}
	}
	if mw < 113 {
		o.Inside = true
		mw = min(float32(201), r.W-20)
		mx = r.X + r.W - mw - 10
	}
	top, bottom := max(4, r.Y), min(r.Y+r.H, h-4)
	if bar.Y < bottom && bar.Y+bar.H > top && bar.X < mx+mw && bar.X+bar.W > mx {
		if bar.Y < r.Y+r.H/2 {
			top = bar.Y + bar.H + 10
		} else {
			bottom = bar.Y - 10
		}
	}
	if mw >= 113 && bottom-top >= 60 {
		o.Preview = rect(mx, top, mw, bottom-top)
		o.Visible = !o.Inside
	}
	return o
}

// A platform without window exclusion needs the action bar outside the
// source. Keep the existing selection editable if no clean placement exists.
func (e *Editor) ResumeAfterScrollFailure(message string) {
	e.done = false
	e.focus = true
	e.Notice(message)
}
func (o *ScrollOverlay) buttons() [4]ui.Rect {
	r := o.Bar
	x := r.X + r.W - 35
	y := r.Y + 4
	return [4]ui.Rect{rect(x, y, 30, 30), rect(x-123, y, 87, 30), rect(x-33, y, 30, 30), rect(x-164, y, 30, 30)}
}
func (o *ScrollOverlay) View(c *ui.Context) {
	s := scheme(c.Theme().Dark)
	ui.Box(c).Fill().Focusable().AutoFocus().FocusRing(false).HandleInput(o.input).Cursor(ui.CursorPointer).
		Draw(func(p *ui.Painter, screen ui.Rect) {
			if o.Backdrop != nil {
				p.ImageRegion(o.Backdrop, ui.Rect{}, screen, ui.ImageOptions{})
			}
			boxShade(p, screen, o.Region, ui.RGBA(0, 0, 0, .23))
			p.Stroke(inset(o.Region, -2), s.accent, 1, 2)
			if o.Visible && o.Bitmap != nil && o.Preview.W > 0 {
				strip := o.Preview
				w, h := o.Bitmap.Size()
				strip.H = min(strip.H, 10+float32(h)*(strip.W-17)/float32(w))
				panel(p, strip, 9, s)
				paper := rect(strip.X+5, strip.Y+5, strip.W-17, strip.H-10)
				p.Clip(paper, 4, func() { p.ImageRegion(o.Bitmap, ui.Rect{}, paper, ui.ImageOptions{}) })
				vp := min(paper.H, max(6, paper.W*o.Region.H/o.Region.W))
				p.Stroke(rect(paper.X, paper.Y+paper.H-vp, paper.W, vp), s.accent, 4, 1.5)
				rail := rect(paper.X+paper.W+4, paper.Y, 3, paper.H)
				p.Fill(rail, s.rule, 2)
				rail.H = max(3, rail.H*float32(o.Height)/float32(max(1, o.Limit)))
				p.Fill(rail, s.accent, 2)
			}
			r := o.Bar
			panel(p, r, 9, s)
			msg := o.Text("Scroll down")
			fg := s.ink
			switch o.State {
			case capture.Lost:
				msg = o.Text("Return to last match")
				fg = rgb(0xe58425)
			case capture.Limit:
				msg = o.Text("Length limit reached")
				fg = rgb(0xe58425)
			}
			label(p, rect(r.X+8, r.Y+3, max(8, r.W-292), 32), msg, 12.5, 500, fg)
			label(p, rect(r.X+r.W-282, r.Y+3, 76, 32), fmt.Sprintf("%d px", o.Height), 12, 550, s.muted)
			p.Fill(rect(r.X+r.W-163, r.Y+11, 1, 16), s.rule, 0)
			for i, button := range o.buttons() {
				kind := []controlKind{copyButton, none, cancelButton, mapButton}[i]
				ctrl := control{kind: kind, box: button, selected: i == 3 && o.Visible, disabled: i == 3 && o.Preview.W == 0}
				fg = s.buttonBackground(p, ctrl, i == o.hover, i == o.down && i == o.hover)
				switch ScrollAction(i) {
				case AnnotateScroll:
					drawSymbol(p, control{kind: toolButton, id: int(Pen), box: rect(button.X, button.Y, 24, 30)}, fg, s)
					label(p, rect(button.X+22, button.Y, button.W-22, 30), o.Text("Annotate"), 12, 550, fg)
				default:
					drawSymbol(p, ctrl, fg, s)
				}
			}
		})
}
func (o *ScrollOverlay) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
		o.hover = -1
		for i, r := range o.buttons() {
			if inRect(r, ev.X, ev.Y) {
				o.hover = i
				break
			}
		}
		if ev.Kind == ui.InputPointerDown {
			o.down = o.hover
		}
		if ev.Kind == ui.InputPointerUp {
			if !ev.Canceled && o.hover >= 0 && o.hover == o.down && !(o.hover == int(ToggleScroll) && o.Preview.W == 0) {
				o.Perform(ScrollAction(o.hover))
			}
			o.down = -1
		}
	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeyEscape:
			o.Perform(CancelScroll)
		case ui.KeyEnter:
			o.Perform(FinishScroll)
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// ScrollPreview owns two small surfaces. The worker writes the back buffer
// while the window still displays the front one. Publish each frame with
// Bitmap.Update on the UI thread before requesting the next one.
type ScrollPreview struct {
	frames [2]image.RGBA
	back   int
}

// Tail samples only the last visible section. Its cost doesn't grow with
// document length, and the source never escapes into the renderer.
func (p *ScrollPreview) Tail(src *image.RGBA, w, h int) *image.RGBA {
	if src == nil || src.Rect.Empty() || w < 1 || h < 1 {
		return nil
	}
	w = min(w, src.Rect.Dx())
	maxH := h
	h = min(h, max(1, round(float32(src.Rect.Dy())*float32(w)/float32(src.Rect.Dx()))))
	rows := min(src.Rect.Dy(), max(1, int(math.Round(float64(h*src.Rect.Dx())/float64(w)))))
	part := src.Rect
	part.Min.Y = part.Max.Y - rows
	w, h = capture.ScaledSize(part.Dx(), part.Dy(), w, h)
	out := &p.frames[p.back]
	p.back ^= 1
	if cap(out.Pix) < w*h*4 {
		out.Pix = make([]byte, w*h*4, w*maxH*4)
	}
	out.Rect, out.Stride, out.Pix = image.Rect(0, 0, w, h), w*4, out.Pix[:w*h*4]
	draw.ApproxBiLinear.Scale(out, out.Rect, src, part, draw.Src, nil)
	return out
}
