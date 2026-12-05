package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// toolButton is a Text Editor toolbar button (editorToolButton): .btn.small
// with the toolbar's override (min-height 26 px plus border, 4 px 8 px
// padding, 11 px text, 6 px radius) showing its 16 px icon, or its text when
// More → View → Toolbar buttons is Text.
type toolButton struct {
	ui.Node
	Icon, Text string
	Primary    bool
	// Pressed is aria-pressed="true" (Compare, Split, Find, Replace).
	Pressed bool
	// TextOnly buttons (More) never show an icon.
	TextOnly bool
	Chevron  bool
	OnClick  func()
	labels   *bool // true while the toolbar shows text
}

func newToolButton(icon, label, text, tooltip string, labels *bool, onClick func()) *toolButton {
	b := &toolButton{Icon: icon, Text: text, OnClick: onClick, labels: labels}
	b.Focusable, b.Cursor, b.Label, b.Tooltip = true, ui.CursorHand, label, tooltip
	return b
}

func (b *toolButton) showText() bool {
	return b.TextOnly || b.labels != nil && *b.labels || b.Icon == ""
}

func (b *toolButton) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(11, ui.WeightSemibold) }

func (b *toolButton) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	if !b.showText() {
		return ui.Size{W: 34, H: 28}
	}
	w := 16 + 2 + x.Measure(b.font(x), b.Text).W
	if b.Chevron {
		w += 5 + 14
	}
	return ui.Size{W: math.Ceil(w), H: 28}
}

func (b *toolButton) Layout(_ *ui.Ctx, r ui.Rect) { b.Bounds = r }

func (b *toolButton) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := b.Bounds
	bg, border, fg := ui.Transparent, t.Border, t.Text
	hover := x.Hovered(b) && !b.Disabled
	switch {
	case b.Primary:
		bg, border, fg = t.Accent, t.Accent, t.PrimaryText
		if hover {
			bg, border = bg.Brightness(1.08), border.Brightness(1.08)
		}
	case b.Pressed:
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
		if hover {
			bg, border = t.Hover, t.Faint
		}
	case hover:
		bg, border = t.Hover, t.Faint
	}
	if b.TextOnly && !b.Primary && !b.Pressed {
		fg = t.Muted
	}
	if b.Disabled {
		bg, border, fg = bg.WithAlpha(0.45), border.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, border)
	if b.showText() {
		f := b.font(x)
		tw := c.MeasureText(f, b.Text).W
		w := tw
		if b.Chevron {
			w += 5 + 14
		}
		px := r.X + (r.W-w)/2
		ui.TextCentered(c, f, fg, px, r, b.Text)
		if b.Chevron {
			ui.Icon(c, "arrowdown", ui.Rect{X: px + tw + 5, Y: r.Y + (r.H-14)/2, W: 14, H: 14}, fg)
		}
	} else {
		ui.Icon(c, b.Icon, ui.Rect{X: r.X + (r.W-16)/2, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, fg)
	}
	if x.Focused(b) {
		c.StrokeRoundRect(ui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, 9, 2, t.Accent)
	}
}

func (b *toolButton) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && b.Bounds.Contains(e.Pos) && b.OnClick != nil {
			b.OnClick()
		}
		return true
	case ui.KeyDown:
		if (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && b.OnClick != nil {
			b.OnClick()
			return true
		}
	}
	return false
}

// rule is .nt-editor-rule: a 1 px by 19 px line with 4 px either side.
func rule() *ui.Fixed {
	f := &ui.Fixed{Node: ui.Node{FixedW: 9, FixedH: 19}}
	f.PaintFn = func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRect(ui.Rect{X: r.X + 4, Y: r.Y, W: 1, H: r.H}, x.Theme.Border)
	}
	return f
}

// optLabel is a label of the options row (10 px, muted) before its control.
func optLabel(text string, control ui.Widget) *ui.Box {
	l := ui.Text(text, 10, ui.WeightNormal, ui.ToneMuted)
	return &ui.Box{Node: ui.Node{Children: []ui.Widget{l, control}}, Axis: ui.AxisRow, Gap: 5, Align: ui.AlignCenter}
}

// optCheck is a checkbox of the options row: a 14 px box and a 10 px label.
type optCheck struct {
	ui.Node
	Text     string
	Checked  bool
	OnChange func(bool)
}

func newOptCheck(text string, checked bool, onChange func(bool)) *optCheck {
	c := &optCheck{Text: text, Checked: checked, OnChange: onChange}
	c.Focusable, c.Cursor, c.Label = true, ui.CursorHand, text
	return c
}

func (o *optCheck) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(14 + 5 + x.Measure(x.Theme.SansFont(10, ui.WeightNormal), o.Text).W), H: 26}
}
func (o *optCheck) Layout(_ *ui.Ctx, r ui.Rect) { o.Bounds = r }
func (o *optCheck) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	box := ui.Rect{X: o.Bounds.X, Y: o.Bounds.Y + (o.Bounds.H-14)/2, W: 14, H: 14}
	if o.Checked {
		c.FillRoundRect(box, 3, t.Accent)
		ui.Icon(c, "check", box.Inset(ui.Uniform(1)), t.PrimaryText)
	} else {
		c.FillRoundRect(box, 3, t.Input)
		border := t.Faint
		if x.Hovered(o) {
			border = t.Muted
		}
		c.StrokeRoundRect(box, 3, 1, border)
	}
	ui.TextCentered(c, t.SansFont(10, ui.WeightNormal), t.Muted, box.Right()+5, o.Bounds, o.Text)
	if x.Focused(o) {
		c.StrokeRoundRect(ui.Rect{X: box.X - 3, Y: box.Y - 3, W: 20, H: 20}, 6, 2, t.Accent)
	}
}
func (o *optCheck) Event(x *ui.Ctx, e *ui.Event) bool {
	toggle := func() {
		o.Checked = !o.Checked
		if o.OnChange != nil {
			o.OnChange(o.Checked)
		}
	}
	switch e.Kind {
	case ui.MouseDown:
		return true
	case ui.MouseUp:
		if o.Bounds.Contains(e.Pos) {
			toggle()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeySpace {
			toggle()
			return true
		}
	}
	return false
}

// optSelect is the options row's select (26 px high, 11 px text).
func optSelect(options []ui.Option, value string, width float64, onChange func(string)) *compactSelect {
	s := ui.NewSelect(options, value, onChange)
	s.Small = true
	s.FixedW, s.FixedH = width, 26
	return &compactSelect{s}
}

// fill is a widget that paints a background behind its child.
type paintBox struct {
	ui.Box
	Under func(x *ui.Ctx, c ui.Canvas, r ui.Rect)
}

func (p *paintBox) Paint(x *ui.Ctx, c ui.Canvas) {
	if p.Under != nil {
		p.Under(x, c, p.Bounds)
	}
	p.Box.Paint(x, c)
}

// compactSelect is the options row's select: 26 px, 6 px radius, 2 px 5 px
// padding and the native arrow at the right.
type compactSelect struct{ *ui.Select }

func (s *compactSelect) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := s.Bounds
	border := t.Border
	if x.Focused(s) {
		border = t.Accent
	}
	c.FillRoundRect(r, 6, t.Input)
	c.StrokeRoundRect(r, 6, 1, border)
	f := t.SansFont(11, ui.WeightNormal)
	col := t.Text
	if s.Disabled {
		col = col.WithAlpha(0.45)
	}
	text := ""
	for _, o := range s.Options {
		if o.Value == s.Value {
			text = o.Text
		}
	}
	ui.TextCentered(c, f, col, r.X+6, r, ui.TextFits(c, f, text, r.W-6-20))
	ui.Icon(c, "arrowdown", ui.Rect{X: r.Right() - 18, Y: r.Y + (r.H-12)/2, W: 12, H: 12}, t.Text)
}
