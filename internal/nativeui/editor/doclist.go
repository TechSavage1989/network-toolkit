package editor

import (
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// docList is the Document List (editor-document-list.js): the open
// documents in tab order, an unsaved marker, the name and the extension in a
// column of its own, the active one highlighted. A click or Enter activates
// a tab, Up and Down move through the rows, and the right-click menu (or
// Shift+F10) is the tab strip's own menu.
type docList struct {
	ui.Box
	e      *Editor
	head   *docHead
	rows   *ui.Box
	scroll *ui.Scroll
	empty  *ui.Box
	focus_ string // the uid of the row that takes the keyboard
	sig    string
}

func newDocList(e *Editor) *docList {
	l := &docList{e: e}
	l.Axis, l.Align = ui.AxisColumn, ui.AlignStretch
	l.Grow, l.Shrink = 1, true
	l.head = &docHead{}
	l.rows = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(3, 0)}}
	l.scroll = ui.NewScroll(l.rows)
	l.scroll.Grow, l.scroll.Shrink = 1, true
	msg := ui.Text("No documents are open.", 12, ui.WeightNormal, ui.ToneMuted)
	l.empty = &ui.Box{Node: ui.Node{Children: []ui.Widget{msg}}, Style: ui.Style{Padding: ui.Sym(8, 10)}}
	l.Children = []ui.Widget{l.head, l.scroll, l.empty}
	return l
}

// splitName is splitName: "router.cfg" is router and cfg; a leading dot is
// part of the name.
func splitName(name string) (base, ext string) {
	if name == "" {
		name = "Untitled"
	}
	at := strings.LastIndexByte(name, '.')
	if at > 0 && at < len(name)-1 {
		return name[:at], name[at+1:]
	}
	return name, ""
}

// render rebuilds the rows when the documents changed.
func (l *docList) render() {
	e := l.e
	var b strings.Builder
	for _, d := range e.docs {
		b.WriteString(d.UID + "|" + d.Name() + "|" + d.Path)
		if d.Dirty() {
			b.WriteString("|d")
		}
		if d.Busy() {
			b.WriteString("|s")
		}
		if d == e.active {
			b.WriteString("|a")
		}
		b.WriteByte(';')
	}
	if b.String() == l.sig {
		return
	}
	l.sig = b.String()
	found := false
	for _, d := range e.docs {
		found = found || d.UID == l.focus_
	}
	if !found {
		l.focus_ = ""
		if e.active != nil {
			l.focus_ = e.active.UID
		} else if len(e.docs) > 0 {
			l.focus_ = e.docs[0].UID
		}
	}
	rows := make([]ui.Widget, 0, len(e.docs))
	for _, d := range e.docs {
		r := &docRow{l: l, d: d}
		r.Focusable, r.Cursor = true, ui.CursorHand
		base, _ := splitName(d.Name())
		r.Label = d.Name()
		if d.Dirty() {
			r.Label += ", unsaved changes"
		}
		r.Tooltip = d.Path
		if r.Tooltip == "" {
			r.Tooltip = base
		}
		rows = append(rows, r)
	}
	l.rows.Children = rows
	l.empty.Hidden = len(rows) > 0
	l.e.relayout()
	if r := l.row(activeUID(e)); r != nil && l.e.x != nil {
		l.reveal(l.e.x, r)
	}
}

func activeUID(e *Editor) string {
	if e.active != nil {
		return e.active.UID
	}
	return ""
}

func (l *docList) row(uid string) *docRow {
	for _, w := range l.rows.Children {
		if r := w.(*docRow); r.d.UID == uid {
			return r
		}
	}
	return nil
}

// reveal scrolls the list (never the page) so a row is in view.
func (l *docList) reveal(x *ui.Ctx, r *docRow) {
	if r.Bounds.H > 0 {
		l.scroll.ScrollTo(x, r.Bounds.Y, r.Bounds.Bottom())
	}
}

// focus gives the keyboard to the remembered row, else the active one.
func (l *docList) focus() {
	l.render()
	r := l.row(l.focus_)
	if r == nil {
		r = l.row(activeUID(l.e))
	}
	if r != nil {
		l.e.focusIn(r)
	}
}

func (l *docList) choose(r *docRow) {
	l.focus_ = r.d.UID
	l.e.activate(r.d)
	l.render()
}

func (l *docList) key(x *ui.Ctx, r *docRow, e *ui.Event) bool {
	rows := l.rows.Children
	at := 0
	for i, w := range rows {
		if w == r {
			at = i
		}
	}
	var to int
	switch {
	case e.Key == ui.KeyF10 && e.Shift():
		l.focus_ = r.d.UID
		l.e.openTabMenu(x, r.d, ui.Point{X: r.Bounds.X + 12, Y: r.Bounds.Bottom()})
		return true
	case e.Key == ui.KeyArrowDown:
		to = min(at+1, len(rows)-1)
	case e.Key == ui.KeyArrowUp:
		to = max(at-1, 0)
	case e.Key == ui.KeyHome:
		to = 0
	case e.Key == ui.KeyEnd:
		to = len(rows) - 1
	case e.Key == ui.KeyEnter || e.Key == ui.KeySpace:
		l.choose(r)
		return true
	case e.Key == ui.KeyEscape:
		l.e.focusIn(l.e.view)
		return true
	default:
		return false
	}
	next := rows[to].(*docRow)
	l.focus_ = next.d.UID
	x.Focus(next)
	l.reveal(x, next)
	return true
}

// docHead is .nt-editor-documents-head: NAME and EXT. over the columns.
type docHead struct{ ui.Node }

func (h *docHead) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{H: 28} }
func (h *docHead) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }
func (h *docHead) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, t.Line)
	f := t.SansFont(10, ui.WeightBold)
	y := r.Y + 7 + (15-ui.LineHeight(f))/2
	spaced(c, f, t.Muted, r.X+26, y, "NAME", 0.4)
	spaced(c, f, t.Muted, r.Right()-10-42, y, "EXT.", 0.4)
}

// spaced draws text with letter spacing.
func spaced(c ui.Canvas, f ui.Font, col ui.Color, x, y float64, s string, gap float64) {
	for _, r := range s {
		ch := string(r)
		c.Text(f, col, x, y, ch)
		x += c.MeasureText(f, ch).W + gap
	}
}

// docRow is .nt-editor-documents-row: 26 px, a 2 px edge, the marker, the
// name and the extension.
type docRow struct {
	ui.Node
	l *docList
	d *Document
}

func (r *docRow) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{H: 26} }
func (r *docRow) Layout(_ *ui.Ctx, b ui.Rect)      { r.Bounds = b }
func (r *docRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	d := r.d
	active := d == r.l.e.active
	switch {
	case active:
		c.FillRect(b, t.AccentBg)
		c.FillRect(ui.Rect{X: b.X, Y: b.Y, W: 2, H: b.H}, t.Accent)
	case x.Hovered(r):
		c.FillRect(b, t.Hover)
	}
	base, ext := splitName(d.Name())
	f := t.SansFont(12, ui.WeightNormal)
	ef := f
	if active {
		f = t.SansFont(12, ui.WeightSemibold)
	}
	extW := 42.0
	for _, w := range r.l.rows.Children {
		_, e := splitName(w.(*docRow).d.Name())
		extW = max(extW, c.MeasureText(ef, e).W)
	}
	extX := b.Right() - 10 - extW
	mark := ""
	switch {
	case d.Busy() && d.Dirty():
		mark = "◌"
	case d.Dirty():
		mark = "●"
	}
	if mark != "" {
		mf := t.SansFont(9, ui.WeightNormal)
		mw := c.MeasureText(mf, mark).W
		ui.TextCentered(c, mf, t.Accent, b.X+8+(12-mw)/2, b, mark)
	}
	nameW := extX - 6 - (b.X + 26)
	ui.TextCentered(c, f, t.Text, b.X+26, b, ui.TextFits(c, f, base, nameW))
	ui.TextCentered(c, ef, t.Muted, extX, b, ext)
	if x.FocusVisible(r) {
		c.StrokeRoundRect(ui.Rect{X: b.X + 1, Y: b.Y + 1, W: b.W - 2, H: b.H - 2}, 0, 2, t.Accent)
	}
}

func (r *docRow) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		if e.Button == ui.ButtonRight {
			r.l.focus_ = r.d.UID
			r.l.e.openTabMenu(x, r.d, e.Pos)
			return true
		}
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && r.Bounds.Contains(e.Pos) {
			r.l.choose(r)
		}
		return true
	case ui.KeyDown:
		return r.l.key(x, r, e)
	case ui.FocusIn:
		r.l.focus_ = r.d.UID
	}
	return false
}

func (h *docHead) Event(*ui.Ctx, *ui.Event) bool { return false }
