package highlight

// Rule sets in the style of MobaXterm (terminal-syntax-rules.js): up to six
// text colors plus underline, each a regular expression or a comma-separated
// word list, importable from and exportable to .msyn files.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

// Colors are the rule slots in their fixed order.
var Colors = []string{"red", "green", "yellow", "blue", "magenta", "cyan", "underline"}

// Switches are the per-rule-set switches: the seven colors plus device prompts.
var Switches = append(append([]string{}, Colors...), "prompt")

var ColorLabels = map[string]string{"red": "Red", "green": "Green", "yellow": "Yellow", "blue": "Blue", "magenta": "Magenta", "cyan": "Cyan", "underline": "Underline"}

// DefaultLabels say what each color marks when a rule set does not.
var DefaultLabels = map[string]string{"red": "Errors and failures", "green": "Success", "yellow": "Warnings", "blue": "Other keywords", "magenta": "Addresses and values", "cyan": "Information", "underline": "Web addresses"}

// RuleLimits are the page's LIMITS.
var RuleLimits = struct {
	Label, Pattern, Name, Text, HitsPerColor, Custom, Words int
	Probe                                                   time.Duration
}{40, 8000, 80, 4096, 96, 50, 2000, 25 * time.Millisecond}

// Line marks the start and end of a line in MobaXterm patterns.
const Line = "¨"

// RuleSet is one rule set (built-in, your own or imported).
type RuleSet struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Regex         bool              `json:"regex"`
	CaseSensitive bool              `json:"caseSensitive"`
	Rules         map[string]string `json:"rules"`
	Labels        map[string]string `json:"labels,omitempty"`
	Notes         map[string]string `json:"notes,omitempty"`
}

//go:embed builtin.json
var builtinJSON []byte

// BuiltIn are the built-in rule sets, written by scripts/terminal-highlight-vectors.cjs
// from the page's list so that both use the same patterns.
var BuiltIn = func() []RuleSet {
	var sets []RuleSet
	if err := json.Unmarshal(builtinJSON, &sets); err != nil {
		panic(err)
	}
	return sets
}()

// FindBuiltIn returns the built-in rule set with this id, or nil.
func FindBuiltIn(id string) *RuleSet {
	for i := range BuiltIn {
		if BuiltIn[i].ID == id {
			return &BuiltIn[i]
		}
	}
	return nil
}

var posix = map[string]string{"alpha": "A-Za-z", "digit": "0-9", "alnum": "A-Za-z0-9", "upper": "A-Z", "lower": "a-z", "space": ` \t\r\n\f\v`, "blank": ` \t`, "punct": `!-\/:-@\[-` + "`" + `{-~`, "xdigit": "0-9A-Fa-f", "word": "A-Za-z0-9_", "cntrl": `\x00-\x1f\x7f`, "print": " -~", "graph": "!-~"}

const classEscapes = "dDsSwWtnrfv"

// Convert turns a MobaXterm (POSIX bracket) pattern into JavaScript source,
// and says whether it started with (?i).
func Convert(pattern string) (string, bool) {
	source := []rune(pattern)
	caseless := false
	if strings.HasPrefix(pattern, "(?i)") {
		caseless = true
		source = source[4:]
	}
	var out strings.Builder
	get := func(i int) (rune, bool) {
		if i < len(source) {
			return source[i], true
		}
		return 0, false
	}
	for i := 0; i < len(source); {
		c := source[i]
		if c == '\\' {
			next, ok := get(i + 1)
			if !ok {
				out.WriteString(`\\`)
				i++
				continue
			}
			if next == '<' || next == '>' {
				out.WriteString(`\b`)
				i += 2
				continue
			}
			out.WriteRune(c)
			out.WriteRune(next)
			i += 2
			continue
		}
		if c == '[' {
			j, negate := i+1, false
			var items strings.Builder
			if r, ok := get(j); ok && r == '^' {
				negate = true
				j++
			}
			if r, ok := get(j); ok && r == ']' {
				items.WriteString(`\]`)
				j++
			}
			closed := false
			for j < len(source) {
				d := source[j]
				if d == ']' {
					closed = true
					break
				}
				if r, ok := get(j + 1); d == '[' && ok && r == ':' {
					rest := string(source[j+2:])
					if end := strings.Index(rest, ":]"); end > 0 {
						name := rest[:end]
						if v, ok := posix[name]; ok {
							items.WriteString(v)
							j += 2 + utf8.RuneCountInString(name) + 2
							continue
						}
					}
				}
				if d == '\\' {
					if next, ok := get(j + 1); ok && strings.ContainsRune(classEscapes, next) {
						items.WriteRune('\\')
						items.WriteRune(next)
						j += 2
						continue
					}
					items.WriteString(`\\`)
					j++
					continue
				}
				if d == '[' || d == '/' {
					items.WriteRune('\\')
				}
				items.WriteRune(d)
				j++
			}
			if !closed {
				out.WriteString(`\[`)
				i++
				continue
			}
			out.WriteRune('[')
			if negate {
				out.WriteRune('^')
			}
			out.WriteString(items.String())
			out.WriteRune(']')
			i = j + 1
			continue
		}
		out.WriteRune(c)
		i++
	}
	return out.String(), caseless
}

var wordEscape = regexp.MustCompile(`[\\^$.*+?()[\]{}|/]`)
var spaces = regexp.MustCompile(` +`)

func wordSource(list string) string {
	seen := map[string]bool{}
	var terms []string
	for _, word := range strings.Split(list, ",") {
		word = trim(word)
		if word == "" || seen[word] {
			continue
		}
		seen[word] = true
		terms = append(terms, word)
	}
	if len(terms) > RuleLimits.Words {
		terms = terms[:RuleLimits.Words]
	}
	sort.SliceStable(terms, func(a, b int) bool { return utf16Len(terms[a]) > utf16Len(terms[b]) })
	if len(terms) == 0 {
		return ""
	}
	for i, t := range terms {
		terms[i] = spaces.ReplaceAllString(wordEscape.ReplaceAllString(t, `\$0`), `\s+`)
	}
	return `(?<![A-Za-z0-9_])(` + strings.Join(terms, "|") + `)(?![A-Za-z0-9_])`
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n++
		}
		n++
	}
	return n
}

var controls = regexp.MustCompile("[\u0000-\u0008\u000b-\u001f\u007f]")
var newlines = regexp.MustCompile(`[\r\n]+`)

func cleanText(value string, max int) string {
	value = controls.ReplaceAllString(value, "")
	if r := []rune(value); len(r) > max {
		value = string(r[:max])
	}
	return value
}

var ruleID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Normalize returns a safe, complete rule set (from saved state or an import).
func Normalize(v RuleSet) RuleSet {
	out := RuleSet{Name: trim(cleanText(v.Name, RuleLimits.Name)), Regex: v.Regex, CaseSensitive: v.CaseSensitive, Rules: map[string]string{}, Labels: map[string]string{}}
	if ruleID.MatchString(v.ID) {
		out.ID = v.ID
	}
	if out.Name == "" {
		out.Name = "Custom syntax"
	}
	for _, c := range Colors {
		out.Rules[c] = newlines.ReplaceAllString(cleanText(v.Rules[c], RuleLimits.Pattern), " ")
		if label := trim(newlines.ReplaceAllString(cleanText(v.Labels[c], RuleLimits.Label), " ")); label != "" {
			out.Labels[c] = label
		}
	}
	return out
}

// NormalizeJSON reads a rule set as the page stores it (regex defaults on).
func NormalizeJSON(raw json.RawMessage) RuleSet {
	var probe map[string]any
	_ = json.Unmarshal(raw, &probe)
	v := RuleSet{Regex: true}
	if s, ok := probe["id"].(string); ok {
		v.ID = s
	}
	if s, ok := probe["name"].(string); ok {
		v.Name = s
	}
	if b, ok := probe["regex"].(bool); ok && !b {
		v.Regex = false
	}
	if b, ok := probe["caseSensitive"].(bool); ok && b {
		v.CaseSensitive = true
	}
	v.Rules, v.Labels = map[string]string{}, map[string]string{}
	for key, into := range map[string]map[string]string{"rules": v.Rules, "labels": v.Labels} {
		if m, ok := probe[key].(map[string]any); ok {
			for _, c := range Colors {
				if s, ok := m[c].(string); ok {
					into[c] = s
				}
			}
		}
	}
	return Normalize(v)
}

// SlotLabel is what a color of a rule set marks.
func SlotLabel(set *RuleSet, color string) string {
	if set != nil {
		if b := FindBuiltIn(set.ID); b != nil && b.Notes[color] != "" {
			return b.Notes[color]
		}
		if set.Labels[color] != "" {
			return set.Labels[color]
		}
	}
	if DefaultLabels[color] != "" {
		return DefaultLabels[color]
	}
	return ColorLabels[color]
}

// Matcher is a compiled rule set.
type Matcher struct {
	Key, ID, Name string
	Errors        map[string]string
	compiled      map[string]*rx
}

// Colors lists the colors that have a working pattern.
func (m *Matcher) Colors() []string {
	var out []string
	for _, c := range Colors {
		if m.compiled[c] != nil {
			out = append(out, c)
		}
	}
	return out
}

// CompileColor compiles one color's pattern; an empty pattern gives nil, nil.
func CompileColor(text string, regexMode, caseSensitive bool) (*regexp2.Regexp, error) {
	value := trim(text)
	if value == "" {
		return nil, nil
	}
	if utf16Len(value) > RuleLimits.Pattern {
		return nil, fmt.Errorf("This pattern is longer than %d characters.", RuleLimits.Pattern)
	}
	source, caseless := "", !caseSensitive
	if regexMode {
		var inline bool
		source, inline = Convert(value)
		caseless = caseless || inline
	} else {
		source = wordSource(value)
	}
	if source == "" {
		return nil, nil
	}
	opts := regexp2.RegexOptions(regexp2.ECMAScript)
	if caseless {
		opts |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(source, opts)
	if err != nil {
		return nil, errors.New("This pattern is not a valid regular expression: " + err.Error())
	}
	if slow := probe(re, value); slow != "" {
		return nil, errors.New(slow)
	}
	return re, nil
}

var probeChars = regexp.MustCompile(`[A-Za-z0-9]`)
var probeEscapes = regexp.MustCompile(`\\.`)

// probe rejects patterns whose running time grows explosively; they would
// freeze the terminal while it repaints.
func probe(re *regexp2.Regexp, pattern string) string {
	samples := []func(n int) string{
		func(n int) string { return strings.Repeat("a", n) + "!" },
		func(n int) string { return strings.Repeat(" ", n) + "!" },
		func(n int) string { return strings.Repeat("a1.-_/: ", (n+7)/8) },
		func(n int) string { return strings.Repeat("#", n) },
		func(n int) string { return strings.Repeat("10.0.0.1 ", (n+8)/9) },
		func(n int) string { return strings.Repeat("$(", (n+1)/2) },
	}
	seen := map[string]bool{}
	for _, ch := range probeChars.FindAllString(probeEscapes.ReplaceAllString(pattern, ""), -1) {
		if seen[ch] || len(seen) >= 16 {
			continue
		}
		seen[ch] = true
		c := ch
		samples = append(samples, func(n int) string { return strings.Repeat(c, n) + "!" })
	}
	// regexp2 runs slower than the page's engine, so the limit here is wider;
	// what it catches is exponential growth, which no constant hides.
	limit := 4 * RuleLimits.Probe
	saved := re.MatchTimeout
	re.MatchTimeout = 2 * limit
	defer func() { re.MatchTimeout = saved }()
	x := &rx{re}
	for _, sample := range samples {
		for _, length := range []int{6, 10, 14, 17, 20, 23, 26, 32, 48, 96, 192, 384} {
			text := []rune(Line + sample(length) + Line)
			start := time.Now()
			count := 0
			for pos := 0; pos <= len(text) && count < 512; count++ {
				r, err := re.FindRunesMatchStartingAt(text, pos)
				if err != nil {
					return "This pattern is too slow to run on every line. Simplify repeated groups such as (a+)+."
				}
				if r == nil {
					break
				}
				pos = r.Index + r.Length
				if r.Length == 0 {
					pos++
				}
			}
			_ = x
			if time.Since(start) > limit {
				return "This pattern is too slow to run on every line. Simplify repeated groups such as (a+)+."
			}
		}
	}
	return ""
}

var cache = struct {
	sync.Mutex
	m map[string]*Matcher
}{m: map[string]*Matcher{}}

// Compile compiles a rule set (cached by its normalized content).
func Compile(v RuleSet) *Matcher {
	set := Normalize(v)
	keyBytes, _ := json.Marshal(set)
	key := string(keyBytes)
	cache.Lock()
	if m := cache.m[key]; m != nil {
		cache.Unlock()
		return m
	}
	cache.Unlock()
	m := &Matcher{Key: key, ID: set.ID, Name: set.Name, Errors: map[string]string{}, compiled: map[string]*rx{}}
	for _, c := range Colors {
		re, err := CompileColor(set.Rules[c], set.Regex, set.CaseSensitive)
		if err != nil {
			m.Errors[c] = err.Error()
		} else if re != nil {
			m.compiled[c] = limited(re)
		}
	}
	cache.Lock()
	if len(cache.m) > 64 {
		cache.m = map[string]*Matcher{}
	}
	cache.m[key] = m
	cache.Unlock()
	return m
}

// Match colors one line.
func (m *Matcher) Match(input string) []Hit {
	text := []rune(input)
	if len(text) == 0 || len(text) > RuleLimits.Text {
		return nil
	}
	framed := append(append([]rune(Line), text...), []rune(Line)...)
	var taken, hits []Hit
	for _, color := range Colors {
		re := m.compiled[color]
		if re == nil {
			continue
		}
		found := 0
		for pos := 0; pos <= len(framed) && found < RuleLimits.HitsPerColor; {
			x := re.exec(framed, pos)
			if x == nil {
				break
			}
			if x.size(0) == 0 {
				pos = x.end() + 1
				continue
			}
			pos = x.end()
			s0, s1 := x.starts[0], x.ends[0]
			for g := 1; g < len(x.starts); g++ {
				if !x.ok(g) {
					continue
				}
				outside := string(framed[x.starts[0]:x.starts[g]]) + string(framed[x.ends[g]:x.ends[0]])
				if !letterOrNumber(outside) {
					s0, s1 = x.starts[g], x.ends[g]
				}
				break
			}
			start, end := max(0, s0-1), min(len(text), s1-1)
			for start < end && jsSpace(text[start]) {
				start++
			}
			for end > start && jsSpace(text[end-1]) {
				end--
			}
			if end <= start {
				continue
			}
			found++
			if color != "underline" {
				if overlaps(taken, start, end) {
					continue
				}
				taken = append(taken, Hit{Start: start, End: end})
			}
			hits = append(hits, Hit{Start: start, End: end, Kind: "syn-" + color})
		}
	}
	sortHits(hits)
	return hits
}

func overlaps(list []Hit, start, end int) bool {
	for _, h := range list {
		if start < h.End && end > h.Start {
			return true
		}
	}
	return false
}

func sortHits(hits []Hit) {
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].Start != hits[b].Start {
			return hits[a].Start < hits[b].Start
		}
		return hits[a].End < hits[b].End
	})
}

// ----- .msyn files -------------------------------------------------------

var cp1252 = map[byte]rune{0x80: 0x20ac, 0x82: 0x201a, 0x83: 0x0192, 0x84: 0x201e, 0x85: 0x2026, 0x86: 0x2020, 0x87: 0x2021, 0x88: 0x02c6, 0x89: 0x2030, 0x8a: 0x0160, 0x8b: 0x2039, 0x8c: 0x0152, 0x8e: 0x017d, 0x91: 0x2018, 0x92: 0x2019, 0x93: 0x201c, 0x94: 0x201d, 0x95: 0x2022, 0x96: 0x2013, 0x97: 0x2014, 0x98: 0x02dc, 0x99: 0x2122, 0x9a: 0x0161, 0x9b: 0x203a, 0x9c: 0x0153, 0x9e: 0x017e, 0x9f: 0x0178}

// Decode reads a .msyn file: UTF-8 when valid, otherwise Windows-1252.
func Decode(data []byte) string {
	if utf8.Valid(data) {
		return strings.TrimPrefix(string(data), "\ufeff")
	}
	var b strings.Builder
	for _, c := range data {
		if r, ok := cp1252[c]; ok {
			b.WriteRune(r)
		} else {
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

// Encode writes Windows-1252, as MobaXterm reads it.
func Encode(text string) []byte {
	back := map[rune]byte{}
	for b, r := range cp1252 {
		back[r] = b
	}
	var out []byte
	for _, r := range text {
		switch {
		case r < 0x80 || r >= 0xa0 && r <= 0xff:
			out = append(out, byte(r))
		case back[r] != 0:
			out = append(out, back[r])
		default:
			out = append(out, '?')
		}
	}
	return out
}

var sectionLine = regexp.MustCompile(`^\[.*\]$`)
var customSection = regexp.MustCompile(`(?i)^\[customsyntax\]$`)

// ParseMsyn reads a MobaXterm syntax file.
func ParseMsyn(data []byte) (RuleSet, error) {
	text := strings.ReplaceAll(strings.ReplaceAll(Decode(data), "\r\n", "\n"), "\r", "\n")
	fields := map[string]string{}
	section := false
	for _, raw := range strings.Split(text, "\n") {
		line := trim(raw)
		if line == "" {
			continue
		}
		if sectionLine.MatchString(line) {
			section = customSection.MatchString(line)
			continue
		}
		if !section {
			continue
		}
		if at := strings.Index(raw, "="); at > 0 {
			fields[strings.ToLower(trim(raw[:at]))] = strings.TrimRight(raw[at+1:], "\r\n")
		}
	}
	if len(fields) == 0 {
		return RuleSet{}, errors.New("This is not a MobaXterm syntax file ([CustomSyntax] section not found).")
	}
	rules := map[string]string{}
	for _, c := range Colors {
		rules[c] = fields[c]
	}
	name := fields["name"]
	if name == "" {
		name = "Imported syntax"
	}
	return Normalize(RuleSet{Name: name, Regex: fields["useregex"] != "0", CaseSensitive: fields["casesensitive"] == "1", Rules: rules}), nil
}

// ToMsyn writes a rule set as a MobaXterm syntax file (CRLF lines).
func ToMsyn(v RuleSet) string {
	set := Normalize(v)
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	return strings.Join([]string{"[CustomSyntax]", "Name=" + set.Name, "UseRegex=" + b(set.Regex), "Underline=" + set.Rules["underline"], "Red=" + set.Rules["red"], "Green=" + set.Rules["green"], "Yellow=" + set.Rules["yellow"], "Blue=" + set.Rules["blue"], "Magenta=" + set.Rules["magenta"], "Cyan=" + set.Rules["cyan"], "Blinking=", "CaseSensitive=" + b(set.CaseSensitive), "", ""}, "\r\n")
}

// ----- Saved preferences ---------------------------------------------------

// Preferences is the saved terminalSyntax value made safe.
type Preferences struct {
	Active string                       `json:"active"`
	Custom []RuleSet                    `json:"custom"`
	Colors map[string]map[string]string `json:"colors"`
	Off    map[string][]string          `json:"off"`
}

var hexColor = regexp.MustCompile(`(?i)^#[0-9a-f]{6}$`)

// ReadPreferences cleans a saved value.
func ReadPreferences(raw json.RawMessage) Preferences {
	var v map[string]json.RawMessage
	_ = json.Unmarshal(raw, &v)
	p := Preferences{Active: "smart", Colors: map[string]map[string]string{}, Off: map[string][]string{}}
	var list []json.RawMessage
	_ = json.Unmarshal(v["custom"], &list)
	seen := map[string]bool{}
	for _, item := range list {
		set := NormalizeJSON(item)
		if set.ID == "" || seen[set.ID] || FindBuiltIn(set.ID) != nil || len(p.Custom) >= RuleLimits.Custom {
			continue
		}
		seen[set.ID] = true
		p.Custom = append(p.Custom, set)
	}
	known := func(id string) bool { return FindBuiltIn(id) != nil || seen[id] }
	var active string
	if json.Unmarshal(v["active"], &active) == nil && (active == "smart" || known(active)) {
		p.Active = active
	}
	var colors map[string]map[string]any
	_ = json.Unmarshal(v["colors"], &colors)
	for id, slots := range colors {
		if !known(id) {
			continue
		}
		clean := map[string]string{}
		for _, c := range Colors {
			if s, ok := slots[c].(string); ok && hexColor.MatchString(s) {
				clean[c] = strings.ToLower(s)
			}
		}
		if len(clean) > 0 {
			p.Colors[id] = clean
		}
	}
	var off map[string][]any
	_ = json.Unmarshal(v["off"], &off)
	for id, slots := range off {
		if !known(id) {
			continue
		}
		var clean []string
		for _, s := range Switches {
			for _, x := range slots {
				if x == s {
					clean = append(clean, s)
					break
				}
			}
		}
		if len(clean) > 0 {
			p.Off[id] = clean
		}
	}
	return p
}

// Find returns a built-in or custom rule set by id.
func (p Preferences) Find(id string) *RuleSet {
	if b := FindBuiltIn(id); b != nil {
		return b
	}
	for i := range p.Custom {
		if p.Custom[i].ID == id {
			return &p.Custom[i]
		}
	}
	return nil
}

// IsOff says whether a switch is off for a rule set.
func (p Preferences) IsOff(id, slot string) bool {
	for _, s := range p.Off[id] {
		if s == slot {
			return true
		}
	}
	return false
}

// WithSwitches is the rule set as it colors output: switched-off colors match nothing.
func (p Preferences) WithSwitches(set RuleSet) RuleSet {
	any := false
	for _, c := range Colors {
		any = any || p.IsOff(set.ID, c)
	}
	if !any {
		return set
	}
	out := set
	out.Rules = map[string]string{}
	for _, c := range Colors {
		if !p.IsOff(set.ID, c) {
			out.Rules[c] = set.Rules[c]
		}
	}
	return out
}

var idClean = regexp.MustCompile(`[^a-z0-9]+`)
var idEdges = regexp.MustCompile(`^-+|-+$`)

// NewID picks an unused id for a new rule set.
func (p Preferences) NewID(name string) string {
	if name == "" {
		name = "custom"
	}
	base := idEdges.ReplaceAllString(idClean.ReplaceAllString(strings.ToLower(name), "-"), "")
	if len(base) > 30 {
		base = base[:30]
	}
	if base == "" {
		base = "custom"
	}
	id, n := "custom-"+base, 2
	for p.Find(id) != nil {
		short := base
		if len(short) > 26 {
			short = short[:26]
		}
		id = fmt.Sprintf("custom-%s-%d", short, n)
		n++
	}
	if len(id) > 40 {
		id = id[:40]
	}
	return id
}

// RuleLegendItem is one row of a rule set's legend.
type RuleLegendItem struct{ Color, Label, Note string }

// RuleLegend lists the colors a rule set uses with what they mark.
func RuleLegend(set *RuleSet) []RuleLegendItem {
	var out []RuleLegendItem
	if set == nil {
		return nil
	}
	for _, c := range Colors {
		if set.Rules[c] != "" {
			out = append(out, RuleLegendItem{c, ColorLabels[c], SlotLabel(set, c)})
		}
	}
	return out
}
