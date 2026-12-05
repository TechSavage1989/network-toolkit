package tools

import (
	"math"
	"sort"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// Search tools and commands (Ctrl+Shift+P) and Keyboard shortcuts and help
// (F1): ux-command-palette.js. Commands are a view over existing controls.

var paletteGroups = map[string]string{"overview": "Home", "profiles": "Home", "reports": "Home",
	"quick": "Diagnose", "ping": "Diagnose", "trace": "Diagnose", "dns": "Diagnose", "smtp": "Diagnose",
	"tcp": "Diagnose", "http": "Diagnose", "tls": "Diagnose", "identify": "Diagnose", "discover": "Diagnose",
	"monitor": "Diagnose", "capture": "Diagnose", "speedtest": "Diagnose", "terminal": "Connect", "wol": "Connect",
	"sftp": "Transfer", "ftp": "Transfer", "tftp": "Transfer",
	"local": "Configure", "hosts": "Configure", "subnet": "Configure", "editor": "Configure"}

func paletteNavGroup(id string) string {
	switch id {
	case "quick", "ping", "trace", "dns", "tcp", "monitor", "identify":
		return "target"
	case "http", "tls":
		return "web"
	case "sftp", "ftp", "tftp":
		return "transfer"
	case "hosts":
		return "local"
	}
	return id
}

var paletteAliases = [][4]string{
	{"quick", "Device check", "quick check name resolution reachability ports", "Test a target"},
	{"ping", "Ping", "icmp echo latency packet loss", "Test a target"},
	{"trace", "Trace route", "traceroute tracert network hops path", "Test a target"},
	{"dns", "DNS lookup", "dns records nslookup dig resolve", "Test a target"},
	{"tcp", "TCP ports", "port check scan open closed", "Test a target"},
	{"monitor", "Connection monitor", "continuous ping tcp chart uptime", "Test a target"},
	{"identify", "Device details", "mac address model vendor upnp hostname", "Test a target"},
	{"http", "HTTP check", "web request status headers redirects", "Test a website"},
	{"tls", "TLS certificate", "ssl https certificate expiry trust", "Test a website"},
	{"hosts", "Hosts file", "hosts file hostname mapping local network", "Local network"},
	{"sftp", "SFTP", "ssh file browser transfer", "File Transfer"},
	{"ftp", "FTP / FTPS", "ftps file transfer", "File Transfer"},
	{"tftp", "TFTP", "tftp file transfer firmware config backup", "File Transfer"},
}

var paletteHelp = [][3]string{
	{"Application", "Ctrl+Shift+P", "Search tools and commands"}, {"Application", "F1", "Open this help sheet"}, {"Application", "Ctrl+Shift+T", "Reopen an eligible recently closed tab"},
	{"Text Editor", "Ctrl+N", "New document"}, {"Text Editor", "Alt+Shift+Left / Right", "Reorder a document tab"},
	{"Text Editor", "Ctrl+F / Ctrl+H / Ctrl+M", "Open the Find window on Find, Replace or Mark"},
	{"Text Editor", "F3 / Shift+F3", "Find the next / previous match"},
	{"Text Editor", "Ctrl+F2", "Bookmark the line of the cursor, or remove its bookmark"},
	{"Text Editor", "F2 / Shift+F2", "Go to the next / previous bookmark"},
	{"Text Editor", "Shift+F10", "Open the document tab menu"},
	{"Text Editor", "Ctrl+Shift+U / Ctrl+U", "Change the selection or the document to UPPERCASE / lowercase"},
	{"Text Editor", "Ctrl+J / Ctrl+Shift+L", "Join lines / Split lines at a text"},
	{"Text Editor", "Ctrl+Shift+B", "Base64 decode the selection or the document"},
	{"Text Editor", "More > Document map", "Show a miniature of the whole document at the right edge; click or drag in it to move. Drag its left edge to widen it: wide enough, a short document shows its text"},
	{"Text Editor", "Documents (sidebar)", "List the open documents; Up / Down and Enter switch, Shift+F10 opens the tab menu"},
	{"Text Editor", "More > Document list / Connections / Files", "Show or remove Docs, Connect or Files on the sidebar rail; with all three off there is no sidebar"},
	{"Text Editor", "Docs / Connect / Files (sidebar rail)", "Open that panel of the editor sidebar; the open one closes the sidebar. Up / Down move between them"},
	{"Text Editor", "More > Toolbar buttons", "Show the toolbar buttons as icons or as text"},
	{"Terminal", "Alt+Shift+Left / Right", "Reorder a terminal tab"},
	{"Terminal", "Shift+F10", "Open the terminal tab menu"},
	{"Terminal", "Ctrl+Shift+F", "Show or hide Find in terminal output"},
	{"File browser", "F2", "Rename selected file"}, {"File browser", "Ctrl / Shift+click", "Select multiple files"},
	{"Panels", "Enter or Space on divider", "Collapse or restore a sidebar"},
	{"Panels", "Arrow keys on divider", "Resize a panel"},
}

func (e *env) paletteCatalog() []app.Command {
	var out []app.Command
	listed := map[string]bool{}
	for _, g := range app.Navigation {
		for _, it := range g.Items {
			id := it.ID
			kw := id
			switch {
			case paletteNavGroup(id) == "transfer":
				kw = "sftp ftp ftps tftp file transfer ssh file browser"
			case paletteNavGroup(id) == "target":
				kw = "test a target device check ping trace route traceroute dns lookup tcp ports connection monitor device details"
			case paletteNavGroup(id) == "web":
				kw = "test a website http check tls certificate https ssl"
			case id == "local":
				kw = "local network adapters ipconfig routes arp connections wifi hosts file"
			}
			listed[strings.ToLower(it.Name)] = true
			out = append(out, app.Command{Label: it.Name, Group: orText(paletteGroups[id], "Tools"), Keywords: kw, Run: func() { e.shell.Show(id) }})
		}
	}
	for _, a := range paletteAliases {
		a := a
		if listed[strings.ToLower(a[1])] {
			continue
		}
		out = append(out, app.Command{Label: a[1], Group: orText(paletteGroups[a[0]], "Tools"), Keywords: a[2] + " " + strings.ToLower(a[3]), Run: func() {
			if a[0] == "sftp" {
				e.app.State.Set("fileTransferProtocol", "sftp")
			}
			e.navigate(a[0])
		}})
	}
	out = append(out,
		app.Command{Label: "Keyboard shortcuts and help", Group: "Application", Shortcut: "F1", Run: func() { e.openPalette("help") }},
		app.Command{Label: "Search tools and commands", Group: "Application", Shortcut: "Ctrl+Shift+P", Run: func() { e.openPalette("commands") }},
		app.Command{Label: "App settings", Group: "Application", Run: func() { e.openAppSettings("") }},
		app.Command{Label: "Update settings / Check for updates", Group: "Application", Keywords: "update manually", Run: func() { e.openAppSettings("updates") }},
		app.Command{Label: "Switch light/dark theme", Group: "Application", Run: func() {
			if e.shell.OnTheme != nil {
				e.shell.OnTheme()
			}
		}},
	)
	out = append(out, e.shell.Commands()...)
	return append(out, e.pageButtons()...)
}

// pageButtons are the shown page's visible buttons ("Current tool actions").
func (e *env) pageButtons() []app.Command {
	var out []app.Command
	seen := map[string]bool{}
	skip := map[string]bool{"cancel": true, "done": true, "close dialog": true, "yes": true, "no": true}
	ui.Walk(e.shell.PageContent(), func(w ui.Widget) bool {
		var label, short string
		var run func()
		switch b := w.(type) {
		case *xbtn:
			if b.Disabled || b.OnClick == nil {
				return true
			}
			label, run = orText(b.Label, orText(b.Tooltip, b.Text)), b.OnClick
		case *ui.Button:
			if b.Disabled || b.OnClick == nil {
				return true
			}
			label, run = orText(b.Label, orText(b.Tooltip, b.Text)), b.OnClick
		case *ui.IconButton:
			if b.OnClick == nil {
				return true
			}
			label, run = orText(b.Label, b.Tooltip), b.OnClick
		default:
			return true
		}
		label = strings.Join(strings.Fields(label), " ")
		if label == "" || len(label) > 85 || skip[strings.ToLower(label)] || seen[label] {
			return true
		}
		seen[label] = true
		out = append(out, app.Command{Label: label, Group: "Current tool actions", Shortcut: short, Run: run})
		return true
	})
	return out
}

func paletteRank(c app.Command, words []string) int {
	target := strings.ToLower(c.Label + " " + c.Keywords + " " + c.Group + " " + c.Shortcut)
	for _, w := range words {
		if !strings.Contains(target, w) {
			return -1
		}
	}
	name, q := strings.ToLower(c.Label), strings.Join(words, " ")
	switch {
	case name == q:
		return 0
	case strings.HasPrefix(name, q):
		return 1
	case strings.HasPrefix(target, q):
		return 2
	}
	return 3
}

type paletteState struct {
	dlg      *ui.Dialog
	mode     string
	input    *ui.TextField
	list     *ui.Box
	scroll   *ui.Scroll
	items    []app.Command
	rows     []*ui.Box
	selected int
}

var openPalette *paletteState

// paletteKeys passes Up, Down and Enter of the search field to the list.
type paletteKeys struct {
	*ui.Box
	p *paletteState
}

func (k *paletteKeys) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind != ui.KeyDown || k.p.mode != "commands" {
		return false
	}
	switch e.Key {
	case ui.KeyArrowDown, ui.KeyArrowUp:
		n := len(k.p.items)
		if n == 0 {
			return true
		}
		step := 1
		if e.Key == ui.KeyArrowUp {
			step = -1
		}
		k.p.selected = (k.p.selected + step + n) % n
		if r := k.p.rows[k.p.selected]; r != nil {
			k.p.scroll.ScrollTo(x, r.Bounds.Y-k.p.list.Bounds.Y, r.Bounds.Y-k.p.list.Bounds.Y+r.Bounds.H)
		}
		x.Invalidate()
		return true
	}
	return false
}

func (e *env) openPalette(mode string) {
	if lastCtx == nil {
		return
	}
	if p := openPalette; p != nil {
		if p.mode == mode {
			if p.input != nil {
				lastCtx.Focus(p.input)
			}
			return
		}
		p.dlg.Close()
	}
	// The palette never opens over another dialog.
	for _, o := range lastCtx.UI.Overlays() {
		if _, ok := o.Widget.(*ui.Dialog); ok {
			return
		}
	}
	p := &paletteState{mode: mode}
	openPalette = p
	title := onOff(mode == "help", "Keyboard shortcuts and help", "Search tools and commands")
	var body ui.Widget
	if mode == "commands" {
		p.input = ui.NewTextField("Find a tool or action…", func(string) { p.selected = 0; e.renderPalette() })
		p.input.Height, p.input.FontSize, p.input.Clear = 46, 14, true
		p.input.Label = "Search tools and actions"
		p.input.OnEnter = func() {
			if p.selected < len(p.items) {
				e.runCommand(p.items[p.selected])
			}
		}
		p.list = stack(2)
		p.scroll = ui.NewScroll(p.list)
		p.scroll.MaxH = 490
		footer := ui.Text("Arrow keys to choose • Enter to open • Esc to close", 11, ui.WeightNormal, ui.ToneMuted)
		fb := stack(0, footer)
		fb.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(10, 18), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
		}
		in := stack(0, p.input)
		in.Style.Padding = ui.Sym(15, 15)
		sc := stack(0, p.scroll)
		sc.Style.Padding = ui.Insets{Top: 3, Right: 12, Bottom: 12, Left: 12}
		body = &paletteKeys{Box: stack(0, in, sc, fb), p: p}
		e.renderPalette()
	} else {
		intro := &ui.Label{Text: "Use the menus and visible action buttons if you prefer not to use shortcuts. Terminal keystrokes are reserved for the connected device while its console is focused.", Size: 12, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5}
		list := stack(0)
		rows := make([]app.HelpRow, 0, len(paletteHelp))
		for _, r := range paletteHelp {
			rows = append(rows, app.HelpRow{Group: r[0], Keys: r[1], Text: r[2]})
		}
		for _, r := range append(rows, app.HelpRows()...) {
			desc := &ui.Label{Text: r.Group + " · " + r.Text, Size: 12, Tone: ui.ToneText, Wrap: true, LineHeight: 1.45}
			text := stack(0, desc)
			row := &settingRowW{text: text, control: kbd(r.Keys), padY: 11, center: true}
			row.Children = []ui.Widget{text, row.control}
			list.Children = append(list.Children, row)
		}
		sc := ui.NewScroll(list)
		sc.MaxH = 530
		welcome := smallBtn("Show welcome and quick starts", "", "ghost", func() {
			p.dlg.Close()
			if e.shell.OnWelcome != nil {
				e.shell.OnWelcome()
			}
		})
		b := stack(10, intro, sc)
		if e.shell.OnWelcome != nil {
			b.Children = append(b.Children, ui.HBox(0, welcome))
		}
		b.Style.Padding = ui.Sym(14, 18)
		body = b
	}
	p.dlg = ui.NewDialog(title, body)
	p.dlg.Width = 640
	p.dlg.SetPadding(ui.Insets{}, ui.Insets{})
	// .ux-command-overlay: padding-top clamp(34px, 9vh, 100px); a 17 px
	// title in a 16/18 px header with a bordered Close button.
	p.dlg.Top = func(h float64) float64 { return math.Max(34, math.Min(100, h*0.09)) }
	p.dlg.HeadH, p.dlg.TitleSize, p.dlg.PadX = 66, 17, 18
	p.dlg.UseCloseText("Close")
	p.dlg.OnClose = func() {
		if openPalette == p {
			openPalette = nil
		}
	}
	p.dlg.Show(lastCtx)
	if p.input != nil {
		lastCtx.Focus(p.input)
	}
}

func kbd(text string) ui.Widget {
	l := ui.Text(text, 11, ui.WeightNormal, ui.ToneText)
	l.Mono = true
	b := ui.HBox(0, l)
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(3, 7), Border: x.Theme.Border, BorderW: 1, Radius: 5, Background: x.Theme.Panel2}
	}
	return b
}

func (e *env) runCommand(c app.Command) {
	if openPalette != nil {
		openPalette.dlg.Close()
	}
	if c.Run != nil {
		c.Run()
	}
}

func (e *env) renderPalette() {
	p := openPalette
	if p == nil || p.mode != "commands" {
		return
	}
	words := strings.Fields(strings.ToLower(p.input.Value))
	type ranked struct {
		c app.Command
		r int
	}
	var all []ranked
	for _, c := range e.paletteCatalog() {
		if r := paletteRank(c, words); r >= 0 {
			all = append(all, ranked{c, r})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].r != all[j].r {
			return all[i].r < all[j].r
		}
		if all[i].c.Group != all[j].c.Group {
			return all[i].c.Group < all[j].c.Group
		}
		return all[i].c.Label < all[j].c.Label
	})
	if len(all) > 80 {
		all = all[:80]
	}
	p.items, p.rows = nil, nil
	p.list.Children = nil
	if p.selected >= len(all) {
		p.selected = len(all) - 1
	}
	if p.selected < 0 {
		p.selected = 0
	}
	if len(all) == 0 {
		empty := &ui.Label{Text: "No matching commands. Try a tool name such as Ping, Terminal, or Reports.", Size: 12, Tone: ui.ToneMuted, Wrap: true}
		eb := stack(0, empty)
		eb.Style.Padding = ui.Sym(18, 12)
		p.list.Children = []ui.Widget{eb}
	}
	for i, it := range all {
		i, c := i, it.c
		info := stack(2, ui.Text(c.Label, 13, ui.WeightSemibold, ui.ToneText), ui.Text(c.Group, 11, ui.WeightNormal, ui.ToneMuted))
		info.Grow = 1
		row := ui.HBox(10, info)
		if c.Shortcut != "" {
			row.Children = append(row.Children, kbd(c.Shortcut))
		}
		row.Focusable, row.Cursor, row.Label = false, ui.CursorHand, c.Label
		row.StyleFn = func(x *ui.Ctx) ui.Style {
			s := ui.Style{Padding: ui.Sym(10, 12), Radius: 7, BorderW: 1, Border: ui.Transparent}
			if x.Hovered(row) && p.selected != i {
				p.selected = i
				x.Invalidate()
			}
			if p.selected == i {
				s.Border, s.Background = x.Theme.Border, x.Theme.Hover
			}
			return s
		}
		row.OnClick = func() { e.runCommand(c) }
		p.items = append(p.items, c)
		p.rows = append(p.rows, row)
		p.list.Children = append(p.list.Children, row)
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}
