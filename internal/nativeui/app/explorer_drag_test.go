package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/engine"
)

func TestDragToExplorerArmsRunsAndDisarms(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/explorer-transfer" {
			// The shell's own state, jobs and system reads.
			w.Write([]byte(`{}`))
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		actions = append(actions, body["action"].(string)+":"+body["id"].(string))
		mu.Unlock()
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	s := NewShell(engine.New(srv.URL, "t"), "0")
	posted := make(chan func(), 64)
	s.SetPost(func(fn func()) { posted <- fn })
	got := make(chan string, 1)
	// wait runs posted functions until the drag reports its outcome.
	wait := func() string {
		for {
			select {
			case o := <-got:
				return o
			case fn := <-posted:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("no outcome")
			}
		}
	}
	if s.CanDragToExplorer() {
		t.Fatal("a shell without a host offers the drag")
	}
	s.DragToExplorer("abc", func(o string, err error) {
		if !errors.Is(err, ErrExplorerDragUnavailable) {
			t.Errorf("err %v", err)
		}
	})
	runs := 0
	outcome := "copied"
	s.SetExplorerDrag(func() (string, error) { runs++; return outcome, nil })
	s.DragToExplorer("abc", func(o string, err error) { got <- o })
	if o := wait(); o != "copied" || runs != 1 {
		t.Fatalf("outcome %q runs %d", o, runs)
	}
	outcome = ""
	s.DragToExplorer("def", func(o string, err error) { got <- o })
	wait()
	for i := 0; i < 200; i++ {
		mu.Lock()
		n := len(actions)
		mu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(actions) < 3 || actions[0] != "arm:abc" || actions[1] != "arm:def" || actions[2] != "disarm:def" {
		t.Fatalf("actions %v", actions)
	}
}
