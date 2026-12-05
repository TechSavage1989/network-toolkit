package editor

import (
	"errors"

	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/terminal"
)

// editors is the Text Editor of each window's shell, made when its page is
// first built.
var editors = map[*app.Shell]*Editor{}

func init() {
	terminal.EditRemoteFile = editRemoteFile
	terminal.PreferEditorConnection = preferEditorConnection
}

// editorOf shows the Text Editor page of sh and returns its editor.
func editorOf(sh *app.Shell) *Editor {
	sh.Show("editor")
	return editors[sh]
}

// editRemoteFile is Edit (and + File) in the Terminal's SFTP sidebar: the
// file opens as an engine-held document bound to that SSH session
// (binding {kind:'terminal', sessionId, revision}, as terminal-sftp-sidebar.js
// does), so it is read and saved through the engine's checks of that session.
func editRemoteFile(sh *app.Shell, f terminal.RemoteFile) error {
	e := editorOf(sh)
	if e == nil {
		return errors.New("The Text Editor is not available.")
	}
	e.openRemote(f)
	return nil
}

// preferEditorConnection is the sidebar's Text Editor button: the editor
// with its Files panel showing (preferConnection in the page). The Files
// panel picks the terminal's connection once it is rebuilt.
func preferEditorConnection(sh *app.Shell, sessionID, path string) {
	e := editorOf(sh)
	if e == nil {
		return
	}
	e.preferred = &preferredSource{source: "terminal:" + sessionID, path: path}
	e.sidebar.open("files")
}

// preferredSource is the connection the Files panel should show next.
type preferredSource struct{ source, path string }

func (e *Editor) openRemote(f terminal.RemoteFile) {
	id := "terminal:" + f.SessionID + ":" + f.Path
	for _, d := range e.docs {
		if d.ID == id {
			e.activate(d)
			return
		}
	}
	if len(e.docs) >= 12 {
		e.setMessage("Close an editor tab before opening another file (12 maximum).", true)
		return
	}
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.ID, d.Path, d.Kind, d.Source = id, f.Path, "terminal", "SSH terminal"
	d.SessionID = f.SessionID
	d.Revision = f.Revision
	d.afterSave = f.AfterSave
	e.add(d)
	mode := ""
	if f.Create {
		// A new file exists once it is saved.
		mode = "draft"
		d.Format = Format{Encoding: "UTF-8", EOL: "LF"}
	}
	e.setMessage("Opening "+d.Name()+"...", false)
	d.open(mode, func(err error) {
		if err != nil {
			e.setMessage("Cannot edit: "+err.Error(), true)
			e.drop(d)
			return
		}
		if d.Binary {
			e.setMessage(d.Name()+" is not a text file. It is shown read-only.", false)
		} else {
			e.setMessage("Opened "+d.Path+".", false)
		}
		if e.x != nil && e.active == d {
			e.view.focus(e.x)
		}
	})
}
