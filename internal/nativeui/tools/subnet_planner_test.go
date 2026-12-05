package tools

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestSubnetPlannerMatchesThePage checks the Go port against answers of
// web/assets/subnet-planner.js recorded in testdata/subnet-planner.json.
func TestSubnetPlannerMatchesThePage(t *testing.T) {
	b, err := os.ReadFile("testdata/subnet-planner.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []map[string]any
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, want := range cases {
		input := want["input"].(string)
		got := map[string]any{"input": input}
		s, err := plannerCalculate(input, 24)
		if err != nil {
			got["error"] = err.Error()
		} else {
			got["cidr"], got["upper"], got["first"], got["last"] = s.CIDR, s.UpperAddress, s.FirstAddress, s.LastAddress
			got["broadcast"] = nil
			if s.Broadcast {
				got["broadcast"] = s.BroadcastAddress
			}
			got["usable"], got["total"] = float64(s.Usable), float64(s.Total)
			got["mask"], got["wildcard"], got["note"] = s.MaskAddress, s.WildcardAddress, s.Note
			k := plannerClassify(s.IP)
			got["classLabel"], got["classNote"] = k.Label, k.Note
			got["defaultMask"] = nil
			if k.DefaultPrefix >= 0 {
				got["defaultMask"] = k.DefaultMask
			}
			for _, fs := range [][2]string{{"", "asc"}, {"", "desc"}, {"192.0.2.80", "asc"}, {"192.0.0.0/20", "desc"}, {"bad", "asc"}, {"8.8.8.8", "asc"}} {
				key := "page:" + fs[0] + ":" + fs[1]
				p, err := plannerPage(s, fs[0], fs[1], 128)
				if err != nil {
					got[key] = map[string]any{"error": err.Error()}
					continue
				}
				rows := []any{}
				for _, r := range p.Rows {
					c := r.CIDR
					if r.Selected {
						c += "*"
					}
					rows = append(rows, c)
				}
				got[key] = map[string]any{"base": p.BasePattern, "count": float64(p.NetworkCount), "total": float64(p.Total), "rows": rows}
			}
		}
		for k, w := range want {
			if !reflect.DeepEqual(got[k], w) {
				t.Errorf("%q %s: got %v, want %v", input, k, got[k], w)
			}
		}
	}
}

func TestAddressCategory(t *testing.T) {
	for in, want := range map[string]string{"0.0.0.0": "Unspecified", "10.2.3.4": "Private", "172.31.0.1": "Private", "172.32.0.1": "Other unicast (check allocation / routing)",
		"100.127.0.1": "Shared address space (CGNAT)", "198.19.255.1": "Benchmark testing", "192.0.0.9": "Special-purpose protocol assignments", "0.1.2.3": "This network",
		"239.1.1.1": "Multicast", "250.1.1.1": "Reserved", "255.255.255.255": "Limited broadcast", "203.0.113.9": "Documentation"} {
		n, _ := plannerIPv4(in)
		if got := addressCategory(n); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
