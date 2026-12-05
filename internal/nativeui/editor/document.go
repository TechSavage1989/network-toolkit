package editor

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Pos is a place in the document: a line (from 0) and a UTF-16 column.
type Pos struct{ Line, Col int64 }

// Less orders positions.
func (p Pos) Less(o Pos) bool { return p.Line < o.Line || p.Line == o.Line && p.Col < o.Col }

// pageUnits is how much text one page read asks for (the page's PAGE_UNITS
// is 49,152; the engine allows 128 Ki per window).
const pageUnits = 96 * 1024

// pageMargin is how many lines a page keeps above what is shown.
const pageMargin = 200

// op is one request to the engine, run in order on the document's worker.
type op func(ctx context.Context)

// Document is one open tab. Its fields are read and changed on the window
// thread only; the worker goroutine talks to the engine and posts results
// back with post.
type Document struct {
	UID, ID string
	Path    string
	Source  string
	Kind    string // binding: "local", "localDraft" or "terminal"
	// SessionID and Revision are a terminal binding's session.
	SessionID string
	// ConnectionID is an SFTP connection of the File Transfer client (kind
	// "sshConnection").
	ConnectionID string
	// remote gives an FTP document's connection settings, asked afresh
	// (off the UI thread) for open, save and reload; it fails once the
	// browser's connection changed.
	remote func() (map[string]any, error)
	// saveFailed is set by a failed save until the next one succeeds.
	saveFailed bool
	Revision   uint64
	// afterSave runs after each save (the SFTP sidebar lists its folder again).
	afterSave func()
	Untitled  bool
	Lease     uint64
	Format    Format
	// Meta is the engine's metadata after the last answered request.
	Meta Metadata

	// The page: whole lines first .. first+len(lines)-1, the first starting
	// at offset start. atEnd is set when the last line is the document's last.
	lines []string
	first int64
	start int64
	atEnd bool
	// loaded is false until the first page arrives.
	loaded bool
	// Local totals, kept current by local edits before the engine answers.
	lineCount int64
	units     int64
	dirty     bool

	Loading bool
	Err     string
	// Binary documents are shown read-only (ErrBinary in the engine).
	Binary bool
	// Language is the language chosen in the Language list ("" Auto).
	Language string
	// syntaxLang is a network language recognized once (the disk view's
	// diskSyntaxLanguage); detected is the last recognition of the page.
	syntaxLang    string
	detected      string
	detectedSeq   uint64
	detectedFirst int64
	detectedLines int

	// View state kept per document (selection and scroll).
	Caret, Anchor Pos
	ScrollY       float64
	ScrollX       float64
	// The wrapped view's top: a line and how far the view is past its top
	// (padTop included).
	wrapLine int64
	wrapPx   float64

	backend Backend
	post    func(func())
	ops     chan op
	ctx     context.Context
	cancel  context.CancelFunc
	// seq counts local edits; a page read started before the latest edit is stale.
	seq      uint64
	wanted   int64 // line a page read was asked around (-1 none)
	reading  bool
	pending  int // requests not yet answered
	onChange func()
	// rev is the revision the worker sends with the next request.
	rev uint64
	// locked refuses edits while Replace All runs in the engine.
	locked bool
	// formatting is set while Format document runs (d.formatting).
	formatting bool
	// frozen refuses edits while the document moves to another window;
	// moved means another window owns its buffer now (never released here).
	frozen, moved bool
	// onEdit follows each local edit: the lines [line, line+removed] became
	// [line, line+inserted] and [from, to) became length units (from < 0:
	// an edit whose place is not known, such as Undo).
	onEdit func(line, removed, inserted, from, to, length int64)
}

// NewUID returns a version 4 UUID, the engine's document identity.
func NewUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Name is the tab's file name.
func (d *Document) Name() string {
	n := filepath.Base(strings.ReplaceAll(d.Path, "\\", "/"))
	if n == "" || n == "." || n == "/" {
		return "Untitled"
	}
	return n
}

// Dirty reports unsaved changes, counting edits the engine has not answered yet.
func (d *Document) Dirty() bool { return d.dirty }

// Lines is the document's line count.
func (d *Document) Lines() int64 {
	if d.lineCount < 1 {
		return 1
	}
	return d.lineCount
}

// Units is the document's length in UTF-16 units.
func (d *Document) Units() int64 { return d.units }

// Busy reports requests still on their way.
func (d *Document) Busy() bool { return d.pending > 0 }

func newDocument(b Backend, post func(func()), onChange func()) *Document {
	ctx, cancel := context.WithCancel(context.Background())
	d := &Document{UID: NewUID(), backend: b, post: post, ops: make(chan op, 4096), ctx: ctx, cancel: cancel, wanted: -1, onChange: onChange, Kind: "local", Format: Format{Encoding: "UTF-8", EOL: defaultEOL()}}
	go d.work()
	return d
}

func (d *Document) work() {
	for {
		select {
		case <-d.ctx.Done():
			return
		case f := <-d.ops:
			f(d.ctx)
		}
	}
}

// enqueue runs f on the worker; done runs on the window thread afterwards.
func (d *Document) enqueue(f func(ctx context.Context) func()) {
	d.pending++
	d.ops <- func(ctx context.Context) {
		done := f(ctx)
		d.post(func() {
			d.pending--
			if done != nil {
				done()
			}
			if d.onChange != nil {
				d.onChange()
			}
		})
	}
}

// identity is the snapshot the engine opens the buffer from.
func (d *Document) identity() Identity {
	eol := d.Format.EOL
	if eol == "" || eol == "Mixed" {
		eol = "LF"
	}
	enc := d.Format.Encoding
	if enc == "" {
		enc = "UTF-8"
	}
	return Identity{ID: d.ID, UID: d.UID, Path: d.Path, Source: d.Source, Binding: Binding{Kind: d.Kind, SessionID: d.SessionID, Revision: d.Revision, ConnectionID: d.ConnectionID}, Encoding: enc, EOL: eol, SavedEOL: eol, SavedEnc: enc, BOM: d.Format.BOM, Untitled: d.Untitled, Undo: []string{}, Redo: []string{}}
}

// remoteDetails is the FTP connection of the document, nil for any other.
func (d *Document) remoteDetails() (map[string]any, error) {
	if d.remote == nil {
		return nil, nil
	}
	return d.remote()
}

// open asks the engine for the buffer, waits until it has read the file and
// reads the first page.
func (d *Document) open(mode string, done func(error)) {
	d.Loading = true
	d.enqueue(func(ctx context.Context) func() {
		remote, err := d.remoteDetails()
		var lease uint64
		if err == nil {
			lease, err = d.backend.Open(ctx, d.identity(), mode, remote)
		}
		var st Status
		if err == nil {
			for {
				err = d.backend.Buffer(ctx, d.UID, Request{Lease: lease, Action: "status"}, &st)
				if err != nil || !st.Loading {
					break
				}
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-time.After(60 * time.Millisecond):
					continue
				}
				break
			}
		}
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
				if done != nil {
					done(err)
				}
				return
			}
			d.Lease = lease
			if mode == "" {
				d.Format = st.Format
			}
			if st.Format.Encoding == "Binary" {
				d.Binary = true
			}
			if st.Path != "" && mode == "" {
				d.Path = st.Path
			}
			d.Meta = st.Metadata
			d.lineCount, d.units, d.dirty = st.Metadata.Lines, st.Metadata.Units, st.Metadata.Dirty
			d.setPage(w)
			if done != nil {
				done(nil)
			}
		}
	})
}

// setPage keeps the whole lines of a window.
func (d *Document) setPage(w Window) {
	text := w.Text
	lines := strings.Split(text, "\n")
	end := w.Start+u16len(text) >= w.Units
	if !end && len(lines) > 1 {
		lines = lines[:len(lines)-1]
	}
	d.lines, d.first, d.start, d.atEnd, d.loaded = lines, w.Line, w.Start-w.Column, end, true
	if w.Column > 0 {
		// A window that started inside a line (never asked for) keeps no text.
		d.loaded = false
	}
	d.Meta = w.Metadata
	d.lineCount, d.units, d.dirty = w.Lines, w.Units, w.Dirty
}

// Line returns the text of line n when it is in the page.
func (d *Document) Line(n int64) (string, bool) {
	if !d.loaded || n < d.first || n >= d.first+int64(len(d.lines)) {
		return "", false
	}
	return d.lines[n-d.first], true
}

// HasLine reports whether line n is in the page.
func (d *Document) HasLine(n int64) bool { _, ok := d.Line(n); return ok }

// offset is the document offset of p when its line is in the page.
func (d *Document) offset(p Pos) (int64, bool) {
	if p.Line == 0 && p.Col == 0 {
		return 0, true
	}
	if !d.HasLine(p.Line) {
		if p.Line >= d.Lines()-1 && d.atEnd == false && p.Col < 0 {
			return d.units, true
		}
		return 0, false
	}
	at := d.start
	for i := d.first; i < p.Line; i++ {
		at += u16len(d.lines[i-d.first]) + 1
	}
	return at + p.Col, true
}

// End is the position after the last character.
func (d *Document) End() Pos {
	last := d.Lines() - 1
	if s, ok := d.Line(last); ok {
		return Pos{last, u16len(s)}
	}
	return Pos{last, -1} // the column is unknown until the line is read
}

// Ensure reads a page around line n when the page does not hold lines
// n-margin .. n+rows+margin/2 (as far as the document goes).
func (d *Document) Ensure(n, rows int64) {
	if d.Lease == 0 || d.Loading {
		return
	}
	lo, hi := max(0, n-pageMargin/4), min(d.Lines()-1, n+rows+pageMargin/4)
	if d.loaded && lo >= d.first && (hi < d.first+int64(len(d.lines)) || d.atEnd) {
		return
	}
	d.read(max(0, n-pageMargin))
}

// read asks for the page starting at line n (one read at a time; the last
// asked-for line wins).
func (d *Document) read(n int64) {
	d.wanted = n
	if d.reading {
		return
	}
	d.reading = true
	seq := d.seq
	d.enqueue(func(ctx context.Context) func() {
		var w Window
		line := n
		err := d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "window", Line: &line, Limit: pageUnits, Revision: d.rev}, &w)
		return func() {
			d.reading = false
			if err == nil && seq == d.seq {
				d.setPage(w)
				d.Err = ""
			} else if err != nil {
				d.Err = err.Error()
			}
			if d.wanted != n || seq != d.seq {
				want := d.wanted
				d.wanted = -1
				if want >= 0 {
					d.read(want)
				}
				return
			}
			d.wanted = -1
		}
	})
}

// reread drops the page and reads it again around line n.
func (d *Document) reread(n int64) {
	d.seq++
	d.read(max(0, n-pageMargin))
}

// Replace changes the text between a and b (in any order) to text, applying
// it to the page at once and sending it to the engine. It returns the
// position after the new text.
func (d *Document) Replace(a, b Pos, text string) (Pos, error) {
	if d.Binary {
		return a, errors.New("This file is not text. It is shown read-only.")
	}
	if d.locked {
		return a, errors.New("Wait for Replace All to finish.")
	}
	if d.frozen {
		return a, errors.New("That document is being moved between windows.")
	}
	if b.Less(a) {
		a, b = b, a
	}
	from, ok1 := d.offset(a)
	to, ok2 := d.offset(b)
	if !ok1 || !ok2 {
		return a, errors.New("Scroll to the text first.")
	}
	text = normalizeNewlines(text)
	d.seq++
	// Apply to the page.
	la, _ := d.Line(a.Line)
	lb, _ := d.Line(b.Line)
	merged := la[:byteAt(la, a.Col)] + text + lb[byteAt(lb, b.Col):]
	parts := strings.Split(merged, "\n")
	i, j := a.Line-d.first, b.Line-d.first
	next := make([]string, 0, len(d.lines)+len(parts))
	next = append(next, d.lines[:i]...)
	next = append(next, parts...)
	next = append(next, d.lines[j+1:]...)
	d.lines = next
	d.lineCount += int64(len(parts)-1) - (b.Line - a.Line)
	d.units += u16len(text) - (to - from)
	d.dirty = true
	last := parts[len(parts)-1]
	end := Pos{a.Line + int64(len(parts)-1), u16len(last) - u16len(lb[byteAt(lb, b.Col):])}
	d.send(from, to, text)
	if d.onEdit != nil {
		d.onEdit(a.Line, b.Line-a.Line, int64(len(parts)-1), from, to, u16len(text))
	}
	return end, nil
}

// send queues one edit; edits reach the engine in the order they were made.
func (d *Document) send(from, to int64, text string) {
	d.enqueue(func(ctx context.Context) func() {
		var m Metadata
		err := d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "edit", Revision: d.rev, From: from, To: to, Text: text}, &m)
		if err == nil {
			d.rev = m.Revision
		}
		return func() {
			if err != nil {
				d.Err = "The edit was not kept: " + err.Error()
				d.reread(d.Caret.Line)
				return
			}
			d.Meta = m
			if d.pending == 0 {
				d.lineCount, d.units, d.dirty = m.Lines, m.Units, m.Dirty
			}
		}
	})
}

// ReplaceOffsets changes a range given by offsets (a selection that reaches
// outside the page, such as Select all of a large file). The page is read
// again afterwards.
func (d *Document) ReplaceOffsets(from, to int64, text string, after func()) {
	if d.Binary || d.locked || d.frozen {
		return
	}
	if d.onEdit != nil {
		d.onEdit(0, 0, 0, -1, -1, 0)
	}
	text = normalizeNewlines(text)
	d.seq++
	d.loaded = false
	d.dirty = true
	d.send(from, to, text)
	d.enqueue(func(context.Context) func() { return after })
	d.reread(0)
}

// History is Undo (redo false) or Redo. done gets the new metadata.
func (d *Document) History(redo bool, done func()) {
	if d.Binary || d.locked || d.frozen {
		return
	}
	if d.onEdit != nil {
		d.onEdit(0, 0, 0, -1, -1, 0)
	}
	d.seq++
	action := "undo"
	if redo {
		action = "redo"
	}
	d.enqueue(func(ctx context.Context) func() {
		var m Metadata
		err := d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: action, Revision: d.rev}, &m)
		if err == nil {
			d.rev = m.Revision
		}
		return func() {
			if err != nil {
				d.Err = err.Error()
			} else {
				d.Meta = m
				d.lineCount, d.units, d.dirty = m.Lines, m.Units, m.Dirty
			}
			d.reread(d.Caret.Line)
			if done != nil {
				done()
			}
		}
	})
}

// CanUndo and CanRedo follow the engine's answer.
func (d *Document) CanUndo() bool { return d.Meta.CanUndo || d.pending > 0 && d.dirty }
func (d *Document) CanRedo() bool { return d.Meta.CanRedo }

// ReadRange reads the text between two offsets (for Copy of a selection
// larger than the page) and gives it to done on the window thread.
func (d *Document) ReadRange(from, to int64, done func(string, error)) {
	d.enqueue(func(ctx context.Context) func() {
		var b strings.Builder
		var err error
		for at := from; at < to && err == nil; {
			var w Window
			n := int(min(to-at, 128*1024))
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "window", Start: at, Limit: n, Align: true, Revision: d.rev}, &w)
			if err == nil {
				if w.Text == "" {
					break
				}
				b.WriteString(w.Text)
				at = w.Start + u16len(w.Text)
			}
		}
		return func() { done(b.String(), err) }
	})
}

// Save writes the document to path ("" for its own) in format.
func (d *Document) Save(path string, format Format, overwrite bool, done func(error)) {
	if d.Binary {
		done(errors.New("This file is not text. It is shown read-only and is never written."))
		return
	}
	d.enqueue(func(ctx context.Context) func() {
		var r SaveResult
		f := format
		remote, err := d.remoteDetails()
		if err == nil {
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "save", Revision: d.rev, Path: path, Format: &f, Overwrite: overwrite, Remote: remote}, &r)
		}
		if err == nil {
			d.rev = r.Metadata.Revision
		}
		return func() {
			d.saveFailed = err != nil
			if err == nil {
				d.Meta = r.Metadata
				d.dirty = d.pending > 0
				if r.Metadata.Revision != 0 || r.Path != "" {
					d.Path = r.Path
				}
				d.Format = format
				if path != "" || d.Untitled {
					// Save As writes a local file: the tab is that file now.
					d.Kind, d.SessionID, d.ConnectionID, d.remote = "local", "", "", nil
					d.Source = "Local computer"
					d.afterSave = nil
				}
				d.Untitled = false
			}
			done(err)
		}
	})
}

// Reload reads the file again (the engine's "reload").
func (d *Document) Reload(done func(error)) {
	d.seq++
	d.enqueue(func(ctx context.Context) func() {
		var st Status
		remote, err := d.remoteDetails()
		if err == nil {
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "reload", Revision: d.rev, Remote: remote}, &st)
		}
		if err == nil {
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "status"}, &st)
			d.rev = st.Metadata.Revision
		}
		return func() {
			if err == nil {
				d.Meta = st.Metadata
				d.Format = st.Format
				d.lineCount, d.units, d.dirty = st.Metadata.Lines, st.Metadata.Units, st.Metadata.Dirty
				d.reread(d.Caret.Line)
			}
			done(err)
		}
	})
}

// Close releases the buffer and stops the worker.
func (d *Document) Close() {
	lease := d.Lease
	if d.moved {
		lease = 0
	}
	d.enqueue(func(ctx context.Context) func() {
		if lease != 0 {
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = d.backend.Release(c, d.UID, lease)
			cancel()
		}
		return func() { d.cancel() }
	})
}

// defaultEOL is a new document's line ending (the page's eol:'LF').
func defaultEOL() string { return "LF" }

// posAt is the position of an offset inside the page.
func (d *Document) posAt(off int64) (Pos, bool) {
	if !d.loaded || off < d.start {
		return Pos{}, false
	}
	at := d.start
	for i, s := range d.lines {
		n := u16len(s)
		if off <= at+n {
			return Pos{d.first + int64(i), off - at}, true
		}
		at += n + 1
	}
	return Pos{}, false
}

// replaced follows a change the engine made itself (Replace All): the new
// metadata, then the page read again; done runs once it is.
func (d *Document) replaced(m *Metadata, done func()) {
	d.seq++
	d.enqueue(func(context.Context) func() {
		if m != nil {
			d.rev = m.Revision
		}
		return func() {
			if m != nil {
				d.Meta = *m
				d.lineCount, d.units, d.dirty = m.Lines, m.Units, m.Dirty
			}
			if d.onEdit != nil {
				d.onEdit(0, 0, 0, -1, -1, 0)
			}
			d.reread(d.Caret.Line)
			if done != nil {
				d.enqueue(func(context.Context) func() { return done })
			}
		}
	})
}
