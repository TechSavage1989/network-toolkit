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
func (r *Regexp) Exec(text []rune, from, steps int) ([]int, error) {
	re := r.re
	m := re.matcher(text, steps)
	defer re.release(m)
	if m.search(from) {
		return append([]int(nil), m.caps...), nil
	}
	if m.dead {
		return nil, ErrTooSlow
	}
	return nil, nil
}
