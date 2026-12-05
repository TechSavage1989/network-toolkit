package app

import (
	"fmt"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// The Text Editor's Files and Connections panels show the same SFTP and
// FTP / FTPS clients as the File Transfer page (remote-browser.js
// mountSidebar: one model per protocol, several mounts). EditorFiles is the
// editor's handle on them; the editor package owns the rail, the
// Windows files / SFTP tabs and the documents.

// EditorFileRef is a file the browser asks the editor to open (edit() of
// remote-browser.js). Remote files are read and written only through Call,
// which refuses once the connection changed, so a document never saves to
// another server.
type EditorFileRef struct {
	// Side is "local" or "remote"; Protocol "ssh" or "ftp".
	Side, Protocol string
	Path, Name     string
	// Create asks for a new, empty file (New file, + File).
	Create bool
	// ID is the web's document id (protocol:side:identity:path) and Source
	// its label ("Local files", "SSH files", "SSH terminal").
	ID, Source string
	// ConnectionID is an SFTP connection of the browser; SessionID a
	// Terminal session the browser borrows (binding kind "terminal").
	ConnectionID, SessionID string
	// Revision is the borrowed session's ownership revision (revisionFor),
	// part of a terminal binding.
	Revision uint64
	Host     string
	Port     int
	Username string

	client   *rbClient
	identity string
}

// Binding is the engine binding of a disk-backed document: {kind:"local"},
// {kind:"ftp"}, {kind:"sshConnection", connectionId} or {kind:"terminal",
// sessionId, revision}.
func (r EditorFileRef) Binding() map[string]any {
	switch {
	case r.Side == "local":
		return map[string]any{"kind": "local"}
	case r.Protocol == "ftp":
		return map[string]any{"kind": "ftp"}
	case r.ConnectionID != "":
		return map[string]any{"kind": "sshConnection", "connectionId": r.ConnectionID}
	case r.SessionID != "":
		return map[string]any{"kind": "terminal", "sessionId": r.SessionID, "revision": r.Revision}
	}
	return nil
}

// Check fails when the browser disconnected or connected elsewhere since
// the file was opened.
func (r EditorFileRef) Check() error {
	if r.Side == "local" {
		return nil
	}
	c := r.client
	if c == nil || !c.connected || c.identity() != r.identity {
		return fmt.Errorf("Connection changed or disconnected. Reopen this file to prevent saving to another server.")
	}
	return nil
}

// Call runs one /api/remote-browser action (read-text, write-text, stat,
// list) for a remote file after Check, off the UI thread.
func (r EditorFileRef) Call(action string, extra map[string]any, out any) error {
	if r.Side == "local" || r.client == nil {
		return fmt.Errorf("Local files are read through /api/file-editor/local.")
	}
	if err := r.Check(); err != nil {
		return err
	}
	return r.client.remoteCall(action, extra, out)
}

// RemoteDetails is the FTP connection settings an FTP document sends with
// open, save and reload (diskRemote of remote-browser.js: requestPayload
// of a stat of the file, after Check), off the UI thread.
func (r EditorFileRef) RemoteDetails() (map[string]any, error) {
	if r.Side == "local" || r.Protocol != "ftp" || r.client == nil {
		return nil, nil
	}
	if err := r.Check(); err != nil {
		return nil, err
	}
	return r.client.payload("stat", map[string]any{"path": r.Path})
}

// Reload refreshes the folder that holds the file (afterSave).
func (r EditorFileRef) Reload() {
	c := r.client
	if c == nil {
		return
	}
	c.page.shell.Post(func() {
		p := c.pane(r.Side)
		if r.Side == "local" || c.connected {
			c.load(r.Side, p.path, true)
		}
	})
}

// OpenInEditor is set by the Text Editor: it opens ref as a document and
// shows the editor. The File Transfer page's Edit and + File and the
// editor's own Files panel use it.
var OpenInEditor func(s *Shell, ref EditorFileRef) error

func (c *rbClient) identity() string {
	return fmt.Sprintf("%d|%s|%d|%s|%s", c.epoch, c.cfg.Host, c.cfg.Port, c.cfg.Username, c.cfg.Security)
}

// fileRef describes path on side for the editor.
func (c *rbClient) fileRef(side, path string, create bool) EditorFileRef {
	name := path
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		name = path[i+1:]
	}
	source := "Local files"
	if side == "remote" {
		source = strings.ToUpper(c.k) + " files"
		if c.sessionID != "" {
			source = strings.ToUpper(c.k) + " terminal"
		}
	}
	id := c.identity()
	var revision uint64
	for _, s := range c.sessions {
		if s.ID == c.sessionID {
			revision = s.Revision
		}
	}
	return EditorFileRef{Revision: revision, Side: side, Protocol: c.k, Path: path, Name: name, Create: create,
		ID: c.k + ":" + side + ":" + id + ":" + path, Source: source,
		ConnectionID: c.connID, SessionID: c.sessionID,
		Host: c.cfg.Host, Port: c.cfg.Port, Username: c.cfg.Username,
		client: c, identity: id}
}

// edit is edit() of remote-browser.js: the one selected file, or with
// newFile a name asked for in the side's current folder.
func (c *rbClient) edit(v *rbView, side string, newFile bool) {
	if side == "remote" && !c.connected {
		c.setNote("Connect to the remote server before editing a file.", "error")
		return
	}
	if OpenInEditor == nil {
		c.page.shell.Toast("The Text Editor is not available in this window.", "info")
		return
	}
	open := func(path string) {
		if err := OpenInEditor(c.page.shell, c.fileRef(side, path, newFile)); err != nil {
			c.setNote("Cannot open editor: "+err.Error(), "error")
		}
	}
	if newFile {
		v.nameDialog("New text file", "File name", "new-file.txt", "Create", false, func(name string) {
			if name == "" {
				return
			}
			if name == "." || name == ".." || strings.ContainsAny(name, "\\/\x00\r\n") || len(name) >= 256 {
				c.page.shell.Toast("Enter a valid file name.", "error")
				return
			}
			p := c.pane(side)
			if side == "remote" {
				open(rbJoinRemote(p.path, name))
			} else {
				open(rbJoinLocal(p.path, name))
			}
		})
		return
	}
	items := c.pane(side).chosen()
	if len(items) != 1 || items[0].Directory {
		c.page.shell.Toast("Select one text file to edit.", "info")
		return
	}
	open(items[0].Path)
}

// EditorFiles is one editor's view of the shared file clients.
type EditorFiles struct {
	s        *Shell
	page     *transferPage
	k, side  string
	views    map[string]*rbView
	files    *editorFilesBox
	conns    *editorFilesBox
	compact  map[string]*ui.Button
	quick    map[string]*ui.Button
	sources  *ui.Select
	useB     *ui.Button
	hint     *ui.Label
	terminal []rbSession
	note     *ui.Label
	feedback *ui.Box

	// OnConnections opens the Connections panel (the compact endpoint
	// button of the Files panel).
	OnConnections func()
	// OnFiles shows the Files panel on the remote side after Use.
	OnFiles func(protocol string)
	// Detached is set in a detached editor window: saved SSH connections
	// are requested from the main window (editor_saved.go).
	Detached bool
	saved    savedState
}

// editorFilesBox is a panel whose content follows the protocol; laying it
// out gives the client's dialogs their window.
type editorFilesBox struct {
	ui.Box
	f *EditorFiles
}

func (b *editorFilesBox) Layout(x *ui.Ctx, r ui.Rect) {
	if b.f.page != nil && b.f.page.x == nil {
		b.f.page.x = x
	}
	b.Box.Layout(x, r)
}

// NewEditorFiles builds the panels for protocol ("ssh" or "ftp") and side
// ("local" or "remote").
func NewEditorFiles(s *Shell, protocol, side string) *EditorFiles {
	f := &EditorFiles{s: s, page: transferPageOf(s), views: map[string]*rbView{}, compact: map[string]*ui.Button{}, quick: map[string]*ui.Button{}}
	f.files = &editorFilesBox{f: f}
	f.files.Axis, f.files.Gap, f.files.Align, f.files.Grow = ui.AxisColumn, 6, ui.AlignStretch, 1
	f.conns = &editorFilesBox{f: f}
	f.conns.Axis, f.conns.Gap, f.conns.Align, f.conns.Grow = ui.AxisColumn, 10, ui.AlignStretch, 1
	f.k, f.side = "ssh", "local"
	if protocol == "ftp" {
		f.k = "ftp"
	}
	if side == "remote" {
		f.side = "remote"
	}
	f.render()
	return f
}

// Files is the Files panel: feedback, the connection button, Open / New
// file / New folder, Actions, the side's pane and Activity.
func (f *EditorFiles) Files() ui.Widget { return f.files }

// Connections is the Connections panel: the connected sources with Use,
// then the client's connection settings.
func (f *EditorFiles) Connections() ui.Widget { return f.conns }

// Protocol and Side are the panels' current choice.
func (f *EditorFiles) Protocol() string { return f.k }
func (f *EditorFiles) Side() string     { return f.side }

// SetProtocol switches both panels to "ssh" or "ftp".
func (f *EditorFiles) SetProtocol(protocol string) {
	k := "ssh"
	if protocol == "ftp" {
		k = "ftp"
	}
	if k != f.k {
		f.k = k
		f.render()
	}
}

// SetSide shows the local or the remote pane in the Files panel.
func (f *EditorFiles) SetSide(side string) {
	s := "local"
	if side == "remote" {
		s = "remote"
	}
	if s != f.side {
		f.side = s
		f.render()
	}
}

// Connected reports whether protocol's browser is connected, and to what.
func (f *EditorFiles) Connected(protocol string) (bool, string) {
	if f.page == nil {
		return false, ""
	}
	c := f.page.clients[protocol]
	if c == nil || !c.connected {
		return false, ""
	}
	return true, c.endpointText()
}

// RefreshSources lists the connected browsers and Terminal sessions again.
func (f *EditorFiles) RefreshSources() {
	if f.page == nil {
		return
	}
	c := f.page.client("ssh")
	type found struct {
		sessions []rbSession
		saved    []SavedProfile
		pending  string
		savedErr error
	}
	Go(f.s, func() (found, error) {
		var v struct {
			Sessions []rbSession `json:"sessions"`
		}
		ctx, cancel := c.ctx()
		defer cancel()
		var out found
		var err error
		if !f.Detached {
			err = f.s.Engine.Get(ctx, "/api/remote-browser", &v)
			out.sessions = v.Sessions
		}
		out.saved, out.pending, out.savedErr = f.listSaved(ctx)
		return out, err
	}, func(r found, err error) {
		f.terminal = r.sessions
		f.saved.profiles, f.saved.err = r.saved, ""
		if r.savedErr != nil {
			f.saved.err = "Saved connections could not be listed: " + r.savedErr.Error()
		} else if f.Detached {
			f.saved.pending = r.pending
		}
		f.syncSources(err)
		f.relayout()
	})
}

// PreferSource is preferConnection of the page: the Connections panel's
// list selects source ("terminal:<id>" or "client:<protocol>") once it is
// listed, without using it.
func (f *EditorFiles) PreferSource(source string) {
	if f.sources == nil {
		return
	}
	f.sources.Value = source
	f.RefreshSources()
}

func (c *rbClient) endpointText() string {
	return fmt.Sprintf("%s:%d", c.cfg.Host, c.cfg.Port)
}

func (f *EditorFiles) relayout() {
	if f.page != nil {
		f.page.layout()
	}
}

func (f *EditorFiles) view(k string) *rbView {
	if v := f.views[k]; v != nil {
		return v
	}
	c := f.page.client(k)
	v := newRBView(c)
	f.views[k] = v
	c.active = f.side
	for _, pv := range []*rbPaneView{v.panes.local, v.panes.remote} {
		pv := pv
		pv.list.OnOpen = func(e rbEntry) {
			c.active = pv.p.side
			if e.Directory {
				c.load(pv.p.side, e.Path, false)
				return
			}
			c.edit(v, pv.p.side, false)
		}
	}
	v.panes.local.forceCompact = true
	v.panes.remote.forceCompact = true
	// The page's rail and sidebar tabs are not in the editor.
	v.profilesB.Hidden = true
	v.onUpdate = func() { f.sync(k) }
	return v
}

func (f *EditorFiles) render() {
	if f.page == nil {
		f.files.Children = []ui.Widget{ui.Notice("info", "Files need the Network Toolkit engine.", ui.ToneAccent)}
		f.conns.Children = nil
		return
	}
	k := f.k
	v := f.view(k)
	c := v.c
	c.active = f.side
	small := func(text string, kind ui.ButtonKind, fn func()) *ui.Button {
		b := ui.NewButton(text, "", kind, fn)
		b.Small = true
		return b
	}
	compact := small("Choose a connection ›", ui.BtnGhost, func() {
		if f.OnConnections != nil {
			f.OnConnections()
		}
	})
	compact.Tooltip = "Open Connections"
	f.compact[k] = compact
	open := small("Open", ui.BtnGhost, func() {
		items := c.pane(f.side).chosen()
		if len(items) == 1 && items[0].Directory {
			c.load(f.side, items[0].Path, false)
			return
		}
		c.edit(v, f.side, false)
	})
	newFile := small("New file", ui.BtnGhost, func() { c.active = f.side; c.edit(v, f.side, true) })
	newFolder := small("New folder", ui.BtnGhost, func() { c.active = f.side; v.mkdirDialog() })
	f.quick["open"], f.quick["newFile"], f.quick["newFolder"] = open, newFile, newFolder
	quick := ui.HBox(6, open, newFile, newFolder)
	for _, w := range quick.Children {
		w.Base().Grow = 1
	}
	actions := ui.NewDisclosure("Actions", false, v.toolbar)
	pane := v.panes.local
	if f.side == "remote" {
		pane = v.panes.remote
	}
	pane.Grow = 1
	v.activity.FixedH = 200
	activity := ui.NewDisclosure("Activity", false, v.activity)
	note := para("", 11, ui.ToneText)
	note.Grow = 1
	feedback := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		col := t.Accent
		switch c.noteKind {
		case "error":
			col = t.Bad
		case "success":
			col = t.Good
		}
		return ui.Style{Background: ui.Mix(col, 0.1, t.Panel), Border: ui.Mix(col, 0.4, t.Panel), BorderW: 1, Radius: 6, Padding: ui.Sym(7, 9)}
	}, note)
	f.note, f.feedback = note, feedback
	f.files.Children = []ui.Widget{feedback, compact, quick, actions, pane, activity}

	// Connections: the connected sources, then the connection settings.
	if f.sources == nil {
		f.sources = ui.NewSelect(nil, "", func(string) { f.syncUse() })
		f.sources.Label = "Connected SSH, SFTP, FTP or FTPS session"
		f.useB = small("Use", ui.BtnPrimary, func() { f.useSource() })
		f.saved.connectB = small("Connect", ui.BtnPrimary, func() { f.connectSaved() })
		f.saved.connectB.Hidden = true
		f.hint = para("", 11, ui.ToneMuted)
	}
	refresh := ui.NewButton("", "refresh", ui.BtnGhost, func() { f.RefreshSources() })
	refresh.Small = true
	refresh.Label, refresh.Tooltip = "Refresh connections", "Refresh active connections"
	f.sources.Grow = 1
	row := ui.HBox(6, f.sources, f.useB, f.saved.connectB, refresh)
	row.Align = ui.AlignCenter
	head := ui.HBox(8, v.status, ui.Spacer(), v.endpoint)
	head.Align = ui.AlignCenter
	session := ui.HBox(6, v.sessBtns["disconnect"], v.sessBtns["reconnect"], v.sessBtns["refreshSession"])
	session.Wrap = true
	body := ui.VBox(10, row, f.hint, f.savedBanner(), head, session, v.connBox)
	body.Align = ui.AlignStretch
	body.Style.Padding = ui.Insets{Right: 4}
	scroll := ui.NewScroll(body)
	scroll.Grow = 1
	f.conns.Children = []ui.Widget{scroll}
	f.sync(k)
	f.syncSources(nil)
	c.refreshView()
}

// sync follows the client: the compact endpoint and the quick buttons
// (updateSidebarActions).
func (f *EditorFiles) sync(k string) {
	v := f.views[k]
	if v == nil {
		return
	}
	c := v.c
	if b := f.compact[k]; b != nil {
		switch {
		case c.connecting:
			b.Text = "Connecting… ›"
		case c.connected:
			b.Text = c.endpointText() + " ›"
		default:
			b.Text = "Choose a connection ›"
		}
		state := "Not connected"
		if c.connected {
			state = "Connected"
		}
		b.Tooltip = state + " · " + map[bool]string{true: "SFTP", false: "FTP / FTPS"}[k == "ssh"] + " · Open Connections"
	}
	if k != f.k {
		return
	}
	if f.note != nil {
		f.note.Text = c.note
		f.feedback.Hidden = c.note == ""
	}
	items := c.pane(f.side).chosen()
	unavailable := f.side == "remote" && !c.connected
	if b := f.quick["open"]; b != nil {
		b.Disabled = unavailable || len(items) != 1
	}
	if b := f.quick["newFile"]; b != nil {
		b.Disabled = unavailable || c.busy
	}
	if b := f.quick["newFolder"]; b != nil {
		b.Disabled = unavailable || c.busy
	}
}

func (f *EditorFiles) syncSources(err error) {
	if f.sources == nil || f.page == nil {
		return
	}
	var opts []ui.Option
	for _, k := range []string{"ssh", "ftp"} {
		c := f.page.clients[k]
		if c == nil || !c.connected {
			continue
		}
		label := map[bool]string{true: "SFTP client", false: "FTP / FTPS client"}[k == "ssh"]
		what := c.cfg.Username + "@" + c.endpointText()
		if c.sessionID != "" {
			what = "shared SSH terminal"
		}
		opts = append(opts, ui.Option{Value: "client:" + k, Text: label + " - " + what, Group: "Connected sessions"})
	}
	for _, s := range f.terminal {
		if s.ID == "" || s.Host == "" {
			continue
		}
		label := s.Label
		if label == "" {
			label = s.Host
		}
		opts = append(opts, ui.Option{Value: "terminal:" + s.ID, Text: fmt.Sprintf("SSH terminal - %s (%s@%s:%d)", label, s.Username, s.Host, s.Port), Group: "Connected sessions"})
	}
	want := f.sources.Value
	found := false
	for _, o := range opts {
		found = found || o.Value == want
	}
	connected := len(opts)
	saved := f.savedOptions()
	for _, o := range saved {
		found = found || o.Value == want
	}
	first := "Select an active connection"
	if len(saved) > 0 {
		first = "Select an active or saved connection"
	}
	f.sources.Options = append(append([]ui.Option{{Value: "", Text: first}}, opts...), saved...)
	if !found {
		f.sources.Value = ""
	}
	var problems []string
	if err != nil {
		problems = append(problems, "SSH sessions could not be listed: "+err.Error())
	}
	if f.saved.err != "" {
		problems = append(problems, f.saved.err)
	}
	switch hint := f.savedHint(connected); {
	case len(problems) > 0:
		f.hint.Text = strings.Join(problems, " ")
	case hint != "":
		f.hint.Text = hint
	default:
		f.hint.Text = "No active remote sessions. Fill in the connection below, then choose Connect / Browse."
	}
	f.syncUse()
}

func (f *EditorFiles) syncUse() {
	if f.useB != nil {
		f.useB.Disabled = f.sources.Value == ""
		f.syncSaved()
	}
}

// useSource is useSource() of editor-files-sidebar.js: a connected client
// is shown as it is; a Terminal session is borrowed by the SFTP client when
// it is free.
func (f *EditorFiles) useSource() {
	src := f.sources.Value
	k := "ssh"
	if src == "client:ftp" {
		k = "ftp"
	}
	c := f.page.client(k)
	switch {
	case strings.HasPrefix(src, "client:"):
		if !c.connected {
			c.setNote("This file connection has closed. Refresh the list.", "error")
			return
		}
	case strings.HasPrefix(src, "terminal:"):
		id := strings.TrimPrefix(src, "terminal:")
		if c.connecting || c.busy {
			c.setNote("Finish the current file operation first.", "error")
			return
		}
		if c.connected && c.sessionID != id {
			c.setNote("Disconnect the current file browser before choosing another connection. Open documents remain unchanged.", "error")
			return
		}
		if !c.connected {
			found := false
			for _, s := range f.terminal {
				found = found || s.ID == id
			}
			if !found {
				c.setNote("The SSH connection is no longer available. Refresh the list.", "error")
				return
			}
			c.sessions = f.terminal
			v := f.view(k)
			v.syncSource()
			v.sourceSel.Value = "session:" + id
			v.useSource()
		}
	default:
		return
	}
	f.k, f.side = k, "remote"
	f.render()
	if f.OnFiles != nil {
		f.OnFiles(k)
	}
	f.relayout()
}
