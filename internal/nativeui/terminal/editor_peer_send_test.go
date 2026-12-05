package terminal

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

type fakePeerEngine struct {
	mu      sync.Mutex
	running bool
	opened  int
	sent    map[string]any
	polls   int
}

func (f *fakePeerEngine) reply(v any, out any) error {
	if out == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	return json.Unmarshal(raw, out)
}

func (f *fakePeerEngine) Get(_ context.Context, path string, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case path == "/api/peer-send/targets":
		targets := []map[string]any{}
		if f.running {
			targets = append(targets, map[string]any{"id": "s1", "name": "core-sw", "type": "ssh", "connected": true, "active": true}, map[string]any{"id": "s2", "name": "lab", "connected": false})
		}
		return f.reply(map[string]any{"name": "Network Toolkit Terminal", "receiver": "standalone", "running": f.running, "ready": f.running, "targets": targets}, out)
	case strings.HasPrefix(path, "/api/peer-send/result?requestId=r9"):
		f.polls++
		state := "queued"
		if f.polls > 1 {
			state = "done"
		}
		return f.reply(map[string]any{"requestId": "r9", "state": state, "outcome": "sent", "name": "Network Toolkit Terminal"}, out)
	}
	return nil
}

func (f *fakePeerEngine) Post(_ context.Context, path string, body, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch path {
	case "/api/peer-send/open":
		f.opened++
		f.running = true
		return f.reply(map[string]any{"running": true}, out)
	case "/api/peer-send/send":
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &f.sent)
		return f.reply(map[string]any{"requestId": "r9", "state": "queued", "name": "Network Toolkit Terminal"}, out)
	}
	return nil
}

// Send to terminal from the standalone Text Editor opens the Terminal when
// nothing runs, lists only connected sessions, and reports the result.
func TestPeerSendFromEditor(t *testing.T) {
	nativeuitest.LoadIcons(t)
	root := &ui.Box{}
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), root)
	u.Resize(ui.Size{W: 1280, H: 800})
	queue := make(chan func(), 64)
	var notes []string
	f := &fakePeerEngine{}
	p := &PeerSend{X: &u.Ctx, Engine: f, Post: func(fn func()) { queue <- fn }, Note: func(text, kind string) { notes = append(notes, kind+":"+text) }, Interval: time.Millisecond}
	pump := func(done func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !done() {
			select {
			case fn := <-queue:
				fn()
			case <-deadline:
				t.Fatalf("timed out; notes %v", notes)
			}
		}
	}
	p.Open(EditorSend{Name: "notes.txt", Selection: "show clock", Content: "show clock\nshow vlan\n"})
	pump(func() bool { return topDialog(u) != nil })
	if f.opened != 1 {
		t.Fatalf("opened %d", f.opened)
	}
	d := topDialog(u)
	var send *ui.Button
	var sel *ui.Select
	ui.Walk(d, func(x ui.Widget) bool {
		if b, ok := x.(*ui.Button); ok && b.Text == "Send to terminal" {
			send = b
		}
		if s, ok := x.(*ui.Select); ok {
			sel = s
		}
		return true
	})
	if sel == nil || sel.Value != "s1" || len(sel.Options) != 1 {
		t.Fatalf("sessions %+v", sel)
	}
	send.OnClick()
	pump(func() bool { return len(notes) > 0 && strings.HasPrefix(notes[len(notes)-1], "success:") })
	if f.sent["session"] != "s1" || f.sent["text"] != "show clock" {
		t.Fatalf("sent %v", f.sent)
	}
	if last := notes[len(notes)-1]; last != "success:Sent to core-sw · SSH in Network Toolkit Terminal." {
		t.Fatalf("note %q", last)
	}
}
