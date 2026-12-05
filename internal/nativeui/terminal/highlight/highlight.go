package highlight

// Device-aware highlighting ("Universal", terminal-highlight.js analyze):
// addresses, MACs, URLs, prompts, interfaces, configuration roles and status words.

import (
	"strconv"
	"strings"
)

// Hit is one colored span of a line, in rune offsets.
type Hit struct {
	Start, End int
	Kind       string
}

// Limits are the page's LIMITS that analysis uses.
var Limits = struct{ Text, Token, Matches, WrapRows, Columns int }{4096, 128, 256, 64, 1000}

// Kinds are the Universal kinds in the page's order, with their labels.
var Kinds = [][2]string{{"address", "IP / CIDR"}, {"mac", "MAC address"}, {"url", "URL / network path"}, {"prompt", "Device prompt"}, {"interface", "Interface label"}, {"command", "Command / config verb"}, {"field", "Setting / field name"}, {"protocol", "Protocol / service"}, {"value", "Mode / named value"}, {"number", "Number / unit"}, {"comment", "Comment / description"}, {"warning", "Warning / pending"}, {"error", "Error / down"}, {"success", "Up / success"}, {"info", "Info / notice"}}

// Marks are the underline style and width of each kind.
var Marks = map[string]struct {
	Style string
	Width int
}{"address": {"solid", 2}, "mac": {"dotted", 2}, "url": {"solid", 1}, "prompt": {"solid", 1}, "interface": {"dashed", 1}, "command": {"solid", 1}, "field": {"dotted", 1}, "protocol": {"dashed", 1}, "value": {"solid", 1}, "number": {"dotted", 1}, "comment": {"dotted", 1}, "warning": {"dashed", 2}, "error": {"double", 3}, "success": {"solid", 2}, "info": {"dotted", 1}}

// Palettes are the Universal colors for the dark and light themes.
var Palettes = map[string]map[string]string{
	"dark":  {"address": "#69c7ff", "mac": "#7ed4d8", "url": "#69c7ff", "prompt": "#c6a6ff", "interface": "#c6a6ff", "command": "#f0a3d0", "field": "#a6b8f8", "protocol": "#e9bd81", "value": "#d0cb93", "number": "#bddf86", "comment": "#9ba7b8", "warning": "#f4c365", "error": "#ff9b9b", "success": "#91d8ae", "info": "#7fd0e8"},
	"light": {"address": "#165aa0", "mac": "#007a79", "url": "#165aa0", "prompt": "#7748a9", "interface": "#7748a9", "command": "#a02678", "field": "#3f55ab", "protocol": "#99501a", "value": "#626300", "number": "#386712", "comment": "#596579", "warning": "#8b5b00", "error": "#a82033", "success": "#177344", "info": "#0b6f8a"},
}

// Palette is the Universal palette with the user's colors.
func Palette(light bool, custom map[string]string) map[string]string {
	base := Palettes["dark"]
	if light {
		base = Palettes["light"]
	}
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for _, k := range Kinds {
		if v := custom[k[0]]; hexColor.MatchString(v) {
			out[k[0]] = strings.ToLower(v)
		}
	}
	return out
}

var commands = wordSet("config configure conf edit set unset append select unselect next end exit quit show sh get diagnose diag execute exec commit rollback delete remove purge move rename copy replace insert activate deactivate annotate wildcard display save write no default")
var fields = wordSet("system global vdom interface interfaces ethernet loopback lag vlan vlans trunk tagged untagged switchport mode access native allowed address addresses ip ipv4 ipv6 netmask gateway subnet network networks route routes router routing routing-options routing-instances protocols protocol family inet inet6 unit description comment comments remark remarks hostname host-name name alias status type allowaccess management mtu speed duplex auto autonegotiation auto-negotiate flow-control vrf vrf-forwarding zone zones firewall policy policies security security-policy security-mode srcintf dstintf srcaddr dstaddr src-zone dst-zone source destination source-address destination-address source-zone destination-zone service services action schedule nat ippool pool poolname logtraffic log-setting log-profile members member group groups port ports port-range src-port dst-port destination-port source-port metric distance priority weight preference nexthop next-hop enable disable shutdown spanning-tree lacp lldp cdp authentication authorization accounting access-list access-group address-object address-group service-object service-group ip-assignment portshield layer2 layer3 link-state link-duplex virtual-router network-object object object-group neighbor peer remote-as local-as autonomous-system as-path route-map prefix-list community advertise redistribute import export import-policy export-policy filter filters term terms from to then vlan-id vlan-trunk vlan-access routing-interface switch-options ethernet-switching encapsulation flexible-vlan-tagging vlan-tagging voice qos rate-limit bandwidth poe vsf vsx stacking stack member-id chassis serial-number location option options dns-server domain-name ntp-server server server-name server-ip username user password secret private-key certificate inspection-profile ssl-ssh-profile utm-status webfilter-profile av-profile ips-sensor application-list internet-service tunnel-interface tunnel-source tunnel-destination aggregate sub-interface parent-interface virtual-wire-pair wildcard-vlan vlan-filter acl rule rules sequence seq ipsec phase1-interface phase2-interface ike-version proposal dhgrp psksecret remote-gw auto-negotiate monitor interval timeout keepalive retries version firmware release build revision enabled disabled state operstate carrier admin-state admin-status link protocol-state table mask ipmask permitted up down static dhcp pppoe physical tunnel aggregate redundant software-switch hard-switch virtual-switch l2bridge l3 ip-forwarding")
var protocols = wordSet("ip ipv4 ipv6 tcp udp icmp icmpv6 icmp6 sctp arp rarp ndp ospf ospfv3 ospf6 bgp rip ripng isis is-is stp rstp mstp pvst rapid-pvst lacp lldp cdp vrrp hsrp dhcp dhcpv6 dns ntp sntp snmp snmpv3 syslog ssh ssh2 telnet http https ftp ftps tftp sftp scp smtp smtps imap imaps pop3 pop3s ldap ldaps radius radius-acct tacacs tacacs+ dot1x 802.1x eap peap tls ssl ike ikev1 ikev2 ipsec esp ah gre gretap vxlan geneve mpls ppp pppoe pppoa pptp l2tp bfd pim igmp mld ripng fgfm fabric ftm ping probe-response netconf restconf")
var values = wordSet("static dynamic manual auto automatic enable disable enabled disabled yes no true false on off physical aggregate redundant tunnel vlan vdom-link loopback virtual-switch hard-switch soft-switch software-switch switch access trunk tagged untagged native-untagged routed transparent wire-mode tap-mode l2bridge l3 full half full-duplex half-duplex up down connected disconnected active inactive accept allow permit deny reject drop all any none always default unicast multicast broadcast passthrough proxy flow flow-based proxy-based server client root lan wan dmz mgmt internal external trusted untrusted local remote standalone primary secondary master backup slave passive")

// ----- Format recognizers ---------------------------------------------------

var octet = mk(`^(?:0|[1-9][0-9]{0,2})$`)

func ipv4(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if !octet.tests(p) {
			return false
		}
		if n, _ := strconv.Atoi(p); n > 255 {
			return false
		}
	}
	return true
}

var (
	zoneID    = mk(`^[A-Za-z0-9_.~-]{1,32}$`)
	hexColons = mki(`^[0-9a-f:]+$`)
	hexGroup  = mki(`^[0-9a-f]{1,4}$`)
)

func ipv6(value string) bool {
	address := value
	if zone := strings.Index(address, "%"); zone != -1 {
		if !zoneID.tests(address[zone+1:]) {
			return false
		}
		address = address[:zone]
	}
	if !strings.Contains(address, ":") || strings.Contains(address, ":::") {
		return false
	}
	if strings.Contains(address, ".") {
		end := strings.LastIndex(address, ":")
		if !ipv4(address[end+1:]) {
			return false
		}
		address = address[:end+1] + "0:0"
	}
	if !hexColons.tests(address) {
		return false
	}
	halves := strings.Split(address, "::")
	if len(halves) > 2 {
		return false
	}
	var groups []string
	for _, half := range halves {
		if half != "" {
			groups = append(groups, strings.Split(half, ":")...)
		}
	}
	for _, g := range groups {
		if !hexGroup.tests(g) {
			return false
		}
	}
	if len(halves) == 2 {
		return len(groups) < 8
	}
	return len(groups) == 8
}

func addressKind(value string) bool {
	pieces := strings.Split(value, "/")
	if len(pieces) > 2 {
		return false
	}
	version := 0
	if ipv4(pieces[0]) {
		version = 4
	} else if ipv6(pieces[0]) {
		version = 6
	}
	if version == 0 {
		return false
	}
	if len(pieces) == 2 {
		limit := 32
		if version == 6 {
			limit = 128
		}
		n, _ := strconv.Atoi(pieces[1])
		if !octet.tests(pieces[1]) || n > limit {
			return false
		}
	}
	return true
}

// IsAddress says whether a value is an IPv4 or IPv6 address, with an optional prefix.
func IsAddress(value string) bool { return addressKind(value) }

var (
	mac1 = mki(`^(?:[0-9a-f]{2}:){5}[0-9a-f]{2}$`)
	mac2 = mki(`^(?:[0-9a-f]{2}-){5}[0-9a-f]{2}$`)
	mac3 = mki(`^(?:[0-9a-f]{4}\.){2}[0-9a-f]{4}$`)
)

func isMAC(value string) bool { return mac1.tests(value) || mac2.tests(value) || mac3.tests(value) }

var (
	iface1 = mki(`^(?:(?:en|wl|ww)(?:o\d+(?:n\d+)?|s\d+(?:f\d+)?(?:d\d+)?|p\d+s\d+(?:f\d+)?(?:d\d+)?|x[0-9a-f]{12})|(?:eth|wlan|wwan|tun|tap|wg|utun|bond|br|virbr|docker|vnet|vmnet|vxlan)\d+|veth[0-9a-f]{4,16})(?:\.\d{1,4})?$`)
	iface2 = mki(`^(?:GigabitEthernet|TenGigabitEthernet|TwentyFiveGigE|FortyGigabitEthernet|HundredGigE|FastEthernet|Ethernet|Eth|Gi|Te|Fa|Fo|Hu)\d+(?:\/\d+){1,3}(?:\.\d{1,4})?$`)
	iface3 = mki(`^(?:TwoGigabitEthernet|FiveGigabitEthernet|AppGigabitEthernet|TwentyFiveGigabitEthernet|Twe|Tw|Fi|Ap|Se|Serial|Cellular|XGigabitEthernet|XGE|10GE|25GE|40GE|100GE|400GE|MEth|M-GigabitEthernet|Ten-GigabitEthernet|FortyGigE|Wlan-GigabitEthernet)\d+(?:\/\d+){1,3}(?:[.:]\d{1,4})?$`)
	iface4 = mk(`^(?:BDI|Dialer|nve|NULL|LoopBack|Eth-Trunk|Vlanif|Bridge-Aggregation|Route-Aggregation|Vlan-interface|Management|mgmt|Ethernet|Et)\d+(?:\/\d+)?(?:\.\d{1,4})?$`)
	iface5 = mki(`^(?:tunnel|loopback|vlan)\.\d{1,4}$|^(?:sfp|sfpplus|sfp28|qsfpplus|qsfp28|combo)\d{1,3}(?:-\d{1,3})?$|^(?:sfp-sfpplus|pppoe-out|l2tp-out|ovpn-out)\d{1,3}$`)
	iface6 = mki(`^(?:(?:ge|xe|et|fe|at|gr|ip|lt|mt|ms)-\d+\/\d+\/\d+(?::\d+)?(?:\.\d+)?|(?:ae|reth|irb|lo|st|em|fxp|vme)(?:\d+)(?:\.\d+)?|(?:Vlan|Loopback|Port-channel|Bundle-Ether|Tunnel|port|lag|trk|ether|bridge)\d+(?:\.\d+)?|X\d+(?::V\d+)?)$`)
	iface7 = mki(`^(?:(?:Po|Vl|Lo|Tu|Null)\d{1,4}(?:\.\d{1,4})?|Port[A-Z](?:\.\d+)?|\d{1,2}\/\d{1,2}\/\d{1,3}(?:[.:]\d+)?|[A-P]\d{1,2}(?:-[A-P]?\d{1,2})?(?:-Trk\d+)?|wan\d*|lan\d*|internal\d*|dmz|mgmt|fortilink|(?:ssl|naf|l2)\.root)$`)
)

func interfaceLabel(value string, contextual bool) bool {
	t := []rune(value)
	for _, re := range []*rx{iface1, iface2, iface3, iface4, iface5, iface6} {
		if re.test(t) {
			return true
		}
	}
	return contextual && iface7.test(t)
}

// ----- Line context ---------------------------------------------------------

type token struct {
	start, end  int
	value, word string
	quoted      bool
}

type span struct{ start, end int }

type context struct {
	tokens                                 []token
	verb, isConfig, namedTable, ifaceTable bool
	comments                               []span
	prompt                                 *span
}

func (c *context) quoted(start, end int) bool {
	for _, t := range c.tokens {
		if t.quoted && start >= t.start && end <= t.end {
			return true
		}
	}
	return false
}

func (c *context) tok(i int) *token {
	if i >= 0 && i < len(c.tokens) {
		return &c.tokens[i]
	}
	return nil
}

var (
	prompt1     = mk(`^\s*(?:[A-Za-z0-9_.:@/~()\[\]-]+(?:\s+\([^()]{1,64}\))?\s*[#>$%]|<[A-Za-z0-9_.-]{1,120}>)(?:\s+|$)`)
	promptNum   = mk(`^\s*[0-9.]+\s*[%$]\s*$`)
	prompt2     = mk(`^\s*[A-Za-z][A-Za-z0-9_.:@/~()-]{1,62}[#>](?=[A-Za-z])`)
	prompt3     = mk(`^\s*(?:PS )?[A-Za-z]:\\[^<>:"|?*\r\n]{0,200}>(?=\s|$|\S)`)
	prompt4     = mk(`^\s*[A-Za-z0-9_.-]{1,64}@[A-Za-z0-9_.-]{1,64} (?:~|\/)[^\s]{0,200} [%#$](?=\s|$)`)
	prompt5     = mk(`^\s*<[A-Za-z][\w.-]{0,63}>(?=(?:display|dis|system-view|sys|save|quit|return|undo|ping|tracert|reset|reboot|interface|screen-length|stelnet|telnet|ssh|sftp|ftp|tftp|copy|delete|dir|more|cd|pwd|super|terminal|debugging|clock|startup|compare|commit|rollback|local-user|user-interface|lldp|patch|upgrade|license|cls|language-mode)(?:\s|$))`)
	prompt6     = mk(`^\s*\[[~*]?[A-Za-z][\w.-]{0,63}(?:-[\w./:-]{1,60})?\](?=[a-z]|\s*$)`)
	notPrompt6  = mki(`^\[[~*]?(?:ok|done|info|warn|warning|error|err|debug|fail|failed|pass|passed|running|stopped|exit|killed|notice|crit|critical|fatal|y\/n|yes|no|\d+)\]`)
	tokenRe     = mk(`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s{}\[\];=]+`)
	tokenTail   = mk(`[,;:]$`)
	digitFirst  = mk(`^\d`)
	rootDirect  = mk(`^(?:interface|interfaces|switchport|vlan|tagged|untagged|trunk|router|ip|ipv6|address-object|object-group|hostname|host-name|description|comment|comments|remark|remarks|shutdown)$`)
	proseWord   = mk(`^(?:the|this|these|those|your|you|we|our|are|is|was|were|will|would|have|has|its|about)$`)
	notField    = mk(`^(?:up|down|to|from|then|all|any|none)$`)
	dashedWord  = mk(`^[a-z][a-z0-9]*-[a-z0-9-]+$`)
	setVerbs    = mk(`^(?:set|unset|append|select|unselect|edit|config|configure|conf)$`)
	showVerbs   = mk(`^(?:show|sh|get|diagnose|diag|display|no|default)$`)
	commentWord = mk(`^(?:description|comment|comments|remark|remarks)$`)
	hasAddrRe   = mki(`(?:^|\s)(?:\d{1,3}\.){3}\d{1,3}(?=\s|up\b|down\b|$)`)
	hasStateRe  = mki(`(?:\b|\d)(?:up|down|connected|notconnect|disabled|err-disabled|active|inactive|FWD|BLK|BKN|LRN|LIS|forwarding|blocking|discarding|learning)(?=\s|$)`)
	tableKind   = mki(`^(?:static|dhcp|pppoe|manual|auto)$`)
	beVerb      = mki(`^(?:is|are|was|were)$`)
	blockOpen   = mk(`^\s*[a-z][a-z0-9-]*(?:\s+[a-z0-9_.-]+)?\s*\{\s*$`)
	commentLine = mk(`^\s*[!#]`)
	setAppend   = mk(`^(?:set|append)$`)
)

func syntaxContext(t []rune) *context {
	var prompt *match
	if m := prompt1.find(t); m != nil && !promptNum.tests(m.str(0)) {
		prompt = m
	}
	for _, re := range []*rx{prompt2, prompt3, prompt4, prompt5} {
		if prompt != nil {
			break
		}
		prompt = re.find(t)
	}
	if prompt == nil {
		if m := prompt6.find(t); m != nil && !notPrompt6.tests(trim(m.str(0))) {
			prompt = m
		}
	}
	offset := 0
	if prompt != nil {
		offset = prompt.size(0)
	}
	c := &context{}
	tokenRe.eachFrom(t, offset, func(m *match) bool {
		if m.index() < offset {
			return true
		}
		raw := m.str(0)
		quoted := strings.HasPrefix(raw, `"`) || strings.HasPrefix(raw, "'")
		value := raw
		if quoted {
			r := []rune(raw)
			value = string(slice(r, 1, len(r)-1))
		} else {
			value = tokenTail.replace(raw)
		}
		if value != "" {
			c.tokens = append(c.tokens, token{m.index(), m.end(), value, strings.ToLower(value), quoted})
		}
		return true
	})
	first, second := c.tok(0), c.tok(1)
	word := func(t *token) string {
		if t == nil {
			return ""
		}
		return t.word
	}
	argument := second != nil && (second.quoted || fields[second.word] || protocols[second.word] || values[second.word] || digitFirst.tests(second.value) || interfaceLabel(second.value, true))
	rootDirective := rootDirect.tests(word(first))
	exactLower := first != nil && first.value == first.word
	proseTail := false
	for _, tk := range c.tokens {
		if !tk.quoted && proseWord.tests(tk.word) {
			proseTail = true
		}
	}
	commandShape := second == nil || ((fields[second.word] && !notField.tests(second.word)) || second.quoted || dashedWord.tests(second.value)) && setVerbs.tests(word(first)) || argument && !values[word(second)] && showVerbs.tests(word(first))
	c.verb = first != nil && !first.quoted && commands[first.word] && (offset > 0 || exactLower && commandShape && !proseTail) && (first.word != "no" || offset > 0 || fields[word(second)])
	field := first != nil && !first.quoted && exactLower && rootDirective && !proseTail && (argument || second == nil && first.word == "shutdown" || commentWord.tests(first.word))
	rest := slice(t, offset, len(t))
	hasAddress := hasAddrRe.test(rest)
	hasState := hasStateRe.test(rest)
	c.namedTable = len(c.tokens) >= 4 && tableKind.tests(c.tokens[1].word) && hasAddress && hasState
	c.ifaceTable = first != nil && hasState && (interfaceLabel(first.value, true) || c.namedTable)
	c.isConfig = c.verb || field && !beVerb.tests(word(second)) || exactLower && fields[word(first)] && blockOpen.test(t)
	if commentLine.test(rest) {
		c.comments = append(c.comments, span{offset, len(t)})
	} else {
		index := 0
		if c.verb && setAppend.tests(first.word) {
			index = 1
		}
		if c.isConfig && commentWord.tests(word(c.tok(index))) && c.tok(index+1) != nil {
			c.comments = append(c.comments, span{c.tok(index + 1).start, len(t)})
		}
	}
	if prompt != nil {
		p := []rune(prompt.str(0))
		s := 0
		for s < len(p) && jsSpace(p[s]) {
			s++
		}
		c.prompt = &span{s, runes(trimEnd(string(p)))}
	}
	return c
}

// replace removes the first match (for patterns anchored at the end).
func (x *rx) replace(s string) string {
	t := []rune(s)
	if m := x.find(t); m != nil {
		return string(t[:m.index()]) + string(t[m.end():])
	}
	return s
}

var (
	versionRe = mki(`\b(?:version|firmware|release|build|revision)\s*[:=]?\s*$`)
	negWord   = mki(`\b(?:no|not|without|zero)\s+$`)
	zeroCount = mki(`(?:^|\s)0\s+(?:(?:input|output|crc|frame|packet)\s+)?$`)
	zeroAfter = mk(`^\s*[:=]\s*0(?=$|[\s,;)}\]])`)
	zeroNext  = mk(`^\s+0(?=$|[\s,;)}\]])`)
)

func versionContext(t []rune, start int) bool { return versionRe.test(slice(t, start-40, start)) }

func negatedOrZero(t []rune, start, end int, table bool) bool {
	before, after := slice(t, start-48, start), slice(t, end, end+28)
	return negWord.test(before) || !table && (zeroCount.test(before) || zeroAfter.test(after) || zeroNext.test(after))
}

var (
	endsSpace  = mk(`\s$`)
	startsGap  = mk(`^(?:\s|$)`)
	stateLabel = mki(`\b(?:state|status|link|protocol|operstate|carrier)\s*(?::|=|is)\s*(?:administratively\s+)?$`)
	changedTo  = mki(`\bchanged state to\s+(?:administratively\s+)?$`)
	isState    = mki(`\bis\s+(?:administratively\s+)?$`)
	adminOnly  = mk(`(?:^|[\s])(?:administratively\s+)$`)
	pairLine   = mki(`^(?:up|down)\/(?:up|down)$`)
	pairBefore = mki(`\b(?:up|down)\/$`)
	pairAfter  = mki(`^\/(?:up|down)\b`)
	listBefore = mk(`[<,]$`)
	listAfter  = mk(`^[,>]`)
	upDown     = mki(`^(?:up|down)$`)
	identChar  = mk(`[A-Za-z0-9_./-]`)
)

func statusContext(t []rune, start, end int, c *context) bool {
	before, after := slice(t, start-100, start), slice(t, end, end+50)
	if blank(before) && blank(after) {
		return true
	}
	if c.ifaceTable && endsSpace.test(before) && startsGap.test(after) {
		return true
	}
	if stateLabel.test(before) || changedTo.test(before) {
		return true
	}
	if first := c.tok(0); first != nil && interfaceLabel(first.value, true) && isState.test(before) {
		return true
	}
	if adminOnly.test(before) {
		return true
	}
	if (c.ifaceTable || pairLine.tests(trim(string(t)))) && (pairBefore.test(before) || pairAfter.test(after)) {
		return true
	}
	return listBefore.test(before) && listAfter.test(after)
}

func stateBoundary(t []rune, start, end int) bool {
	first, last := start, end
	if upDown.test(slice(t, start, end)) {
		if left := pairBefore.find(slice(t, 0, start)); left != nil {
			first = start - left.size(0)
		}
		if right := pairAfter.find(slice(t, end, len(t))); right != nil {
			last = end + right.size(0)
		}
	}
	return identifierBoundary(t, first, last)
}

func identifierBoundary(t []rune, start, end int) bool {
	return !identChar.tests(at(t, start-1)) && !identChar.tests(at(t, end))
}

const urlSchemes = `https?|ftps?|sftp|ssh|scp|smb|cifs|nfs|tftp|rsync|git|ldaps?|telnet|rdp|vnc|wss?|file`

var (
	fileURL    = mki(`^file:\/\/\/[^\s]`)
	authority  = mki(`^(?:` + urlSchemes + `):\/\/([^/?#]+)(?:[/?#]|$)`)
	userInfo   = mk(`^[^@]*@`)
	endpointRe = mk(`^(?:\[([^\]]+)\]|([^:]+))(?::([0-9]{1,5}))?$`)
	digitsDots = mk(`^[0-9.]+$`)
	hostLabel  = mki(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

func hostName(host string) bool {
	if digitsDots.tests(host) {
		return ipv4(host)
	}
	if utf16Len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !hostLabel.tests(label) {
			return false
		}
	}
	return true
}

func urlCandidate(value string) bool {
	if fileURL.tests(value) {
		return utf16Len(value) <= Limits.Text
	}
	a := authority.find([]rune(value))
	if a == nil || utf16Len(value) > Limits.Text {
		return false
	}
	endpoint := userInfo.replace(a.str(1))
	parts := endpointRe.find([]rune(endpoint))
	if parts == nil {
		return false
	}
	if parts.ok(3) {
		if n, _ := strconv.Atoi(parts.str(3)); n > 65535 {
			return false
		}
	}
	if parts.ok(1) {
		return ipv6(parts.str(1))
	}
	return hostName(parts.str(2))
}

var (
	fileSuffix  = mki(`\.(?:txt|log|cfg|conf|config|json|ya?ml|xml|ini|bin|tar|gz|tgz|zip|7z|csv|md|py|js|sh|ps1|bat|exe|dll|iso|img|sql|bak|old|tmp|pdf|html?|png|jpe?g|gif|pcapng|pcap|cap|crt|pem|key|der|msi|deb|rpm)$`)
	uncRe       = mk(`\\\\([A-Za-z0-9][A-Za-z0-9._-]{0,252})(?:@SSL)?(?:@\d{1,5})?((?:\\[^\s\\/:*?"<>|]+)+\\?)`)
	uncBefore   = mk(`[\w\\/]`)
	pathTail    = mk(`[.,;:!?)\]]+$`)
	remotePath  = mk(`(?:[A-Za-z0-9._-]{1,64}@)?((?:\d{1,3}\.){3}\d{1,3}|[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*\.[A-Za-z]{2,63}):\/[^\s"'<>]*`)
	remoteAfter = mk(`[\w@.:/\\-]`)
	dotEnd      = mk(`\.$`)
)

func networkPaths(t []rune, add func(int, int, string)) {
	uncRe.each(t, func(m *match) bool {
		if uncBefore.tests(at(t, m.index()-1)) || !hostName(dotEnd.replace(m.str(1))) {
			return true
		}
		value := pathTail.replace(m.str(0))
		add(m.index(), m.index()+runes(value), "url")
		return true
	})
	remotePath.each(t, func(m *match) bool {
		if remoteAfter.tests(at(t, m.index()-1)) || !hostName(m.str(1)) || fileSuffix.tests(m.str(1)) {
			return true
		}
		value := pathTail.replace(m.str(0))
		add(m.index(), m.index()+runes(value), "url")
		return true
	})
}

var (
	drivePrompt = mk(`^(?:PS )?[A-Za-z]:\\`)
	nameAt      = mk(`^([\[<(]?)([A-Za-z0-9_.-]{1,64}@[A-Za-z0-9_.-]{1,64})`)
	nameView    = mk(`^(\[[~*]?)([A-Za-z][\w.-]{0,63}?)(?=-(?:X?GigabitEthernet|Ethernet|\d+GE|Vlanif|LoopBack|Eth-Trunk|Tunnel|NULL|MEth|vlan|aaa|bgp|ospf|isis|rip|acl|ui|pool|radius|hwtacacs|domain|ip|vpn|route|stp|lldp|user|local|ssh|snmp|ntp|dhcp|qos|traffic|policy|nqa|bfd|mpls|l2vpn|ike|ipsec)|\])`)
	namePlain   = mk(`^((?:[A-Z]{2,4}\/\d+(?:\/[A-Za-z0-9]+)*:)?<?)([A-Za-z][A-Za-z0-9_.-]{0,63})(?=[\s(:#>$%\]]|$)`)
	nameTail    = mk(`[.-]+$`)
)

func promptName(t []rune, prompt *span) *span {
	if prompt == nil {
		return nil
	}
	body := slice(t, prompt.start, prompt.end)
	if drivePrompt.test(body) {
		return nil
	}
	m := nameAt.find(body)
	if m == nil {
		m = nameView.find(body)
	}
	if m == nil {
		m = namePlain.find(body)
	}
	if m == nil || digitsDots.tests(m.str(2)) {
		return nil
	}
	name := nameTail.replace(m.str(2))
	start := prompt.start + m.size(1)
	if name == "" {
		return nil
	}
	return &span{start, start + runes(name)}
}

// Options are the prompt choices of Universal and the rule sets.
type Options struct {
	Prompt       string // "auto" (default), "always" or "off"
	NoPromptRule bool   // promptRule === false
}

func (o Options) mode() string {
	if o.Prompt == "always" || o.Prompt == "off" {
		return o.Prompt
	}
	return "auto"
}

func aroundName(hits []Hit, name *span) []Hit {
	var out []Hit
	for _, h := range hits {
		if h.End <= name.start || h.Start >= name.end {
			out = append(out, h)
			continue
		}
		if h.Start < name.start {
			out = append(out, Hit{h.Start, name.start, h.Kind})
		}
		if h.End > name.end {
			out = append(out, Hit{name.end, h.End, h.Kind})
		}
	}
	return out
}

// Enabled is the Universal rule switches (a missing kind is on).
type Enabled map[string]bool

func (e Enabled) On(kind string) bool {
	for _, k := range Kinds {
		if k[0] == kind {
			v, ok := e[kind]
			return !ok || v
		}
	}
	return false
}

var (
	urlRe        = mki(`\b(?:` + urlSchemes + `):\/\/[^\s<>"']+`)
	urlTail      = mk(`[.,;:!?]+$`)
	urlCloser    = mk(`[)\]}]$`)
	urlBefore    = mk(`[A-Za-z0-9_.:+/-]`)
	candidateRe  = mk(`[A-Za-z0-9_.:%/~\-]+`)
	endpointPort = mk(`^(\d+\.\d+\.\d+\.\d+):(\d{1,5})?$`)
	ifaceFields  = mk(`^(?:interface|interfaces|srcintf|dstintf|members|member|tagged|untagged|trunk|source-interface|parent-interface|tunnel-interface)$`)
	phrasesRe    = mki(`\b(?:permission denied|access denied|authentication (?:failed|failure)|login failed|connection (?:refused|reset|failed|timed out)|request timed out|destination (?:host |network |port )?unreachable|no route to host|host unreachable|network unreachable)\b`)
	phraseLead   = mk(`^\s*(?:%\s*)?$`)
	phraseLabel  = mk(`(?:[:\]]\s*)$`)
	phrasePing   = mki(`^From\s+[0-9a-f:.]+\s+(?:icmp_seq[= ]\d+\s+)?$`)
	labelsRe     = mki(`\b(?:fatal|critical|errors?|warning|warn|failed|failure|success|successful|passed)\b`)
	blankRe      = mk(`^\s*$`)
	labelAfter   = mk(`^\s*[:\])!]`)
	labelOpen    = mk(`[\[(:]\s*$`)
	warnWord     = mk(`^(?:warn|warning)$`)
	goodWord     = mk(`^(?:success|successful|passed)$`)
	statesRe     = mki(`\b(?:administratively down|err-disabled|lower_up|no-carrier|established|listen(?:ing)?|connected|disconnected|unreachable|incomplete|filtered|pending|degraded|dormant|notconnect|forwarding|blocking|discarding|learning|FWD|BLK|BKN|LRN|LIS|active|inactive|up|down|open|closed|ok)\b`)
	goodState    = mk(`^(?:up|lower_up|established|listen|listening|connected|active|open|ok|forwarding|fwd)$`)
	warnState    = mk(`^(?:pending|filtered|incomplete|degraded|dormant|inactive|blocking|discarding|learning|blk|bkn|lrn|lis)$`)
	compactRe    = mki(`((?:\d{1,3}\.){3}\d{1,3})(up|down)(?=\s|$)`)
	httpRe       = mki(`\bHTTP\/(?:1\.[01]|2(?:\.0)?|3(?:\.0)?)\s+([1-5][0-9]{2})(?=\s|$)`)
	syslogRe     = mki(`^(\s*)(<(?:0|[1-9][0-9]{0,2})>1)(?=\s+(?:-|\d{4}-\d{2}-\d{2}T))`)
	statusFields = mki(`(?:^|\s{2,})(Last login|Login time|IPv[46] Address|MAC Address|Link state|Admin state|State|Status|Interface|MTU|Speed|Duplex):(?=\s|$)`)
)

func count(t []rune, set string) int {
	n := 0
	for _, r := range t {
		if strings.ContainsRune(set, r) {
			n++
		}
	}
	return n
}

// Analyze colors one logical line: the shell syntax for PowerShell and cmd
// sessions, a rule set when one is chosen, otherwise Universal.
func Analyze(input, language string, enabled Enabled, ruleset *Matcher, o Options) []Hit {
	if ShellSupported(language) {
		if IsShellPrompt(input, language) {
			return ShellAnalyze(input, language)
		}
		return ShellOutput(input)
	}
	mode := o.mode()
	t := []rune(input)
	if ruleset != nil {
		if len(t) == 0 || utf16Len(input) > Limits.Text {
			return nil
		}
		hits := ruleset.Match(input)
		promptRule := !o.NoPromptRule
		var prompt, name *span
		if promptRule || mode != "auto" {
			prompt = syntaxContext(t).prompt
		}
		if mode != "auto" {
			name = promptName(t, prompt)
		}
		if prompt == nil || !promptRule && name == nil {
			return capHits(hits)
		}
		var own []Hit
		if name != nil {
			kind := "prompt-plain"
			if mode == "always" {
				kind = "prompt-name"
			}
			own = append(own, Hit{name.start, name.end, kind})
		}
		if promptRule && mode != "off" {
			if name != nil {
				if name.start > prompt.start {
					own = append(own, Hit{prompt.start, name.start, "prompt"})
				}
				if prompt.end > name.end {
					own = append(own, Hit{name.end, prompt.end, "prompt"})
				}
			} else {
				own = append(own, Hit{prompt.start, prompt.end, "prompt"})
			}
		}
		around := prompt
		if !promptRule {
			around = name
		}
		out := append(aroundName(hits, around), own...)
		sortHits(out)
		return capHits(out)
	}
	if len(t) == 0 || utf16Len(input) > Limits.Text {
		return nil
	}
	var found []Hit
	add := func(start, end int, kind string) {
		if len(found) >= Limits.Matches || end <= start || overlaps(found, start, end) {
			return
		}
		found = append(found, Hit{start, end, kind})
	}
	syntax := syntaxContext(t)
	for _, c := range syntax.comments {
		add(c.start, c.end, "comment")
	}
	urlRe.each(t, func(m *match) bool {
		value := []rune(urlTail.replace(m.str(0)))
		for urlCloser.test(value) && count(value, ")]}") > count(value, "([{") {
			value = value[:len(value)-1]
		}
		if !urlBefore.tests(at(t, m.index()-1)) && urlCandidate(string(value)) {
			add(m.index(), m.index()+len(value), "url")
		}
		return true
	})
	var name *span
	if mode != "auto" {
		name = promptName(t, syntax.prompt)
	}
	if name != nil {
		kind, rest := "prompt-plain", "prompt-reserved"
		if mode == "always" {
			kind, rest = "prompt-name", "prompt"
		}
		add(name.start, name.end, kind)
		add(syntax.prompt.start, name.start, rest)
		add(name.end, syntax.prompt.end, rest)
	} else if syntax.prompt != nil {
		kind := "prompt"
		if mode == "off" {
			kind = "prompt-reserved"
		}
		add(syntax.prompt.start, syntax.prompt.end, kind)
	}
	networkPaths(t, add)
	universalHighlights(t, syntax, add)
	candidateRe.each(t, func(m *match) bool {
		value := m.str(0)
		if utf16Len(value) > Limits.Token {
			return true
		}
		start := m.index()
		value = trailingDots.ReplaceAllString(value, "")
		if value == "" || versionContext(t, start) {
			return true
		}
		n := runes(value)
		if isMAC(value) {
			add(start, start+n, "mac")
		} else if addressKind(value) {
			add(start, start+n, "address")
		} else if ep := endpointPort.find([]rune(value)); ep != nil && ipv4(ep.str(1)) && (!ep.ok(2) || atoi(ep.str(2)) <= 65535) {
			add(start, start+n, "address")
		} else {
			label := strings.TrimSuffix(value, ":")
			tokenIndex := -1
			for i, tk := range syntax.tokens {
				if start >= tk.start && start < tk.end {
					tokenIndex = i
					break
				}
			}
			previous := ""
			if p := syntax.tok(tokenIndex - 1); p != nil && tokenIndex >= 1 {
				previous = p.word
			}
			contextual := syntax.ifaceTable && tokenIndex == 0 || syntax.isConfig && ifaceFields.tests(previous)
			if interfaceLabel(label, contextual) {
				add(start, start+runes(label), "interface")
			}
		}
		return true
	})
	phrasesRe.each(t, func(m *match) bool {
		before := slice(t, 0, m.index())
		if (phraseLead.test(before) || phraseLabel.test(before) || phrasePing.test(before)) && !syntax.quoted(m.index(), m.end()) && identifierBoundary(t, m.index(), m.end()) && !negatedOrZero(t, m.index(), m.end(), false) {
			add(m.index(), m.end(), "error")
		}
		return true
	})
	labelsRe.each(t, func(m *match) bool {
		start, end := m.index(), m.end()
		if syntax.quoted(start, end) || !identifierBoundary(t, start, end) || negatedOrZero(t, start, end, false) {
			return true
		}
		before, after := slice(t, start-60, start), slice(t, end, end+24)
		if !(blankRe.test(before) && (blank(after) || labelAfter.test(after)) || labelOpen.test(before) && labelAfter.test(after)) {
			return true
		}
		word := strings.ToLower(m.str(0))
		kind := "error"
		if warnWord.tests(word) {
			kind = "warning"
		} else if goodWord.tests(word) {
			kind = "success"
		}
		add(start, end, kind)
		return true
	})
	statesRe.each(t, func(m *match) bool {
		start, end := m.index(), m.end()
		if syntax.quoted(start, end) || !stateBoundary(t, start, end) || negatedOrZero(t, start, end, syntax.ifaceTable) || !statusContext(t, start, end, syntax) {
			return true
		}
		word := strings.ToLower(m.str(0))
		kind := "error"
		if goodState.tests(word) {
			kind = "success"
		} else if warnState.tests(word) {
			kind = "warning"
		}
		add(start, end, kind)
		return true
	})
	if syntax.ifaceTable {
		compactRe.each(t, func(m *match) bool {
			if ipv4(m.str(1)) {
				add(m.index(), m.index()+m.size(1), "address")
				kind := "error"
				if strings.ToLower(m.str(2)) == "up" {
					kind = "success"
				}
				add(m.index()+m.size(1), m.end(), kind)
			}
			return true
		})
	}
	httpRe.each(t, func(m *match) bool {
		status := atoi(m.str(1))
		if status >= 200 && status < 300 {
			add(m.index(), m.end(), "success")
		} else if status >= 400 {
			kind := "warning"
			if status >= 500 {
				kind = "error"
			}
			add(m.index(), m.end(), kind)
		}
		return true
	})
	if s := syslogRe.find(t); s != nil {
		pri := s.str(2)
		priority := atoi(pri[1:strings.Index(pri, ">")])
		if priority <= 191 && priority%8 <= 4 {
			kind := "warning"
			if priority%8 < 4 {
				kind = "error"
			}
			add(s.size(1), s.size(1)+s.size(2), kind)
		}
	}
	syntaxHighlights(t, syntax, &found, add)
	statusFields.each(t, func(m *match) bool {
		start := m.index() + indexRunes(t[m.index():m.end()], m.str(1))
		add(start, start+m.size(1), "field")
		return true
	})
	var out []Hit
	for _, h := range found {
		if enabled.On(h.Kind) || h.Kind == "prompt-name" || h.Kind == "prompt-plain" {
			out = append(out, h)
		}
	}
	sortHits(out)
	return out
}

func capHits(h []Hit) []Hit {
	if len(h) > Limits.Matches {
		return h[:Limits.Matches]
	}
	return h
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// indexRunes is String.prototype.indexOf in runes.
func indexRunes(hay []rune, needle string) int {
	s := string(hay)
	i := strings.Index(s, needle)
	if i < 0 {
		return -1
	}
	return runes(s[:i])
}
