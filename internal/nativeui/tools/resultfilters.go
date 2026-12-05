package tools

import (
	"fmt"
	"regexp"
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
