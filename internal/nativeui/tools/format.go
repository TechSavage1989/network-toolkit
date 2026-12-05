package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	reCamel = regexp.MustCompile(`([a-z])([A-Z])`)
	reWords = []struct {
		re  *regexp.Regexp
		out string
	}{
		{regexp.MustCompile(`\bRtt\b`), "RTT"}, {regexp.MustCompile(`\bTtl\b`), "TTL"},
		{regexp.MustCompile(`\bDns\b`), "DNS"}, {regexp.MustCompile(`\bTls\b`), "TLS"},
		{regexp.MustCompile(`\bIp\b`), "IP"}, {regexp.MustCompile(`\bMs\b`), "ms"},
	}
)

// label is index.html's label(): camelCase and snake_case to words.
func label(s string) string {
	s = reCamel.ReplaceAllString(s, "$1 $2")
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	if s != "" {
		r := []rune(s)
		r[0] = unicode.ToUpper(r[0])
		s = string(r)
	}
	for _, w := range reWords {
		s = w.re.ReplaceAllString(s, w.out)
	}
	return s
}

// num is index.html's fmt(): a number with thousands separators and at
// most d decimals (en-US, as the page shows under the app's locale).
func num(v float64, d int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	p := math.Pow(10, float64(d))
	v = math.Round(v*p) / p
	s := strconv.FormatFloat(math.Abs(v), 'f', d, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i:]
	}
	var b strings.Builder
	for i, ch := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	out := b.String() + frac
	if v < 0 {
		out = "-" + out
	}
	return out
}

// scalar is index.html's scalar(): how a value is shown in a cell.
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case float64:
		return num(x, 2)
	case int:
		return num(float64(x), 2)
	case string:
		return x
	case json.Number:
		f, _ := x.Float64()
		return num(f, 2)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Time display (web/assets/result-time.js): 12-hour local time by default.
var (
	hour24       = false
	timeZone     *time.Location
	timeZoneMode = "local"
)

// setTimePreferences applies state.resultTimePreferences as
// normalizePreferences reads it: 12/24 hours, local, UTC or a named zone.
func setTimePreferences(v any) {
	m, _ := v.(map[string]any)
	hour24 = m["hourFormat"] == "24"
	mode, _ := m["zoneMode"].(string)
	name, _ := m["timeZone"].(string)
	timeZone, timeZoneMode = nil, "local"
	switch mode {
	case "utc":
		timeZone, timeZoneMode = time.UTC, "utc"
	case "named":
		if loc, err := time.LoadLocation(strings.TrimSpace(name)); err == nil && strings.TrimSpace(name) != "" {
			timeZone, timeZoneMode = loc, "named"
		}
	}
}

func parseTime(v string) (time.Time, bool) {
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func zoned(t time.Time) time.Time {
	if timeZone != nil {
		return t.In(timeZone)
	}
	return t.Local()
}

// formatTime is NetworkToolkitResultTime.format: en-US, two-digit fields,
// the chosen hour cycle and the short zone name.
func formatTime(t time.Time, date, millis bool) string {
	t = zoned(t)
	layout := "03:04:05"
	if hour24 {
		layout = "15:04:05"
	}
	if millis {
		layout += ".000"
	}
	if !hour24 {
		layout += " PM"
	}
	layout += " MST"
	if date {
		layout = "01/02/2006, " + layout
	}
	return t.Format(layout)
}

// clock is time(): the time of day.
func clock(v string) string {
	t, ok := parseTime(v)
	if !ok {
		return ""
	}
	return formatTime(t, false, false)
}

// dateTime is date(): the date and time.
func dateTime(v string) string {
	t, ok := parseTime(v)
	if !ok {
		return v
	}
	return formatTime(t, true, false)
}

// elapsedText is NetworkToolkitResultTime.elapsed: hh:mm:ss, a live job
// counting to now, "Not recorded" when unknown.
func elapsedText(started, finished string, running bool) string {
	s, ok := parseTime(started)
	if !ok {
		return "Not recorded"
	}
	e, ok := parseTime(finished)
	if !ok {
		if !running {
			return "Not recorded"
		}
		e = time.Now()
	}
	if e.Before(s) {
		return "Not recorded"
	}
	sec := int(e.Sub(s) / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec/60%60, sec%60)
}
