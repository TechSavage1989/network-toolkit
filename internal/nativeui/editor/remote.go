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
	app.OpenInEditor = openFileRef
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
	if e.sidebar.files != nil {
		e.sidebar.files.PreferSource("terminal:" + sessionID)
	}
}

// preferredSource is the connection the Files panel should show next.
type preferredSource struct{ source, path string }

func (e *Editor) openRemote(f terminal.RemoteFile) {
	e.openBound(boundFile{
		id: "terminal:" + f.SessionID + ":" + f.Path, path: f.Path, source: "SSH terminal",
		kind: "terminal", sessionID: f.SessionID, revision: f.Revision,
		create: f.Create, afterSave: f.AfterSave,
	})
}

// openFileRef is OpenInEditor: a file of the Files panel or of the File
// Transfer page (edit() of remote-browser.js). A local file is an ordinary
// local document; a remote one is bound to the browser's connection.
func openFileRef(sh *app.Shell, ref app.EditorFileRef) error {
	e := editorOf(sh)
	if e == nil {
		return errors.New("The Text Editor is not available.")
	}
	if ref.Side == "local" && !ref.Create {
		e.OpenPath(ref.Path)
		return nil
	}
	b := boundFile{id: ref.ID, path: ref.Path, source: ref.Source, create: ref.Create, afterSave: ref.Reload}
	binding := ref.Binding()
	b.kind, _ = binding["kind"].(string)
	b.connectionID, _ = binding["connectionId"].(string)
	b.sessionID, _ = binding["sessionId"].(string)
	if b.kind == "" {
		return errors.New("Connect before opening a remote file.")
	}
	if b.kind == "terminal" {
		b.revision = ref.Revision
	}
	if b.kind == "ftp" {
		b.remote = ref.RemoteDetails
	}
	e.openBound(b)
	return nil
}

// boundFile is a file to open with its engine binding.
type boundFile struct {
	id, path, source        string
	kind                    string
	sessionID, connectionID string
	revision                uint64
	create                  bool
	afterSave               func()
	remote                  func() (map[string]any, error)
}

func (e *Editor) openBound(f boundFile) {
	for _, d := range e.docs {
		if d.ID == f.id {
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
	d.ID, d.Path, d.Kind, d.Source = f.id, f.path, f.kind, f.source
	d.SessionID, d.ConnectionID, d.Revision = f.sessionID, f.connectionID, f.revision
	d.remote = f.remote
	d.afterSave = f.afterSave
	e.add(d)
	mode := ""
	if f.create {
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
