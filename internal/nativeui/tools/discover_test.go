package tools

import "testing"

func TestScanScopesMatchThePage(t *testing.T) {
	cases := []struct {
		in       string
		scopes   []string
		hosts    int
		overlaps int
		err      string
	}{
		{in: "192.0.2.0/25", scopes: []string{"192.0.2.0/25"}, hosts: 126},
		{in: "192.0.2.10/255.255.255.0", scopes: []string{"192.0.2.0/24"}, hosts: 254},
		{in: "192.0.2.1 - 20, 192.0.2.5", scopes: []string{"192.0.2.1-192.0.2.20", "192.0.2.5"}, hosts: 20, overlaps: 1},
		{in: "192.0.2.*;192.0.2.0/31", scopes: []string{"192.0.2.0/24", "192.0.2.0/31"}, hosts: 255, overlaps: 1},
		{in: "198.51.100.250-198.51.101.10", scopes: []string{"198.51.100.250-198.51.101.10"}, hosts: 17},
		{in: "  ", err: "Add a local network or enter at least one IPv4 network, host or range."},
		{in: "192.0.2.300", err: `Invalid scope "192.0.2.300": IPv4 octets must be between 0 and 255.`},
		{in: "192.0.2.20-10", err: `Invalid scope "192.0.2.20-10": IPv4 range end must be at or after its start.`},
		{in: "192.0.2.0/255.0.255.0", err: `Invalid scope "192.0.2.0/255.0.255.0": Subnet masks must contain consecutive one bits followed by zero bits.`},
		{in: "192.0.2.0/33", err: `Invalid scope "192.0.2.0/33": IPv4 CIDR prefixes must be between 0 and 32.`},
	}
	for _, c := range cases {
		got, err := parseScopes(c.in)
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%q: error %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if len(got.Scopes) != len(c.scopes) || got.Hosts != c.hosts || got.Overlaps != c.overlaps {
			t.Errorf("%q: %v hosts %d overlaps %d", c.in, got.Scopes, got.Hosts, got.Overlaps)
			continue
		}
		for i := range c.scopes {
			if got.Scopes[i] != c.scopes[i] {
				t.Errorf("%q: scope %d %q, want %q", c.in, i, got.Scopes[i], c.scopes[i])
			}
		}
	}
}

func TestDiscoveryFilterMatchesWholeAddresses(t *testing.T) {
	f := compileDiscoveryFilter(`192.0.2.1, "example imaging" 00-00-5e-00-53-10`)
	if !f.matches([]string{"192.0.2.1"}) {
		t.Error("exact address should match")
	}
	if f.matches([]string{"192.0.2.10"}) {
		t.Error("an address prefix must not match")
	}
	if !f.matches([]string{"x", "Example Imaging"}) {
		t.Error("quoted phrase should match")
	}
	if !f.matches([]string{"00:00:5E:00:53:10"}) {
		t.Error("MAC in another notation should match")
	}
}
