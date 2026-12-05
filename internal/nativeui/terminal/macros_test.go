package terminal

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// fakeAutomation answers /api/terminal-automation/ like the engine: two
// targets, a library with a revision, /send rows and started runs.
type fakeAutomation struct {
	mu       sync.Mutex
	lib      macroLibrary
	sends    []macros.SendRequest
	starts   []macros.StartRequest
	puts     int
	conflict bool
}

func (f *fakeAutomation) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("X-Session-Token") != "token" {
		http.Error(w, `{"error":"no token"}`, 403)
		return
	}
	out := json.NewEncoder(w)
	path := strings.TrimPrefix(r.URL.Path, "/api/terminal-automation")
	switch {
	case path == "/targets":
		out.Encode(map[string]any{"targets": []macros.Target{{ID: "a", Generation: 3, Label: "switch-core", Type: "ssh", Host: "192.0.2.5"}, {ID: "b", Generation: 1, Label: "switch-2", Type: "ssh", Host: "192.0.2.6"}}})
	case path == "/runs" && r.Method == "GET":
		out.Encode(map[string]any{"runs": []macros.Run{}})
	case path == "/runs" && r.Method == "POST":
		var req macros.StartRequest
		json.NewDecoder(r.Body).Decode(&req)
		f.starts = append(f.starts, req)
		run := macros.Run{ID: "run1", MacroID: req.Macro.ID, Name: req.Macro.Name, State: "running"}
		for _, t := range req.Targets {
			run.Targets = append(run.Targets, macros.RunTarget{ID: t.ID, Generation: t.Generation, State: "running", Total: 1})
		}
		w.WriteHeader(201)
		out.Encode(map[string]any{"run": run})
	case path == "/library" && r.Method == "GET":
		out.Encode(f.lib)
	case path == "/library" && r.Method == "PUT":
		var next macroLibrary
		json.NewDecoder(r.Body).Decode(&next)
		if f.conflict || next.Revision != f.lib.Revision {
			w.WriteHeader(409)
			out.Encode(map[string]string{"error": "The macro library changed in another window."})
			return
		}
		f.puts++
		next.Revision = "rev" + string(rune('0'+f.puts))
		f.lib = next
		out.Encode(next)
	case path == "/send":
		var req macros.SendRequest
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &req)
		f.sends = append(f.sends, req)
		if req.Method == "paced" {
			run := macros.Run{ID: "paced1", MacroID: "send-commands", State: "running"}
			for _, t := range req.Targets {
				run.Targets = append(run.Targets, macros.RunTarget{ID: t.ID, Generation: t.Generation, State: "running"})
			}
			out.Encode(map[string]any{"run": run})
			return
		}
		var rows []macros.SendTargetResult
		for _, t := range req.Targets {
			rows = append(rows, macros.SendTargetResult{ID: t.ID, Sent: true})
		}
		out.Encode(map[string]any{"targets": rows})
	default:
		http.NotFound(w, r)
	}
}

// macroWorkspace is testWorkspace talking to a fake engine; settle runs the
// work the requests post back to the window.
func macroWorkspace(t *testing.T, f *fakeAutomation) (*Workspace, *ui.UI, func()) {
	t.Helper()
	return engineWorkspace(t, http.HandlerFunc(f.serve))
}

// engineWorkspace is testWorkspace with two connected SSH terminals talking
// to a fake engine; settle runs the work the requests post back.
func engineWorkspace(t *testing.T, h http.Handler) (*Workspace, *ui.UI, func()) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	w, u := testWorkspace(t)
	queue := make(chan func(), 64)
	w.shell.SetPost(func(fn func()) { queue <- fn })
	w.api.E = engine.New(srv.URL, "token")
	w.shell.Engine = w.api.E
	settle := func() {
		t.Helper()
		idle := time.NewTimer(150 * time.Millisecond)
		deadline := time.After(5 * time.Second)
		for {
			select {
			case fn := <-queue:
				fn()
				u.Layout()
				idle.Reset(150 * time.Millisecond)
			case <-idle.C:
				return
			case <-deadline:
				t.Fatal("work did not finish")
			}
		}
	}
	w.apply(&Batch{Sessions: []SessionInfo{
		{ID: "a", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", State: "connected"},
		{ID: "b", Type: "ssh", Label: "switch-2", Host: "192.0.2.6", State: "connected"},
	}})
	u.Layout()
	return w, u, settle
}

func TestMacroCommandBarSendsToFixedRecipients(t *testing.T) {
	f := &fakeAutomation{lib: macroLibrary{Macros: []macros.Definition{}, Revision: "rev0"}}
	w, u, settle := macroWorkspace(t, f)
	m := w.mac
	m.refresh(true)
	settle()
	if len(m.targets) != 2 || !m.loaded {
		t.Fatalf("targets %v loaded %v", m.targets, m.loaded)
	}
	// One line, all terminals: a literal raw send with one Enter.
	m.mode = "all"
	m.renderTargets()
	if m.countL.Text != "2 terminals" || m.chooseB.Text != "View recipients" {
		t.Fatalf("recipients %q %q", m.countL.Text, m.chooseB.Text)
	}
	m.input.SetValue("show clock")
	m.send(true)
	settle()
	if len(f.sends) != 1 || f.sends[0].Text != "show clock\n" || f.sends[0].Method != "raw" || !f.sends[0].Execute || len(f.sends[0].Targets) != 2 || f.sends[0].Targets[0].Generation != 3 {
		t.Fatalf("send %+v", f.sends)
	}
	if m.input.Value != "" || m.result.text != "✓" {
		t.Fatalf("after send: input %q mark %q", m.input.Value, m.result.text)
	}
	// Several lines open the review with fixed recipients; the method is raw
	// here because the consoles are not at a prompt.
	m.input.SetValue("show version\nshow clock")
	if m.renderComposer(); m.sendB.Text != "Run commands" || m.insertB.Text != "Review paste" {
		t.Fatalf("labels %q %q", m.sendB.Text, m.insertB.Text)
	}
	m.send(true)
	u.Layout()
	p := m.review
	if p == nil || p.value() != "show version\nshow clock\n" || p.modeSel.Value != "raw" || p.submit.Text != "Paste all at once" {
		t.Fatalf("review %+v", p)
	}
	// A reconnect while the review is open refuses the send.
	m.targets[1].Generation = 2
	p.update()
	if !p.submit.Disabled || !strings.Contains(p.status.Text, "the connection changed") {
		t.Fatalf("changed recipient not refused: %q", p.status.Text)
	}
	m.targets[1].Generation = 1
	p.invalid = ""
	p.update()
	p.send()
	settle()
	if len(f.sends) != 2 || f.sends[1].Text != "show version\nshow clock\n" || m.review != nil || topDialog(u) != nil {
		t.Fatalf("review send %+v", f.sends)
	}
	// Insert only types one line without Enter and no method.
	m.mode = "current"
	w.active = "b"
	m.input.SetValue("abc")
	m.send(false)
	settle()
	if last := f.sends[len(f.sends)-1]; last.Text != "abc" || last.Execute || last.Method != "" || len(last.Targets) != 1 || last.Targets[0].ID != "b" {
		t.Fatalf("insert %+v", last)
	}
}

func TestMacroLibraryRunsAndRecording(t *testing.T) {
	f := &fakeAutomation{lib: macroLibrary{Revision: "rev0", Macros: []macros.Definition{
		{ID: "m1", Name: "Show interfaces", Shortcut: "Ctrl+Alt+1", Tags: []string{}, Parameters: []macros.Parameter{}, Steps: []macros.Step{{ID: "s1", Kind: "command", Text: "show ip interface brief"}}, WaitForPrompt: true, TimeoutMs: 30000, PacingMs: 100, Prompt: macros.DefaultPrompt},
	}}}
	w, u, settle := macroWorkspace(t, f)
	m := w.mac
	m.refresh(true)
	settle()
	w.sidebar.open("macros")
	u.Layout()
	if len(m.list.Children) != 1 || m.pins.Hidden != true {
		t.Fatalf("library rows %d", len(m.list.Children))
	}
	// Confirm runs Off runs a macro without values at once (its shortcut too).
	_ = w.store().Set("terminalMacroConfirmation", "never")
	w.active = "a"
	if !m.shortcut(&ui.Event{Kind: ui.KeyDown, Key: ui.Key('1'), Mods: ui.ModCtrl | ui.ModAlt}) {
		t.Fatal("shortcut not taken")
	}
	settle()
	if len(f.starts) != 1 || f.starts[0].Targets[0].ID != "a" || f.starts[0].Targets[0].Generation != 3 || len(m.runs) != 1 {
		t.Fatalf("starts %+v runs %d", f.starts, len(m.runs))
	}
	// Recording follows typed commands and saves them through the editor.
	m.record()
	s := w.sessions["a"]
	for _, c := range "show vlan" {
		w.send(s, string(c), "user")
	}
	w.send(s, "\x7f\x7fan brief\r", "user")
	if m.rec == nil || len(m.rec.steps) != 1 || m.rec.steps[0].Text != "show vlan brief" {
		t.Fatalf("recording %+v", m.rec)
	}
	if tr := m.last["a"]; tr == nil || tr.commands[len(tr.commands)-1] != "show vlan brief" {
		t.Fatalf("last command %+v", tr)
	}
	w.send(s, "enable secret s3cret\r", "user")
	if got := m.last["a"].commands; got[len(got)-1] != "enable secret {{secret}}" {
		t.Fatalf("secret not redacted: %q", got)
	}
	m.stopRecording()
	u.Layout()
	d := topDialog(u)
	if m.rec != nil || d == nil || d.Title != "Edit macro: Recorded task" {
		t.Fatalf("title %q", d.Title)
	}
	// Save: a new macro with the two recorded commands, against the revision.
	var save *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if b, ok := x.(*ui.Button); ok && b.Text == "Save macro" {
			save = b
		}
		return save == nil
	})
	save.OnClick()
	settle()
	if f.puts != 1 || len(f.lib.Macros) != 2 || f.lib.Macros[1].Name != "Recorded task" || len(f.lib.Macros[1].Steps) != 2 || f.lib.Macros[1].Parameters == nil {
		t.Fatalf("saved %+v", f.lib.Macros)
	}
	if topDialog(u) != nil || m.library.Revision != "rev1" {
		t.Fatalf("after save: revision %q", m.library.Revision)
	}
	// A save from an old revision is refused and the library is read again.
	f.conflict = true
	m.remove("m1", true)
	settle()
	if f.puts != 1 || len(m.library.Macros) != 2 {
		t.Fatal("conflicting save was applied")
	}
}

func TestMacroShortcutRules(t *testing.T) {
	for in, want := range map[string]string{"ctrl+alt+1": "Ctrl+Alt+1", "Ctrl+Shift+k": "Ctrl+Shift+K", "": ""} {
		if got, err := checkShortcut(in); err != nil || got != want {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"Ctrl+C", "Alt+1", "Ctrl+Shift+Tab", "Ctrl+Win+1"} {
		if _, err := checkShortcut(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	if got := redact("snmp-server community public RO"); got != "snmp-server community {{secret}} RO" {
		t.Fatal(got)
	}
	d := macros.Definition{Steps: []macros.Step{{Text: "copy tftp://{{server}} {{host}} {{password}}"}}}
	detectParameters(&d)
	if len(d.Parameters) != 2 || d.Parameters[0].Name != "server" || !d.Parameters[1].Secret || !d.Parameters[0].Required {
		t.Fatalf("params %+v", d.Parameters)
	}
}

func topDialog(u *ui.UI) *ui.Dialog {
	ov := u.Overlays()
	for i := len(ov) - 1; i >= 0; i-- {
		if d, ok := ov[i].Widget.(*ui.Dialog); ok {
			return d
		}
	}
	return nil
}
