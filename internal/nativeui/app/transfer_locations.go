package app

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// Copy transfer location (web/assets/transfer-locations.js): an explicit
// dialog of the locations a device can use. No credentials, requests, file
// reads or transfers belong here.

type locHost struct {
	value                                 string
	family                                int
	wildcard, loopback, scoped, linkLocal bool
}

var (
	locZone  = regexp.MustCompile(`^[A-Za-z\d_.-]{1,64}$`)
	locLabel = regexp.MustCompile(`^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$`)
	locNum   = regexp.MustCompile(`^\d+(?:\.\d+)*$`)
	locTLD   = regexp.MustCompile(`^(?:\d+|0x[\da-f]*)$`)
	locDrive = regexp.MustCompile(`^[A-Za-z]:`)
	locLocal = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|/|\\\\[^\\/]+[\\/][^\\/]+)`)
)

// locClean is clean(): no control characters, valid UTF-8, bounded.
func locClean(s string, max int) (string, bool) {
	if len(s) > max || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return s, true
}

// parseLocHost is host(): an IPv4 or IPv6 address (with an optional zone)
// or a DNS name; multicast and broadcast are refused.
func parseLocHost(v string) (locHost, bool) {
	text, ok := locClean(v, 320)
	if !ok || text == "" || text != strings.TrimSpace(text) {
		return locHost{}, false
	}
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		text = text[1 : len(text)-1]
	}
	if strings.ContainsAny(text, " \t/@\\?#") {
		return locHost{}, false
	}
	if strings.Contains(text, ":") {
		split := strings.Split(text, "%")
		if len(split) > 2 || len(split) == 2 && !locZone.MatchString(split[1]) {
			return locHost{}, false
		}
		ip := net.ParseIP(split[0])
		if ip == nil || !strings.Contains(split[0], ":") || ip.IsMulticast() {
			return locHost{}, false
		}
		h := locHost{family: 6, scoped: len(split) == 2}
		if v4 := ip.To4(); v4 != nil {
			if v4[0]>>4 == 14 || v4.Equal(net.IPv4bcast) {
				return locHost{}, false
			}
			h.wildcard = v4.Equal(net.IPv4zero)
			h.loopback = v4[0] == 127
			h.value = "::ffff:" + strconv.FormatUint(uint64(v4[0])<<8|uint64(v4[1]), 16) + ":" + strconv.FormatUint(uint64(v4[2])<<8|uint64(v4[3]), 16)
		} else {
			h.value = ip.String()
			h.wildcard = ip.Equal(net.IPv6unspecified)
			h.loopback = ip.Equal(net.IPv6loopback)
			h.linkLocal = ip.IsLinkLocalUnicast()
		}
		if h.scoped {
			h.value += "%" + split[1]
		}
		return h, true
	}
	if locNum.MatchString(text) {
		parts := strings.Split(text, ".")
		if len(parts) != 4 {
			return locHost{}, false
		}
		for _, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || len(p) > 3 || strconv.Itoa(n) != p || n > 255 {
				return locHost{}, false
			}
		}
		first, _ := strconv.Atoi(parts[0])
		if first >= 224 || text == "255.255.255.255" {
			return locHost{}, false
		}
		return locHost{value: text, family: 4, wildcard: text == "0.0.0.0", loopback: first == 127}, true
	}
	lower := strings.ToLower(text)
	labels := strings.Split(lower, ".")
	if len(text) > 253 || locTLD.MatchString(labels[len(labels)-1]) {
		return locHost{}, false
	}
	for _, l := range labels {
		if !locLabel.MatchString(l) {
			return locHost{}, false
		}
	}
	return locHost{value: lower, loopback: lower == "localhost"}, true
}

// locRemotePath is remotePath(): no backslash, drive or dot segment; a
// server-relative path never starts with "/".
func locRemotePath(v string, server bool) (string, bool) {
	text, ok := locClean(v, 4096)
	if !ok || strings.Contains(text, "\\") || locDrive.MatchString(text) || server && strings.HasPrefix(text, "/") {
		return "", false
	}
	for _, p := range strings.Split(text, "/") {
		if p == "." || p == ".." {
			return "", false
		}
	}
	return text, true
}

func locLocalPath(v string) (string, bool) {
	text, ok := locClean(v, 4096)
	if !ok || text == "" || !locLocal.MatchString(text) {
		return "", false
	}
	return text, true
}

// locJoinLocal is joinLocal(): a server-relative path under a local folder.
func locJoinLocal(base, rel string) (string, bool) {
	folder, ok := locLocalPath(base)
	if !ok {
		return "", false
	}
	path, ok := locRemotePath(rel, true)
	if !ok {
		return "", false
	}
	if path == "" {
		return folder, true
	}
	sep := "/"
	if strings.Contains(folder, "\\") {
		sep = "\\"
	}
	return strings.TrimRight(folder, "\\/") + sep + strings.Join(strings.Split(path, "/"), sep), true
}

type locCandidate struct{ host, label string }

// locInput is show()'s input.
type locInput struct {
	scope, protocol, security, host string
	port                            int
	path, localPath                 *string
	running                         bool
	candidates                      []locCandidate
}

type locSnapshot struct {
	scope, protocol, security, host      string
	port                                 int
	wildcard, loopback, running, hasPath bool
	path, localPath                      string
	candidates                           []locCandidate
}

// locCapture is capture().
func locCapture(in locInput) (locSnapshot, error) {
	s := locSnapshot{scope: in.scope, protocol: in.protocol, running: in.running}
	if s.scope != "server" && s.scope != "local" {
		s.scope = "remote"
	}
	if s.protocol != "tftp" && s.protocol != "sftp" && s.protocol != "ftp" {
		s.protocol = ""
	}
	var endpoint locHost
	if s.scope != "local" {
		if s.protocol == "" || in.port < 1 || in.port > 65535 {
			return s, errors.New("The transfer protocol or port is unavailable.")
		}
		h, ok := parseLocHost(in.host)
		if !ok {
			return s, errors.New("The server address is unavailable or invalid.")
		}
		if h.linkLocal && !h.scoped {
			return s, errors.New("An IPv6 link-local address needs its explicit interface scope (%zone) before it can be copied as a destination.")
		}
		endpoint = h
		s.port = in.port
	}
	if in.path != nil {
		p, ok := locRemotePath(*in.path, s.scope == "server")
		if !ok {
			return s, errors.New("This path cannot be represented safely. Copy a valid server-relative or remote path.")
		}
		s.path, s.hasPath = p, true
	}
	if in.localPath != nil {
		l, ok := locLocalPath(*in.localPath)
		if !ok {
			return s, errors.New("The local disk path is unavailable or invalid.")
		}
		s.localPath = l
	}
	if s.protocol == "ftp" {
		s.security = "explicit"
		if in.security == "plain" || in.security == "implicit" {
			s.security = in.security
		}
	}
	s.host, s.wildcard, s.loopback = endpoint.value, endpoint.wildcard, endpoint.loopback
	seen := map[string]bool{}
	for _, c := range in.candidates {
		h, ok := parseLocHost(c.host)
		if !ok || h.wildcard || h.loopback || h.linkLocal && !h.scoped || h.family == 0 || endpoint.family != 0 && h.family != endpoint.family || seen[h.value] {
			continue
		}
		seen[h.value] = true
		label, ok := locClean(c.label, 300)
		if !ok || label == "" {
			label = h.value
		}
		s.candidates = append(s.candidates, locCandidate{host: h.value, label: label})
		if len(s.candidates) == 256 {
			break
		}
	}
	return s, nil
}

type locRow struct{ id, label, value string }

// locEncode is encodeURIComponent with !'()* escaped too.
func locEncode(s string) string {
	e := url.QueryEscape(s)
	return strings.ReplaceAll(e, "+", "%20")
}

// locValues is values(): the rows to copy, in the page's order.
func locValues(s locSnapshot, selected string) []locRow {
	var list []locRow
	if s.localPath != "" {
		list = append(list, locRow{"local", "Local disk path", s.localPath})
	}
	if s.hasPath && s.path != "" {
		label := "Remote path / filename"
		if s.scope == "server" {
			label = "Server-relative path / filename"
		}
		list = append(list, locRow{"path", label, s.path})
	}
	if s.scope == "local" {
		return list
	}
	value := s.host
	if s.wildcard {
		value = ""
		for _, c := range s.candidates {
			if c.host == selected {
				value = c.host
			}
		}
	}
	h, ok := parseLocHost(value)
	if !ok || h.wildcard || h.linkLocal && !h.scoped {
		return list
	}
	authority := h.value
	if h.family == 6 {
		authority = "[" + h.value + "]"
	}
	def := 21
	switch {
	case s.protocol == "sftp":
		def = 22
	case s.protocol == "tftp":
		def = 69
	case s.security == "implicit":
		def = 990
	}
	endpoint := authority + ":" + strconv.Itoa(s.port)
	server := s.scope == "server"
	list = append(list, locRow{"host", map[bool]string{true: "Server IP / hostname", false: "Remote host"}[server], h.value})
	list = append(list, locRow{"endpoint", map[bool]string{true: "Server endpoint (port included)", false: "Remote endpoint (port included)"}[server], endpoint})
	if s.hasPath {
		path := s.path
		if s.protocol != "tftp" {
			path = strings.TrimPrefix(path, "/")
		}
		base := endpoint
		if s.port == def {
			base = authority
		}
		list = append(list, locRow{"network", "Network location", base + "/" + path})
		if !h.scoped && (s.protocol != "ftp" || s.security == "plain" && server) && (s.protocol != "sftp" || server || strings.HasPrefix(s.path, "/")) {
			var encoded string
			if s.protocol == "tftp" {
				encoded = locEncode(path)
			} else {
				parts := strings.Split(path, "/")
				for i, p := range parts {
					parts[i] = locEncode(p)
				}
				encoded = strings.Join(parts, "/")
			}
			list = append(list, locRow{"url", "Protocol URL", s.protocol + "://" + base + "/" + encoded})
		}
	}
	order := map[string]int{"network": 0, "url": 1, "path": 2, "local": 3, "host": 4, "endpoint": 5}
	sort.SliceStable(list, func(i, j int) bool { return order[list[i].id] < order[list[j].id] })
	return list
}

// locAdapterCandidates is adapterCandidates(): every usable address of an
// adapter that is up.
func locAdapterCandidates(list []appstate.Interface) []locCandidate {
	var out []locCandidate
	for _, a := range list {
		if !a.Up || a.Loopback {
			continue
		}
		for _, raw := range a.Addresses {
			h, ok := parseLocHost(strings.SplitN(raw, "/", 2)[0])
			if !ok || h.wildcard || h.loopback || h.linkLocal && !h.scoped || h.family == 0 {
				continue
			}
			name := a.Description
			if name == "" {
				name = a.Name
			}
			if c, ok := locClean(name, 250); ok && c != "" {
				name = c
			} else {
				name = "Network adapter"
			}
			out = append(out, locCandidate{host: h.value, label: name + " · " + h.value})
		}
	}
	return out
}

// showLocations is show(): the Copy transfer location dialog.
func showLocations(s *Shell, x *ui.Ctx, in locInput) {
	snap, err := locCapture(in)
	if err != nil {
		s.Toast(err.Error(), "error")
		return
	}
	if x == nil {
		return
	}
	desc := "Local disk path; not a network share or remote filename."
	switch snap.scope {
	case "server":
		desc = "Configured server snapshot — not listening."
		if snap.running {
			desc = "Listening server snapshot."
		}
	case "remote":
		desc = "Remote location snapshot; copying does not connect or transfer."
	}
	body := ui.VBox(10, para(desc, 12, ui.ToneText))
	if snap.protocol != "" {
		mode := strings.ToUpper(snap.protocol)
		if snap.protocol == "ftp" {
			mode = "FTP · " + map[string]string{"plain": "Plain FTP (unencrypted)", "explicit": "Explicit FTPS (TLS)", "implicit": "Implicit FTPS (TLS)"}[snap.security]
			if snap.security != "plain" {
				mode += ". Configure this TLS mode in the client; no ambiguous FTPS URL is offered."
			} else if snap.scope == "remote" {
				mode += ". Remote FTP URL path rules vary; use the exact remote path with your client."
			}
		}
		body.Children = append(body.Children, para(mode, 11, ui.ToneMuted))
	}
	if snap.loopback {
		body.Children = append(body.Children, ui.Notice("warn", "Loopback address: usable on this computer only, not from another device.", ui.ToneWarn))
	}
	rows := ui.VBox(6)
	selected := ""
	var render func()
	render = func() {
		rows.Children = nil
		for _, r := range locValues(snap, selected) {
			r := r
			value := r.value
			if value == "" {
				value = "(server root)"
			}
			v := ui.Text(value, 12, ui.WeightNormal, ui.ToneText)
			v.Mono, v.Wrap = true, true
			col := ui.VBox(2, bold(r.label, 12), v)
			col.Grow = 1
			copyB := smallBtn("Copy", "", ui.BtnGhost, func() {
				x.Host.SetClipboardText(r.value)
				s.Toast("Copied "+strings.ToLower(r.label)+".", "success")
			})
			copyB.Label = "Copy " + strings.ToLower(r.label)
			row := styled(ui.AxisRow, 8, func(t ui.Theme) ui.Style {
				return ui.Style{Padding: ui.Sym(8, 0), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
			}, col, copyB)
			row.Align = ui.AlignCenter
			rows.Children = append(rows.Children, row)
		}
		s.Relayout(x)
	}
	if snap.wildcard {
		opts := []ui.Option{{Value: "", Text: "Choose an active adapter address…"}}
		for _, c := range snap.candidates {
			opts = append(opts, ui.Option{Value: c.host, Text: c.label})
		}
		sel := ui.NewSelect(opts, "", func(v string) { selected = v; render() })
		sel.Label = "Network address to copy"
		hint := "The wildcard listener is not a device destination. Choose the interface your equipment can reach; firewall and routing availability are not verified."
		if len(snap.candidates) == 0 {
			hint += " No suitable active adapter address is available."
		}
		body.Children = append(body.Children, ui.Field("Network address to copy", sel, ""), para(hint, 11, ui.ToneMuted))
	}
	render()
	body.Children = append(body.Children, rows, para("Network locations and remote filenames are not Windows UNC shares or local disk paths. URLs encode filename characters; literal paths do not. No username, password, key or token is included.", 11, ui.ToneMuted))
	var d *ui.Dialog
	closeB := ui.NewButton("Close", "", ui.BtnGhost, func() { d.Close() })
	d = ui.NewDialog("Copy transfer location", body, closeB)
	d.Wide = true
	d.Show(x)
}
