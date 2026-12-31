package markup

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

// transform maps physical source pixels to logical window coordinates. No
// display transform enters the undo history or changes the output dimensions.
type transform struct{ x, y, zoom float32 }

func (v transform) point(a image.Point) (float32, float32) {
	return v.x + float32(a.X)*v.zoom, v.y + float32(a.Y)*v.zoom
}
func (v transform) pixel(x, y float32) image.Point {
	return pt(round((x-v.x)/v.zoom), round((y-v.y)/v.zoom))
}
func (v transform) box(r image.Rectangle) ui.Rect {
	x, y := v.point(r.Min)
	return rect(x, y, float32(r.Dx())*v.zoom, float32(r.Dy())*v.zoom)
}

func (d *Document) paintMark(p *ui.Painter, v transform, m Mark) {
	r := v.box(m.Bounds())
	scale := d.DPI * v.zoom
	color := rgb(m.Style.RGB)
	width := float32(m.Style.Width) * scale
	switch m.Tool {
	case Rectangle:
		p.Stroke(r, color, 0, min(width, min(r.W, r.H)/2))
	case Ellipse, Arrow, Pen:
		// Keep a filled arrow's texture narrow even on a 4K diagonal.
		if m.Tool == Arrow && m.Style.Heads > 0 && r.W*r.H > 512*1024 {
			ax, ay := v.point(m.A)
			bx, by := v.point(m.B)
			length := float32(math.Hypot(float64(bx-ax), float64(by-ay)))
			degrees := float32(math.Atan2(float64(by-ay), float64(bx-ax)) * 180 / math.Pi)
			p.Transform(ui.Rotation(degrees), ax, ay, func() {
				p.FillPath(arrowContour(ax, ay, ax+length, ay, width, scale, m.Style.Heads == 2).closed(), color)
			})
			return
		}
		shape, w := m.outline(v, d.DPI)
		if len(shape) < 2 {
			return
		}
		if w == 0 {
			p.FillPath(shape.closed(), color)
		} else {
			p.StrokePolyline(shape, w, color)
		}
	case Text:
		if m.Text != "" && r.W > 0 && r.H > 0 {
			p.RichText(r.X, r.Y, r.W, ui.Span{Text: m.Text, Font: d.family(m.Style), Size: float32(m.Style.Size) * scale, Color: color})
		}
	}
}

type palette struct {
	dark                                           bool
	ink, muted, accent, paper, rule, hover, active ui.Color
}

func scheme(dark bool) palette {
	if dark {
		return palette{true, rgb(0xF3F3F5), rgb(0xB2B2BA), rgb(0xA5B4FC), ui.RGBA(39, 39, 43, .985), ui.RGBA(255, 255, 255, .16), ui.RGBA(255, 255, 255, .1), ui.RGBA(165, 180, 252, .22)}
	}
	return palette{false, rgb(0x22232A), rgb(0x656670), rgb(0x5145CD), ui.RGBA(253, 253, 254, .985), ui.RGBA(20, 21, 26, .14), ui.RGBA(25, 25, 32, .066), ui.RGBA(81, 69, 205, .12)}
}
func panel(p *ui.Painter, r ui.Rect, radius float32, s palette) {
	p.Shadow(r, radius, 0, 3, 12, 0, ui.RGBA(0, 0, 0, .18))
	p.Fill(r, s.paper, radius)
	p.Stroke(r, s.rule, radius, .75)
}
func label(p *ui.Painter, r ui.Rect, word string, size float32, weight int, fg ui.Color) {
	span := ui.Span{Text: word, Size: size, Weight: weight, Color: fg}
	w, h := p.MeasureText(0, span)
	p.Clip(r, 0, func() { p.RichText(r.X+max(0, (r.W-w)*.5), r.Y+(r.H-h)*.5, 0, span) })
}
func line(p *ui.Painter, c ui.Color, w float32, coords ...float32) {
	if len(coords) < 4 {
		return
	}
	path := new(ui.Path).MoveTo(coords[0], coords[1])
	for i := 2; i+1 < len(coords); i += 2 {
		path.LineTo(coords[i], coords[i+1])
	}
	p.StrokePath(path, w, c)
}
func boxShade(p *ui.Painter, screen, r ui.Rect, c ui.Color) {
	if r.W <= 0 || r.H <= 0 {
		p.Fill(screen, c, 0)
		return
	}
	p.Fill(rect(screen.X, screen.Y, screen.W, r.Y-screen.Y), c, 0)
	p.Fill(rect(screen.X, r.Y+r.H, screen.W, screen.Y+screen.H-r.Y-r.H), c, 0)
	p.Fill(rect(screen.X, r.Y, r.X-screen.X, r.H), c, 0)
	p.Fill(rect(r.X+r.W, r.Y, screen.X+screen.W-r.X-r.W, r.H), c, 0)
}

func handles(p *ui.Painter, r ui.Rect, active int, s palette) {
	// Use high-contrast corner arms and short side capsules, just like the
	// AppKit region handles. The white core stays visible over busy wallpaper.
	w, h := r.W, r.H
	x, y := r.X, r.Y
	arm := min(float32(12), max(1.5, min(w, h)/2-1))
	for i := range 8 {
		if i%2 != 0 && ((i == 1 || i == 5) && w < 48 || (i == 3 || i == 7) && h < 48) {
			continue
		}
		var v []float32
		switch i {
		case 0:
			v = []float32{x, y + arm, x, y, x + arm, y}
		case 1:
			v = []float32{x + w/2 - 9, y, x + w/2 + 9, y}
		case 2:
			v = []float32{x + w - arm, y, x + w, y, x + w, y + arm}
		case 3:
			v = []float32{x + w, y + h/2 - 9, x + w, y + h/2 + 9}
		case 4:
			v = []float32{x + w, y + h - arm, x + w, y + h, x + w - arm, y + h}
		case 5:
			v = []float32{x + w/2 - 9, y + h, x + w/2 + 9, y + h}
		case 6:
			v = []float32{x + arm, y + h, x, y + h, x, y + h - arm}
		case 7:
			v = []float32{x, y + h/2 - 9, x, y + h/2 + 9}
		}
		weight := float32(4)
		if i == active {
			weight = 4.6
		}
		line(p, rgb(0xffffff), weight, v...)
		line(p, s.accent, weight-1.8, v...)
	}
}

// The native toolbar resolves enabled, hover, press and selected states
// independently. In particular the confirm button always has a solid fill.
type controlInk struct {
	glyph, fill, border ui.Color
	width               float32
}

func (s palette) visual(b control, hovered, pressed, contrast bool) controlInk {
	white := rgb(0xffffff)
	black := rgb(0)
	neutral := black
	if s.dark {
		neutral = white
	}
	tone := func(light, dark float32) float32 {
		if s.dark {
			return dark
		}
		return light
	}
	edge := func(light, dark, high float32) float32 {
		if contrast {
			return high
		}
		return tone(light, dark)
	}
	v := controlInk{glyph: neutral.Alpha(tone(.76, .84)), width: 1}
	if contrast {
		v.width = 1.25
	}
	switch {
	case b.disabled:
		v.glyph = neutral.Alpha(tone(.25, .26))
	case b.kind == copyButton:
		v.fill = s.accent
		if hovered || pressed {
			k := float32(.09)
			if pressed {
				k = .19
			}
			v.fill = v.fill.Mix(neutral, k)
		}
		v.glyph = white
		if s.dark {
			v.glyph = rgb(0x171334)
		}
		v.border = v.glyph.Alpha(edge(.12, .12, .65))
	case b.kind == colorButton:
		v.glyph = s.accent
	case b.selected:
		v.glyph = s.accent
		v.fill = s.accent.Alpha(tone(.14, .20))
		v.border = s.accent.Alpha(edge(.26, .32, .55))
		if pressed {
			v.fill = s.accent.Alpha(tone(.26, .34))
			v.border = s.accent.Alpha(edge(.36, .42, .65))
			v.glyph = rgb(0x4338B8)
			if s.dark {
				v.glyph = rgb(0xC7D2FE)
			}
		} else if hovered {
			v.fill = s.accent.Alpha(tone(.20, .26))
			v.border = s.accent.Alpha(edge(.32, .36, .58))
		}
	case hovered || pressed:
		if pressed {
			v.fill = neutral.Alpha(tone(.12, .18))
			v.glyph = neutral.Alpha(tone(.95, .98))
		} else {
			v.fill = neutral.Alpha(tone(.06, .10))
			v.glyph = neutral.Alpha(tone(.90, .95))
		}
		if contrast {
			v.border = neutral.Alpha(tone(.30, .35))
		}
	}
	return v
}
func (s palette) buttonBackground(p *ui.Painter, b control, hovered, pressed bool) ui.Color {
	v := s.visual(b, hovered, pressed, p.Preferences().HighContrast)
	r := inset(b.box, .5)
	if v.fill.A > 0 {
		p.Fill(r, v.fill, 6)
	}
	if v.border.A > 0 {
		p.Stroke(r, v.border, 6, v.width)
	}
	return v.glyph
}
