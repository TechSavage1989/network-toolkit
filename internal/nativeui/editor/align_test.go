package editor

import (
	"fmt"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestAlignmentMapsLinesAndGapRows(t *testing.T) {
	// Lines 10.. of a window from 8: a gap of 3 rows before line 12.
	a := &alignment{rows: 100, ok: true, from: 8, end: 40, row: 8, gaps: []alignGap{{Line: 12, Count: 3}}}
	for line, row := range map[int64]int64{8: 8, 11: 11, 12: 15, 13: 16} {
		if r, ok := a.rowOf(line); !ok || r != row {
			t.Errorf("row of %d: %d %v, want %d", line, r, ok, row)
		}
	}
	for row, want := range map[int64][2]int64{11: {11, 0}, 12: {12, 1}, 14: {12, 1}, 15: {12, 0}, 20: {17, 0}} {
		line, gap, ok := a.lineAt(row)
		if !ok || line != want[0] || gap != (want[1] == 1) {
			t.Errorf("row %d: line %d gap %v ok %v, want %v", row, line, gap, ok, want)
		}
	}
	// A gap right at the window's first line comes before it.
	b := &alignment{rows: 100, ok: true, from: 5, end: 40, row: 5, gaps: []alignGap{{Line: 5, Count: 2}}}
	if line, gap, _ := b.lineAt(5); !gap || line != 5 {
		t.Fatal("the gap at the first line")
	}
	if r, _ := b.rowOf(5); r != 7 {
		t.Fatalf("line 5 after its gap: row %d", r)
	}
}

func TestCompareAlignsTheSidesWithGapRows(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Dark)
	h.Timers = true
	var left, right strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&left, "interface Gi0/%d\n", i)
		if i < 10 || i >= 13 {
			fmt.Fprintf(&right, "interface Gi0/%d\n", i)
		}
	}
	a := openText(t, e, l, "a.cfg", left.String())
	b := openText(t, e, l, "b.cfg", right.String())
	u.Layout()
	e.activate(a)
	e.openCompare(a, b)
	c := e.cmp
	fireUntil(t, l, h, func() bool {
		return c.job != nil && c.job.status != nil && c.job.status.Done && c.view(1).Align != nil && c.view(1).Align.ok && c.view(0).Align != nil && c.view(0).Align.ok
	})
	u.Layout()
	rv := c.view(1)
	if !rv.aligned() || rv.Align.rows != 121 {
		t.Fatalf("aligned %v rows %d", rv.aligned(), rv.Align.rows)
	}
	// Right line 10 ("Gi0/13") sits on the row of left line 13.
	if r, ok := rv.Align.rowOf(10); !ok || r != 13 {
		t.Fatalf("right line 11 on row %d %v", r, ok)
	}
	_, gaps := rv.alignedRows(e.x)
	if len(gaps) != 3 {
		t.Fatalf("%d gap rows in view", len(gaps))
	}
	if rv.contentH() != c.view(0).contentH() {
		t.Fatal("aligned panes differ in height")
	}
	// Scrolling one pane moves the other to the same rows.
	lv := c.view(0)
	lv.Doc.ScrollY = 40 * lv.lineH()
	lv.clampScroll()
	fireUntil(t, l, h, func() bool { c.tick(); return rv.Doc.ScrollY == lv.Doc.ScrollY })
	top, _ := rv.topLine()
	if want, _ := lv.topLine(); top != want-3 {
		t.Fatalf("right top line %d, left %d", top, want)
	}
	// Closing the comparison gives the panes their own lines back.
	e.closeCompare()
	if rv.Align != nil {
		t.Fatal("still aligned after Compare closed")
	}
}

func TestAlignedPanesKeepTheirRowsWithWordWrap(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Dark)
	h.Timers = true
	var left, right strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&left, "line %d\n", i)
		switch {
		case i == 2:
			// A long line on the right only: it wraps there.
			fmt.Fprintf(&right, "line %d %s\n", i, strings.Repeat("description uplink ", 4))
		case i >= 5 && i < 8:
		default:
			fmt.Fprintf(&right, "line %d\n", i)
		}
	}
	a := openText(t, e, l, "a.cfg", left.String())
	b := openText(t, e, l, "b.cfg", right.String())
	u.Layout()
	e.openCompare(a, b)
	c := e.cmp
	fireUntil(t, l, h, func() bool {
		return c.job != nil && c.job.status != nil && c.job.status.Done && c.view(0).Align != nil && c.view(0).Align.ok && c.view(1).Align != nil && c.view(1).Align.ok
	})
	e.wrap.OnChange(true)
	u.Layout()
	lv, rv := c.view(0), c.view(1)
	if !lv.Wrap || !lv.aligned() {
		t.Fatal("not wrapped and aligned")
	}
	at := func(v *View, line int64) float64 {
		rows, _ := v.alignedLayout(e.x)
		for _, r := range rows {
			if r.line == line && r.first {
				return r.y - v.Bounds.Y
			}
		}
		for _, r := range rows {
			t.Logf("row line %d first %v y %v", r.line, r.first, r.y)
		}
		t.Fatalf("line %d not in view (top %d px %v bounds %v ok %v)", line, v.Align.top, v.Align.px, v.Bounds, v.Align.ok)
		return 0
	}
	// "line 10" is line 10 on the left and line 7 on the right; above it the
	// right's long line wrapped and the left has three lines the right lacks.
	if ly, ry := at(lv, 10), at(rv, 7); ly != ry {
		t.Fatalf("line 10 at %v on the left, %v on the right", ly, ry)
	}
	if lr := lv.unitRows(e.x, 2); lr < 2 || lr != rv.unitRows(e.x, 2) {
		t.Fatalf("the wrapped row is %d rows on the left, %d on the right", lr, rv.unitRows(e.x, 2))
	}
	_, lgaps := lv.alignedLayout(e.x)
	_, rgaps := rv.alignedLayout(e.x)
	if len(lgaps) < 2 || len(rgaps) != 3 {
		t.Fatalf("gap rows: left %d right %d", len(lgaps), len(rgaps))
	}
	// Scrolling one side moves the other by the same rows.
	lv.scrollBy(e.x, 5*lv.lineH())
	fireUntil(t, l, h, func() bool { c.tick(); return rv.Align.top == lv.Align.top && rv.Align.px == lv.Align.px })
}
