// Package markup implements the Windows capture editor. All artwork and
// selections live in original image pixels, independent of view zoom and DPI.
package markup

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	"sniptick/internal/capture"
)

type Tool uint8

const (
	Select Tool = iota
	Rectangle
	Ellipse
	Arrow
	Pen
	Redact
	Text
)

type Style struct {
	RGB    uint32
	Width  int
	Heads  int
	Solid  bool
	Family string
	Size   int
}
type Styles struct {
	Tools  [7]Style
	Recent []string
}

var colors = []uint32{0xEB3741, 0x2488E8, 0x28A662, 0xF4B52C, 0x20232A, 0xFFFFFF}
var textColors = []uint32{0x20232A, 0x5145CD, 0xEB3741, 0x2488E8, 0x28A662, 0xF4B52C, 0xFFFFFF}

func DefaultStyles() Styles {
	var out Styles
	for t := Rectangle; t <= Text; t++ {
		out.Tools[t] = Style{RGB: colors[0], Width: 1, Heads: 1, Size: 24}
	}
	out.Tools[Text].RGB = textColors[0]
	out.Tools[Arrow].Width = 2
	out.Tools[Pen].Width = 2
	return out
}
func (s *Styles) Validate() {
	defaults := DefaultStyles()
	for i, style := range s.Tools {
		if i == 0 {
			continue
		}
		palette := colors
		if Tool(i) == Text {
			palette = textColors
		}
		if !slices.Contains(palette, style.RGB) || style.Width != 1 && style.Width != 2 && style.Width != 4 || style.Heads < 0 || style.Heads > 2 || style.Size < 8 || style.Size > 144 || len(style.Family) > 256 {
			s.Tools[i] = defaults.Tools[i]
		}
	}
	s.Recent = s.Recent[:min(5, len(s.Recent))]
}
func (s *Styles) Remember(family string) {
	if family == "" {
		return
	}
	recent := []string{family}
	for _, f := range s.Recent {
		if f != family && len(recent) < 5 {
			recent = append(recent, f)
		}
	}
	s.Recent = recent
}

type Mark struct {
	Tool      Tool
	Style     Style
	A, B      image.Point
	Points    []image.Point
	Text      string
	Automatic bool
}

func (m Mark) Bounds() image.Rectangle {
	return image.Rect(m.A.X, m.A.Y, m.B.X, m.B.Y)
}
func (m Mark) moved(d image.Point) Mark {
	m.A = m.A.Add(d)
	m.B = m.B.Add(d)
	if m.Tool == Pen {
		pts := make([]image.Point, len(m.Points))
		for i, p := range m.Points {
			pts[i] = p.Add(d)
		}
		m.Points = pts
	}
	return m
}
func (m Mark) Hit(p image.Point, tolerance int) bool {
	r := m.Bounds()
	if !p.In(r.Inset(-tolerance - 1)) {
		return false
	}
	switch m.Tool {
	case Text, Redact:
		return p.In(r)
	case Rectangle:
		return !p.In(r.Inset(tolerance))
	case Ellipse:
		rx, ry := float64(r.Dx())/2, float64(r.Dy())/2
		if min(rx, ry) <= 1 {
			return false
		}
		d := math.Hypot((float64(p.X-r.Min.X)-rx)/rx, (float64(p.Y-r.Min.Y)-ry)/ry)
		return math.Abs(d-1)*min(rx, ry) <= float64(tolerance)
	case Arrow:
		return segmentDistance(m.A, m.B, p) <= float64(tolerance)
	case Pen:
		for i := 1; i < len(m.Points); i++ {
			if segmentDistance(m.Points[i-1], m.Points[i], p) <= float64(tolerance) {
				return true
			}
		}
	}
	return false
}
func segmentDistance(a, b, p image.Point) float64 {
	ab, ap := b.Sub(a), p.Sub(a)
	d := float64(ab.X*ab.X + ab.Y*ab.Y)
	if d == 0 {
		return math.Hypot(float64(ap.X), float64(ap.Y))
	}
	t := min(1, max(0, float64(ap.X*ab.X+ap.Y*ab.Y)/d))
	return math.Hypot(float64(ap.X)-t*float64(ab.X), float64(ap.Y)-t*float64(ab.Y))
}

type edit struct {
	marks    []Mark
	cleared  []Mark
	selected int
}
type Document struct {
	Source      *image.RGBA
	Region      image.Rectangle
	DPI         float32
	Marks       []Mark
	Selected    int
	undo, redo  []edit
	defaultFont string
	cleared     []Mark // immutable while held by an undo snapshot
}

func NewDocument(src *image.RGBA, dpi float32) *Document {
	if dpi <= 0 {
		dpi = 1
	}
	return &Document{Source: src, DPI: dpi, Selected: -1}
}

// The system font at capture time also applies to the offscreen export.
// Keep this out of the saved style so "System" remains device-specific.
func (d *Document) family(s Style) string {
	if s.Family != "" {
		return s.Family
	}
	return d.defaultFont
}
func (d *Document) snapshot() edit {
	return edit{marks: slices.Clone(d.Marks), selected: d.Selected, cleared: d.cleared}
}
func (d *Document) remember(e edit) {
	if len(d.undo) >= 100 {
		d.undo = d.undo[1:]
	}
	d.undo = append(d.undo, e)
	d.redo = nil
}
func (d *Document) CanUndo() bool { return len(d.undo) > 0 }
func (d *Document) Undo(redo bool) {
	from, to := &d.undo, &d.redo
	if redo {
		from, to = to, from
	}
	n := len(*from)
	if n == 0 {
		return
	}
	*to = append(*to, d.snapshot())
	last := (*from)[n-1]
	(*from)[n-1] = edit{}
	*from = (*from)[:n-1]
	d.Marks, d.Selected, d.cleared = last.marks, last.selected, last.cleared
}
func (d *Document) Add(m Mark) {
	d.remember(d.snapshot())
	d.Marks = append(d.Marks, m)
	d.Selected = len(d.Marks) - 1
}
func (d *Document) Delete() {
	if d.Selected < 0 || d.Selected >= len(d.Marks) {
		return
	}
	d.remember(d.snapshot())
	d.Marks = slices.Delete(d.Marks, d.Selected, d.Selected+1)
	d.Selected = -1
}
func (d *Document) AutoMasks(rects []image.Rectangle, style Style) int {
	before := d.snapshot()
	count := 0
	for _, r := range rects {
		r = r.Intersect(d.Region)
		if r.Empty() {
			continue
		}
		overlap := false
		for _, m := range d.Marks {
			if m.Tool != Redact {
				continue
			}
			i := r.Intersect(m.Bounds())
			if i.Dx()*i.Dy()*5 >= r.Dx()*r.Dy()*4 {
				overlap = true
				break
			}
		}
		if !overlap {
			d.Marks = append(d.Marks, Mark{Tool: Redact, A: r.Min, B: r.Max, Style: style, Automatic: true})
			count++
		}
	}
	if count > 0 {
		// A second detector can finish after the user cleared the first batch.
		// Preserve their choice until they explicitly restore automatic masks.
		if len(d.cleared) > 0 {
			d.cleared = append(slices.Clone(d.cleared), d.Marks[len(before.marks):]...)
			d.Marks = before.marks
			return count
		}
		d.remember(before)
	}
	return count
}
func (d *Document) RemoveAuto() {
	if len(d.cleared) > 0 {
		return
	}
	before := d.snapshot()
	kept := d.Marks[:0]
	selected := -1
	for i, m := range before.marks {
		if m.Automatic {
			d.cleared = append(d.cleared, m)
			continue
		}
		if i == before.selected {
			selected = len(kept)
		}
		kept = append(kept, m)
	}
	if len(d.cleared) > 0 {
		clear(d.Marks[len(kept):])
		d.Marks, d.Selected = kept, selected
		d.remember(before)
	}
}
func (d *Document) RestoreAuto() {
	if len(d.cleared) == 0 {
		return
	}
	d.remember(d.snapshot())
	// Match AppKit ordering. Hand-drawn corrections remain on top.
	if d.Selected >= 0 {
		d.Selected += len(d.cleared)
	}
	d.Marks = slices.Concat(d.cleared, d.Marks)
	d.cleared = nil
}
func (d *Document) redactionCounts() (auto, manual int) {
	for _, m := range d.Marks {
		if m.Tool != Redact || !d.Region.Overlaps(m.Bounds()) {
			continue
		}
		if m.Automatic {
			auto++
		} else {
			manual++
		}
	}
	return
}
func (d *Document) hasVisibleMarkup() bool {
	return slices.ContainsFunc(d.Marks, func(m Mark) bool { return d.Region.Overlaps(m.Bounds().Inset(-1)) })
}

const solidRGB = 0x181A20

func rgb(hex uint32) ui.Color             { return ui.RGB(byte(hex>>16), byte(hex>>8), byte(hex)) }
func pt(x, y int) image.Point             { return image.Pt(x, y) }
func round(x float32) int                 { return int(math.Round(float64(x))) }
func clamp(v, lo, hi int) int             { return min(max(lo, hi), max(lo, v)) }
func rect(x, y, w, h float32) ui.Rect     { return ui.Rect{X: x, Y: y, W: w, H: h} }
func minSize(r image.Rectangle) int       { return min(r.Dx(), r.Dy()) }
func inRect(r ui.Rect, x, y float32) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }
func inset(r ui.Rect, d float32) ui.Rect  { return rect(r.X+d, r.Y+d, r.W-2*d, r.H-2*d) }

// A mosaic consists only of the averages of whole blocks. A clipped sliver
// must never turn into a 1:1 image when a masked selection is resized.
func mosaic(src *image.RGBA, area image.Rectangle) *image.RGBA {
	r := area.Intersect(src.Rect)
	dim := minSize(r)
	if dim < 2 {
		return nil
	}
	block := clamp((dim+1)/3, 8, 24)
	if dim < 8 {
		block = dim
	}
	cols, rows := (r.Dx()+block-1)/block, (r.Dy()+block-1)/block
	out := image.NewRGBA(image.Rect(0, 0, cols, rows))
	for y := range rows {
		y0, y1 := r.Min.Y+y*r.Dy()/rows, r.Min.Y+(y+1)*r.Dy()/rows
		for x := range cols {
			x0, x1 := r.Min.X+x*r.Dx()/cols, r.Min.X+(x+1)*r.Dx()/cols
			red, green, blue := 0, 0, 0
			for row := y0; row < y1; row++ {
				off := src.PixOffset(x0, row)
				line := src.Pix[off : off+4*(x1-x0)]
				for len(line) >= 4 {
					red += int(line[0])
					green += int(line[1])
					blue += int(line[2])
					line = line[4:]
				}
			}
			n := (x1 - x0) * (y1 - y0)
			out.SetRGBA(x, y, color.RGBA{byte(red / n), byte(green / n), byte(blue / n), 255})
		}
	}
	return out
}
func (d *Document) applyMask(dst *image.RGBA, m Mark) {
	area := m.Bounds().Intersect(d.Region)
	if area.Empty() {
		return
	}
	r := area.Sub(d.Region.Min)
	var tile *image.RGBA
	if !m.Style.Solid && area == m.Bounds() {
		tile = mosaic(d.Source, area)
	}
	if tile == nil {
		draw.Draw(dst, r, image.NewUniform(color.RGBA{24, 26, 32, 255}), image.Point{}, draw.Src)
		return
	}
	w, h := tile.Bounds().Dx(), tile.Bounds().Dy()
	// Expand a scanline only once per mosaic row. Consecutive destination
	// scanlines then need one bulk copy, including at non-integral scales.
	previous := -1
	for y := range r.Dy() {
		base := dst.PixOffset(r.Min.X, r.Min.Y+y)
		line := dst.Pix[base : base+r.Dx()*4]
		sample := y * h / r.Dy()
		if sample == previous {
			copy(line, dst.Pix[base-dst.Stride:base-dst.Stride+len(line)])
			continue
		}
		previous = sample
		row := tile.Pix[sample*tile.Stride:]
		for x := range r.Dx() {
			i := x * w / r.Dx() * 4
			copy(line[x*4:x*4+4], row[i:i+4])
		}
	}
}

// Freeze copies metadata only. The immutable source can be encoded and
// composited on a worker after the overlay is gone.
func (d *Document) Freeze() *Document {
	return &Document{Source: d.Source, Region: d.Region.Intersect(d.Source.Rect), DPI: d.DPI, defaultFont: d.defaultFont, Marks: slices.Clone(d.Marks), Selected: -1}
}

// DetectionImage is for a new AI detection pass, including after the crop
// changes. Omit annotation text and conceal existing masks before scaling:
// even a resampling kernel just outside a mask must not see its source.
// Call on a frozen document, off the input thread.
func (d *Document) DetectionImage(limit int) *image.RGBA {
	if limit <= 0 || d.Region.Empty() || !d.Region.In(d.Source.Rect) {
		return nil
	}
	var src *image.RGBA
	for _, m := range d.Marks {
		if m.Tool != Redact || !m.Bounds().Overlaps(d.Region) {
			continue
		}
		if src == nil {
			src = capture.Crop(d.Source, d.Region)
		}
		m.Style.Solid = true
		d.applyMask(src, m)
	}
	if src == nil {
		src = d.Source.SubImage(d.Region).(*image.RGBA)
	}
	if src.Rect.Dx() <= limit && src.Rect.Dy() <= limit {
		return src
	}
	return capture.Thumbnail(src, limit, limit)
}

func (d *Document) Export() *image.RGBA {
	if d.Region.Empty() || !d.Region.In(d.Source.Rect) {
		return nil
	}
	if len(d.Marks) == 0 {
		return d.Source.SubImage(d.Region).(*image.RGBA)
	}
	dst := capture.Crop(d.Source, d.Region)
	var vector vectorExport
	view := transform{x: -float32(d.Region.Min.X), y: -float32(d.Region.Min.Y), zoom: 1}
	for _, m := range d.Marks {
		if m.Tool == Redact {
			continue
		}
		// Ordinary marks can share the exact editor rasterizer. A large path
		// would allocate a full mask and GPU atlas for every export tile.
		bounds := m.Bounds().Inset(-round(14 * d.DPI))
		if !bounds.Overlaps(d.Region) {
			continue
		}
		if m.Tool == Text || bounds.Dx()*bounds.Dy() <= 256*1024 && max(bounds.Dx(), bounds.Dy()) <= 1536 {
			d.renderLayer(dst, m)
		} else {
			vector.render(dst, m, view, d.DPI)
		}
	}
	// Apply redactions last, so neither other marks nor export scaling can
	// resurrect sensitive content. A mask is never a removable output layer.
	for _, m := range d.Marks {
		if m.Tool == Redact {
			d.applyMask(dst, m)
		}
	}
	return dst
}

// Retain the UI text engine for matching glyphs, wrapping and fallback.
// Clip to the affected area, including ink overhang and an antialiasing guard.
func (d *Document) renderLayer(dst *image.RGBA, m Mark) {
	ink := m.Bounds().Inset(-max(3, round(14*d.DPI))).Intersect(d.Region)
	if ink.Empty() {
		return
	}
	const side = 1024
	for y := ink.Min.Y; y < ink.Max.Y; y += side {
		for x := ink.Min.X; x < ink.Max.X; x += side {
			tile := image.Rect(x, y, x+side, y+side).Intersect(ink)
			edge := tile.Inset(-2).Intersect(d.Region)
			bitmap := ui.NewBitmap(dst.SubImage(edge.Sub(d.Region.Min)))
			view := transform{x: -float32(edge.Min.X), y: -float32(edge.Min.Y), zoom: 1}
			img := ui.Render(func(c *ui.Context) {
				ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
					p.ImageRegion(bitmap, ui.Rect{}, r, ui.ImageOptions{})
					d.paintMark(p, view, m)
				})
			}, edge.Dx(), edge.Dy(), 1)
			draw.Draw(dst, tile.Sub(d.Region.Min), img, tile.Min.Sub(edge.Min), draw.Src)
		}
	}
}
