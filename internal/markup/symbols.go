package markup

import "github.com/egoist/mygo/ui"

// Optical bounds match the Mac controls. These paths do not depend on a
// symbol font being installed, including on a clean Windows desktop.
func drawSymbol(p *ui.Painter, b control, fg ui.Color, s palette) {
	r := b.box
	x, y := r.X+r.W/2, r.Y+r.H/2
	const w = 1.55
	stroke := func(v ...float32) {
		for i := 0; i+1 < len(v); i += 2 {
			v[i] += x
			v[i+1] += y
		}
		line(p, fg, w, v...)
	}
	border := func(width, height float32) { p.Stroke(rect(x-width/2, y-height/2, width, height), fg, 2.6, w) }
	switch b.kind {
	case toolButton:
		switch Tool(b.id) {
		case Rectangle:
			border(17, 13)
		case Ellipse:
			p.StrokePath(new(ui.Path).Circle(x, y, 7), w, fg)
		case Arrow:
			stroke(-6, 6, 6, -6)
			stroke(-4, -6, 6, -6, 6, 4)
		case Pen:
			path := new(ui.Path).MoveTo(x-8, y+4).CubeTo(x-7, y-1, x, y-10, x+1, y-6).
				CubeTo(x+2, y-3, x-6, y+6, x-3, y+6).CubeTo(x, y+6, x+4, y-6, x+5, y-2).
				CubeTo(x+5, y, x+1, y+5, x+4, y+5).QuadTo(x+6, y+5, x+8, y+2)
			p.StrokePath(path, w, fg)
		case Redact:
			border(17, 13)
			p.Clip(rect(x-7.25, y-5.25, 14.5, 10.5), 1, func() {
				for i := range 4 {
					for j := range 3 {
						if (i+j)%2 == 0 {
							p.Fill(rect(x-7.25+float32(i)*3.625, y-5.25+float32(j)*3.5, 3.625, 3.5), fg, 0)
						}
					}
				}
			})
		case Text:
			border(15, 15)
			stroke(-3.5, -2, -3.5, -3.5, 3.5, -3.5, 3.5, -2)
			stroke(0, -3.5, 0, 3.5)
			stroke(-1.5, 3.5, 1.5, 3.5)
		case Select:
			p.StrokePath(new(ui.Path).MoveTo(x-6, y).LineTo(x-6, y-5).QuadTo(x-5, y-7, x-4, y-5).LineTo(x-4, y).
				LineTo(x-4, y-7).QuadTo(x-2.5, y-9, x-1, y-7).LineTo(x-1, y-1).LineTo(x-1, y-6).
				QuadTo(x+.5, y-8, x+2, y-6).LineTo(x+2, y).LineTo(x+2, y-4).QuadTo(x+3.5, y-6, x+5, y-4).
				LineTo(x+5, y+2).QuadTo(x+5, y+8, x, y+8).QuadTo(x-4, y+8, x-8, y+2).QuadTo(x-9, y, x-6, y), 1.35, fg)
		}
	case undoButton:
		p.StrokePath(new(ui.Path).MoveTo(x+5, y+5).CubeTo(x+10, y-3, x+2, y-3, x-1, y-3).LineTo(x-6, y-3), w, fg)
		stroke(-2, -7, -6, -3, -2, 1)
	case ocrButton:
		for _, a := range []float32{-1, 1} {
			for _, c := range []float32{-1, 1} {
				p.StrokePath(new(ui.Path).MoveTo(x+7.5*a, y+3.5*c).LineTo(x+7.5*a, y+5*c).QuadTo(x+7.5*a, y+7*c, x+5.5*a, y+7*c).LineTo(x+4*a, y+7*c), w, fg)
			}
		}
		for _, v := range []float32{-3, 0, 3} {
			p.Line(x-4, y+v, x+4, y+v, 1.25, fg)
		}
	case translateButton:
		stroke(-8, -5, 1, -5)
		stroke(-4, -7, -4, -5)
		p.StrokePath(new(ui.Path).MoveTo(x-1, y-5).QuadTo(x-2, y+1, x-7, y+4), 1.4, fg)
		p.StrokePath(new(ui.Path).MoveTo(x-6, y-2).QuadTo(x-5, y, x-1, y+2), 1.4, fg)
		stroke(0, 7, 4, -3, 8, 7)
		stroke(1.4, 4, 6.6, 4)
	case scrollButton:
		border(15, 16)
		stroke(0, -4.5, 0, 4.5)
		stroke(-2.7, -2, 0, -4.5, 2.7, -2)
		stroke(-2.7, 2, 0, 4.5, 2.7, 2)
	case cancelButton:
		stroke(-5.5, -5.5, 5.5, 5.5)
		stroke(-5.5, 5.5, 5.5, -5.5)
	case copyButton:
		line(p, fg, 2, x-7, y, x-2, y+5, x+7, y-6)
	case mapButton:
		border(17, 14)
		stroke(2, -6, 2, 6)
	case strokeButton:
		p.Line(x-7, y, x+7, y, float32(b.id), fg)
	case headButton:
		stroke(-8, 0, 8, 0)
		if b.id > 0 {
			stroke(4, -4, 8, 0, 4, 4)
		}
		if b.id == 2 {
			stroke(-4, -4, -8, 0, -4, 4)
		}
	case colorButton:
		q := rect(x-7, y-7, 14, 14)
		p.Fill(q, rgb(uint32(b.id)), 7)
		p.Stroke(q, s.rule, 7, .8)
		if b.selected {
			p.Stroke(inset(q, -3), s.accent, 10, 1.7)
		}
	case solidButton:
		if b.id == 1 {
			p.Fill(rect(x-7, y-5, 14, 10), fg, 1.8)
		} else {
			border(14, 11)
			for i := range 4 {
				for j := range 3 {
					if (i+j)%2 == 0 {
						p.Fill(rect(x-6.5+float32(i)*3.25, y-5+float32(j)*3.33, 3.25, 3.33), fg, 0)
					}
				}
			}
		}
	case autoButton:
		sparkle := func(dx, dy, rad float32) {
			u, v := x+dx, y+dy
			c := rad * .23
			p.FillPath(new(ui.Path).MoveTo(u, v-rad).QuadTo(u+c, v-c, u+rad, v).QuadTo(u+c, v+c, u, v+rad).QuadTo(u-c, v+c, u-rad, v).QuadTo(u-c, v-c, u, v-rad).Close(), fg)
		}
		sparkle(-1.4, 1.4, 6.1)
		sparkle(4, -4.5, 3)
		if b.id == 0 {
			stroke(-6, -6, 6, 6)
		}
	case deleteButton:
		stroke(-6, -5, 6, -5)
		stroke(-2, -5, -2, -7, 2, -7, 2, -5)
		stroke(-5, -4, -4, 6, 4, 6, 5, -4)
		stroke(-1.5, -2, -1.5, 3)
		stroke(1.5, -2, 1.5, 3)
	case minusButton:
		stroke(-5, 0, 5, 0)
	case plusButton:
		stroke(-5, 0, 5, 0)
		stroke(0, -5, 0, 5)
	case familyButton, sizeButton:
		label(p, rect(r.X+4, r.Y, r.W-22, r.H), b.caption, 12, 500, fg)
		line(p, s.muted, 1.3, r.X+r.W-13, y-1.5, r.X+r.W-10, y+1.5, r.X+r.W-7, y-1.5)
	default:
		label(p, inset(r, 2), b.caption, 12, 500, fg)
	}
}
