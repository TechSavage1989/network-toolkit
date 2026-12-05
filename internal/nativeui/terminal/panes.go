package terminal

import (
	"encoding/json"
	"math"
	"strconv"

	ui "networktoolkit/internal/nativeui"
)

// Layout is terminalLayout (safeTerminalLayout).
type Layout struct {
	Kind        string  `json:"kind"`
	ColumnRatio float64 `json:"columnRatio"`
	RowRatio    float64 `json:"rowRatio"`
}

var layoutCount = map[string]int{"single": 1, "columns": 2, "rows": 2, "three": 3, "grid": 4}

func (w *Workspace) layout() Layout {
	l := Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5}
	if w.single() {
		return l
	}
	raw := map[string]json.RawMessage{}
	if w.store().Get("terminalLayout", &raw) {
		var k string
		if json.Unmarshal(raw["kind"], &k) == nil && layoutCount[k] > 0 {
			l.Kind = k
		}
		ratio := func(m string, dst *float64) {
			var f float64
			if json.Unmarshal(raw[m], &f) == nil && raw[m] != nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				*dst = math.Max(.2, math.Min(.8, f))
			}
		}
		ratio("columnRatio", &l.ColumnRatio)
		ratio("rowRatio", &l.RowRatio)
	}
	return l
}

func (w *Workspace) setLayout(l Layout) {
	_ = w.store().Set("terminalLayout", l)
	w.paneMax = -1
	if w.paneFocus >= layoutCount[l.Kind] {
		w.paneFocus = 0
	}
	w.normalizePanes()
	w.sync()
}

func (w *Workspace) paneCount() int { return layoutCount[w.layout().Kind] }

// normalizePanes keeps each session in at most one pane, fills empty panes
// with sessions that are not shown and makes the focused pane's session the
// active one.
func (w *Workspace) normalizePanes() {
	n := w.paneCount()
	seen := map[string]bool{}
	for i := range w.panes {
		id := w.panes[i]
		if id != "" && (w.sessions[id] == nil || seen[id] || i >= n) {
			w.panes[i] = ""
			continue
		}
		if id != "" {
			seen[id] = true
		}
	}
	if w.active != "" && !seen[w.active] && w.sessions[w.active] != nil {
		w.panes[w.paneFocus] = w.active
		seen[w.active] = true
	}
	w.active = w.panes[w.paneFocus]
}

// showInPane puts a session in the focused pane, or focuses the pane that
// already shows it (activateTerminal).
func (w *Workspace) showInPane(id string) {
	for i := 0; i < w.paneCount(); i++ {
		if w.panes[i] == id {
			w.paneFocus = i
			w.active = id
			return
		}
	}
	w.panes[w.paneFocus] = id
	w.active = id
}

// stage is #terminalStage with its pane grid.
type stage struct {
	ui.Node
	w      *Workspace
	panes  [4]*pane
	splitC ui.Rect
	splitR ui.Rect
	drag   int // 0 none, 1 column, 2 row
}

func newStage(w *Workspace) *stage {
	s := &stage{w: w}
	for i := range s.panes {
		s.panes[i] = newPane(w, i)
	}
	s.Grow, s.Shrink = 1, true
	return s
}

func (s *stage) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 100} }

func (s *stage) Layout(x *ui.Ctx, r ui.Rect) {
	s.Bounds = r
	w := s.w
	l := w.layout()
	n := layoutCount[l.Kind]
	s.Children = nil
	s.splitC, s.splitR = ui.Rect{}, ui.Rect{}
	colW := math.Round(r.W*l.ColumnRatio - 3)
	rowH := math.Round(r.H*l.RowRatio - 3)
	left := ui.Rect{X: r.X, Y: r.Y, W: colW, H: r.H}
	right := ui.Rect{X: r.X + colW + 6, Y: r.Y, W: r.W - colW - 6, H: r.H}
	top := func(c ui.Rect) ui.Rect { return ui.Rect{X: c.X, Y: c.Y, W: c.W, H: rowH} }
	bottom := func(c ui.Rect) ui.Rect {
		return ui.Rect{X: c.X, Y: c.Y + rowH + 6, W: c.W, H: c.H - rowH - 6}
	}
	var rects []ui.Rect
	switch l.Kind {
	case "columns":
		rects = []ui.Rect{left, right}
		s.splitC = ui.Rect{X: left.Right(), Y: r.Y, W: 6, H: r.H}
	case "rows":
		full := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
		rects = []ui.Rect{top(full), bottom(full)}
		s.splitR = ui.Rect{X: r.X, Y: r.Y + rowH, W: r.W, H: 6}
	case "three":
		rects = []ui.Rect{left, top(right), bottom(right)}
		s.splitC = ui.Rect{X: left.Right(), Y: r.Y, W: 6, H: r.H}
		s.splitR = ui.Rect{X: right.X, Y: r.Y + rowH, W: right.W, H: 6}
	case "grid":
		rects = []ui.Rect{top(left), top(right), bottom(left), bottom(right)}
		s.splitC = ui.Rect{X: left.Right(), Y: r.Y, W: 6, H: r.H}
		s.splitR = ui.Rect{X: r.X, Y: r.Y + rowH, W: r.W, H: 6}
	default:
		rects = []ui.Rect{r}
	}
	if w.paneMax >= 0 && w.paneMax < n {
		rects = []ui.Rect{}
		for i := 0; i < n; i++ {
			if i == w.paneMax {
				rects = append(rects, r)
			} else {
				rects = append(rects, ui.Rect{})
			}
		}
		s.splitC, s.splitR = ui.Rect{}, ui.Rect{}
	}
	head := n > 1 && w.paneMax < 0
	for i, p := range s.panes {
		p.Hidden = i >= n || rects[i].W == 0
		if p.Hidden {
			continue
		}
		p.head.Hidden = !head
		p.compact = n > 1
		p.sync()
		p.Layout(x, rects[i])
		s.Children = append(s.Children, p)
	}
}

func (s *stage) Paint(x *ui.Ctx, c ui.Canvas) {
	bg := DefaultLook(x.Theme.Name).colors().bg
	if cur := s.w.current(); cur != nil {
		bg = cur.view.Background()
	}
	c.FillRect(s.Bounds, bg)
	for _, sp := range []ui.Rect{s.splitC, s.splitR} {
		if sp.W > 0 {
			col := x.Theme.Border
			if s.drag != 0 || x.Hovered(s) && sp.Contains(x.Pointer()) {
				col = x.Theme.Accent
			}
			c.FillRect(sp, col)
		}
	}
	ui.PaintChildren(x, c, &s.Node)
}

func (s *stage) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		if s.drag != 0 {
			l := s.w.layout()
			if s.drag == 1 {
				l.ColumnRatio = math.Max(.2, math.Min(.8, (e.Pos.X-s.Bounds.X)/s.Bounds.W))
			} else {
				l.RowRatio = math.Max(.2, math.Min(.8, (e.Pos.Y-s.Bounds.Y)/s.Bounds.H))
			}
			_ = s.w.store().Set("terminalLayout", l)
			x.Invalidate()
			return true
		}
		switch {
		case s.splitC.Contains(e.Pos):
			s.Cursor = ui.CursorResizeEW
		case s.splitR.Contains(e.Pos):
			s.Cursor = ui.CursorResizeNS
		default:
			s.Cursor = ui.CursorArrow
		}
		x.Invalidate()
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		if s.splitC.Contains(e.Pos) {
			s.drag = 1
		} else if s.splitR.Contains(e.Pos) {
			s.drag = 2
		} else {
			return false
		}
		x.Capture(s)
		return true
	case ui.MouseUp:
		if s.drag != 0 {
			s.drag = 0
			return true
		}
	}
	return false
}

// pane is .terminal-pane: an optional head (number, session picker, status
// dot, maximize and hide) over the console or the pane's welcome card.
type pane struct {
	ui.Node
	w       *Workspace
	index   int
	head    *ui.Box
	pick    *ui.Select
	dot     *ui.Fixed
	max     *ibtn
	hide    *ibtn
	welcome *ui.Box
	wkey    string
	// note is the notice shown for a session another window shows.
	note     *ui.Box
	noteText string
	compact  bool
}

func newPane(w *Workspace, i int) *pane {
	p := &pane{w: w, index: i}
	p.pick = ui.NewSelect(nil, "", func(id string) {
		w.paneFocus = i
		if id == "" {
			w.panes[i] = ""
			w.active = ""
		} else {
			for k := range w.panes {
				if w.panes[k] == id {
					w.panes[k] = ""
				}
			}
			w.panes[i] = id
			w.active = id
		}
		w.sync()
	})
	p.pick.Small = true
	p.pick.Grow, p.pick.Shrink = 1, true
	p.pick.FixedH = 25
	p.dot = &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		state := ""
		if s := w.sessions[w.panes[i]]; s != nil {
			state = s.info.State
		}
		paintDot(c, r.X+3, r.Y+3, stateColor(x.Theme, state))
	}}
	p.dot.FixedW, p.dot.FixedH = 6, 6
	p.max = newIbtn("maximize", "Maximize pane", func() {
		if w.paneMax == i {
			w.paneMax = -1
		} else {
			w.paneMax = i
		}
		w.paneFocus = i
		w.sync()
	})
	p.hide = newIbtn("close", "Hide pane. The session stays connected.", func() {
		w.panes[i] = ""
		w.paneFocus = i
		w.active = ""
		w.sync()
	})
	for _, b := range []*ibtn{p.max, p.hide} {
		b.Side, b.Glyph, b.Plain = 25, 13, true
	}
	num := ui.Text(strconv.Itoa(i+1), 9, ui.WeightHeavy, ui.ToneMuted)
	num.MinW = 15
	p.head = boxed(ui.AxisRow, 5, func(x *ui.Ctx) ui.Style {
		bg := x.Theme.Panel2
		if w.paneFocus == i {
			bg = x.Theme.AccentBg
		}
		return ui.Style{Background: bg, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(2, 6)}
	}, num, p.pick, p.dot, p.max, p.hide)
	p.head.FixedH = 35
	return p
}

func (p *pane) session() *session { return p.w.sessions[p.w.panes[p.index]] }

func (p *pane) sync() {
	w := p.w
	o := []ui.Option{{Value: "", Text: "Choose a session"}}
	for _, id := range w.order {
		s := w.sessions[id]
		name, _ := tabLabels(s.info)
		o = append(o, ui.Option{Value: id, Text: name + " · " + StatusLabel(s.info.State)})
	}
	p.pick.Options, p.pick.Value = o, w.panes[p.index]
	n := w.paneCount()
	p.max.Disabled, p.hide.Disabled = n < 2, n < 2
	if w.paneMax == p.index {
		p.max.Icon, p.max.Tooltip = "restore", "Restore layout"
	} else {
		p.max.Icon, p.max.Tooltip = "maximize", "Maximize pane"
	}
	key := w.welcomeKey() + strconv.FormatBool(p.compact)
	if p.welcome == nil || p.wkey != key {
		p.welcome = w.welcomeCard(p.index, p.compact)
		p.wkey = key
	}
}

func (p *pane) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 100} }

func (p *pane) Layout(x *ui.Ctx, r ui.Rect) {
	p.Bounds = r
	p.Children = nil
	body := r
	if !p.head.Hidden {
		p.head.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 35})
		p.Children = append(p.Children, p.head)
		body.Y += 35
		body.H -= 35
	}
	if msg := p.w.placeholder(p.session()); msg != "" {
		if p.note == nil || p.noteText != msg {
			n := ui.Notice("info", msg, ui.ToneAccent)
			p.note = ui.VBox(0, ui.Spacer(), n, ui.Spacer())
			p.note.Align = ui.AlignStretch
			p.note.StyleFn = func(*ui.Ctx) ui.Style { return ui.Style{Padding: ui.Uniform(18)} }
			p.noteText = msg
		}
		p.note.Layout(x, body)
		p.Children = append(p.Children, p.note)
		return
	}
	if s := p.session(); s != nil {
		in := ui.Insets{Top: 4, Right: 6, Bottom: 4, Left: 6}
		if p.compact {
			in = ui.Insets{Top: 7, Right: 8, Bottom: 7, Left: 8}
		}
		s.view.Layout(x, body.Inset(in))
		p.Children = append(p.Children, s.view)
		return
	}
	p.welcome.Layout(x, body)
	p.Children = append(p.Children, p.welcome)
}

func (p *pane) Paint(x *ui.Ctx, c ui.Canvas) {
	if s := p.session(); s != nil && p.w.placeholder(s) == "" {
		c.FillRect(p.Bounds, s.view.Background())
	}
	ui.PaintChildren(x, c, &p.Node)
	r := p.Bounds
	if p.w.paneFocus == p.index && (p.session() != nil || p.w.paneCount() > 1) {
		c.StrokeRoundRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}, 0, 2, x.Theme.Accent)
	} else if p.w.paneCount() > 1 {
		c.StrokeRoundRect(r, 0, 1, x.Theme.Line)
	}
}

// Event makes a pressed pane the one the toolbar acts on.
func (p *pane) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseDown && p.w.paneFocus != p.index {
		p.w.paneFocus = p.index
		p.w.active = p.w.panes[p.index]
		p.w.sync()
	}
	return false
}
