package terminal

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
)

// ---- small widgets of terminal-macros.css ----

// underTab is .macro-panel-tabs button / .macro-editor-tabs button: text with
// a 2 px underline in the accent colour when selected.
type underTab struct {
	ui.Node
	Text       string
	Selected   bool
	Size       float64
	PadV, PadH float64
	Weight     int
	OnClick    func()
}

func newUnderTab(text string, size, padV, padH float64, weight int, fn func()) *underTab {
	t := &underTab{Text: text, Size: size, PadV: padV, PadH: padH, Weight: weight, OnClick: fn}
	t.Focusable, t.Cursor, t.Label = true, ui.CursorHand, text
	return t
}

func (t *underTab) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(t.Size, t.Weight) }
func (t *underTab) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(x.Measure(t.font(x), t.Text).W + 2*t.PadH), H: math.Ceil(t.Size*1.5 + 2*t.PadV + 2)}
}
func (t *underTab) Layout(_ *ui.Ctx, r ui.Rect) { t.Bounds = r }
func (t *underTab) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	col := th.Muted
	if t.Selected {
		col = th.Accent
		c.FillRect(ui.Rect{X: t.Bounds.X, Y: t.Bounds.Bottom() - 2, W: t.Bounds.W, H: 2}, th.Accent)
	} else if x.Hovered(t) {
		col = th.Text
	}
	ui.TextCentered(c, t.font(x), col, t.Bounds.X+t.PadH, ui.Rect{X: t.Bounds.X, Y: t.Bounds.Y, W: t.Bounds.W, H: t.Bounds.H - 2}, t.Text)
	if x.FocusVisible(t) {
		ring(c, x, t.Bounds)
	}
}
func (t *underTab) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseMove {
		x.Invalidate()
	}
	return click(x, e, &t.Node, t.OnClick)
}

// badge is .macro-badge: a 10 px pill.
type badge struct {
	ui.Node
	Text string
}

func (b *badge) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(10, ui.WeightNormal) }
func (b *badge) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(x.Measure(b.font(x), b.Text).W + 12), H: 18}
}
func (b *badge) Layout(_ *ui.Ctx, r ui.Rect) { b.Bounds = r }
func (b *badge) Paint(x *ui.Ctx, c ui.Canvas) {
	c.FillRoundRect(b.Bounds, 9, x.Theme.Hover)
	ui.TextCentered(c, b.font(x), x.Theme.Muted, b.Bounds.X+6, b.Bounds, b.Text)
}
func (b *badge) Event(*ui.Ctx, *ui.Event) bool { return false }

// linkText is .macro-item-name: a text button that turns accent on hover.
type linkText struct {
	ui.Label
	OnClick func()
}

func newLinkText(text string, fn func()) *linkText {
	l := &linkText{OnClick: fn}
	l.Text, l.Size, l.Weight, l.Wrap = text, 11, ui.WeightBold, true
	l.Focusable, l.Cursor, l.Node.Label = true, ui.CursorHand, text
	l.ColorFn = func(x *ui.Ctx) ui.Color {
		if x.Hovered(l) {
			return x.Theme.Accent
		}
		return x.Theme.Text
	}
	return l
}
func (l *linkText) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseMove {
		x.Invalidate()
	}
	return click(x, e, &l.Node, l.OnClick)
}

// progress is <progress>: 66x5, accent fill.
type progress struct {
	ui.Node
	value, max float64
}

func (p *progress) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 66, H: 5} }
func (p *progress) Layout(_ *ui.Ctx, r ui.Rect)      { p.Bounds = r }
func (p *progress) Paint(x *ui.Ctx, c ui.Canvas) {
	r := ui.Rect{X: p.Bounds.X, Y: math.Round(p.Bounds.Y + (p.Bounds.H-5)/2), W: p.Bounds.W, H: 5}
	c.FillRoundRect(r, 2.5, x.Theme.Line)
	if p.max > 0 && p.value > 0 {
		f := r
		f.W = r.W * math.Min(1, p.value/p.max)
		c.FillRoundRect(f, 2.5, x.Theme.Accent)
	}
}
func (p *progress) Event(*ui.Ctx, *ui.Event) bool { return false }

// sendMark is #terminalMacroSendResult: ✓ or ! after a send, a button to
// the run's output when the send started a run.
type sendMark struct {
	ui.Node
	text, tip, run string
	bad            bool
	// tap makes the mark a button (a run's output, or a send to check).
	tap func()
}

func (s *sendMark) set(text, tip string, bad bool) {
	s.text, s.tip, s.bad = text, tip, bad
	s.run, s.tap = "", nil
	s.Hidden = text == ""
	s.Tooltip, s.Label = tip, tip
}
func (s *sendMark) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 26, H: 26} }
func (s *sendMark) Layout(_ *ui.Ctx, r ui.Rect)      { s.Bounds = r }
func (s *sendMark) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	col := th.Good
	if s.tap != nil {
		bg, br := th.Panel, th.Line
		if x.Hovered(s) {
			bg = th.Hover
		}
		c.FillRoundRect(s.Bounds, 6, bg)
		c.StrokeRoundRect(s.Bounds, 6, 1, br)
	}
	f := th.SansFont(14, ui.WeightNormal)
	w := x.Measure(f, s.text).W
	ui.TextCentered(c, f, col, s.Bounds.X+(s.Bounds.W-w)/2, s.Bounds, s.text)
}
func (s *sendMark) Event(x *ui.Ctx, e *ui.Event) bool {
	if s.tap == nil {
		return false
	}
	return click(x, e, &s.Node, s.tap)
}

// macroItem is .macro-library-item: hover background, right-click menu.
type macroItem struct {
	ui.Box
	m  *macroUI
	id string
}

// Measure and Layout give the actions their natural width and the text the
// rest (display:flex with min-width:0 on the main column).
func (it *macroItem) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	main, acts := it.Children[0], it.Children[1]
	as := ui.MeasureOf(x, acts, ui.Size{W: math.Inf(1), H: math.Inf(1)})
	ms := ui.MeasureOf(x, main, ui.Size{W: a.W - as.W - 4 - 4, H: math.Inf(1)})
	return ui.Size{W: a.W, H: math.Max(ms.H, as.H) + 16}
}

func (it *macroItem) Layout(x *ui.Ctx, r ui.Rect) {
	it.Bounds = r
	main, acts := it.Children[0], it.Children[1]
	as := ui.MeasureOf(x, acts, ui.Size{W: math.Inf(1), H: math.Inf(1)})
	in := r.Inset(ui.Sym(8, 2))
	mw := in.W - as.W - 4
	ms := ui.MeasureOf(x, main, ui.Size{W: mw, H: math.Inf(1)})
	main.Layout(x, ui.Rect{X: in.X, Y: in.Y, W: mw, H: ms.H})
	acts.Layout(x, ui.Rect{X: in.Right() - as.W, Y: in.Y, W: as.W, H: as.H})
}

func (it *macroItem) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		x.Invalidate()
	case ui.MouseDown:
		if e.Button == ui.ButtonRight {
			it.m.itemMenu(x, it.id, ui.Rect{X: e.Pos.X, Y: e.Pos.Y})
			return true
		}
	case ui.KeyDown:
		if e.Key == 0x5D || (e.Key == ui.KeyF10 && e.Shift()) {
			it.m.itemMenu(x, it.id, it.Bounds)
			return true
		}
	}
	return false
}

func sizedBtn(text string, font, padV, padH, h float64, fn func()) *btn {
	b := newBtn(text, "", kindDefault, fn)
	b.Font, b.PadV, b.PadH, b.H = font, padV, padH, h
	return b
}

func miniIbtn(icon, label string, w, h, glyph float64, fn func()) *ibtn {
	b := newIbtn(icon, label, fn)
	b.Side, b.Glyph = w, glyph
	b.FixedW, b.FixedH = w, h
	return b
}

// ---- command bar (#terminalMacroComposer) ----

func (m *macroUI) buildComposer() *ui.Box {
	m.modeSel = ui.NewSelect([]ui.Option{{Value: "current", Text: "Current terminal"}, {Value: "selected", Text: "Selected terminals"}, {Value: "all", Text: "All connected terminals"}}, "current", func(v string) {
		m.mode = v
		m.renderTargets()
		m.showPicker(v == "selected")
	})
	m.modeSel.Small = true
	m.modeSel.Grow, m.modeSel.Shrink = 1, true
	m.modeSel.Label, m.modeSel.Tooltip = "Send to", "Choose current, selected, or all connected terminals"
	scope := ui.HBox(4, ui.Text("Send to", 11, ui.WeightSemibold, ui.ToneText), m.modeSel)
	scope.FixedW = 205
	m.chooseB = newBtn("View recipients", "", kindDefault, func() { m.showPicker(!m.pickerOpen) })
	m.chooseB.Weight, m.chooseB.Font, m.chooseB.PadH = ui.WeightMedium, 10, 5
	m.chooseB.Grow, m.chooseB.Shrink = 1, true
	m.countL = ui.Text("0 terminals", 10, ui.WeightNormal, ui.ToneMuted)
	recips := ui.HBox(4, m.chooseB, m.countL)
	recips.FixedW = 165
	m.input = ui.NewTextArea("Enter a command to send to the chosen terminals", func(v string) {
		if strings.ContainsAny(v, "\r\n") && !m.expanded {
			m.expanded = true
		}
		m.renderComposer()
	})
	m.input.Mono, m.input.FontSize, m.input.Radius = true, 12, 6
	m.input.Node.Label = "Command or text to send"
	m.input.Grow, m.input.Shrink, m.input.MinW = 1, true, 40
	m.input.FixedH = 30
	m.input.Pad, m.input.NoBar = &ui.Insets{Top: 6, Right: 9, Bottom: 6, Left: 9}, true
	m.input.OnSubmit = func() { m.send(true) }
	m.insertB = newBtn("Insert only", "", kindDefault, func() { m.send(false) })
	m.insertB.PadH = 8
	m.sendB = newBtn("Run command", "", kindPrimary, func() { m.send(true) })
	m.sendB.PadH = 8
	m.expandB = newIbtn("maximize", "Expand command input", func() {
		m.expanded = !m.expanded
		m.renderComposer()
	})
	m.expandB.Side, m.expandB.Glyph = 26, 15
	m.result = &sendMark{}
	m.result.Hidden = true
	b := boxed(ui.AxisRow, 5, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, true, false), Padding: ui.Sym(4, 7)}
	}, scope, recips, m.input, m.insertB, m.sendB, m.expandB, m.result)
	m.composer = b
	m.activity = newBtn("", "", kindGhost, func() {
		if m.rec != nil {
			m.openView("library")
		} else {
			m.openView("runs")
		}
	})
	m.activity.Hidden = true
	m.activity.MaxW = 155
	m.activity.Weight = ui.WeightSemibold
	return b
}

// showPicker toggles #terminalMacroTargetPicker under the command bar.
func (m *macroUI) showPicker(open bool) {
	if open == m.pickerOpen {
		return
	}
	m.pickerOpen = open
	m.chooseB.Selected = open
	x := m.w.x
	if x == nil || x.UI == nil {
		return
	}
	if !open {
		if m.pickerOv != nil {
			x.UI.CloseOverlay(m.pickerOv)
			m.pickerOv = nil
		}
		return
	}
	m.pickerOv = &ui.Overlay{Widget: m.buildPicker(), Dismiss: func() { m.showPicker(false) }, Place: func(x *ui.Ctx, win ui.Rect) ui.Rect {
		c := m.composer.Bounds
		w := math.Min(420, c.W-12)
		h := math.Min(340, win.H*0.55)
		ms := ui.MeasureOf(x, m.pickerOv.Widget, ui.Size{W: w, H: math.Inf(1)})
		return ui.Rect{X: c.X + 6, Y: c.Bottom() + 3, W: w, H: math.Min(h, ms.H)}
	}}
	x.UI.Open(m.pickerOv)
}

func targetsChips(ts []macros.Target) ui.Widget {
	if len(ts) == 0 {
		return ui.Text("No connected terminals selected", 12, ui.WeightNormal, ui.ToneMuted)
	}
	row := &ui.Box{Axis: ui.AxisRow, Gap: 4, Wrap: true, Align: ui.AlignCenter}
	for _, t := range ts {
		row.Children = append(row.Children, &nameChip{text: targetName(t), tip: strings.Join(nonEmpty(t.Type, t.Host, t.Username), " · ")})
	}
	return row
}

func nonEmpty(v ...string) []string {
	var out []string
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// nameChip is .macro-target-name: a bordered name.
type nameChip struct {
	ui.Node
	text, tip string
}

func (c *nameChip) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	w := x.Measure(x.Theme.SansFont(12, ui.WeightNormal), c.text).W + 14
	if a.W > 0 && !math.IsInf(a.W, 1) {
		w = math.Min(w, a.W)
	}
	return ui.Size{W: math.Ceil(w), H: 23}
}
func (c *nameChip) Layout(_ *ui.Ctx, r ui.Rect) { c.Bounds = r; c.Tooltip = c.tip }
func (c *nameChip) Paint(x *ui.Ctx, cv ui.Canvas) {
	cv.StrokeRoundRect(c.Bounds, 4, 1, x.Theme.Line)
	f := x.Theme.SansFont(12, ui.WeightNormal)
	ui.TextCentered(cv, f, x.Theme.Text, c.Bounds.X+7, c.Bounds, ui.TextFits(cv, f, c.text, c.Bounds.W-14))
}
func (c *nameChip) Event(*ui.Ctx, *ui.Event) bool { return false }

func (m *macroUI) buildPicker() ui.Widget {
	ts := m.chosen()
	closeB := miniIbtn("close", "Close terminal recipients", 24, 24, 15, func() { m.showPicker(false) })
	head1 := ui.HBox(6, ui.Text("Sending to "+plural(len(ts), "terminal", "terminals"), 12, ui.WeightBold, ui.ToneText), ui.Spacer(), closeB)
	head1.Style.Padding = ui.Insets{Top: 4, Bottom: 7}
	names := &ui.Box{Node: ui.Node{Children: []ui.Widget{targetsChips(ts)}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	names.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Insets{Top: 3, Bottom: 6}}
	}
	all := sizedBtn("All", 11, 5, 9, 30, func() {
		m.mode = "selected"
		for _, t := range m.targets {
			m.selected[t.ID] = true
		}
		m.renderTargets()
	})
	none := sizedBtn("Clear", 11, 5, 9, 30, func() {
		m.mode = "selected"
		m.selected = map[string]bool{}
		m.renderTargets()
	})
	head2 := ui.HBox(6, ui.Text("Select terminals", 12, ui.WeightNormal, ui.ToneText), ui.Spacer(), all, none)
	head2.Style.Padding = ui.Insets{Top: 9, Bottom: 7}
	col := ui.VBox(0, head1, names, head2)
	col.Align = ui.AlignStretch
	if len(m.targets) == 0 {
		col.Children = append(col.Children, hint("Connect a terminal session first."))
	}
	for _, t := range m.targets {
		t := t
		cb := ui.NewCheckbox("", m.selected[t.ID], func(v bool) {
			m.mode = "selected"
			if v {
				m.selected[t.ID] = true
			} else {
				delete(m.selected, t.ID)
			}
			m.renderTargets()
		})
		cb.Node.Label = targetName(t)
		name := ui.Text(targetName(t), 12, ui.WeightBold, ui.ToneText)
		name.Wrap = true
		sub := ui.Text(strings.Join(nonEmpty(t.Type, t.Host, t.Username), " · "), 11, ui.WeightNormal, ui.ToneMuted)
		sub.Wrap = true
		text := ui.VBox(0, name, sub)
		text.Align, text.Grow, text.Shrink = ui.AlignStretch, 1, true
		row := ui.HBox(8, cb, text)
		row.Style.Padding = ui.Uniform(6)
		row.StyleFn = func(x *ui.Ctx) ui.Style {
			st := ui.Style{Padding: ui.Uniform(6), Radius: 4}
			if x.Hovered(row) {
				st.Background = x.Theme.Hover
			}
			return st
		}
		row.OnClick = func() { cb.Checked = !cb.Checked; cb.OnChange(cb.Checked) }
		col.Children = append(col.Children, row)
	}
	box := &ui.Box{Node: ui.Node{Children: []ui.Widget{col}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	box.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 7, Padding: ui.Uniform(8)}
	}
	sc := ui.NewScroll(box)
	return sc
}

// ---- sidebar panel (#terminalMacroPanel) ----

func (m *macroUI) buildPanel() *ui.Box {
	w := m.w
	m.libTab = newUnderTab("Library", 11, 6, 12, ui.WeightSemibold, func() { m.view = "library"; m.render() })
	m.runsTab = newUnderTab("Runs", 11, 6, 12, ui.WeightSemibold, func() { m.view = "runs"; m.render() })
	tabs := ui.HBox(3, m.libTab, m.runsTab)
	m.confirmSel = ui.NewSelect(opts("always", "On", "multiple", "Multiple terminals only", "never", "Off"), "always", func(v string) {
		_ = w.store().Set("terminalMacroConfirmation", v)
	})
	m.confirmSel.Small, m.confirmSel.Compact = true, true
	m.confirmSel.Grow, m.confirmSel.Shrink, m.confirmSel.MaxW = 1, true, 158
	m.confirmSel.Node.Label = "Confirm runs"
	confirmL := ui.Text("Confirm runs", 11, ui.WeightSemibold, ui.ToneText)
	confirm := ui.HBox(5, confirmL, ui.Spacer(), m.confirmSel)
	confirm.Tooltip = "Show terminal and command confirmation before running a macro. Required variable values are always requested."
	confirm.Style.Padding = ui.Insets{Top: 3, Bottom: 4}
	head := ui.VBox(3, tabs, confirm)
	head.Align = ui.AlignStretch
	head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(5, 8)}
	}

	// Recording strip.
	m.recText = ui.Text("", 11, ui.WeightBold, ui.ToneText)
	dot := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		paintDot(c, r.X+3.5, r.Y+r.H/2, ui.Hex("#e56b75"))
	}}
	dot.FixedW, dot.FixedH = 13, 16
	m.recPause = sizedBtn("Pause", 10, 3, 7, 25, func() {
		if m.rec != nil {
			m.rec.paused = !m.rec.paused
			m.render()
		}
	})
	stopB := sizedBtn("Stop & review", 10, 3, 7, 25, func() { m.stopRecording() })
	discard := miniIbtn("trash", "Discard recording", 25, 25, 14, func() { m.rec = nil; m.render() })
	m.recStrip = ui.VBox(5, ui.HBox(0, dot, m.recText), ui.HBox(4, m.recPause, stopB, discard))
	m.recStrip.Align = ui.AlignStretch
	m.recStrip.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: ui.Hex("#e65f69").WithAlpha(0.09), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(7, 8)}
	}
	m.recStrip.Hidden = true

	// Library view.
	newB := newBtn("New", "plus", kindDefault, func() { m.editor(m.blank()) })
	newB.IconSize = 18
	m.recordB = newBtn("● Record", "", kindDefault, func() { m.record() })
	m.moreB = newBtn("More", "", kindDefault, nil)
	m.moreB.OnClick = func() {
		if m.w.x == nil {
			return
		}
		ui.OpenMenu(m.w.x, m.moreB.Bounds, []ui.MenuItem{
			{Text: "Import macros", Action: func() { m.importDialog() }},
			{Text: "Export library", Action: func() { m.export(m.library.Macros) }},
		}, 218)
	}
	actions := ui.HBox(5, newB, m.recordB, ui.Spacer(), m.moreB)
	actions.Style.Padding = ui.Sym(7, 8)
	lastCmd := newBtn("Last command", "", kindDefault, func() { m.saveLast("command") })
	lastCmd.Tooltip, lastCmd.Grow, lastCmd.Shrink = "Save last command as a macro", 1, true
	lastBatch := newBtn("Last batch", "", kindDefault, func() { m.saveLast("paste") })
	lastBatch.Tooltip, lastBatch.Grow, lastBatch.Shrink = "Save last batch as a macro", 1, true
	recent := &ui.Box{Node: ui.Node{Children: []ui.Widget{&fracGrid{Node: ui.Node{Children: []ui.Widget{lastCmd, lastBatch}}, cols: []float64{1, 1}, gapX: 4, gapY: 4}}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 8, Right: 8, Bottom: 6}}}
	m.pins = &ui.Box{Axis: ui.AxisRow, Gap: 4, Wrap: true, Align: ui.AlignCenter, Style: ui.Style{Padding: ui.Insets{Left: 8, Right: 8, Bottom: 6}}}
	m.search = ui.NewTextField("Search macros…", func(v string) { m.query = v; m.renderLibrary() })
	m.search.FontSize, m.search.Height, m.search.Clear = 11, 30.5, true
	m.search.Grow, m.search.Shrink, m.search.MinW = 1, true, 50
	m.search.Node.Label = "Search macros"
	m.folderSel = ui.NewSelect([]ui.Option{{Value: "", Text: "All folders"}}, "", func(v string) { m.folder = v; m.renderLibrary() })
	m.folderSel.Small, m.folderSel.Compact = true, true
	m.folderSel.FixedW, m.folderSel.FixedH = 85, 28
	m.folderSel.Node.Label = "Macro folder"
	refresh := miniIbtn("refresh", "Refresh macro library and runs", 25, 28, 18, func() { m.refresh(true) })
	filters := ui.HBox(4, m.search, m.folderSel, refresh)
	filters.Style.Padding = ui.Insets{Top: 3, Right: 8, Bottom: 7, Left: 8}
	m.list = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 8, Right: 8, Bottom: 8}}}
	listScroll := ui.NewScroll(m.list)
	listScroll.Grow, listScroll.Shrink = 1, true
	m.libView = &ui.Box{Node: ui.Node{Children: []ui.Widget{actions, recent, m.pins, filters, listScroll}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}

	// Runs view.
	m.runCount = ui.Text("0 runs", 12, ui.WeightNormal, ui.ToneMuted)
	m.clearAll = newBtn("Clear all", "", kindDefault, func() { m.clearRuns("") })
	m.clearAll.Tooltip = "Clear finished runs and their captured output. Running and paused macros stay available."
	m.clearAll.PadH = 8
	runsHead := ui.HBox(6, m.runCount, ui.Spacer(), m.clearAll)
	runsHead.Style.Padding = ui.Insets{Top: 7, Left: 8, Right: 8}
	runHint := hint("Clear removes finished runs and their output. Stop an active run before clearing it.")
	runHintBox := &ui.Box{Node: ui.Node{Children: []ui.Widget{runHint}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(8)}}
	m.runList = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 8, Right: 8, Bottom: 8}}}
	runScroll := ui.NewScroll(m.runList)
	runScroll.Grow, runScroll.Shrink = 1, true
	m.runsView = &ui.Box{Node: ui.Node{Children: []ui.Widget{runsHead, runHintBox, runScroll}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	m.runsView.Hidden = true

	m.panel = &ui.Box{Node: ui.Node{Children: []ui.Widget{head, m.recStrip, m.libView, m.runsView}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	m.panel.StyleFn = func(x *ui.Ctx) ui.Style { return ui.Style{Background: x.Theme.Panel} }
	return m.panel
}

func (m *macroUI) renderLibrary() {
	folders := m.folders()
	if strings.HasPrefix(m.folder, "folder:") {
		found := false
		for _, f := range folders {
			found = found || "folder:"+f == m.folder
		}
		if !found {
			m.folder = ""
		}
	}
	raw, _ := json.Marshal(m.library.Macros)
	sig := string(raw) + "|" + m.query + "|" + m.folder + "|" + strconv.FormatBool(m.loaded)
	if sig == m.libSig {
		return
	}
	m.libSig = sig
	o := []ui.Option{{Value: "", Text: "All folders"}, {Value: "unfiled", Text: "Unfiled"}}
	for _, f := range folders {
		o = append(o, ui.Option{Value: "folder:" + f, Text: f})
	}
	m.folderSel.Options, m.folderSel.Value = o, m.folder
	switch {
	case strings.HasPrefix(m.folder, "folder:"):
		m.folderSel.Tooltip = m.folder[7:]
	case m.folder == "unfiled":
		m.folderSel.Tooltip = "Unfiled"
	default:
		m.folderSel.Tooltip = "All folders"
	}
	var rows []ui.Widget
	for _, d := range m.filtered() {
		rows = append(rows, m.item(d))
	}
	if len(rows) == 0 {
		title := "Loading macros…"
		if m.loaded {
			title = "Create your first macro"
			if len(m.library.Macros) > 0 {
				title = "No matching macros"
			}
		}
		p := ui.Text("Save a command list, record a terminal task, or add waits and variables in the step editor.", 11, ui.WeightNormal, ui.ToneMuted)
		p.Wrap, p.LineHeight = true, 1.6
		nb := newBtn("New macro", "", kindPrimary, func() { m.editor(m.blank()) })
		empty := ui.VBox(0, ui.Text(title, 11, ui.WeightBold, ui.ToneMuted), &ui.Box{Node: ui.Node{Children: []ui.Widget{p}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 6, Bottom: 10}}}, ui.HBox(0, nb))
		empty.Align = ui.AlignStretch
		empty.Style.Padding = ui.Sym(12, 3)
		rows = append(rows, empty)
	}
	m.list.Children = rows
	var favs []ui.Widget
	for _, d := range m.library.Macros {
		if d.Favorite {
			d := d
			b := newBtn("★ "+d.Name, "", kindDefault, func() { m.preview(d, false) })
			b.Tooltip = "Preview " + d.Name
			if d.Shortcut != "" {
				b.Tooltip += " · " + d.Shortcut
			}
			b.Shrink = true
			favs = append(favs, b)
		}
	}
	m.pins.Hidden = len(favs) == 0
	label := ui.Text("Pinned", 10, ui.WeightNormal, ui.ToneMuted)
	m.pins.Children = append([]ui.Widget{&fullRow{label}}, favs...)
}

// fullRow takes a whole line of a wrapping row (width:100%).
type fullRow struct{ ui.Widget }

func (f *fullRow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	s := ui.MeasureOf(x, f.Widget, a)
	if !math.IsInf(a.W, 1) {
		s.W = a.W
	}
	return s
}

func (m *macroUI) item(d macros.Definition) ui.Widget {
	id := d.ID
	name := d.Name
	if d.Favorite {
		name = "★ " + name
	}
	nameB := newLinkText(name, func() { m.previewID(id, false) })
	meta := ui.Text(strings.Join(nonEmpty(d.Folder, strconv.Itoa(enabledSteps(d))+" steps", d.Shortcut), " · "), 10, ui.WeightNormal, ui.ToneMuted)
	meta.Wrap = true
	main := ui.VBox(0, nameB, meta)
	main.Align, main.Grow, main.Shrink = ui.AlignStretch, 1, true
	if d.Description != "" {
		desc := ui.Text(d.Description, 10, ui.WeightNormal, ui.ToneMuted)
		desc.Wrap = true
		main.Children = append(main.Children, desc)
	}
	if len(d.Tags) > 0 {
		tags := &ui.Box{Axis: ui.AxisRow, Gap: 3, Wrap: true, Style: ui.Style{Padding: ui.Insets{Top: 4}}}
		for _, t := range d.Tags {
			tags.Children = append(tags.Children, &badge{Text: t})
		}
		main.Children = append(main.Children, tags)
	}
	acts := ui.HBox(1,
		miniIbtn("play", "Preview and run "+d.Name, 24, 25, 14, func() { m.previewID(id, false) }),
		miniIbtn("settings", "Edit "+d.Name, 24, 25, 14, func() {
			if x := m.find(id); x != nil {
				m.editor(jsonClone(*x))
			}
		}),
		miniIbtn("folder", "Move "+d.Name+" to folder", 24, 25, 14, func() { m.moveFolder(id) }),
	)
	acts.Align = ui.AlignStart
	var more *btn
	more = newBtn("⋯", "", kindDefault, nil)
	more.FixedW, more.H, more.PadH, more.PadV, more.Font, more.Weight = 24, 25, 4, 4, 12, ui.WeightNormal
	more.Label = "More actions for " + d.Name
	more.OnClick = func() {
		if m.w.x != nil {
			m.itemMenu(m.w.x, id, more.Bounds)
		}
	}
	acts.Children = append(acts.Children, more)
	it := &macroItem{m: m, id: id}
	it.Axis, it.Gap, it.Align = ui.AxisRow, 4, ui.AlignStart
	it.Children = []ui.Widget{main, acts}
	it.Focusable = true
	it.StyleFn = func(x *ui.Ctx) ui.Style {
		st := ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Sym(8, 2)}
		if x.Hovered(it) {
			st.Background = x.Theme.Hover
		}
		return st
	}
	return it
}

func (m *macroUI) itemMenu(x *ui.Ctx, id string, at ui.Rect) {
	d := m.find(id)
	if d == nil {
		return
	}
	pin := "Pin in Macros"
	if d.Favorite {
		pin = "Unpin"
	}
	ui.OpenMenu(x, at, []ui.MenuItem{
		{Text: "Preview and run", Action: func() { m.previewID(id, true) }},
		{Text: "Edit", Action: func() {
			if d := m.find(id); d != nil {
				m.editor(jsonClone(*d))
			}
		}},
		{Text: "Duplicate", Action: func() {
			if d := m.find(id); d != nil {
				c := jsonClone(*d)
				c.ID, c.Name, c.Shortcut = uid(""), c.Name+" copy", ""
				m.editor(c)
			}
		}},
		{Text: "Move to folder", Action: func() { m.moveFolder(id) }},
		{Text: pin, Action: func() {
			next := m.library
			next.Macros = append([]macros.Definition(nil), m.library.Macros...)
			for i := range next.Macros {
				if next.Macros[i].ID == id {
					next.Macros[i].Favorite = !next.Macros[i].Favorite
				}
			}
			m.store(next, func(err error) {
				if err != nil {
					m.w.toast(err.Error())
				}
			})
		}},
		{Text: "Export", Action: func() {
			if d := m.find(id); d != nil {
				m.export([]macros.Definition{*d})
			}
		}},
		{Text: "Delete", Action: func() { m.remove(id, false) }},
	}, 218)
}

func (m *macroUI) previewID(id string, force bool) {
	if d := m.find(id); d != nil {
		m.preview(jsonClone(*d), force)
	}
}

func (m *macroUI) renderRuns() {
	any := false
	for _, r := range m.runs {
		any = any || !runActive(r)
	}
	m.clearAll.Disabled = m.clearing || !any
	m.runCount.Text = plural(len(m.runs), "run", "runs")
	raw, _ := json.Marshal(m.runs)
	sig := string(raw) + strconv.FormatBool(m.clearing)
	if sig == m.runSig {
		return
	}
	m.runSig = sig
	var rows []ui.Widget
	for _, r := range m.runs {
		rows = append(rows, m.runCard(r))
	}
	if len(rows) == 0 {
		l := hint("No runs yet. Preview a macro to choose its terminals and parameters.")
		l.Size = 11
		rows = append(rows, &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(12, 3)}})
	}
	m.runList.Children = rows
	m.renderActivity()
}

func (m *macroUI) runCard(r macros.Run) ui.Widget {
	id := r.ID
	name := r.Name
	if name == "" {
		name = "Macro"
	}
	title := ui.Text(name, 11, ui.WeightBold, ui.ToneText)
	title.Wrap, title.Grow, title.Shrink = true, 1, true
	head := ui.HBox(6, title, &badge{Text: r.State})
	head.Align = ui.AlignStart
	col := ui.VBox(0, head)
	col.Align = ui.AlignStretch
	for _, t := range r.Targets {
		label := t.Label
		if label == "" {
			label = t.ID
		}
		l := ui.Text(label, 11, ui.WeightNormal, ui.ToneText)
		l.Grow, l.Shrink = 1, true
		state := t.State
		if state == "" {
			state = r.State
		}
		detail := t.Error
		if detail == "" {
			detail = t.Waiting
		}
		if detail == "" {
			detail = state + " · " + strconv.Itoa(t.Step) + "/" + strconv.Itoa(t.Total)
		}
		d := ui.Text(detail, 10, ui.WeightNormal, ui.ToneMuted)
		d.Wrap = true
		row := ui.VBox(3, ui.HBox(6, l, &progress{value: float64(t.Step), max: math.Max(1, float64(t.Total))}), d)
		row.Align = ui.AlignStretch
		row.Style.Padding = ui.Sym(6, 0)
		col.Children = append(col.Children, row)
	}
	b := func(text, tip string, fn func()) *btn {
		x := sizedBtn(text, 10, 3, 6, 25, fn)
		x.Tooltip = tip
		return x
	}
	acts := &ui.Box{Axis: ui.AxisRow, Gap: 4, Wrap: true, Align: ui.AlignCenter}
	if runActive(r) {
		pr, act := "Pause", "pause"
		if r.State == "paused" {
			pr, act = "Resume", "resume"
		}
		acts.Children = append(acts.Children,
			b(pr, "", func() { m.control(id, act) }),
			b("Step", "Run one step, then pause", func() { m.control(id, "step") }),
			b("Stop", "Stop this macro; keep the terminals connected", func() { m.control(id, "stop") }),
			b("Interrupt", "Stop the macro and send Ctrl+C to its terminals", func() { m.control(id, "interrupt") }))
	}
	acts.Children = append(acts.Children, b("Output", "", func() { m.showOutput(id, "") }))
	tip := "Clear this run and its captured output"
	if runActive(r) {
		tip = "Stop this run before clearing it"
	}
	cl := b("Clear", tip, func() { m.clearRuns(id) })
	cl.Label = "Clear run " + name
	cl.Disabled = runActive(r) || m.clearing
	acts.Children = append(acts.Children, cl)
	col.Children = append(col.Children, acts)
	card := &ui.Box{Node: ui.Node{Children: []ui.Widget{col}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Sym(8, 0)}
	}
	return card
}

func (m *macroUI) renderRecording() {
	rec := m.rec
	m.recStrip.Hidden = rec == nil
	if rec == nil {
		m.recordB.Text = "● Record"
	} else {
		m.recordB.Text = "■ Stop"
		state := "Recording"
		if rec.paused {
			state = "Paused"
			m.recPause.Text = "Resume"
		} else {
			m.recPause.Text = "Pause"
		}
		m.recText.Text = state + " · " + plural(len(rec.steps), "steps", "steps")
		m.recText.Tooltip = rec.label
	}
	m.recordB.Label = m.recordB.Text
}
