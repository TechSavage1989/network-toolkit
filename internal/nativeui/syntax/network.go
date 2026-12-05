package syntax

import (
	"errors"
	"strings"
)

// The network configuration languages of web/assets/network-config-language.js
// (NTKNetworkConfig): recognition (NetworkDetect, SettingsExport) and the
// lexical display (paint), ported line for line. Never a parser: nothing is
// evaluated, decoded or changed.

// NetworkLanguages are the vendor languages, in the page's order.
var NetworkLanguages = []Language{
	{"network-aruba-cx", "Aruba AOS-CX config"}, {"network-aruba-switch", "ArubaOS-Switch / ProCurve config"},
	{"network-comware", "HPE / H3C Comware config"}, {"network-fortios", "Fortinet FortiOS config"},
	{"network-sonicos", "SonicWall SonicOS CLI config"}, {"network-sonicos-exp", "SonicWall SonicOS settings export"},
	{"network-panos-set", "Palo Alto PAN-OS set config"}, {"network-panos-xml", "Palo Alto PAN-OS XML config"},
	{"network-cisco-ios", "Cisco IOS / IOS-XE config"}, {"network-cisco-nxos", "Cisco NX-OS config"},
	{"network-cisco-asa", "Cisco ASA config"},
}

const (
	exportSpans = 200000
	maxDetect   = 65536
	maxPaint    = 1000000
	maxSpans    = 100000
	maxHTML     = 8 * 1024 * 1024
	limitPaint  = "Network syntax display is limited to 1,000,000 characters; the complete source remains editable as plain text."
	limitBudget = "Network syntax display exceeded its token/HTML budget; the complete source remains editable as plain text."
)

// IsNetwork reports a language painted by the network lexer.
func IsNetwork(id string) bool {
	if id == "network" {
		return true
	}
	for _, l := range NetworkLanguages {
		if l.ID == id {
			return true
		}
	}
	return false
}

func mustRe(src, flags string) *regex {
	r, err := compile(src, flags)
	if err != nil {
		panic(src + ": " + err.Error())
	}
	return r
}

func (re *regex) test(s []rune) bool { return re.execAll(s, 0) != nil }

var errBudgetSpans = errors.New("budget")

// painter collects spans and charges the page's HTML budget.
type painter struct {
	out      []Span
	at       int
	chars    int
	spans    int
	maxSpans int
}

func (p *painter) charge(chars, spans int) {
	p.chars += chars
	p.spans += spans
	if p.chars > maxHTML || p.spans > p.maxSpans {
		panic(errBudgetSpans)
	}
}

func escapedLen(s []rune) int {
	n := len(s)
	for _, c := range s {
		switch c {
		case '&':
			n += 4
		case '<', '>':
			n += 3
		case '"':
			n += 5
		}
	}
	return n
}

func (p *painter) plain(s []rune) {
	p.charge(escapedLen(s), 0)
	p.at += units(s)
}

// raw is text the page adds without escape() (end of line, indents).
func (p *painter) raw(s []rune) { p.at += units(s) }

func (p *painter) span(kind string, s []rune) {
	if len(s) == 0 {
		return
	}
	p.charge(21+len(kind)+7, 1)
	p.charge(escapedLen(s), 0)
	n := units(s)
	p.out = appendSpan(p.out, Span{p.at, p.at + n, kind})
	p.at += n
}

// lines walks physical lines without normalizing CRLF, CR or anything else.
func lines(text []rune, visit func(line, eol []rune)) {
	at := 0
	for at < len(text) {
		end := at
		for end < len(text) && text[end] != '\r' && text[end] != '\n' {
			end++
		}
		next := end
		if next < len(text) && text[next] == '\r' {
			next++
		}
		if next < len(text) && text[next] == '\n' {
			next++
		}
		visit(text[at:end], text[end:next])
		at = next
	}
}

func quoteEnd(s []rune, start int, quote rune) int {
	for i := start; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == quote {
			return i + 1
		}
	}
	return -1
}

var (
	reBanner    = mustRe(`^\s*banner\s+(?:motd|login|exec)\s+(\^.|[^\s])([\s\S]*)$`, "i")
	reCommentLn = mustRe(`^\s*[!#;]`, "")
	reWordChar  = mustRe(`[\w]`, "")
)

func bannerStart(line []rune) []rune {
	m := reBanner.execAll(line, 0)
	if m == nil {
		return nil
	}
	delim, rest := line[m[2]:m[3]], line[m[4]:m[5]]
	if strings.Contains(string(rest), string(delim)) {
		return nil
	}
	return delim
}

func isQuote(c rune) bool { return c == '"' || c == '\'' }

func shape(text []rune) [][]rune {
	var rows [][]rune
	var quote rune
	var banner []rune
	lines(text, func(line, _ []rune) {
		if banner != nil {
			if strings.Contains(string(line), string(banner)) {
				banner = nil
			}
			return
		}
		if quote != 0 {
			if quoteEnd(line, 0, quote) < 0 {
				return
			}
			quote = 0
			return
		}
		banner = bannerStart(line)
		if banner != nil {
			return
		}
		if reCommentLn.test(line) {
			rows = append(rows, line)
			return
		}
		var safe []rune
		at := 0
		for i := 0; i < len(line); i++ {
			if !isQuote(line[i]) || i > 0 && reWordChar.test(line[i-1:i]) {
				continue
			}
			safe = append(safe, line[at:i]...)
			end := quoteEnd(line, i+1, line[i])
			if end < 0 {
				quote = line[i]
				at = len(line)
				break
			}
			safe = append(safe, ' ')
			i = end - 1
			at = end
		}
		safe = append(safe, line[at:]...)
		rows = append(rows, safe)
	})
	return rows
}

var (
	exportPair = mustRe(`^[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*=`, "")
	exportJoin = mustRe(`&(?=[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*=)`, "")
	exportMark = []struct {
		name string
		re   *regex
	}{
		{"checksumVersion", mustRe(`^checksumVersion=\d`, "")}, {"shortProdName", mustRe(`^shortProdName=`, "")},
		{"sonicOsApi", mustRe(`^sonicOsApi[A-Za-z]*=`, "")}, {"passwordUniqueNum", mustRe(`^passwordUniqueNum=`, "")},
		{"addrObj", mustRe(`^addrObj[A-Za-z]*_\d+=`, "")}, {"addro", mustRe(`^addro_[A-Za-z]+_\d+=`, "")},
		{"svcObj", mustRe(`^svcObj[A-Za-z]*_\d+=`, "")}, {"so", mustRe(`^so_[A-Za-z]+_\d+=`, "")},
		{"zoneObj", mustRe(`^zoneObj[A-Za-z]*_\d+=`, "")}, {"schedObj", mustRe(`^schedObj[A-Za-z]*_\d+=`, "")},
		{"userObj", mustRe(`^userObj[A-Za-z]*_\d+=`, "")}, {"adminObj", mustRe(`^adminObj[A-Za-z]*=`, "")},
		{"policy", mustRe(`^policy(?:Src|Dst|Action|Svc)[A-Za-z]*_\d+=`, "")}, {"iface", mustRe(`^iface_[a-z]+_\d+=`, "")},
		{"logEvt", mustRe(`^logEvt[A-Za-z]*_\d+=`, "")}, {"pnac", mustRe(`^pnac[A-Za-z]+_\d+=`, "")},
	}
	reIndexTail = mustRe(`(?:_\d+)+$`, "")
	reControl   = mustRe(`[\x00-\x08\x0e-\x1f]`, "")
)

// split is String.prototype.split with a regular expression (no groups).
func split(s []rune, re *regex) [][]rune {
	var out [][]rune
	at := 0
	for from := 0; from < len(s); {
		m := re.execAll(s, from)
		if m == nil {
			break
		}
		if m[1] == m[0] {
			from = m[0] + 1
			continue
		}
		out = append(out, s[at:m[0]])
		at, from = m[1], m[1]
	}
	return append(out, s[at:])
}

func exportRows(head []rune) [][]rune {
	var rows [][]rune
	lines(head, func(line, _ []rune) {
		if strings.TrimSpace(string(line)) != "" {
			rows = append(rows, line)
		}
	})
	if len(rows) < 8 {
		var all [][]rune
		for _, r := range rows {
			all = append(all, split(r, exportJoin)...)
		}
		rows = all
	}
	return rows
}

// SettingsExport is settingsExport: "network-sonicos-exp" for a decoded
// SonicOS settings export, whatever the file is called.
func SettingsExport(text string) string { return settingsExport([]rune(text)) }

func settingsExport(text []rune) string {
	start := 0
	if len(text) > 0 && text[0] == 0xFEFF {
		start = 1
	}
	at := start
	for at < len(text) && strings.ContainsRune(" \t\r\n", text[at]) {
		at++
	}
	if len(text) == 0 || !exportPair.test(text[at:min(len(text), at+256)]) {
		return ""
	}
	head := text[start:min(len(text), maxDetect)]
	if reControl.test(head) {
		return ""
	}
	rows := exportRows(head)
	if len(text) > maxDetect && len(rows) > 1 {
		rows = rows[:len(rows)-1]
	}
	if len(rows) < 8 {
		return ""
	}
	pairs := 0
	found, keys := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		if !exportPair.test(row) {
			continue
		}
		pairs++
		for _, mk := range exportMark {
			if mk.re.test(row) {
				found[mk.name] = true
				if len(keys) < 4 {
					key := row[:indexRune(row, '=')]
					if m := reIndexTail.execAll(key, 0); m != nil {
						key = key[:m[0]]
					}
					keys[string(key)] = true
				}
				break
			}
		}
	}
	if float64(pairs) >= float64(len(rows))*0.95 && (len(found) >= 2 || len(keys) >= 4) {
		return "network-sonicos-exp"
	}
	return ""
}

func indexRune(s []rune, c rune) int {
	for i, x := range s {
		if x == c {
			return i
		}
	}
	return -1
}

var (
	exportSecret   = mustRe(`(?:(?<!by)pass(?:word|wd|phrase)?|secret|psk|(?:shared|priv|auth|crypt|totp|access|api|pre)key|community|token)(?:_\d+)*$`, "i")
	exportNumber   = mustRe(`^(?:-?\d+(?:\.\d+)*(?:\/\d+)?|0x[0-9a-f]+|#[0-9a-f]{3,8}|(?=[0-9a-f]*:)[0-9a-f:.]*(?:\/\d+)?|-?\d+(?:[,-]\d+)+)$`, "i")
	exportSwitch   = mustRe(`^(?:on|off|true|false|yes|no|enabled?|disabled?)$`, "i")
	exportEscapes  = mustRe(`(?:%[0-9a-f]{2})+`, "i")
	exportPairFull = mustRe(`^([A-Za-z][A-Za-z0-9]*(?:_[A-Za-z][A-Za-z0-9]*)*)((?:_\d+)*)(=)([\s\S]*)$`, "")
	exportIndex    = mustRe(`(_)(\d+)`, "")
)

func (p *painter) exportValue(value []rune, secret bool) {
	if len(value) == 0 {
		return
	}
	if secret {
		p.span("string", value)
		return
	}
	if exportNumber.test(value) {
		p.span("number", value)
		return
	}
	if exportSwitch.test(value) {
		p.span("keyword", value)
		return
	}
	at := 0
	for from := 0; ; {
		m := exportEscapes.execAll(value, from)
		if m == nil {
			break
		}
		p.span("string", value[at:m[0]])
		p.span("punctuation", value[m[0]:m[1]])
		at, from = m[1], m[1]
	}
	p.span("string", value[at:])
}

func (p *painter) exportPair(part []rune) {
	m := exportPairFull.execAll(part, 0)
	if m == nil {
		p.plain(part)
		return
	}
	key, index, value := part[m[2]:m[3]], part[m[4]:m[5]], part[m[8]:m[9]]
	p.span("property", key)
	at := 0
	for from := 0; ; {
		x := exportIndex.execAll(index, from)
		if x == nil {
			break
		}
		p.plain(index[at:x[0]])
		p.plain(index[x[2]:x[3]])
		p.span("number", index[x[4]:x[5]])
		at, from = x[1], x[1]
	}
	p.charge(1, 0)
	p.raw(part[m[6]:m[7]])
	p.exportValue(value, exportSecret.test(key))
}

func (p *painter) exportHighlight(text []rune) {
	lines(text, func(line, eol []rune) {
		p.charge(len(eol), 0)
		for i, part := range split(line, exportJoin) {
			if i > 0 {
				p.charge(5, 0)
				p.raw([]rune{'&'})
			}
			p.exportPair(part)
		}
		p.raw(eol)
	})
}

var (
	reHas        = func(src string) *regex { return mustRe(src, "i") }
	dVersionCX   = reHas(`^\s*!\s*Version\s+(?:ArubaOS-CX|AOS-CX)\s+(?:[a-z]{1,5}\.)?\d`)
	dProCurve    = reHas(`^\s*;[^\r\n]*(?:ProCurve|ArubaOS-Switch|Configuration Editor)[^\r\n]*(?:release|Configuration Editor)`)
	dFortiVer    = reHas(`^\s*#config-version=(?:FGT|FGVM|FG[0-9]|FortiGate)`)
	dASA         = reHas(`^\s*ASA Version\s+\d`)
	dNXOS        = reHas(`^\s*(?:!\s*)?(?:Cisco )?NX-?OS(?:\s+Software,?\s+|\s*:\s*|\s+)Version\s+\d`)
	dNXOSBoot    = reHas(`^\s*boot\s+nxos\s+\S+`)
	dSonicFw     = reHas(`^\s*firmware-version\s+`)
	dSonicObj    = reHas(`^\s*(?:address-(?:object|group)\s+ipv[46]|nat-policy|access-rule\s+ipv[46])\b`)
	dSysname     = reHas(`^\s*sysname\s+\S+`)
	dComwareVer  = reHas(`^\s*(?:version\s+\d+\.\d+[^\r\n]*\b(?:Release|Test)\b|port\s+link-mode\s+(?:bridge|route))`)
	dComwareEnd  = reHas(`^\s*(?:#\s*$|return\s*$|interface\s+(?:GigabitEthernet|Bridge-Aggregation))`)
	dCXIface     = reHas(`^\s*interface\s+\d+\/\d+\/\d+\s*$`)
	dCXVlan      = reHas(`^\s*vlan\s+(?:access|trunk (?:allowed|native))\b`)
	dCXRouting   = reHas(`^\s*(?:no\s+)?routing\s*$`)
	dSwVlan      = reHas(`^\s*vlan\s+\d+\s*$`)
	dSwTagged    = reHas(`^\s*(?:un)?tagged\s+[a-z]?\d[\d,a-z/-]*\s*$`)
	dSwOther     = reHas(`^\s*(?:name\s+|timesync\s+|snmp-server\s+|spanning-tree\s*)`)
	dFgConfig    = reHas(`^\s*config\s+(?:system|firewall|router|vpn|vdom|antivirus|webfilter)\s+\S+`)
	dFgSet       = reHas(`^\s*set\s+\S+\s+`)
	dFgEnd       = reHas(`^\s*end\s*$`)
	dFgEdit      = reHas(`^\s*edit\s+`)
	dFgNext      = reHas(`^\s*next\s*$`)
	dFgAnyConfig = reHas(`^\s*config\s+`)
	dPanSet      = reHas(`^\s*set\s+(deviceconfig|mgt-config|rulebase|network|zone|shared|vsys)\s+\S+`)
	dXMLStrip    = mustRe(`<!--[\s\S]*?(?:-->|$)|<!\[CDATA\[[\s\S]*?(?:\]\]>|$)`, "")
	dXMLConfig   = reHas(`^\s*(?:<\?xml[^>]*>\s*)?<config\b`)
	dXMLDevices  = reHas(`<devices[\s/>]`)
	dXMLDevCfg   = reHas(`<deviceconfig[\s/>]`)
	dXMLOther    = reHas(`<(?:vsys|mgt-config|network)[\s/>]`)
	dIOSVer      = reHas(`^\s*(?:version\s+\d+\.\d+|!\s*Cisco IOS)`)
	dIOSIface    = reHas(`^\s*interface\s+(?:GigabitEthernet|FastEthernet|TenGigabitEthernet|TwentyFiveGigE|HundredGigE|Vlan)\s*\d`)
	dIOSOther    = reHas(`^\s*(?:switchport\s+(?:mode|access|trunk)|line\s+(?:vty|con)|service\s+timestamps)\b`)
	dIOSHeader   = reHas(`^\s*config-file-header\b`)
	dFamilies    = []*regex{reHas(`^\s*interface\s+\S+`), reHas(`^\s*(?:switchport\s+(?:mode|access|trunk)|vlan\s+\d+)`), reHas(`^\s*(?:hostname|sysname)\s+\S+`), reHas(`^\s*(?:ip\s+(?:address|route|routing)|snmp-server|spanning-tree)\b`)}
)

// replaceAll is String.prototype.replace with a global expression and a
// fixed replacement.
func replaceAll(s []rune, re *regex, with string) []rune {
	var out []rune
	at := 0
	for from := 0; from <= len(s); {
		m := re.execAll(s, from)
		if m == nil {
			break
		}
		out = append(out, s[at:m[0]]...)
		out = append(out, []rune(with)...)
		at = m[1]
		from = m[1]
		if m[1] == m[0] {
			if m[0] < len(s) {
				out = append(out, s[m[0]])
			}
			at, from = m[0]+1, m[0]+1
		}
	}
	if at < len(s) {
		out = append(out, s[at:]...)
	}
	return out
}

// NetworkDetect is NTKNetworkConfig.detect: a vendor language, "network"
// for configuration-like text of no single vendor, or "".
func NetworkDetect(text string) string { return networkDetect([]rune(text)) }

func networkDetect(text []rune) string {
	if len(text) == 0 {
		return ""
	}
	head := text[:min(len(text), maxDetect)]
	if len(head) > 0 && head[0] == 0xFEFF {
		head = head[1:]
	}
	if reControl.test(head) {
		return ""
	}
	if id := settingsExport(text); id != "" {
		return id
	}
	rows := shape(head)
	has := func(re *regex) bool {
		for _, r := range rows {
			if re.test(r) {
				return true
			}
		}
		return false
	}
	count := func(re *regex) int {
		n := 0
		for _, r := range rows {
			if re.test(r) {
				n++
			}
		}
		return n
	}
	hits := map[string]bool{}
	var order []string
	hit := func(id string) {
		if !hits[id] {
			hits[id] = true
			order = append(order, id)
		}
	}
	if has(dVersionCX) {
		hit("network-aruba-cx")
	}
	if has(dProCurve) {
		hit("network-aruba-switch")
	}
	if has(dFortiVer) {
		hit("network-fortios")
	}
	if has(dASA) {
		hit("network-cisco-asa")
	}
	if has(dNXOS) || has(dNXOSBoot) {
		hit("network-cisco-nxos")
	}
	if has(dSonicFw) && has(dSonicObj) {
		hit("network-sonicos")
	}
	if has(dSysname) && has(dComwareVer) && has(dComwareEnd) {
		hit("network-comware")
	}
	var commands [][]rune
	for _, r := range rows {
		if !reCommentLn.test(r) {
			commands = append(commands, r)
		}
	}
	cmd := func(re *regex) bool {
		for _, r := range commands {
			if re.test(r) {
				return true
			}
		}
		return false
	}
	if cmd(dCXIface) && cmd(dCXVlan) && cmd(dCXRouting) {
		hit("network-aruba-cx")
	}
	if cmd(dSwVlan) && cmd(dSwTagged) && cmd(dSwOther) {
		hit("network-aruba-switch")
	}
	if cmd(dFgConfig) && cmd(dFgSet) && cmd(dFgEnd) && (cmd(dFgEdit) && cmd(dFgNext) || count(dFgAnyConfig) > 1) {
		hit("network-fortios")
	}
	pan := map[string]bool{}
	for _, line := range commands {
		if m := dPanSet.execAll(line, 0); m != nil {
			pan[strings.ToLower(string(line[m[2]:m[3]]))] = true
		}
	}
	if len(pan) >= 2 && (pan["deviceconfig"] || pan["mgt-config"] || pan["rulebase"]) {
		hit("network-panos-set")
	}
	xml := replaceAll(head, dXMLStrip, "")
	if dXMLConfig.test(xml) && dXMLDevices.test(xml) && dXMLDevCfg.test(xml) && dXMLOther.test(xml) {
		hit("network-panos-xml")
	}
	if len(hits) == 0 && cmd(dIOSVer) && cmd(dIOSIface) && cmd(dIOSOther) && !cmd(dIOSHeader) {
		hit("network-cisco-ios")
	}
	if len(order) == 1 {
		return order[0]
	}
	if len(order) > 1 {
		return "network"
	}
	n := 0
	for _, f := range dFamilies {
		if cmd(f) {
			n++
		}
	}
	if n >= 3 {
		return "network"
	}
	return ""
}

var starters = map[string]bool{}
var opaqueFields = map[string]bool{}

func init() {
	for _, w := range strings.Fields("interface vlan switchport router hostname sysname ip ipv6 address description alias set unset edit next end config firewall policy route dhcp enable disable exit return save commit no undo permit deny port trunk bridge tagged untagged forbid name snmp-server snmp-agent spanning-tree timesync ntp sntp logging aaa username user password secret key banner version boot feature line access-list access-group object object-group nameif security-level nat service channel-group lacp duplex speed shutdown routing vrf ospf bgp zone deviceconfig mgt-config rulebase network shared vsys address-object address-group service-object service-group nat-policy access-rule firmware-version checksum config-file-header config-file-trailer") {
		starters[w] = true
	}
	for _, w := range strings.Fields("description alias comment comments password passwd secret psksecret private-key pre-shared-key community phash key-string encrypted-password ciphertext") {
		opaqueFields[w] = true
	}
}

type cliState struct {
	quote  rune
	banner []rune
}

func trackQuote(s []rune, st *cliState) {
	for i := 0; i < len(s); i++ {
		if !isQuote(s[i]) || i > 0 && reWordChar.test(s[i-1:i]) {
			continue
		}
		end := quoteEnd(s, i+1, s[i])
		if end < 0 {
			st.quote = s[i]
			return
		}
		i = end - 1
	}
}

var (
	reValues = mustRe(`["']|\b\d+(?:\.\d+){0,3}(?:\/\d+)?\b`, "")
	reStart  = mustRe(`^([\t \uFEFF]*)([\w-]+)([\s\S]*)$`, "")
	reSub    = mustRe(`^(\s+)([\w-]+)([\s\S]*)$`, "")
	reField  = mustRe(`^(\s+)([a-z][\w-]*)([\s\S]*)$`, "i")
	reWords  = mustRe(`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\b[\w-]+\b`, "")
)

var fieldCommands = map[string]bool{"set": true, "unset": true, "config": true, "ip": true, "ipv6": true, "port": true, "switchport": true, "vlan": true, "object": true, "object-group": true, "service": true, "snmp-server": true, "snmp-agent": true}

func (p *painter) values(s []rune, st *cliState) {
	at := 0
	for from := 0; ; {
		m := reValues.execAll(s, from)
		if m == nil {
			break
		}
		p.plain(s[at:m[0]])
		if m[1]-m[0] == 1 && isQuote(s[m[0]]) {
			end := quoteEnd(s, m[0]+1, s[m[0]])
			if end < 0 {
				st.quote = s[m[0]]
				p.span("string", s[m[0]:])
				return
			}
			p.span("string", s[m[0]:end])
			at, from = end, end
		} else {
			p.span("number", s[m[0]:m[1]])
			at, from = m[1], m[1]
		}
	}
	p.plain(s[at:])
}

func (p *painter) cliHighlight(text []rune) {
	st := &cliState{}
	lines(text, func(line, eol []rune) {
		p.charge(len(eol), 0)
		if st.banner != nil {
			p.span("string", line)
			p.raw(eol)
			if strings.Contains(string(line), string(st.banner)) {
				st.banner = nil
			}
			return
		}
		if st.quote != 0 {
			end := quoteEnd(line, 0, st.quote)
			if end < 0 {
				p.span("string", line)
				p.raw(eol)
				return
			}
			p.span("string", line[:end])
			p.plain(line[end:])
			p.raw(eol)
			st.quote = 0
			return
		}
		if reCommentLn.test(line) {
			p.span("comment", line)
			p.raw(eol)
			return
		}
		m := reStart.execAll(line, 0)
		if m == nil || !starters[strings.ToLower(string(line[m[4]:m[5]]))] {
			p.plain(line)
			p.raw(eol)
			return
		}
		p.charge(m[3]-m[2], 0)
		p.raw(line[m[2]:m[3]])
		p.span("keyword", line[m[4]:m[5]])
		rest := line[m[6]:m[7]]
		command := strings.ToLower(string(line[m[4]:m[5]]))
		if command == "banner" {
			st.banner = bannerStart(line)
			p.span("string", rest)
			p.raw(eol)
			return
		}
		if command == "no" || command == "undo" {
			if s := reSub.execAll(rest, 0); s != nil && starters[strings.ToLower(string(rest[s[4]:s[5]]))] {
				p.charge(s[3]-s[2], 0)
				p.raw(rest[s[2]:s[3]])
				p.span("keyword", rest[s[4]:s[5]])
				command = strings.ToLower(string(rest[s[4]:s[5]]))
				rest = rest[s[6]:s[7]]
			}
		}
		if opaqueFields[command] {
			trackQuote(rest, st)
			p.span("string", rest)
			p.raw(eol)
			return
		}
		if fieldCommands[command] {
			if f := reField.execAll(rest, 0); f != nil {
				p.charge(f[3]-f[2], 0)
				p.raw(rest[f[2]:f[3]])
				name := rest[f[4]:f[5]]
				p.span("property", name)
				rest = rest[f[6]:f[7]]
				if opaqueFields[strings.ToLower(string(name))] {
					trackQuote(rest, st)
					p.span("string", rest)
					p.raw(eol)
					return
				}
			}
		}
		opaque := -1
		for from := 0; ; {
			w := reWords.execAll(rest, from)
			if w == nil {
				break
			}
			if opaqueFields[strings.ToLower(string(rest[w[0]:w[1]]))] {
				opaque = w[1]
				break
			}
			from = w[1]
			if w[1] == w[0] {
				from++
			}
		}
		if opaque >= 0 {
			trackQuote(rest[opaque:], st)
			p.values(rest[:opaque], st)
			p.span("string", rest[opaque:])
			p.raw(eol)
			return
		}
		p.values(rest, st)
		p.raw(eol)
	})
}

func runeIndex(s []rune, sub string, from int) int {
	if from > len(s) {
		return -1
	}
	i := strings.Index(string(s[from:]), sub)
	if i < 0 {
		return -1
	}
	return from + len([]rune(string(s[from:])[:i]))
}

func hasPrefixAt(s []rune, at int, prefix string) bool {
	p := []rune(prefix)
	return at+len(p) <= len(s) && string(s[at:at+len(p)]) == prefix
}

var reAttr = mustRe(`"[^"]*"|'[^']*'`, "")

func (p *painter) xmlHighlight(text []rune) {
	at := 0
	for at < len(text) {
		start := indexFrom(text, '<', at)
		if start < 0 {
			p.plain(text[at:])
			break
		}
		p.plain(text[at:start])
		end, kind := 0, "keyword"
		switch {
		case hasPrefixAt(text, start, "<!--"):
			if c := runeIndex(text, "-->", start+4); c < 0 {
				end = len(text)
			} else {
				end = c + 3
			}
			kind = "comment"
		case hasPrefixAt(text, start, "<![CDATA["):
			if c := runeIndex(text, "]]>", start+9); c < 0 {
				end = len(text)
			} else {
				end = c + 3
			}
			kind = "string"
		default:
			var quote rune
			end = start + 1
			for ; end < len(text); end++ {
				ch := text[end]
				if quote != 0 {
					if ch == quote {
						quote = 0
					}
				} else if isQuote(ch) {
					quote = ch
				} else if ch == '>' {
					end++
					break
				}
			}
		}
		tag := text[start:end]
		if kind != "keyword" {
			p.span(kind, tag)
		} else {
			q := 0
			for from := 0; ; {
				a := reAttr.execAll(tag, from)
				if a == nil {
					break
				}
				p.span("keyword", tag[q:a[0]])
				p.span("string", tag[a[0]:a[1]])
				q, from = a[1], a[1]
			}
			p.span("keyword", tag[q:])
		}
		at = end
	}
}

func indexFrom(s []rune, c rune, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// NetworkPaint is NTKNetworkConfig.paint as spans; reason is the page's
// note when the display was limited (then there are no spans).
func NetworkPaint(text, id string) (spans []Span, reason string) {
	r := []rune(text)
	if !IsNetwork(id) {
		return nil, ""
	}
	if len(r) > maxPaint {
		return nil, limitPaint
	}
	p := &painter{maxSpans: maxSpans}
	if id == "network-sonicos-exp" {
		p.maxSpans = exportSpans
	}
	limited := false
	func() {
		defer func() {
			if e := recover(); e != nil {
				if e != errBudgetSpans {
					panic(e)
				}
				limited = true
			}
		}()
		switch id {
		case "network-panos-xml":
			p.xmlHighlight(r)
		case "network-sonicos-exp":
			p.exportHighlight(r)
		default:
			p.cliHighlight(r)
		}
	}()
	if limited {
		return nil, limitBudget
	}
	return p.out, ""
}
