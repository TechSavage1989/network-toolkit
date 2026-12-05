package terminal

// Saved and Recent actions (session-sidebar.js menuItems, run, nameDialog,
// folderDialog, open) and saved-session folders
// (saved-session-folders.js).

import (
	"encoding/json"
	"sort"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// sessionFolder is the folders kit's normalize (limit 100).
func sessionFolder(v string) string {
	var b strings.Builder
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	rs := []rune(strings.TrimSpace(b.String()))
	if len(rs) > 100 {
		rs = rs[:100]
	}
	return string(rs)
}

// folderNames are the folders of saved terminal and FTP sessions.
func (w *Workspace) folderNames() []string {
	seen := map[string]bool{}
	var out []string
	add := func(f string) {
		if f = sessionFolder(f); f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, p := range w.profiles() {
		add(p.Folder)
	}
	var ftp []map[string]json.RawMessage
	if json.Unmarshal(w.store().Raw("ftpProfiles"), &ftp) == nil {
		for _, r := range ftp {
			var f string
			_ = json.Unmarshal(r["folder"], &f)
			add(f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func sessionInFolder(p profile, filter string) bool {
	f := sessionFolder(p.Folder)
	switch {
	case filter == "":
		return true
	case filter == "unfiled":
		return f == ""
	default:
		return filter == "folder:"+f
	}
}

// syncFolderFilter fills the saved tab's folder picker.
func (s *sidebar) syncFolderFilter() {
	names := s.w.folderNames()
	if strings.HasPrefix(s.folder, "folder:") {
		found := false
		for _, n := range names {
			found = found || "folder:"+n == s.folder
		}
		if !found {
			s.folder = ""
		}
	}
	opts := []ui.Option{{Value: "", Text: "All folders"}, {Value: "unfiled", Text: "Unfiled"}}
	for _, n := range names {
		opts = append(opts, ui.Option{Value: "folder:" + n, Text: n})
	}
	s.folderSel.Options = opts
	s.folderSel.Value = s.folder
	s.folderSel.Tooltip = "All folders"
	if s.folder == "unfiled" {
		s.folderSel.Tooltip = "Unfiled"
	} else if strings.HasPrefix(s.folder, "folder:") {
		s.folderSel.Tooltip = strings.TrimPrefix(s.folder, "folder:")
	}
	s.folderBox.Hidden = s.tab != "saved"
}

// updateProfile changes one saved session where it is in the list.
func (w *Workspace) updateProfile(id string, fn func(p map[string]json.RawMessage)) bool {
	list := w.profiles()
	for i := range list {
		if list[i].ID == id {
			raw := map[string]json.RawMessage{}
			for k, v := range list[i].raw {
				raw[k] = v
			}
			fn(raw)
			list[i].raw = raw
			_ = w.store().Set("terminalProfiles", raws(list))
			return true
		}
	}
	return false
}

func jsonValue(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (s *sidebar) changed() {
	s.sig = ""
	s.sync()
}

// rowMenu is menuItems: Saved and Recent have their own actions.
func (r *libRow) menuItems(x *ui.Ctx) []ui.MenuItem {
	w := r.s.w
	if r.kind == "saved" {
		return []ui.MenuItem{
			{Text: "Open", Icon: "play", Action: func() { r.open(false) }},
			{Text: "Open in new tab", Icon: "plus", Action: func() { r.open(true) }},
			{Text: "Edit connection...", Icon: "settings", Action: r.openIt},
			{Text: "Rename...", Icon: "edit", Action: func() { r.nameDialog("rename") }},
			{Text: "Use device name / IP", Icon: "terminal", Action: func() {
				if oneOf(r.p.Config.Type, "ssh", "telnet", "serial", "cmd", "powershell") {
					w.updateProfile(r.p.ID, func(p map[string]json.RawMessage) {
						p["nameExplicit"], p["_namePending"] = jsonValue(false), jsonValue(true)
					})
					r.s.changed()
				}
			}},
			{Text: "Move to folder...", Icon: "folder", Action: r.folderDialog},
			{Text: "Duplicate...", Icon: "copy", Action: func() { r.nameDialog("duplicate") }},
			{Text: "Copy connection details", Icon: "copy", Action: r.copyDetails},
			{Text: "Remove from Saved...", Icon: "trash", Action: func() { r.remove(x) }},
		}
	}
	return []ui.MenuItem{
		{Text: "Open / reconnect", Icon: "play", Action: func() { r.open(false) }},
		{Text: "Open in new tab", Icon: "plus", Action: func() { r.open(true) }},
		{Text: "Save connection...", Icon: "save", Action: func() { r.nameDialog("save") }},
		{Text: "Edit and open...", Icon: "settings", Action: r.openIt},
		{Text: "Copy connection details", Icon: "copy", Action: r.copyDetails},
		{Text: "Remove from Recent...", Icon: "trash", Action: func() { r.remove(x) }},
	}
}

func (r *libRow) copyDetails() {
	if x := r.s.w.x; x != nil && x.Host != nil {
		x.Host.SetClipboardText(description(r.p.Config))
	}
}

// description is the page's description(): protocol and address.
func description(c Config) string {
	if c.Local() {
		return describe(c)
	}
	d := describe(c)
	if c.Type == "telnet" && c.Username != "" {
		d = c.Username + "@" + d
	}
	return ProtocolLabel(c.Type) + " · " + d
}

func connectionKey(c Config) string {
	c = c.Normalize()
	return strings.Join([]string{c.Type, strings.ToLower(c.Host), itoa(c.Port), c.Username, c.SerialPort, c.WorkingDirectory}, "\x00")
}

// open shows the session already open for this connection (reconnecting it
// when it ended), or connects; a connection that needs a secret asks for it
// in the connection form.
func (r *libRow) open(newTab bool) {
	w := r.s.w
	if !newTab {
		key := connectionKey(r.p.Config)
		for i := len(w.order) - 1; i >= 0; i-- {
			s := w.sessions[w.order[i]]
			if s != nil && connectionKey(s.cfg) == key {
				w.showInPane(s.info.ID)
				w.activate(s.info.ID)
				if s.info.State == "closed" || s.info.State == "error" {
					w.reconnect(s)
				}
				return
			}
		}
	}
	c := r.p.Config.Normalize()
	if c.Type == "ssh" && c.CredentialID == "" && (c.AuthMethod == "password" || c.AuthMethod == "key") {
		r.openIt()
		return
	}
	f := &connectForm{w: w, draft: c, direct: true}
	if r.kind == "saved" {
		f.profileID = r.p.ID
	}
	if w.x == nil {
		return
	}
	f.build(r.p.Name)
	f.submit()
}

// nameDialog is Rename, Duplicate and Save (from Recent).
func (r *libRow) nameDialog(mode string) {
	w := r.s.w
	if w.x == nil {
		return
	}
	initial := ""
	switch mode {
	case "rename":
		initial = r.p.title()
	case "duplicate":
		if r.p.Name != "" && r.p.Explicit {
			initial = r.p.Name + " copy"
		}
	default:
		if r.p.Explicit {
			initial = r.p.Name
		}
	}
	errB := newErrorBox()
	name := ui.NewTextField("Automatic device name / address", nil)
	name.SetValue(initial)
	label := "Session name (optional)"
	title, action := "Save session", "Save session"
	switch mode {
	case "rename":
		label, title, action = "Session name", "Rename saved session", "Rename"
	case "duplicate":
		title = "Duplicate saved session"
	}
	folder, folderBox := folderInput(r.p.Folder, w.folderNames)
	body := ui.VBox(12, errB.Box, mfield(label, name), folderBox, hint(description(r.p.Config)))
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	submit := func() {
		n := strings.TrimSpace(name.Value)
		if rs := []rune(n); len(rs) > 100 {
			n = string(rs[:100])
		}
		if mode == "rename" && n == "" {
			errB.show("Enter a session name.")
			return
		}
		f := sessionFolder(folder.f.Value)
		var err error
		if mode == "rename" {
			if !w.updateProfile(r.p.ID, func(p map[string]json.RawMessage) {
				p["name"], p["nameExplicit"], p["_namePending"], p["folder"] = jsonValue(n), jsonValue(true), jsonValue(true), jsonValue(f)
			}) {
				w.shell.Toast("This session changed. Open its actions again.", "")
				d.Close()
				return
			}
		} else {
			err = w.saveProfile("", n, f, r.p.Config)
		}
		if err != nil {
			errB.show(err.Error())
			return
		}
		d.Close()
		r.s.changed()
	}
	name.OnEnter = submit
	d = ui.NewDialog(title, body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), ui.NewButton(action, "", ui.BtnPrimary, submit))
	d.Wide = true
	d.Show(w.x)
	w.x.Focus(name)
}

// folderDialog is Move saved session.
func (r *libRow) folderDialog() {
	w := r.s.w
	if w.x == nil {
		return
	}
	sig := string(jsonValue(r.p.raw))
	folder, folderBox := folderInput(r.p.Folder, w.folderNames)
	body := ui.VBox(12, ui.Text(r.p.title(), 13, ui.WeightNormal, ui.ToneText), folderBox)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	submit := func() {
		var cur *profile
		for _, p := range w.profiles() {
			if p.ID == r.p.ID {
				cur = &p
			}
		}
		if cur == nil || string(jsonValue(cur.raw)) != sig {
			d.Close()
			w.shell.Toast("This session changed. Open its actions again.", "")
			return
		}
		f := sessionFolder(folder.f.Value)
		w.updateProfile(r.p.ID, func(p map[string]json.RawMessage) { p["folder"] = jsonValue(f) })
		d.Close()
		r.s.changed()
	}
	folder.f.OnEnter = submit
	d = ui.NewDialog("Move saved session", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), ui.NewButton("Move session", "", ui.BtnPrimary, submit))
	d.Wide = true
	d.Show(w.x)
	w.x.Focus(folder.f)
}

// savedOrder is the Saved list as shown: by name until the user arranges
// it (terminalSavedManualOrder).
func (w *Workspace) savedOrder() []profile {
	list := w.profiles()
	if w.store().Bool("terminalSavedManualOrder", false) {
		return list
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list
}

// moveSaved puts a saved session before or after another and keeps that
// order from then on.
func (w *Workspace) moveSaved(id, target string, after bool) bool {
	if id == "" || id == target {
		return false
	}
	order := w.savedOrder()
	from, to := -1, -1
	for i, p := range order {
		if p.ID == id {
			from = i
		}
		if p.ID == target {
			to = i
		}
	}
	if from < 0 || to < 0 {
		return false
	}
	item := order[from]
	next := append(append([]profile(nil), order[:from]...), order[from+1:]...)
	at := 0
	for i, p := range next {
		if p.ID == target {
			at = i
		}
	}
	if after {
		at++
	}
	next = append(next[:at], append([]profile{item}, next[at:]...)...)
	same := true
	for i, p := range next {
		same = same && p.ID == order[i].ID
	}
	if same && w.store().Bool("terminalSavedManualOrder", false) {
		return false
	}
	_ = w.store().Set("terminalProfiles", raws(next))
	_ = w.store().Set("terminalSavedManualOrder", true)
	return true
}

// savedDrag is a Saved row being dragged to a new place.
type savedDrag struct {
	row    *libRow
	start  ui.Point
	moved  bool
	target *libRow
	after  bool
}

func (s *sidebar) savedRows() []*libRow {
	var out []*libRow
	for _, c := range s.rows.Children {
		if r, ok := c.(*libRow); ok && r.kind == "saved" {
			out = append(out, r)
		}
	}
	return out
}

// dropAt finds where a release would put the dragged row; nil where the
// order would not change.
func (s *sidebar) dropAt(p ui.Point) (*libRow, bool) {
	d := s.drag
	rows := s.savedRows()
	at := -1
	for i, r := range rows {
		if r == d.row {
			at = i
		}
	}
	for i, r := range rows {
		if r == d.row || !r.Bounds.Contains(p) {
			continue
		}
		after := p.Y > r.Bounds.Y+r.Bounds.H/2
		if at >= 0 && (after && i == at-1 || !after && i == at+1) {
			return nil, false
		}
		return r, after
	}
	return nil, false
}

// moveFocused is Alt+Shift+Up/Down on a Saved row.
func (r *libRow) moveFocused(x *ui.Ctx, up bool) {
	rows := r.s.savedRows()
	for i, row := range rows {
		if row.p.ID != r.p.ID {
			continue
		}
		j := i + 1
		if up {
			j = i - 1
		}
		if j < 0 || j >= len(rows) {
			return
		}
		if r.s.w.moveSaved(r.p.ID, rows[j].p.ID, !up) {
			r.s.changed()
			for _, n := range r.s.savedRows() {
				if n.p.ID == r.p.ID {
					x.Focus(n)
				}
			}
		}
		return
	}
}
