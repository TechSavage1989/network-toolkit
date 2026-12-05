package terminal

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// TestStandaloneTerminalHidesOtherTools follows standalone-apps.js: the
// standalone Terminal shows the Terminal alone, without the File Transfer
// page, FTP rows or Text Editor actions, and keeps the theme in its rail.
func TestStandaloneTerminalHidesOtherTools(t *testing.T) {
	sftp, ftp, edit, prefer, send, docs := OpenSFTPTool, OpenFTPEntry, EditRemoteFile, PreferEditorConnection, SendToEditor, EditorDocuments
	t.Cleanup(func() {
		OpenSFTPTool, OpenFTPEntry, EditRemoteFile, PreferEditorConnection, SendToEditor, EditorDocuments = sftp, ftp, edit, prefer, send, docs
	})
	nativeuitest.LoadIcons(t)
	s := app.NewStandaloneShell(nil, "0.0.0", "terminal")
	s.SetPost((&queuedPoster{}).post)
	if s.Standalone() != "terminal" || s.View() != nil {
		t.Fatal("standalone shell")
	}
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), s)
	u.Resize(ui.Size{W: 1024, H: 700})
	u.Layout()
	var w *Workspace
	ui.Walk(s, func(x ui.Widget) bool {
		if ws, ok := x.(*Workspace); ok {
			w = ws
		}
		return w == nil
	})
	if w == nil {
		t.Fatal("the Terminal page is not shown")
	}
	if OpenSFTPTool != nil || OpenFTPEntry != nil || SendToEditor != nil || EditRemoteFile != nil {
		t.Fatal("other tools are still offered")
	}
	if b := w.actionBtns["sftp"]; b.Text != "Browse SFTP" {
		t.Fatalf("SFTP action %q", b.Text)
	}
	if !w.cons.send.Hidden {
		t.Fatal("Send to Text Editor shown without an editor")
	}
	theme := false
	ui.Walk(w.sidebar.rail, func(x ui.Widget) bool {
		if b, ok := x.(*ibtn); ok && b.Label == "Switch color theme" {
			theme = true
		}
		return true
	})
	if !theme {
		t.Fatal("no theme button in the rail")
	}
}

// TestOpenTerminalConnectFromAnotherPage follows connectDeviceTerminal: the
// Terminal shows with its form prefilled for the device, and nothing
// connects.
func TestOpenTerminalConnectFromAnotherPage(t *testing.T) {
	w, _ := testWorkspace(t)
	app.OpenTerminalConnect(w.shell, app.TerminalRequest{Type: "telnet", Host: "192.0.2.9", Port: 23})
	if w.cform == nil {
		w.Layout(w.x, w.Bounds)
	}
	f := w.cform
	if f == nil || f.draft.Type != "telnet" || f.draft.Host != "192.0.2.9" || f.draft.Port != 23 || f.draft.CredentialID != "" {
		t.Fatalf("form %+v", f)
	}
	if len(w.sessions) != 0 {
		t.Fatal("a session was started")
	}
	f.d.Close()
}
