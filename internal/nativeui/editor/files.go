package editor

import (
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// The Files and Connections panels of the editor sidebar show the File
// Transfer page's SFTP and FTP / FTPS clients (mountSidebar of
// remote-browser.js); the editor owns the rail and the location tabs
// (.nt-editor-files-locations: Windows files, SFTP or FTP / FTPS).

// attachFiles builds the panels for the window's shell; a detached
// window's remote panels wait for the main window's approval (access.go).
func (e *Editor) attachFiles(sh *app.Shell, detached bool) {
	s := e.sidebar
	ef := app.NewEditorFiles(sh, "ssh", s.prefs.Side)
	s.files = ef
	ef.Detached = detached
	ef.OnConnections = func() { s.show("connections") }
	ef.OnFiles = func(string) {
		s.prefs.Side = "remote"
		s.show("files")
	}
	s.localTab = s.locationTab("Windows files", "local")
	s.remoteTab = s.locationTab("SFTP", "remote")
	tabs := &ui.Box{Node: ui.Node{Children: []ui.Widget{s.localTab, s.remoteTab}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 4}
	tabs.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(4, 5), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	body := &ui.Box{Node: ui.Node{Children: []ui.Widget{ef.Files()}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(5)}}
	s.filesBody = body
	kids := []ui.Widget{tabs, body}
	if detached {
		s.newAccessCard()
	} else {
		// "Editor window access": while a detached window asked or has access.
		s.manage = ui.NewButton("Editor window access", "", ui.BtnGhost, e.manageAccess)
		s.manage.Small, s.manage.Hidden = true, true
		kids = append(kids, &ui.Box{Node: ui.Node{Children: []ui.Widget{s.manage}}, Axis: ui.AxisRow, Style: ui.Style{Padding: ui.Uniform(5)}})
	}
	s.panels["files"] = &ui.Box{Node: ui.Node{Children: kids, Grow: 1}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	conns := &ui.Box{Node: ui.Node{Children: []ui.Widget{ef.Connections()}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(6)}}
	s.panels["connections"] = conns
	s.sync()
}

// locationTab is a button of the location tabs (role tab: primary when
// selected, ghost otherwise).
func (s *edSidebar) locationTab(text, side string) *ui.Button {
	b := ui.NewButton(text, "", ui.BtnGhost, func() {
		if s.prefs.Side != side {
			s.prefs.Side = side
			s.changed()
		}
	})
	b.Compact = true
	return b
}

// syncFiles follows the sidebar's side and the client's protocol.
func (s *edSidebar) syncFiles() {
	if s.files == nil {
		return
	}
	s.files.SetSide(s.prefs.Side)
	if s.files.Protocol() == "ftp" {
		s.remoteTab.Text = "FTP / FTPS"
	} else {
		s.remoteTab.Text = "SFTP"
	}
	s.remoteTab.Label = s.remoteTab.Text
	for _, t := range []*ui.Button{s.localTab, s.remoteTab} {
		t.Kind = ui.BtnGhost
	}
	if s.prefs.Side == "remote" {
		s.remoteTab.Kind = ui.BtnPrimary
	} else {
		s.localTab.Kind = ui.BtnPrimary
	}
	if s.panel() == "connections" && !s.prefs.Collapsed && !s.listed {
		// Opening Connections lists the connected sources again
		// (refreshConnectedSources).
		s.listed = true
		s.files.RefreshSources()
	}
	if s.panel() != "connections" || s.prefs.Collapsed {
		s.listed = false
	}
}

// show is selectPanel of the page: an explicit request for a panel opens
// it (never closes it) and turns a tab that was turned off back on.
func (s *edSidebar) show(id string) {
	if !s.shown[id] {
		s.shown[id] = true
		s.e.keepPreferences()
	}
	s.prefs.Panel, s.prefs.Collapsed = id, false
	s.changed()
}
