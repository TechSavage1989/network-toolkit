package editor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

// The standalone Text Editor opens the files the engine was asked to open
// (`--open-file`, Open with) as the active tab.
func TestStandaloneEditorOpensLaunchRequests(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Light)
	path := filepath.Join(t.TempDir(), "edge.cfg")
	if err := os.WriteFile(path, []byte("hostname edge-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	pending := []string{path}
	stop := make(chan struct{})
	defer close(stop)
	e.pollLaunches(func(_ context.Context, route string, _, out any) error {
		mu.Lock()
		defer mu.Unlock()
		if route != "/api/editor-launch" {
			t.Errorf("route %q", route)
		}
		rows := []map[string]string{}
		for _, p := range pending {
			rows = append(rows, map[string]string{"path": p})
		}
		pending = nil
		raw, _ := json.Marshal(map[string]any{"requests": rows})
		return json.Unmarshal(raw, out)
	}, stop)
	l.pump(t, func() bool { return e.active != nil && e.active.Path == path && !e.active.Loading })
	if s, _ := e.active.Line(0); s != "hostname edge-1" {
		t.Fatalf("opened %q", s)
	}
}
