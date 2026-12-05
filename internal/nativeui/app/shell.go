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
	{"Diagnose", []NavItem{{"ping", "Test a target", "pulse"}, {"http", "Test a website", "globe"}, {"smtp", "SMTP test", "mail"}, {"discover", "Network discovery", "search"}, {"capture", "Packet capture", "activity"}, {"speedtest", "Speed test", "gauge"}}},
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
	// OwnHeading pages draw their own heading row (the diagnostic pages'
	// test tabs, the Terminal's command bar) and put Shell.NavSlot first in
	// it, so a narrow window's navigation button is not a row of its own.
	OwnHeading bool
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
// Register adds a page. Each thread registers its own pages from an init
// function in its own file, so threads never edit the same table.
func Register(id string, p Page) { pages[id] = p }

// Shell is the main window's interface.
type Shell struct {
	// standalone names a standalone app window (NewStandaloneShell).
	standalone string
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
	// WindowAt names the app window under point p of this window (an
	// Alt+drag of a Text Editor tab): its engine's port, "main" or the first
	// 7 hex digits of an editor view id, and whether it is this window;
	// port 0 when it is no editor window. Set by the Windows host, else nil.
	WindowAt func(p nativeui.Point) (port int, view string, self bool)
	// EnginePort is this window's engine port (0 when unknown).
	EnginePort int
	// explorerDrag is the host's Explorer file drag (SetExplorerDrag).
	explorerDrag ExplorerDragHost
	// view is set in a detached window (NewViewShell).
	view *ViewInfo
	// app is set in a standalone app's window (NewAppShell).
	app string
	// page is the shown page's registration.
	page Page
	// version and footSlot are parts of the footer (.app-version and
	// #appNavigationFooterSlot).
	version  *nativeui.Label
	footSlot *nativeui.Box
	footWrap *nativeui.Box
	sidebarState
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
	s.buildSidebar()
	s.Children = []nativeui.Widget{s.side, s.content, s.divider}
	s.heading.navSlot = s.navSlot
	s.Show("overview")
	s.connectState()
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
	// The titles are kept for SetHeading's callers but not shown: the app
	// chrome has no page title (app-chrome.css).
	s.titles.Hidden = true
	s.heading = &headingRow{titles: s.titles, bottom: headingBottom}
	s.actions = map[string]nativeui.Widget{}
	s.slot = &nativeui.Box{Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.slot.Grow = 1
	s.status = nativeui.Text("No diagnostic has run.", 10, nativeui.WeightNormal, nativeui.ToneFaint)
	s.version = nativeui.Text("Network Toolkit "+version+" · Local network diagnostics", 10, nativeui.WeightNormal, nativeui.ToneFaint)
	s.footSlot = &nativeui.Box{Axis: nativeui.AxisRow, Gap: 6, Align: nativeui.AlignCenter}
	s.footSlot.Hidden = true
	s.foot = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{
		s.footSlot, s.version, nativeui.Spacer(), s.status,
	}}, Axis: nativeui.AxisRow, Gap: 12, Align: nativeui.AlignCenter}
	// .app-foot: 10 px, a line above, 6 px above and below it (4 px with the
	// narrow window's navigation button in it).
	s.foot.StyleFn = func(x *nativeui.Ctx) nativeui.Style {
		pad := 6.0
		if !s.footSlot.Hidden {
			pad = 4
		}
		return nativeui.Style{Padding: nativeui.Insets{Top: pad}, Border: x.Theme.Line, BorderW: 1, BorderSides: nativeui.Sides(true, false, false, false)}
	}
	s.footWrap = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.foot}}, Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.footWrap.StyleFn = func(*nativeui.Ctx) nativeui.Style {
		pad := 6.0
		if !s.footSlot.Hidden {
			pad = 4
		}
		return nativeui.Style{Padding: nativeui.Insets{Top: pad}}
	}
	// #appUpdateNotice: an app-wide notice above every page (SetNotice).
	s.notice = &nativeui.Box{Axis: nativeui.AxisColumn, Align: nativeui.AlignStretch}
	s.notice.Hidden = true
	s.content = &nativeui.Box{Node: nativeui.Node{Children: []nativeui.Widget{s.notice, s.heading, s.slot, s.footWrap}, Grow: 1}, Axis: nativeui.AxisColumn, Style: nativeui.Style{Padding: nativeui.Sym(8, 10)}}
	return s
}

// Show switches to page id. Unknown or unbuilt pages show a placeholder so
// the shell is usable while the pages are written.
func (s *Shell) Show(id string) {
	// A standalone app shows its one tool; nothing else opens in it.
	if s.app != "" {
		return
	}
	if prev, ok := pages[s.Active]; ok && s.Active != id && prev.Leave != nil {
		prev.Leave(s)
	}
	s.Active = id
	p, ok := pages[id]
	if !ok {
		p = Page{Title: titleOf(id), Description: "This page is being rebuilt for the native window."}
	}
	s.SetHeading(p.Eyebrow, p.Title, p.Description)
	s.page = p
	// Every page has the workspaces' 8/10 padding in the app chrome.
	s.content.Style.Padding = nativeui.Sym(8, 10)
	if p.Padding != nil {
		s.content.Style.Padding = *p.Padding
	}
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
	if s.drawer {
		s.drawer = false
	}
	s.placeChrome()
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

// headingRow is .page-heading in the app chrome (app-chrome.css): no
// title (the navigation names the tool); the page's actions start at the
// left with a 6 px gap and 5 px below, after the narrow window's navigation
// slot (#appNavigationSlot: Show navigation and Search).
type headingRow struct {
	nativeui.Node
	titles  *nativeui.Box
	navSlot nativeui.Widget
	actions nativeui.Widget
	bottom  float64
}

const headingGap, headingBottom = 6, 5

func (h *headingRow) kids() []nativeui.Widget {
	var k []nativeui.Widget
	if h.navSlot != nil && nativeui.Visible(h.navSlot) {
		k = append(k, h.navSlot)
	}
	if h.actions != nil {
		k = append(k, h.actions)
	}
	h.Children = k
	return k
}

// empty reports a heading with nothing to show (hidden, as
// .page-heading:has(#pageActions:empty) is in a wide window).
func (h *headingRow) empty() bool { return len(h.kids()) == 0 }

func (h *headingRow) Measure(x *nativeui.Ctx, avail nativeui.Size) nativeui.Size {
	k := h.kids()
	w, ht := 0.0, 0.0
	for i, c := range k {
		m := nativeui.MeasureOf(x, c, nativeui.Size{W: math.Max(0, avail.W-w), H: math.Inf(1)})
		if i > 0 {
			w += headingGap
		}
		w += m.W
		ht = math.Max(ht, m.H)
	}
	if math.IsInf(avail.W, 0) || avail.W <= 0 {
		return nativeui.Size{W: w, H: ht + h.bottom}
	}
	return nativeui.Size{W: avail.W, H: ht + h.bottom}
}

func (h *headingRow) Layout(x *nativeui.Ctx, r nativeui.Rect) {
	h.Bounds = r
	k := h.kids()
	xpos := r.X
	ht := r.H - h.bottom
	for i, c := range k {
		if i > 0 {
			xpos += headingGap
		}
		m := nativeui.MeasureOf(x, c, nativeui.Size{W: math.Max(0, r.Right()-xpos), H: math.Inf(1)})
		w := math.Min(m.W, math.Max(0, r.Right()-xpos))
		if c.Base().Grow > 0 {
			w = math.Max(0, r.Right()-xpos)
		}
		c.Layout(x, nativeui.Rect{X: xpos, Y: r.Y + (ht-m.H)/2, W: w, H: m.H})
		xpos += w
	}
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
		case e.Key == nativeui.KeyEscape && s.drawer:
			s.drawer = false
			s.placeChrome()
			return true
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
