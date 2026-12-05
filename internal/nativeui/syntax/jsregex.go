// Package syntax colours text exactly as the page's language worker does
// (web/assets/editor-language-worker.js): Prism's grammars, exported by
// scripts/prism-grammars.cjs, run by a port of Prism.tokenize over a small
// backtracking engine for the JavaScript regular expressions they are
// written in.
package syntax

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"unicode"
)

// regex is a compiled JavaScript regular expression (flags i and m; Prism's
// grammars use no others). Positions are rune indexes.
type regex struct {
	root      node // the syntax tree (kept for the reference engine in tests)
	prog      []inst
	regs      int
	pool      sync.Pool
	groups    int
	icase     bool
	multiline bool
	dotAll    bool
	first     *class // every match starts with one of these, when known
	bol       bool   // every match starts at a line start
}

// errBudget stops a match that backtracks too long (the worker's timeout).
var errBudget = errors.New("regular expression too slow")

const stepBudget = 20_000_000

func lineTerm(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func isWord(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// ---- syntax tree (compiled to a program by vm.go) ----

type node interface{}

type seq []node

type alt []node

// single matches one character; char, class and dot are singles.
type single interface {
	one(re *regex, r rune) bool
}

type char rune

func (c char) one(re *regex, r rune) bool {
	if rune(c) == r {
		return true
	}
	return re.icase && fold(rune(c)) == fold(r)
}

// fold is the JavaScript case canonicalization of a non-Unicode regex
// (toUpperCase, kept only when it stays one character outside ASCII→non-ASCII).
func fold(r rune) rune {
	if r < 128 {
		if r >= 'a' && r <= 'z' {
			return r - 32
		}
		return r
	}
	u := unicode.ToUpper(r)
	if u < 128 {
		return r
	}
	return u
}

type rng struct{ lo, hi rune }

type class struct {
	ranges []rng
	subs   []*class
	neg    bool
	ready  bool      // ascii holds the answers below 128
	ascii  [4]uint64 // bits 0-127: case-sensitive; 128-255: ignoring case
}

// prepare records the class's answers for ASCII characters.
func (c *class) prepare() {
	if c.ready {
		return
	}
	for r := rune(0); r < 128; r++ {
		if c.has(r, false) {
			c.ascii[r>>6] |= 1 << (r & 63)
		}
		if c.has(r, true) {
			c.ascii[2+r>>6] |= 1 << (r & 63)
		}
	}
	c.ready = true
}

func (c *class) has(r rune, icase bool) bool {
	if c.ready && r >= 0 && r < 128 {
		k := r >> 6
		if icase {
			k += 2
		}
		return c.ascii[k]&(1<<(r&63)) != 0
	}
	in := c.raw(r)
	if !in && icase {
		for _, x := range [...]rune{unicode.ToLower(r), unicode.ToUpper(r), unicode.SimpleFold(r)} {
			if x != r && c.raw(x) {
				in = true
				break
			}
		}
	}
	return in != c.neg
}

func (c *class) raw(r rune) bool {
	for _, g := range c.ranges {
		if r >= g.lo && r <= g.hi {
			return true
		}
	}
	for _, s := range c.subs {
		if s.has(r, false) {
			return true
		}
	}
	return false
}

func (c *class) one(re *regex, r rune) bool { return c.has(r, re.icase) }

type dot struct{}

func (dot) one(re *regex, r rune) bool { return re.dotAll || !lineTerm(r) }

type bol struct{}

type eol struct{}

type boundary bool // true: \B

type group struct {
	n    int
	body node
}

type look struct {
	neg  bool
	body node
}

// behind is a lookbehind: some start before i from which the body ends
// exactly at i.
type behind struct {
	neg  bool
	body node
}

type backref int

type repeat struct {
	body     node
	min, max int // max -1: no limit
	greedy   bool
}

type empty struct{}

// ---- parser ----

type parser struct {
	src    []rune
	pos    int
	groups int
	total  int
}

func compile(source, flags string) (*regex, error) {
	re := &regex{}
	for _, f := range flags {
		switch f {
		case 'i':
			re.icase = true
		case 'm':
			re.multiline = true
		case 's':
			re.dotAll = true
		case 'g', 'y', 'u':
		default:
			return nil, fmt.Errorf("flag %c", f)
		}
	}
	p := &parser{src: []rune(source)}
	p.total = countGroups(p.src)
	n, err := p.alternation()
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.src) {
		return nil, fmt.Errorf("unexpected ) at %d", p.pos)
	}
	re.root, re.groups = n, p.groups
	re.prog, re.regs = program(n, p.groups)
	re.first, re.bol = firstOf(n)
	if re.first != nil {
		re.first.prepare()
	}
	return re, nil
}

// countGroups counts capturing groups (a \N backreference needs N ≤ total).
func countGroups(s []rune) int {
	n, inClass := 0, false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case inClass:
			if s[i] == ']' {
				inClass = false
			}
		case s[i] == '[':
			inClass = true
		case s[i] == '(':
			if i+1 >= len(s) || s[i+1] != '?' || i+2 < len(s) && s[i+2] == '<' && i+3 < len(s) && s[i+3] != '=' && s[i+3] != '!' {
				n++
			}
		}
	}
	return n
}

// firstOf returns the characters a match must start with, when the
// expression begins with a required single, and whether it begins with ^.
func firstOf(n node) (*class, bool) {
	switch v := n.(type) {
	case seq:
		for _, x := range v {
			switch x.(type) {
			case look, behind, boundary:
				continue
			}
			return firstOf(x)
		}
	case group:
		return firstOf(v.body)
	case char:
		return &class{ranges: []rng{{rune(v), rune(v)}}}, false
	case *class:
		return v, false
	case bol:
		return nil, true
	case repeat:
		if v.min > 0 {
			c, _ := firstOf(v.body)
			return c, false
		}
	case alt:
		all := &class{}
		for _, x := range v {
			c, _ := firstOf(x)
			if c == nil {
				return nil, false
			}
			all.subs = append(all.subs, c)
		}
		return all, false
	}
	return nil, false
}

func (p *parser) more() bool { return p.pos < len(p.src) }
func (p *parser) peek() rune { return p.src[p.pos] }

func (p *parser) alternation() (node, error) {
	var alts []node
	for {
		s, err := p.sequence()
		if err != nil {
			return nil, err
		}
		alts = append(alts, s)
		if p.more() && p.peek() == '|' {
			p.pos++
			continue
		}
		break
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return alt(alts), nil
}

func (p *parser) sequence() (node, error) {
	var s seq
	for p.more() && p.peek() != '|' && p.peek() != ')' {
		a, err := p.atom()
		if err != nil {
			return nil, err
		}
		a, err = p.quantifier(a)
		if err != nil {
			return nil, err
		}
		s = append(s, a)
	}
	switch len(s) {
	case 0:
		return empty{}, nil
	case 1:
		return s[0], nil
	}
	return s, nil
}

func (p *parser) quantifier(a node) (node, error) {
	if !p.more() {
		return a, nil
	}
	min, max := -1, -1
	switch p.peek() {
	case '*':
		min, max = 0, -1
		p.pos++
	case '+':
		min, max = 1, -1
		p.pos++
	case '?':
		min, max = 0, 1
		p.pos++
	case '{':
		lo, hi, n, ok := braces(p.src[p.pos:])
		if !ok {
			return a, nil
		}
		min, max = lo, hi
		p.pos += n
	default:
		return a, nil
	}
	switch a.(type) {
	case bol, eol, boundary:
		return nil, errors.New("nothing to repeat")
	}
	greedy := true
	if p.more() && p.peek() == '?' {
		greedy = false
		p.pos++
	}
	return repeat{body: a, min: min, max: max, greedy: greedy}, nil
}

// braces reads {n}, {n,} or {n,m}.
func braces(s []rune) (lo, hi, n int, ok bool) {
	i := 1
	num := func() (int, bool) {
		st := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == st {
			return 0, false
		}
		v, err := strconv.Atoi(string(s[st:i]))
		return v, err == nil
	}
	lo, ok = num()
	if !ok {
		return 0, 0, 0, false
	}
	hi = lo
	if i < len(s) && s[i] == ',' {
		i++
		hi = -1
		if i < len(s) && s[i] != '}' {
			if hi, ok = num(); !ok {
				return 0, 0, 0, false
			}
		}
	}
	if i >= len(s) || s[i] != '}' {
		return 0, 0, 0, false
	}
	return lo, hi, i + 1, true
}

func (p *parser) atom() (node, error) {
	c := p.peek()
	p.pos++
	switch c {
	case '.':
		return dot{}, nil
	case '^':
		return bol{}, nil
	case '$':
		return eol{}, nil
	case '[':
		return p.class()
	case '(':
		return p.group()
	case '\\':
		return p.escape()
	case '*', '+', '?':
		return nil, errors.New("nothing to repeat")
	}
	return char(c), nil
}

func (p *parser) group() (node, error) {
	kind := "capture"
	if p.more() && p.peek() == '?' {
		if p.pos+1 >= len(p.src) {
			return nil, errors.New("bad group")
		}
		switch p.src[p.pos+1] {
		case ':':
			kind, p.pos = "plain", p.pos+2
		case '=':
			kind, p.pos = "ahead", p.pos+2
		case '!':
			kind, p.pos = "not-ahead", p.pos+2
		case '<':
			if p.pos+2 < len(p.src) && (p.src[p.pos+2] == '=' || p.src[p.pos+2] == '!') {
				kind = "behind"
				if p.src[p.pos+2] == '!' {
					kind = "not-behind"
				}
				p.pos += 3
				break
			}
			// A named group: (?<name>…).
			end := p.pos + 2
			for end < len(p.src) && p.src[end] != '>' {
				end++
			}
			if end >= len(p.src) {
				return nil, errors.New("bad group name")
			}
			p.pos = end + 1
		default:
			return nil, errors.New("bad group")
		}
	}
	n := 0
	if kind == "capture" {
		p.groups++
		n = p.groups
	}
	body, err := p.alternation()
	if err != nil {
		return nil, err
	}
	if !p.more() || p.peek() != ')' {
		return nil, errors.New("missing )")
	}
	p.pos++
	switch kind {
	case "capture":
		return group{n: n, body: body}, nil
	case "ahead":
		return look{body: body}, nil
	case "not-ahead":
		return look{neg: true, body: body}, nil
	case "behind":
		return behind{body: body}, nil
	case "not-behind":
		return behind{neg: true, body: body}, nil
	}
	return body, nil
}

var (
	digits = &class{ranges: []rng{{'0', '9'}}}
	words  = &class{ranges: []rng{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}}
	spaces = &class{ranges: []rng{{'\t', '\r'}, {' ', ' '}, {0xa0, 0xa0}, {0x1680, 0x1680}, {0x2000, 0x200a}, {0x2028, 0x2029}, {0x202f, 0x202f}, {0x205f, 0x205f}, {0x3000, 0x3000}, {0xfeff, 0xfeff}}}
)

func negated(c *class) *class { return &class{subs: []*class{c}, neg: true} }

// classEscape is \d \D \w \W \s \S.
func classEscape(c rune) *class {
	switch c {
	case 'd':
		return digits
	case 'D':
		return negated(digits)
	case 'w':
		return words
	case 'W':
		return negated(words)
	case 's':
		return spaces
	case 'S':
		return negated(spaces)
	}
	return nil
}

func (p *parser) escape() (node, error) {
	if !p.more() {
		return nil, errors.New("\\ at end of pattern")
	}
	c := p.peek()
	p.pos++
	if cl := classEscape(c); cl != nil {
		return cl, nil
	}
	switch c {
	case 'b':
		return boundary(false), nil
	case 'B':
		return boundary(true), nil
	case 'k':
		if p.more() && p.peek() == '<' {
			return nil, errors.New("named backreferences are not supported")
		}
		return char('k'), nil
	}
	if c >= '1' && c <= '9' {
		st := p.pos - 1
		for p.more() && p.peek() >= '0' && p.peek() <= '9' {
			p.pos++
		}
		n, _ := strconv.Atoi(string(p.src[st:p.pos]))
		if n <= p.total {
			return backref(n), nil
		}
		// Annex B: an octal escape or the digit itself.
		p.pos = st
		return p.octal()
	}
	p.pos--
	r, err := p.charEscape(false)
	if err != nil {
		return nil, err
	}
	return char(r), nil
}

func (p *parser) octal() (node, error) {
	if p.peek() >= '8' {
		r := p.peek()
		p.pos++
		return char(r), nil
	}
	v := 0
	for n := 0; n < 3 && p.more() && p.peek() >= '0' && p.peek() <= '7' && v*8+int(p.peek()-'0') <= 0377; n++ {
		v = v*8 + int(p.peek()-'0')
		p.pos++
	}
	return char(rune(v)), nil
}

// charEscape reads the character of an escape after the backslash.
func (p *parser) charEscape(inClass bool) (rune, error) {
	c := p.peek()
	p.pos++
	switch c {
	case 't':
		return '\t', nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 'f':
		return '\f', nil
	case 'v':
		return '\v', nil
	case '0':
		if !p.more() || p.peek() < '0' || p.peek() > '9' {
			return 0, nil
		}
		p.pos--
		n, _ := p.octal()
		return rune(n.(char)), nil
	case 'b':
		if inClass {
			return '\b', nil
		}
	case 'c':
		if p.more() && (p.peek() >= 'a' && p.peek() <= 'z' || p.peek() >= 'A' && p.peek() <= 'Z') {
			r := p.peek() % 32
			p.pos++
			return r, nil
		}
		p.pos--
		return '\\', nil
	case 'x':
		if v, ok := hex(p.src[p.pos:], 2); ok {
			p.pos += 2
			return v, nil
		}
		return 'x', nil
	case 'u':
		if p.more() && p.peek() == '{' {
			end := p.pos + 1
			for end < len(p.src) && p.src[end] != '}' {
				end++
			}
			if v, err := strconv.ParseUint(string(p.src[p.pos+1:end]), 16, 32); err == nil && end < len(p.src) {
				p.pos = end + 1
				return rune(v), nil
			}
			return 'u', nil
		}
		if v, ok := hex(p.src[p.pos:], 4); ok {
			p.pos += 4
			return v, nil
		}
		return 'u', nil
	}
	if inClass && c >= '1' && c <= '7' {
		p.pos--
		n, _ := p.octal()
		return rune(n.(char)), nil
	}
	return c, nil
}

func hex(s []rune, n int) (rune, bool) {
	if len(s) < n {
		return 0, false
	}
	v, err := strconv.ParseUint(string(s[:n]), 16, 32)
	return rune(v), err == nil
}

func (p *parser) class() (node, error) {
	c := &class{}
	if p.more() && p.peek() == '^' {
		c.neg = true
		p.pos++
	}
	for {
		if !p.more() {
			return nil, errors.New("missing ]")
		}
		if p.peek() == ']' {
			p.pos++
			return c, nil
		}
		lo, set, err := p.classAtom()
		if err != nil {
			return nil, err
		}
		if set != nil {
			c.subs = append(c.subs, set)
			continue
		}
		if p.pos+1 < len(p.src) && p.peek() == '-' && p.src[p.pos+1] != ']' {
			save := p.pos
			p.pos++
			hi, set2, err := p.classAtom()
			if err != nil {
				return nil, err
			}
			if set2 != nil {
				// [a-\d]: Annex B reads -, a and the set literally.
				c.ranges = append(c.ranges, rng{lo, lo}, rng{'-', '-'})
				c.subs = append(c.subs, set2)
				continue
			}
			if hi < lo {
				p.pos = save
				return nil, errors.New("range out of order")
			}
			c.ranges = append(c.ranges, rng{lo, hi})
			continue
		}
		c.ranges = append(c.ranges, rng{lo, lo})
	}
}

func (p *parser) classAtom() (rune, *class, error) {
	c := p.peek()
	p.pos++
	if c != '\\' {
		return c, nil, nil
	}
	if !p.more() {
		return 0, nil, errors.New("\\ at end of pattern")
	}
	if set := classEscape(p.peek()); set != nil {
		p.pos++
		return 0, set, nil
	}
	r, err := p.charEscape(true)
	return r, nil, err
}
