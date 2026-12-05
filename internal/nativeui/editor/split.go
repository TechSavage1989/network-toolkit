package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// Split view (openSplit in file-editor.js, the disk workspace of
// editor-disk-compare.js with is-split-view): two panes side by side, each
// with its own tabs, text and a state line, the documents split between
// them (editor-tab-groups.js: presentation only; new documents join the
// left view). The Find window, the Document Map, the text tools and the
// status bar follow the active pane.

// pane is one .nt-compare-pane.
type pane struct {
	side  int
	tabs  *ui.TabStrip
	view  *View
	blank *ui.Box   // the pane without a document
	state *ui.Label // .nt-compare-document-state
	col   *paneBox
	sel   *Document
}

// paneBox is the pane's column; the active pane's tab row has a 2 px accent
// line at its bottom (box-shadow: inset 0 -2px var(--accent)).
type paneBox struct {
	ui.Box
	e *Editor
	p *pane
}

func (b *paneBox) Paint(x *ui.Ctx, c ui.Canvas) {
	b.Box.Paint(x, c)
	if b.e.split && b.e.side == b.p.side {
		r := b.p.tabs.Bounds
		c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 2, W: r.W, H: 2}, x.Theme.Accent)
	}
}

// splitGrid is .nt-compare-grid of the split view: two panes and the 6 px
// divider between them, with a 1 px border above.
type splitGrid struct {
	ui.Node
	e     *Editor
	ratio float64 // the left pane's share of the panes' width
	div   *paneDivider
}

func (g *splitGrid) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return avail }
func (g *splitGrid) Event(*ui.Ctx, *ui.Event) bool            { return false }

func (g *splitGrid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	in := ui.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: r.H - 1}
	if c := g.e.cmp; c != nil && !c.cmap.Hidden {
		c.cmap.Layout(x, ui.Rect{X: in.Right() - cmpMapWidth, Y: in.Y, W: cmpMapWidth, H: in.H})
		in.W -= cmpMapWidth
	}
	avail := math.Max(0, in.W-6)
	lw := math.Round(avail * g.ratio)
	l, rt := g.e.panes[0].col, g.e.panes[1].col
	l.Layout(x, ui.Rect{X: in.X, Y: in.Y, W: lw, H: in.H})
	g.div.Layout(x, ui.Rect{X: in.X + lw, Y: in.Y, W: 6, H: in.H})
	rt.Layout(x, ui.Rect{X: in.X + lw + 6, Y: in.Y, W: avail - lw, H: in.H})
}

func (g *splitGrid) Paint(x *ui.Ctx, c ui.Canvas) {
	if g.e.cmp != nil {
		g.e.cmp.tick()
	}
	c.FillRect(ui.Rect{X: g.Bounds.X, Y: g.Bounds.Y, W: g.Bounds.W, H: 1}, x.Theme.Border)
	c.PushClip(g.Bounds)
	ui.PaintChildren(x, c, &g.Node)
	c.PopClip()
}

// paneDivider is .nt-editor-pane-resize between the panes (border colour).
type paneDivider struct {
	ui.Node
	g *splitGrid
}

func (d *paneDivider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 6} }
func (d *paneDivider) Layout(_ *ui.Ctx, r ui.Rect)      { d.Bounds = r }
func (d *paneDivider) Paint(x *ui.Ctx, c ui.Canvas) {
	col := x.Theme.Border
	if x.Hovered(d) || x.Pressed(d) || x.FocusVisible(d) {
		col = x.Theme.Accent
	}
	c.FillRect(d.Bounds, col)
}

func (d *paneDivider) set(x *ui.Ctx, ratio float64) {
	d.g.ratio = math.Max(0.15, math.Min(0.85, ratio))
	d.g.e.relayout()
}

func (d *paneDivider) Event(x *ui.Ctx, e *ui.Event) bool {
	g := d.g
	w := g.Bounds.W - 6
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		if e.Clicks == 2 {
			d.set(x, 0.5)
		}
		return true
	case ui.MouseMove:
		if x.Pressed(d) && w > 0 {
			d.set(x, (e.Pos.X-g.Bounds.X-3)/w)
			return true
		}
	case ui.MouseUp:
		return true
	case ui.KeyDown:
		step := 16.0
		if e.Shift() {
			step = 64
		}
		switch e.Key {
		case ui.KeyArrowLeft:
			d.set(x, g.ratio-step/math.Max(1, w))
		case ui.KeyArrowRight:
			d.set(x, g.ratio+step/math.Max(1, w))
		case ui.KeyEnter, ui.KeyHome:
			d.set(x, 0.5)
		default:
			return false
		}
		return true
	}
	return false
}

// initPanes makes the right pane; the left one is the single view's.
func (e *Editor) initPanes() {
	e.groups = map[*Document]int{}
	left := &pane{side: 0, tabs: e.tabs, view: e.view}
	right := &pane{side: 1, view: NewView()}
	right.tabs = e.newTabsFor(1)
	right.tabs.NoNew = true
	e.hookView(right.view)
	e.panes = [2]*pane{left, right}
	for _, p := range e.panes {
		p.state = &ui.Label{Size: 10, Tone: ui.ToneMuted, Wrap: true}
		p.state.Shrink = true
		state := &ui.Box{Node: ui.Node{Children: []ui.Widget{p.state}}, Axis: ui.AxisRow}
		state.StyleFn = func(*ui.Ctx) ui.Style { return ui.Style{Padding: ui.Sym(4, 7)} }
		p.blank = &ui.Box{Node: ui.Node{Grow: 1, Shrink: true}}
		p.blank.StyleFn = func(x *ui.Ctx) ui.Style { return ui.Style{Background: e.colors(x.Theme).bg} }
		p.col = &paneBox{e: e, p: p}
		p.col.Axis, p.col.Align = ui.AxisColumn, ui.AlignStretch
		p.col.Children = []ui.Widget{p.tabs, p.view, p.blank, state}
	}
	e.grid = &splitGrid{e: e, ratio: 0.5}
	e.grid.div = &paneDivider{g: e.grid}
	e.grid.div.Focusable, e.grid.div.Cursor, e.grid.div.Label = true, ui.CursorResizeEW, "Resize document panes"
	e.grid.Grow, e.grid.Shrink = 1, true
}

// hookView gives a pane's view the editor's callbacks.
func (e *Editor) hookView(v *View) {
	v.Message = e.setMessage
	v.Changed = e.refresh
	v.ContextMenu = e.openContextMenu
	v.Marks = e.find.marksIn
	v.Current = e.find.current
	v.Bookmarked = e.find.bookmarked
	v.Zoom = func(step int) { e.setFontSize(int(v.FontSize) + step) }
	v.Syntax = e.syntaxSpans
	v.Colors = e.colors
	v.Pressed = func() { e.focusPane(v) }
	v.Decorate = func(d *Document, n int64) *lineDeco {
		c := e.cmp
		if c == nil {
			return nil
		}
		for side, p := range e.panes {
			if p != nil && p.view == v && p.sel == d {
				return c.decorate(side, n)
			}
		}
		return nil
	}
}

// views is every pane's view (settings apply to both).
func (e *Editor) views() []*View {
	if e.panes[1] == nil {
		return []*View{e.view}
	}
	return []*View{e.panes[0].view, e.panes[1].view}
}

// sideOf is the view a document belongs to (0 left, 1 right).
func (e *Editor) sideOf(d *Document) int {
	if !e.split {
		return 0
	}
	return e.groups[d]
}

// docsOf lists the documents of one view, in tab order.
func (e *Editor) docsOf(side int) []*Document {
	if !e.split {
		if side == 0 {
			return e.docs
		}
		return nil
	}
	var out []*Document
	for _, d := range e.docs {
		if e.groups[d] == side {
			out = append(out, d)
		}
	}
	return out
}

// focusPane makes the pane of view v the active one (a press in its text).
func (e *Editor) focusPane(v *View) {
	if !e.split || v == e.view {
		return
	}
	for _, p := range e.panes {
		if p.view == v && p.sel != nil {
			e.activate(p.sel)
		}
	}
}

// reconcile keeps each view's selection one of its own documents.
func (e *Editor) reconcile() {
	for _, p := range e.panes {
		if p == nil {
			continue
		}
		list := e.docsOf(p.side)
		ok := false
		for _, d := range list {
			if d == p.sel {
				ok = true
			}
		}
		if !ok {
			p.sel = nil
			if len(list) > 0 {
				p.sel = list[0]
			}
		}
	}
}

// toggleSplit is the toolbar's Split button.
func (e *Editor) toggleSplit() {
	if e.cmp != nil {
		e.closeCompare()
	}
	if e.split {
		e.single()
		return
	}
	e.split = true
	for _, d := range e.docs {
		e.groups[d] = 0
	}
	e.panes[0].sel = e.active
	// The first time: another document moves to the right view.
	for _, d := range e.docs {
		if d != e.active {
			e.groups[d] = 1
			e.panes[1].sel = d
			break
		}
	}
	e.placeBody()
	e.refresh()
	e.relayout()
}

// single goes back to one view with every document; the active one stays.
func (e *Editor) single() {
	active := e.active
	e.split = false
	for d := range e.groups {
		e.groups[d] = 0
	}
	e.side = 0
	e.view = e.panes[0].view
	e.panes[0].sel, e.panes[1].sel = nil, nil
	e.active = nil
	e.placeBody()
	if active != nil {
		e.activate(active)
	}
	e.refresh()
	e.relayout()
}

// moveToView moves d to the other view (the tab menu's Move to other view).
func (e *Editor) moveToView(d *Document, side int) {
	if !e.split {
		e.toggleSplit()
	}
	e.groups[d] = side
	e.panes[side].sel = d
	e.reconcile()
	e.active = nil
	e.activate(d)
}

// placeBody lays the workspace out for one view or two.
func (e *Editor) placeBody() {
	p0 := e.panes[0]
	if e.split {
		p0.col.Children[0], p0.col.Children[1] = e.tabs, e.panes[0].view
		e.grid.Children = []ui.Widget{p0.col, e.grid.div, e.panes[1].col}
		e.body.Children = []ui.Widget{e.grid, e.empty}
		if c := e.cmp; c != nil {
			e.grid.Children = append(e.grid.Children, c.cmap)
			e.body.Children = []ui.Widget{c.tools, c.sumRow, e.grid, e.empty}
			if c.only {
				if c.preview == nil {
					c.preview = newCmpPreview(c)
				}
				e.body.Children = []ui.Widget{c.tools, c.sumRow, c.preview, e.empty}
			}
		}
	} else {
		e.body.Children = []ui.Widget{e.tabs, e.panes[0].view, e.empty}
	}
	if b := e.buttons["split"]; b != nil {
		b.Selected = e.split && e.cmp == nil
	}
	if b := e.buttons["compare"]; b != nil {
		b.Selected = e.cmp != nil
	}
	if e.docMap != nil && e.sidebar != nil {
		e.placeWorkspace()
	}
}

// refreshPanes updates both panes' documents and state lines.
func (e *Editor) refreshPanes() {
	if !e.split {
		e.panes[0].sel = e.active
		e.panes[0].view.Doc = e.active
		return
	}
	e.reconcile()
	for _, p := range e.panes {
		p.view.Doc = p.sel
		p.view.Hidden = p.sel == nil
		p.blank.Hidden = p.sel != nil
		p.tabs.Hidden = false
		if d := p.sel; d != nil {
			s := " · Saved"
			if d.Dirty() {
				s = " · Unsaved"
			}
			p.state.Text = d.Source + " · " + d.Path + s
		} else {
			p.state.Text = "Open or create a second document."
		}
	}
	if e.cmp != nil {
		e.cmp.refresh()
	}
}
