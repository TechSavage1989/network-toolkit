package app

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// Small building blocks of the packet capture page. They live with the page
// (capture_*.go) so the shared controls in internal/nativeui stay untouched;
// any that other pages need can move there later.

// disclosure is <details><summary>: a summary row with the browser's
// disclosure triangle that shows or hides its body.
type disclosure struct {
	ui.Box
	Summary string
	// SummaryStyle is the summary's padding, font and colour.
	SummaryPad    ui.Insets
	SummarySize   float64
	SummaryWeight int
	SummaryTone   ui.Tone
	// SummaryBorder draws border-bottom:1px solid var(--line) under the summary.
	SummaryBorder bool
	Open          bool
	OnToggle      func(open bool)
	head          *disclosureHead
	body          ui.Widget
}

type disclosureHead struct {
	ui.Node
	d *disclosure
}

func newDisclosure(summary string, open bool, body ui.Widget) *disclosure {
	d := &disclosure{Summary: summary, Open: open, SummaryPad: ui.Sym(6, 3), SummarySize: 11, SummaryWeight: ui.WeightSemibold, SummaryTone: ui.ToneText, body: body}
	d.Axis = ui.AxisColumn
	d.head = &disclosureHead{d: d}
	d.head.Focusable, d.head.Cursor, d.head.Label = true, ui.CursorHand, summary
	d.Children = []ui.Widget{d.head, body}
	body.Base().Hidden = !open
	return d
}

func (d *disclosure) SetOpen(open bool) {
	d.Open = open
	d.body.Base().Hidden = !open
}

func (h *disclosureHead) font(x *ui.Ctx) ui.Font {
	return x.Theme.SansFont(h.d.SummarySize, h.d.SummaryWeight)
}

func (h *disclosureHead) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	f := h.font(x)
	pad := h.d.SummaryPad
	return ui.Size{W: pad.Left + 14 + x.Measure(f, h.d.Summary).W + pad.Right, H: pad.Top + ui.LineHeight(f) + pad.Bottom}
}
func (h *disclosureHead) Layout(_ *ui.Ctx, r ui.Rect) { h.Bounds = r }
func (h *disclosureHead) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	f := h.font(x)
	pad := h.d.SummaryPad
	col := h.d.SummaryTone.Color(t)
	if h.d.SummaryBorder {
		c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, t.Line)
	}
	cy := r.Y + pad.Top + ui.LineHeight(f)/2
	tx := r.X + pad.Left
	s := f.Size * 0.42
	if h.d.Open {
		c.FillPath([][]ui.Point{{{X: tx, Y: cy - s*0.6}, {X: tx + 2*s*0.85, Y: cy - s*0.6}, {X: tx + s*0.85, Y: cy + s*0.8}}}, col)
	} else {
		c.FillPath([][]ui.Point{{{X: tx + 1, Y: cy - s}, {X: tx + 1 + s*1.4, Y: cy}, {X: tx + 1, Y: cy + s}}}, col)
	}
	c.Text(f, col, tx+14, r.Y+pad.Top+(ui.LineHeight(f)-c.MeasureText(f, "Ag").H)/2, ui.TextFits(c, f, h.d.Summary, r.W-pad.Left-pad.Right-14))
	if x.FocusVisible(h) {
		c.StrokeRoundRect(r.Inset(ui.Uniform(1)), 4, 2, t.Accent)
	}
}
func (h *disclosureHead) Event(x *ui.Ctx, e *ui.Event) bool {
	toggle := func() {
		h.d.SetOpen(!h.d.Open)
		if h.d.OnToggle != nil {
			h.d.OnToggle(h.d.Open)
		}
		if x.UI != nil {
			x.UI.Layout()
		}
	}
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && h.Bounds.Contains(e.Pos) {
			toggle()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
			toggle()
			return true
		}
	}
	return false
}

// grid is display:grid with equal columns (repeat(n, minmax(0,1fr))).
// Rows are as tall as their tallest cell; cells stretch to the row.
type grid struct {
	ui.Node
	Cols        int
	Gap, RowGap float64
	// MinCol drops to fewer columns when a column would be narrower (auto-fit).
	MinCol float64
	rows   []float64
}

func newGrid(cols int, gap float64, cells ...ui.Widget) *grid {
	g := &grid{Cols: cols, Gap: gap, RowGap: gap}
	g.Children = cells
	return g
}

func (g *grid) cols(w float64) int {
	n := g.Cols
	if g.MinCol > 0 && !math.IsInf(w, 1) {
		fit := int((w + g.Gap) / (g.MinCol + g.Gap))
		if fit < 1 {
			fit = 1
		}
		if fit < n || g.Cols == 0 {
			n = fit
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

func (g *grid) visible() []ui.Widget {
	var out []ui.Widget
	for _, c := range g.Children {
		if ui.Visible(c) {
			out = append(out, c)
		}
	}
	return out
}

func (g *grid) measureRows(x *ui.Ctx, w float64) (float64, []float64) {
	kids := g.visible()
	n := g.cols(w)
	if math.IsInf(w, 1) {
		w = 1200
	}
	cw := (w - g.Gap*float64(n-1)) / float64(n)
	var rows []float64
	for i, c := range kids {
		if i%n == 0 {
			rows = append(rows, 0)
		}
		s := ui.MeasureOf(x, c, ui.Size{W: cw, H: math.Inf(1)})
		rows[len(rows)-1] = math.Max(rows[len(rows)-1], s.H)
	}
	return cw, rows
}

func (g *grid) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	_, rows := g.measureRows(x, avail.W)
	h := 0.0
	for i, r := range rows {
		if i > 0 {
			h += g.RowGap
		}
		h += r
	}
	w := avail.W
	if math.IsInf(w, 1) {
		w = 0
	}
	return ui.Size{W: w, H: h}
}

func (g *grid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	cw, rows := g.measureRows(x, r.W)
	n := g.cols(r.W)
	y := r.Y
	for i, c := range g.visible() {
		row, col := i/n, i%n
		if col == 0 && row > 0 {
			y += rows[row-1] + g.RowGap
		}
		c.Layout(x, ui.Rect{X: r.X + float64(col)*(cw+g.Gap), Y: y, W: cw, H: rows[row]})
	}
}
func (g *grid) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *grid) Event(*ui.Ctx, *ui.Event) bool { return false }

// cardButton is a bordered panel2 button (.packet-review-metrics>button,
// .packet-statistic): hover and focus draw the accent border. accent, when
// set, is box-shadow:inset 3px 0 <colour>.
type cardBox struct {
	ui.Box
	accent func(x *ui.Ctx) ui.Color
	active func() bool
	// flat is .packet-insight-event: no box, a line below, accent on hover.
	flat bool
}

func cardButton(children []ui.Widget, onClick func(), accent func(x *ui.Ctx) ui.Color) *cardBox {
	b := &cardBox{accent: accent}
	b.Axis, b.Gap, b.Align = ui.AxisColumn, 3, ui.AlignStart
	b.Children = children
	b.Focusable, b.Cursor = true, ui.CursorHand
	b.OnClick = onClick
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		if b.flat {
			st := ui.Style{Padding: ui.Sym(8, 7), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
			if x.Hovered(b) || x.FocusVisible(b) {
				st.Background, st.Border, st.BorderSides = x.Theme.AccentBg, x.Theme.Accent, nil
			}
			return st
		}
		st := ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 6, Padding: ui.Uniform(8)}
		if b.active != nil && b.active() {
			st.Background = x.Theme.AccentBg
		}
		if x.Hovered(b) || x.FocusVisible(b) || b.active != nil && b.active() {
			st.Border = x.Theme.Accent
		}
		return st
	}
	return b
}

func (b *cardBox) Paint(x *ui.Ctx, c ui.Canvas) {
	b.Box.Paint(x, c)
	r := b.Bounds
	if b.accent != nil {
		c.PushClip(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: 3, H: r.H - 2})
		c.FillRoundRect(r.Inset(ui.Uniform(1)), 5, b.accent(x))
		c.PopClip()
	}
	if x.Hovered(b) || x.FocusVisible(b) {
		c.StrokeRoundRect(r.Inset(ui.Uniform(1)), 5, 1, x.Theme.Accent)
	}
}

func (b *cardBox) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.KeyDown && (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && b.OnClick != nil {
		b.OnClick()
		return true
	}
	return b.Box.Event(x, e)
}

// styled wraps children in a column box with a theme-dependent style.
func styled(axis ui.Axis, gap float64, style func(t ui.Theme) ui.Style, children ...ui.Widget) *ui.Box {
	b := &ui.Box{Axis: axis, Gap: gap}
	if axis == ui.AxisRow {
		b.Align = ui.AlignCenter
	}
	b.Children = children
	b.StyleFn = func(x *ui.Ctx) ui.Style { return style(x.Theme) }
	return b
}

func para(s string, size float64, tone ui.Tone) *ui.Label {
	return &ui.Label{Text: s, Size: size, Tone: tone, Wrap: true}
}

func bold(s string, size float64) *ui.Label {
	return &ui.Label{Text: s, Size: size, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true}
}

func smallBtn(text, icon string, kind ui.ButtonKind, fn func()) *ui.Button {
	b := ui.NewButton(text, icon, kind, fn)
	b.Small = true
	return b
}

// iconGlyph paints an icon of the page's icon table at size in a tone colour.
func iconGlyph(name string, size float64, color func(x *ui.Ctx) ui.Color) *ui.Fixed {
	return &ui.Fixed{Node: ui.Node{FixedW: size, FixedH: size}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		ui.Icon(c, name, r, color(x))
	}}
}

func toneColor(t ui.Tone) func(x *ui.Ctx) ui.Color {
	return func(x *ui.Ctx) ui.Color { return t.Color(x.Theme) }
}
