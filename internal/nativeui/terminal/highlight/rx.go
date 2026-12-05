// Package highlight is the native Terminal's syntax highlighting: a port of
// web/assets/terminal-highlight.js, terminal-syntax-rules.js and
// terminal-shell-syntax.js. Offsets are rune offsets into the line, which
// equal the page's UTF-16 offsets for every character a terminal cell holds
// outside the supplementary planes. testdata/vectors.json, written by
// scripts/terminal-highlight-vectors.cjs from the page's own code, keeps the
// two equal.
//
// The page's patterns are JavaScript regular expressions with lookbehind and
// lookahead, and imported MobaXterm rule sets are too, so patterns run on
// regexp2 in ECMAScript mode rather than on Go's RE2.
package highlight

import (
	"strings"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
)

// rx is one compiled pattern.
type rx struct{ re *regexp2.Regexp }

func mk(pattern string) *rx { return &rx{regexp2.MustCompile(pattern, regexp2.ECMAScript)} }
func mki(pattern string) *rx {
	return &rx{regexp2.MustCompile(pattern, regexp2.ECMAScript|regexp2.IgnoreCase)}
}

// match is one result: group bounds in runes, -1 for a group that did not take part.
type match struct {
	t      []rune
	starts []int
	ends   []int
}

func (m *match) index() int    { return m.starts[0] }
func (m *match) end() int      { return m.ends[0] }
func (m *match) ok(g int) bool { return g < len(m.starts) && m.starts[g] >= 0 }
func (m *match) str(g int) string {
	if !m.ok(g) {
		return ""
	}
	return string(m.t[m.starts[g]:m.ends[g]])
}
func (m *match) size(g int) int {
	if !m.ok(g) {
		return 0
	}
	return m.ends[g] - m.starts[g]
}

func wrap(t []rune, r *regexp2.Match) *match {
	if r == nil {
		return nil
	}
	groups := r.Groups()
	m := &match{t: t, starts: make([]int, len(groups)), ends: make([]int, len(groups))}
	for i, g := range groups {
		if len(g.Captures) == 0 {
			m.starts[i], m.ends[i] = -1, -1
			continue
		}
		m.starts[i], m.ends[i] = g.Index, g.Index+g.Length
	}
	return m
}

// exec finds the first match at or after at, as a global JavaScript exec
// with lastIndex at.
func (x *rx) exec(t []rune, at int) *match {
	if at > len(t) {
		return nil
	}
	r, err := x.re.FindRunesMatchStartingAt(t, at)
	if err != nil {
		return nil
	}
	return wrap(t, r)
}

func (x *rx) find(t []rune) *match { return x.exec(t, 0) }
func (x *rx) test(t []rune) bool   { return x.exec(t, 0) != nil }
func (x *rx) tests(s string) bool  { return x.test([]rune(s)) }

// each runs fn for every match, as a global exec loop does; fn returns false to stop.
func (x *rx) each(t []rune, fn func(*match) bool) { x.eachFrom(t, 0, fn) }

// eachFrom is each with lastIndex set to from first.
func (x *rx) eachFrom(t []rune, from int, fn func(*match) bool) {
	for at := from; at <= len(t); {
		m := x.exec(t, at)
		if m == nil {
			return
		}
		next := m.end()
		if next == m.index() {
			next++
		}
		at = next
		if !fn(m) {
			return
		}
	}
}

// Text helpers with JavaScript's slice semantics.
func slice(t []rune, a, b int) []rune {
	if a < 0 {
		a = 0
	}
	if b > len(t) {
		b = len(t)
	}
	if a >= b {
		return nil
	}
	return t[a:b]
}
func at(t []rune, i int) string {
	if i < 0 || i >= len(t) {
		return ""
	}
	return string(t[i])
}
func runes(s string) int { return len([]rune(s)) }

// jsSpace is JavaScript's \s and String.prototype.trim's whitespace.
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}
func trim(s string) string    { return strings.TrimFunc(s, jsSpace) }
func trimEnd(s string) string { return strings.TrimRightFunc(s, jsSpace) }
func blank(t []rune) bool     { return trim(string(t)) == "" }
func letterOrNumber(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// limited compiles a pattern someone typed or imported: it may not run longer
// than the probe allows on any one line.
func limited(re *regexp2.Regexp) *rx { re.MatchTimeout = 50 * time.Millisecond; return &rx{re} }
