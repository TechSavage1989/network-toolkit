package nativeui

import "math"

// Column is one table column.
type Column struct {
	Title string
	// Width is a fixed width; zero shares the remaining width by Flex (default 1).
	Width float64
	Flex  float64
	Mono  bool
	// Align right for numbers.
	Right bool
}

// Table is the page's table (thead on panel2, 10 px bold headings, 11 px rows
// with 1 px lines) with virtualized rows: only rows in view are painted, so a
// table of a million rows costs what a screenful costs.
type Table struct {
	Node
	Columns []Column
	// Rows returns the row count; Cell returns one cell's text.
	Rows func() int
	Cell func(row, col int) string
	// CellTone colours a cell (optional).
	CellTone func(row, col int) Tone
	RowH     float64
	Selected int
	OnSelect func(row int)
	OnOpen   func(row int) // double click or Enter
	Offset   float64
	widths   []float64
	drag     bool
}

// NewTable makes a table.
func NewTable(cols []Column, rows func() int, cell func(r, c int) string) *Table {
	t := &Table{Columns: cols, Rows: rows, Cell: cell, RowH: 37, Selected: -1}
	t.Focusable, t.Grow = true, 1
	return t
}

const tableHeadH = 34

func (t *Table) count() int {
	if t.Rows == nil {
		return 0
	}
	return t.Rows()
}

func (t *Table) Measure(_ *Ctx, avail Size) Size {
	h := tableHeadH + t.RowH*float64(t.count())
	if !math.IsInf(avail.H, 1) {
		h = math.Min(h, avail.H)
	}
	return Size{avail.W, h}
}

func (t *Table) Layout(_ *Ctx, r Rect) {
	t.Bounds = r
	fixed, flex := 0.0, 0.0
	for _, c := range t.Columns {
		if c.Width > 0 {
			fixed += c.Width
		} else if c.Flex > 0 {
			flex += c.Flex
		} else {
			flex++
		}
	}
	rest := math.Max(0, r.W-fixed)
	t.widths = t.widths[:0]
	for _, c := range t.Columns {
		w := c.Width
		if w == 0 {
			f := c.Flex
			if f == 0 {
				f = 1
			}
			w = rest * f / flex
		}
		t.widths = append(t.widths, w)
	}
	t.Offset = clamp(t.Offset, 0, t.maxOffset())
}

func (t *Table) body() Rect {
	return Rect{t.Bounds.X, t.Bounds.Y + tableHeadH, t.Bounds.W, t.Bounds.H - tableHeadH}
}

func (t *Table) maxOffset() float64 {
	return math.Max(0, t.RowH*float64(t.count())-t.body().H)
}

func (t *Table) Paint(x *Ctx, c Canvas) {
	th := x.Theme
	r := t.Bounds
	c.PushClip(r)
	defer c.PopClip()
	head := Rect{r.X, r.Y, r.W, tableHeadH}
	c.FillRect(head, th.Panel2)
	c.FillRect(Rect{r.X, head.Bottom() - 1, r.W, 1}, th.Border)
	hf := th.SansFont(10, WeightBold)
	px := r.X
	for i, col := range t.Columns {
		cell := Rect{px + 12, head.Y, t.widths[i] - 24, head.H}
		s := TextFits(c, hf, col.Title, cell.W)
		tx := cell.X
		if col.Right {
			tx = cell.Right() - c.MeasureText(hf, s).W
		}
		TextCentered(c, hf, th.Muted, tx, cell, s)
		px += t.widths[i]
	}
	body := t.body()
	c.PushClip(body)
	defer c.PopClip()
	n := t.count()
	first := int(t.Offset / t.RowH)
	f := th.SansFont(11, WeightNormal)
	mf := th.MonoFont(11, WeightNormal)
	for row := first; row < n; row++ {
		y := body.Y + float64(row)*t.RowH - t.Offset
		if y > body.Bottom() {
			break
		}
		rr := Rect{r.X, y, r.W, t.RowH}
		switch {
		case row == t.Selected:
			c.FillRect(rr, th.AccentBg)
		case x.Hovered(t) && rr.Contains(x.Pointer()):
			c.FillRect(rr, Mix(th.Hover, 0.55, Transparent))
		}
		if row < n-1 {
			c.FillRect(Rect{r.X, rr.Bottom() - 1, r.W, 1}, th.Line)
		}
		px := r.X
		for i, col := range t.Columns {
			cell := Rect{px + 12, y, t.widths[i] - 24, t.RowH}
			font := f
			if col.Mono {
				font = mf
			}
			tone := ToneText
			if t.CellTone != nil {
				tone = t.CellTone(row, i)
			}
			s := TextFits(c, font, t.Cell(row, i), cell.W)
			tx := cell.X
			if col.Right {
				tx = cell.Right() - c.MeasureText(font, s).W
			}
			TextCentered(c, font, tone.Color(th), tx, cell, s)
			px += t.widths[i]
		}
	}
	if max := t.maxOffset(); max > 0 {
		h := math.Max(24, body.H*body.H/(body.H+max))
		ty := body.Y + (body.H-h)*t.Offset/max
		c.FillRoundRect(Rect{body.Right() - 7, ty, 6, h}, 3, th.Border)
	}
}

func (t *Table) rowAt(p Point) int {
	b := t.body()
	if !b.Contains(p) {
		return -1
	}
	row := int((p.Y - b.Y + t.Offset) / t.RowH)
	if row >= t.count() {
		return -1
	}
	return row
}

// Select makes row the selection and scrolls it into view.
func (t *Table) Select(row int) {
	n := t.count()
	if n == 0 {
		return
	}
	row = clampInt(row, 0, n-1)
	t.Selected = row
	top := float64(row) * t.RowH
	if top < t.Offset {
		t.Offset = top
	} else if top+t.RowH > t.Offset+t.body().H {
		t.Offset = top + t.RowH - t.body().H
	}
	if t.OnSelect != nil {
		t.OnSelect(row)
	}
}

func (t *Table) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseMove:
		return true
	case MouseWheel:
		t.Offset = clamp(t.Offset-e.Wheel*t.RowH, 0, t.maxOffset())
		return true
	case MouseDown:
		if row := t.rowAt(e.Pos); row >= 0 {
			t.Select(row)
			if e.Clicks == 2 && t.OnOpen != nil {
				t.OnOpen(row)
			}
		}
		return true
	case KeyDown:
		page := int(t.body().H / t.RowH)
		switch e.Key {
		case KeyArrowDown:
			t.Select(t.Selected + 1)
		case KeyArrowUp:
			t.Select(t.Selected - 1)
		case KeyPageDown:
			t.Select(t.Selected + page)
		case KeyPageUp:
			t.Select(t.Selected - page)
		case KeyHome:
			t.Select(0)
		case KeyEnd:
			t.Select(t.count() - 1)
		case KeyEnter:
			if t.OnOpen != nil && t.Selected >= 0 {
				t.OnOpen(t.Selected)
			}
		default:
			return false
		}
		return true
	}
	return false
}
