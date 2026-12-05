package tools

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// Entry tools (entryContextHTML, openDeviceTools, deviceConnectionLaunch,
// connectDeviceTerminal and openProbeDetails in index.html): the
// right-click menu of an entry, the "Tools" dialog and a discovery row's
// recorded probes.

// launchInfo is deviceConnectionLaunch's answer.
type launchInfo struct {
	protocol, label, host, target, reason string
	port                                  int
	ok                                    bool
}

var launchNames = map[string]string{"http": "Open HTTP", "https": "Open HTTPS", "rdp": "Remote Desktop (RDP)"}
var launchKnown = map[string][]int{"http": {80, 8080, 8000, 8008, 8888}, "https": {443, 8443, 9443}, "rdp": {3389}}

func (en entry) launch(protocol string) launchInfo {
	host := en.Host
	l := launchInfo{protocol: protocol, label: launchNames[protocol], host: host, port: launchKnown[protocol][0]}
	switch {
	case host == "":
		l.reason = orText(en.Unavailable, "This entry does not identify one usable device.")
		return l
	case strings.Contains(host, "%"):
		l.reason = "Opening clients with a scoped IPv6 address is not supported. Choose an unscoped address for this device."
		return l
	}
	if a, err := netip.ParseAddr(host); err == nil {
		bad := false
		if a.Unmap().Is4() {
			b := a.Unmap().As4()
			bad = a.Unmap().IsUnspecified() || b == [4]byte{255, 255, 255, 255} || b[0]>>4 == 14
		} else {
			bad = a.As16()[0] == 255
		}
		if bad {
			l.reason = "Choose one device address. Unspecified, multicast and broadcast addresses cannot open a device connection."
			return l
		}
	}
	if strings.HasPrefix(strings.ToLower(en.Protocol), "udp") {
		l.reason = "This row reports a UDP endpoint. These connection actions use TCP."
		return l
	}
	selectedPort := en.Port
	terminal := en.SourceTool == "terminal" || en.SourceTool == "terminal-profile"
	selected := !terminal && selectedPort != 0 && (en.URL != "" || oneOf(en.SourceTool, "tcp", "connections", "http", "tls") ||
		oneOf(en.Role, "Remote endpoint", "Local endpoint", "TCP port result", "SRV record target", "HTTP endpoint", "Recorded TCP probe"))
	open := map[int]bool{}
	for _, p := range en.OpenPorts {
		open[p] = true
	}
	if ports, ok := field(en.rec, "ports").([]jv); ok {
		for _, p := range ports {
			if fieldStr(p, "state") == "open" {
				if n, ok := numberOf(field(p, "port")); ok {
					open[int(n)] = true
				}
			}
		}
	}
	if selected {
		l.port = selectedPort
	} else {
		for _, p := range launchKnown[protocol] {
			if open[p] {
				l.port = p
				break
			}
		}
	}
	authority := host
	if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}
	authority += ":" + itoa(l.port)
	l.target = authority
	if protocol != "rdp" {
		l.target = protocol + "://" + authority + "/"
	}
	l.ok = true
	return l
}

func oneOf(v string, list ...string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

// statusFlag is /api/status's boolean member.
func (e *env) statusFlag(key string) bool {
	var v bool
	if raw, ok := e.app.Status[key]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

// launchAllowed is the connection buttons' disabled state and its reason.
func (e *env) launchAllowed(l launchInfo) (bool, string) {
	switch {
	case !l.ok:
		return false, l.reason
	case !e.app.Jobs.Online():
		return false, "Open the executable to launch a connection."
	case !e.statusFlag("connectionLaunchAvailable"):
		return false, "Opening browser and Remote Desktop connections is available in the Windows application."
	}
	if l.protocol == "rdp" {
		return true, "Open Windows Remote Desktop for " + l.target
	}
	return true, "Open the default browser at " + l.target
}

var connectionOpenBusy = map[string]bool{}

// openConnection is openDeviceConnection: POST /api/connections/open.
func (e *env) openConnection(en entry, protocol string) {
	l := en.launch(protocol)
	if ok, reason := e.launchAllowed(l); !ok {
		e.toast(reason, "error")
		return
	}
	key := protocol + "|" + l.host + "|" + itoa(l.port)
	if connectionOpenBusy[key] {
		return
	}
	connectionOpenBusy[key] = true
	app.Go(e.shell, func() (struct{}, error) {
		return struct{}{}, e.app.Engine.Post(context.Background(), "/api/connections/open", map[string]any{"protocol": protocol, "host": l.host, "port": l.port}, nil)
	}, func(_ struct{}, err error) {
		delete(connectionOpenBusy, key)
		if err != nil {
			e.toast("Could not open the connection: "+err.Error(), "error")
			return
		}
		e.toast("Open request sent for "+l.target, "")
	})
}

// terminalRequest is terminalConfigForDevice.
func (en entry) terminalRequest(kind string) app.TerminalRequest {
	has := func(p int) bool {
		for _, x := range en.OpenPorts {
			if x == p {
				return true
			}
		}
		return false
	}
	port := en.Port
	if port == 0 {
		switch {
		case kind == "ssh" && !has(22) && has(2222):
			port = 2222
		case kind == "ssh":
			port = 22
		case !has(23) && has(2323):
			port = 2323
		default:
			port = 23
		}
	}
	return app.TerminalRequest{Type: kind, Host: en.Host, Port: port, SSHCompatibility: "auto", AutoContinueNotices: kind == "ssh"}
}

// connectTerminal is connectDeviceTerminal: the Terminal page with its
// connection form prefilled. It never connects.
func (e *env) connectTerminal(en entry, kind string) {
	if ok, reason := en.applicable(kind); !ok {
		e.toast(reason, "error")
		return
	}
	if app.OpenTerminalConnect == nil {
		e.navigate("terminal")
		return
	}
	if e.closeEntryDialog != nil {
		e.closeEntryDialog()
	}
	app.OpenTerminalConnect(e.shell, en.terminalRequest(kind))
}

// terminalWindowAllowed is the Separate terminal window item's state.
func (e *env) terminalWindowAllowed(en entry) bool {
	ok, _ := en.applicable("ssh")
	return ok && e.app.Jobs.Online() && e.statusFlag("terminalWindowAvailable") && app.OpenTerminalWindow != nil
}

func (e *env) separateTerminal(en entry) {
	if e.terminalWindowAllowed(en) {
		app.OpenTerminalWindow(e.shell, en.terminalRequest("ssh"))
	}
}

// endpointText is host[:port] (bracketed IPv6), or "".
func (en entry) endpointText() string {
	if en.Host == "" {
		return ""
	}
	h := en.Host
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if en.Port != 0 {
		h += ":" + itoa(en.Port)
	}
	return h
}

// openEntryTools is openEntryContextMenu: the entry's menu at anchor.
func (e *env) openEntryTools(x *ui.Ctx, anchor ui.Rect, en entry) {
	online := e.app.Jobs.Online()
	run := func(tool, title string) ui.MenuItem {
		ok, _ := en.applicable(tool)
		return ui.MenuItem{Text: title, Disabled: !ok || !online, Action: func() { e.followup(en, tool) }}
	}
	ip := usableDeviceAddress(en.Host)
	dns := "Look up DNS"
	if ip != "" {
		dns = "Look up reverse DNS"
	}
	tcp := "Test TCP ports"
	onPort := ""
	if en.Port != 0 {
		tcp = "Test TCP port " + itoa(en.Port)
		onPort = " on port " + itoa(en.Port)
	}
	copyItem := func(title, value string) ui.MenuItem {
		return ui.MenuItem{Text: title, Disabled: value == "", Action: func() { e.copyText(value) }}
	}
	role := orText(en.Role, "Device tools")
	if en.Protocol != "" {
		role += " · " + strings.ToUpper(en.Protocol)
	}
	items := []ui.MenuItem{{Title: true, Text: orText(en.endpointText(), orText(en.Raw, "Entry")), Sub: role}}
	for _, p := range []string{"http", "https", "rdp"} {
		p := p
		l := en.launch(p)
		ok, _ := e.launchAllowed(l)
		items = append(items, ui.MenuItem{Text: l.label, Sub: orText(l.target, l.reason), Disabled: !ok || connectionOpenBusy[p+"|"+l.host+"|"+itoa(l.port)],
			Action: func() { e.openConnection(en, p) }})
	}
	sshOK, _ := en.applicable("ssh")
	telOK, _ := en.applicable("telnet")
	items = append(items, ui.MenuItem{Divider: true},
		ui.MenuItem{Text: "SSH connect" + onPort, Disabled: !sshOK || !online, Action: func() { e.connectTerminal(en, "ssh") }},
		ui.MenuItem{Text: "Telnet connect" + onPort, Disabled: !telOK || !online, Action: func() { e.connectTerminal(en, "telnet") }},
		ui.MenuItem{Text: "Separate terminal window", Disabled: !e.terminalWindowAllowed(en), Action: func() { e.separateTerminal(en) }},
		ui.MenuItem{Divider: true},
		run("quick", "Run device check"),
		run("ping", "Run ping"),
		run("trace", "Run traceroute"),
		run("dns", dns),
		run("tcp", tcp),
		run("http", "HTTP check"),
		run("tls", "TLS check"),
		ui.MenuItem{Divider: true},
		copyItem("Copy IP address", ip),
		copyItem("Copy MAC address", en.MAC),
		copyItem("Copy endpoint", orText(en.endpointText(), en.Raw)),
	)
	if en.probes != nil {
		items = append(items, ui.MenuItem{Text: "Recorded probe details", Action: func() { e.probeDetails(en) }})
	}
	items = append(items, ui.MenuItem{Text: "All tools and details", Action: func() { e.entryDetails(en) }})
	ui.OpenMenu(x, anchor, items, 220)
}

// entryToolsButton is entryToolsButton: "Tools" opens the Entry tools dialog.
func (e *env) entryToolsButton(en entry) *ui.Button {
	b := ui.NewButton("Tools", "settings", ui.BtnGhost, func() { e.entryDetails(en) })
	b.Small = true
	b.Label = "Open entry tools"
	return b
}

// hostnameItems is hostnameDetailsHTML.
func hostnameItems(rec *jobj) [][2]string {
	name := strings.TrimSpace(fieldStr(rec, "hostname"))
	st := fieldStr(rec, "hostnameStatus")
	v := name
	if v == "" {
		v = "Not resolved"
		if st == "disabled" {
			v = "Not requested"
		}
	}
	out := [][2]string{{"Hostname", v}}
	if hs, ok := field(rec, "hostnames").([]jv); ok {
		var more []string
		for _, h := range hs {
			if s, ok := h.(string); ok && strings.TrimSpace(s) != "" && strings.TrimSpace(s) != name {
				more = append(more, s)
			}
		}
		if len(more) > 0 {
			out = append(out, [2]string{"Additional hostnames", strings.Join(more, ", ")})
		}
	}
	if s := fieldStr(rec, "hostnameSource"); s != "" {
		out = append(out, [2]string{"Hostname source", s})
	}
	lookup := map[string]string{"resolved": "Resolved", "not_resolved": "Not resolved", "timeout": "Lookup timed out", "cancelled": "Lookup cancelled", "disabled": "Not requested"}[st]
	if lookup != "" && name == "" {
		out = append(out, [2]string{"Hostname lookup", lookup})
	}
	if s := fieldStr(rec, "hostnameNote"); s != "" {
		out = append(out, [2]string{"Hostname note", s})
	}
	return out
}

func recordModel(rec *jobj) string {
	if m := fieldStr(rec, "model"); m != "" {
		return m
	}
	var parts []string
	for _, k := range []string{"modelName", "modelNumber"} {
		if v := fieldStr(rec, k); v != "" {
			parts = append(parts, v)
		}
	}
	return orText(strings.Join(parts, " · "), "Not reported")
}

// modalH3 is a .modal h3 (13 px semibold).
func modalH3(text string) ui.Widget { return ui.Text(text, 12, ui.WeightSemibold, ui.ToneText) }

// entrySummaries and entryRuns are openDeviceTools' summaries and runs.
var entryDeviceTools = []struct{ tool, summary, run string }{
	{"identify", "Read the device model and identity", "Read details"},
	{"quick", "Name, ICMP and TCP checks", "Run device check"},
	{"ping", "Response time and packet loss", "Run ping"},
	{"tcp", "Test TCP port connections", "Test ports"},
	{"dns", "Resolve the selected hostname", "Look up DNS"},
	{"trace", "Responding hops to this device", "Run traceroute"},
	{"http", "HTTP response and headers", "HTTP check"},
	{"tls", "TLS certificate and handshake", "TLS check"},
	{"monitor", "Track reachability over time", "Start monitor"},
}

// entryDetails is openDeviceTools: the "Entry tools" dialog.
func (e *env) entryDetails(en entry) {
	if lastCtx == nil {
		return
	}
	online := e.app.Jobs.Online()
	address := en.Host
	rec := en.rec
	items := [][2]string{{"Target", orText(address, "No usable device target")}}
	items = append(items, hostnameItems(rec)...)
	if en.Port != 0 {
		items = append(items, [2]string{"Endpoint port", itoa(en.Port)})
	}
	if en.Protocol != "" {
		items = append(items, [2]string{"Endpoint protocol", strings.ToUpper(en.Protocol)})
	}
	if en.Role != "" {
		items = append(items, [2]string{"Endpoint role", en.Role})
	}
	items = append(items, [2]string{"MAC address", orText(en.MAC, "Not available")})
	if fieldStr(rec, "interface") != "" || fieldStr(rec, "interfaceName") != "" || fieldStr(rec, "interfaceDescription") != "" || field(rec, "interfaceIndex") != nil {
		items = append(items, [2]string{"Cached interface", recordedInterfaceLabel(rec)})
	}
	ports := "None reported"
	if len(en.OpenPorts) > 0 {
		var ps []string
		for _, p := range en.OpenPorts {
			ps = append(ps, itoa(p))
		}
		ports = strings.Join(ps, ", ")
	}
	items = append(items,
		[2]string{"MAC vendor assignment", macVendorLabel(en.MAC, fieldStr(rec, "macKind"), fieldStr(rec, "vendor"))},
		[2]string{"Device manufacturer", orText(fieldStr(rec, "manufacturer"), "Not reported")},
		[2]string{"Device model", recordModel(rec)},
		[2]string{"Open TCP ports", ports})
	if s := fieldStr(rec, "vendorSource"); s != "" {
		items = append(items, [2]string{"Vendor source", s})
	}
	if s := fieldStr(rec, "modelSource"); s != "" {
		items = append(items, [2]string{"Model source", s})
	}
	kids := []ui.Widget{kvGridOf(items)}

	small := func(text, icon string, fn func()) *xbtn {
		b := newXbtn(text, icon, "ghost", 11, 9, 29, fn)
		b.Gap, b.IconSz = 7, 16
		return b
	}
	ip := usableDeviceAddress(address)
	var copies []ui.Widget
	if en.probes != nil {
		copies = append(copies, small("Recorded probe details", "report", func() { e.probeDetails(en) }))
	}
	cIP := small("Copy IP", "", func() { e.copyText(ip) })
	cIP.Disabled = ip == ""
	cMAC := small("Copy MAC", "", func() { e.copyText(en.MAC) })
	cMAC.Disabled = en.MAC == ""
	copies = append(copies, cIP, cMAC, small("Copy endpoint", "", func() { e.copyText(orText(en.endpointText(), en.Raw)) }))
	row := ui.HBox(6, copies...)
	row.Wrap = true
	kids = append(kids, row)
	for _, m := range []string{en.Unavailable, fieldStr(rec, "identityError"), fieldStr(rec, "identityNote"), fieldStr(rec, "neighborNote")} {
		if m != "" {
			kids = append(kids, notice("warn", "info", "", m))
		}
	}

	// Open a connection.
	tiles := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}, {Fr: 1}}, Gap: 8}
	for _, p := range []string{"http", "https", "rdp"} {
		p := p
		l := en.launch(p)
		ok, reason := e.launchAllowed(l)
		tiles.Children = append(tiles.Children, launchTile(l, ok, reason, func() { e.openConnection(en, p) }))
	}
	conn := ui.VBox(3, modalH3("Open a connection"),
		helpLine("Launch the default browser or Windows Remote Desktop for the destination shown. These actions open a separate application."))
	conn.Align = ui.AlignStretch
	connBox := ui.VBox(10, conn, tiles)
	connBox.Align = ui.AlignStretch
	kids = append(kids, connBox)

	// Open a terminal.
	onPort := ""
	if en.Port != 0 {
		onPort = " on port " + itoa(en.Port)
	}
	sshOK, sshWhy := en.applicable("ssh")
	telOK, telWhy := en.applicable("telnet")
	ssh := newXbtn("SSH connect", "lock", "default", 11, 9, 29, func() { e.connectTerminal(en, "ssh") })
	ssh.Gap, ssh.IconSz, ssh.Disabled, ssh.Label = 7, 16, !sshOK || !online, orText(sshWhy, "SSH connect")
	tel := newXbtn("Telnet connect", "terminal", "default", 11, 9, 29, func() { e.connectTerminal(en, "telnet") })
	tel.Gap, tel.IconSz, tel.Disabled, tel.Label = 7, 16, !telOK || !online, orText(telWhy, "Telnet connect")
	win := newXbtn("Separate terminal window", "", "ghost", 11, 9, 29, func() { e.separateTerminal(en) })
	win.Disabled = !e.terminalWindowAllowed(en)
	text := ui.VBox(3, ui.Text("Open a terminal", 12, ui.WeightBold, ui.ToneText), ui.Text("Review the connection and sign in to this device"+onPort+".", 11, ui.WeightNormal, ui.ToneMuted))
	text.Grow, text.Shrink = 1, true
	btns := ui.HBox(6, ssh, tel, win)
	btns.Wrap = true
	term := ui.HBox(12, text, btns)
	term.Align = ui.AlignCenter
	term.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(13), Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	kids = append(kids, term)

	// Diagnostic source.
	cfg := &diagConfig{p: &diagPage{e: e, tool: "quick", def: diagTools["quick"]}}
	src := ui.VBox(8, modalH3("Diagnostic source"), cfg.sourceControl(),
		helpLine("This setting applies to Run actions below. Terminal sessions and external applications use their own connection routing."))
	src.Align = ui.AlignStretch
	src.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(13), Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	unsub := []func(){e.app.State.Subscribe("diagnosticSource", cfg.syncSource)}
	kids = append(kids, src, helpLine("Run actions start a diagnostic using its current settings and the source selected above. Configure prepares the target so you can review settings first."))

	// Device tools.
	tools := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 9}
	for _, t := range entryDeviceTools {
		t := t
		ok, reason := en.applicable(t.tool)
		summary := t.summary
		if t.tool == "dns" && ip != "" {
			summary = "Reverse name lookup (PTR)"
		}
		if !ok {
			summary = reason
		}
		info := diagTools[t.tool]
		head := ui.HBox(10, iconWidget(info.Icon, 17, ui.ToneAccent), ui.Text(info.Name, 11, ui.WeightBold, ui.ToneText))
		head.Align = ui.AlignCenter
		runB := newXbtn(t.run, "", "primary", 11, 9, 30, func() { e.prepareFollowup(en, t.tool, true) })
		runB.Disabled = !ok || !online
		conf := newXbtn("Configure", "", "ghost", 11, 9, 30, func() { e.prepareFollowup(en, t.tool, false) })
		conf.Disabled = !ok
		acts := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 6}
		acts.Children = []ui.Widget{runB, conf}
		actsPad := ui.VBox(0, acts)
		actsPad.Align = ui.AlignStretch
		actsPad.Style.Padding = ui.Insets{Top: 7}
		tile := ui.VBox(3, head, &ui.Label{Text: summary, Size: 10, Tone: ui.ToneMuted, Wrap: true}, actsPad)
		tile.Align = ui.AlignStretch
		tile.StyleFn = func(x *ui.Ctx) ui.Style {
			bd := x.Theme.Border
			return ui.Style{Padding: ui.Uniform(12), Background: x.Theme.Panel2, Border: bd, BorderW: 1, Radius: 8}
		}
		tools.Children = append(tools.Children, tile)
	}
	toolsPad := ui.VBox(0, tools)
	toolsPad.Align = ui.AlignStretch
	toolsPad.Style.Padding = ui.Insets{Top: 4}
	kids = append(kids, toolsPad)

	body := stack(13, kids...)
	dlg := ui.NewDialog("Entry tools: "+orText(address, orText(en.Raw, "Selected entry")), body)
	dlg.Wide = true
	e.closeEntryDialog = dlg.Close
	dlg.OnClose = func() {
		for _, u := range unsub {
			u()
		}
		e.closeEntryDialog = nil
	}
	dlg.Show(lastCtx)
}

// launchTile is a .device-open-actions button: its label over the
// destination (or the reason it is unavailable).
func launchTile(l launchInfo, ok bool, reason string, fn func()) ui.Widget {
	tone := ui.ToneText
	if !ok {
		tone = ui.ToneFaint
	}
	name := ui.Text(l.label, 11, ui.WeightSemibold, tone)
	dest := &ui.Label{Text: orText(l.target, l.reason), Size: 10, Mono: true, Tone: ui.ToneFaint, Wrap: true}
	b := ui.VBox(3, name, dest)
	b.Align = ui.AlignStretch
	b.Tooltip, b.Label = reason, l.label
	b.Disabled = !ok
	if ok {
		b.Focusable, b.Cursor = true, ui.CursorHand
		b.OnClick = fn
	}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		bd := x.Theme.Border
		bg := ui.Transparent
		if ok && x.Hovered(b) {
			bg, bd = x.Theme.Hover, x.Theme.Faint
		}
		if !ok {
			bd = bd.WithAlpha(0.45)
		}
		return ui.Style{Padding: ui.Sym(6, 10), Background: bg, Border: bd, BorderW: 1, Radius: 7}
	}
	return b
}

// probeDetails is openProbeDetails: a discovery row's recorded ICMP and
// TCP attempts.
func (e *env) probeDetails(en entry) {
	row := en.probes
	if lastCtx == nil || row == nil {
		return
	}
	if e.closeEntryDialog != nil {
		e.closeEntryDialog()
	}
	address := orText(usableDeviceAddress(row.address()), row.address())
	samples, _ := field(row.o, "samples").([]jv)
	ports, _ := field(row.o, "ports").([]jv)
	var evidence []string
	if a, ok := field(row.o, "evidence").([]jv); ok {
		for _, v := range a {
			evidence = append(evidence, jvString(v))
		}
	}
	checks := "Not recorded"
	switch field(row.o, "completed") {
	case true:
		checks = "Finished"
	case false:
		checks = "Partial / interrupted"
	}
	ev := "No response evidence recorded"
	if len(evidence) > 0 {
		ev = strings.Join(evidence, ", ")
	} else if row.b("responded") {
		ev = "Response recorded"
	}
	open := "None recorded"
	if op := row.openPorts(); len(op) > 0 {
		var ps []string
		for _, p := range op {
			ps = append(ps, itoa(p))
		}
		open = strings.Join(ps, ", ")
	}
	items := [][2]string{{"Address", address}}
	items = append(items, hostnameItems(row.o)...)
	items = append(items, [2]string{"Host checks", checks}, [2]string{"Response evidence", ev}, [2]string{"Open TCP ports", open})
	st, tx := row.responsePill()
	head := ui.HBox(8, pill(st, tx), ui.Spacer(), ui.Text("Recorded results from this scan", 13, ui.WeightNormal, ui.ToneMuted))
	head.Align = ui.AlignCenter
	kids := []ui.Widget{head, kvGridOf(items)}

	icmp := []ui.Widget{modalH3("ICMP reachability")}
	if stats, ok := field(row.o, "statistics").(*jobj); ok {
		ms := func(k string) string {
			if v, ok := numberOf(field(stats, k)); ok {
				return fmtNum(v) + " ms"
			}
			return "Not measured"
		}
		sent, ok := numberOf(field(stats, "sent"))
		if !ok {
			sent = float64(len(samples))
		}
		recv, _ := numberOf(field(stats, "received"))
		loss := "Not recorded"
		if v, ok := numberOf(field(stats, "lossPercent")); ok {
			loss = num(v, 1) + "%"
		}
		icmp = append(icmp, compactStats([3]string{"ICMP sent", num(sent, 0), "info"}, [3]string{"Replies", num(recv, 0), "good"}, [3]string{"Packet loss", loss, "bad"},
			[3]string{"Minimum RTT", ms("minMs"), "info"}, [3]string{"Average RTT", ms("avgMs"), "info"}, [3]string{"Maximum RTT", ms("maxMs"), "info"}))
	}
	if er := row.s("icmpError"); er != "" {
		icmp = append(icmp, notice("warn", "info", "", er))
	}
	if len(samples) > 0 {
		rows := make([]any, len(samples))
		for i, s := range samples {
			rows[i] = s
		}
		cols := []ListCol{
			{ID: "sequence", Name: "Sequence", Type: "number", Value: func(r any) any { return jvScalar(field(r, "sequence")) }},
			{ID: "status", Name: "Outcome", Value: func(r any) any { return fieldStr(r, "status") }, Pill: func(r any) (string, string) {
				if field(r, "success") == true {
					return "success", "Reply"
				}
				s := orText(fieldStr(r, "status"), "failed")
				return s, label(s)
			}},
			{ID: "rttMs", Name: "RTT", Type: "number", Value: func(r any) any { v, _ := numberOf(field(r, "rttMs")); return v }, Text: func(r any) string {
				if v, ok := numberOf(field(r, "rttMs")); ok && field(r, "success") == true {
					return fmtNum(v) + " ms"
				}
				return "Not measured"
			}},
			{ID: "ttl", Name: "TTL", Type: "number", Value: func(r any) any { return jvScalar(field(r, "ttl")) }, Text: func(r any) string {
				if v, ok := numberOf(field(r, "ttl")); ok && v > 0 && field(r, "success") == true {
					return num(v, 0)
				}
				return "Not reported"
			}},
			{ID: "error", Name: "Detail", Value: func(r any) any { return fieldStr(r, "error") }},
		}
		icmp = append(icmp, e.dataList(&ListConfig{ID: "probe:" + row.key + ":icmp", View: "probe-details:icmp", Name: "ICMP samples", Columns: cols, Rows: func() []any { return rows }, DefaultSort: "sequence", PageSize: 100}))
	} else {
		msg := "No ICMP samples were recorded for this address."
		if en.SourceTool == "tcp" {
			msg = "ICMP is not part of a TCP ports scan."
		}
		icmp = append(icmp, helpLine(msg))
	}
	kids = append(kids, stack(10, icmp...))

	tcp := []ui.Widget{modalH3("TCP port checks"), helpLine("Open and refused connections provide response evidence; refusals may come from a firewall. Elapsed time includes failed attempts. Service names are common port labels, not verified service identities.")}
	if len(ports) > 0 {
		rows := make([]any, len(ports))
		for i, s := range ports {
			rows[i] = s
		}
		portEntry := func(r any) entry {
			pe := en
			if n, ok := numberOf(field(r, "port")); ok {
				pe.Port = int(n)
			}
			pe.Protocol, pe.Role, pe.probes = "tcp", "Recorded TCP probe", nil
			return pe
		}
		cols := []ListCol{
			{ID: "port", Name: "Port", Type: "number", Mono: true, Value: func(r any) any { return jvScalar(field(r, "port")) }},
			{ID: "service", Name: "Service", Value: func(r any) any { return fieldStr(r, "service") }},
			{ID: "state", Name: "Outcome", Value: func(r any) any { return fieldStr(r, "state") }, Pill: func(r any) (string, string) {
				s := orText(fieldStr(r, "state"), "unknown")
				return s, label(s)
			}},
			{ID: "latencyMs", Name: "Elapsed", Type: "number", Value: func(r any) any { v, _ := numberOf(field(r, "latencyMs")); return v }, Text: func(r any) string {
				if v, ok := numberOf(field(r, "latencyMs")); ok {
					return fmtNum(v) + " ms"
				}
				return "Not recorded"
			}},
			{ID: "address", Name: "Endpoint", Type: "endpoint", Mono: true, Value: func(r any) any {
				return orText(fieldStr(r, "address"), address+":"+jvString(field(r, "port")))
			}},
			{ID: "error", Name: "Detail", Value: func(r any) any { return fieldStr(r, "error") }},
			{ID: "tools", Name: "Tools", NoSort: true, Value: func(any) any { return "" }, Button: func(r any) (string, func()) {
				return "Tools", func() { e.entryDetails(portEntry(r)) }
			}},
		}
		tcp = append(tcp, e.dataList(&ListConfig{ID: "probe:" + row.key + ":tcp", View: "probe-details:tcp", Name: "TCP attempts", Columns: cols, Rows: func() []any { return rows },
			DefaultSort: "port", PageSize: 64, Entry: func(r any) (entry, bool) { return portEntry(r), true }}))
	} else {
		msg := "No individual TCP results were recorded for this address."
		if en.SourceTool == "ping" {
			msg = "TCP connections are not part of a Ping sweep."
		}
		tcp = append(tcp, helpLine(msg))
	}
	kids = append(kids, stack(10, tcp...))
	for _, m := range []string{row.s("identityError"), row.s("identityNote"), row.s("neighborNote")} {
		if m != "" {
			kids = append(kids, notice("warn", "info", "", m))
		}
	}
	skip := map[string]bool{}
	for _, k := range []string{"address", "hostname", "hostnames", "hostnameStatus", "hostnameSource", "hostnameNote", "completed", "responded", "evidence", "openPorts", "samples", "ports", "statistics", "icmpError", "identityError", "identityNote", "neighborNote"} {
		skip[k] = true
	}
	if len(displayEntries(row.o, skip)) > 0 {
		more := stack(8, e.renderStatic(row.o, 0, skip)...)
		kids = append(kids, ui.NewDisclosure("Additional host information", false, more))
	}
	var dlg *ui.Dialog
	all := ui.NewButton("All entry tools", "", ui.BtnGhost, func() {
		dlg.Close()
		e.entryDetails(en)
	})
	done := ui.NewButton("Close", "", ui.BtnPrimary, func() { dlg.Close() })
	dlg = ui.NewDialog("Recorded probes: "+address, stack(16, kids...), all, done)
	dlg.Wide = true
	e.closeEntryDialog = dlg.Close
	dlg.OnClose = func() { e.closeEntryDialog = nil }
	dlg.Show(lastCtx)
}
