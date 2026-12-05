package editor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
)

func TestTabFileNameIsAFileNameExplorerAccepts(t *testing.T) {
	for path, want := range map[string]string{
		"":                  "Untitled.txt",
		`C:\lab\switch.cfg`: "switch.cfg",
		"/lab/con.txt":      "_con.txt",
		"/lab/router.lnk":   "router.lnk.txt",
		"/lab/notes. ":      "notes",
		"/lab/a" + strings.Repeat("b", 250) + ".log": "a" + strings.Repeat("b", 195) + ".log",
	} {
		if got := tabFileName(&Document{Path: path}); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

// fakeExplorer is the engine's /api/explorer-transfer for one document job.
type fakeExplorer struct {
	mu        sync.Mutex
	source    map[string]any
	polls     int
	cancelled []string
	finished  bool
}

func (f *fakeExplorer) call(_ context.Context, method, path string, body, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := map[string]any{}
	switch {
	case method == "POST" && body.(map[string]any)["action"] == "document":
		f.source = body.(map[string]any)["document"].(map[string]any)
		answer = map[string]any{"id": "job1", "state": "preparing"}
	case method == "POST" && body.(map[string]any)["action"] == "cancel":
		f.cancelled = append(f.cancelled, body.(map[string]any)["id"].(string))
	case method == "GET":
		f.polls++
		state := "ready"
		if f.finished {
			state = "finished"
		}
		answer = map[string]any{"id": "job1", "state": state}
	}
	if out != nil {
		b, _ := json.Marshal(answer)
		return json.Unmarshal(b, out)
	}
	return nil
}

func TestTabIconDragsTheTabOutAsAFile(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	fx := &fakeExplorer{}
	var dragged []string
	e.enableTabDrag(tabDragAPI{call: fx.call, drag: func(id string, done func(string, error)) {
		dragged = append(dragged, id)
		fx.mu.Lock()
		fx.finished = true
		fx.mu.Unlock()
		l.post(func() { done("copied", nil) })
	}})
	path := filepath.Join(t.TempDir(), "switch.cfg")
	if err := os.WriteFile(path, []byte("hostname sw-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	d := e.active
	u.Layout()
	tab := e.tabs.TabRect(e.x, 0)
	icon := ui.Point{X: tab.X + 15, Y: tab.Y + 15}
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: icon, Button: ui.ButtonLeft, Clicks: 1})
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: icon.X + 40, Y: icon.Y + 3}})
	l.pump(t, func() bool { return len(dragged) == 1 && e.tabDrag == nil })
	if dragged[0] != "job1" || fx.source["name"] != "switch.cfg" || fx.source["uid"] != d.UID || fx.source["lease"] != d.Lease {
		t.Fatalf("dragged %v source %v", dragged, fx.source)
	}
	if got := e.message.Text; got != "Saved a copy of switch.cfg where you dropped it." {
		t.Fatalf("message %q", got)
	}
	if e.indexOf(d) != 0 || len(e.docs) != 1 {
		t.Fatal("the drag moved the tab")
	}
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: icon, Button: ui.ButtonLeft})

	// Released before the copy was ready: nothing is dragged and the job goes.
	fx.finished = false
	dragged = nil
	e.startTabDrag(d)
	e.endTabDrag()
	l.pump(t, func() bool { return e.tabDrag == nil })
	for i := 0; ; i++ {
		fx.mu.Lock()
		n := len(fx.cancelled)
		fx.mu.Unlock()
		if n == 1 {
			break
		}
		if i > 500 {
			t.Fatal("the prepared copy was not cancelled")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(dragged) != 0 {
		t.Fatal("a released icon still started the drag")
	}

	// A file that is not text is refused.
	d.Binary = true
	e.startTabDrag(d)
	if e.tabDrag != nil || !strings.Contains(e.message.Text, "is not a text file") {
		t.Fatalf("binary tab: %q", e.message.Text)
	}
}
