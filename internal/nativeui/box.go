package nativeui

import "math"

// Axis is a Box's main direction.
type Axis int

const (
	AxisRow Axis = iota
	AxisColumn
)

// Align is cross-axis (align-items) or main-axis (justify-content) placement.
type Align int

const (
	AlignStretch Align = iota
	AlignStart
	AlignCenter
	AlignEnd
	AlignBetween // justify-content: space-between
)

// Style is the box decoration a CSS rule gives an element.
type Style struct {
	Background Color
	Border     Color
	BorderW    float64
	Radius     float64
	// BorderSides draws only some sides (top, right, bottom, left) when set.
	BorderSides *[4]bool
	Padding     Insets
}

// Paint draws the style into r.
func (s Style) Paint(c Canvas, r Rect) {
	if s.Background.A > 0 {
		if s.Radius > 0 {
			c.FillRoundRect(r, s.Radius, s.Background)
		} else {
			c.FillRect(r, s.Background)
		}
	}
	if s.Border.A == 0 || s.BorderW <= 0 {
		return
	}
	if s.BorderSides == nil {
		c.StrokeRoundRect(r, s.Radius, s.BorderW, s.Border)
		return
	}
	b, w := *s.BorderSides, s.BorderW
	if b[0] {
		c.FillRect(Rect{r.X, r.Y, r.W, w}, s.Border)
	}
	if b[1] {
		c.FillRect(Rect{r.Right() - w, r.Y, w, r.H}, s.Border)
	}
	if b[2] {
		c.FillRect(Rect{r.X, r.Bottom() - w, r.W, w}, s.Border)
	}
	if b[3] {
		c.FillRect(Rect{r.X, r.Y, w, r.H}, s.Border)
	}
}

// Sides returns a BorderSides value.
func Sides(top, right, bottom, left bool) *[4]bool { return &[4]bool{top, right, bottom, left} }

// Box is a flex container (display:flex with gap), the building block of every page.
type Box struct {
	Node
	Axis    Axis
	Gap     float64
	Align   Align // align-items
	Justify Align // justify-content (AlignStart, AlignCenter, AlignEnd, AlignBetween)
	Wrap    bool
	Style   Style
	// StyleFn, when set, picks the style at paint time (for theme-dependent boxes).
	StyleFn func(x *Ctx) Style
	// OnClick makes the whole box a click target.
	OnClick func()
}

// HBox and VBox make rows and columns.
func HBox(gap float64, children ...Widget) *Box {
	return &Box{Node: Node{Children: children}, Axis: AxisRow, Gap: gap, Align: AlignCenter}
}
func VBox(gap float64, children ...Widget) *Box {
	return &Box{Node: Node{Children: children}, Axis: AxisColumn, Gap: gap}
}

func (b *Box) style(x *Ctx) Style {
	if b.StyleFn != nil {
		return b.StyleFn(x)
	}
	return b.Style
}

func (b *Box) main(s Size) float64 {
	if b.Axis == AxisRow {
		return s.W
	}
	return s.H
}
func (b *Box) cross(s Size) float64 {
	if b.Axis == AxisRow {
		return s.H
	}
	return s.W
}

func (b *Box) visible() []Widget {
	out := make([]Widget, 0, len(b.Children))
	for _, c := range b.Children {
		if Visible(c) {
			out = append(out, c)
		}
	}
	return out
}

func (b *Box) Measure(x *Ctx, avail Size) Size {
	st := b.style(x)
	pad := st.Padding
	in := Size{avail.W - pad.Left - pad.Right, avail.H - pad.Top - pad.Bottom}
	kids := b.visible()
	var mainSum, crossMax float64
	if b.Wrap && b.Axis == AxisRow && !math.IsInf(in.W, 1) {
		lineW, lineH, total := 0.0, 0.0, 0.0
		widest := 0.0
		for _, c := range kids {
			s := MeasureOf(x, c, in)
			if lineW > 0 && lineW+b.Gap+s.W > in.W {
				total += lineH + b.Gap
				widest = math.Max(widest, lineW)
				lineW, lineH = 0, 0
			}
			if lineW > 0 {
				lineW += b.Gap
			}
			lineW += s.W
			lineH = math.Max(lineH, s.H)
		}
		widest = math.Max(widest, lineW)
		return Size{widest + pad.Left + pad.Right, total + lineH + pad.Top + pad.Bottom}
	}
	for i, c := range kids {
		s := MeasureOf(x, c, in)
		mainSum += b.main(s)
		if i > 0 {
			mainSum += b.Gap
		}
		crossMax = math.Max(crossMax, b.cross(s))
	}
	if b.Axis == AxisRow {
		return Size{mainSum + pad.Left + pad.Right, crossMax + pad.Top + pad.Bottom}
	}
	return Size{crossMax + pad.Left + pad.Right, mainSum + pad.Top + pad.Bottom}
}

func (b *Box) Layout(x *Ctx, r Rect) {
	b.Bounds = r
	st := b.style(x)
	in := r.Inset(st.Padding)
	kids := b.visible()
	if len(kids) == 0 {
		return
	}
	if b.Wrap && b.Axis == AxisRow {
		b.layoutWrap(x, in, kids)
		return
	}
	sizes := make([]Size, len(kids))
	total, grow := 0.0, 0.0
	avail := Size{in.W, in.H}
	if b.Axis == AxisRow {
		avail.W = math.Inf(1)
	} else {
		avail.H = math.Inf(1)
	}
	for i, c := range kids {
		sizes[i] = MeasureOf(x, c, avail)
		// A child that fills whatever it is given reports an infinite size
		// along the free axis: it takes no space until the grow share.
		if math.IsInf(sizes[i].W, 0) || math.IsNaN(sizes[i].W) {
			sizes[i].W = 0
		}
		if math.IsInf(sizes[i].H, 0) || math.IsNaN(sizes[i].H) {
			sizes[i].H = 0
		}
		total += b.main(sizes[i])
		grow += c.Base().Grow
	}
	total += b.Gap * float64(len(kids)-1)
	space := b.main(Size{in.W, in.H}) - total
	// Shrink: take overflow from Grow/Shrink children first, in proportion.
	if space < 0 {
		var shrinkable float64
		for i, c := range kids {
			if c.Base().Grow > 0 || c.Base().Shrink {
				shrinkable += b.main(sizes[i])
			}
		}
		if shrinkable > 0 {
			f := math.Max(0, 1+space/shrinkable)
			for i, c := range kids {
				if c.Base().Grow > 0 || c.Base().Shrink {
					if b.Axis == AxisRow {
						sizes[i].W *= f
					} else {
						sizes[i].H *= f
					}
				}
			}
			space = 0
		}
	}
	pos := b.main(Size{in.X, in.Y})
	gap := b.Gap
	if grow == 0 && space > 0 {
		switch b.Justify {
		case AlignCenter:
			pos += space / 2
		case AlignEnd:
			pos += space
		case AlignBetween:
			if len(kids) > 1 {
				gap += space / float64(len(kids)-1)
			}
		}
	}
	crossSize := b.cross(Size{in.W, in.H})
	crossStart := b.cross(Size{in.X, in.Y})
	for i, c := range kids {
		m := b.main(sizes[i])
		if grow > 0 && space > 0 {
			m += space * c.Base().Grow / grow
		}
		cs := b.cross(sizes[i])
		co := crossStart
		switch b.Align {
		case AlignStretch:
			cs = crossSize
		case AlignCenter:
			co += (crossSize - cs) / 2
		case AlignEnd:
			co += crossSize - cs
		}
		if cs > crossSize {
			cs = crossSize
		}
		var cr Rect
		if b.Axis == AxisRow {
			cr = Rect{pos, co, m, cs}
		} else {
			cr = Rect{co, pos, cs, m}
		}
		c.Layout(x, cr)
		pos += m + gap
	}
}

func (b *Box) layoutWrap(x *Ctx, in Rect, kids []Widget) {
	px, py, lineH := in.X, in.Y, 0.0
	for _, c := range kids {
		s := MeasureOf(x, c, Size{in.W, math.Inf(1)})
		if px > in.X && px+s.W > in.Right() {
			px, py = in.X, py+lineH+b.Gap
			lineH = 0
		}
		c.Layout(x, Rect{px, py, math.Min(s.W, in.W), s.H})
		px += s.W + b.Gap
		lineH = math.Max(lineH, s.H)
	}
}

func (b *Box) Paint(x *Ctx, c Canvas) {
	st := b.style(x)
	st.Paint(c, b.Bounds)
	c.PushClip(b.Bounds)
	PaintChildren(x, c, &b.Node)
	c.PopClip()
}

func (b *Box) Event(x *Ctx, e *Event) bool {
	if b.OnClick != nil && e.Kind == MouseUp && e.Button == ButtonLeft && b.Bounds.Contains(e.Pos) {
		b.OnClick()
		return true
	}
	return b.OnClick != nil && e.Kind == MouseDown
}

// Spacer grows to fill the remaining space in a Box.
func Spacer() Widget { return &spacer{Node: Node{Grow: 1}} }

type spacer struct{ Node }

func (s *spacer) Measure(*Ctx, Size) Size { return Size{} }
func (s *spacer) Layout(_ *Ctx, r Rect)   { s.Bounds = r }
func (s *spacer) Paint(*Ctx, Canvas)      {}
func (s *spacer) Event(*Ctx, *Event) bool { return false }

// Fixed is a widget of a fixed size that paints with a function (separators, swatches).
type Fixed struct {
	Node
	PaintFn func(x *Ctx, c Canvas, r Rect)
}

func (f *Fixed) Measure(*Ctx, Size) Size { return Size{f.FixedW, f.FixedH} }
func (f *Fixed) Layout(_ *Ctx, r Rect)   { f.Bounds = r }
func (f *Fixed) Paint(x *Ctx, c Canvas) {
	if f.PaintFn != nil {
		f.PaintFn(x, c, f.Bounds)
	}
}
func (f *Fixed) Event(*Ctx, *Event) bool { return false }
