package terminal

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// The Terminal's buttons are the app's .btn and .iconbtn with the Terminal
// stylesheet's sizes: radius 6, 30 px rows, 15 or 18 px icons.

const (
	kindDefault = iota
	kindPrimary
	kindGhost
	kindDanger
	// kindSummary is a <details> summary row: no box, text on the left.
	kindSummary
)

// btn is .btn.small as the Terminal sizes it.
type btn struct {
	ui.Node
	Text     string
	Icon     string
	Kind     int
	Selected bool
	// PadV/PadH is the CSS padding; H the height; Font the size; IconSize the icon.
	PadV, PadH, H, Font, IconSize, Gap float64
	Weight                             int
	// Joined drops the left border (split button's chevron half).
	Joined bool
	// Clear has no fill (.btn.ghost with another kind, as .ghost.danger).
	Clear   bool
	OnClick func()
}

func newBtn(text, icon string, kind int, onClick func()) *btn {
	b := &btn{Text: text, Icon: icon, Kind: kind, PadV: 5, PadH: 9, H: 30, Font: 11, IconSize: 15, Gap: 6, Weight: ui.WeightSemibold, OnClick: onClick}
	b.Focusable, b.Cursor, b.Label = true, ui.CursorHand, text
	return b
}

// actionBtn is the Active session bar's button: padding 3px 7px, 18 px icon.
func actionBtn(text, icon string, kind int, onClick func()) *btn {
	b := newBtn(text, icon, kind, onClick)
	b.PadV, b.PadH, b.IconSize = 3, 7, 18
	return b
}

func (b *btn) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(b.Font, b.Weight) }

func (b *btn) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	w := 2*b.PadH + 2
	if b.Icon != "" {
		w += b.IconSize
	}
	if b.Text != "" {
		if b.Icon != "" {
			w += b.Gap
		}
		w += x.Measure(b.font(x), b.Text).W
	}
	return ui.Size{W: math.Ceil(w), H: b.H}
}

func (b *btn) Layout(_ *ui.Ctx, r ui.Rect) { b.Bounds = r }

func (b *btn) colors(x *ui.Ctx) (bg, border, fg ui.Color) {
	t := x.Theme
	hover := x.Hovered(b) && !b.Disabled
	bg, border, fg = t.Panel2, t.Border, t.Text
	switch b.Kind {
	case kindPrimary:
		bg, border, fg = t.Accent, t.Accent, t.PrimaryText
		if hover {
			bg, border = bg.Brightness(1.08), border.Brightness(1.08)
		}
		return
	case kindGhost:
		bg = ui.Transparent
	case kindDanger:
		fg = t.Bad
	case kindSummary:
		bg, border = ui.Transparent, ui.Transparent
		if x.Hovered(b) {
			bg = t.Hover
		}
		return
	}
	if b.Clear {
		bg = ui.Transparent
	}
	if b.Selected {
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
	}
	if hover {
		bg, border = t.Hover, t.Faint
	}
	return
}

func (b *btn) Paint(x *ui.Ctx, c ui.Canvas) {
	bg, border, fg := b.colors(x)
	if b.Disabled {
		bg, border, fg = bg.WithAlpha(0.45), border.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	r := b.Bounds
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, border)
	f := b.font(x)
	content, tw := 0.0, 0.0
	if b.Icon != "" {
		content += b.IconSize
	}
	if b.Text != "" {
		tw = c.MeasureText(f, b.Text).W
		if b.Icon != "" {
			content += b.Gap
		}
		content += tw
	}
	px := r.X + math.Max(b.PadH+1, (r.W-content)/2)
	if b.Kind == kindSummary {
		px = r.X + b.PadH
	}
	if b.Text == "" {
		px = r.X + (r.W-content)/2
	}
	if b.Icon != "" {
		ui.Icon(c, b.Icon, ui.Rect{X: px, Y: r.Y + (r.H-b.IconSize)/2, W: b.IconSize, H: b.IconSize}, fg)
		px += b.IconSize + b.Gap
	}
	if tw > 0 {
		ui.TextCentered(c, f, fg, px, r, ui.TextFits(c, f, b.Text, r.Right()-px-1))
	}
	if x.FocusVisible(b) {
		ring(c, x, r)
	}
}

func ring(c ui.Canvas, x *ui.Ctx, r ui.Rect) {
	c.StrokeRoundRect(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, 5, 2, x.Theme.Accent)
}

func (b *btn) Event(x *ui.Ctx, e *ui.Event) bool { return click(x, e, &b.Node, b.OnClick) }

func click(x *ui.Ctx, e *ui.Event, n *ui.Node, fn func()) bool {
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && n.Bounds.Contains(e.Pos) && fn != nil && !n.Disabled {
			fn()
		}
		return true
	case ui.KeyDown:
		if (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && fn != nil && !n.Disabled {
			fn()
			return true
		}
	}
	return false
}

// ibtn is .iconbtn in the Terminal: 30 px (27 in the console bar), radius 6.
type ibtn struct {
	ui.Node
	Icon        string
	Side, Glyph float64
	Selected    bool
	// Accent draws the icon in the accent colour (.terminal-add).
	Accent bool
	// Plain has no border or background until hovered (pane heads).
	Plain   bool
	OnClick func()
}

func newIbtn(icon, label string, onClick func()) *ibtn {
	b := &ibtn{Icon: icon, Side: 30, Glyph: 15, OnClick: onClick}
	b.Focusable, b.Cursor, b.Label, b.Tooltip = true, ui.CursorHand, label, label
	return b
}

func (b *ibtn) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: b.Side, H: b.Side} }
func (b *ibtn) Layout(_ *ui.Ctx, r ui.Rect)      { b.Bounds = r }
func (b *ibtn) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := b.Bounds
	bg, border, fg := t.Panel, t.Border, t.Muted
	if b.Accent {
		bg, fg = ui.Transparent, t.Accent
	}
	if b.Plain {
		bg, border = ui.Transparent, ui.Transparent
	}
	if b.Selected {
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
	}
	if x.Hovered(b) && !b.Disabled {
		if b.Accent {
			bg, border = t.AccentBg, t.Accent
		} else {
			bg, border, fg = t.Hover, t.Faint, t.Text
		}
	}
	if b.Disabled {
		bg, border, fg = bg.WithAlpha(0.45), border.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, border)
	g := b.Glyph
	ui.Icon(c, b.Icon, ui.Rect{X: r.X + (r.W-g)/2, Y: r.Y + (r.H-g)/2, W: g, H: g}, fg)
	if x.FocusVisible(b) {
		ring(c, x, r)
	}
}
func (b *ibtn) Event(x *ui.Ctx, e *ui.Event) bool { return click(x, e, &b.Node, b.OnClick) }

// badge is .terminal-protocol-badge: 600/9 px on panel2, radius 4.
func paintBadge(x *ui.Ctx, c ui.Canvas, left, midY float64, text string) float64 {
	f := x.Theme.SansFont(9, ui.WeightSemibold)
	w := math.Ceil(c.MeasureText(f, text).W) + 10
	h := math.Ceil(ui.LineHeight(f)) + 4
	r := ui.Rect{X: left, Y: math.Round(midY - h/2), W: w, H: h}
	c.FillRoundRect(r, 4, x.Theme.Panel2)
	c.StrokeRoundRect(r, 4, 1, x.Theme.Line)
	ui.TextCentered(c, f, x.Theme.Muted, left+5, r, text)
	return w
}

// dot is .dot: a 6 px status circle.
func paintDot(c ui.Canvas, cx, cy float64, col ui.Color) {
	c.FillRoundRect(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, 3, col)
}

// stateColor is terminalStatusClass's colour.
func stateColor(t ui.Theme, state string) ui.Color {
	switch state {
	case "connected":
		return t.Good
	case "error":
		return t.Bad
	case "awaiting_input":
		return t.Warn
	}
	return t.Faint
}

// StatusLabel is terminalStatusLabel.
func StatusLabel(state string) string {
	switch state {
	case "connecting":
		return "Connecting"
	case "awaiting_input":
		return "Needs your input"
	case "connected":
		return "Connected"
	case "disconnecting":
		return "Disconnecting"
	case "closed":
		return "Disconnected"
	case "error":
		return "Connection error"
	}
	return "Unknown status"
}

// boxed wraps children in a Box with a style function.
func boxed(axis ui.Axis, gap float64, style func(x *ui.Ctx) ui.Style, kids ...ui.Widget) *ui.Box {
	b := &ui.Box{Node: ui.Node{Children: kids}, Axis: axis, Gap: gap, Align: ui.AlignCenter}
	b.StyleFn = style
	return b
}

// check is .terminal-quick-check: a 13 px box with an 11 px label.
type check struct {
	ui.Node
	Text     string
	Checked  bool
	OnChange func(bool)
}

func newCheck(text string, on bool, fn func(bool)) *check {
	c := &check{Text: text, Checked: on, OnChange: fn}
	c.Focusable, c.Cursor, c.Label = true, ui.CursorHand, text
	return c
}

func (c *check) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(11, ui.WeightNormal) }
func (c *check) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(4 + 13 + 6 + x.Measure(c.font(x), c.Text).W), H: 21}
}
func (c *check) Layout(_ *ui.Ctx, r ui.Rect) { c.Bounds = r }
func (c *check) Paint(x *ui.Ctx, cv ui.Canvas) {
	t := x.Theme
	r := c.Bounds
	box := ui.Rect{X: r.X + 2, Y: math.Round(r.Y + (r.H-13)/2), W: 13, H: 13}
	fg := t.Text
	if c.Disabled {
		fg = fg.WithAlpha(0.65)
	}
	if c.Checked {
		cv.FillRoundRect(box, 3, t.Accent)
		cv.StrokePath([][]ui.Point{{{X: box.X + 3, Y: box.Y + 6.8}, {X: box.X + 5.5, Y: box.Y + 9.3}, {X: box.X + 10, Y: box.Y + 4}}}, 1.7, t.PrimaryText)
	} else {
		cv.FillRoundRect(box, 3, t.Input)
		cv.StrokeRoundRect(box, 3, 1, t.Faint)
	}
	ui.TextCentered(cv, c.font(x), fg, box.Right()+6, r, c.Text)
	if x.FocusVisible(c) {
		ring(cv, x, box)
	}
}
func (c *check) Event(x *ui.Ctx, e *ui.Event) bool {
	return click(x, e, &c.Node, func() {
		c.Checked = !c.Checked
		if c.OnChange != nil {
			c.OnChange(c.Checked)
		}
	})
}
