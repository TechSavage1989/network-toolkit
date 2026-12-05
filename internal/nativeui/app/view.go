package app

import (
	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// ViewInfo describes a detached window: a Terminal session or workspace
// (`--terminal-view`) or a Text Editor window (`--editor-view`) that the
// owner engine opened. Its Shell's engine client carries the view token, so
// the owner engine allows only that view's routes.
type ViewInfo struct {
	// Kind is "terminal" or "editor".
	Kind string
	// ID is the owner's view id (the web page's /terminal-view/<id>).
	ID string
	// Title is the window title the owner chose.
	Title string
}

// View kinds.
const (
	ViewTerminal = "terminal"
	ViewEditor   = "editor"
)

var views = map[string]func(*Shell) nativeui.Widget{}

// RegisterView sets the content of a detached window of kind: build runs
// once with the window's Shell (Shell.View() names the view).
func RegisterView(kind string, build func(*Shell) nativeui.Widget) { views[kind] = build }

// View returns the detached window this Shell shows, or nil in the main window.
func (s *Shell) View() *ViewInfo { return s.view }

// NewViewShell builds a detached window: no sidebar, heading or footer, the
// registered view's content with the workspaces' 8/10 padding.
func NewViewShell(e *engine.Client, version string, v ViewInfo) *Shell {
	s := newShell(e, version)
	s.view = &v
	s.Active = v.Kind
	s.heading.Hidden = true
	s.footWrap.Hidden = true
	s.content.Style.Padding = nativeui.Sym(8, 10)
	s.Children = []nativeui.Widget{s.content}
	var w nativeui.Widget
	if build := views[v.Kind]; build != nil {
		w = build(s)
	}
	if w == nil {
		w = nativeui.Notice("info", "This window is not in the native interface yet. Set NETWORK_TOOLKIT_WINDOW to webview2 to use it meanwhile.", nativeui.ToneAccent)
	}
	s.built[v.Kind] = w
	s.slot.Children = []nativeui.Widget{w}
	return s
}

// CanClose runs BeforeClose; false keeps the window open.
func (s *Shell) CanClose() bool {
	for _, fn := range s.BeforeClose {
		if fn != nil && !fn() {
			return false
		}
	}
	return true
}

// NewStandaloneShell builds a standalone app window (the separate Terminal
// program, `--terminal`): the registered page kind alone, over the main
// session token, with no sidebar, heading or footer. Shell.Standalone names
// the app so the page can hide what belongs to other tools.
func NewStandaloneShell(e *engine.Client, version, kind string) *Shell {
	s := newShell(e, version)
	s.standalone = kind
	s.Active = kind
	s.heading.Hidden = true
	s.foot.Hidden = true
	s.content.Style.Padding = nativeui.Sym(8, 10)
	s.Children = []nativeui.Widget{s.content}
	var w nativeui.Widget
	if p, ok := pages[kind]; ok && p.Build != nil {
		w = p.Build(s)
	}
	if w == nil {
		w = nativeui.Notice("info", "This app is not in the native interface yet. Choose the Classic interface to use it meanwhile.", nativeui.ToneAccent)
	}
	s.built[kind] = w
	s.slot.Children = []nativeui.Widget{w}
	return s
}

// Standalone names the standalone app this Shell shows ("terminal"), or ""
// in the main window and detached windows.
func (s *Shell) Standalone() string { return s.standalone }
