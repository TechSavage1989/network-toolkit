package terminal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/peersend"
)

// Text from the other app goes through deliver (the paste path, no Enter)
// to a connected session of this window, and never past an open dialog.
func TestPeerReceiveTerminal(t *testing.T) {
	w, u, settle := engineWorkspace(t, &fakeViews{})
	targets := w.peerTargets()
	if len(targets) != 2 || targets[0].ID != "a" || targets[0].Name != "switch-core" || !targets[0].Connected {
		t.Fatalf("targets %+v", targets)
	}
	var got []peersend.Result
	done := func(r peersend.Result) { got = append(got, r) }
	w.peerReceive(peersend.Request{RequestID: "r1", Session: "b", Text: "show clock"}, done)
	settle()
	if len(got) != 1 || !got[0].OK || got[0].Outcome != "sent" || w.active != "b" {
		t.Fatalf("result %+v active %s", got, w.active)
	}
	sent := ""
	for _, c := range w.sessions["b"].input.chunks {
		sent += string(c.data)
	}
	if sent != "show clock" {
		t.Fatalf("sent %q", sent)
	}
	w.peerReceive(peersend.Request{RequestID: "r2", Session: "zz", Text: "x"}, done)
	if got[1].OK || !strings.Contains(got[1].Error, "no longer connected") {
		t.Fatalf("unknown session %+v", got[1])
	}
	d := ui.NewDialog("Other", ui.Text("x", 13, ui.WeightNormal, ui.ToneText))
	d.Show(&u.Ctx)
	w.peerReceive(peersend.Request{RequestID: "r3", Session: "a", Text: "x"}, done)
	d.Close()
	if got[2].OK || !strings.Contains(got[2].Error, "A dialog is open") {
		t.Fatalf("dialog %+v", got[2])
	}
}

type fakePeerEditor struct {
	fakeViews
	pmu  sync.Mutex
	sent map[string]any
}

func (f *fakePeerEditor) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	reply := func(v any) { _ = json.NewEncoder(rw).Encode(v) }
	switch r.URL.Path {
	case "/api/peer-send/send":
		f.pmu.Lock()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &f.sent)
		f.pmu.Unlock()
		reply(map[string]any{"requestId": "q1", "state": "queued", "name": "Network Toolkit Text Editor"})
	case "/api/peer-send/result":
		reply(map[string]any{"requestId": "q1", "state": "done", "outcome": "inserted"})
	default:
		f.fakeViews.ServeHTTP(rw, r)
	}
}

// Send to Text Editor in the standalone Terminal lists the other app's
// documents and sends {target, where, text, label} through peer send.
func TestPeerSendToEditorFromTerminal(t *testing.T) {
	f := &fakePeerEditor{}
	w, u, settle := engineWorkspace(t, f)
	var info peerTargets
	_ = json.Unmarshal([]byte(`{"name":"Network Toolkit Text Editor","running":true,"ready":true,"targets":[{"id":"d1","name":"notes.txt","active":true},{"id":"d2","name":"held.txt","busy":true}]}`), &info)
	s := w.sessions[w.active]
	w.openSendToEditor(s, "", "Version 16.1", "Last command output", false, peerDocs(info), &info)
	d := topDialog(u)
	if d == nil || d.Title != "Send to Text Editor" {
		t.Fatal("dialog did not open")
	}
	var send *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if b, ok := x.(*ui.Button); ok && b.Text == "Send to editor" {
			send = b
		}
		return true
	})
	var where *ui.Select
	ui.Walk(d, func(x ui.Widget) bool {
		if sel, ok := x.(*ui.Select); ok && sel.Label == "Insert at" {
			where = sel
		}
		return true
	})
	where.Value = "end"
	send.OnClick()
	settle()
	f.pmu.Lock()
	defer f.pmu.Unlock()
	if f.sent["target"] != "d1" || f.sent["where"] != "end" || f.sent["text"] != "Version 16.1" || f.sent["label"] != "Last command output from "+s.info.Label {
		t.Fatalf("sent %v", f.sent)
	}
	if topDialog(u) != nil {
		t.Fatal("dialog still open")
	}
}
