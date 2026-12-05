package tools

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// Local network (renderLocal): the view tabs, the snapshot tools' run bar
// and results (routes, ARP / neighbors, connections, Wi-Fi output) and the
// IP configuration editor (renderIPConfiguration and its review, apply
// and operation polling through /api/local-tools/).

func init() {
	diagTools["ipconfig"] = diagTool{Name: "IP configuration", Icon: "adapter", Desc: "View adapter settings and configure IPv4 addressing and DNS.", Run: "Refresh IP configuration"}
	diagTools["routes"] = diagTool{Name: "Routing table", Icon: "routeTable", Desc: "Read the local IPv4 and IPv6 routing tables.", Run: "Refresh routing table"}
	diagTools["arp"] = diagTool{Name: "ARP / neighbors", Icon: "neighbors", Desc: "Read the local neighbor cache and available IP-to-MAC mappings.", Run: "Refresh neighbors"}
	diagTools["connections"] = diagTool{Name: "Connections", Icon: "sockets", Desc: "Read listening sockets and established network connections.", Run: "Refresh connections"}
	diagTools["wifi"] = diagTool{Name: "Wi-Fi", Icon: "wifi", Desc: "Read wireless interface and nearby network information available from the operating system.", Run: "Refresh Wi-Fi",
		Note: "Wi-Fi results depend on the adapter, operating system, and location permissions. No wireless passwords are requested."}
	for _, t := range []string{"routes", "arp", "connections", "wifi"} {
		resultRenderers[t] = (*env).renderLocalResult
	}
	app.Register("local", app.Page{
		Title:      "Local network",
		FullBleed:  true,
		Footer:     true,
		OwnHeading: true,
		Padding:    &ui.Insets{Top: 8, Right: 10, Bottom: 6, Left: 10},
		Build:      func(s *app.Shell) ui.Widget { return newLocalPage(envOf(s)) },
		Leave: func(*app.Shell) {
			clearWifiSecret()
			if wifiPanelShown != nil {
				wifiPanelShown.renderDetails()
			}
		},
	})
}

func (e *env) localTab() string {
	t := e.app.State.String("localTab", "ipconfig")
	if !contains(localTools, t) {
		t = "ipconfig"
	}
	return t
}

type localPage struct {
	ui.Box
	e      *env
	tab    string
	head   *ui.Box
	body   ui.Widget
	diag   *diagPage
	ip     *ipConfigPanel
	wifi   *wifiPanel
	run    *xbtn
	stop   *xbtn
	online bool
}

func newLocalPage(e *env) ui.Widget {
	p := &localPage{e: e}
	p.Axis, p.Align, p.Gap = ui.AxisColumn, ui.AlignStretch, 8
	p.Grow = 1
	p.rebuild()
	e.app.State.Subscribe("localTab", func() { p.rebuild() })
	e.app.Jobs.Subscribe(func() { p.refresh() })
	return pageRoot(p)
}

func (p *localPage) Measure(x *ui.Ctx, a ui.Size) ui.Size { return ui.Size{W: a.W} }

// tabs is .local-tool-header .tabs.
func (p *localPage) tabs() ui.Widget {
	e := p.e
	row := ui.HBox(4)
	for _, t := range localTools {
		t := t
		b := newXbtn(diagTools[t].Name, diagTools[t].Icon, "tab", 13, 12, 36, func() {
			e.app.State.Set("localTab", t)
		})
		b.Weight, b.Gap, b.IconSz, b.R = ui.WeightMedium, 8, 17, 7
		b.Selected = t == p.tab
		row.Children = append(row.Children, b)
	}
	hosts := newXbtn("Hosts file", "file", "tab", 13, 12, 36, func() { e.navigate("hosts") })
	hosts.Weight, hosts.Gap, hosts.IconSz, hosts.R = ui.WeightMedium, 8, 17, 7
	row.Children = append(row.Children, hosts)
	row.Wrap = true
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Bottom: 6}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return row
}

// wifiPanelShown lets the page's Leave redraw the cleared key.
var wifiPanelShown *wifiPanel

func (p *localPage) rebuild() {
	e := p.e
	clearWifiSecret()
	p.tab = e.localTab()
	// .page-heading actions (Status colors, Reset layout) sit above the tabs.
	top := (&diagPage{e: e, tool: p.tab}).headRow()
	head := []ui.Widget{top, p.tabs()}
	profiles := p.tab == "wifi" && wifiView == "profiles"
	if p.tab == "wifi" {
		a := newXbtn("Connections and saved profiles", "", "ghost", 10, 8, 27, func() { wifiView = "profiles"; p.rebuild() })
		b := newXbtn("Adapter and nearby network output", "", "ghost", 10, 8, 27, func() { wifiView = "diagnostic"; p.rebuild() })
		if profiles {
			a.Kind = "primary"
		} else {
			b.Kind = "primary"
		}
		head = append(head, ui.HBox(6, a, b))
	}
	p.diag = nil
	switch {
	case p.tab == "ipconfig":
		if p.ip == nil {
			p.ip = newIPConfigPanel(e)
		}
		p.ip.render()
		p.body = p.ip
	case profiles:
		if p.wifi == nil {
			p.wifi = newWifiPanel(e)
			wifiPanelShown = p.wifi
		}
		p.wifi.render()
		p.body = p.wifi
	default:
		head = append(head, p.controls())
		p.diag = &diagPage{e: e, tool: p.tab, def: diagTools[p.tab]}
		p.diag.onRefresh = p.refresh
		p.diag.result = newDiagResults(p.diag)
		p.diag.result.Grow = 1
		p.body = p.diag.result
		p.diag.result.update()
	}
	p.Children = append(head, p.body)
	p.refresh()
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// controls is .local-tool-controls: the description, Scan network, the
// run button and Stop.
func (p *localPage) controls() ui.Widget {
	e, t := p.e, p.tab
	desc := &ui.Label{Text: diagTools[t].Desc, Size: 11, Tone: ui.ToneMuted, Wrap: true}
	desc.Grow, desc.Shrink = 1, true
	scan := newXbtn("Scan network", "network", "ghost", 10, 8, 29, func() { e.scanNetwork("") })
	scan.Gap, scan.IconSz = 5, 14
	p.run = newXbtn(diagTools[t].Run, "refresh", "primary", 10, 8, 29, func() { p.start() })
	p.run.Gap, p.run.IconSz = 5, 14
	p.stop = newXbtn("Stop", "stop", "danger", 10, 8, 29, func() {
		if j := p.diag.runningJob(); j != nil {
			e.cancelJob(j.ID)
		}
	})
	p.stop.Gap, p.stop.IconSz = 5, 14
	row := ui.HBox(12, desc, ui.HBox(6, scan, p.run, p.stop))
	row.Align = ui.AlignCenter
	return row
}

func (p *localPage) refresh() {
	if on := p.e.app.Jobs.Online(); on != p.online {
		// The engine came online (or went away): the configuration views
		// read again and the buttons follow, as renderLocal does.
		p.online = on
		switch {
		case p.tab == "ipconfig" && p.ip != nil:
			p.ip.render()
		case p.wifi != nil && p.tab == "wifi" && wifiView == "profiles":
			p.wifi.render()
		}
	}
	if p.diag == nil {
		return
	}
	active := p.diag.runningJob()
	p.run.Disabled = !p.e.app.Jobs.Online() || active != nil || localStarting[p.tab]
	p.stop.Hidden = active == nil
	p.diag.result.update()
}

// localStarting is localJobRequests: a run request still on its way.
var localStarting = map[string]bool{}

func (p *localPage) start() {
	e, t := p.e, p.tab
	if !e.app.Jobs.Online() {
		e.toast("Open the portable executable to run live diagnostics.", "error")
		return
	}
	if localStarting[t] || p.diag.runningJob() != nil {
		e.toast("This diagnostic is already running.", "")
		return
	}
	localStarting[t] = true
	p.refresh()
	e.app.Jobs.Create(t, "", map[string]any{}, func(j *appstate.Job, err error) {
		delete(localStarting, t)
		if err != nil {
			e.toast(err.Error(), "error")
		} else {
			selectedJob[t] = j.ID
		}
		p.refresh()
	})
}

// renderLocalResult is renderDiagnosticData for the snapshot tools.
func (e *env) renderLocalResult(jd *jobData) []ui.Widget {
	d, ok := jd.d.(*jobj)
	if !ok {
		if jd.j.Running() {
			return []ui.Widget{ui.HBox(8, iconWidget("refresh", 14, ui.ToneMuted), ui.Text("Collecting diagnostic results...", 13, ui.WeightNormal, ui.ToneMuted))}
		}
		return nil
	}
	raw := []string{"output", "raw", "stdout", "rawOutput"}
	structured := d.without(append(append([]string{}, raw...), "sections", "system")...)
	var out []ui.Widget
	if structured != nil && len(structured.keys) > 0 {
		out = append(out, e.renderObject(jd, structured, 0, nil, "data")...)
	}
	hasData := false
	for _, k := range []string{"connections", "routes", "neighbors"} {
		if a, ok := field(d, k).([]jv); ok && len(a) > 0 {
			hasData = true
		}
	}
	if a, ok := field(field(d, "system"), "interfaces").([]jv); ok && len(a) > 0 {
		hasData = true
	}
	if secs, ok := field(d, "sections").([]jv); ok && len(secs) > 0 {
		for i, s := range secs {
			title := orText(fieldStr(s, "title"), "System output")
			if field(s, "success") == false {
				title += " - could not complete"
			}
			text := orText(fieldStr(s, "output"), orText(fieldStr(s, "error"), "No output returned."))
			key := "platform-" + itoa(i) + ":" + jd.j.ID
			out = append(out, vgap(8), details(key, title, !hasData,
				helpLine("Snapshot recorded ("+timeZoneLabel()+"): "+timeCell(recordedTime(s), true)), preBlock(text)))
		}
	} else {
		for _, k := range raw {
			if s := fieldStr(d, k); s != "" {
				out = append(out, vgap(8), details("platform-output:"+jd.j.ID, "System output", !hasData, preBlock(s)))
			}
		}
	}
	if len(out) == 0 {
		return e.renderObject(jd, d, 0, nil, "data")
	}
	return out
}

// preBlock is pre.long-output: mono text on the input background.
func preBlock(text string) ui.Widget {
	l := &ui.Label{Text: text, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.45}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 12), Background: x.Theme.Input, Border: x.Theme.Line, BorderW: 1, Radius: 8}
	}
	return b
}

// ---- IP configuration ----

type ipAddress struct {
	Address      string   `json:"address"`
	PrefixLength *float64 `json:"prefixLength"`
}

type ipAdapter struct {
	ID              string      `json:"id"`
	Index           float64     `json:"index"`
	Name            string      `json:"name"`
	Description     string      `json:"description"`
	Status          string      `json:"status"`
	AdminStatus     string      `json:"adminStatus"`
	Revision        string      `json:"revision"`
	Editable        bool        `json:"editable"`
	AdminEditable   bool        `json:"adminEditable"`
	AddressEditable *bool       `json:"addressEditable"`
	DHCP            bool        `json:"dhcp"`
	DNSAutomatic    bool        `json:"dnsAutomatic"`
	Addresses       []ipAddress `json:"addresses"`
	Gateways        []string    `json:"gateways"`
	DNSServers      []string    `json:"dnsServers"`
	MAC             string      `json:"mac"`
	Note            string      `json:"note"`
	AddressNote     string      `json:"addressNote"`
}

func (a *ipAdapter) addressLocked() bool { return a.AddressEditable != nil && !*a.AddressEditable }

type ipSnapshot struct {
	Available    bool        `json:"available"`
	Note         string      `json:"note"`
	AdminPending bool        `json:"adminPending"`
	Adapters     []ipAdapter `json:"adapters"`
	raw          jv
}

type localOperation struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	Message        string          `json:"message"`
	Error          string          `json:"error"`
	ErrorCode      string          `json:"errorCode"`
	Partial        bool            `json:"partial"`
	BackupPath     string          `json:"backupPath"`
	NetworkAction  string          `json:"networkAction"`
	NetworkScope   string          `json:"networkScope"`
	NetworkTarget  string          `json:"networkTarget"`
	RebootRequired bool            `json:"rebootRequired"`
	Output         string          `json:"output"`
	Result         json.RawMessage `json:"result"`
}

type ipDraft struct {
	Mode, Address, Subnet, Gateway, DNSMode, DNSText string
	Revision                                         string
}

// localConfiguration.ip: kept for the process, as the page keeps it.
var ipConf = struct {
	snapshot           *ipSnapshot
	drafts             map[string]*ipDraft
	selected           string
	loading, attempted bool
	adminPending       bool
	err, adminErr      string
	operation          *localOperation
	pendingNetwork     bool
	pendingAdapter     string
	token              int
}{drafts: map[string]*ipDraft{}}

func (c *ipConfigPanel) adapters() []*ipAdapter {
	var out []*ipAdapter
	if ipConf.snapshot == nil {
		return nil
	}
	for i := range ipConf.snapshot.Adapters {
		a := &ipConf.snapshot.Adapters[i]
		if a.Editable || a.AdminEditable {
			out = append(out, a)
		}
	}
	return out
}

func (c *ipConfigPanel) adapter() *ipAdapter {
	for _, a := range c.adapters() {
		if a.ID == ipConf.selected {
			return a
		}
	}
	return nil
}

func prefixMask(p float64) string {
	if p < 0 || p > 32 {
		return ""
	}
	return numToIp(maskOf(int(p)))
}

func maskWithPrefix(p *float64) string {
	if p == nil {
		return ""
	}
	m := prefixMask(*p)
	if m == "" {
		return ""
	}
	return m + " (/" + itoa(int(*p)) + ")"
}

func initialIPDraft(a *ipAdapter) *ipDraft {
	d := &ipDraft{Revision: a.Revision, Mode: "static", DNSMode: "manual", DNSText: strings.Join(a.DNSServers, "\n")}
	if a.DHCP {
		d.Mode = "dhcp"
	}
	if a.DNSAutomatic {
		d.DNSMode = "automatic"
	}
	if len(a.Addresses) > 0 {
		d.Address = a.Addresses[0].Address
		if p := a.Addresses[0].PrefixLength; p != nil {
			d.Subnet = orText(prefixMask(*p), itoa(int(*p)))
		}
	}
	if d.Subnet == "" && !(len(a.Addresses) > 0 && a.Addresses[0].PrefixLength != nil) && !a.addressLocked() {
		d.Subnet = "255.255.255.0"
	}
	if len(a.Gateways) > 0 {
		d.Gateway = a.Gateways[0]
	}
	return d
}

func ipDraftOf(a *ipAdapter) *ipDraft {
	d := ipConf.drafts[a.ID]
	if d == nil {
		d = initialIPDraft(a)
		ipConf.drafts[a.ID] = d
	}
	return d
}

func ipPrefixValue(v string) (int, error) {
	t := strings.TrimPrefix(strings.TrimSpace(v), "/")
	if reScopePrefix.MatchString(t) {
		if n, _ := strconv.Atoi(t); n >= 1 && n <= 32 {
			return n, nil
		}
	}
	m, err := ipToNum(t)
	if err != nil || m == 0 {
		return 0, errText("Enter a subnet prefix from 1 to 32, or a contiguous subnet mask such as 255.255.255.0.")
	}
	zero, count := false, 0
	for bit := 31; bit >= 0; bit-- {
		if m>>uint(bit)&1 == 1 {
			if zero {
				return 0, errText("The subnet mask must contain contiguous network bits.")
			}
			count++
		} else {
			zero = true
		}
	}
	return count, nil
}

func ipPrefixOr(v, fallback string) string {
	if n, err := ipPrefixValue(v); err == nil {
		return itoa(n)
	}
	return fallback
}

func ipDirty(a *ipAdapter) bool {
	d, o := ipDraftOf(a), initialIPDraft(a)
	return d.Mode != o.Mode || d.Address != o.Address || d.Gateway != o.Gateway || d.DNSMode != o.DNSMode || d.DNSText != o.DNSText ||
		ipPrefixOr(d.Subnet, d.Subnet) != ipPrefixOr(o.Subnet, o.Subnet)
}

func anyIPDirty() bool {
	if ipConf.snapshot == nil {
		return false
	}
	for i := range ipConf.snapshot.Adapters {
		if ipConf.drafts[ipConf.snapshot.Adapters[i].ID] != nil && ipDirty(&ipConf.snapshot.Adapters[i]) {
			return true
		}
	}
	return false
}

func ipv4Value(v string) (uint32, bool) {
	n, err := ipToNum(strings.TrimSpace(v))
	return n, err == nil
}

var reDNSSplit = regexp.MustCompile(`[\s,;]+`)

// validateIPConfiguration builds the request the engine checks again.
func validateIPConfiguration(a *ipAdapter) (map[string]any, error) {
	if a == nil || !a.Editable {
		return nil, errText("Select an adapter that supports configuration changes.")
	}
	d, o := ipDraftOf(a), initialIPDraft(a)
	src := *d
	if a.addressLocked() {
		src.Mode, src.Address, src.Subnet, src.Gateway = o.Mode, o.Address, o.Subnet, o.Gateway
	}
	var prefix int
	switch {
	case a.addressLocked():
		if len(a.Addresses) > 0 && a.Addresses[0].PrefixLength != nil {
			prefix = int(*a.Addresses[0].PrefixLength)
		}
	case src.Mode == "static":
		p, err := ipPrefixValue(src.Subnet)
		if err != nil {
			return nil, err
		}
		prefix = p
	default:
		prefix, _ = strconv.Atoi(ipPrefixOr(o.Subnet, "24"))
	}
	var dns []string
	if src.DNSMode == "manual" {
		for _, s := range reDNSSplit.Split(src.DNSText, -1) {
			if s != "" {
				dns = append(dns, s)
			}
		}
	}
	address, gateway := strings.TrimSpace(src.Address), strings.TrimSpace(src.Gateway)
	if src.Mode == "static" && !a.addressLocked() {
		n, ok := ipv4Value(address)
		if !ok || n == 0 || n>>24 == 127 || n>>24 >= 224 {
			return nil, errText("Enter a usable unicast IPv4 address.")
		}
		if prefix <= 30 {
			hostMask := uint32(1)<<uint(32-prefix) - 1
			if h := n & hostMask; h == 0 || h == hostMask {
				return nil, errText("The address is a subnet network or broadcast address. Choose a host address.")
			}
		}
		if gateway != "" {
			if _, ok := ipv4Value(gateway); !ok {
				return nil, errText("Enter a valid IPv4 gateway, or leave it empty.")
			}
		}
	}
	if len(dns) > 6 {
		return nil, errText("Enter up to six IPv4 DNS servers separated by lines, spaces, or commas.")
	}
	seen := map[string]bool{}
	uniq := []string{}
	for _, s := range dns {
		if _, ok := ipv4Value(s); !ok {
			return nil, errText("Enter up to six IPv4 DNS servers separated by lines, spaces, or commas.")
		}
		if !seen[s] {
			seen[s] = true
			uniq = append(uniq, s)
		}
	}
	return map[string]any{"adapterId": a.ID, "revision": d.Revision, "mode": src.Mode, "address": address, "prefixLength": prefix,
		"gateway": gateway, "dnsMode": src.DNSMode, "dnsServers": uniq}, nil
}

// networkActions is LOCAL_NETWORK_ACTIONS, in the page's order.
var networkActions = []struct{ id, label, scope, warning string }{
	{"dhcp-release", "Release DHCP IPv4", "adapter", "Releases only this adapter’s DHCP IPv4 lease. Its IPv4 connections will stop until you choose Renew DHCP IPv4 or Windows obtains a lease. IPv6 and stored static settings are not edited."},
	{"dhcp-renew", "Renew DHCP IPv4", "adapter", "Renews only this adapter’s DHCP IPv4 lease. Its address may change and active connections may be interrupted. This does not enable DHCP on a static adapter."},
	{"adapter-restart", "Restart adapter", "adapter", "Disables and re-enables this adapter. All connections on it, including IPv6, VPN or remote access, may disconnect. Stored IP and DNS settings are not edited. If Windows cannot re-enable it, you may need to enable it in Windows settings."},
	{"adapter-enable", "Enable adapter", "adapter", "Enables only the selected disabled adapter. Stored IP and DNS settings are preserved. Windows may reconnect it automatically; enabling does not guarantee a connected link or Internet access."},
	{"adapter-disable", "Disable adapter", "adapter", "Disables only the selected adapter and interrupts all connections using it, including remote access, VPN and IPv6. It remains disabled until you explicitly enable it again. Stored IP and DNS settings are preserved."},
	{"dns-flush", "Flush DNS", "computer", "Clears the Windows DNS resolver cache for this computer, not just the selected adapter. Browser and application caches are separate. Stored IP/DNS settings are unchanged."},
	{"dns-register", "Register DNS", "computer", "Requests dynamic DNS registration for this computer’s configured names and addresses across eligible adapters. This is not adapter-scoped; DNS server acceptance happens asynchronously."},
	{"winsock-reset", "Reset Winsock", "computer", "Resets the computer-wide Winsock catalog and removes custom layered service providers. VPN or networking software may need repair. This is NOT a TCP/IP reset or adapter reinstall; stored static IP/DNS settings are not edited. Restart Windows manually afterward. No automatic restart is scheduled."},
}

func ipBusy() bool { return ipConf.operation != nil && ipConf.operation.Status == "running" }

func (c *ipConfigPanel) actionDisabled(id, scope string, a *ipAdapter) bool {
	if !c.e.app.Jobs.Online() || ipConf.snapshot == nil || !ipConf.snapshot.Available || ipConf.loading || ipConf.adminPending || ipBusy() || anyIPDirty() {
		return true
	}
	if scope != "adapter" {
		return false
	}
	if a == nil {
		return true
	}
	switch id {
	case "adapter-enable":
		return !a.AdminEditable || a.AdminStatus != "disabled"
	case "adapter-disable":
		return !a.AdminEditable || a.AdminStatus != "enabled"
	}
	return !a.Editable || (strings.HasPrefix(id, "dhcp-") && (!a.DHCP || a.addressLocked()))
}

type ipConfigPanel struct {
	ui.Box
	e      *env
	public *publicIPPanel
	review *xbtn
	reload *xbtn
	status *ui.Box
	body   *ui.Box
	scroll *ui.Scroll
}

func newIPConfigPanel(e *env) *ipConfigPanel {
	c := &ipConfigPanel{e: e}
	c.Axis, c.Align = ui.AxisColumn, ui.AlignStretch
	c.Grow = 1
	c.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	title := ui.VBox(2, ui.Text("IP configuration", 13, ui.WeightBold, ui.ToneText), &ui.Label{Text: "View adapter settings and configure IPv4 addressing and DNS.", Size: 10, Tone: ui.ToneMuted})
	c.reload = newXbtn("Reload", "refresh", "ghost", 11, 10, 29, func() { c.load(false) })
	c.review = newXbtn("Review changes", "check", "primary", 11, 10, 29, func() { c.reviewIP() })
	c.reload.Gap, c.review.Gap = 6, 6
	bar := ui.HBox(8, title, c.reload, c.review)
	bar.Align = ui.AlignCenter
	bar.Style.Padding = ui.Sym(8, 9)
	c.status = ui.VBox(0)
	c.status.Align = ui.AlignStretch
	c.status.Style.Padding = ui.Insets{Left: 9, Right: 9}
	c.body = ui.VBox(10)
	c.body.Align = ui.AlignStretch
	c.body.Style.Padding = ui.Insets{Top: 4, Right: 12, Bottom: 12, Left: 12}
	c.scroll = ui.NewScroll(c.body)
	c.scroll.Grow = 1
	c.public = newPublicIPPanel(e)
	c.Children = []ui.Widget{bar, c.status, c.scroll}
	return c
}

// render is renderIPConfiguration (and its first load).
func (c *ipConfigPanel) render() {
	e := c.e
	online := e.app.Jobs.Online()
	if online && ipConf.snapshot == nil && !ipConf.loading && !ipConf.attempted {
		c.load(true)
		return
	}
	c.public.load(false)
	c.reload.Disabled = !online || ipConf.loading || ipBusy()
	if ipConf.loading {
		c.reload.Icon = "refresh"
	}
	c.status.Children = nil
	if w := c.statusWidget(); w != nil {
		c.status.Children = []ui.Widget{w}
		c.status.Style.Padding.Bottom = 8
	}
	if b, ok := c.public.w.(*ui.Box); ok {
		b.Style.Padding.Bottom = 0
	}
	kids := []ui.Widget{c.public.w}
	snap := ipConf.snapshot
	adapters := c.adapters()
	found := false
	for _, a := range adapters {
		if a.ID == ipConf.selected {
			found = true
		}
	}
	if !found {
		ipConf.selected = ""
		if len(adapters) > 0 {
			ipConf.selected = adapters[0].ID
		}
	}
	a := c.adapter()
	switch {
	case snap == nil:
		if ipConf.loading {
			kids = append(kids, emptyState("refresh", "Reading network adapters", "Current settings will appear here.", false))
		} else if online {
			kids = append(kids, emptyState("server", "Adapter configuration has not been loaded", "Select Reload to read this computer's adapter settings.", false))
		} else {
			kids = append(kids, emptyState("server", "Open the Windows application", "IP configuration is available from the portable Windows application.", false))
		}
	case !snap.Available:
		kids = append(kids, notice("info", "info", "", orText(snap.Note, "IP configuration is available in the Windows application.")))
	case len(adapters) == 0:
		kids = append(kids, emptyState("server", "No manageable adapters", "Windows did not report an adapter with editable IP settings or available Enable/Disable actions. Reload to check again.", false), c.actions(nil))
	default:
		recorded := ui.HBox(4, ui.Text("Snapshot recorded ("+timeZoneLabel()+"):", 11, ui.WeightNormal, ui.ToneFaint), ui.Text(timeCell(recordedTime(snap.raw), true), 11, ui.WeightNormal, ui.ToneMuted))
		var opts []ui.Option
		for _, ad := range adapters {
			state := ""
			switch ad.AdminStatus {
			case "disabled":
				state = "Disabled · "
			case "enabled":
				state = "Enabled · "
			}
			opts = append(opts, ui.Option{Value: ad.ID, Text: nameDescLabel(ad.Name, ad.Description, ad.ID) + " (" + state + orText(ad.Status, "Unknown link") + ")"})
		}
		sel := ui.NewSelect(opts, ipConf.selected, func(v string) { ipConf.selected = v; c.render() })
		sel.Disabled, sel.Height = ipBusy(), 31
		picker := ui.VBox(4, recorded, fieldLabel("Network adapter", 11), sel, helpLine("Includes disabled adapters that can be enabled. Adapter state is separate from link status; existing IP/DNS settings are preserved."))
		picker.Align = ui.AlignStretch
		kids = append(kids, picker)
		if a != nil {
			g := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 16}
			g.Responsive = func(g *Grid, w float64) {
				if w < 720 {
					g.Cols = []GridCol{{Fr: 1}}
				} else {
					g.Cols = []GridCol{{Fr: 1}, {Fr: 1}}
				}
			}
			g.Children = []ui.Widget{localCard(c.current(a)), localCard(c.editor(a))}
			kids = append(kids, g)
		}
		kids = append(kids, c.actions(a))
	}
	c.body.Children = kids
	c.updateControls()
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func localCard(content ...ui.Widget) *ui.Box {
	b := ui.VBox(10, content...)
	b.Align = ui.AlignStretch
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(12, 12), Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 9}
	}
	return b
}

func sectionHeading(title string, extra ...ui.Widget) ui.Widget {
	h := ui.HBox(8, append([]ui.Widget{ui.Text(title, 13, ui.WeightBold, ui.ToneText)}, extra...)...)
	h.Align, h.Wrap = ui.AlignCenter, true
	return h
}

func (c *ipConfigPanel) current(a *ipAdapter) ui.Widget {
	st := "unknown"
	if strings.EqualFold(a.Status, "up") {
		st = "responded"
	}
	adminState := map[string]string{"enabled": "Enabled", "disabled": "Disabled"}[a.AdminStatus]
	assign := "Static"
	if a.DHCP {
		assign = "Automatic (DHCP)"
	}
	dnsAssign := "Manual"
	if a.DNSAutomatic {
		dnsAssign = "Automatic"
	}
	if !a.Editable && a.AdminStatus == "disabled" {
		assign, dnsAssign = "Unavailable while disabled", "Unavailable while disabled"
	}
	var addrs, masks []string
	for _, ad := range a.Addresses {
		addrs = append(addrs, ad.Address)
		masks = append(masks, orText(maskWithPrefix(ad.PrefixLength), "Not reported"))
	}
	join := func(v []string) string { return orText(strings.Join(v, ", "), "None") }
	grid := kvGridOf([][2]string{
		{"Adapter", a.Name}, {"Description", a.Description}, {"Adapter state", orText(adminState, "Unknown")}, {"IPv4 assignment", assign},
		{"IPv4 address", join(addrs)}, {"Subnet mask", join(masks)}, {"Gateway", join(a.Gateways)}, {"DNS assignment", dnsAssign},
		{"DNS servers", join(a.DNSServers)}, {"MAC address", orText(a.MAC, "Not reported")},
	})
	grid.Compact = true
	head := ui.VBox(6, ui.Text("Current configuration", 13, ui.WeightBold, ui.ToneText), ui.HBox(0, pill(st, orText(a.Status, "Unknown"))))
	return ui.VBox(10, head, grid)
}

// ipFields holds the editor's controls for updateIPConfigurationControls.
type ipFields struct {
	mode, dnsMode     *ui.Select
	address, subnet   *ui.TextField
	gateway           *ui.TextField
	dns               *ui.TextArea
	static, dnsFields *ui.Box
	draftStatus       *ui.Label
	subnetHint        *ui.Label
}

var ipf *ipFields

func (c *ipConfigPanel) editor(a *ipAdapter) ui.Widget {
	d := ipDraftOf(a)
	f := &ipFields{}
	ipf = f
	changed := func() { c.updateControls() }
	f.mode = ui.NewSelect([]ui.Option{{Value: "dhcp", Text: "Automatic (DHCP)"}, {Value: "static", Text: "Manual (static)"}}, d.Mode, func(v string) { d.Mode = v; changed() })
	f.address = ui.NewTextField("192.168.1.20", func(v string) { d.Address = v; changed() })
	f.address.SetValue(d.Address)
	f.subnet = ui.NewTextField("255.255.255.0 or 24", func(v string) { d.Subnet = v; changed() })
	f.subnet.SetValue(d.Subnet)
	f.gateway = ui.NewTextField("192.168.1.1", func(v string) { d.Gateway = v; changed() })
	f.gateway.SetValue(d.Gateway)
	for _, tf := range []*ui.TextField{f.address, f.subnet, f.gateway} {
		tf.Clear, tf.Height = true, 31
	}
	f.dnsMode = ui.NewSelect([]ui.Option{{Value: "automatic", Text: "Automatic"}, {Value: "manual", Text: "Manual"}}, d.DNSMode, func(v string) { d.DNSMode = v; changed() })
	f.mode.Height, f.dnsMode.Height = 31, 31
	f.dns = ui.NewTextArea("192.168.1.1\n1.1.1.1", func(v string) { d.DNSText = v; changed() })
	f.dns.Rows = 3
	f.dns.SetValue(d.DNSText)
	field := func(label string, w ui.Widget, hint ...ui.Widget) *ui.Box {
		b := ui.VBox(4, append([]ui.Widget{fieldLabel(label, 11), w}, hint...)...)
		b.Align = ui.AlignStretch
		return b
	}
	f.subnetHint = helpLine("")
	addr := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 10}
	addr.Responsive = func(g *Grid, w float64) {
		if w < 360 {
			g.Cols = []GridCol{{Fr: 1}}
		} else {
			g.Cols = []GridCol{{Fr: 1}, {Fr: 1}}
		}
	}
	addr.Children = []ui.Widget{field("IPv4 address", f.address), field("Subnet mask or prefix length", f.subnet, f.subnetHint)}
	f.static = ui.VBox(10, addr, field("Default gateway (optional)", f.gateway))
	f.static.Align = ui.AlignStretch
	f.dnsFields = field("IPv4 DNS servers", f.dns, helpLine("Enter up to six servers in priority order. An empty manual list clears the configured DNS servers."))
	f.draftStatus = &ui.Label{Size: 12, Tone: ui.ToneFaint}
	out := ui.VBox(10, ui.VBox(2, ui.Text("Edit IPv4 settings", 13, ui.WeightBold, ui.ToneText), f.draftStatus))
	out.Align = ui.AlignStretch
	if !a.Editable {
		out.Children = append(out.Children, notice("info", "", "", orText(a.Note, "This adapter is read only.")))
	}
	if a.Editable && a.addressLocked() {
		out.Children = append(out.Children, notice("info", "", "", orText(a.AddressNote, "This adapter has multiple addresses or routes. Address changes are unavailable; DNS can still be edited.")))
	}
	out.Children = append(out.Children, field("IPv4 address assignment", f.mode), f.static, field("DNS assignment", f.dnsMode), f.dnsFields,
		helpLine("Changes affect only the selected adapter's IPv4 settings. Windows may request administrator approval when you apply them."))
	return out
}

// updateControls is updateIPConfigurationControls.
func (c *ipConfigPanel) updateControls() {
	a := c.adapter()
	online := c.e.app.Jobs.Online()
	c.review.Disabled = true
	if a == nil || ipf == nil {
		return
	}
	d := ipDraftOf(a)
	busy := ipBusy()
	lock := !online || busy || !a.Editable
	f := ipf
	f.mode.Disabled = lock || a.addressLocked()
	f.address.Disabled = lock || a.addressLocked()
	f.subnet.Disabled = lock || a.addressLocked()
	f.gateway.Disabled = lock || a.addressLocked()
	f.dnsMode.Disabled = lock
	f.dns.ReadOnly = lock
	f.static.Hidden = d.Mode != "static"
	f.dnsFields.Hidden = d.DNSMode != "manual"
	dirty := ipDirty(a)
	c.review.Disabled = !online || busy || !dirty || !a.Editable
	f.draftStatus.Text = onOff(dirty, "Unsaved changes", "No changes")
	switch {
	case a.addressLocked() && len(a.Addresses) == 0:
		f.subnetHint.Text = "No IPv4 address is assigned. Address settings remain unchanged."
	default:
		if p, err := ipPrefixValue(d.Subnet); err == nil {
			f.subnetHint.Text = "Prefix /" + itoa(p) + " uses subnet mask " + numToIp(maskOf(p)) + "."
		} else {
			f.subnetHint.Text = "Use a prefix from 1 to 32 or a contiguous IPv4 subnet mask."
		}
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// actions is networkActionControlsHTML.
func (c *ipConfigPanel) actions(a *ipAdapter) ui.Widget {
	note := "Administrator approval when required"
	if ipConf.adminPending {
		note = "Reading adapter state"
	}
	var groups []ui.Widget
	for _, scope := range []string{"adapter", "computer"} {
		title := "This computer — not adapter-scoped"
		if scope == "adapter" {
			name := "none"
			if a != nil {
				name = a.Name
			}
			title = "Selected adapter: " + name
		}
		row := ui.HBox(6)
		row.Wrap = true
		for _, act := range networkActions {
			if act.scope != scope {
				continue
			}
			act := act
			kind := "ghost"
			if act.id == "winsock-reset" || act.id == "adapter-disable" {
				kind = "danger"
			}
			b := newXbtn(act.label, "", kind, 10, 8, 27, func() { c.reviewAction(act.id) })
			b.Label = act.warning
			b.Disabled = c.actionDisabled(act.id, act.scope, a)
			row.Children = append(row.Children, b)
		}
		g := ui.VBox(6, ui.Text(title, 11, ui.WeightBold, ui.ToneText), row)
		g.Align = ui.AlignStretch
		groups = append(groups, g)
	}
	help := "DHCP actions affect IPv4 only. Restart adapter affects all connections on that adapter."
	switch {
	case ipConf.adminPending:
		help = "Reading adapter state. Network actions become available in a moment; the configuration above is already current."
	case ipConf.adminErr != "":
		help = ipConf.adminErr
	case anyIPDirty():
		help = "Apply or discard unsaved adapter edits before running network actions."
	case a != nil && a.AdminStatus == "disabled":
		help = "This adapter is disabled. Enable restores it without changing saved IP/DNS settings."
	case a != nil && a.AdminStatus == "unknown":
		help = "Enable/Disable is unavailable until Windows reports a known adapter state."
	case a != nil && !a.DHCP:
		help = "DHCP actions are unavailable for this static adapter. Restart adapter preserves stored IP/DNS settings."
	case a != nil && a.addressLocked():
		help = "DHCP actions are unavailable for this complex or managed IPv4 configuration."
	}
	all := append([]ui.Widget{sectionHeading("Network actions", ui.Text(note, 11, ui.WeightNormal, ui.ToneFaint))}, groups...)
	all = append(all, helpLine(help))
	return localCard(all...)
}

// statusWidget is localConfigurationStatusHTML('ip').
func (c *ipConfigPanel) statusWidget() ui.Widget {
	return localStatus(c.e, ipConf.operation, ipConf.err)
}

// localStatus is localConfigurationStatusHTML(kind): the running, failed
// or finished operation, or the last error.
func localStatus(e *env, op *localOperation, errText string) ui.Widget {
	if op == nil {
		if errText != "" {
			return notice("warn", "alert", "", errText)
		}
		return nil
	}
	busy, failed := op.Status == "running", op.Status == "failed"
	kind, icon := "success", "check"
	msg := op.Message
	switch {
	case busy:
		kind, icon = "info", "refresh"
		msg = orText(msg, "Waiting for Windows to complete the requested change.")
	case failed:
		kind, icon = "warn", "alert"
		msg = orText(msg, "The change could not be completed.")
	default:
		msg = orText(msg, "The change was completed.")
	}
	lines := []string{msg}
	if failed && op.Error != "" {
		lines = append(lines, op.Error)
	}
	if op.Partial {
		lines = append(lines, "Some settings may have changed. Review the current configuration below before trying again.")
	}
	if op.ErrorCode == "conflict" {
		lines = append(lines, "The configuration changed since it was loaded. Reload it and review your edits.")
	}
	if op.BackupPath != "" {
		lines = append(lines, "Backup: "+op.BackupPath)
	}
	if op.NetworkTarget != "" {
		lines = append(lines, "Target: "+op.NetworkTarget)
	}
	if op.RebootRequired {
		lines = append(lines, "A Windows restart is required or may still be required. No restart was scheduled.")
	}
	n := notice(kind, icon, "", strings.Join(lines, "\n"))
	out := ui.VBox(6, n)
	out.Align = ui.AlignStretch
	if op.NetworkAction != "" && !busy {
		out.Children = append(out.Children, ui.HBox(0, newXbtn("Copy result", "", "ghost", 10, 8, 27, func() { e.copyText(networkActionResultText(op)) })))
	}
	if op.Output != "" {
		out.Children = append(out.Children, details("ip-operation-output", "Windows output", false, preBlock(op.Output)))
	}
	return out
}

func networkActionResultText(op *localOperation) string {
	label := "Network action"
	for _, a := range networkActions {
		if a.id == op.NetworkAction {
			label = a.label
		}
	}
	parts := []string{label, orText(op.NetworkTarget, op.NetworkScope), op.Status, op.Message, op.Error}
	if op.Partial {
		parts = append(parts, "Partial or unconfirmed effect; review current settings before retrying.")
	}
	if op.RebootRequired {
		parts = append(parts, "A Windows restart is required or may still be required. No restart was scheduled.")
	}
	parts = append(parts, op.Output)
	return strings.Join(nonEmpty(parts...), "\n")
}

// load is loadLocalConfiguration('ip'): the quick native read first,
// then the full read with the adapters' administrative state.
func (c *ipConfigPanel) load(discard bool) {
	e := c.e
	if !e.app.Jobs.Online() || ipConf.loading || ipBusy() {
		return
	}
	if !discard && anyIPDirty() {
		var dlg *ui.Dialog
		keep := ui.NewButton("Keep editing", "", ui.BtnGhost, func() { dlg.Close() })
		ok := ui.NewButton("Discard edits and reload", "", ui.BtnPrimary, func() { dlg.Close(); c.load(true) })
		dlg = ui.NewDialog("Reload IP configuration", &ui.Label{Text: "Reload the current settings and discard unsaved adapter edits?", Size: 12, Tone: ui.ToneText, Wrap: true}, keep, ok)
		dlg.Show(lastCtx)
		return
	}
	ipConf.loading, ipConf.attempted = true, true
	ipConf.err, ipConf.operation = "", nil
	ipConf.adminPending, ipConf.adminErr = false, ""
	ipConf.token++
	token := ipConf.token
	c.render()
	read := func(path string) (*ipSnapshot, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var raw json.RawMessage
		if err := e.app.Engine.Get(ctx, path, &raw); err != nil {
			return nil, err
		}
		var s ipSnapshot
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		s.raw, _ = parseOrdered(raw)
		return &s, nil
	}
	app.Go(e.shell, func() (*ipSnapshot, error) {
		if s, err := read("/api/local-tools/ip?phase=basic"); err == nil && s.AdminPending {
			return s, nil
		}
		return read("/api/local-tools/ip")
	}, func(s *ipSnapshot, err error) {
		if token != ipConf.token {
			return
		}
		ipConf.loading = false
		if err != nil {
			ipConf.err = "Could not load adapter settings: " + err.Error()
			c.render()
			return
		}
		ipConf.snapshot = s
		ipConf.drafts = map[string]*ipDraft{}
		ipConf.adminPending = s.AdminPending
		c.render()
		if !s.AdminPending {
			return
		}
		app.Go(e.shell, func() (*ipSnapshot, error) { return read("/api/local-tools/ip") }, func(full *ipSnapshot, err error) {
			if token != ipConf.token {
				return
			}
			ipConf.adminPending = false
			if err != nil {
				ipConf.adminErr = "Enable/Disable availability could not be read: " + err.Error()
			} else {
				ipConf.snapshot = full
			}
			c.render()
		})
	})
}

// reviewIP is reviewLocalConfiguration('ip').
func (c *ipConfigPanel) reviewIP() {
	a := c.adapter()
	if ipBusy() || ipConf.loading || a == nil || !ipDirty(a) {
		return
	}
	req, err := validateIPConfiguration(a)
	if err != nil {
		ipConf.err, ipConf.operation = err.Error(), nil
		c.render()
		c.e.toast(err.Error(), "error")
		return
	}
	mode := "Manual (static)"
	if req["mode"] == "dhcp" {
		mode = "Automatic (DHCP)"
	}
	if a.addressLocked() {
		mode += " (unchanged)"
	}
	items := [][2]string{{"IPv4 assignment", mode}}
	switch {
	case a.addressLocked():
		var parts []string
		for _, ad := range a.Addresses {
			s := ad.Address
			if ad.PrefixLength != nil && prefixMask(*ad.PrefixLength) != "" {
				s += " mask " + maskWithPrefix(ad.PrefixLength)
			}
			parts = append(parts, s)
		}
		v := "Unchanged: none assigned"
		if len(parts) > 0 {
			v = "Unchanged: " + strings.Join(parts, ", ")
		}
		items = append(items, [2]string{"IPv4 addresses", v}, [2]string{"Gateway", "Unchanged"})
	case req["mode"] == "static":
		p := float64(req["prefixLength"].(int))
		items = append(items, [2]string{"IPv4 address", req["address"].(string)}, [2]string{"Subnet mask", maskWithPrefix(&p)}, [2]string{"Gateway", orText(req["gateway"].(string), "None")})
	}
	dns := "Provided automatically"
	dnsMode := "Automatic"
	if req["dnsMode"] == "manual" {
		dnsMode = "Manual"
		dns = orText(strings.Join(req["dnsServers"].([]string), ", "), "Clear configured DNS servers")
	}
	items = append(items, [2]string{"DNS assignment", dnsMode}, [2]string{"DNS servers", dns})
	body := ui.VBox(10,
		&ui.Label{Text: "Apply these settings to " + nameDescLabel(a.Name, a.Description, a.ID) + "?", Size: 12, Tone: ui.ToneText, Wrap: true},
		kvGridOf(items),
		notice("warn", "info", "", "Changing this adapter can interrupt its network connections. IPv6 and other adapters are unchanged. Windows may ask for administrator approval."))
	body.Align = ui.AlignStretch
	c.confirm("Review IPv4 configuration", body, "Apply to adapter", "primary", "ip", req)
}

// reviewAction is reviewNetworkAction(action).
func (c *ipConfigPanel) reviewAction(id string) {
	a := c.adapter()
	for _, act := range networkActions {
		if act.id != id || c.actionDisabled(act.id, act.scope, a) {
			continue
		}
		scoped := act.scope == "adapter"
		req := map[string]any{"action": id, "scope": act.scope, "adapterId": "", "index": 0, "revision": "", "confirmed": true}
		target := "This computer — all eligible adapters/applications"
		body := ui.VBox(10)
		body.Align = ui.AlignStretch
		if scoped {
			req["adapterId"], req["index"], req["revision"] = a.ID, a.Index, a.Revision
			target = nameDescLabel(a.Name, a.Description, a.ID)
		}
		body.Children = append(body.Children, ui.Text(target, 12, ui.WeightBold, ui.ToneText))
		if scoped {
			body.Children = append(body.Children, &ui.Label{Text: a.ID + " · Interface " + jsNumber(a.Index), Size: 10, Mono: true, Tone: ui.ToneFaint, Wrap: true})
		}
		body.Children = append(body.Children, notice("warn", "alert", "", act.warning),
			helpLine("Windows may request administrator approval for this single action. Only a one-action helper is elevated when needed; this does not elevate the whole app. Cancel leaves everything unchanged."))
		kind := "primary"
		if id == "winsock-reset" || id == "adapter-disable" {
			kind = "danger"
		}
		c.confirm("Review: "+act.label, body, act.label, kind, "network", req)
	}
}

func (c *ipConfigPanel) confirm(title string, body ui.Widget, label, kind, endpoint string, req map[string]any) {
	var dlg *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	k := ui.BtnPrimary
	if kind == "danger" {
		k = ui.BtnDanger
	}
	ok := ui.NewButton(label, "", k, func() {
		dlg.Close()
		c.apply(endpoint, req)
	})
	dlg = ui.NewDialog(title, body, cancel, ok)
	dlg.Show(lastCtx)
}

// apply is applyLocalConfiguration and pollLocalConfigurationOperation.
func (c *ipConfigPanel) apply(endpoint string, req map[string]any) {
	e := c.e
	if ipBusy() {
		return
	}
	network := endpoint == "network"
	ipConf.pendingNetwork = network
	ipConf.pendingAdapter, _ = req["adapterId"].(string)
	ipConf.err = ""
	base := localOperation{Status: "running", Message: "Submitting the reviewed change. Windows may request administrator approval."}
	if network {
		base.NetworkAction, _ = req["action"].(string)
		base.NetworkScope, _ = req["scope"].(string)
		base.NetworkTarget = orText(ipConf.pendingAdapter, "This computer — all adapters/applications")
	}
	op := base
	ipConf.operation = &op
	c.render()
	app.Go(e.shell, func() (*localOperation, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var res struct {
			Operation *localOperation `json:"operation"`
		}
		if err := e.app.Engine.Post(ctx, "/api/local-tools/"+endpoint, req, &res); err != nil {
			return nil, err
		}
		if res.Operation == nil || res.Operation.ID == "" {
			return nil, errText("The local engine did not return an operation.")
		}
		return res.Operation, nil
	}, func(op *localOperation, err error) {
		if err != nil {
			f := base
			f.Status = "failed"
			f.Message = "No changes were applied by this request."
			if network {
				f.Message = "The submission could not be confirmed. If Windows approval appeared, the action may still run; reload before retrying."
			}
			f.Error = err.Error()
			f.ErrorCode = "failed"
			if strings.Contains(err.Error(), "409") {
				f.ErrorCode = "conflict"
			}
			ipConf.operation = &f
			c.render()
			return
		}
		ipConf.operation = op
		c.render()
		c.poll(op.ID, 800*time.Millisecond)
	})
}

func (c *ipConfigPanel) poll(id string, wait time.Duration) {
	e := c.e
	e.after(wait, func() {
		if ipConf.operation == nil || ipConf.operation.ID != id {
			return
		}
		app.Go(e.shell, func() (*localOperation, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			var res struct {
				Operation *localOperation `json:"operation"`
			}
			if err := e.app.Engine.Get(ctx, "/api/local-tools/operations/"+url.PathEscape(id), &res); err != nil {
				return nil, err
			}
			if res.Operation == nil || res.Operation.ID != id {
				return nil, errText("The operation response did not match the request.")
			}
			return res.Operation, nil
		}, func(op *localOperation, err error) {
			if ipConf.operation == nil || ipConf.operation.ID != id {
				return
			}
			if err != nil {
				o := *ipConf.operation
				o.Status = "running"
				o.Message = "Waiting to confirm the result. " + err.Error() + " The requested change may still be running."
				ipConf.operation = &o
				c.render()
				c.poll(id, 2*time.Second)
				return
			}
			ipConf.operation = op
			var res struct {
				IP json.RawMessage `json:"ip"`
			}
			if len(op.Result) > 0 && json.Unmarshal(op.Result, &res) == nil && len(res.IP) > 0 {
				var s ipSnapshot
				if json.Unmarshal(res.IP, &s) == nil {
					s.raw, _ = parseOrdered(res.IP)
					ipConf.snapshot = &s
					if ipConf.pendingNetwork && op.Status != "running" {
						ipConf.drafts = map[string]*ipDraft{}
					}
					if op.Status == "completed" {
						delete(ipConf.drafts, ipConf.pendingAdapter)
					}
				}
			}
			c.render()
			if op.Status == "running" {
				c.poll(id, 800*time.Millisecond)
			} else if op.Status == "completed" {
				e.toast(onOff(ipConf.pendingNetwork, "Network action completed.", "Adapter configuration updated."), "success")
			}
		})
	})
}
