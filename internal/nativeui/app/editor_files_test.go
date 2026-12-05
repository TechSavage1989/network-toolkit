package app

import (
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// The editor's Files and Connections panels show the File Transfer page's
// clients: one model, several views.
func TestEditorFilesShareTheTransferClient(t *testing.T) {
	nativeuitest.LoadIcons(t)
	srv, posts := fakeTransferEngine(t)
	queue := make(chan func(), 512)
	shell := NewShell(engine.New(srv.URL, "token"), "0.0.0")
	shell.SetPost(func(fn func()) { queue <- fn })
	shell.Show("tools")
	f := NewEditorFiles(shell, "ssh", "local")
	if shell.Active != "tools" || shell.title.Text == "SFTP" {
		t.Fatalf("building the panels changed the page: %q %q", shell.Active, shell.title.Text)
	}
	files, conns := f.Files().(*editorFilesBox), f.Connections().(*editorFilesBox)
	files.FixedW, conns.FixedW = 320, 340
	root := ui.HBox(8, files, conns)
	root.Align = ui.AlignStretch
	u := ui.NewUI(ui.Light, nativeuitest.NewHost(), root)
	u.Resize(ui.Size{W: 700, H: 900})
	u.Layout()
	settle := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-queue:
				fn()
				u.Layout()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
		u.Layout()
	}
	p := transferPageOf(shell)
	c := p.clients["ssh"]
	settle("the local folder", func() bool { return c.local.loaded })
	text := nativeuitest.SVG(u, ui.Size{W: 700, H: 900})
	nativeuitest.Render(t, u, ui.Size{W: 700, H: 900}, "editor-files-0")
	for _, want := range []string{"Choose a connection ›", "Open", "New file", "New folder", "Actions", "This computer", "archive", "Activity", "Connection source", "Connect / Browse"} {
		if !strings.Contains(text, want) {
			t.Errorf("panels do not show %q", want)
		}
	}
	if !f.quick["open"].Disabled {
		t.Error("Open is enabled with nothing selected")
	}
	// Opening a local file hands it to the editor.
	var got []EditorFileRef
	OpenInEditor = func(_ *Shell, ref EditorFileRef) error { got = append(got, ref); return nil }
	defer func() { OpenInEditor = nil }()
	v := f.views["ssh"]
	v.panes.local.list.OnOpen(rbEntry{Name: "switch-2-2026-11-01.cfg", Path: `C:\Users\operator\switch-2-2026-11-01.cfg`})
	if len(got) != 0 {
		t.Fatal("opened a file that is not the selection")
	}
	c.local.selected = map[string]bool{`C:\Users\operator\switch-2-2026-11-01.cfg`: true}
	c.refreshView()
	if f.quick["open"].Disabled {
		t.Error("Open stays disabled with one file selected")
	}
	f.quick["open"].OnClick()
	if len(got) != 1 || got[0].Side != "local" || got[0].Name != "switch-2-2026-11-01.cfg" || got[0].Binding()["kind"] != "local" || got[0].Check() != nil {
		t.Fatalf("local open %+v", got)
	}
	// Connect in the Connections panel; the File Transfer page's view (built
	// later) shows the same connection.
	c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint, c.cfg.password = "192.0.2.12", "operator", "SHA256:exampleexampleexample", "secret"
	c.connect()
	settle("the connection", func() bool { return c.connected && c.remote.loaded })
	if f.compact["ssh"].Text != "192.0.2.12:22 ›" {
		t.Errorf("compact endpoint %q", f.compact["ssh"].Text)
	}
	p.setMode("client")
	if pv := p.views["ssh"]; pv == nil || pv.c != c || c.view != pv || len(c.views) != 2 {
		t.Fatalf("the page did not reuse the client: %v %d", p.views["ssh"], len(c.views))
	}
	f.SetSide("remote")
	c.remote.selected = map[string]bool{"/backups/ap-floor2.cfg": true}
	c.refreshView()
	f.quick["open"].OnClick()
	if len(got) != 2 {
		t.Fatal("the remote file was not opened")
	}
	r := got[1]
	if r.Side != "remote" || r.Protocol != "ssh" || r.Path != "/backups/ap-floor2.cfg" || r.Binding()["connectionId"] != "conn1" || !strings.HasPrefix(r.ID, "ssh:remote:") {
		t.Fatalf("remote ref %+v", r)
	}
	var read map[string]any
	if err := r.Call("read-text", map[string]any{"path": r.Path}, &read); err != nil {
		t.Fatal(err)
	}
	last := posts()[len(posts())-1]
	if last["action"] != "read-text" || last["connectionId"] != "conn1" || last["password"] != nil {
		t.Errorf("read request %v", last)
	}
	// After the connection changes, the document refuses to touch it.
	c.disconnect()
	settle("the disconnect", func() bool { return !c.connected })
	if err := r.Call("write-text", map[string]any{"path": r.Path}, nil); err == nil || !strings.Contains(err.Error(), "Reopen this file") {
		t.Errorf("wrote after the connection changed: %v", err)
	}
	if !f.quick["open"].Disabled || !f.quick["newFile"].Disabled {
		t.Error("remote actions stay enabled while disconnected")
	}
	nativeuitest.Render(t, u, ui.Size{W: 700, H: 900}, "editor-files")
}
