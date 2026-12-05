package editor

import (
	"math"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// The cascading menu of the editor's Tools button and right-click menu
// (editor-context-menu.js: .nt-editor-context-menu with a root
// .terminal-context-menu and one .nt-editor-submenu per group). It is kept
// self-contained so it can move into nativeui when other pages need it.
//
// Rows are buttons with padding 4px 9px, radius 5, a 16 px icon, gap 9, a
// 12 px label and, where given, a 10.5 px muted description under it (line
// height 1.3, 1 px gap) and a 10 px muted shortcut at the right. A group row
// ends with a 16 px muted › that points left when its submenu opens on the
// left. Hover and keyboard focus: accent background with a 2 px accent ring
// inset; an open group's row keeps the accent background.

// cascadeItem is one row: an action, a separator (nil Action, Divider) or a
// group with a submenu.
type cascadeItem struct {
	Label, Icon, Desc, Shortcut string
	Disabled, Checked, Divider  bool
	Sub                         []cascadeItem
	Action                      func()
}

const (
	cascadePad     = 6.0 // panel padding
	cascadeRowPadX = 9.0
	cascadeRowPadY = 4.0
	cascadeMinRow  = 27.0
	cascadeSubMaxW = 380.0
	cascadeHover   = 160 // ms before hovering another root row changes the submenu
)

// cascadePanel is one .terminal-context-menu.
type cascadePanel struct {
	items  []cascadeItem
	rect   ui.Rect
	rows   []ui.Rect
	descs  [][]string // wrapped descriptions
	active int        // keyboard/hover row, -1 for none
	scroll float64
	left   bool // a submenu that opened to the left of its parent
}

// cascade is the overlay widget: the root panel and, while a group is
// open, its submenu. Its bounds cover both panels; a click that lands
// outside them closes the menu.
type cascade struct {
	ui.Node
	label    string
	root     *cascadePanel
	sub      *cascadePanel
	open     int // root row whose submenu is shown, -1 for none
	inSub    bool
	descRoot bool // the Tools menu shows group descriptions in the root
	rootW    float64
	minW     float64
	close    func()
	pressed  bool
	timer    int // hover timer generation
	// pointer is set while the pointer chose the active row (hover look);
	// otherwise the row shows only while focus is visible (keyboard).
	pointer bool
}

func newCascadePanel(items []cascadeItem) *cascadePanel {
	return &cascadePanel{items: items, active: -1}
}

func cascadeFonts(x *ui.Ctx) (label, desc, key ui.Font) {
	t := x.Theme
	return t.SansFont(12, ui.WeightNormal), t.SansFont(10.5, ui.WeightNormal), t.SansFont(10, ui.WeightNormal)
}

// wrapAtSpaces breaks s into lines no wider than w at spaces (non-breaking
// spaces hold an example together, as in the page).
func wrapAtSpaces(x *ui.Ctx, f ui.Font, s string, w float64) []string {
	var out []string
	line := ""
	for _, word := range strings.Split(s, " ") {
		try := word
		if line != "" {
			try = line + " " + word
		}
		if line == "" || x.Measure(f, try).W <= w {
			line = try
			continue
		}
		out = append(out, line)
		line = word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// natural is a panel's max-content width.
func (p *cascadePanel) natural(x *ui.Ctx, descs bool) float64 {
	lf, df, kf := cascadeFonts(x)
	w := 0.0
	for _, it := range p.items {
		if it.Divider {
			continue
		}
		iw := cascadeRowPadX*2 + 16 + 9 + x.Measure(lf, it.Label).W
		if descs && it.Desc != "" {
			iw = math.Max(iw, cascadeRowPadX*2+16+9+x.Measure(df, it.Desc).W)
		}
		if it.Shortcut != "" {
			iw += 9 + x.Measure(kf, it.Shortcut).W
		}
		if it.Sub != nil {
			iw += 9 + 6
		}
		w = math.Max(w, iw)
	}
	return math.Ceil(w) + 2*cascadePad + 2
}

// layout places the rows of a panel whose rectangle is already set (its
// height is computed here when h is 0).
func (p *cascadePanel) layout(x *ui.Ctx, descs bool) float64 {
	lf, df, kf := cascadeFonts(x)
	inner := p.rect.W - 2*cascadePad - 2
	p.rows = make([]ui.Rect, len(p.items))
	p.descs = make([][]string, len(p.items))
	y := p.rect.Y + 1 + cascadePad - p.scroll
	for i, it := range p.items {
		if it.Divider {
			p.rows[i] = ui.Rect{X: p.rect.X + 1 + cascadePad, Y: y, W: inner, H: 1 + 4}
			y += 5
			continue
		}
		h := cascadeRowPadY*2 + 18
		if descs && it.Desc != "" {
			tw := inner - 2*cascadeRowPadX - 16 - 9
			if it.Shortcut != "" {
				tw -= 9 + x.Measure(kf, it.Shortcut).W
			}
			if it.Sub != nil {
				tw -= 9 + 6
			}
			p.descs[i] = wrapAtSpaces(x, df, it.Desc, math.Floor(tw))
			h += 1 + math.Round(float64(len(p.descs[i]))*10.5*1.3)
		}
		h = math.Max(cascadeMinRow, h)
		_ = lf
		p.rows[i] = ui.Rect{X: p.rect.X + 1 + cascadePad, Y: y, W: inner, H: h}
		y += h
	}
	return y + p.scroll + cascadePad + 1 - p.rect.Y
}

func (p *cascadePanel) usable(i int) bool {
	return i >= 0 && i < len(p.items) && !p.items[i].Divider && !p.items[i].Disabled
}

func (p *cascadePanel) step(d int) {
	n := len(p.items)
	if n == 0 {
		return
	}
	at := p.active
	if at < 0 && d < 0 {
		at = n
	}
	for k := 0; k < n; k++ {
		at = (at + d + n) % n
		if p.usable(at) {
			p.active = at
			return
		}
	}
}

func (p *cascadePanel) first() {
	p.active = -1
	p.step(1)
}

func (p *cascadePanel) at(pt ui.Point) int {
	if !p.rect.Contains(pt) {
		return -1
	}
	for i, r := range p.rows {
		if r.Contains(pt) && !p.items[i].Divider {
			return i
		}
	}
	return -1
}

// keep scrolls the panel so the active row shows.
func (p *cascadePanel) keep() {
	if p.active < 0 || p.active >= len(p.rows) {
		return
	}
	r := p.rows[p.active]
	top, bottom := p.rect.Y+1+cascadePad, p.rect.Bottom()-1-cascadePad
	switch {
	case r.Y < top:
		p.scroll -= top - r.Y
	case r.Bottom() > bottom:
		p.scroll += r.Bottom() - bottom
	}
}

// openCascade shows a cascading menu at (x, y) (its top-left corner), kept
// inside the window. descRoot shows descriptions in the root panel (the
// Tools menu); rootW fixes the root's width (0: its natural width, at
// least 250). onClose runs when the menu closes for any reason.
func openCascade(x *ui.Ctx, at ui.Point, items []cascadeItem, label string, descRoot bool, rootW float64, onClose func()) *cascade {
	m := &cascade{label: label, root: newCascadePanel(items), open: -1, descRoot: descRoot, rootW: rootW}
	m.Focusable = true
	m.Label = label
	var o *ui.Overlay
	o = &ui.Overlay{Widget: m}
	m.close = func() {
		x.UI.CloseOverlay(o)
		if onClose != nil {
			onClose()
		}
	}
	o.Dismiss = m.close
	o.Place = func(x *ui.Ctx, win ui.Rect) ui.Rect {
		w := m.rootW
		if w == 0 {
			w = math.Max(250, m.root.natural(x, m.descRoot))
		}
		w = math.Min(w, win.W-12)
		m.root.rect = ui.Rect{X: at.X, Y: at.Y, W: w}
		h := m.root.layout(x, m.descRoot)
		m.root.rect.H = math.Min(h, win.H-12)
		m.root.rect.X = math.Max(6, math.Min(at.X, win.W-w-6))
		m.root.rect.Y = math.Max(6, math.Min(at.Y, win.H-m.root.rect.H-6))
		m.root.layout(x, m.descRoot)
		m.placeSub(x, win)
		r := m.root.rect
		if m.sub != nil {
			r = r.Union(m.sub.rect)
		}
		return r
	}
	x.UI.Open(o)
	x.UI.SetFocus(m)
	m.root.first()
	return m
}

func (m *cascade) placeSub(x *ui.Ctx, win ui.Rect) {
	if m.sub == nil || m.open < 0 || m.open >= len(m.root.rows) {
		return
	}
	s := m.sub
	w := math.Min(cascadeSubMaxW, math.Max(250, s.natural(x, true)))
	w = math.Min(w, win.W-12)
	parent, from := m.root.rect, m.root.rows[m.open]
	rightRoom, leftRoom := win.W-parent.Right(), parent.X
	s.left = rightRoom < w+5 && leftRoom > rightRoom
	left := parent.Right() - 1
	if s.left {
		left = parent.X - w + 1
	}
	s.rect = ui.Rect{X: left, Y: from.Y - cascadePad, W: w}
	h := s.layout(x, true)
	s.rect.H = math.Min(h, win.H-12)
	s.rect.X = math.Max(6, math.Min(s.rect.X, win.W-w-6))
	s.rect.Y = math.Max(6, math.Min(s.rect.Y, win.H-s.rect.H-6))
	s.layout(x, true)
}

func (m *cascade) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{} }
func (m *cascade) Layout(x *ui.Ctx, r ui.Rect) {
	m.Bounds = r
	m.root.layout(x, m.descRoot)
	if m.sub != nil {
		m.sub.layout(x, true)
	}
}

// showSub opens the submenu of root row i (focus: its first row active).
func (m *cascade) showSub(x *ui.Ctx, i int, focus bool) {
	m.timer++
	if i != m.open {
		m.open = i
		m.sub = newCascadePanel(m.root.items[i].Sub)
		m.relayout(x)
	}
	if focus {
		m.inSub = true
		m.sub.first()
	}
	x.Invalidate()
}

func (m *cascade) hideSub(x *ui.Ctx) {
	m.timer++
	if m.sub == nil {
		return
	}
	m.sub, m.open, m.inSub = nil, -1, false
	m.relayout(x)
}

// relayout places the panels again (the overlay's rectangle changes with
// the submenu).
func (m *cascade) relayout(x *ui.Ctx) {
	if x.UI != nil {
		x.UI.Layout()
	}
	x.Invalidate()
}

func (m *cascade) choose(x *ui.Ctx, p *cascadePanel, i int) {
	if !p.usable(i) {
		return
	}
	it := p.items[i]
	if it.Sub != nil {
		m.root.active = i
		m.showSub(x, i, true)
		return
	}
	m.close()
	if it.Action != nil {
		it.Action()
	}
}

func (m *cascade) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		m.pointer = true
		if m.sub != nil {
			if i := m.sub.at(e.Pos); i >= 0 || m.sub.rect.Contains(e.Pos) {
				m.timer++
				m.inSub = true
				if m.sub.usable(i) {
					m.sub.active = i
				}
				return true
			}
		}
		i := m.root.at(e.Pos)
		if i < 0 {
			m.pointer = false // :hover ends outside the rows
			return true
		}
		m.inSub = false
		if m.root.usable(i) {
			m.root.active = i
		}
		if i == m.open {
			m.timer++
			return true
		}
		it := m.root.items[i]
		update := func() {
			if it.Sub != nil && !it.Disabled {
				m.showSub(x, i, false)
			} else {
				m.hideSub(x)
			}
		}
		if m.sub == nil {
			update()
			return true
		}
		// Give the pointer time to cross into a submenu whose top moved up.
		m.timer++
		gen := m.timer
		if x.Host != nil {
			x.Host.After(cascadeHover*1e6, func() {
				if m.timer == gen {
					update()
				}
			})
		}
		return true
	case ui.MouseDown:
		m.pressed = true
		return true
	case ui.MouseUp:
		if !m.pressed {
			return true
		}
		m.pressed = false
		if m.sub != nil {
			if i := m.sub.at(e.Pos); i >= 0 {
				m.choose(x, m.sub, i)
				return true
			}
			if m.sub.rect.Contains(e.Pos) {
				return true
			}
		}
		if i := m.root.at(e.Pos); i >= 0 {
			m.choose(x, m.root, i)
			return true
		}
		if !m.root.rect.Contains(e.Pos) {
			m.close()
		}
		return true
	case ui.MouseWheel:
		p := m.root
		if m.sub != nil && m.sub.rect.Contains(e.Pos) {
			p = m.sub
		}
		h := p.layout(x, p == m.sub || m.descRoot)
		p.scroll = math.Max(0, math.Min(h-p.rect.H, p.scroll-e.Wheel*wheelPixels))
		if p == m.root && m.sub != nil {
			m.hideSub(x)
		}
		return true
	case ui.KeyDown:
		return m.key(x, e)
	}
	return false
}

func (m *cascade) key(x *ui.Ctx, e *ui.Event) bool {
	m.timer++
	m.pointer = false
	p := m.root
	if m.inSub && m.sub != nil {
		p = m.sub
	}
	switch e.Key {
	case ui.KeyEscape:
		if m.sub != nil {
			m.hideSub(x)
			return true
		}
		m.close()
	case ui.KeyTab:
		m.close()
	case ui.KeyArrowLeft:
		if m.inSub {
			m.hideSub(x)
		}
	case ui.KeyArrowRight:
		if !m.inSub && m.root.usable(m.root.active) && m.root.items[m.root.active].Sub != nil {
			m.showSub(x, m.root.active, true)
		}
	case ui.KeyArrowDown, ui.KeyArrowUp, ui.KeyHome, ui.KeyEnd:
		switch e.Key {
		case ui.KeyArrowDown:
			p.step(1)
		case ui.KeyArrowUp:
			p.step(-1)
		case ui.KeyHome:
			p.first()
		case ui.KeyEnd:
			p.active = len(p.items)
			p.step(-1)
		}
		p.keep()
		if p == m.root && m.sub != nil && m.root.active != m.open {
			m.hideSub(x)
		}
	case ui.KeyEnter, ui.KeySpace:
		m.choose(x, p, p.active)
	default:
		return false
	}
	x.Invalidate()
	return true
}

func (m *cascade) Paint(x *ui.Ctx, c ui.Canvas) {
	m.paintPanel(x, c, m.root, m.descRoot, true)
	if m.sub != nil {
		m.paintPanel(x, c, m.sub, true, false)
	}
}

func (m *cascade) paintPanel(x *ui.Ctx, c ui.Canvas, p *cascadePanel, descs, root bool) {
	t := x.Theme
	r := p.rect
	// box-shadow: 0 14px 40px #0005, approximated by soft layers.
	for i, a := range []float64{0.06, 0.05, 0.04, 0.03} {
		g := float64(4 + 6*i)
		c.FillRoundRect(ui.Rect{X: r.X - g/2, Y: r.Y + 14 - g/2, W: r.W + g, H: r.H + g}, 9+g/2, ui.Hex("#000000").WithAlpha(a*1.6))
	}
	c.FillRoundRect(r, 9, t.Panel)
	c.StrokeRoundRect(r, 9, 1, t.Border)
	c.PushClip(r.Inset(ui.Uniform(1)))
	defer c.PopClip()
	lf, df, kf := cascadeFonts(x)
	focusPanel := p == m.root && !m.inSub || p == m.sub && m.inSub
	for i, row := range p.rows {
		it := p.items[i]
		if row.Bottom() < r.Y || row.Y > r.Bottom() {
			continue
		}
		if it.Divider {
			c.FillRect(ui.Rect{X: row.X + 3, Y: row.Y + 2, W: row.W - 6, H: 1}, t.Border)
			continue
		}
		fg, muted := t.Text, t.Muted
		if it.Disabled {
			fg, muted = fg.WithAlpha(0.45), muted.WithAlpha(0.45)
		}
		hot := focusPanel && i == p.active && !it.Disabled && (m.pointer || x.FocusVisible(m))
		if hot || root && i == m.open {
			c.FillRoundRect(row, 5, t.AccentBg)
		}
		if hot {
			c.StrokeRoundRect(row.Inset(ui.Uniform(1)), 4, 2, t.Accent)
		}
		px := row.X + cascadeRowPadX
		top := row.Y + cascadeRowPadY
		single := len(p.descs[i]) == 0
		iconY := top + 1
		if single {
			iconY = row.Y + (row.H-16)/2
		}
		if it.Checked {
			c.Text(lf, t.Accent, px+3, iconY, "✓")
		} else if it.Icon != "" {
			ui.Icon(c, it.Icon, ui.Rect{X: px, Y: iconY, W: 16, H: 16}, fg)
		}
		tx := px + 16 + 9
		right := row.Right() - cascadeRowPadX
		if it.Sub != nil {
			arrow := "›"
			if root && i == m.open && m.sub != nil && m.sub.left {
				arrow = "‹"
			}
			af := t.SansFont(16, ui.WeightNormal)
			aw := c.MeasureText(af, arrow).W
			ay := top - 1
			if single {
				ay = row.Y + (row.H-16)/2 - 2
			}
			c.Text(af, muted, right-aw, ay, arrow)
			right -= aw + 9
		}
		if it.Shortcut != "" {
			kw := c.MeasureText(kf, it.Shortcut).W
			ky := top + 2
			if single {
				ky = row.Y + (row.H-15)/2
			}
			c.Text(kf, muted, right-kw, ky, it.Shortcut)
			right -= kw + 9
		}
		if single {
			c.Text(lf, fg, tx, row.Y+(row.H-18)/2, fitText(c, lf, it.Label, right-tx))
			continue
		}
		c.Text(lf, fg, tx, top, fitText(c, lf, it.Label, right-tx))
		dy := top + 18 + 1
		for _, line := range p.descs[i] {
			c.Text(df, muted, tx, dy, line)
			dy += 10.5 * 1.3
		}
	}
}

// fitText cuts s with an ellipsis to fit w.
func fitText(c ui.Canvas, f ui.Font, s string, w float64) string {
	if c.MeasureText(f, s).W <= w {
		return s
	}
	r := []rune(s)
	for n := len(r) - 1; n > 0; n-- {
		if t := string(r[:n]) + "…"; c.MeasureText(f, t).W <= w {
			return t
		}
	}
	return ""
}
