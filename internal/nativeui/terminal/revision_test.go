package terminal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"networktoolkit/internal/nativeui/engine"
)

// Every change to a session carries its ownership revision, as the page's
// api() sends it, so a reconnect (which raises the revision) does not leave
// the window unable to type.
func TestSessionChangesCarryTheOwnershipRevision(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.Path] = r.Header.Get("X-Terminal-Revision")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	e := engine.New(srv.URL, "token")
	a := API{E: e, Rev: func(id string) uint64 { return map[string]uint64{"s1": 3}[id] }}
	ctx := context.Background()
	_ = a.Resize(ctx, "s1", 80, 24)
	_ = a.Disconnect(ctx, "s1")
	_, _ = a.Reconnect(ctx, "s1")
	_ = a.Respond(ctx, "s1", PromptReply{})
	_ = a.Control(ctx, "s1", map[string]any{"dtr": true})
	_ = a.Rename(ctx, "s1", "x", false)
	_ = a.Remove(ctx, "s1")
	done := make(chan struct{})
	in := NewInput(e, func(fn func()) { fn(); close(done) }, "s1")
	in.Rev = a.Rev
	_ = in.Send([]byte("a"), "user")
	<-done
	mu.Lock()
	defer mu.Unlock()
	for _, k := range []string{"POST /api/terminals/s1/resize", "POST /api/terminals/s1/disconnect", "POST /api/terminals/s1/reconnect", "POST /api/terminals/s1/respond", "POST /api/terminals/s1/control", "POST /api/terminals/s1/rename", "DELETE /api/terminals/s1", "POST /api/terminals/s1/input"} {
		if seen[k] != "3" {
			t.Errorf("%s revision %q", k, seen[k])
		}
	}
}
