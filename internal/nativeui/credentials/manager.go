package credentials

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
)

// ---- small pieces of the page's markup ----

func helpLine(text string) *ui.Label {
	l := ui.Text(text, 11, ui.WeightNormal, ui.ToneMuted)
	l.Wrap, l.LineHeight = true, 1.5
	return l
}

func fieldLabel(text string) *ui.Label { return ui.Text(text, 12, ui.WeightSemibold, ui.ToneText) }

// field is .field: label over control.
func field(name string, ctl ui.Widget) *ui.Box {
	b := ui.VBox(5, fieldLabel(name), ctl)
	b.Align, b.Grow, b.Shrink = ui.AlignStretch, 1, true
	return b
}

func row(gap float64, kids ...ui.Widget) *ui.Box {
	b := ui.HBox(gap, kids...)
	b.Align = ui.AlignStart
	return b
}

// wrapRow is .row.gap6.wrap.
func wrapRow(kids ...ui.Widget) *ui.Box {
	return &ui.Box{Node: ui.Node{Children: kids}, Axis: ui.AxisRow, Gap: 6, Wrap: true, Align: ui.AlignCenter}
}

func smallBtn(text string, kind ui.ButtonKind, fn func()) *ui.Button {
	b := ui.NewButton(text, "", kind, fn)
	b.Small = true
	return b
}

// notice is .notice: a bordered panel2 box.
func notice(kids ...ui.Widget) *ui.Box {
	b := ui.VBox(6, kids...)
	b.Align = ui.AlignStretch
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 7, Padding: ui.Sym(10, 12)}
	}
	return b
}

func heading(text string) *ui.Label { return ui.Text(text, 14, ui.WeightBold, ui.ToneText) }

func softRule() ui.Widget {
	return &ui.Fixed{Node: ui.Node{FixedH: 1}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) { c.FillRect(r, x.Theme.Line) }}
}

func toast(sh *app.Shell, err error) {
	if err != nil {
		sh.Toast(err.Error(), "error")
	}
}

// ---- the Password manager dialog ----

type managerDialog struct {
	m       *Manager
	x       *ui.Ctx
	d       *ui.Dialog
	body    *ui.Box
	editing string
	saving  bool

	// The editor form.
	heading               *ui.Label
	name, username        *ui.TextField
	kind                  *ui.Select
	secret                *ui.TextField
	privateKey            *ui.TextArea
	passphrase            *ui.TextField
	secretBox             *ui.Box
	protocol              *ui.Select
	host, port            *ui.TextField
	bindingsBox           *ui.Box
	promptBoxes           map[string]*ui.Checkbox
	listBox, editor, rest *ui.Box
}

// Show opens the Password manager (credential-manager.js show()).
func (m *Manager) Show(x *ui.Ctx) {
	if x == nil {
		return
	}
	if m.open != nil {
		m.open.d.Close()
	}
	md := &managerDialog{m: m, x: x, promptBoxes: map[string]*ui.Checkbox{}}
	md.body = ui.VBox(12)
	md.body.Align = ui.AlignStretch
	md.d = ui.NewDialog("Password manager", md.body, ui.NewButton("Done", "", ui.BtnPrimary, func() { md.d.Close() }))
	md.d.Wide = true
	md.d.OnClose = func() {
		md.clearSecrets()
		if m.open == md {
			m.open = nil
		}
	}
	m.open = md
	md.render()
	md.d.Show(x)
	m.Refresh(nil)
	m.loadPrompts()
}

func (md *managerDialog) clearSecrets() {
	for _, f := range []*ui.TextField{md.secret, md.passphrase} {
		if f != nil {
			f.SetValue("")
		}
	}
	if md.privateKey != nil {
		md.privateKey.SetValue("")
	}
}

// render redraws everything but a form being filled in.
func (md *managerDialog) render() {
	m := md.m
	kids := []ui.Widget{md.vaultPanel()}
	kids = append(kids, md.previousNotices()...)
	if m.Ready() {
		if md.listBox == nil {
			md.listBox = ui.VBox(7)
			md.listBox.Align = ui.AlignStretch
		}
		md.renderList()
		if md.editor == nil {
			md.editor = ui.VBox(10)
			md.editor.Align = ui.AlignStretch
			md.buildEditor(nil)
		}
		kids = append(kids, md.listBox, softRule(), md.heading, md.editor, md.promptsSection())
	} else {
		md.listBox, md.editor = nil, nil
		msg := "No saved credentials can be used until vault setup succeeds."
		if m.vault.State == "locked" {
			msg = "Saved credential details remain hidden until unlock."
		}
		kids = append(kids, empty(msg))
	}
	md.body.Children = kids
	md.x.Invalidate()
}

func empty(msg string) ui.Widget {
	l := ui.Text(msg, 12, ui.WeightNormal, ui.ToneMuted)
	l.Wrap = true
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignCenter}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 7, Padding: ui.Sym(14, 12)}
	}
	return b
}

// vaultPanel is vaultControlsHTML().
func (md *managerDialog) vaultPanel() ui.Widget {
	m := md.m
	s := m.vault
	var buttons []ui.Widget
	button := func(action, label string, danger bool) {
		kind := ui.BtnGhost
		if danger {
			kind = ui.BtnDanger
		}
		b := smallBtn(label, kind, func() { md.vaultAction(action) })
		b.Disabled = m.pending
		buttons = append(buttons, b)
	}
	title, detail := "Credential vault unavailable", "The encrypted credential provider is unavailable. No plaintext fallback is used."
	switch s.State {
	case "setup-required", "legacy":
		title = "Set up the credential vault"
		detail = ""
		if s.State == "legacy" {
			title = "Upgrade the saved credential vault"
			detail = "Existing credentials are migrated only after the new encrypted vault is verified. The original DPAPI backup remains until you explicitly remove it. "
		}
		detail += "Choose a master password (any password; a gauge shows its strength) and an optional offline recovery key, or set up without a master password: the vault then unlocks automatically for this Windows account, which is more convenient but protects less."
		if s.State == "legacy" {
			button("setup", "Set up with master password and migrate", false)
			button("setup-windows", "Migrate without master password", false)
		} else {
			button("setup", "Set up with master password", false)
			button("setup-windows", "Set up without master password", false)
		}
	case "locked":
		title = "Credential vault locked"
		detail = "New saved-credential connections and reconnects are blocked. Existing authenticated connections remain open. Choose Unlock vault and enter the master password."
		button("unlock", "Unlock vault", false)
		if s.HasRecovery {
			button("recover", "Recover with offline key", false)
		}
	case "unlocked":
		if s.Mode == "windows" {
			title = "Vault open — no master password"
			detail = "Saved credentials are encrypted with a random key protected by this Windows account and open automatically. Other software running as you, administrators or a compromised Windows may read them. Add a master password to require it before use."
			button("set-password", "Add master password", false)
		} else {
			title = "Vault unlocked for this session"
			detail = "The vault key is held only for this app session. No automatic idle or workstation-lock prompts are enabled."
			if s.Remembered {
				title = "Vault unlocked — remembered on this Windows account"
				detail = "A Windows-account-protected unlock key lets this vault reopen after app restarts and Windows reboots. The master password is not saved. Software running as you may access remembered unlock."
			}
			button("lock", "Lock and forget", false)
			button("change-password", "Change master password", false)
			button("remove-password", "Remove master password", false)
		}
	}
	if s.LegacyBackup && s.State == "unlocked" {
		button("cleanup-legacy", "Remove legacy backup", true)
	}
	if s.State == "locked" || s.State == "unlocked" {
		button("delete-vault", "Delete credential vault", true)
	}
	kids := []ui.Widget{ui.Text(title, 13, ui.WeightBold, ui.ToneText), helpLine(detail)}
	if !(s.Mode == "windows" && s.State == "unlocked") {
		kids = append(kids, helpLine("Lock and forget keeps existing connections, blocks new saved-credential use and stops automatic unlock until you explicitly unlock again. Deleting an individual connection does not delete the vault. Resetting app configuration forgets automatic unlock but keeps encrypted vault files."))
	}
	if s.Warning != "" {
		w := helpLine(s.Warning)
		w.Tone = ui.ToneBad
		kids = append(kids, w)
	}
	kids = append(kids, wrapRow(buttons...))
	if m.pending {
		kids = append(kids, helpLine("Working… Complete or cancel any Windows confirmation that opens."))
	}
	return notice(kids...)
}

func (md *managerDialog) previousNotices() []ui.Widget {
	m := md.m
	var out []ui.Widget
	for _, p := range m.previous {
		if p.Imported {
			continue
		}
		p := p
		kids := []ui.Widget{
			ui.Text("Saved credentials of the previous "+p.Label()+" vault", 13, ui.WeightBold, ui.ToneText),
			helpLine("Network Toolkit, the Terminal and the Text Editor now share one credential vault. The " + p.Label() + " window used to keep its own; its saved credentials are not in the shared vault yet. Importing copies them here and leaves the previous vault as it is. If that vault has a master password, you are asked for it."),
		}
		if !m.Ready() {
			kids = append(kids, helpLine("Set up or unlock the shared vault first."))
		}
		b := smallBtn("Import saved credentials from the previous "+p.Label()+" vault", ui.BtnGhost, func() { md.importPrevious(p) })
		b.Disabled = !m.Ready() || m.importing || m.pending
		kids = append(kids, wrapRow(b))
		out = append(out, notice(kids...))
	}
	return out
}

func (md *managerDialog) renderList() {
	m := md.m
	if len(m.entries) == 0 {
		md.listBox.Children = []ui.Widget{empty("No saved credentials yet.")}
		return
	}
	var rows []ui.Widget
	for _, e := range m.entries {
		e := e
		kind := "Password"
		if e.Kind == "ssh-key" {
			kind = "SSH private key"
		}
		user := e.Username
		if user == "" {
			user = "No username"
		}
		info := ui.Text(user+" · "+kind+" · Updated "+e.UpdatedAt, 11, ui.WeightNormal, ui.ToneMuted)
		info.Wrap = true
		main := ui.VBox(3, ui.Text(e.Name, 12, ui.WeightBold, ui.ToneText), info, bindingList(e.Bindings))
		main.Align, main.Grow, main.Shrink = ui.AlignStretch, 1, true
		edit := smallBtn("Edit", ui.BtnGhost, func() { md.edit(e.ID) })
		del := ui.NewIconButton("trash", "Delete "+e.Name, func() { md.remove(e.ID) })
		r := ui.HBox(8, main, edit, del)
		r.Align = ui.AlignCenter
		r.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 7, Padding: ui.Sym(8, 9)}
		}
		rows = append(rows, r)
	}
	md.listBox.Children = rows
}

// bindingList is bindingHTML().
func bindingList(bs []Binding) ui.Widget {
	if len(bs) == 0 {
		return helpLine("No approved destinations. Add one below, or select a connection and choose Approve destination; Windows will ask you to confirm. The server does not need to be reachable.")
	}
	b := ui.VBox(2)
	b.Align = ui.AlignStretch
	for _, x := range bs {
		b.Children = append(b.Children, helpLine("• "+x.Label()))
	}
	return b
}

// buildEditor is editorHTML(record) with renderSecret().
func (md *managerDialog) buildEditor(rec *Entry) {
	var r Entry
	if rec != nil {
		r = *rec
	}
	md.heading = heading("Add credential")
	if rec != nil {
		md.heading.Text = "Edit " + r.Name
	}
	md.name = ui.NewTextField("Core switch admin", nil)
	md.name.SetValue(r.Name)
	md.username = ui.NewTextField("", nil)
	md.username.SetValue(r.Username)
	kind := r.Kind
	if kind != "ssh-key" {
		kind = "password"
	}
	md.kind = ui.NewSelect([]ui.Option{{Value: "password", Text: "Password"}, {Value: "ssh-key", Text: "SSH private key"}}, kind, func(string) { md.renderSecret() })
	md.secretBox = ui.VBox(8)
	md.secretBox.Align = ui.AlignStretch
	md.protocol = ui.NewSelect([]ui.Option{{Value: "ssh", Text: "SSH / SFTP"}, {Value: "telnet", Text: "Telnet (not encrypted)"}, {Value: "ftp-explicit", Text: "FTPS (explicit TLS)"}, {Value: "ftp-implicit", Text: "FTPS (implicit TLS)"}}, "ssh", func(v string) {
		md.port.SetValue(map[string]string{"ssh": "22", "telnet": "23", "ftp-implicit": "990", "ftp-explicit": "21"}[v])
	})
	md.host = ui.NewTextField("", nil)
	md.port = ui.NewTextField("", nil)
	md.port.SetValue("22")
	save := ui.NewButton("Save credential", "", ui.BtnPrimary, md.saveForm)
	clear := ui.NewButton("Clear form", "", ui.BtnGhost, md.clearEditor)
	md.bindingsBox = ui.VBox(0, bindingList(r.Bindings))
	md.bindingsBox.Align = ui.AlignStretch
	dest := row(12, field("Protocol", md.protocol), field("Host (optional)", md.host), field("Port", md.port))
	md.editor.Children = []ui.Widget{
		row(12, field("Name", md.name), field("Username", md.username)),
		field("Credential type", md.kind),
		md.secretBox,
		ui.Text("Approved destinations", 13, ui.WeightBold, ui.ToneText),
		md.bindingsBox,
		helpLine("To add a destination, enter its exact details. You can do this before you ever connect: saving never contacts the device, and the first connection shows its host key and asks you to trust it before the saved password is sent. Windows will ask you to approve changes. Existing destinations remain unchanged."),
		dest,
		wrapRow(save, clear),
	}
	md.renderSecret()
}

func (md *managerDialog) renderSecret() {
	existing := md.editing != ""
	var kids []ui.Widget
	if existing {
		kids = append(kids, helpLine("Saved secrets are never displayed. Leave blank to keep the current secret, or enter a replacement."))
	}
	md.secret, md.privateKey, md.passphrase = nil, nil, nil
	if md.kind.Value == "ssh-key" {
		md.privateKey = ui.NewTextArea("OpenSSH or PEM private key", nil)
		md.privateKey.Mono, md.privateKey.FixedH = true, 130
		md.passphrase = ui.NewTextField("", nil)
		md.passphrase.Password = true
		l := "Private key"
		if existing {
			l = "Replacement private key"
		}
		kids = append(kids, field(l, md.privateKey), field("Replacement key passphrase (optional)", md.passphrase))
	} else {
		md.secret = ui.NewTextField("", nil)
		md.secret.Password = true
		l := "Password"
		if existing {
			l = "Replacement password"
		}
		kids = append(kids, field(l, md.secret))
	}
	md.secretBox.Children = kids
	md.x.Invalidate()
}

func (md *managerDialog) clearEditor() {
	md.editing = ""
	md.clearSecrets()
	md.buildEditor(nil)
	md.render()
}

func (md *managerDialog) edit(id string) {
	if err := md.m.requireReady(); err != nil {
		toast(md.m.shell, err)
		return
	}
	rec := md.m.Meta(id)
	if rec == nil {
		toast(md.m.shell, errors.New("The saved credential is unavailable."))
		return
	}
	md.clearSecrets()
	md.editing = id
	md.buildEditor(rec)
	md.render()
	md.x.Focus(md.name)
}

// saveForm is saveForm(): the typed secret only when one was typed.
func (md *managerDialog) saveForm() {
	m := md.m
	if md.saving {
		return
	}
	if err := m.requireReady(); err != nil {
		toast(m.shell, err)
		return
	}
	kind, id := md.kind.Value, md.editing
	prior := m.Meta(id)
	var secret string
	has := false
	if kind == "ssh-key" {
		key, pass := md.privateKey.Value, md.passphrase.Value
		if strings.TrimSpace(key) != "" {
			secret, has = keySecret(key, pass), true
		} else if pass != "" {
			toast(m.shell, errors.New("Enter the replacement private key together with its passphrase."))
			return
		}
	} else if md.secret.Value != "" {
		secret, has = md.secret.Value, true
	}
	if !has && (id == "" || prior == nil || prior.Kind != kind) {
		toast(m.shell, errors.New("Enter a new password or private key."))
		return
	}
	body := map[string]any{"id": id, "name": md.name.Value, "username": md.username.Value, "kind": kind}
	if has {
		body["secret"] = secret
	}
	if strings.TrimSpace(md.host.Value) != "" {
		port, _ := strconv.Atoi(strings.TrimSpace(md.port.Value))
		if port == 0 {
			port = -1
		}
		b, err := Endpoint(Target{Protocol: md.protocol.Value, Host: md.host.Value, Port: port, Username: md.username.Value})
		if err != nil {
			toast(m.shell, err)
			return
		}
		if kind == "ssh-key" && b.Protocol != "ssh" {
			toast(m.shell, errors.New("Private-key credentials can only be approved for SSH / SFTP."))
			return
		}
		var old []Binding
		if prior != nil {
			old = prior.Bindings
		}
		body["bindings"] = cleanBindings(append(append([]Binding(nil), old...), b))
	}
	md.saving = true
	editor := md.editor
	m.save(body, func(_ Entry, err error) {
		md.saving = false
		if err != nil {
			toast(m.shell, err)
			return
		}
		if md.editor == editor {
			md.clearEditor()
		}
		m.shell.Toast("Credential saved. Saved secrets are not returned to the interface.", "success")
	})
}

// remove deletes a credential and clears every saved link to it.
func (md *managerDialog) remove(id string) {
	m := md.m
	if err := m.requireReady(); err != nil {
		toast(m.shell, err)
		return
	}
	if m.Meta(id) == nil {
		return
	}
	app.Go(m.shell, func() (struct{}, error) {
		return struct{}{}, m.e.Do(context.Background(), "DELETE", "/api/credentials/"+url.PathEscape(id), nil, nil)
	}, func(_ struct{}, err error) {
		if err != nil {
			toast(m.shell, err)
			return
		}
		unlinkSaved(m.shell, id)
		if Removed != nil {
			Removed(m.shell, id)
		}
		m.Refresh(nil)
		m.shell.Toast("Saved credential removed. Existing remote sessions are not revoked.", "success")
	})
}

// Removed lets a page clear its own copy of a deleted credential's link
// (the Terminal's open connection form, for example).
var Removed func(sh *app.Shell, id string)

// unlinkSaved clears credentialId wherever the page's remove() does.
func unlinkSaved(sh *app.Shell, id string) {
	if sh.Engine == nil {
		return
	}
	st := appstate.Of(sh.Engine, sh.Post).State
	for _, key := range []string{"terminalProfiles", "terminalRecent", "sftpRecent", "ftpProfiles", "ftpRecent"} {
		var rows []map[string]any
		if !st.Get(key, &rows) {
			continue
		}
		hit := false
		for _, r := range rows {
			if r["credentialId"] == id {
				r["credentialId"], hit = "", true
			}
		}
		if hit {
			_ = st.Set(key, rows)
		}
	}
	var conn map[string]any
	if st.Get("terminalConnection", &conn) && conn["credentialId"] == id {
		conn["credentialId"] = ""
		_ = st.Set("terminalConnection", conn)
	}
	var rb map[string]map[string]any
	if st.Get("remoteBrowserSettings", &rb) {
		hit := false
		for _, k := range []string{"ssh", "ftp"} {
			if rb[k] != nil && rb[k]["credentialId"] == id {
				rb[k]["credentialId"], hit = "", true
			}
		}
		if hit {
			_ = st.Set("remoteBrowserSettings", rb)
		}
	}
}

// ---- vault actions ----

func (md *managerDialog) vaultAction(action string) { md.m.VaultAction(md.x, action, nil) }

// VaultAction is vaultAction(): actions that need the master password or
// recovery key ask for it in the app's own form first.
func (m *Manager) VaultAction(x *ui.Ctx, action string, done func(error)) {
	if done == nil {
		done = func(err error) { toast(m.shell, err) }
	}
	if m.pending {
		return
	}
	formAction := action
	if action == "change-password" && m.vault.Mode == "windows" {
		formAction = "set-password"
	}
	run := func(secret map[string]any) {
		m.pending = true
		m.epoch++
		m.changed()
		body := map[string]any{"action": action}
		if secret != nil {
			body["secret"] = secret
		}
		app.Go(m.shell, func() (Vault, error) {
			var v Vault
			err := m.e.Post(context.Background(), "/api/credential-vault", body, &v)
			for k := range secret {
				secret[k] = nil
			}
			return v, err
		}, func(v Vault, err error) {
			m.pending = false
			if err == nil {
				m.vault = v.clean()
			}
			m.entries, m.loaded = nil, false
			if m.open != nil {
				m.open.editing = ""
				m.open.clearSecrets()
				m.open.editor = nil
			}
			m.Refresh(func() { done(err) })
		})
	}
	if spec, ok := vaultForms[formAction]; ok {
		vaultForm(x, spec, "", run)
		return
	}
	run(nil)
}

func (md *managerDialog) importPrevious(p Previous) {
	m := md.m
	if m.importing || m.pending {
		return
	}
	if err := m.requireReady(); err != nil {
		toast(m.shell, err)
		return
	}
	m.importing = true
	m.changed()
	type result struct {
		Imported       int        `json:"imported"`
		AlreadyPresent int        `json:"alreadyPresent"`
		Skipped        int        `json:"skipped"`
		SkippedNames   []string   `json:"skippedNames"`
		Previous       []Previous `json:"previousVaults"`
	}
	var send func(secret map[string]any)
	finish := func(r result, err error) {
		m.importing = false
		if err != nil {
			toast(m.shell, err)
			m.changed()
			return
		}
		m.previous = cleanPrevious(r.Previous)
		m.Refresh(nil)
		msg := "No new saved credentials were found."
		if r.Imported == 1 {
			msg = "1 saved credential was imported."
		} else if r.Imported > 1 {
			msg = strconv.Itoa(r.Imported) + " saved credentials were imported."
		}
		if r.AlreadyPresent > 0 {
			verb := " were"
			if r.AlreadyPresent == 1 {
				verb = " was"
			}
			msg += " " + strconv.Itoa(r.AlreadyPresent) + verb + " already in the shared vault."
		}
		kind := "info"
		if r.Imported > 0 {
			kind = "success"
		}
		if r.Skipped > 0 {
			var names []string
			for _, n := range r.SkippedNames {
				if len([]rune(n)) > 100 {
					n = string([]rune(n)[:100])
				}
				names = append(names, n)
			}
			named := ""
			if len(names) > 20 {
				named = strings.Join(names[:20], ", ") + " and " + strconv.Itoa(len(names)-20) + " more"
			} else {
				named = strings.Join(names, ", ")
			}
			verb := " were"
			if r.Skipped == 1 {
				verb = " was"
			}
			msg += " " + strconv.Itoa(r.Skipped) + verb + " not imported because the password manager is full"
			if named != "" {
				msg += ": " + named
			}
			msg += ". Remove saved credentials you no longer need, then import again."
			kind = "error"
		}
		m.shell.Toast(msg+" The previous vault was not changed.", kind)
	}
	send = func(secret map[string]any) {
		body := map[string]any{"action": "import-previous", "source": p.Source}
		if secret != nil {
			body["secret"] = secret
		}
		app.Go(m.shell, func() (result, error) {
			var r result
			err := m.e.Post(context.Background(), "/api/credential-vault", body, &r)
			for k := range secret {
				secret[k] = nil
			}
			return r, err
		}, func(r result, err error) {
			var ee *engine.Error
			if secret == nil && errors.As(err, &ee) && ee.Code == "vault-password-required" {
				vaultForm(md.x, vaultForms["import"], p.Label(), send)
				return
			}
			finish(r, err)
		})
	}
	send(nil)
}

// ---- approval prompts ----

var promptRows = [][3]string{
	{"approveDestinations", "Ask before a saved password or key is used for a new SSH or FTPS device", "Windows asks you to approve each new device a saved credential may sign in to. Either way, a saved credential goes only to the exact host, port and username it was saved for."},
	{"approveTelnet", "Ask before a saved password is used for a new Telnet device", "Telnet is not encrypted: the password is sent as plain text. This approval carries that warning."},
	{"askNewHostKeys", "Ask before trusting a new SSH host key", "Protects you from a device that pretends to be the one you meant (man-in-the-middle). When off, the first key a device shows is trusted and remembered, and a saved password is sent to it. A key that changes for a remembered device is always refused until you check it."},
}

func (m *Manager) loadPrompts() {
	app.Go(m.shell, func() (Prompts, error) {
		var out struct {
			Prompts Prompts `json:"prompts"`
		}
		err := m.e.Get(context.Background(), "/api/credentials/prompts", &out)
		return out.Prompts, err
	}, func(p Prompts, err error) {
		if err != nil {
			p = nil
		}
		m.prompts = p
		if m.open != nil {
			m.open.syncPrompts()
		}
	})
}

func (md *managerDialog) promptsSection() ui.Widget {
	kids := []ui.Widget{softRule(), heading("Approval prompts"), helpLine("Turning a prompt off asks Windows to confirm once. Turning it back on takes effect at once.")}
	for _, p := range promptRows {
		p := p
		cb := md.promptBoxes[p[0]]
		if cb == nil {
			cb = ui.NewCheckbox("", true, nil)
			cb.OnChange = func(on bool) { md.setPrompt(p[0], cb, on) }
			md.promptBoxes[p[0]] = cb
		}
		cb.Label = p[1]
		text := ui.VBox(2, ui.Text(p[1], 12, ui.WeightBold, ui.ToneText), helpLine(p[2]))
		text.Align, text.Grow, text.Shrink = ui.AlignStretch, 1, true
		kids = append(kids, row(9, cb, text))
	}
	md.syncPrompts()
	b := ui.VBox(9, kids...)
	b.Align = ui.AlignStretch
	return b
}

func (md *managerDialog) syncPrompts() {
	for k, cb := range md.promptBoxes {
		cb.Checked = md.m.prompts == nil || md.m.prompts[k]
		if _, set := md.m.prompts[k]; md.m.prompts != nil && !set {
			cb.Checked = true
		}
	}
	md.x.Invalidate()
}

func (md *managerDialog) setPrompt(key string, cb *ui.Checkbox, on bool) {
	m := md.m
	cb.Disabled = true
	app.Go(m.shell, func() (Prompts, error) {
		var out struct {
			Prompts Prompts `json:"prompts"`
		}
		err := m.e.Post(context.Background(), "/api/credentials/prompts", map[string]any{"setting": key, "enabled": on}, &out)
		return out.Prompts, err
	}, func(p Prompts, err error) {
		cb.Disabled = false
		if err != nil {
			toast(m.shell, err)
			m.loadPrompts()
			return
		}
		if p != nil {
			m.prompts = p
		}
		if on {
			m.shell.Toast("Prompt turned on.", "success")
		} else {
			m.shell.Toast("Prompt turned off.", "success")
		}
		md.syncPrompts()
	})
}

// ---- the vault form ----

type vaultSpec struct {
	title, accept, label, message           string
	newPassword, remember, current, recover bool
}

const rememberNote = "Remembering unlock uses this Windows user’s DPAPI protection. Other programs running as this user, administrators or a compromised OS may unlock the vault. This is not protection from same-user malware."

var vaultForms = map[string]vaultSpec{
	"setup":           {title: "Set master password", accept: "Set up", newPassword: true, remember: true, message: "Create a master password. Any password is allowed; the gauge shows how hard it is to guess. Spaces are significant; passwords are not trimmed. Existing legacy data, if present, is migrated only after successful setup; its original copy is retained until explicit cleanup."},
	"unlock":          {title: "Unlock credential vault", accept: "Unlock", remember: true, label: "Master password", message: "Enter the master password to unlock saved credentials. Existing authenticated connections are not changed."},
	"change-password": {title: "Change master password", accept: "Change password", newPassword: true, current: true, remember: true, message: "Enter the current master password and choose a new one. Any password is allowed; the gauge shows how hard it is to guess. Spaces are significant. Previous recovery keys will no longer unlock the new vault."},
	"set-password":    {title: "Add a master password", accept: "Add password", newPassword: true, remember: true, message: "Choose a master password for the credential vault. Any password is allowed; the gauge shows how hard it is to guess. After this, the vault no longer unlocks automatically."},
	"remove-password": {title: "Remove master password", accept: "Remove password", label: "Current master password", message: "Enter the current master password to switch to automatic unlock. Without a master password, saved credentials are protected by this Windows account and unlock automatically when you open Network Toolkit. Other programs running as this Windows user, administrators or a compromised OS may read them."},
	"recover":         {title: "Recover credential vault", accept: "Recover", newPassword: true, recover: true, remember: true, message: "Enter your offline recovery key and choose a new master password (any password; the gauge shows its strength). The key is not your password. Previous recovery keys will no longer unlock the new vault."},
	"import":          {title: "Import saved credentials", accept: "Import", label: "Master password"},
}

// vaultForm is vaultForm(): the app's own form (never a Windows password
// box). done gets the secret, or is not called when the user cancels; the
// fields are cleared when the form closes.
func vaultForm(x *ui.Ctx, spec vaultSpec, label string, done func(map[string]any)) {
	if x == nil {
		return
	}
	message := spec.message
	if spec.title == "Import saved credentials" {
		if label != "Text Editor" && label != "Terminal" {
			label = "standalone"
		}
		message = "Enter the master password of the previous " + label + " credential vault. Its saved credentials are copied into the vault that Network Toolkit, the Terminal and the Text Editor now share. The previous vault is not changed."
	}
	pw := func() *ui.TextField {
		f := ui.NewTextField("", nil)
		f.Password = true
		return f
	}
	var recovery, current, confirm *ui.TextField
	var genKey, remember *ui.Checkbox
	password := pw()
	errL := ui.Text("", 12, ui.WeightNormal, ui.ToneBad)
	errL.Wrap = true
	msg := ui.Text(message, 13, ui.WeightNormal, ui.ToneText)
	msg.Wrap, msg.LineHeight = true, 1.5
	kids := []ui.Widget{msg}
	if spec.recover {
		recovery = ui.NewTextField("", nil)
		kids = append(kids, field("Offline recovery key", recovery))
	}
	if spec.current {
		current = pw()
		kids = append(kids, field("Current master password", current))
	}
	name := spec.label
	if spec.newPassword {
		name = "New master password"
	}
	if name == "" {
		name = "Master password"
	}
	kids = append(kids, field(name, password))
	if spec.newPassword {
		gauge := helpLine("")
		paint := func(v string) {
			s := Strength(v)
			filled := 0
			if v != "" {
				filled = (s.Score + 1) * 2
			}
			gauge.Text = "Strength: " + strings.Repeat("█", filled) + strings.Repeat("░", 10-filled) + "  " + s.Label + ". " + s.Hint
		}
		password.OnChange = paint
		paint("")
		confirm = pw()
		genKey = ui.NewCheckbox("Create an offline recovery key", false, nil)
		kids = append(kids, gauge, field("Confirm new master password", confirm), genKey, helpLine("Optional. Network Toolkit then shows the key once in a Windows window; keep it offline."))
	}
	if spec.remember {
		remember = ui.NewCheckbox("Remember unlock on this Windows account", false, nil)
		kids = append(kids, remember, helpLine(rememberNote))
	}
	kids = append(kids, errL)
	body := ui.VBox(10, kids...)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	fields := []*ui.TextField{password, recovery, current, confirm}
	clear := func() {
		for _, f := range fields {
			if f != nil {
				f.SetValue("")
			}
		}
	}
	accept := func() {
		secret := map[string]any{"password": password.Value}
		fail := func(m string) { errL.Text = m; x.Invalidate() }
		if password.Value == "" {
			if spec.newPassword {
				fail("Enter a new master password.")
			} else {
				fail("Enter the master password.")
			}
			return
		}
		if spec.newPassword {
			if confirm.Value != password.Value {
				fail("The new master passwords do not match.")
				return
			}
			secret["confirm"] = confirm.Value
			secret["generateRecovery"] = genKey.Checked
		}
		if spec.current {
			if current.Value == "" {
				fail("Enter the current master password.")
				return
			}
			secret["currentPassword"] = current.Value
		}
		if spec.recover {
			if recovery.Value == "" {
				fail("Enter the offline recovery key.")
				return
			}
			secret["recoveryKey"] = recovery.Value
		}
		if spec.remember {
			secret["remember"] = remember.Checked
		}
		d.Close()
		done(secret)
	}
	for _, f := range fields {
		if f != nil {
			f.OnEnter = accept
		}
	}
	d = ui.NewDialog(spec.title, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton(spec.accept, "", ui.BtnPrimary, accept))
	d.OnClose = clear
	d.Show(x)
	first := password
	if recovery != nil {
		first = recovery
	} else if current != nil {
		first = current
	}
	x.Focus(first)
}

// ---- strength gauge ----

// StrengthResult is vaultStrength()'s answer.
type StrengthResult struct {
	Score       int
	Label, Hint string
}

var vaultCommon = []string{"password", "passw0rd", "123456", "12345678", "123456789", "1234567890", "qwerty", "qwertyuiop", "letmein", "welcome", "admin", "administrator", "root", "toor", "cisco", "changeme", "default", "secret", "iloveyou", "monkey", "dragon", "master", "network", "toolkit", "abc123", "111111", "000000", "trustno1", "login", "guest"}

// Strength is vaultStrength(), the port of estimateVaultPasswordStrength
// (TestVaultStrengthVectors keeps the three in step).
func Strength(password string) StrengthResult {
	runes := []rune(password)
	if len(runes) == 0 {
		return StrengthResult{0, "Enter a password", "Any password is allowed. Longer passphrases are much harder to guess."}
	}
	var lower, upper, digit, symbol, space, other bool
	for _, c := range runes {
		switch {
		case c >= 'a' && c <= 'z':
			lower = true
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= '0' && c <= '9':
			digit = true
		case c == ' ':
			space = true
		case c < 128:
			symbol = true
		default:
			other = true
		}
	}
	pool := 0
	for _, p := range []struct {
		on bool
		n  int
	}{{lower, 26}, {upper, 26}, {digit, 10}, {symbol, 33}, {space, 1}, {other, 100}} {
		if p.on {
			pool += p.n
		}
	}
	perChar := math.Log2(math.Max(float64(pool), 2))
	effective := 1.0
	for i := 1; i < len(runes); i++ {
		d := runes[i] - runes[i-1]
		if d == 0 || d == 1 || d == -1 {
			effective += 0.25
		} else {
			effective++
		}
	}
	bits := effective * perChar
	folded := strings.ToLower(string(runes))
	cut := "0123456789!@#$%^&*. "
	a, b := 0, len(folded)
	for a < b && strings.IndexByte(cut, folded[a]) >= 0 {
		a++
	}
	for b > a && strings.IndexByte(cut, folded[b-1]) >= 0 {
		b--
	}
	trimmed := folded[a:b]
	for _, common := range vaultCommon {
		if folded == common || trimmed == common {
			bits = math.Min(bits, 10)
			break
		}
		if strings.Contains(folded, common) {
			bits -= float64(len(common)) * perChar * 0.75
		}
	}
	switch {
	case bits < 28:
		return StrengthResult{0, "Very weak", "Easy to guess. Use a longer passphrase of several unrelated words."}
	case bits < 40:
		return StrengthResult{1, "Weak", "Add more length; mixing character types helps less than length."}
	case bits < 60:
		return StrengthResult{2, "Fair", "Reasonable. A few more characters or words make it much stronger."}
	case bits < 80:
		return StrengthResult{3, "Strong", "Hard to guess offline."}
	}
	return StrengthResult{4, "Very strong", "Very hard to guess offline."}
}
