package tools

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// Network discovery: TOOLS.discover, the scan scopes (scan-scopes.js), the
// scan plan (scanPlan), the Add networks / review scopes section
// (discovery-workspace.js adapterCards and scopeSummary, scan-routes.js)
// and the scan results (renderNetworkResults, networkResultBody and the
// device details pane).

func init() {
	diagTools["discover"] = diagTool{Name: "Network discovery", Icon: "search", Desc: "Discover devices across selected IPv4 networks, hosts and ranges, with recorded ICMP and TCP results.", Run: "Start scan", Target: "192.168.10.0/24", Label: "Scan scopes",
		Primary: []diagField{{ID: "ports", Name: "TCP discovery ports", Value: "80,443,22,445,3389", Wide: true},
			{ID: "resolveHostnames", Name: "Resolve hostnames", Type: "checkbox", Value: true, Desc: "Use configured DNS servers and the local hosts file to look up each address."},
			{ID: "identify", Name: "Read device model (UPnP)", Type: "checkbox", Value: true, Desc: "Devices must advertise UPnP model information to be identified."}},
		Advanced: []diagField{{ID: "timeoutMs", Name: "Probe timeout (ms)", Type: "number", Value: nv(400), Min: 100, Max: 10000}, {ID: "concurrency", Name: "Concurrent hosts", Type: "number", Value: nv(16), Min: 1, Max: 64}},
		Note:     "One ICMP echo and every selected TCP port are checked for each address. Hostname lookup and UPnP identification each add one check per address when enabled; a hostname does not establish a device response. Up to 1,024 hosts, 64 ports and 16,384 TCP checks per run. A refused connection provides response evidence and may come from a firewall. Unanswered probes do not prove a device is offline."}
	registerDiag("discover")
	resultRenderers["discover"] = (*env).renderDiscover
}

// networkMode is networkMode(tool).
func networkMode(tool string) bool { return tool == "discover" }

// ---- scan scopes (scan-scopes.js) ----

const scopeMaxInput = 16384

type scanScope struct {
	Raw, Canonical string
	First, Last    uint64
	Invalid        bool
}

var (
	reScopeSpace  = regexp.MustCompile(`[,;\x20\t\r\n\f\v]+`)
	reScopeJoin   = regexp.MustCompile(`[\t ]*([-/])[\t ]*`)
	reScopeIPv4   = regexp.MustCompile(`^(?:0|[1-9]\d{0,2})(?:\.(?:0|[1-9]\d{0,2})){3}$`)
	reScopePrefix = regexp.MustCompile(`^\d{1,2}$`)
	reScopeOctet  = regexp.MustCompile(`^\d{1,3}$`)
)

func scopeAddress(v uint64) string {
	return strconv.FormatUint(v>>24&255, 10) + "." + strconv.FormatUint(v>>16&255, 10) + "." + strconv.FormatUint(v>>8&255, 10) + "." + strconv.FormatUint(v&255, 10)
}

func scopeNumber(v string) (uint64, error) {
	if !reScopeIPv4.MatchString(v) {
		return 0, errText("Enter a valid IPv4 address.")
	}
	var n uint64
	for _, p := range strings.Split(v, ".") {
		o, _ := strconv.Atoi(p)
		if o > 255 {
			return 0, errText("IPv4 octets must be between 0 and 255.")
		}
		n = n*256 + uint64(o)
	}
	return n, nil
}

func scopeMaskPrefix(mask string) (int, error) {
	n, err := scopeNumber(mask)
	if err != nil {
		return 0, err
	}
	prefix, zero := 0, false
	for bit := 31; bit >= 0; bit-- {
		if n>>uint(bit)&1 == 1 {
			if zero {
				return 0, errText("Subnet masks must contain consecutive one bits followed by zero bits.")
			}
			prefix++
		} else {
			zero = true
		}
	}
	return prefix, nil
}

func scopeNetwork(address uint64, prefix int, raw string) scanScope {
	size := uint64(1) << uint(32-prefix)
	start := address / size * size
	first, last := start, start+size-1
	if prefix < 31 {
		first, last = start+1, start+size-2
	}
	return scanScope{Raw: raw, Canonical: scopeAddress(start) + "/" + itoa(prefix), First: first, Last: last}
}

type errText string

func (e errText) Error() string { return string(e) }

// parseScopeEntry is parseEntry(raw).
func parseScopeEntry(raw string) (scanScope, error) {
	if strings.HasSuffix(raw, ".*") {
		n, err := scopeNumber(raw[:len(raw)-1] + "0")
		if err != nil {
			return scanScope{}, err
		}
		return scopeNetwork(n, 24, raw), nil
	}
	if strings.Contains(raw, "/") {
		parts := strings.Split(raw, "/")
		if len(parts) != 2 || parts[1] == "" {
			return scanScope{}, errText("Use address/CIDR or address/subnet-mask.")
		}
		n, err := scopeNumber(parts[0])
		if err != nil {
			return scanScope{}, err
		}
		prefix := -1
		if strings.Contains(parts[1], ".") {
			if prefix, err = scopeMaskPrefix(parts[1]); err != nil {
				return scanScope{}, err
			}
		} else if reScopePrefix.MatchString(parts[1]) {
			prefix, _ = strconv.Atoi(parts[1])
		}
		if prefix < 0 || prefix > 32 {
			return scanScope{}, errText("IPv4 CIDR prefixes must be between 0 and 32.")
		}
		return scopeNetwork(n, prefix, raw), nil
	}
	if strings.Contains(raw, "-") {
		parts := strings.Split(raw, "-")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return scanScope{}, errText("Use an ascending IPv4 range such as 192.168.1.1-254.")
		}
		first, err := scopeNumber(parts[0])
		if err != nil {
			return scanScope{}, err
		}
		end := parts[1]
		if reScopeOctet.MatchString(end) {
			oct := strings.Split(parts[0], ".")
			o, _ := strconv.Atoi(end)
			end = strings.Join(oct[:3], ".") + "." + itoa(o)
		}
		last, err := scopeNumber(end)
		if err != nil {
			return scanScope{}, err
		}
		if last < first {
			return scanScope{}, errText("IPv4 range end must be at or after its start.")
		}
		return scanScope{Raw: raw, Canonical: scopeAddress(first) + "-" + scopeAddress(last), First: first, Last: last}, nil
	}
	n, err := scopeNumber(raw)
	if err != nil {
		return scanScope{}, err
	}
	return scanScope{Raw: raw, Canonical: scopeAddress(n), First: n, Last: n}, nil
}

// scopeTokens is tokens(value).
func scopeTokens(value string) []string {
	t := strings.TrimFunc(value, unicode.IsSpace)
	t = reScopeJoin.ReplaceAllString(t, "$1")
	var out []string
	for _, s := range reScopeSpace.Split(t, -1) {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// scopeEntries is discovery-workspace.js scopeEntries: every token, the
// invalid ones marked.
func scopeEntries(value string) []scanScope {
	var out []scanScope
	for _, raw := range scopeTokens(value) {
		s, err := parseScopeEntry(raw)
		if err != nil {
			s = scanScope{Raw: raw, Canonical: raw, Invalid: true}
		}
		out = append(out, s)
	}
	return out
}

type scopeSet struct {
	Scopes          []string
	Entries         []scanScope
	Hosts, Overlaps int
}

// parseScopes is parse(value).
func parseScopes(value string) (scopeSet, error) {
	if len(value) > scopeMaxInput {
		return scopeSet{}, errText("The scan scope list is too long. Use no more than 16,384 bytes.")
	}
	tokens := scopeTokens(value)
	if len(tokens) == 0 {
		return scopeSet{}, errText("Add a local network or enter at least one IPv4 network, host or range.")
	}
	var out scopeSet
	seen := map[string]bool{}
	for _, raw := range tokens {
		s, err := parseScopeEntry(raw)
		if err != nil {
			return scopeSet{}, errText("Invalid scope \"" + clipUnits(raw, 100) + "\": " + err.Error())
		}
		if !seen[s.Canonical] {
			seen[s.Canonical] = true
			out.Scopes = append(out.Scopes, s.Canonical)
			out.Entries = append(out.Entries, s)
		}
	}
	sorted := append([]scanScope(nil), out.Entries...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].First != sorted[j].First {
			return sorted[i].First < sorted[j].First
		}
		return sorted[i].Last < sorted[j].Last
	})
	var iv [][2]uint64
	for _, s := range sorted {
		if n := len(iv); n > 0 && s.First <= iv[n-1][1]+1 {
			if s.Last > iv[n-1][1] {
				iv[n-1][1] = s.Last
			}
		} else {
			iv = append(iv, [2]uint64{s.First, s.Last})
		}
	}
	total := 0
	for _, i := range iv {
		out.Hosts += int(i[1] - i[0] + 1)
	}
	for _, s := range out.Entries {
		total += int(s.Last - s.First + 1)
	}
	out.Overlaps = total - out.Hosts
	return out, nil
}

// ---- the scan plan (scanPlan) ----

type scanPlanT struct {
	scopeSet
	OK, TooLarge                                                   bool
	Err, CIDR                                                      string
	Ports                                                          []int
	Connections, HostnameLookups, IdentityLookups, PerHost, Probes int
}

func (e *env) networkRange() string { return e.app.State.String("networkRange", "") }

func (e *env) scanPlan() scanPlanT {
	value := e.networkRange()
	set, err := parseScopes(value)
	if err != nil {
		return scanPlanT{Err: err.Error()}
	}
	p := scanPlanT{scopeSet: set, OK: true, CIDR: strings.TrimSpace(value)}
	if p.Hosts > 1024 {
		p.OK, p.TooLarge = false, true
		p.Err = "These scopes contain " + groupThousands(p.Hosts) + " unique hosts. The limit is 1,024 hosts per run. Remove a scope or enter a smaller range."
		return p
	}
	opt := func(id string) any {
		for _, f := range diagTools["discover"].fields() {
			if f.ID == id {
				return e.formValue("discover", f)
			}
		}
		return nil
	}
	ports, err := parsePorts(valueText(opt("ports")), 64)
	if err != nil {
		p.OK, p.Err = false, err.Error()
		return p
	}
	p.Ports = ports
	p.Connections = p.Hosts * len(ports)
	if p.Connections > 16384 {
		p.OK = false
		p.Err = "These scopes and ports require " + groupThousands(p.Connections) + " TCP connections. The limit is 16,384 per run. Reduce the scopes or number of ports."
		return p
	}
	if opt("resolveHostnames") != false {
		p.HostnameLookups = p.Hosts
	}
	if opt("identify") == true {
		p.IdentityLookups = p.Hosts
	}
	p.PerHost = len(ports) + 1 + boolInt(p.HostnameLookups > 0) + boolInt(p.IdentityLookups > 0)
	p.Probes = p.Hosts * p.PerHost
	return p
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// scanCommandMeta is the command bar's scope line (updateToolCommandSummary).
func (p scanPlanT) commandMeta() string {
	if !p.OK {
		return orText(p.Err, "Review the scan scopes")
	}
	return groupThousands(len(p.Scopes)) + plural(len(p.Scopes), " scope · ", " scopes · ") + groupThousands(p.Hosts) + plural(p.Hosts, " unique host · ", " unique hosts · ") + groupThousands(p.Probes) + plural(p.Probes, " check", " checks")
}

// setNetworkRange is setCurrentTargetValue in network mode.
func (e *env) setNetworkRange(v string) {
	e.app.State.Set("networkRange", v)
	e.setForm("discover", "target", v)
	e.app.State.Set("networkRangeCleared", strings.TrimSpace(v) == "")
}

// ensureNetworkSelection picks the first local network once, as the page
// does when Network discovery opens without a chosen adapter.
func (e *env) ensureNetworkSelection() {
	if e.app.State.String("networkAdapter", "") != "" {
		return
	}
	choices := localIPv4Choices(e.app.System.Interfaces)
	key := "custom"
	if len(choices) > 0 {
		key = choices[0].Key
	}
	e.app.State.Set("networkAdapter", key)
	var cleared bool
	e.app.State.Get("networkRangeCleared", &cleared)
	if e.networkRange() == "" && !cleared && len(choices) > 0 {
		e.app.State.Set("networkRange", choices[0].Network)
		e.setForm("discover", "target", choices[0].Network)
	}
}

// toggleScope adds or removes a canonical network from the scan scopes
// (toggleAdapter, scan-routes.js toggle).
func (e *env) toggleScope(cidr string) {
	entries := scopeEntries(e.networkRange())
	exists := false
	for _, s := range entries {
		if !s.Invalid && s.Canonical == cidr {
			exists = true
		}
	}
	var next []string
	for _, s := range entries {
		if exists && !s.Invalid && s.Canonical == cidr {
			continue
		}
		next = append(next, s.Raw)
	}
	if !exists {
		next = append(next, cidr)
	}
	e.setNetworkRange(strings.Join(next, "\n"))
}

// removeScope is data-scope-remove.
func (e *env) removeScope(canonical string) {
	var next []string
	for _, s := range scopeEntries(e.networkRange()) {
		if s.Canonical != canonical {
			next = append(next, s.Raw)
		}
	}
	e.setNetworkRange(strings.Join(next, "\n"))
}

// ---- configuration: the scope field and the networks section ----

// scopeField is the multiple-scope target (targetInput(true)).
func (c *diagConfig) scopeField() ui.Widget {
	p := c.p
	ta := ui.NewTextArea("192.168.1.0/24\n192.168.2.25\n192.168.3.1-50", func(v string) {
		if len(v) > scopeMaxInput {
			v = v[:scopeMaxInput]
		}
		p.e.setNetworkRange(v)
	})
	ta.Mono, ta.FontSize, ta.Rows = true, 12, 2
	ta.SetValue(p.e.networkRange())
	ta.OnSubmit = func() { p.start() }
	ta.Label = "Scan scopes"
	ta.Grow = 1
	c.scopes = ta
	c.syncs = append(c.syncs, func() {
		if v := p.e.networkRange(); v != ta.Value && !focused(ta) {
			ta.SetValue(v)
		}
	})
	clear := newXbtn("", "close", "ghost", 11, 4, 22, func() {
		ta.SetValue("")
		p.e.setNetworkRange("")
	})
	clear.IconOnly, clear.IconSz, clear.Muted, clear.MinW = true, 12, true, 22
	clear.Label = "Clear all scan scopes"
	c.syncs = append(c.syncs, func() { clear.Hidden = ta.Value == "" })
	o := &overlayBox{base: ta, over: clear}
	o.Grow = 1
	return o
}

// overlayBox places a small control at the top right inside a field (the
// page's in-field Clear button).
type overlayBox struct {
	ui.Node
	base ui.Widget
	over *xbtn
}

func (o *overlayBox) Measure(x *ui.Ctx, a ui.Size) ui.Size { return o.base.Measure(x, a) }
func (o *overlayBox) Layout(x *ui.Ctx, r ui.Rect) {
	o.Bounds = r
	o.Children = []ui.Widget{o.base, o.over}
	o.base.Layout(x, r)
	s := o.over.Measure(x, ui.Size{W: 22, H: 22})
	o.over.Layout(x, ui.Rect{X: r.Right() - s.W - 6, Y: r.Y + 6, W: s.W, H: 22})
}
func (o *overlayBox) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &o.Node) }
func (o *overlayBox) Event(*ui.Ctx, *ui.Event) bool { return false }

// routeState is scan-routes.js's module state (shared by the windows of
// this process, as the page module is per page).
type routeNetwork struct {
	CIDR      string           `json:"cidr"`
	HostCount float64          `json:"hostCount"`
	Paths     []map[string]any `json:"paths"`
}

var routes struct {
	loaded, loading bool
	err, checkedAt  string
	networks        []routeNetwork
	query           string
	page            int
}

func routePathLabel(p map[string]any) string {
	s := func(k string) string { v, _ := p[k].(string); return v }
	name := s("interfaceName")
	if name == "" {
		if idx, ok := p["interfaceIndex"].(float64); ok && idx != 0 {
			name = "Interface " + itoa(int(idx))
		} else {
			name = orText(s("interfaceAddress"), "Unidentified adapter")
		}
	}
	adapter := name
	if d := s("interfaceDescription"); d != "" && d != name {
		adapter += " - " + d
	}
	gw := s("gateway")
	on, _ := p["onLink"].(bool)
	if on || gw == "" || gw == "0.0.0.0" {
		return "On-link | " + adapter
	}
	return "Via " + gw + " | " + adapter
}

func (e *env) loadRoutes(force bool, done func()) {
	if routes.loading || !e.app.Jobs.Online() || (routes.loaded && !force) {
		return
	}
	routes.loading = true
	app.Go(e.shell, func() ([]routeNetwork, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var res struct {
			Networks  []routeNetwork `json:"networks"`
			CheckedAt string         `json:"checkedAt"`
			Error     string         `json:"error"`
		}
		err := e.app.Engine.Get(ctx, "/api/scan-networks", &res)
		routes.checkedAt, routes.err = res.CheckedAt, res.Error
		return res.Networks, err
	}, func(list []routeNetwork, err error) {
		routes.loading, routes.loaded = false, true
		if err != nil {
			routes.err = "The local routing table could not be read: " + err.Error()
		} else {
			routes.networks = nil
			for _, n := range list {
				if n.CIDR != "" {
					routes.networks = append(routes.networks, n)
				}
			}
		}
		if done != nil {
			done()
		}
	})
}

// networksSection is #availableNetworks.
func (c *diagConfig) networksSection() *diagSection {
	p := c.p
	body := ui.VBox(10)
	body.Align = ui.AlignStretch
	sig := ""
	rebuild := func() {
		e := p.e
		tab := e.app.State.String("configurationNetworkTab", "local")
		if tab != "routed" && tab != "selected" {
			tab = "local"
		}
		s := strings.Join([]string{tab, e.networkRange(), valueText(e.formValueID("discover", "ports")), valueText(e.formValueID("discover", "resolveHostnames")), valueText(e.formValueID("discover", "identify")), interfacesSig(e), routesSig(), boolStr(e.app.Jobs.Online())}, "\x00")
		if s == sig {
			return
		}
		sig = s
		body.Children = []ui.Widget{c.networkTabs(tab)}
		switch tab {
		case "local":
			body.Children = append(body.Children, c.localNetworks())
		case "routed":
			body.Children = append(body.Children, c.routedNetworks())
			e.loadRoutes(false, func() { sig = ""; p.refresh() })
		default:
			body.Children = append(body.Children, c.scopeReview())
		}
	}
	c.syncs = append(c.syncs, rebuild)
	rebuild()
	sec := newDiagSection(c, "discover.networks", "Add networks / review scopes", "network", body, func() string {
		e := p.e
		local := len(localIPv4Choices(e.app.System.Interfaces))
		routed := itoa(routeCount()) + " routed"
		if routes.loading {
			routed = "reading routes"
		}
		n := len(scopeTokens(e.networkRange()))
		return itoa(local) + " local | " + routed + " | " + itoa(n) + plural(n, " scope", " scopes")
	})
	return sec
}

func boolStr(b bool) string { return strconv.FormatBool(b) }

func interfacesSig(e *env) string {
	var parts []string
	for _, ch := range localIPv4Choices(e.app.System.Interfaces) {
		parts = append(parts, ch.Key)
	}
	return strings.Join(parts, ",")
}

func routesSig() string {
	return strconv.FormatBool(routes.loading) + routes.err + routes.checkedAt + routes.query + itoa(routes.page) + itoa(len(routes.networks))
}

func routeCount() int { return len(routes.networks) }

func (c *diagConfig) networkTabs(active string) ui.Widget {
	e := c.p.e
	counts := map[string]string{
		"local":    itoa(len(localIPv4Choices(e.app.System.Interfaces))),
		"routed":   itoa(routeCount()),
		"selected": itoa(len(scopeTokens(e.networkRange()))),
	}
	if routes.loading {
		counts["routed"] = "..."
	}
	row := ui.HBox(4)
	for _, t := range [][2]string{{"local", "Local"}, {"routed", "Routed"}, {"selected", "Scopes"}} {
		t := t
		b := newXbtn(t[1]+"  "+counts[t[0]], "", "tab", 10, 9, 27, func() {
			e.app.State.Set("configurationNetworkTab", t[0])
			c.p.refresh()
		})
		b.R = 6
		if t[0] == active {
			b.Selected = true
		}
		b.Grow = 1
		row.Children = append(row.Children, b)
	}
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(3, 3), Background: x.Theme.Input, Border: x.Theme.Border, BorderW: 1, Radius: 8}
	}
	return row
}

// scopeCard is .local-network-card / .route-scope-card.
func scopeCard(icon, title, sub, small string, added bool, onClick func()) ui.Widget {
	mark := iconWidget(icon, 16, ui.ToneAccent)
	tile := &ui.Box{Node: ui.Node{Children: []ui.Widget{mark}}, Axis: ui.AxisColumn, Align: ui.AlignCenter, Justify: ui.AlignCenter}
	tile.MinW = 30
	tile.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.AccentBg, Radius: 7, Padding: ui.Sym(7, 7)}
	}
	t := &ui.Label{Text: title, Size: 11, Weight: ui.WeightBold, Mono: true, Tone: ui.ToneText}
	s := &ui.Label{Text: sub, Size: 10, Tone: ui.ToneMuted, Wrap: true}
	sm := &ui.Label{Text: small, Size: 9, Tone: ui.ToneFaint, Wrap: true}
	text := ui.VBox(2, t, s, sm)
	text.Align, text.Grow, text.Shrink = ui.AlignStretch, 1, true
	act := "plus"
	word := "Add"
	if added {
		act, word = "check", "Added"
	}
	action := ui.HBox(4, iconWidget(act, 12, ui.ToneAccent), &ui.Label{Text: word, Size: 10, Weight: ui.WeightSemibold, Tone: ui.ToneAccent})
	action.Align = ui.AlignCenter
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{tile, text, action}}, Axis: ui.AxisRow, Gap: 10, Align: ui.AlignCenter}
	b.Cursor = ui.CursorHand
	b.OnClick = onClick
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		bg, bd := x.Theme.Panel2, x.Theme.Border
		if added {
			bg, bd = ui.Mix(x.Theme.Accent, 0.10, x.Theme.Panel), x.Theme.Accent
		} else if x.Hovered(b) {
			bg = x.Theme.Hover
		}
		return ui.Style{Padding: ui.Sym(9, 10), Background: bg, Border: bd, BorderW: 1, Radius: 8}
	}
	return b
}

func (c *diagConfig) localNetworks() ui.Widget {
	e := c.p.e
	choices := localIPv4Choices(e.app.System.Interfaces)
	selected := selectedScopes(e.networkRange())
	n := 0
	for _, ch := range choices {
		if selected[ch.Network] {
			n++
		}
	}
	refresh := newXbtn("Refresh", "refresh", "ghost", 10, 7, 27, nil)
	refresh.OnClick = func() {
		refresh.Disabled = true
		e.app.RefreshSystem(func(error) { refresh.Disabled = false })
	}
	refresh.Gap = 5
	refresh.Disabled = !e.app.Jobs.Online()
	head := ui.VBox(2, ui.Text("Local networks", 11, ui.WeightBold, ui.ToneText), ui.Text(itoa(n)+" of "+itoa(len(choices))+" selected", 10, ui.WeightNormal, ui.ToneMuted))
	head.Grow = 1
	out := ui.VBox(8, &ui.Box{Node: ui.Node{Children: []ui.Widget{head, refresh}}, Axis: ui.AxisRow, Align: ui.AlignCenter})
	out.Align = ui.AlignStretch
	if len(choices) == 0 {
		out.Children = append(out.Children, helpLine("No active IPv4 networks were reported. Enter a scope below or refresh the adapters."))
	}
	for _, ch := range choices {
		ch := ch
		label := nameDescLabel(ch.Name, ch.Description, "")
		icon := "network"
		if reWifiLabel.MatchString(label) {
			icon = "wifi"
		}
		small := "Local IP " + ch.Address + " · " + num(ch.Hosts, 0) + " hosts"
		if ch.Gateway {
			small += " · Gateway"
		}
		out.Children = append(out.Children, scopeCard(icon, ch.Network, label, small, selected[ch.Network], func() {
			e.app.State.Set("networkAdapter", ch.Key)
			e.toggleScope(ch.Network)
		}))
	}
	out.Children = append(out.Children, helpLine("Click to add or remove a target network. Use Source interface below to choose where probes are sent from."))
	return out
}

var reWifiLabel = regexp.MustCompile(`(?i)wi-?fi|wireless|802\.11`)

func selectedScopes(value string) map[string]bool {
	out := map[string]bool{}
	for _, s := range scopeEntries(value) {
		if !s.Invalid {
			out[s.Canonical] = true
		}
	}
	return out
}

func (c *diagConfig) routedNetworks() ui.Widget {
	e := c.p.e
	p := c.p
	filter := ui.NewTextField("Filter network, gateway or adapter", func(v string) {
		routes.query, routes.page = v, 0
		p.refresh()
	})
	filter.SetValue(routes.query)
	filter.FontSize, filter.Height, filter.Clear = 11, 29, true
	filter.Grow = 1
	refresh := newXbtn("Refresh", "refresh", "ghost", 10, 7, 29, func() { e.loadRoutes(true, func() { p.refresh() }) })
	refresh.Gap = 5
	refresh.Disabled = !e.app.Jobs.Online() || routes.loading
	out := ui.VBox(8, ui.HBox(6, filter, refresh))
	out.Align = ui.AlignStretch
	if routes.err != "" {
		out.Children = append(out.Children, &ui.Label{Text: routes.err, Size: 10, Tone: ui.ToneWarn, Wrap: true})
	}
	if routes.loading && !routes.loaded {
		out.Children = append(out.Children, helpLine("Reading local routes..."))
	} else {
		needle := strings.ToLower(strings.TrimSpace(routes.query))
		var items []routeNetwork
		for _, n := range routes.networks {
			hay := n.CIDR
			for _, pth := range n.Paths {
				hay += " " + routePathLabel(pth)
			}
			if needle == "" || strings.Contains(strings.ToLower(hay), needle) {
				items = append(items, n)
			}
		}
		const size = 6
		pages := (len(items) + size - 1) / size
		if routes.page > pages-1 {
			routes.page = pages - 1
		}
		if routes.page < 0 {
			routes.page = 0
		}
		start := routes.page * size
		end := start + size
		if end > len(items) {
			end = len(items)
		}
		selected := selectedScopes(e.networkRange())
		if start >= end {
			msg := "No additional routed IPv4 networks are available."
			if needle != "" {
				msg = "No routed networks match this filter."
			}
			out.Children = append(out.Children, helpLine(msg))
		}
		for _, n := range items[start:end] {
			n := n
			var paths []string
			for _, pth := range n.Paths {
				paths = append(paths, routePathLabel(pth))
			}
			small := num(n.HostCount, 0) + plural(int(n.HostCount), " host", " hosts")
			if len(paths) > 1 {
				small += " | " + itoa(len(paths)) + " route paths"
			}
			if n.HostCount > 1024 {
				small += " | Narrow this range before scanning"
			}
			sub := "Routing-table destination"
			if len(paths) > 0 {
				sub = paths[0]
			}
			out.Children = append(out.Children, scopeCard("route", n.CIDR, sub, small, selected[n.CIDR], func() { e.toggleScope(n.CIDR) }))
		}
		if len(items) > size {
			prev := newXbtn("Previous", "", "ghost", 10, 7, 27, func() { routes.page--; p.refresh() })
			next := newXbtn("Next", "", "ghost", 10, 7, 27, func() { routes.page++; p.refresh() })
			prev.Disabled, next.Disabled = routes.page == 0, end >= len(items)
			info := ui.Text(itoa(start+1)+"-"+itoa(end)+" of "+itoa(len(items)), 10, ui.WeightNormal, ui.ToneMuted)
			info.Grow = 1
			row := ui.HBox(6, info, prev, next)
			row.Align = ui.AlignCenter
			out.Children = append(out.Children, row)
		}
	}
	out.Children = append(out.Children, helpLine("Default and standard system routes are excluded. These cards add target scopes; Source interface chooses where probes are sent from."))
	if routes.checkedAt != "" {
		t, _ := parseTime(routes.checkedAt)
		out.Children = append(out.Children, ui.Text("Updated "+formatTime(t, false, true), 9, ui.WeightNormal, ui.ToneFaint))
	}
	return out
}

// scopeReview is scopeSummary(plan, tool): the scope chips, the plan and
// the formats.
func (c *diagConfig) scopeReview() ui.Widget {
	e := c.p.e
	plan := e.scanPlan()
	out := ui.VBox(10)
	out.Align = ui.AlignStretch
	var unique []scanScope
	seen := map[string]bool{}
	for _, s := range scopeEntries(e.networkRange()) {
		if !seen[s.Canonical] {
			seen[s.Canonical] = true
			unique = append(unique, s)
		}
	}
	if len(unique) > 0 {
		chips := &ui.Box{Axis: ui.AxisRow, Gap: 6, Wrap: true, Align: ui.AlignCenter}
		for i, s := range unique {
			if i == 100 {
				chips.Children = append(chips.Children, helpLine(itoa(len(unique)-100)+" additional scopes in the input."))
				break
			}
			s := s
			txt := &ui.Label{Text: s.Canonical, Size: 11, Mono: true, Tone: ui.ToneText}
			if s.Invalid {
				txt.Tone = ui.ToneBad
			}
			rm := newXbtn("", "close", "ghost", 10, 2, 18, func() { e.removeScope(s.Canonical) })
			rm.IconOnly, rm.IconSz, rm.MinW, rm.Muted = true, 10, 18, true
			rm.Label = "Remove scope " + s.Canonical
			chip := ui.HBox(4, txt, rm)
			chip.Align = ui.AlignCenter
			invalid := s.Invalid
			chip.StyleFn = func(x *ui.Ctx) ui.Style {
				bd := x.Theme.Border
				if invalid {
					bd = x.Theme.Bad
				}
				return ui.Style{Padding: ui.Insets{Top: 3, Right: 4, Bottom: 3, Left: 9}, Background: x.Theme.Panel2, Border: bd, BorderW: 1, Radius: 999}
			}
			chips.Children = append(chips.Children, chip)
		}
		out.Children = append(out.Children, chips)
	}
	if !plan.OK {
		kind := ""
		if strings.TrimSpace(e.networkRange()) != "" {
			kind = "warn"
		}
		out.Children = append(out.Children, notice(kind, "info", "", plan.Err))
	} else {
		var checks []string
		checks = append(checks, "1 ICMP")
		if len(plan.Ports) > 0 {
			checks = append(checks, itoa(len(plan.Ports))+plural(len(plan.Ports), " TCP port", " TCP ports"))
		}
		if plan.HostnameLookups > 0 {
			checks = append(checks, "1 hostname lookup")
		}
		if plan.IdentityLookups > 0 {
			checks = append(checks, "1 UPnP request")
		}
		counts := compactStats(
			[3]string{groupThousands(len(plan.Scopes)), plural(len(plan.Scopes), "scope", "scopes"), ""},
			[3]string{groupThousands(plan.Hosts), plural(plan.Hosts, "unique host", "unique hosts"), ""},
			[3]string{groupThousands(plan.Probes), plural(plan.Probes, "check", "checks"), ""})
		box := ui.VBox(6, counts, helpLine(strings.Join(checks, " + ")+" per host"))
		box.Align = ui.AlignStretch
		if plan.Connections > 0 {
			box.Children = append(box.Children, helpLine(groupThousands(plan.Connections)+" TCP connections"))
		}
		if plan.Overlaps > 0 {
			box.Children = append(box.Children, helpLine(groupThousands(plan.Overlaps)+" overlapping addresses counted once."))
		}
		out.Children = append(out.Children, box)
	}
	grid := kvGridOf([][2]string{
		{"Network", "192.168.1.0/24"}, {"Subnet mask", "192.168.1.10/255.255.255.0"},
		{"Individual host", "192.168.2.25"}, {"Address range", "192.168.1.1-254"},
		{"Cross-network range", "192.168.1.250-192.168.2.10"}, {"Wildcard network", "192.168.1.*"},
	})
	out.Children = append(out.Children, details("scan-scope-examples", "Scope formats and limits", false, grid,
		helpLine("Separate entries with new lines, commas, semicolons or spaces. Overlapping addresses are checked once. Network and wildcard scopes exclude ordinary network and broadcast addresses; /31 and /32 include all addresses. Explicit hosts and ranges retain their endpoints."),
		helpLine("Maximum 1,024 unique hosts and 16,384 TCP connections per run, with up to 64 TCP ports.")))
	return out
}

// ---- results (renderNetworkResults) ----

type discoverRow struct {
	o   *jobj
	key string
}

func (r *discoverRow) s(k string) string { return fieldStr(r.o, k) }
func (r *discoverRow) b(k string) bool   { v, _ := field(r.o, k).(bool); return v }
func (r *discoverRow) address() string   { return r.s("address") }
func (r *discoverRow) hostname() string  { return strings.TrimSpace(r.s("hostname")) }
func (r *discoverRow) mac() string       { return rowMAC(r.s("mac")) }
func (r *discoverRow) completed() bool   { return field(r.o, "completed") == true }

// status is row.status, compared exactly as the page does.
func (r *discoverRow) status() string {
	return r.s("status")
}

func (r *discoverRow) openPorts() []int {
	var out []int
	if a, ok := field(r.o, "openPorts").([]jv); ok {
		for _, v := range a {
			if n, ok := numberOf(v); ok {
				out = append(out, int(n))
			}
		}
	}
	return out
}

func (r *discoverRow) vendor() string {
	if m := strings.TrimSpace(r.s("manufacturer")); m != "" {
		return m
	}
	return macVendorLabel(r.mac(), r.s("macKind"), r.s("vendor"))
}

func (r *discoverRow) vendorSource() string {
	switch {
	case strings.TrimSpace(r.s("manufacturer")) != "":
		return "Reported by device"
	case r.vendor() == "Locally administered":
		return "No global MAC assignment"
	case r.s("vendor") != "":
		return orText(r.s("vendorSource"), "MAC assignment")
	}
	return ""
}

func (r *discoverRow) model() string {
	if m := r.s("model"); m != "" {
		return m
	}
	var parts []string
	for _, k := range []string{"modelName", "modelNumber"} {
		if v := r.s(k); v != "" {
			parts = append(parts, v)
		}
	}
	return orText(strings.Join(parts, " · "), "Not reported")
}

// responsePill is networkColumnCell('response').
func (r *discoverRow) responsePill() (string, string) {
	if r.b("enriching") {
		if r.b("responded") {
			return "ok", "Responded · Details pending"
		}
		return "info", "Checking details"
	}
	switch {
	case r.status() == "cancelled":
		return "cancelled", "Partial / cancelled"
	case r.b("responded"):
		return "ok", "Responded"
	case r.status() == "error":
		return "failed", "Probe error"
	}
	return "timeout", "No response"
}

// deviceIcon is NetworkToolkitWorkspace.deviceIcon.
func (r *discoverRow) deviceIcon() (string, string, bool) {
	ports := map[int]bool{}
	for _, p := range r.openPorts() {
		ports[p] = true
	}
	any := func(list ...int) bool {
		for _, p := range list {
			if ports[p] {
				return true
			}
		}
		return false
	}
	switch {
	case any(515, 631, 9100):
		return printerIcon, "Printing-related TCP port is open. Device type is not verified.", false
	case any(3389, 5900):
		return "monitor", "Remote desktop TCP port is open. Device type is not verified.", false
	case any(22, 23, 830):
		return "terminal", "Remote administration TCP port is open. Service identity is not verified.", false
	case any(139, 445, 548, 2049):
		return "harddrive", "File service TCP port is open. Device type is not verified.", false
	case any(80, 443, 8000, 8080, 8443):
		return "globe", "Web-related TCP port is open. Service identity is not verified.", false
	case field(r.o, "responded") == false:
		if r.status() == "error" {
			return "server", "Probe error recorded", true
		}
		return "server", "No response evidence recorded", true
	}
	return "server", "Discovered address", false
}

const printerIcon = "M6 9V3h12v6 M6 17H3V9h18v8h-3 M6 14h12v7H6z M17 12h1"

func (r *discoverRow) entry(sourceTool string) entry {
	en := targetEntry(r.address(), sourceTool)
	en.MAC = r.mac()
	en.OpenPorts = r.openPorts()
	en.rec, en.probes = r.o, r
	return en
}

type discoverSnap struct {
	rows                                             []*discoverRow
	allHosts, legacy                                 bool
	total, started, completed, responded, notStarted *float64
	requested, done                                  *float64
}

func numPtr(v jv) *float64 {
	if n, ok := numberOf(v); ok {
		return &n
	}
	return nil
}

func firstNum(vals ...jv) *float64 {
	for _, v := range vals {
		if p := numPtr(v); p != nil {
			return p
		}
	}
	return nil
}

// discoverSnapshot is networkSnapshot(j) for discovery.
func discoverSnapshot(jd *jobData) discoverSnap {
	d := jd.d
	progress := jv(nil)
	if ps := jd.values("progress"); len(ps) > 0 {
		progress = ps[len(ps)-1]
	}
	j := jd.j
	allHosts := fieldStr(d, "scope") == "subnet" || fieldStr(progress, "scope") == "subnet"
	_, hostsArr := field(d, "hosts").([]jv)
	waiting := !allHosts && j.Running() && !hostsArr && len(jd.values("host")) == 0
	legacy := !allHosts && !waiting
	var raw []jv
	if hostsArr {
		raw = field(d, "hosts").([]jv)
	} else {
		raw = jd.values("host")
	}
	byAddr := map[string]int{}
	var rows []*discoverRow
	for _, v := range raw {
		o, ok := v.(*jobj)
		if !ok || fieldStr(o, "address") == "" {
			continue
		}
		if legacy {
			c := o.without()
			if _, ok := c.get("responded"); !ok {
				c.set("responded", true)
			}
			if _, ok := c.get("completed"); !ok {
				c.set("completed", true)
			}
			if fieldStr(c, "status") == "" {
				c.set("status", "responded")
			}
			o = c
		}
		addr := fieldStr(o, "address")
		if i, ok := byAddr[addr]; ok {
			rows[i].o = o
			continue
		}
		byAddr[addr] = len(rows)
		rows = append(rows, &discoverRow{o: o, key: j.ID + "|" + addr})
	}
	sort.SliceStable(rows, func(a, b int) bool {
		x, ex := ipToNum(rows[a].address())
		y, ey := ipToNum(rows[b].address())
		if ex == nil && ey == nil {
			return x < y
		}
		return rows[a].address() < rows[b].address()
	})
	s := discoverSnap{rows: rows, allHosts: allHosts, legacy: legacy}
	s.total = firstNum(field(d, "total"), field(progress, "total"))
	s.notStarted = firstNum(field(d, "notStarted"), field(progress, "notStarted"))
	s.requested = firstNum(field(d, "requestedProbes"), field(progress, "requestedProbes"))
	s.done = firstNum(field(d, "completedProbes"), field(progress, "completedProbes"))
	count := func(f func(*discoverRow) bool) *float64 {
		n := 0.0
		for _, r := range rows {
			if f(r) {
				n++
			}
		}
		return &n
	}
	s.started = firstNum(field(d, "started"), field(progress, "started"))
	if s.started == nil {
		n := float64(len(rows))
		s.started = &n
	}
	s.completed = firstNum(field(d, "completed"), field(progress, "completed"))
	if s.completed == nil {
		s.completed = count(func(r *discoverRow) bool { return r.completed() })
	}
	s.responded = firstNum(field(d, "responded"), field(progress, "responded"))
	if s.responded == nil {
		s.responded = count(func(r *discoverRow) bool { return r.b("responded") })
	}
	return s
}

// discoverFilter reads listPreference('network:discover') with its
// discovery default (Responded only).
func (e *env) discoverFilter() listPref {
	var all map[string]map[string]any
	e.app.State.Get("listPreferences", &all)
	p := e.listPref("network:discover", "address", false)
	if _, ok := all["network:discover"]; !ok {
		p.RespondedOnly = true
	}
	if len(p.Query) > 32768 {
		p.Query = p.Query[:32768]
	}
	return p
}

// discoverSelected is selectedByRun: the chosen row per run.
var discoverSelected = map[string]string{}

// renderDiscover is renderNetworkResults for a discovery run, with the
// device details pane (discovery-workspace.js).
func (e *env) renderDiscover(jd *jobData) []ui.Widget {
	j := jd.j
	s := discoverSnapshot(jd)
	if len(s.rows) == 0 && jd.d == nil && j.Running() && len(jd.values("progress")) == 0 {
		return []ui.Widget{ui.HBox(8, iconWidget("refresh", 14, ui.ToneMuted), ui.Text("Collecting diagnostic results...", 13, ui.WeightNormal, ui.ToneMuted))}
	}
	w := &discoverWorkspace{e: e, jd: jd, snap: s, run: j.ID + "|" + j.Started}
	w.build()
	out := []ui.Widget{w}
	if n := fieldStr(jd.d, "note"); n != "" {
		out = append(out, vgap(8), helpLine(n))
	}
	return out
}

type discoverWorkspace struct {
	ui.Node
	e      *env
	jd     *jobData
	snap   discoverSnap
	run    string
	head   ui.Widget
	list   *DataList
	listUI *ui.Box
	pane   *discoverPane
	div    *paneDivider
	bottom bool
}

func (w *discoverWorkspace) build() {
	e, j, s := w.e, w.jd.j, w.snap
	f := e.discoverFilter()
	noResp, errs, partial := 0, 0, 0
	for _, r := range s.rows {
		switch r.status() {
		case "no_response":
			noResp++
		case "error":
			errs++
		case "cancelled":
			partial++
		}
	}
	setStatus := func(key string) {
		p := e.discoverFilter()
		if p.Status == key {
			p.Status = "all"
		} else {
			p.Status = key
		}
		e.saveListPref("network:discover", p)
		w.refresh()
	}
	counts := ui.HBox(14)
	counts.Align, counts.Wrap = ui.AlignCenter, true
	add := func(key, value, name string, tone ui.Tone) {
		counts.Children = append(counts.Children, newCountButton(value, name, tone, func() bool { return e.discoverFilter().Status == key }, func() { setStatus(key) }))
	}
	finished := num(*s.completed, 0)
	if s.total != nil {
		finished += " / " + num(*s.total, 0)
	}
	add("responded", num(*s.responded, 0), "responded", ui.ToneGood)
	add("finished", finished, "hosts finished", ui.ToneAccent)
	if !s.legacy {
		add("no_response", itoa(noResp), "no response", ui.ToneBad)
	}
	if errs > 0 {
		add("error", itoa(errs), "probe errors", ui.ToneBad)
	}
	if partial > 0 {
		add("cancelled", itoa(partial), "partial / cancelled", ui.ToneWarn)
	}
	if s.notStarted != nil && *s.notStarted > 0 {
		counts.Children = append(counts.Children, newCountButton(num(*s.notStarted, 0), "not started", ui.ToneText, nil, nil))
	}
	head := ui.VBox(10, counts, &discoverProgress{j: j, s: s})
	head.Align = ui.AlignStretch
	head.Style.Padding = ui.Insets{Bottom: 12}
	w.head = head

	cols := []ListCol{
		{ID: "address", Name: "IP address", Type: "ip", Mono: true, NoWrap: true, Value: func(r any) any { return r.(*discoverRow).address() },
			Icon: func(r any) (string, bool) { n, _, m := r.(*discoverRow).deviceIcon(); return n, m }},
		{ID: "hostname", Name: "Hostname", MinW: 110, Value: func(r any) any { return r.(*discoverRow).hostname() },
			Text: func(r any) string { return orText(r.(*discoverRow).hostname(), "Not resolved") }},
		{ID: "response", Name: "Response", Value: func(r any) any { _, t := r.(*discoverRow).responsePill(); return t },
			Pill: func(r any) (string, string) { return r.(*discoverRow).responsePill() }},
		{ID: "mac", Name: "MAC address", Mono: true, NoWrap: true, Value: func(r any) any { return r.(*discoverRow).mac() },
			Text: func(r any) string { return orText(r.(*discoverRow).mac(), "Not available") }},
		{ID: "vendor", Name: "Vendor", MinW: 110, Value: func(r any) any { return r.(*discoverRow).vendor() }},
		{ID: "model", Name: "Model", MinW: 110, Value: func(r any) any { return r.(*discoverRow).model() }},
		{ID: "ports", Name: "Open TCP ports", Type: "port", Value: func(r any) any {
			var parts []string
			for _, p := range r.(*discoverRow).openPorts() {
				parts = append(parts, itoa(p))
			}
			return strings.Join(parts, ", ")
		}, Text: func(r any) string {
			var parts []string
			for _, p := range r.(*discoverRow).openPorts() {
				parts = append(parts, itoa(p))
			}
			return orText(strings.Join(parts, ", "), "None")
		}},
		{ID: "latency", Name: "Latency", Type: "number", Value: func(r any) any {
			if n, ok := numberOf(field(r.(*discoverRow).o, "latencyMs")); ok {
				return n
			}
			return nil
		}, Text: func(r any) string {
			if n, ok := numberOf(field(r.(*discoverRow).o, "latencyMs")); ok {
				return fmtNum(n) + " ms"
			}
			return "Not measured"
		}},
		{ID: "time", Name: "Recorded (" + timeZoneLabel() + ")", Type: "date", Mono: true, Value: func(r any) any { return recordedTime(r.(*discoverRow).o) },
			Text: func(r any) string { return timeCell(recordedTime(r.(*discoverRow).o), true) }},
	}
	visible := e.discoverColumns()
	var shown []ListCol
	for _, c := range cols {
		if c.ID == "address" || c.ID == "time" || visible[c.ID] {
			shown = append(shown, c)
		}
	}
	shown = append(shown, ListCol{ID: "tools", Name: "Tools", NoSort: true, Button: func(r any) (string, func()) {
		row := r.(*discoverRow)
		return "Tools", func() {
			if lastCtx != nil {
				e.entryDetails(row.entry(j.Tool))
			}
		}
	}})
	all := make([]any, len(s.rows))
	for i, r := range s.rows {
		all[i] = r
	}
	empty := "No addresses match these filters."
	if len(s.rows) == 0 {
		switch {
		case j.Running():
			empty = "Waiting for host results. Addresses will appear as their probes finish."
		case s.legacy:
			empty = "No responding devices were recorded in this older report."
		default:
			empty = "No host results were recorded. Addresses that never started are not listed."
		}
	} else if f.RespondedOnly && s.allHosts {
		any := false
		for _, r := range s.rows {
			if r.b("responded") {
				any = true
			}
		}
		if !any {
			empty = "No responding devices were recorded. " + groupThousands(len(s.rows)) + " tested address" + plural(len(s.rows), " is", "es are") + " available in All tested addresses."
		}
	}
	cfg := &ListConfig{ID: "network:" + w.run, View: "network:discover", Name: "addresses", Columns: shown, NoTools: true, MaxCellW: 260,
		Rows: func() []any { return all }, DefaultSort: "address", Empty: empty,
		Filter: func(r any, _ listPref) bool { return discoverMatch(r.(*discoverRow), e.discoverFilter()) },
		OnRow: func(r any) {
			discoverSelected[w.run] = r.(*discoverRow).key
			w.refresh()
		},
		Selected: func(r any) bool { return discoverSelected[w.run] == r.(*discoverRow).key },
		Entry:    func(r any) (entry, bool) { return r.(*discoverRow).entry(j.Tool), true },
	}
	cfg.Filtered = empty
	w.list = e.dataList(cfg)
	w.listUI = ui.VBox(0, w.toolbar(f), w.list)
	w.listUI.Align = ui.AlignStretch
	w.pane = newDiscoverPane(w)
	w.div = &paneDivider{drag: func(dx float64) {
		d := e.discoveryDetails()
		d.Width = clampF(d.Width-dx, 260, 700)
		e.app.State.Set("discoveryDetails", d)
		if lastCtx != nil {
			lastCtx.Invalidate()
		}
	}}
	w.Children = []ui.Widget{w.head, w.listUI, w.div, w.pane}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fmtNum(n float64) string {
	if n == float64(int64(n)) {
		return num(n, 0)
	}
	if n >= 100 {
		return num(n, 0)
	}
	return num(n, 1)
}

// refresh draws the list and the pane again after a filter or selection.
func (w *discoverWorkspace) refresh() {
	w.build()
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// discoverMatch is filteredNetworkRows' row test.
func discoverMatch(r *discoverRow, f listPref) bool {
	responded := r.b("responded")
	if f.RespondedOnly && !responded {
		return false
	}
	switch f.Status {
	case "responded":
		if !responded {
			return false
		}
	case "finished":
		if !r.completed() {
			return false
		}
	case "no_response", "error", "cancelled":
		if r.status() != f.Status {
			return false
		}
	case "open":
		if len(r.openPorts()) == 0 {
			return false
		}
	case "vendor":
		if r.s("manufacturer") == "" && contains([]string{"Unknown", "Not available", "Locally administered", "Group address"}, macVendorLabel(r.mac(), r.s("macKind"), r.s("vendor"))) {
			return false
		}
	case "model":
		if r.model() == "Not reported" {
			return false
		}
	}
	q := compileDiscoveryFilter(f.Query)
	if q.count == 0 {
		return true
	}
	fields := []string{r.address(), r.hostname()}
	if a, ok := field(r.o, "hostnames").([]jv); ok {
		for _, v := range a {
			fields = append(fields, jvString(v))
		}
	}
	fields = append(fields, r.s("friendlyName"), r.mac(), r.s("manufacturer"), r.s("vendor"), r.model(), r.s("state"), r.s("interface"), r.s("interfaceName"), r.s("interfaceDescription"), jvString(field(r.o, "interfaceIndex")), r.s("status"), r.s("icmpError"))
	for _, p := range r.openPorts() {
		fields = append(fields, itoa(p))
	}
	if a, ok := field(r.o, "evidence").([]jv); ok {
		for _, v := range a {
			fields = append(fields, jvString(v))
		}
	}
	if t := recordedTime(r.o); t != "" {
		fields = append(fields, timeCell(t, true))
	}
	if a, ok := field(r.o, "ports").([]jv); ok {
		for _, p := range a {
			var parts []string
			for _, k := range []string{"port", "service", "state", "error"} {
				if v := jvString(field(p, k)); v != "" {
					parts = append(parts, v)
				}
			}
			fields = append(fields, strings.Join(parts, " "))
		}
	}
	return q.matches(fields)
}

// discoveryFilter is NetworkToolkitDiscoveryFilter.compile.
type discoveryFilter struct {
	count     int
	text      []string
	addresses map[string]bool
	macs      map[string]bool
}

var (
	reFilterSpace = regexp.MustCompile(`\s+`)
	reFilterMAC   = regexp.MustCompile(`^(?:[\da-f]{12}|(?:[\da-f]{2}:){5}[\da-f]{2}|(?:[\da-f]{2}-){5}[\da-f]{2}|(?:[\da-f]{4}\.){2}[\da-f]{4})$`)
	reFilterV4    = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}$`)
	reFilterSplit = regexp.MustCompile(`[\s,;()\[\]<>"'=]+`)
)

func filterTerms(v string) []string {
	var out []string
	seen := map[string]bool{}
	var item strings.Builder
	quoted := false
	add := func() {
		s := strings.ToLower(reFilterSpace.ReplaceAllString(strings.TrimSpace(item.String()), " "))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
		item.Reset()
	}
	for _, ch := range v {
		if ch == '"' {
			quoted = !quoted
			continue
		}
		if !quoted && (unicode.IsSpace(ch) || ch == ',' || ch == ';') {
			add()
		} else {
			item.WriteRune(ch)
		}
	}
	add()
	return out
}

func filterMAC(v string) string {
	t := strings.ToLower(strings.TrimSpace(v))
	if !reFilterMAC.MatchString(t) {
		return ""
	}
	return strings.NewReplacer(":", "", ".", "", "-", "").Replace(t)
}

// filterIP normalises an IPv4 address (IPv6 compares as text here).
func filterIP(v string) string {
	t := strings.ToLower(strings.TrimSpace(v))
	if !reFilterV4.MatchString(t) {
		return ""
	}
	var parts []string
	for _, p := range strings.Split(t, ".") {
		n, _ := strconv.Atoi(p)
		if n > 255 {
			return ""
		}
		parts = append(parts, itoa(n))
	}
	return "4:" + strings.Join(parts, ".")
}

func compileDiscoveryFilter(v string) discoveryFilter {
	terms := filterTerms(v)
	f := discoveryFilter{count: len(terms), addresses: map[string]bool{}, macs: map[string]bool{}}
	for _, t := range terms {
		if m := filterMAC(t); m != "" {
			f.macs[m] = true
		} else if a := filterIP(t); a != "" {
			f.addresses[a] = true
		} else {
			f.text = append(f.text, t)
		}
	}
	return f
}

func (f discoveryFilter) matches(fields []string) bool {
	if f.count == 0 {
		return true
	}
	var vals []string
	for _, v := range fields {
		if v != "" {
			vals = append(vals, v)
		}
	}
	hay := strings.ToLower(reFilterSpace.ReplaceAllString(strings.Join(vals, " "), " "))
	for _, t := range f.text {
		if strings.Contains(hay, t) {
			return true
		}
	}
	if len(f.addresses) == 0 && len(f.macs) == 0 {
		return false
	}
	for _, v := range vals {
		for _, c := range append([]string{v}, reFilterSplit.Split(v, -1)...) {
			if len(f.macs) > 0 && f.macs[filterMAC(c)] {
				return true
			}
			if len(f.addresses) > 0 && f.addresses[filterIP(c)] {
				return true
			}
		}
	}
	return false
}

// discoverColumns is visibleNetworkColumns: state.tableColumns.scan, every
// column but Model by default.
func (e *env) discoverColumns() map[string]bool {
	var cols map[string]any
	e.app.State.Get("tableColumns", &cols)
	out := map[string]bool{}
	if a, ok := cols["scan"].([]any); ok {
		for _, v := range a {
			if s, ok := v.(string); ok {
				out[s] = true
			}
		}
		return out
	}
	for _, id := range []string{"hostname", "response", "mac", "vendor", "ports", "latency"} {
		out[id] = true
	}
	return out
}

// networkColumnsDialog is networkColumnsDialog: Visible columns for
// network scan results. Each change is saved at once; Done only closes.
func (e *env) networkColumnsDialog(changed func()) {
	if lastCtx == nil {
		return
	}
	defs := [][3]string{{"address", "IP address", "Always shown to identify the device."}, {"hostname", "Hostname", ""}, {"response", "Response", ""},
		{"mac", "MAC address", ""}, {"vendor", "Vendor", ""}, {"model", "Model", "Shown only when the device reports it."},
		{"ports", "Open TCP ports", ""}, {"latency", "Latency", ""}, {"time", "Recorded (local)", "Always shown to identify when this observation was recorded."}}
	cur := e.discoverColumns()
	grid := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 12, RowGap: 20, Start: true}
	for _, d := range defs {
		d := d
		fixed := d[0] == "address" || d[0] == "time"
		cb := ui.NewCheckbox(d[1], fixed || cur[d[0]], func(on bool) {
			e.setDiscoverColumn(d[0], on)
			if changed != nil {
				changed()
			}
		})
		cb.Disabled = fixed
		cell := ui.VBox(3, cb)
		if d[2] != "" {
			n := &ui.Label{Text: d[2], Size: 10, Tone: ui.ToneMuted, Wrap: true}
			pad := ui.VBox(0, n)
			pad.Style.Padding = ui.Insets{Left: 25}
			cell.Children = append(cell.Children, pad)
		}
		cell.Align = ui.AlignStretch
		grid.Children = append(grid.Children, cell)
	}
	body := stack(14, &ui.Label{Text: "Choose the columns shown in network scan results. These choices are saved. All recorded fields remain available in device details and exports.", Size: 12, Tone: ui.ToneMuted, Wrap: true}, grid)
	var dlg *ui.Dialog
	reset := ui.NewButton("Restore defaults", "", ui.BtnGhost, func() {
		var cols map[string]any
		e.app.State.Get("tableColumns", &cols)
		if cols != nil {
			delete(cols, "scan")
			e.app.State.Set("tableColumns", cols)
		}
		if changed != nil {
			changed()
		}
		dlg.Close()
	})
	done := ui.NewButton("Done", "", ui.BtnPrimary, func() { dlg.Close() })
	dlg = ui.NewDialog("Visible columns", body, reset, done)
	dlg.Show(lastCtx)
}

func (e *env) setDiscoverColumn(id string, on bool) {
	var cols map[string]any
	e.app.State.Get("tableColumns", &cols)
	if cols == nil {
		cols = map[string]any{}
	}
	cur := e.discoverColumns()
	cur[id] = on
	var list []string
	for _, c := range []string{"address", "hostname", "response", "mac", "vendor", "model", "ports", "latency", "time"} {
		if cur[c] {
			list = append(list, c)
		}
	}
	cols["scan"] = list
	e.app.State.Set("tableColumns", cols)
}

// toolbar is .network-list-toolbar.
func (w *discoverWorkspace) toolbar(f listPref) ui.Widget {
	e := w.e
	q := ui.NewTextField("IPs, MACs, names… separate with spaces or commas", func(v string) {
		if len(v) > 32768 {
			v = v[:32768]
		}
		p := e.discoverFilter()
		p.Query = v
		e.saveListPref("network:discover", p)
		w.list.page = 0
		w.list.Refresh()
		w.pane.update()
	})
	q.SetValue(f.Query)
	q.FontSize, q.Height, q.Clear = 11, 31, true
	q.Label = "Filter addresses"
	qcol := ui.VBox(4, fieldLabel("Filter addresses", 10), q)
	qcol.Align, qcol.Grow = ui.AlignStretch, 1
	opts := []ui.Option{{Value: "all", Text: "All outcomes"}, {Value: "responded", Text: "Responded"}, {Value: "finished", Text: "Finished hosts"}}
	if !w.snap.legacy {
		opts = append(opts, ui.Option{Value: "no_response", Text: "No response"}, ui.Option{Value: "error", Text: "Probe error"}, ui.Option{Value: "cancelled", Text: "Partial / cancelled"})
	}
	opts = append(opts, ui.Option{Value: "open", Text: "Open TCP ports"}, ui.Option{Value: "vendor", Text: "Known vendor / maker"}, ui.Option{Value: "model", Text: "Reported model"})
	status := f.Status
	known := false
	for _, o := range opts {
		if o.Value == status {
			known = true
		}
	}
	if !known {
		status = "all"
	}
	sel := ui.NewSelect(opts, status, func(v string) {
		p := e.discoverFilter()
		p.Status = v
		e.saveListPref("network:discover", p)
		w.refresh()
	})
	sel.Small = true
	scol := ui.VBox(4, fieldLabel("Outcome", 10), sel)
	scol.Align, scol.FixedW = ui.AlignStretch, 180
	filters := ui.HBox(8, qcol, scol)
	filters.Align = ui.AlignEnd

	view := func(only bool) func() {
		return func() {
			p := e.discoverFilter()
			p.RespondedOnly = only
			e.saveListPref("network:discover", p)
			w.refresh()
		}
	}
	a := newXbtn("Responded only", "", "tab", 10, 9, 27, view(true))
	b := newXbtn("All tested addresses", "", "tab", 10, 9, 27, view(false))
	a.R, b.R = 5, 5
	a.Selected, b.Selected = f.RespondedOnly, !f.RespondedOnly
	seg := ui.HBox(3, a, b)
	seg.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(3, 3), Background: x.Theme.Input, Border: x.Theme.Border, BorderW: 1, Radius: 7}
	}
	colBtn := newXbtn("Columns", "grid", "ghost", 10, 9, 33, func() {
		if lastCtx == nil {
			return
		}
		e.networkColumnsDialog(w.refresh)
	})
	colBtn.Gap = 6
	reset := newXbtn("Reset filters", "", "ghost", 10, 9, 33, func() {
		e.saveListPref("network:discover", listPref{Sort: "address", Direction: "asc", Status: "all", RespondedOnly: true})
		w.refresh()
	})
	reset.Label = "Reset filters, sorting and address view"
	tools := ui.HBox(6, seg, colBtn, reset)
	tools.Align, tools.Wrap = ui.AlignCenter, true
	bar := ui.VBox(10, filters, tools)
	bar.Align = ui.AlignStretch
	bar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 12, Bottom: 10}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	return bar
}

func (e *env) discoveryDetails() discoveryDetailsPref {
	d := discoveryDetailsPref{Width: 330, Height: 260, Dock: "auto"}
	e.app.State.Get("discoveryDetails", &d)
	d.Width = clampF(orNum(d.Width, 330), 260, 700)
	if !contains([]string{"auto", "right", "left", "bottom"}, d.Dock) {
		d.Dock = "auto"
	}
	return d
}

func orNum(v, def float64) float64 {
	if v == 0 {
		return def
	}
	return v
}

type discoveryDetailsPref struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Hidden bool    `json:"hidden"`
	Dock   string  `json:"dock"`
}

func (w *discoverWorkspace) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	hs := w.head.Measure(x, ui.Size{W: a.W, H: a.H})
	listW, paneW := w.widths(a.W)
	ls := w.listUI.Measure(x, ui.Size{W: listW, H: a.H})
	ps := w.pane.Measure(x, ui.Size{W: paneW, H: a.H})
	h := ls.H
	if w.bottom {
		h += 6 + ps.H
	} else if ps.H > h {
		h = ps.H
	}
	return ui.Size{W: a.W, H: hs.H + h}
}

// widths is layoutDetails: the pane docks right (or left) beside the list
// while the list keeps 520 px, else below it.
func (w *discoverWorkspace) widths(total float64) (float64, float64) {
	d := w.e.discoveryDetails()
	if d.Hidden {
		w.bottom = false
		return total - 6 - 34, 34
	}
	pw := d.Width
	w.bottom = d.Dock == "bottom" || (d.Dock == "auto" && total-pw-6 < 520)
	if w.bottom {
		return total, total
	}
	if total-pw-6 < 260 {
		pw = total - 266
	}
	return total - pw - 6, pw
}

func (w *discoverWorkspace) Layout(x *ui.Ctx, r ui.Rect) {
	w.Bounds = r
	hs := w.head.Measure(x, ui.Size{W: r.W, H: r.H})
	w.head.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: hs.H})
	y := r.Y + hs.H
	listW, paneW := w.widths(r.W)
	ls := w.listUI.Measure(x, ui.Size{W: listW, H: r.H})
	if w.bottom {
		w.listUI.Layout(x, ui.Rect{X: r.X, Y: y, W: r.W, H: ls.H})
		w.div.Hidden = true
		ps := w.pane.Measure(x, ui.Size{W: r.W, H: r.H})
		w.pane.Layout(x, ui.Rect{X: r.X, Y: y + ls.H + 6, W: r.W, H: ps.H})
		return
	}
	w.div.Hidden = w.e.discoveryDetails().Hidden
	h := r.Bottom() - y
	left := w.e.discoveryDetails().Dock == "left"
	if left {
		w.pane.Layout(x, ui.Rect{X: r.X, Y: y, W: paneW, H: h})
		w.div.Layout(x, ui.Rect{X: r.X + paneW, Y: y, W: 6, H: h})
		w.listUI.Layout(x, ui.Rect{X: r.X + paneW + 6, Y: y, W: listW, H: ls.H})
		return
	}
	w.listUI.Layout(x, ui.Rect{X: r.X, Y: y, W: listW, H: ls.H})
	w.div.Layout(x, ui.Rect{X: r.X + listW, Y: y, W: 6, H: h})
	w.pane.Layout(x, ui.Rect{X: r.X + listW + 6, Y: y, W: paneW, H: h})
}

func (w *discoverWorkspace) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &w.Node) }
func (w *discoverWorkspace) Event(*ui.Ctx, *ui.Event) bool { return false }

// countButton is .network-summary-button: a bold coloured number and its
// name, pressed while its outcome filters the list.
type countButton struct {
	ui.Node
	value, name string
	tone        ui.Tone
	pressed     func() bool
	click       func()
}

func newCountButton(value, name string, tone ui.Tone, pressed func() bool, click func()) *countButton {
	b := &countButton{value: value, name: name, tone: tone, pressed: pressed, click: click}
	if click != nil {
		b.Focusable, b.Cursor = true, ui.CursorHand
		b.Label = "Show " + name + " within the current text filter"
	}
	return b
}

func (b *countButton) fonts(x *ui.Ctx) (ui.Font, ui.Font) {
	return x.Theme.SansFont(13, ui.WeightBold), x.Theme.SansFont(11, ui.WeightNormal)
}

func (b *countButton) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	vf, nf := b.fonts(x)
	return ui.Size{W: x.Measure(vf, b.value).W + 4 + x.Measure(nf, b.name).W + 8, H: 24}
}
func (b *countButton) Layout(_ *ui.Ctx, r ui.Rect) { b.Bounds = r }
func (b *countButton) Paint(x *ui.Ctx, c ui.Canvas) {
	vf, nf := b.fonts(x)
	r := b.Bounds
	if b.pressed != nil && b.pressed() {
		c.FillRoundRect(r, 6, ui.Mix(x.Theme.Accent, 0.12, x.Theme.Panel))
		c.StrokeRoundRect(r, 6, 1, ui.Mix(x.Theme.Accent, 0.45, x.Theme.Panel))
	} else if b.click != nil && x.Hovered(b) {
		c.FillRoundRect(r, 6, x.Theme.Hover)
	}
	tx := r.X + 4
	ui.TextCentered(c, vf, toneColor(x, b.tone), tx, r, b.value)
	tx += c.MeasureText(vf, b.value).W + 4
	ui.TextCentered(c, nf, x.Theme.Muted, tx, r, b.name)
}
func (b *countButton) Event(x *ui.Ctx, e *ui.Event) bool {
	if b.click == nil {
		return false
	}
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && b.Bounds.Contains(e.Pos) {
			b.click()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
			b.click()
			return true
		}
	}
	return false
}

// discoverProgress is networkProgressHTML.
type discoverProgress struct {
	ui.Node
	j *appstate.Job
	s discoverSnap
}

func (p *discoverProgress) values() (stage, right string, ratio float64, known bool) {
	s := p.s
	probes := s.requested != nil && *s.requested > 0
	total, finished, unit := s.total, s.completed, "hosts"
	if probes {
		total, finished, unit = s.requested, s.done, "checks"
	}
	known = total != nil && *total > 0
	count := 0.0
	if known {
		if finished != nil {
			count = clampF(*finished, 0, *total)
		}
		ratio = count / *total
	}
	switch {
	case p.j.Status == "cancelled":
		stage = "Stopped"
	case p.j.Status == "failed":
		stage = "Ended with an error"
	case p.j.Status == "completed":
		stage = "Complete"
	case !known:
		stage = "Preparing scan"
	case p.j.Running() && ratio == 1:
		stage = "Finishing scan"
	default:
		stage = "In progress"
	}
	if known {
		stage += " · " + num(count, 0) + " of " + num(*total, 0) + " " + unit + " finished"
		right = itoa(int(ratio*100)) + "%"
	} else if p.j.Running() {
		right = "Waiting"
	} else {
		right = "Not recorded"
	}
	return
}

func (p *discoverProgress) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{H: 15 + 5 + 6} }
func (p *discoverProgress) Layout(_ *ui.Ctx, r ui.Rect)      { p.Bounds = r }
func (p *discoverProgress) Paint(x *ui.Ctx, c ui.Canvas) {
	stage, right, ratio, known := p.values()
	r := p.Bounds
	lf := x.Theme.SansFont(9, ui.WeightNormal)
	rf := x.Theme.SansFont(9, ui.WeightBold)
	line := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 15}
	ui.TextCentered(c, lf, x.Theme.Muted, r.X, line, stage)
	ui.TextCentered(c, rf, x.Theme.Accent, r.Right()-c.MeasureText(rf, right).W, line, right)
	track := ui.Rect{X: r.X, Y: r.Bottom() - 6, W: r.W, H: 6}
	c.FillRoundRect(track, 3, x.Theme.Input)
	fill := x.Theme.Accent
	if p.j.Status == "cancelled" {
		fill = x.Theme.Warn
	}
	if !known && p.j.Running() {
		c.FillRoundRect(ui.Rect{X: track.X, Y: track.Y, W: track.W * 0.3, H: track.H}, 3, fill)
		return
	}
	if !known {
		// .network-progress-fill without a width fills the track.
		ratio = 1
	}
	if ratio > 0 {
		c.FillRoundRect(ui.Rect{X: track.X, Y: track.Y, W: track.W * ratio, H: track.H}, 3, fill)
	}
}
func (p *discoverProgress) Event(*ui.Ctx, *ui.Event) bool { return false }

// paneDivider is #deviceDetailsDivider: drag to resize the details pane.
type paneDivider struct {
	ui.Node
	drag  func(dx float64)
	start float64
	on    bool
}

func (d *paneDivider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 6} }
func (d *paneDivider) Layout(_ *ui.Ctx, r ui.Rect)      { d.Bounds = r; d.Cursor = ui.CursorResizeEW }
func (d *paneDivider) Paint(x *ui.Ctx, c ui.Canvas) {
	r := d.Bounds
	col := x.Theme.Line
	if d.on || x.Hovered(d) {
		col = x.Theme.Accent
	}
	c.FillRoundRect(ui.Rect{X: r.X + 2, Y: r.Y + r.H/2 - 16, W: 2, H: 32}, 1, col)
}
func (d *paneDivider) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		d.on, d.start = true, e.Pos.X
		x.Capture(d)
		return true
	case ui.MouseMove:
		if d.on {
			d.drag(e.Pos.X - d.start)
			d.start = e.Pos.X
		}
		return true
	case ui.MouseUp:
		d.on = false
		x.Capture(nil)
		return true
	}
	return false
}

// ---- the device details pane (detailPane, detailContent) ----

type discoverPane struct {
	ui.Box
	w       *discoverWorkspace
	content *ui.Box
	scroll  *ui.Scroll
}

func newDiscoverPane(w *discoverWorkspace) *discoverPane {
	e := w.e
	p := &discoverPane{w: w}
	p.Axis, p.Align = ui.AxisColumn, ui.AlignStretch
	d := e.discoveryDetails()
	hideIcon := arrowRight
	if d.Dock == "left" {
		hideIcon = arrowLeft
	}
	if d.Hidden {
		hideIcon = arrowLeft
		if d.Dock == "left" {
			hideIcon = arrowRight
		}
	}
	toggle := newXbtn("", hideIcon, "ghost", 11, 4, 26, func() {
		pr := e.discoveryDetails()
		pr.Hidden = !pr.Hidden
		e.app.State.Set("discoveryDetails", pr)
		w.refresh()
	})
	toggle.IconOnly, toggle.IconSz, toggle.Kind, toggle.Muted = true, 13, "tab", true
	toggle.Label = onOff(d.Hidden, "Show device details", "Hide device details")
	if d.Hidden {
		p.Children = []ui.Widget{toggle}
		p.Style.Padding = ui.Insets{Top: 8, Left: 4, Right: 4}
		p.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Insets{Top: 8, Left: 4, Right: 4}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, false, true)}
		}
		return p
	}
	title := ui.HBox(6, iconWidget("info", 14, ui.ToneAccent), ui.Text("Device details", 12, ui.WeightBold, ui.ToneText))
	title.Align, title.Grow = ui.AlignCenter, 1
	dock := ui.NewSelect([]ui.Option{{Value: "auto", Text: "Auto"}, {Value: "right", Text: "Right"}, {Value: "left", Text: "Left"}, {Value: "bottom", Text: "Bottom"}}, d.Dock, func(v string) {
		pr := e.discoveryDetails()
		pr.Dock = v
		e.app.State.Set("discoveryDetails", pr)
		w.refresh()
	})
	dock.Small, dock.MaxW, dock.Label = true, 76, "Details position"
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{toggle, title, dock}}, Axis: ui.AxisRow, Gap: 6, Align: ui.AlignCenter}
	head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(8, 12), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	p.content = ui.VBox(12)
	p.content.Align = ui.AlignStretch
	p.content.Style.Padding = ui.Sym(12, 13)
	p.scroll = ui.NewScroll(p.content)
	p.scroll.Grow = 1
	p.Children = []ui.Widget{head, p.scroll}
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		if w.bottom {
			return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 8}
		}
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, false, true)}
	}
	p.update()
	return p
}

func (p *discoverPane) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	if p.w.bottom {
		h := p.w.e.discoveryDetails().Height
		return ui.Size{W: a.W, H: clampF(orNum(h, 260), 80, 650)}
	}
	return ui.Size{W: a.W, H: 400}
}

// selected is selectedRow(job).
func (p *discoverPane) selected() *discoverRow {
	key := discoverSelected[p.w.run]
	for _, r := range p.w.snap.rows {
		if r.key == key {
			return r
		}
	}
	return nil
}

func (p *discoverPane) update() {
	if p.content == nil {
		return
	}
	p.content.Children = p.detail()
}

func detailButton(text, icon string, onClick func()) *xbtn {
	b := newXbtn(text, icon, "ghost", 10, 7, 27, onClick)
	b.Gap, b.IconSz = 5, 13
	return b
}

func paneSection(title string, content ...ui.Widget) ui.Widget {
	h := &ui.Label{Text: title, Size: 11, Weight: ui.WeightBold, Tone: ui.ToneText}
	b := ui.VBox(8, append([]ui.Widget{h}, content...)...)
	b.Align = ui.AlignStretch
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 12}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	return b
}

func (p *discoverPane) detail() []ui.Widget {
	w := p.w
	e, j := w.e, w.jd.j
	row := p.selected()
	if row == nil {
		box := ui.VBox(8, iconWidget("server", 22, ui.ToneFaint), ui.Text("Select a device", 12, ui.WeightBold, ui.ToneText),
			&ui.Label{Text: "Choose an address in the list to review its identity, response evidence and connection tools.", Size: 11, Tone: ui.ToneMuted, Wrap: true},
			&ui.Label{Text: "Use Enter on a focused row. Right-click a row for quick tools.", Size: 10, Tone: ui.ToneFaint, Wrap: true})
		box.Align = ui.AlignCenter
		box.Style.Padding = ui.Sym(30, 10)
		return []ui.Widget{box}
	}
	address := usableDeviceAddress(row.address())
	if address == "" {
		address = row.address()
	}
	host, mac := row.hostname(), row.mac()
	en := row.entry(j.Tool)
	iconName, iconTitle, muted := row.deviceIcon()
	ic := &ui.Box{Node: ui.Node{Children: []ui.Widget{iconWidget(iconName, 16, onOffTone(muted))}}, Axis: ui.AxisColumn, Align: ui.AlignCenter}
	ic.Label = iconTitle
	ic.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 6), Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 6}
	}
	names := ui.VBox(2, &ui.Label{Text: orText(host, address), Size: 13, Weight: ui.WeightBold, Tone: ui.ToneText, Wrap: true})
	if host != "" {
		names.Children = append(names.Children, &ui.Label{Text: address, Size: 11, Mono: true, Tone: ui.ToneMuted})
	}
	names.Grow, names.Shrink = 1, true
	st, tx := row.responsePill()
	heading := ui.HBox(10, ic, names, pill(st, tx))
	heading.Align = ui.AlignStart

	copyDetails := detailButton("Copy details", "copy", func() { e.copyText(deviceDetailsText(row, address)) })
	copyIP := detailButton("Copy IP", "", func() { e.copyText(address) })
	copyMAC := detailButton("Copy MAC", "", func() { e.copyText(mac) })
	copyMAC.Disabled = mac == ""
	copies := ui.HBox(6, copyDetails, copyIP, copyMAC)
	copies.Wrap = true

	items := [][2]string{{"IP address", address}, {"Hostname", orText(host, "Not resolved")}, {"MAC address", orText(mac, "Not available")},
		{"MAC vendor assignment", macVendorLabel(mac, row.s("macKind"), row.s("vendor"))}}
	if m := row.s("manufacturer"); m != "" {
		items = append(items, [2]string{"Reported manufacturer", m})
	}
	if row.s("model") != "" || row.s("modelName") != "" || row.s("modelNumber") != "" {
		items = append(items, [2]string{"Reported model", row.model()})
	}
	if row.s("interface") != "" || row.s("interfaceName") != "" || row.s("interfaceDescription") != "" || field(row.o, "interfaceIndex") != nil {
		items = append(items, [2]string{"Adapter", recordedInterfaceLabel(row.o)})
	}
	identity := e.deviceDataGrid(items, map[string]bool{"IP address": true, "MAC address": true}, false)

	online := e.app.Jobs.Online()
	connect := func(proto, icon, title string) *xbtn {
		ok, reason := en.applicable(proto)
		b := newXbtn(title, icon, "default", 10, 7, 27, func() {
			e.connectTerminal(en, proto)
		})
		b.Gap, b.IconSz = 5, 13
		b.Disabled = !ok || !online
		b.Label = orText(reason, "Review "+strings.ToUpper(proto[:1])+proto[1:]+" connection")
		if proto == "ssh" {
			b.Label = orText(reason, "Review SSH connection")
		}
		return b
	}
	all := detailButton("All tools", "settings", func() { e.entryDetails(en) })
	conn := ui.HBox(6, connect("ssh", "lock", "SSH"), connect("telnet", "terminal", "Telnet"), all)
	conn.Wrap = true
	var diags []ui.Widget
	for _, t := range [][2]string{{"ping", "Ping"}, {"trace", "Trace route"}, {"identify", "Read device details"}} {
		t := t
		ok, reason := en.applicable(t[0])
		b := detailButton(t[1], diagTools[t[0]].Icon, func() { e.followup(en, t[0]) })
		b.Disabled = !ok || !online
		b.Label = orText(reason, "Run "+strings.ToLower(t[1])+" for "+address)
		diags = append(diags, b)
	}
	diagRow := ui.HBox(6, diags...)
	diagRow.Wrap = true

	var evidence []string
	if a, ok := field(row.o, "evidence").([]jv); ok {
		for _, v := range a {
			evidence = append(evidence, jvString(v))
		}
	}
	evText := "No response evidence recorded. An unanswered probe does not prove that a device is offline."
	switch {
	case len(evidence) > 0:
		evText = strings.Join(evidence, ", ")
	case row.b("responded"):
		evText = "Response recorded. Individual evidence is not available."
	}
	ev := []ui.Widget{helpLine(evText)}
	stats := field(row.o, "statistics")
	samples, _ := field(row.o, "samples").([]jv)
	sent, ok := numberOf(field(stats, "sent"))
	if !ok {
		sent = float64(len(samples))
	}
	recv, ok := numberOf(field(stats, "received"))
	if !ok {
		recv = 0
		for _, s := range samples {
			if field(s, "success") == true {
				recv++
			}
		}
	}
	if sent > 0 {
		loss := (sent - recv) / sent * 100
		if v, ok := numberOf(field(stats, "lossPercent")); ok {
			loss = v
		}
		avg := "Not measured"
		if v, ok := numberOf(field(stats, "avgMs")); ok && recv > 0 {
			avg = fmtNum(v) + " ms"
		} else if v, ok := numberOf(field(row.o, "latencyMs")); ok && recv > 0 {
			avg = fmtNum(v) + " ms"
		}
		g := [][2]string{{"ICMP replies", num(recv, 0) + " / " + num(sent, 0)}, {"Packet loss", num(loss, 1) + "%"}, {"Average RTT", avg}}
		if mn, ok := numberOf(field(stats, "minMs")); ok && recv > 0 {
			mx, _ := numberOf(field(stats, "maxMs"))
			g = append(g, [2]string{"RTT range", fmtNum(mn) + " to " + fmtNum(mx) + " ms"})
		}
		ev = append(ev, e.deviceDataGrid(g, nil, true))
	} else {
		ev = append(ev, helpLine("No ICMP attempts were recorded for this address."))
	}
	if er := row.s("icmpError"); er != "" {
		ev = append(ev, &ui.Label{Text: er, Size: 10, Tone: ui.ToneWarn, Wrap: true})
	}

	ports, _ := field(row.o, "ports").([]jv)
	tcpTitle := "TCP checks"
	var tcp []ui.Widget
	if len(ports) > 0 {
		tcpTitle += " (" + itoa(len(ports)) + ")"
		cols := []ListCol{
			{ID: "port", Name: "Port", Type: "port", Mono: true, Value: func(r any) any { return jvScalar(field(r, "port")) }},
			{ID: "service", Name: "Service label", Value: func(r any) any { return orText(fieldStr(r, "service"), "Unlabelled") }},
			{ID: "outcome", Name: "Outcome", Value: func(r any) any { return fieldStr(r, "state") }, Pill: func(r any) (string, string) {
				return orText(fieldStr(r, "state"), "unknown"), ""
			}},
			{ID: "elapsed", Name: "Elapsed", Type: "number", Value: func(r any) any { v, _ := numberOf(field(r, "latencyMs")); return v }, Text: func(r any) string {
				if v, ok := numberOf(field(r, "latencyMs")); ok {
					return fmtNum(v) + " ms"
				}
				return "Not recorded"
			}},
		}
		rows := make([]any, len(ports))
		for i, v := range ports {
			rows[i] = v
		}
		tcp = append(tcp, e.dataList(&ListConfig{ID: "device-ports:" + row.key, View: "selected-device:ports", Name: "ports", Columns: cols, Rows: func() []any { return rows }, NoTools: true}),
			helpLine("Service labels are common port names, not verified identities."))
	} else {
		msg := "No individual TCP attempts were recorded."
		if op := row.openPorts(); len(op) > 0 {
			var parts []string
			for _, p := range op {
				parts = append(parts, itoa(p))
			}
			msg = "Open TCP ports: " + strings.Join(parts, ", ") + ". Individual attempts were not retained."
		}
		tcp = append(tcp, helpLine(msg))
	}

	out := []ui.Widget{heading, copies, identity,
		paneSection("Connect", conn),
		paneSection("Diagnostics", diagRow),
		paneSection("Response evidence", ev...),
		paneSection(tcpTitle, tcp...)}
	var notes []ui.Widget
	for _, n := range []string{row.s("hostnameNote"), prefixed("Vendor source: ", row.s("vendorSource")), prefixed("Model source: ", row.s("modelSource")), row.s("identityError"), row.s("identityNote"), row.s("neighborNote")} {
		if n != "" {
			notes = append(notes, &ui.Label{Text: n, Size: 10, Tone: ui.ToneFaint, Wrap: true})
		}
	}
	notes = append(notes, &ui.Label{Text: "MAC vendor assignments can identify a component supplier. Device icons describe observed ports or cache entries.", Size: 10, Tone: ui.ToneFaint, Wrap: true})
	nb := ui.VBox(6, notes...)
	nb.Align = ui.AlignStretch
	out = append(out, nb)
	return out
}

func prefixed(prefix, v string) string {
	if v == "" {
		return ""
	}
	return prefix + v
}

func onOffTone(muted bool) ui.Tone {
	if muted {
		return ui.ToneFaint
	}
	return ui.ToneAccent
}

// deviceDetailsText is the Copy details text (data-device-copy-details).
func deviceDetailsText(row *discoverRow, address string) string {
	lines := []string{"IP address: " + address, "Hostname: " + orText(row.hostname(), "Not resolved"), "MAC address: " + orText(row.mac(), "Not available"),
		"MAC vendor assignment: " + macVendorLabel(row.mac(), row.s("macKind"), row.s("vendor"))}
	if m := row.s("manufacturer"); m != "" {
		lines = append(lines, "Reported manufacturer: "+m)
	}
	if row.model() != "Not reported" {
		lines = append(lines, "Reported model: "+row.model())
	}
	_, tx := row.responsePill()
	lines = append(lines, "Response: "+tx)
	if op := row.openPorts(); len(op) > 0 {
		var parts []string
		for _, p := range op {
			parts = append(parts, itoa(p))
		}
		lines = append(lines, "Open TCP ports: "+strings.Join(parts, ", "))
	}
	return strings.Join(lines, "\n")
}

// deviceDataGrid is .device-data-grid: two columns of a 9 px muted name over
// an 11 px value (10 px when compact), with no frame. Values that
// value-copy.js would offer to copy get the same copy button.
func (e *env) deviceDataGrid(items [][2]string, mono map[string]bool, compact bool) ui.Widget {
	g := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 10, RowGap: 11, Start: true}
	size := 11.0
	if compact {
		g.RowGap, g.Gap, size = 8, 8, 10
	}
	for _, it := range items {
		name, value := it[0], orText(it[1], "Not reported")
		dt := &ui.Label{Text: name, Size: 9, Tone: ui.ToneMuted, LineHeight: 1.45, Wrap: true}
		dd := &ui.Label{Text: value, Size: size, Mono: mono[name], Tone: ui.ToneText, LineHeight: 1.5, Wrap: true}
		dd.Grow, dd.Shrink = 1, true
		var val ui.Widget = dd
		if valueCopyable(name, value) {
			v := value
			cp := ui.NewIconButton("copy", "Copy "+strings.ToLower(name), func() { e.copyText(v) })
			cp.Plain = true
			row := ui.HBox(4, dd, cp)
			row.Align = ui.AlignStart
			val = row
		}
		cell := ui.VBox(4, dt, val)
		cell.Align = ui.AlignStretch
		g.Children = append(g.Children, cell)
	}
	b := ui.VBox(0, g)
	b.Align = ui.AlignStretch
	b.Style.Padding = ui.Insets{Top: 4, Bottom: 4}
	if compact {
		b.Style.Padding = ui.Insets{}
	}
	return b
}
