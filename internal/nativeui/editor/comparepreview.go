package editor

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// Show only differences (mountDifferencePreview of editor-compare.js, fed
// by readChangedRows of editor-disk-compare.js): a list of the changed
// rows of both documents over the comparison grid, read 128 rows at a time
// from the engine's changed-rows and the documents' own windows. The rows
// are read for the part in view only.

const previewBar = 10.0

type previewCell struct {
	line        int64
	text        string
	kind        string // changed, added, removed, moved
	counterpart int64  // a moved line's line in the other document, -1 none
	truncated   bool
}

type previewRows struct {
	start int64
	rows  [][2]*previewCell
}

// cmpPreview is .nt-compare-preview.
type cmpPreview struct {
	ui.Box
	c      *comparison
	status *ui.Label
	list   *cmpPreviewList
}

type cmpPreviewList struct {
	ui.Node
	p       *cmpPreview
	top     float64
	cache   *previewRows
	asked   [2]int64 // the range being read
	reading bool
	key     *cmpJob
	err     string
	drag    *struct{ y0, top float64 }
}

func newCmpPreview(c *comparison) *cmpPreview {
	p := &cmpPreview{c: c}
	p.Axis, p.Align, p.Grow = ui.AxisColumn, ui.AlignStretch, 1
	p.status = ui.Text("", 12, ui.WeightNormal, ui.ToneText)
	p.status.Grow, p.status.Shrink = 1, true
	back := ui.NewButton("Return to editable comparison", "", ui.BtnGhost, func() { c.setOnly(false) })
	back.Small = true
	tools := &ui.Box{Node: ui.Node{Children: []ui.Widget{p.status, back}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 6}
	tools.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 8), Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	p.list = &cmpPreviewList{p: p}
	p.list.Grow, p.list.Shrink = 1, true
	p.list.Focusable = true
	p.list.Label = "Changed lines"
	p.Children = []ui.Widget{tools, p.list}
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	return p
}

// refresh is refresh() of the preview: the count and a fresh read.
func (p *cmpPreview) refresh(reset bool) {
	l := p.list
	l.cache, l.reading, l.err = nil, false, ""
	if reset {
		l.top = 0
	}
	j := p.c.job
	switch {
	case j == nil || j.status == nil:
		p.status.Text = "Choose two documents to compare."
	case j.status.ChangedRows == 0:
		p.status.Text = "No differences."
	default:
		p.status.Text = group(j.status.ChangedRows) + " changed rows"
	}
}

func (l *cmpPreviewList) count() int64 {
	if j := l.p.c.job; j != nil && j.status != nil {
		return j.status.ChangedRows
	}
	return 0
}

// rowH is max(25, ceil(font × 1.55 + 4)).
func (l *cmpPreviewList) rowH() float64 {
	return math.Max(25, math.Ceil(l.p.c.e.view.FontSize*1.55+4))
}

func (l *cmpPreviewList) extent() float64 {
	return math.Max(0, float64(l.count())*l.rowH()-l.Bounds.H)
}

func (l *cmpPreviewList) setTop(t float64) {
	l.top = math.Max(0, math.Min(l.extent(), t))
}

func (l *cmpPreviewList) Layout(_ *ui.Ctx, r ui.Rect) { l.Bounds = r }

func (l *cmpPreviewList) Measure(x *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 0} }

func (l *cmpPreviewList) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := l.Bounds
	c.FillRect(r, t.Panel)
	c.PushClip(r)
	defer c.PopClip()
	l.setTop(l.top)
	rh := l.rowH()
	n := l.count()
	first := int64(l.top / rh)
	last := min(n, int64(math.Ceil((l.top+r.H)/rh)))
	if l.err != "" {
		l.p.status.Text = l.err
	}
	if n > 0 && last > first && (l.cache == nil || first < l.cache.start || last > l.cache.start+int64(len(l.cache.rows))) {
		l.read(max(0, first-24), min(n, last+40))
	}
	colors := defaultDiffColors.themed(t)
	f := t.MonoFont(l.p.c.e.view.FontSize, ui.WeightNormal)
	bold := t.MonoFont(l.p.c.e.view.FontSize, ui.WeightBold)
	ch := x.Measure(f, "0").W
	w := r.W
	if l.extent() > 0 {
		w -= previewBar
	}
	half := w / 2
	if l.cache != nil {
		for i, pair := range l.cache.rows {
			row := l.cache.start + int64(i)
			if row < first || row >= last {
				continue
			}
			y := r.Y + float64(row)*rh - l.top
			for side := 0; side < 2; side++ {
				cell := ui.Rect{X: r.X + float64(side)*half, Y: y, W: half, H: rh}
				v := pair[side]
				kind := "gap"
				if v != nil {
					kind = v.kind
				}
				switch kind {
				case "changed":
					c.FillRect(cell, ui.Mix(colors.warn, .15, t.Panel))
				case "added":
					c.FillRect(cell, ui.Mix(colors.good, .15, t.Panel))
				case "removed":
					c.FillRect(cell, ui.Mix(colors.bad, .15, t.Panel))
				case "gap":
					c.FillRect(cell, t.Panel2)
				}
				c.FillRect(ui.Rect{X: cell.Right() - 1, Y: y, W: 1, H: rh}, t.Border)
				if v == nil {
					continue
				}
				// padding 2 px 8 px, gap 8 px: the symbol (1ch), the line
				// number (at least 5ch, right-aligned) and the text.
				ty := y + 2 + (rh-4-ui.LineHeight(f))/2
				sym := map[string]string{"changed": "~", "removed": "−", "added": "+", "moved": "↔"}[kind]
				col := colors.warn
				if kind == "added" {
					col = colors.good
				} else if kind == "removed" {
					col = colors.bad
				}
				sx := cell.X + 8
				c.Text(bold, col, sx+(ch-x.Measure(bold, sym).W)/2, ty, sym)
				num := strconv.FormatInt(v.line+1, 10)
				nw := math.Max(5*ch, x.Measure(f, num).W)
				nx := sx + ch + 8
				c.Text(f, t.Muted, nx+nw-x.Measure(f, num).W, ty, num)
				tx := nx + nw + 8
				c.PushClip(ui.Rect{X: tx, Y: y, W: math.Max(0, cell.Right()-8-tx), H: rh})
				c.Text(f, t.Text, tx, ty, strings.ReplaceAll(v.text, "\t", "    "))
				c.PopClip()
			}
		}
	}
	if ext := l.extent(); ext > 0 {
		bar := ui.Rect{X: r.Right() - previewBar, Y: r.Y, W: previewBar, H: r.H}
		th := math.Max(20, r.H*r.H/(r.H+ext))
		ty := bar.Y + (r.H-th)*l.top/ext
		c.FillRoundRect(ui.Rect{X: bar.X + 2, Y: ty + 2, W: bar.W - 4, H: th - 4}, 4, t.Muted)
	}
}

func (l *cmpPreviewList) Event(x *ui.Ctx, e *ui.Event) bool {
	r := l.Bounds
	switch e.Kind {
	case ui.MouseWheel:
		if e.Wheel == 0 || e.Ctrl() {
			return false
		}
		l.setTop(l.top - e.Wheel*wheelPixels)
		x.Invalidate()
		return true
	case ui.MouseDown:
		if e.Button == ui.ButtonLeft && l.extent() > 0 && e.Pos.X >= r.Right()-previewBar {
			l.drag = &struct{ y0, top float64 }{e.Pos.Y, l.top}
		}
		return e.Button == ui.ButtonLeft
	case ui.MouseMove:
		if l.drag == nil || !x.Pressed(l) {
			return false
		}
		ext := l.extent()
		th := math.Max(20, r.H*r.H/(r.H+ext))
		if r.H > th {
			l.setTop(l.drag.top + (e.Pos.Y-l.drag.y0)*ext/(r.H-th))
			x.Invalidate()
		}
		return true
	case ui.MouseUp:
		l.drag = nil
		return true
	case ui.KeyDown:
		rh := l.rowH()
		switch e.Key {
		case ui.KeyArrowDown:
			l.setTop(l.top + rh)
		case ui.KeyArrowUp:
			l.setTop(l.top - rh)
		case ui.KeyPageDown:
			l.setTop(l.top + r.H)
		case ui.KeyPageUp:
			l.setTop(l.top - r.H)
		case ui.KeyHome:
			l.setTop(0)
		case ui.KeyEnd:
			l.setTop(l.extent())
		default:
			return false
		}
		x.Invalidate()
		return true
	}
	return false
}

// read fetches rows [start, end) (readChangedRows).
func (l *cmpPreviewList) read(start, end int64) {
	c := l.p.c
	j := c.job
	if j == nil || l.reading && l.key == j && start >= l.asked[0] && end <= l.asked[1] {
		return
	}
	left, right := c.doc(0), c.doc(1)
	if left == nil || right == nil {
		return
	}
	l.reading, l.key, l.asked = true, j, [2]int64{start, end}
	docs := [2]previewSource{{left.UID, left.Lease}, {right.UID, right.Lease}}
	e := c.e
	go func() {
		rows, err := readChangedRows(j.ctx, e.backend, j.id, docs, start, end-start)
		e.post(func() {
			if c.job != j || c.disposed || l.key != j || l.asked != [2]int64{start, end} {
				return
			}
			l.reading = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					l.err = err.Error()
				}
				e.invalidate()
				return
			}
			l.cache = &previewRows{start: start, rows: rows}
			e.invalidate()
		})
	}()
}

type previewSource struct {
	uid   string
	lease uint64
}

type changedRun struct {
	Diff
	Offset int64 `json:"offset"`
	Count  int64 `json:"count"`
}

func readChangedRows(ctx context.Context, b Backend, id string, docs [2]previewSource, start, count int64) ([][2]*previewCell, error) {
	var out [][2]*previewCell
	for offset := int64(0); offset < count; offset += 128 {
		var runs []changedRun
		if err := b.Compare(ctx, CompareRequest{ID: id, Action: "changed-rows", Start: start + offset, Limit: int(min(128, count-offset))}, &runs); err != nil {
			return nil, err
		}
		for _, run := range runs {
			rows, err := readChangedRun(ctx, b, docs, run)
			if err != nil {
				return nil, err
			}
			out = append(out, rows...)
		}
	}
	return out, nil
}

// readChangedRun reads a run's lines of both documents and pairs them.
func readChangedRun(ctx context.Context, b Backend, docs [2]previewSource, run changedRun) ([][2]*previewCell, error) {
	var sides [2][]*previewCell
	for side := 0; side < 2; side++ {
		from, total := run.Left, run.LeftCount
		if side == 1 {
			from, total = run.Right, run.RightCount
		}
		n := max(0, min(run.Count, total-run.Offset))
		line, end := from+run.Offset, from+run.Offset+n
		for line < end {
			var w Window
			l := line
			if err := b.Buffer(ctx, docs[side].uid, Request{Lease: docs[side].lease, Action: "window", Line: &l, Limit: pageUnits, Align: true}, &w); err != nil {
				return nil, err
			}
			parts := strings.Split(w.Text, "\n")
			complete := w.Start+u16len(w.Text) >= w.Units
			var got []*previewCell
			for i, p := range parts {
				n := w.Line + int64(i)
				if n < line || n >= end {
					continue
				}
				got = append(got, &previewCell{line: n, text: strings.TrimSuffix(p, "\r"), counterpart: -1})
			}
			if len(got) == 0 {
				return nil, errors.New("Could not read the changed lines.")
			}
			lastLine := w.Line + int64(len(parts)-1)
			if last := got[len(got)-1]; last.line == lastLine && !complete {
				if len(got) > 1 {
					got = got[:len(got)-1]
				} else {
					last.truncated = true
					last.text += " … (open the editable comparison to view the full line)"
				}
			}
			sides[side] = append(sides[side], got...)
			line = got[len(got)-1].line + 1
		}
	}
	paired := min(run.LeftCount, run.RightCount)
	rows := make([][2]*previewCell, run.Count)
	for i := range rows {
		var l, r *previewCell
		if i < len(sides[0]) {
			l = sides[0][i]
		}
		if i < len(sides[1]) {
			r = sides[1][i]
		}
		tail := run.Offset + int64(i) - paired
		replaced := false
		switch {
		case l != nil && r != nil:
			l.kind, r.kind = "changed", "changed"
			if !l.truncated && !r.truncated && lowSimilarity(l.text, r.text) {
				l.kind, r.kind = "removed", "added"
				replaced = true
			}
		case l != nil:
			l.kind = "removed"
		case r != nil:
			r.kind = "added"
		}
		if run.MovedTo != 0 && tail >= 0 && !replaced {
			if v := firstCell(l, r); v != nil {
				v.kind, v.counterpart = "moved", run.MovedTo+tail-1
			}
		}
		rows[i] = [2]*previewCell{l, r}
	}
	return rows, nil
}

func firstCell(a, b *previewCell) *previewCell {
	if a != nil {
		return a
	}
	return b
}

// setOnly shows or hides the changed rows.
func (c *comparison) setOnly(on bool) {
	if c.only == on {
		return
	}
	c.only = on
	if on {
		if c.preview == nil {
			c.preview = newCmpPreview(c)
		}
		c.preview.refresh(true)
	}
	c.e.placeBody()
	c.e.relayout()
	if c.e.x != nil {
		if on {
			c.e.x.Focus(c.preview.list)
		} else {
			c.e.view.focus(c.e.x)
		}
	}
}
