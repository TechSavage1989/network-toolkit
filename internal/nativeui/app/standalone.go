package app

import (
	"networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// A standalone app (`--editor-standalone`, the separate Text Editor
// program) is one tool in its own window: no sidebar, heading or footer,
// and nothing from the other tools (standalone-apps.js). Unlike a detached
// window it is a primary workspace of its own engine: it keeps a session and
// receives launch requests.

// AppEditor is the standalone Text Editor.
const AppEditor = "editor"

var apps = map[string]func(*Shell) nativeui.Widget{}

// RegisterApp sets the content of standalone app kind: build runs once with
// the window's Shell (Shell.App() names it).
func RegisterApp(kind string, build func(*Shell) nativeui.Widget) { apps[kind] = build }

// App returns the standalone app this Shell shows, or "" otherwise.
func (s *Shell) App() string { return s.app }

// NewAppShell builds a standalone app's window.
func NewAppShell(e *engine.Client, version, kind string) *Shell {
	s := newShell(e, version)
	s.app = kind
	s.Active = kind
	s.heading.Hidden = true
	s.footWrap.Hidden = true
	s.content.Style.Padding = nativeui.Sym(8, 10)
	s.Children = []nativeui.Widget{s.content}
	var w nativeui.Widget
	if build := apps[kind]; build != nil {
		w = build(s)
	}
	if w == nil {
		w = nativeui.Notice("info", "This app is not in the native interface yet.", nativeui.ToneAccent)
	}
	s.built[kind] = w
	s.slot.Children = []nativeui.Widget{w}
	return s
}
