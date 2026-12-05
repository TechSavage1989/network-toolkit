package syntax

// A recursive backtracking matcher, the engine before vm.go, kept to check
// that the machine gives exactly its results.

type refMatcher struct {
	re    *regex
	text  []rune
	caps  []int
	steps int
	limit int // a smaller budget than stepBudget when set (Regexp.Exec)
}

// refLimit is the budget of the reference (and of the machine in the
// comparisons), small so that slow random expressions end quickly.
const refLimit = 200_000

type cont func(i int) bool

type refNode interface {
	match(m *refMatcher, i int, k cont) bool
}

func (m *refMatcher) step() {
	m.steps++
	if m.steps > stepBudget || m.limit > 0 && m.steps > m.limit {
		panic(errBudget)
	}
}

// execAll finds the first match at or after from and returns the start
// and end of the match and of every group (-1 for a group that did not
// take part); nil when there is none or the budget ran out.
func (re *regex) refExecAll(text []rune, from int) []int {
	m := &refMatcher{re: re, text: text, caps: make([]int, 2*(re.groups+1)), limit: refLimit}
	var out []int
	func() {
		defer func() {
			if r := recover(); r != nil && r != errBudget {
				panic(r)
			}
		}()
		for s := from; s <= len(text) && out == nil; s++ {
			for i := range m.caps {
				m.caps[i] = -1
			}
			re.root.(refNode).match(m, s, func(i int) bool {
				out = append([]int(nil), m.caps...)
				out[0], out[1] = s, i
				return true
			})
		}
	}()
	return out
}

// exec finds the first match at or after from: start, end and group 1
// (g1s, g1e; -1 when it did not take part).
func (re *regex) refExec(text []rune, from int) (start, end, g1s, g1e int, ok bool, err error) {
	m := &refMatcher{re: re, text: text, caps: make([]int, 2*(re.groups+1)), limit: refLimit}
	defer func() {
		if r := recover(); r != nil {
			if r == errBudget {
				err = errBudget
				ok = false
				return
			}
			panic(r)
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
		end := -1
		if re.root.(refNode).match(m, s, func(i int) bool { end = i; return true }) {
			g1s, g1e = -1, -1
			if re.groups >= 1 {
				g1s, g1e = m.caps[2], m.caps[3]
			}
			return s, end, g1s, g1e, true, nil
		}
	}
	return 0, 0, -1, -1, false, nil
}

// ---- nodes ----

func (s seq) match(m *refMatcher, i int, k cont) bool { return s.at(0, m, i, k) }
func (s seq) at(n int, m *refMatcher, i int, k cont) bool {
	if n == len(s) {
		return k(i)
	}
	return s[n].(refNode).match(m, i, func(j int) bool { return s.at(n+1, m, j, k) })
}

func (a alt) match(m *refMatcher, i int, k cont) bool {
	for _, n := range a {
		if n.(refNode).match(m, i, k) {
			return true
		}
	}
	return false
}

func (c char) match(m *refMatcher, i int, k cont) bool {
	m.step()
	return i < len(m.text) && c.one(m.re, m.text[i]) && k(i+1)
}

func (c *class) match(m *refMatcher, i int, k cont) bool {
	m.step()
	return i < len(m.text) && c.has(m.text[i], m.re.icase) && k(i+1)
}

func (d dot) match(m *refMatcher, i int, k cont) bool {
	m.step()
	return i < len(m.text) && d.one(m.re, m.text[i]) && k(i+1)
}

func (bol) match(m *refMatcher, i int, k cont) bool {
	if i == 0 || m.re.multiline && lineTerm(m.text[i-1]) {
		return k(i)
	}
	return false
}

func (eol) match(m *refMatcher, i int, k cont) bool {
	if i == len(m.text) || m.re.multiline && lineTerm(m.text[i]) {
		return k(i)
	}
	return false
}

func (b boundary) match(m *refMatcher, i int, k cont) bool {
	before := i > 0 && isWord(m.text[i-1])
	after := i < len(m.text) && isWord(m.text[i])
	if (before != after) != bool(b) {
		return k(i)
	}
	return false
}

func (g group) match(m *refMatcher, i int, k cont) bool {
	os, oe := m.caps[2*g.n], m.caps[2*g.n+1]
	if g.body.(refNode).match(m, i, func(j int) bool {
		ps, pe := m.caps[2*g.n], m.caps[2*g.n+1]
		m.caps[2*g.n], m.caps[2*g.n+1] = i, j
		if k(j) {
			return true
		}
		m.caps[2*g.n], m.caps[2*g.n+1] = ps, pe
		return false
	}) {
		return true
	}
	m.caps[2*g.n], m.caps[2*g.n+1] = os, oe
	return false
}

func (l look) match(m *refMatcher, i int, k cont) bool {
	saved := append([]int(nil), m.caps...)
	ok := l.body.(refNode).match(m, i, func(int) bool { return true })
	if l.neg {
		copy(m.caps, saved)
		if ok {
			return false
		}
		return k(i)
	}
	if !ok {
		copy(m.caps, saved)
		return false
	}
	if k(i) {
		return true
	}
	copy(m.caps, saved)
	return false
}

func (b behind) match(m *refMatcher, i int, k cont) bool {
	saved := append([]int(nil), m.caps...)
	ok := false
	for j := i; j >= 0 && !ok; j-- {
		ok = b.body.(refNode).match(m, j, func(e int) bool { return e == i })
	}
	if ok != b.neg && k(i) {
		return true
	}
	copy(m.caps, saved)
	return false
}

func (b backref) match(m *refMatcher, i int, k cont) bool {
	s, e := m.caps[2*int(b)], m.caps[2*int(b)+1]
	if s < 0 || e < 0 {
		return k(i)
	}
	n := e - s
	if i+n > len(m.text) {
		return false
	}
	for j := 0; j < n; j++ {
		a, c := m.text[s+j], m.text[i+j]
		if a != c && !(m.re.icase && fold(a) == fold(c)) {
			return false
		}
	}
	return k(i + n)
}

func (r repeat) match(m *refMatcher, i int, k cont) bool {
	if s, ok := r.body.(single); ok {
		n := 0
		for (r.max < 0 || n < r.max) && i+n < len(m.text) && s.one(m.re, m.text[i+n]) {
			n++
			m.step()
		}
		if n < r.min {
			return false
		}
		if r.greedy {
			for c := n; c >= r.min; c-- {
				if k(i + c) {
					return true
				}
			}
			return false
		}
		for c := r.min; c <= n; c++ {
			if k(i + c) {
				return true
			}
		}
		return false
	}
	return r.from(m, 0, i, k)
}

func (r repeat) from(m *refMatcher, count, i int, k cont) bool {
	m.step()
	more := func() bool {
		if r.max >= 0 && count >= r.max {
			return false
		}
		return r.body.(refNode).match(m, i, func(j int) bool {
			if j == i && count >= r.min {
				return false // an empty iteration past the minimum ends the loop
			}
			return r.from(m, count+1, j, k)
		})
	}
	if count < r.min {
		return more()
	}
	if r.greedy {
		return more() || k(i)
	}
	return k(i) || more()
}

func (empty) match(m *refMatcher, i int, k cont) bool { return k(i) }
