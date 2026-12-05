package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HTML and TXT reports: a port of web/assets/report-export.js (toHTML and
// toText), so the native window writes the same files as the web page.

var exportToolNames = map[string]string{
	"quick": "Device check", "ping": "Ping", "trace": "Trace route", "dns": "DNS lookup",
	"tcp": "TCP ports", "http": "HTTP check", "tls": "TLS certificate",
	"discover": "Network discovery", "monitor": "Monitor", "identify": "Device details",
	"routes": "Routes", "arp": "ARP / neighbors", "connections": "Connections",
	"wifi": "Wi-Fi", "ipconfig": "IP configuration", "wol": "Wake-on-LAN",
}

var exportLabels = map[string]string{
	"time": "Recorded time (local)", "timestamp": "Recorded time (local)", "captured": "Snapshot recorded (local)", "address": "IP address", "hostname": "Hostname", "hostnames": "Hostname aliases",
	"hostnameSource": "Hostname source", "hostnameStatus": "Hostname lookup status",
	"hostnameNote": "Hostname lookup note", "mac": "MAC address", "vendor": "Vendor",
	"rttMs": "RTT (ms)", "latencyMs": "Latency (ms)", "elapsedMs": "Elapsed (ms)",
	"avgMs": "Average RTT (ms)", "minMs": "Minimum RTT (ms)", "maxMs": "Maximum RTT (ms)",
	"jitterMs": "Jitter (ms)", "lossPercent": "Packet loss (%)", "ttl": "TTL",
	"icmpError": "ICMP error", "identityResponded": "Device identity response",
	"cidr": "CIDR", "mtu": "MTU", "pid": "Process ID", "url": "URL",
	"dnsServers": "DNS servers", "interfaceIndex": "Interface index",
	"completedProbes": "Completed probes", "requestedProbes": "Requested probes",
	"notStarted": "Not started", "openPorts": "Open TCP ports",
	"portsRequested": "Requested TCP ports", "scopes": "Scan scopes", "localContext": "Local network context",
	"hosts": "Device results", "samples": "Probe samples", "statistics": "Statistics",
	"records": "DNS records", "hops": "Route hops", "checks": "Checks",
	"descriptionUrl": "Device description URL", "modelSource": "Model source",
	"source": "Recorded diagnostic source", "sourceInterfaceIndex": "Requested source interface index",
	"sourceInterfaceName": "Requested source interface name", "sourceAddress": "Requested source IP",
	"interfaceDescription": "Adapter description", "interfaceName": "Adapter name",
	"nameResolution": "Name resolution", "dnsServer": "DNS server", "resolveHostnames": "Resolve hostnames",
}

var preferredColumns = []string{
	"time", "timestamp", "address", "hostname", "name", "hop", "sequence", "port", "type",
	"status", "state", "success", "value", "detail", "rttMs", "latencyMs",
	"ttl", "service", "mac", "vendor", "destination", "gateway", "interface",
}

var timeKeys = map[string]bool{"time": true, "timestamp": true, "observedAt": true, "recordedAt": true, "snapshotTime": true, "captured": true, "checkedAt": true}

var escReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func esc(s string) string { return escReplacer.Replace(s) }

var (
	reCamelD = regexp.MustCompile(`([a-z\d])([A-Z])`)
	reSeps   = regexp.MustCompile(`[_-]+`)
	reDNS    = regexp.MustCompile(`\bDns\b`)
	reTCP    = regexp.MustCompile(`\bTcp\b`)
	reIP     = regexp.MustCompile(`\bIp\b`)
)

// zoneLabel is local, UTC or the chosen zone's name.
func zoneLabel() string {
	switch {
	case timeZoneMode == "utc":
		return "UTC"
	case timeZoneMode == "named" && timeZone != nil:
		return timeZone.String()
	}
	return "local"
}

func exportTitle(key string) string {
	if timeKeys[key] {
		k := "Recorded time"
		if key == "captured" {
			k = "Snapshot recorded"
		}
		return k + " (" + zoneLabel() + ")"
	}
	if l, ok := exportLabels[key]; ok {
		return l
	}
	s := reCamelD.ReplaceAllString(key, "$1 $2")
	s = reSeps.ReplaceAllString(s, " ")
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	s = reDNS.ReplaceAllString(s, "DNS")
	s = reTCP.ReplaceAllString(s, "TCP")
	return reIP.ReplaceAllString(s, "IP")
}

func statusText(v string) string {
	m := map[string]string{"no_response": "No response", "completed": "Completed", "cancelled": "Cancelled",
		"running": "Running", "queued": "Queued", "failed": "Failed", "error": "Error",
		"success": "Success", "responded": "Responded", "timed_out": "Timed out",
		"timeout": "Timeout", "open": "Open", "closed": "Closed", "refused": "Refused"}
	if s, ok := m[v]; ok {
		return s
	}
	if v == "" {
		v = "Not reported"
	}
	return exportTitle(v)
}

var reMeasure = regexp.MustCompile(`(?i)(?:Ms|Percent|Pct)$`)

// jsNumber is String(number) for the values reports hold.
func jsNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if a := math.Abs(f); a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	return strings.Replace(strings.Replace(s, "e-0", "e-", 1), "e+0", "e+", 1)
}

func exportScalar(v jv, key string) string {
	if timeKeys[key] {
		return exportTimestamp(v)
	}
	switch x := v.(type) {
	case nil:
		return "Not reported"
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return "Not reported"
		}
		if x != math.Trunc(x) && reMeasure.MatchString(key) {
			if math.Abs(x) < 0.001 {
				r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'g', 3, 64), 64)
				return jsNumber(r)
			}
			r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 3, 64), 64)
			return jsNumber(r)
		}
		return jsNumber(x)
	case []jv:
		if len(x) == 0 {
			return "None recorded"
		}
		parts := make([]string, len(x))
		for i, y := range x {
			parts[i] = exportScalar(y, key)
		}
		return strings.Join(parts, ", ")
	case *jobj:
		return "[object Object]"
	case string:
		if key == "status" || key == "state" {
			return statusText(x)
		}
		if x == "" {
			return "Not reported"
		}
		return x
	}
	return fmt.Sprint(v)
}

// exportTimestamp is the recorded time in the chosen zone, then the original.
func exportTimestamp(v jv) string {
	switch x := v.(type) {
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) || math.Abs(x) > 8.64e15 {
			return "Not recorded"
		}
		return formatTime(time.UnixMilli(int64(x)), true, true) + " (" + jsNumber(x) + ")"
	case string:
		t, ok := parseTime(x)
		if !ok || !reISO.MatchString(x) || reZeroTime.MatchString(x) {
			return "Not recorded"
		}
		return formatTime(t, true, true) + " (" + x + ")"
	}
	return "Not recorded"
}

var reZeroTime = regexp.MustCompile(`(?i)^0001-01-01T00:00:00(?:\.0+)?(?:Z|\+00:00)$`)

var reISO = regexp.MustCompile(`(?i)^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$`)

func exportDuration(job jv, exported string) string {
	s, ok1 := parseTime(fieldStr(job, "started"))
	end := fieldStr(job, "finished")
	if end == "" {
		end = exported
	}
	e, ok2 := parseTime(end)
	if !ok1 || !ok2 || e.Before(s) {
		return "Not reported"
	}
	sec := float64(e.UnixMilli()-s.UnixMilli()) / 1000
	if sec < 60 {
		return strconv.FormatFloat(sec, 'f', 1, 64) + " s"
	}
	return itoa(int(sec/60)) + " min " + itoa(int(math.Mod(sec, 60))) + " s"
}

func networkScope(job jv) bool {
	if fieldStr(job, "tool") == "discover" || fieldStr(field(field(job, "result"), "data"), "scope") == "subnet" || fieldStr(field(job, "options"), "scope") == "subnet" {
		return true
	}
	evs, _ := field(job, "events").([]jv)
	for _, ev := range evs {
		if fieldStr(field(ev, "data"), "type") == "subnet-host" {
			return true
		}
	}
	return false
}

func exportJobName(job jv) string {
	tool := fieldStr(job, "tool")
	if tool == "quick" && networkScope(job) {
		return "Network check (previous version)"
	}
	if n, ok := exportToolNames[tool]; ok {
		return n
	}
	return exportTitle(orText(tool, "Diagnostic"))
}

func prettyJSON(v jv) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "This value cannot be represented as JSON."
	}
	return string(b)
}

func badge(v string) string {
	s := strings.ToLower(orText(v, "unknown"))
	tone := "neutral"
	switch s {
	case "completed", "success", "responded", "open", "ok":
		tone = "good"
	case "failed", "error":
		tone = "bad"
	case "running", "queued", "cancelled", "warning", "timeout", "no_response":
		tone = "warn"
	}
	return `<span class="status ` + tone + `">` + esc(statusText(s)) + `</span>`
}

func fieldsHTML(entries [][2]string) string {
	var b strings.Builder
	b.WriteString(`<dl class="fields">`)
	for _, e := range entries {
		b.WriteString(`<div class="field"><dt>` + esc(e[0]) + `</dt><dd>` + esc(e[1]) + `</dd></div>`)
	}
	b.WriteString(`</dl>`)
	return b.String()
}

func tableHTML(headers []string, rows [][]string, classes string) string {
	var body strings.Builder
	for _, r := range rows {
		body.WriteString("<tr>")
		for _, c := range r {
			body.WriteString("<td>" + c + "</td>")
		}
		body.WriteString("</tr>")
	}
	return tableBody(headers, body.String(), classes)
}

func tableBody(headers []string, body, classes string) string {
	var b strings.Builder
	b.WriteString(`<div class="table-scroll" tabindex="0" role="region" aria-label="` + esc(headers[0]+" table") + `"><table`)
	if classes != "" {
		b.WriteString(` class="` + esc(classes) + `"`)
	}
	b.WriteString(`><thead><tr>`)
	for _, h := range headers {
		b.WriteString(`<th scope="col">` + esc(h) + `</th>`)
	}
	b.WriteString(`</tr></thead><tbody>` + body + `</tbody></table></div>`)
	return b.String()
}

func isSimple(v jv) bool {
	if isPrimitive(v) {
		return true
	}
	if a, ok := v.([]jv); ok {
		for _, x := range a {
			if !isPrimitive(x) {
				return false
			}
		}
		return true
	}
	return false
}

func renderValue(v jv, depth int) string {
	if v == nil {
		return `<p class="muted">Not reported.</p>`
	}
	if depth > 10 {
		return `<pre class="raw">` + esc(prettyJSON(v)) + `</pre>`
	}
	if isPrimitive(v) {
		return `<p class="value">` + esc(exportScalar(v, "")) + `</p>`
	}
	if arr, ok := v.([]jv); ok {
		if len(arr) == 0 {
			return `<p class="muted">No entries recorded.</p>`
		}
		allPrim, allRec := true, true
		for _, x := range arr {
			allPrim = allPrim && isPrimitive(x)
			allRec = allRec && isRecord(x)
		}
		if allPrim {
			var b strings.Builder
			b.WriteString(`<ul class="value-list">`)
			for _, x := range arr {
				b.WriteString(`<li>` + esc(exportScalar(x, "")) + `</li>`)
			}
			return b.String() + `</ul>`
		}
		list := func() string {
			var b strings.Builder
			b.WriteString(`<ol class="record-list">`)
			for _, x := range arr {
				b.WriteString(`<li>` + renderValue(x, depth+1) + `</li>`)
			}
			return b.String() + `</ol>`
		}
		if !allRec {
			return list()
		}
		var keys []string
		seen := map[string]bool{}
		for _, x := range arr {
			for _, k := range x.(*jobj).keys {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
		simpleKeys := map[string]bool{}
		var simpleOrder []string
		for _, k := range keys {
			ok := true
			for _, x := range arr {
				if y, has := x.(*jobj).get(k); has && !isSimple(y) {
					ok = false
				}
			}
			if ok {
				simpleKeys[k] = true
				simpleOrder = append(simpleOrder, k)
			}
		}
		var ordered []string
		pref := map[string]bool{}
		for _, k := range preferredColumns {
			pref[k] = true
			if simpleKeys[k] {
				ordered = append(ordered, k)
			}
		}
		for _, k := range simpleOrder {
			if !pref[k] {
				ordered = append(ordered, k)
			}
		}
		if len(ordered) > 6 {
			ordered = ordered[:6]
		}
		if len(ordered) == 0 {
			return list()
		}
		selected := map[string]bool{}
		for _, k := range ordered {
			selected[k] = true
		}
		var rows strings.Builder
		for i, x := range arr {
			o := x.(*jobj)
			rows.WriteString("<tr>")
			for _, k := range ordered {
				y, _ := o.get(k)
				if k == "status" || k == "state" {
					s, _ := y.(string)
					if y != nil && s == "" {
						s = exportScalar(y, "")
					}
					rows.WriteString("<td>" + badge(s) + "</td>")
				} else {
					rows.WriteString("<td>" + esc(exportScalar(y, k)) + "</td>")
				}
			}
			rows.WriteString("</tr>")
			extra := o.without(ordered...)
			if len(extra.keys) > 0 {
				rows.WriteString(`<tr class="expanded-record"><td colspan="` + itoa(len(ordered)) + `"><details class="row-details"><summary>Additional details for entry ` + itoa(i+1) + `</summary><div class="record-detail-body">` + renderValue(extra, depth+1) + `</div></details></td></tr>`)
			}
		}
		heads := make([]string, len(ordered))
		for i, k := range ordered {
			heads[i] = exportTitle(k)
		}
		return tableBody(heads, rows.String(), "")
	}
	o := v.(*jobj)
	if len(o.keys) == 0 {
		return `<p class="muted">No fields recorded.</p>`
	}
	var ordinary [][2]string
	var nested []string
	for _, k := range o.keys {
		x := o.vals[k]
		if s, isStr := x.(string); isPrimitive(x) && !(isStr && (strings.Contains(s, "\n") || len([]rune(s)) > 360)) {
			ordinary = append(ordinary, [2]string{exportTitle(k), exportScalar(x, k)})
		} else {
			nested = append(nested, k)
		}
	}
	var b strings.Builder
	if len(ordinary) > 0 {
		b.WriteString(fieldsHTML(ordinary))
	}
	for _, k := range nested {
		x := o.vals[k]
		b.WriteString(`<section class="data-group"><h4>` + esc(exportTitle(k)) + `</h4>`)
		if s, ok := x.(string); ok {
			b.WriteString(`<pre class="raw">` + esc(s) + `</pre>`)
		} else {
			b.WriteString(renderValue(x, depth+1))
		}
		b.WriteString(`</section>`)
	}
	return b.String()
}

type netSnapshot struct {
	data  *jobj
	hosts []*jobj
}

func ipNumber(v string) (float64, bool) {
	n, err := ipToNum(v)
	return float64(n), err == nil
}

func networkData(job jv) *netSnapshot {
	if !networkScope(job) {
		return nil
	}
	data, _ := field(field(job, "result"), "data").(*jobj)
	if data == nil {
		data = newObj()
	}
	var events []jv
	if evs, ok := field(job, "events").([]jv); ok {
		for _, e := range evs {
			if isRecord(e) {
				events = append(events, e)
			}
		}
	}
	var hosts []*jobj
	if hs, ok := field(data, "hosts").([]jv); ok {
		for _, h := range hs {
			if o, ok := h.(*jobj); ok {
				hosts = append(hosts, o)
			}
		}
	} else {
		var order []string
		by := map[string]*jobj{}
		add := func(h jv) {
			o, ok := h.(*jobj)
			if !ok {
				return
			}
			a, ok := field(o, "address").(string)
			if !ok {
				return
			}
			if _, seen := by[a]; !seen {
				order = append(order, a)
			}
			by[a] = o
		}
		for _, e := range events {
			t := fieldStr(field(e, "data"), "type")
			if t == "host" || t == "subnet-host" {
				add(field(field(e, "data"), "value"))
			}
		}
		switch lh := field(job, "liveHosts").(type) {
		case []jv:
			for _, h := range lh {
				add(h)
			}
		case *jobj:
			for _, k := range lh.keys {
				add(lh.vals[k])
			}
		}
		for _, a := range order {
			hosts = append(hosts, by[a])
		}
	}
	type item struct {
		h *jobj
		i int
	}
	items := make([]item, len(hosts))
	for i, h := range hosts {
		items[i] = item{h, i}
	}
	sort.SliceStable(items, func(a, b int) bool {
		x, okx := ipNumber(fieldStr(items[a].h, "address"))
		y, oky := ipNumber(fieldStr(items[b].h, "address"))
		if okx && oky {
			if x != y {
				return x < y
			}
			return items[a].i < items[b].i
		}
		return naturalCompare(fieldStr(items[a].h, "address"), fieldStr(items[b].h, "address")) < 0
	})
	for i := range items {
		hosts[i] = items[i].h
	}
	merged := newObj()
	for i := len(events) - 1; i >= 0; i-- {
		t := fieldStr(field(events[i], "data"), "type")
		if v, ok := field(field(events[i], "data"), "value").(*jobj); ok && (t == "progress" || t == "subnet-progress") {
			for _, k := range v.keys {
				merged.set(k, v.vals[k])
			}
			break
		}
	}
	for _, k := range data.keys {
		merged.set(k, data.vals[k])
	}
	return &netSnapshot{data: merged, hosts: hosts}
}

func hostName(h *jobj) string {
	if s := fieldStr(h, "hostname"); s != "" {
		return s
	}
	if hs, ok := field(h, "hostnames").([]jv); ok && len(hs) > 0 {
		if s, ok := hs[0].(string); ok && s != "" {
			return s
		}
	}
	return "Not resolved"
}

func hostOutcome(h *jobj) string {
	r, hasR := field(h, "responded").(bool)
	if hasR && r {
		return "Responded"
	}
	if s := fieldStr(h, "status"); s != "" {
		return statusText(s)
	}
	if hasR && !r {
		return "No response"
	}
	if ev, ok := field(h, "evidence").([]jv); ok && len(ev) > 0 {
		return "Response evidence recorded"
	}
	return "Not reported"
}

func renderNetwork(n *netSnapshot) string {
	var rows strings.Builder
	for _, h := range n.hosts {
		lat := "Not measured"
		if l := field(h, "latencyMs"); l != nil {
			lat = exportScalar(l, "latencyMs") + " ms"
		}
		cancelled := ""
		if r, _ := field(h, "responded").(bool); fieldStr(h, "status") == "cancelled" && r {
			cancelled = `<span class="cell-sub">Cancelled after response</span>`
		}
		cells := []string{
			`<strong class="mono">` + esc(orText(fieldStr(h, "address"), "Not reported")) + `</strong>` +
				`<span class="cell-sub">` + esc(hostName(h)) + `</span>` +
				`<span class="cell-sub">` + esc("Recorded ("+zoneLabel()+")") + `: ` + esc(exportTimestamp(field(h, "time"))) + `</span>`,
			esc(hostOutcome(h)) + cancelled,
			esc(exportScalar(field(h, "mac"), "")) + `<span class="cell-sub">` + esc(exportScalar(field(h, "vendor"), "")) + `</span>`,
			esc(lat),
			esc(exportScalar(field(h, "openPorts"), "")),
		}
		rows.WriteString(`<tr data-device-row><td>` + strings.Join(cells, `</td><td>`) + `</td></tr>` +
			`<tr class="expanded-record"><td colspan="5"><details class="row-details"><summary>Device details for ` +
			esc(orText(fieldStr(h, "address"), "this entry")) + `</summary><div class="record-detail-body">` + renderValue(h, 1) + `</div></details></td></tr>`)
	}
	meta := n.data.without("hosts")
	out := `<h3>Device results <span class="count">` + num(float64(len(n.hosts)), 0) + ` recorded</span></h3>` +
		`<p class="section-note">All recorded device rows are included, regardless of the app list filters or page. An unresolved hostname does not establish whether a device responded.</p>`
	if len(n.hosts) > 0 {
		out += tableBody([]string{"IP address / hostname", "Outcome", "MAC address / vendor", "Latency", "Open TCP ports"}, rows.String(), "network-table")
	} else {
		out += `<p class="muted">No device rows were recorded at export.</p>`
	}
	if len(meta.keys) > 0 {
		out += `<details class="supplement"><summary>Scan settings, counts and context</summary>` + renderValue(meta, 0) + `</details>`
	}
	return out
}

func jobSummaryText(job jv) string {
	if s := fieldStr(job, "error"); s != "" {
		return s
	}
	if s := fieldStr(field(job, "result"), "summary"); s != "" {
		return s
	}
	if st := fieldStr(job, "status"); st == "running" || st == "queued" {
		return "This diagnostic was still running when the report was exported."
	}
	return "No summary was recorded."
}

func recordedData(job jv) (jv, bool) {
	if r, ok := field(job, "result").(*jobj); ok {
		if d, has := r.get("data"); has {
			return d, true
		}
	}
	tool := fieldStr(job, "tool")
	stats, ok := field(job, "sampleStatistics").(*jobj)
	if (tool != "ping" && tool != "monitor") || !ok {
		return nil, false
	}
	samples := []jv{}
	evs, _ := field(job, "events").([]jv)
	for _, e := range evs {
		if fieldStr(field(e, "data"), "type") == "sample" {
			samples = append(samples, field(field(e, "data"), "value"))
		}
	}
	out := newObj()
	out.set("statistics", stats)
	if h, ok := field(job, "sampleHistory").(*jobj); ok {
		out.set("history", h)
	}
	out.set("samples", samples)
	out.set("note", "Statistics cover the complete run. This live snapshot contains the latest "+itoa(len(samples))+" retained sample rows.")
	return out, true
}

func activityHTML(job jv) string {
	evs, _ := field(job, "events").([]jv)
	var events []*jobj
	for _, e := range evs {
		if o, ok := e.(*jobj); ok {
			events = append(events, o)
		}
	}
	if len(events) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<details class="supplement activity"><summary>Recorded activity (` + num(float64(len(events)), 0) + ` events)</summary><ol class="activity-list">`)
	for _, e := range events {
		b.WriteString(`<li><div class="event-heading"><time>` + esc(exportTimestamp(field(e, "time"))) + `</time>` + badge(orText(fieldStr(e, "level"), "info")) + `</div><p>` + esc(fieldStr(e, "message")) + `</p>`)
		if d, has := e.get("data"); has {
			b.WriteString(`<details class="event-data"><summary>Event details</summary>` + renderValue(d, 0) + `</details>`)
		}
		b.WriteString(`</li>`)
	}
	b.WriteString(`</ol></details>`)
	return b.String()
}

// ---- Recorded diagnostic source (source-interface.js sourceFields) ----

var sourceTools = map[string]bool{"quick": true, "ping": true, "trace": true, "tcp": true, "monitor": true, "http": true, "tls": true, "discover": true, "identify": true, "dns": true}

func jobSource(job jv) *jobj {
	if s, ok := field(field(field(job, "result"), "data"), "source").(*jobj); ok {
		return s
	}
	evs, _ := field(job, "events").([]jv)
	for i := len(evs) - 1; i >= 0; i-- {
		d := field(evs[i], "data")
		if v, ok := field(d, "value").(*jobj); ok && fieldStr(d, "type") == "source" {
			return v
		}
	}
	opts := field(job, "options")
	_, hasAddr := field(opts, "sourceAddress").(string)
	if o, ok := opts.(*jobj); ok {
		_, a := o.get("sourceAddress")
		_, b := o.get("sourceInterfaceIndex")
		hasAddr = a || b
	}
	if hasAddr {
		s := newObj()
		s.set("mode", "selected")
		s.set("status", "pending")
		s.set("interfaceIndex", field(opts, "sourceInterfaceIndex"))
		s.set("interfaceName", field(opts, "sourceInterfaceName"))
		s.set("address", field(opts, "sourceAddress"))
		s.set("note", "Requested source. Interface validation has not been recorded.")
		return s
	}
	if sourceTools[fieldStr(job, "tool")] {
		s := newObj()
		s.set("mode", "automatic")
		s.set("status", "automatic")
		s.set("nameResolution", "system")
		s.set("note", "The operating system chooses the route and source address. No explicit source was selected.")
		return s
	}
	return nil
}

func sourceFields(job jv) [][2]string {
	s := jobSource(job)
	if s == nil {
		return nil
	}
	txt := func(k string) string { return strings.TrimSpace(fieldStr(s, k)) }
	if fieldStr(s, "mode") == "automatic" {
		return [][2]string{{"Source selection", "Automatic routing"}, {"Source details", orText(fieldStr(s, "note"), "The operating system chooses the route and source address.")}}
	}
	idx := exportScalarPlain(field(s, "interfaceIndex"))
	name := orText(txt("interfaceName"), "Interface "+idx)
	label := name
	if d := txt("interfaceDescription"); d != "" && !strings.EqualFold(d, name) {
		label += " - " + d
	}
	status := fieldStr(s, "status")
	validation := map[string]string{"validated": "Validated before this run", "invalid": "Invalid; no fallback to Automatic", "pending": "Requested; validation not recorded"}[status]
	if validation == "" {
		validation = orText(status, "Not recorded")
	}
	out := [][2]string{{"Source interface", label}, {"Source IP", orText(fieldStr(s, "address"), "Not recorded")}, {"Source validation", validation}}
	if f := exportScalarPlain(field(s, "family")); f != "" {
		out = append(out, [2]string{"Source address family", strings.ToUpper(f)})
	}
	if idx != "" && idx != "0" {
		out = append(out, [2]string{"Interface index", idx})
	}
	if d := fieldStr(s, "dnsServer"); d != "" {
		out = append(out, [2]string{"DNS server", d})
	}
	if n := fieldStr(s, "nameResolution"); n != "" {
		m := map[string]string{"bound_dns": "DNS queries bound to the selected source", "unavailable": "No compatible DNS server is available on this source", "system": "System resolver"}[n]
		out = append(out, [2]string{"Name resolution", orText(m, n)})
	}
	if n := fieldStr(s, "note"); n != "" {
		out = append(out, [2]string{"Source details", n})
	}
	if n := fieldStr(s, "error"); n != "" {
		out = append(out, [2]string{"Source error", n})
	}
	return out
}

func exportScalarPlain(v jv) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return jsNumber(x)
	}
	return fmt.Sprint(v)
}

func timeContext() string {
	zone := zoneLabel()
	clockName := "12-hour"
	if hour24 {
		clockName = "24-hour"
	}
	if zone == "local" {
		zone = "the exporting computer local timezone"
	}
	return zone + " with " + clockName + " clocks"
}

// reportValue reads the report's jobs (objects only) and system.
func reportValue(report jv) (jobs []*jobj, system *jobj) {
	if arr, ok := field(report, "jobs").([]jv); ok {
		for _, j := range arr {
			if o, ok := j.(*jobj); ok {
				jobs = append(jobs, o)
			}
		}
	}
	system, _ = field(report, "system").(*jobj)
	if system == nil {
		system = newObj()
	}
	return
}

// reportHTML is toHTML.
func reportHTML(report jv) string {
	jobs, system := reportValue(report)
	exported := fieldStr(report, "exported")
	heading := orText(fieldStr(report, "label"), "Network diagnostics report")
	completed, running, attention := 0, 0, 0
	for _, j := range jobs {
		switch fieldStr(j, "status") {
		case "completed":
			completed++
		case "running", "queued":
			running++
		case "failed", "error", "cancelled":
			attention++
		}
	}
	summary := `<p class="muted">No diagnostic results were selected.</p>`
	if len(jobs) > 0 {
		var rows [][]string
		for i, j := range jobs {
			rows = append(rows, []string{`<a href="#result-` + itoa(i+1) + `">` + esc(exportJobName(j)) + `</a>`,
				esc(orText(fieldStr(j, "target"), "Local computer")), badge(fieldStr(j, "status")), esc(jobSummaryText(j))})
		}
		summary = tableHTML([]string{"Diagnostic", "Target", "Run status", "Summary"}, rows, "summary-table")
	}
	context := system.without("hostname", "os", "arch")
	var body strings.Builder
	for i, j := range jobs {
		finished := fieldStr(j, "finished")
		if finished == "" {
			finished = exported
		}
		body.WriteString(`<section class="diagnostic" id="result-` + itoa(i+1) + `"><header class="diagnostic-heading"><div><p class="number">Diagnostic ` +
			itoa(i+1) + ` of ` + itoa(len(jobs)) + `</p><h2>` + esc(exportJobName(j)) +
			`</h2><p class="target">` + esc(orText(fieldStr(j, "target"), "Local computer")) + `</p></div>` + badge(fieldStr(j, "status")) + `</header>` +
			fieldsHTML([][2]string{{"Started", exportTimestamp(field(j, "started"))}, {"Finished / snapshot", exportTimestamp(finished)},
				{"Duration", exportDuration(j, exported)}, {"Result status", statusText(fieldStr(j, "status"))}}))
		if sf := sourceFields(j); len(sf) > 0 {
			body.WriteString(`<section class="data-group"><h3>Diagnostic source</h3>` + fieldsHTML(sf) + `</section>`)
		}
		body.WriteString(`<p class="result-summary">` + esc(jobSummaryText(j)) + `</p>`)
		if n := networkData(j); n != nil {
			body.WriteString(renderNetwork(n))
		} else if d, ok := recordedData(j); ok {
			body.WriteString(`<h3>Recorded results</h3>` + renderValue(d, 0))
		} else {
			body.WriteString(`<h3>Recorded results</h3><p class="muted">No structured result data was available. Any recorded activity appears below.</p>`)
		}
		if o, ok := field(j, "options").(*jobj); ok && len(o.keys) > 0 {
			body.WriteString(`<details class="supplement"><summary>Diagnostic options</summary>` + renderValue(o, 0) + `</details>`)
		}
		body.WriteString(activityHTML(j) + `<p class="back-link"><a href="#result-summary">Back to result summary</a></p></section>`)
	}
	computer := esc(orText(fieldStr(system, "hostname"), "Not reported"))
	if os := fieldStr(system, "os"); os != "" {
		computer += " | " + esc(os)
		if a := fieldStr(system, "arch"); a != "" {
			computer += " " + esc(a)
		}
	}
	var cards strings.Builder
	for _, c := range []struct {
		n    int
		name string
	}{{len(jobs), "Selected results"}, {completed, "Completed runs"}, {running, "In-progress snapshots"}, {attention, "Failed / cancelled runs"}} {
		cards.WriteString(`<div class="summary-card"><strong>` + itoa(c.n) + `</strong><span>` + esc(c.name) + `</span></div>`)
	}
	notes := ""
	if n := fieldStr(report, "notes"); n != "" {
		notes = `<section class="report-notes"><h2>Report notes</h2><p>` + esc(n) + `</p></section>`
	}
	ctx := ""
	if len(context.keys) > 0 {
		ctx = `<details class="supplement system-context"><summary>Exporting computer: adapters and system context</summary>` + renderValue(context, 0) + `</details>`
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<meta name="color-scheme" content="light"><title>` + esc(heading) + `</title><style>` + reportStylesheet + `</style></head><body><main>` +
		`<header class="report-header"><p class="eyebrow">Network Toolkit report</p><h1>` + esc(heading) + `</h1><div class="meta"><p>Exported ` + esc(exportTimestamp(exported)) +
		` | Version ` + esc(orText(fieldStr(report, "version"), "Not reported")) + `</p><p>Computer: ` + computer +
		`</p><p>Times use ` + esc(timeContext()) + `, followed by the original recorded instant. This report contains saved observations from the selected diagnostic runs.</p></div>` +
		`<div class="summary-cards">` + cards.String() + `</div>` + notes + `</header>` +
		`<section class="section" id="result-summary"><h2>Result summary</h2>` + summary +
		`<p class="section-note">Run status describes completion of the diagnostic, not the health of every device or service. Select a diagnostic name to jump to its results.</p></section>` +
		body.String() + ctx +
		`<footer class="foot"><p>All recorded rows are exported. App list filters and pagination do not remove report entries. Expand a Details section to inspect additional recorded fields before printing.</p>` +
		`<p>Unanswered probes can result from filtering or rate limiting. Hostnames and neighbor information can be missing or stale. Conventional TCP service labels do not identify an application.</p></footer>` +
		`</main></body></html>`
}

func textValue(v jv, depth int) string {
	indent := strings.Repeat("  ", int(math.Min(float64(depth), 12)))
	if isPrimitive(v) {
		lines := strings.Split(strings.ReplaceAll(exportScalar(v, ""), "\r\n", "\n"), "\n")
		for i := range lines {
			lines[i] = indent + lines[i]
		}
		return strings.Join(lines, "\n")
	}
	if depth > 10 {
		b, _ := json.MarshalIndent(v, "", "  ")
		return indent + string(b)
	}
	if arr, ok := v.([]jv); ok {
		if len(arr) == 0 {
			return indent + "None recorded"
		}
		parts := make([]string, len(arr))
		for i, x := range arr {
			if isPrimitive(x) {
				parts[i] = indent + itoa(i+1) + ". " + exportScalar(x, "")
			} else {
				parts[i] = indent + itoa(i+1) + ".\n" + textValue(x, depth+1)
			}
		}
		return strings.Join(parts, "\n")
	}
	o := v.(*jobj)
	var parts []string
	for _, k := range o.keys {
		x := o.vals[k]
		if isSimple(x) {
			s := strings.ReplaceAll(strings.ReplaceAll(exportScalar(x, k), "\r\n", "\n"), "\n", "\n"+indent+"  ")
			parts = append(parts, indent+exportTitle(k)+": "+s)
		} else {
			parts = append(parts, indent+exportTitle(k)+":\n"+textValue(x, depth+1))
		}
	}
	if len(parts) == 0 {
		return indent + "No fields recorded"
	}
	return strings.Join(parts, "\n")
}

var reControl = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]")

// reportText is toText.
func reportText(report jv) string {
	jobs, system := reportValue(report)
	exported := fieldStr(report, "exported")
	lines := []string{orText(fieldStr(report, "label"), "Network diagnostics list"), "Network Toolkit " + fieldStr(report, "version"),
		"Exported: " + exportTimestamp(exported), "Computer: " + orText(fieldStr(system, "hostname"), "Not reported"),
		"Selected results: " + itoa(len(jobs)), "Times use " + timeContext() + " with original recorded instants. All recorded rows are included.", ""}
	if n := fieldStr(report, "notes"); n != "" {
		lines = append(lines, "NOTES", n, "")
	}
	nl := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\n  ") }
	for i, j := range jobs {
		finished := fieldStr(j, "finished")
		if finished == "" {
			finished = exported
		}
		lines = append(lines, strings.Repeat("=", 64), itoa(i+1)+". "+exportJobName(j),
			"Target: "+nl(orText(fieldStr(j, "target"), "Local computer")), "Status: "+statusText(fieldStr(j, "status")),
			"Started: "+exportTimestamp(field(j, "started")), "Finished / snapshot: "+exportTimestamp(finished),
			"Duration: "+exportDuration(j, exported), "Summary: "+jobSummaryText(j), "")
		if sf := sourceFields(j); len(sf) > 0 {
			lines = append(lines, "DIAGNOSTIC SOURCE")
			for _, f := range sf {
				lines = append(lines, f[0]+": "+nl(f[1]))
			}
			lines = append(lines, "")
		}
		if n := networkData(j); n != nil {
			lines = append(lines, "DEVICE LIST ("+itoa(len(n.hosts))+" recorded)")
			for hi, h := range n.hosts {
				lines = append(lines, itoa(hi+1)+". "+orText(fieldStr(h, "address"), "Not reported")+" | "+hostName(h)+" | "+hostOutcome(h))
				if rest := h.without("address", "hostname"); len(rest.keys) > 0 {
					lines = append(lines, textValue(rest, 1))
				}
				lines = append(lines, "")
			}
			if len(n.hosts) == 0 {
				lines = append(lines, "No device rows were recorded at export.", "")
			}
			if meta := n.data.without("hosts"); len(meta.keys) > 0 {
				lines = append(lines, "SCAN COUNTS AND CONTEXT", textValue(meta, 0), "")
			}
		} else if d, ok := recordedData(j); ok {
			lines = append(lines, "RESULTS", textValue(d, 0), "")
		} else {
			lines = append(lines, "RESULTS", "No structured result data was recorded.", "")
		}
		if o, ok := field(j, "options").(*jobj); ok && len(o.keys) > 0 {
			lines = append(lines, "DIAGNOSTIC OPTIONS", textValue(o, 0), "")
		}
		evs, _ := field(j, "events").([]jv)
		var events []*jobj
		for _, e := range evs {
			if o, ok := e.(*jobj); ok {
				events = append(events, o)
			}
		}
		if len(events) > 0 {
			lines = append(lines, "ACTIVITY ("+itoa(len(events))+" recorded events)")
			for _, e := range events {
				lines = append(lines, exportTimestamp(field(e, "time"))+" ["+orText(fieldStr(e, "level"), "info")+"] "+fieldStr(e, "message"))
				if d, has := e.get("data"); has {
					lines = append(lines, textValue(d, 1))
				}
			}
			lines = append(lines, "")
		}
	}
	if ctx := system.without("hostname"); len(ctx.keys) > 0 {
		lines = append(lines, strings.Repeat("=", 64), "EXPORTING COMPUTER CONTEXT", textValue(ctx, 0), "")
	}
	lines = append(lines, "End of exported list. A diagnostic snapshot does not establish current device health.")
	s := strings.Join(lines, "\n")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = reControl.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "\n", "\r\n") + "\r\n"
}
