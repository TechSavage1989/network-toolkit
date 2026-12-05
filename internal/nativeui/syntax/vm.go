package syntax

// The matcher is a backtracking machine over a compiled program with an
// explicit stack, so a match allocates nothing once its matcher (taken from
// the expression's pool) has grown its stacks. Its results are exactly
// those of a recursive backtracking matcher (ref_test.go keeps one and
// compares them): alternatives in order, greedy and lazy repeats, an empty
// iteration past the minimum ends a loop, lookarounds are atomic, and a
// group's capture is written when the group ends.

type opcode uint8

const (
	opChar opcode = iota
	opClass
	opAny
	opBol
	opEol
	opWordB      // neg: \B
	opSplit      // try x, then y
	opJmp        // to x
	opGroupStart // regs[n] = i
	opGroupEnd   // caps of group n = regs[a], i
	opBackref    // group n
	opLook       // body at x (ends with opMatch), then y; neg, behind
	opStar       // a single (s) repeated min..max, greedy or lazy
	opRepStart   // count regs[n] = 0
	opRepLoop    // count regs[n]: body at x, exit y
	opRepBody    // iteration start regs[n+1] = i
	opRepEnd     // count regs[n]++, back to x
	opMatch
)

type inst struct {
	op     opcode
	neg    bool
	behind bool
	greedy bool
	r      rune
	cls    *class
	s      single
	n, a   int
	min    int
	max    int
	x, y   int
}

type frameKind uint8

const (
	fBranch frameKind = iota // resume at pc, i
	fCap                     // caps[a] = b
	fReg                     // regs[a] = b
	fSnap                    // caps = snaps[a:]
	fStarG                   // greedy star: next count a down to b, at pc, base i
	fStarL                   // lazy star at pc (the opStar), base i, count a
)

type frame struct {
	kind frameKind
	pc   int32
	i    int32
	a, b int32
}

type matcher struct {
	re    *regex
	prog  []inst
	text  []rune
	caps  []int
	regs  []int
	stack []frame
	snaps []int
	steps int
	limit int // a smaller budget than stepBudget when set (Regexp.Exec)
	dead  bool
}

// ---- compiler ----

type compiler struct {
	prog []inst
	regs int
}

func program(n node, groups int) ([]inst, int) {
	c := &compiler{regs: groups + 1}
	c.emit(n)
	c.add(inst{op: opMatch})
	return c.prog, c.regs
}

func (c *compiler) add(in inst) int {
	c.prog = append(c.prog, in)
	return len(c.prog) - 1
}

func (c *compiler) emit(n node) {
	switch v := n.(type) {
	case seq:
		for _, x := range v {
			c.emit(x)
		}
	case alt:
		var jumps []int
		for k, x := range v {
			if k == len(v)-1 {
				c.emit(x)
				break
			}
			split := c.add(inst{op: opSplit})
			c.prog[split].x = len(c.prog)
			c.emit(x)
			jumps = append(jumps, c.add(inst{op: opJmp}))
			c.prog[split].y = len(c.prog)
		}
		for _, j := range jumps {
			c.prog[j].x = len(c.prog)
		}
	case char:
		c.add(inst{op: opChar, r: rune(v)})
	case *class:
		v.prepare()
		c.add(inst{op: opClass, cls: v})
	case dot:
		c.add(inst{op: opAny})
	case bol:
		c.add(inst{op: opBol})
	case eol:
		c.add(inst{op: opEol})
	case boundary:
		c.add(inst{op: opWordB, neg: bool(v)})
	case group:
		c.add(inst{op: opGroupStart, n: v.n})
		c.emit(v.body)
		c.add(inst{op: opGroupEnd, n: v.n, a: v.n})
	case look:
		c.lookaround(v.body, v.neg, false)
	case behind:
		c.lookaround(v.body, v.neg, true)
	case backref:
		c.add(inst{op: opBackref, n: int(v)})
	case repeat:
		if s, ok := v.body.(single); ok {
			if cl, ok := s.(*class); ok {
				cl.prepare()
			}
			c.add(inst{op: opStar, s: s, min: v.min, max: v.max, greedy: v.greedy})
			return
		}
		reg := c.regs
		c.regs += 2
		c.add(inst{op: opRepStart, n: reg})
		loop := c.add(inst{op: opRepLoop, n: reg, min: v.min, max: v.max, greedy: v.greedy})
		c.prog[loop].x = c.add(inst{op: opRepBody, n: reg})
		c.emit(v.body)
		c.add(inst{op: opRepEnd, n: reg, min: v.min, x: loop})
		c.prog[loop].y = len(c.prog)
	case empty:
	default:
		panic("syntax: unknown regular expression node")
	}
}

func (c *compiler) lookaround(body node, neg, behind bool) {
	at := c.add(inst{op: opLook, neg: neg, behind: behind})
	jump := c.add(inst{op: opJmp})
	c.prog[at].x = len(c.prog)
	c.emit(body)
	c.add(inst{op: opMatch})
	c.prog[jump].x = len(c.prog)
	c.prog[at].y = len(c.prog)
}

// ---- matcher ----

func (re *regex) matcher(text []rune, limit int) *matcher {
	m, _ := re.pool.Get().(*matcher)
	if m == nil {
		m = &matcher{re: re, prog: re.prog, caps: make([]int, 2*(re.groups+1)), regs: make([]int, re.regs)}
	}
	m.text, m.limit, m.steps, m.dead = text, limit, 0, false
	return m
}

func (re *regex) release(m *matcher) {
	m.text = nil
	m.stack = m.stack[:0]
	m.snaps = m.snaps[:0]
	if cap(m.stack) > 1<<16 {
		m.stack = nil
	}
	if cap(m.snaps) > 1<<16 {
		m.snaps = nil
	}
	re.pool.Put(m)
}

// search finds the first match at or after from; the match is in m.caps.
func (m *matcher) search(from int) bool {
	re, text := m.re, m.text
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
		end, ok := m.run(0, s, -1)
		if m.dead {
			return false
		}
		if ok {
			m.caps[0], m.caps[1] = s, end
			return true
		}
	}
	return false
}

func (m *matcher) step() bool {
	m.steps++
	if m.steps > stepBudget || m.limit > 0 && m.steps > m.limit {
		m.dead = true
		return false
	}
	return true
}

func fr(kind frameKind, pc, i, a, b int) frame {
	return frame{kind, int32(pc), int32(i), int32(a), int32(b)}
}

func (m *matcher) push(f frame) { m.stack = append(m.stack, f) }

func (m *matcher) setCap(k, v int) {
	m.push(fr(fCap, 0, 0, k, m.caps[k]))
	m.caps[k] = v
}

func (m *matcher) setReg(k, v int) {
	m.push(fr(fReg, 0, 0, k, m.regs[k]))
	m.regs[k] = v
}

// run matches the program from pc at i and returns where it ended; with
// want ≥ 0 a match must end exactly there. Everything it pushed is gone
// when it returns: undone on failure, dropped on success.
func (m *matcher) run(pc, i, want int) (int, bool) {
	base := len(m.stack)
	text, prog, re := m.text, m.prog, m.re
	for {
		in := &prog[pc]
		ok := true
		switch in.op {
		case opChar:
			ok = m.step() && i < len(text) && (text[i] == in.r || re.icase && fold(text[i]) == fold(in.r))
			if ok {
				i++
				pc++
			}
		case opClass:
			ok = m.step() && i < len(text) && in.cls.has(text[i], re.icase)
			if ok {
				i++
				pc++
			}
		case opAny:
			ok = m.step() && i < len(text) && (re.dotAll || !lineTerm(text[i]))
			if ok {
				i++
				pc++
			}
		case opBol:
			ok = i == 0 || re.multiline && lineTerm(text[i-1])
			pc++
		case opEol:
			ok = i == len(text) || re.multiline && lineTerm(text[i])
			pc++
		case opWordB:
			before := i > 0 && isWord(text[i-1])
			after := i < len(text) && isWord(text[i])
			ok = (before != after) != in.neg
			pc++
		case opSplit:
			m.push(fr(fBranch, in.y, i, 0, 0))
			pc = in.x
		case opJmp:
			pc = in.x
		case opGroupStart:
			m.setReg(in.n, i)
			pc++
		case opGroupEnd:
			m.setCap(2*in.n, m.regs[in.a])
			m.setCap(2*in.n+1, i)
			pc++
		case opBackref:
			s, e := m.caps[2*in.n], m.caps[2*in.n+1]
			if s >= 0 && e >= 0 {
				n := e - s
				ok = i+n <= len(text)
				for j := 0; ok && j < n; j++ {
					a, c := text[s+j], text[i+j]
					ok = a == c || re.icase && fold(a) == fold(c)
				}
				if ok {
					i += n
				}
			}
			pc++
		case opLook:
			ok = m.look(in, i)
			pc = in.y
		case opStar:
			ok = m.star(in, pc, &i)
			pc++
		case opRepStart:
			m.setReg(in.n, 0)
			pc++
		case opRepLoop:
			ok = m.step()
			count := m.regs[in.n]
			switch {
			case count < in.min:
				pc = in.x
			case in.max >= 0 && count >= in.max:
				pc = in.y
			case in.greedy:
				m.push(fr(fBranch, in.y, i, 0, 0))
				pc = in.x
			default:
				m.push(fr(fBranch, in.x, i, 0, 0))
				pc = in.y
			}
		case opRepBody:
			m.setReg(in.n+1, i)
			pc++
		case opRepEnd:
			// An empty iteration past the minimum ends the loop.
			ok = !(i == m.regs[in.n+1] && m.regs[in.n] >= in.min)
			if ok {
				m.setReg(in.n, m.regs[in.n]+1)
				pc = in.x
			}
		case opMatch:
			if want < 0 || i == want {
				m.stack = m.stack[:base]
				return i, true
			}
			ok = false
		}
		if ok {
			continue
		}
		if pc, i, ok = m.back(base); !ok {
			return 0, false
		}
	}
}

// back undoes the stack down to the newest choice above base and returns
// where to resume; false when there is none (or the budget ran out).
func (m *matcher) back(base int) (int, int, bool) {
	for len(m.stack) > base {
		if m.dead {
			m.stack = m.stack[:base]
			return 0, 0, false
		}
		top := len(m.stack) - 1
		f := m.stack[top]
		m.stack = m.stack[:top]
		pc, i, a, b := int(f.pc), int(f.i), int(f.a), int(f.b)
		switch f.kind {
		case fBranch:
			return pc, i, true
		case fCap:
			m.caps[a] = b
		case fReg:
			m.regs[a] = b
		case fSnap:
			copy(m.caps, m.snaps[a:])
			m.snaps = m.snaps[:a]
		case fStarG:
			if a > b {
				m.stack = append(m.stack, frame{fStarG, f.pc, f.i, f.a - 1, f.b})
			}
			return pc, i + a, true
		case fStarL:
			in := &m.prog[pc]
			at := i + a
			if in.max >= 0 && a >= in.max || at >= len(m.text) || !in.s.one(m.re, m.text[at]) || !m.step() {
				continue
			}
			m.stack = append(m.stack, frame{fStarL, f.pc, f.i, f.a + 1, 0})
			return pc + 1, at + 1, true
		}
	}
	return 0, 0, false
}

// star matches a repeated single at *i (pc is the opStar).
func (m *matcher) star(in *inst, pc int, i *int) bool {
	base, text := *i, m.text
	if !in.greedy {
		for c := 0; c < in.min; c++ {
			if base+c >= len(text) || !in.s.one(m.re, text[base+c]) || !m.step() {
				return false
			}
		}
		if in.max < 0 || in.min < in.max {
			m.push(fr(fStarL, pc, base, in.min, 0))
		}
		*i = base + in.min
		return true
	}
	n := 0
	for (in.max < 0 || n < in.max) && base+n < len(text) && in.s.one(m.re, text[base+n]) {
		n++
		if !m.step() {
			return false
		}
	}
	if n < in.min {
		return false
	}
	if n > in.min {
		m.push(fr(fStarG, pc+1, base, n-1, in.min))
	}
	*i = base + n
	return true
}

// look runs a lookaround at i. It is atomic: the body's first match is
// the only one tried. A positive lookaround keeps the body's captures
// until something before it is undone.
func (m *matcher) look(in *inst, i int) bool {
	off := len(m.snaps)
	m.snaps = append(m.snaps, m.caps...)
	ok := false
	if in.behind {
		for j := i; j >= 0 && !ok && !m.dead; j-- {
			_, ok = m.run(in.x, j, i)
		}
	} else {
		_, ok = m.run(in.x, i, -1)
	}
	if m.dead {
		m.snaps = m.snaps[:off]
		return false
	}
	if in.neg || !ok {
		copy(m.caps, m.snaps[off:])
		m.snaps = m.snaps[:off]
		return in.neg && !ok
	}
	m.push(fr(fSnap, 0, 0, off, 0))
	return true
}

// execAll finds the first match at or after from and returns the start
// and end of the match and of every group (-1 for a group that did not
// take part); nil when there is none or the budget ran out.
func (re *regex) execAll(text []rune, from int) []int {
	m := re.matcher(text, 0)
	defer re.release(m)
	if m.search(from) {
		return append([]int(nil), m.caps...)
	}
	return nil
}

// exec finds the first match at or after from: start, end and group 1
// (g1s, g1e; -1 when it did not take part).
func (re *regex) exec(text []rune, from int) (start, end, g1s, g1e int, ok bool, err error) {
	m := re.matcher(text, 0)
	defer re.release(m)
	if !m.search(from) {
		if m.dead {
			return 0, 0, -1, -1, false, errBudget
		}
		return 0, 0, -1, -1, false, nil
	}
	g1s, g1e = -1, -1
	if re.groups >= 1 {
		g1s, g1e = m.caps[2], m.caps[3]
	}
	return m.caps[0], m.caps[1], g1s, g1e, true, nil
}
