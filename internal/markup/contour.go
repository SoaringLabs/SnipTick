package markup

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Use one outline for the GPU, the minimap and the full resolution export.
// StrokePolyline avoids a mask the size of the screen for every pointer move.
type contour [][2]float32

func (v *contour) to(x, y float32) {
	*v = append(*v, [2]float32{x, y})
}
func (v *contour) curve(cx, cy, x, y float32) {
	a := (*v)[len(*v)-1]
	// A quadratic's midpoint deviation falls by four per subdivision.
	dx, dy := a[0]+x-2*cx, a[1]+y-2*cy
	steps := min(128, max(1, int(math.Ceil(math.Sqrt(2*math.Hypot(float64(dx), float64(dy)))))))
	for i := 1; i <= steps; i++ {
		t := float32(i) / float32(steps)
		u := 1 - t
		v.to(u*u*a[0]+2*t*u*cx+t*t*x, u*u*a[1]+2*t*u*cy+t*t*y)
	}
}
func (v contour) closed() *ui.Path {
	path := new(ui.Path)
	if len(v) > 0 {
		path.MoveTo(v[0][0], v[0][1])
		for _, a := range v[1:] {
			path.LineTo(a[0], a[1])
		}
	}
	return path.Close()
}

func ellipseContour(r ui.Rect) contour {
	a, b := r.W/2, r.H/2
	if a <= 0 || b <= 0 {
		return nil
	}
	cx, cy := r.X+a, r.Y+b
	// Bound the sagitta to an eighth of a logical pixel. Use whole quadrants
	// so each extremum lands on its handle on wide and tall ellipses alike.
	n := 4 * clamp(int(math.Ceil(math.Pi*.5*math.Sqrt(float64(max(a, b))))), 6, 256)
	result := make(contour, n+1)
	for i := range n {
		s, c := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		result[i] = [2]float32{cx + a*float32(c), cy + b*float32(s)}
	}
	result[n] = result[0]
	return result
}

func arrowContour(ax, ay, bx, by, width, scale float32, two bool) contour {
	length := float32(math.Hypot(float64(bx-ax), float64(by-ay)))
	if length <= 0 {
		return nil
	}
	dx, dy := (bx-ax)/length, (by-ay)/length
	at := func(x, y float32) (float32, float32) { return ax + dx*x - dy*y, ay + dy*x + dx*y }
	head := min(10*scale+4*width, length*.68)
	if two {
		head = min(head, length*.4)
	}
	wing := head * .46
	neck := min(width, wing*.45)
	tail := neck * .23
	v := make(contour, 0, 10)
	v.to(ax, ay)
	if two {
		v.to(at(head, -wing))
		v.to(at(head*.76, -neck))
		x, y := at(length/2, -tail)
		u, w := at(length-head*.76, -neck)
		v.curve(x, y, u, w)
	} else {
		v.to(at(0, -tail))
		v.to(at(length-head*.76, -neck))
	}
	v.to(at(length-head, -wing))
	v.to(bx, by)
	v.to(at(length-head, wing))
	v.to(at(length-head*.76, neck))
	if two {
		x, y := at(length/2, tail)
		u, w := at(head*.76, neck)
		v.curve(x, y, u, w)
		v.to(at(head, wing))
	} else {
		v.to(at(0, tail))
	}
	return v
}

func (m Mark) outline(v transform, dpi float32) (contour, float32) {
	scale := dpi * v.zoom
	width := float32(m.Style.Width) * scale
	switch m.Tool {
	case Ellipse:
		r := v.box(m.Bounds())
		width = min(width, min(r.W, r.H)/2)
		return ellipseContour(inset(r, width/2)), width
	case Arrow:
		ax, ay := v.point(m.A)
		bx, by := v.point(m.B)
		if m.Style.Heads == 0 {
			return contour{{ax, ay}, {bx, by}}, width
		}
		return arrowContour(ax, ay, bx, by, width, scale, m.Style.Heads == 2), 0
	case Pen:
		if len(m.Points) < 2 {
			return nil, 0
		}
		path := make(contour, 0, len(m.Points)*2)
		path.to(v.point(m.Points[0]))
		for i := 1; i < len(m.Points)-1; i++ {
			x, y := v.point(m.Points[i])
			a, b := v.point(m.Points[i+1])
			path.curve(x, y, (x+a)/2, (y+b)/2)
		}
		path.to(v.point(m.Points[len(m.Points)-1]))
		return path, width
	}
	return nil, 0
}
