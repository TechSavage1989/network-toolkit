package editor

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// findWindow is .nt-find-window: the head with the tabs and ×, the panel
// (fields, options, Search Mode, buttons, Transparency, syntax guide) and
// the status line. Its parts are placed by hand to match the page's grid.
type findWindow struct {
	ui.Node
	f *finder

	head        *findHead
	findLabel   *ui.Label
	query       *comboField
	quick       *ui.Button
	explain     *ui.Label
	replLabel   *ui.Label
	replace     *comboField
	swap        *ui.Button
	swapMore    *ui.Button
	checks      map[string]*ui.Checkbox
	checkOrder  []string
	modeHelp    *ui.Button
	modes       []*radio
	dotAll      *ui.Checkbox
	mode        *fieldset
	inSelection *ui.Checkbox
	buttons     map[string]*ui.Button
	buttonOrder []string
	transCheck  *ui.Checkbox
	transBlur   *radio
	transAlways *radio
	opacity     *slider
	trans       *fieldset
	guide       *guideView
	message     *ui.Label
	progress    *ui.Label
	cancel      *ui.Button

	// tabs maps each control to the tabs it shows on (data-tabs).
	tabs map[ui.Widget]string
	drag *ui.Point
}

func newFindWindow(f *finder) *findWindow {
	w := &findWindow{f: f, checks: map[string]*ui.Checkbox{}, buttons: map[string]*ui.Button{}, tabs: map[ui.Widget]string{}}
	w.Label = "Find"
	w.head = &findHead{w: w}
	w.head.Cursor = ui.CursorArrow // cursor:move once the shell has one
	w.head.Tooltip = "Drag to move the Find window"

	label := func(s string) *ui.Label { return ui.Text(s, 12, ui.WeightNormal, ui.ToneMuted) }
	w.findLabel = label("Find what:")
	w.query = newComboField("Find what", func() []string { return f.history["find"] }, func(string) { f.fieldChanged("find") })
	w.query.field.OnEnter = func() { w.enter(false) }
	w.quick = ui.NewButton("Quick ▾", "", ui.BtnGhost, func() { w.openQuick() })
	w.quick.Small = true
	w.quick.Tooltip = "Quick searches: fill Find what, Replace with and the Search Mode with a common search"
	w.explain = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	w.explain.Hidden = true
	w.replLabel = label("Replace with:")
	w.replace = newComboField("Replace with", func() []string { return f.history["replace"] }, func(string) { f.fieldChanged("replace") })
	w.replace.field.OnEnter = func() { w.enter(false) }
	w.swap = ui.NewButton("⇅", "", ui.BtnGhost, func() { f.swap("swap") })
	w.swap.Small = true
	w.swap.Label, w.swap.Tooltip = "Swap Find what and Replace with", "Swap Find what and Replace with"
	w.swapMore = ui.NewButton("▾", "", ui.BtnGhost, func() { w.openSwap() })
	w.swapMore.Small = true
	w.swapMore.Label, w.swapMore.Tooltip = "More swap choices", "More swap choices"
	for _, c := range []ui.Widget{w.replLabel, w.replace, w.swap, w.swapMore} {
		w.tabs[c] = "replace"
	}

	tips := map[string]string{
		"bookmark":  "Marks the line of each match with a bookmark (F2 goes to the next one).",
		"purge":     "Clears the marks of earlier searches before marking this one.",
		"backward":  "Find Next searches up, toward the start of the document.",
		"word":      `Finds the text only as a whole word: "port" finds "port 22" but not "export" or "ports".`,
		"matchCase": `Upper and lower case must match: "Vlan" does not find "vlan".`,
		"wrap":      "At the end of the document, the search goes on from the start (or from the end when searching backward).",
		"dotAll":    "In a regular expression, a dot (.) also matches a line break, so one match can span several lines.",
	}
	check := func(id, text, tabs string, on *bool) *ui.Checkbox {
		c := ui.NewCheckbox(text, *on, func(v bool) { *on = v; w.sync() })
		c.Compact, c.FontSize, c.Tooltip = true, 12, tips[id]
		w.checks[id] = c
		if tabs != "" {
			w.tabs[c] = tabs
		}
		return c
	}
	o := &f.opts
	check("bookmark", "Bookmark line", "mark", &o.bookmark)
	check("purge", "Purge for each search", "mark", &o.purge)
	check("backward", "Backward direction", "find replace", &o.backward)
	check("word", "Match whole word only", "", &o.word)
	check("matchCase", "Match case", "", &o.matchCase)
	check("wrap", "Wrap around", "find replace", &o.wrap)
	w.checkOrder = []string{"bookmark", "purge", "backward", "word", "matchCase", "wrap"}

	w.modeHelp = ui.NewButton("?", "", ui.BtnGhost, func() { w.guide.Hidden = !w.guide.Hidden; w.modeHelp.Selected = !w.guide.Hidden; f.e.relayout() })
	w.modeHelp.Label, w.modeHelp.Tooltip = "Syntax guide", "What the characters of this search mode mean"
	legend := &legendRow{text: "Search Mode", button: w.modeHelp}
	legend.Children = []ui.Widget{w.modeHelp}
	var rows []ui.Widget
	for _, m := range findModes {
		m := m
		r := newRadio(m[1], func() { o.mode = m[0]; w.sync(); f.explainCaret(true); f.e.relayout() })
		r.Tooltip = modeHelp[m[0]]
		w.modes = append(w.modes, r)
		rows = append(rows, r)
	}
	w.dotAll = check("dotAll", ". matches newline", "", &o.dotAll)
	rows = append(rows, w.dotAll)
	w.mode = newFieldset(legend, rows...)

	w.inSelection = ui.NewCheckbox("In selection", false, func(v bool) {
		o.inSelection = v
		if v {
			f.scope, f.lastFound = nil, nil
		}
	})
	w.inSelection.Compact, w.inSelection.FontSize = true, 12
	w.inSelection.Tooltip = "Searches, counts, replaces and marks only inside the text you selected. Select text first to turn it on."
	w.inSelection.Disabled = true
	button := func(id, text, tabs, tip string, primary bool) {
		kind := ui.BtnGhost
		if primary {
			kind = ui.BtnPrimary
		}
		b := ui.NewButton(text, "", kind, func() { f.action(id) })
		b.Small, b.Tooltip = true, tip
		w.buttons[id] = b
		w.buttonOrder = append(w.buttonOrder, id)
		w.tabs[b] = tabs
	}
	button("next", "Find Next", "find replace", "Find Next (F3; Shift+F3 finds the previous)", true)
	button("count", "Count", "find", "Counts the matches without moving the cursor", false)
	button("all-current", "Find All in Current Document", "find", "Lists every match of this document in the Search results panel; double-click a line there to go to it", false)
	button("all-open", "Find All in All Opened Documents", "find", "Lists the matches of every open document in the Search results panel", false)
	button("replace-one", "Replace", "replace", "Replaces the selected match and finds the next one", false)
	button("replace-all", "Replace All", "replace", "Replaces every match in this document (or in the selection) as one step; Ctrl+Z undoes it", false)
	button("replace-open", "Replace All in All Opened Documents", "replace", "Replaces in every open document that can change; nothing is saved", false)
	button("mark", "Mark All", "mark", "Highlights every match in the document", true)
	button("clear-marks", "Clear all marks", "mark", "Removes all highlights (bookmarks stay)", false)
	button("copy-marks", "Copy Marked Text", "mark", "Copies the highlighted text to the clipboard, one match per line", false)

	w.transCheck = ui.NewCheckbox("Transparency", false, func(v bool) { f.trans.enabled = v; w.sync() })
	w.transCheck.Compact, w.transCheck.FontSize = true, 11
	w.transBlur = newRadio("On losing focus", func() { f.trans.mode = "blur"; w.sync() })
	w.transAlways = newRadio("Always", func() { f.trans.mode = "always"; w.sync() })
	w.opacity = newSlider(20, 95, 5, 70, "Opacity of the Find window when it is transparent", func(v float64) { f.trans.level = v })
	w.trans = newFieldset(w.transCheck, w.transBlur, w.transAlways, w.opacity)

	w.guide = newGuideView(f)
	w.guide.Hidden = true

	w.message = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	w.message.Wrap = true
	w.progress = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	w.cancel = ui.NewButton("Cancel", "", ui.BtnGhost, f.cancelAll)
	w.cancel.Small, w.cancel.Height = true, 22
	w.progress.Hidden, w.cancel.Hidden = true, true

	w.Children = []ui.Widget{w.head, w.findLabel, w.query, w.quick, w.explain, w.replLabel, w.replace, w.swap, w.swapMore}
	for _, id := range w.checkOrder {
		w.Children = append(w.Children, w.checks[id])
	}
	w.Children = append(w.Children, w.mode, w.inSelection)
	for _, id := range w.buttonOrder {
		w.Children = append(w.Children, w.buttons[id])
	}
	w.Children = append(w.Children, w.trans, w.guide, w.message, w.progress, w.cancel)
	w.sync()
	return w
}

// sync shows the controls of the tab and the options' state.
func (w *findWindow) sync() {
	f := w.f
	for c, tabs := range w.tabs {
		c.Base().Hidden = !strings.Contains(tabs, f.tab)
	}
	for i, m := range findModes {
		w.modes[i].Checked = f.opts.mode == m[0]
	}
	w.dotAll.Disabled = f.opts.mode != "regex"
	w.mode.Tooltip = modeHelp[f.opts.mode]
	w.transCheck.Checked = f.trans.enabled
	w.transBlur.Checked, w.transAlways.Checked = f.trans.mode == "blur", f.trans.mode == "always"
	w.transBlur.Disabled, w.transAlways.Disabled, w.opacity.Disabled = !f.trans.enabled, !f.trans.enabled, !f.trans.enabled
	w.opacity.Value = f.trans.level
	w.head.selected = f.tab
	w.Label = map[string]string{"find": "Find", "replace": "Replace", "mark": "Mark"}[f.tab]
	f.selectionChanged()
	f.e.invalidate()
}

func (w *findWindow) setMessage(text string, bad bool) {
	w.message.Text = text
	w.message.Tone = ui.ToneMuted
	if bad {
		w.message.Tone = ui.ToneBad
	}
}

func (w *findWindow) syncProgress() {
	busy := len(w.f.running) > 0
	w.progress.Hidden, w.cancel.Hidden = !busy, !busy
	w.progress.Text = w.f.progress
}

// enter is Enter in a field: Mark All on Mark, else Find Next (Shift
// reverses the direction).
func (w *findWindow) enter(shift bool) {
	if w.f.tab == "mark" {
		w.f.markAll()
		return
	}
	back := w.f.opts.backward
	if shift {
		back = !back
	}
	w.f.findNext(back, nil)
}

func (w *findWindow) openQuick() {
	x := w.f.e.x
	if x == nil {
		return
	}
	var items []ui.MenuItem
	for _, group := range []string{"Replace", "Find"} {
		items = append(items, ui.MenuItem{Text: strings.ToUpper(group), Disabled: true})
		for _, q := range quickSearches {
			if q.Group != group {
				continue
			}
			q := q
			items = append(items, ui.MenuItem{Text: q.Label, Action: func() { w.f.useQuick(q) }})
		}
	}
	ui.OpenMenu(x, w.quick.Bounds, items, 220)
}

func (w *findWindow) openSwap() {
	x := w.f.e.x
	if x == nil {
		return
	}
	ui.OpenMenu(x, w.swapMore.Bounds, []ui.MenuItem{
		{Text: "Swap Find and Replace", Action: func() { w.f.swap("swap") }},
		{Text: "Copy Find to Replace", Action: func() { w.f.swap("to-replace") }},
		{Text: "Copy Replace to Find", Action: func() { w.f.swap("to-find") }},
	}, 190)
}

// Geometry (editor-find.css, measured on the page at 1280 x 800).
const (
	findHeadH   = 38.0
	findPadX    = 12.0
	findPadY    = 10.0
	findColGap  = 12.0
	findRowGap  = 8.0
	findLabelW  = 82.0 // 6.8em of 12 px
	findFieldH  = 30.0
	findStatusH = 27.0
	findCheckH  = 18.0
)

func (w *findWindow) rightWidth(x *ui.Ctx) float64 {
	rw := 170.0
	for _, id := range w.buttonOrder {
		if b := w.buttons[id]; !b.Hidden {
			rw = math.Max(rw, b.Measure(x, ui.Size{}).W)
		}
	}
	return math.Ceil(rw)
}

// layoutPanel places the panel's parts from top (or only measures when
// apply is false) and returns the panel's height.
func (w *findWindow) layoutPanel(x *ui.Ctx, r ui.Rect, apply bool) float64 {
	place := func(c ui.Widget, rect ui.Rect) {
		if apply {
			c.Layout(x, rect)
		}
	}
	rw := w.rightWidth(x)
	left := ui.Rect{X: r.X + findPadX, Y: r.Y + findPadY, W: r.W - 2*findPadX - findColGap - rw}
	right := ui.Rect{X: left.Right() + findColGap, Y: left.Y, W: rw}
	// Fields.
	y := left.Y
	qw := w.quick.Measure(x, ui.Size{}).W
	place(w.findLabel, ui.Rect{X: left.X, Y: y + 6, W: findLabelW, H: 18})
	place(w.query, ui.Rect{X: left.X + findLabelW + 6, Y: y + 1.5, W: left.W - findLabelW - 12 - qw, H: 27})
	place(w.quick, ui.Rect{X: left.Right() - qw, Y: y, W: qw, H: findFieldH})
	y += findFieldH
	if !w.explain.Hidden {
		y += 6 - 2
		place(w.explain, ui.Rect{X: left.X + findLabelW + 6, Y: y, W: left.W - findLabelW - 6, H: 15})
		y += 15
	}
	if !w.replace.Hidden {
		y += 6
		sw := w.swap.Measure(x, ui.Size{}).W
		mw := w.swapMore.Measure(x, ui.Size{}).W
		place(w.replLabel, ui.Rect{X: left.X, Y: y + 6, W: findLabelW, H: 18})
		place(w.replace, ui.Rect{X: left.X + findLabelW + 6, Y: y + 1.5, W: left.W - findLabelW - 12 - sw - mw + 1, H: 27})
		place(w.swap, ui.Rect{X: left.Right() - sw - mw + 1, Y: y, W: sw, H: findFieldH})
		place(w.swapMore, ui.Rect{X: left.Right() - mw, Y: y, W: mw, H: findFieldH})
		y += findFieldH
	}
	// Options: two max-content columns, 3 px by 16 px apart.
	y += 10
	var shown []*ui.Checkbox
	for _, id := range w.checkOrder {
		if c := w.checks[id]; !c.Hidden {
			shown = append(shown, c)
		}
	}
	col0 := 0.0
	for i, c := range shown {
		if i%2 == 0 {
			col0 = math.Max(col0, c.Measure(x, ui.Size{}).W)
		}
	}
	for i, c := range shown {
		cx := left.X
		if i%2 == 1 {
			cx += col0 + 16
		}
		place(c, ui.Rect{X: cx, Y: y + float64(i/2)*(findCheckH+3), W: c.Measure(x, ui.Size{}).W, H: findCheckH})
	}
	rows := (len(shown) + 1) / 2
	y += float64(rows)*findCheckH + float64(max(0, rows-1))*3
	// Search Mode.
	y += findRowGap
	mh := w.mode.Measure(x, ui.Size{W: left.W}).H
	modeTop := y
	leftBottom := y + mh
	// Buttons column.
	ry := right.Y
	place(w.inSelection, ui.Rect{X: right.X, Y: ry, W: right.W, H: findCheckH})
	ry += findCheckH + 2
	for _, id := range w.buttonOrder {
		b := w.buttons[id]
		if b.Hidden {
			continue
		}
		ry += 5
		place(b, ui.Rect{X: right.X, Y: ry, W: right.W, H: findFieldH})
		ry += findFieldH
	}
	ry += findRowGap
	th := w.trans.Measure(x, ui.Size{W: right.W}).H
	th = math.Max(th, leftBottom-ry)
	rightBottom := ry + th
	place(w.mode, ui.Rect{X: left.X, Y: modeTop, W: left.W, H: math.Max(mh, rightBottom-modeTop)*0 + mh})
	place(w.trans, ui.Rect{X: right.X, Y: ry, W: right.W, H: th})
	bottom := math.Max(leftBottom, rightBottom)
	// The guide's row: its gap stays even while it is hidden (grid row).
	bottom += findRowGap
	if !w.guide.Hidden {
		gh := w.guide.Measure(x, ui.Size{W: r.W - 2*findPadX}).H
		place(w.guide, ui.Rect{X: left.X, Y: bottom, W: r.W - 2*findPadX, H: gh})
		bottom += gh
	}
	return bottom + findPadY - r.Y
}

func (w *findWindow) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	wd := math.Min(findWindowW, avail.W)
	h := 1 + findHeadH + w.layoutPanel(x, ui.Rect{W: wd - 2}, false) + w.statusH(x, wd) + 1
	return ui.Size{W: wd, H: h}
}

func (w *findWindow) statusH(x *ui.Ctx, wd float64) float64 {
	avail := wd - 2 - 24
	if !w.progress.Hidden {
		avail -= w.progress.Measure(x, ui.Size{}).W + w.cancel.Measure(x, ui.Size{}).W + 16
	}
	h := w.message.Measure(x, ui.Size{W: math.Max(60, avail)}).H
	return math.Max(findStatusH, h+8+1)
}

func (w *findWindow) Layout(x *ui.Ctx, r ui.Rect) {
	w.Bounds = r
	in := r.Inset(ui.Uniform(1))
	w.head.Layout(x, ui.Rect{X: in.X, Y: in.Y, W: in.W, H: findHeadH})
	sh := w.statusH(x, r.W)
	panel := ui.Rect{X: in.X, Y: in.Y + findHeadH, W: in.W, H: in.H - findHeadH - sh}
	w.layoutPanel(x, panel, true)
	st := ui.Rect{X: in.X, Y: in.Bottom() - sh, W: in.W, H: sh}
	right := st.Right() - 12
	if !w.cancel.Hidden {
		cw := w.cancel.Measure(x, ui.Size{}).W
		w.cancel.Layout(x, ui.Rect{X: right - cw, Y: st.Y + (st.H-22)/2, W: cw, H: 22})
		right -= cw + 6
		pw := w.progress.Measure(x, ui.Size{}).W
		w.progress.Layout(x, ui.Rect{X: right - pw, Y: st.Y + 5, W: pw, H: 17})
		right -= pw + 8
	}
	w.message.Layout(x, ui.Rect{X: st.X + 12, Y: st.Y + 5, W: right - st.X - 12, H: st.H - 9})
}

func (w *findWindow) Paint(x *ui.Ctx, c ui.Canvas) {
	f := w.f
	alpha := 1.0
	if f.trans.enabled && (f.trans.mode == "always" || !w.hasFocus(x)) {
		alpha = f.trans.level / 100
	}
	if alpha < 1 {
		c = &alphaCanvas{Canvas: c, a: alpha}
	}
	t := x.Theme
	r := w.Bounds
	// box-shadow: a soft shadow under the window.
	for i := 1.0; i <= 6; i++ {
		c.FillRoundRect(ui.Rect{X: r.X - i + 2, Y: r.Y - i + 6, W: r.W + 2*i - 4, H: r.H + 2*i - 4}, 9+i, ui.Color{A: uint8(10 - i)})
	}
	c.FillRoundRect(r, 9, t.Panel)
	c.PushClip(r)
	w.head.Paint(x, c)
	for _, ch := range w.Children[1:] {
		if ui.Visible(ch) {
			ch.Paint(x, c)
		}
	}
	// The status line's top border.
	st := w.message.Bounds
	c.FillRect(ui.Rect{X: r.X + 1, Y: st.Y - 5, W: r.W - 2, H: 1}, t.Border)
	c.PopClip()
	c.StrokeRoundRect(r, 9, 1, t.Border)
}

// hasFocus reports whether a control of the window has the keyboard.
func (w *findWindow) hasFocus(x *ui.Ctx) bool {
	if x.UI == nil {
		return false
	}
	focus := x.UI.Focus()
	found := false
	ui.Walk(w, func(c ui.Widget) bool {
		if c == focus {
			found = true
		}
		return !found
	})
	return found
}

func (w *findWindow) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.KeyDown:
		switch {
		case e.Key == ui.KeyEscape:
			w.f.close()
			return true
		case e.Key == ui.KeyEnter && e.Shift():
			if fld := x.UI.Focus(); fld == w.query.field || fld == w.replace.field {
				w.enter(true)
				return true
			}
		}
	case ui.MouseDown:
		// A press anywhere in the window keeps it (and stops the text
		// under it from taking the click).
		return true
	}
	return false
}

// findHead is .nt-find-head: the Find, Replace and Mark tabs, × and the
// strip that moves the window.
type findHead struct {
	ui.Node
	w        *findWindow
	selected string
	drag     *ui.Point
	start    ui.Point
}

var findTabs = [][2]string{{"find", "Find"}, {"replace", "Replace"}, {"mark", "Mark"}}

func (h *findHead) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 200, H: findHeadH} }
func (h *findHead) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }

func (h *findHead) tabRects(x *ui.Ctx) []ui.Rect {
	r := h.Bounds
	out := make([]ui.Rect, len(findTabs))
	at := r.X + 7
	for i, t := range findTabs {
		weight := ui.WeightNormal
		if t[0] == h.selected {
			weight = ui.WeightSemibold
		}
		tw := math.Ceil(x.Measure(x.Theme.SansFont(12, weight), t[1]).W) + 26 + 2
		out[i] = ui.Rect{X: at, Y: r.Bottom() - 29, W: tw, H: 29}
		at += tw + 2
	}
	return out
}

func (h *findHead) closeRect() ui.Rect {
	r := h.Bounds
	return ui.Rect{X: r.Right() - 28, Y: r.Y + (r.H-24)/2 + 1, W: 24, H: 24}
}

func (h *findHead) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	c.PushClip(r)
	c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H + 10}, 8, t.Panel2)
	c.PopClip()
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, t.Border)
	p := x.Pointer()
	for i, tr := range h.tabRects(x) {
		id, text := findTabs[i][0], findTabs[i][1]
		on := id == h.selected
		fg := t.Muted
		f := t.SansFont(12, ui.WeightNormal)
		switch {
		case on:
			top := ui.Rect{X: tr.X, Y: tr.Y, W: tr.W, H: tr.H + 6}
			c.PushClip(ui.Rect{X: tr.X - 1, Y: tr.Y - 1, W: tr.W + 2, H: tr.H + 1})
			c.FillRoundRect(top, 6, t.Panel)
			c.StrokeRoundRect(top, 6, 1, t.Border)
			c.PopClip()
			fg = t.Text
			f = t.SansFont(12, ui.WeightSemibold)
		case x.Hovered(h) && tr.Contains(p):
			c.PushClip(tr)
			c.FillRoundRect(ui.Rect{X: tr.X, Y: tr.Y, W: tr.W, H: tr.H + 6}, 6, t.Hover)
			c.PopClip()
			fg = t.Text
		}
		ui.TextCentered(c, f, fg, tr.X+(tr.W-c.MeasureText(f, text).W)/2, ui.Rect{X: tr.X, Y: tr.Y, W: tr.W, H: tr.H - 1}, text)
	}
	cr := h.closeRect()
	col := t.Muted
	if x.Hovered(h) && cr.Contains(p) {
		c.FillRoundRect(cr, 5, t.Hover)
		col = t.Text
	}
	f := t.SansFont(17, ui.WeightNormal)
	ui.TextCentered(c, f, col, cr.X+(cr.W-c.MeasureText(f, "×").W)/2, cr, "×")
}

func (h *findHead) Event(x *ui.Ctx, e *ui.Event) bool {
	f := h.w.f
	switch e.Kind {
	case ui.MouseMove:
		if h.drag != nil && f.pos != nil {
			f.pos.X = h.start.X + e.Pos.X - h.drag.X
			f.pos.Y = h.start.Y + e.Pos.Y - h.drag.Y
			f.e.relayout()
		}
		x.Invalidate()
		return true
	case ui.MouseLeave:
		x.Invalidate()
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return true
		}
		for i, tr := range h.tabRects(x) {
			if tr.Contains(e.Pos) {
				f.setTab(findTabs[i][0], true)
				return true
			}
		}
		if h.closeRect().Contains(e.Pos) {
			return true
		}
		if f.pos != nil {
			p := e.Pos
			h.drag, h.start = &p, *f.pos
			x.Capture(h)
		}
		return true
	case ui.MouseUp:
		dragged := h.drag != nil
		h.drag = nil
		if !dragged && e.Button == ui.ButtonLeft && h.closeRect().Contains(e.Pos) {
			f.close()
		}
		return true
	case ui.KeyDown:
		ids := []string{"find", "replace", "mark"}
		at := 0
		for i, id := range ids {
			if id == f.tab {
				at = i
			}
		}
		switch e.Key {
		case ui.KeyArrowLeft:
			at = (at + 2) % 3
		case ui.KeyArrowRight:
			at = (at + 1) % 3
		case ui.KeyHome:
			at = 0
		case ui.KeyEnd:
			at = 2
		default:
			return false
		}
		f.setTab(ids[at], false)
		return true
	}
	return false
}

// legendRow is the Search Mode legend: 11 px muted text and the ? toggle.
type legendRow struct {
	ui.Node
	text   string
	button *ui.Button
}

func (l *legendRow) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(11, ui.WeightNormal) }

func (l *legendRow) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(x.Measure(l.font(x), l.text).W) + 4 + 18 + 8, H: 29}
}

func (l *legendRow) Layout(x *ui.Ctx, r ui.Rect) {
	l.Bounds = r
	tw := math.Ceil(x.Measure(l.font(x), l.text).W)
	l.button.Layout(x, ui.Rect{X: r.X + 4 + tw + 4, Y: r.Y + (r.H-18)/2, W: 18, H: 18})
}

func (l *legendRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	ui.TextCentered(c, l.font(x), t.Muted, l.Bounds.X+4, l.Bounds, l.text)
	b := l.button.Bounds
	bg, border, fg := ui.Transparent, t.Border, t.Muted
	if l.button.Selected || x.Hovered(l.button) {
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
	}
	c.FillRoundRect(b, 9, bg)
	c.StrokeRoundRect(b, 9, 1, border)
	f := t.SansFont(11, ui.WeightSemibold)
	ui.TextCentered(c, f, fg, b.X+(b.W-c.MeasureText(f, "?").W)/2, b, "?")
	if x.Focused(l.button) {
		c.StrokeRoundRect(b.Inset(ui.Uniform(-3)), 12, 2, t.Accent)
	}
}

func (l *legendRow) Event(*ui.Ctx, *ui.Event) bool { return false }

// alphaCanvas paints with every colour's alpha scaled (the Find window's
// Transparency).
type alphaCanvas struct {
	ui.Canvas
	a float64
}

func (a *alphaCanvas) col(c ui.Color) ui.Color { return c.WithAlpha(float64(c.A) / 255 * a.a) }
func (a *alphaCanvas) FillRect(r ui.Rect, c ui.Color) {
	a.Canvas.FillRect(r, a.col(c))
}
func (a *alphaCanvas) FillRoundRect(r ui.Rect, rad float64, c ui.Color) {
	a.Canvas.FillRoundRect(r, rad, a.col(c))
}
func (a *alphaCanvas) StrokeRoundRect(r ui.Rect, rad, w float64, c ui.Color) {
	a.Canvas.StrokeRoundRect(r, rad, w, a.col(c))
}
func (a *alphaCanvas) Line(p, q ui.Point, w float64, c ui.Color) {
	a.Canvas.Line(p, q, w, a.col(c))
}
func (a *alphaCanvas) StrokePath(l [][]ui.Point, w float64, c ui.Color) {
	a.Canvas.StrokePath(l, w, a.col(c))
}
func (a *alphaCanvas) FillPath(l [][]ui.Point, c ui.Color) { a.Canvas.FillPath(l, a.col(c)) }
func (a *alphaCanvas) Text(f ui.Font, c ui.Color, x, y float64, s string) {
	a.Canvas.Text(f, a.col(c), x, y, s)
}
