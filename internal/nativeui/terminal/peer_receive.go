package terminal

// Receiving text from the other app (peer-send.js receiveTerminal): the
// Terminal lists its connected sessions to its engine through peersend and
// pastes arriving text through deliver, the same path as Send to terminal
// inside one window (paste review, paste warnings, bracketed paste, never an
// added Enter). It never replaces an open dialog and never connects a session.

import (
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/peersend"
)

// registerPeer adds the Terminal to its window's peer send receiver and
// starts it: the standalone Terminal polls for its own kind, the main window
// once its engine reports status.peerReceive. Detached windows receive
// through window send, never here.
func (w *Workspace) registerPeer() {
	sh := w.shell
	if sh == nil || sh.Engine == nil || w.dv.view != nil {
		return
	}
	peersend.Register(sh, peersend.Terminal, peersend.Provider{Targets: w.peerTargets, Receive: w.peerReceive})
	switch sh.Standalone() {
	case "terminal":
		peersend.Start(sh, peersend.Terminal)
	case "":
		peersend.StartMain(sh)
	}
}

// peerTargets is sessionSummary(): the sessions Send to terminal would list,
// named as their tabs.
func (w *Workspace) peerTargets() []peersend.Target {
	var out []peersend.Target
	for _, s := range w.editorTargets() {
		name, _ := tabLabels(s.info)
		out = append(out, peersend.Target{ID: s.info.ID, Name: name, Type: s.info.Type, Connected: true, Active: s.info.ID == w.active})
	}
	return out
}

// peerBlocked is blocked(): a dialog, menu or paste review is open.
func (w *Workspace) peerBlocked() string {
	if w.x == nil || w.x.UI == nil {
		return ""
	}
	for _, o := range w.x.UI.Overlays() {
		if o.Modal {
			return "A dialog is open in " + peerOwnName(w.shell) + ". Finish or close it there, then send again."
		}
	}
	return ""
}

func peerOwnName(sh *app.Shell) string {
	if sh != nil && sh.Standalone() == "terminal" {
		return "Network Toolkit Terminal"
	}
	return "Network Toolkit"
}

func (w *Workspace) peerReceive(req peersend.Request, done func(peersend.Result)) {
	refuse := func(msg string) { done(peersend.Result{Error: msg}) }
	if req.Text == "" || w.x == nil {
		refuse(peerOwnName(w.shell) + " cannot take the text right now.")
		return
	}
	if busy := w.peerBlocked(); busy != "" {
		refuse(busy)
		return
	}
	var target *session
	for _, s := range w.editorTargets() {
		if s.info.ID == req.Session {
			target = s
		}
	}
	if target == nil {
		refuse("That terminal session is no longer connected. Nothing was sent.")
		return
	}
	if len(req.Text) > maxEditorSend {
		refuse("Send no more than 1 MiB at a time.")
		return
	}
	done(peersend.Result{OK: true, Outcome: w.deliver(target, req.Text)})
}

// ---- Sending: Send to Text Editor from the standalone Terminal ----

// peerEditorName is the Text Editor app's name (NAMES.editor).
const peerEditorName = "Network Toolkit Text Editor"

// maxPeerEditorSend is PEER_MAX_BYTES: 8 MiB to the Text Editor.
const maxPeerEditorSend = 8 << 20

// peerSender reports whether Send to Text Editor goes through peer send:
// the standalone Terminal's own window (sender() of peer-send.js).
func (w *Workspace) peerSender() bool {
	return w.shell != nil && w.shell.Engine != nil && w.shell.Standalone() == "terminal" && w.dv.view == nil
}

func (w *Workspace) peerSend() *PeerSend {
	return &PeerSend{X: w.x, Engine: w.shell.Engine, Post: w.shell.Post, Note: w.shell.Toast}
}

// peerEditorTargets is targets(): the documents of the app the engine picks.
// It never opens that app; Send does, when nothing runs.
func (w *Workspace) peerEditorTargets(done func(peerTargets)) {
	p := w.peerSend()
	app.Go(w.shell, func() (peerTargets, error) {
		var info peerTargets
		err := p.call(true, "targets", nil, &info)
		return info, err
	}, func(info peerTargets, err error) {
		if err != nil {
			info = peerTargets{}
		}
		done(info)
	})
}

// peerDocs lists the other app's documents as Send to Text Editor shows them.
func peerDocs(info peerTargets) []EditorDocument {
	var out []EditorDocument
	for _, t := range info.Targets {
		name := t.Name
		if name == "" {
			name = "Untitled"
		}
		out = append(out, EditorDocument{ID: t.ID, Name: name, Unsaved: t.Unsaved, Busy: t.Busy, Active: t.Active})
	}
	return out
}
