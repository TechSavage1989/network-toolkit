package editor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"networktoolkit/internal/nativeui/app"
)

// Editor windows (editor-windows.js): a document moves to a detached editor
// window (or back) through the engine's ownership registry. The source
// offers a snapshot of the buffer's handle (never its text), the
// destination accepts it and gets a new lease, and only then does the
// source let the tab go. Until the move ends the tab is frozen; a failed or
// expired move gives it back. Closing a detached window returns every
// document to the main window first.

// DocSnapshot is editorDocumentSnapshot of a disk-backed document.
type DocSnapshot struct {
	Disk          bool     `json:"disk"`
	ID            string   `json:"id"`
	UID           string   `json:"uid"`
	Path          string   `json:"path"`
	Source        string   `json:"source"`
	Binding       Binding  `json:"binding"`
	Hash          string   `json:"hash"`
	Encoding      string   `json:"encoding"`
	BOM           bool     `json:"bom"`
	Original      string   `json:"original"`
	Content       string   `json:"content"`
	Saved         string   `json:"saved"`
	SavedEOL      string   `json:"savedEol"`
	SavedBOM      bool     `json:"savedBOM"`
	SavedEncoding string   `json:"savedEncoding"`
	EOL           string   `json:"eol"`
	Dirty         bool     `json:"dirty"`
	SaveFailed    bool     `json:"saveFailed,omitempty"`
	Undo          []string `json:"undo"`
	Redo          []string `json:"redo"`
	Language      string   `json:"language"`
	Untitled      bool     `json:"untitled"`
	EditRevision  uint64   `json:"editRevision"`
}

// Batch is editorBatch.
type Batch struct {
	Documents []DocSnapshot `json:"documents"`
	Active    string        `json:"active"`
	Compare   any           `json:"compare"`
}

type transferInfo struct {
	ID          string            `json:"id"`
	Source      string            `json:"source"`
	Destination string            `json:"destination"`
	State       string            `json:"state"`
	Error       string            `json:"error"`
	Leases      map[string]uint64 `json:"leases"`
	Batch       *Batch            `json:"batch"`
}

type viewsState struct {
	Available bool              `json:"available"`
	Self      string            `json:"self"`
	Incoming  []transferInfo    `json:"incoming"`
	Outgoing  []transferInfo    `json:"outgoing"`
	Owned     map[string]uint64 `json:"owned"`
	Recovery  []DocSnapshot     `json:"recovery"`
	Views     []viewInfo        `json:"views"`
	Instance  string            `json:"ownerInstanceId"`
	// ExplorerRequests: detached windows asking for SFTP access (main window).
	ExplorerRequests []explorerRequest `json:"explorerRequests"`
	// SavedConnectionRequests: detached windows asking for a saved SSH
	// connection (main window).
	SavedConnectionRequests []savedRequest `json:"savedConnectionRequests"`
}

// snapshot is the document's handle for a move.
func (d *Document) snapshot() DocSnapshot {
	enc, eol := d.Format.Encoding, d.Format.EOL
	if enc == "" {
		enc = "UTF-8"
	}
	if eol == "" {
		eol = "LF"
	}
	return DocSnapshot{Disk: true, ID: d.ID, UID: d.UID, Path: d.Path, Source: d.Source,
		Binding:  Binding{Kind: d.Kind, SessionID: d.SessionID, Revision: d.Revision, ConnectionID: d.ConnectionID},
		Encoding: enc, BOM: d.Format.BOM, SavedEOL: eol, SavedBOM: d.Format.BOM, SavedEncoding: enc, EOL: eol,
		Dirty: d.Dirty(), SaveFailed: d.saveFailed, Undo: []string{}, Redo: []string{}, Untitled: d.Untitled, EditRevision: d.rev}
}

// adopt takes over a buffer another window opened: lease is this window's
// lease; the document's state is read from the engine.
func (d *Document) adopt(lease uint64, done func(error)) {
	d.Loading = true
	d.enqueue(func(ctx context.Context) func() {
		var st Status
		err := d.backend.Buffer(ctx, d.UID, Request{Lease: lease, Action: "status"}, &st)
		var w Window
		if err == nil {
			d.rev = st.Metadata.Revision
			line := int64(0)
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: lease, Action: "window", Line: &line, Limit: pageUnits, Revision: d.rev}, &w)
		}
		return func() {
			d.Loading = false
			if err != nil {
				d.Err = err.Error()
				done(err)
				return
			}
			d.Lease = lease
			d.Format = st.Format
			d.Binary = st.Format.Encoding == "Binary"
			if st.Path != "" {
				d.Path = st.Path
			}
			d.Meta = st.Metadata
			d.lineCount, d.units, d.dirty = st.Metadata.Lines, st.Metadata.Units, st.Metadata.Dirty
			d.setPage(w)
			done(nil)
		}
	})
}

// fromSnapshot makes a document for a buffer another window held.
func (e *Editor) fromSnapshot(s DocSnapshot) *Document {
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.UID, d.ID, d.Path, d.Source = s.UID, s.ID, s.Path, s.Source
	d.Kind, d.SessionID, d.Revision, d.ConnectionID = s.Binding.Kind, s.Binding.SessionID, s.Binding.Revision, s.Binding.ConnectionID
	d.Untitled, d.saveFailed = s.Untitled, s.SaveFailed
	d.Format = Format{Encoding: s.Encoding, EOL: s.EOL, BOM: s.BOM}
	d.Loading = true
	return d
}

// windowSync keeps this window's side of the moves.
type windowSync struct {
	e  *Editor
	sh *app.Shell
	// self is this window's view id ("" in the main window).
	self      string
	available bool
	mu        sync.Mutex
	outgoing  map[string][]*Document
	handled   map[string]bool
	// closeAfter closes the detached window once its documents are back.
	closeAfter bool
	sending    int
	stop       chan struct{}
	// views, incoming and err: the other windows, receives in progress and
	// the last problem (Move / merge); instance is the engine's instance.
	views    []viewInfo
	incoming int
	err      string
	instance string
	every    time.Duration
}

func newWindowSync(e *Editor, sh *app.Shell, self string) *windowSync {
	return &windowSync{e: e, sh: sh, self: self, outgoing: map[string][]*Document{}, handled: map[string]bool{}, stop: make(chan struct{}), every: 500 * time.Millisecond}
}

// start polls the registry until stopped.
func (w *windowSync) start() {
	go func() {
		t := time.NewTicker(w.every)
		defer t.Stop()
		for {
			w.poll()
			select {
			case <-w.stop:
				return
			case <-t.C:
			}
		}
	}()
}

// onUI runs fn on the window thread and waits for it.
func (w *windowSync) onUI(fn func()) {
	done := make(chan struct{})
	w.e.post(func() { fn(); close(done) })
	select {
	case <-done:
	case <-w.stop:
	}
}

func (w *windowSync) call(method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return w.e.backend.Views(ctx, method, path, body, out)
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// canMove is canTransfer of the page.
func (e *Editor) canMove(list []*Document) string {
	if e.cmp != nil {
		return "Close the document comparison first."
	}
	for _, d := range list {
		switch {
		case d.Loading || d.locked || d.frozen || d.Busy():
			return "Wait for document loading, saving or another move to finish."
		case d.Kind == "ftp":
			return "FTP documents must stay with the connection in the main workspace."
		}
	}
	return ""
}

// move offers list to destination ("new", "main" or a view id).
func (w *windowSync) move(list []*Document, destination string, done func(error)) {
	e := w.e
	if !w.available {
		done(errors.New("Native editor windows are unavailable in this mode."))
		return
	}
	if msg := e.canMove(list); msg != "" {
		done(errors.New(msg))
		return
	}
	batch := Batch{Active: list[0].UID}
	leases := map[string]uint64{}
	for _, d := range list {
		batch.Documents = append(batch.Documents, d.snapshot())
		leases[d.UID] = d.Lease
		if d == e.active {
			batch.Active = d.UID
		}
		d.frozen = true
	}
	id := randomID()
	w.mu.Lock()
	w.outgoing[id] = list
	w.sending++
	w.mu.Unlock()
	e.setMessage("Moving documents; the original tabs are protected until the receiving window acknowledges them.", false)
	e.refresh()
	go func() {
		var info transferInfo
		err := w.call("POST", "/transfers", map[string]any{"id": id, "destination": destination, "batch": batch, "leases": leases}, &info)
		w.onUI(func() {
			w.mu.Lock()
			w.sending--
			w.mu.Unlock()
			if err != nil {
				w.mu.Lock()
				delete(w.outgoing, id)
				w.mu.Unlock()
				for _, d := range list {
					d.frozen = false
				}
				e.setMessage("The move was rejected. Original documents remain here. "+err.Error(), true)
				e.refresh()
				done(err)
				return
			}
			w.outgoing1(info)
			done(nil)
		})
	}()
}

// outgoing1 applies the registry's state of one of this window's moves.
func (w *windowSync) outgoing1(t transferInfo) {
	e := w.e
	w.mu.Lock()
	list, ok := w.outgoing[t.ID]
	w.mu.Unlock()
	if !ok {
		return
	}
	switch t.State {
	case "offered":
		return
	case "accepted":
		for _, d := range list {
			d.moved = true
			e.drop(d)
		}
		e.setMessage(fmt.Sprintf("Moved %d document(s) to another editor window.", len(list)), false)
		go func() { _ = w.call("POST", "/transfers/"+t.ID+"/complete", map[string]any{}, nil) }()
	default:
		for _, d := range list {
			d.frozen = false
		}
		msg := t.Error
		if msg == "" {
			msg = "The move did not finish."
		}
		e.setMessage(msg+" Original documents remain here.", true)
	}
	w.mu.Lock()
	delete(w.outgoing, t.ID)
	w.mu.Unlock()
	e.refresh()
}

// busy reports a move whose offer has not been answered yet.
func (w *windowSync) busy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sending > 0
}

// poll reads the registry and applies it.
func (w *windowSync) poll() {
	var st viewsState
	if err := w.call("GET", "/current", nil, &st); err != nil {
		return
	}
	w.onUI(func() {
		w.available = st.Available
		w.views, w.instance = st.Views, st.Instance
		w.incoming = 0
		for _, t := range st.Incoming {
			if !w.handled[t.ID] {
				w.incoming++
			}
		}
		defer w.e.syncWindowButtons()
		if w.self == "" {
			w.e.syncExplorerRequests(st.ExplorerRequests)
			w.e.syncSavedRequests(st.SavedConnectionRequests)
		}
		for _, t := range st.Outgoing {
			w.outgoing1(t)
		}
	})
	for _, t := range st.Incoming {
		if t.Batch == nil || w.handled[t.ID] {
			continue
		}
		w.handled[t.ID] = true
		w.receive(t)
	}
	if w.self == "" && len(st.Recovery) > 0 {
		w.onUI(func() { w.recover(st.Recovery, st.Owned) })
	}
	w.mu.Lock()
	idle := len(w.outgoing) == 0
	w.mu.Unlock()
	if w.closeAfter && idle {
		empty := false
		w.onUI(func() { empty = len(w.e.docs) == 0 })
		if empty && w.call("POST", "/current/release", map[string]any{}, nil) == nil {
			w.closeAfter = false
			w.onUI(func() {
				w.e.closing = true
				if w.sh != nil && w.sh.ForceClose != nil {
					w.sh.ForceClose()
				}
			})
		}
	}
}

// receive stages an offered move, accepts it and opens its documents.
func (w *windowSync) receive(t transferInfo) {
	e := w.e
	var staged []*Document
	refused := ""
	w.onUI(func() {
		if e.closing {
			refused = "The receiving editor is closing."
			return
		}
		if len(e.docs)+len(t.Batch.Documents) > 12 {
			refused = "Close an editor tab before receiving more documents (12 per window)."
			return
		}
		for _, s := range t.Batch.Documents {
			for _, d := range e.docs {
				if d.UID == s.UID {
					refused = "The receiving editor already owns this document."
					return
				}
			}
			staged = append(staged, e.fromSnapshot(s))
		}
	})
	if refused != "" {
		w.onUI(func() {
			e.setMessage("Could not receive documents: "+refused+" The source retains them until the move expires.", true)
		})
		return
	}
	var info transferInfo
	if err := w.call("POST", "/transfers/"+t.ID+"/accept", map[string]any{}, &info); err != nil {
		w.onUI(func() { e.setMessage("Could not receive documents: "+err.Error(), true) })
		return
	}
	w.onUI(func() {
		var first *Document
		for _, d := range staged {
			d := d
			e.add(d)
			if d.UID == t.Batch.Active {
				first = d
			}
			d.adopt(info.Leases[d.UID], func(err error) {
				if err != nil {
					e.setMessage("Could not read "+d.Name()+": "+err.Error(), true)
				}
				e.refresh()
			})
		}
		if first != nil {
			e.activate(first)
		}
		e.setMessage("Documents received with their position and unsaved changes intact.", false)
		if w.sh != nil && w.sh.View() == nil {
			w.sh.Show("editor")
		}
		e.refresh()
	})
}

// recover reopens documents of an editor window whose process exited.
func (w *windowSync) recover(list []DocSnapshot, owned map[string]uint64) {
	e := w.e
	n := 0
	for _, s := range list {
		have := false
		for _, d := range e.docs {
			have = have || d.UID == s.UID
		}
		if have || owned[s.UID] == 0 || len(e.docs) >= 12 {
			continue
		}
		d := e.fromSnapshot(s)
		e.add(d)
		d.adopt(owned[s.UID], func(error) { e.refresh() })
		n++
	}
	if n > 0 {
		e.setMessage("Recovered the documents of an editor window that closed unexpectedly.", false)
	}
}

// beforeViewClose returns a detached window's documents to the main window
// first; the window closes once they are acknowledged.
func (w *windowSync) beforeViewClose() bool {
	e := w.e
	if e.closing {
		return true
	}
	if len(e.docs) == 0 {
		go func() {
			if w.call("POST", "/current/release", map[string]any{}, nil) == nil {
				w.onUI(func() {
					e.closing = true
					if w.sh != nil && w.sh.ForceClose != nil {
						w.sh.ForceClose()
					}
				})
			}
		}()
		return false
	}
	w.move(append([]*Document(nil), e.docs...), "main", func(err error) {
		if err != nil {
			e.setMessage(err.Error(), true)
			return
		}
		w.closeAfter = true
		e.setMessage("Returning all documents to the main workspace; this window closes only after ownership is acknowledged.", false)
	})
	return false
}

// moveToWindow is the tab menu's Move to separate window.
func (e *Editor) moveToWindow(d *Document) {
	if e.win == nil {
		return
	}
	e.win.move([]*Document{d}, "new", func(err error) {
		if err != nil {
			e.setMessage(err.Error(), true)
		}
	})
}
