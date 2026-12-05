package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestNetworkUtilitiesPages(t *testing.T) {
	cases := []struct {
		name, tab string
		seed      map[string]any
		open      bool
		words     []string
	}{
		{"utilities-subnet", "subnet", map[string]any{"subnetInput": "192.0.2.77/26", "subnetCompare": "192.0.2.100"}, false,
			[]string{"Reset layout", "IPv4 subnet", "MAC formatter", "IPv4 subnet calculator", "Use local subnet",
				"Possible networks", "All 4 possible /26 networks for 192.0.2.*", "Subnet details", "192.0.2.64/26", "192.0.2.127",
				"Class C (historical)", "255.255.255.0 /24", "Documentation", "11111111.11111111.11111111.11000000",
				"192.0.2.100 belongs to 192.0.2.64/26.", "Split into smaller subnets", "Divide 192.0.2.64/26 into up to 256 smaller ranges"}},
		{"utilities-subnet-open", "subnet", map[string]any{"subnetInput": "198.51.100.9/29", "subnetCompare": "198.51.100.40"}, true,
			[]string{"32 possible networks", "198.51.100.8", "Current subnet", "198.51.100.40 does not belong to 198.51.100.8/29.",
				"Smaller subnet prefix", "198.51.100.8/30"}},
		{"utilities-bandwidth", "bandwidth", map[string]any{"bandwidth": map[string]any{"size": 25, "sizeUnit": "GiB", "rate": 500, "rateUnit": "Mbps", "overhead": 10}}, false,
			[]string{"Transfer time estimate", "Estimated duration", "7 min 57 sec", "26,843,545,600 bytes", "450 Mbps", "56.25 MB/s"}},
		{"utilities-mac", "mac", map[string]any{"macInput": "00:00:5E:00:53:01\n0200.5e00.5302\n00-00-5E-00-53-01\nnot-a-mac\n01:00:5E:00:00:FB"}, false,
			[]string{"MAC address list", "Formatted addresses", "5 entries · 4 valid · 1 invalid · 1 duplicate", "Copy valid list",
				"00-00-5E-00-53-01", "0200.5e00.5302", "Invalid", "Wake on LAN"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			subnetPlanState.open, subnetPlanState.splitOpen, subnetPlanState.filter, subnetPlanState.split = c.open, c.open, "", 0
			h := newSVGHarness(t, fakeEngine(t, overviewRoutes()))
			e := envOf(h.shell)
			e.app.State.Set("utilityTab", c.tab)
			for k, v := range c.seed {
				e.app.State.Set(k, v)
			}
			h.shell.Show("subnet")
			var missing []string
			defer func() {
				if t.Failed() {
					t.Logf("missing %q", missing)
				}
			}()
			h.pump(func() bool {
				p := h.painted()
				missing = nil
				for _, w := range c.words {
					if !strings.Contains(p, w) {
						missing = append(missing, w)
					}
				}
				return len(missing) == 0
			})
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, c.name)
			if c.open {
				h.ui.Resize(ui.Size{W: 1280, H: 1500})
				h.ui.Layout()
				nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 1500}, c.name+"-tall")
			}
		})
	}
}

func TestBandwidthDuration(t *testing.T) {
	for secs, want := range map[float64]string{12.345: "12.35 seconds", 125: "2 min 5 sec", 7322: "2 hr 2 min", 90000: "1 days 1 hr"} {
		if got := bandwidthDuration(secs); got != want {
			t.Errorf("%v: %q, want %q", secs, got, want)
		}
	}
}
