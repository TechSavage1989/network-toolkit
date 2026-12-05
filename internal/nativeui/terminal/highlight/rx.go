// Package highlight is the native Terminal's syntax highlighting: a port of
// web/assets/terminal-highlight.js, terminal-syntax-rules.js and
// terminal-shell-syntax.js. Offsets are rune offsets into the line, which
// equal the page's UTF-16 offsets for every character a terminal cell holds
// outside the supplementary planes. testdata/vectors.json, written by
// scripts/terminal-highlight-vectors.cjs from the page's own code, keeps the
// two equal.
//
// The page's patterns are JavaScript regular expressions with lookbehind and
// lookahead, and imported MobaXterm rule sets are too, so patterns run on the
// app's JavaScript regular expression engine (nativeui/syntax) rather than
// on Go's RE2.
package highlight

import (
	"strings"
	"unicode"

	"networktoolkit/internal/nativeui/syntax"
)

// rx is one compiled pattern; steps bounds a pattern someone typed or
// imported (0 for the page's own patterns).
type rx struct {
	re    *syntax.Regexp
	steps int
}

func mk(pattern string) *rx  { return &rx{re: syntax.MustCompile(pattern, "")} }
func mki(pattern string) *rx { return &rx{re: syntax.MustCompile(pattern, "i")} }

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

// exec finds the first match at or after at, as a global JavaScript exec
// with lastIndex at.
func (x *rx) exec(t []rune, at int) *match {
	if at > len(t) {
		return nil
	}
	r, err := x.re.Exec(t, at, x.steps)
	if err != nil || r == nil {
		return nil
	}
	m := &match{t: t, starts: make([]int, len(r)/2), ends: make([]int, len(r)/2)}
	for i := range m.starts {
		m.starts[i], m.ends[i] = r[2*i], r[2*i+1]
	}
	return m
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

// lineSteps bounds one search of a pattern someone typed or imported on one
// line, so a pattern the probe let through still cannot freeze the console.
const lineSteps = 2_000_000

func limited(re *syntax.Regexp) *rx { return &rx{re: re, steps: lineSteps} }
