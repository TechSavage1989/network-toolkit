package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// Word wrap: the text area's `white-space: pre-wrap; overflow-wrap:
// anywhere`. A line breaks after a run of spaces when the next word would
// pass the right edge (the spaces hang at the end of the row), and anywhere
// inside a word longer than the row. Without wrap every line is one row.
//
// Rows are measured from the start of their line (tab stops too), so a
// row start keeps where it begins: its column, byte, x offset and tab
// column.

type rowStart struct {
	col int64   // UTF-16 column
	b   int     // byte offset
	px  float64 // x offset from the start of the line
	n   int     // character column for tab stops
}

type wrapEntry struct {
	s      string
	starts []rowStart
}

type wrapKey struct {
	width, font float64
	tab         int
}

// vrow is one visual row: line, its text, where the row starts and ends
// (end is the next row's start, or the line's length), and its top.
type vrow struct {
	line  int64
	s     string
	start rowStart
	end   int64
	y     float64
	first bool // the line's first row
	last  bool // the line's last row
}

// wrapWidth is the room of a row.
func (v *View) wrapWidth(x *ui.Ctx) float64 {
	t := v.textRect(x)
	return math.Max(v.runeW(x, 'M'), t.W-padLeft-padRight)
}

// starts returns the rows of line n (s its text).
func (v *View) starts(x *ui.Ctx, n int64, s string) []rowStart {
	if !v.Wrap {
		return []rowStart{{}}
	}
	key := wrapKey{v.wrapWidth(x), v.FontSize, v.TabSize}
	if key != v.wrapFor || v.wraps == nil {
		v.wraps, v.wrapFor = map[int64]*wrapEntry{}, key
	}
	if w := v.wraps[n]; w != nil && w.s == s {
		return w.starts
	}
	if len(v.wraps) > 4096 {
		v.wraps = map[int64]*wrapEntry{}
	}
	w := &wrapEntry{s: s, starts: v.breaks(x, s, key.width)}
	v.wraps[n] = w
	return w.starts
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' }

// breaks computes the row starts of s in rows width wide.
func (v *View) breaks(x *ui.Ctx, s string, width float64) []rowStart {
	out := []rowStart{{}}
	row := rowStart{}
	var brk rowStart // the start of the word after the last spaces
	hasBrk := false
	at := rowStart{}
	sp := v.runeW(x, ' ')
	prevSpace := false
	for i, r := range s {
		at.b = i
		w := v.runeW(x, r)
		step := 1
		if r == '\t' {
			step = v.TabSize - at.n%v.TabSize
			w = float64(step) * sp
		}
		if isSpace(r) {
			prevSpace = true
		} else {
			if prevSpace {
				brk, hasBrk = at, true
				prevSpace = false
			}
			for at.px+w-row.px > width && at.col > row.col {
				if hasBrk && brk.col > row.col {
					row = brk
				} else {
					row = at
				}
				out = append(out, row)
			}
		}
		at.px += w
		at.n += step
		if r >= 0x10000 {
			at.col += 2
		} else {
			at.col++
		}
	}
	return out
}

// rowIndex is the row of starts that holds column col (a column at a row
// boundary belongs to the row it starts).
func rowIndex(starts []rowStart, col int64) int {
	i := len(starts) - 1
	for i > 0 && starts[i].col > col {
		i--
	}
	return i
}

// xIn is the x offset from the line's start of column col, measured from
// row start rs (col ≥ rs.col).
func (v *View) xIn(x *ui.Ctx, s string, rs rowStart, col int64) float64 {
	if col <= rs.col {
		return rs.px
	}
	px, n, c := rs.px, rs.n, rs.col
	sp := v.runeW(x, ' ')
	for _, r := range s[rs.b:] {
		if c >= col {
			break
		}
		if r == '\t' {
			step := v.TabSize - n%v.TabSize
			px += float64(step) * sp
			n += step
		} else {
			px += v.runeW(x, r)
			n++
		}
		if r >= 0x10000 {
			c += 2
		} else {
			c++
		}
	}
	return px
}

// colIn is the column of row rs (ending at end) nearest to x offset px
// (from the line's start).
func (v *View) colIn(x *ui.Ctx, s string, rs rowStart, end int64, px float64) int64 {
	at, n, c := rs.px, rs.n, rs.col
	sp := v.runeW(x, ' ')
	for _, r := range s[rs.b:] {
		if c >= end {
			break
		}
		w := v.runeW(x, r)
		step := 1
		if r == '\t' {
			step = v.TabSize - n%v.TabSize
			w = float64(step) * sp
		}
		if px < at+w/2 {
			return c
		}
		at += w
		n += step
		if r >= 0x10000 {
			c += 2
		} else {
			c++
		}
	}
	return c
}

// rowOf returns the row of line n that holds col: its start and end.
func (v *View) rowOf(x *ui.Ctx, n int64, s string, col int64) (rowStart, int64, int, []rowStart) {
	st := v.starts(x, n, s)
	i := rowIndex(st, col)
	end := u16len(s)
	if i+1 < len(st) {
		end = st[i+1].col
	}
	return st[i], end, i, st
}

// rowCount is the number of rows of line n (1 when it is not in the page).
func (v *View) rowCount(x *ui.Ctx, n int64) int {
	s, ok := v.Doc.Line(n)
	if !ok {
		return 1
	}
	return len(v.starts(x, n, s))
}

// rows lists the visual rows in view, top to bottom.
func (v *View) rows(x *ui.Ctx) []vrow {
	d := v.Doc
	tr := v.textRect(x)
	lh := v.lineH()
	var out []vrow
	if v.aligned() {
		out, _ = v.alignedLayout(x)
		return out
	}
	if !v.Wrap {
		first := int64(math.Floor((d.ScrollY - padTop) / lh))
		if first < 0 {
			first = 0
		}
		last := min(d.Lines()-1, first+int64(math.Ceil(tr.H/lh))+1)
		for n := first; n <= last; n++ {
			s, ok := d.Line(n)
			if !ok {
				continue
			}
			out = append(out, vrow{line: n, s: s, end: u16len(s), y: tr.Y + padTop + float64(n)*lh - d.ScrollY, first: true, last: true})
		}
		return out
	}
	v.normalizeWrap(x)
	y := tr.Y + padTop - d.wrapPx
	for n := d.wrapLine; n < d.Lines() && y < tr.Bottom(); n++ {
		s, ok := d.Line(n)
		if !ok {
			break
		}
		st := v.starts(x, n, s)
		for i, rs := range st {
			end := u16len(s)
			if i+1 < len(st) {
				end = st[i+1].col
			}
			if y+lh > tr.Y && y < tr.Bottom() {
				out = append(out, vrow{line: n, s: s, start: rs, end: end, y: y, first: i == 0, last: i == len(st)-1})
			}
			y += lh
		}
	}
	return out
}

// normalizeWrap keeps the wrapped scroll anchor on the line at the top of
// the view, within the document.
func (v *View) normalizeWrap(x *ui.Ctx) {
	d := v.Doc
	lh := v.lineH()
	if d.wrapLine >= d.Lines() {
		d.wrapLine, d.wrapPx = max(0, d.Lines()-1), padTop
	}
	for guard := 0; guard < 100000; guard++ {
		if d.wrapPx < 0 || d.wrapLine > 0 && d.wrapPx < padTop {
			if d.wrapLine == 0 {
				d.wrapPx = 0
				break
			}
			if !d.HasLine(d.wrapLine - 1) {
				d.Ensure(d.wrapLine-1, 1)
				d.wrapPx = padTop
				break
			}
			d.wrapLine--
			d.wrapPx += float64(v.rowCount(x, d.wrapLine)) * lh
			continue
		}
		if h := float64(v.rowCount(x, d.wrapLine)) * lh; d.wrapPx >= padTop+h {
			if d.wrapLine+1 >= d.Lines() || !d.HasLine(d.wrapLine+1) {
				d.wrapPx = padTop + h - lh
				break
			}
			d.wrapPx -= h
			d.wrapLine++
			continue
		}
		break
	}
	// The end of the document stops at the bottom of the view.
	tr := v.textRect(x)
	y := padTop - d.wrapPx
	for n := d.wrapLine; n < d.Lines(); n++ {
		if !d.HasLine(n) {
			return
		}
		y += float64(v.rowCount(x, n)) * lh
		if y+padBottom >= tr.H {
			return
		}
	}
	if short := tr.H - (y + padBottom); short > 0 && (d.wrapLine > 0 || d.wrapPx > 0) {
		d.wrapPx -= short
		if d.wrapPx < 0 && d.wrapLine > 0 {
			v.normalizeWrap(x)
		} else if d.wrapPx < 0 {
			d.wrapPx = 0
		}
	}
}

// scrollRows scrolls a wrapped view by dy pixels.
func (v *View) scrollBy(x *ui.Ctx, dy float64) {
	if v.Wrap && v.aligned() {
		v.Align.px += dy
		v.normalizeAligned(x)
		return
	}
	if v.Wrap {
		v.Doc.wrapPx += dy
		v.normalizeWrap(x)
		return
	}
	v.Doc.ScrollY += dy
	v.clampScroll()
}

// rowAtY is the visual row under window y (the first or last in view when
// y is outside).
func (v *View) rowAtY(x *ui.Ctx, y float64) (vrow, bool) {
	rows := v.rows(x)
	if len(rows) == 0 {
		return vrow{}, false
	}
	lh := v.lineH()
	for _, r := range rows {
		if y < r.y+lh {
			return r, true
		}
	}
	return rows[len(rows)-1], true
}

// rowX is the x of p from the start of its row (the goal of Up and Down).
func (v *View) rowX(x *ui.Ctx, p Pos) float64 {
	s, ok := v.Doc.Line(p.Line)
	if !ok {
		return 0
	}
	rs, _, _, _ := v.rowOf(x, p.Line, s, p.Col)
	return v.xIn(x, s, rs, p.Col) - rs.px
}

// stepRows moves p k visual rows (negative: up), keeping goal x; it stops
// at lines not in the page.
func (v *View) stepRows(x *ui.Ctx, p Pos, k int64) Pos {
	d := v.Doc
	s, ok := d.Line(p.Line)
	if !ok {
		return p
	}
	_, _, i, st := v.rowOf(x, p.Line, s, p.Col)
	line, row := p.Line, i
	for ; k < 0; k++ {
		if row > 0 {
			row--
			continue
		}
		if line == 0 || !d.HasLine(line-1) {
			if line == 0 {
				return Pos{0, 0}
			}
			break
		}
		line--
		t, _ := d.Line(line)
		st = v.starts(x, line, t)
		row = len(st) - 1
	}
	for ; k > 0; k-- {
		if row+1 < len(st) {
			row++
			continue
		}
		if line+1 >= d.Lines() || !d.HasLine(line+1) {
			if line+1 >= d.Lines() {
				t, _ := d.Line(line)
				return Pos{line, u16len(t)}
			}
			break
		}
		line++
		t, _ := d.Line(line)
		st = v.starts(x, line, t)
		row = 0
	}
	t, _ := d.Line(line)
	st = v.starts(x, line, t)
	end := u16len(t)
	if row+1 < len(st) {
		end = st[row+1].col
	}
	c := v.colIn(x, t, st[row], end, st[row].px+v.goalX)
	if row+1 < len(st) && c >= end && end > st[row].col {
		c = end - 1 // stay on this row: its end is the next row's start
	}
	return Pos{line, c}
}

// revealWrapped scrolls a wrapped view so the caret's row shows.
func (v *View) revealWrapped(x *ui.Ctx) {
	if v.aligned() {
		v.alignedWrapReveal(x)
		return
	}
	d := v.Doc
	s, ok := d.Line(d.Caret.Line)
	if !ok {
		return
	}
	tr := v.textRect(x)
	lh := v.lineH()
	_, _, i, _ := v.rowOf(x, d.Caret.Line, s, d.Caret.Col)
	v.normalizeWrap(x)
	// The caret row's top relative to the view's top.
	top, known := 0.0, false
	if d.Caret.Line >= d.wrapLine {
		y := padTop - d.wrapPx
		for n := d.wrapLine; n < d.Caret.Line && y < 2*tr.H; n++ {
			if !d.HasLine(n) {
				y = math.Inf(1)
				break
			}
			y += float64(v.rowCount(x, n)) * lh
		}
		top, known = y+float64(i)*lh, !math.IsInf(y, 1) && y < 2*tr.H
	}
	switch {
	case !known && d.Caret.Line >= d.wrapLine:
		// Far below: put the caret's row at the bottom.
		d.wrapLine, d.wrapPx = d.Caret.Line, padTop+float64(i+1)*lh-(tr.H-padBottom)
	case d.Caret.Line < d.wrapLine || top < 0:
		d.wrapLine, d.wrapPx = d.Caret.Line, padTop+float64(i)*lh
		if d.Caret.Line == 0 && i == 0 {
			d.wrapPx = 0
		}
	case top+lh > tr.H-padBottom/2:
		d.wrapPx += top + lh - tr.H + padBottom
	default:
		return
	}
	v.normalizeWrap(x)
}

// wrapBar is the vertical bar of a wrapped view: the thumb follows the line
// at the top.
func (v *View) wrapBar(x *ui.Ctx, track ui.Rect) ui.Rect {
	d := v.Doc
	if a := v.Align; v.aligned() {
		seen := math.Max(1, v.textRect(x).H/v.lineH())
		total := float64(a.rows)
		if total <= seen && a.top == 0 && a.px <= 0 {
			return ui.Rect{}
		}
		h := math.Max(24, track.H*math.Min(1, seen/total))
		frac := (float64(a.top) + math.Max(0, a.px-padTop)/v.lineH()) / math.Max(1, total-seen)
		y := track.Y + (track.H-h)*math.Min(1, frac)
		return ui.Rect{X: track.X + 2, Y: y + 2, W: barW - 4, H: h - 4}
	}
	rows := v.rows(x)
	if len(rows) == 0 {
		return ui.Rect{}
	}
	seen := float64(rows[len(rows)-1].line - rows[0].line + 1)
	total := float64(d.Lines())
	if rows[0].line == 0 && rows[0].first && rows[len(rows)-1].line == d.Lines()-1 && rows[len(rows)-1].last &&
		rows[len(rows)-1].y+v.lineH()+padBottom <= v.textRect(x).Bottom()+0.5 && d.wrapPx <= 0 {
		return ui.Rect{}
	}
	h := math.Max(24, track.H*math.Min(1, seen/total))
	frac := (float64(d.wrapLine) + math.Max(0, d.wrapPx-padTop)/(float64(v.rowCount(x, d.wrapLine))*v.lineH())) / math.Max(1, total-seen)
	y := track.Y + (track.H-h)*math.Min(1, frac)
	return ui.Rect{X: track.X + 2, Y: y + 2, W: barW - 4, H: h - 4}
}

// dragWrapBar moves a wrapped view to the line at fraction f of the bar.
func (v *View) dragWrapBar(x *ui.Ctx, f float64) {
	d := v.Doc
	if a := v.Align; v.aligned() {
		seen := int64(v.textRect(x).H / v.lineH())
		a.top, a.px = min(int64(math.Max(0, f)*float64(max(0, a.rows-seen))), max(0, a.rows-1)), padTop
		if a.top == 0 && f <= 0 {
			a.px = 0
		}
		v.normalizeAligned(x)
		return
	}
	rows := v.rows(x)
	seen := int64(1)
	if len(rows) > 0 {
		seen = rows[len(rows)-1].line - rows[0].line + 1
	}
	line := int64(math.Max(0, f) * float64(max(0, d.Lines()-seen)))
	d.wrapLine, d.wrapPx = min(line, d.Lines()-1), padTop
	if line == 0 && f <= 0 {
		d.wrapPx = 0
	}
	d.Ensure(d.wrapLine, 40)
	v.normalizeWrap(x)
}

// SetWrap turns word wrap on or off, keeping the line at the top in view.
func (v *View) SetWrap(on bool) {
	if v.Wrap == on {
		return
	}
	top, frac := v.topLine()
	v.Wrap = on
	v.wraps = nil
	d := v.Doc
	if d == nil {
		return
	}
	if v.aligned() {
		if on {
			d.ScrollX = 0
		}
		v.goLine(top, frac)
		return
	}
	lh := v.lineH()
	if on {
		top := math.Max(0, (d.ScrollY-padTop)/lh)
		d.wrapLine = int64(top)
		d.wrapPx = padTop + (top-math.Floor(top))*lh
		if d.wrapLine == 0 {
			d.wrapPx = math.Min(d.ScrollY, padTop+lh)
		}
		d.ScrollX = 0
	} else {
		d.ScrollY = float64(d.wrapLine)*lh + math.Max(0, d.wrapPx-padTop)
		if d.wrapLine == 0 {
			d.ScrollY = math.Max(0, d.wrapPx)
		}
		v.clampScroll()
	}
}
