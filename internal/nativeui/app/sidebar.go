package app

import (
	"math"
	"strconv"

	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// The navigation sidebar of web/index.html with app-navigation.js and
// app-chrome.css: 218 px wide (196 px up to 1200 px), collapsed to a 64 px
// icon rail by its button or a double click on its edge (saved as
// navigationCollapsed), and a drawer over the page in a window 1100 px wide
// or narrower, opened from the page heading's Show navigation button.

const (
	sideFull, sideMid, sideRail = 218, 196, 64
	narrowWidth, midWidth       = 1100, 1200
	// footHiddenHeight hides the footer (@media(max-height:600px)).
	footHiddenHeight = 600
)

// sidebarState is the Shell's navigation.
type sidebarState struct {
	side      *nativeui.Box
	navScroll *nativeui.Scroll
	brand     *brandHead
	labels    []*nativeui.Label
	divider   *navDivider
	backdrop  *drawerBackdrop
	// navSlot is #appNavigationSlot: Show navigation and Search, shown in
	// the heading (or the footer) of a narrow window.
	navSlot   *nativeui.Box
	menuBtn   *nativeui.IconButton
	footBox   *nativeui.Box
	engineDot *nativeui.Fixed
	engineTxt *nativeui.Label
	engineSub *nativeui.Label
	running   *nativeui.Label
	utility   *nativeui.Box
	hostname  string
	badges    map[string]string
	online    int // 0 connecting, 1 connected, 2 disconnected
	collapsed bool
	narrow    bool
	drawer    bool
	shortWin  bool
	// placedRail is the collapse placeChrome last applied.
	placedRail bool
}

func (s *Shell) rail() bool { return s.collapsed && !s.narrow }

// SetNavBadge shows text beside a navigation entry ("" removes it), as the
// Reports entry's count.
func (s *Shell) SetNavBadge(id, text string) {
	if s.badges == nil {
		s.badges = map[string]string{}
	}
	s.badges[id] = text
}

// SetHostname shows the computer's name under the brand (#hostTop).
func (s *Shell) SetHostname(name string) { s.hostname = name }

// NavigationCollapsed reports the icon rail.
func (s *Shell) NavigationCollapsed() bool { return s.collapsed }

// SetNavigationCollapsed shows the icon rail or the full sidebar and saves
// the choice (navigationCollapsed), as the page's toggle does.
func (s *Shell) SetNavigationCollapsed(collapsed bool) {
	s.collapsed = collapsed
	if s.Engine != nil {
		st := appstate.Of(s.Engine, s.Post).State
		if st.Loaded() {
			if collapsed {
				_ = st.Set("navigationCollapsed", true)
			} else {
				_ = st.Set("navigationCollapsed", false)
			}
		}
	}
	s.placeChrome()
}

// toggleNavigation is #mobileMenu: the rail in a wide window, the drawer in
// a narrow one.
func (s *Shell) toggleNavigation() {
	if s.narrow {
		s.drawer = !s.drawer
		s.placeChrome()
		return
	}
	s.SetNavigationCollapsed(!s.collapsed)
}

// NavSlot is the narrow window's navigation slot (Show navigation and
// Search) for a page that draws its own heading row (Pages with
// OwnHeading put it first in that row, as the Terminal's command bar
// does). It is hidden in a wide window.
func (s *Shell) NavSlot() nativeui.Widget {
	if s.navSlot == nil {
		return nil
	}
	return s.navSlot
}

func (s *Shell) buildSidebar() {
	s.badges = map[string]string{}
	s.brand = &brandHead{s: s}
	s.brand.toggle = nativeui.NewIconButton("", "Collapse navigation", s.toggleNavigation)
	s.brand.toggle.Size, s.brand.toggle.Radius = 26, 6
	s.brand.close = nativeui.NewIconButton("", "Hide navigation", func() { s.drawer = false; s.placeChrome() })
	s.brand.close.Size, s.brand.close.Radius, s.brand.close.Plain = 26, 6, true
	s.brand.close.Path = "M15 5l-7 7 7 7"
	s.brand.Children = []nativeui.Widget{s.brand.toggle, s.brand.close}

	nav := &nativeui.Box{Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch, Style: nativeui.Style{Padding: nativeui.Insets{Right: 10, Bottom: 14, Left: 10}}}
	for _, g := range Navigation {
		label := &nativeui.Label{Text: g.Label, Size: 9, Weight: nativeui.WeightBold, Tone: nativeui.ToneFaint, Upper: true, Spacing: 1.3}
		s.labels = append(s.labels, label)
		nav.Children = append(nav.Children, &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{label}, FixedH: 38}, Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Insets{Top: 18, Right: 11, Bottom: 7, Left: 11}}})
		for _, it := range g.Items {
			b := &navButton{item: it, shell: s}
			b.Focusable, b.Cursor, b.Label = true, nativeui.CursorHand, it.Name
			s.navBtns[it.ID] = b
			nav.Children = append(nav.Children, b)
		}
		// The group's last entry keeps its 2 px margin below.
		nav.Children = append(nav.Children, &nativeui.Fixed{Node: nativeui.Node{FixedH: 2, FixedW: 1}})
	}
	s.nav = nav
	s.navScroll = nativeui.NewScroll(nav)
	s.navScroll.HoverBar = true

	// .sidebar-foot: engine state, its line below, then the utilities.
	s.engineDot = &nativeui.Fixed{Node: nativeui.Node{FixedW: 6, FixedH: 6}, PaintFn: func(x *nativeui.Ctx, c nativeui.Canvas, r nativeui.Rect) {
		col := x.Theme.Warn
		if s.online == 1 {
			col = x.Theme.Good
		}
		c.FillRoundRect(r, r.W/2, col)
	}}
	s.engineTxt = nativeui.Text("Connecting to app", 11, nativeui.WeightNormal, nativeui.ToneText)
	s.engineSub = nativeui.Text("Desktop edition · v"+s.Version, 10, nativeui.WeightNormal, nativeui.ToneFaint)
	s.running = nativeui.Text("", 10, nativeui.WeightNormal, nativeui.ToneMuted)
	s.running.Hidden = true
	call := func(fn *func()) func() {
		return func() {
			if *fn != nil {
				(*fn)()
			}
		}
	}
	search := nativeui.NewButton("Search", "", nativeui.BtnGhost, call(&s.OnSearch))
	search.Small, search.FontSize = true, 12
	search.Tooltip = "Search tools and commands (Ctrl+Shift+P)"
	theme := &themeButton{IconButton: nativeui.NewIconButton("moon", "Switch color theme", call(&s.OnTheme))}
	settings := nativeui.NewIconButton("settings", "App settings", call(&s.OnSettings))
	help := nativeui.NewIconButton("", "Keyboard shortcuts and help (F1)", call(&s.OnHelp))
	help.Glyph = "?"
	for _, b := range []*nativeui.IconButton{theme.IconButton, settings, help} {
		b.Size, b.Radius = 26, 6
	}
	s.utility = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{search, theme, settings, help, nativeui.Spacer(), s.running}}, Axis: nativeui.AxisRow, Gap: 5, Align: nativeui.AlignCenter}
	engineRow := nativeui.HBox(7, s.engineDot, s.engineTxt)
	engineRow.Align = nativeui.AlignCenter
	engineRow.StyleFn = func(*nativeui.Ctx) nativeui.Style {
		if s.rail() {
			return nativeui.Style{Padding: nativeui.Insets{Left: 14}}
		}
		return nativeui.Style{}
	}
	s.footBox = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{
		engineRow, marginTop(s.engineSub, 4), marginTop(s.utility, 7),
	}}, Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.footBox.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		pad := nativeui.Sym(9, 12)
		if s.rail() {
			pad = nativeui.Sym(9, 4)
		}
		return nativeui.Style{Padding: pad, Border: x.Theme.Border, BorderW: 1, BorderSides: nativeui.Sides(true, false, false, false)}
	}

	s.side = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.brand, s.navScroll, s.footBox}, FixedW: sideFull}, Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.side.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		return nativeui.Style{Background: x.Theme.Side, Border: x.Theme.Border, BorderW: 1, BorderSides: nativeui.Sides(false, true, false, false)}
	}
	s.divider = &navDivider{s: s}
	s.divider.Focusable, s.divider.Cursor, s.divider.Label = true, nativeui.CursorHand, "Expand or collapse tool navigation"
	s.divider.Tooltip = "Double-click or press Enter or Space to expand or collapse tool navigation."
	s.backdrop = &drawerBackdrop{s: s}

	// #appNavigationSlot: Show navigation (28 px) and Search ⌕.
	s.menuBtn = nativeui.NewIconButton("", "Show navigation", s.toggleNavigation)
	s.menuBtn.Size, s.menuBtn.Radius, s.menuBtn.Plain = 28, 6, true
	s.menuBtn.Path = "M9 5l7 7-7 7"
	narrowSearch := nativeui.NewButton("Search ⌕", "", nativeui.BtnGhost, call(&s.OnSearch))
	narrowSearch.Small = true
	narrowSearch.Tooltip = "Search tools and commands (Ctrl+Shift+P)"
	s.navSlot = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.menuBtn, narrowSearch}}, Axis: nativeui.AxisRow, Gap: 6, Align: nativeui.AlignCenter}
	s.navSlot.Hidden = true
}

// connectState follows the engine: the computer's name, the engine's
// state, the Reports count, the footer's status and the saved collapse.
func (s *Shell) connectState() {
	if s.Engine == nil {
		return
	}
	a := appstate.Of(s.Engine, s.Post)
	ever := false
	update := func() {
		jobs := a.Jobs.List()
		running := a.Jobs.RunningCount()
		switch {
		case a.Jobs.Online():
			s.online, ever = 1, true
			s.engineTxt.Text, s.engineSub.Text = "Local engine connected", "Desktop edition · v"+s.Version
		case ever:
			s.online = 2
			s.engineTxt.Text, s.engineSub.Text = "Engine disconnected", "Reopen the executable to reconnect."
		default:
			s.online = 0
			s.engineTxt.Text, s.engineSub.Text = "Connecting to app", "Desktop edition · v"+s.Version
		}
		s.running.Hidden = running == 0
		s.running.Text = strconv.Itoa(running) + " running"
		s.SetNavBadge("reports", strconv.Itoa(len(jobs)))
		switch {
		case running > 0:
			s.SetStatus(countOf(running, "diagnostic") + " running.")
		case len(jobs) > 0:
			s.SetStatus(countOf(len(jobs), "diagnostic") + " in this session.")
		default:
			s.SetStatus("No diagnostic has run.")
		}
	}
	a.Jobs.Subscribe(update)
	a.SubscribeSystem(func() { s.hostname = a.System.Hostname })
	collapsed := func() {
		var v bool
		if a.State.Get("navigationCollapsed", &v) && v != s.collapsed {
			s.collapsed = v
			s.placeChrome()
		}
	}
	a.State.Subscribe("navigationCollapsed", collapsed)
	if a.State.Loaded() {
		collapsed()
	}
	update()
}

func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// placeChrome shows the heading, footer and navigation for the page, the
// window's size and the navigation's state.
func (s *Shell) placeChrome() {
	p := s.page
	if s.view != nil {
		s.heading.Hidden, s.footWrap.Hidden = true, true
		return
	}
	// The narrow window's slot goes where the page has room for it: its own
	// heading row (OwnHeading), the footer of a full-bleed page that keeps
	// one, else the shell's heading (a row of its own on a full-bleed page
	// until that page places NavSlot itself).
	inFoot := s.narrow && p.FullBleed && p.Footer && !p.OwnHeading
	inHeading := s.narrow && !p.OwnHeading && !inFoot
	if s.navSlot != nil {
		s.navSlot.Hidden = !s.narrow
		s.footSlot.Children = nil
		s.heading.navSlot = nil
		switch {
		case inHeading:
			s.heading.navSlot = s.navSlot
		case inFoot:
			s.footSlot.Children = []nativeui.Widget{s.navSlot}
		}
	}
	s.footSlot.Hidden = len(s.footSlot.Children) == 0
	s.version.Hidden = !s.footSlot.Hidden
	s.heading.Hidden = (p.FullBleed && !inHeading) || s.heading.empty()
	s.footWrap.Hidden = s.shortWin || (p.FullBleed && !p.Footer)
	if s.brand == nil {
		return
	}
	s.placedRail = s.collapsed
	rail := s.rail()
	for _, l := range s.labels {
		l.Hidden = rail
	}
	s.engineTxt.Hidden, s.engineSub.Hidden = rail, false
	s.engineSub.ColorFn = nil
	if rail {
		// visibility:hidden keeps its line.
		s.engineSub.ColorFn = func(*nativeui.Ctx) nativeui.Color { return nativeui.Color{} }
	}
	s.utility.Wrap = rail
	s.utility.Justify = nativeui.AlignStart
	s.utility.Gap = 5
	if rail {
		s.utility.Justify, s.utility.Gap = nativeui.AlignCenter, 3
	}
	s.engineDot.FixedW, s.engineDot.FixedH = 6, 6
	if rail {
		s.engineDot.FixedW, s.engineDot.FixedH = 8, 8
	}
	s.brand.toggle.Label = "Collapse navigation"
	s.brand.toggle.Path = "M15 5l-7 7 7 7"
	s.brand.toggle.Plain = !rail
	if rail {
		s.brand.toggle.Label, s.brand.toggle.Path = "Expand navigation", "M9 5l7 7-7 7"
	}
	s.brand.toggle.Tooltip = s.brand.toggle.Label
	s.brand.toggle.Hidden = s.narrow
	s.brand.close.Hidden = !s.narrow
	s.menuBtn.Label = "Show navigation"
	if s.drawer {
		s.menuBtn.Label = "Hide navigation"
	}
	s.menuBtn.Tooltip = s.menuBtn.Label
}

// Layout records the window's context (a toast opens its overlay from an
// engine answer), chooses the navigation's form for the window's size and
// lays the shell out.
func (s *Shell) Layout(x *nativeui.Ctx, r nativeui.Rect) {
	s.toastStack().ctx = x
	if s.side == nil {
		s.Box.Layout(x, r)
		return
	}
	narrow, short := r.W <= narrowWidth, r.H <= footHiddenHeight
	if narrow != s.narrow || short != s.shortWin || s.collapsed != s.placedRail {
		s.narrow, s.shortWin = narrow, short
		if !narrow {
			s.drawer = false
		}
		s.placeChrome()
	}
	w := float64(sideFull)
	if r.W <= midWidth {
		w = sideMid
	}
	if s.rail() {
		w = sideRail
	}
	if s.narrow {
		s.side.FixedW = sideFull
		s.Children = []nativeui.Widget{s.content}
		s.Box.Layout(x, r)
		if s.drawer {
			s.backdrop.Layout(x, r)
			s.side.Layout(x, nativeui.Rect{X: r.X, Y: r.Y, W: sideFull, H: r.H})
			s.Children = append(s.Children, s.backdrop, s.side)
		}
		return
	}
	s.side.FixedW = w
	s.Children = []nativeui.Widget{s.side, s.content}
	s.Box.Layout(x, r)
	s.divider.Layout(x, nativeui.Rect{X: r.X + w - 8, Y: r.Y, W: 16, H: r.H})
	s.Children = append(s.Children, s.divider)
}

// navButton is .nav-item: 36 px high with 2 px above (the margins of
// neighbours collapse, so entries are 38 px apart); in the rail only its icon.
type navButton struct {
	nativeui.Node
	item  NavItem
	shell *Shell
}

func (b *navButton) active() bool {
	return b.shell.Active == b.item.ID || navMembers[b.shell.Active] == b.item.ID
}

func (b *navButton) open() {
	id := b.item.ID
	if fn := navOpen[id]; fn != nil {
		if p := fn(); p != "" {
			id = p
		}
	}
	b.shell.Show(id)
}

func (b *navButton) Measure(*nativeui.Ctx, nativeui.Size) nativeui.Size {
	return nativeui.Size{W: 33, H: 38}
}
func (b *navButton) Layout(_ *nativeui.Ctx, r nativeui.Rect) { b.Bounds = r }

func (b *navButton) Paint(x *nativeui.Ctx, c nativeui.Canvas) {
	t := x.Theme
	r := nativeui.Rect{X: b.Bounds.X, Y: b.Bounds.Y + 2, W: b.Bounds.W, H: 36}
	rail := b.shell.rail()
	if rail {
		r.W = 33
	}
	active := b.active()
	col, weight := t.Muted, nativeui.WeightNormal
	switch {
	case active:
		c.FillRoundRect(r, 7, t.AccentBg)
		col, weight = t.Accent, nativeui.WeightBold
	case x.Hovered(b):
		c.FillRoundRect(r, 7, t.Hover)
		col = t.Text
	}
	nativeui.Icon(c, b.item.Icon, nativeui.Rect{X: r.X + 11, Y: r.Y + (r.H-17)/2, W: 17, H: 17}, col)
	badge := b.shell.badges[b.item.ID]
	if rail {
		if badge != "" {
			// The rail's badge sits on the entry's top right corner (8 px).
			f := t.SansFont(8, nativeui.WeightNormal)
			bw := math.Max(14, c.MeasureText(f, badge).W+4)
			br := nativeui.Rect{X: r.X + 30, Y: r.Y, W: bw, H: 13}
			c.FillRoundRect(br, 5, t.Panel2)
			c.Text(f, t.Muted, br.X+(bw-c.MeasureText(f, badge).W)/2, br.Y+(13-nativeui.LineHeight(f))/2, badge)
		}
	} else {
		f := t.SansFont(12, weight)
		avail := r.W - 49
		if badge != "" {
			bf := t.SansFont(10, nativeui.WeightNormal)
			bw := math.Max(19, c.MeasureText(bf, badge).W+10)
			br := nativeui.Rect{X: r.Right() - 11 - bw, Y: r.Y + (r.H-18)/2, W: bw, H: 18}
			c.FillRoundRect(br, 5, t.Panel2)
			c.Text(bf, t.Muted, br.X+(bw-c.MeasureText(bf, badge).W)/2, br.Y+(18-nativeui.LineHeight(bf))/2, badge)
			avail -= bw + 6
		}
		nativeui.TextCentered(c, f, col, r.X+11+17+10, r, nativeui.TextFits(c, f, b.item.Name, avail))
	}
	if x.FocusVisible(b) {
		c.StrokeRoundRect(nativeui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, 10, 2, t.Accent)
	}
}

func (b *navButton) Event(x *nativeui.Ctx, e *nativeui.Event) bool {
	switch e.Kind {
	case nativeui.MouseMove, nativeui.MouseDown:
		return true
	case nativeui.MouseUp:
		if e.Button == nativeui.ButtonLeft && b.Bounds.Contains(e.Pos) {
			b.open()
		}
		return true
	case nativeui.KeyDown:
		if e.Key == nativeui.KeyEnter || e.Key == nativeui.KeySpace {
			b.open()
			return true
		}
	}
	return false
}

// brandHead is .brand: the navigation toggle above the app icon, and the
// name, "Diagnostics workbench" and the computer's name beside them (a
// 34 px column and two rows of 26 and 30 px, 76 px high). In the drawer it
// is 84 px with the Hide navigation button before the icon.
type brandHead struct {
	nativeui.Node
	s             *Shell
	toggle, close *nativeui.IconButton
}

func (h *brandHead) Measure(*nativeui.Ctx, nativeui.Size) nativeui.Size {
	if h.s.narrow {
		return nativeui.Size{W: sideFull, H: 84}
	}
	return nativeui.Size{W: sideFull, H: 76}
}

func (h *brandHead) Layout(_ *nativeui.Ctx, r nativeui.Rect) {
	h.Bounds = r
	if h.s.narrow {
		h.close.Layout(nil, nativeui.Rect{X: r.X + 12, Y: r.Y + 29, W: 26, H: 26})
		return
	}
	h.toggle.Layout(nil, nativeui.Rect{X: r.X + 16, Y: r.Y + 8, W: 26, H: 26})
}

func (h *brandHead) iconRect() nativeui.Rect {
	r := h.Bounds
	if h.s.narrow {
		return nativeui.Rect{X: r.X + 46, Y: r.Y + 27, W: 30, H: 30}
	}
	return nativeui.Rect{X: r.X + 14, Y: r.Y + 38, W: 30, H: 30}
}

func (h *brandHead) Paint(x *nativeui.Ctx, c nativeui.Canvas) {
	t := x.Theme
	nativeui.PaintAppIcon(c, h.iconRect())
	nativeui.PaintChildren(x, c, &h.Node)
	if h.s.rail() {
		return
	}
	r := h.Bounds
	tx, ty := r.X+50, r.Y+12
	if h.s.narrow {
		tx, ty = r.X+84, r.Y+16
	}
	avail := r.Right() - 12 - tx
	name := t.SansFont(14, nativeui.WeightHeavy)
	drawSpaced(c, name, t.Text, tx, ty, "Network Toolkit", -0.45, avail)
	sub := t.SansFont(9, nativeui.WeightNormal)
	drawSpaced(c, sub, t.Faint, tx, ty+22+(14-nativeui.LineHeight(sub))/2, "DIAGNOSTICS WORKBENCH", 0.6, avail)
	host := h.s.hostname
	if host == "" {
		host = "Local diagnostics"
	}
	hf := t.SansFont(10, nativeui.WeightNormal)
	c.Text(hf, t.Muted, tx, ty+36+(16-nativeui.LineHeight(hf))/2, nativeui.TextFits(c, hf, host, avail))
}

func (h *brandHead) Event(x *nativeui.Ctx, e *nativeui.Event) bool {
	// A double click on the rail's icon expands the navigation again.
	if e.Kind == nativeui.MouseDown && e.Clicks == 2 && h.s.rail() && h.iconRect().Contains(e.Pos) {
		h.s.toggleNavigation()
		x.Invalidate()
		return true
	}
	return false
}

// drawSpaced draws s with letter spacing (cut at avail with an ellipsis).
func drawSpaced(c nativeui.Canvas, f nativeui.Font, col nativeui.Color, x, y float64, s string, spacing, avail float64) {
	end := x + avail
	runes := []rune(s)
	for i, r := range runes {
		ch := string(r)
		w := c.MeasureText(f, ch).W
		if x+w > end {
			if i > 0 {
				c.Text(f, col, x, y, "…")
			}
			return
		}
		c.Text(f, col, x, y, ch)
		x += w + spacing
	}
}

// navDivider is #appNavigationDivider: a 16 px strip on the sidebar's edge
// with a grip; a double click (or Enter or Space) collapses or expands.
type navDivider struct {
	nativeui.Node
	s *Shell
}

func (d *navDivider) Measure(*nativeui.Ctx, nativeui.Size) nativeui.Size {
	return nativeui.Size{W: 16, H: d.Bounds.H}
}
func (d *navDivider) Layout(_ *nativeui.Ctx, r nativeui.Rect) { d.Bounds = r }

func (d *navDivider) Paint(x *nativeui.Ctx, c nativeui.Canvas) {
	r := d.Bounds
	col := x.Theme.Border
	if x.Hovered(d) {
		col = x.Theme.Faint
	}
	c.FillRoundRect(nativeui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 14, W: 3, H: 28}, 1.5, col)
	if x.FocusVisible(d) {
		c.StrokeRoundRect(r.Inset(nativeui.Uniform(2)), 4, 2, x.Theme.Accent)
	}
}

func (d *navDivider) Event(x *nativeui.Ctx, e *nativeui.Event) bool {
	switch e.Kind {
	case nativeui.MouseDown:
		if e.Clicks == 2 {
			d.s.toggleNavigation()
			x.Invalidate()
		}
		return true
	case nativeui.MouseMove, nativeui.MouseUp:
		return true
	case nativeui.KeyDown:
		if e.Key == nativeui.KeyEnter || e.Key == nativeui.KeySpace {
			d.s.toggleNavigation()
			x.Invalidate()
			return true
		}
	}
	return false
}

// drawerBackdrop is #appNavigationBackdrop over the page while the drawer
// is open; a click closes the drawer.
type drawerBackdrop struct {
	nativeui.Node
	s *Shell
}

func (b *drawerBackdrop) Measure(*nativeui.Ctx, nativeui.Size) nativeui.Size { return nativeui.Size{} }
func (b *drawerBackdrop) Layout(_ *nativeui.Ctx, r nativeui.Rect)            { b.Bounds = r }
func (b *drawerBackdrop) Paint(_ *nativeui.Ctx, c nativeui.Canvas) {
	c.FillRect(b.Bounds, nativeui.Color{R: 2, G: 7, B: 19, A: 112})
}
func (b *drawerBackdrop) Event(x *nativeui.Ctx, e *nativeui.Event) bool {
	if e.Kind == nativeui.MouseUp && e.Button == nativeui.ButtonLeft {
		b.s.drawer = false
		b.s.placeChrome()
		x.Invalidate()
	}
	return e.Kind == nativeui.MouseDown || e.Kind == nativeui.MouseUp || e.Kind == nativeui.MouseMove || e.Kind == nativeui.MouseWheel
}

// themeButton shows the theme it switches to: a sun in the dark theme, a
// moon in the light one (#themeButton).
type themeButton struct{ *nativeui.IconButton }

func (b *themeButton) Paint(x *nativeui.Ctx, c nativeui.Canvas) {
	b.Icon, b.Label = "sun", "Use light theme"
	if x.Theme.Name == "light" {
		b.Icon, b.Label = "moon", "Use dark theme"
	}
	b.IconButton.Paint(x, c)
}
