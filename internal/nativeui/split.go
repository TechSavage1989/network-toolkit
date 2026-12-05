package nativeui

import "math"

// Split stacks two panes with a draggable divider between them, as the
// graph workspace's grid (graph-workspace.css): the first pane gets
// Ratio of the space the divider leaves (minmax(MinA, Ratio fr)), the second
// the rest (minmax(MinB, 1-Ratio fr)). Collapsed hides the first pane and
// the divider. Drag, Up/Down (Shift for larger steps), Home/End and Enter
// (the default) move it; OnRatio reports each change, save true when the
// gesture ended (a release or a key).
type Split struct {
	Node
	A, B Widget
	// Ratio is the first pane's share, between MinRatio and MaxRatio.
	Ratio, MinRatio, MaxRatio, DefaultRatio float64
	// MinA and MinB are the panes' minimum heights; DividerH the divider's
	// height and Gap the space on each side of it.
	MinA, MinB, DividerH, Gap float64
	Collapsed                 bool
	OnRatio                   func(ratio float64, save bool)
	div                       *splitDivider
}

// NewSplit makes a vertical split of a over b.
func NewSplit(a, b Widget, ratio float64) *Split {
	s := &Split{A: a, B: b, Ratio: ratio, MinRatio: .3, MaxRatio: .75, DefaultRatio: .4, DividerH: 10, Gap: 4}
	s.div = &splitDivider{s: s}
	s.div.Focusable, s.div.Cursor = true, CursorResizeNS
	s.div.Label = "Resize graph and results"
	s.Children = []Widget{a, s.div, b}
	s.Grow = 1
	return s
}

func (s *Split) clampRatio(r float64) float64 {
	return math.Max(s.MinRatio, math.Min(s.MaxRatio, r))
}

func (s *Split) Measure(x *Ctx, avail Size) Size {
	h := s.MinB
	if !s.Collapsed {
		h += s.MinA + s.DividerH + 2*s.Gap
	}
	return Size{W: avail.W, H: h}
}

// heights splits r.H as CSS grid does with minmax(min, fr) tracks: each
// track gets its fraction of the free space unless that is under its
// minimum, which it then keeps while the other takes the rest.
func (s *Split) heights(total float64) (a, b float64) {
	if s.Collapsed {
		return 0, total
	}
	free := math.Max(0, total-s.DividerH-2*s.Gap)
	r := s.clampRatio(s.Ratio)
	a, b = free*r, free*(1-r)
	switch {
	case a < s.MinA && b < s.MinB:
		a, b = s.MinA, s.MinB
	case a < s.MinA:
		a, b = s.MinA, math.Max(s.MinB, free-s.MinA)
	case b < s.MinB:
		a, b = math.Max(s.MinA, free-s.MinB), s.MinB
	}
	return a, b
}

func (s *Split) Layout(x *Ctx, r Rect) {
	s.Bounds = r
	ha, hb := s.heights(r.H)
	s.A.Base().Hidden = s.Collapsed
	s.div.Hidden = s.Collapsed
	if s.Collapsed {
		s.B.Layout(x, Rect{r.X, r.Y, r.W, hb})
		return
	}
	s.A.Layout(x, Rect{r.X, r.Y, r.W, ha})
	y := r.Y + ha + s.Gap
	s.div.Layout(x, Rect{r.X, y, r.W, s.DividerH})
	s.B.Layout(x, Rect{r.X, y + s.DividerH + s.Gap, r.W, hb})
}

func (s *Split) Paint(x *Ctx, c Canvas) { PaintChildren(x, c, &s.Node) }

func (s *Split) Event(*Ctx, *Event) bool { return false }

// Shown is the first pane's share as laid out (displayedRatio).
func (s *Split) Shown() float64 {
	a, b := s.A.Base().Bounds.H, s.B.Base().Bounds.H
	if a > 0 && b > 0 {
		return a / (a + b)
	}
	return s.clampRatio(s.Ratio)
}

func (s *Split) set(r float64, save bool) {
	s.Ratio = s.clampRatio(r)
	if s.OnRatio != nil {
		s.OnRatio(s.Ratio, save)
	}
}

type splitDivider struct {
	Node
	s          *Split
	dragging   bool
	from, base float64
}

func (d *splitDivider) Measure(_ *Ctx, a Size) Size { return Size{W: a.W, H: d.s.DividerH} }
func (d *splitDivider) Layout(_ *Ctx, r Rect)       { d.Bounds = r }

func (d *splitDivider) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	col := t.Line
	if d.dragging || x.Hovered(d) || x.FocusVisible(d) {
		col = t.Border
	}
	r := d.Bounds
	c.FillRoundRect(r, 5, col)
	c.FillRoundRect(Rect{X: math.Round(r.X + r.W/2 - 16), Y: r.Y + 4, W: 32, H: 2}, 1, t.Faint)
	if x.FocusVisible(d) {
		c.StrokeRoundRect(Rect{r.X - 4, r.Y - 4, r.W + 8, r.H + 8}, 7, 2, t.Accent)
	}
}

func (d *splitDivider) Event(x *Ctx, e *Event) bool {
	s := d.s
	switch e.Kind {
	case MouseDown:
		if e.Button != ButtonLeft {
			return false
		}
		x.Focus(d)
		x.Capture(d)
		d.dragging, d.from, d.base = true, e.Pos.Y, s.Shown()
		return true
	case MouseMove:
		if d.dragging {
			ha, hb := s.A.Base().Bounds.H, s.B.Base().Bounds.H
			if ha+hb > 0 {
				s.set(d.base+(e.Pos.Y-d.from)/(ha+hb), false)
				x.Invalidate()
			}
		}
		return d.dragging
	case MouseUp:
		if d.dragging {
			d.dragging = false
			s.set(s.Ratio, true)
			x.Invalidate()
		}
		return true
	case KeyDown:
		step := .05
		if e.Shift() {
			step = .1
		}
		switch e.Key {
		case KeyArrowUp:
			s.set(s.Shown()-step, true)
		case KeyArrowDown:
			s.set(s.Shown()+step, true)
		case KeyHome:
			s.set(s.MinRatio, true)
		case KeyEnd:
			s.set(s.MaxRatio, true)
		case KeyEnter:
			s.set(s.DefaultRatio, true)
		default:
			return false
		}
		x.Invalidate()
		return true
	}
	return false
}

// DashedLine draws a dashed straight line: on long dashes, off long gaps
// (stroke-dasharray:on off).
func DashedLine(c Canvas, a, b Point, w, on, off float64, col Color) {
	dx, dy := b.X-a.X, b.Y-a.Y
	n := math.Hypot(dx, dy)
	if n == 0 || on <= 0 {
		return
	}
	ux, uy := dx/n, dy/n
	var segs [][]Point
	for d := 0.0; d < n; d += on + off {
		e := math.Min(n, d+on)
		segs = append(segs, []Point{{a.X + ux*d, a.Y + uy*d}, {a.X + ux*e, a.Y + uy*e}})
	}
	for _, s := range segs {
		c.Line(s[0], s[1], w, col)
	}
}
