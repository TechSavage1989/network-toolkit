package tools

// The diagnostic tools' forms: TOOLS in web/index.html (fields, defaults,
// limits and notes), for the tools the native diagnostic workspace shows.

type diagField struct {
	ID, Name, Type string // Type: "" (text), number, select, checkbox, password
	Value          any    // default: string, float64 or bool
	Min, Max       float64
	Choices        [][2]string
	Placeholder    string
	Wide           bool
	Desc           string
}

type diagTool struct {
	Name, Icon, Desc, Run, Target, Label, Note string
	Primary, Advanced                          []diagField
}

func nv(n float64) any { return n }

func choices(vals ...string) [][2]string {
	out := make([][2]string, len(vals))
	for i, v := range vals {
		out[i] = [2]string{v, v}
	}
	return out
}

var diagTools = map[string]diagTool{
	"quick": {Name: "Device check", Icon: "bolt", Desc: "Check whether a device name resolves and whether it responds to ping or selected network ports.", Run: "Run device check", Target: "Hostname or IP address",
		Primary: []diagField{{ID: "ports", Name: "TCP ports", Value: "53,80,443", Wide: true}},
		Note:    "Each check reports its own result. A blocked response alone does not prove the target is unavailable."},
	"ping": {Name: "Ping", Icon: "pulse", Desc: "Check whether a device responds and measure delays and lost replies.", Run: "Start ping", Target: "Hostname or IP address",
		Primary: []diagField{{ID: "count", Name: "Packets", Type: "number", Value: nv(10), Min: 0, Max: 1e9}, {ID: "intervalMs", Name: "Interval (ms)", Type: "number", Value: nv(1000), Min: 200, Max: 10000}, {ID: "timeoutMs", Name: "Timeout (ms)", Type: "number", Value: nv(1500), Min: 200, Max: 10000}},
		Note:    "IPv4 and IPv6 supported. ICMP may be blocked or rate limited by the network or target."},
	"trace": {Name: "Trace route", Icon: "route", Desc: "See the network hops and available hostnames on the path to a device.", Run: "Trace route", Target: "Hostname or IP address",
		Primary:  []diagField{{ID: "maxHops", Name: "Maximum hops", Type: "number", Value: nv(24), Min: 1, Max: 64}, {ID: "probes", Name: "Probes per hop", Type: "select", Value: nv(3), Choices: choices("1", "2", "3")}, {ID: "resolveHostnames", Name: "Resolve hop hostnames", Type: "checkbox", Value: true}},
		Advanced: []diagField{{ID: "timeoutMs", Name: "Timeout per probe (ms)", Type: "number", Value: nv(4000), Min: 200, Max: 10000}},
		Note:     "Each responding hop shows its IP and hostname when reverse DNS is available. Name lookup is limited to 1.5 seconds per distinct IP. An unanswered hop may still forward traffic. The destination is reached only when it responds to the probe."},
	"dns": {Name: "DNS lookup", Icon: "dns", Desc: "Look up DNS records using this computer or a DNS server you choose.", Run: "Look up DNS", Target: "Domain, hostname, IP address or SRV name",
		Primary:  []diagField{{ID: "recordType", Name: "Record type", Type: "select", Value: "A", Choices: choices("A", "AAAA", "CNAME", "MX", "NS", "TXT", "PTR", "SRV", "SOA", "CAA", "DS", "DNSKEY", "HTTPS", "ALL")}, {ID: "server", Name: "DNS server", Value: "", Placeholder: "System resolver", Wide: true}},
		Advanced: []diagField{{ID: "timeoutMs", Name: "Timeout (ms)", Type: "number", Value: nv(3000), Min: 100, Max: 15000}},
		Note:     "Leave DNS server empty to use the system resolver. PTR accepts an IP address. SRV accepts a name such as _ldap._tcp.example.com."},
	"smtp": {Name: "SMTP test", Icon: "mail", Desc: "Test SMTP connection, TLS negotiation, authentication and optionally delivery.", Run: "Run SMTP test", Target: "SMTP server hostname or IP",
		Primary: []diagField{{ID: "port", Name: "Port", Type: "number", Value: nv(587), Min: 1, Max: 65535}, {ID: "security", Name: "Security", Type: "select", Value: "auto", Choices: [][2]string{{"auto", "Auto (STARTTLS / TLS)"}, {"starttls", "Require STARTTLS"}, {"tls", "Implicit TLS"}, {"none", "No encryption"}}},
			{ID: "username", Name: "Username", Value: "", Placeholder: "Optional for connectivity-only tests", Wide: true}, {ID: "password", Name: "Password", Type: "password", Value: "", Wide: true},
			{ID: "sendTest", Name: "Send a test email (opt-in)", Type: "checkbox", Value: false, Desc: "Off by default. To send, enter From and To addresses under Expand options. Requires TLS authentication."}},
		Advanced: []diagField{{ID: "from", Name: "From email", Value: "", Wide: true}, {ID: "to", Name: "To email", Value: "", Wide: true}, {ID: "timeoutMs", Name: "Connection timeout (ms)", Type: "number", Value: nv(8000), Min: 500, Max: 30000}},
		Note:     "The password stays filled for repeat tests until you switch tools. Credentials are not saved in application settings or job history. Passwords require TLS. By default this only tests the connection and never sends mail."},
	"tcp": {Name: "TCP ports", Icon: "tcpPorts", Desc: "Test TCP connections and distinguish open, refused, and unanswered ports.", Run: "Test ports", Target: "Hostname or IP address",
		Primary:  []diagField{{ID: "ports", Name: "Ports or ranges", Value: "22,53,80,443,445,3389", Wide: true}},
		Advanced: []diagField{{ID: "timeoutMs", Name: "Connection timeout (ms)", Type: "number", Value: nv(1000), Min: 100, Max: 10000}, {ID: "concurrency", Name: "Concurrent connections", Type: "number", Value: nv(32), Min: 1, Max: 64}},
		Note:     "Up to 1,024 ports per run. Service labels are common port associations; they do not identify the service actually running."},
	"http": {Name: "HTTP check", Icon: "globe", Desc: "Inspect an HTTP response, request timing, redirects, and response headers.", Run: "Check URL", Target: "https://example.com", Label: "URL",
		Primary:  []diagField{{ID: "method", Name: "Method", Type: "select", Value: "GET", Choices: choices("GET", "HEAD")}, {ID: "timeoutMs", Name: "Request timeout (ms)", Type: "number", Value: nv(10000), Min: 100, Max: 30000}},
		Advanced: []diagField{{ID: "redirects", Name: "Follow redirects", Type: "checkbox", Value: true, Desc: "Follow the redirect chain and report the final response."}, {ID: "verifyTLS", Name: "Verify TLS certificates", Type: "checkbox", Value: true, Desc: "Validate certificate trust and hostname for HTTPS requests."}},
		Note:     "GET and HEAD only. Requests originate from this computer. Responses are bounded and are not rendered as web pages."},
	"tls": {Name: "TLS certificate", Icon: "shield", Desc: "Inspect the server certificate, validity, trust result, and TLS negotiation.", Run: "Inspect certificate", Target: "Hostname or IP address",
		Primary:  []diagField{{ID: "port", Name: "TLS port", Type: "number", Value: nv(443), Min: 1, Max: 65535}},
		Advanced: []diagField{{ID: "serverName", Name: "Server name (SNI)", Value: "", Placeholder: "Use target hostname"}, {ID: "timeoutMs", Name: "Connection timeout (ms)", Type: "number", Value: nv(5000), Min: 100, Max: 30000}},
		Note:     "Certificate details may be retrieved when validation fails. A completed inspection does not mean the certificate is trusted."},
	"identify": {Name: "Device details", Icon: "server", Desc: "Resolve the hostname and read MAC identity and model information advertised by the selected device.", Run: "Read device details", Target: "IPv4 address",
		Primary: []diagField{{ID: "timeoutMs", Name: "Identity timeout (ms)", Type: "number", Value: nv(2500), Min: 1200, Max: 5000}},
		Note:    "Models are shown only when the device reports them. MAC vendor assignments may identify a component supplier."},
	"monitor": {Name: "Connection monitor", Icon: "monitor", Desc: "Run ICMP or TCP checks for a sample count or until stopped, and chart response times.", Run: "Start monitor", Target: "Hostname or IP address",
		Primary:  []diagField{{ID: "mode", Name: "Check method", Type: "select", Value: "icmp", Choices: [][2]string{{"icmp", "ICMP ping"}, {"tcp", "TCP connection"}}}, {ID: "count", Name: "Samples", Type: "number", Value: nv(60), Min: 0, Max: 1e9}, {ID: "port", Name: "TCP port", Type: "number", Value: nv(443), Min: 1, Max: 65535}},
		Advanced: []diagField{{ID: "intervalMs", Name: "Sample interval (ms)", Type: "number", Value: nv(1000), Min: 500, Max: 10000}, {ID: "timeoutMs", Name: "Probe timeout (ms)", Type: "number", Value: nv(1500), Min: 200, Max: 10000}},
		Note:     "Monitoring stops at the selected sample count or runs until Stop when Run until stopped is enabled. The TCP port applies only to TCP mode."},
	"wol": {Name: "Wake on LAN", Icon: "power", Desc: "Send a standard magic packet to the selected MAC address and broadcast destination.", Run: "Send magic packet", Target: "AA:BB:CC:DD:EE:FF", Label: "MAC address",
		Primary: []diagField{{ID: "broadcast", Name: "Broadcast IPv4 address", Value: "255.255.255.255", Wide: true}, {ID: "port", Name: "UDP port", Type: "number", Value: nv(9), Min: 1, Max: 65535}},
		Note:    "The target must support and have Wake on LAN enabled. Sending the packet does not verify that the device woke up."},
}

// Test a target and Test a website (TARGET_TESTS, WEB_TESTS, TEST_TAB_LABELS).
var (
	targetTests   = []string{"quick", "ping", "trace", "dns", "tcp", "monitor", "identify"}
	webTests      = []string{"http", "tls"}
	testTabOrder  = map[string][]string{"target": {"monitor", "ping", "trace", "dns", "tcp", "quick", "identify"}, "web": {"http", "tls"}}
	testTabLabels = map[string]string{"quick": "Device check", "dns": "DNS", "tcp": "Ports", "monitor": "Monitor", "identify": "Details"}
)
