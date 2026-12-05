// Package app is the native main window: the sidebar, the page heading and
// the page area, replicating web/index.html's .sidebar, .page-heading and
// .app-foot. Each tool's page is registered with Register and built by the
// thread that owns it.
package app

import (
	"math"
	"sync"

	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// NavItem is one sidebar entry (renderNavigation in web/index.html).
type NavItem struct {
	ID, Name, Icon string
}

// NavGroup is a labelled group of entries.
type NavGroup struct {
	Label string
	Items []NavItem
}

// Navigation is the web page's renderNavigation groups, in the same order.
// Test a target and Test a website open their last used test, and File
// Transfer its last protocol; the page id here is the group's default.
var Navigation = []NavGroup{
	{"Home", []NavItem{{"overview", "Overview", "grid"}, {"profiles", "Saved targets", "bookmark"}, {"reports", "Reports", "report"}}},
	{"Diagnose", []NavItem{{"ping", "Test a target", "pulse"}, {"http", "Test a website", "globe"}, {"smtp", "SMTP test", "mail"}, {"discover", "Network discovery", "search"}, {"capture", "Packet capture", "activity"}}},
	{"Connect", []NavItem{{"terminal", "Terminal", "terminal"}, {"wol", "Wake on LAN", "power"}}},
	{"Transfer", []NavItem{{"sftp", "File Transfer", "sftp"}}},
	{"Configure", []NavItem{{"local", "Local network", "network"}, {"subnet", "Network utilities", "calculator"}, {"editor", "Text Editor", "fileEdit"}}},
}

// Page is one tool's screen.
type Page struct {
	// Eyebrow, Title and Description fill .page-heading.
	Eyebrow, Title, Description string
	// Build makes the page's content once, the first time it is shown.
	Build func(s *Shell) nativeui.Widget
	// Actions builds the controls at the right of the heading (#pageActions),
	// once, with the page. They wrap under the title when the row is too narrow.
	Actions func(s *Shell) nativeui.Widget
	// FullBleed pages (Terminal, Text Editor) take the whole content area
	// without the heading and footer, as the web page's workspaces do.
	FullBleed bool
	// Diagnostic is the .diagnostic-page heading: 21 px title, no eyebrow,
	// an 11 px description and 12 px below.
	Diagnostic bool
	// Footer keeps the app footer on a FullBleed page (the Text Editor does;
	// the Terminal hides it, as .terminal-page .app-foot does).
	Footer bool
	// Padding overrides the content padding (nil: 26/38/30/38, or 8/10 when FullBleed).
	Padding *nativeui.Insets
	// Leave runs when another page replaces this one (Wi-Fi clears a
	// revealed key there).
	Leave func(s *Shell)
}

var pages = map[string]Page{}

// NavGroup's entries that stand for several pages (navGroupOf in
// web/index.html): Test a target is lit for every target test, and opens
// the last one used. Pages call SetNavMember and SetNavOpen from init.
var (
	navMembers = map[string]string{}
	navOpen    = map[string]func() string{}
)

// SetNavMember lights the sidebar entry navID while page is shown.
func SetNavMember(page, navID string) { navMembers[page] = navID }

// SetNavOpen makes the sidebar entry navID open the page fn returns.
func SetNavOpen(navID string, fn func() string) { navOpen[navID] = fn }

// active is the entry of the shown page or of a page grouped under it.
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

// Register adds a page. Each thread registers its own pages from an init
// function in its own file, so threads never edit the same table.
func Register(id string, p Page) { pages[id] = p }

// Shell is the main window's interface.
type Shell struct {
	nativeui.Box
	Engine  *engine.Client
	Version string
	// Active is the shown page id.
	Active  string
	nav     *nativeui.Box
	navBtns map[string]*navButton
	heading *headingRow
	titles  *nativeui.Box
	actions map[string]nativeui.Widget
	eyebrow *nativeui.Label
	title   *nativeui.Label
	desc    *nativeui.Label
	slot    *nativeui.Box
	content *nativeui.Box
	foot    *nativeui.Box
	notice  *nativeui.Box
	status  *nativeui.Label
	built   map[string]nativeui.Widget
	// OnTheme switches light and dark (the host also restyles the title bar).
	OnTheme func()
	// OnSettings opens App settings, OnSearch the command search (Ctrl+Shift+P)
	// and OnHelp keyboard shortcuts and help (F1); set by the pages.
	OnSettings, OnSearch, OnHelp func()
	// OnWelcome opens Welcome and quick starts (help sheet button); optional.
	OnWelcome func()
	// OnQuit closes the window and stops the app (Quit app); set by the host.
	OnQuit func()
	// InstallBlockers name work that must be closed before an update installs
	// (the Text Editor adds unsaved documents and pending moves); "" means none.
	InstallBlockers []func() string
	// post runs a function on the window thread; set by the host.
	postMu  sync.Mutex
	post    func(func())
	waiting []func()
	// explorerDrag is the host's Explorer file drag (SetExplorerDrag).
	explorerDrag ExplorerDragHost
	// view is set in a detached window (NewViewShell).
	view *ViewInfo
	// BeforeClose run when the user closes the window; any false keeps it
	// open (the Text Editor asks about unsaved documents first).
	BeforeClose []func() bool
	// ForceClose closes the window without BeforeClose, once a page has
	// asked its own question; set by the host.
	ForceClose func()
}

// SetPost connects the shell to its window's thread (win32.Window.Post).
// Functions posted before it (pages built before the window existed) are
// handed to it in order.
func (s *Shell) SetPost(fn func(func())) {
	s.postMu.Lock()
	s.post = fn
	waiting := s.waiting
	s.waiting = nil
	s.postMu.Unlock()
	for _, w := range waiting {
		fn(w)
	}
}

// Post runs fn on the window thread and repaints. Safe from any goroutine:
// engine calls run in goroutines and hand their results back through Post
// before touching widgets. Until SetPost connects a window, fn waits; it
// never runs on the calling goroutine.
func (s *Shell) Post(fn func()) {
	s.postMu.Lock()
	post := s.post
	if post == nil {
		s.waiting = append(s.waiting, fn)
		s.postMu.Unlock()
		return
	}
	s.postMu.Unlock()
	post(fn)
}

// Go runs work off the window thread, then done with its result on it.
func Go[T any](s *Shell, work func() (T, error), done func(T, error)) {
	go func() {
		v, err := work()
		s.Post(func() { done(v, err) })
	}()
}

// NewShell builds the main window for an engine.
func NewShell(e *engine.Client, version string) *Shell {
	s := newShell(e, version)
	s.Children = []nativeui.Widget{s.sidebar(), s.content}
	s.Show("overview")
	return s
}

// newShell builds the page area (notice, heading, slot and footer) without
// the sidebar.
func newShell(e *engine.Client, version string) *Shell {
	s := &Shell{Engine: e, Version: version, navBtns: map[string]*navButton{}, built: map[string]nativeui.Widget{}}
	s.Axis = nativeui.AxisRow
	s.Align = nativeui.AlignStretch
	s.eyebrow = &nativeui.Label{Size: 10, Weight: nativeui.WeightBold, Tone: nativeui.ToneAccent, Upper: true, Spacing: 1.5}
	s.title = &nativeui.Label{Size: 25, Weight: nativeui.WeightBold, Tone: nativeui.ToneText, LineHeight: 1.25}
	s.desc = &nativeui.Label{Size: 12, Tone: nativeui.ToneMuted, Wrap: true}
	s.titles = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.eyebrow, s.title, s.desc}}, Axis: nativeui.AxisColumn, Gap: 4}
	s.heading = &headingRow{titles: s.titles, bottom: headingBottom}
	s.actions = map[string]nativeui.Widget{}
	s.slot = &nativeui.Box{Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.slot.Grow = 1
	s.status = nativeui.Text("No diagnostic has run.", 10, nativeui.WeightNormal, nativeui.ToneFaint)
	s.foot = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{
		nativeui.Text("Network Toolkit "+version+" · Local network diagnostics", 10, nativeui.WeightNormal, nativeui.ToneFaint),
		nativeui.Spacer(), s.status,
	}}, Axis: nativeui.AxisRow, Gap: 12, Align: nativeui.AlignCenter}
	s.foot.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		return nativeui.Style{Padding: nativeui.Insets{Top: 14}, Border: x.Theme.Line, BorderW: 1, BorderSides: nativeui.Sides(true, false, false, false)}
	}
	// #appUpdateNotice: an app-wide notice above every page (SetNotice).
	s.notice = &nativeui.Box{Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.notice.Hidden = true
	s.content = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.notice, s.heading, s.slot, s.foot}, Grow: 1}, Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Insets{Top: 26, Right: 38, Bottom: 30, Left: 38}}}
	return s
}

func (s *Shell) sidebar() nativeui.Widget {
	mark := &nativeui.Fixed{Node: nativeui.Node{FixedW: 36, FixedH: 36}, PaintFn: func(x *nativeui.Ctx, c nativeui.Canvas, r nativeui.Rect) {
		c.FillRoundRect(r, 10, nativeui.Hex("#4c8cef"))
		nativeui.Icon(c, "network", nativeui.Rect{X: r.X + 6, Y: r.Y + 6, W: 24, H: 24}, nativeui.Hex("#fff"))
	}}
	brandText := nativeui.VBox(1,
		&nativeui.Label{Text: "Network Toolkit", Size: 16, Weight: nativeui.WeightHeavy, Tone: nativeui.ToneText, Spacing: -0.45},
		&nativeui.Label{Text: "Diagnostics workbench", Size: 10, Tone: nativeui.ToneFaint, Upper: true, Spacing: 1.2},
	)
	brand := &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{mark, brandText}}, Axis: nativeui.AxisRow, Gap: 11, Align: nativeui.AlignCenter, Style: nativeui.Style{Padding: nativeui.Insets{Top: 22, Right: 19, Bottom: 19, Left: 19}}}
	s.nav = &nativeui.Box{Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Insets{Right: 10, Bottom: 14, Left: 10}}}
	for _, g := range Navigation {
		label := &nativeui.Label{Text: g.Label, Size: 9, Weight: nativeui.WeightBold, Tone: nativeui.ToneFaint, Upper: true, Spacing: 1.3}
		s.nav.Children = append(s.nav.Children, &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{label}}, Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Insets{Top: 18, Right: 11, Bottom: 7, Left: 11}}})
		for _, it := range g.Items {
			b := &navButton{item: it, shell: s}
			b.Focusable, b.Cursor, b.Label = true, nativeui.CursorHand, it.Name
			s.navBtns[it.ID] = b
			s.nav.Children = append(s.nav.Children, b)
		}
	}
	scroll := nativeui.NewScroll(s.nav)
	engineLabel := nativeui.HBox(7,
		&nativeui.Fixed{Node: nativeui.Node{FixedW: 6, FixedH: 6}, PaintFn: func(x *nativeui.Ctx, c nativeui.Canvas, r nativeui.Rect) {
			c.FillRoundRect(r, 3, x.Theme.Good)
		}},
		nativeui.Text("Connected to app", 11, nativeui.WeightNormal, nativeui.ToneText),
	)
	call := func(fn *func()) func() {
		return func() {
			if *fn != nil {
				(*fn)()
			}
		}
	}
	// .app-utility-actions: Search, theme, App settings and help.
	search := nativeui.NewButton("Search", "", nativeui.BtnGhost, call(&s.OnSearch))
	search.Small = true
	search.Tooltip = "Search tools and commands (Ctrl+Shift+P)"
	theme := nativeui.NewIconButton("moon", "Switch color theme", call(&s.OnTheme))
	settings := nativeui.NewIconButton("settings", "App settings", call(&s.OnSettings))
	help := nativeui.NewIconButton("", "Keyboard shortcuts and help (F1)", call(&s.OnHelp))
	help.Glyph = "?"
	for _, b := range []*nativeui.IconButton{theme, settings, help} {
		b.Size = 28
	}
	foot := &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{
		engineLabel,
		nativeui.Text("Desktop edition · v"+s.Version, 10, nativeui.WeightNormal, nativeui.ToneFaint),
		marginTop(nativeui.HBox(6, search, theme, settings, help), 6),
	}}, Axis: nativeui.AxisColumn, Gap: 4}
	foot.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		return nativeui.Style{Padding: nativeui.Sym(14, 18), Border: x.Theme.Border, BorderW: 1, BorderSides: nativeui.Sides(true, false, false, false)}
	}
	side := &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{brand, scroll, foot}, FixedW: 218}, Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	side.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		return nativeui.Style{Background: x.Theme.Side, Border: x.Theme.Border, BorderW: 1, BorderSides: nativeui.Sides(false, true, false, false)}
	}
	return side
}

// Show switches to page id. Unknown or unbuilt pages show a placeholder so
// the shell is usable while the pages are written.
func (s *Shell) Show(id string) {
	if prev, ok := pages[s.Active]; ok && s.Active != id && prev.Leave != nil {
		prev.Leave(s)
	}
	s.Active = id
	p, ok := pages[id]
	if !ok {
		p = Page{Title: titleOf(id), Description: "This page is being rebuilt for the native window."}
	}
	s.SetHeading(p.Eyebrow, p.Title, p.Description)
	s.title.Size, s.desc.Size, s.heading.bottom = 25, 12, headingBottom
	if p.Diagnostic {
		s.eyebrow.Hidden = true
		s.title.Size, s.desc.Size, s.heading.bottom = 21, 11, 12
	}
	s.heading.Hidden = p.FullBleed
	if p.FullBleed {
		// The Terminal and Text Editor workspaces use content padding 8px 10px.
		s.content.Style.Padding = nativeui.Sym(8, 10)
	} else {
		s.content.Style.Padding = nativeui.Insets{Top: 26, Right: 38, Bottom: 30, Left: 38}
	}
	if p.Padding != nil {
		s.content.Style.Padding = *p.Padding
	}
	s.foot.Hidden = p.FullBleed && !p.Footer
	w, done := s.built[id]
	if !done {
		if p.Build != nil {
			w = p.Build(s)
		}
		if w == nil {
			w = nativeui.Notice("info", "This page is not in the native window yet. Set NETWORK_TOOLKIT_WINDOW to webview2 to use it meanwhile.", nativeui.ToneAccent)
		}
		s.built[id] = w
		if p.Actions != nil {
			s.actions[id] = p.Actions(s)
		}
	}
	s.slot.Children = []nativeui.Widget{w}
	s.heading.actions = s.actions[id]
}

// SetHeading changes the shown page's eyebrow, title and description (File
// Transfer's title follows the protocol, Test a target's the chosen test).
func (s *Shell) SetHeading(eyebrow, title, description string) {
	s.eyebrow.Text, s.title.Text, s.desc.Text = eyebrow, title, description
	s.eyebrow.Hidden = eyebrow == "" || pages[s.Active].Diagnostic
	s.desc.Hidden = description == ""
}

// Relayout lays the window out again now, for a page whose children changed
// inside an event handler and that needs their new bounds before the next
// paint (every paint lays out anyway, so Post alone is enough otherwise).
func (s *Shell) Relayout(x *nativeui.Ctx) {
	if x != nil && x.UI != nil {
		x.UI.Layout()
	}
}

// SetNotice shows w above every page (the update notice), or removes it
// when w is nil.
func (s *Shell) SetNotice(w nativeui.Widget) {
	s.notice.Children = nil
	s.notice.Hidden = w == nil
	if w != nil {
		s.notice.Children = []nativeui.Widget{w}
		s.notice.Style.Padding = nativeui.Insets{Bottom: 12}
	}
}

// SetStatus sets the footer's status text.
func (s *Shell) SetStatus(text string) { s.status.Text = text }

func titleOf(id string) string {
	for _, g := range Navigation {
		for _, it := range g.Items {
			if it.ID == id {
				return it.Name
			}
		}
	}
	return id
}

// navButton is .nav-item.
type navButton struct {
	nativeui.Node
	item  NavItem
	shell *Shell
}

func (b *navButton) Measure(*nativeui.Ctx, nativeui.Size) nativeui.Size {
	return nativeui.Size{W: 198, H: 36 + 4} // padding 8 + line 20 + 8, margin 2 above and below
}
func (b *navButton) Layout(_ *nativeui.Ctx, r nativeui.Rect) { b.Bounds = r }

func (b *navButton) Paint(x *nativeui.Ctx, c nativeui.Canvas) {
	t := x.Theme
	r := nativeui.Rect{X: b.Bounds.X, Y: b.Bounds.Y + 2, W: b.Bounds.W, H: b.Bounds.H - 4}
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
	f := t.SansFont(12, weight)
	nativeui.TextCentered(c, f, col, r.X+11+17+10, r, nativeui.TextFits(c, f, b.item.Name, r.W-49))
	if x.Focused(b) {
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

// headingRow is .page-heading: titles on the left, actions on the right
// (flex-start, space-between, gap 16, margin-bottom 20). When both do not
// fit, the actions wrap under the titles.
type headingRow struct {
	nativeui.Node
	titles  *nativeui.Box
	actions nativeui.Widget
	stacked bool
	bottom  float64
}

const headingGap, headingBottom, headingTitleMin = 16, 20, 280

func (h *headingRow) kids() {
	h.Children = []nativeui.Widget{h.titles}
	if h.actions != nil {
		h.Children = append(h.Children, h.actions)
	}
}

func (h *headingRow) Measure(x *nativeui.Ctx, avail nativeui.Size) nativeui.Size {
	s := h.measure(x, avail)
	if math.IsInf(s.W, 0) {
		// A row measures its children without a width: report the natural
		// width, or the shell's flex row computes NaN sizes.
		s.W = nativeui.MeasureOf(x, h.titles, avail).W
		if h.actions != nil {
			s.W += headingGap + nativeui.MeasureOf(x, h.actions, avail).W
		}
	}
	return s
}

func (h *headingRow) measure(x *nativeui.Ctx, avail nativeui.Size) nativeui.Size {
	h.kids()
	free := nativeui.Size{W: avail.W, H: math.Inf(1)}
	if h.actions == nil {
		t := nativeui.MeasureOf(x, h.titles, free)
		return nativeui.Size{W: avail.W, H: t.H + h.bottom}
	}
	a := nativeui.MeasureOf(x, h.actions, free)
	if avail.W-a.W-headingGap >= headingTitleMin {
		t := nativeui.MeasureOf(x, h.titles, nativeui.Size{W: avail.W - a.W - headingGap, H: math.Inf(1)})
		return nativeui.Size{W: avail.W, H: math.Max(t.H, a.H) + h.bottom}
	}
	t := nativeui.MeasureOf(x, h.titles, free)
	return nativeui.Size{W: avail.W, H: t.H + headingGap + a.H + h.bottom}
}

func (h *headingRow) Layout(x *nativeui.Ctx, r nativeui.Rect) {
	h.Bounds = r
	h.kids()
	free := nativeui.Size{W: r.W, H: math.Inf(1)}
	if h.actions == nil {
		t := nativeui.MeasureOf(x, h.titles, free)
		h.titles.Layout(x, nativeui.Rect{X: r.X, Y: r.Y, W: r.W, H: t.H})
		return
	}
	a := nativeui.MeasureOf(x, h.actions, free)
	a.W = math.Min(a.W, r.W)
	h.stacked = r.W-a.W-headingGap < headingTitleMin
	if !h.stacked {
		tw := r.W - a.W - headingGap
		t := nativeui.MeasureOf(x, h.titles, nativeui.Size{W: tw, H: math.Inf(1)})
		h.titles.Layout(x, nativeui.Rect{X: r.X, Y: r.Y, W: tw, H: t.H})
		h.actions.Layout(x, nativeui.Rect{X: r.Right() - a.W, Y: r.Y, W: a.W, H: a.H})
		return
	}
	t := nativeui.MeasureOf(x, h.titles, free)
	h.titles.Layout(x, nativeui.Rect{X: r.X, Y: r.Y, W: r.W, H: t.H})
	h.actions.Layout(x, nativeui.Rect{X: r.X, Y: r.Y + t.H + headingGap, W: a.W, H: a.H})
}

func (h *headingRow) Paint(x *nativeui.Ctx, c nativeui.Canvas)  { nativeui.PaintChildren(x, c, &h.Node) }
func (h *headingRow) Event(*nativeui.Ctx, *nativeui.Event) bool { return false }

func marginTop(w nativeui.Widget, px float64) nativeui.Widget {
	return &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{w}}, Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Insets{Top: px}}}
}

// Event takes the window's shortcuts that the focused page left alone:
// F1 (help) and Ctrl+Shift+P (command search).
func (s *Shell) Event(x *nativeui.Ctx, e *nativeui.Event) bool {
	if e.Kind == nativeui.KeyDown {
		switch {
		case e.Key == nativeui.KeyF1 && s.OnHelp != nil:
			s.OnHelp()
			return true
		case e.Key == nativeui.Key('P') && e.Ctrl() && e.Shift() && s.OnSearch != nil:
			s.OnSearch()
			return true
		}
	}
	return s.Box.Event(x, e)
}
