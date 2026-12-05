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
// Word wrap keeps the unaligned layout (a known difference: the page also
// pads wrapped rows of the other side).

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
func (v *View) aligned() bool { return v.Align != nil && !v.Wrap && v.Align.rows > 0 }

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
	t := math.Max(0, (v.Doc.ScrollY-padTop)/v.lineH())
	line, _, ok := v.Align.lineAt(int64(t))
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
	if a == nil || v.Wrap {
		v.goLine(top, frac)
		return
	}
	a.rowFor(top, v.linesInView(), func(r int64) {
		if v.Align == a && v.Doc == d {
			d.ScrollY = padTop + (float64(r)+frac)*v.lineH()
			if r == 0 && frac == 0 {
				d.ScrollY = 0
			}
			v.clampScroll()
		}
	})
}
