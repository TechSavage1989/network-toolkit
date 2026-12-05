package editor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/editorbuffer"
	"networktoolkit/internal/texttools"
)

// fakeBackend answers the buffer route's actions with real editorbuffer
// buffers, as editor_disk.go does, without HTTP.
type fakeBackend struct {
	mu      sync.Mutex
	docs    map[string]*fakeDoc
	edits   int
	delay   time.Duration
	jobs    map[string]*fakeJob
	nextJob int
	history map[string][]string
	maps    int
	tools   int
	opened  []Identity
	remotes []map[string]any
	cmp     *fakeCompare
	views   *fakeViews
}

// fakeJob is a finished background search.
type fakeJob struct {
	state   map[string]any
	results *editorbuffer.Results
}

type fakeDoc struct {
	imp   *editorbuffer.Imported
	path  string
	lease uint64
}

func newFake() *fakeBackend {
	return &fakeBackend{docs: map[string]*fakeDoc{}, jobs: map[string]*fakeJob{}, history: map[string][]string{}}
}

func (f *fakeBackend) Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error) {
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
	f.opened = append(f.opened, id)
	f.remotes = append(f.remotes, remote)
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
	case "tool-start":
		return f.toolStart(b, req, out)
	case "tool-status", "tool-cancel":
		f.mu.Lock()
		job := f.jobs[req.Job]
		f.tools++
		f.mu.Unlock()
		if job == nil {
			return errors.New("This text tool is no longer running.")
		}
		if req.Action == "tool-cancel" {
			return roundTrip(map[string]any{"ok": true}, out)
		}
		return roundTrip(job.state, out)
	case "map":
		f.mu.Lock()
		f.maps++
		f.mu.Unlock()
		v, err := b.MapSamples(req.Limit, int(req.Size), req.Kind == "offsets", req.From, req.To)
		if err != nil {
			return err
		}
		return roundTrip(v, out)
	case "find", "find-matches", "find-start", "replace-text":
		return f.find(ctx, d, req, out)
	}
	return errors.New("unsupported " + req.Action)
}

func search(q *Search) editorbuffer.Search {
	if q == nil {
		return editorbuffer.Search{}
	}
	return editorbuffer.Search{Query: q.Query, Regex: q.Regex, MatchCase: q.MatchCase, WholeWord: q.WholeWord, DotAll: q.DotAll}
}

func within(w *[2]int64) (int64, int64) {
	if w == nil {
		return 0, -1
	}
	return w[0], w[1]
}

// find answers the Find window's buffer actions as editor_find.go does;
// background searches finish before the start is answered.
func (f *fakeBackend) find(ctx context.Context, d *fakeDoc, req Request, out any) error {
	b := d.imp.Buffer
	s, err := b.Snapshot()
	if err != nil {
		return err
	}
	q := search(req.Search)
	from, to := within(req.Within)
	switch req.Action {
	case "find":
		defer s.Close()
		m, err := s.FindNext(ctx, q, req.At, from, to, req.Backwards, req.Wrap)
		if err != nil {
			return err
		}
		return roundTrip(m, out)
	case "find-matches":
		defer s.Close()
		hits, more, err := s.Matches(ctx, q, req.From, req.To, from, to, 20000)
		if err != nil {
			return err
		}
		return roundTrip(map[string]any{"hits": hits, "more": more, "revision": s.Revision}, out)
	case "replace-text":
		defer s.Close()
		if s.Revision != req.Revision {
			return editorbuffer.ErrRevision
		}
		text, found, err := s.ReplaceTextFor(ctx, q, req.Replace, req.From, req.To)
		if err != nil {
			return err
		}
		return roundTrip(map[string]any{"found": found, "text": text}, out)
	}
	job := &fakeJob{}
	state := map[string]any{"kind": req.Kind, "revision": s.Revision, "state": "done"}
	switch req.Kind {
	case "count":
		n, e := s.Count(ctx, q, from, to, nil)
		state["count"], err = n, e
	case "all":
		job.results = editorbuffer.NewResults("")
		n, e := s.FindAll(ctx, q, from, to, job.results.Add, nil)
		state["count"], err = n, e
	case "mark":
		n, lines, more, e := s.Mark(ctx, q, from, to, 100000, nil)
		state["count"], state["lines"], state["more"], err = n, lines, more, e
	case "copy":
		marks := []editorbuffer.MarkSearch{{Search: q, Within: req.Within}}
		if len(req.Marks) > 0 {
			marks = nil
			for _, m := range req.Marks {
				marks = append(marks, editorbuffer.MarkSearch{Search: search(&m.Search), Within: m.Within})
			}
		}
		text, n, e := s.MarkedText(ctx, marks, req.Separator, 1<<26)
		state["count"], state["text"], err = n, text, e
	case "replace":
		if s.Revision != req.Revision {
			s.Close()
			return editorbuffer.ErrRevision
		}
		before := s.Units()
		staged, e := s.ReplaceAllIn(ctx, q, req.Replace, from, to, nil)
		s.Close()
		if e != nil {
			return e
		}
		meta, e := staged.Commit()
		if e != nil {
			return e
		}
		if to < 0 {
			to = before
		}
		state["metadata"], state["count"], state["from"], state["to"] = meta, staged.Count, from, to+meta.Units-before
	default:
		s.Close()
		return errors.New("Unsupported Find request.")
	}
	if req.Kind != "replace" {
		s.Close()
	}
	if err != nil {
		state["state"], state["error"] = "failed", err.Error()
	}
	f.mu.Lock()
	f.nextJob++
	id := "job" + strconv.Itoa(f.nextJob)
	job.state = state
	f.jobs[id] = job
	f.mu.Unlock()
	return roundTrip(map[string]any{"job": id, "revision": state["revision"]}, out)
}

func (f *fakeBackend) Find(ctx context.Context, req FindRequest, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch req.Action {
	case "history":
		return roundTrip(map[string]any{"find": f.history["find"], "replace": f.history["replace"]}, out)
	case "remember":
		f.history[req.List] = append([]string{req.Value}, f.history[req.List]...)
		return roundTrip(map[string]any{"ok": true}, out)
	case "check":
		if e := editorbuffer.CheckPattern(req.Search.Query); e != nil {
			return roundTrip(map[string]any{"ok": false, "error": e.Message, "at": e.Offset}, out)
		}
		return roundTrip(map[string]any{"ok": true}, out)
	}
	job := f.jobs[req.Job]
	if job == nil {
		return errors.New("This search is no longer available.")
	}
	state := map[string]any{}
	for k, v := range job.state {
		state[k] = v
	}
	if job.results != nil {
		state["rows"], state["hits"] = job.results.Size()
	}
	switch req.Action {
	case "release":
		delete(f.jobs, req.Job)
		return roundTrip(map[string]any{"ok": true}, out)
	case "cancel":
		return roundTrip(map[string]any{"ok": true}, out)
	case "page":
		rows, err := job.results.Page(req.Start, req.Limit)
		if err != nil {
			return err
		}
		state["start"], state["items"] = req.Start, rows
	}
	return roundTrip(state, out)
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

func newLoop() *loop          { return &loop{ch: make(chan func(), 4096)} }
func (l *loop) post(f func()) { l.ch <- f }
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

// toolStart runs a text tool at once (runTool of editor_text_tools.go,
// without the background job).
func (f *fakeBackend) toolStart(b *editorbuffer.Buffer, req Request, out any) error {
	tool, ok := texttools.Lookup(req.Tool)
	if !ok {
		return texttools.ErrUnknownTool
	}
	var opts texttools.Options
	if req.Options != nil {
		opts = texttools.Options{Separator: req.Options.Separator, KeepSeparator: req.Options.KeepSeparator, Indent: req.Options.Indent}
	}
	state := map[string]any{"state": "done"}
	position := func(at int64) (int64, int64) {
		w, _ := b.WindowNear(at, 1)
		return w.Line, w.Column
	}
	from, to, scope := req.From, req.To, "selection"
	fail := func(err error) {
		state["state"], state["error"] = "failed", err.Error()+" Nothing was changed."
		var pe *texttools.PositionError
		if errors.As(err, &pe) {
			line, col := position(from + pe.Offset)
			state["error"] = pe.Message + " (line " + strconv.FormatInt(line+1, 10) + ", column " + strconv.FormatInt(col+1, 10) + ") Nothing was changed."
			if pe.Before && pe.Offset > 0 {
				state["partial"] = map[string]any{"from": from, "to": from + pe.Offset, "line": line + 1, "column": col + 1, "scope": scope}
			}
		}
	}
	run := func() {
		s, err := b.Snapshot()
		if err != nil {
			fail(err)
			return
		}
		if s.Revision != req.Revision {
			s.Close()
			fail(editorbuffer.ErrRevision)
			return
		}
		if from == to {
			from, to, scope = 0, s.Units(), "document"
		} else if tool.Lines {
			if from, to, err = s.LineRange(from, to); err != nil {
				s.Close()
				fail(err)
				return
			}
		}
		var count int64
		staged, err := s.Rewrite(context.Background(), from, to, tool.Rewrite, func(src *editorbuffer.RangeSource, out editorbuffer.Edits) (bool, error) {
			r, err := texttools.Run(context.Background(), tool.ID, opts, src, out, texttools.Env{Dir: b.ScratchDir()})
			count = r.Count
			return r.Changed, err
		})
		s.Close()
		if err != nil {
			fail(err)
			return
		}
		defer staged.Abort()
		meta, err := staged.Commit()
		if err != nil {
			fail(err)
			return
		}
		state["metadata"], state["changed"], state["count"], state["from"], state["to"], state["scope"] = meta, staged.Count > 0, count, from, from+staged.Units, scope
	}
	run()
	f.mu.Lock()
	f.nextJob++
	id := "tool" + strconv.Itoa(f.nextJob)
	f.jobs[id] = &fakeJob{state: state}
	f.mu.Unlock()
	return roundTrip(map[string]any{"job": id}, out)
}
