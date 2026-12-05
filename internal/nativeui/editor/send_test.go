package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/terminal"
)

func TestSendToEditorAddsTextAsAnEdit(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	// A new document gets the text.
	if err := e.sendText(terminal.EditorInsert{Text: "show version\nuptime 3 days\n", Title: "lab"}); err != nil {
		t.Fatal(err)
	}
	l.pump(t, func() bool { d := e.active; return d != nil && !d.Loading && !d.Busy() && d.Units() > 0 })
	d := e.active
	if s, _ := d.Line(0); s != "show version" || !d.Dirty() {
		t.Fatalf("new document line %q dirty %v", s, d.Dirty())
	}
	// An open file: end adds a line of its own, start and line n insert
	// at a line start.
	path := filepath.Join(t.TempDir(), "switch.cfg")
	if err := os.WriteFile(path, []byte("hostname sw-1\ninterface 1/1\n  description uplink"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != d && !e.active.Loading })
	f := e.active
	docs := e.docsFor()
	if len(docs) != 2 || docs[1].ID != f.UID || !docs[1].Active || docs[1].Busy {
		t.Fatalf("documents %+v", docs)
	}
	lines := func() []string {
		var out []string
		for n := int64(0); n < f.Lines(); n++ {
			s, _ := f.Line(n)
			out = append(out, s)
		}
		return out
	}
	steps := []struct {
		req  terminal.EditorInsert
		want string
	}{
		{terminal.EditorInsert{Document: f.UID, Where: "end", Text: "! end"}, "hostname sw-1|interface 1/1|  description uplink|! end"},
		{terminal.EditorInsert{Document: f.UID, Where: "start", Text: "! start\n"}, "! start|hostname sw-1|interface 1/1|  description uplink|! end"},
		{terminal.EditorInsert{Document: f.UID, Where: "line", Line: 3, Text: "! three\n"}, "! start|hostname sw-1|! three|interface 1/1|  description uplink|! end"},
		{terminal.EditorInsert{Document: f.UID, Where: "line", Line: 99, Text: "! past"}, "! start|hostname sw-1|! three|interface 1/1|  description uplink|! end! past"},
	}
	for _, s := range steps {
		if err := e.sendText(s.req); err != nil {
			t.Fatal(err)
		}
		l.pump(t, func() bool { return !f.Busy() && !f.locked && f.loaded })
		if got := strings.Join(lines(), "|"); got != s.want {
			t.Fatalf("%+v: %q", s.req, got)
		}
	}
	if !f.Dirty() {
		t.Fatal("inserted text left the document saved")
	}
	// Undo removes the last insertion.
	e.history(false)
	l.pump(t, func() bool {
		return !f.Busy() && strings.Join(lines(), "|") == "! start|hostname sw-1|! three|interface 1/1|  description uplink|! end"
	})

	// Pick a position: the bar waits for Insert here.
	before := len(e.main.Children)
	if err := e.sendText(terminal.EditorInsert{Document: f.UID, Where: "pick", Text: "! picked\n"}); err != nil {
		t.Fatal(err)
	}
	u.Layout()
	if e.insertBar == nil || len(e.main.Children) != before+1 {
		t.Fatal("no insert bar")
	}
	var here *ui.Button
	var label string
	walkWidgets(e.insertBar, func(w ui.Widget) {
		switch v := w.(type) {
		case *ui.Button:
			if v.Text == "Insert here" {
				here = v
			}
		case *ui.Label:
			label += v.Text
		}
	})
	if here == nil || !strings.Contains(label, "Terminal output (1 line) is ready for switch.cfg.") {
		t.Fatalf("bar %q", label)
	}
	e.selectOffsets(f, 0, 0, 0, nil)
	here.OnClick()
	l.pump(t, func() bool {
		return !f.Busy() && !f.locked && strings.HasPrefix(strings.Join(lines(), "|"), "! picked|! start")
	})
	if e.insertBar != nil || len(e.main.Children) != before {
		t.Fatal("the bar stayed")
	}
	// A document under comparison cannot take text.
	e.cmp = &comparison{}
	if err := e.sendText(terminal.EditorInsert{Document: f.UID, Where: "end", Text: "x"}); err == nil || !strings.Contains(err.Error(), "comparison") {
		t.Fatalf("err %v", err)
	}
	e.cmp = nil
}

func walkWidgets(w ui.Widget, fn func(ui.Widget)) {
	fn(w)
	for _, c := range w.Base().Children {
		walkWidgets(c, fn)
	}
}
