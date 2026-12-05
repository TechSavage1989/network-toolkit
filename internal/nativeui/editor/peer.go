package editor

import (
	"networktoolkit/internal/nativeui/peersend"
	"networktoolkit/internal/nativeui/terminal"
)

// Peer send receiving (receiveEditor of peer-send.js): text the standalone
// Terminal sent arrives through the window's shared receiver
// (internal/nativeui/peersend) and goes in through the same path as a send
// inside one window.

const peerOwnName = "Network Toolkit Text Editor"

// dialogOpen is blocked() of peer-send.js: text from another app never
// replaces or slips under an open dialog.
func (e *Editor) dialogOpen() bool {
	if e.x == nil || e.x.UI == nil {
		return false
	}
	for _, o := range e.x.UI.Overlays() {
		if o.Modal {
			return true
		}
	}
	return false
}

// peerProvider is the editor's part of the window's receiver.
func (e *Editor) peerProvider(name string) peersend.Provider {
	return peersend.Provider{
		Targets: func() []peersend.Target {
			out := []peersend.Target{}
			for _, d := range e.docsFor() {
				out = append(out, peersend.Target{ID: d.ID, Name: d.Name, Unsaved: d.Unsaved, Busy: d.Busy, Active: d.Active})
			}
			return out
		},
		Receive: func(r peersend.Request, done func(peersend.Result)) { done(e.receivePeer(r, name)) },
	}
}

// receivePeer delivers one request.
func (e *Editor) receivePeer(r peersend.Request, name string) peersend.Result {
	if r.Text == "" {
		return peersend.Result{Error: name + " cannot take the text right now."}
	}
	if e.dialogOpen() {
		return peersend.Result{Error: "A dialog is open in " + name + ". Finish or close it there, then send again."}
	}
	doc, where := r.Target, r.Where
	if doc == "new" {
		doc, where = "", "start"
	} else if e.docByUID(doc) == nil {
		return peersend.Result{Error: "That document is no longer open. Nothing was added."}
	}
	if err := e.sendText(terminal.EditorInsert{Document: doc, Where: where, Line: r.Line, Text: r.Text}); err != nil {
		return peersend.Result{Error: err.Error()}
	}
	if where == "pick" {
		return peersend.Result{OK: true, Outcome: "pick"}
	}
	return peersend.Result{OK: true, Outcome: "inserted"}
}

func (e *Editor) docByUID(uid string) *Document {
	for _, d := range e.docs {
		if d.UID == uid {
			return d
		}
	}
	return nil
}
