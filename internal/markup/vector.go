package markup

import (
	"image"
	"image/color"

	"github.com/golang/freetype/raster"
	"golang.org/x/image/math/fixed"
)

// The editor uses device-independent points. The export path writes only
// covered scanline spans, without a bitmap or texture for each mark.
type vectorExport struct {
	scan    *raster.Rasterizer
	painter *raster.RGBAPainter
	path    raster.Path
}

func (e *vectorExport) render(dst *image.RGBA, m Mark, view transform, dpi float32) {
	if e.scan == nil {
		e.scan = raster.NewRasterizer(dst.Rect.Dx(), dst.Rect.Dy())
		e.scan.UseNonZeroWinding = true
		e.painter = raster.NewRGBAPainter(dst)
	}
	e.scan.Clear()
	e.path.Clear()
	toPixel := func(p [2]float32) fixed.Point26_6 {
		return fixed.Point26_6{X: fixed.Int26_6(round(p[0]*4) * 16), Y: fixed.Int26_6(round(p[1]*4) * 16)}
	}
	if m.Tool == Rectangle {
		r := m.Bounds().Add(image.Pt(int(view.x), int(view.y)))
		if r.Empty() {
			return
		}
		w := fixed.Int26_6(round(float32(m.Style.Width) * dpi * 64))
		a, b := fixed.P(r.Min.X, r.Min.Y), fixed.P(r.Max.X, r.Max.Y)
		e.scan.Start(a)
		e.scan.Add1(fixed.Point26_6{X: b.X, Y: a.Y})
		e.scan.Add1(b)
		e.scan.Add1(fixed.Point26_6{X: a.X, Y: b.Y})
		e.scan.Add1(a)
		if b.X-a.X > 2*w && b.Y-a.Y > 2*w {
			a = a.Add(fixed.Point26_6{X: w, Y: w})
			b = b.Sub(fixed.Point26_6{X: w, Y: w})
			e.scan.Start(a)
			e.scan.Add1(fixed.Point26_6{X: a.X, Y: b.Y})
			e.scan.Add1(b)
			e.scan.Add1(fixed.Point26_6{X: b.X, Y: a.Y})
			e.scan.Add1(a)
		}
	} else {
		shape, width := m.outline(view, dpi)
		if len(shape) < 2 {
			return
		}
		start := toPixel(shape[0])
		last := start
		e.path.Start(start)
		hasLine := false
		for _, q := range shape[1:] {
			if pos := toPixel(q); pos != last {
				e.path.Add1(pos)
				hasLine = true
				last = pos
			}
		}
		if !hasLine {
			return
		}
		if width > 0 {
			e.scan.AddStroke(e.path, fixed.Int26_6(round(width*64)), nil, nil)
		} else {
			e.path.Add1(start)
			e.scan.AddPath(e.path)
		}
	}
	c := m.Style.RGB
	e.painter.SetColor(color.RGBA{byte(c >> 16), byte(c >> 8), byte(c), 255})
	e.scan.Rasterize(e.painter)
}
