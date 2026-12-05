package terminal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// fakeViews is the engine's terminal-views routes for one view "v1".
type fakeViews struct {
	mu            sync.Mutex
	snapshot      json.RawMessage
	workspace     json.RawMessage
	state         string
	revision      uint64
	workspaceView bool
	calls         []string
	accepted      bool
	ready         bool
}

func (f *fakeViews) viewJSON() map[string]any {
	v := map[string]any{"id": "v1", "sessionId": "a", "state": f.state, "revision": f.revision, "sessionIds": []string{"a"}}
	if f.workspaceView {
		v["workspace"] = true
		v["sessionId"] = ""
		v["sessionIds"] = []string{"a", "b"}
	}
	return v
}

func (f *fakeViews) stateJSON() map[string]any {
	owners := map[string]any{}
	if f.state != "" && !f.accepted {
		owners["a"] = map[string]any{"viewId": "v1", "revision": f.revision, "ready": f.ready}
		if f.workspaceView {
			owners["b"] = map[string]any{"viewId": "v1", "revision": f.revision, "ready": f.ready}
		}
	} else {
		owners["a"] = map[string]any{"viewId": "", "revision": f.revision, "ready": true}
	}
	views := []any{}
	if f.state != "" && !f.accepted {
		views = append(views, f.viewJSON())
	}
	return map[string]any{"available": true, "views": views, "owners": owners}
}

func (f *fakeViews) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Terminal-Revision"))
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.URL.Path == "/api/terminal-views" && r.Method == http.MethodGet:
		reply(f.stateJSON())
	case r.URL.Path == "/api/terminal-views" && r.Method == http.MethodPost:
		var req struct {
			SessionID string          `json:"sessionId"`
			Snapshot  json.RawMessage `json:"snapshot"`
		}
		_ = json.Unmarshal(body, &req)
		f.snapshot, f.state, f.revision = req.Snapshot, "opening", f.revision+1
		reply(map[string]any{"view": f.viewJSON(), "viewState": f.stateJSON()})
	case r.URL.Path == "/api/terminal-views/workspace":
		var req struct {
			Workspace json.RawMessage `json:"workspace"`
		}
		_ = json.Unmarshal(body, &req)
		f.workspace, f.state, f.workspaceView, f.revision = req.Workspace, "opening", true, f.revision+1
		reply(map[string]any{"view": f.viewJSON(), "viewState": f.stateJSON()})
	case r.URL.Path == "/api/terminal-views/v1/reattach":
		f.state = "return_requested"
		reply(map[string]any{"ok": true})
	case r.URL.Path == "/api/terminal-views/v1/snapshot":
		out := map[string]any{"view": f.viewJSON(), "session": map[string]any{"id": "a", "type": "ssh", "host": "192.0.2.5", "state": "connected"}}
		if f.workspaceView {
			out["workspace"] = f.workspace
			out["sessions"] = []any{map[string]any{"id": "a", "type": "ssh", "host": "192.0.2.5", "state": "connected"}, map[string]any{"id": "b", "type": "ssh", "host": "192.0.2.6", "state": "connected"}}
		} else {
			out["snapshot"] = f.snapshot
		}
		reply(out)
	case r.URL.Path == "/api/terminal-views/v1/accept":
		f.accepted, f.revision = true, f.revision+1
		reply(map[string]any{"viewState": f.stateJSON()})
	case r.URL.Path == "/api/terminal-views/current":
		out := map[string]any{"view": f.viewJSON(), "session": map[string]any{"id": "a", "type": "ssh", "host": "192.0.2.5", "state": "connected"}, "snapshot": f.snapshot}
		reply(out)
	case r.URL.Path == "/api/terminal-views/current/ready":
		f.ready, f.state = true, "detached"
		reply(map[string]any{"view": f.viewJSON(), "viewState": f.stateJSON()})
	case r.URL.Path == "/api/terminal-views/current/reattach":
		var req struct {
			Snapshot json.RawMessage `json:"snapshot"`
		}
		_ = json.Unmarshal(body, &req)
		f.snapshot, f.state = req.Snapshot, "returned"
		reply(map[string]any{"ok": true})
	default:
		http.NotFound(w, r)
	}
}

func screenText(s *session) string {
	var b strings.Builder
	_, rows := s.view.Emu.Size()
	for i := 0; i < s.view.Emu.Lines() && i < rows+50; i++ {
		if l := s.view.Emu.Line(i); l != nil {
			b.WriteString(l.String())
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// TestDetachAndReattachSession follows detachTerminal, the linked window's
// placeholder and acceptReturnedTerminal: the screen travels as a snapshot
// and comes back with the output the other window added.
func TestDetachAndReattachSession(t *testing.T) {
	f := &fakeViews{}
	w, _, settle := engineWorkspace(t, f)
	w.dv.views.Available = true
	w.active = "a"
	a := w.sessions["a"]
	w.apply(&Batch{Next: 1, Events: []Event{{Seq: 1, SessionID: "a", Type: "output", Data: []byte("switch-core# show version\r\n")}}})
	w.sync()
	if w.detach.Disabled {
		t.Fatal("Detach should be offered")
	}
	w.detachSession(a)
	settle()
	if f.snapshot == nil {
		t.Fatal("no snapshot was sent")
	}
	var snap screenSnapshot
	if err := json.Unmarshal(f.snapshot, &snap); err != nil || snap.After != 1 || snap.Config == nil || snap.Config.CredentialID != "" || !strings.Contains(snap.Data, "show version") {
		t.Fatalf("snapshot %+v %v", snap, err)
	}
	if !w.remote(a) || w.placeholder(a) == "" || !strings.Contains(w.placeholder(a), "Reattach session") {
		t.Fatalf("session should be shown elsewhere: %q", w.placeholder(a))
	}
	if w.detach.Text != "Reattach session" {
		t.Fatalf("button %q", w.detach.Text)
	}
	// Output for a session another window shows is not drawn here.
	w.apply(&Batch{Next: 2, Events: []Event{{Seq: 2, SessionID: "a", Type: "output", Data: []byte("hidden\r\n")}}})
	if strings.Contains(screenText(a), "hidden") {
		t.Fatal("drew output of a moved session")
	}
	w.send(a, "x", "user")
	if a.input.Queued() != 0 {
		t.Fatal("typed into a moved session")
	}
	w.requestReattach(a)
	settle()
	// The linked window returns a newer screen.
	f.mu.Lock()
	snap.Data = strings.Replace(snap.Data, "show version", "show clock  ", 1)
	snap.After = 2
	f.snapshot, _ = json.Marshal(snap)
	f.state = "returned"
	f.mu.Unlock()
	w.pollViews()
	settle()
	if w.remote(a) || a.awaiting || a.busy {
		t.Fatalf("session did not come back: remote=%v awaiting=%v", w.remote(a), a.awaiting)
	}
	if !strings.Contains(screenText(a), "show clock") {
		t.Fatalf("returned screen missing: %q", screenText(a))
	}
	if !f.accepted {
		t.Fatal("return was not accepted")
	}
	if w.detach.Text != "Detach" || w.revision("a") != f.revision {
		t.Fatalf("after return: %q rev %d", w.detach.Text, w.revision("a"))
	}
}

// TestDetachedWindowRestoresAndReturns follows initDetachedTerminal and
// returnDetachedTerminal in the linked window itself.
func TestDetachedWindowRestoresAndReturns(t *testing.T) {
	f := &fakeViews{}
	src, _, settle := engineWorkspace(t, f)
	src.apply(&Batch{Next: 4, Events: []Event{{Seq: 4, SessionID: "a", Type: "output", Data: []byte("router> ping 192.0.2.1\r\n")}}})
	snap, err := src.capture(src.sessions["a"])
	if err != nil {
		t.Fatal(err)
	}
	f.snapshot, _ = json.Marshal(snap)
	f.state, f.revision = "opening", 3

	w, _, settle2 := engineWorkspace(t, f)
	_ = settle
	for id := range w.sessions {
		delete(w.sessions, id)
	}
	w.order, w.panes, w.active = nil, [4]string{}, ""
	w.dv.view = &app.ViewInfo{Kind: app.ViewTerminal, ID: "v1"}
	closed := false
	w.shell.ForceClose = func() { closed = true }
	w.shell.BeforeClose = append(w.shell.BeforeClose, w.beforeClose)
	w.initDetached()
	settle2()
	a := w.sessions["a"]
	if a == nil || !w.dv.ready || len(w.sessions) != 1 {
		t.Fatalf("view not restored: ready=%v sessions=%d", w.dv.ready, len(w.sessions))
	}
	if !w.single() || !w.tabs.Hidden || w.layout().Kind != "single" {
		t.Fatal("one-session window chrome")
	}
	if !strings.Contains(screenText(a), "ping 192.0.2.1") || a.lastSeq != 4 || w.dv.feedAfter != 4 {
		t.Fatalf("screen %q seq %d", screenText(a), a.lastSeq)
	}
	if !w.canMutate(a) {
		t.Fatal("ready window owns its session")
	}
	// Events of other sessions are not listed in a one-session window.
	w.apply(&Batch{Next: 5, Sessions: []SessionInfo{{ID: "b", Type: "ssh", State: "connected"}}})
	if w.sessions["b"] != nil {
		t.Fatal("listed another window's session")
	}
	w.apply(&Batch{Next: 6, Events: []Event{{Seq: 6, SessionID: "a", Type: "output", Data: []byte("!!!!!\r\n")}}})
	if w.shell.CanClose() {
		t.Fatal("closing must return the session first")
	}
	settle2()
	if !closed || !w.dv.returned {
		t.Fatal("window did not close after returning")
	}
	var back screenSnapshot
	_ = json.Unmarshal(f.snapshot, &back)
	if back.After != 6 || !strings.Contains(back.Data, "!!!!!") {
		t.Fatalf("returned snapshot after=%d", back.After)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, "POST /api/terminal-views/current/ready") {
			return
		}
	}
	t.Fatal("ready was not sent")
}

// TestDetachAndReattachWorkspace follows detachTerminalWorkspace and
// acceptReturnedTerminalWorkspace: every session and the pane layout move
// and come back.
func TestDetachAndReattachWorkspace(t *testing.T) {
	f := &fakeViews{}
	w, _, settle := engineWorkspace(t, f)
	w.dv.views.Available = true
	w.setLayout(Layout{Kind: "columns", ColumnRatio: .5, RowRatio: .5})
	w.panes = [4]string{"a", "b"}
	w.paneFocus, w.active = 1, "b"
	w.sync()
	w.detachWorkspace()
	settle()
	var ws workspaceSnapshot
	if err := json.Unmarshal(f.workspace, &ws); err != nil || len(ws.Sessions) != 2 || ws.Active != "b" || ws.Panes[0] != "a" || ws.Display == nil {
		t.Fatalf("workspace %+v %v", ws, err)
	}
	if !w.remote(w.sessions["a"]) || !w.remote(w.sessions["b"]) || len(w.workspaceEntries()) != 0 {
		t.Fatal("sessions should be in the linked window")
	}
	if w.detach.Text != "Reattach workspace" {
		t.Fatalf("button %q", w.detach.Text)
	}
	w.panes = [4]string{}
	f.mu.Lock()
	f.state = "returned"
	f.mu.Unlock()
	w.pollViews()
	settle()
	if w.remote(w.sessions["a"]) || w.remote(w.sessions["b"]) {
		t.Fatal("workspace did not come back")
	}
	if w.panes[0] != "a" || w.panes[1] != "b" || w.active != "b" || w.paneFocus != 1 {
		t.Fatalf("panes %v active %q focus %d", w.panes, w.active, w.paneFocus)
	}
}

// TestSendFromEditor follows editor-send-terminal.js: the dialog lists the
// connected sessions and the text goes through the paste path without an
// added Enter.
func TestSendFromEditor(t *testing.T) {
	f := &fakeViews{}
	w, u, settle := engineWorkspace(t, f)
	if err := SendFromEditor(w.shell, EditorSend{Name: "notes.txt", Selection: "show clock"}); err != nil {
		t.Fatal(err)
	}
	d := topDialog(u)
	if d == nil || d.Title != "Send to terminal" {
		t.Fatal("dialog did not open")
	}
	var send *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if b, ok := x.(*ui.Button); ok && b.Text == "Send to terminal" {
			send = b
		}
		return send == nil
	})
	send.OnClick()
	settle()
	a := w.sessions[w.active]
	got := ""
	for _, c := range a.input.chunks {
		got += string(c.data)
	}
	if got != "show clock" {
		t.Fatalf("sent %q", got)
	}
	empty, _ := testWorkspace(t)
	if err := SendFromEditor(empty.shell, EditorSend{Content: "x"}); err == nil || !strings.Contains(err.Error(), "No terminal session") {
		t.Fatalf("err %v", err)
	}
}
