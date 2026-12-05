package tools

import (
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// Entry tools (registerTargetEntry, entryContextHTML and followupDevice in
// index.html): the Tools menu of a saved target, an adapter address or a
// result row.

// entry is one deviceRecords value.
type entry struct {
	Host, Raw, Role, Protocol, Scheme, URL, MAC, Unavailable, SourceTool string
	Port                                                                 int
	OpenPorts                                                            []int
}

// endpointHost is the host part of a value, or "" when it names no single
// device (wildcards, networks, malformed names).
func endpointHost(v string) string {
	t := strings.TrimSpace(v)
	t = strings.TrimSuffix(strings.TrimPrefix(t, "["), "]")
	t = strings.TrimSuffix(t, ".")
	switch t {
	case "", "*", "0.0.0.0", "255.255.255.255", "::":
		return ""
	}
	if strings.Contains(t, "/") {
		return ""
	}
	if strings.Contains(t, "%") && !reScoped.MatchString(t) {
		return ""
	}
	if a, err := netip.ParseAddr(t); err == nil {
		if a.IsUnspecified() {
			return ""
		}
		return t
	}
	if strings.Contains(t, ":") || reNumeric.MatchString(t) || len(t) > 253 {
		return ""
	}
	if reHostname.MatchString(t) {
		return t
	}
	return ""
}

var (
	reScoped   = regexp.MustCompile(`(?i)^[a-f\d:]+%[a-z\d_.-]+$`)
	reNumeric  = regexp.MustCompile(`^\d+(?:\.\d+)+$`)
	reHostname = regexp.MustCompile(`(?i)^(?:[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?)(?:\.(?:[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?))*$`)
	reBracketP = regexp.MustCompile(`^\[([^\]]+)\]:(\d+)$`)
	reSimpleP  = regexp.MustCompile(`^([^:]+):(\d+)$`)
	reMACChars = regexp.MustCompile(`[:.\-\s]`)
	reMAC      = regexp.MustCompile(`(?i)^[0-9a-f]{12}$`)
)

func endpointPort(s string) int {
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

// parseEntryEndpoint reads host or host:port ([v6]:port).
func parseEntryEndpoint(v string) (entry, bool) {
	t := strings.TrimSpace(v)
	host, port := t, 0
	m := reBracketP.FindStringSubmatch(t)
	if m == nil {
		m = reSimpleP.FindStringSubmatch(t)
	}
	if m != nil {
		host = m[1]
		if port = endpointPort(m[2]); port == 0 {
			return entry{}, false
		}
	}
	host = endpointHost(host)
	return entry{Host: host, Port: port}, host != ""
}

func endpointFromURL(v string) (entry, bool) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return entry{}, false
	}
	host := endpointHost(u.Hostname())
	if host == "" {
		return entry{}, false
	}
	port := endpointPort(u.Port())
	if port == 0 {
		port = 80
		if u.Scheme == "https" {
			port = 443
		}
	}
	return entry{Host: host, Port: port, Protocol: "tcp", Scheme: u.Scheme, URL: u.String()}, true
}

// rowMAC is a MAC address in colon form, or "".
func rowMAC(v string) string {
	s := reMACChars.ReplaceAllString(v, "")
	if !reMAC.MatchString(s) {
		return ""
	}
	s = strings.ToUpper(s)
	var parts []string
	for i := 0; i < 12; i += 2 {
		parts = append(parts, s[i:i+2])
	}
	return strings.Join(parts, ":")
}

// targetEntry is registerTargetEntry: a typed value (hostname, address,
// URL or MAC) as an entry.
func targetEntry(value, sourceTool string) entry {
	en, ok := endpointFromURL(value)
	if !ok {
		en, ok = parseEntryEndpoint(value)
	}
	en.SourceTool, en.Raw, en.MAC = sourceTool, value, rowMAC(value)
	if !ok {
		en.Unavailable = "This saved value does not identify one network device."
	}
	return en
}

// usableDeviceAddress is an IPv4 or IPv6 address, or "".
func usableDeviceAddress(v string) string {
	t := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(v), "["), "]")
	if n, err := ipToNum(t); err == nil {
		return numToIp(n)
	}
	if strings.Contains(t, ":") && reV6Plain.MatchString(t) {
		return t
	}
	return ""
}

var reV6Plain = regexp.MustCompile(`(?i)^[0-9a-f:]+(?:%[a-z0-9_.-]+)?$`)

var reDottedQuad4 = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)

// applicable is deviceApplicability.
func (en entry) applicable(tool string) (bool, string) {
	if en.Host == "" {
		if en.Unavailable != "" {
			return false, en.Unavailable
		}
		return false, "This entry does not identify one usable device."
	}
	if tool == "identify" && !reDottedQuad4.MatchString(en.Host) {
		return false, "UPnP device details requires one IPv4 address."
	}
	if en.Protocol == "udp" {
		switch tool {
		case "ssh", "telnet", "tcp", "http", "tls":
			return false, "This row reports a UDP endpoint. This action requires TCP."
		}
	}
	return true, ""
}

// startHooks start a diagnostic on its page (startJob), registered by the
// diagnostic pages.
var startHooks = map[string]func(e *env){}

// setForm sets one field of state.forms[tool].
func (e *env) setForm(tool, key string, v any) {
	forms := map[string]any{}
	e.app.State.Get("forms", &forms)
	f, _ := forms[tool].(map[string]any)
	if f == nil {
		f = map[string]any{}
	}
	f[key] = v
	forms[tool] = f
	e.app.State.Set("forms", forms)
}

// followup is followupDevice then runDeviceTool: it fills the tool's form
// for the entry, opens the tool and starts it.
func (e *env) followup(en entry, tool string) {
	if ok, reason := en.applicable(tool); !ok {
		e.toast(reason, "error")
		return
	}
	if !e.app.Jobs.Online() {
		e.toast("Open the portable executable to run diagnostics.", "error")
		return
	}
	has := func(p int) bool {
		for _, x := range en.OpenPorts {
			if x == p {
				return true
			}
		}
		return false
	}
	first := func(def int, ps ...int) int {
		if en.Port != 0 {
			return en.Port
		}
		for _, p := range ps {
			if has(p) {
				return p
			}
		}
		return def
	}
	target := en.Host
	switch tool {
	case "http":
		if en.URL != "" {
			target = en.URL
			break
		}
		port := first(80, 443, 80, 8443, 8080, 8000, 9443)
		secure := en.Scheme == "https" || port == 443 || port == 8443 || port == 9443
		host := en.Host
		if strings.Contains(host, ":") {
			host = "[" + strings.Replace(host, "%", "%25", 1) + "]"
		}
		scheme, std := "http", 80
		if secure {
			scheme, std = "https", 443
		}
		target = scheme + "://" + host
		if port != std {
			target += ":" + itoa(port)
		}
		target += "/"
	case "tls":
		e.setForm("tls", "port", first(443, 443, 8443, 9443))
		e.setForm("tls", "serverName", "")
	case "monitor":
		def := 443
		if len(en.OpenPorts) > 0 {
			def = en.OpenPorts[0]
		}
		port := first(def, 443, 80)
		mode := "icmp"
		if en.Protocol != "udp" && (en.Port != 0 || len(en.OpenPorts) > 0) {
			mode = "tcp"
		}
		e.setForm("monitor", "mode", mode)
		e.setForm("monitor", "port", port)
	case "dns":
		rt := "A"
		if usableDeviceAddress(target) != "" {
			rt = "PTR"
		}
		e.setForm("dns", "recordType", rt)
	case "tcp", "quick":
		if en.Port != 0 && en.Protocol != "udp" {
			e.setForm(tool, "ports", itoa(en.Port))
		}
	}
	if tool == "ping" || tool == "tcp" {
		e.setForm(tool, "scope", "single")
	}
	e.app.State.Set("target", target)
	e.navigate(tool)
	if fn := startHooks[tool]; fn != nil {
		fn(e)
	}
}

// openEntryTools shows the entry's Tools menu under anchor.
func (e *env) openEntryTools(x *ui.Ctx, anchor ui.Rect, en entry) {
	online := e.app.Jobs.Online()
	run := func(tool, title string) ui.MenuItem {
		ok, reason := en.applicable(tool)
		it := ui.MenuItem{Text: title, Disabled: !ok || !online, Action: func() { e.followup(en, tool) }}
		if !ok {
			it.Hint = reason
		} else if !online {
			it.Hint = "Open the executable to run live tools."
		}
		return it
	}
	ip := usableDeviceAddress(en.Host)
	dns := "Look up DNS"
	if ip != "" {
		dns = "Look up reverse DNS"
	}
	tcp := "Test TCP ports"
	if en.Port != 0 {
		tcp = "Test TCP port " + itoa(en.Port)
	}
	endpoint := en.Host
	if strings.Contains(endpoint, ":") {
		endpoint = "[" + endpoint + "]"
	}
	if en.Port != 0 && endpoint != "" {
		endpoint += ":" + itoa(en.Port)
	}
	copyItem := func(title, value string) ui.MenuItem {
		return ui.MenuItem{Text: title, Disabled: value == "", Action: func() { e.copyText(value) }}
	}
	items := []ui.MenuItem{
		run("quick", "Run device check"),
		run("ping", "Run ping"),
		run("trace", "Run traceroute"),
		run("dns", dns),
		run("tcp", tcp),
		run("http", "HTTP check"),
		run("tls", "TLS check"),
		{Divider: true},
		copyItem("Copy IP address", ip),
		copyItem("Copy MAC address", en.MAC),
		copyItem("Copy endpoint", orText(endpoint, en.Raw)),
	}
	ui.OpenMenu(x, anchor, items, 220)
}

// entryToolsButton is the "Tools" button that opens the entry's menu.
func (e *env) entryToolsButton(en entry) *ui.Button {
	var b *ui.Button
	b = ui.NewButton("Tools", "settings", ui.BtnGhost, func() {
		if lastCtx != nil {
			e.openEntryTools(lastCtx, b.Bounds, en)
		}
	})
	b.Small = true
	b.Label = "Open entry tools"
	return b
}
