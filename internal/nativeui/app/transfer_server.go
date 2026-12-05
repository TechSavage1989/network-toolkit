package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// The File Transfer servers (web/assets/transfer-server.js): the settings
// sidebar, the server card, the shared files manager and the live server
// activity. Requests are the page's own: /api/transfer/server,
// /api/transfer/files, /api/transfer/open-root and /api/transfer/local.

func init() {
	transferServerBuilder = func(p *transferPage, proto, mode string) ui.Widget {
		if mode == "client" {
			return newTFTPClient(p)
		}
		return newSrvView(p, proto)
	}
}

type srvLog struct {
	Time      string `json:"time"`
	Peer      string `json:"peer"`
	Operation string `json:"operation"`
	File      string `json:"file"`
	Bytes     uint64 `json:"bytes"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
}

type srvStatus struct {
	Running     bool     `json:"running"`
	Bind        string   `json:"bind"`
	Port        int      `json:"port"`
	Address     string   `json:"address"`
	Root        string   `json:"root"`
	Access      string   `json:"access"`
	Active      int      `json:"active"`
	Transfers   []srvLog `json:"transfers"`
	Fingerprint string   `json:"fingerprint"`
	Security    string   `json:"security"`
}

// srvConfig is config[p]; it is saved as transferServerSettings[p] without
// the password, which lives only in memory while the server is stopped.
type srvConfig struct {
	Bind           string
	Port           int
	Root           string
	Access         string
	Overwrite      bool
	Username       string
	AuthorizedKeys string
	Security       string
}

func defaultSrvConfig(p string) srvConfig {
	c := srvConfig{Bind: "127.0.0.1", Access: "readwrite"}
	switch p {
	case "sftp":
		c.Port = 2222
	case "ftp":
		c.Port, c.Security = 2121, "explicit"
	default:
		c.Port = 69
	}
	return c
}

func (c srvConfig) saved(p string) map[string]any {
	m := map[string]any{"bind": c.Bind, "port": c.Port, "root": c.Root, "access": c.Access, "overwrite": c.Overwrite}
	if p == "sftp" {
		m["username"], m["authorizedKeys"] = c.Username, c.AuthorizedKeys
	}
	if p == "ftp" {
		m["username"], m["security"] = c.Username, c.Security
	}
	return m
}

type srvSidebar struct {
	Width          int    `json:"width"`
	Side           string `json:"side"`
	Collapsed      bool   `json:"collapsed"`
	ActivityHeight int    `json:"activityHeight"`
}

type srvView struct {
	ui.Node
	page    *transferPage
	proto   string
	cfg     srvConfig
	status  *srvStatus
	pass    string
	pending bool
	note    string
	kind    string
	local   srvSidebar
	polling bool

	// Shared files (browsers[p] and cache[p]).
	shared   *rbPane
	root     string
	folder   string
	parent   string
	loaded   bool
	history  []string
	index    int
	seq      int
	listErr  string
	dropHint *ui.Label

	rail      *ui.Box
	connectB  *railButton
	sideBody  *ui.Box
	sideHead  *ui.Label
	fields    *ui.Box
	sideDiv   *dragBar
	primary   *ui.Box
	card      *ui.Box
	files     *ui.Box
	actDiv    *dragBar
	logs      *ui.Box
	logList   *ui.Box
	logCount  *ui.Label
	pill      *ui.Box
	pillTxt   *ui.Label
	startB    *ui.Button
	summary   *ui.Box
	rootTxt   *ui.Label
	rootCopy  *ui.Button
	addrTxt   *ui.Label
	accTxt    *ui.Label
	actTxt    *ui.Label
	feedback  *ui.Label
	hints     *ui.Box
	finger    *ui.Box
	helpLine  *ui.Label
	bindSel   *ui.Select
	portF     *ui.TextField
	rootF     *ui.TextField
	accessSel *ui.Select
	overwrite *ui.Checkbox
	userF     *ui.TextField
	passF     *ui.TextField
	keysF     *ui.TextField
	secSel    *ui.Select
	locked    []ui.Widget
	browseB   *ui.Button
	address   *ui.TextField
	crumbs    *ui.Box
	pathTxt   *ui.Label
	filter    *ui.TextField
	list      *fileList
}

var srvTitles = map[string][2]string{
	"sftp": {"SFTP", "Authenticated SFTP server. Remote shell access is disabled."},
	"ftp":  {"FTP", "FTP / explicit FTPS file server with passive data connections."},
	"tftp": {"TFTP", "TFTP configuration backups and firmware distribution."},
}

func newSrvView(p *transferPage, proto string) *srvView {
	v := &srvView{page: p, proto: proto, cfg: defaultSrvConfig(proto), index: -1}
	v.Grow = 1
	v.restore()
	v.shared = newRBPane(&rbClient{}, "server")
	v.buildSidebar()
	v.buildCard()
	v.buildFiles()
	v.buildLogs()
	v.sideDiv = &dragBar{vertical: true, label: "Resize server settings sidebar", tooltip: "Drag to resize settings. Double-click to collapse or expand. Arrow keys resize.", onDrag: func(start, delta float64) {
		s := v.sidebar()
		w := start + delta
		if s.Side == "right" {
			w = start - delta
		}
		max := math.Min(460, math.Max(270, v.Bounds.W-320))
		s.Width = int(math.Round(math.Max(270, math.Min(max, w))))
		v.setSidebar(s)
	}, start: func() float64 { return float64(v.sidebar().Width) }, reset: func() { v.toggleSidebar() }, step: 12}
	v.actDiv = &dragBar{label: "Resize shared files and server activity", tooltip: "Drag up to enlarge server activity. Arrow keys resize. Double-click to reset.", onDrag: func(start, delta float64) {
		lo, hi := v.activityBounds()
		s := v.sidebar()
		s.ActivityHeight = int(math.Round(math.Max(lo, math.Min(hi, start-delta))))
		v.setSidebar(s)
	}, start: func() float64 { return v.logs.Bounds.H }, reset: func() {
		s := v.sidebar()
		s.ActivityHeight = 0
		v.setSidebar(s)
	}, step: 12}
	v.primary = ui.VBox(8, v.card, v.files, v.actDiv, v.logs)
	v.primary.Align = ui.AlignStretch
	sideBox := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8}
	}, v.rail, v.sideBody)
	sideBox.Align = ui.AlignStretch
	v.Children = []ui.Widget{sideBox, v.sideDiv, v.primary}
	v.update()
	v.refresh(true)
	return v
}

func (v *srvView) shell() *Shell { return v.page.shell }

func (v *srvView) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

// restore reads transferServerSettings[p] once (render's _restored).
func (v *srvView) restore() {
	st := v.page.store
	if st == nil {
		return
	}
	var all map[string]map[string]json.RawMessage
	if !st.Get("transferServerSettings", &all) {
		return
	}
	saved := all[v.proto]
	str := func(k string, dst *string) {
		var s string
		if raw, ok := saved[k]; ok && json.Unmarshal(raw, &s) == nil {
			*dst = s
		}
	}
	str("bind", &v.cfg.Bind)
	str("root", &v.cfg.Root)
	str("access", &v.cfg.Access)
	if raw, ok := saved["port"]; ok {
		var n float64
		if json.Unmarshal(raw, &n) == nil {
			v.cfg.Port = int(n)
		}
	}
	if raw, ok := saved["overwrite"]; ok {
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			v.cfg.Overwrite = b
		}
	}
	if v.proto != "tftp" {
		str("username", &v.cfg.Username)
	}
	if v.proto == "sftp" {
		str("authorizedKeys", &v.cfg.AuthorizedKeys)
	}
	if v.proto == "ftp" {
		str("security", &v.cfg.Security)
	}
}

func (v *srvView) save() {
	st := v.page.store
	if st == nil {
		return
	}
	all := map[string]any{}
	var existing map[string]json.RawMessage
	if st.Get("transferServerSettings", &existing) {
		for k, x := range existing {
			all[k] = x
		}
	}
	all[v.proto] = v.cfg.saved(v.proto)
	st.Set("transferServerSettings", all)
}

// sidebar is sidebarState(p).
func (v *srvView) sidebar() srvSidebar {
	s := srvSidebar{Width: 320, Side: "left"}
	var saved srvSidebar
	found := false
	if st := v.page.store; st != nil {
		var all map[string]json.RawMessage
		if st.Get("transferServerSidebar", &all) {
			found = json.Unmarshal(all[v.proto], &saved) == nil && all[v.proto] != nil
		}
	} else {
		saved, found = v.local, v.local.Width != 0
	}
	if !found {
		return s
	}
	if saved.Width != 0 {
		s.Width = int(math.Max(270, math.Min(460, float64(saved.Width))))
	}
	if saved.Side == "right" {
		s.Side = "right"
	}
	s.Collapsed = saved.Collapsed
	if saved.ActivityHeight >= 180 {
		s.ActivityHeight = min(1200, saved.ActivityHeight)
	}
	return s
}

func (v *srvView) setSidebar(s srvSidebar) {
	if st := v.page.store; st != nil {
		all := map[string]any{}
		var existing map[string]json.RawMessage
		if st.Get("transferServerSidebar", &existing) {
			for k, x := range existing {
				all[k] = x
			}
		}
		all[v.proto] = s
		st.Set("transferServerSidebar", all)
	} else {
		v.local = s
	}
	v.applySidebar()
	v.page.layout()
}

func (v *srvView) toggleSidebar() {
	s := v.sidebar()
	s.Collapsed = !s.Collapsed
	v.setSidebar(s)
}

func (v *srvView) applySidebar() {
	s := v.sidebar()
	v.connectB.selected = !s.Collapsed
	v.connectB.Tooltip = map[bool]string{true: "Show server settings", false: "Hide server settings"}[s.Collapsed]
	v.sideBody.Hidden = s.Collapsed
	v.sideDiv.Hidden = s.Collapsed
}

// ---- Sidebar (.transfer-server-config-panel) ----

func (v *srvView) buildSidebar() {
	p := v.proto
	v.connectB = &railButton{icon: "connect", text: "Connect"}
	v.connectB.Focusable, v.connectB.Cursor = true, ui.CursorHand
	v.connectB.Label = "Show or hide server settings"
	v.connectB.onClick = v.toggleSidebar
	swap := ui.NewIconButton("arrowSwap", "Move server settings sidebar to right", func() {
		s := v.sidebar()
		if s.Side == "right" {
			s.Side = "left"
		} else {
			s.Side = "right"
		}
		v.setSidebar(s)
	})
	v.rail = styled(ui.AxisColumn, 2, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(5, 2), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, true, false, false)}
	}, v.connectB, ui.Spacer(), swap)
	v.rail.Align = ui.AlignCenter
	v.rail.FixedW = 50

	v.sideHead = ui.Text(strings.ToUpper(p)+" settings", 13, ui.WeightBold, ui.ToneText)
	head := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 12)}
	}, v.sideHead)

	v.bindSel = ui.NewSelect(nil, v.cfg.Bind, func(s string) { v.cfg.Bind = s; v.changed() })
	v.bindSel.Label = "Listen on adapter"
	v.portF = ui.NewTextField("", func(s string) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			n = 0
		}
		v.cfg.Port = n
		v.changed()
	})
	v.portF.SetValue(strconv.Itoa(v.cfg.Port))
	v.portF.Label = "Listening port"
	v.portF.FixedW = 88
	bindField := ui.Field("Listen on adapter", v.bindSel, "")
	bindField.Grow = 1
	refreshAdapters := smallBtn("Refresh adapters", "refresh", ui.BtnGhost, func() { v.refreshAdapters() })
	bindField.Children = append(bindField.Children, ui.HBox(0, refreshAdapters))
	portField := ui.Field("Listening port", v.portF, "")
	bindRow := ui.HBox(8, bindField, portField)
	bindRow.Align = ui.AlignStart
	hint := para("Choose the LAN IP reachable by your network equipment. Loopback is local-only. All adapters expose the service on all available interfaces.", 11, ui.ToneMuted)

	v.rootF = ui.NewTextField("Absolute local folder path", func(s string) { v.cfg.Root = s; v.changed() })
	v.rootF.SetValue(v.cfg.Root)
	v.rootF.Label = "Server root folder"
	v.browseB = smallBtn("Browse folders", "file", ui.BtnGhost, func() { v.browseRoot(v.cfg.Root) })
	sharedB := smallBtn("Browse shared files", "file", ui.BtnGhost, func() { v.openFiles() })
	rootField := ui.Field("Server root folder", v.rootF, "")
	rootField.Children = append(rootField.Children, ui.HBox(6, v.browseB), ui.HBox(6, sharedB))

	v.accessSel = ui.NewSelect([]ui.Option{
		{Value: "read", Text: "Read only (devices download)"},
		{Value: "write", Text: "Write only (devices upload)"},
		{Value: "readwrite", Text: "Read and write"},
	}, v.cfg.Access, func(s string) { v.cfg.Access = s; v.changed() })
	v.accessSel.Label = "Remote access permissions"
	v.overwrite = ui.NewCheckbox("Allow overwriting files", v.cfg.Overwrite, func(b bool) { v.cfg.Overwrite = b; v.changed() })
	sub := ui.HBox(0, para("Off by default for backup protection.", 11, ui.ToneMuted))
	sub.Style.Padding = ui.Insets{Left: 24}
	overwriteBox := ui.VBox(2, v.overwrite, sub)

	items := []ui.Widget{bindRow, hint, rootField, ui.Field("Remote access permissions", v.accessSel, ""), overwriteBox}
	v.locked = []ui.Widget{v.bindSel, v.portF, v.rootF, v.browseB, v.accessSel, v.overwrite}
	if p == "ftp" {
		v.secSel = ui.NewSelect([]ui.Option{{Value: "explicit", Text: "Explicit FTPS (TLS, recommended)"}, {Value: "plain", Text: "Plain FTP (unencrypted)"}}, v.cfg.Security, func(s string) { v.cfg.Security = s; v.changed() })
		v.secSel.Label = "Security"
		items = append(items, ui.Field("Security", v.secSel, ""))
		v.locked = append(v.locked, v.secSel)
	}
	if p != "tftp" {
		label := "FTP username"
		if p == "sftp" {
			label = "SSH username"
		}
		v.userF = ui.NewTextField("", func(s string) { v.cfg.Username = s; v.changed() })
		v.userF.SetValue(v.cfg.Username)
		v.userF.Label = label
		v.passF = ui.NewTextField("", func(s string) { v.pass = s; v.setNote("", "") })
		v.passF.Password = true
		v.passF.Label = "Session password"
		if p == "sftp" {
			v.passF.Placeholder = "Required unless authorized keys are configured"
		}
		items = append(items, ui.Field(label, v.userF, ""), ui.Field("Session password", v.passF, ""))
		v.locked = append(v.locked, v.userF, v.passF)
	}
	if p == "sftp" {
		v.keysF = ui.NewTextField("Absolute path to authorized_keys file", func(s string) { v.cfg.AuthorizedKeys = s; v.changed() })
		v.keysF.SetValue(v.cfg.AuthorizedKeys)
		v.keysF.Label = "Authorized SSH public keys file (optional)"
		items = append(items, ui.Field("Authorized SSH public keys file (optional)", v.keysF, ""))
		v.locked = append(v.locked, v.keysF)
	}
	v.helpLine = para("", 11, ui.ToneMuted)
	items = append(items, v.helpLine)
	v.fields = ui.VBox(10, items...)
	v.fields.Align = ui.AlignStretch
	v.fields.Style.Padding = ui.Insets{Top: 2, Right: 12, Bottom: 12, Left: 12}
	scroll := ui.NewScroll(v.fields)
	scroll.Grow = 1
	v.sideBody = ui.VBox(0, head, scroll)
	v.sideBody.Align = ui.AlignStretch
	v.sideBody.Grow = 1
	v.fillAdapters()
	if st := v.page.store; v.page.shell.Engine != nil && st != nil {
		app := appstate.Of(v.page.shell.Engine, v.page.shell.Post)
		app.SubscribeSystem(func() { v.fillAdapters(); v.page.layout() })
	}
}

// bindItems is bindItems(p, selected): loopback, all adapters, then each
// IPv4 address of an adapter that is up.
func (v *srvView) bindItems(selected string) []ui.Option {
	seen := map[string]bool{"127.0.0.1": true, "0.0.0.0": true}
	items := []ui.Option{{Value: "127.0.0.1", Text: "This computer only - Loopback (127.0.0.1)"}, {Value: "0.0.0.0", Text: "All network adapters (0.0.0.0)"}}
	for _, a := range v.interfaces() {
		if !a.Up {
			continue
		}
		for _, raw := range a.Addresses {
			ip := strings.SplitN(raw, "/", 2)[0]
			if !srvIPv4.MatchString(ip) || seen[ip] {
				continue
			}
			seen[ip] = true
			items = append(items, ui.Option{Value: ip, Text: adapterName(a) + " | " + ip})
		}
	}
	if selected != "" && !seen[selected] {
		items = append(items, ui.Option{Value: selected, Text: "Unavailable adapter address: " + selected})
	}
	return items
}

var srvIPv4 = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3}){3}$`)

// adapterName is adapterLabel(adapter).
func adapterName(a appstate.Interface) string {
	name, desc := strings.TrimSpace(a.Name), strings.TrimSpace(a.Description)
	switch {
	case name != "" && desc != "" && !strings.EqualFold(name, desc):
		return name + " - " + desc
	case name != "":
		return name
	case desc != "":
		return desc
	}
	return "Network adapter"
}

func (v *srvView) interfaces() []appstate.Interface {
	if v.page.shell.Engine == nil || v.page.store == nil {
		return nil
	}
	return appstate.Of(v.page.shell.Engine, v.page.shell.Post).System.Interfaces
}

func (v *srvView) fillAdapters() {
	v.bindSel.Options = v.bindItems(v.cfg.Bind)
	v.bindSel.Value = v.cfg.Bind
	for _, o := range v.bindSel.Options {
		if o.Value == v.cfg.Bind {
			v.bindSel.Tooltip = o.Text
		}
	}
}

func (v *srvView) refreshAdapters() {
	if v.page.shell.Engine == nil || v.page.store == nil {
		return
	}
	appstate.Of(v.page.shell.Engine, v.page.shell.Post).RefreshSystem(func(err error) {
		if err != nil {
			v.shell().Toast(err.Error(), "error")
			return
		}
		v.fillAdapters()
		v.shell().Toast("Network adapters refreshed.", "success")
		v.page.layout()
	})
}

// changed is the input handler: save the settings (never the password) and
// sync the summary.
func (v *srvView) changed() {
	v.save()
	v.fillAdapters()
	v.update()
}

// ---- Server card ----

func (v *srvView) buildCard() {
	t := srvTitles[v.proto]
	title := ui.Text(t[0]+" server", 16, ui.WeightBold, ui.ToneText)
	sub := para(t[1], 12, ui.ToneMuted)
	left := ui.VBox(3, title, sub)
	left.Grow = 1
	v.pillTxt = ui.Text("Stopped", 11, ui.WeightSemibold, ui.ToneText)
	v.pill = styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		if v.running() {
			return ui.Style{Background: ui.Mix(t.Good, 0.12, t.Panel), Border: ui.Mix(t.Good, 0.4, t.Panel), BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
		}
		return ui.Style{Background: t.Panel2, Border: t.Border, BorderW: 1, Radius: 999, Padding: ui.Sym(3, 9)}
	}, v.pillTxt)
	v.pillTxt.ColorFn = func(x *ui.Ctx) ui.Color {
		if v.running() {
			return x.Theme.Good
		}
		return x.Theme.Text
	}
	refresh := smallBtn("Refresh", "refresh", ui.BtnGhost, func() { v.refresh(true) })
	v.startB = smallBtn("Start server", "play", ui.BtnPrimary, func() {
		if v.running() {
			v.stop()
		} else {
			v.start(false)
		}
	})
	actions := ui.HBox(6, v.pill, refresh, v.startB)
	actions.Align = ui.AlignCenter
	head := ui.HBox(8, left, actions)
	head.Align = ui.AlignStart

	v.rootTxt = ui.Text("Not selected", 12, ui.WeightBold, ui.ToneText)
	v.rootTxt.Mono = true
	v.rootCopy = ui.NewButton("", "copy", ui.BtnGhost, func() { v.copyText(v.currentRoot(), "Server root path copied") })
	v.rootCopy.Small = true
	v.rootCopy.Tooltip, v.rootCopy.Label = "Copy server root path", "Copy server root path"
	v.addrTxt = ui.Text("", 12, ui.WeightBold, ui.ToneText)
	v.addrTxt.Mono = true
	copyAddr := smallBtn("Copy addresses", "copy", ui.BtnGhost, func() { v.copyLocation("", true) })
	copyAddr.Label = "Copy server addresses"
	v.accTxt = ui.Text("", 12, ui.WeightBold, ui.ToneText)
	v.actTxt = ui.Text("0", 12, ui.WeightBold, ui.ToneText)
	cell := func(label string, w ...ui.Widget) *ui.Box {
		b := ui.VBox(4, append([]ui.Widget{para(label, 11, ui.ToneMuted)}, w...)...)
		return b
	}
	rootCell := cell("Server root folder", ui.HBox(4, v.rootTxt, v.rootCopy))
	rootCell.Grow = 1
	addrCell := cell("Listening address", v.addrTxt, ui.HBox(0, copyAddr))
	accCell := cell("Remote permissions", v.accTxt)
	accCell.FixedW = 135
	actCell := ui.VBox(4, ui.Text("Active sessions / transfers", 11, ui.WeightNormal, ui.ToneMuted), v.actTxt)
	v.summary = styled(ui.AxisRow, 14, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Line, BorderW: 1, Radius: 8, Padding: ui.Uniform(10)}
	}, rootCell, addrCell, accCell, actCell)
	v.summary.Align = ui.AlignStart
	v.feedback = para("", 12, ui.ToneText)
	v.feedback.ColorFn = func(x *ui.Ctx) ui.Color {
		switch v.kind {
		case "error":
			return x.Theme.Bad
		case "success":
			return x.Theme.Good
		}
		return x.Theme.Text
	}
	v.hints = ui.VBox(4)
	v.finger = ui.HBox(6)
	v.finger.Align = ui.AlignCenter
	v.card = styled(ui.AxisColumn, 10, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(12, 12)}
	}, head, v.summary, v.feedback, v.hints, v.finger)
	v.card.Align = ui.AlignStretch
}

func (v *srvView) running() bool { return v.status != nil && v.status.Running }

// currentRoot, currentBind and currentPort are render()'s values.
func (v *srvView) currentRoot() string {
	if v.running() {
		if v.status.Root != "" {
			return v.status.Root
		}
		return v.cfg.Root
	}
	if v.cfg.Root != "" {
		return v.cfg.Root
	}
	if v.status != nil {
		return v.status.Root
	}
	return ""
}

func (v *srvView) currentBind() string {
	if v.running() && v.status.Bind != "" {
		return v.status.Bind
	}
	if v.cfg.Bind != "" {
		return v.cfg.Bind
	}
	return "127.0.0.1"
}

func (v *srvView) currentPort() int {
	if v.running() && v.status.Port != 0 {
		return v.status.Port
	}
	if v.cfg.Port != 0 {
		return v.cfg.Port
	}
	return defaultSrvConfig(v.proto).Port
}

func (v *srvView) setNote(text, kind string) {
	v.note, v.kind = text, kind
	v.feedback.Text = text
	v.feedback.Hidden = text == ""
	v.page.layout()
}

// update is render() and syncSummary(): everything that follows the status.
func (v *srvView) update() {
	running := v.running()
	root := v.currentRoot()
	v.rootTxt.Text = root
	if root == "" {
		v.rootTxt.Text = "Not selected"
	}
	v.rootTxt.Tooltip = root
	v.rootCopy.Hidden = root == ""
	addr := fmt.Sprintf("%s:%d (not listening)", v.currentBind(), v.currentPort())
	if running {
		addr = v.status.Address
		if addr == "" {
			addr = fmt.Sprintf("%s:%d", v.currentBind(), v.currentPort())
		}
	}
	v.addrTxt.Text, v.addrTxt.Tooltip = addr, addr
	access := v.cfg.Access
	if running && v.status.Access != "" {
		access = v.status.Access
	}
	v.accTxt.Text = map[string]string{"read": "Read only", "write": "Write only"}[access]
	if v.accTxt.Text == "" {
		v.accTxt.Text = "Read and write"
	}
	active := 0
	if v.status != nil {
		active = v.status.Active
	}
	v.actTxt.Text = strconv.Itoa(active)
	v.pillTxt.Text = map[bool]string{true: "Listening", false: "Stopped"}[running]
	switch {
	case running:
		v.startB.Text, v.startB.Icon, v.startB.Kind = "Stop server", "stop", ui.BtnDanger
	case v.pending:
		v.startB.Text, v.startB.Icon, v.startB.Kind = "Starting...", "play", ui.BtnPrimary
	default:
		v.startB.Text, v.startB.Icon, v.startB.Kind = "Start server", "play", ui.BtnPrimary
	}
	v.startB.Disabled = v.pending
	v.feedback.Text = v.note
	v.feedback.Hidden = v.note == ""
	var hints []ui.Widget
	if v.currentBind() == "127.0.0.1" {
		hints = append(hints, para("Loopback selected. Devices elsewhere on the network cannot connect. Choose a LAN adapter in Server settings.", 11, ui.ToneMuted))
	}
	if v.proto == "tftp" {
		hints = append(hints, para("TFTP uses UDP without encryption or authentication. The server opens additional transfer ports. Use trusted networks only.", 11, ui.ToneMuted))
	}
	if v.proto == "ftp" {
		hints = append(hints, para("Plain FTP is unencrypted. Explicit FTPS protects the control and data channels. Firewall rules must also permit passive data ports.", 11, ui.ToneMuted))
	}
	v.hints.Children = hints
	v.hints.Hidden = len(hints) == 0
	v.finger.Children = nil
	v.finger.Hidden = true
	if running && v.status.Fingerprint != "" {
		label := "SSH server fingerprint:"
		if v.proto == "ftp" {
			label = "FTPS certificate fingerprint:"
		}
		fp := v.status.Fingerprint
		val := ui.Text(fp, 12, ui.WeightNormal, ui.ToneText)
		val.Mono = true
		v.finger.Children = []ui.Widget{ui.Text(label, 12, ui.WeightNormal, ui.ToneText), val, smallBtn("Copy", "", ui.BtnGhost, func() { v.copyText(fp, "Fingerprint copied") })}
		v.finger.Hidden = false
	}
	for _, w := range v.locked {
		switch c := w.(type) {
		case *ui.Select:
			c.Disabled = running
		case *ui.TextField:
			c.ReadOnly = running
		case *ui.Checkbox:
			c.Disabled = running
		case *ui.Button:
			c.Disabled = running
		}
	}
	if running {
		v.helpLine.Text = "The server is listening. Stop it before changing network settings, credentials, permissions, or the root folder."
	} else {
		v.helpLine.Text = "The server starts only when requested and stops when Network Toolkit closes. Windows Firewall may require an inbound rule."
	}
	if v.rootF.Value != v.cfg.Root && !running {
		v.rootF.SetValue(v.cfg.Root)
	}
	v.applySidebar()
	v.updateLogs()
	v.updateFiles()
}

func (v *srvView) copyText(text, toast string) {
	if text == "" {
		return
	}
	if x := v.page.x; x != nil && x.Host != nil {
		x.Host.SetClipboardText(text)
		v.shell().Toast(toast, "success")
	}
}

// ---- Requests ----

func (v *srvView) get(path string, out any) error {
	ctx, cancel := v.ctx()
	defer cancel()
	return v.page.shell.Engine.Get(ctx, path, out)
}

func (v *srvView) post(path string, body, out any) error {
	ctx, cancel := v.ctx()
	defer cancel()
	return v.page.shell.Engine.Post(ctx, path, body, out)
}

// refresh is refresh(p, rerender): read the status; keep polling every
// 2.5 s while the server listens and the page shows it.
func (v *srvView) refresh(rerender bool) {
	if v.page.shell.Engine == nil {
		return
	}
	p := v.proto
	Go(v.page.shell, func() (any, error) {
		var s srvStatus
		err := v.get("/api/transfer/server?protocol="+p, &s)
		return &s, err
	}, func(res any, err error) {
		if err != nil {
			v.setNote("Server status could not be refreshed: "+err.Error(), "error")
			v.shell().Toast(strings.ToUpper(p)+" server: "+err.Error(), "error")
			return
		}
		s := res.(*srvStatus)
		old := v.status
		hadRoot := v.cfg.Root != ""
		v.status = s
		if v.cfg.Root == "" {
			v.cfg.Root = s.Root
		}
		changedLog := old == nil || len(old.Transfers) != len(s.Transfers) || len(s.Transfers) > 0 && old.Transfers[0] != s.Transfers[0]
		v.update()
		if rerender || old == nil || old.Running != s.Running || !hadRoot && v.cfg.Root != "" || (changedLog && s.Running) {
			if s.Root != "" && s.Root == v.currentRoot() {
				v.loadFiles(v.folder, true)
			}
		}
		v.page.layout()
		v.schedulePoll()
	})
}

func (v *srvView) visible() bool {
	return v.page.shell.Active == "sftp" && v.page.proto == v.proto && v.page.mode(v.proto) == "server"
}

func (v *srvView) schedulePoll() {
	if v.polling || !v.running() {
		return
	}
	v.polling = true
	time.AfterFunc(2500*time.Millisecond, func() {
		v.page.shell.Post(func() {
			v.polling = false
			if v.running() && v.visible() {
				v.refresh(false)
			}
		})
	})
}

// start is start(p, confirmed): validate, confirm an unprotected listener
// on a network address, then POST start.
func (v *srvView) start(confirmed bool) {
	if v.pending {
		return
	}
	p := v.proto
	c := v.cfg
	fail := func(msg string, focus ui.Widget) {
		v.setNote(msg, "error")
		v.shell().Toast(msg, "error")
		s := v.sidebar()
		if s.Collapsed && focus != nil {
			s.Collapsed = false
			v.setSidebar(s)
		}
		if focus != nil && v.page.x != nil {
			v.page.x.Focus(focus)
		}
	}
	if strings.TrimSpace(c.Root) == "" {
		fail("Choose a server root folder before starting.", v.rootF)
		return
	}
	if c.Port < 1 || c.Port > 65535 {
		fail("The listening port must be between 1 and 65535.", v.portF)
		return
	}
	if p == "ftp" && strings.TrimSpace(c.Username) == "" {
		fail("Enter an FTP username before starting.", v.userF)
		return
	}
	if p == "ftp" && v.pass == "" {
		fail("Enter an FTP server password.", v.passF)
		return
	}
	if p == "sftp" && strings.TrimSpace(c.Username) == "" {
		fail("Enter an SSH username before starting the SFTP server.", v.userF)
		return
	}
	if p == "sftp" && v.pass == "" && strings.TrimSpace(c.AuthorizedKeys) == "" {
		fail("Enter a session password or select an authorized SSH keys file.", v.passF)
		return
	}
	if (p == "tftp" || p == "ftp" && c.Security == "plain") && c.Bind != "127.0.0.1" && !confirmed {
		v.confirmStart()
		return
	}
	body := map[string]any{"protocol": p, "action": "start", "bind": c.Bind, "port": c.Port, "root": c.Root, "access": c.Access, "overwrite": c.Overwrite}
	if p != "tftp" {
		body["username"] = c.Username
		body["password"] = v.pass
	}
	if p == "sftp" {
		body["authorizedKeys"] = c.AuthorizedKeys
	}
	if p == "ftp" {
		body["security"] = c.Security
	}
	v.pending = true
	v.note, v.kind = fmt.Sprintf("Starting %s server on %s:%d...", strings.ToUpper(p), c.Bind, c.Port), "info"
	v.update()
	v.page.layout()
	Go(v.page.shell, func() (any, error) {
		var s srvStatus
		err := v.post("/api/transfer/server", body, &s)
		return &s, err
	}, func(res any, err error) {
		v.pending = false
		if err != nil {
			msg := "Cannot start " + strings.ToUpper(p) + " server: " + err.Error()
			v.note, v.kind = msg+" Check the listening IP, port availability, root folder and access credentials.", "error"
			v.update()
			v.page.layout()
			v.shell().Toast(msg, "error")
			return
		}
		s := res.(*srvStatus)
		v.status = s
		v.cfg.Root = s.Root
		v.pass = ""
		if v.passF != nil {
			v.passF.SetValue("")
		}
		addr := s.Address
		if addr == "" {
			addr = fmt.Sprintf("%s:%d", c.Bind, c.Port)
		}
		v.note, v.kind = strings.ToUpper(p)+" server listening on "+addr+". Remote clients can access "+s.Root+".", "success"
		v.update()
		v.loadFiles(v.folder, true)
		v.page.layout()
		v.shell().Toast(strings.ToUpper(p)+" server started", "success")
		v.schedulePoll()
	})
}

func (v *srvView) confirmStart() {
	p, c := v.proto, v.cfg
	what := "Plain FTP transfers"
	if p == "tftp" {
		what = "TFTP transfers"
	}
	grid := ui.HBox(16,
		ui.VBox(3, ui.Text("Listening on", 11, ui.WeightNormal, ui.ToneMuted), monoBold(fmt.Sprintf("%s:%d", c.Bind, c.Port))),
		ui.VBox(3, ui.Text("Shared folder", 11, ui.WeightNormal, ui.ToneMuted), monoBold(c.Root)),
		ui.VBox(3, ui.Text("Access", 11, ui.WeightNormal, ui.ToneMuted), bold(c.Access, 12)),
	)
	grid.Align = ui.AlignStart
	body := ui.VBox(10,
		para(what+" have no authentication protection or encryption. Devices that can reach the selected address may access files according to your configured permissions.", 12, ui.ToneText),
		grid,
		para("Confirm that you are on a trusted network and Windows Firewall is configured appropriately.", 11, ui.ToneMuted))
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	ok := ui.NewButton("Start "+strings.ToUpper(p)+" server", "", ui.BtnPrimary, func() { d.Close(); v.start(true) })
	d = ui.NewDialog("Start "+strings.ToUpper(p)+" server", body, cancel, ok)
	d.Wide = true
	if v.page.x != nil {
		d.Show(v.page.x)
	}
}

func monoBold(s string) *ui.Label {
	l := ui.Text(s, 12, ui.WeightBold, ui.ToneText)
	l.Mono, l.Wrap = true, true
	return l
}

func (v *srvView) stop() {
	if v.pending {
		return
	}
	p := v.proto
	v.pending = true
	v.startB.Disabled = true
	Go(v.page.shell, func() (any, error) {
		var s srvStatus
		err := v.post("/api/transfer/server", map[string]any{"action": "stop", "protocol": p}, &s)
		return &s, err
	}, func(res any, err error) {
		v.pending = false
		if err != nil {
			v.note, v.kind = "Cannot stop server: "+err.Error(), "error"
			v.update()
			v.page.layout()
			v.shell().Toast(err.Error(), "error")
			return
		}
		v.status = res.(*srvStatus)
		v.note, v.kind = strings.ToUpper(p)+" server stopped. The shared folder is still available in the file manager.", "info"
		v.update()
		v.page.layout()
		v.shell().Toast(strings.ToUpper(p)+" server stopped.", "success")
	})
}

// setRoot is setRoot(p, requested): the engine checks the folder and the
// file manager opens it.
func (v *srvView) setRoot(requested string) {
	dir := strings.TrimSpace(requested)
	if dir == "" {
		dir = strings.TrimSpace(v.cfg.Root)
	}
	if dir == "" {
		v.setNote("Choose a server root folder first.", "error")
		v.shell().Toast("Choose a server root folder first.", "error")
		return
	}
	p := v.proto
	Go(v.page.shell, func() (any, error) {
		var s srvStatus
		err := v.post("/api/transfer/server", map[string]any{"protocol": p, "action": "setroot", "root": dir}, &s)
		return &s, err
	}, func(res any, err error) {
		if err != nil {
			msg := "Cannot open folder: " + err.Error()
			v.setNote(msg, "error")
			v.shell().Toast(msg, "error")
			return
		}
		s := res.(*srvStatus)
		v.cfg.Root = s.Root
		v.status = s
		v.note, v.kind = "Selected server root: "+s.Root, "info"
		v.update()
		v.loadFiles("", true)
		v.page.layout()
		v.shell().Toast("File manager opened in "+s.Root, "success")
	})
}

// openFiles is Browse shared files: the manager is on screen while the
// server listens; otherwise the configured folder is opened first.
func (v *srvView) openFiles() {
	if v.running() {
		if v.page.x != nil {
			v.page.x.Focus(v.list)
		}
		return
	}
	v.setRoot("")
}

// ---- Shared files (.transfer-file-manager) ----

func (v *srvView) buildFiles() {
	p := v.proto
	title := ui.Text("Shared files", 16, ui.WeightBold, ui.ToneText)
	help := para("Local files shared by this server — not a remote client. Drop regular files to copy, or select Add files.", 12, ui.ToneMuted)
	openRoot := smallBtn("Open in Explorer", "folder", ui.BtnGhost, func() {
		Go(v.page.shell, func() (any, error) {
			return nil, v.post("/api/transfer/open-root", map[string]any{"protocol": p}, nil)
		}, func(_ any, err error) {
			if err != nil {
				v.shell().Toast(err.Error(), "error")
				return
			}
			v.shell().Toast("Opened shared folder in Windows Explorer", "success")
		})
	})
	mkdir := smallBtn("New folder", "plus", ui.BtnGhost, func() { v.fileAction("mkdir", "") })
	add := smallBtn("Add files", "upload", ui.BtnGhost, func() { v.addFiles() })
	byPath := smallBtn("Add by local path", "", ui.BtnGhost, func() { v.fileAction("upload", "") })
	byPath.Tooltip = "Existing local path copy; also supports larger files and explicit folder copies"
	refresh := smallBtn("Refresh", "refresh", ui.BtnGhost, func() { v.loadFiles(v.folder, false) })
	buttons := ui.HBox(6, openRoot, mkdir, add, byPath, refresh)
	buttons.Wrap = true
	back := smallBtn("Back", "", ui.BtnGhost, func() { v.back() })
	back.Label = "Back to previous shared folder"
	v.address = ui.NewTextField("Shared-root relative path", nil)
	v.address.Label = "Folder relative to shared root"
	v.address.Mono = true
	v.address.Grow = 1
	v.address.OnEnter = func() { v.loadFiles(v.address.Value, false) }
	goB := smallBtn("Go", "", ui.BtnGhost, func() { v.loadFiles(v.address.Value, false) })
	addrRow := ui.HBox(6, back, v.address, goB)
	addrRow.Align = ui.AlignCenter
	v.crumbs = ui.HBox(4)
	v.crumbs.Align, v.crumbs.Wrap = ui.AlignCenter, true
	up := smallBtn("Up", "arrowUp", ui.BtnGhost, func() { v.loadFiles(v.parent, false) })
	up.Tooltip = "Parent folder"
	v.pathTxt = ui.Text("", 12, ui.WeightBold, ui.ToneText)
	v.pathTxt.Mono = true
	v.pathTxt.Grow = 1
	copyFolder := smallBtn("Copy folder location", "", ui.BtnGhost, func() { v.copyLocation(v.folder, false) })
	v.filter = ui.NewTextField("Filter filenames", func(s string) { v.shared.filter = s; v.page.layout() })
	v.filter.Label = "Filter shared files"
	v.filter.FixedW = 180
	pathRow := ui.HBox(6, up, v.pathTxt, copyFolder, v.filter)
	pathRow.Align = ui.AlignCenter
	v.dropHint = para("Select a shared root before adding files.", 12, ui.ToneText)
	hintBox := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Border: t.Border, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 9)}
	}, v.dropHint)
	hintBox.Align = ui.AlignStretch
	v.dropHint.Grow = 1
	v.list = &fileList{pane: v.shared, NameOpens: true}
	v.list.Focusable = true
	v.list.Label = strings.ToUpper(p) + " shared files"
	v.list.Grow = 1
	v.list.Actions = func(e rbEntry) []string {
		if e.Directory {
			return []string{"Copy location", "Rename / move", "Delete"}
		}
		return []string{"Copy location", "Rename / move", "Download", "Delete"}
	}
	v.list.OnAction = func(e rbEntry, a string) {
		switch a {
		case "Copy location":
			v.copyLocation(e.Path, false)
		case "Rename / move":
			v.fileAction("rename", e.Path)
		case "Download":
			v.fileAction("download", e.Path)
		case "Delete":
			v.fileAction("delete", e.Path)
		}
	}
	v.list.OnOpen = func(e rbEntry) {
		if e.Directory {
			v.loadFiles(e.Path, false)
		} else {
			v.preview(e.Path)
		}
	}
	v.list.OnKey = func(k ui.Key, ctrl bool) bool {
		sel := v.shared.chosen()
		switch {
		case k == ui.KeyF5:
			v.loadFiles(v.folder, false)
		case k == ui.KeyBack:
			v.loadFiles(v.parent, false)
		case k == ui.KeyF2 && len(sel) == 1:
			v.fileAction("rename", sel[0].Path)
		case k == ui.KeyDelete && len(sel) == 1:
			v.fileAction("delete", sel[0].Path)
		default:
			return false
		}
		return true
	}
	head := ui.VBox(3, title, help)
	v.files = styled(ui.AxisColumn, 8, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(12, 12)}
	}, head, buttons, addrRow, v.crumbs, pathRow, hintBox, v.list)
	v.files.Align = ui.AlignStretch
	v.files.Grow = 1
}

// loadFiles is files(p, sub, back): list the shared folder.
func (v *srvView) loadFiles(sub string, back bool) {
	if v.page.shell.Engine == nil || v.status == nil || v.status.Root == "" {
		return
	}
	expected := v.status.Root
	if v.root != expected {
		v.root, v.history, v.index, sub = expected, nil, -1, ""
	}
	v.seq++
	seq := v.seq
	p := v.proto
	Go(v.page.shell, func() (any, error) {
		var data struct {
			Root    string    `json:"root"`
			Path    string    `json:"path"`
			Parent  string    `json:"parent"`
			Entries []rbEntry `json:"entries"`
		}
		err := v.get("/api/transfer/files?protocol="+p+"&path="+url.QueryEscape(sub), &data)
		return &data, err
	}, func(res any, err error) {
		if seq != v.seq || v.status == nil || v.status.Root != expected {
			return
		}
		if err != nil {
			v.listErr = err.Error()
			v.updateFiles()
			v.page.layout()
			return
		}
		data := res.(*struct {
			Root    string    `json:"root"`
			Path    string    `json:"path"`
			Parent  string    `json:"parent"`
			Entries []rbEntry `json:"entries"`
		})
		if data.Root != expected {
			return
		}
		v.listErr = ""
		v.loaded = true
		v.folder, v.parent = data.Path, data.Parent
		v.shared.entries = data.Entries
		v.shared.selected = map[string]bool{}
		v.shared.anchor, v.shared.cursor = -1, -1
		v.list.offset = 0
		if !back && (v.index < 0 || v.history[v.index] != v.folder) {
			v.history = append(v.history[:v.index+1], v.folder)
			if len(v.history) > 80 {
				v.history = v.history[len(v.history)-80:]
			}
			v.index = len(v.history) - 1
		}
		v.address.SetValue(v.folder)
		v.updateFiles()
		v.page.layout()
	})
}

func (v *srvView) back() {
	if v.index > 0 {
		v.index--
		v.loadFiles(v.history[v.index], true)
	}
}

func (v *srvView) updateFiles() {
	if v.list == nil {
		return
	}
	full := v.root
	if v.folder != "" {
		full += "/" + v.folder
	}
	if !v.loaded {
		full = v.currentRoot()
	}
	v.pathTxt.Text, v.pathTxt.Tooltip = full, full
	v.dropHint.Text = "Select a shared root before adding files."
	if v.loaded {
		v.dropHint.Text = "Copy files into local shared folder: " + full + " — files only; originals stay unchanged."
	}
	switch {
	case v.listErr != "":
		v.list.empty = v.listErr
	case !v.loaded:
		v.list.empty = "Loading shared files..."
	case v.shared.filter != "":
		v.list.empty = "No matching files."
	default:
		v.list.empty = "This folder is empty. Use Add files or New folder."
	}
	// Breadcrumbs: Shared root / part / part.
	v.crumbs.Children = nil
	add := func(value, label string) {
		if len(v.crumbs.Children) > 0 {
			v.crumbs.Children = append(v.crumbs.Children, ui.Text("/", 12, ui.WeightNormal, ui.ToneMuted))
		}
		b := smallBtn(label, "", ui.BtnGhost, func() { v.loadFiles(value, false) })
		v.crumbs.Children = append(v.crumbs.Children, b)
	}
	add("", "Shared root")
	cur := ""
	for _, part := range strings.Split(strings.ReplaceAll(v.folder, "\\", "/"), "/") {
		if part == "" {
			continue
		}
		if cur != "" {
			cur += "/"
		}
		cur += part
		add(cur, part)
	}
}

// addFiles is Add files: choose a file on this computer and copy it into
// the shown shared folder (originals stay unchanged).
func (v *srvView) addFiles() {
	if !v.loaded {
		v.shell().Toast("Refresh a configured shared folder first.", "error")
		return
	}
	folder, root := v.folder, v.root
	OpenFile(v.page.shell, "Add files", []FileFilter{{"All files (*.*)", "*.*"}}, func(path string) {
		if path == "" {
			return
		}
		if v.root != root || v.folder != folder {
			v.shell().Toast("Shared folder or destination changed. Drop/select the files again.", "error")
			return
		}
		name := path[strings.LastIndexAny(path, "\\/")+1:]
		if !srvValidName(name) || strings.HasSuffix(strings.ToLower(name), ".lnk") || strings.HasSuffix(strings.ToLower(name), ".url") {
			v.shell().Toast("The whole selection was rejected: unsafe filename or shortcut "+name+".", "error")
			return
		}
		dest := name
		if folder != "" {
			dest = folder + "/" + name
		}
		exists := false
		for _, e := range v.shared.entries {
			if strings.EqualFold(e.Name, name) {
				exists = true
			}
		}
		run := func(overwrite bool) {
			v.apply(map[string]any{"protocol": v.proto, "action": "upload", "path": dest, "localPath": path, "overwrite": overwrite}, nil)
		}
		if !exists {
			run(false)
			return
		}
		var d *ui.Dialog
		cancel := ui.NewButton("Skip", "", ui.BtnGhost, func() { d.Close() })
		over := ui.NewButton("Overwrite", "", ui.BtnDanger, func() { d.Close(); run(true) })
		d = ui.NewDialog("File already exists", para(name+" already exists in "+v.pathTxt.Text+". Overwrite it?", 12, ui.ToneText), cancel, over)
		if v.page.x != nil {
			d.Show(v.page.x)
		}
	})
}

var srvReserved = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³])(?:\.|$)`)
var srvBadName = regexp.MustCompile(`^[.]{1,2}$|[\\/<>:"|?*\x00-\x1f\x7f]|[. ]$`)

// srvValidName is NetworkToolkitTransferDrop.validName.
func srvValidName(name string) bool {
	return name != "" && len(name) <= 255 && utf8.ValidString(name) && !srvBadName.MatchString(name) && !srvReserved.MatchString(name)
}

// fileAction is fileAction(p, action, sub): the dialogs that change the
// shared folder.
func (v *srvView) fileAction(action, sub string) {
	if action != "mkdir" && action != "upload" && !v.loaded {
		return
	}
	folderPrefix := ""
	if v.folder != "" {
		folderPrefix = v.folder + "/"
	}
	value := sub
	if sub == "" {
		value = v.folder
	}
	if action == "mkdir" || action == "upload" {
		value = folderPrefix
	}
	pathF := ui.NewTextField("", nil)
	pathF.SetValue(value)
	pathF.Label = "File or folder relative to server root"
	body := ui.VBox(10, ui.Field("File or folder relative to server root", pathF, ""))
	var targetF, localF *ui.TextField
	var overwrite, confirm *ui.Checkbox
	if action == "rename" {
		targetF = ui.NewTextField("", nil)
		targetF.SetValue(sub)
		targetF.Label = "New name or destination (relative to root)"
		body.Children = append(body.Children, ui.Field("New name or destination (relative to root)", targetF, ""))
	}
	if action == "upload" || action == "download" {
		label := "Local destination path on this computer"
		if action == "upload" {
			label = "Local source path on this computer"
		}
		localF = ui.NewTextField("Enter an absolute Windows file path", nil)
		localF.Label = label
		picker := ui.VBox(6)
		picker.Hidden = true
		mode := action
		var toggle *ui.Button
		pickText := "Browse local folder"
		if action == "upload" {
			pickText = "Browse local files"
		}
		toggle = smallBtn(pickText, "file", ui.BtnGhost, func() {
			if !picker.Hidden {
				picker.Hidden = true
				toggle.Selected = false
				v.shell().Relayout(v.page.x)
				return
			}
			v.chooseLocal(picker, toggle, mode, "", func(file string) {
				if mode == "upload" {
					localF.SetValue(file)
				} else {
					name := pathF.Value
					if name == "" {
						name = "file.bin"
					}
					name = name[strings.LastIndex(name, "/")+1:]
					localF.SetValue(strings.TrimRight(file, "\\/") + "\\" + name)
				}
			})
		})
		toggle.Tooltip = "Press again to close the list"
		toggle.Label = pickText
		f := ui.Field(label, localF, "")
		f.Children = append(f.Children, ui.HBox(0, toggle))
		overwrite = ui.NewCheckbox("Allow overwrite if a file already exists", false, nil)
		body.Children = append(body.Children, f, overwrite, picker)
	}
	if action == "delete" {
		confirm = ui.NewCheckbox("I confirm deletion of this file or empty folder", false, nil)
		body.Children = append(body.Children, ui.Notice("warn", "Delete is permanent. Folders must be empty. Confirm the selected path.", ui.ToneWarn), confirm)
	}
	titles := map[string]string{"mkdir": "Create folder", "upload": "Add local file to server root", "download": "Copy server file to local folder", "rename": "Rename or move", "delete": "Delete file or folder"}
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	kind, text := ui.BtnPrimary, "Apply"
	if action == "delete" {
		kind, text = ui.BtnDanger, "Delete"
	}
	apply := ui.NewButton(text, "", kind, func() {
		path := pathF.Value
		if action == "mkdir" {
			name := path
			if i := strings.LastIndexAny(name, "\\/"); i >= 0 {
				name = name[i+1:]
			}
			if !srvValidName(name) {
				v.shell().Toast("Enter a valid folder name without reserved characters, trailing dots or spaces.", "error")
				return
			}
		}
		payload := map[string]any{"protocol": v.proto, "action": action, "path": path, "newPath": "", "localPath": "", "overwrite": false, "confirm": false}
		if targetF != nil {
			payload["newPath"] = targetF.Value
		}
		if localF != nil {
			payload["localPath"] = localF.Value
		}
		if overwrite != nil {
			payload["overwrite"] = overwrite.Checked
		}
		if confirm != nil {
			payload["confirm"] = confirm.Checked
		}
		v.apply(payload, d)
	})
	d = ui.NewDialog(titles[action], body, cancel, apply)
	d.Wide = true
	if v.page.x != nil {
		d.Show(v.page.x)
	}
}

// apply is apply(p, action): POST the file action; the dialog closes only
// when it succeeded.
func (v *srvView) apply(payload map[string]any, d *ui.Dialog) {
	Go(v.page.shell, func() (any, error) {
		var r struct {
			Message string `json:"message"`
		}
		err := v.post("/api/transfer/files", payload, &r)
		return r.Message, err
	}, func(res any, err error) {
		if err != nil {
			v.shell().Toast(err.Error(), "error")
			return
		}
		if d != nil {
			d.Close()
		}
		msg, _ := res.(string)
		if msg == "" {
			msg = "File action completed"
		}
		v.shell().Toast(msg, "success")
		v.loadFiles(v.folder, true)
	})
}

// chooseLocal is chooseLocal(p, mode, location): the inline local browser
// of the upload and download dialogs.
func (v *srvView) chooseLocal(box *ui.Box, toggle *ui.Button, mode, location string, pick func(string)) {
	Go(v.page.shell, func() (any, error) {
		var l srvLocal
		q := ""
		if location != "" {
			q = "?path=" + url.QueryEscape(location)
		}
		err := v.get("/api/transfer/local"+q, &l)
		return &l, err
	}, func(res any, err error) {
		if err != nil {
			v.shell().Toast("Local file browser: "+err.Error(), "error")
			return
		}
		l := res.(*srvLocal)
		closeIt := func() {
			box.Hidden = true
			toggle.Selected = false
			v.shell().Relayout(v.page.x)
		}
		roots := ui.HBox(6)
		roots.Wrap = true
		for _, r := range l.Roots {
			r := r
			roots.Children = append(roots.Children, smallBtn(r, "", ui.BtnGhost, func() { v.chooseLocal(box, toggle, mode, r, pick) }))
		}
		path := ui.Text(l.Path, 12, ui.WeightNormal, ui.ToneText)
		path.Mono = true
		nav := ui.HBox(6, smallBtn("Parent", "", ui.BtnGhost, func() { v.chooseLocal(box, toggle, mode, l.Parent, pick) }))
		if mode == "download" {
			nav.Children = append(nav.Children, smallBtn("Use this folder", "", ui.BtnPrimary, func() { pick(l.Path); closeIt() }))
		}
		rows := ui.VBox(2)
		for _, e := range l.Entries {
			e := e
			size := "Folder"
			if !e.Directory {
				size = groupInt(int64(e.size())) + " B"
			}
			row := cardButton([]ui.Widget{ui.HBox(8, iconGlyph("file", 13, toneColor(ui.ToneMuted)), ui.Text(e.Name, 12, ui.WeightNormal, ui.ToneText), ui.Spacer(), ui.Text(size, 11, ui.WeightNormal, ui.ToneMuted))}, func() {
				if e.Directory {
					v.chooseLocal(box, toggle, mode, e.Path, pick)
				} else {
					pick(e.Path)
					closeIt()
				}
			}, nil)
			row.flat = true
			row.Align = ui.AlignStretch
			rows.Children = append(rows.Children, row)
		}
		scroll := ui.NewScroll(rows)
		scroll.FixedH = 220
		box.Children = []ui.Widget{roots, path, nav, scroll}
		box.Hidden = false
		toggle.Selected = true
		v.shell().Relayout(v.page.x)
	})
}

type srvLocal struct {
	Path    string    `json:"path"`
	Parent  string    `json:"parent"`
	Roots   []string  `json:"roots"`
	Entries []rbEntry `json:"entries"`
}

// preview is preview(p, sub): a read-only view of a text file.
func (v *srvView) preview(sub string) {
	p := v.proto
	Go(v.page.shell, func() (any, error) {
		var r struct {
			Binary  bool   `json:"binary"`
			Content string `json:"content"`
		}
		err := v.get("/api/transfer/files?protocol="+p+"&preview="+url.QueryEscape(sub), &r)
		return &r, err
	}, func(res any, err error) {
		if err != nil {
			v.shell().Toast(err.Error(), "error")
			return
		}
		r := res.(*struct {
			Binary  bool   `json:"binary"`
			Content string `json:"content"`
		})
		if r.Binary {
			v.shell().Toast("This file contains binary data. Use Download to inspect it.", "info")
			return
		}
		text := newMonoText(r.Content, 420)
		body := ui.VBox(8, text, para("Read-only preview limited to 128 KiB.", 11, ui.ToneMuted))
		var d *ui.Dialog
		closeB := ui.NewButton("Close", "", ui.BtnPrimary, func() { d.Close() })
		d = ui.NewDialog("File preview: "+sub, body, closeB)
		d.Wide = true
		if v.page.x != nil {
			d.Show(v.page.x)
		}
	})
}

// copyLocation is copyLocation(p, sub, listener).
func (v *srvView) copyLocation(sub string, listener bool) {
	running := v.running()
	root := v.currentRoot()
	in := locInput{scope: "server", protocol: v.proto, running: running, candidates: locAdapterCandidates(v.interfaces())}
	if running {
		in.security, in.host, in.port = v.status.Security, v.status.Bind, v.status.Port
	} else {
		in.security, in.host, in.port = v.cfg.Security, v.cfg.Bind, v.cfg.Port
	}
	if !listener {
		ok := v.loaded && v.root == root && sub == v.folder
		for _, e := range v.shared.entries {
			if e.Path == sub {
				ok = ok || v.loaded && v.root == root
			}
		}
		if !ok {
			v.shell().Toast("The shared folder changed or is unavailable. Refresh the file list before copying a location.", "error")
			return
		}
		local, ok := locJoinLocal(v.root, sub)
		if !ok {
			v.shell().Toast("This shared file has no safe local disk path.", "error")
			return
		}
		s := sub
		in.path, in.localPath = &s, &local
	}
	showLocations(v.page.shell, v.page.x, in)
}

// ---- Root folder picker (browseRoot) ----

func (v *srvView) browseRoot(requested string) {
	p := v.proto
	var d *ui.Dialog
	var hist []string
	body := ui.VBox(10)
	var current string
	useB := ui.NewButton("Use this folder", "", ui.BtnPrimary, func() {
		if current == "" {
			return
		}
		v.cfg.Root = current
		v.save()
		d.Close()
		v.update()
		v.setRoot(current)
	})
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	var open func(path string, record bool)
	open = func(path string, record bool) {
		Go(v.page.shell, func() (any, error) {
			var l srvLocal
			q := ""
			if path != "" {
				q = "?path=" + url.QueryEscape(path)
			}
			err := v.get("/api/transfer/local"+q, &l)
			return &l, err
		}, func(res any, err error) {
			if err != nil {
				v.shell().Toast("Browse folders: "+err.Error(), "error")
				return
			}
			l := res.(*srvLocal)
			current = l.Path
			if record && (len(hist) == 0 || hist[len(hist)-1] != l.Path) {
				hist = append(hist, l.Path)
				if len(hist) > 80 {
					hist = hist[1:]
				}
			}
			v.fillRootPicker(body, l, &hist, open, func() { d.Close() })
			if d == nil {
				d = ui.NewDialog("Select "+strings.ToUpper(p)+" server root", body, cancel, useB)
				d.Wide = true
				if v.page.x != nil {
					d.Show(v.page.x)
				}
			} else if v.page.x != nil {
				v.shell().Relayout(v.page.x)
			}
		})
	}
	open(requested, true)
}

func (v *srvView) fillRootPicker(body *ui.Box, l *srvLocal, hist *[]string, open func(string, bool), _ func()) {
	roots := ui.HBox(6)
	roots.Wrap = true
	for _, r := range l.Roots {
		r := r
		roots.Children = append(roots.Children, smallBtn(r, "", ui.BtnGhost, func() { open(r, true) }))
	}
	// Breadcrumbs of the local path.
	crumbs := ui.HBox(4)
	crumbs.Wrap, crumbs.Align = true, ui.AlignCenter
	text := strings.ReplaceAll(l.Path, "\\", "/")
	cur := ""
	if strings.HasPrefix(text, "/") {
		cur = "/"
	}
	for _, part := range strings.Split(text, "/") {
		if part == "" {
			continue
		}
		if cur != "" && !strings.HasSuffix(cur, "/") {
			cur += "/"
		}
		cur += part
		if len(cur) == 2 && cur[1] == ':' {
			cur += "/"
		}
		value := cur
		if len(crumbs.Children) > 0 {
			crumbs.Children = append(crumbs.Children, ui.Text("/", 12, ui.WeightNormal, ui.ToneMuted))
		}
		crumbs.Children = append(crumbs.Children, smallBtn(part, "", ui.BtnGhost, func() { open(value, true) }))
	}
	backB := smallBtn("Back", "", ui.BtnGhost, func() {
		h := *hist
		if len(h) > 1 {
			h = h[:len(h)-1]
			prev := h[len(h)-1]
			*hist = h[:len(h)-1]
			open(prev, true)
		}
	})
	backB.Disabled = len(*hist) < 2
	upB := smallBtn("Up", "arrowUp", ui.BtnGhost, func() { open(l.Parent, true) })
	upB.Label = "Parent directory"
	addr := ui.NewTextField("", nil)
	addr.SetValue(l.Path)
	addr.Mono = true
	addr.Label = "Folder path"
	addr.Grow = 1
	addr.OnEnter = func() { open(addr.Value, true) }
	goB := smallBtn("Go", "", ui.BtnGhost, func() { open(addr.Value, true) })
	addrRow := ui.HBox(6, backB, upB, addr, goB)
	addrRow.Align = ui.AlignCenter
	var dirs []rbEntry
	for _, e := range l.Entries {
		if e.Directory {
			dirs = append(dirs, e)
		}
	}
	sortEntries(dirs, "name", false)
	list := ui.VBox(0)
	var fill func(q string)
	fill = func(q string) {
		list.Children = nil
		for _, e := range dirs {
			e := e
			if q != "" && !strings.Contains(strings.ToLower(e.Name), q) {
				continue
			}
			name := ui.Text(e.Name, 12, ui.WeightNormal, ui.ToneText)
			name.Grow = 1
			row := cardButton([]ui.Widget{ui.HBox(8, iconGlyph("folder", 14, toneColor(ui.ToneMuted)), name, iconGlyph("chevron", 12, toneColor(ui.ToneMuted)))}, func() { open(e.Path, true) }, nil)
			row.flat = true
			row.Align = ui.AlignStretch
			row.Tooltip = "Open " + e.Name
			list.Children = append(list.Children, row)
		}
		if len(list.Children) == 0 {
			list.Children = []ui.Widget{para("No subfolders. Create a new one or use this folder.", 12, ui.ToneMuted)}
		}
	}
	fill("")
	filter := ui.NewTextField("Find a folder...", func(s string) {
		fill(strings.ToLower(strings.TrimSpace(s)))
		v.shell().Relayout(v.page.x)
	})
	filter.Label = "Filter folders"
	filter.Grow = 1
	refresh := smallBtn("Refresh", "refresh", ui.BtnGhost, func() { open(l.Path, false) })
	filterRow := ui.HBox(6, filter, refresh)
	filterRow.Align = ui.AlignCenter
	scroll := ui.NewScroll(list)
	scroll.FixedH = 260
	listBox := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Border: t.Border, BorderW: 1, Radius: 6}
	}, scroll)
	listBox.Align = ui.AlignStretch
	nameF := ui.NewTextField("Folder name", nil)
	nameF.Label = "New folder in this location"
	nameF.Grow = 1
	create := func() {
		name := nameF.Value
		if !srvValidName(name) {
			v.shell().Toast("Enter a valid folder name without path separators or reserved characters.", "error")
			return
		}
		sep := "/"
		if strings.Contains(l.Path, "\\") {
			sep = "\\"
		}
		dest := strings.TrimRight(l.Path, "\\/") + sep + name
		Go(v.page.shell, func() (any, error) {
			return nil, v.post("/api/transfer/local-files", map[string]any{"action": "mkdir", "path": dest}, nil)
		}, func(_ any, err error) {
			if err != nil {
				v.shell().Toast("Create folder: "+err.Error(), "error")
				return
			}
			open(dest, true)
			v.shell().Toast("Folder created. Choose Use this folder to select it.", "success")
		})
	}
	nameF.OnEnter = create
	createRow := ui.HBox(6, nameF, smallBtn("Create folder", "plus", ui.BtnGhost, create))
	createRow.Align = ui.AlignCenter
	body.Children = []ui.Widget{
		para("Choose the directory shared with devices. Double-click is not required to enter a folder. You may create a new folder here.", 11, ui.ToneMuted),
		roots, crumbs, addrRow, filterRow, listBox,
		ui.Field("New folder in this location", createRow, ""),
	}
}

// ---- Live server activity (.transfer-log-panel) ----

func (v *srvView) buildLogs() {
	v.logCount = ui.Text("Live server activity 0", 16, ui.WeightBold, ui.ToneText)
	title := v.logCount
	copyB := smallBtn("Copy output", "copy", ui.BtnGhost, func() {
		var lines []string
		if v.status != nil {
			for _, r := range v.status.Transfers {
				lines = append(lines, strings.Join([]string{r.Time, r.Peer, r.Operation, r.File, r.Status, strconv.FormatUint(r.Bytes, 10), r.Detail}, " | "))
			}
		}
		v.copyText(strings.Join(lines, "\n"), "Copied server activity")
	})
	clearB := smallBtn("Clear", "trash", ui.BtnGhost, func() {
		p := v.proto
		Go(v.page.shell, func() (any, error) {
			var s srvStatus
			err := v.post("/api/transfer/server", map[string]any{"protocol": p, "action": "clearlog"}, &s)
			return &s, err
		}, func(res any, err error) {
			if err != nil {
				v.shell().Toast(err.Error(), "error")
				return
			}
			v.status = res.(*srvStatus)
			v.update()
			v.page.layout()
		})
	})
	refresh := smallBtn("Refresh", "refresh", ui.BtnGhost, func() { v.refresh(true) })
	head := ui.HBox(6, title, ui.Spacer(), copyB, clearB, refresh)
	head.Align = ui.AlignCenter
	v.logList = ui.VBox(0)
	v.logList.Align = ui.AlignStretch
	scroll := ui.NewScroll(v.logList)
	scroll.Grow = 1
	v.logs = styled(ui.AxisColumn, 8, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Sym(12, 12)}
	}, head, scroll)
	v.logs.Align = ui.AlignStretch
}

func (v *srvView) updateLogs() {
	var logs []srvLog
	if v.status != nil {
		logs = v.status.Transfers
	}
	v.logCount.Text = "Live server activity " + strconv.Itoa(len(logs))
	if len(logs) == 0 {
		v.logList.Children = []ui.Widget{para("No activity recorded. Connection attempts and transfers appear here after the server starts.", 12, ui.ToneMuted)}
		return
	}
	rows := make([]ui.Widget, 0, len(logs))
	for _, r := range logs {
		rows = append(rows, &srvLogLine{r: r})
	}
	v.logList.Children = rows
}

// srvLogLine is one .transfer-log-line: time, level, operation, peer, file
// and the bytes with the detail, in the console font.
type srvLogLine struct {
	ui.Node
	r srvLog
}

func (l *srvLogLine) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 25} }
func (l *srvLogLine) Layout(_ *ui.Ctx, r ui.Rect)              { l.Bounds = r }
func (l *srvLogLine) Event(*ui.Ctx, *ui.Event) bool            { return false }
func (l *srvLogLine) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := l.Bounds
	bad := l.r.Status == "Failed"
	col := th.Text
	if bad {
		col = th.Bad
	}
	f := th.MonoFont(12, ui.WeightNormal)
	fb := th.MonoFont(12, ui.WeightBold)
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, th.Line)
	level := "INFO"
	if bad {
		level = "ERROR"
	}
	peer := l.r.Peer
	if peer == "" {
		peer = "local"
	}
	detail := l.r.Detail
	if l.r.Bytes > 0 {
		detail = groupInt(int64(l.r.Bytes)) + " B " + detail
	}
	cols := []struct {
		text string
		w    float64
		font ui.Font
		c    ui.Color
	}{
		{rbWhen(l.r.Time), 0, f, ui.Mix(col, 0.75, th.Panel)},
		{level, 0, f, ui.Mix(col, 0.75, th.Panel)},
		{l.r.Operation, 0, fb, col},
		{peer, 0, f, col},
		{l.r.File, 0, f, col},
		{detail, 0, f, col},
	}
	cx := r.X + 6
	c.PushClip(r)
	for i, k := range cols {
		w := c.MeasureText(k.font, k.text).W
		if i == 2 {
			w = math.Max(w, 70)
		}
		ui.TextCentered(c, k.font, k.c, cx, r, k.text)
		cx += w + 16
	}
	c.PopClip()
}

// ---- Layout ----

func (v *srvView) activityBounds() (float64, float64) {
	space := v.primary.Bounds.H - v.card.Bounds.H - (v.files.Bounds.H - v.list.Bounds.H) - 150 - 8*3
	return 120, math.Max(120, math.Min(1200, math.Floor(space)))
}

func (v *srvView) Measure(_ *ui.Ctx, avail ui.Size) ui.Size {
	return ui.Size{W: avail.W, H: math.Max(560, avail.H)}
}

func (v *srvView) Layout(x *ui.Ctx, r ui.Rect) {
	v.Bounds = r
	s := v.sidebar()
	v.applySidebar()
	const gap = 8
	railW := 50.0
	sideW := float64(s.Width) + railW
	if s.Collapsed {
		sideW = railW
	}
	side := v.Children[0]
	mainW := math.Max(320, r.W-sideW-gap)
	if s.Side == "right" {
		side.(*ui.Box).Children = []ui.Widget{v.sideBody, v.rail}
		v.primary.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: mainW, H: r.H})
		v.sideDiv.Layout(x, ui.Rect{X: r.X + mainW + 1, Y: r.Y, W: gap - 2, H: r.H})
		side.Layout(x, ui.Rect{X: r.X + mainW + gap, Y: r.Y, W: sideW, H: r.H})
	} else {
		side.(*ui.Box).Children = []ui.Widget{v.rail, v.sideBody}
		side.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: sideW, H: r.H})
		v.sideDiv.Layout(x, ui.Rect{X: r.X + sideW + 1, Y: r.Y, W: gap - 2, H: r.H})
		v.primary.Layout(x, ui.Rect{X: r.X + sideW + gap, Y: r.Y, W: mainW, H: r.H})
	}
	// applyActivitySize: the saved height, else min(280, max-120), within
	// the bounds left beside the card and the shared files.
	// The shared files keep room for a few rows (190 px in the page).
	w := v.primary.Bounds.W
	cardH := v.card.Measure(x, ui.Size{W: w, H: r.H}).H
	chrome := 24.0
	for _, c := range v.files.Children {
		if c != ui.Widget(v.list) {
			chrome += c.Measure(x, ui.Size{W: w - 24, H: r.H}).H + 8
		}
	}
	space := r.H - cardH - chrome - 150 - gap*3
	hi := math.Max(120, math.Min(1200, math.Floor(space)))
	pref := float64(s.ActivityHeight)
	if pref == 0 {
		pref = math.Min(280, hi-120)
	}
	v.logs.FixedH = math.Max(120, math.Min(hi, pref))
	v.primary.Layout(x, v.primary.Bounds)
}

func (v *srvView) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &v.Node) }
func (v *srvView) Event(*ui.Ctx, *ui.Event) bool { return false }
