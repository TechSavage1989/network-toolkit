package tools

import (
	"encoding/json"
	"net/netip"
	"sort"
	"strings"

	"networktoolkit/internal/nativeui/appstate"
)

// Diagnostic source selection: a port of web/assets/source-interface.js.
// state.diagnosticSource is {interfaceIndex, interfaceName,
// interfaceDescription, address, family} or null for Automatic routing.

var sourceToolSet = map[string]bool{"quick": true, "ping": true, "trace": true, "tcp": true, "monitor": true, "http": true, "tls": true, "discover": true, "identify": true, "dns": true}

type diagSource struct {
	InterfaceIndex       int    `json:"interfaceIndex"`
	InterfaceName        string `json:"interfaceName"`
	InterfaceDescription string `json:"interfaceDescription"`
	Address              string `json:"address"`
	Family               string `json:"family"`
}

func (s *diagSource) key() string {
	if s == nil {
		return ""
	}
	b, _ := json.Marshal([]any{s.InterfaceIndex, s.InterfaceName, s.Address})
	return string(b)
}

// sourceAddress is addressInfo: a usable unicast address and its family.
func sourceAddress(v string) (string, string, bool) {
	a := strings.Split(strings.TrimSpace(v), "/")[0]
	if strings.HasPrefix(a, "[") && strings.HasSuffix(a, "]") {
		a = a[1 : len(a)-1]
	}
	if a == "" || len(a) > 200 {
		return "", "", false
	}
	if parts := strings.Split(a, "."); len(parts) == 4 {
		ok := true
		var o [4]int
		for i, p := range parts {
			if len(p) < 1 || len(p) > 3 {
				ok = false
				break
			}
			n := 0
			for _, c := range p {
				if c < '0' || c > '9' {
					ok = false
				}
				n = n*10 + int(c-'0')
			}
			if n > 255 {
				ok = false
			}
			o[i] = n
		}
		if ok {
			if o == [4]int{} || o[0] >= 224 {
				return "", "", false
			}
			return itoa(o[0]) + "." + itoa(o[1]) + "." + itoa(o[2]) + "." + itoa(o[3]), "ipv4", true
		}
	}
	zone := strings.Split(a, "%")
	if len(zone) > 2 || len(zone) == 2 && zone[1] == "" {
		return "", "", false
	}
	ip, err := netip.ParseAddr(zone[0])
	if err != nil || !ip.Is6() || ip.Is4In6() && false {
		return "", "", false
	}
	bare := strings.ToLower(ip.String())
	if bare == "::" || strings.HasPrefix(bare, "ff") || !strings.Contains(bare, ":") {
		return "", "", false
	}
	if len(zone) == 2 {
		bare += "%" + zone[1]
	}
	return bare, "ipv6", true
}

func sourceChoices(ifs []appstate.Interface) []*diagSource {
	var out []*diagSource
	seen := map[string]bool{}
	for i := range ifs {
		a := &ifs[i]
		if !a.Up || a.Index <= 0 {
			continue
		}
		details, _ := a.Raw["addressDetails"].([]any)
		for _, raw := range a.Addresses {
			addr, fam, ok := sourceAddress(raw)
			if !ok {
				continue
			}
			bad := false
			for _, d := range details {
				m, _ := d.(map[string]any)
				da := firstString(m, "address", "ip", "cidr")
				if x, _, ok := sourceAddress(da); ok && strings.Split(x, "%")[0] == strings.Split(addr, "%")[0] {
					st := strings.ToLower(scalarString(m["dadState"], m["state"]))
					bad = st == "invalid" || st == "tentative" || st == "duplicate" || st == "0" || st == "1" || st == "2"
					break
				}
			}
			if bad {
				continue
			}
			s := &diagSource{InterfaceIndex: a.Index, InterfaceName: clip(strings.TrimSpace(a.Name), 512), InterfaceDescription: clip(strings.TrimSpace(a.Description), 1024), Address: addr, Family: fam}
			if seen[s.key()] {
				continue
			}
			seen[s.key()] = true
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if c := naturalCompare(a.InterfaceName, b.InterfaceName); c != 0 {
			return c < 0
		}
		if a.InterfaceIndex != b.InterfaceIndex {
			return a.InterfaceIndex < b.InterfaceIndex
		}
		if a.Family != b.Family {
			return a.Family < b.Family
		}
		return naturalCompare(a.Address, b.Address) < 0
	})
	return out
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func scalarString(vals ...any) string {
	for _, v := range vals {
		if v != nil {
			return scalar(v)
		}
	}
	return ""
}

func sourceAdapterLabel(s *diagSource) string {
	name := strings.TrimSpace(s.InterfaceName)
	if name == "" {
		name = "Interface " + itoa(s.InterfaceIndex)
	}
	d := strings.TrimSpace(s.InterfaceDescription)
	if d != "" && !strings.EqualFold(d, name) {
		name += " - " + d
	}
	return name
}

func sourceChoiceLabel(s *diagSource) string {
	fam := "IPv4"
	if s.Family == "ipv6" {
		fam = "IPv6"
	}
	return sourceAdapterLabel(s) + " | " + s.Address + " (" + fam + ")"
}

// diagnosticSource reads state.diagnosticSource through normalize.
func (e *env) diagnosticSource() *diagSource {
	var raw map[string]any
	if !e.app.State.Get("diagnosticSource", &raw) || raw == nil {
		return nil
	}
	idx, ok := raw["interfaceIndex"].(float64)
	addr, _ := raw["address"].(string)
	a, fam, ok2 := sourceAddress(addr)
	if !ok || idx != float64(int(idx)) || idx <= 0 || idx > 0xffffffff || !ok2 {
		return nil
	}
	name, _ := raw["interfaceName"].(string)
	desc, _ := raw["interfaceDescription"].(string)
	return &diagSource{InterfaceIndex: int(idx), InterfaceName: clip(strings.TrimSpace(name), 512), InterfaceDescription: clip(strings.TrimSpace(desc), 1024), Address: a, Family: fam}
}

// sourceValidation is validation(tool): why the chosen source cannot run.
func (e *env) sourceValidation(tool string, subnet bool) string {
	if !sourceToolSet[tool] {
		return ""
	}
	s := e.diagnosticSource()
	if s == nil {
		return ""
	}
	var sel *diagSource
	for _, c := range sourceChoices(e.app.System.Interfaces) {
		if c.key() == s.key() {
			sel = c
		}
	}
	if sel == nil {
		return "The selected source is unavailable. Refresh adapters, choose an available source, or select Automatic routing."
	}
	if (tool == "discover" || tool == "identify" || subnet) && sel.Family != "ipv4" {
		return "This IPv4 scan needs an IPv4 source. Choose an IPv4 address or Automatic routing."
	}
	return ""
}

func (e *env) sourceSummary() string {
	s := e.diagnosticSource()
	if s == nil {
		return "Automatic routing"
	}
	name := strings.TrimSpace(s.InterfaceName)
	if name == "" {
		name = "Interface " + itoa(s.InterfaceIndex)
	}
	return name + " / " + s.Address
}

func (e *env) sourceRequestOptions(tool string, into map[string]any) {
	s := e.diagnosticSource()
	if !sourceToolSet[tool] || s == nil {
		return
	}
	into["sourceInterfaceIndex"] = s.InterfaceIndex
	into["sourceInterfaceName"] = s.InterfaceName
	into["sourceAddress"] = s.Address
}
