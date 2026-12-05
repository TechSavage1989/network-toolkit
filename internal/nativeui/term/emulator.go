package term

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// MouseMode is the mouse reporting a program asked for.
type MouseMode int

const (
	MouseOff   MouseMode = iota
	MouseX10             // 9: presses only
	MouseVT200           // 1000: presses and releases
	MouseDrag            // 1002: plus motion with a button down
	MouseAny             // 1003: all motion
)

// Options are the Terminal behaviour settings that change how output is read
// (terminal-behavior.js: lfImpliesCr is xterm's convertEol).
type Options struct {
	Scrollback  int
	ConvertEol  bool
	CrImpliesLf bool
}

// Emulator is one terminal: parser plus screen. It is not safe for
// concurrent use; the Terminal view feeds it on the window thread.
type Emulator struct {
	cols, rows int
	opts       Options

	main, alt *buffer
	cur       *buffer
	attr      Attr

	// Modes.
	autoWrap       bool
	origin         bool
	insert         bool
	newline        bool // LNM
	CursorVisible  bool
	AppCursorKeys  bool
	AppKeypad      bool
	BracketedPaste bool
	ReverseVideo   bool
	Mouse          MouseMode
	MouseSGR       bool
	FocusEvents    bool
	CursorBlink    bool
	// CursorShape is DECSCUSR: 0 default, 1-2 block, 3-4 underline, 5-6 bar.
	CursorShape int

	charsets [4]byte
	gl       int
	tabs     []bool

	title string

	// parser state
	state    int
	params   []int
	subs     []bool // subs[i]: params[i] followed ':' (colon sub-parameter)
	paramCur int
	hasParam bool
	inter    []byte
	private  byte
	osc      []byte
	utf      []byte
	lastChar rune

	// Reply receives answers to queries (DA, DSR), to be sent to the host.
	Reply func([]byte)
	// OnTitle is called when a program sets the window title.
	OnTitle func(string)
	// OnBell is called for BEL.
	OnBell func()
	// Changed counts screen changes, so the view knows when to repaint.
	Changed uint64
	// Scrolled counts lines that moved into the scrollback (for the view
	// to keep a scrolled-up position steady).
	Scrolled uint64
}

const (
	stGround = iota
	stEscape
	stEscInter
	stCSI
	stCSIIgnore
	stOSC
	stOSCEsc
	stString // DCS, SOS, PM, APC: ignored until ST
	stStringEsc
	stCharset
)

// New makes an emulator of cols x rows.
func New(cols, rows int, opts Options) *Emulator {
	if cols < 2 {
		cols = 2
	}
	if rows < 1 {
		rows = 1
	}
	if opts.Scrollback <= 0 {
		opts.Scrollback = 10000
	}
	e := &Emulator{cols: cols, rows: rows, opts: opts}
	e.main = e.newBuffer(opts.Scrollback)
	e.alt = e.newBuffer(0)
	e.cur = e.main
	e.reset()
	return e
}

func (e *Emulator) newBuffer(scrollback int) *buffer {
	b := &buffer{scrollback: scrollback, bottom: e.rows - 1}
	for i := 0; i < e.rows; i++ {
		b.lines = append(b.lines, newLine(e.cols, Attr{}))
	}
	return b
}

func (e *Emulator) reset() {
	e.attr = Attr{}
	e.autoWrap, e.origin, e.insert, e.newline = true, false, false, false
	e.CursorVisible, e.AppCursorKeys, e.AppKeypad, e.BracketedPaste = true, false, false, false
	e.ReverseVideo, e.Mouse, e.MouseSGR, e.FocusEvents = false, MouseOff, false, false
	e.CursorShape = 0
	e.charsets = [4]byte{'B', 'B', 'B', 'B'}
	e.gl = 0
	e.resetTabs()
	e.main.top, e.main.bottom = 0, e.rows-1
	e.alt.top, e.alt.bottom = 0, e.rows-1
	e.main.saved, e.alt.saved = savedCursor{}, savedCursor{}
}

func (e *Emulator) resetTabs() {
	e.tabs = make([]bool, e.cols)
	for i := 8; i < e.cols; i += 8 {
		e.tabs[i] = true
	}
}

// SetOptions changes the behaviour settings; a smaller scrollback trims.
func (e *Emulator) SetOptions(o Options) {
	if o.Scrollback <= 0 {
		o.Scrollback = 10000
	}
	e.opts = o
	e.main.scrollback = o.Scrollback
	e.trim(e.main)
	e.Changed++
}

// Size returns columns and rows.
func (e *Emulator) Size() (cols, rows int) { return e.cols, e.rows }

// Title is the last window title a program set.
func (e *Emulator) Title() string { return e.title }

// AltScreen reports whether the alternate screen is shown.
func (e *Emulator) AltScreen() bool { return e.cur == e.alt }

// Cursor returns the cursor column and row on the screen.
func (e *Emulator) Cursor() (x, y int) {
	x = e.cur.x
	if x >= e.cols {
		x = e.cols - 1
	}
	return x, e.cur.y
}

// Lines is the number of lines held (scrollback plus screen).
func (e *Emulator) Lines() int { return len(e.cur.lines) }

// Trimmed is the number of lines dropped from the top of the scrollback.
func (e *Emulator) Trimmed() int { return e.cur.trimmed }

// Line returns line i of scrollback plus screen (0 is the oldest held).
func (e *Emulator) Line(i int) *Line {
	if i < 0 || i >= len(e.cur.lines) {
		return nil
	}
	return e.cur.lines[i]
}

// MainLines and MainLine read the normal screen and its scrollback while
// the alternate screen is shown (transcripts).
func (e *Emulator) MainLines() int { return len(e.main.lines) }
func (e *Emulator) MainLine(i int) *Line {
	if i < 0 || i >= len(e.main.lines) {
		return nil
	}
	return e.main.lines[i]
}

// ScreenLine returns screen row y.
func (e *Emulator) ScreenLine(y int) *Line { return e.cur.row(e.rows, y) }

// ClearScrollback drops every line above the screen (Clear scrollback).
func (e *Emulator) ClearScrollback() {
	b := e.main
	n := len(b.lines) - e.rows
	if n > 0 {
		b.lines = append([]*Line(nil), b.lines[n:]...)
		b.trimmed += n
	}
	e.Changed++
}

// Write feeds output from the host.
func (e *Emulator) Write(p []byte) {
	for len(p) > 0 {
		if len(e.utf) > 0 {
			e.utf = append(e.utf, p[0])
			p = p[1:]
			if utf8.FullRune(e.utf) {
				r, _ := utf8.DecodeRune(e.utf)
				e.utf = e.utf[:0]
				e.input(r)
			} else if len(e.utf) >= utf8.UTFMax {
				e.utf = e.utf[:0]
				e.input(utf8.RuneError)
			}
			continue
		}
		b := p[0]
		if b < 0x80 {
			p = p[1:]
			e.input(rune(b))
			continue
		}
		if !utf8.FullRune(p) {
			e.utf = append(e.utf[:0], p...)
			return
		}
		r, n := utf8.DecodeRune(p)
		p = p[n:]
		e.input(r)
	}
	e.Changed++
}

// WriteString feeds a string.
func (e *Emulator) WriteString(s string) { e.Write([]byte(s)) }

func (e *Emulator) input(r rune) {
	// Controls that act in any state (VT500 "anywhere" transitions).
	switch {
	case r == 0x18 || r == 0x1a: // CAN, SUB
		e.state = stGround
		return
	case r == 0x1b:
		switch e.state {
		case stOSC:
			e.state = stOSCEsc
		case stString:
			e.state = stStringEsc
		default:
			e.clearParams()
			e.state = stEscape
		}
		return
	}
	switch e.state {
	case stGround:
		if r < 0x20 || r == 0x7f {
			e.control(r)
			return
		}
		if r >= 0x80 && r < 0xa0 {
			e.c1(r)
			return
		}
		e.print(r)
	case stEscape:
		e.escape(r)
	case stEscInter:
		e.escInter(r)
	case stCharset:
		e.charsets[e.inter[0]] = byte(r)
		e.state = stGround
	case stCSI, stCSIIgnore:
		e.csiInput(r)
	case stOSC:
		switch {
		case r == 0x07:
			e.oscEnd()
		case r == 0x9c:
			e.oscEnd()
		case r < 0x20:
		default:
			if len(e.osc) < 4096 {
				e.osc = utf8.AppendRune(e.osc, r)
			}
		}
	case stOSCEsc:
		if r == '\\' {
			e.oscEnd()
			return
		}
		e.oscEnd()
		e.clearParams()
		e.state = stEscape
		e.escape(r)
	case stString:
		if r == 0x9c {
			e.state = stGround
		}
	case stStringEsc:
		e.state = stGround
		if r != '\\' {
			e.clearParams()
			e.state = stEscape
			e.escape(r)
		}
	}
}

func (e *Emulator) clearParams() {
	e.params = e.params[:0]
	e.subs = e.subs[:0]
	e.paramCur, e.hasParam = 0, false
	e.inter = e.inter[:0]
	e.private = 0
}

func (e *Emulator) c1(r rune) {
	switch r {
	case 0x84:
		e.index()
	case 0x85:
		e.carriageReturn()
		e.index()
	case 0x88:
		e.setTab()
	case 0x8d:
		e.reverseIndex()
	case 0x90, 0x98, 0x9e, 0x9f:
		e.state = stString
	case 0x9b:
		e.clearParams()
		e.state = stCSI
	case 0x9d:
		e.osc = e.osc[:0]
		e.state = stOSC
	}
}

func (e *Emulator) control(r rune) {
	switch r {
	case 0x07:
		if e.OnBell != nil {
			e.OnBell()
		}
	case 0x08:
		e.backspace()
	case 0x09:
		e.tab(1)
	case 0x0a, 0x0b, 0x0c:
		if e.opts.ConvertEol || e.newline {
			e.carriageReturn()
		}
		e.index()
	case 0x0d:
		e.carriageReturn()
		if e.opts.CrImpliesLf {
			e.index()
		}
	case 0x0e:
		e.gl = 1
	case 0x0f:
		e.gl = 0
	}
}

// decSpecial is the DEC Special Graphics set (line drawing), as xterm.js.
var decSpecial = map[rune]rune{
	'`': '◆', 'a': '▒', 'b': '␉', 'c': '␌', 'd': '␍', 'e': '␊', 'f': '°', 'g': '±',
	'h': '␤', 'i': '␋', 'j': '┘', 'k': '┐', 'l': '┌', 'm': '└', 'n': '┼', 'o': '⎺',
	'p': '⎻', 'q': '─', 'r': '⎼', 's': '⎽', 't': '├', 'u': '┤', 'v': '┴', 'w': '┬',
	'x': '│', 'y': '≤', 'z': '≥', '{': 'π', '|': '≠', '}': '£', '~': '·',
}

func (e *Emulator) print(r rune) {
	switch e.charsets[e.gl] {
	case '0':
		if m, ok := decSpecial[r]; ok {
			r = m
		}
	case 'A':
		if r == '#' {
			r = '£'
		}
	}
	w := RuneWidth(r)
	b := e.cur
	if w == 0 {
		// Combining character: attach to the previous cell.
		x, y := b.x-1, b.y
		if b.wrapNext {
			x = e.cols - 1
		}
		if x >= 0 {
			l := b.row(e.rows, y)
			if l.Cells[x].Width == 0 && x > 0 {
				x--
			}
			l.addCombining(x, r)
		}
		return
	}
	if b.wrapNext {
		if e.autoWrap {
			e.carriageReturn()
			e.index()
			b.row(e.rows, b.y).Wrapped = true
		} else {
			b.x = e.cols - 1
		}
		b.wrapNext = false
	}
	if w == 2 && b.x == e.cols-1 {
		if !e.autoWrap {
			return
		}
		// A wide character that does not fit wraps whole, as xterm.js does.
		b.row(e.rows, b.y).fill(b.x, b.x+1, e.attr)
		e.carriageReturn()
		e.index()
		b.row(e.rows, b.y).Wrapped = true
	}
	l := b.row(e.rows, b.y)
	if e.insert {
		e.insertCells(l, b.x, w)
	}
	e.clearWide(l, b.x)
	if w == 2 {
		e.clearWide(l, b.x+1)
	}
	l.Cells[b.x] = Cell{Ch: r, Width: int8(w), Attr: e.attr}
	if l.comb != nil {
		delete(l.comb, b.x)
	}
	if w == 2 {
		l.Cells[b.x+1] = Cell{Ch: 0, Width: 0, Attr: e.attr}
	}
	e.lastChar = r
	b.x += w
	if b.x >= e.cols {
		b.x = e.cols - 1
		b.wrapNext = true
		if w == 2 {
			b.x = e.cols - 1
		}
	}
}

// clearWide blanks the other half of a wide character that column x is part of.
func (e *Emulator) clearWide(l *Line, x int) {
	if x < 0 || x >= len(l.Cells) {
		return
	}
	c := l.Cells[x]
	if c.Width == 2 && x+1 < len(l.Cells) {
		l.Cells[x+1] = Cell{Ch: ' ', Width: 1, Attr: c.Attr}
	}
	if c.Width == 0 && x > 0 && l.Cells[x-1].Width == 2 {
		l.Cells[x-1] = Cell{Ch: ' ', Width: 1, Attr: l.Cells[x-1].Attr}
	}
}

func (e *Emulator) insertCells(l *Line, x, n int) {
	if x >= e.cols {
		return
	}
	e.clearWide(l, x)
	copy(l.Cells[x+n:], l.Cells[x:])
	end := x + n
	if end > e.cols {
		end = e.cols
	}
	l.fill(x, end, e.attr)
	if e.cols > 0 && l.Cells[e.cols-1].Width == 2 {
		l.Cells[e.cols-1] = Cell{Ch: ' ', Width: 1, Attr: l.Cells[e.cols-1].Attr}
	}
}

func (e *Emulator) carriageReturn() {
	e.cur.x = 0
	e.cur.wrapNext = false
}

func (e *Emulator) backspace() {
	b := e.cur
	if b.wrapNext {
		b.wrapNext = false
		return
	}
	if b.x > 0 {
		b.x--
	}
}

func (e *Emulator) tab(n int) {
	b := e.cur
	b.wrapNext = false
	for ; n > 0; n-- {
		x := b.x + 1
		for x < e.cols-1 && !e.tabs[x] {
			x++
		}
		if x > e.cols-1 {
			x = e.cols - 1
		}
		b.x = x
	}
}

func (e *Emulator) backTab(n int) {
	b := e.cur
	b.wrapNext = false
	for ; n > 0 && b.x > 0; n-- {
		x := b.x - 1
		for x > 0 && !e.tabs[x] {
			x--
		}
		b.x = x
	}
}

func (e *Emulator) setTab() {
	if e.cur.x < e.cols {
		e.tabs[e.cur.x] = true
	}
}

// index moves down one line, scrolling the region at its bottom.
func (e *Emulator) index() {
	b := e.cur
	b.wrapNext = false
	if b.y == b.bottom {
		e.scrollUp(1)
	} else if b.y < e.rows-1 {
		b.y++
	}
}

func (e *Emulator) reverseIndex() {
	b := e.cur
	b.wrapNext = false
	if b.y == b.top {
		e.scrollDown(1)
	} else if b.y > 0 {
		b.y--
	}
}

// scrollUp scrolls the region up by n. On the main screen with a region that
// starts at the top, the lines go to the scrollback, as xterm.js does.
func (e *Emulator) scrollUp(n int) {
	b := e.cur
	if n <= 0 {
		return
	}
	h := b.bottom - b.top + 1
	if n > h {
		n = h
	}
	base := b.screenBase(e.rows)
	if b == e.main && b.top == 0 {
		for i := 0; i < n; i++ {
			nl := newLine(e.cols, Attr{BG: e.attr.BG})
			if b.bottom == e.rows-1 {
				b.lines = append(b.lines, nl)
			} else {
				// Insert after the region; the region's top goes to scrollback.
				at := base + i + b.bottom + 1
				b.lines = append(b.lines, nil)
				copy(b.lines[at+1:], b.lines[at:])
				b.lines[at] = nl
			}
		}
		e.Scrolled += uint64(n)
		e.trim(b)
		return
	}
	lines := b.lines[base+b.top : base+b.bottom+1]
	copy(lines, lines[n:])
	for i := h - n; i < h; i++ {
		lines[i] = newLine(e.cols, Attr{BG: e.attr.BG})
	}
}

func (e *Emulator) scrollDown(n int) {
	b := e.cur
	h := b.bottom - b.top + 1
	if n > h {
		n = h
	}
	if n <= 0 {
		return
	}
	base := b.screenBase(e.rows)
	lines := b.lines[base+b.top : base+b.bottom+1]
	copy(lines[n:], lines[:h-n])
	for i := 0; i < n; i++ {
		lines[i] = newLine(e.cols, Attr{BG: e.attr.BG})
	}
}

func (e *Emulator) trim(b *buffer) {
	max := b.scrollback + e.rows
	if b == e.alt {
		max = e.rows
	}
	if over := len(b.lines) - max; over > 0 {
		// Re-slice; copy only when much is wasted so trimming stays cheap.
		b.lines = b.lines[over:]
		b.trimmed += over
		if cap(b.lines) > 2*max+1024 {
			b.lines = append(make([]*Line, 0, max+max/4), b.lines...)
		}
	}
}

func (e *Emulator) escape(r rune) {
	e.state = stGround
	switch {
	case r >= 0x20 && r <= 0x2f:
		e.inter = append(e.inter[:0], byte(r))
		e.state = stEscInter
		switch r {
		case '(', ')', '*', '+':
			e.inter[0] = byte(r - '(')
			e.state = stCharset
		case '-', '.', '/':
			e.inter[0] = byte(r - ',')
			e.state = stCharset
		}
		return
	}
	switch r {
	case '[':
		e.clearParams()
		e.state = stCSI
	case ']':
		e.osc = e.osc[:0]
		e.state = stOSC
	case 'P', 'X', '^', '_':
		e.state = stString
	case '7':
		e.saveCursor()
	case '8':
		e.restoreCursor()
	case 'D':
		e.index()
	case 'E':
		e.carriageReturn()
		e.index()
	case 'H':
		e.setTab()
	case 'M':
		e.reverseIndex()
	case 'c':
		e.fullReset()
	case '=':
		e.AppKeypad = true
	case '>':
		e.AppKeypad = false
	case 'n':
		e.gl = 2
	case 'o':
		e.gl = 3
	}
}

func (e *Emulator) escInter(r rune) {
	e.state = stGround
	if r < 0x30 {
		e.state = stEscInter
		return
	}
	if len(e.inter) == 1 && e.inter[0] == '#' && r == '8' {
		// DECALN: fill the screen with E.
		for y := 0; y < e.rows; y++ {
			l := e.cur.row(e.rows, y)
			for x := range l.Cells {
				l.Cells[x] = Cell{Ch: 'E', Width: 1}
			}
			l.comb = nil
			l.Wrapped = false
		}
		e.setCursor(0, 0)
	}
}

func (e *Emulator) fullReset() {
	e.main = e.newBuffer(e.opts.Scrollback)
	e.alt = e.newBuffer(0)
	e.cur = e.main
	e.reset()
	e.title = ""
}

func (e *Emulator) saveCursor() {
	b := e.cur
	b.saved = savedCursor{valid: true, x: b.x, y: b.y, attr: e.attr, origin: e.origin, wrapNext: b.wrapNext, charsets: e.charsets, gl: e.gl, autoWrap: e.autoWrap}
}

func (e *Emulator) restoreCursor() {
	b := e.cur
	s := b.saved
	if !s.valid {
		e.attr = Attr{}
		e.origin = false
		e.setCursor(0, 0)
		return
	}
	e.attr, e.origin, e.charsets, e.gl = s.attr, s.origin, s.charsets, s.gl
	b.x, b.y = min(s.x, e.cols-1), min(s.y, e.rows-1)
	b.wrapNext = s.wrapNext
}

func (e *Emulator) oscEnd() {
	e.state = stGround
	s := string(e.osc)
	code, rest, _ := strings.Cut(s, ";")
	switch code {
	case "0", "2":
		e.title = rest
		if e.OnTitle != nil {
			e.OnTitle(rest)
		}
	}
}

func (e *Emulator) csiInput(r rune) {
	switch {
	case r >= '0' && r <= '9':
		if e.state == stCSIIgnore {
			return
		}
		e.hasParam = true
		if e.paramCur < 1<<20 {
			e.paramCur = e.paramCur*10 + int(r-'0')
		}
	case r == ';' || r == ':':
		e.params = append(e.params, e.paramValue())
		e.subs = append(e.subs, r == ':')
		e.paramCur, e.hasParam = 0, false
	case r >= '<' && r <= '?':
		if len(e.params) == 0 && !e.hasParam && e.private == 0 {
			e.private = byte(r)
		} else {
			e.state = stCSIIgnore
		}
	case r >= 0x20 && r <= 0x2f:
		e.inter = append(e.inter, byte(r))
	case r >= 0x40 && r <= 0x7e:
		ignore := e.state == stCSIIgnore
		e.state = stGround
		if ignore {
			return
		}
		if e.hasParam || len(e.params) > 0 {
			e.params = append(e.params, e.paramValue())
			e.subs = append(e.subs, false)
		}
		if len(e.params) > 32 {
			e.params = e.params[:32]
		}
		e.csi(r)
	case r < 0x20:
		e.control(r)
	}
}

func (e *Emulator) paramValue() int {
	if !e.hasParam {
		return -1
	}
	return e.paramCur
}

// p returns parameter i, or def when it is missing or zero.
func (e *Emulator) p(i, def int) int {
	if i < len(e.params) && e.params[i] > 0 {
		return e.params[i]
	}
	return def
}

func (e *Emulator) p0(i int) int {
	if i < len(e.params) && e.params[i] > 0 {
		return e.params[i]
	}
	return 0
}

func (e *Emulator) setCursor(x, y int) {
	b := e.cur
	b.wrapNext = false
	if e.origin {
		y += b.top
		if y > b.bottom {
			y = b.bottom
		}
	}
	b.x = clamp(x, 0, e.cols-1)
	b.y = clamp(y, 0, e.rows-1)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (e *Emulator) csi(final rune) {
	b := e.cur
	inter := string(e.inter)
	if e.private == '?' {
		switch final {
		case 'h':
			e.decMode(true)
		case 'l':
			e.decMode(false)
		case 'J':
			e.eraseDisplay(e.p0(0), true)
		case 'K':
			e.eraseLine(e.p0(0), true)
		case 'n':
			if e.p0(0) == 6 {
				e.reply("\x1b[?" + strconv.Itoa(b.y+1) + ";" + strconv.Itoa(min(b.x, e.cols-1)+1) + "R")
			}
		}
		return
	}
	if e.private == '>' {
		if final == 'c' {
			// Secondary device attributes, as xterm.js answers.
			e.reply("\x1b[>0;276;0c")
		}
		return
	}
	if e.private != 0 {
		return
	}
	switch inter {
	case " ":
		if final == 'q' {
			e.CursorShape = e.p0(0)
			if e.CursorShape > 0 {
				e.CursorBlink = e.CursorShape%2 == 1
			}
		}
		return
	case "!":
		if final == 'p' {
			e.softReset()
		}
		return
	case "\"":
		if final == 'q' {
			if e.p0(0) == 1 {
				e.attr.Flags |= AttrProtected
			} else {
				e.attr.Flags &^= AttrProtected
			}
		}
		return
	case "":
	default:
		return
	}
	switch final {
	case '@':
		e.insertCells(b.row(e.rows, b.y), b.x, min(e.p(0, 1), e.cols))
		b.wrapNext = false
	case 'A':
		e.cursorUp(e.p(0, 1))
	case 'B', 'e':
		e.cursorDown(e.p(0, 1))
	case 'C', 'a':
		b.wrapNext = false
		b.x = min(b.x+e.p(0, 1), e.cols-1)
	case 'D':
		b.wrapNext = false
		b.x = max(min(b.x, e.cols-1)-e.p(0, 1), 0)
	case 'E':
		e.cursorDown(e.p(0, 1))
		b.x = 0
	case 'F':
		e.cursorUp(e.p(0, 1))
		b.x = 0
	case 'G', '`':
		b.wrapNext = false
		b.x = clamp(e.p(0, 1)-1, 0, e.cols-1)
	case 'H', 'f':
		e.setCursor(e.p(1, 1)-1, e.p(0, 1)-1)
	case 'I':
		e.tab(e.p(0, 1))
	case 'J':
		e.eraseDisplay(e.p0(0), false)
	case 'K':
		e.eraseLine(e.p0(0), false)
	case 'L':
		e.insertLines(e.p(0, 1))
	case 'M':
		e.deleteLines(e.p(0, 1))
	case 'P':
		e.deleteChars(e.p(0, 1))
	case 'S':
		e.scrollUp(e.p(0, 1))
	case 'T':
		if len(e.params) <= 1 {
			e.scrollDown(e.p(0, 1))
		}
	case 'X':
		l := b.row(e.rows, b.y)
		x := min(b.x, e.cols-1)
		e.clearWide(l, x)
		end := min(x+e.p(0, 1), e.cols)
		e.clearWide(l, end-1)
		l.fill(x, end, e.attr)
		b.wrapNext = false
	case 'Z':
		e.backTab(e.p(0, 1))
	case 'b':
		if e.lastChar != 0 {
			for n := min(e.p(0, 1), 65535); n > 0; n-- {
				e.print(e.lastChar)
			}
		}
	case 'c':
		if e.p0(0) == 0 {
			e.reply("\x1b[?1;2c")
		}
	case 'd':
		x := b.x
		e.setCursor(0, e.p(0, 1)-1)
		b.x = x
	case 'g':
		switch e.p0(0) {
		case 0:
			if b.x < e.cols {
				e.tabs[b.x] = false
			}
		case 3:
			for i := range e.tabs {
				e.tabs[i] = false
			}
		}
	case 'h':
		e.ansiMode(true)
	case 'l':
		e.ansiMode(false)
	case 'm':
		e.sgr()
	case 'n':
		switch e.p0(0) {
		case 5:
			e.reply("\x1b[0n")
		case 6:
			e.reply("\x1b[" + strconv.Itoa(b.y+1) + ";" + strconv.Itoa(min(b.x, e.cols-1)+1) + "R")
		}
	case 'r':
		top, bottom := e.p(0, 1)-1, e.p(1, e.rows)-1
		if bottom > e.rows-1 {
			bottom = e.rows - 1
		}
		if top < bottom {
			b.top, b.bottom = top, bottom
			e.setCursor(0, 0)
		}
	case 's':
		e.saveCursor()
	case 'u':
		e.restoreCursor()
	case 't':
		// Window operations: report the text area size in characters only.
		if e.p0(0) == 18 {
			e.reply("\x1b[8;" + strconv.Itoa(e.rows) + ";" + strconv.Itoa(e.cols) + "t")
		}
	}
}

func (e *Emulator) reply(s string) {
	if e.Reply != nil {
		e.Reply([]byte(s))
	}
}

func (e *Emulator) softReset() {
	e.CursorVisible = true
	e.insert, e.origin, e.autoWrap = false, false, true
	e.AppCursorKeys, e.AppKeypad = false, false
	e.attr = Attr{}
	e.cur.top, e.cur.bottom = 0, e.rows-1
	e.charsets = [4]byte{'B', 'B', 'B', 'B'}
	e.gl = 0
	e.cur.saved = savedCursor{}
	e.cur.wrapNext = false
}

func (e *Emulator) cursorUp(n int) {
	b := e.cur
	b.wrapNext = false
	top := 0
	if b.y >= b.top {
		top = b.top
	}
	b.y = max(b.y-n, top)
}

func (e *Emulator) cursorDown(n int) {
	b := e.cur
	b.wrapNext = false
	bottom := e.rows - 1
	if b.y <= b.bottom {
		bottom = b.bottom
	}
	b.y = min(b.y+n, bottom)
}

func (e *Emulator) eraseLine(mode int, selective bool) {
	b := e.cur
	l := b.row(e.rows, b.y)
	x := min(b.x, e.cols-1)
	from, to := 0, e.cols
	switch mode {
	case 0:
		from = x
		if !b.wrapNext {
			e.clearWide(l, x)
		}
	case 1:
		to = x + 1
		e.clearWide(l, x)
	case 2:
	default:
		return
	}
	e.erase(l, from, to, selective)
	if mode != 1 {
		// Erasing to the end ends a wrap into the next line.
		if b.y+1 < e.rows {
			b.row(e.rows, b.y+1).Wrapped = false
		}
	}
	b.wrapNext = false
}

func (e *Emulator) erase(l *Line, from, to int, selective bool) {
	if !selective {
		l.fill(from, to, e.attr)
		return
	}
	for i := from; i < to && i < len(l.Cells); i++ {
		if l.Cells[i].Attr.Flags&AttrProtected == 0 {
			l.fill(i, i+1, e.attr)
		}
	}
}

func (e *Emulator) eraseDisplay(mode int, selective bool) {
	b := e.cur
	switch mode {
	case 0:
		e.eraseLine(0, selective)
		for y := b.y + 1; y < e.rows; y++ {
			l := b.row(e.rows, y)
			e.erase(l, 0, e.cols, selective)
			l.Wrapped = false
		}
	case 1:
		for y := 0; y < b.y; y++ {
			l := b.row(e.rows, y)
			e.erase(l, 0, e.cols, selective)
			l.Wrapped = false
		}
		e.eraseLine(1, selective)
	case 2:
		// xterm.js clears in place (scrollOnEraseInDisplay is off).
		for y := 0; y < e.rows; y++ {
			l := b.row(e.rows, y)
			e.erase(l, 0, e.cols, selective)
			l.Wrapped = false
		}
	case 3:
		if b == e.main {
			e.ClearScrollback()
		}
	}
}

func (e *Emulator) insertLines(n int) {
	b := e.cur
	if b.y < b.top || b.y > b.bottom {
		return
	}
	base := b.screenBase(e.rows)
	lines := b.lines[base+b.y : base+b.bottom+1]
	n = min(n, len(lines))
	copy(lines[n:], lines[:len(lines)-n])
	for i := 0; i < n; i++ {
		lines[i] = newLine(e.cols, Attr{BG: e.attr.BG})
	}
	b.x, b.wrapNext = 0, false
}

func (e *Emulator) deleteLines(n int) {
	b := e.cur
	if b.y < b.top || b.y > b.bottom {
		return
	}
	base := b.screenBase(e.rows)
	lines := b.lines[base+b.y : base+b.bottom+1]
	n = min(n, len(lines))
	copy(lines, lines[n:])
	for i := len(lines) - n; i < len(lines); i++ {
		lines[i] = newLine(e.cols, Attr{BG: e.attr.BG})
	}
	b.x, b.wrapNext = 0, false
}

func (e *Emulator) deleteChars(n int) {
	b := e.cur
	l := b.row(e.rows, b.y)
	x := min(b.x, e.cols-1)
	n = min(n, e.cols-x)
	e.clearWide(l, x)
	e.clearWide(l, x+n-1)
	copy(l.Cells[x:], l.Cells[x+n:])
	l.fill(e.cols-n, e.cols, e.attr)
	if l.comb != nil {
		m := map[int]string{}
		for k, v := range l.comb {
			switch {
			case k < x:
				m[k] = v
			case k >= x+n:
				m[k-n] = v
			}
		}
		l.comb = m
	}
	b.wrapNext = false
}

func (e *Emulator) ansiMode(on bool) {
	for _, m := range e.params {
		switch m {
		case 4:
			e.insert = on
		case 20:
			e.newline = on
		}
	}
}

func (e *Emulator) decMode(on bool) {
	for _, m := range e.params {
		switch m {
		case 1:
			e.AppCursorKeys = on
		case 3:
			// DECCOLM: xterm.js ignores it unless allowed; so do we, but it clears.
		case 5:
			e.ReverseVideo = on
		case 6:
			e.origin = on
			e.setCursor(0, 0)
		case 7:
			e.autoWrap = on
		case 9:
			e.setMouse(on, MouseX10)
		case 12:
			e.CursorBlink = on
		case 25:
			e.CursorVisible = on
		case 66:
			e.AppKeypad = on
		case 1000:
			e.setMouse(on, MouseVT200)
		case 1002:
			e.setMouse(on, MouseDrag)
		case 1003:
			e.setMouse(on, MouseAny)
		case 1004:
			e.FocusEvents = on
		case 1006:
			e.MouseSGR = on
		case 47, 1047:
			e.altScreen(on, false)
		case 1048:
			if on {
				e.saveCursor()
			} else {
				e.restoreCursor()
			}
		case 1049:
			if on {
				e.saveCursor()
			}
			e.altScreen(on, true)
			if !on {
				e.restoreCursor()
			}
		case 2004:
			e.BracketedPaste = on
		}
	}
}

func (e *Emulator) setMouse(on bool, m MouseMode) {
	if on {
		e.Mouse = m
	} else if e.Mouse == m {
		e.Mouse = MouseOff
	}
}

func (e *Emulator) altScreen(on, clear bool) {
	if on == (e.cur == e.alt) {
		return
	}
	if on {
		x, y := e.main.x, e.main.y
		e.alt.saved = e.main.saved
		e.cur = e.alt
		{
			for y := 0; y < e.rows; y++ {
				l := e.alt.row(e.rows, y)
				l.fill(0, e.cols, e.attr)
				l.Wrapped = false
			}
		}
		e.alt.x, e.alt.y, e.alt.wrapNext = x, y, false
		e.alt.top, e.alt.bottom = e.main.top, e.main.bottom
		return
	}
	e.main.saved = e.alt.saved
	e.main.x, e.main.y = e.alt.x, e.alt.y
	e.main.top, e.main.bottom = e.alt.top, e.alt.bottom
	e.cur = e.main
}

func (e *Emulator) sgr() {
	if len(e.params) == 0 {
		e.attr = Attr{Flags: e.attr.Flags & AttrProtected}
		return
	}
	for i := 0; i < len(e.params); i++ {
		v := e.params[i]
		if v < 0 {
			v = 0
		}
		switch {
		case v == 0:
			e.attr = Attr{Flags: e.attr.Flags & AttrProtected}
		case v == 1:
			e.attr.Flags |= AttrBold
		case v == 2:
			e.attr.Flags |= AttrDim
		case v == 3:
			e.attr.Flags |= AttrItalic
		case v == 4:
			e.attr.Flags &^= AttrDoubleUnderline | AttrCurlyUnderline | AttrUnderline
			style := 1
			if i < len(e.subs) && e.subs[i] && i+1 < len(e.params) {
				i++
				style = max(e.params[i], 0)
			}
			switch style {
			case 0:
			case 2:
				e.attr.Flags |= AttrDoubleUnderline | AttrUnderline
			case 3:
				e.attr.Flags |= AttrCurlyUnderline | AttrUnderline
			default:
				e.attr.Flags |= AttrUnderline
			}
		case v == 5 || v == 6:
			e.attr.Flags |= AttrBlink
		case v == 7:
			e.attr.Flags |= AttrInverse
		case v == 8:
			e.attr.Flags |= AttrInvisible
		case v == 9:
			e.attr.Flags |= AttrStrike
		case v == 21:
			e.attr.Flags |= AttrDoubleUnderline | AttrUnderline
		case v == 22:
			e.attr.Flags &^= AttrBold | AttrDim
		case v == 23:
			e.attr.Flags &^= AttrItalic
		case v == 24:
			e.attr.Flags &^= AttrUnderline | AttrDoubleUnderline | AttrCurlyUnderline
		case v == 25:
			e.attr.Flags &^= AttrBlink
		case v == 27:
			e.attr.Flags &^= AttrInverse
		case v == 28:
			e.attr.Flags &^= AttrInvisible
		case v == 29:
			e.attr.Flags &^= AttrStrike
		case v >= 30 && v <= 37:
			e.attr.FG = ColorIndex(v - 30)
		case v == 38 || v == 48 || v == 58:
			c, used := e.extColor(i)
			i += used
			if v == 38 {
				e.attr.FG = c
			} else if v == 48 {
				e.attr.BG = c
			}
		case v == 39:
			e.attr.FG = ColorDefault
		case v >= 40 && v <= 47:
			e.attr.BG = ColorIndex(v - 40)
		case v == 49:
			e.attr.BG = ColorDefault
		case v == 53:
			e.attr.Flags |= AttrOverline
		case v == 55:
			e.attr.Flags &^= AttrOverline
		case v >= 90 && v <= 97:
			e.attr.FG = ColorIndex(v - 90 + 8)
		case v >= 100 && v <= 107:
			e.attr.BG = ColorIndex(v - 100 + 8)
		}
	}
}

// extColor reads 38;5;n, 38;2;r;g;b and their colon forms starting at
// params[i] (the 38); it returns the colour and how many extra params it used.
func (e *Emulator) extColor(i int) (Color, int) {
	get := func(k int) int {
		if i+k < len(e.params) {
			return max(e.params[i+k], 0)
		}
		return -1
	}
	switch get(1) {
	case 5:
		n := get(2)
		if n < 0 {
			return ColorDefault, len(e.params) - i - 1
		}
		return ColorIndex(n), 2
	case 2:
		// Colon form may carry a colour space id: 38:2::r:g:b or 38:2:id:r:g:b.
		colon := i+1 < len(e.subs) && e.subs[i+1]
		if colon && i+5 < len(e.params) && i+5 < len(e.subs)+1 && e.subs[i+4] {
			r, g, b := get(3), get(4), get(5)
			return ColorRGB(uint8(r), uint8(g), uint8(b)), 5
		}
		r, g, b := get(2), get(3), get(4)
		if b < 0 {
			return ColorDefault, len(e.params) - i - 1
		}
		return ColorRGB(uint8(r), uint8(g), uint8(b)), 4
	}
	return ColorDefault, 0
}
