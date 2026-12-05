package editor

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

// Text another app sends (peer send) opens as a new document, the editor
// reports its documents, and the request is acknowledged as inserted.
func TestStandaloneEditorReceivesPeerText(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Light)
	var mu sync.Mutex
	queued := map[string]any{"requestId": "r1", "target": "new", "where": "end", "text": "show vlan\n"}
	var reports []json.RawMessage
	var acks []map[string]any
	stop := make(chan struct{})
	defer close(stop)
	get := func(_ context.Context, route string, out any) error {
		mu.Lock()
		defer mu.Unlock()
		if route != "/api/peer-send/inbox" {
			t.Errorf("route %q", route)
		}
		body := map[string]any{"request": queued, "report": queued != nil, "kind": "editor"}
		queued = nil
		raw, _ := json.Marshal(body)
		return json.Unmarshal(raw, out)
	}
	post := func(_ context.Context, route string, body, _ any) error {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := json.Marshal(body)
		switch route {
		case "/api/peer-send/report":
			reports = append(reports, raw)
		case "/api/peer-send/ack":
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			acks = append(acks, m)
		default:
			t.Errorf("route %q", route)
		}
		return nil
	}
	e.pollPeer(get, post, stop)
	l.pump(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		if len(acks) != 1 || e.active == nil {
			return false
		}
		s, _ := e.active.Line(0)
		return s == "show vlan" && e.active.Dirty()
	})
	mu.Lock()
	ack := acks[0]
	mu.Unlock()
	if ack["requestId"] != "r1" || ack["ok"] != true || ack["outcome"] != "inserted" {
		t.Fatalf("ack %v", ack)
	}
	l.pump(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		if len(reports) == 0 {
			return false
		}
		var v struct{ Targets []peerDoc }
		_ = json.Unmarshal(reports[len(reports)-1], &v)
		return len(v.Targets) > 0 && v.Targets[len(v.Targets)-1].ID == e.active.UID && v.Targets[len(v.Targets)-1].Unsaved
	})
}

// A request is refused while a dialog is open, and a tab hand-over is refused.
func TestStandaloneEditorRefusesPeerTextUnderADialog(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Light)
	e.ask(askOptions{title: "Rename", message: "Name", accept: "OK"}, func(string) {})
	if !e.dialogOpen() {
		t.Fatal("no dialog")
	}
	ack := map[string]any{"ok": false}
	in := peerInbox{Kind: "editor"}
	raw, _ := json.Marshal(map[string]any{"requestId": "r2", "target": "new", "text": "x"})
	_ = json.Unmarshal([]byte(`{"request":`+string(raw)+`}`), &in)
	n := len(e.docs)
	e.receivePeer(in, ack)
	if ack["ok"] != false || ack["error"] == nil || len(e.docs) != n {
		t.Fatalf("ack %v docs %d", ack, len(e.docs))
	}
	in.Kind = "documents"
	ack = map[string]any{"ok": false}
	e.receivePeer(in, ack)
	if ack["ok"] != false || ack["error"] == nil {
		t.Fatalf("hand-over ack %v", ack)
	}
	_ = l
}
