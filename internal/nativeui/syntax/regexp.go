package syntax

// Regexp exposes the JavaScript regular expression engine to other native
// pages, so the app has one: the Terminal's highlighting (a port of
// terminal-highlight.js and terminal-syntax-rules.js) runs its own patterns
// and imported MobaXterm rule sets on it.

// ErrTooSlow is returned when a match runs past its step budget.
var ErrTooSlow = errBudget

// Regexp is a compiled JavaScript regular expression (flags i, m, s; g, y
// and u are accepted and ignored). Positions are rune indexes.
type Regexp struct{ re *regex }

// Compile compiles source with flags as JavaScript's RegExp(source, flags).
func Compile(source, flags string) (*Regexp, error) {
	re, err := compile(source, flags)
	if err != nil {
		return nil, err
	}
	return &Regexp{re}, nil
}

// MustCompile is Compile for patterns known to be valid.
func MustCompile(source, flags string) *Regexp {
	r, err := Compile(source, flags)
	if err != nil {
		panic("syntax: " + source + ": " + err.Error())
	}
	return r
}

// Groups is the number of capturing groups.
func (r *Regexp) Groups() int { return r.re.groups }

// Exec finds the first match at or after from (exec with lastIndex from)
// and returns the start and end of the match and of every group, -1 for a
// group that did not take part; nil when there is none. steps limits the
// work (0: the engine's own budget); past it the error is ErrTooSlow.
func (r *Regexp) Exec(text []rune, from, steps int) (out []int, err error) {
	re := r.re
	m := &matcher{re: re, text: text, caps: make([]int, 2*(re.groups+1)), limit: steps}
	defer func() {
		if v := recover(); v != nil {
			if v != errBudget {
				panic(v)
			}
			out, err = nil, ErrTooSlow
		}
	}()
	for s := from; s <= len(text); s++ {
		if re.bol && s > 0 && !(re.multiline && lineTerm(text[s-1])) {
			continue
		}
		if re.first != nil && (s >= len(text) || !re.first.has(text[s], re.icase)) {
			continue
		}
		for i := range m.caps {
			m.caps[i] = -1
		}
		if re.root.match(m, s, func(i int) bool {
			out = append([]int(nil), m.caps...)
			out[0], out[1] = s, i
			return true
		}) {
			return out, nil
		}
	}
	return nil, nil
}
