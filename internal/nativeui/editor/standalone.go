package editor

import (
	"context"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/peersend"
	"networktoolkit/internal/nativeui/terminal"
)

// The standalone Text Editor (`--editor-standalone`, the separate Text
// Editor program): the editor alone in its window, a primary workspace with
// its own session, files from Explorer (`--open-file`, Open with) opened as
// the active tab, its Files and Connections panels, and detached editor
// windows. Nothing from the other tools (standalone-apps.js).

func init() {
	app.RegisterApp(app.AppEditor, func(s *app.Shell) ui.Widget {
		e := NewEditor(EngineBackend{Client: s.Engine}, s.Post)
		e.UsePreferences(appstate.Of(s.Engine, appstate.Poster(s.Post)).State)
		editors[s] = e
		e.attachFiles(s, false)
		e.StartSession(s)
		e.hookShell(s)
		shellTabDrag(e, s)
		// Send to terminal reaches the standalone Terminal (or the main
		// window) through peer send.
		e.sendTerm = func(r terminal.EditorSend) error {
			p := &terminal.PeerSend{X: e.x, Engine: s.Engine, Post: s.Post, Note: func(text, kind string) {
				if kind == "" {
					kind = "info"
				}
				e.toast(text, kind)
			}}
			p.Open(r)
			return nil
		}
		e.win = newWindowSync(e, s, "")
		e.win.start()
		e.pollLaunches(s.Engine.Post, nil)
		peersend.Register(s, peersend.Editor, e.peerProvider(peerOwnName))
		peersend.Start(s, peersend.Editor)
		return e
	})
}

// launchPost is the engine call pollLaunches uses (a variable for tests).
type launchPost func(ctx context.Context, path string, body, out any) error

// pollLaunches is pollEditorLaunchRequests of the page: once a second it
// takes the files the engine was asked to open (`--open-file` at start, or
// handed over by a later start) and opens each as the active tab, until
// stop closes (nil: while the app runs).
func (e *Editor) pollLaunches(post launchPost, stop <-chan struct{}) {
	go func() {
		for {
			var v struct {
				Requests []struct {
					Path string `json:"path"`
				} `json:"requests"`
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := post(ctx, "/api/editor-launch", map[string]any{}, &v)
			cancel()
			if err == nil && len(v.Requests) > 0 {
				e.post(func() {
					for _, r := range v.Requests {
						if r.Path != "" {
							e.OpenPath(r.Path)
						}
					}
				})
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
		}
	}()
}
