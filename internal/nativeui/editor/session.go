package editor

// Text Editor session restore (web/assets/editor-session.js and the
// restore half of file-editor.js; the engine side is
// cmd/network-toolkit/editor_session.go). Only the primary workspaces (the
// main window and the standalone Text Editor) keep a session: a metadata
// index, never text, bindings or credentials, plus one kept copy per document
// with unsaved text, streamed by the engine from the document's buffer
// (source "buffer"), so no text passes through this window.
//
// "Reopen files next time" (editorPreferences.restoreSession, default on) is
// shared by every app of the data folder, so it can be off here although an
// earlier run kept unsaved text. Kept text is never left hidden or removed
// unseen: with the setting off, documents with unsaved text still reopen
// once, and records that could not be reopened stay in the session.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
)

const (
	sessionEndpoint  = "/api/editor-session"
	sessionTick      = 3 * time.Second
	sessionRetry     = 15 * time.Second
	sessionWait      = 2 * time.Minute
	sessionTabLimit  = 64
	sessionOpenLimit = 12
	// A large document's background copy is spaced out so writing copies
	// stays a small share of the time spent editing (elapsed × 9).
	sessionSpacing = 9
)

var (
	sessionAbsolute = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|\\\\[^\\/]|/)`)
	sessionLanguage = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)
	sessionHash     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	sessionCopyID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	sessionControls = regexp.MustCompile(`[\x00-\x1f\x7f-\x9f]+`)
)

type sessionBackup struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// sessionTab is a record of the index (editorSessionTab).
type sessionTab struct {
	Kind        string         `json:"kind"`
	Path        string         `json:"path,omitempty"`
	Name        string         `json:"name,omitempty"`
	Origin      string         `json:"origin,omitempty"`
	Language    string         `json:"language,omitempty"`
	Dirty       bool           `json:"dirty"`
	Hash        string         `json:"hash,omitempty"`
	Format      *Format        `json:"format,omitempty"`
	SavedFormat *Format        `json:"savedFormat,omitempty"`
	Backup      *sessionBackup `json:"backup,omitempty"`
	// Exists is reported by the engine's GET for local tabs; never sent back.
	Exists *bool `json:"exists,omitempty"`
}

type sessionIndex struct {
	Version int          `json:"version"`
	Active  int          `json:"active"`
	Tabs    []sessionTab `json:"tabs"`
	Warning string       `json:"warning,omitempty"`
}

// sessionRestore is the open request's "restore" (editorSessionRestore).
type sessionRestore struct {
	Backup string `json:"backup"`
	Hash   string `json:"hash"`
	Format Format `json:"format"`
}

// restoreState is the buffer status's "restore" after a restore open.
type restoreState struct {
	Changed bool `json:"changed"`
	Missing bool `json:"missing"`
}

// sessionStore reaches the engine's session routes. Tests give an
// in-memory one.
type sessionStore interface {
	// Available is /api/status's editorSessionAvailable.
	Available(ctx context.Context) (bool, error)
	Read(ctx context.Context) (sessionIndex, error)
	Write(ctx context.Context, active int, tabs []sessionTab) error
	Delete(ctx context.Context) error
	// Keep writes a kept copy of a disk buffer; it returns the copy and the
	// revision it holds.
	Keep(ctx context.Context, uid string, lease uint64) (sessionBackup, uint64, error)
	// OpenRestore opens a disk buffer from a kept copy (mode "restore").
	OpenRestore(ctx context.Context, id Identity, r sessionRestore) (uint64, error)
}

type engineSessionStore struct{ c *engine.Client }

func (s engineSessionStore) Available(ctx context.Context) (bool, error) {
	var st struct {
		Available bool `json:"editorSessionAvailable"`
	}
	err := s.c.Get(ctx, "/api/status", &st)
	return st.Available, err
}

func (s engineSessionStore) Read(ctx context.Context) (sessionIndex, error) {
	var idx sessionIndex
	err := s.c.Get(ctx, sessionEndpoint, &idx)
	return idx, err
}

func (s engineSessionStore) Write(ctx context.Context, active int, tabs []sessionTab) error {
	return s.c.Do(ctx, "PUT", sessionEndpoint, map[string]any{"version": 1, "active": active, "tabs": tabs}, nil)
}

func (s engineSessionStore) Delete(ctx context.Context) error {
	return s.c.Do(ctx, "DELETE", sessionEndpoint, nil, nil)
}

func (s engineSessionStore) Keep(ctx context.Context, uid string, lease uint64) (sessionBackup, uint64, error) {
	var out struct {
		sessionBackup
		Revision uint64 `json:"revision"`
	}
	err := s.c.Post(ctx, sessionEndpoint+"/backup", map[string]any{"source": "buffer", "uid": uid, "lease": lease}, &out)
	if err == nil && !sessionCopyID.MatchString(out.ID) {
		err = errors.New("The engine did not confirm the kept copy.")
	}
	return out.sessionBackup, out.Revision, err
}

func (s engineSessionStore) OpenRestore(ctx context.Context, id Identity, r sessionRestore) (uint64, error) {
	var out struct {
		Lease uint64 `json:"lease"`
	}
	if err := s.c.Post(ctx, "/api/editor-views/buffers/open", map[string]any{"document": id, "mode": "restore", "restore": r}, &out); err != nil {
		return 0, err
	}
	if out.Lease == 0 {
		return 0, errors.New("the engine did not open the document")
	}
	return out.Lease, nil
}

// keptCopy is a document's last kept copy and the revision it holds.
type keptCopy struct {
	rev  uint64
	ref  sessionBackup
	next time.Time
}

type session struct {
	e       *Editor
	store   sessionStore
	enabled func() bool
	loaded  func() bool
	quit    func()

	// phase: idle, restoring, failed, ready, off, unavailable, closed.
	phase    string
	carried  []sessionTab
	copies   map[*Document]keptCopy
	kept     map[*Document]string // stamp of the document when its record was written
	origin   map[*Document]string // a restored copy of text from elsewhere
	lastSig  string
	lastIdx  string
	running  bool
	draining bool
	retryAt  time.Time
	notified bool // a failed read was reported
	waitFrom time.Time
	closing  bool
	closeSig string
	timer    *time.Timer
}

var (
	sessionsMu sync.Mutex
	sessions   = map[*Editor]*session{}
)

func sessionOf(e *Editor) *session {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	return sessions[e]
}

// StartSession keeps and restores the editor's session in a primary window
// (never in a detached editor window).
func (e *Editor) StartSession(sh *app.Shell) {
	if sh == nil || sh.View() != nil || sh.Engine == nil {
		return
	}
	st := appstate.Of(sh.Engine, appstate.Poster(sh.Post)).State
	s := e.startSession(engineSessionStore{sh.Engine}, st.Loaded, func() {
		if sh.OnQuit != nil {
			sh.OnQuit()
		}
	})
	sh.BeforeClose = append(sh.BeforeClose, s.beforeClose)
}

func (e *Editor) startSession(store sessionStore, loaded func() bool, quit func()) *session {
	s := &session{e: e, store: store, loaded: loaded, quit: quit, phase: "idle", copies: map[*Document]keptCopy{}, kept: map[*Document]string{}, origin: map[*Document]string{}}
	s.enabled = func() bool { return restorePreference(e) }
	sessionsMu.Lock()
	sessions[e] = s
	sessionsMu.Unlock()
	s.waitFrom = time.Now()
	// The close question leaves out what the session kept exactly as it is.
	e.keepForClose = s.keptNow
	s.attempt()
	return s
}

// keptNow lists the documents the session kept exactly as they are now.
func (s *session) keptNow() map[*Document]bool {
	out := map[*Document]bool{}
	for _, d := range s.e.docs {
		if s.e.SessionKept(d) {
			out[d] = true
		}
	}
	return out
}

// restorePreference is editorPreferences.restoreSession (absent = on).
func restorePreference(e *Editor) bool {
	var on bool
	if raw, ok := e.prefMap()["restoreSession"]; ok && json.Unmarshal(raw, &on) == nil {
		return on
	}
	return true
}

func (s *session) later(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { s.e.post(f) })
}

func (s *session) run(work func(ctx context.Context) func()) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		done := work(ctx)
		cancel()
		s.e.post(done)
	}()
}

// attempt waits until the saved settings and the engine are there, then
// restores once.
func (s *session) attempt() {
	if s.phase != "idle" {
		return
	}
	retry := func() {
		if time.Since(s.waitFrom) < sessionWait {
			s.later(250*time.Millisecond, s.attempt)
		}
	}
	if s.loaded != nil && !s.loaded() {
		retry()
		return
	}
	s.phase = "checking"
	s.run(func(ctx context.Context) func() {
		ok, err := s.store.Available(ctx)
		return func() {
			if s.phase != "checking" {
				return
			}
			s.phase = "idle"
			switch {
			case err != nil:
				retry()
			case !ok:
				s.phase = "unavailable"
			default:
				s.restore()
			}
		}
	})
}

func (s *session) startTimer() {
	if s.timer == nil && s.phase != "closed" {
		s.timer = s.later(sessionTick, func() {
			s.timer = nil
			s.tick()
			s.startTimer()
		})
	}
}

// stop ends keeping (tests; a closed window).
func (s *session) stop() {
	s.phase = "closed"
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// ---- What is kept ----

func sessionLabel(text string, limit int) string {
	t := strings.TrimSpace(sessionControls.ReplaceAllString(text, " "))
	if r := []rune(t); len(r) > limit {
		t = string(r[:limit])
	}
	return t
}

func (s *session) kindOf(d *Document) string {
	switch {
	case s.origin[d] != "":
		return "copy"
	case !d.Untitled && d.Kind == "local" && sessionAbsolute.MatchString(d.Path):
		return "local"
	case d.Untitled:
		return "untitled"
	}
	return "copy"
}

func sessionName(d *Document) string {
	if n := sessionLabel(d.Name(), 255); n != "" && n != "Untitled" {
		return n
	}
	return "Untitled.txt"
}

func (s *session) originOf(d *Document) string {
	o := s.origin[d]
	if o == "" {
		var parts []string
		for _, p := range []string{d.Source, d.Path} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		o = strings.Join(parts, " · ")
	}
	if o = sessionLabel(o, 1024); o == "" {
		o = "another location"
	}
	return o
}

func languageOf(d *Document) string {
	if sessionLanguage.MatchString(d.Language) {
		return d.Language
	}
	return ""
}

// stamp changes whenever what the record or the kept copy says changes.
func stamp(d *Document) string {
	return fmt.Sprintf("%d|%t|%s|%t|%s|%s|%s", d.Meta.Revision, d.Dirty(), d.Format.Encoding, d.Format.BOM, d.Format.EOL, d.Path, d.Language)
}

func (s *session) signature() string {
	var b strings.Builder
	active := ""
	if s.e.active != nil {
		active = s.e.active.UID
	}
	fmt.Fprintf(&b, "%s|%d", active, len(s.carried))
	for _, d := range s.e.docs {
		fmt.Fprintf(&b, ";%s|%s|%t|%t", d.UID, stamp(d), d.Busy(), d.Loading)
	}
	return b.String()
}

// sessionRow is one open tab's record and what keeping it needs.
type sessionRow struct {
	d      *Document
	tab    sessionTab
	keep   bool
	uid    string
	lease  uint64
	rev    uint64
	prev   *sessionBackup
	reuse  bool
	skip   bool // cannot be copied now: the previous copy stays
	stamp  string
	next   time.Time
	err    error
	stale  bool
	copied uint64
	ref    *sessionBackup
}

// plan lists the records of the open tabs, in tab order. Clean remote
// documents and blank, untouched new documents have nothing to keep.
func (s *session) plan(final bool) []*sessionRow {
	var rows []*sessionRow
	for _, d := range s.e.docs {
		kind := s.kindOf(d)
		r := &sessionRow{d: d, uid: d.UID, lease: d.Lease, rev: d.Meta.Revision, stamp: stamp(d)}
		r.tab = sessionTab{Kind: kind, Language: languageOf(d)}
		f := d.Format
		switch kind {
		case "local":
			r.tab.Path = d.Path
			if d.Dirty() {
				r.keep, r.tab.Dirty, r.tab.Format = true, true, &f
			}
		case "untitled":
			if !d.Dirty() && d.Units() == 0 {
				continue
			}
			r.keep, r.tab.Dirty, r.tab.Name, r.tab.Format = true, true, sessionName(d), &f
		default:
			if !d.Dirty() {
				continue
			}
			r.keep, r.tab.Dirty, r.tab.Name, r.tab.Origin, r.tab.Format = true, true, sessionName(d), s.originOf(d), &f
		}
		if r.keep {
			if c, ok := s.copies[d]; ok {
				ref := c.ref
				r.prev = &ref
				r.next = c.next
				settled := !d.Busy()
				r.reuse = settled && c.rev == d.Meta.Revision || !final && time.Now().Before(c.next)
				r.stale = !settled || c.rev != d.Meta.Revision
			}
			if d.Loading || d.Lease == 0 || d.Binary || d.Busy() {
				r.skip, r.stale = true, true
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// save writes the kept copies that changed and then the index. Saves never
// overlap; done (optional) gets the first error.
func (s *session) save(final bool, done func(error)) {
	if s.phase != "ready" {
		if done != nil {
			done(nil)
		}
		return
	}
	if s.running {
		s.later(50*time.Millisecond, func() { s.save(final, done) })
		return
	}
	s.running = true
	rows, sig, lastIdx := s.plan(final), s.signature(), s.lastIdx
	activeDoc, carried := s.e.active, append([]sessionTab(nil), s.carried...)
	active := -1
	for i, r := range rows {
		if r.d == activeDoc {
			active = i
		}
	}
	s.run(func(ctx context.Context) func() {
		for _, r := range rows {
			if !r.keep {
				continue
			}
			if r.skip || r.reuse {
				r.ref = r.prev
				continue
			}
			if r.tab.Kind == "local" {
				var st Status
				if err := r.d.backend.Buffer(ctx, r.uid, Request{Lease: r.lease, Action: "status"}, &st); err != nil {
					r.err, r.ref, r.stale = err, r.prev, true
					continue
				}
				if sessionHash.MatchString(st.Hash) {
					r.tab.Hash = st.Hash
				}
				sf := st.Format
				r.tab.SavedFormat = &sf
			}
			started := time.Now()
			ref, rev, err := s.store.Keep(ctx, r.uid, r.lease)
			if err != nil {
				r.err, r.ref, r.stale = err, r.prev, true
				continue
			}
			r.ref, r.copied, r.next = &ref, rev, time.Now().Add(time.Since(started)*sessionSpacing)
			if rev != r.rev {
				r.stale = true
			}
		}
		var tabs []sessionTab
		at := -1
		for i, r := range rows {
			if r.keep {
				if r.ref == nil {
					continue
				}
				r.tab.Backup = r.ref
			}
			if i == active {
				at = len(tabs)
			}
			tabs = append(tabs, r.tab)
		}
		for _, c := range carried {
			if len(tabs) < sessionTabLimit {
				tabs = append(tabs, c)
			}
		}
		if tabs == nil {
			tabs = []sessionTab{}
		}
		b, _ := json.Marshal(sessionIndex{Version: 1, Active: at, Tabs: tabs})
		idx := string(b)
		var err error
		if idx != lastIdx {
			err = s.store.Write(ctx, at, tabs)
		}
		return func() {
			s.running = false
			if err != nil {
				// A refused index (a kept copy removed meanwhile) makes every
				// document write a fresh copy next time.
				for d := range s.copies {
					delete(s.copies, d)
				}
				s.lastSig, s.retryAt = "", time.Now().Add(sessionRetry)
				if final {
					s.e.setMessage("Open files could not be kept for next time: "+err.Error(), true)
				}
				if done != nil {
					done(err)
				}
				return
			}
			s.lastIdx = idx
			stale := false
			var failed []string
			var first error
			for _, r := range rows {
				if r.err != nil {
					failed = append(failed, sessionName(r.d))
					if first == nil {
						first = r.err
					}
				}
				if r.stale {
					stale = true
				}
				if r.keep && r.ref != nil && !r.skip && !r.reuse && r.err == nil {
					s.copies[r.d] = keptCopy{rev: r.copied, ref: *r.ref, next: r.next}
				}
				if (!r.keep || r.ref != nil) && !r.stale {
					s.kept[r.d] = r.stamp
				}
			}
			if stale {
				s.lastSig = ""
			} else {
				s.lastSig = sig
			}
			if len(failed) > 0 && final {
				s.e.setMessage("Could not keep "+strings.Join(failed, ", ")+" for next time: "+first.Error(), true)
			}
			if done != nil {
				done(first)
			}
		}
	})
}

// Kept reports whether d's unsaved text is in the session as it is now, so
// closing the window need not ask about it.
func (e *Editor) SessionKept(d *Document) bool {
	s := sessionOf(e)
	if s == nil || s.phase != "ready" || !s.enabled() {
		return false
	}
	st, ok := s.kept[d]
	return ok && st == stamp(d) && !d.Busy()
}

func (s *session) idle() bool {
	for _, d := range s.e.docs {
		if d.Loading || d.locked {
			return false
		}
	}
	return true
}

func (s *session) tick() {
	if s.running || time.Now().Before(s.retryAt) || s.closing {
		return
	}
	if s.phase == "failed" {
		s.phase = "idle"
		s.restore()
		return
	}
	if s.phase == "ready" && !s.enabled() {
		s.turnOff()
	} else if s.phase == "off" && s.enabled() {
		s.enable()
	}
	if s.phase == "off" {
		if s.draining && s.idle() {
			s.drain(nil)
		}
		return
	}
	if s.phase != "ready" || !s.idle() || s.signature() == s.lastSig {
		return
	}
	s.save(false, nil)
}

func (s *session) turnOff() {
	s.phase, s.draining, s.lastIdx, s.lastSig = "off", true, "", ""
}

func (s *session) enable() {
	if s.phase == "off" {
		s.phase, s.draining, s.lastIdx, s.lastSig = "ready", false, "", ""
		s.startTimer()
	}
}

// drain takes the documents open in this window out of the saved session
// while keeping is off; records that were not reopened stay.
func (s *session) drain(done func(error)) {
	if s.running || !s.draining || s.phase != "off" {
		if done != nil {
			done(nil)
		}
		return
	}
	s.running = true
	carried := append([]sessionTab(nil), s.carried...)
	s.run(func(ctx context.Context) func() {
		var err error
		if len(carried) > 0 {
			if len(carried) > sessionTabLimit {
				carried = carried[:sessionTabLimit]
			}
			err = s.store.Write(ctx, -1, carried)
		} else {
			err = s.store.Delete(ctx)
		}
		return func() {
			s.running = false
			if err != nil {
				s.retryAt = time.Now().Add(sessionRetry)
			} else {
				s.draining = false
				for d := range s.copies {
					delete(s.copies, d)
				}
				for d := range s.kept {
					delete(s.kept, d)
				}
			}
			if done != nil {
				done(err)
			}
		}
	})
}

// setRestore is More → Reopen files and unsaved changes from the last session.
func (e *Editor) setRestore(on bool) {
	s := sessionOf(e)
	if s == nil || e.prefs == nil {
		return
	}
	m := e.prefMap()
	b, _ := json.Marshal(on)
	m["restoreSession"] = b
	_ = e.prefs.Set(prefKey, m)
	if on {
		s.enable()
		e.setMessage("Open files and unsaved changes will reopen next time.", false)
		return
	}
	if s.phase == "ready" {
		s.turnOff()
	}
	s.drain(func(err error) {
		if err != nil {
			e.setMessage("The kept session could not be removed: "+err.Error(), true)
			return
		}
		e.setMessage("Open files will not reopen next time. Kept copies of unsaved text were removed.", false)
	})
}

// sessionMenuItem is the More menu's checkbox; it is disabled where no
// session is kept (a detached window, or before the engine answered).
func (e *Editor) sessionMenuItem() ui.MenuItem {
	s := sessionOf(e)
	available := s != nil && s.phase != "unavailable"
	return ui.MenuItem{Text: "Reopen files and unsaved changes from the last session", Checked: restorePreference(e), Disabled: !available,
		Hint:   "Unsaved text is kept in this app's data folder until it is saved or its tab is closed.",
		Action: func() { e.setRestore(!restorePreference(e)) }}
}

// beforeClose keeps the final session before the window's own close
// questions run: it keeps the window open, saves, then closes again.
func (s *session) beforeClose() bool {
	switch {
	case s.closing:
		return false
	case s.phase == "ready" && !s.enabled():
		s.turnOff()
	}
	if s.phase == "off" && s.draining {
		s.closing = true
		s.drain(func(error) { s.closing = false; s.draining = false; s.quitNow() })
		return false
	}
	if s.phase != "ready" || s.closeSig != "" && s.closeSig == s.signature() {
		return true
	}
	s.closing = true
	deadline := time.Now().Add(5 * time.Second)
	var wait func()
	wait = func() {
		busy := false
		for _, d := range s.e.docs {
			busy = busy || d.Busy() || d.Loading
		}
		if busy && time.Now().Before(deadline) {
			s.later(50*time.Millisecond, wait)
			return
		}
		s.save(true, func(error) {
			s.closing = false
			s.closeSig = s.signature()
			s.quitNow()
		})
	}
	wait()
	return false
}

func (s *session) quitNow() {
	if s.quit != nil {
		s.quit()
	}
}

// ---- Reopening ----

type reopened struct {
	doc   *Document
	note  string
	err   error
	carry bool
	limit bool
}

func carryAfter(err error) bool {
	var ee *engine.Error
	if errors.As(err, &ee) && (ee.Status == 400 || ee.Status == 404) {
		return false
	}
	m := strings.ToLower(err.Error())
	return !strings.Contains(m, "damaged") && !strings.Contains(m, "no longer available")
}

func baseName(path string) string {
	n := filepath.Base(strings.ReplaceAll(path, "\\", "/"))
	if n == "." || n == "/" {
		return ""
	}
	return n
}

// restore reopens the stored tabs in order. A record that cannot be reopened
// now but names a kept copy is carried into later saves.
func (s *session) restore() {
	if s.phase != "idle" {
		return
	}
	s.phase = "restoring"
	s.run(func(ctx context.Context) func() {
		idx, err := s.store.Read(ctx)
		return func() {
			if s.phase != "restoring" {
				return
			}
			if err != nil {
				s.phase, s.retryAt = "failed", time.Now().Add(sessionRetry)
				s.startTimer()
				if !s.notified {
					s.e.setMessage("Files from the last session could not be reopened yet: "+err.Error()+" The editor tries again.", true)
				}
				s.notified = true
				return
			}
			s.notified = false
			s.reopenAll(idx)
		}
	})
}

func (s *session) reopenAll(idx sessionIndex) {
	keeping := s.enabled()
	var records []sessionTab
	storedActive := -1
	for i, r := range idx.Tabs {
		if keeping || r.Backup != nil {
			if i == idx.Active {
				storedActive = len(records)
			}
			records = append(records, r)
		}
	}
	notes := []string{}
	if idx.Warning != "" {
		notes = append(notes, idx.Warning)
	}
	results := make([]reopened, len(records))
	left := len(records)
	finish := func() {
		var restored []*Document
		var carry []sessionTab
		limited := 0
		var activeDoc *Document
		for i, res := range results {
			r := records[i]
			if res.note != "" {
				notes = append(notes, res.note)
			}
			if res.doc != nil {
				restored = append(restored, res.doc)
				if i == storedActive {
					activeDoc = res.doc
				}
				continue
			}
			if res.carry && r.Backup != nil {
				r.Exists = nil
				carry = append(carry, r)
				if res.limit {
					limited++
				}
			}
			if res.err != nil && !res.limit {
				name := r.Name
				if r.Kind == "local" {
					name = baseName(r.Path)
				}
				notes = append(notes, "Could not reopen "+name+": "+res.err.Error())
			}
		}
		s.carried = carry
		if limited > 0 {
			notes = append(notes, fmt.Sprintf("%d unsaved tab(s) from the last session did not fit in %d tabs. Their text is kept and they reopen the next time the editor starts with fewer tabs open.", limited, sessionOpenLimit))
		}
		s.finishRestore(restored, activeDoc)
		if !keeping && len(restored) > 0 {
			notes = append(notes, `Unsaved documents from the last session were reopened. "Reopen files next time" is off, so they are not kept again: save them before you close.`)
		}
		s.lastSig, s.lastIdx = "", ""
		if s.enabled() {
			s.phase = "ready"
		} else {
			s.phase, s.draining = "off", len(idx.Tabs) > 0
		}
		s.startTimer()
		if len(notes) > 0 {
			s.e.setMessage(strings.Join(notes, " "), false)
		}
	}
	if left == 0 {
		finish()
		return
	}
	for i, r := range records {
		s.reopen(r, func(res reopened) {
			results[i] = res
			if left--; left == 0 {
				finish()
			}
		})
	}
}

// finishRestore puts the restored tabs first, in their stored order. A
// document opened while the session was being reopened (a file from
// Explorer, for example) stays the active tab; otherwise the stored one is.
func (s *session) finishRestore(restored []*Document, stored *Document) {
	e := s.e
	isRestored := map[*Document]bool{}
	var order []*Document
	for _, d := range restored {
		if !isRestored[d] && e.has(d) {
			isRestored[d] = true
			order = append(order, d)
		}
	}
	var asked *Document
	for _, d := range e.docs {
		if !isRestored[d] {
			order = append(order, d)
			asked = d
		}
	}
	if e.active != nil && !isRestored[e.active] {
		asked = e.active
	}
	e.docs = order
	switch {
	case asked != nil:
		e.activate(asked)
	case stored != nil:
		e.activate(stored)
	case e.active == nil && len(e.docs) > 0:
		e.activate(e.docs[0])
	}
	e.refresh()
	e.relayout()
}

func (e *Editor) has(d *Document) bool {
	for _, have := range e.docs {
		if have == d {
			return true
		}
	}
	return false
}

func (e *Editor) openLocal(path string) *Document {
	for _, d := range e.docs {
		if !d.Untitled && d.Kind == "local" && strings.EqualFold(filepath.Clean(d.Path), filepath.Clean(path)) {
			return d
		}
	}
	return nil
}

// sessionDoc adds a tab for a reopened document without taking the focus
// from what the user has open.
func (s *session) sessionDoc() *Document {
	e := s.e
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	e.docs = append(e.docs, d)
	if e.active == nil {
		e.activate(d)
	}
	e.refresh()
	return d
}

func (s *session) dropDoc(d *Document) {
	if s.e.has(d) {
		s.e.drop(d)
	}
}

func (s *session) reopen(r sessionTab, done func(reopened)) {
	e := s.e
	if len(e.docs) >= sessionOpenLimit {
		done(reopened{carry: true, limit: true})
		return
	}
	if r.Kind != "local" {
		note, origin := "", ""
		if r.Kind == "copy" {
			origin = r.Origin
			note = "Restored unsaved text from " + r.Origin + ". Reconnect and use Save As to save it there."
		}
		s.reopenDraft(r, r.Name, origin, note, done)
		return
	}
	name := baseName(r.Path)
	existing := e.openLocal(r.Path)
	if !r.Dirty {
		if existing != nil {
			done(reopened{doc: existing})
			return
		}
		if r.Exists != nil && !*r.Exists {
			done(reopened{note: name + " is no longer on disk, so its tab was not reopened."})
			return
		}
		d := s.sessionDoc()
		d.ID, d.Path, d.Kind, d.Source, d.Language = "local:"+r.Path, r.Path, "local", "Local computer", r.Language
		d.open("", func(err error) {
			if err != nil {
				s.dropDoc(d)
				done(reopened{err: err})
				return
			}
			done(reopened{doc: d})
		})
		return
	}
	if existing != nil {
		s.reopenDraft(r, name, r.Path, name+" was already open, so your unsaved version from the last session opened in a separate tab.", done)
		return
	}
	if r.Exists != nil && !*r.Exists && r.Hash != "" {
		s.reopenDraft(r, name, "", name+" no longer exists. Your unsaved text was restored into a new untitled tab; use Save As to keep it.", done)
		return
	}
	format := r.Format
	if r.SavedFormat != nil {
		format = r.SavedFormat
	}
	d := s.sessionDoc()
	d.ID, d.Path, d.Kind, d.Source = "local:"+r.Path, r.Path, "local", "Local computer"
	s.openRestored(d, r, sessionRestore{Backup: r.Backup.ID, Hash: r.Hash, Format: sessionFormat(format)}, func(st *restoreState, err error) {
		if err != nil {
			s.dropDoc(d)
			done(reopened{err: err, carry: carryAfter(err)})
			return
		}
		note := ""
		switch {
		case st != nil && st.Missing && r.Hash != "":
			note = name + " is no longer on disk. Your unsaved version is shown; use Save As to keep it."
		case st != nil && st.Changed:
			note = name + " changed on disk since your last session. Your unsaved version is shown."
		}
		done(reopened{doc: d, note: note})
	})
}

func sessionFormat(f *Format) Format {
	if f == nil || f.Encoding == "" {
		return Format{Encoding: "UTF-8", EOL: "LF"}
	}
	return *f
}

func (s *session) reopenDraft(r sessionTab, name, origin, note string, done func(reopened)) {
	if r.Backup == nil {
		done(reopened{err: errors.New("its kept copy is missing")})
		return
	}
	if name == "" {
		name = "Untitled.txt"
	}
	d := s.sessionDoc()
	d.ID = "untitled:" + d.UID
	d.Kind, d.Path, d.Untitled, d.Source = "localDraft", name, true, "Untitled"
	if origin != "" {
		s.origin[d] = origin
	}
	s.openRestored(d, r, sessionRestore{Backup: r.Backup.ID, Format: sessionFormat(r.Format)}, func(_ *restoreState, err error) {
		if err != nil {
			s.dropDoc(d)
			delete(s.origin, d)
			done(reopened{err: err, carry: carryAfter(err)})
			return
		}
		done(reopened{doc: d, note: note})
	})
}

// openRestored opens d's buffer from a kept copy (the "restore" mode of
// openDiskDocument), waits until it is read and reads the first page.
func (s *session) openRestored(d *Document, r sessionTab, restore sessionRestore, done func(*restoreState, error)) {
	d.Format = sessionFormat(r.Format)
	d.Language = r.Language
	d.Loading = true
	d.enqueue(func(ctx context.Context) func() {
		id := d.identity()
		lease, err := s.store.OpenRestore(ctx, id, restore)
		var st struct {
			Status
			Restore *restoreState `json:"restore"`
		}
		for err == nil {
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: lease, Action: "status"}, &st)
			if err != nil || !st.Loading {
				break
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(60 * time.Millisecond):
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
				done(nil, err)
				return
			}
			d.Lease = lease
			d.Meta = st.Metadata
			d.lineCount, d.units, d.dirty = st.Metadata.Lines, st.Metadata.Units, st.Metadata.Dirty
			d.setPage(w)
			// Only the engine knows whether the text still has lines that end
			// differently; without them it reports the one ending left.
			if d.Format.EOL == "Mixed" && st.Format.EOL != "" && st.Format.EOL != "Mixed" {
				d.Format.EOL = st.Format.EOL
			}
			if d.Format != st.Format {
				d.dirty = true
			}
			if r.Backup != nil {
				s.copies[d] = keptCopy{rev: d.Meta.Revision, ref: *r.Backup}
			}
			done(st.Restore, nil)
		}
	})
}
