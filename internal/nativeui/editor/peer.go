package editor

import (
	"context"
	"encoding/json"
	"time"

	"networktoolkit/internal/nativeui/terminal"
)

// Peer send receiving of the standalone Text Editor (receiveEditor of
// peer-send.js): the engine queues text the standalone Terminal or the main
// window sent; this page takes it once a second, reports its documents, and
// inserts the text through the same path as a send inside one window.

// peerGet and peerPost are the engine calls pollPeer uses (variables for tests).
type peerGet func(ctx context.Context, path string, out any) error

const peerOwnName = "Network Toolkit Text Editor"

type peerInbox struct {
	Request *struct {
		RequestID string `json:"requestId"`
		Target    string `json:"target"`
		Where     string `json:"where"`
		Line      int    `json:"line"`
		Text      string `json:"text"`
	} `json:"request"`
	Report bool   `json:"report"`
	Kind   string `json:"kind"`
}

type peerDoc struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Unsaved bool   `json:"unsaved,omitempty"`
	Busy    bool   `json:"busy,omitempty"`
	Active  bool   `json:"active,omitempty"`
}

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

// onUI runs fn on the window's thread and waits for it (or for stop).
func (e *Editor) onUI(stop <-chan struct{}, fn func()) bool {
	done := make(chan struct{})
	e.post(func() { fn(); close(done) })
	select {
	case <-done:
		return true
	case <-stop:
		return false
	case <-time.After(10 * time.Second):
		return false
	}
}

// pollPeer polls /api/peer-send/inbox until stop closes (nil: while the app
// runs).
func (e *Editor) pollPeer(get peerGet, post launchPost, stop <-chan struct{}) {
	go func() {
		last := ""
		for {
			var in peerInbox
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := get(ctx, "/api/peer-send/inbox", &in)
			cancel()
			if err == nil {
				var docs []peerDoc
				if !e.onUI(stop, func() {
					docs = []peerDoc{}
					for _, d := range e.docsFor() {
						docs = append(docs, peerDoc{ID: d.ID, Name: d.Name, Unsaved: d.Unsaved, Busy: d.Busy, Active: d.Active})
					}
				}) {
					return
				}
				raw, _ := json.Marshal(docs)
				if in.Report || string(raw) != last {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					if post(ctx, "/api/peer-send/report", map[string]any{"targets": docs}, nil) == nil {
						last = string(raw)
					}
					cancel()
				}
				if r := in.Request; r != nil && r.RequestID != "" {
					ack := map[string]any{"requestId": r.RequestID, "ok": false}
					if !e.onUI(stop, func() { e.receivePeer(in, ack) }) {
						return
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					_ = post(ctx, "/api/peer-send/ack", ack, nil)
					cancel()
				}
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
		}
	}()
}

// receivePeer delivers one request and fills its acknowledgement.
func (e *Editor) receivePeer(in peerInbox, ack map[string]any) {
	r := in.Request
	switch {
	case in.Kind == "documents":
		// Tabs moved from the main window go to a connected window instead.
		ack["error"] = peerOwnName + " cannot take tabs right now."
	case in.Kind != "editor" || r.Text == "":
		ack["error"] = peerOwnName + " cannot take the text right now."
	case e.dialogOpen():
		ack["error"] = "A dialog is open in " + peerOwnName + ". Finish or close it there, then send again."
	default:
		doc, where := r.Target, r.Where
		if doc == "new" {
			doc, where = "", "start"
		} else if e.docByUID(doc) == nil {
			ack["error"] = "That document is no longer open. Nothing was added."
			return
		}
		if err := e.sendText(terminal.EditorInsert{Document: doc, Where: where, Line: r.Line, Text: r.Text}); err != nil {
			ack["error"] = err.Error()
			return
		}
		delete(ack, "error")
		ack["ok"] = true
		ack["outcome"] = "inserted"
		if where == "pick" {
			ack["outcome"] = "pick"
		}
	}
}

func (e *Editor) docByUID(uid string) *Document {
	for _, d := range e.docs {
		if d.UID == uid {
			return d
		}
	}
	return nil
}
