package tools

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// Overview (renderOverview in index.html): summary cards, gateways, DNS and
// DHCP, Public IP, the Network discovery entry, Network adapters and Recent
// activity, in the order and with the sections state.overviewLayout keeps
// (the Customize dialog of ux-customize.js).

func init() {
	app.Register("overview", app.Page{
		Eyebrow:     "Your network, in focus",
		Title:       "Overview",
		Description: "Local network context and the tools to troubleshoot it.",
		Build:       func(s *app.Shell) ui.Widget { return pageScroll(newOverview(envOf(s)).root) },
		Actions: func(s *app.Shell) ui.Widget {
			e := envOf(s)
			cust := newXbtn("Customize", "settings", "ghost", 12, 10, 30, func() { openOverviewCustomize(e) })
			cust.Gap = 6
			cust.Tooltip = "Choose which Overview sections are shown and their order"
			refresh := newXbtn("Refresh", "refresh", "ghost", 12, 10, 30, func() {
				e.app.RefreshSystem(nil)
				e.app.Jobs.PollSoon()
				if o := overviews[e]; o != nil {
					o.loadExtras(true)
				}
			})
			refresh.Gap = 6
			return ui.HBox(6, cust, refresh)
		},
	})
}

var overviewSections = [][2]string{
	{"stats", "Summary cards"},
	{"network", "Gateways, DNS and DHCP"},
	{"publicIP", "Public IP"},
	{"discovery", "Scan a local network"},
	{"adapters", "Network adapters"},
	{"activity", "Recent activity"},
}

type overviewLayoutState struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// overviewLayout is index.html's overviewLayout(): the saved order with
// unknown ids left out and missing ones added at the end.
func (e *env) overviewLayout() overviewLayoutState {
	var saved struct {
		Order  []string `json:"order"`
		Hidden []string `json:"hidden"`
	}
	e.app.State.Get("overviewLayout", &saved)
	known := map[string]bool{}
	var ids []string
	for _, s := range overviewSections {
		known[s[0]] = true
		ids = append(ids, s[0])
	}
	out := overviewLayoutState{Order: []string{}, Hidden: []string{}}
	if saved.Order != nil {
		in := map[string]bool{}
		for _, id := range saved.Order {
			if known[id] && !in[id] {
				out.Order = append(out.Order, id)
				in[id] = true
			}
		}
		for _, id := range ids {
			if !in[id] {
				out.Order = append(out.Order, id)
			}
		}
	} else {
		out.Order = ids
	}
	for _, id := range saved.Hidden {
		if known[id] {
			out.Hidden = append(out.Hidden, id)
		}
	}
	return out
}

func (e *env) setOverviewLayout(l *overviewLayoutState) {
	if l == nil {
		e.app.State.Delete("overviewLayout")
		return
	}
	e.app.State.Set("overviewLayout", l)
}

type overview struct {
	e    *env
	root *root
	body *ui.Box

	sections map[string]ui.Widget
	arranged string
	target   *overviewTarget

	// stats
	computer, computerFoot, active, activeFoot, ipv4, ipv4Foot, diag, diagFoot *ui.Label
	// network context
	network                   *Grid
	networkWrap               *ui.Box
	gwCard, dnsCard, dhcpCard *ui.Box
	gwVal, dnsVal, dhcpVal    *ui.Label
	extras                    []map[string]any
	extrasLoaded, extrasBusy  bool
	// public IP
	pub *publicIPPanel
	// lists
	adapterSub, activitySub *ui.Label
	adapters, activity      *DataList
	adaptersEmpty           ui.Widget
	activityEmpty           ui.Widget
	adapterHost             *ui.Box
	activityHost            *ui.Box
	warnings                *ui.Box
}

var overviews = map[*env]*overview{}

func newOverview(e *env) *overview {
	o := &overview{e: e, sections: map[string]ui.Widget{}}
	overviews[e] = o
	o.body = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	o.warnings = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	o.target = newOverviewTarget(e)
	targetBox := ui.VBox(0, o.target.w)
	targetBox.Align = ui.AlignStretch
	targetBox.Style.Padding = ui.Insets{Bottom: 20}
	o.root = pageRoot(targetBox, o.body, o.warnings)

	o.sections["stats"] = o.buildStats()
	o.sections["network"] = o.buildNetwork()
	o.pub = newPublicIPPanel(e)
	o.sections["publicIP"] = o.pub.w
	o.sections["discovery"] = o.buildDiscovery()
	o.sections["adapters"] = o.buildAdapters()
	o.sections["activity"] = o.buildActivity()

	e.app.SubscribeSystem(o.refreshSystem)
	e.app.Jobs.Subscribe(o.refreshJobs)
	// The engine's connection state arrives with the jobs: the active
	// adapter count waits for it (online ? up.length : '-').
	e.app.Jobs.Subscribe(o.refreshSystem)
	e.app.State.Subscribe("overviewLayout", o.arrange)
	o.root.onLayout = func(*ui.Ctx) {
		if o.e.shell.Active == "overview" {
			o.pub.load(false)
			o.loadExtras(false)
		}
	}
	o.refreshSystem()
	o.refreshJobs()
	o.arrange()
	return o
}

// arrange lays the shown sections out; adapters and activity share a row
// (.grid.columns) when next to each other.
func (o *overview) arrange() {
	l := o.e.overviewLayout()
	hidden := map[string]bool{}
	for _, id := range l.Hidden {
		hidden[id] = true
	}
	var shown []string
	for _, id := range l.Order {
		if !hidden[id] {
			shown = append(shown, id)
		}
	}
	key := strings.Join(shown, ",")
	if key == o.arranged && len(o.body.Children) > 0 {
		return
	}
	o.arranged = key
	o.body.Children = nil
	for i := 0; i < len(shown); i++ {
		id := shown[i]
		next := ""
		if i+1 < len(shown) {
			next = shown[i+1]
		}
		if (id == "adapters" && next == "activity") || (id == "activity" && next == "adapters") {
			g := &Grid{Cols: []GridCol{{Fr: 1.6}, {Fr: 1, Min: 270}}, Gap: 16}
			g.Responsive = columnsResponsive
			g.Children = []ui.Widget{o.sections[id], o.sections[next]}
			o.body.Children = append(o.body.Children, marginTop(g, 16))
			i++
			continue
		}
		w := o.sections[id]
		if id == "adapters" || id == "activity" {
			w = marginTop(w, 16)
		}
		o.body.Children = append(o.body.Children, w)
	}
	if len(o.body.Children) == 0 {
		l := &ui.Label{Text: "All dashboard sections are hidden. Choose Customize to show them again.", Size: 12, Tone: ui.ToneMuted, Wrap: true}
		o.body.Children = []ui.Widget{centred(l)}
	}
	o.invalidate()
}

// columnsResponsive is .columns with its media queries.
func columnsResponsive(g *Grid, w float64) {
	switch v := viewport(w); {
	case v <= 1000:
		g.Cols = []GridCol{{Fr: 1}}
	case v <= 1200:
		g.Cols = []GridCol{{Fr: 1.35}, {Fr: 1, Min: 250}}
	default:
		g.Cols = []GridCol{{Fr: 1.6}, {Fr: 1, Min: 270}}
	}
}

func (o *overview) invalidate() {
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// ---- Summary cards (statCard) ----

func statCard(name, icon string, compact bool) (w ui.Widget, value, foot *ui.Label) {
	title := &ui.Label{Text: name, Size: 11, Weight: ui.WeightMedium, Tone: ui.ToneMuted, LineHeight: 1.3}
	head := ui.HBox(10, iconTile(icon), title)
	head.Align = ui.AlignCenter
	value = &ui.Label{Size: 24, Weight: ui.WeightBold, Tone: ui.ToneText, LineHeight: 1.35, Wrap: true, Spacing: -0.65}
	if compact {
		value.Size, value.Mono, value.Spacing = 18, true, -0.25
	}
	foot = &ui.Label{Size: 10, Tone: ui.ToneFaint, LineHeight: 1.45, Wrap: true}
	b := infoCard(ui.Insets{Top: 15, Right: 17, Bottom: 15, Left: 17}, head, value, foot)
	b.Gap, b.Justify = 8, ui.AlignCenter
	return withMinH(b, 110), value, foot
}

// infoCard is .overview-info-card (panel, border, radius, a faint shadow).
func infoCard(pad ui.Insets, children ...ui.Widget) *ui.Box {
	b := &ui.Box{Node: ui.Node{Children: children}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius, Padding: pad}
	}
	return b
}

func (o *overview) buildStats() ui.Widget {
	g := &Grid{Cols: repeatCols(4), Gap: 15}
	g.Responsive = func(g *Grid, w float64) {
		v := viewport(w)
		g.Gap = 15
		if v <= 1200 {
			g.Gap = 11
		}
		g.Cols = repeatCols(4)
		if v <= 1000 {
			g.Cols = repeatCols(2)
		}
	}
	var a, b, c, d ui.Widget
	a, o.computer, o.computerFoot = statCard("Computer", "monitor", true)
	b, o.active, o.activeFoot = statCard("Active adapters", "network", false)
	c, o.ipv4, o.ipv4Foot = statCard("Local IPv4", "cable", true)
	d, o.diag, o.diagFoot = statCard("Diagnostics", "activity", false)
	g.Children = []ui.Widget{a, b, c, d}
	return g
}

func repeatCols(n int) []GridCol {
	out := make([]GridCol, n)
	for i := range out {
		out[i] = GridCol{Fr: 1}
	}
	return out
}

// primaryAdapter picks the adapter the summary describes: the first active
// one with an IPv4 address and a gateway, else with an IPv4 address, else
// the first active one.
func primaryAdapter(ifs []appstate.Interface) (*appstate.Interface, []*appstate.Interface) {
	var up []*appstate.Interface
	for i := range ifs {
		if ifs[i].Up && !ifs[i].Loopback {
			up = append(up, &ifs[i])
		}
	}
	hasIPv4 := func(a *appstate.Interface) bool {
		for _, x := range a.Addresses {
			if reIPv4Start.MatchString(x) {
				return true
			}
		}
		return false
	}
	hasGW := func(a *appstate.Interface) bool { return len(a.Gateways) > 0 || (a.Gateway != nil && a.Gateway != "") }
	for _, a := range up {
		if hasIPv4(a) && hasGW(a) {
			return a, up
		}
	}
	for _, a := range up {
		if hasIPv4(a) {
			return a, up
		}
	}
	if len(up) > 0 {
		return up[0], up
	}
	return nil, up
}

func (o *overview) refreshSystem() {
	sys := o.e.app.System
	ifs := sys.Interfaces
	primary, up := primaryAdapter(ifs)
	online := o.e.app.Jobs.Online()

	o.computer.Text = orText(sys.Hostname, "Not loaded")
	o.computerFoot.Text = "Local system information"
	if sys.OS != "" {
		o.computerFoot.Text = sys.OS + " · " + sys.Arch
	}
	o.active.Text = "-"
	if online {
		o.active.Text = itoa(len(up))
	}
	o.activeFoot.Text = itoa(len(ifs)) + " total adapters"
	var ips []string
	if primary != nil {
		for _, x := range primary.Addresses {
			if reIPv4Start.MatchString(x) {
				ips = append(ips, x)
			}
		}
	}
	first := ""
	if len(ips) > 0 {
		first = ips[0]
	}
	foot := ""
	if a, p, m, ok := ipv4MaskParts(first); ok {
		o.ipv4.Text = a
		foot = "Mask " + m + " (/" + itoa(p) + ") · "
	} else {
		o.ipv4.Text = orText(first, "Not available")
	}
	o.ipv4Foot.Text = foot + adapterLabel(primary, "No active IPv4 adapter")

	// Gateways, DNS and DHCP.
	var gws []string
	for _, g := range sys.Gateways {
		gws = append(gws, scalar(g))
	}
	o.gwVal.Text = strings.Join(gws, ", ")
	o.gwCard.Hidden = len(gws) == 0
	dns := overviewDNS(sys, primary, up)
	o.dnsVal.Text = strings.Join(dns, ", ")
	o.dnsCard.Hidden = len(dns) == 0
	o.dhcpVal.Text = o.dhcpServer(primary, up)
	o.dhcpCard.Hidden = o.dhcpVal.Text == ""
	o.networkWrap.Hidden = o.gwCard.Hidden && o.dnsCard.Hidden && o.dhcpCard.Hidden

	// Adapters.
	o.adapterSub.Text = "From this computer"
	if sys.Hostname != "" {
		o.adapterSub.Text = "On " + sys.Hostname
	}
	o.adaptersEmpty = emptyState("network", "Local network information", "Open the executable to load this computer's network adapters.", true)
	if online {
		o.adaptersEmpty = emptyState("network", "No adapter information available", "Refresh to request the current adapter list.", true)
	}
	o.adapterHost.Children = []ui.Widget{o.adapters}
	if len(ifs) == 0 {
		o.adapterHost.Children = []ui.Widget{o.adaptersEmpty}
	}
	o.adapters.Refresh()

	// Warnings.
	o.warnings.Children = nil
	for _, w := range sys.Warnings {
		o.warnings.Children = append(o.warnings.Children, marginTop(ui.Notice("info", scalar(w), ui.ToneWarn), 16))
	}
	o.invalidate()
}

func orText(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

var reDottedQuad = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3}){3}$`)

// overviewDNS lists the DNS servers once each, IPv4 first, then IPv6.
func overviewDNS(sys appstate.System, primary *appstate.Interface, up []*appstate.Interface) []string {
	var values []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		values = append(values, s)
	}
	if primary != nil {
		for _, v := range primary.DNS {
			add(v)
		}
	}
	for _, v := range sys.DNSServers {
		add(scalar(v))
	}
	for _, a := range up {
		for _, v := range a.DNS {
			add(v)
		}
	}
	var v4, v6, other []string
	for _, v := range values {
		switch {
		case reDottedQuad.MatchString(v):
			v4 = append(v4, v)
		case strings.Contains(v, ":"):
			v6 = append(v6, v)
		default:
			other = append(other, v)
		}
	}
	return append(append(v4, v6...), other...)
}

func (o *overview) dhcpServer(primary *appstate.Interface, up []*appstate.Interface) string {
	cands := up
	if primary != nil {
		cands = append([]*appstate.Interface{primary}, up...)
	}
	for _, a := range cands {
		for _, x := range o.extras {
			idx, isNum := x["index"].(float64)
			if (a.ID != "" && x["id"] == a.ID) || (isNum && int(idx) == a.Index) || (a.Name != "" && x["name"] == a.Name) {
				if s, ok := x["dhcpServer"].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
				break
			}
		}
	}
	return ""
}

// loadExtras reads /api/local-tools/ip once for the DHCP server.
func (o *overview) loadExtras(force bool) {
	if !o.e.app.Jobs.Online() || o.extrasBusy || (o.extrasLoaded && !force) {
		return
	}
	o.extrasBusy = true
	app.Go(o.e.shell, func() ([]map[string]any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var snap struct {
			Adapters []map[string]any `json:"adapters"`
		}
		err := o.e.app.Engine.Get(ctx, "/api/local-tools/ip", &snap)
		return snap.Adapters, err
	}, func(list []map[string]any, err error) {
		o.extrasBusy, o.extrasLoaded = false, true
		if err == nil {
			o.extras = list
			o.refreshSystem()
		}
	})
}

func contextCard(icon, title string) (*ui.Box, *ui.Label) {
	val := &ui.Label{Size: 12, Weight: ui.WeightNormal, Mono: true, Tone: ui.ToneText, LineHeight: 1.35, Wrap: true}
	val.Shrink = true
	t := &ui.Label{Text: title, Size: 11, Weight: ui.WeightMedium, Tone: ui.ToneMuted, LineHeight: 1.3}
	content := ui.VBox(4, t, val)
	content.Grow, content.Shrink = 1, true
	b := infoCard(ui.Sym(13, 16), iconTile(icon), content)
	b.Axis, b.Gap, b.Align = ui.AxisRow, 11, ui.AlignCenter
	return b, val
}

func (o *overview) buildNetwork() ui.Widget {
	o.gwCard, o.gwVal = contextCard("route", "Default gateways")
	o.dnsCard, o.dnsVal = contextCard("dns", "Configured DNS servers")
	o.dhcpCard, o.dhcpVal = contextCard("server", "DHCP server")
	o.network = &Grid{AutoMin: 260, Gap: 16}
	o.network.Responsive = func(g *Grid, w float64) {
		g.AutoMin = 260
		if viewport(w) <= 760 {
			g.AutoMin = w
		}
	}
	o.network.Children = []ui.Widget{withMinH(o.gwCard, 64), withMinH(o.dnsCard, 64), withMinH(o.dhcpCard, 64)}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{o.network}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Style.Padding = ui.Insets{Top: 14, Bottom: 14}
	o.networkWrap = b
	return b
}

func (o *overview) buildDiscovery() ui.Widget {
	title := &ui.Label{Text: "Scan a local network", Size: 13, Weight: ui.WeightBold, Tone: ui.ToneText}
	desc := &ui.Label{Text: "Choose an active adapter, review the range, and check its devices.", Size: 11, Tone: ui.ToneMuted, Wrap: true}
	texts := ui.VBox(4, title, desc)
	texts.Grow, texts.Shrink = 1, true
	btn := ui.NewButton("Network discovery", "search", ui.BtnPrimary, func() { o.e.scanNetwork("") })
	b := card(ui.Sym(16, 18), texts, btn)
	b.Axis, b.Gap, b.Align, b.Justify = ui.AxisRow, 16, ui.AlignCenter, ui.AlignBetween
	return marginTop(b, 16)
}

// scanNetwork opens Network discovery for an adapter's network
// (data-scan-network="discover", with data-adapter-key when given).
func (e *env) scanNetwork(adapterKey string) {
	if adapterKey != "" {
		found := false
		for _, ch := range localIPv4Choices(e.app.System.Interfaces) {
			if ch.Key == adapterKey {
				found = true
				e.app.State.Set("networkAdapter", ch.Key)
				e.setNetworkRange(ch.Network)
			}
		}
		if !found {
			e.toast("This IPv4 adapter is no longer available. Refresh the local network information.", "error")
			return
		}
	} else {
		e.ensureNetworkSelection()
	}
	e.navigate("discover")
}

// ---- Network adapters (renderAdapters) ----

func (o *overview) buildAdapters() ui.Widget {
	e := o.e
	cols := []ListCol{
		{ID: "up", Name: "Status", Type: "number", Value: func(r any) any {
			if r.(*appstate.Interface).Up {
				return 1
			}
			return 0
		}},
		{ID: "name", Name: "Name", Value: func(r any) any { return r.(*appstate.Interface).Name }},
		{ID: "description", Name: "Description", Value: func(r any) any { return r.(*appstate.Interface).Description }},
		{ID: "index", Name: "Interface index", Type: "number", Value: func(r any) any { return r.(*appstate.Interface).Index }},
		{ID: "address", Name: "IP address", Type: "ip", Value: func(r any) any {
			if a := r.(*appstate.Interface).Addresses; len(a) > 0 {
				return a[0]
			}
			return ""
		}},
		{ID: "mtu", Name: "MTU", Type: "number", Value: func(r any) any { return r.(*appstate.Interface).MTU }},
	}
	o.adapters = e.dataList(&ListConfig{
		ID: "overview:adapters", View: "overview:adapters", Name: "adapters", Columns: cols,
		Rows: func() []any {
			ifs := e.app.System.Interfaces
			out := make([]any, len(ifs))
			for i := range ifs {
				out[i] = &ifs[i]
			}
			return out
		},
		Search: func(r any) string {
			a := r.(*appstate.Interface)
			b, _ := json.Marshal(a.Raw)
			if a.Raw == nil {
				b, _ = json.Marshal(a)
			}
			return string(b)
		},
		DefaultSort: "up", DefaultDesc: true, PageSize: 12, CardGap: 10,
		Card: func(r any) ui.Widget { return e.adapterCard(r.(*appstate.Interface)) },
	})
	o.adapterHost = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	o.adapterSub = ui.Text("From this computer", 11, ui.WeightNormal, ui.ToneMuted)
	view := ui.NewButton("View details", "", ui.BtnGhost, func() { e.navigate("local") })
	view.Small = true
	return panelWithSub("Network adapters", o.adapterSub, []ui.Widget{view}, o.adapterHost, true)
}

// panelWithSub is ui.Panel whose sub-title can change; padded pads the body
// (.panel-body) or leaves it to the content (#recentActivity).
func panelWithSub(title string, sub *ui.Label, actions []ui.Widget, body ui.Widget, padded bool) *ui.Box {
	p := ui.Panel("", "", nil, nil)
	titles := ui.VBox(3, ui.Text(title, 16, ui.WeightBold, ui.ToneText), sub)
	titles.Grow = 1
	head := &ui.Box{Node: ui.Node{Children: append([]ui.Widget{titles}, actions...)}, Axis: ui.AxisRow, Gap: 12, Align: ui.AlignCenter, Justify: ui.AlignBetween}
	head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(16, 18), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	wrap := &ui.Box{Node: ui.Node{Children: []ui.Widget{body}, Grow: 1}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	if padded {
		wrap.Style.Padding = ui.Uniform(18)
	} else {
		wrap.Style.Padding = ui.Sym(0, 18)
	}
	p.Children = []ui.Widget{head, wrap}
	return p
}

var reWireless = regexp.MustCompile(`(?i)wi.?fi|wireless|wlan`)

// adapterCard is renderAdapters' card (.adapter).
func (e *env) adapterCard(a *appstate.Interface) ui.Widget {
	icon := "cable"
	if a.Loopback {
		icon = "refresh"
	} else if reWireless.MatchString(a.Name) {
		icon = "wifi"
	}
	label := adapterLabel(a, "Adapter "+itoa(a.Index))
	ic := &ui.Fixed{Node: ui.Node{FixedW: 16, FixedH: 16}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) { ui.Icon(c, icon, r, x.Theme.Accent) }}
	title := &ui.Label{Text: label, Size: 12, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true}
	title.Grow, title.Shrink, title.Tooltip = 1, true, label
	st, txt := "cancelled", "Down"
	if a.Up {
		st, txt = "ok", "Up"
	}
	head := ui.HBox(9, ic, title, pill(st, txt))
	head.Align = ui.AlignCenter
	head.Style.Padding.Bottom = 9

	field := func(name string, value ui.Widget) ui.Widget {
		return ui.VBox(3, ui.Text(name, 10, ui.WeightNormal, ui.ToneFaint), value)
	}
	mono := func(s string) *ui.Label {
		l := &ui.Label{Text: s, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true}
		l.Shrink = true
		return l
	}
	addrs := ui.VBox(4)
	for _, v := range a.Addresses {
		l := mono(addressWithMask(v))
		l.Tooltip = addressWithMask(v)
		addrs.Children = append(addrs.Children, l)
	}
	if len(a.Addresses) == 0 {
		addrs.Children = append(addrs.Children, mono("No assigned address"))
	}
	speedName, speed := "Interface", "Index "+itoa(a.Index)
	if a.SpeedMbps > 0 {
		speedName, speed = "Link speed", num(a.SpeedMbps, 0)+" Mbps"
	} else if a.Loopback {
		speed = "Loopback"
	}
	mtu := "Not reported"
	if a.MTU != 0 {
		mtu = itoa(a.MTU)
	}
	details := []ui.Widget{
		field("IP addresses", addrs),
		field("MAC address", mono(orText(a.MAC, "Not reported"))),
		field("MTU", mono(mtu)),
		field(speedName, mono(speed)),
	}
	if a.Gateway != nil && a.Gateway != "" {
		details = append(details, field("Gateway", mono(scalar(a.Gateway))))
	}
	if len(a.DNS) > 0 {
		details = append(details, field("DNS servers", mono(strings.Join(a.DNS, ", "))))
	}
	grid := &Grid{Cols: repeatCols(2), Gap: 16, RowGap: 7}
	grid.Children = details
	kids := []ui.Widget{head, grid}

	if choices := localIPv4Choices([]appstate.Interface{*a}); len(choices) > 0 {
		row := ui.HBox(6)
		row.Wrap = true
		for _, c := range choices {
			c := c
			text := "Scan network"
			if len(choices) > 1 {
				text = c.Network
			}
			b := ui.NewButton(text, "network", ui.BtnGhost, func() { e.scanNetwork(c.Key) })
			b.Small, b.Tooltip = true, "Scan the network for "+c.Address
			row.Children = append(row.Children, b)
		}
		scan := ui.HBox(8, ui.Text("Local network scan", 10, ui.WeightNormal, ui.ToneFaint), row)
		scan.Align, scan.Justify = ui.AlignCenter, ui.AlignBetween
		scan.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Insets{Top: 10}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
		}
		kids = append(kids, marginTop(scan, 11))
	}
	b := &ui.Box{Node: ui.Node{Children: kids}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 9, Padding: ui.Sym(13, 14)}
	}
	return b
}

// ---- Recent activity (renderActivity) ----

func (o *overview) buildActivity() ui.Widget {
	e := o.e
	o.activity = e.dataList(&ListConfig{
		ID: "overview:activity", View: "overview:activity", Name: "activity",
		Columns: []ListCol{
			{ID: "started", Name: "Time", Type: "date", Value: func(r any) any { return r.(*appstate.Job).Started },
				Text: func(r any) string { return clock(r.(*appstate.Job).Started) }},
			{ID: "tool", Name: "Tool", Value: func(r any) any { return jobTitle(r.(*appstate.Job)) }},
			{ID: "target", Name: "Target", Type: "ip", Value: func(r any) any { return orText(r.(*appstate.Job).Target, "Local computer") }},
			{ID: "status", Name: "Status", Value: func(r any) any { return r.(*appstate.Job).Status },
				Pill: func(r any) (string, string) { s := r.(*appstate.Job).Status; return s, s }},
			{ID: "view", NoSort: true, Value: func(any) any { return "" },
				Button: func(r any) (string, func()) { id := r.(*appstate.Job).ID; return "View", func() { e.openJob(id) } }},
		},
		Rows: func() []any {
			list := e.app.Jobs.List()
			out := make([]any, len(list))
			for i, j := range list {
				out[i] = j
			}
			return out
		},
		Search: func(r any) string {
			j := r.(*appstate.Job)
			return jobTitle(j) + " " + j.Target + " " + j.Status
		},
		DefaultSort: "started", DefaultDesc: true, PageSize: 6,
		Entry: func(r any) (entry, bool) { j := r.(*appstate.Job); return targetEntry(j.Target, j.Tool), true },
	})
	o.activityEmpty = emptyState("clock", "No diagnostics yet", "Start with a device check or choose a diagnostic tool.", true)
	o.activityHost = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	o.activitySub = ui.Text("Current app session", 11, ui.WeightNormal, ui.ToneMuted)
	all := ui.NewButton("All results", "", ui.BtnGhost, func() { e.navigate("reports") })
	all.Small = true
	return panelWithSub("Recent activity", o.activitySub, []ui.Widget{all}, o.activityHost, false)
}

func (o *overview) refreshJobs() {
	list := o.e.app.Jobs.List()
	o.diag.Text = itoa(len(list))
	o.diagFoot.Text = itoa(o.e.app.Jobs.RunningCount()) + " currently running"
	if len(list) == 0 {
		o.activityHost.Children = []ui.Widget{o.activityEmpty}
	} else {
		o.activityHost.Children = []ui.Widget{o.activity}
	}
	o.activity.Refresh()
	o.invalidate()
}

// ---- Customize dialog (ux-customize.js) ----

func openOverviewCustomize(e *env) {
	if lastCtx == nil {
		return
	}
	list := ui.VBox(6)
	var dlg *ui.Dialog
	var render func()
	render = func() {
		l := e.overviewLayout()
		hidden := map[string]bool{}
		for _, id := range l.Hidden {
			hidden[id] = true
		}
		names := map[string]string{}
		for _, s := range overviewSections {
			names[s[0]] = s[1]
		}
		list.Children = nil
		for i, id := range l.Order {
			i, id := i, id
			box := ui.NewCheckbox(names[id], !hidden[id], func(on bool) {
				l := e.overviewLayout()
				var h []string
				for _, x := range l.Hidden {
					if x != id {
						h = append(h, x)
					}
				}
				if !on {
					h = append(h, id)
				}
				l.Hidden = append([]string{}, h...)
				e.setOverviewLayout(&l)
				render()
			})
			box.Grow = 1
			move := func(d int) func() {
				return func() {
					l := e.overviewLayout()
					to := i + d
					if to < 0 || to >= len(l.Order) {
						return
					}
					l.Order[i], l.Order[to] = l.Order[to], l.Order[i]
					e.setOverviewLayout(&l)
					render()
				}
			}
			up := ui.NewIconButton("arrowUp", "Move "+names[id]+" up", move(-1))
			up.Tooltip, up.Disabled = "Move up", i == 0
			down := ui.NewIconButton("arrowDown", "Move "+names[id]+" down", move(1))
			down.Tooltip, down.Disabled = "Move down", i == len(l.Order)-1
			row := ui.HBox(8, box, up, down)
			row.Align = ui.AlignCenter
			row.StyleFn = func(x *ui.Ctx) ui.Style {
				return ui.Style{Padding: ui.Sym(6, 10), Border: x.Theme.Line, BorderW: 1, Radius: 8, Background: x.Theme.Panel}
			}
			list.Children = append(list.Children, row)
		}
		if lastCtx != nil {
			lastCtx.Invalidate()
		}
	}
	render()
	help := &ui.Label{Text: "Choose which sections the Overview shows and their order. Network adapters and Recent activity sit side by side when they are next to each other.", Size: 11, Tone: ui.ToneMuted, Wrap: true}
	reset := ui.NewButton("Reset to default", "", ui.BtnGhost, func() { e.setOverviewLayout(nil); render() })
	done := ui.NewButton("Done", "", ui.BtnPrimary, func() { dlg.Close() })
	dlg = ui.NewDialog("Customize Overview", ui.VBox(12, help, list), reset, done)
	dlg.Show(lastCtx)
}

// ---- Public IP (publicIPPanelHTML, renderPublicIPPanels, loadPublicIP) ----

type ipFamily struct {
	Status  string `json:"status"`
	Address string `json:"address"`
	Error   string `json:"error"`
}

type publicIPSnapshot struct {
	Provider  string    `json:"provider"`
	CheckedAt string    `json:"checkedAt"`
	ExpiresAt string    `json:"expiresAt"`
	IPv4      *ipFamily `json:"ipv4"`
	IPv6      *ipFamily `json:"ipv6"`
}

var reIPChars = regexp.MustCompile(`^[0-9a-fA-F:.]+$`)

func checkPublicIP(s *publicIPSnapshot) error {
	bad := errorString("The app returned an unreadable public IP result.")
	if s == nil || s.Provider != "ipify" {
		return bad
	}
	if _, ok := parseTime(s.CheckedAt); !ok {
		return bad
	}
	if _, ok := parseTime(s.ExpiresAt); !ok {
		return bad
	}
	for _, f := range []*ipFamily{s.IPv4, s.IPv6} {
		if f == nil || (f.Status != "ok" && f.Status != "unavailable") {
			return bad
		}
		if f.Status == "ok" && (f.Address == "" || len(f.Address) > 64 || !reIPChars.MatchString(f.Address)) {
			return bad
		}
		if f.Status == "ok" {
			f.Error = ""
		} else {
			f.Address = ""
			if f.Error == "" {
				f.Error = "This public address could not be checked."
			}
			f.Error = clip(f.Error, 240)
		}
	}
	return nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// publicIP is shared by every panel (publicIPState): transient, never saved.
type publicIPState struct {
	snapshot    *publicIPSnapshot
	loading     bool
	err         string
	retryAfter  time.Time
	lastAttempt string
	panels      []*publicIPPanel
}

var publicIPs = map[*env]*publicIPState{}

type publicIPPanel struct {
	e       *env
	w       ui.Widget
	status  *ui.Label
	addr    map[string]*ui.Label
	copy    map[string]*ui.IconButton
	errs    map[string]*ui.Label
	refresh *ui.Button
	meta    *ui.Label
	message *ui.Label
	// messageBox holds message with its padding; hidden with it.
	messageBox *ui.Box
}

func newPublicIPPanel(e *env) *publicIPPanel {
	st := publicIPs[e]
	if st == nil {
		st = &publicIPState{}
		publicIPs[e] = st
	}
	p := &publicIPPanel{e: e, addr: map[string]*ui.Label{}, copy: map[string]*ui.IconButton{}, errs: map[string]*ui.Label{}}
	st.panels = append(st.panels, p)
	h2 := &ui.Label{Text: "Public IP", Size: 11, Weight: ui.WeightMedium, Tone: ui.ToneMuted}
	p.status = &ui.Label{Text: "Not checked", Size: 10, Tone: ui.ToneFaint, LineHeight: 1.4}
	heading := ui.VBox(2, h2, p.status)
	fams := &Grid{Cols: []GridCol{{Fr: 0.8}, {Fr: 1.2}}, Gap: 14}
	for _, f := range [][2]string{{"ipv4", "Public IPv4"}, {"ipv6", "Public IPv6"}} {
		fam, name := f[0], f[1]
		lab := &ui.Label{Text: name, Size: 9, Tone: ui.ToneMuted}
		val := &ui.Label{Text: "Not checked", Size: 12, Mono: true, Tone: ui.ToneText, LineHeight: 1.45, Wrap: true}
		val.Shrink = true
		cp := ui.NewIconButton("copy", "Copy "+strings.ToLower(name)+" address", func() {
			s := publicIPs[e].snapshot
			if s == nil {
				return
			}
			r := s.IPv4
			if fam == "ipv6" {
				r = s.IPv6
			}
			if r != nil && r.Status == "ok" && r.Address != "" {
				e.copyText(r.Address)
			}
		})
		cp.Plain = true
		cp.Disabled = true
		ev := &ui.Label{Size: 9, Tone: ui.ToneMuted, LineHeight: 1.4, Wrap: true}
		ev.Hidden = true
		valueRow := ui.HBox(5, val, cp)
		valueRow.Align = ui.AlignCenter
		p.addr[fam], p.copy[fam], p.errs[fam] = val, cp, ev
		fams.Children = append(fams.Children, ui.VBox(1, lab, withMinH(valueRow, 25), ev))
	}
	content := &Grid{Cols: []GridCol{{Fr: 0, Min: 32}, {Fr: 0.5, Min: 90}, {Fr: 2}}, Gap: 11}
	content.Responsive = func(g *Grid, w float64) {
		g.Cols = []GridCol{{Fr: 0, Min: 32}, {Fr: 0.5, Min: 90}, {Fr: 2}}
	}
	content.Children = []ui.Widget{ui.VBox(0, iconTile("dns")), heading, fams}
	p.refresh = ui.NewButton("Refresh", "refresh", ui.BtnGhost, func() { p.load(true) })
	p.refresh.Small = true
	p.refresh.Tooltip = "Check public IPv4 and IPv6 through ipify again"
	p.refresh.Label = "Refresh public IP addresses"
	content.Grow, content.Shrink = 1, true
	main := ui.HBox(14, content, p.refresh)
	main.Align = ui.AlignCenter
	p.meta = &ui.Label{Text: "ipify · Not checked", Size: 9, Tone: ui.ToneMuted, LineHeight: 1.45}
	help := &ui.Label{Text: "Uses this computer's current Internet route, including a VPN when applicable. Refresh after changing networks.", Size: 9, Tone: ui.ToneMuted, LineHeight: 1.45, Wrap: true}
	help.Shrink = true
	foot := ui.HBox(12, p.meta, help)
	foot.Wrap = true
	foot.Style.Padding = ui.Insets{Top: 7, Left: 43}
	p.message = &ui.Label{Size: 10, Tone: ui.ToneWarn, Wrap: true}
	p.message.Hidden = true
	msg := &ui.Box{Node: ui.Node{Children: []ui.Widget{p.message}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 5, Left: 43}}}
	p.messageBox = msg
	b := infoCard(ui.Sym(13, 16), main, foot, msg)
	p.w = &ui.Box{Node: ui.Node{Children: []ui.Widget{b}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Bottom: 2}}}
	p.render()
	return p
}

func (p *publicIPPanel) render() {
	st := publicIPs[p.e]
	online := p.e.app.Jobs.Online()
	s := st.snapshot
	var ok []string
	if s != nil {
		if s.IPv4 != nil && s.IPv4.Status == "ok" {
			ok = append(ok, "IPv4")
		}
		if s.IPv6 != nil && s.IPv6.Status == "ok" {
			ok = append(ok, "IPv6")
		}
	}
	switch {
	case st.loading:
		p.status.Text = "Checking..."
	case !online:
		p.status.Text = "Engine offline"
	case st.err != "":
		p.status.Text = "Check failed"
	case len(ok) == 2:
		p.status.Text = "IPv4 + IPv6"
	case len(ok) == 1:
		p.status.Text = ok[0] + " detected"
	case s != nil:
		p.status.Text = "Unavailable"
	default:
		p.status.Text = "Not checked"
	}
	for _, fam := range []string{"ipv4", "ipv6"} {
		var r *ipFamily
		if s != nil {
			r = s.IPv4
			if fam == "ipv6" {
				r = s.IPv6
			}
		}
		addr := ""
		if r != nil && r.Status == "ok" {
			addr = r.Address
		}
		v := p.addr[fam]
		switch {
		case addr != "":
			v.Text = addr
		case st.loading && s == nil:
			v.Text = "Checking..."
		case r != nil || st.err != "":
			v.Text = "Unavailable"
		default:
			v.Text = "Not checked"
		}
		v.Tone = ui.ToneText
		if addr == "" {
			v.Tone = ui.ToneMuted
		}
		fname := "IPv4"
		if fam == "ipv6" {
			fname = "IPv6"
		}
		c := p.copy[fam]
		c.Disabled = addr == ""
		c.Tooltip = "No public " + fname + " address to copy"
		if addr != "" {
			c.Tooltip = "Copy last checked public " + fname + " address"
		}
		e := p.errs[fam]
		e.Text = ""
		if r != nil {
			e.Text = r.Error
		}
		e.Hidden = e.Text == ""
	}
	p.refresh.Disabled = st.loading || !online
	if st.loading {
		p.refresh.Text = "Checking..."
	} else {
		p.refresh.Text = "Refresh"
	}
	checked, attempt := "", ""
	if s != nil {
		checked = publicIPTime(s.CheckedAt)
	}
	attempt = publicIPTime(st.lastAttempt)
	switch {
	case checked != "":
		p.meta.Text = "ipify · Last checked " + checked
		if st.loading {
			p.meta.Text += " · Showing last result"
		}
	case st.loading:
		p.meta.Text = "ipify · Checking IPv4 and IPv6"
	case attempt != "":
		p.meta.Text = "ipify · Last attempt " + attempt
	default:
		p.meta.Text = "ipify · Not checked"
	}
	p.message.Text = st.err
	p.message.Hidden = st.err == ""
	p.messageBox.Hidden = p.message.Hidden
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func publicIPTime(v string) string {
	t, ok := parseTime(v)
	if !ok {
		return ""
	}
	return formatTime(t, true, false)
}

// load is loadPublicIP: a cached answer is used until it expires, and a
// failure waits five minutes unless the user presses Refresh.
func (p *publicIPPanel) load(force bool) {
	st := publicIPs[p.e]
	if !p.e.app.Jobs.Online() || st.loading {
		return
	}
	if !force {
		if st.snapshot != nil {
			if t, ok := parseTime(st.snapshot.ExpiresAt); ok && t.After(time.Now()) {
				return
			}
		}
		if st.retryAfter.After(time.Now()) {
			return
		}
	}
	st.loading, st.err = true, ""
	for _, q := range st.panels {
		q.render()
	}
	app.Go(p.e.shell, func() (*publicIPSnapshot, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var s publicIPSnapshot
		var err error
		if force {
			err = p.e.app.Engine.Post(ctx, "/api/public-ip/refresh", map[string]any{}, &s)
		} else {
			err = p.e.app.Engine.Get(ctx, "/api/public-ip", &s)
		}
		if err == nil {
			err = checkPublicIP(&s)
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = context.DeadlineExceeded
		}
		return &s, err
	}, func(s *publicIPSnapshot, err error) {
		st.loading = false
		if err != nil {
			st.snapshot = nil
			st.lastAttempt = time.Now().UTC().Format(time.RFC3339)
			st.retryAfter = time.Now().Add(5 * time.Minute)
			if err == context.DeadlineExceeded {
				st.err = "The public IP check timed out. Use Refresh to try again."
			} else {
				st.err = clip("Public IP could not be checked. "+clip(err.Error(), 240), 400)
			}
		} else {
			st.snapshot, st.lastAttempt, st.retryAfter = s, s.CheckedAt, time.Time{}
		}
		for _, q := range st.panels {
			q.render()
		}
	})
}
