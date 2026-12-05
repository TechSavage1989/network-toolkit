package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// fieldset is <fieldset> with its <legend> (.nt-find-mode,
// .nt-find-transparency): a 1 px border with a 7 px radius, broken where the
// legend sits on it, and 3 px 9 px 7 px padding below the legend.
type fieldset struct {
	ui.Box
	legend ui.Widget
	body   *ui.Box
}

func newFieldset(legend ui.Widget, children ...ui.Widget) *fieldset {
	f := &fieldset{legend: legend}
	f.body = &ui.Box{Node: ui.Node{Children: children}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 3}
	f.Axis, f.Align = ui.AxisColumn, ui.AlignStretch
	f.Children = []ui.Widget{legend, f.body}
	return f
}

func (f *fieldset) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	l := f.legend.Measure(x, avail)
	b := f.body.Measure(x, ui.Size{W: avail.W - 20, H: avail.H})
	return ui.Size{W: math.Max(l.W+28, b.W+20), H: l.H + b.H + 7}
}

func (f *fieldset) Layout(x *ui.Ctx, r ui.Rect) {
	f.Bounds = r
	l := f.legend.Measure(x, ui.Size{W: r.W, H: r.H})
	f.legend.Layout(x, ui.Rect{X: r.X + 14, Y: r.Y, W: l.W, H: l.H})
	b := f.body.Measure(x, ui.Size{W: r.W - 20, H: r.H})
	f.body.Layout(x, ui.Rect{X: r.X + 10, Y: r.Y + l.H, W: r.W - 20, H: math.Max(b.H, r.H-l.H-7)})
}

func (f *fieldset) Paint(x *ui.Ctx, c ui.Canvas) {
	lb := f.legend.Base().Bounds
	top := lb.Y + lb.H/2
	box := ui.Rect{X: f.Bounds.X, Y: top, W: f.Bounds.W, H: f.Bounds.Bottom() - top}
	c.StrokeRoundRect(box, 7, 1, x.Theme.Border)
	// The legend's gap: 4 px padding either side.
	c.FillRect(ui.Rect{X: lb.X - 4, Y: top - 1, W: lb.W + 8, H: 3}, x.Theme.Panel)
	f.legend.Paint(x, c)
	f.body.Paint(x, c)
}

// radio is input[type=radio] with its label (.nt-find-check: a 14 px circle,
// 6 px gap, 12 px text).
type radio struct {
	ui.Node
	Text     string
	Checked  bool
	FontSize float64
	OnSelect func()
}

func newRadio(text string, onSelect func()) *radio {
	r := &radio{Text: text, OnSelect: onSelect, FontSize: 12}
	r.Focusable, r.Cursor, r.Label = true, ui.CursorHand, text
	return r
}

func (r *radio) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(r.FontSize, ui.WeightNormal) }

func (r *radio) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(14 + 6 + x.Measure(r.font(x), r.Text).W), H: 18}
}
func (r *radio) Layout(_ *ui.Ctx, b ui.Rect) { r.Bounds = b }
func (r *radio) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	box := ui.Rect{X: r.Bounds.X, Y: r.Bounds.Y + (r.Bounds.H-14)/2, W: 14, H: 14}
	col := t.Text
	if r.Disabled {
		col = t.Faint
	}
	switch {
	case r.Checked && !r.Disabled:
		c.FillRoundRect(box, 7, t.Accent)
		c.FillRoundRect(box.Inset(ui.Uniform(3.5)), 3.5, t.Input)
	case r.Checked:
		c.FillRoundRect(box, 7, t.Faint)
		c.FillRoundRect(box.Inset(ui.Uniform(3.5)), 3.5, t.Input)
	default:
		bg, border := t.Input, t.Faint
		if r.Disabled {
			bg, border = t.Faint.WithAlpha(0.5), t.Faint.WithAlpha(0.5)
		} else if x.Hovered(r) {
			border = t.Muted
		}
		c.FillRoundRect(box, 7, bg)
		c.StrokeRoundRect(box, 7, 1, border)
	}
	ui.TextCentered(c, r.font(x), col, box.Right()+6, r.Bounds, r.Text)
	if x.Focused(r) {
		c.StrokeRoundRect(box.Inset(ui.Uniform(-3)), 10, 2, t.Accent)
	}
}
func (r *radio) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		return true
	case ui.MouseUp:
		if r.Bounds.Contains(e.Pos) && r.OnSelect != nil {
			r.OnSelect()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeySpace && r.OnSelect != nil {
			r.OnSelect()
			return true
		}
	}
	return false
}

// slider is input[type=range] (accent-color: the accent).
type slider struct {
	ui.Node
	Min, Max, Step, Value float64
	OnChange              func(float64)
	drag                  bool
}

func newSlider(lo, hi, step, value float64, label string, onChange func(float64)) *slider {
	s := &slider{Min: lo, Max: hi, Step: step, Value: value, OnChange: onChange}
	s.Focusable, s.Cursor, s.Label, s.Tooltip = true, ui.CursorHand, label, "Opacity when transparent"
	return s
}

func (s *slider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 120, H: 21} }
func (s *slider) Layout(_ *ui.Ctx, r ui.Rect)      { s.Bounds = r }

func (s *slider) track() ui.Rect {
	r := s.Bounds
	return ui.Rect{X: r.X + 8, Y: r.Y + 3 + (r.H-3)/2 - 2, W: r.W - 16, H: 4}
}

func (s *slider) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	tr := s.track()
	frac := (s.Value - s.Min) / (s.Max - s.Min)
	fill, rest := t.Accent, t.Muted
	if s.Disabled {
		fill, rest = t.Faint, t.Faint.WithAlpha(0.5)
	}
	c.FillRoundRect(tr, 2, rest)
	c.FillRoundRect(ui.Rect{X: tr.X, Y: tr.Y, W: tr.W * frac, H: tr.H}, 2, fill)
	cx := tr.X + tr.W*frac
	c.FillRoundRect(ui.Rect{X: cx - 8, Y: tr.Y + 2 - 8, W: 16, H: 16}, 8, fill)
	if x.Focused(s) {
		c.StrokeRoundRect(ui.Rect{X: cx - 11, Y: tr.Y + 2 - 11, W: 22, H: 22}, 11, 2, t.Accent)
	}
}

func (s *slider) set(v float64) {
	v = math.Round(v/s.Step) * s.Step
	v = math.Max(s.Min, math.Min(s.Max, v))
	if v != s.Value {
		s.Value = v
		if s.OnChange != nil {
			s.OnChange(v)
		}
	}
}

func (s *slider) at(p ui.Point) float64 {
	tr := s.track()
	return s.Min + (s.Max-s.Min)*math.Max(0, math.Min(1, (p.X-tr.X)/tr.W))
}

func (s *slider) Event(x *ui.Ctx, e *ui.Event) bool {
	if s.Disabled {
		return false
	}
	switch e.Kind {
	case ui.MouseDown:
		s.drag = true
		s.set(s.at(e.Pos))
		x.Capture(s)
		x.Invalidate()
		return true
	case ui.MouseMove:
		if s.drag {
			s.set(s.at(e.Pos))
			x.Invalidate()
		}
		return s.drag
	case ui.MouseUp:
		s.drag = false
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyArrowLeft, ui.KeyArrowDown:
			s.set(s.Value - s.Step)
		case ui.KeyArrowRight, ui.KeyArrowUp:
			s.set(s.Value + s.Step)
		case ui.KeyHome:
			s.set(s.Min)
		case ui.KeyEnd:
			s.set(s.Max)
		default:
			return false
		}
		x.Invalidate()
		return true
	}
	return false
}

// comboField is the Find window's input with its Clear button and the
// Show all choices button that lists the search history (dropdowns.js).
type comboField struct {
	ui.Node
	field  *ui.TextField
	toggle *ui.IconButton
	ctx    *ui.Ctx
}

func newComboField(label string, choices func() []string, onChange func(string)) *comboField {
	f := ui.NewTextField("", onChange)
	f.Compact, f.Mono, f.FontSize, f.Clear, f.Trailing = true, true, 12, true, 26
	f.Label = label
	c := &comboField{field: f}
	c.toggle = ui.NewIconButton("arrowdown", "Show all choices", nil)
	c.toggle.Plain, c.toggle.Size = true, 22
	c.toggle.Focusable = false // tabindex=-1: Tab goes from field to field
	c.toggle.OnClick = func() {
		x := c.ctx
		if x == nil {
			return
		}
		list := choices()
		items := make([]ui.MenuItem, 0, len(list))
		for _, v := range list {
			v := v
			items = append(items, ui.MenuItem{Text: v, Action: func() {
				f.SetValue(v)
				if f.OnChange != nil {
					f.OnChange(v)
				}
				x.Focus(f)
			}})
		}
		if len(items) == 0 {
			items = append(items, ui.MenuItem{Text: "No earlier searches", Disabled: true})
		}
		ui.OpenMenu(x, f.Bounds, items, f.Bounds.W)
	}
	c.Children = []ui.Widget{f, c.toggle}
	return c
}

func (c *comboField) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	return ui.Size{W: 120, H: 27}
}

func (c *comboField) Layout(x *ui.Ctx, r ui.Rect) {
	c.ctx = x
	c.Bounds = r
	c.field.Layout(x, r)
	c.toggle.Layout(x, ui.Rect{X: r.Right() - 28, Y: r.Y + (r.H-22)/2, W: 22, H: 22})
}

func (c *comboField) Paint(x *ui.Ctx, c2 ui.Canvas) {
	c.field.Paint(x, c2)
	t := x.Theme
	col := t.Muted
	if x.Hovered(c.toggle) {
		c2.FillRoundRect(c.toggle.Bounds, 5, t.Hover)
		col = t.Text
	}
	ui.Icon(c2, "arrowdown", ui.Rect{X: c.toggle.Bounds.X + 5, Y: c.toggle.Bounds.Y + 5, W: 12, H: 12}, col)
}

func (c *comboField) Event(*ui.Ctx, *ui.Event) bool { return false }
