package app

import (
	"math"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// The File Transfer page (#pageContent for sftp, ftp and tftp): the
// protocol tabs and the Server / Client switch (#pageActions), then the
// chosen protocol's server or client.

var timeNow = time.Now

var transferInfo = map[string][2]string{
	"sftp": {"SFTP", "Run an authenticated SFTP server, browse shared files, or connect to another SFTP host."},
	"ftp":  {"FTP / FTPS", "Secure FTPS and FTP file client/server, remote browsing and transfer operations."},
	"tftp": {"TFTP", "Host a TFTP server for switch configuration backups and firmware transfers, or use the TFTP client."},
}

func init() {
	Register("sftp", Page{
		Eyebrow:     "File Transfer",
		Title:       "SFTP",
		Description: transferInfo["sftp"][1],
		FullBleed:   true,
		Footer:      true,
		Build:       func(s *Shell) ui.Widget { return newTransferPage(s) },
	})
}

type transferPage struct {
	ui.Box
	shell   *Shell
	store   *appstate.Store
	x       *ui.Ctx
	proto   string
	protoB  map[string]*ui.Button
	modeB   map[string]*ui.Button
	resetB  *ui.Button
	slot    *ui.Box
	clients map[string]*rbClient
	views   map[string]*rbView
	servers map[string]ui.Widget

	localLayout map[string]clientLayout
	localModes  map[string]string
}

func newTransferPage(s *Shell) *transferPage {
	p := &transferPage{shell: s, protoB: map[string]*ui.Button{}, modeB: map[string]*ui.Button{}, clients: map[string]*rbClient{}, views: map[string]*rbView{}, servers: map[string]ui.Widget{}, localModes: map[string]string{}}
	p.Axis, p.Gap, p.Align = ui.AxisColumn, 8, ui.AlignStretch
	p.Grow = 1
	if s.Engine != nil {
		p.store = appstate.Of(s.Engine, s.Post).State
	}
	p.proto = "sftp"
	if p.store != nil {
		if v := p.store.String("fileTransferProtocol", "sftp"); v == "ftp" || v == "tftp" {
			p.proto = v
		}
	}
	protos := ui.HBox(6)
	for _, k := range []string{"sftp", "ftp", "tftp"} {
		k := k
		b := ui.NewButton(transferInfo[k][0], k, ui.BtnGhost, func() { p.setProtocol(k) })
		b.Small = true
		b.Tooltip = map[string]string{"sftp": "SFTP: encrypted transfer over SSH", "ftp": "FTPS is encrypted; plain FTP is not", "tftp": "TFTP: no encryption or login; use only on trusted networks"}[k]
		p.protoB[k] = b
		protos.Children = append(protos.Children, b)
	}
	protos.Label = "File transfer protocol"
	modes := ui.HBox(5)
	for _, m := range []string{"server", "client"} {
		m := m
		b := ui.NewButton(strings.ToUpper(m[:1])+m[1:], "", ui.BtnGhost, func() { p.setMode(m) })
		b.Small = true
		p.modeB[m] = b
		modes.Children = append(modes.Children, b)
	}
	modeBox := styled(ui.AxisRow, 5, func(t ui.Theme) ui.Style {
		return ui.Style{Border: t.Border, BorderW: 1, Radius: 8, Padding: ui.Uniform(3)}
	}, modes)
	p.resetB = ui.NewButton("Reset layout", "refresh", ui.BtnGhost, func() { p.resetLayout() })
	p.resetB.Small = true
	p.resetB.Tooltip = "Restore the sidebar width, side and activity height"
	top := ui.HBox(8, protos, modeBox, p.resetB)
	top.Align, top.Wrap = ui.AlignCenter, true
	p.slot = ui.VBox(0)
	p.slot.Align = ui.AlignStretch
	p.slot.Grow = 1
	p.Children = []ui.Widget{top, p.slot}
	p.show()
	return p
}

func (p *transferPage) mode(proto string) string {
	if p.store == nil {
		if p.localModes[proto] == "client" {
			return "client"
		}
		return "server"
	}
	var modes map[string]string
	p.store.Get("transferModes", &modes)
	if modes[proto] == "client" {
		return "client"
	}
	return "server"
}

func (p *transferPage) setProtocol(k string) {
	p.proto = k
	if p.store != nil {
		p.store.Set("fileTransferProtocol", k)
	}
	p.show()
	p.layout()
}

func (p *transferPage) setMode(m string) {
	if p.store == nil {
		p.localModes[p.proto] = m
	} else {
		var modes map[string]string
		p.store.Get("transferModes", &modes)
		if modes == nil {
			modes = map[string]string{}
		}
		modes[p.proto] = m
		p.store.Set("transferModes", modes)
	}
	p.show()
	p.layout()
}

// show builds or reuses the protocol's view and updates the switches.
func (p *transferPage) show() {
	title := transferInfo[p.proto][0]
	if p.shell.Active == "sftp" {
		p.shell.SetHeading("File Transfer", title, transferInfo[p.proto][1])
	}
	for k, b := range p.protoB {
		b.Kind = ui.BtnGhost
		if k == p.proto {
			b.Kind = ui.BtnPrimary
		}
	}
	mode := p.mode(p.proto)
	for m, b := range p.modeB {
		b.Kind = ui.BtnGhost
		if m == mode {
			b.Kind = ui.BtnPrimary
		}
	}
	client := mode == "client" && p.proto != "tftp"
	p.resetB.Hidden = mode != "client"
	var w ui.Widget
	if client {
		k := "ssh"
		if p.proto == "ftp" {
			k = "ftp"
		}
		v := p.views[k]
		if v == nil {
			c := p.client(k)
			v = newRBView(c)
			c.view = v
			p.views[k] = v
		}
		w = v
		v.Grow = 1
	} else {
		key := p.proto + ":" + mode
		w = p.servers[key]
		if w == nil {
			w = p.buildServer(p.proto, mode)
			p.servers[key] = w
		}
	}
	p.slot.Children = []ui.Widget{w}
}

// client returns the protocol's client ("ssh" or "ftp"), shared by the
// File Transfer page and the Text Editor's Files and Connections panels.
func (p *transferPage) client(k string) *rbClient {
	c := p.clients[k]
	if c == nil {
		c = newRBClient(p, k)
		p.clients[k] = c
	}
	return c
}

// transferPageOf returns the File Transfer page, built without showing it
// when nothing opened it yet.
func transferPageOf(s *Shell) *transferPage {
	if s == nil {
		return nil
	}
	if p, ok := s.built["sftp"].(*transferPage); ok {
		return p
	}
	if s.built == nil {
		s.built = map[string]ui.Widget{}
	}
	p := newTransferPage(s)
	s.built["sftp"] = p
	if pg, ok := pages["sftp"]; ok && pg.Actions != nil {
		s.actions["sftp"] = pg.Actions(s)
	}
	return p
}

// OpenSFTPSession is useTerminalSession(id) followed by the move to the
// SFTP client: the Terminal's Open SFTP and Expand browse a connected SSH
// session's files here. Typed secrets are cleared first.
func OpenSFTPSession(s *Shell, sessionID string) {
	if s == nil || sessionID == "" || len(sessionID) > 128 {
		return
	}
	s.Show("sftp")
	p, _ := s.built["sftp"].(*transferPage)
	if p == nil {
		return
	}
	p.setProtocol("sftp")
	p.setMode("client")
	c := p.clients["ssh"]
	if c == nil {
		return
	}
	if c.sessionID != sessionID {
		c.remote.entries = nil
	}
	c.invalidate(true)
	c.cfg.password, c.cfg.passphrase = "", ""
	c.autoSession = sessionID
	c.refreshSessions()
}

// buildServer is replaced by the server and TFTP client pages.
var transferServerBuilder func(p *transferPage, proto, mode string) ui.Widget

func (p *transferPage) buildServer(proto, mode string) ui.Widget {
	if transferServerBuilder != nil {
		return transferServerBuilder(p, proto, mode)
	}
	return ui.Notice("info", "The "+strings.ToUpper(proto)+" "+mode+" is not in the native window yet. Set NETWORK_TOOLKIT_WINDOW to webview2 to use it meanwhile.", ui.ToneAccent)
}

// resetLayout is resetLayout(): the default sidebar and activity sizes.
func (p *transferPage) resetLayout() {
	if p.proto == "tftp" {
		if c, ok := p.servers["tftp:client"].(*tftpClient); ok {
			c.setPrefs(clientLayout{Width: 300, Side: "left", Tab: "settings"})
		}
		return
	}
	k := "ssh"
	if p.proto == "ftp" {
		k = "ftp"
	}
	if v := p.views[k]; v != nil {
		v.setLayout(clientLayout{Width: 300, Side: "left", Tab: "settings"})
		if c := p.clients[k]; c != nil {
			c.cfg.Split = 50
			c.remember()
		}
		v.update()
	}
	p.layout()
}

func (p *transferPage) layout() {
	if p.x != nil {
		p.shell.Relayout(p.x)
	}
}

func (p *transferPage) Layout(x *ui.Ctx, r ui.Rect) {
	p.x = x
	p.Box.Layout(x, r)
}

// ---- Panes (.rb-panes: local, splitter, remote) ----

type rbPanes struct {
	ui.Node
	v        *rbView
	local    *rbPaneView
	remote   *rbPaneView
	splitter *dragBar
}

func newRBPanes(v *rbView) *rbPanes {
	ps := &rbPanes{v: v}
	ps.local = newRBPaneView(v, v.c.local)
	ps.remote = newRBPaneView(v, v.c.remote)
	ps.splitter = &dragBar{vertical: true, label: "Resize browser columns", onDrag: func(start, delta float64) {
		w := ps.Bounds.W
		if w <= 0 {
			return
		}
		v.c.cfg.Split = math.Max(26, math.Min(74, start+delta/w*100))
		v.c.remember()
		v.c.page.layout()
	}, start: func() float64 { return v.c.cfg.Split }, reset: func() {
		v.c.cfg.Split = 50
		v.c.remember()
		v.c.page.layout()
	}, step: 2}
	ps.Children = []ui.Widget{ps.local, ps.splitter, ps.remote}
	return ps
}

func (ps *rbPanes) update() {
	ps.local.update()
	ps.remote.update()
}

func (ps *rbPanes) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 260} }
func (ps *rbPanes) Layout(x *ui.Ctx, r ui.Rect) {
	ps.Bounds = r
	const sw = 8.0
	lw := math.Round((r.W - sw) * ps.v.c.cfg.Split / 100)
	ps.local.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: lw, H: r.H})
	ps.splitter.Layout(x, ui.Rect{X: r.X + lw, Y: r.Y, W: sw, H: r.H})
	ps.remote.Layout(x, ui.Rect{X: r.X + lw + sw, Y: r.Y, W: r.W - lw - sw, H: r.H})
}
func (ps *rbPanes) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &ps.Node) }
func (ps *rbPanes) Event(*ui.Ctx, *ui.Event) bool { return false }

// rbPaneView is one .rb-pane: drives (local), heading, navigation, path,
// breadcrumbs, drop hint (remote), filter, list and footer.
type rbPaneView struct {
	ui.Box
	v      *rbView
	p      *rbPane
	drives *ui.Box
	count  *ui.Label
	path   *ui.TextField
	crumbs *ui.Box
	hint   *ui.Label
	hintB  *ui.Box
	filter *ui.TextField
	list   *fileList
	navRow *ui.Box
	goB    *ui.Button
	inner  *ui.Box

	pathRow      *ui.Box
	compactOn    bool
	forceCompact bool
}

// setCompact puts the path and Go on their own row under the navigation
// buttons (the page's .rb-nav wraps them in a narrow pane); the Text
// Editor's sidebar keeps them there (forced).
func (pv *rbPaneView) setCompact(on bool) {
	if on == pv.compactOn {
		return
	}
	pv.compactOn = on
	rest := pv.inner.Children[1:]
	if pv.pathRow != nil && len(rest) > 0 && rest[0] == pv.pathRow {
		rest = rest[1:]
	}
	if on {
		pv.navRow.Children = pv.navRow.Children[:len(pv.navRow.Children)-2]
		pv.pathRow = ui.HBox(5, pv.path, pv.goB)
		pv.pathRow.Align = ui.AlignCenter
		pv.inner.Children = append([]ui.Widget{pv.navRow, pv.pathRow}, rest...)
		return
	}
	pv.navRow.Children = append(pv.navRow.Children, pv.path, pv.goB)
	pv.pathRow = nil
	pv.inner.Children = append([]ui.Widget{pv.navRow}, rest...)
}

// rbPaneCompactW is the pane width under which the path gets its own row,
// so it keeps room for a path.
const rbPaneCompactW = 470

func (pv *rbPaneView) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	pv.setCompact(pv.forceCompact || avail.W < rbPaneCompactW)
	return pv.Box.Measure(x, avail)
}

func (pv *rbPaneView) Layout(x *ui.Ctx, r ui.Rect) {
	pv.setCompact(pv.forceCompact || r.W < rbPaneCompactW)
	pv.Box.Layout(x, r)
}

func newRBPaneView(v *rbView, p *rbPane) *rbPaneView {
	pv := &rbPaneView{v: v, p: p}
	pv.Axis, pv.Gap, pv.Align = ui.AxisColumn, 6, ui.AlignStretch
	c := v.c
	title := "This computer"
	if p.side == "remote" {
		title = "Remote " + c.proto() + " server"
	}
	pv.count = ui.Text("0 items", 10, ui.WeightNormal, ui.ToneMuted)
	heading := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(7, 9), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, ui.Text(title, 12, ui.WeightBold, ui.ToneText), ui.Spacer(), pv.count)
	heading.Align = ui.AlignCenter
	nav := func(icon, label, how string) *ui.Button {
		b := ui.NewButton("", icon, ui.BtnGhost, func() { pv.nav(how) })
		b.Small = true
		b.Label, b.Tooltip = label, label
		return b
	}
	root := ui.NewButton("/", "", ui.BtnGhost, func() { pv.nav("root") })
	root.Small = true
	root.Label, root.Tooltip = "Root directory", "Root directory"
	pv.path = ui.NewTextField("", nil)
	pv.path.Mono, pv.path.Clear = true, true
	pv.path.Label = title + " folder path"
	pv.path.FontSize, pv.path.Height = 12, 32
	pv.path.Grow = 1
	pv.path.OnEnter = func() { pv.nav("go") }
	p.paths = append(p.paths, pv.path)
	goB := ui.NewButton("Go", "", ui.BtnGhost, func() { pv.nav("go") })
	goB.Small = true
	pv.goB = goB
	navRow := ui.HBox(5, nav("arrowLeft", "Back", "back"), nav("arrowRight", "Forward", "forward"), nav("arrowUp", "Parent folder", "up"), nav("home", "Home directory", "home"), root, nav("refresh", "Refresh", "refresh"), pv.path, goB)
	navRow.Align = ui.AlignCenter
	pv.navRow = navRow
	pv.crumbs = ui.HBox(4)
	pv.crumbs.Wrap = true
	pv.crumbs.Align = ui.AlignCenter
	pv.hint = para("", 12, ui.ToneText)
	pv.hintB = styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Border: t.Border, BorderW: 1, Radius: 6, Padding: ui.Sym(7, 9)}
	}, pv.hint)
	pv.hint.Grow = 1
	pv.filter = ui.NewTextField("Filter names...", func(s string) {
		p.filter = s
		pv.list.offset = 0
		pv.update()
	})
	pv.filter.Clear = true
	pv.filter.Label = "Filter " + title + " files"
	pv.filter.FontSize, pv.filter.Height = 12, 30
	pv.list = &fileList{pane: p}
	pv.list.Focusable, pv.list.Grow = true, 1
	pv.list.Label = title + " file list"
	pv.list.OnOpen = func(e rbEntry) {
		if e.Directory {
			c.load(p.side, e.Path, false)
		} else {
			c.active = p.side
			c.preview()
		}
	}
	pv.list.OnMenu = func(at ui.Rect) { v.menu(p.side, at) }
	pv.list.DragOut = func(at ui.Point) *explorerOut { return c.dragOut(p.side, at) }
	pv.list.OnSelect = func() { c.active = p.side; pv.update() }
	pv.list.OnKey = func(k ui.Key, ctrl bool) bool {
		c.active = p.side
		switch {
		case k == ui.KeyF2:
			v.renameDialog()
		case k == ui.KeyDelete:
			v.deleteDialog()
		case k == ui.KeyBack:
			pv.nav("up")
		case k == ui.KeyF5:
			pv.nav("refresh")
		case ctrl && k == ui.KeyC:
			v.copyFiles()
		case ctrl && k == ui.KeyV:
			c.paste()
		default:
			return false
		}
		return true
	}
	p.lists = append(p.lists, pv.list)
	foot := para("Right-click for actions · Files and folders · F2 rename · Delete removes · Ctrl+C / Ctrl+V copy", 10, ui.ToneMuted)
	listBox := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Border: t.Border, BorderW: 1, Radius: 6}
	}, pv.list)
	listBox.Align = ui.AlignStretch
	listBox.Grow = 1
	inner := ui.VBox(6, navRow, pv.crumbs)
	pv.inner = inner
	if p.side == "remote" {
		inner.Children = append(inner.Children, pv.hintB)
	}
	inner.Children = append(inner.Children, pv.filter)
	inner.Style.Padding = ui.Sym(6, 6)
	inner.Align = ui.AlignStretch
	pv.drives = ui.HBox(5)
	pv.drives.Wrap = true
	pv.drives.Style.Padding = ui.Insets{Top: 6, Left: 6, Right: 6}
	pv.drives.Label = "Local drives and mounted volumes"
	frame := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel, Border: t.Border, BorderW: 1, Radius: 8}
	})
	frame.Align = ui.AlignStretch
	frame.Grow = 1
	if p.side == "local" {
		frame.Children = append(frame.Children, pv.drives)
	}
	listWrap := ui.VBox(4, listBox, foot)
	listWrap.Style.Padding = ui.Insets{Left: 6, Right: 6, Bottom: 6}
	listWrap.Align = ui.AlignStretch
	listWrap.Grow = 1
	frame.Children = append(frame.Children, heading, inner, listWrap)
	pv.Children = []ui.Widget{frame}
	return pv
}

func (pv *rbPaneView) nav(how string) {
	c, p := pv.v.c, pv.p
	if c.busy {
		c.setNote("Finish or cancel the current operation before changing folders.", "info")
		return
	}
	if p.side == "remote" && !c.connected {
		return
	}
	switch how {
	case "home":
		c.load(p.side, p.home, false)
	case "root":
		loc := "/"
		if p.side == "local" && len(p.path) >= 3 && p.path[1] == ':' {
			loc = p.path[:3]
		}
		c.load(p.side, loc, false)
	case "go":
		c.load(p.side, pv.path.Value, false)
	case "refresh":
		c.load(p.side, p.path, true)
	case "up":
		parent := p.parent
		if parent == "" {
			parent = rbDirname(p.path, p.side)
		}
		c.load(p.side, parent, false)
	case "back":
		if p.index > 0 {
			p.index--
			c.load(p.side, p.history[p.index], true)
		}
	case "forward":
		if p.index < len(p.history)-1 {
			p.index++
			c.load(p.side, p.history[p.index], true)
		}
	}
}

// update redraws the pane's counts, drives, breadcrumbs and hint.
func (pv *rbPaneView) update() {
	c, p := pv.v.c, pv.p
	n := len(p.entries)
	pv.count.Text = map[bool]string{true: "1 item", false: itoa(n) + " items"}[n == 1]
	if sel := len(p.chosen()); sel > 0 {
		pv.count.Text += " · " + itoa(sel) + " selected"
	}
	pv.list.empty = ""
	if p.side == "remote" && !c.connected {
		pv.list.empty = p.message
		if pv.list.empty == "" {
			pv.list.empty = "Connect to a server to browse its files."
		}
		p.entries = nil
	} else if p.loading || (!p.loaded && p.message != "") {
		pv.list.empty = p.message
	}
	if p.side == "local" {
		var items []ui.Widget
		for _, d := range p.drives {
			d := d
			label := d.Path
			if d.Label != "" {
				label = strings.TrimRight(d.Path, "\\/") + " " + d.Label
			}
			kind := ui.BtnGhost
			if strings.HasPrefix(strings.ToLower(p.path), strings.ToLower(strings.TrimRight(d.Path, "\\/"))) {
				kind = ui.BtnPrimary
			}
			b := ui.NewButton(label, "", kind, func() { c.load("local", d.Path, false) })
			b.Small = true
			items = append(items, b)
		}
		pv.drives.Children = items
		pv.drives.Hidden = len(items) == 0
	}
	// Breadcrumbs (transfer-breadcrumbs).
	var crumbs []ui.Widget
	path := strings.ReplaceAll(p.path, "\\", "/")
	parts := []string{}
	for _, s := range strings.Split(path, "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	cur := ""
	if strings.HasPrefix(path, "/") {
		cur = "/"
		b := ui.NewButton("/", "", ui.BtnGhost, func() { c.load(p.side, "/", false) })
		b.Small = true
		crumbs = append(crumbs, b)
	}
	sep := "/"
	if p.side == "local" && strings.Contains(p.path, "\\") {
		sep = "\\"
	}
	for i, part := range parts {
		if cur != "" && !strings.HasSuffix(cur, "/") && !strings.HasSuffix(cur, "\\") {
			cur += sep
		}
		cur += part
		target := cur
		if len(target) == 2 && target[1] == ':' {
			target += sep
		}
		if i > 0 || strings.HasPrefix(path, "/") {
			crumbs = append(crumbs, ui.Text("/", 11, ui.WeightNormal, ui.ToneMuted))
		}
		b := ui.NewButton(part, "", ui.BtnGhost, func() { c.load(p.side, target, false) })
		b.Small = true
		crumbs = append(crumbs, b)
	}
	pv.crumbs.Children = crumbs
	pv.crumbs.Hidden = len(crumbs) == 0
	if p.side == "remote" {
		if c.connected {
			pv.hint.Text = "Upload files to remote " + c.cfg.Host + " — " + p.path + " (confirmation required; files and folders)"
		} else {
			pv.hint.Text = "Connect before dropping files. Every drop requires upload confirmation."
		}
	}
}

func itoa(n int) string { return groupInt(int64(n)) }

// ---- dragBar: a separator dragged with the mouse or the arrow keys ----

type dragBar struct {
	ui.Node
	vertical bool
	label    string
	tooltip  string
	step     float64
	start    func() float64
	onDrag   func(start, delta float64)
	reset    func()
	dragging bool
	from     float64
	origin   float64
}

func (d *dragBar) Measure(*ui.Ctx, ui.Size) ui.Size {
	if d.vertical {
		return ui.Size{W: 6, H: 20}
	}
	return ui.Size{W: 20, H: 6}
}
func (d *dragBar) Layout(_ *ui.Ctx, r ui.Rect) {
	d.Bounds = r
	d.Focusable = true
	d.Label, d.Tooltip = d.label, d.tooltip
	if d.vertical {
		d.Cursor = ui.CursorResizeEW
	} else {
		d.Cursor = ui.CursorResizeNS
	}
}
func (d *dragBar) Paint(x *ui.Ctx, c ui.Canvas) {
	col := x.Theme.Line
	if d.dragging || x.Hovered(d) || x.FocusVisible(d) {
		col = x.Theme.Accent
	}
	r := d.Bounds
	if d.vertical {
		c.FillRoundRect(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y + r.H/2 - 14, W: 2, H: 28}, 1, col)
	} else {
		c.FillRoundRect(ui.Rect{X: r.X + r.W/2 - 20, Y: r.Y + r.H/2 - 1, W: 40, H: 2}, 1, col)
	}
}
func (d *dragBar) pos(p ui.Point) float64 {
	if d.vertical {
		return p.X
	}
	return p.Y
}
func (d *dragBar) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		x.Focus(d)
		if e.Clicks >= 2 {
			d.reset()
			return true
		}
		x.Capture(d)
		d.dragging, d.from, d.origin = true, d.pos(e.Pos), d.start()
		return true
	case ui.MouseMove:
		if d.dragging {
			d.onDrag(d.origin, d.pos(e.Pos)-d.from)
		}
		return true
	case ui.MouseUp:
		d.dragging = false
		x.Invalidate()
		return true
	case ui.KeyDown:
		step := d.step
		if step == 0 {
			step = 20
		}
		if e.Shift() {
			step *= 4
		}
		switch e.Key {
		case ui.KeyArrowLeft, ui.KeyArrowUp:
			d.onDrag(d.start(), -step*d.scale())
		case ui.KeyArrowRight, ui.KeyArrowDown:
			d.onDrag(d.start(), step*d.scale())
		case ui.KeyHome, ui.KeyEnter:
			d.reset()
		default:
			return false
		}
		return true
	}
	return false
}

// scale turns a key step in percent into pixels for the column splitter.
func (d *dragBar) scale() float64 {
	if d.step != 0 && d.step < 5 {
		return 10
	}
	return 1
}
