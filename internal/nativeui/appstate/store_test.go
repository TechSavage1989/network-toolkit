package appstate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/engine"
)

// loop runs posted work on the test goroutine, as the window thread does.
type loop struct {
	ch chan func()
}

func newLoop() *loop           { return &loop{ch: make(chan func(), 64)} }
func (l *loop) post(fn func()) { l.ch <- fn }
func (l *loop) run(t *testing.T) { // one posted call
	t.Helper()
	select {
	case fn := <-l.ch:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was posted")
	}
}

type fakeEngine struct {
	mu    sync.Mutex
	state string
	puts  []map[string]json.RawMessage
	put   func(w http.ResponseWriter)
}

func (f *fakeEngine) server(t *testing.T) *engine.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Token") != "tok" {
			w.WriteHeader(403)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/api/state" && r.Method == "GET":
			io.WriteString(w, f.state)
		case r.URL.Path == "/api/state" && r.Method == "PUT":
			var body map[string]json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.puts = append(f.puts, body)
			if f.put != nil {
				f.put(w)
				return
			}
			io.WriteString(w, `{"ok":true}`)
		default:
			io.WriteString(w, `{"revision":"r"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return engine.New(srv.URL, "tok")
}

func newStore(t *testing.T, f *fakeEngine) (*Store, *loop) {
	l := newLoop()
	s := New(f.server(t), l.post)
	s.after = func(time.Duration, func()) func() { return func() {} }
	return s, l
}

func TestStoreSendsWhatItStartedFrom(t *testing.T) {
	f := &fakeEngine{state: `{"theme":"dark","profiles":[{"id":"a","name":"A"}],"activePage":"overview","futureKey":{"x":1}}`}
	s, l := newStore(t, f)
	s.Load(nil)
	l.run(t)
	if !s.Loaded() || s.String("theme", "") != "dark" {
		t.Fatal("settings did not load")
	}
	called := 0
	s.Subscribe("theme", func() { called++ })
	_ = s.Set("theme", "light")
	_ = s.Set("theme", "light") // the same value is no change
	_ = s.Set("activePage", "reports")
	_ = s.Set("uiScale", "auto") // a default nobody saved is not a change
	if called != 1 {
		t.Fatalf("subscriber called %d times", called)
	}
	s.Flush(nil)
	l.run(t)
	if len(f.puts) != 1 {
		t.Fatalf("%d saves", len(f.puts))
	}
	put := f.puts[0]
	if string(put["futureKey"]) != `{"x":1}` {
		t.Fatalf("an unknown key was not kept: %s", put["futureKey"])
	}
	var base map[string]json.RawMessage
	_ = json.Unmarshal(put["_sharedBase"], &base)
	if string(base["theme"]) != `"dark"` || len(base) != 1 {
		t.Fatalf("_sharedBase = %v", base)
	}
	// After the save the engine agreed: the next save sends no base for theme.
	_ = s.Set("activePage", "overview")
	s.Flush(nil)
	l.run(t)
	base = nil
	_ = json.Unmarshal(f.puts[1]["_sharedBase"], &base)
	if len(base) != 0 {
		t.Fatalf("second _sharedBase = %v", base)
	}
}

func TestStoreNeverSavesBeforeTheLoad(t *testing.T) {
	f := &fakeEngine{state: `{}`}
	s, _ := newStore(t, f)
	_ = s.Set("theme", "light")
	var got error
	s.Flush(func(err error) { got = err })
	if got == nil || len(f.puts) != 0 {
		t.Fatal("a save before the load must be refused")
	}
}

func TestStoreDropsWhatAFullListRefused(t *testing.T) {
	f := &fakeEngine{state: `{"profiles":[{"id":"a","name":"A"}]}`}
	f.put = func(w http.ResponseWriter) {
		io.WriteString(w, `{"sharedData":{"revision":"2","refused":{"profiles":[{"id":"b","name":"B"}]}}}`)
	}
	s, l := newStore(t, f)
	s.Load(nil)
	l.run(t)
	var told string
	s.OnProblem = func(m string, _ bool) { told = m }
	_ = s.Set("profiles", []map[string]string{{"id": "a", "name": "A"}, {"id": "b", "name": "B"}})
	s.Flush(nil)
	l.run(t)
	var list []map[string]string
	s.Get("profiles", &list)
	if len(list) != 1 || list[0]["id"] != "a" || !strings.Contains(told, `"B" was not saved`) {
		t.Fatalf("list %v, told %q", list, told)
	}
}

func TestStoreRetriesARefusedSave(t *testing.T) {
	f := &fakeEngine{state: `{}`}
	f.put = func(w http.ResponseWriter) { w.WriteHeader(409); io.WriteString(w, `{"error":"busy"}`) }
	s, l := newStore(t, f)
	var retried time.Duration
	s.after = func(d time.Duration, fn func()) func() { retried = d; return func() {} }
	s.Load(nil)
	l.run(t)
	var told string
	s.OnProblem = func(m string, _ bool) { told = m }
	_ = s.Set("theme", "light")
	s.Flush(nil)
	l.run(t)
	if retried != time.Second || !strings.Contains(told, "keeps trying") {
		t.Fatalf("retry %v, told %q", retried, told)
	}
}

func TestFullSaysWhyAListIsFull(t *testing.T) {
	if Full("profiles", 199) != "" || !strings.Contains(Full("profiles", 200), "saved targets is full (200)") {
		t.Fatal(Full("profiles", 200))
	}
}

// The shared keys are the engine's table and shared-data.js's lists.
func TestSharedKeysMatchThePage(t *testing.T) {
	src, err := os.ReadFile("../../../web/assets/shared-data.js")
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) []string {
		m := regexp.MustCompile(`const ` + name + ` = \[([^\]]*)\]`).FindSubmatch(src)
		if m == nil {
			m = regexp.MustCompile(`const ` + name + `=\[([^\]]*)\]`).FindSubmatch(src)
		}
		if m == nil {
			t.Fatalf("%s not found", name)
		}
		var out []string
		for _, q := range regexp.MustCompile(`'([^']+)'|"([^"]+)"`).FindAllSubmatch(m[1], -1) {
			out = append(out, string(q[1])+string(q[2]))
		}
		sort.Strings(out)
		return out
	}
	eq := func(a []string, b []string) bool {
		b = append([]string(nil), b...)
		sort.Strings(b)
		return strings.Join(a, ",") == strings.Join(b, ",")
	}
	if !eq(list("LIVE"), Live) {
		t.Fatalf("Live differs from shared-data.js: %v", list("LIVE"))
	}
	if !eq(list("AT_START"), AtStart) {
		t.Fatalf("AtStart differs from shared-data.js: %v", list("AT_START"))
	}
}
