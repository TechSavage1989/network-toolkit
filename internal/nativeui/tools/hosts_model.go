package tools

import (
	"errors"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// The hosts-file draft operations of hosts-editor-model.js: parsing,
// validation and the edits the page offers. No file writes or network
// requests. Line numbers start at 1; text positions are in runes.

const hostsLimit = 1024 * 1024

var (
	reHostsIPv4    = regexp.MustCompile(`^(?:0|[1-9]\d{0,2})(?:\.(?:0|[1-9]\d{0,2})){3}$`)
	reHostsV6Chars = regexp.MustCompile(`(?i)^[0-9a-f:.]+$`)
	reHostsLabel   = regexp.MustCompile(`^[A-Za-z0-9_](?:[A-Za-z0-9_-]*[A-Za-z0-9_])?$`)
	reHostsCtrl    = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)
	reHostsIndent  = regexp.MustCompile(`^[ \t]*`)
	reHostsSpace   = regexp.MustCompile(`\s+`)
	reHostsSplit   = regexp.MustCompile(`[\s,;]+`)
	reHostsUncom   = regexp.MustCompile(`^(\s*)#\s?`)
	reHostsBadCmt  = regexp.MustCompile(`[\r\n\x00-\x1f\x7f]`)
)

func hostsNormalize(text string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
}

func hostsKey(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

type hostsAddr struct {
	family    int
	canonical string
}

func hostsAddress(v string) *hostsAddr {
	if reHostsIPv4.MatchString(v) {
		ok := true
		for _, p := range strings.Split(v, ".") {
			if len(p) > 3 || atoiSafe(p) > 255 {
				ok = false
			}
		}
		if ok {
			return &hostsAddr{4, v}
		}
	}
	if !strings.Contains(v, ":") || !reHostsV6Chars.MatchString(v) {
		return nil
	}
	if strings.Contains(v, ".") && hostsAddress(v[strings.LastIndex(v, ":")+1:]) == nil {
		return nil
	}
	a, err := netip.ParseAddr(v)
	if err != nil || !a.Is6() {
		return nil
	}
	if a.Is4In6() {
		// The URL parser writes every IPv6 address in hex groups.
		b := a.As16()
		return &hostsAddr{6, "::ffff:" + strconv.FormatUint(uint64(b[12])<<8|uint64(b[13]), 16) + ":" + strconv.FormatUint(uint64(b[14])<<8|uint64(b[15]), 16)}
	}
	return &hostsAddr{6, strings.ToLower(a.String())}
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func hostsHostname(v string) bool {
	name := strings.TrimSuffix(v, ".")
	if name == "" || len(name) > 253 {
		return false
	}
	for _, l := range strings.Split(name, ".") {
		if len(l) > 63 || !reHostsLabel.MatchString(l) {
			return false
		}
	}
	return true
}

type hostsRow struct {
	line, index int
	raw, indent string
	enabled     bool
	address     string
	hosts       []string
	comment     string
	valid       bool
	family      int
	canonical   string
}

type hostsIssue struct {
	line      int
	severity  string // error or warning
	code      string
	message   string
	otherLine int
}

type hostsDoc struct {
	source            string
	lines             []string
	rows              []*hostsRow
	issues            []hostsIssue
	errors, warnings  int
	enabled, disabled int
	related           map[int]bool
}

func hostsParse(text string) *hostsDoc {
	d := &hostsDoc{source: hostsNormalize(text), related: map[int]bool{}}
	d.lines = strings.Split(d.source, "\n")
	type entry struct {
		address string
		family  int
		line    int
	}
	type same struct {
		addresses map[string]entry
		families  map[int]entry
	}
	seen := map[string]*same{}
	issue := func(line int, sev, code, msg string, other int) {
		if sev == "error" {
			d.errors++
		} else {
			d.warnings++
		}
		d.related[line] = true
		if other != 0 {
			d.related[other] = true
		}
		if len(d.issues) < 200 {
			d.issues = append(d.issues, hostsIssue{line, sev, code, msg, other})
		}
	}
	if len(d.source) > hostsLimit {
		issue(1, "error", "size", "The hosts file exceeds the 1 MiB editing limit.", 0)
	}
	for index, raw := range d.lines {
		line := index + 1
		indent := reHostsIndent.FindString(raw)
		trimmed := strings.TrimLeftFunc(raw, unicode.IsSpace)
		controls := reHostsCtrl.MatchString(raw)
		if controls {
			issue(line, "error", "control", "Unsupported control character.", 0)
		}
		if trimmed == "" {
			continue
		}
		commented := strings.HasPrefix(trimmed, "#")
		body := trimmed
		if commented {
			body = strings.TrimLeftFunc(trimmed[1:], unicode.IsSpace)
		}
		content, comment := body, ""
		if h := strings.Index(body, "#"); h >= 0 {
			content, comment = body[:h], strings.TrimSpace(body[h+1:])
		}
		fields := reHostsSpace.Split(strings.TrimSpace(content), -1)
		ip := hostsAddress(fields[0])
		hosts := fields[1:]
		valid := ip != nil && len(hosts) > 0
		for _, n := range hosts {
			if !hostsHostname(n) {
				valid = false
			}
		}
		// Ordinary comments are never interpreted as mappings or rewritten.
		if commented && !valid {
			continue
		}
		r := &hostsRow{line: line, index: index, raw: raw, indent: indent, enabled: !commented, address: fields[0], hosts: hosts, comment: comment, valid: valid && !controls}
		if ip != nil {
			r.family, r.canonical = ip.family, ip.canonical
		}
		d.rows = append(d.rows, r)
		if r.enabled {
			d.enabled++
		} else {
			d.disabled++
			continue
		}
		if controls {
			r.valid = false
			continue
		}
		if ip == nil {
			issue(line, "error", "address", "Enter a valid IPv4 or IPv6 address without a prefix or zone.", 0)
			continue
		}
		if len(hosts) == 0 {
			issue(line, "error", "hostname", "An address needs at least one hostname.", 0)
			continue
		}
		for _, name := range hosts {
			if !hostsHostname(name) {
				issue(line, "error", "hostname", "Invalid hostname: "+name+". Use an ASCII hostname or punycode.", 0)
				continue
			}
			k := hostsKey(name)
			s := seen[k]
			if s == nil {
				s = &same{map[string]entry{}, map[int]entry{}}
				seen[k] = s
			}
			sig := itoa(ip.family) + "|" + ip.canonical
			dup, isDup := s.addresses[sig]
			first, hasFirst := s.families[ip.family]
			switch {
			case isDup:
				issue(line, "warning", "duplicate", name+" duplicates its mapping on line "+itoa(dup.line)+".", dup.line)
			case hasFirst && first.address != ip.canonical:
				issue(line, "warning", "conflict", name+" has another IPv"+itoa(ip.family)+" address on line "+itoa(first.line)+".", first.line)
			}
			e := entry{ip.canonical, ip.family, line}
			if !isDup {
				s.addresses[sig] = e
			}
			if !hasFirst {
				s.families[ip.family] = e
			}
		}
	}
	return d
}

type hostsEntry struct {
	address string
	hosts   []string
	comment string
	enabled bool
	indent  string
}

func hostsLineText(e hostsEntry) (string, error) {
	ip := strings.TrimSpace(e.address)
	if hostsAddress(ip) == nil {
		return "", errors.New("Enter a valid IPv4 or IPv6 address without a prefix or zone.")
	}
	ok := len(e.hosts) > 0
	for _, n := range e.hosts {
		if !hostsHostname(n) {
			ok = false
		}
	}
	if !ok {
		return "", errors.New("Enter one or more valid ASCII hostnames or aliases.")
	}
	comment := strings.TrimSpace(e.comment)
	if reHostsBadCmt.MatchString(comment) {
		return "", errors.New("Comments must fit on one line and contain no control characters.")
	}
	indent := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' {
			return r
		}
		return -1
	}, e.indent)
	out := indent
	if !e.enabled {
		out += "# "
	}
	out += ip + "\t" + strings.Join(e.hosts, " ")
	if comment != "" {
		out += "\t# " + comment
	}
	return out, nil
}

func hostsSplitNames(s string) []string {
	var out []string
	for _, n := range reHostsSplit.Split(s, -1) {
		if n != "" {
			out = append(out, n)
		}
	}
	return out
}

func (d *hostsDoc) row(line int) *hostsRow {
	for _, r := range d.rows {
		if r.line == line {
			return r
		}
	}
	return nil
}

func hostsReplaceLine(text string, line int, e hostsEntry) (string, error) {
	d := hostsParse(text)
	r := d.row(line)
	if r == nil {
		return "", errors.New("This entry changed. Select it again.")
	}
	e.indent = r.indent
	t, err := hostsLineText(e)
	if err != nil {
		return "", err
	}
	d.lines[r.index] = t
	return strings.Join(d.lines, "\n"), nil
}

func hostsAppend(text string, e hostsEntry) (string, error) {
	src := hostsNormalize(text)
	t, err := hostsLineText(e)
	if err != nil {
		return "", err
	}
	if src != "" && !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	return src + t + "\n", nil
}

func (d *hostsDoc) selected(sel map[int]bool) []*hostsRow {
	var out []*hostsRow
	for _, r := range d.rows {
		if sel[r.line] {
			out = append(out, r)
		}
	}
	return out
}

func hostsToggle(text string, sel map[int]bool, enabled bool) (string, error) {
	d := hostsParse(text)
	for _, r := range d.selected(sel) {
		if enabled && !r.valid {
			return "", errors.New("Correct invalid entries before enabling them.")
		}
		if r.enabled == enabled {
			continue
		}
		if enabled {
			d.lines[r.index] = reHostsUncom.ReplaceAllString(r.raw, "$1")
		} else {
			d.lines[r.index] = r.indent + "# " + r.raw[len(r.indent):]
		}
	}
	return strings.Join(d.lines, "\n"), nil
}

func hostsRemove(text string, sel map[int]bool) string {
	d := hostsParse(text)
	drop := map[int]bool{}
	for _, r := range d.selected(sel) {
		drop[r.index] = true
	}
	var out []string
	for i, l := range d.lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func hostsFormat(text string, sel map[int]bool) string {
	d := hostsParse(text)
	rows := d.rows
	if len(sel) > 0 {
		rows = d.selected(sel)
	}
	for _, r := range rows {
		if r.valid {
			if t, err := hostsLineText(hostsEntry{r.address, r.hosts, r.comment, r.enabled, r.indent}); err == nil {
				d.lines[r.index] = t
			}
		}
	}
	return strings.Join(d.lines, "\n")
}

func hostsSort(text string) string {
	d := hostsParse(text)
	byIndex := map[int]*hostsRow{}
	for _, r := range d.rows {
		if r.valid {
			byIndex[r.index] = r
		}
	}
	var group []int
	flush := func() {
		ordered := make([]*hostsRow, len(group))
		for i, idx := range group {
			ordered[i] = byIndex[idx]
		}
		sort.SliceStable(ordered, func(i, j int) bool {
			if c := naturalCompare(hostsKey(ordered[i].hosts[0]), hostsKey(ordered[j].hosts[0])); c != 0 {
				return c < 0
			}
			return naturalCompare(ordered[i].address, ordered[j].address) < 0
		})
		for n, idx := range group {
			d.lines[idx] = ordered[n].raw
		}
		group = nil
	}
	for i := range d.lines {
		if byIndex[i] != nil {
			group = append(group, i)
		} else {
			flush()
		}
	}
	flush()
	return strings.Join(d.lines, "\n")
}

func hostsDeduplicate(text string) (string, int) {
	d := hostsParse(text)
	seen, drop := map[string]bool{}, map[int]bool{}
	for _, r := range d.rows {
		if !r.valid || !r.enabled {
			continue
		}
		// Different comments and alias order may carry intent: retain them.
		keys := make([]string, len(r.hosts))
		for i, h := range r.hosts {
			keys[i] = hostsKey(h)
		}
		sig := r.canonical + "\x00" + strings.Join(keys, "\x01") + "\x00" + r.comment
		if seen[sig] {
			drop[r.index] = true
		} else {
			seen[sig] = true
		}
	}
	var out []string
	for i, l := range d.lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), len(drop)
}

type hostsMatch struct{ start, end int } // runes

func hostsHostChar(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-'
}

func hostsMatches(text, query string, matchCase, whole bool) []hostsMatch {
	if query == "" {
		return nil
	}
	src := []rune(hostsNormalize(text))
	q := []rune(query)
	eq := func(a, b rune) bool {
		if matchCase {
			return a == b
		}
		return a == b || unicode.SimpleFold(a) == b || foldEq(a, b)
	}
	var out []hostsMatch
	for i := 0; i+len(q) <= len(src); {
		ok := true
		for k := range q {
			if !eq(src[i+k], q[k]) {
				ok = false
				break
			}
		}
		if !ok {
			i++
			continue
		}
		end := i + len(q)
		if !whole || ((i == 0 || !hostsHostChar(src[i-1])) && (end == len(src) || !hostsHostChar(src[end]))) {
			out = append(out, hostsMatch{i, end})
		}
		i = end
	}
	return out
}

func foldEq(a, b rune) bool {
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

func hostsReplaceAll(text, query, repl string, matchCase, whole bool) (string, int) {
	src := []rune(hostsNormalize(text))
	found := hostsMatches(string(src), query, matchCase, whole)
	var b strings.Builder
	end := 0
	for _, m := range found {
		b.WriteString(string(src[end:m.start]))
		b.WriteString(repl)
		end = m.end
	}
	b.WriteString(string(src[end:]))
	return b.String(), len(found)
}

type hostsDelta struct {
	start          int
	removed, added []string
}

func hostsDiff(before, after string) hostsDelta {
	a, b := strings.Split(hostsNormalize(before), "\n"), strings.Split(hostsNormalize(after), "\n")
	start, ea, eb := 0, len(a), len(b)
	for start < ea && start < eb && a[start] == b[start] {
		start++
	}
	for ea > start && eb > start && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	return hostsDelta{start + 1, a[start:ea], b[start:eb]}
}
