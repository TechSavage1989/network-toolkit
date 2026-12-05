package nativeui

import "math"

// Dialog is .modal: a header with title and Close, a scrolling body and a
// footer of buttons, over the page's blurred backdrop.
type Dialog struct {
	Node
	Title string
	Body  Widget
	Foot  []Widget
	Wide  bool
	// Width, HeadH, TitleSize and PadX override the .modal look (540 or
	// 780 px wide, a 61 px header, a 16 px bold title, 20 px sides) for
	// dialogs with their own CSS, such as the colour picker.
	Width, HeadH, TitleSize, PadX float64
	close                         *IconButton
	body                          *Scroll
	foot                          *Box
	ov                            *Overlay
	ui                            *UI
	// OnClose runs when the dialog is dismissed (Escape, Close or a footer action that calls Close).
	OnClose func()
	// Top, when set, places the dialog that far from the window's top
	// instead of centring it (the command palette's clamp(34px,9vh,100px)).
	Top func(winH float64) float64
	// closeText replaces the × with a bordered "Close" button
	// (.ux-command-close); see UseCloseText.
	closeText *Button
}

// UseCloseText shows a text Close button in the header instead of the ×.
func (d *Dialog) UseCloseText(text string) {
	b := NewButton(text, "", BtnDefault, func() { d.Close() })
	b.Small = true
	d.closeText = b
	for i, c := range d.Children {
		if c == Widget(d.close) {
			d.Children[i] = b
		}
	}
}

// NewDialog builds a dialog; call Show to open it.
func NewDialog(title string, body Widget, foot ...Widget) *Dialog {
	d := &Dialog{Title: title, Body: body, Foot: foot}
	d.close = NewIconButton("close", "Close", func() { d.Close() })
	d.close.Plain = true
	d.body = NewScroll(&Box{Node: Node{Children: []Widget{body}}, Axis: AxisColumn, Style: Style{Padding: Uniform(20)}})
	d.foot = &Box{Node: Node{Children: append([]Widget{Spacer()}, foot...)}, Axis: AxisRow, Gap: 8, Align: AlignCenter, Style: Style{Padding: Sym(14, 20)}}
	d.Children = []Widget{d.close, d.body, d.foot}
	return d
}

// SetPadding replaces the body's and the footer's padding.
func (d *Dialog) SetPadding(body, foot Insets) {
	d.body.Content.(*Box).Style.Padding = body
	d.foot.Style.Padding = foot
}

// SetFootStart puts widgets before the footer's flexible space (a Reset
// button at the left, as .ntk-color-dialog footer has).
func (d *Dialog) SetFootStart(ws ...Widget) {
	d.foot.Children = append(append(append([]Widget(nil), ws...), Spacer()), d.Foot...)
}

func (d *Dialog) headH() float64 {
	if d.HeadH > 0 {
		return d.HeadH
	}
	return dialogHeadH
}

func (d *Dialog) padX() float64 {
	if d.PadX > 0 {
		return d.PadX
	}
	return 20
}

func (d *Dialog) width() float64 {
	if d.Width > 0 {
		return d.Width
	}
	if d.Wide {
		return 780
	}
	return 540
}

const dialogHeadH = 61

func (d *Dialog) Measure(x *Ctx, avail Size) Size {
	w := math.Min(d.width(), avail.W)
	b := MeasureOf(x, d.body, Size{w, math.Inf(1)})
	h := d.headH() + b.H
	if len(d.Foot) > 0 {
		h += 1 + MeasureOf(x, d.foot, Size{w, math.Inf(1)}).H
	}
	return Size{w, h}
}

func (d *Dialog) Layout(x *Ctx, r Rect) {
	d.Bounds = r
	if d.closeText != nil {
		s := MeasureOf(x, d.closeText, Size{r.W, math.Inf(1)})
		d.closeText.Layout(x, Rect{r.Right() - d.padX() - s.W, r.Y + (d.headH()-s.H)/2, s.W, s.H})
	} else {
		d.close.Layout(x, Rect{r.Right() - d.padX() - 30, r.Y + (d.headH()-30)/2, 30, 30})
	}
	footH := 0.0
	if len(d.Foot) > 0 {
		footH = MeasureOf(x, d.foot, Size{r.W, math.Inf(1)}).H
		d.foot.Layout(x, Rect{r.X, r.Bottom() - footH, r.W, footH})
	}
	d.foot.Hidden = len(d.Foot) == 0
	d.body.Layout(x, Rect{r.X, r.Y + d.headH(), r.W, r.H - d.headH() - footH})
}

func (d *Dialog) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	r := d.Bounds
	c.FillRoundRect(Rect{r.X, r.Y + 12, r.W, r.H}, 14, Hex("#00000033"))
	c.FillRoundRect(r, 14, t.Panel)
	c.StrokeRoundRect(r, 14, 1, t.Border)
	c.FillRect(Rect{r.X, r.Y + d.headH() - 1, r.W, 1}, t.Line)
	if !d.foot.Hidden {
		c.FillRect(Rect{r.X, d.foot.Bounds.Y, r.W, 1}, t.Line)
	}
	ts := 16.0
	if d.TitleSize > 0 {
		ts = d.TitleSize
	}
	f := t.SansFont(ts, WeightBold)
	TextCentered(c, f, t.Text, r.X+d.padX(), Rect{r.X, r.Y, r.W, d.headH()}, TextFits(c, f, d.Title, r.W-90))
	c.PushClip(r)
	PaintChildren(x, c, &d.Node)
	c.PopClip()
}

func (d *Dialog) Event(*Ctx, *Event) bool { return true }

// Show opens the dialog as a modal overlay.
func (d *Dialog) Show(x *Ctx) {
	d.ov = &Overlay{Widget: d, Modal: true, Dismiss: func() { d.Close() }}
	d.ov.Place = func(x *Ctx, win Rect) Rect {
		s := d.Measure(x, Size{win.W - 40, win.H})
		s.H = math.Min(s.H, win.H*0.9)
		y := math.Round((win.H - s.H) / 2)
		if d.Top != nil {
			y = math.Round(d.Top(win.H))
			s.H = math.Min(s.H, win.H-y-20)
		}
		return Rect{math.Round((win.W - s.W) / 2), y, s.W, s.H}
	}
	d.ui = x.UI
	x.UI.Open(d.ov)
}

// Close closes the dialog and calls OnClose once.
func (d *Dialog) Close() {
	if d.ov == nil {
		return
	}
	ov := d.ov
	d.ov = nil
	if d.ui != nil {
		d.ui.CloseOverlay(ov)
	}
	if d.OnClose != nil {
		d.OnClose()
	}
}

// Notice is .notice (info, warn and bad).
func Notice(icon, text string, tone Tone) *Box {
	l := &Label{Text: text, Size: 11, Wrap: true, Tone: tone}
	l.Grow = 1
	b := &Box{Node: Node{Children: []Widget{
		&Fixed{Node: Node{FixedW: 16, FixedH: 16}, PaintFn: func(x *Ctx, c Canvas, r Rect) { Icon(c, icon, r, tone.Color(x.Theme)) }},
		l,
	}}, Axis: AxisRow, Gap: 9, Align: AlignStart}
	b.StyleFn = func(x *Ctx) Style {
		t := x.Theme
		st := Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 8, Padding: Sym(11, 13)}
		switch tone {
		case ToneWarn:
			st.Border = Mix(t.Warn, 0.3, t.Border)
			st.Background = Mix(t.Warn, 0.06, t.Panel)
		case ToneBad:
			st.Border = Mix(t.Bad, 0.25, t.Border)
		case ToneAccent:
			st.Background = t.AccentBg
		}
		return st
	}
	return b
}

// Panel is .panel with an optional .panel-head (title, sub-title, actions).
func Panel(title, sub string, actions []Widget, body Widget) *Box {
	p := &Box{Axis: AxisColumn}
	p.StyleFn = func(x *Ctx) Style {
		return Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	if title != "" {
		titles := VBox(3, Text(title, 16, WeightBold, ToneText))
		if sub != "" {
			titles.Children = append(titles.Children, Text(sub, 11, WeightNormal, ToneMuted))
		}
		titles.Grow = 1
		head := &Box{Node: Node{Children: append([]Widget{titles}, actions...)}, Axis: AxisRow, Gap: 12, Align: AlignCenter, Justify: AlignBetween}
		head.StyleFn = func(x *Ctx) Style {
			return Style{Padding: Sym(16, 18), Border: x.Theme.Line, BorderW: 1, BorderSides: Sides(false, false, true, false)}
		}
		p.Children = append(p.Children, head)
	}
	if body != nil {
		p.Children = append(p.Children, &Box{Node: Node{Children: []Widget{body}, Grow: 1}, Axis: AxisColumn, Style: Style{Padding: Uniform(18)}})
	}
	return p
}
