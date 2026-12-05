package peersend

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

type fakeInbox struct {
	mu      sync.Mutex
	pending []map[string]any
	reports []map[string]json.RawMessage
	acks    []map[string]any
}

func (f *fakeInbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/api/peer-send/inbox":
		out := map[string]any{"report": false}
		if len(f.pending) > 0 {
			out["request"], out["kind"] = f.pending[0]["request"], f.pending[0]["kind"]
			f.pending = f.pending[1:]
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/api/peer-send/report":
		var b map[string]json.RawMessage
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		f.reports = append(f.reports, b)
		_, _ = w.Write([]byte("{}"))
	case "/api/peer-send/ack":
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.acks = append(f.acks, b)
		_, _ = w.Write([]byte("{}"))
	case "/api/status":
		_, _ = w.Write([]byte(`{"peerReceive":true}`))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeInbox) snapshot() (int, []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reports), append([]map[string]any(nil), f.acks...)
}

func shellFor(t *testing.T, f *fakeInbox) *app.Shell {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	sh := app.NewShell(engine.New(srv.URL, "test-token"), "test")
	// One goroutine stands in for the window thread: posted work runs in order.
	queue := make(chan func(), 256)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case fn := <-queue:
				fn()
			case <-stop:
				return
			}
		}
	}()
	sh.SetPost(func(fn func()) {
		select {
		case queue <- fn:
		case <-stop:
		}
	})
	return sh
}

func waitFor(t *testing.T, ok func() bool) {
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func init() { Interval = 20 * time.Millisecond }

func TestMainWindowDispatchesByKind(t *testing.T) {
	f := &fakeInbox{pending: []map[string]any{
		{"kind": "terminal", "request": map[string]any{"requestId": "a1", "text": "show run", "session": "s1"}},
		{"kind": "editor", "request": map[string]any{"requestId": "b2", "text": "hello", "target": "new"}},
		{"kind": "documents", "request": map[string]any{"requestId": "c3"}},
	}}
	sh := shellFor(t, f)
	t.Cleanup(func() { Stop(sh) })
	var mu sync.Mutex
	got := map[string]string{}
	done := make(chan struct{})
	sh.Post(func() {
		Register(sh, Terminal, Provider{
			Targets: func() []Target { return []Target{{ID: "s1", Name: "core\x07-sw", Connected: true}, {ID: "bad id"}} },
			Receive: func(req Request, d func(Result)) {
				mu.Lock()
				got["terminal"] = req.Session + ":" + req.Text
				mu.Unlock()
				d(Result{OK: true, Outcome: "review"})
			},
		})
		Register(sh, Editor, Provider{
			Targets: func() []Target { return []Target{{ID: "d1", Name: "notes.txt"}} },
			Receive: func(req Request, d func(Result)) {
				mu.Lock()
				got["editor"] = req.Target + ":" + req.Text
				mu.Unlock()
				d(Result{OK: true, Outcome: "inserted"})
			},
		})
		StartMain(sh)
		close(done)
	})
	<-done
	waitFor(t, func() bool { _, a := f.snapshot(); return len(a) == 3 })
	n, acks := f.snapshot()
	if n == 0 {
		t.Fatal("no report")
	}
	if acks[0]["outcome"] != "review" || acks[1]["outcome"] != "inserted" || acks[2]["ok"] != false {
		t.Fatalf("acks %v", acks)
	}
	if got["terminal"] != "s1:show run" || got["editor"] != "new:hello" {
		t.Fatalf("got %v", got)
	}
	f.mu.Lock()
	var targets []Target
	_ = json.Unmarshal(f.reports[0]["targets"], &targets)
	_, hasDocs := f.reports[0]["documents"]
	f.mu.Unlock()
	if len(targets) != 1 || targets[0].Name != "core -sw" || !hasDocs {
		t.Fatalf("report %v %v", targets, hasDocs)
	}
}

func TestStandaloneTerminalRefusesOtherKinds(t *testing.T) {
	f := &fakeInbox{pending: []map[string]any{
		{"kind": "documents", "request": map[string]any{"requestId": "x"}},
	}}
	sh := shellFor(t, f)
	t.Cleanup(func() { Stop(sh) })
	sh.Post(func() {
		Register(sh, Terminal, Provider{Receive: func(Request, func(Result)) { t.Error("terminal got documents") }})
		Start(sh, Terminal)
	})
	waitFor(t, func() bool { _, a := f.snapshot(); return len(a) == 1 })
	_, acks := f.snapshot()
	if acks[0]["ok"] != false || acks[0]["error"] == "" {
		t.Fatalf("ack %v", acks[0])
	}
	f.mu.Lock()
	_, docs := f.reports[0]["documents"]
	f.mu.Unlock()
	if docs {
		t.Fatal("standalone reported documents")
	}
}

func TestMainWindowWaitsForBothPages(t *testing.T) {
	f := &fakeInbox{}
	sh := shellFor(t, f)
	t.Cleanup(func() { Stop(sh) })
	recv := func(Request, func(Result)) {}
	started := make(chan bool, 2)
	sh.Post(func() {
		Register(sh, Terminal, Provider{Receive: recv})
		StartMain(sh)
		started <- of(sh).started || of(sh).checking
	})
	if <-started {
		t.Fatal("started with only the Terminal registered")
	}
	sh.Post(func() { Register(sh, Editor, Provider{Receive: recv}) })
	waitFor(t, func() bool { n, _ := f.snapshot(); return n > 0 })
}
