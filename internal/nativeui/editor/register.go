package editor

import (
	"context"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/terminal"
)

func init() {
	app.Register("editor", app.Page{
		Eyebrow: "Configure", Title: "Text Editor",
		FullBleed: true, Footer: true,
		Build: func(s *app.Shell) ui.Widget {
			e := NewEditor(EngineBackend{Client: s.Engine}, s.Post)
			e.UsePreferences(appstate.Of(s.Engine, appstate.Poster(s.Post)).State)
			editors[s] = e
			e.attachFiles(s)
			// The session keeps its documents before the close question.
			e.StartSession(s)
			e.hookShell(s)
			shellTabDrag(e, s)
			e.win = newWindowSync(e, s, "")
			e.win.start()
			return pageWithReset(e, func() {
				e.resetLayout()
				s.Toast("Layout restored for Text Editor.", "success")
			})
		},
	})
}

func init() {
	// A detached editor window (--editor-view): the documents moved to it.
	// Its Files and Connections panels stay with the main window.
	app.RegisterView(app.ViewEditor, func(s *app.Shell) ui.Widget {
		e := NewEditor(EngineBackend{Client: s.Engine}, s.Post)
		e.UsePreferences(appstate.Of(s.Engine, appstate.Poster(s.Post)).State)
		editors[s] = e
		for _, id := range []string{"files", "connections"} {
			e.sidebar.panels[id] = placeholder("Open the main Network Toolkit window to browse files and connections.")
		}
		e.sidebar.sync()
		e.win = newWindowSync(e, s, s.View().ID)
		shellTabDrag(e, s)
		s.InstallBlockers = append(s.InstallBlockers, e.installBlock)
		s.BeforeClose = append(s.BeforeClose, e.win.beforeViewClose)
		e.win.start()
		return e
	})
}

// pageWithReset is the page as the web app lays it out: the Reset layout
// button (.tool-layout-reset, .btn.small.ghost at 10 px) above the editor window.
func pageWithReset(e *Editor, reset func()) ui.Widget {
	b := ui.NewButton("Reset layout", "refresh", ui.BtnDefault, reset)
	b.Small = true
	b.Tooltip = "Restore panel sizes, positions, and result column widths for this tool"
	row := &ui.Box{Node: ui.Node{Children: []ui.Widget{b}}, Axis: ui.AxisRow, Align: ui.AlignCenter}
	return &ui.Box{Node: ui.Node{Children: []ui.Widget{row, e}, Grow: 1}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 6}
}

// shellTabDrag connects the window's Terminal (Send to terminal) and its
// Explorer drag (tab drag-out) to the editor.
func shellTabDrag(e *Editor, s *app.Shell) {
	e.sendTerm = func(r terminal.EditorSend) error { return terminal.SendFromEditor(s, r) }
	if !s.CanDragToExplorer() {
		return
	}
	e.enableTabDrag(tabDragAPI{
		call: func(ctx context.Context, method, path string, body, out any) error {
			if method == "GET" {
				return s.Engine.Get(ctx, path, out)
			}
			return s.Engine.Post(ctx, path, body, out)
		},
		drag: s.DragToExplorer,
	})
}
