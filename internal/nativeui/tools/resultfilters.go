package tools

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// The row severity of web/assets/result-filters.js: a result table's rows
// get an edge and a tint in their status colour.

var (
	reFilterToken = regexp.MustCompile(`[\s-]+`)
	reSevWarn     = regexp.MustCompile(`^(?:warn|warning|partial|cancelled|canceled|unknown|pending|queued|running|in_progress)$`)
	reSevPending  = regexp.MustCompile(`^(?:unknown|pending|queued|running|in_progress)$`)
	reSevBad      = regexp.MustCompile(`^(?:fail|failed|failure|error|closed|invalid|unreachable|unavailable|no_response|timeout|unsuccessful|refused|denied|blocked|offline|down|expired)$`)
	reSevGood     = regexp.MustCompile(`^(?:reply|success|successful|passed|open|reachable|valid|ok|responded|completed|sent|up)$`)
	reHTTP2       = regexp.MustCompile(`^http_2\d\d$`)
	reHTTP45      = regexp.MustCompile(`^http_[45]\d\d$`)
)

func filterToken(v string) string {
	t := reFilterToken.ReplaceAllString(strings.ToLower(strings.TrimSpace(v)), "_")
	if r := []rune(t); len(r) > 100 {
		t = string(r[:100])
	}
	return t
}

func statusToken(v string) string {
	switch t := filterToken(v); t {
	case "timed_out", "timedout":
		return "timeout"
	case "no_reply":
		return "no_response"
	default:
		return t
	}
}

func scalarText(v jv) (string, bool) {
	switch x := v.(type) {
	case nil, *jobj, []jv:
		return "", false
	case string:
		return x, strings.TrimSpace(x) != ""
	case bool:
		return fmt.Sprint(x), true
	}
	return jvString(v), true
}

// rowStatus is status() of result-filters.js.
func rowStatus(row jv, tool string) string {
	if !isRecord(row) {
		return "recorded"
	}
	m := func(k string) jv { return field(row, k) }
	var value jv
	for _, k := range []string{"status", "state", "result", "level", "outcome"} {
		if v := m(k); v != nil {
			value = v
			break
		}
	}
	if _, ok := numberOf(value); ok && tool == "http" {
		return "http_" + jvString(value)
	}
	if s, ok := scalarText(value); ok {
		return statusToken(s)
	}
	if b, ok := m("success").(bool); ok {
		return map[bool]string{true: "reply", false: "unsuccessful"}[b]
	}
	if b, ok := m("responded").(bool); ok {
		return map[bool]string{true: "responded", false: "no_response"}[b]
	}
	if b, ok := m("valid").(bool); ok {
		return map[bool]string{true: "valid", false: "invalid"}[b]
	}
	if truthy(m("error")) || truthy(m("errorCode")) {
		return "error"
	}
	if n, ok := numberOf(m("code")); ok && tool == "http" && n == float64(int(n)) {
		return "http_" + jvString(m("code"))
	}
	return "recorded"
}

func truthy(v jv) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	}
	if n, ok := numberOf(v); ok {
		return n != 0
	}
	return true
}

// rowSeverity is severity() of result-filters.js: good, bad, warn or info.
func rowSeverity(row jv, tool string) string {
	v := rowStatus(row, tool)
	m := func(k string) jv { return field(row, k) }
	if tool == "trace" && m("reached") == true {
		return "good"
	}
	if tool == "trace" && truthy(m("address")) && (v == "ttl_expired" || v == "reply") {
		return "info"
	}
	if reSevWarn.MatchString(v) {
		if reSevPending.MatchString(v) {
			return "info"
		}
		return "warn"
	}
	if truthy(m("error")) || reSevBad.MatchString(v) || reHTTP45.MatchString(v) {
		return "bad"
	}
	if m("success") == true || m("responded") == true || m("valid") == true || reSevGood.MatchString(v) || reHTTP2.MatchString(v) {
		return "good"
	}
	if m("success") == false || m("responded") == false {
		return "bad"
	}
	return "info"
}

// severityPill is a pill status for a severity (pill good, bad, warn, or a
// plain pill for info).
func severityPill(sev string) string {
	switch sev {
	case "good":
		return "good"
	case "bad":
		return "failed"
	case "warn":
		return "warn"
	}
	return "plain"
}

// rfPref is a result filter preference (state.resultFilters[view]).
type rfPref struct {
	Status    string `json:"status"`
	Type      string `json:"type"`
	Statistic string `json:"statistic"`
}

var rfStatistics = map[string]bool{"sent": true, "received": true, "loss": true, "minimum": true, "average": true, "maximum": true, "jitter": true}

func normalizeRF(p rfPref) rfPref {
	p.Status = statusToken(p.Status)
	if p.Status == "" {
		p.Status = "all"
	}
	p.Type = filterToken(p.Type)
	if p.Type == "" {
		p.Type = "all"
	}
	if !rfStatistics[p.Statistic] {
		p.Statistic = ""
	}
	return p
}

func (e *env) resultFilter(view string) rfPref {
	var all map[string]rfPref
	e.app.State.Get("resultFilters", &all)
	return normalizeRF(all[view])
}

// setResultFilter is set(): the newest last, at most 160 views.
func (e *env) setResultFilter(view string, p rfPref) {
	var raw map[string]any
	e.app.State.Get("resultFilters", &raw)
	out := orderedMap{}
	for _, k := range orderedKeys(e.app.State.Raw("resultFilters")) {
		if v, ok := raw[k]; ok && k != view {
			out = append(out, kv{k, v})
		}
	}
	out = append(out, kv{view, normalizeRF(p)})
	if len(out) > 160 {
		out = out[len(out)-160:]
	}
	_ = e.app.State.Set("resultFilters", out)
}

// statusLabel is label() of result-filters.js.
func statusLabel(v string) string {
	if reHTTPCode.MatchString(v) {
		return "HTTP " + v[5:]
	}
	switch v {
	case "icmp", "tcp", "udp", "dns", "smtp", "http", "https", "tls", "a", "aaaa", "mx", "txt", "soa", "ns", "srv", "ptr", "cname", "caa", "arp":
		return strings.ToUpper(v)
	}
	s := strings.ReplaceAll(v, "_", " ")
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

var reHTTPCode = regexp.MustCompile(`^http_\d+$`)

// rowSuccessful is successful() of result-filters.js.
func rowSuccessful(row jv, tool string) bool {
	m := func(k string) jv { return field(row, k) }
	if m("success") == false || m("responded") == false || m("valid") == false || truthy(m("error")) {
		return false
	}
	switch v := rowStatus(row, tool); v {
	case "reply", "success", "successful", "ok", "passed", "responded", "reachable", "open", "valid":
		return true
	default:
		if reHTTP2.MatchString(v) {
			return true
		}
	}
	return m("success") == true || m("responded") == true || m("valid") == true
}

// rowMeasurement is measurement(): a successful row's response time.
func rowMeasurement(row jv, tool string) (float64, bool) {
	var raw jv
	for _, k := range []string{"rttMs", "latencyMs", "responseTimeMs"} {
		if v := field(row, k); v != nil {
			raw = v
			break
		}
	}
	if !rowSuccessful(row, tool) || raw == nil || raw == "" {
		return 0, false
	}
	if _, ok := raw.(bool); ok {
		return 0, false
	}
	return gNumeric(raw)
}

// rfContext is context(): the measured values, consecutive measured
// pairs and the run's reference statistics.
type rfContext struct {
	pairs map[int]bool
	stats jv
	min   float64
	max   float64
	avg   float64
	n     int
}

func newRFContext(rows []jv, tool string, stats jv) *rfContext {
	c := &rfContext{pairs: map[int]bool{}, stats: stats, min: math.Inf(1), max: math.Inf(-1)}
	prev := -1
	total := 0.0
	for i, r := range rows {
		v, ok := rowMeasurement(r, tool)
		if !ok {
			prev = -1
			continue
		}
		c.n++
		total += v
		c.min, c.max = math.Min(c.min, v), math.Max(c.max, v)
		if prev >= 0 {
			b, bok := gNumeric(field(rows[prev], "sequence"))
			a, aok := gNumeric(field(r, "sequence"))
			if field(rows[prev], "sequence") == nil || field(r, "sequence") == nil || bok && aok && a == b+1 {
				c.pairs[prev], c.pairs[i] = true, true
			}
		}
		prev = i
	}
	if c.n > 0 {
		c.avg = total / float64(c.n)
	}
	return c
}

// metric is the run's value of a statistic when the run reports it, else
// the retained samples' ("run" or "retained").
func (c *rfContext) metric(key string) (float64, bool, string) {
	if o, ok := c.stats.(*jobj); ok {
		if _, has := o.get(key); has {
			f, ok := numberOf(field(c.stats, key))
			return f, ok, "run"
		}
	}
	if c.n == 0 {
		return 0, false, "retained"
	}
	switch key {
	case "minMs":
		return c.min, true, "retained"
	case "maxMs":
		return c.max, true, "retained"
	case "avgMs":
		return c.avg, true, "retained"
	}
	return 0, false, "retained"
}

// rfMatches is statisticMatches() and the status filter of matches().
func rfMatches(p rfPref, row jv, i int, tool string, c *rfContext) bool {
	if p.Status != "all" && rowStatus(row, tool) != p.Status {
		return false
	}
	switch p.Statistic {
	case "", "sent":
		return true
	case "received":
		return rowSuccessful(row, tool)
	case "loss":
		return !rowSuccessful(row, tool) && (field(row, "success") == false || field(row, "responded") == false || rowSeverity(row, tool) == "bad")
	}
	v, ok := rowMeasurement(row, tool)
	switch p.Statistic {
	case "average":
		return ok
	case "jitter":
		return c.pairs[i]
	}
	key := "minMs"
	if p.Statistic == "maximum" {
		key = "maxMs"
	}
	ref, rok, _ := c.metric(key)
	return rok && ok && v == ref
}

// rfStatuses is choices(): the statuses present, by label.
func rfStatuses(rows []jv, tool string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rows {
		if v := rowStatus(r, tool); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return statusLabel(out[i]) < statusLabel(out[j]) })
	return out
}
