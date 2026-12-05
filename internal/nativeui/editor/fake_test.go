package editor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/editorbuffer"
)

// fakeBackend answers the buffer route's actions with real editorbuffer
// buffers, as editor_disk.go does, without HTTP.
type fakeBackend struct {
	mu    sync.Mutex
	docs  map[string]*fakeDoc
	edits int
	delay time.Duration
}

type fakeDoc struct {
	imp   *editorbuffer.Imported
	path  string
	lease uint64
}

func newFake() *fakeBackend { return &fakeBackend{docs: map[string]*fakeDoc{}} }

func (f *fakeBackend) Open(ctx context.Context, id Identity, mode string) (uint64, error) {
	var imp *editorbuffer.Imported
	var err error
	if mode == "draft" {
		imp, err = editorbuffer.Import(ctx, strings.NewReader(""), "", nil)
		if imp != nil {
			imp.Format = editorbuffer.Format{Encoding: id.Encoding, EOL: id.EOL}
		}
	} else {
		var file *os.File
		file, err = os.Open(id.Path)
		if err == nil {
			defer file.Close()
			imp, err = editorbuffer.Import(ctx, file, "", nil)
		}
	}
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.docs[id.UID] = &fakeDoc{imp: imp, path: id.Path, lease: 1}
	return 1, nil
}

func roundTrip(v any, out any) error {
	if out == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (f *fakeBackend) Buffer(ctx context.Context, uid string, req Request, out any) error {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	d := f.docs[uid]
	f.mu.Unlock()
	if d == nil || req.Lease != d.lease {
		return errors.New("lease")
	}
	b := d.imp.Buffer
	switch req.Action {
	case "status":
		return roundTrip(map[string]any{"loading": false, "metadata": b.Metadata(), "format": d.imp.Format, "path": d.path}, out)
	case "window":
		var w editorbuffer.Window
		var err error
		if req.Line != nil {
			w, err = b.WindowAtLine(*req.Line, req.Limit)
		} else if req.Align {
			w, err = b.WindowNear(req.Start, req.Limit)
		} else {
			w, err = b.Window(req.Start, req.Limit)
		}
		if err != nil {
			return err
		}
		return roundTrip(w, out)
	case "edit":
		f.mu.Lock()
		f.edits++
		f.mu.Unlock()
		m, err := b.Edit(req.Revision, req.From, req.To, req.Text)
		if err != nil {
			return err
		}
		return roundTrip(m, out)
	case "undo", "redo":
		m, err := b.History(req.Revision, req.Action == "redo")
		if err != nil {
			return err
		}
		return roundTrip(m, out)
	case "save":
		s, err := b.Snapshot()
		if err != nil {
			return err
		}
		defer s.Close()
		path := d.path
		if req.Path != "" {
			path = req.Path
		}
		file, err := os.Create(path)
		if err != nil {
			return err
		}
		format := editorbuffer.Format{Encoding: req.Format.Encoding, BOM: req.Format.BOM, EOL: req.Format.EOL}
		if err = s.Encode(ctx, file, format); err != nil {
			file.Close()
			return err
		}
		file.Close()
		d.path = path
		d.imp.Format = format
		return roundTrip(map[string]any{"metadata": s.MarkSaved(), "path": path}, out)
	}
	return errors.New("unsupported " + req.Action)
}

func (f *fakeBackend) Release(ctx context.Context, uid string, lease uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := f.docs[uid]; d != nil {
		d.imp.Buffer.Close()
		delete(f.docs, uid)
	}
	return nil
}

// loop plays the window thread: posted functions run when pumped.
type loop struct{ ch chan func() }

func newLoop() *loop                 { return &loop{ch: make(chan func(), 4096)} }
func (l *loop) post(f func())        { l.ch <- f }
func (l *loop) pump(t *testing.T, until func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !until() {
		select {
		case f := <-l.ch:
			f()
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}

// engineText reads the whole document from the engine.
func (f *fakeBackend) engineText(uid string) string {
	f.mu.Lock()
	d := f.docs[uid]
	f.mu.Unlock()
	m := d.imp.Buffer.Metadata()
	var b strings.Builder
	for at := int64(0); at < m.Units; {
		w, err := d.imp.Buffer.Window(at, int(min(m.Units-at, editorbuffer.MaxWindowUnits)))
		if err != nil || w.Text == "" {
			break
		}
		b.WriteString(w.Text)
		at += u16len(w.Text)
	}
	return b.String()
}
