// Package term is the native Terminal's emulator: an xterm-compatible
// parser and screen model with scrollback, the alternate screen and reflow on
// resize, matching what xterm.js does for the web Terminal. It is platform
// neutral and has no drawing code; the Terminal view paints its cells.
package term

// Color is a cell colour: ColorDefault, a palette index (ColorIndex) or a
// 24-bit RGB value (ColorRGB).
type Color uint32

const (
	ColorDefault Color = 0
	colorIndexed Color = 1 << 24
	colorRGB     Color = 2 << 24
	colorKind    Color = 3 << 24
)

// ColorIndex is palette entry i (0..255).
func ColorIndex(i int) Color { return colorIndexed | Color(i&0xff) }

// ColorRGB is a true colour.
func ColorRGB(r, g, b uint8) Color {
	return colorRGB | Color(r)<<16 | Color(g)<<8 | Color(b)
}

// IsDefault, Index and RGB decode a colour.
func (c Color) IsDefault() bool { return c&colorKind == 0 }
func (c Color) Index() (int, bool) {
	if c&colorKind == colorIndexed {
		return int(c & 0xff), true
	}
	return 0, false
}
func (c Color) RGB() (r, g, b uint8, ok bool) {
	if c&colorKind == colorRGB {
		return uint8(c >> 16), uint8(c >> 8), uint8(c), true
	}
	return 0, 0, 0, false
}

// Attribute flags (SGR).
const (
	AttrBold uint16 = 1 << iota
	AttrDim
	AttrItalic
	AttrUnderline
	AttrBlink
	AttrInverse
	AttrInvisible
	AttrStrike
	AttrOverline
	AttrDoubleUnderline
	AttrCurlyUnderline
	// AttrProtected is DECSCA: selective erase keeps the cell.
	AttrProtected
)

// Attr is a cell's look.
type Attr struct {
	FG, BG Color
	Flags  uint16
}

// Cell is one column of a line. A wide character occupies its cell (Width 2)
// and a following placeholder with Width 0 and Ch 0.
type Cell struct {
	Ch    rune
	Width int8
	Attr  Attr
}

// blank reports whether the cell holds nothing but a space-equivalent.
func (c Cell) blank() bool { return c.Ch == 0 || c.Ch == ' ' }

// Line is one row of the screen or scrollback.
type Line struct {
	Cells []Cell
	// Wrapped means this line continues the one above it (autowrap), as
	// xterm.js's isWrapped: copy, search and reflow join such lines.
	Wrapped bool
	// comb holds combining characters after the base character of a column.
	comb map[int]string
}

func newLine(cols int, a Attr) *Line {
	l := &Line{Cells: make([]Cell, cols)}
	l.fill(0, cols, a)
	return l
}

// fill blanks columns [from, to) with the background of a, as erase does.
func (l *Line) fill(from, to int, a Attr) {
	if from < 0 {
		from = 0
	}
	if to > len(l.Cells) {
		to = len(l.Cells)
	}
	blank := Cell{Ch: ' ', Width: 1, Attr: Attr{BG: a.BG}}
	for i := from; i < to; i++ {
		l.Cells[i] = blank
		if l.comb != nil {
			delete(l.comb, i)
		}
	}
}

// Combining returns the combining characters stored after column i.
func (l *Line) Combining(i int) string {
	if l.comb == nil {
		return ""
	}
	return l.comb[i]
}

func (l *Line) addCombining(i int, r rune) {
	if l.comb == nil {
		l.comb = map[int]string{}
	}
	if len(l.comb[i]) < 32 {
		l.comb[i] += string(r)
	}
}

// resize changes the number of columns without reflowing.
func (l *Line) resize(cols int, a Attr) {
	n := len(l.Cells)
	switch {
	case cols < n:
		l.Cells = l.Cells[:cols]
		for k := range l.comb {
			if k >= cols {
				delete(l.comb, k)
			}
		}
		// A wide character cut in half becomes a space.
		if cols > 0 && l.Cells[cols-1].Width == 2 {
			l.Cells[cols-1] = Cell{Ch: ' ', Width: 1, Attr: l.Cells[cols-1].Attr}
		}
	case cols > n:
		if cap(l.Cells) >= cols {
			l.Cells = l.Cells[:cols]
		} else {
			c := make([]Cell, cols, cols+cols/4)
			copy(c, l.Cells)
			l.Cells = c
		}
		l.fill(n, cols, a)
	}
}

// Length is the number of columns up to the last non-blank character, as
// xterm.js's getTrimmedLength.
func (l *Line) Length() int {
	for i := len(l.Cells) - 1; i >= 0; i-- {
		if !l.Cells[i].blank() || l.Cells[i].Width == 0 && i > 0 && !l.Cells[i-1].blank() {
			return i + 1
		}
	}
	return 0
}

// Text returns the characters of columns [from, to), wide-character
// placeholders left out and trailing blanks kept.
func (l *Line) Text(from, to int) string {
	if from < 0 {
		from = 0
	}
	if to > len(l.Cells) {
		to = len(l.Cells)
	}
	b := make([]rune, 0, to-from)
	for i := from; i < to; i++ {
		c := l.Cells[i]
		if c.Width == 0 && c.Ch == 0 {
			continue
		}
		if c.Ch == 0 {
			b = append(b, ' ')
		} else {
			b = append(b, c.Ch)
		}
		if l.comb != nil {
			b = append(b, []rune(l.comb[i])...)
		}
	}
	return string(b)
}

// String is the line's text without trailing blanks.
func (l *Line) String() string { return l.Text(0, l.Length()) }

func (l *Line) clone() *Line {
	n := &Line{Cells: append([]Cell(nil), l.Cells...), Wrapped: l.Wrapped}
	if l.comb != nil {
		n.comb = make(map[int]string, len(l.comb))
		for k, v := range l.comb {
			n.comb[k] = v
		}
	}
	return n
}

// buffer is the normal or the alternate screen.
type buffer struct {
	// lines holds scrollback followed by the screen: the screen is the last
	// rows lines.
	lines []*Line
	// x, y is the cursor; y counts from the top of the screen.
	x, y int
	// wrapNext is xterm's pending wrap: the cursor sits past the last column.
	wrapNext bool
	saved    savedCursor
	// top and bottom are the scroll region, inclusive.
	top, bottom int
	scrollback  int
	// trimmed counts lines dropped from the top of the scrollback, so that
	// absolute line numbers (selection, search) stay valid.
	trimmed int
	// markers follow lines of this buffer (Mark).
	markers []*Marker
}

type savedCursor struct {
	valid    bool
	x, y     int
	attr     Attr
	origin   bool
	wrapNext bool
	charsets [4]byte
	gl       int
	autoWrap bool
}

func (b *buffer) screenBase(rows int) int { return len(b.lines) - rows }

func (b *buffer) row(rows, y int) *Line { return b.lines[len(b.lines)-rows+y] }
