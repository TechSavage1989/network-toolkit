package terminal

import (
	"strconv"
	"strings"
	"unicode"

	ui "networktoolkit/internal/nativeui"
)

// match is one hit: absolute line and cell columns [from, to).
type match struct{ line, from, to int }

// lineCells returns a line's text and the cell column of each rune.
func lineCells(v *View, n int) ([]rune, []int) {
	l := v.line(n)
	if l == nil {
		return nil, nil
	}
	var rs []rune
	var cols []int
	for i, c := range l.Cells {
		if c.Width == 0 {
			continue
		}
		ch := c.Ch
		if ch == 0 {
			ch = ' '
		}
		rs = append(rs, ch)
		cols = append(cols, i)
	}
	return rs, cols
}

// Matches finds every occurrence of q in the retained lines.
func (v *View) Matches(q string, matchCase bool) []match {
	if q == "" {
		return nil
	}
	needle := []rune(q)
	if !matchCase {
		needle = []rune(strings.ToLower(q))
	}
	var out []match
	first := v.Emu.Trimmed()
	for n := first; n < first+v.Emu.Lines(); n++ {
		rs, cols := lineCells(v, n)
		if !matchCase {
			for i := range rs {
				rs[i] = unicode.ToLower(rs[i])
			}
		}
		for i := 0; i+len(needle) <= len(rs); i++ {
			ok := true
			for j, r := range needle {
				if rs[i+j] != r {
					ok = false
					break
				}
			}
			if ok {
				end := cols[i+len(needle)-1] + 1
				if l := v.line(n); end < len(l.Cells) && l.Cells[end].Width == 0 {
					end++
				}
				out = append(out, match{n, cols[i], end})
				i += len(needle) - 1
			}
		}
	}
	return out
}

// findBar is #terminalSearch: a row the Find button and Ctrl+Shift+F toggle
// (owner rule: no separate close button; Escape in the row closes it too).
type findBar struct {
	*ui.Box
	w      *Workspace
	input  *ui.TextField
	match  *ui.Checkbox
	result *ui.Label
	cur    int
}

func newFindBar(w *Workspace) *findBar {
	f := &findBar{w: w, cur: -1}
	f.input = ui.NewTextField("Find in terminal output", func(string) { f.cur = -1; f.step(true, true) })
	f.input.Clear = true
	f.input.Label = "Find terminal text"
	f.input.Grow = 1
	f.input.Shrink = true
	f.input.MaxW = 360
	f.input.OnEnter = func() { f.step(true, false) }
	prev := newBtn("Previous", "", kindGhost, func() { f.step(false, false) })
	next := newBtn("Next", "", kindGhost, func() { f.step(true, false) })
	f.match = ui.NewCheckbox("Match case", false, func(bool) { f.cur = -1; f.step(true, true) })
	f.result = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	f.Box = boxed(ui.AxisRow, 7, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Sym(6, 8)}
	}, f.input, prev, next, f.match, f.result)
	f.Hidden = true
	return f
}

// Event closes the row on Escape.
func (f *findBar) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.KeyDown && e.Key == ui.KeyEscape {
		f.w.toggleFind(false)
		return true
	}
	return f.Box.Event(x, e)
}

// step selects the next or previous match and scrolls it into view.
func (f *findBar) step(forward, again bool) {
	s := f.w.current()
	if s == nil {
		return
	}
	ms := s.view.Matches(f.input.Value, f.match.Checked)
	if len(ms) == 0 {
		s.view.ClearSelection()
		if f.input.Value == "" {
			f.result.Text = ""
		} else {
			f.result.Text = "No results"
		}
		return
	}
	switch {
	case f.cur < 0 || f.cur >= len(ms):
		f.cur = len(ms) - 1 // xterm's search starts from the latest output
	case again:
	case forward:
		f.cur = (f.cur + 1) % len(ms)
	default:
		f.cur = (f.cur - 1 + len(ms)) % len(ms)
	}
	m := ms[f.cur]
	s.view.Select(m.line, m.from, m.to)
	s.view.ScrollToLine(m.line)
	f.result.Text = strconv.Itoa(f.cur+1) + " of " + strconv.Itoa(len(ms))
}

// toggleFind opens or closes the Find row.
func (w *Workspace) toggleFind(open bool) {
	if w.current() == nil {
		open = false
	}
	w.find.Hidden = !open
	w.findB.Selected = open
	if w.x == nil {
		return
	}
	if open {
		w.x.Focus(w.find.input)
		w.find.step(true, true)
	} else if s := w.current(); s != nil {
		w.x.Focus(s.view)
	}
}
