package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func localRoutes() map[string]any {
	r := overviewRoutes()
	pfx := 24.0
	r["/api/local-tools/ip"] = map[string]any{
		"available": true, "time": "2026-11-02T09:00:00.000Z",
		"adapters": []any{map[string]any{
			"id": "{6F1D2A3B-0000-4000-8000-000000000001}", "index": 7, "name": "Ethernet", "description": "Example Gigabit Network Adapter",
			"status": "Up", "adminStatus": "enabled", "revision": "r1", "editable": true, "adminEditable": true,
			"dhcp": false, "dnsAutomatic": false,
			"addresses":  []any{map[string]any{"address": "192.0.2.60", "prefixLength": pfx}},
			"gateways":   []any{"192.0.2.1"},
			"dnsServers": []any{"192.0.2.53", "192.0.2.54"},
			"mac":        "00:00:5E:00:53:60",
		}},
	}
	r["/api/local-tools/wifi"] = map[string]any{
		"available": true, "time": "2026-11-02T09:00:00.000Z",
		"interfaces": []any{map[string]any{
			"id": "{6F1D2A3B-0000-4000-8000-000000000002}", "description": "Example Wireless Adapter", "state": "connected",
			"current": map[string]any{"profileName": "Example-Office", "ssid": "Example-Office", "authentication": "WPA2-Personal", "encryption": "AES", "signalQuality": 82},
			"profiles": []any{
				map[string]any{"name": "Example-Office", "ssid": "Example-Office", "authentication": "WPA2-Personal", "encryption": "AES", "scope": "all_users", "keyKind": "passphrase", "canReveal": true, "current": true},
				map[string]any{"name": "Example-Guest", "ssid": "Example-Guest", "authentication": "Open", "encryption": "None", "scope": "all_users", "keyKind": "none"},
			},
		}},
	}
	return r
}

func TestLocalNetworkIPConfiguration(t *testing.T) {
	nativeuitest.LoadIcons(t)
	resetLocalState()
	h := newSVGHarness(t, fakeEngine(t, localRoutes()))
	h.shell.Show("local")
	words := []string{"IP configuration", "Routing table", "Hosts file", "Current configuration", "Example Gigabit Network Adapter",
		"255.255.255.0 (/24)", "192.0.2.53, 192.0.2.54", "Edit IPv4 settings", "No changes", "Prefix /24 uses subnet mask 255.255.255.0.",
		"Network actions", "Restart adapter", "Reset Winsock"}
	h.pump(func() bool {
		p := h.painted()
		for _, w := range words {
			if !strings.Contains(p, w) {
				return false
			}
		}
		return true
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "local-ipconfig")
}

func TestLocalNetworkWifiProfiles(t *testing.T) {
	nativeuitest.LoadIcons(t)
	resetLocalState()
	h := newSVGHarness(t, fakeEngine(t, localRoutes()))
	h.shell.Show("local")
	h.pump(func() bool { return strings.Contains(h.painted(), "Current configuration") })
	h.shell.Show("overview")
	_ = h.shell // switch tabs through state as the tab buttons do
	envOf(h.shell).app.State.Set("localTab", "wifi")
	h.shell.Show("local")
	words := []string{"Wi-Fi connections and saved profiles", "Current connections", "Example-Office", "Connected", "82% signal",
		"Saved Wi-Fi profiles", "2 saved profil", "Currently connected", "Wi-Fi passphrase", "Hidden", "Show"}
	h.pump(func() bool {
		p := h.painted()
		for _, w := range words {
			if !strings.Contains(p, w) {
				return false
			}
		}
		return true
	})
	if strings.Contains(h.painted(), "secret") {
		t.Fatal("no key may be read without a click")
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "local-wifi")
}

func TestIPConfigurationValidation(t *testing.T) {
	pfx := 24.0
	a := &ipAdapter{ID: "x", Editable: true, Revision: "r", Addresses: []ipAddress{{"192.0.2.60", &pfx}}, Gateways: []string{"192.0.2.1"}, DNSServers: []string{"192.0.2.53"}}
	ipConf.drafts = map[string]*ipDraft{}
	if ipDirty(a) {
		t.Fatal("an untouched draft is not dirty")
	}
	d := ipDraftOf(a)
	d.Subnet = "/24"
	if ipDirty(a) {
		t.Fatal("/24 equals 255.255.255.0")
	}
	for _, c := range []struct{ subnet, err string }{
		{"255.0.255.0", "The subnet mask must contain contiguous network bits."},
		{"33", "Enter a subnet prefix from 1 to 32, or a contiguous subnet mask such as 255.255.255.0."},
	} {
		if _, err := ipPrefixValue(c.subnet); err == nil || err.Error() != c.err {
			t.Fatalf("%s: %v", c.subnet, err)
		}
	}
	d.Address = "192.0.2.255"
	if _, err := validateIPConfiguration(a); err == nil || !strings.Contains(err.Error(), "broadcast") {
		t.Fatalf("broadcast: %v", err)
	}
	d.Address, d.DNSText = "192.0.2.61", "192.0.2.53, 192.0.2.53\n192.0.2.54"
	req, err := validateIPConfiguration(a)
	if err != nil {
		t.Fatal(err)
	}
	if got := req["dnsServers"].([]string); len(got) != 2 || req["prefixLength"] != 24 || req["revision"] != "r" {
		t.Fatalf("request %v", req)
	}
}

func resetLocalState() {
	ipConf.snapshot, ipConf.loading, ipConf.attempted, ipConf.operation, ipConf.err = nil, false, false, nil, ""
	ipConf.drafts = map[string]*ipDraft{}
	wifiState.snapshot, wifiState.loading, wifiState.attempted = nil, false, false
	wifiView = "profiles"
}

func TestLocalNetworkRoutingTable(t *testing.T) {
	nativeuitest.LoadIcons(t)
	resetLocalState()
	job := map[string]any{"id": "local-routes", "tool": "routes", "target": "", "status": "completed",
		"started": "2026-11-02T09:00:00.000Z", "finished": "2026-11-02T09:00:01.000Z", "options": map[string]any{},
		"result": map[string]any{"summary": "3 routes", "data": map[string]any{
			"routes": []any{
				map[string]any{"destination": "0.0.0.0/0", "gateway": "192.0.2.1", "interface": "Ethernet", "metric": 25},
				map[string]any{"destination": "192.0.2.0/24", "gateway": "On-link", "interface": "Ethernet", "metric": 281},
				map[string]any{"destination": "2001:db8::/64", "gateway": "On-link", "interface": "Ethernet", "metric": 281},
			},
			"sections": []any{map[string]any{"title": "route print", "success": true, "time": "2026-11-02T09:00:01.000Z", "output": "IPv4 Route Table\n0.0.0.0  0.0.0.0  192.0.2.1  192.0.2.60  25"}},
		}}}
	r := diagRoutes(job)
	r["/api/state"].(map[string]any)["localTab"] = "routes"
	h := newSVGHarness(t, fakeEngine(t, r))
	h.shell.Show("local")
	words := []string{"Read the local IPv4 and IPv6 routing tables.", "Refresh routing table", "Scan network", "0.0.0.0/0", "2001:db8::/64", "route print"}
	h.pump(func() bool {
		p := h.painted()
		for _, w := range words {
			if !strings.Contains(p, w) {
				return false
			}
		}
		return true
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "local-routes")
}
