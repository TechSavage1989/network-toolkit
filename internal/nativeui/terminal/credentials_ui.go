package terminal

import (
	"context"
	"sort"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/credentials"
)

// The connection form's Saved credential field (connectionHTML in
// credential-manager.js) and the sidebar's Password manager and SSH host keys.

func (w *Workspace) creds() *credentials.Manager {
	m := credentials.For(w.shell)
	if !w.credHooked {
		w.credHooked = true
		m.OnChange(func() {
			if w.cform != nil {
				w.cform.syncCredential()
			}
		})
		prev := credentials.Removed
		credentials.Removed = func(sh *app.Shell, id string) {
			if prev != nil {
				prev(sh, id)
			}
			if sh == w.shell && w.cform != nil && w.cform.draft.CredentialID == id {
				w.cform.draft.CredentialID = ""
				w.cform.syncCredential()
			}
		}
	}
	return m
}

func (w *Workspace) openPasswordManager() {
	if w.shell.Engine == nil {
		return
	}
	w.creds().Show(w.x)
}

// credTarget is the destination of the form's draft.
func credTarget(c Config) credentials.Target {
	return credentials.Target{Protocol: c.Type, Host: c.Host, Port: c.Port, Username: c.Username}
}

// credentialField is .terminal-credential-field.
func (f *connectForm) credentialField() ui.Widget {
	c := f.draft
	m := f.w.creds()
	kind := ""
	if c.Type == "telnet" {
		kind = "password"
	}
	opts := m.Options(kind)
	value := c.CredentialID
	if m.Meta(value) == nil {
		value = ""
	}
	f.credSel = ui.NewSelect(opts, value, func(v string) { f.applyCredential(v) })
	f.credSel.Label = "Saved credential"
	manage := ui.NewButton("Password manager", "", ui.BtnGhost, f.w.openPasswordManager)
	manage.Small = true
	head := ui.HBox(8, label("Saved credential"), ui.Spacer(), manage)
	head.Align = ui.AlignCenter
	save := sizedBtn("Save / update credential", 11, 5, 9, 28, f.saveCredential)
	save.Kind = kindGhost
	approve := sizedBtn("Approve destination", 11, 5, 9, 28, f.approveCredential)
	approve.Kind = kindGhost
	f.credStatus = hint(f.credStatusText())
	f.credStatus.Grow, f.credStatus.Shrink = 1, true
	actions := &ui.Box{Node: ui.Node{Children: []ui.Widget{save, approve, f.credStatus}}, Axis: ui.AxisRow, Gap: 6, Wrap: true, Align: ui.AlignCenter}
	b := ui.VBox(5, head, f.credSel, actions)
	b.Align = ui.AlignStretch
	return b
}

func (f *connectForm) credStatusText() string {
	linked := f.draft.CredentialID != "" && f.w.creds().Meta(f.draft.CredentialID) != nil
	if f.draft.Type == "telnet" {
		if linked {
			return "Credential linked. The terminal answers the device's username and password prompts with it. Telnet sends it unencrypted."
		}
		return "Save a password here and the terminal answers the device's username and password prompts. Telnet sends it unencrypted."
	}
	if linked {
		return "Credential linked. Its approved destination is checked before use."
	}
	return "Saved secrets stay separate from profile settings."
}

// syncCredential is syncConnection(): new options after the list changed.
func (f *connectForm) syncCredential() {
	if f.credSel == nil {
		return
	}
	kind := ""
	if f.draft.Type == "telnet" {
		kind = "password"
	}
	m := f.w.creds()
	f.credSel.Options = m.Options(kind)
	if m.Meta(f.draft.CredentialID) != nil {
		f.credSel.Value = f.draft.CredentialID
	} else {
		f.credSel.Value = ""
	}
	f.credStatus.Text = f.credStatusText()
	if f.w.x != nil {
		f.w.x.Invalidate()
	}
}

// applyCredential is applySelection(): a credential brings its username and
// sign-in method.
func (f *connectForm) applyCredential(id string) {
	f.draft.CredentialID = id
	if e := f.w.creds().Meta(id); e != nil {
		if e.Username != "" {
			f.draft.Username = e.Username
		}
		f.draft.AuthMethod = "password"
		if e.Kind == "ssh-key" {
			f.draft.AuthMethod = "key"
		}
		_ = f.w.store().Set("terminalConnection", f.draft.Normalize())
		f.renderFields()
		f.w.creds().Refresh(nil)
		return
	}
	_ = f.w.store().Set("terminalConnection", f.draft.Normalize())
	f.syncCredential()
}

// saveCredential is saveCurrent().
func (f *connectForm) saveCredential() {
	c := f.draft.Normalize()
	sec := f.secrets()
	name := strings.TrimSpace(f.name.Value)
	if name == "" {
		name = strings.TrimSpace(c.Host)
	}
	if name == "" {
		name = "Connection credential"
	}
	profileID, d := f.profileID, f.d
	f.w.creds().SaveConnection(c.CredentialID, name, c.AuthMethod, credTarget(c), credentials.Secret{Password: sec.Password, PrivateKey: sec.PrivateKey, Passphrase: sec.Passphrase}, func(e credentials.Entry, err error) {
		if err != nil {
			f.w.toast(err.Error())
			return
		}
		if !f.w.connectOpen || f.d != d || f.profileID != profileID || !sameConfig(c, f.draft.Normalize()) {
			f.w.shell.Toast("Credential saved for its approved destination. Connection settings changed; select the saved credential when ready.", "info")
			return
		}
		f.draft.CredentialID = e.ID
		_ = f.w.store().Set("terminalConnection", f.draft.Normalize())
		if profileID != "" {
			f.w.linkProfileCredential(profileID, e.ID)
		}
		f.clearSecrets()
		f.syncCredential()
		f.w.shell.Toast("Credential saved and approved for this connection destination.", "success")
	})
}

func sameConfig(a, b Config) bool {
	a.CredentialID, b.CredentialID = "", ""
	return a == b
}

// approveCredential is approveCurrent().
func (f *connectForm) approveCredential() {
	c := f.draft.Normalize()
	if c.CredentialID == "" {
		f.w.toast("Select a saved credential first.")
		return
	}
	f.w.creds().Approve(c.CredentialID, credTarget(c), func(_ credentials.Use, err error) {
		if err != nil {
			f.w.toast(err.Error())
			return
		}
		f.syncCredential()
		u := c.Username
		if u == "" {
			if e := f.w.creds().Meta(c.CredentialID); e != nil {
				u = e.Username
			}
		}
		t := credTarget(c)
		t.Username = u
		if b, err := credentials.Endpoint(t); err == nil {
			f.w.shell.Toast("Approved "+b.Label()+". Connect when ready.", "success")
		}
	})
}

// linkProfileCredential saves the credential link on a saved connection.
func (w *Workspace) linkProfileCredential(profileID, credentialID string) {
	var rows []map[string]any
	if !w.store().Get("terminalProfiles", &rows) {
		return
	}
	for _, r := range rows {
		if r["id"] == profileID {
			r["credentialId"] = credentialID
			_ = w.store().Set("terminalProfiles", rows)
			return
		}
	}
}

// ---- SSH host keys (showTerminalKnownHosts) ----

type knownHost struct {
	Host        string `json:"host"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
	AddedAt     string `json:"addedAt"`
}

func (w *Workspace) showKnownHosts() {
	if w.x == nil || w.shell.Engine == nil {
		return
	}
	area := ui.VBox(8, ui.Text("Loading saved server keys...", 12, ui.WeightNormal, ui.ToneMuted))
	area.Align = ui.AlignStretch
	var d *ui.Dialog
	d = ui.NewDialog("Saved SSH host keys", area, ui.NewButton("Done", "", ui.BtnPrimary, func() { d.Close() }))
	d.Wide = true
	d.Show(w.x)
	w.loadKnownHosts(area)
}

func (w *Workspace) loadKnownHosts(area *ui.Box) {
	app.Go(w.shell, func() ([]knownHost, error) {
		var out struct {
			Hosts []knownHost `json:"hosts"`
		}
		err := w.api.E.Get(context.Background(), "/api/terminals/known-hosts", &out)
		return out.Hosts, err
	}, func(hosts []knownHost, err error) {
		if err != nil {
			area.Children = []ui.Widget{ui.Notice("info", err.Error(), ui.ToneWarn)}
			w.x.Invalidate()
			return
		}
		if len(hosts) == 0 {
			area.Children = []ui.Widget{ui.Text("No server keys have been saved. SSH will ask before trusting a new server.", 12, ui.WeightNormal, ui.ToneMuted)}
			w.x.Invalidate()
			return
		}
		w.knownHostList(area, hosts)
	})
}

// knownHostList is the dataList of the page: filter, then host, key type,
// fingerprint, saved date and Forget key, sorted by host.
func (w *Workspace) knownHostList(area *ui.Box, hosts []knownHost) {
	sort.SliceStable(hosts, func(i, j int) bool { return strings.ToLower(hosts[i].Host) < strings.ToLower(hosts[j].Host) })
	rows := ui.VBox(0)
	rows.Align = ui.AlignStretch
	var filter *ui.TextField
	render := func() {
		q := strings.ToLower(strings.TrimSpace(filter.Value))
		rows.Children = nil
		head := knownHostRow(ui.ToneMuted, ui.WeightSemibold, "Host", "Key type", "Fingerprint", "Saved", nil)
		rows.Children = append(rows.Children, head)
		n := 0
		for _, h := range hosts {
			h := h
			if q != "" && !strings.Contains(strings.ToLower(strings.Join([]string{h.Host, h.KeyType, h.Fingerprint, h.AddedAt}, " ")), q) {
				continue
			}
			n++
			forget := sizedBtn("Forget key", 11, 5, 9, 28, func() { w.forgetHost(area, h.Host) })
			forget.Kind = kindGhost
			rows.Children = append(rows.Children, knownHostRow(ui.ToneText, ui.WeightNormal, h.Host, h.KeyType, h.Fingerprint, shownDate(h.AddedAt), forget))
		}
		if n == 0 {
			rows.Children = append(rows.Children, &ui.Box{Node: ui.Node{Children: []ui.Widget{ui.Text("No matching saved SSH keys.", 12, ui.WeightNormal, ui.ToneMuted)}}, Style: ui.Style{Padding: ui.Sym(10, 8)}})
		}
		w.x.Invalidate()
	}
	filter = ui.NewTextField("Filter saved SSH keys...", func(string) { render() })
	filter.Clear = true
	render()
	area.Children = []ui.Widget{filter, rows}
	w.x.Invalidate()
}

func knownHostRow(tone ui.Tone, weight int, host, kind, fp, saved string, action ui.Widget) ui.Widget {
	cell := func(s string, mono bool, grow float64) *ui.Label {
		l := ui.Text(s, 12, weight, tone)
		l.Mono, l.Wrap = mono, true
		l.Grow, l.Shrink = grow, true
		return l
	}
	h := cell(host, false, 2)
	k := cell(kind, false, 1.2)
	f := cell(fp, tone == ui.ToneText, 4)
	s := cell(saved, false, 1.6)
	kids := []ui.Widget{h, k, f, s}
	if action != nil {
		kids = append(kids, action)
	} else {
		kids = append(kids, &ui.Fixed{Node: ui.Node{FixedW: 88}})
	}
	r := ui.HBox(10, kids...)
	r.Align = ui.AlignCenter
	r.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(7, 8), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return r
}

func shownDate(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.Local().Format("Jan 2, 2006, 3:04 PM")
}

func (w *Workspace) forgetHost(area *ui.Box, host string) {
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.api.E.Do(context.Background(), "DELETE", "/api/terminals/known-hosts", map[string]any{"host": host}, nil)
	}, func(_ struct{}, err error) {
		if err != nil {
			w.toast("Could not remove the saved key: " + err.Error())
			return
		}
		w.loadKnownHosts(area)
		w.shell.Toast("Saved server key removed. A later SSH connection will require verification.", "success")
	})
}
