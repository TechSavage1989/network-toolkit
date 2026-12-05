package tools

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var reOctet = regexp.MustCompile(`^\d{1,3}$`)

// ipToNum is index.html's ipToNum.
func ipToNum(v string) (uint32, error) {
	parts := strings.Split(strings.TrimSpace(v), ".")
	if len(parts) != 4 {
		return 0, errors.New("Enter a valid IPv4 address.")
	}
	var n uint32
	for _, p := range parts {
		if !reOctet.MatchString(p) {
			return 0, errors.New("Enter a valid IPv4 address.")
		}
		x, _ := strconv.Atoi(p)
		if x > 255 {
			return 0, errors.New("Enter a valid IPv4 address.")
		}
		n = n<<8 | uint32(x)
	}
	return n, nil
}

func numToIp(n uint32) string {
	return strconv.Itoa(int(n>>24)) + "." + strconv.Itoa(int(n>>16&255)) + "." + strconv.Itoa(int(n>>8&255)) + "." + strconv.Itoa(int(n&255))
}

func maskOf(prefix int) uint32 {
	if prefix <= 0 {
		return 0
	}
	return ^uint32(0) << (32 - prefix)
}

// subnet is parseSubnet's answer.
type subnet struct {
	IP, Mask, Network, Wildcard, Broadcast, First, Last uint32
	Prefix                                              int
	Total, Usable                                       float64
}

var rePrefix = regexp.MustCompile(`^\d{1,2}$`)

func parseSubnet(v string) (subnet, error) {
	split := strings.Split(strings.TrimSpace(v), "/")
	if len(split) != 2 || !rePrefix.MatchString(split[1]) {
		return subnet{}, errors.New("Enter an IPv4 address with a prefix, such as 192.168.10.25/24.")
	}
	prefix, _ := strconv.Atoi(split[1])
	if prefix > 32 {
		return subnet{}, errors.New("The IPv4 prefix must be from 0 to 32.")
	}
	ip, err := ipToNum(split[0])
	if err != nil {
		return subnet{}, err
	}
	s := subnet{IP: ip, Prefix: prefix, Mask: maskOf(prefix)}
	s.Network = ip & s.Mask
	s.Wildcard = ^s.Mask
	s.Broadcast = s.Network | s.Wildcard
	s.Total = float64(uint64(1) << (32 - prefix))
	s.Usable = s.Total - 2
	s.First, s.Last = s.Network+1, s.Broadcast-1
	if prefix >= 31 {
		s.Usable, s.First, s.Last = s.Total, s.Network, s.Broadcast
	}
	return s, nil
}

func classifyIP(n uint32) string {
	in := func(base string, p int) bool {
		b, _ := ipToNum(base)
		return n&maskOf(p) == b
	}
	switch {
	case n == 0:
		return "Unspecified"
	case n == 0xffffffff:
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

var reMaskParts = regexp.MustCompile(`^(\d{1,3}(?:\.\d{1,3}){3})/(\d{1,2})$`)

// ipv4MaskParts splits "a.b.c.d/p" into the address, prefix and full mask.
func ipv4MaskParts(v string) (addr string, prefix int, mask string, ok bool) {
	m := reMaskParts.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return
	}
	p, _ := strconv.Atoi(m[2])
	if p > 32 {
		return
	}
	return m[1], p, numToIp(maskOf(p)), true
}

func addressWithMask(v string) string {
	if a, p, m, ok := ipv4MaskParts(v); ok {
		return a + " mask " + m + " (/" + strconv.Itoa(p) + ")"
	}
	return v
}

func addressCopyValue(v string) string {
	if a, _, m, ok := ipv4MaskParts(v); ok {
		return a + " " + m
	}
	return v
}
