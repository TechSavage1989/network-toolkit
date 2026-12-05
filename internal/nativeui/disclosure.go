package nativeui

import "math"

// Disclosure is <details><summary>: a summary line with Chromium's
// disclosure triangle that shows or hides Body when clicked (Enter or Space
// on the focused summary too).
type Disclosure struct {
	Node
	Summary string
	Open    bool
	Body    Widget
	// SummarySize and SummaryWeight are the summary's font (default 12 px,
	// weight 600: #terminalPaletteDetails summary); SummaryTone its colour.
	SummarySize   float64
	SummaryWeight int
	SummaryTone   Tone
	// SummaryPad is the summary's vertical padding (6 px: padding:6px 0).
	SummaryPad float64
	// Gap is the space between the summary and the open body.
	Gap      float64
	OnToggle func(open bool)
	head     *disclosureHead
}

// NewDisclosure makes a closed-or-open disclosure around body.
func NewDisclosure(summary string, open bool, body Widget) *Disclosure {
	d := &Disclosure{Summary: summary, Open: open, Body: body, SummarySize: 12, SummaryWeight: WeightSemibold, SummaryTone: ToneText, SummaryPad: 6}
	d.head = &disclosureHead{d: d}
	d.head.Focusable, d.head.Cursor = true, CursorHand
	d.Children = []Widget{d.head, body}
	return d
}

// SetOpen opens or closes the body without calling OnToggle.
func (d *Disclosure) SetOpen(open bool) { d.Open = open }

func (d *Disclosure) font(x *Ctx) Font {
	size, weight := d.SummarySize, d.SummaryWeight
	if size <= 0 {
		size = 12
	}
	if weight == 0 {
		weight = WeightNormal
	}
	return x.Theme.SansFont(size, weight)
}

func (d *Disclosure) headH(x *Ctx) float64 { return LineHeight(d.font(x)) + 2*d.SummaryPad }

func (d *Disclosure) Measure(x *Ctx, avail Size) Size {
	f := d.font(x)
	w := d.markerW(f) + x.Measure(f, d.Summary).W
	h := d.headH(x)
	if d.Body != nil {
		d.Body.Base().Hidden = !d.Open
	}
	if d.Open && d.Body != nil {
		b := MeasureOf(x, d.Body, avail)
		w = math.Max(w, b.W)
		h += d.Gap + b.H
	}
	return measureFixed(&d.Node, Size{math.Ceil(w), h})
}

func (d *Disclosure) markerW(f Font) float64 { return math.Round(f.Size * 1.1) }

func (d *Disclosure) Layout(x *Ctx, r Rect) {
	d.Bounds = r
	hh := d.headH(x)
	d.head.Layout(x, Rect{r.X, r.Y, r.W, hh})
	if d.Body != nil {
		d.Body.Base().Hidden = !d.Open
		if d.Open {
			y := r.Y + hh + d.Gap
			d.Body.Layout(x, Rect{r.X, y, r.W, math.Max(0, r.Bottom()-y)})
		}
	}
}

func (d *Disclosure) Paint(x *Ctx, c Canvas) { PaintChildren(x, c, &d.Node) }

func (d *Disclosure) Event(*Ctx, *Event) bool { return false }

func (d *Disclosure) toggle() {
	d.Open = !d.Open
	if d.OnToggle != nil {
		d.OnToggle(d.Open)
	}
}

type disclosureHead struct {
	Node
	d *Disclosure
}

func (h *disclosureHead) Measure(*Ctx, Size) Size { return Size{h.Bounds.W, h.Bounds.H} }
func (h *disclosureHead) Layout(_ *Ctx, r Rect)   { h.Bounds = r }

func (h *disclosureHead) Paint(x *Ctx, c Canvas) {
	d := h.d
	f := d.font(x)
	col := d.SummaryTone.Color(x.Theme)
	r := h.Bounds
	lh := LineHeight(f)
	top := r.Y + d.SummaryPad
	// Chromium's disclosure-closed/open marker: a filled triangle about
	// 0.5em wide on the text's x-height centre.
	s := f.Size * 0.5
	cx, cy := r.X+s/2+0.5, top+lh*0.54
	var tri []Point
	if d.Open {
		tri = []Point{{cx - s/2, cy - s*0.35}, {cx + s/2, cy - s*0.35}, {cx, cy + s*0.5}}
	} else {
		tri = []Point{{cx - s*0.35, cy - s/2}, {cx + s*0.5, cy}, {cx - s*0.35, cy + s/2}}
	}
	c.FillPath([][]Point{tri}, col)
	tx := r.X + d.markerW(f)
	c.Text(f, col, tx, top, TextFits(c, f, d.Summary, r.Right()-tx))
	if x.FocusVisible(h) {
		tw := math.Min(c.MeasureText(f, d.Summary).W, r.Right()-tx)
		focusRing(c, x, Rect{r.X, top, tx - r.X + tw, lh}, 3)
	}
}

func (h *disclosureHead) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseDown:
		return e.Button == ButtonLeft
	case MouseUp:
		if e.Button == ButtonLeft && h.Bounds.Contains(e.Pos) {
			h.d.toggle()
			x.Invalidate()
		}
		return true
	case KeyDown:
		if e.Key == KeyEnter || e.Key == KeySpace {
			h.d.toggle()
			x.Invalidate()
			return true
		}
	}
	return false
}
