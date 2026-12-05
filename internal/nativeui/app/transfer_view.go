package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// rbView is the client's screen (.rb-app.rb-client-layout): the rail and
// connection sidebar at the left, the explorer and the activity at the right.
type rbView struct {
	ui.Node
	c *rbClient

	rail      *ui.Box
	railBtns  map[string]*railButton
	sidebar   *ui.Box
	sideHead  *ui.Label
	sideBody  *ui.Box
	sideScrl  *ui.Scroll
	sideDiv   *dragBar
	main      *ui.Box
	explorer  *ui.Box
	actDiv    *dragBar
	activity  *ui.Box
	actList   *ui.Box
	actScroll *ui.Scroll
	queue     *ui.Label

	status    *ui.Box
	statusTxt *ui.Label
	endpoint  *ui.Label
	toolbar   *ui.Box
	overwrite *ui.Checkbox
	session   *ui.Box
	sessBtns  map[string]*ui.Button
	position  *ui.Select
	panes     *rbPanes
	feedback  *ui.Box
	feedTxt   *ui.Label
	inner     *ui.Box

	// Connection settings fields.
	sourceSel   *ui.Select
	sourceBtn   *ui.Button
	fields      map[string]*ui.TextField
	authSel     *ui.Select
	securitySel *ui.Select
	compatSel   *ui.Select
	credSel     *ui.Select
	keyArea     *ui.TextArea
	keyBoxes    []ui.Widget
	keyPathF    *ui.Box
	pwLabel     *ui.Label
	connectBtn  *ui.Button
	connBox     *ui.Box
	profilesB   *ui.Button

	// Library (Saved and Recent).
	libSearch *ui.TextField
	libList   *ui.Box
	libFilter string

	// onUpdate follows every update (the Text Editor's panels).
	onUpdate func()
}

type clientLayout struct {
	Width          int    `json:"width"`
	Collapsed      bool   `json:"collapsed"`
	Side           string `json:"side"`
	Tab            string `json:"tab"`
	ActivityHeight int    `json:"activityHeight"`
}

// layoutPrefs is preferences(protocol) of transfer-client-layout.js.
func (v *rbView) layoutPrefs() clientLayout {
	l := clientLayout{Width: 300, Side: "left", Tab: "settings"}
	st := v.c.page.store
	if st == nil {
		return v.c.page.localLayout[v.key()]
	}
	var all map[string]json.RawMessage
	if st.Get("transferClientLayout", &all) {
		var s clientLayout
		if json.Unmarshal(all[v.key()], &s) == nil {
			if s.Width >= 260 && s.Width <= 480 {
				l.Width = s.Width
			}
			l.Collapsed = s.Collapsed
			if s.Side == "right" {
				l.Side = "right"
			}
			if s.Tab == "saved" || s.Tab == "recent" || s.Tab == "settings" {
				l.Tab = s.Tab
			}
			if s.ActivityHeight >= 180 && s.ActivityHeight <= 1200 {
				l.ActivityHeight = s.ActivityHeight
			}
		}
	}
	return l
}

func (v *rbView) setLayout(l clientLayout) {
	st := v.c.page.store
	if st == nil {
		if v.c.page.localLayout == nil {
			v.c.page.localLayout = map[string]clientLayout{}
		}
		v.c.page.localLayout[v.key()] = l
		return
	}
	all := map[string]any{}
	var existing map[string]json.RawMessage
	if st.Get("transferClientLayout", &existing) {
		for k, x := range existing {
			all[k] = x
		}
	}
	all[v.key()] = l
	st.Set("transferClientLayout", all)
}

func (v *rbView) key() string {
	if v.c.k == "ssh" {
		return "sftp"
	}
	return "ftp"
}

func newRBView(c *rbClient) *rbView {
	v := &rbView{c: c, fields: map[string]*ui.TextField{}, sessBtns: map[string]*ui.Button{}, railBtns: map[string]*railButton{}}
	c.views = append(c.views, v)
	first := len(c.views) == 1
	v.buildRail()
	v.buildSidebar()
	v.buildExplorer()
	v.buildActivity()
	v.sideDiv = &dragBar{vertical: true, label: "Resize connection sidebar", onDrag: func(start, delta float64) {
		l := v.layoutPrefs()
		w := start + delta
		if l.Side == "right" {
			w = start - delta
		}
		l.Width = int(math.Round(math.Max(260, math.Min(480, w))))
		v.setLayout(l)
		v.c.page.layout()
	}, start: func() float64 { return float64(v.layoutPrefs().Width) }, reset: func() {
		l := v.layoutPrefs()
		l.Width = 300
		v.setLayout(l)
		v.c.page.layout()
	}}
	v.actDiv = &dragBar{label: "Resize files and client activity", tooltip: "Drag up to enlarge activity. Arrow keys resize. Double-click or Home resets.", onDrag: func(start, delta float64) {
		l := v.layoutPrefs()
		l.ActivityHeight = int(math.Round(math.Max(180, math.Min(1200, start-delta))))
		v.setLayout(l)
		v.c.page.layout()
	}, start: func() float64 {
		if h := v.layoutPrefs().ActivityHeight; h > 0 {
			return float64(h)
		}
		return v.activity.Bounds.H
	}, reset: func() {
		l := v.layoutPrefs()
		l.ActivityHeight = 0
		v.setLayout(l)
		v.c.page.layout()
	}}
	v.main = ui.VBox(0, v.explorer, v.actDiv, v.activity)
	v.Children = []ui.Widget{v.rail, v.sidebar, v.sideDiv, v.main}
	v.update()
	if first {
		c.refreshCredentials()
		c.refreshSessions()
		c.load("local", c.local.path, false)
		c.remote.message = "Connect to a server to browse its files."
	}
	return v
}

// ---- Rail (.transfer-client-rail) ----

type railButton struct {
	ui.Node
	icon, text string
	selected   bool
	onClick    func()
}

func (b *railButton) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 44, H: 50} }
func (b *railButton) Layout(_ *ui.Ctx, r ui.Rect)      { b.Bounds = r }
func (b *railButton) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := b.Bounds
	col := th.Muted
	if b.selected {
		c.FillRoundRect(r.Inset(ui.Sym(2, 3)), 6, th.AccentBg)
		c.FillRect(ui.Rect{X: r.X, Y: r.Y + 8, W: 2, H: r.H - 16}, th.Accent)
		col = th.Accent
	} else if x.Hovered(b) {
		c.FillRoundRect(r.Inset(ui.Sym(2, 3)), 6, th.Panel2)
		col = th.Text
	}
	ui.Icon(c, b.icon, ui.Rect{X: r.X + (r.W-15)/2, Y: r.Y + 10, W: 15, H: 15}, col)
	f := th.SansFont(9, ui.WeightMedium)
	w := c.MeasureText(f, b.text).W
	c.Text(f, col, r.X+(r.W-w)/2, r.Y+30, b.text)
	if x.FocusVisible(b) {
		c.StrokeRoundRect(r.Inset(ui.Uniform(1)), 6, 2, th.Accent)
	}
}
func (b *railButton) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseDown && e.Button == ui.ButtonLeft || e.Kind == ui.KeyDown && (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) {
		b.onClick()
		x.Invalidate()
		return true
	}
	return false
}

func (v *rbView) buildRail() {
	tabs := [][3]string{{"settings", "Connect", "plug"}, {"saved", "Saved", "bookmark"}, {"recent", "Recent", "clock"}}
	items := []ui.Widget{}
	for _, t := range tabs {
		key := t[0]
		b := &railButton{icon: t[2], text: t[1]}
		b.Focusable, b.Cursor = true, ui.CursorHand
		b.Label = t[1]
		b.Tooltip = map[string]string{"settings": "Connection settings", "saved": "Saved connections", "recent": "Recent connections"}[key]
		b.onClick = func() { v.selectTab(key, true) }
		v.railBtns[key] = b
		items = append(items, b)
	}
	swap := ui.NewIconButton("arrowSwap", "Move connection sidebar to other side", func() {
		l := v.layoutPrefs()
		if l.Side == "right" {
			l.Side = "left"
		} else {
			l.Side = "right"
		}
		v.setLayout(l)
		v.c.page.layout()
	})
	swap.Tooltip = "Move sidebar to other side"
	items = append(items, ui.Spacer(), swap)
	v.rail = styled(ui.AxisColumn, 2, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(5, 2)}
	}, items...)
	v.rail.Align = ui.AlignCenter
	v.rail.FixedW = 50
}

// selectTab is select(tab, toggle): the rail opens a tab; pressing the open
// tab again collapses the sidebar (a toggle, no close button).
func (v *rbView) selectTab(tab string, toggle bool) {
	l := v.layoutPrefs()
	if toggle && l.Tab == tab {
		l.Collapsed = !l.Collapsed
	} else {
		l.Collapsed = false
	}
	l.Tab = tab
	v.setLayout(l)
	v.renderSidebar()
	v.c.page.layout()
}

// ---- Sidebar ----

func (v *rbView) buildSidebar() {
	v.sideHead = ui.Text("Connection settings", 13, ui.WeightBold, ui.ToneText)
	head := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 14), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, v.sideHead)
	v.sideBody = ui.VBox(10)
	v.sideBody.Style.Padding = ui.Insets{Top: 12, Right: 14, Bottom: 14, Left: 14}
	v.sideScrl = ui.NewScroll(v.sideBody)
	v.sideScrl.Grow = 1
	v.sidebar = styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8}
	}, head, v.sideScrl)
	v.sidebar.Align = ui.AlignStretch
	v.buildConnection()
	v.libSearch = ui.NewTextField("Search sessions", func(s string) { v.libFilter = s; v.renderLibrary() })
	v.libSearch.Clear = true
	v.libSearch.Label = "Search connections"
	v.libList = ui.VBox(4)
	v.renderSidebar()
}

func (v *rbView) renderSidebar() {
	l := v.layoutPrefs()
	for k, b := range v.railBtns {
		b.selected = !l.Collapsed && k == l.Tab
	}
	switch l.Tab {
	case "saved", "recent":
		v.sideHead.Text = map[string]string{"saved": "Saved connections", "recent": "Recent connections"}[l.Tab]
		v.renderLibrary()
		v.sideBody.Children = []ui.Widget{v.libSearch, v.libList}
	default:
		v.sideHead.Text = "Connection settings"
		v.sideBody.Children = []ui.Widget{v.connBox}
	}
}

func (v *rbView) field(key, label string, value string, password bool) (*ui.Box, *ui.TextField) {
	f := ui.NewTextField("", nil)
	f.Password = password
	f.SetValue(value)
	f.Label = label
	f.Clear = !password
	v.fields[key] = f
	box := ui.Field(label, f, "")
	return box, f
}

func (v *rbView) buildConnection() {
	c := v.c
	cfg := &c.cfg
	v.sourceSel = ui.NewSelect(nil, "manual", func(s string) {
		c.source = s
		v.syncSource()
	})
	v.sourceSel.Label = "Connection source"
	v.sourceBtn = ui.NewButton("Configure", "", ui.BtnPrimary, func() { v.useSource() })
	saveProfile := ui.NewButton("Save profile", "", ui.BtnGhost, func() { v.saveProfile() })
	saveProfile.Tooltip = "Save this login as a reusable profile"
	profiles := ui.NewButton("Profiles", "", ui.BtnGhost, func() { v.selectTab("saved", false) })
	v.profilesB = profiles
	profiles.Tooltip = "Browse saved profiles"
	srcRow := ui.HBox(8, v.sourceBtn, saveProfile)
	for _, w := range srcRow.Children {
		w.Base().Grow = 1
	}
	nameBox, name := v.field("profileName", "Profile name (optional)", cfg.ProfileName, false)
	name.OnChange = func(s string) { cfg.ProfileName = s; c.remember() }
	hostBox, host := v.field("host", "Server", cfg.Host, false)
	host.Placeholder = "Host or IP"
	host.OnChange = func(s string) { cfg.Host = s; c.remember() }
	portBox, port := v.field("port", "Port", strconv.Itoa(cfg.Port), false)
	port.Clear = false
	port.OnChange = func(s string) {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n >= 1 && n <= 65535 {
			cfg.Port = n
			c.remember()
		}
	}
	portBox.FixedW = 88
	hostBox.Grow = 1
	hostRow := ui.HBox(10, hostBox, portBox)
	hostRow.Align = ui.AlignStart
	userBox, user := v.field("username", "Username", cfg.Username, false)
	user.OnChange = func(s string) { cfg.Username = s; c.remember() }
	var authBox *ui.Box
	if c.k == "ssh" {
		v.authSel = ui.NewSelect([]ui.Option{{Value: "password", Text: "Password"}, {Value: "key", Text: "SSH private key"}}, cfg.AuthMode, func(s string) {
			cfg.AuthMode = s
			c.remember()
			v.syncFields()
		})
		authBox = ui.Field("Authentication", v.authSel, "")
	} else {
		v.securitySel = ui.NewSelect([]ui.Option{{Value: "explicit", Text: "Explicit FTPS (TLS)"}, {Value: "implicit", Text: "Implicit FTPS (TLS)"}, {Value: "plain", Text: "Plain FTP (unencrypted)"}}, cfg.Security, func(s string) {
			cfg.Security = s
			c.remember()
		})
		authBox = ui.Field("Security", v.securitySel, "")
	}
	pw := ui.NewTextField("", func(s string) {
		if c.k == "ssh" && cfg.AuthMode == "key" {
			cfg.passphrase = s
		} else {
			cfg.password = s
		}
	})
	pw.Password = true
	v.fields["password"] = pw
	pwBox := ui.Field("Password", pw, "")
	v.pwLabel = pwBox.Children[0].(*ui.Label)
	kind := ""
	if c.k == "ftp" {
		kind = "password"
	}
	v.credSel = ui.NewSelect(nil, cfg.CredentialID, func(s string) {
		// Choosing a saved credential clears typed secrets and takes its
		// username and sign-in (the [data-rb-credential] change handler).
		cfg.CredentialID = s
		cfg.password, cfg.privateKey, cfg.passphrase = "", "", ""
		if cr := c.credential(s); cr != nil {
			if strings.TrimSpace(cfg.Username) == "" {
				cfg.Username = cr.Username
			}
			if c.k == "ssh" {
				cfg.AuthMode = map[bool]string{true: "key", false: "password"}[cr.Kind == "ssh-key"]
			}
		}
		c.remember()
		for _, x := range c.views {
			x.clearSecretFields()
			if f := x.fields["username"]; f != nil {
				f.SetValue(cfg.Username)
			}
			if x.authSel != nil {
				x.authSel.Value = cfg.AuthMode
			}
		}
		c.refreshView()
	})
	v.credSel.Label = "Saved credential"
	_ = kind
	credBox := ui.Field("Saved credential", v.credSel, "")
	items := []ui.Widget{
		ui.Field("Connection source", v.sourceSel, ""), srcRow, profiles,
		nameBox, hostRow, userBox, authBox, pwBox, credBox,
	}
	if c.credentials() != nil {
		small := func(text string, fn func()) *ui.Button {
			b := ui.NewButton(text, "", ui.BtnGhost, fn)
			b.Small = true
			return b
		}
		credRow := ui.HBox(6,
			small("Save / update credential", func() { c.saveCredential() }),
			small("Approve destination", func() { c.approveCredential() }),
			small("Password manager", func() {
				if svc := c.credentials(); svc != nil {
					svc.Show(c.page.x)
				}
			}))
		credRow.Wrap = true
		items = append(items, credRow)
	}
	if c.k == "ssh" {
		v.compatSel = ui.NewSelect([]ui.Option{{Value: "auto", Text: "Automatic (recommended)"}, {Value: "strict", Text: "Modern only (strict)"}}, cfg.SSHCompatibility, func(s string) {
			cfg.SSHCompatibility = s
			c.remember()
		})
		v.compatSel.Tooltip = "Matches the terminal SSH profile. Automatic prefers modern methods and uses older ones only when the device offers nothing newer. Modern only never uses older methods."
		v.keyArea = ui.NewTextArea("Paste an OpenSSH or PEM private key", func(s string) { cfg.privateKey = s })
		v.keyArea.Mono = true
		v.keyArea.FixedH = 96
		keyBox := ui.Field("SSH private key", v.keyArea, "")
		chooseKey := ui.NewButton("Choose key file", "", ui.BtnGhost, func() {
			OpenFile(c.page.shell, "Choose SSH private key", []FileFilter{{"All files (*.*)", "*.*"}}, func(path string) {
				if path == "" {
					return
				}
				cfg.KeyPath = path
				v.fields["keyPath"].SetValue(path)
				c.remember()
			})
		})
		chooseRow := ui.HBox(6, chooseKey)
		v.keyBoxes = []ui.Widget{keyBox, chooseRow}
		var keyPath *ui.TextField
		v.keyPathF, keyPath = v.field("keyPath", "SSH private key path", cfg.KeyPath, false)
		keyPath.Placeholder = "C:\\Users\\...\\id_ed25519"
		keyPath.OnChange = func(s string) { cfg.KeyPath = s; c.remember() }
		items = append(items, ui.Field("SSH compatibility", v.compatSel, ""), keyBox, chooseRow, v.keyPathF)
	}
	fpLabel := "FTPS certificate pin (optional)"
	if c.k == "ssh" {
		fpLabel = "Verified host fingerprint (SHA-256)"
	}
	fpBox, fp := v.field("fingerprint", fpLabel, cfg.Fingerprint, false)
	fp.Mono = true
	fp.Placeholder = "SHA256:..."
	fp.OnChange = func(s string) { cfg.Fingerprint = s; c.remember() }
	inspectText := "Inspect certificate"
	if c.k == "ssh" {
		inspectText = "Inspect host key"
	}
	inspect := ui.NewButton(inspectText, "", ui.BtnGhost, func() { c.inspect() })
	v.connectBtn = ui.NewButton("Connect / Browse", "", ui.BtnPrimary, func() { c.connect() })
	btns := ui.HBox(8, inspect, v.connectBtn)
	for _, w := range btns.Children {
		w.Base().Grow = 1
	}
	help := "FTPS verifies TLS certificates. Use an optional pin for additional verification."
	if c.k == "ssh" {
		help = "Verify a new server fingerprint using a trusted source. Profiles use linked protected credentials when configured."
	}
	items = append(items, fpBox, btns, para(help, 11, ui.ToneMuted))
	v.feedTxt = para("", 11, ui.ToneText)
	v.feedback = styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		col := t.Accent
		switch v.c.noteKind {
		case "error":
			col = t.Bad
		case "success":
			col = t.Good
		}
		return ui.Style{Background: ui.Mix(col, 0.1, t.Panel), Border: ui.Mix(col, 0.4, t.Panel), BorderW: 1, Radius: 6, Padding: ui.Sym(7, 9)}
	}, v.feedTxt)
	v.feedTxt.Grow = 1
	items = append(items, v.feedback)
	v.connBox = ui.VBox(12, items...)
	v.connBox.Align = ui.AlignStretch
	v.syncFields()
	v.syncSource()
}

// clearSecretFields empties the typed password, passphrase and key.
func (v *rbView) clearSecretFields() {
	if f := v.fields["password"]; f != nil {
		f.SetValue("")
	}
	if v.keyArea != nil {
		v.keyArea.SetValue("")
	}
}

// syncFields shows the fields that apply (key or password authentication).
func (v *rbView) syncFields() {
	c := v.c
	key := c.k == "ssh" && c.cfg.AuthMode == "key"
	if v.pwLabel != nil {
		v.pwLabel.Text = "Password"
		if key {
			v.pwLabel.Text = "Key passphrase"
		}
	}
	if pw := v.fields["password"]; pw != nil {
		if key {
			pw.SetValue(c.cfg.passphrase)
		} else {
			pw.SetValue(c.cfg.password)
		}
	}
	for _, w := range v.keyBoxes {
		w.Base().Hidden = !key
	}
	if f := v.fields["keyPath"]; f != nil {
		f.ReadOnly = !key
	}
	if v.connectBtn != nil {
		v.connectBtn.Disabled = c.connecting
		v.connectBtn.Text = "Connect / Browse"
		if c.connecting {
			v.connectBtn.Text = "Connecting..."
		}
	}
}

func (v *rbView) syncCredentials() {
	opts := []ui.Option{{Value: "", Text: "Do not use a saved credential"}}
	for _, cr := range v.c.creds {
		if v.c.k == "ftp" && cr.Kind != "password" {
			continue
		}
		t := "Password"
		if cr.Kind == "ssh-key" {
			t = "SSH key"
		}
		user := cr.Username
		if user == "" {
			user = "No username"
		}
		opts = append(opts, ui.Option{Value: cr.ID, Text: cr.Name + " · " + user + " · " + t})
	}
	v.credSel.Options = opts
	if v.c.credential(v.c.cfg.CredentialID) == nil {
		v.credSel.Value = ""
	} else {
		v.credSel.Value = v.c.cfg.CredentialID
	}
}

// libraryRows is libraryRows(k, kind).
func (v *rbView) libraryRows(kind string) []map[string]any {
	st := v.c.page.store
	var rows []map[string]any
	if st == nil {
		return rows
	}
	get := func(key string) []map[string]any {
		var r []map[string]any
		st.Get(key, &r)
		return r
	}
	if v.c.k == "ftp" {
		if kind == "saved" {
			return get("ftpProfiles")
		}
		return get("ftpRecent")
	}
	ssh := func(r []map[string]any) []map[string]any {
		out := []map[string]any{}
		for _, x := range r {
			if x["type"] == "ssh" && fmt.Sprint(x["host"]) != "" && x["host"] != nil {
				out = append(out, x)
			}
		}
		return out
	}
	if kind == "saved" {
		return ssh(get("terminalProfiles"))
	}
	all := append(ssh(get("terminalRecent")), ssh(get("sftpRecent"))...)
	seen := map[string]bool{}
	for _, x := range all {
		k := fmt.Sprint(x["host"], "|", x["port"], "|", x["username"])
		if seen[k] {
			continue
		}
		seen[k] = true
		rows = append(rows, x)
	}
	num := func(x any) float64 { f, _ := x.(float64); return f }
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && num(rows[j]["lastUsed"]) > num(rows[j-1]["lastUsed"]); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
	return rows
}

func str(x any) string {
	if x == nil {
		return ""
	}
	if f, ok := x.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(x)
}

func (v *rbView) renderLibrary() {
	kind := v.layoutPrefs().Tab
	if kind != "recent" {
		kind = "saved"
	}
	filter := strings.ToLower(strings.TrimSpace(v.libFilter))
	var items []ui.Widget
	for _, row := range v.libraryRows(kind) {
		row := row
		text := strings.ToLower(strings.Join([]string{str(row["name"]), str(row["host"]), str(row["username"]), str(row["security"])}, " "))
		if filter != "" && !strings.Contains(text, filter) {
			continue
		}
		name := str(row["name"])
		if name == "" {
			name = str(row["host"])
		}
		sub := str(row["username"]) + "@" + str(row["host"]) + ":" + str(row["port"])
		if v.c.k == "ftp" {
			sec := str(row["security"])
			if sec == "" {
				sec = "FTPS"
			}
			sub += " · " + sec
		}
		if str(row["credentialId"]) != "" {
			sub += " · Protected login"
		}
		icon := "folder"
		if v.c.k == "ssh" {
			icon = "terminal"
		}
		card := cardButton([]ui.Widget{ui.HBox(8, iconGlyph(icon, 14, func(x *ui.Ctx) ui.Color { return x.Theme.Muted }),
			ui.VBox(2, bold(name, 12), para(sub, 10, ui.ToneMuted)))}, func() { v.useLibrary(row, false) }, nil)
		card.flat = true
		entry := &libEntry{cardBox: card, onDouble: func() { v.useLibrary(row, true) }}
		entry.Grow = 1
		entry.Tooltip = "Double-click or press Enter to connect"
		remove := ui.NewIconButton("close", "Remove session", func() { v.removeLibrary(kind, str(row["id"])) })
		remove.Tooltip = "Remove from " + kind
		items = append(items, ui.HBox(4, entry, remove))
	}
	if len(items) == 0 {
		msg := "Connections you use appear here."
		switch {
		case filter != "":
			msg = "No matching sessions."
		case kind == "saved":
			msg = "No saved sessions yet."
		}
		items = append(items, para(msg, 11, ui.ToneMuted))
	}
	newBtn := ui.NewButton("New", "plus", ui.BtnGhost, func() {
		v.c.cfg = defaultRBConfig(v.c.k)
		v.c.profileID = ""
		v.rebuildConnection()
		v.selectTab("settings", false)
	})
	newBtn.Small = true
	saveBtn := ui.NewButton("Save current", "bookmark", ui.BtnGhost, func() { v.saveProfile() })
	saveBtn.Small = true
	foot := ui.HBox(6, newBtn, saveBtn)
	if kind == "recent" {
		clear := ui.NewButton("Clear recent", "", ui.BtnGhost, func() { v.clearRecent() })
		clear.Small = true
		foot.Children = append(foot.Children, clear)
	}
	foot.Wrap = true
	items = append(items, foot, para("Double-click to connect. Right-click a session for more actions.", 11, ui.ToneMuted))
	v.libList.Children = items
}

// useLibrary loads a saved or recent connection into the settings.
func (v *rbView) useLibrary(row map[string]any, connect bool) {
	c := v.c
	cfg := defaultRBConfig(c.k)
	cfg.Host, cfg.Username, cfg.Fingerprint = str(row["host"]), str(row["username"]), str(row["fingerprint"])
	if n, err := strconv.Atoi(str(row["port"])); err == nil {
		cfg.Port = n
	}
	cfg.CredentialID = str(row["credentialId"])
	cfg.ProfileName = str(row["name"])
	if c.k == "ssh" {
		if str(row["authMethod"]) == "key" {
			cfg.AuthMode = "key"
		}
		cfg.KeyPath = str(row["keyPath"])
		if str(row["sshCompatibility"]) == "strict" {
			cfg.SSHCompatibility = "strict"
		}
		if b, ok := row["sshAutoContinueNotices"].(bool); ok {
			cfg.AutoContinue = &b
		}
	} else if s := str(row["security"]); s != "" {
		cfg.Security = s
	}
	cfg.LocalPath, cfg.RemotePath, cfg.Split = c.cfg.LocalPath, c.cfg.RemotePath, c.cfg.Split
	c.cfg = cfg
	c.profileID = str(row["id"])
	c.remember()
	v.rebuildConnection()
	if connect {
		c.connect()
	} else {
		v.selectTab("settings", false)
	}
}

func (v *rbView) removeLibrary(kind, id string) {
	st := v.c.page.store
	if st == nil {
		return
	}
	keys := map[string]string{"saved": "terminalProfiles", "recent": "sftpRecent"}
	if v.c.k == "ftp" {
		keys = map[string]string{"saved": "ftpProfiles", "recent": "ftpRecent"}
	}
	remove := func(key string) {
		var rows []map[string]any
		if !st.Get(key, &rows) {
			return
		}
		out := rows[:0]
		for _, r := range rows {
			if str(r["id"]) != id {
				out = append(out, r)
			}
		}
		st.Set(key, out)
	}
	remove(keys[kind])
	if kind == "recent" && v.c.k == "ssh" {
		remove("terminalRecent")
	}
	v.renderLibrary()
}

func (v *rbView) clearRecent() {
	st := v.c.page.store
	if st == nil {
		return
	}
	if v.c.k == "ftp" {
		st.Set("ftpRecent", []any{})
	} else {
		st.Set("sftpRecent", []any{})
	}
	v.renderLibrary()
}

// saveProfile saves the current login: SFTP as a terminal SSH profile
// (terminalProfiles), FTP as an FTP profile (ftpProfiles). No secrets.
func (v *rbView) saveProfile() {
	c := v.c
	st := c.page.store
	if st == nil {
		return
	}
	if strings.TrimSpace(c.cfg.Host) == "" || strings.TrimSpace(c.cfg.Username) == "" {
		c.setNote("Enter the server host and username before saving a profile.", "error")
		return
	}
	key := "terminalProfiles"
	if c.k == "ftp" {
		key = "ftpProfiles"
	}
	var rows []map[string]any
	st.Get(key, &rows)
	name := strings.TrimSpace(c.cfg.ProfileName)
	if name == "" {
		name = c.cfg.Host
	}
	id := c.profileID
	found := false
	for _, r := range rows {
		if str(r["id"]) == id && id != "" {
			found = true
		}
	}
	if !found {
		id = map[bool]string{true: "ssh-", false: "ftp-"}[c.k == "ssh"] + strconv.FormatInt(int64(len(rows))+1, 36) + "-" + strconv.FormatInt(nowMillis(), 36)
	}
	item := map[string]any{"id": id, "name": name, "host": c.cfg.Host, "port": c.cfg.Port, "username": c.cfg.Username, "fingerprint": c.cfg.Fingerprint, "credentialId": c.cfg.CredentialID}
	if c.k == "ssh" {
		item["type"] = "ssh"
		item["authMethod"] = map[bool]string{true: "key", false: "password"}[c.cfg.AuthMode == "key"]
		item["keyPath"] = c.cfg.KeyPath
		item["sshCompatibility"] = c.cfg.SSHCompatibility
		item["sshAutoContinueNotices"] = c.cfg.AutoContinue != nil && *c.cfg.AutoContinue
		item["timeoutMs"] = 10000
	} else {
		item["security"] = c.cfg.Security
	}
	out := []map[string]any{}
	replaced := false
	for _, r := range rows {
		if str(r["id"]) == id {
			// Keep the fields this page does not edit (the Terminal's own).
			for k, x := range r {
				if _, ok := item[k]; !ok {
					item[k] = x
				}
			}
			out = append(out, item)
			replaced = true
		} else {
			out = append(out, r)
		}
	}
	if !replaced {
		out = append(out, item)
	}
	st.Set(key, out)
	c.profileID = id
	c.page.shell.Toast("Profile saved: "+name, "success")
	v.renderLibrary()
}

func (v *rbView) rebuildConnection() {
	v.fields = map[string]*ui.TextField{}
	v.keyBoxes = nil
	v.buildConnection()
	v.syncCredentials()
	v.renderSidebar()
	v.c.page.layout()
}

// syncSource lists the connection sources (connectionPicker).
func (v *rbView) syncSource() {
	c := v.c
	opts := []ui.Option{{Value: "manual", Text: map[bool]string{true: "Manual SSH connection", false: "Manual FTP / FTPS connection"}[c.k == "ssh"]}}
	for _, s := range c.sessions {
		label := s.Label
		if label == "" {
			label = s.Host
		}
		opts = append(opts, ui.Option{Value: "session:" + s.ID, Text: fmt.Sprintf("Active: %s (%s@%s:%d)", label, s.Username, s.Host, s.Port)})
	}
	for _, kind := range []string{"saved", "recent"} {
		for _, r := range v.libraryRows(kind) {
			name := str(r["name"])
			if name == "" {
				name = str(r["host"])
			}
			prefix := "Saved: "
			if kind == "recent" {
				prefix = "Recent: "
			}
			opts = append(opts, ui.Option{Value: kind + ":" + str(r["id"]), Text: prefix + name + " (" + str(r["username"]) + "@" + str(r["host"]) + ":" + str(r["port"]) + ")"})
		}
	}
	v.sourceSel.Options = opts
	cur := c.source
	if c.sessionID != "" {
		cur = "session:" + c.sessionID
	}
	v.sourceSel.Value = cur
	v.sourceBtn.Text = "Use connection"
	if cur == "manual" {
		v.sourceBtn.Text = "Configure"
	}
	v.sourceBtn.Disabled = c.connecting
}

// useSource is selectSource: Configure focuses the settings; a session
// borrows the terminal's SFTP channel; a saved or recent entry loads it.
func (v *rbView) useSource() {
	c := v.c
	src := v.sourceSel.Value
	switch {
	case src == "manual":
		if f := v.fields["host"]; f != nil && c.page.x != nil {
			c.page.x.Focus(f)
		}
	case strings.HasPrefix(src, "session:"):
		id := strings.TrimPrefix(src, "session:")
		c.invalidate(true)
		c.sessionID = id
		c.connected = true
		for _, s := range c.sessions {
			if s.ID == id {
				c.cfg.Host, c.cfg.Port, c.cfg.Username = s.Host, s.Port, s.Username
			}
		}
		c.log("Using the SSH terminal session for file browsing", "info")
		c.load("remote", c.remote.path, false)
	default:
		parts := strings.SplitN(src, ":", 2)
		for _, r := range v.libraryRows(parts[0]) {
			if str(r["id"]) == parts[1] {
				v.useLibrary(r, false)
			}
		}
	}
}

// ---- Explorer ----

func (v *rbView) buildExplorer() {
	c := v.c
	title := "FTP / FTPS connection"
	if c.k == "ssh" {
		title = "SFTP connection"
	}
	v.statusTxt = ui.Text("Not connected", 11, ui.WeightSemibold, ui.ToneMuted)
	v.status = styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		if v.c.connected {
			return ui.Style{Background: ui.Mix(t.Good, 0.12, t.Panel), Border: ui.Mix(t.Good, 0.4, t.Panel), BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
		}
		return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
	}, v.statusTxt)
	v.statusTxt.ColorFn = func(x *ui.Ctx) ui.Color {
		if v.c.connected {
			return x.Theme.Good
		}
		return x.Theme.Muted
	}
	v.endpoint = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	copyEP := ui.NewButton("Copy server address", "", ui.BtnGhost, func() { v.copyEndpoint() })
	copyEP.Small = true
	head := ui.HBox(10, ui.Text(title, 13, ui.WeightBold, ui.ToneText), v.status, ui.Spacer(), v.endpoint, copyEP)
	head.Style.Padding = ui.Insets{Bottom: 8}
	head.Align = ui.AlignCenter
	headPanel := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Insets{Top: 10, Right: 12, Bottom: 2, Left: 12}}
	}, head)
	head.Grow = 1
	btn := func(text, icon string, kind ui.ButtonKind, fn func()) *ui.Button {
		b := ui.NewButton(text, icon, kind, fn)
		b.Small = true
		return b
	}
	v.overwrite = ui.NewCheckbox("Overwrite", c.overwrite, func(on bool) { c.overwrite = on; c.refreshView() })
	divider := ui.Separator(true)
	v.toolbar = ui.HBox(6,
		btn("Upload", "arrowRight", ui.BtnPrimary, func() { v.transfer("upload") }),
		btn("Download", "arrowLeft", ui.BtnGhost, func() { v.transfer("download") }),
		divider,
		btn("New folder", "plus", ui.BtnGhost, func() { v.mkdirDialog() }),
		btn("Rename / move", "edit", ui.BtnGhost, func() { v.renameDialog() }),
		btn("Delete", "trash", ui.BtnGhost, func() { v.deleteDialog() }),
		v.editorBtn(btn("Edit", "edit", ui.BtnGhost, func() {
			items := c.pane(c.active).chosen()
			if len(items) == 1 && items[0].Directory {
				c.load(c.active, items[0].Path, false)
				return
			}
			c.edit(v, c.active, false)
		})),
		v.editorBtn(btn("Text Editor", "fileEdit", ui.BtnGhost, func() { c.page.shell.Show("editor") })),
		btn("Preview", "file", ui.BtnGhost, func() { c.preview() }),
		btn("Copy path", "copy", ui.BtnGhost, func() { v.copyPaths() }),
		btn("Copy location", "", ui.BtnGhost, func() { v.copyLocation() }),
		btn("Copy", "", ui.BtnGhost, func() { v.copyFiles() }),
		btn("Paste", "", ui.BtnGhost, func() { c.paste() }),
		v.editorBtn(btn("+ File", "", ui.BtnGhost, func() { c.edit(v, c.active, true) })),
		btn("Upload files", "", ui.BtnGhost, func() { v.uploadOS() }),
		v.overwrite,
	)
	v.toolbar.Wrap = true
	v.toolbar.Align = ui.AlignCenter
	v.toolbar.Style.Padding = ui.Sym(0, 0)
	v.session = v.buildSessionTools()
	v.panes = newRBPanes(v)
	v.panes.Grow = 1
	inner := ui.VBox(6, v.toolbar, v.session, v.panes)
	v.inner = inner
	inner.Align = ui.AlignStretch
	inner.Grow = 1
	body := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(8, 8)}
	}, inner)
	body.Align = ui.AlignStretch
	body.Grow = 1
	v.explorer = ui.VBox(6, headPanel, body)
	v.explorer.Align = ui.AlignStretch
	v.explorer.Grow = 1
}

// editorBtn hides a Text Editor button where no editor registered
// OpenInEditor (nothing visible that does nothing).
func (v *rbView) editorBtn(b *ui.Button) *ui.Button {
	b.Hidden = OpenInEditor == nil
	if b.Text == "Text Editor" {
		b.Tooltip = "Open the Text Editor in Tools"
	}
	return b
}

func (v *rbView) buildSessionTools() *ui.Box {
	c := v.c
	mk := func(action, label, icon string, kind ui.ButtonKind, fn func()) *ui.Button {
		b := ui.NewButton(label, icon, kind, fn)
		b.Small = true
		v.sessBtns[action] = b
		return b
	}
	items := []ui.Widget{ui.Text("Active session", 10, ui.WeightSemibold, ui.ToneMuted),
		mk("disconnect", "Disconnect", "stop", ui.BtnDanger, func() { c.disconnect() }),
		mk("reconnect", "Reconnect", "refresh", ui.BtnGhost, func() { c.reconnect() }),
	}
	items = append(items,
		mk("refreshSession", "Refresh files", "folder", ui.BtnGhost, func() {
			c.load("local", c.local.path, true)
			if c.connected {
				c.load("remote", c.remote.path, true)
			}
		}),
		mk("connectionSettings", "Connection settings", "settings", ui.BtnGhost, func() { v.selectTab("settings", true) }),
	)
	v.sessBtns["disconnect"].Tooltip = "Close the active file connection."
	v.sessBtns["reconnect"].Tooltip = "Close and reconnect to the server using these connection settings."
	v.sessBtns["refreshSession"].Tooltip = "Refresh both file panes."
	v.sessBtns["connectionSettings"].Tooltip = "Show or hide connection settings in the sidebar."
	v.position = ui.NewSelect([]ui.Option{{Value: "top", Text: "Top"}, {Value: "bottom", Text: "Bottom"}}, v.sessionPosition(), func(s string) {
		if st := c.page.store; st != nil {
			st.Set("terminalActiveActionsPosition", s)
		}
		c.page.layout()
	})
	v.position.Small = true
	v.position.Label = "Active session button position"
	v.position.FixedW = 130
	items = append(items, ui.Spacer(), ui.Text("Position", 10, ui.WeightNormal, ui.ToneMuted), v.position)
	bar := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 6, Padding: ui.Sym(4, 6)}
	}, items...)
	bar.Align = ui.AlignCenter
	bar.Wrap = true
	return bar
}

func (v *rbView) sessionPosition() string {
	if st := v.c.page.store; st != nil && st.String("terminalActiveActionsPosition", "top") == "bottom" {
		return "bottom"
	}
	return "top"
}

func (v *rbView) buildActivity() {
	stop := ui.NewButton("Stop pending", "", ui.BtnGhost, func() {
		v.c.cancel = true
		v.c.log("Stopping pending work after the active file.", "info")
	})
	stop.Small = true
	clear := ui.NewButton("Clear", "", ui.BtnGhost, func() {
		v.c.activity = nil
		v.update()
	})
	clear.Small = true
	head := ui.HBox(6, ui.Text("Transfer queue and activity", 12, ui.WeightBold, ui.ToneText), ui.Spacer(), stop, clear)
	head.Align = ui.AlignCenter
	v.queue = para("Ready", 11, ui.ToneMuted)
	v.actList = ui.VBox(0)
	v.actScroll = ui.NewScroll(v.actList)
	v.actScroll.Grow = 1
	v.activity = styled(ui.AxisColumn, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(10, 12)}
	}, head, v.queue, v.actScroll)
	v.activity.Align = ui.AlignStretch
}

// update refreshes everything that follows the client's state.
func (v *rbView) update() {
	c := v.c
	switch {
	case c.connecting:
		v.statusTxt.Text = "Connecting..."
	case c.connected && c.sessionID != "":
		v.statusTxt.Text = "Using SSH terminal"
	case c.connected:
		v.statusTxt.Text = "Connected"
	default:
		v.statusTxt.Text = "Not connected"
	}
	v.endpoint.Text = ""
	if c.connected {
		v.endpoint.Text = fmt.Sprintf("%s@%s:%d · %s", c.cfg.Username, c.cfg.Host, c.cfg.Port, map[bool]string{true: "SSH connection", false: "FTP connection"}[c.k == "ssh"])
	}
	borrowed := c.sessionID != ""
	d := v.sessBtns
	d["disconnect"].Disabled = !c.connected && !c.connecting
	d["disconnect"].Text = map[bool]string{true: "Disconnect browser", false: "Disconnect"}[borrowed]
	d["reconnect"].Disabled = c.connecting || c.busy || (!c.connected && c.cfg.Host == "")
	d["reconnect"].Text = map[bool]string{true: "Refresh connection", false: "Reconnect"}[borrowed]
	d["refreshSession"].Disabled = !c.connected || c.connecting || c.busy
	l := v.layoutPrefs()
	d["connectionSettings"].Selected = !l.Collapsed && l.Tab == "settings"
	v.feedTxt.Text = c.note
	v.feedback.Hidden = c.note == ""
	v.syncFields()
	if v.sourceSel != nil {
		v.syncSource()
	}
	v.queue.Text = "Ready"
	if c.busy {
		v.queue.Text = "Transfer in progress. Stop pending will finish the active file first."
	}
	var rows []ui.Widget
	for _, a := range c.activity {
		a := a
		t := ui.Text(a.time+" "+a.text, 12, ui.WeightNormal, ui.ToneText)
		t.Mono, t.Wrap = true, true
		t.ColorFn = func(x *ui.Ctx) ui.Color {
			switch a.kind {
			case "success":
				return x.Theme.Good
			case "error":
				return x.Theme.Bad
			}
			return x.Theme.Text
		}
		row := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
			return ui.Style{Padding: ui.Sym(4, 3), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
		}, t)
		t.Grow = 1
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		rows = append(rows, para("No file operations yet.", 11, ui.ToneMuted))
	}
	v.actList.Children = rows
	v.overwrite.Checked = c.overwrite
	v.panes.update()
	v.renderSidebar()
	if v.onUpdate != nil {
		v.onUpdate()
	}
}

// Layout places the rail, the sidebar (either side), the divider and the
// main column; the activity keeps its saved height.
func (v *rbView) Measure(_ *ui.Ctx, avail ui.Size) ui.Size {
	return ui.Size{W: avail.W, H: math.Max(380, avail.H)}
}

func (v *rbView) Layout(x *ui.Ctx, r ui.Rect) {
	v.Bounds = r
	l := v.layoutPrefs()
	const gap = 6
	railW := 50.0
	side := float64(l.Width)
	v.sidebar.Hidden, v.sideDiv.Hidden = l.Collapsed, l.Collapsed
	if l.Collapsed {
		side = 0
	}
	mainW := r.W - railW - gap
	if !l.Collapsed {
		mainW -= side + gap
	}
	mainW = math.Max(200, mainW)
	xs := r.X
	place := func(w ui.Widget, width float64) {
		w.Layout(x, ui.Rect{X: xs, Y: r.Y, W: width, H: r.H})
		xs += width + gap
	}
	if l.Side == "right" {
		place(v.main, mainW)
		if !l.Collapsed {
			v.sideDiv.Layout(x, ui.Rect{X: xs - gap, Y: r.Y, W: gap, H: r.H})
			place(v.sidebar, side)
		}
		place(v.rail, railW)
	} else {
		place(v.rail, railW)
		if !l.Collapsed {
			place(v.sidebar, side)
			v.sideDiv.Layout(x, ui.Rect{X: xs - gap, Y: r.Y, W: gap, H: r.H})
		}
		place(v.main, mainW)
	}
	// Activity height (preferences().activityHeight, else 180 px).
	h := float64(l.ActivityHeight)
	if h == 0 {
		h = 180
	}
	h = math.Max(120, math.Min(h, v.main.Bounds.H-280))
	v.activity.FixedH = h
	// The session tools sit above or below the panes (positionSessionTools).
	if v.sessionPosition() == "bottom" {
		v.inner.Children = []ui.Widget{v.toolbar, v.panes, v.session}
	} else {
		v.inner.Children = []ui.Widget{v.toolbar, v.session, v.panes}
	}
	v.position.Value = v.sessionPosition()
	v.main.Layout(x, v.main.Bounds)
}

func (v *rbView) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &v.Node) }
func (v *rbView) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- Toolbar actions ----

func (v *rbView) copyEndpoint() {
	c := v.c
	if c.cfg.Host == "" {
		return
	}
	text := fmt.Sprintf("%s:%d", c.cfg.Host, c.cfg.Port)
	if c.cfg.Username != "" {
		text = c.cfg.Username + "@" + text
	}
	v.copyText(text, "Server address copied")
}

func (v *rbView) copyText(text, toast string) {
	if v.c.page.x != nil && v.c.page.x.Host != nil {
		v.c.page.x.Host.SetClipboardText(text)
		v.c.page.shell.Toast(toast, "success")
	}
}

func (v *rbView) copyPaths() {
	items := v.c.pane(v.c.active).chosen()
	if len(items) == 0 {
		v.c.page.shell.Toast("Select files or folders first.", "info")
		return
	}
	var paths []string
	for _, e := range items {
		paths = append(paths, e.Path)
	}
	v.copyText(strings.Join(paths, "\n"), "Path copied")
}

func (v *rbView) copyLocation() {
	p := v.c.pane(v.c.active)
	if p.path == "" {
		return
	}
	text := p.path
	if p.side == "remote" && v.c.cfg.Host != "" {
		scheme := "ftp://"
		if v.c.k == "ssh" {
			scheme = "sftp://"
		}
		user := ""
		if v.c.cfg.Username != "" {
			user = v.c.cfg.Username + "@"
		}
		path := p.path
		if !strings.HasPrefix(path, "/") {
			path = "/" + strings.TrimPrefix(path, "./")
		}
		text = fmt.Sprintf("%s%s%s:%d%s", scheme, user, v.c.cfg.Host, v.c.cfg.Port, path)
	}
	v.copyText(text, "Location copied")
}

func (v *rbView) copyFiles() {
	items := v.c.pane(v.c.active).chosen()
	if len(items) == 0 {
		v.c.page.shell.Toast("Select files or folders first.", "info")
		return
	}
	v.c.clip = &rbClip{side: v.c.active, epoch: v.c.epoch, items: items}
	v.c.page.shell.Toast(fmt.Sprintf("%d item(s) copied", len(items)), "success")
}

// uploadOS picks files on this computer and uploads them (Upload files).
func (v *rbView) uploadOS() {
	c := v.c
	if !c.connected {
		c.page.shell.Toast("Connect before uploading files.", "info")
		return
	}
	OpenFile(c.page.shell, "Upload files", []FileFilter{{"All files (*.*)", "*.*"}}, func(path string) {
		if path == "" {
			return
		}
		name := path[strings.LastIndexAny(path, "\\/")+1:]
		c.confirmTransfer("upload", []rbEntry{{Name: name, Path: path}})
	})
}

func (v *rbView) transfer(action string) {
	c := v.c
	src := "local"
	if action == "download" {
		src = "remote"
	}
	items := c.pane(src).chosen()
	if len(items) == 0 {
		what := "computer"
		if src == "remote" {
			what = "remote"
		}
		c.page.shell.Toast("Select one or more "+what+" files.", "info")
		return
	}
	if !c.connected {
		c.page.shell.Toast("Connect before transferring files.", "info")
		return
	}
	c.confirmTransfer(action, items)
}

// confirmTransfer is dialog(k, 'upload'|'download').
func (c *rbClient) confirmTransfer(action string, items []rbEntry) {
	text := "Upload"
	dest := c.remote.path
	if action == "download" {
		text, dest = "Download", c.local.path
	}
	body := ui.VBox(8,
		para(fmt.Sprintf("Copy %d item(s), including selected folders and their contents?", len(items)), 12, ui.ToneText),
		para("Target folder: "+dest, 11, ui.ToneMuted))
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	ok := ui.NewButton(text, "", ui.BtnPrimary, func() {
		d.Close()
		c.perform(rbOp{action: action, entries: items})
	})
	d = ui.NewDialog(text, body, cancel, ok)
	d.Show(c.page.x)
}

func (v *rbView) nameDialog(title, label, value, okText string, mono bool, done func(string)) {
	f := ui.NewTextField("", nil)
	f.SetValue(value)
	f.Mono = mono
	f.Label = label
	var d *ui.Dialog
	submit := func() {
		d.Close()
		done(strings.TrimSpace(f.Value))
	}
	f.OnEnter = submit
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	ok := ui.NewButton(okText, "", ui.BtnPrimary, submit)
	d = ui.NewDialog(title, ui.Field(label, f, ""), cancel, ok)
	d.Show(v.c.page.x)
	if v.c.page.x != nil {
		v.c.page.x.Focus(f)
	}
}

func (v *rbView) mkdirDialog() {
	c := v.c
	side := c.active
	if side == "remote" && !c.connected {
		c.page.shell.Toast("Connect before creating remote folders.", "info")
		return
	}
	v.nameDialog("Create folder", "New folder name", "", "Create folder", false, func(name string) {
		if !rbSimpleName(name) {
			c.page.shell.Toast("Enter one valid folder name.", "error")
			return
		}
		c.perform(rbOp{action: "mkdir", side: side, name: name})
	})
}

func (v *rbView) renameDialog() {
	c := v.c
	side := c.active
	items := c.pane(side).chosen()
	if len(items) != 1 {
		c.page.shell.Toast("Select one file or folder to rename.", "info")
		return
	}
	v.nameDialog("Rename / move", "New path", items[0].Path, "Rename / move", true, func(name string) {
		if name == "" || name == items[0].Path {
			return
		}
		c.perform(rbOp{action: "rename", side: side, entries: items, name: name})
	})
}

func (v *rbView) deleteDialog() {
	c := v.c
	side := c.active
	items := c.pane(side).chosen()
	if len(items) == 0 {
		c.page.shell.Toast("Select files or folders to delete.", "info")
		return
	}
	var d *ui.Dialog
	var del *ui.Button
	confirm := ui.NewCheckbox("I confirm permanent deletion", false, func(on bool) { del.Disabled = !on })
	body := ui.VBox(10, para(fmt.Sprintf("Delete %d selected item(s)? Remote and local deletion is permanent. Selected folders and their contents will also be deleted.", len(items)), 12, ui.ToneText), confirm)
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	del = ui.NewButton("Delete", "", ui.BtnDanger, func() {
		if !confirm.Checked {
			c.page.shell.Toast("Confirm permanent deletion first.", "error")
			return
		}
		d.Close()
		c.perform(rbOp{action: "delete", side: side, entries: items})
	})
	del.Disabled = true
	d = ui.NewDialog("Delete", body, cancel, del)
	d.Show(c.page.x)
}

// menu is the file list's context menu (menu in remote-browser.js).
func (v *rbView) menu(side string, at ui.Rect) {
	c := v.c
	c.active = side
	items := c.pane(side).chosen()
	none, one := len(items) == 0, len(items) == 1
	unavailable := side == "remote" && !c.connected
	var m []ui.MenuItem
	if side == "local" {
		m = append(m, ui.MenuItem{Text: "Upload", Disabled: none || !c.connected, Action: func() { v.transfer("upload") }})
	} else {
		m = append(m, ui.MenuItem{Text: "Download", Disabled: none || unavailable, Action: func() { v.transfer("download") }})
	}
	m = append(m,
		ui.MenuItem{Text: "Preview", Disabled: !one || items[0].Directory || unavailable, Action: func() { c.preview() }},
		ui.MenuItem{Text: "Copy", Disabled: none || unavailable, Action: func() { v.copyFiles() }},
		ui.MenuItem{Text: "Paste", Disabled: c.clip == nil || unavailable, Action: func() { c.paste() }},
		ui.MenuItem{Text: "Copy path", Disabled: none, Action: func() { v.copyPaths() }},
		ui.MenuItem{Text: "Copy location", Action: func() { v.copyLocation() }},
		ui.MenuItem{Text: "New folder", Disabled: unavailable, Action: func() { v.mkdirDialog() }},
		ui.MenuItem{Text: "Rename / move", Disabled: !one || unavailable, Action: func() { v.renameDialog() }},
		ui.MenuItem{Text: "Delete", Disabled: none || unavailable, Action: func() { v.deleteDialog() }},
		ui.MenuItem{Text: "Refresh", Disabled: unavailable, Action: func() { c.load(side, c.pane(side).path, true) }},
	)
	if c.page.x != nil {
		ui.OpenMenu(c.page.x, at, m, 190)
	}
}

func nowMillis() int64 { return timeNow().UnixMilli() }

// libEntry is a session-library row: a click loads it, a double-click or
// Enter connects.
type libEntry struct {
	*cardBox
	onDouble func()
}

func (e *libEntry) Event(x *ui.Ctx, ev *ui.Event) bool {
	if ev.Kind == ui.MouseDown && ev.Button == ui.ButtonLeft && ev.Clicks >= 2 || ev.Kind == ui.KeyDown && ev.Key == ui.KeyEnter {
		e.onDouble()
		return true
	}
	return e.cardBox.Event(x, ev)
}
