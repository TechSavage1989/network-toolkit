package tools

import (
	"encoding/json"
	"regexp"
	"strings"

	"networktoolkit/internal/nativeui/appstate"
)

// toolInfo is one entry of TOOLS in index.html.
type toolInfo struct{ Name, Icon, Desc string }

var toolTable = map[string]toolInfo{
	"editor":      {"Text Editor", "fileEdit", "Edit local desktop files and text files opened from SFTP and FTP browsers."},
	"ftp":         {"FTP", "ftp", "Secure FTPS and FTP file client/server, remote browsing and transfer operations."},
	"quick":       {"Device check", "bolt", "Check whether a device name resolves and whether it responds to ping or selected network ports."},
	"ping":        {"Ping", "pulse", "Check whether a device responds and measure delays and lost replies."},
	"trace":       {"Trace route", "route", "See the network hops and available hostnames on the path to a device."},
	"dns":         {"DNS lookup", "dns", "Look up DNS records using this computer or a DNS server you choose."},
	"smtp":        {"SMTP test", "mail", "Test SMTP connection, TLS negotiation, authentication and optionally delivery."},
	"sftp":        {"SFTP", "sftp", "Run an authenticated SFTP server, browse shared files, or connect to another SFTP host."},
	"tftp":        {"TFTP", "tftp", "Host a TFTP server for switch configuration backups and firmware transfers, or use the TFTP client."},
	"tcp":         {"TCP ports", "tcpPorts", "Test TCP connections and distinguish open, refused, and unanswered ports."},
	"http":        {"HTTP check", "globe", "Inspect an HTTP response, request timing, redirects, and response headers."},
	"tls":         {"TLS certificate", "shield", "Inspect the server certificate, validity, trust result, and TLS negotiation."},
	"identify":    {"Device details", "server", "Resolve the hostname and read MAC identity and model information advertised by the selected device."},
	"discover":    {"Network discovery", "search", "Discover devices across selected IPv4 networks, hosts and ranges, with recorded ICMP and TCP results."},
	"monitor":     {"Connection monitor", "monitor", "Run ICMP or TCP checks for a sample count or until stopped, and chart response times."},
	"wol":         {"Wake on LAN", "power", "Send a standard magic packet to the selected MAC address and broadcast destination."},
	"routes":      {"Routing table", "routeTable", "Read the local IPv4 and IPv6 routing tables."},
	"arp":         {"ARP / neighbors", "neighbors", "Read the local neighbor cache and available IP-to-MAC mappings."},
	"connections": {"Connections", "sockets", "Read listening sockets and established network connections."},
	"wifi":        {"Wi-Fi", "wifi", "Read wireless interface and nearby network information available from the operating system."},
	"ipconfig":    {"IP configuration", "adapter", "View adapter settings and configure IPv4 addressing and DNS."},
}

var localTools = []string{"ipconfig", "routes", "arp", "connections", "wifi"}

func isLocalTool(t string) bool {
	for _, x := range localTools {
		if x == t {
			return true
		}
	}
	return false
}

// jobIcon is TOOLS[tool]?.icon||'terminal'.
func jobIcon(tool string) string {
	if t, ok := toolTable[tool]; ok {
		return t.Icon
	}
	return "terminal"
}

// titleFor is the tool's name, or the id itself for an unknown tool.
func titleFor(tool string) string {
	if t, ok := toolTable[tool]; ok {
		return t.Name
	}
	return tool
}

// jobTitle is index.html's jobTitle.
func jobTitle(j *appstate.Job) string {
	if j == nil {
		return ""
	}
	if j.Tool == "quick" {
		if s, _ := j.Options["scope"].(string); s == "subnet" {
			return "Network check (previous version)"
		}
		if j.Result != nil && rawField(j.Result.Data, "scope") == "subnet" {
			return "Network check (previous version)"
		}
		for _, ev := range j.Events {
			if rawField(ev.Data, "type") == "subnet-host" {
				return "Network check (previous version)"
			}
		}
	}
	return titleFor(j.Tool)
}

// selectedJob is index.html's `selected`: the job each tool page shows.
var selectedJob = map[string]string{}

// openJob shows a job on its tool's page (action open-job).
func (e *env) openJob(id string) {
	j := e.app.Jobs.Get(id)
	if j == nil {
		return
	}
	selectedJob[j.Tool] = id
	if isLocalTool(j.Tool) {
		e.app.State.Set("localTab", j.Tool)
		e.navigate("local")
		return
	}
	e.navigate(j.Tool)
}

// pageOf maps a web page id to the native shell's nav id: the target tests,
// the web tests and the transfer protocols are one page each.
func pageOf(page string) string {
	switch page {
	case "sftp", "ftp", "tftp", "sshbrowser":
		return "sftp"
	case "hosts":
		return "local"
	}
	return page
}

// pageRequest is the web page id a container page should show next.
var pageRequest = map[string]string{}

// navigate is index.html's navigate(page).
func (e *env) navigate(page string) {
	switch page {
	case "quick", "ping", "trace", "dns", "tcp", "monitor", "identify":
		e.app.State.Set("targetTest", page)
	case "http", "tls":
		e.app.State.Set("webTest", page)
	}
	id := pageOf(page)
	if id != page {
		pageRequest[id] = page
		if fn := pageRequestHooks[id]; fn != nil {
			fn(page)
		}
	}
	e.shell.Show(id)
}

// pageRequestHooks lets a built container page switch at once.
var pageRequestHooks = map[string]func(page string){}

// copyText copies text and says so (copyText in index.html).
func (e *env) copyText(text string) {
	ok := lastCtx != nil && lastCtx.Host != nil && lastCtx.Host.SetClipboardText(text)
	if ok {
		e.toast("Copied to clipboard.", "success")
		return
	}
	e.toast("Copy is unavailable. Select the result text and press Ctrl+C.", "error")
}

var reIPv4Start = regexp.MustCompile(`^\d+\.`)

// adapterLabel is "name - description" when they differ.
func adapterLabel(a *appstate.Interface, fallback string) string {
	if a == nil {
		return fallback
	}
	name, desc := strings.TrimSpace(a.Name), strings.TrimSpace(a.Description)
	switch {
	case name != "" && desc != "" && !strings.EqualFold(name, desc):
		return name + " - " + desc
	case name != "":
		return name
	case desc != "":
		return desc
	}
	return fallback
}

// ipv4Choice is one entry of localIPv4Choices.
type ipv4Choice struct {
	Key, Address, Network, Name, Description string
	Prefix                                   int
	Hosts                                    float64
	Gateway, LinkLocal                       bool
}

// localIPv4Choices lists the IPv4 networks of the active adapters, those with
// a gateway first and link-local ones last.
func localIPv4Choices(ifs []appstate.Interface) []ipv4Choice {
	var out []ipv4Choice
	seen := map[string]bool{}
	for i := range ifs {
		a := &ifs[i]
		if !a.Up || a.Loopback {
			continue
		}
		for _, raw := range a.Addresses {
			s, err := parseSubnet(raw)
			if err != nil {
				continue
			}
			addr := numToIp(s.IP)
			if strings.HasPrefix(addr, "127.") || badAddressState(a, addr) {
				continue
			}
			key := itoa(a.Index) + ":" + addr + "/" + itoa(s.Prefix)
			if seen[key] {
				continue
			}
			seen[key] = true
			gw := false
			cands := append([]any{}, a.Gateways...)
			if a.Gateway != nil {
				cands = append(cands, a.Gateway)
			}
			for _, v := range cands {
				str, _ := v.(string)
				if m, ok := v.(map[string]any); ok {
					str, _ = m["address"].(string)
				}
				if _, err := ipToNum(str); err == nil {
					gw = true
				}
			}
			name := a.Name
			if name == "" {
				name = "Adapter " + itoa(a.Index)
			}
			out = append(out, ipv4Choice{Key: key, Address: addr, Prefix: s.Prefix, Network: numToIp(s.Network) + "/" + itoa(s.Prefix),
				Hosts: s.Usable, Name: name, Description: a.Description, Gateway: gw, LinkLocal: s.IP>>16 == 0xa9fe})
		}
	}
	// A stable sort keeps the adapters' order inside each group.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && choiceLess(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func choiceLess(a, b ipv4Choice) bool {
	if a.Gateway != b.Gateway {
		return a.Gateway
	}
	return !a.LinkLocal && b.LinkLocal
}

func badAddressState(a *appstate.Interface, addr string) bool {
	list, _ := a.Raw["addressDetails"].([]any)
	for _, d := range list {
		m, _ := d.(map[string]any)
		if m == nil || strings.Split(scalar(m["address"]), "/")[0] != addr {
			continue
		}
		switch strings.ToLower(scalar(m["state"])) {
		case "invalid", "tentative", "duplicate":
			return true
		}
		return false
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// rawField reads one string member of a JSON object.
func rawField(raw json.RawMessage, key string) string {
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	var s string
	_ = json.Unmarshal(m[key], &s)
	return s
}
