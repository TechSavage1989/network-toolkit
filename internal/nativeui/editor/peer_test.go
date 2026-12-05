package editor

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/peersend"
)

// Text another app sends (peer send) opens as a new document and is
// acknowledged as inserted; the editor lists its documents.
func TestEditorReceivesPeerText(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Light)
	p := e.peerProvider(peerOwnName)
	var got *peersend.Result
	p.Receive(peersend.Request{RequestID: "r1", Target: "new", Where: "end", Text: "show vlan\n"}, func(r peersend.Result) { got = &r })
	if got == nil || !got.OK || got.Outcome != "inserted" {
		t.Fatalf("result %+v", got)
	}
	l.pump(t, func() bool {
		if e.active == nil {
			return false
		}
		s, _ := e.active.Line(0)
		return s == "show vlan" && e.active.Dirty()
	})
	targets := p.Targets()
	last := targets[len(targets)-1]
	if last.ID != e.active.UID || !last.Unsaved || !last.Active {
		t.Fatalf("targets %+v", targets)
	}
	r := e.receivePeer(peersend.Request{RequestID: "r2", Target: "gone", Text: "x"}, peerOwnName)
	if r.OK || r.Error != "That document is no longer open. Nothing was added." {
		t.Fatalf("missing document %+v", r)
	}
}

// A request is refused while a dialog is open.
func TestEditorRefusesPeerTextUnderADialog(t *testing.T) {
	e, _, _, _, _ := newTestEditor(t, ui.Light)
	e.ask(askOptions{title: "Rename", message: "Name", accept: "OK"}, func(string) {})
	n := len(e.docs)
	r := e.receivePeer(peersend.Request{RequestID: "r3", Target: "new", Text: "x"}, peerOwnName)
	if r.OK || r.Error == "" || len(e.docs) != n {
		t.Fatalf("result %+v docs %d", r, len(e.docs))
	}
}
