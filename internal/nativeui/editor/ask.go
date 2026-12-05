package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// askOptions describe an editor dialog (askEditor in the page).
type askOptions struct {
	title, message, value, accept string
	input                         bool
	danger                        bool
	validate                      func(string) string
	// check is a checkbox under the field (.nt-editor-dialog-check); checked
	// gets its state when the dialog is accepted.
	check   string
	checked func(bool)
}

// askCard is .nt-editor-dialog-card: 460 px wide, 16 px padding, 9 px
// radius, a 14 px title, the message, an optional field, an error line and
// Cancel and the action at the right, over a #0007 backdrop.
type askCard struct {
	ui.Box
	opts   askOptions
	field  *ui.TextField
	box    *ui.Checkbox
	errMsg *ui.Label
	done   func(string)
	close  func()
}

func (e *Editor) ask(o askOptions, done func(string)) {
	x := e.x
	if x == nil || x.UI == nil {
		return
	}
	card := &askCard{opts: o, done: done}
	card.Axis = ui.AxisColumn
	card.Align = ui.AlignStretch
	card.Gap = 10
	card.FixedW = 460
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9, Padding: ui.Uniform(16)}
	}
	title := &ui.Label{Text: o.title, Size: 14, Weight: ui.WeightBold, Tone: ui.ToneText}
	msg := &ui.Label{Text: o.message, Size: 12, Tone: ui.ToneText, Wrap: true}
	card.Children = []ui.Widget{title, msg}
	if o.input {
		card.field = ui.NewTextField("", nil)
		card.field.SetValue(o.value)
		card.field.OnEnter = func() { card.answer(true) }
		card.field.Label = o.title
		label := ui.Text(o.title, 12, ui.WeightNormal, ui.ToneText)
		card.Children = append(card.Children, &ui.Box{Node: ui.Node{Children: []ui.Widget{label, card.field}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 7})
	}
	if o.check != "" {
		card.box = ui.NewCheckbox(o.check, false, nil)
		card.Children = append(card.Children, card.box)
	}
	card.errMsg = &ui.Label{Size: 12, Tone: ui.ToneBad, Wrap: true}
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { card.answer(false) })
	kind := ui.BtnPrimary
	accept := ui.NewButton(o.accept, "", kind, func() { card.answer(true) })
	card.Children = append(card.Children, card.errMsg, &ui.Box{Node: ui.Node{Children: []ui.Widget{ui.Spacer(), cancel, accept}}, Axis: ui.AxisRow, Gap: 8, Align: ui.AlignCenter})
	var ov *ui.Overlay
	ov = &ui.Overlay{Widget: card, Modal: true, Dismiss: func() { card.answer(false) }}
	ov.Place = func(x *ui.Ctx, win ui.Rect) ui.Rect {
		area := e.Bounds
		w := math.Min(460, area.W-24)
		s := ui.MeasureOf(x, card, ui.Size{W: w, H: area.H})
		return ui.Rect{X: math.Round(area.X + (area.W-w)/2), Y: math.Round(area.Y + (area.H-s.H)/2), W: w, H: s.H}
	}
	card.close = func() { x.UI.CloseOverlay(ov) }
	x.UI.Open(ov)
	if card.field != nil {
		x.Focus(card.field)
	} else {
		x.Focus(accept)
	}
}

func (c *askCard) answer(ok bool) {
	if !ok {
		c.close()
		return
	}
	v := ""
	if c.field != nil {
		v = c.field.Value
	}
	if c.opts.validate != nil {
		if msg := c.opts.validate(v); msg != "" {
			c.errMsg.Text = msg
			return
		}
	}
	c.close()
	if c.box != nil && c.opts.checked != nil {
		c.opts.checked(c.box.Checked)
	}
	if c.done != nil {
		c.done(v)
	}
}
