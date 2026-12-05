package terminal

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// connectForm is #terminalConnectForm ("New terminal connection").
type connectForm struct {
	w         *Workspace
	d         *ui.Dialog
	draft     Config
	profileID string
	// direct: Saved or Recent connects without showing the form.
	direct  bool
	body    *ui.Box
	fields  *ui.Box
	errLbl  *ui.Label
	connect *ui.Button
	busy    bool
	name    *ui.TextField
	folder  *ui.TextField
	// Secrets live only in these fields and the connect request.
	password, passphrase *ui.TextField
	privateKey           *ui.TextField
	// The Saved credential field (SSH and Telnet).
	credSel    *ui.Select
	credStatus *ui.Label
}

// openConnect is openTerminalConnect: start from the last connection's
// settings with the given type (and a profile or tab's settings when given).
func (w *Workspace) openConnect(kind string, base *Config) {
	if w.x == nil {
		return
	}
	var last Config
	raw := w.store().Raw("terminalConnection")
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	last = SafeConfig(raw)
	last.SSHCompatibility, last.SSHAutoContinueNotices = "auto", true
	if base != nil {
		last = *base
	} else if kind != "" {
		last.Type = kind
		if kind == "telnet" && last.Port == 22 {
			last.Port = 23
		} else if kind == "ssh" && last.Port == 23 {
			last.Port = 22
		}
	}
	f := &connectForm{w: w, draft: last.Normalize()}
	f.build("")
	w.connectOpen = true
	w.cform = f
	f.d.OnClose = func() {
		w.connectOpen = false
		f.clearSecrets()
		if w.cform == f {
			w.cform = nil
		}
	}
	if w.shell.Engine != nil {
		w.creds().Refresh(nil)
	}
	f.d.Show(w.x)
}

func label(text string) *ui.Label { return ui.Text(text, 11, ui.WeightSemibold, ui.ToneText) }

func hint(text string) *ui.Label {
	l := ui.Text(text, 10, ui.WeightNormal, ui.ToneMuted)
	l.Wrap = true
	return l
}

func field(name string, ctl ui.Widget, extra ...ui.Widget) *ui.Box {
	b := ui.VBox(5, append([]ui.Widget{label(name), ctl}, extra...)...)
	b.Align = ui.AlignStretch
	b.Grow = 1
	b.Shrink = true
	return b
}

// grid is .connect-grid: two columns.
func grid(cells ...ui.Widget) *ui.Box {
	col := ui.VBox(12)
	col.Align = ui.AlignStretch
	for i := 0; i < len(cells); i += 2 {
		row := ui.HBox(14, cells[i])
		row.Align = ui.AlignStart
		if i+1 < len(cells) {
			row.Children = append(row.Children, cells[i+1])
		} else {
			row.Children = append(row.Children, ui.Spacer())
		}
		col.Children = append(col.Children, row)
	}
	return col
}

func (f *connectForm) build(profileName string) {
	w := f.w
	kinds := []ui.Option{{Value: "ssh", Text: "SSH"}, {Value: "telnet", Text: "Telnet"}, {Value: "serial", Text: "Serial"}}
	if w.localShell() {
		kinds = append(kinds, ui.Option{Value: "cmd", Text: "Command Prompt (local)"}, ui.Option{Value: "powershell", Text: "PowerShell (local)"})
	}
	saved := []ui.Option{{Value: "", Text: "New connection (enter details)"}}
	for _, p := range w.profiles() {
		saved = append(saved, ui.Option{Value: p.ID, Text: p.title()})
	}
	savedSel := ui.NewSelect(saved, f.profileID, func(id string) {
		for _, p := range w.profiles() {
			if p.ID == id {
				f.profileID = id
				f.draft = p.Config
				f.name.SetValue(p.Name)
				f.folder.SetValue(p.Folder)
				f.renderFields()
				return
			}
		}
		f.profileID = ""
	})
	typeSel := ui.NewSelect(kinds, f.draft.Type, func(v string) {
		f.read()
		f.draft.Type = v
		if v == "telnet" && f.draft.Port == 22 {
			f.draft.Port = 23
		} else if v == "ssh" && f.draft.Port == 23 {
			f.draft.Port = 22
		}
		f.draft = f.draft.Normalize()
		f.renderFields()
	})
	f.name = ui.NewTextField("Automatic device name / address", nil)
	f.name.SetValue(profileName)
	f.name.Grow = 1
	saveProfile := newBtn("Save profile", "save", kindPrimary, func() { f.saveProfile() })
	f.folder = ui.NewTextField("Choose or create a folder", nil)
	f.fields = &ui.Box{Axis: ui.AxisColumn, Gap: 12, Align: ui.AlignStretch}
	f.errLbl = ui.Text("", 11, ui.WeightNormal, ui.ToneBad)
	f.errLbl.Wrap = true
	note := hint("Leave the name blank to use the detected device name or connection address. Profiles store connection settings and an optional link to a Windows-protected credential. Secrets are never stored in the regular settings file.")
	nameRow := ui.HBox(6, f.name, saveProfile)
	f.body = &ui.Box{Node: ui.Node{Children: []ui.Widget{
		field("Saved connections", savedSel),
		grid(field("Connection type", typeSel), field("Profile name (optional)", nameRow), field("Folder (optional)", f.folder, hint("Leave blank for Unfiled."))),
		separatorLine(), f.fields, f.errLbl, note,
	}}, Axis: ui.AxisColumn, Gap: 14, Align: ui.AlignStretch}
	f.renderFields()
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { f.d.Close() })
	f.connect = ui.NewButton("Connect", "play", ui.BtnPrimary, func() { f.submit() })
	title := "New terminal connection"
	f.d = ui.NewDialog(title, f.body, cancel, f.connect)
	f.d.Wide = true
}

func separatorLine() *ui.Fixed {
	s := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, x.Theme.Line)
	}}
	s.FixedH = 1
	return s
}

func numField(v int) *ui.TextField {
	t := ui.NewTextField("", nil)
	t.SetValue(strconv.Itoa(v))
	return t
}

// renderFields is renderTerminalConnectFields.
func (f *connectForm) renderFields() {
	c := f.draft
	var kids []ui.Widget
	f.password, f.privateKey, f.passphrase = nil, nil, nil
	f.credSel, f.credStatus = nil, nil
	bind := func(t *ui.TextField, set func(string)) *ui.TextField {
		t.OnChange = func(v string) { set(v) }
		return t
	}
	text := func(v, ph string, set func(string)) *ui.TextField {
		t := ui.NewTextField(ph, nil)
		t.SetValue(v)
		return bind(t, set)
	}
	num := func(v int, set func(int)) *ui.TextField {
		return bind(numField(v), func(s string) { n, _ := strconv.Atoi(strings.TrimSpace(s)); set(n) })
	}
	sel := func(v string, opts [][2]string, set func(string)) *ui.Select {
		var o []ui.Option
		for _, p := range opts {
			o = append(o, ui.Option{Value: p[0], Text: p[1]})
		}
		return ui.NewSelect(o, v, set)
	}
	toggle := func(on bool, title, desc string, set func(bool)) ui.Widget {
		cb := ui.NewCheckbox(title, on, set)
		if desc == "" {
			return cb
		}
		return ui.VBox(2, cb, hint(desc))
	}
	switch {
	case c.Local():
		wd := text(c.WorkingDirectory, "Your Windows home folder", func(v string) { f.draft.WorkingDirectory = v })
		admin := "Off by default. Connecting with this option asks Windows for administrator approval for this shell only; the shell opens as a tab here and Network Toolkit keeps running as it is. The session badge reports the actual shell token."
		var elevated bool
		_ = json.Unmarshal(f.w.app.Status["processElevated"], &elevated)
		if elevated {
			admin = "Network Toolkit runs as administrator, so every local shell it opens is an administrator shell."
		}
		kids = append(kids, field("Starting directory", wd, hint("Leave empty for your home folder. Use an existing absolute folder path.")),
			toggle(c.RunAsAdministrator, "Run as administrator", "", func(v bool) { f.draft.RunAsAdministrator = v }), hint(admin))
	case c.Type == "serial":
		port := text(c.SerialPort, "COM3", func(v string) { f.draft.SerialPort = v })
		kids = append(kids, field("Serial port", port, hint("Choose a reported port or enter its exact device name.")),
			grid(field("Baud rate", num(c.BaudRate, func(n int) { f.draft.BaudRate = n })),
				field("Data bits", sel(strconv.Itoa(c.DataBits), [][2]string{{"5", "5"}, {"6", "6"}, {"7", "7"}, {"8", "8"}}, func(v string) { f.draft.DataBits, _ = strconv.Atoi(v) })),
				field("Stop bits", sel(c.StopBits, [][2]string{{"1", "1"}, {"1.5", "1.5"}, {"2", "2"}}, func(v string) { f.draft.StopBits = v })),
				field("Parity", sel(c.Parity, [][2]string{{"none", "none"}, {"odd", "odd"}, {"even", "even"}, {"mark", "mark"}, {"space", "space"}}, func(v string) { f.draft.Parity = v })),
				field("Flow control", sel(c.FlowControl, [][2]string{{"none", "None"}, {"rtscts", "RTS / CTS"}, {"xonxoff", "XON / XOFF"}}, func(v string) { f.draft.FlowControl = v })),
				field("Enter sends", sel(c.LineEnding, [][2]string{{"crlf", "CR + LF"}, {"cr", "CR"}, {"lf", "LF"}}, func(v string) { f.draft.LineEnding = v })),
				field("Line width", sel(c.SerialWidth, [][2]string{{"80", "80 columns (most devices)"}, {"132", "132 columns"}, {"fit", "Fit window"}}, func(v string) { f.draft.SerialWidth = v })),
			),
			toggle(c.LocalEcho, "Local echo", "Show input locally when the connected serial device does not echo it.", func(v bool) { f.draft.LocalEcho = v }))
		f.w.serialPorts(port)
	default:
		kids = append(kids, grid(field("Host or IP address", text(c.Host, "", func(v string) { f.draft.Host = v })),
			field("Port", num(c.Port, func(n int) { f.draft.Port = n }))))
		if c.Type == "ssh" {
			kids = append(kids, field("Username", text(c.Username, "", func(v string) { f.draft.Username = v })))
			switch c.AuthMethod {
			case "password":
				f.password = ui.NewTextField("", nil)
				f.password.Password = true
				f.password.OnEnter = f.submit
				kids = append(kids, field("Password", f.password))
			case "key":
				f.privateKey = ui.NewTextField("Paste the private key for this connection", nil)
				f.privateKey.Password = true
				f.passphrase = ui.NewTextField("", nil)
				f.passphrase.Password = true
				kids = append(kids, field("Private key (OpenSSH or PEM)", f.privateKey), field("Key passphrase (if needed)", f.passphrase))
			default:
				kids = append(kids, ui.Notice("info", "Authentication questions will appear in the terminal workspace after the server key is verified.", ui.ToneAccent))
			}
			kids = append(kids, f.credentialField())
			kids = append(kids, separatorLine(), grid(
				field("Authentication", sel(c.AuthMethod, [][2]string{{"password", "Password"}, {"key", "Private key"}, {"keyboard", "Keyboard interactive"}}, func(v string) { f.read(); f.draft.AuthMethod = v; f.renderFields() })),
				field("SSH negotiation", sel(c.SSHCompatibility, [][2]string{{"auto", "Automatic (recommended)"}, {"strict", "Modern only (strict)"}}, func(v string) { f.read(); f.draft.SSHCompatibility = v; f.renderFields() })),
				field("Connection timeout (ms)", num(c.TimeoutMs, func(n int) { f.draft.TimeoutMs = n })),
			), toggle(c.SSHAutoContinueNotices, "Automatically continue through SSH notices", "Continue automatically when the server asks for no answer. Password and verification-code requests keep their normal handling.", func(v bool) { f.draft.SSHAutoContinueNotices = v }),
				hint("The server fingerprint is verified before authentication. New or changed keys require your decision."))
			if c.SSHCompatibility == "strict" {
				kids = append(kids, ui.Notice("info", "Offers only modern SSH methods. Older devices that need SHA-1 or CBC methods will not connect. Automatic still prefers modern methods whenever the device supports them.", ui.ToneWarn))
			}
		} else {
			f.password = ui.NewTextField("", nil)
			f.password.Password = true
			kids = append(kids, field("Username (for a saved password)", text(c.Username, "", func(v string) { f.draft.Username = v })),
				field("Password (to save)", f.password), f.credentialField())
			kids = append(kids, field("Connection timeout (ms)", num(c.TimeoutMs, func(n int) { f.draft.TimeoutMs = n })),
				ui.Notice("info", "Telnet sends data without encryption. With a saved credential linked, the terminal answers the device's username and password prompts once; otherwise sign in through the terminal when the device asks. Input echo is negotiated with the server.", ui.ToneWarn))
		}
	}
	f.fields.Children = kids
}

// read keeps typed values (the fields write the draft as they change).
func (f *connectForm) read() {}

func (f *connectForm) clearSecrets() {
	for _, t := range []*ui.TextField{f.password, f.privateKey, f.passphrase} {
		if t != nil {
			t.SetValue("")
		}
	}
}

func (f *connectForm) secrets() Secrets {
	var s Secrets
	if f.password != nil {
		s.Password = f.password.Value
	}
	if f.privateKey != nil {
		s.PrivateKey = f.privateKey.Value
	}
	if f.passphrase != nil {
		s.Passphrase = f.passphrase.Value
	}
	return s
}

// fail shows why the connection did not start: in the form, or as a
// message when Saved or Recent connected without showing it.
func (f *connectForm) fail(msg string) {
	f.errLbl.Text = msg
	if f.direct {
		f.w.toast(msg)
		f.clearSecrets()
	}
}

// submit is connectTerminal.
func (f *connectForm) submit() {
	w := f.w
	if f.busy {
		return
	}
	c := f.draft.Normalize()
	if err := c.Validate(w.localShell()); err != nil {
		f.fail(err.Error())
		return
	}
	sec := f.secrets()
	if c.Type == "telnet" {
		// A typed Telnet password is only for saving; it never connects.
		sec = Secrets{}
	}
	if (c.Type == "ssh" || c.Type == "telnet") && c.CredentialID != "" {
		use, err := w.creds().Prepare(c.CredentialID, credTarget(c))
		if err != nil {
			f.fail(err.Error())
			return
		}
		c.Username, c.AuthMethod = use.Username, use.AuthMethod
		if c.Type == "telnet" {
			c.AuthMethod = "password"
		}
	}
	if c.Type == "ssh" && c.CredentialID == "" && c.AuthMethod == "key" && strings.TrimSpace(sec.PrivateKey) == "" {
		f.fail("Paste a private key or choose its file.")
		return
	}
	req := c.Payload(sec)
	if f.profileID != "" {
		req["profileId"] = f.profileID
	}
	if s, ok := w.stageSize(); ok {
		req["cols"], req["rows"] = s[0], s[1]
	}
	f.busy = true
	f.connect.Disabled = true
	f.errLbl.Text = "Starting connection..."
	profileName := strings.TrimSpace(f.name.Value)
	app.Go(w.shell, func() (SessionInfo, error) {
		info, err := w.api.Connect(context.Background(), req)
		for k := range req {
			if k == "password" || k == "privateKey" || k == "passphrase" {
				req[k] = ""
			}
		}
		return info, err
	}, func(info SessionInfo, err error) {
		f.busy = false
		f.connect.Disabled = false
		if err != nil {
			f.fail(err.Error())
			return
		}
		f.clearSecrets()
		_ = w.store().Set("terminalConnection", c)
		s := w.upsert(info)
		if s != nil {
			s.cfg = c
			openedSerial(s, c)
			if f.profileID != "" {
				s.startup = 1
				w.notifyStartup(s)
			}
		}
		w.recordRecent(info, c, profileName)
		w.connectOpen = false
		f.d.Close()
		if w.connectPane >= 0 && w.connectPane < w.paneCount() {
			w.paneFocus = w.connectPane
		}
		w.connectPane = -1
		w.activate(info.ID)
	})
}

// stageSize is the active pane's size in cells, so a new session starts at
// the size it will be shown at.
func (w *Workspace) stageSize() ([2]int, bool) {
	for _, s := range w.sessions {
		c, r := s.view.Emu.Size()
		if s.view.cols > 0 {
			return [2]int{s.view.cols, s.view.rows}, true
		}
		_ = c
		_ = r
	}
	return [2]int{}, false
}

// serialPorts fills nothing yet: the port list arrives with the combobox.
func (w *Workspace) serialPorts(*ui.TextField) {}

func (f *connectForm) saveProfile() {
	c := f.draft.Normalize()
	name := strings.TrimSpace(f.name.Value)
	if err := f.w.saveProfile(f.profileID, name, strings.TrimSpace(f.folder.Value), c); err != nil {
		f.errLbl.Text = err.Error()
		return
	}
	f.errLbl.Text = ""
}
