package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// Comparison alignment (setAlignment of editor-disk-view.js): once a
// comparison has finished, each pane lays its lines out on the
// comparison's display rows, so a block that one side has more lines of
// shows blank gap rows on the other side ([data-alignment-gap]) and both
// panes have the same number of rows. The engine answers for a range of
// source lines (action "alignment": the display row of the first and the
// gaps inside) and for one display row (action "alignment-row": its source
// line). The view keeps one window of that layout around what it shows.
// With word wrap each display row is as tall as the taller side there.

type alignGap struct {
	Line  int64 `json:"line"`
	Count int64 `json:"count"`
}

type alignLayout struct {
	Row  int64      `json:"row"`
	Gaps []alignGap `json:"gaps"`
}

type alignRow struct {
	Line int64 `json:"line"`
	Gap  int64 `json:"gap"`
}

// alignment is one pane's aligned layout.
type alignment struct {
	rows   int64 // display rows of the comparison
	layout func(line, end int64, done func(alignLayout, error))
	source func(row int64, done func(alignRow, error))
	ready  func() // the window changed (repaint)

	ok         bool
	from, end  int64 // source lines of the window
	row        int64 // display row of line from, before a gap at from
	gaps       []alignGap
	busy       bool
	wantRow    int64 // a display row asked for while busy (-1 none)
	afterReady []func()
	// top and px: the place of a wrapped view (display row, pixels into it).
	top int64
	px  float64
}

func newAlignment(rows int64) *alignment { return &alignment{rows: rows, wantRow: -1} }

// rowOf is the display row of source line n, when the window has it.
func (a *alignment) rowOf(n int64) (int64, bool) {
	if a == nil || !a.ok || n < a.from || n > a.end {
		return 0, false
	}
	r := a.row + n - a.from
	for _, g := range a.gaps {
		if g.Line > n {
			break
		}
		r += g.Count
	}
	return r, true
}

// lineAt is the source line of display row r; gap reports a gap row (the
// line is the one after the gap).
func (a *alignment) lineAt(r int64) (line int64, gap, ok bool) {
	if a == nil || !a.ok || r < a.row {
		return 0, false, false
	}
	at, cur := a.row, a.from
	for _, g := range a.gaps {
		if g.Line < cur {
			continue
		}
		if r < at+g.Line-cur {
			return cur + r - at, false, true
		}
		at += g.Line - cur
		cur = g.Line
		if r < at+g.Count {
			return cur, true, cur <= a.end
		}
		at += g.Count
	}
	line = cur + r - at
	return line, false, line <= a.end
}

// covers reports whether rows [first, first+n) are in the window (or past
// the document's last line, lines in all).
func (a *alignment) covers(first, n, lines int64) bool {
	if _, _, ok := a.lineAt(first); !ok {
		return false
	}
	_, _, ok := a.lineAt(min(first+n-1, a.rows-1))
	return ok || a.end >= lines-1
}

// need asks for the window around display row first (n rows in view).
func (a *alignment) need(first, n, lines int64) {
	if a == nil || a.covers(first, n, lines) {
		return
	}
	if a.busy {
		a.wantRow = first
		return
	}
	a.busy = true
	a.source(first, func(r alignRow, err error) {
		if err != nil {
			a.failed()
			return
		}
		a.load(r.Line, n, func() {})
	})
}

// load lays out the lines around line (n rows in view), then runs then.
func (a *alignment) load(line, n int64, then func()) {
	a.busy = true
	from := max(0, line-64)
	end := line + n + 192
	if end-from > 8192 {
		end = from + 8192
	}
	a.layout(from, end, func(l alignLayout, err error) {
		a.busy = false
		if err != nil {
			a.failed()
			return
		}
		a.ok, a.from, a.end, a.row, a.gaps = true, from, end, l.Row, l.Gaps
		then()
		after := a.afterReady
		a.afterReady = nil
		for _, f := range after {
			f()
		}
		if a.ready != nil {
			a.ready()
		}
		if w := a.wantRow; w >= 0 {
			a.wantRow = -1
			a.need(w, n, math.MaxInt64)
		}
	})
}

// failed drops the aligned layout (the panes show their own lines again).
func (a *alignment) failed() {
	a.busy, a.rows, a.afterReady = false, 0, nil
	if a.ready != nil {
		a.ready()
	}
}

// rowFor calls done with line's display row, loading its window first.
func (a *alignment) rowFor(line, n int64, done func(int64)) {
	if r, ok := a.rowOf(line); ok {
		done(r)
		return
	}
	if a.busy {
		a.afterReady = append(a.afterReady, func() { a.rowFor(line, n, done) })
		return
	}
	a.load(line, n, func() {
		if r, ok := a.rowOf(line); ok {
			done(r)
		}
	})
}

// ---- The view's side ----

// aligned reports whether the view lays lines out on display rows.
func (v *View) aligned() bool { return v.Align != nil && v.Align.rows > 0 }

// alignedLayout is the rows in view and the y of each gap row.
func (v *View) alignedLayout(x *ui.Ctx) ([]vrow, []float64) {
	if v.Wrap {
		return v.alignedWrapRows(x)
	}
	return v.alignedRows(x)
}

// alignedRows lists the rows in view: lines as vrows and the y of each
// gap row; it asks for the layout when the window does not cover them.
func (v *View) alignedRows(x *ui.Ctx) ([]vrow, []float64) {
	d, a := v.Doc, v.Align
	tr := v.textRect(x)
	lh := v.lineH()
	first := max(0, int64(math.Floor((d.ScrollY-padTop)/lh)))
	n := int64(math.Ceil(tr.H/lh)) + 2
	a.need(first, n, d.Lines())
	var out []vrow
	var gaps []float64
	for r := first; r < first+n && r < a.rows; r++ {
		line, gap, ok := a.lineAt(r)
		if !ok {
			continue
		}
		y := tr.Y + padTop + float64(r)*lh - d.ScrollY
		if gap {
			gaps = append(gaps, y)
			continue
		}
		if line >= d.Lines() {
			continue
		}
		s, ok := d.Line(line)
		if !ok {
			continue
		}
		out = append(out, vrow{line: line, s: s, end: u16len(s), y: y, first: true, last: true})
	}
	return out, gaps
}

// alignedTop is the source line at the top of an aligned view (the line
// after a gap) and whether the window has it.
func (v *View) alignedTop() (int64, float64, bool) {
	a := v.Align
	if v.Wrap {
		line, _, ok := a.lineAt(a.top)
		f := math.Max(0, a.px-padTop) / v.lineH()
		return line, math.Min(0.999, f-math.Floor(f)), ok
	}
	t := math.Max(0, (v.Doc.ScrollY-padTop)/v.lineH())
	line, _, ok := a.lineAt(int64(t))
	return line, t - math.Floor(t), ok
}

// setAlign switches the aligned layout on (a) or off (nil) and keeps the
// line at the top where it was.
func (v *View) setAlign(a *alignment) {
	d := v.Doc
	if d == nil {
		v.Align = a
		return
	}
	top, frac := v.topLine()
	v.Align = a
	if a == nil {
		v.goLine(top, frac)
		return
	}
	a.rowFor(top, v.linesInView(), func(r int64) {
		if v.Align == a && v.Doc == d {
			a.top, a.px = r, padTop+frac*v.lineH()
			if r == 0 && frac == 0 {
				a.px = 0
			}
			d.ScrollY = padTop + (float64(r)+frac)*v.lineH()
			if r == 0 && frac == 0 {
				d.ScrollY = 0
			}
			v.clampScroll()
		}
	})
}

// ---- With word wrap ----
//
// Each display row is as tall as the taller of the two sides' wrapped rows
// there (peerWrapRows of the page), so both panes have the same heights and
// scroll together. The view's place is a display row and a pixel offset
// into it (top, px), as wrapLine and wrapPx are without alignment.

// unitRows is how many visual rows display row r takes.
func (v *View) unitRows(x *ui.Ctx, r int64) int {
	n := 1
	for _, w := range []*View{v, v.Peer} {
		if w == nil || w.Doc == nil || !w.aligned() || !w.Wrap {
			continue
		}
		line, gap, ok := w.Align.lineAt(r)
		if ok && !gap && line < w.Doc.Lines() {
			n = max(n, w.rowCount(x, line))
		}
	}
	return n
}

// alignedWrapRows lists the rows in view with word wrap.
func (v *View) alignedWrapRows(x *ui.Ctx) ([]vrow, []float64) {
	d, a := v.Doc, v.Align
	tr := v.textRect(x)
	lh := v.lineH()
	v.normalizeAligned(x)
	a.need(a.top, int64(math.Ceil(tr.H/lh))+2, d.Lines())
	var out []vrow
	var gaps []float64
	y := tr.Y + padTop - a.px
	for r := a.top; r < a.rows && y < tr.Bottom(); r++ {
		h := v.unitRows(x, r)
		line, gap, ok := a.lineAt(r)
		used := 0
		if ok && !gap && line < d.Lines() {
			if s, has := d.Line(line); has {
				st := v.starts(x, line, s)
				for i, rs := range st {
					end := u16len(s)
					if i+1 < len(st) {
						end = st[i+1].col
					}
					ry := y + float64(i)*lh
					if ry+lh > tr.Y && ry < tr.Bottom() {
						out = append(out, vrow{line: line, s: s, start: rs, end: end, y: ry, first: i == 0, last: i == len(st)-1})
					}
				}
				used = len(st)
			}
		}
		for i := used; i < h; i++ {
			if gap || used > 0 {
				gaps = append(gaps, y+float64(i)*lh)
			}
		}
		y += float64(h) * lh
	}
	return out, gaps
}

// normalizeAligned keeps (top, px) on the display row at the top.
func (v *View) normalizeAligned(x *ui.Ctx) {
	a := v.Align
	lh := v.lineH()
	if a.top >= a.rows {
		a.top, a.px = max(0, a.rows-1), padTop
	}
	for guard := 0; guard < 100000; guard++ {
		if a.px < 0 || a.top > 0 && a.px < padTop {
			if a.top == 0 {
				a.px = 0
				break
			}
			a.top--
			a.px += float64(v.unitRows(x, a.top)) * lh
			continue
		}
		if h := float64(v.unitRows(x, a.top)) * lh; a.px >= padTop+h {
			if a.top+1 >= a.rows {
				a.px = padTop + h - lh
				break
			}
			a.px -= h
			a.top++
			continue
		}
		break
	}
}

// alignedWrapReveal shows the caret's row.
func (v *View) alignedWrapReveal(x *ui.Ctx) {
	d, a := v.Doc, v.Align
	r, ok := a.rowOf(d.Caret.Line)
	if !ok {
		caret := d.Caret
		a.rowFor(caret.Line, v.linesInView(), func(int64) {
			if v.Align == a && v.Doc == d && d.Caret == caret {
				v.alignedWrapReveal(x)
			}
		})
		return
	}
	s, ok := d.Line(d.Caret.Line)
	if !ok {
		return
	}
	_, _, i, _ := v.rowOf(x, d.Caret.Line, s, d.Caret.Col)
	tr := v.textRect(x)
	lh := v.lineH()
	v.normalizeAligned(x)
	if r < a.top {
		a.top, a.px = r, padTop+float64(i)*lh
		v.normalizeAligned(x)
		return
	}
	y := padTop - a.px
	for n := a.top; n < r && y < 2*tr.H; n++ {
		y += float64(v.unitRows(x, n)) * lh
	}
	top := y + float64(i)*lh
	switch {
	case top >= 2*tr.H:
		a.top, a.px = r, padTop+float64(i+1)*lh-(tr.H-padBottom)
	case top < 0:
		a.top, a.px = r, padTop+float64(i)*lh
	case top+lh > tr.H-padBottom/2:
		a.px += top + lh - tr.H + padBottom
	default:
		return
	}
	v.normalizeAligned(x)
}
