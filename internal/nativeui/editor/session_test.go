package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/editorbuffer"
	ui "networktoolkit/internal/nativeui"
)

// memSession is the engine's session folder in memory: the index and the
// kept copies, written from and read into the fake buffers.
type memSession struct {
	mu      sync.Mutex
	f       *fakeBackend
	index   *sessionIndex
	copies  map[string]string
	writes  int
	deletes int
	next    int
}

func newMemSession(f *fakeBackend) *memSession {
	return &memSession{f: f, copies: map[string]string{}}
}

func (m *memSession) Available(context.Context) (bool, error) { return true, nil }

func (m *memSession) Read(context.Context) (sessionIndex, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.index == nil {
		return sessionIndex{Version: 1, Active: -1, Tabs: []sessionTab{}}, nil
	}
	b, _ := json.Marshal(m.index)
	var out sessionIndex
	_ = json.Unmarshal(b, &out)
	return out, nil
}

func (m *memSession) Write(_ context.Context, active int, tabs []sessionTab) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range tabs {
		if t.Exists != nil {
			return errors.New("exists is never stored")
		}
		if t.Backup != nil {
			if _, ok := m.copies[t.Backup.ID]; !ok {
				return errors.New("unknown kept copy")
			}
		}
	}
	m.index = &sessionIndex{Version: 1, Active: active, Tabs: append([]sessionTab(nil), tabs...)}
	m.writes++
	return nil
}

func (m *memSession) Delete(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.index = nil
	m.deletes++
	return nil
}

func (m *memSession) Keep(_ context.Context, uid string, lease uint64) (sessionBackup, uint64, error) {
	m.f.mu.Lock()
	d := m.f.docs[uid]
	m.f.mu.Unlock()
	if d == nil || d.lease != lease {
		return sessionBackup{}, 0, errors.New("lease")
	}
	text := m.f.engineText(uid)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	id := fmt.Sprintf("%032x", m.next)
	m.copies[id] = text
	return sessionBackup{ID: id, Size: int64(len(text)), SHA256: strings.Repeat("0", 64)}, d.imp.Buffer.Metadata().Revision, nil
}

func (m *memSession) OpenRestore(ctx context.Context, id Identity, r sessionRestore) (uint64, error) {
	m.mu.Lock()
	text, ok := m.copies[r.Backup]
	f := m.f
	m.mu.Unlock()
	if !ok {
		return 0, errors.New("The kept copy of this document is no longer available.")
	}
	imp, err := editorbuffer.Import(ctx, strings.NewReader(text), "", nil)
	if err != nil {
		return 0, err
	}
	imp.Format = editorbuffer.Format{Encoding: r.Format.Encoding, BOM: r.Format.BOM, EOL: r.Format.EOL}
	imp.Buffer.MarkUnsaved()
	f.mu.Lock()
	f.docs[id.UID] = &fakeDoc{imp: imp, path: id.Path, lease: 1}
	f.mu.Unlock()
	return 1, nil
}

func writeFile(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func openAndWait(t *testing.T, e *Editor, l *loop, path string) *Document {
	t.Helper()
	e.OpenPath(path)
	d := e.active
	l.pump(t, func() bool { return !d.Loading && d.Lease != 0 })
	return d
}

func sessionReady(t *testing.T, l *loop, s *session) {
	t.Helper()
	l.pump(t, func() bool { return s.phase == "ready" || s.phase == "off" })
}

func saveNow(t *testing.T, l *loop, s *session) {
	t.Helper()
	saved := false
	s.save(true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		saved = true
	})
	l.pump(t, func() bool { return saved })
}

// keepThree opens an untitled document, a clean file and an edited file,
// and keeps them; it returns the session folder and the files.
func keepThree(t *testing.T) (*memSession, string, string) {
	dir := t.TempDir()
	clean, edited := writeFile(t, dir, "clean.txt", "one\n"), writeFile(t, dir, "edited.cfg", "hostname old\n")
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	store := newMemSession(f)
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)

	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	typeText(u, "draft text")
	draft := e.active
	l.pump(t, func() bool { return !draft.Busy() && draft.Dirty() })
	openAndWait(t, e, l, clean)
	d := openAndWait(t, e, l, edited)
	e.view.focus(e.x)
	typeText(u, "x")
	l.pump(t, func() bool { return !d.Busy() && d.Dirty() })
	e.activate(e.docs[1])
	saveNow(t, l, s)
	return store, clean, edited
}

func TestSessionKeepsTabsAndUnsavedText(t *testing.T) {
	store, clean, edited := keepThree(t)
	idx := store.index
	if idx == nil || len(idx.Tabs) != 3 || idx.Active != 1 {
		t.Fatalf("index %+v", idx)
	}
	u, c, x := idx.Tabs[0], idx.Tabs[1], idx.Tabs[2]
	if u.Kind != "untitled" || !u.Dirty || u.Backup == nil || store.copies[u.Backup.ID] != "draft text" || u.Name != "Untitled.txt" {
		t.Fatalf("untitled %+v", u)
	}
	if c.Kind != "local" || c.Path != clean || c.Dirty || c.Backup != nil {
		t.Fatalf("clean %+v", c)
	}
	if x.Kind != "local" || x.Path != edited || !x.Dirty || x.Backup == nil || x.SavedFormat == nil || store.copies[x.Backup.ID] != "xhostname old\n" {
		t.Fatalf("edited %+v %q", x, store.copies[x.Backup.ID])
	}
	b, _ := json.Marshal(idx)
	if strings.Contains(string(b), "lease") || strings.Contains(string(b), "binding") {
		t.Fatal("the index holds only metadata: ", string(b))
	}
}

func TestSessionReopensKeptTabs(t *testing.T) {
	store, clean, edited := keepThree(t)
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	store.f = f
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)
	l.pump(t, func() bool { return len(e.docs) == 3 && !e.docs[2].Loading })
	if e.docs[0].Path != "Untitled.txt" || !e.docs[0].Untitled || !e.docs[0].Dirty() || f.engineText(e.docs[0].UID) != "draft text" {
		t.Fatalf("untitled %+v", e.docs[0])
	}
	if e.docs[1].Path != clean || e.docs[1].Dirty() {
		t.Fatal("clean file")
	}
	if e.docs[2].Path != edited || !e.docs[2].Dirty() || f.engineText(e.docs[2].UID) != "xhostname old\n" || e.docs[2].Kind != "local" {
		t.Fatal("edited file")
	}
	if e.active != e.docs[1] {
		t.Fatal("the stored active tab")
	}
	// A reopened copy is already kept: nothing is written again.
	n := store.next
	saveNow(t, l, s)
	if store.next != n || !e.SessionKept(e.docs[2]) {
		t.Fatal("an unchanged document was copied again")
	}
}

// A file opened while the session reopens (a file from Explorer) stays the
// active tab, behind the restored ones.
func TestSessionOpenedFileIsActive(t *testing.T) {
	store, _, _ := keepThree(t)
	asked := writeFile(t, t.TempDir(), "asked.txt", "asked\n")
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	store.f = f
	d := openAndWait(t, e, l, asked)
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)
	// Kept tabs finish reopening in the background (a slow machine still
	// had one on its way when the session reported ready).
	deadline := time.Now().Add(10 * time.Second)
	for len(e.docs) != 4 && time.Now().Before(deadline) {
		select {
		case fn := <-l.ch:
			fn()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if len(e.docs) != 4 || e.docs[3] != d || e.active != d {
		names := []string{}
		for _, x := range e.docs {
			names = append(names, x.Path)
		}
		t.Fatalf("active %v, %d tabs %v, message %q", e.active == d, len(e.docs), names, e.message.Text)
	}
}

func TestSessionWithTheSettingOffReopensOnlyUnsavedText(t *testing.T) {
	store, _, _ := keepThree(t)
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	prefs := &memStore{values: map[string]json.RawMessage{prefKey: json.RawMessage(`{"restoreSession":false}`)}, subs: map[string][]func(){}}
	e.UsePreferences(prefs)
	store.f = f
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)
	l.pump(t, func() bool { return len(e.docs) == 2 })
	if len(e.docs) != 2 || s.phase != "off" || !s.draining {
		t.Fatalf("%d tabs, phase %s", len(e.docs), s.phase)
	}
	if !strings.Contains(e.message.Text, "not kept again") {
		t.Fatal(e.message.Text)
	}
	s.tick()
	l.pump(t, func() bool { return !s.draining })
	if store.index != nil || store.deletes != 1 {
		t.Fatal("the reopened documents stayed in the session")
	}
	// Turning it on again keeps the open tabs.
	e.setRestore(true)
	if s.phase != "ready" {
		t.Fatal(s.phase)
	}
	saveNow(t, l, s)
	if store.index == nil || len(store.index.Tabs) != 2 {
		t.Fatal("not kept after turning the setting on")
	}
}

func TestSessionKeepsBeforeTheWindowCloses(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	store := newMemSession(f)
	quits := 0
	s := e.startSession(store, nil, func() { quits++ })
	defer s.stop()
	sessionReady(t, l, s)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	typeText(u, "unsaved")
	if s.beforeClose() {
		t.Fatal("closed before the session was kept")
	}
	l.pump(t, func() bool { return quits == 1 })
	if store.index == nil || len(store.index.Tabs) != 1 || store.copies[store.index.Tabs[0].Backup.ID] != "unsaved" {
		t.Fatal("not kept")
	}
	if !e.SessionKept(e.active) || !s.beforeClose() {
		t.Fatal("the second close should go on")
	}
	// The editor's own question leaves out what the session kept.
	e.askOnClose = true
	if !e.beforeClose(func() {}, func() {}) {
		t.Fatal("asked about unsaved text the session kept")
	}
}

// Tabs past the editor's limit are carried, never dropped.
func TestSessionCarriesWhatDoesNotFit(t *testing.T) {
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	store := newMemSession(f)
	var tabs []sessionTab
	for i := 0; i < sessionOpenLimit+2; i++ {
		id := fmt.Sprintf("%032x", i+1)
		store.copies[id] = fmt.Sprintf("text %d", i)
		tabs = append(tabs, sessionTab{Kind: "untitled", Name: fmt.Sprintf("n%d.txt", i), Dirty: true, Format: &Format{Encoding: "UTF-8", EOL: "LF"}, Backup: &sessionBackup{ID: id}})
	}
	store.index = &sessionIndex{Version: 1, Active: 0, Tabs: tabs}
	store.next = len(tabs)
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)
	l.pump(t, func() bool {
		for _, d := range e.docs {
			if d.Loading {
				return false
			}
		}
		return true
	})
	if len(e.docs) != sessionOpenLimit || len(s.carried) != 2 || !strings.Contains(e.message.Text, "did not fit") {
		t.Fatalf("%d tabs, %d carried: %s", len(e.docs), len(s.carried), e.message.Text)
	}
	saveNow(t, l, s)
	if got := len(store.index.Tabs); got != sessionOpenLimit+2 {
		t.Fatalf("kept %d records", got)
	}
}

// A kept copy that is gone is reported, not carried.
func TestSessionReportsAMissingCopy(t *testing.T) {
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	store := newMemSession(f)
	store.index = &sessionIndex{Version: 1, Active: 0, Tabs: []sessionTab{{Kind: "untitled", Name: "gone.txt", Dirty: true, Backup: &sessionBackup{ID: strings.Repeat("a", 32)}}}}
	s := e.startSession(store, nil, nil)
	defer s.stop()
	sessionReady(t, l, s)
	if len(e.docs) != 0 || len(s.carried) != 0 || !strings.Contains(e.message.Text, "Could not reopen gone.txt") {
		t.Fatalf("%d tabs, %d carried: %s", len(e.docs), len(s.carried), e.message.Text)
	}
}
