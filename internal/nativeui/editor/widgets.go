package editor

import ui "networktoolkit/internal/nativeui"

// toolButton is a Text Editor toolbar button (editorToolButton): a compact
// ghost button showing its 16 px icon, or its text when More → View →
// Toolbar buttons is Text.
type toolButton struct {
	*ui.Button
	icon string
	// TextOnly buttons (More) never show an icon.
	TextOnly bool
	// expanded is aria-expanded: the Tools button while its menu is open.
	expanded bool
}

func (b *toolButton) Paint(x *ui.Ctx, c ui.Canvas) {
	if b.expanded {
		c.FillRoundRect(b.Bounds, 6, x.Theme.AccentBg)
	}
	b.Button.Paint(x, c)
}

func newToolButton(icon, label, text, tooltip string, onClick func()) *toolButton {
	b := ui.NewButton(text, icon, ui.BtnGhost, onClick)
	b.Compact, b.Label, b.Tooltip = true, label, tooltip
	return &toolButton{Button: b, icon: icon}
}

// setLabels shows the text (true) or the icon.
func (b *toolButton) setLabels(on bool) {
	if b.TextOnly || b.icon == "" {
		b.Icon, b.IconOnly = "", false
		return
	}
	if on {
		b.Icon, b.IconOnly = "", false
	} else {
		b.Icon, b.IconOnly = b.icon, true
	}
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

// newOptCheck is a checkbox of the options row: a 14 px box and a 10 px label.
func newOptCheck(text string, checked bool, onChange func(bool)) *ui.Checkbox {
	c := ui.NewCheckbox(text, checked, onChange)
	c.Compact = true
	return c
}

// optSelect is the options row's select (26 px high, 11 px text).
func optSelect(options []ui.Option, value string, width float64, onChange func(string)) *ui.Select {
	s := ui.NewSelect(options, value, onChange)
	s.Compact = true
	s.FixedW = width
	return s
}
