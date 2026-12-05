package tools

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// A Go port of web/assets/subnet-planner.js: IPv4 subnet arithmetic with
// no I/O. Rows are mathematical partitions, not assigned or discovered
// networks; plannerPage builds at most 128 rows and never enumerates a whole
// parent network.

const (
	ipSpace          = uint64(1) << 32
	ipMax            = ipSpace - 1
	plannerPageMax   = 128
	mathematicalNote = "Address counts and ranges are mathematical; they do not establish assignment, availability or reachability."
)

type plannerError struct{ code, msg string }

func (e *plannerError) Error() string { return e.msg }

func pfail(code, msg string) error { return &plannerError{"subnet_" + code, msg} }

// jsWS is JavaScript's \s (and String.prototype.trim's set).
const jsWS = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	rePlannerOctet  = regexp.MustCompile(`^[0-9]{1,3}$`)
	rePlannerPrefix = regexp.MustCompile(`^/?[0-9]{1,2}$`)
	rePlannerInput  = regexp.MustCompile(`^([^` + jsWS + `/]+)(?:[` + jsWS + `]*/[` + jsWS + `]*([^` + jsWS + `/]+)|[ \t]+([^` + jsWS + `/]+))?$`)
)

func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == 0xfeff })
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func plannerIPv4(v string) (uint64, error) {
	if utf16Len(v) > 64 {
		return 0, pfail("address", "Enter a valid IPv4 address.")
	}
	parts := strings.Split(jsTrim(v), ".")
	if len(parts) != 4 {
		return 0, pfail("address", "Enter a valid IPv4 address with four decimal octets.")
	}
	var n uint64
	for _, p := range parts {
		x, _ := strconv.Atoi(p)
		if !rePlannerOctet.MatchString(p) || x > 255 {
			return 0, pfail("address", "Enter a valid IPv4 address with four decimal octets.")
		}
		n = n*256 + uint64(x)
	}
	return n, nil
}

func formatIPv4(n uint64) string {
	return strconv.FormatUint(n>>24&255, 10) + "." + strconv.FormatUint(n>>16&255, 10) + "." +
		strconv.FormatUint(n>>8&255, 10) + "." + strconv.FormatUint(n&255, 10)
}

func plannerPrefix(v string) (int, error) {
	const msg = "Enter a prefix from 0 to 32 or a contiguous IPv4 subnet mask."
	if utf16Len(v) > 64 {
		return 0, pfail("prefix", msg)
	}
	text := jsTrim(v)
	if rePlannerPrefix.MatchString(text) {
		n, _ := strconv.Atoi(strings.TrimPrefix(text, "/"))
		return plannerPrefixNumber(n)
	}
	mask, err := plannerIPv4(text)
	if err != nil {
		return 0, pfail("prefix", msg)
	}
	for p := 0; p <= 32; p++ {
		if mask == ipSpace-uint64(1)<<(32-p) {
			return p, nil
		}
	}
	return 0, pfail("mask", "The subnet mask must have consecutive 1 bits followed by 0 bits.")
}

func plannerPrefixNumber(n int) (int, error) {
	if n < 0 || n > 32 {
		return 0, pfail("prefix", "Choose an IPv4 prefix from 0 to 32.")
	}
	return n, nil
}

// plannedSubnet is subnet()'s answer.
type plannedSubnet struct {
	IP, Mask, Wildcard, Network, Upper, First, Last, Total, Usable uint64
	Prefix                                                         int
	Address, MaskAddress, WildcardAddress, NetworkAddress, CIDR    string
	UpperAddress, BroadcastAddress, FirstAddress, LastAddress      string
	Broadcast                                                      bool // false for /31 and /32
	Kind, Note                                                     string
}

func planSubnet(ip uint64, prefix int) plannedSubnet {
	total := uint64(1) << (32 - prefix)
	network := ip / total * total
	upper := network + total - 1
	wildcard := total - 1
	mask := ipMax - wildcard
	endpoints := prefix >= 31
	first, last, usable := network+1, upper-1, total-2
	if endpoints {
		first, last, usable = network, upper, total
	}
	note := mathematicalNote
	switch prefix {
	case 0:
		note = "A /0 covers the entire IPv4 address space and is the default route. Its upper address, 255.255.255.255, is limited broadcast. The conventional host count does not imply that all addresses can be assigned."
	case 31:
		note = "For an RFC 3021 point-to-point link, both addresses are endpoints and there is no separate directed broadcast. " + mathematicalNote
	case 32:
		note = "A /32 is one host route with no separate broadcast address. " + mathematicalNote
	}
	kind := "subnet"
	if prefix == 32 {
		kind = "host"
	} else if prefix == 31 {
		kind = "point-to-point"
	}
	s := plannedSubnet{IP: ip, Mask: mask, Wildcard: wildcard, Network: network, Upper: upper, First: first, Last: last,
		Total: total, Usable: usable, Prefix: prefix, Address: formatIPv4(ip), MaskAddress: formatIPv4(mask),
		WildcardAddress: formatIPv4(wildcard), NetworkAddress: formatIPv4(network), UpperAddress: formatIPv4(upper),
		FirstAddress: formatIPv4(first), LastAddress: formatIPv4(last), Broadcast: !endpoints, Kind: kind, Note: note}
	s.CIDR = s.NetworkAddress + "/" + strconv.Itoa(prefix)
	if !endpoints {
		s.BroadcastAddress = s.UpperAddress
	}
	return s
}

// plannerCalculate is calculate(input, fallbackPrefix).
func plannerCalculate(input string, fallback int) (plannedSubnet, error) {
	if utf16Len(input) > 96 {
		return plannedSubnet{}, pfail("input", "Enter an IPv4 address, optionally followed by a CIDR prefix or subnet mask.")
	}
	m := rePlannerInput.FindStringSubmatch(jsTrim(input))
	if m == nil {
		return plannedSubnet{}, pfail("input", "Enter an IPv4 address, optionally followed by one CIDR prefix or subnet mask.")
	}
	ip, err := plannerIPv4(m[1])
	if err != nil {
		return plannedSubnet{}, err
	}
	var prefix int
	switch {
	case m[2] != "":
		prefix, err = plannerPrefix(m[2])
	case m[3] != "":
		prefix, err = plannerPrefix(m[3])
	default:
		prefix, err = plannerPrefixNumber(fallback)
	}
	if err != nil {
		return plannedSubnet{}, err
	}
	return planSubnet(ip, prefix), nil
}

// subnetClass is classify()'s answer; DefaultPrefix is -1 for none.
type subnetClass struct {
	Letter, Label, DefaultMask, Range, Purpose, Exception, Note string
	DefaultPrefix                                               int
}

func plannerClassify(ip uint64) subnetClass {
	first := ip / 16777216
	c := subnetClass{DefaultPrefix: -1, Purpose: "Historical unicast format"}
	switch {
	case first < 128:
		c.Letter, c.DefaultPrefix, c.Range = "A", 8, "0.0.0.0 - 127.255.255.255"
	case first < 192:
		c.Letter, c.DefaultPrefix, c.Range = "B", 16, "128.0.0.0 - 191.255.255.255"
	case first < 224:
		c.Letter, c.DefaultPrefix, c.Range = "C", 24, "192.0.0.0 - 223.255.255.255"
	case first < 240:
		c.Letter, c.Range, c.Purpose = "D", "224.0.0.0 - 239.255.255.255", "Multicast"
	default:
		c.Letter, c.Range, c.Purpose = "E", "240.0.0.0 - 255.255.255.255", "Reserved"
	}
	if c.DefaultPrefix < 0 {
		if c.Letter == "D" {
			c.Note = "Class D addresses identify IPv4 multicast groups."
		} else {
			c.Note = "Class E address space is reserved by protocol."
		}
		c.Note += " There is no historical unicast default subnet mask."
	} else {
		c.Note = "Historical Class " + c.Letter + " has a /" + strconv.Itoa(c.DefaultPrefix) + " default mask. CIDR determines the chosen subnet boundaries independently of this class."
		c.DefaultMask = formatIPv4(ipSpace - uint64(1)<<(32-c.DefaultPrefix))
	}
	switch {
	case first == 0:
		c.Exception = "This network"
		if ip == 0 {
			c.Exception = "This host on this network"
		}
		c.Purpose = "Special use"
		c.Note += " The 0.0.0.0/8 range has special this-network semantics; it is not an ordinary assignable Class A network."
	case first == 127:
		c.Exception, c.Purpose = "Loopback", "Special use"
		c.Note += " The entire 127.0.0.0/8 range is loopback, not an ordinary assignable Class A network."
	case ip == ipMax:
		c.Exception, c.Purpose = "Limited broadcast", "Limited broadcast"
		c.Note += " 255.255.255.255 is the limited-broadcast address."
	}
	c.Label = "Class " + c.Letter + " (historical)"
	return c
}

type plannerRow struct {
	plannedSubnet
	Index    uint64
	Selected bool
}

// plannerPlan is page()'s answer for page 1 of up to 128 rows.
type plannerPlan struct {
	Selected, Parent    plannedSubnet
	BasePattern, Filter string
	NetworkCount, Total uint64
	Rows                []plannerRow
	CurrentShown        bool
}

func plannerPage(sel plannedSubnet, filter, sort string, pageSize int) (plannerPlan, error) {
	parentPrefix := 8 * (sel.Prefix / 8)
	parent := planSubnet(sel.IP, parentPrefix)
	count := uint64(1) << (sel.Prefix - parentPrefix)
	if pageSize < 1 {
		pageSize = 1
	}
	if pageSize > plannerPageMax {
		pageSize = plannerPageMax
	}
	if utf16Len(filter) > 96 {
		return plannerPlan{}, pfail("filter", "Filter by one IPv4 address or CIDR network.")
	}
	filter = jsTrim(filter)
	firstIndex, lastIndex := int64(0), int64(count)-1
	if filter != "" {
		m, err := plannerCalculate(filter, 32)
		if err != nil {
			return plannerPlan{}, err
		}
		lower, upper := max(parent.Network, m.Network), min(parent.Upper, m.Upper)
		if lower > upper {
			firstIndex, lastIndex = 0, -1
		} else {
			firstIndex = int64((lower - parent.Network) / sel.Total)
			lastIndex = int64((upper - parent.Network) / sel.Total)
		}
	}
	total := lastIndex - firstIndex + 1
	n := min(int64(pageSize), total)
	selIndex := int64((sel.Network - parent.Network) / sel.Total)
	p := plannerPlan{Selected: sel, Parent: parent, Filter: filter, NetworkCount: count, Total: uint64(total)}
	if parentPrefix%8 != 0 {
		p.BasePattern = parent.CIDR
	} else {
		octets := strings.Split(parent.NetworkAddress, ".")
		for i := parentPrefix / 8; i < 4; i++ {
			octets[i] = "*"
		}
		p.BasePattern = strings.Join(octets, ".")
	}
	for i := int64(0); i < n; i++ {
		idx := firstIndex + i
		if sort == "desc" {
			idx = lastIndex - i
		}
		row := plannerRow{plannedSubnet: planSubnet(parent.Network+uint64(idx)*sel.Total, sel.Prefix), Index: uint64(idx), Selected: idx == selIndex}
		p.CurrentShown = p.CurrentShown || row.Selected
		p.Rows = append(p.Rows, row)
	}
	return p, nil
}

// addressCategory is index.html's classifyIP.
func addressCategory(n uint64) string {
	in := func(base string, p int) bool {
		b, _ := plannerIPv4(base)
		return n&(ipMax-(uint64(1)<<(32-p)-1)) == b
	}
	switch {
	case n == 0:
		return "Unspecified"
	case n == ipMax:
		return "Limited broadcast"
	case in("127.0.0.0", 8):
		return "Loopback"
	case in("169.254.0.0", 16):
		return "Link-local"
	case in("10.0.0.0", 8) || in("172.16.0.0", 12) || in("192.168.0.0", 16):
		return "Private"
	case in("100.64.0.0", 10):
		return "Shared address space (CGNAT)"
	case in("192.0.2.0", 24) || in("198.51.100.0", 24) || in("203.0.113.0", 24):
		return "Documentation"
	case in("198.18.0.0", 15):
		return "Benchmark testing"
	case in("224.0.0.0", 4):
		return "Multicast"
	case in("240.0.0.0", 4):
		return "Reserved"
	case in("0.0.0.0", 8):
		return "This network"
	case in("192.0.0.0", 24):
		return "Special-purpose protocol assignments"
	}
	return "Other unicast (check allocation / routing)"
}
