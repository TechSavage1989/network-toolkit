package nativeui

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// TextArea is the page's textarea: input background, 1 px border, radius 7
// (Radius overrides), padding 9px 11px, line-height 1.5, soft wrapped lines
// and a vertical scroll bar. Enter inserts a line break and Ctrl+Enter calls
// OnSubmit. Line breaks are kept as "\n", as a browser textarea's value is.
type TextArea struct {
	Node
	Value       string
	Placeholder string
	Mono        bool
	ReadOnly    bool
	FontSize    float64 // default 13 (12 when Mono, the page's .mono)
	Radius      float64 // default 7
	// Rows sets the measured height in lines (default: the page's 82 px minimum).
	Rows     int
	OnChange func(string)
	OnSubmit func() // Ctrl+Enter
	// NoWrap keeps each line on one row and scrolls sideways (wrap="off").
	NoWrap bool
	// Gutter shows line numbers at the left (the hosts editor's
	// .he-line-numbers: 55 px, panel background, a line at its right).
	Gutter bool
	// Flat draws no border or rounded corners, on the second panel colour
	// (.he-textarea), with the page's 10/12 px padding.
	Flat bool
	// KeyHook sees each key before the area does; true means handled
	// (the hosts editor keeps its own undo history for Ctrl+Z / Ctrl+Y).
	KeyHook func(x *Ctx, e *Event) bool
	// OnScroll runs after the text scrolled.
	OnScroll func()
	// Pad overrides the text inset (10 px top and bottom, 12 left, 20 right)
	// for areas with their own CSS padding, such as the Terminal command bar's
	// 5px 8px; NoBar hides the scroll bar (scrollbar-width:none), the text
	// still scrolls with the caret, keys and wheel.
	Pad   *Insets
	NoBar bool

	runes  []rune
	caret  int
	anchor int
	offset float64 // vertical scroll in px
	hoff   float64 // sideways scroll in px (NoWrap)
	widest float64 // widest row in px (NoWrap)
	undo   []fieldState
	redo   []fieldState
	blink  bool
	cancel func()
	drag   bool
	thumb  *float64 // grab offset while dragging the scroll thumb

	rows      []taRow
	rowsFor   string
	rowsWidth float64
	widths    map[rune]float64
	widthFont Font
	goalX     float64
	keepGoal  bool
	follow    bool // scroll the caret into view at the next layout
}

type taRow struct{ start, end int } // rune range, end excludes the "\n"

// NewTextArea makes a text area.
func NewTextArea(placeholder string, onChange func(string)) *TextArea {
	a := &TextArea{Placeholder: placeholder, OnChange: onChange}
	a.Focusable, a.Cursor, a.Label = true, CursorText, placeholder
	return a
}

// SetValue replaces the text without calling OnChange; the caret goes to the end.
func (a *TextArea) SetValue(s string) {
	s = normalizeBreaks(s)
	a.Value, a.runes = s, []rune(s)
	a.undo, a.redo = nil, nil
	a.CaretToEnd()
}

// CaretToEnd puts the caret after the last character and scrolls to it.
func (a *TextArea) CaretToEnd() {
	a.sync()
	a.caret, a.anchor = len(a.runes), len(a.runes)
	a.follow = true
}

// Select selects runes [from, to) (the caret at to).
func (a *TextArea) Select(from, to int) {
	a.sync()
	a.anchor, a.caret = clampInt(from, 0, len(a.runes)), clampInt(to, 0, len(a.runes))
	a.follow = true
}

func normalizeBreaks(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
}

func (a *TextArea) sync() {
	if string(a.runes) != a.Value {
		a.runes = []rune(a.Value)
		a.caret = clampInt(a.caret, 0, len(a.runes))
		a.anchor = clampInt(a.anchor, 0, len(a.runes))
	}
}

func (a *TextArea) font(x *Ctx) Font {
	size := a.FontSize
	if a.Mono {
		if size == 0 {
			size = 12
		}
		return x.Theme.MonoFont(size, WeightNormal)
	}
	if size == 0 {
		size = 13
	}
	return x.Theme.SansFont(size, WeightNormal)
}

func (a *TextArea) radius() float64 {
	if a.Radius > 0 {
		return a.Radius
	}
	return 7
}

func (a *TextArea) Measure(x *Ctx, avail Size) Size {
	w := 240.0
	if !math.IsInf(avail.W, 1) && avail.W > 0 {
		w = avail.W
	}
	h := 82.0
	if a.Rows > 0 {
		h = float64(a.Rows)*LineHeight(a.font(x)) + 18 + 2
	}
	return Size{w, h}
}

func (a *TextArea) Layout(x *Ctx, r Rect) {
	a.Bounds = r
	a.layoutRows(x)
	if a.follow {
		a.follow = false
		a.scrollToCaret(x)
	}
	a.offset = clamp(a.offset, 0, a.maxOffset(x))
	a.hoff = clamp(a.hoff, 0, a.maxHOffset())
}

func (a *TextArea) maxHOffset() float64 {
	if !a.NoWrap {
		return 0
	}
	return math.Max(0, a.widest+8-a.inner().W)
}

func (a *TextArea) inner() Rect {
	in := a.Bounds.Inset(Insets{10, 20, 10, 12})
	if a.Pad != nil {
		in = a.Bounds.Inset(*a.Pad)
	}
	if a.Gutter {
		in.X += gutterW
		in.W -= gutterW
	}
	if a.NoWrap {
		in.H -= 10 // the sideways bar
	}
	return in
}

const gutterW = 55

// SelectionRange is the selection in runes (start <= end).
func (a *TextArea) SelectionRange() (int, int) {
	a.sync()
	return a.sel()
}

// ScrollOffset is the vertical scroll in px.
func (a *TextArea) ScrollOffset() float64 { return a.offset }

func (a *TextArea) runeW(x *Ctx, f Font, r rune) float64 {
	if a.widths == nil || a.widthFont != f {
		a.widths, a.widthFont = map[rune]float64{}, f
	}
	if w, ok := a.widths[r]; ok {
		return w
	}
	s := string(r)
	if r == '\t' {
		s = "    "
	}
	w := x.Measure(f, s).W
	a.widths[r] = w
	return w
}

// layoutRows breaks the text into visual rows: at "\n", and where a line is
// wider than the box, after the last space that fits (or mid-word).
func (a *TextArea) layoutRows(x *Ctx) {
	a.sync()
	in := a.inner()
	if a.rowsFor == a.Value && a.rowsWidth == in.W && a.rows != nil {
		return
	}
	f := a.font(x)
	a.rows = a.rows[:0]
	if a.NoWrap {
		start, w := 0, 0.0
		a.widest = 0
		for i := 0; i <= len(a.runes); i++ {
			if i == len(a.runes) || a.runes[i] == '\n' {
				a.rows = append(a.rows, taRow{start, i})
				a.widest = math.Max(a.widest, w)
				start, w = i+1, 0
				continue
			}
			w += a.runeW(x, f, a.runes[i])
		}
		a.rowsFor, a.rowsWidth = a.Value, in.W
		return
	}
	start, w, lastSpace := 0, 0.0, -1
	for i := 0; i <= len(a.runes); i++ {
		if i == len(a.runes) || a.runes[i] == '\n' {
			a.rows = append(a.rows, taRow{start, i})
			start, w, lastSpace = i+1, 0, -1
			continue
		}
		cw := a.runeW(x, f, a.runes[i])
		if w+cw > in.W && i > start {
			brk := i
			if lastSpace >= start {
				brk = lastSpace + 1
			}
			a.rows = append(a.rows, taRow{start, brk})
			start, lastSpace = brk, -1
			w = 0
			for j := start; j < i; j++ {
				w += a.runeW(x, f, a.runes[j])
			}
		}
		if a.runes[i] == ' ' {
			lastSpace = i
		}
		w += cw
	}
	a.rowsFor, a.rowsWidth = a.Value, in.W
}

func (a *TextArea) lineH(x *Ctx) float64 { return LineHeight(a.font(x)) }

func (a *TextArea) maxOffset(x *Ctx) float64 {
	return math.Max(0, float64(len(a.rows))*a.lineH(x)-a.inner().H)
}

// rowOf returns the visual row holding rune index i (a wrapped row's end is
// the next row's start, so a caret there shows on the next row).
func (a *TextArea) rowOf(i int) int {
	lo, hi := 0, len(a.rows)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if a.rows[mid].start <= i {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (a *TextArea) xOf(x *Ctx, row, i int) float64 {
	f := a.font(x)
	w := 0.0
	for j := a.rows[row].start; j < i && j < a.rows[row].end; j++ {
		w += a.runeW(x, f, a.runes[j])
	}
	return w
}

func (a *TextArea) indexAtX(x *Ctx, row int, px float64) int {
	f := a.font(x)
	r := a.rows[row]
	w := 0.0
	for j := r.start; j < r.end; j++ {
		cw := a.runeW(x, f, a.runes[j])
		if px < w+cw/2 {
			return j
		}
		w += cw
	}
	return r.end
}

func (a *TextArea) indexAt(x *Ctx, p Point) int {
	a.layoutRows(x)
	in := a.inner()
	row := int(math.Floor((p.Y - in.Y + a.offset) / a.lineH(x)))
	row = clampInt(row, 0, len(a.rows)-1)
	return a.indexAtX(x, row, p.X-in.X+a.hoff)
}

func (a *TextArea) scrollToCaret(x *Ctx) {
	if len(a.rows) == 0 {
		return
	}
	lh := a.lineH(x)
	y := float64(a.rowOf(a.caret)) * lh
	in := a.inner()
	if y < a.offset {
		a.offset = y
	} else if y+lh > a.offset+in.H {
		a.offset = y + lh - in.H
	}
	if a.NoWrap {
		cx := a.xOf(x, a.rowOf(a.caret), a.caret)
		if cx < a.hoff {
			a.hoff = math.Max(0, cx-20)
		} else if cx > a.hoff+in.W-4 {
			a.hoff = cx - in.W + 24
		}
	}
	if a.OnScroll != nil {
		a.OnScroll()
	}
}

func (a *TextArea) sel() (int, int) {
	if a.caret < a.anchor {
		return a.caret, a.anchor
	}
	return a.anchor, a.caret
}

// Selected returns the selected text.
func (a *TextArea) Selected() string {
	a.sync()
	lo, hi := a.sel()
	return string(a.runes[lo:hi])
}

func (a *TextArea) barRects(x *Ctx) (track, thumb Rect, ok bool) {
	max := a.maxOffset(x)
	if max <= 0 || a.NoBar {
		return Rect{}, Rect{}, false
	}
	r := a.Bounds
	track = Rect{r.Right() - 10, r.Y + 4, 6, r.H - 8}
	h := math.Max(20, track.H*track.H/(track.H+max))
	thumb = Rect{track.X, track.Y + (track.H-h)*a.offset/max, 6, h}
	return track, thumb, true
}

func (a *TextArea) Paint(x *Ctx, c Canvas) {
	a.layoutRows(x)
	t := x.Theme
	r := a.Bounds
	focused := x.Focused(a)
	border := t.Border
	f := a.font(x)
	lh := a.lineH(x)
	in := a.inner()
	switch {
	case a.Flat:
		c.FillRect(r, t.Panel2)
		if focused {
			c.StrokeRoundRect(r.Inset(Insets{1, 1, 1, 1}), 0, 2, t.Accent)
		}
	default:
		if focused {
			border = t.Accent
			c.FillRoundRect(Rect{r.X - 2, r.Y - 2, r.W + 4, r.H + 4}, a.radius()+2, Mix(t.Accent, 0.13, Transparent))
		}
		c.FillRoundRect(r, a.radius(), t.Input)
		c.StrokeRoundRect(r, a.radius(), 1, border)
	}
	if a.Gutter {
		g := Rect{r.X, r.Y, gutterW, r.H}
		c.FillRect(g, t.Panel)
		c.FillRect(Rect{g.Right() - 1, r.Y, 1, r.H}, t.Line)
		c.PushClip(g)
		first := int(a.offset / lh)
		n := 0
		for row := 0; row < first && row < len(a.rows); row++ {
			if row == 0 || a.rows[row-1].end < len(a.runes) && a.runes[a.rows[row-1].end] == '\n' {
				n++
			}
		}
		for row := first; row < len(a.rows); row++ {
			y := in.Y + float64(row)*lh - a.offset
			if y > r.Bottom() {
				break
			}
			if row == 0 || a.rows[row-1].end < len(a.runes) && a.runes[a.rows[row-1].end] == '\n' {
				n++
				num := strconv.Itoa(n)
				c.Text(f, t.Faint, g.Right()-10-x.Measure(f, num).W, y, num)
			}
		}
		c.PopClip()
	}
	c.PushClip(Rect{in.X - 2, r.Y + 1, in.W + 4, r.H - 2})
	ox := in.X - a.hoff
	if len(a.runes) == 0 && a.Placeholder != "" {
		c.Text(f, t.Faint, in.X, in.Y, a.Placeholder)
	}
	lo, hi := a.sel()
	first := int(a.offset / lh)
	col := t.Text
	if a.Disabled {
		col = col.WithAlpha(0.45)
	}
	for row := first; row < len(a.rows); row++ {
		y := in.Y + float64(row)*lh - a.offset
		if y > r.Bottom() {
			break
		}
		rw := a.rows[row]
		if focused && hi > lo && lo <= rw.end && hi >= rw.start {
			s, e := max(lo, rw.start), min(hi, rw.end)
			x0, x1 := a.xOf(x, row, s), a.xOf(x, row, e)
			if hi > rw.end && rw.end < len(a.runes) && a.runes[rw.end] == '\n' {
				x1 += 5 // the selected line break
			}
			if x1 > x0 {
				c.FillRect(Rect{ox + x0, y, x1 - x0, lh}, Mix(t.Accent, 0.35, Transparent))
			}
		}
		line := strings.ReplaceAll(string(a.runes[rw.start:rw.end]), "\t", "    ")
		if line != "" {
			c.Text(f, col, ox, y, line)
		}
	}
	if focused && !a.blink && !a.ReadOnly && len(a.rows) > 0 {
		row := a.rowOf(a.caret)
		cx := ox + a.xOf(x, row, a.caret)
		c.FillRect(Rect{math.Round(cx), in.Y + float64(row)*lh - a.offset, 1, lh}, t.Text)
	}
	c.PopClip()
	if _, th, ok := a.barRects(x); ok {
		c.FillRoundRect(th, 3, t.Border)
	}
	if _, th, ok := a.hbarRects(); ok {
		c.FillRoundRect(th, 3, t.Border)
	}
}

func (a *TextArea) hbarRects() (track, thumb Rect, ok bool) {
	max := a.maxHOffset()
	if max <= 0 {
		return Rect{}, Rect{}, false
	}
	in := a.inner()
	track = Rect{in.X, a.Bounds.Bottom() - 9, in.W, 6}
	w := math.Max(20, track.W*track.W/(track.W+max))
	thumb = Rect{track.X + (track.W-w)*a.hoff/max, track.Y, w, 6}
	return track, thumb, true
}

func (a *TextArea) restartBlink(x *Ctx) {
	a.blink = false
	if a.cancel != nil {
		a.cancel()
	}
	if x.Host == nil {
		return
	}
	var tick func()
	tick = func() {
		if !x.Focused(a) {
			a.blink = false
			return
		}
		a.blink = !a.blink
		x.Invalidate()
		a.cancel = x.Host.After(530*time.Millisecond, tick)
	}
	a.cancel = x.Host.After(530*time.Millisecond, tick)
}

func (a *TextArea) push() {
	a.undo = append(a.undo, fieldState{string(a.runes), a.caret, a.anchor})
	if len(a.undo) > 100 {
		a.undo = a.undo[1:]
	}
	a.redo = nil
}

func (a *TextArea) changed(x *Ctx) {
	a.Value = string(a.runes)
	a.layoutRows(x)
	a.scrollToCaret(x)
	if a.OnChange != nil {
		a.OnChange(a.Value)
	}
}

func (a *TextArea) insert(x *Ctx, s string) {
	if a.ReadOnly {
		return
	}
	a.push()
	lo, hi := a.sel()
	ins := []rune(normalizeBreaks(s))
	out := make([]rune, 0, len(a.runes)-(hi-lo)+len(ins))
	out = append(out, a.runes[:lo]...)
	out = append(out, ins...)
	out = append(out, a.runes[hi:]...)
	a.runes = out
	a.caret = lo + len(ins)
	a.anchor = a.caret
	a.changed(x)
}

func (a *TextArea) wordLeft(i int) int {
	for i > 0 && !isWord(a.runes[i-1]) {
		i--
	}
	for i > 0 && isWord(a.runes[i-1]) {
		i--
	}
	return i
}

func (a *TextArea) wordRight(i int) int {
	n := len(a.runes)
	for i < n && !isWord(a.runes[i]) {
		i++
	}
	for i < n && isWord(a.runes[i]) {
		i++
	}
	return i
}

func (a *TextArea) lineBounds(i int) (int, int) {
	s, e := i, i
	for s > 0 && a.runes[s-1] != '\n' {
		s--
	}
	for e < len(a.runes) && a.runes[e] != '\n' {
		e++
	}
	return s, e
}

func (a *TextArea) Event(x *Ctx, e *Event) bool {
	a.sync()
	a.layoutRows(x)
	switch e.Kind {
	case FocusIn:
		a.restartBlink(x)
		return true
	case FocusOut:
		if a.cancel != nil {
			a.cancel()
			a.cancel = nil
		}
		return true
	case MouseWheel:
		if a.NoWrap && e.Shift() {
			a.hoff = clamp(a.hoff-e.Wheel*3*a.lineH(x)*2, 0, a.maxHOffset())
		} else {
			a.offset = clamp(a.offset-e.Wheel*3*a.lineH(x), 0, a.maxOffset(x))
		}
		if a.OnScroll != nil {
			a.OnScroll()
		}
		return true
	case MouseDown:
		if e.Button != ButtonLeft {
			return true
		}
		if track, th, ok := a.barRects(x); ok && (Rect{track.X - 3, track.Y, track.W + 6, track.H}).Contains(e.Pos) {
			if th.Contains(e.Pos) {
				g := e.Pos.Y - th.Y
				a.thumb = &g
			} else {
				page := a.inner().H
				if e.Pos.Y < th.Y {
					page = -page
				}
				a.offset = clamp(a.offset+page, 0, a.maxOffset(x))
			}
			return true
		}
		i := a.indexAt(x, e.Pos)
		switch {
		case e.Clicks >= 3:
			a.anchor, a.caret = a.lineBounds(i)
		case e.Clicks == 2:
			a.anchor, a.caret = a.wordLeft(i), a.wordRight(i)
		case e.Shift():
			a.caret = i
		default:
			a.caret, a.anchor = i, i
		}
		a.drag = e.Clicks < 2
		a.keepGoal = false
		a.restartBlink(x)
		return true
	case MouseMove:
		if a.thumb != nil && x.Pressed(a) {
			track, th, ok := a.barRects(x)
			if ok && track.H > th.H {
				a.offset = clamp((e.Pos.Y-*a.thumb-track.Y)/(track.H-th.H)*a.maxOffset(x), 0, a.maxOffset(x))
			}
			return true
		}
		if a.drag && x.Pressed(a) {
			a.caret = a.indexAt(x, e.Pos)
			a.scrollToCaret(x)
		}
		return true
	case MouseUp:
		a.drag, a.thumb = false, nil
		return true
	case Char:
		if e.Rune >= 0x20 && e.Rune != 0x7f && !e.Ctrl() {
			a.insert(x, string(e.Rune))
			a.keepGoal = false
			a.restartBlink(x)
			return true
		}
		return false
	case KeyDown:
		if a.KeyHook != nil && a.KeyHook(x, e) {
			return true
		}
		keep := a.keepGoal
		a.keepGoal = false
		handled := a.key(x, e, keep)
		if handled {
			a.restartBlink(x)
		}
		return handled
	}
	return false
}

func (a *TextArea) key(x *Ctx, e *Event, keepGoal bool) bool {
	move := func(i int) {
		a.caret = clampInt(i, 0, len(a.runes))
		if !e.Shift() {
			a.anchor = a.caret
		}
		a.scrollToCaret(x)
	}
	vertical := func(rows int) {
		row := a.rowOf(a.caret)
		if !keepGoal {
			a.goalX = a.xOf(x, row, a.caret)
		}
		to := row + rows
		switch {
		case to < 0:
			move(0)
		case to >= len(a.rows):
			move(len(a.runes))
		default:
			move(a.indexAtX(x, to, a.goalX))
		}
		a.keepGoal = true
	}
	lo, hi := a.sel()
	page := int(a.inner().H / a.lineH(x))
	if page < 1 {
		page = 1
	}
	switch e.Key {
	case KeyArrowLeft:
		if !e.Shift() && hi > lo {
			move(lo)
		} else if e.Ctrl() {
			move(a.wordLeft(a.caret))
		} else {
			move(a.caret - 1)
		}
	case KeyArrowRight:
		if !e.Shift() && hi > lo {
			move(hi)
		} else if e.Ctrl() {
			move(a.wordRight(a.caret))
		} else {
			move(a.caret + 1)
		}
	case KeyArrowUp:
		vertical(-1)
	case KeyArrowDown:
		vertical(1)
	case KeyPageUp:
		vertical(-page)
	case KeyPageDown:
		vertical(page)
	case KeyHome:
		if e.Ctrl() {
			move(0)
		} else {
			move(a.rows[a.rowOf(a.caret)].start)
		}
	case KeyEnd:
		if e.Ctrl() {
			move(len(a.runes))
		} else {
			move(a.rows[a.rowOf(a.caret)].end)
		}
	case KeyEnter:
		if e.Ctrl() {
			if a.OnSubmit != nil {
				a.OnSubmit()
				return true
			}
			return false
		}
		if a.ReadOnly {
			return false
		}
		a.insert(x, "\n")
	case KeyBack:
		if hi == lo {
			if a.caret == 0 {
				return true
			}
			if e.Ctrl() {
				a.anchor = a.wordLeft(a.caret)
			} else {
				a.anchor = a.caret - 1
			}
		}
		a.insert(x, "")
	case KeyDelete:
		if hi == lo {
			if a.caret == len(a.runes) {
				return true
			}
			if e.Ctrl() {
				a.anchor = a.wordRight(a.caret)
			} else {
				a.anchor = a.caret + 1
			}
		}
		a.insert(x, "")
	case KeyA:
		if !e.Ctrl() {
			return false
		}
		a.anchor, a.caret = 0, len(a.runes)
	case KeyC, KeyX:
		if !e.Ctrl() {
			return false
		}
		if hi > lo && x.Host != nil {
			x.Host.SetClipboardText(a.Selected())
			if e.Key == KeyX {
				a.insert(x, "")
			}
		}
	case KeyV:
		if !e.Ctrl() {
			return false
		}
		if x.Host != nil {
			if s, ok := x.Host.ClipboardText(); ok {
				a.insert(x, s)
			}
		}
	case KeyZ, KeyY:
		if !e.Ctrl() || a.ReadOnly {
			return false
		}
		from, to := &a.undo, &a.redo
		if e.Key == KeyY || e.Shift() {
			from, to = &a.redo, &a.undo
		}
		if len(*from) == 0 {
			return true
		}
		st := (*from)[len(*from)-1]
		*from = (*from)[:len(*from)-1]
		*to = append(*to, fieldState{string(a.runes), a.caret, a.anchor})
		a.runes, a.caret, a.anchor = []rune(st.text), st.caret, st.anchor
		a.changed(x)
	default:
		return false
	}
	return true
}
