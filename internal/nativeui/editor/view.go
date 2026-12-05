package editor

import (
	"math"
	"networktoolkit/internal/nativeui/syntax"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// View is the text area of one document (the page's .nt-editor-surface with
// its .nt-editor-gutter): line numbers, text, selection and caret, scrolled
// over the document's page. Sizes follow file-editor.css: the gutter is 55 px
// with 10 px above and 9 px right of the numbers and a 1 px border; the text
// has 10 px above, 12 px left and 20 px below; lines are 1.55 of the font.
type View struct {
	ui.Node
	Doc *Document
	// FontSize is the editor's font size (editorFontSize, 13 by default).
	FontSize float64
	// TabSize is tab-size (the Indent setting; 4 by default).
	TabSize int
	// Indent is what Tab inserts ("    ", "  " or "\t").
	Indent string
	// Message shows a note in the status bar (an edit refused, a copy failed).
	Message func(text string, bad bool)
	// Changed runs after the caret, selection or text changed.
	Changed func()
	// ContextMenu opens the right-click menu at a point.
	ContextMenu func(x *ui.Ctx, at ui.Point)
	// Marks are the Find window's marks of [from, to) of a document.
	Marks func(d *Document, from, to int64) [][2]int64
	// Current is the match Find Next selected, while it is the selection.
	Current func(d *Document) *spot
	// Bookmarked reports a bookmarked line (a dot in the gutter).
	Bookmarked func(d *Document, line int64) bool
	// Zoom changes the font size by step (Ctrl+wheel).
	Zoom func(step int)
	// Syntax returns the colours of lines first..last (nil: none).
	Syntax func(x *ui.Ctx, d *Document, first, last int64) func(n int64) []syntax.Span
	// Colors is the editor palette.
	Colors func(t ui.Theme) codeColors
	// Pressed runs on a press in the text (split view: that pane becomes active).
	Pressed func()
	// Decorate returns a comparison's marking of line n (nil: none).
	Decorate func(d *Document, n int64) *lineDeco

	blink       bool
	blinkCancel func()
	goalX       float64
	drag        int // 0 none, 1 chars, 2 words, 3 lines, 4 vertical bar, 5 horizontal bar
	dragFrom    Pos
	dragTo      Pos
	grab        float64
	widths      map[rune]float64
	widthsFor   float64
	maxWidth    float64
	caretOff    int64
	anchorOff   int64
	// Wrap is word wrap (rows in wrap.go).
	Wrap bool
	// Align lays lines out on a comparison's display rows (align.go);
	// Peer is the other pane, whose wrapped rows the rows match.
	Align   *alignment
	Peer    *View
	wraps   map[int64]*wrapEntry
	wrapFor wrapKey
}

const (
	gutterW     = 55.0
	gutterPadR  = 9.0
	padTop      = 10.0
	padLeft     = 12.0
	padBottom   = 20.0
	padRight    = 12.0
	barW        = 12.0
	wheelPixels = 100.0 / 3 // Chromium scrolls 100 px per notch; a notch is 3 lines
)

// NewView makes the text area.
func NewView() *View {
	v := &View{FontSize: 13, TabSize: 4, Indent: "    ", caretOff: -1, anchorOff: -1}
	v.Focusable, v.Cursor, v.Label, v.ID = true, ui.CursorText, "Editable file contents", "editor-text"
	v.Grow = 1
	v.Shrink = true
	return v
}

func (v *View) font(x *ui.Ctx) ui.Font { return x.Theme.MonoFont(v.FontSize, ui.WeightNormal) }

// lineH is line-height:1.55 at the font size.
func (v *View) lineH() float64 { return math.Round(v.FontSize*1.55*100) / 100 }

func (v *View) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 200, H: 120} }
func (v *View) Layout(x *ui.Ctx, r ui.Rect)      { v.Bounds = r; v.clampScroll() }

// gutter is the line-number column, wider for documents past 99,999 lines.
func (v *View) gutter(x *ui.Ctx) float64 {
	w := gutterW
	if v.Doc != nil {
		digits := len(strconv.FormatInt(v.Doc.Lines(), 10))
		need := float64(digits)*v.runeW(x, '0') + gutterPadR + 6
		if need > w {
			w = math.Ceil(need)
		}
	}
	return w
}

func (v *View) textRect(x *ui.Ctx) ui.Rect {
	g := v.gutter(x)
	r := v.Bounds
	return ui.Rect{X: r.X + g, Y: r.Y, W: math.Max(0, r.W-g-barW), H: math.Max(0, r.H-v.hbarH(x))}
}

func (v *View) hbarH(x *ui.Ctx) float64 {
	if v.Wrap {
		return 0
	}
	if v.contentW(x) > v.Bounds.W-v.gutter(x)-barW {
		return barW
	}
	return 0
}

func (v *View) contentH() float64 {
	if v.Doc == nil {
		return 0
	}
	if v.aligned() {
		return padTop + float64(v.Align.rows)*v.lineH() + padBottom
	}
	return padTop + float64(v.Doc.Lines())*v.lineH() + padBottom
}

func (v *View) contentW(x *ui.Ctx) float64 { return padLeft + v.maxWidth + padRight }

func (v *View) clampScroll() {
	if v.Doc == nil {
		return
	}
	d := v.Doc
	maxY := math.Max(0, v.contentH()-(v.Bounds.H-barW))
	d.ScrollY = math.Max(0, math.Min(d.ScrollY, maxY))
	d.ScrollX = math.Max(0, d.ScrollX)
}

// runeW is the advance of one character (cached per font size).
func (v *View) runeW(x *ui.Ctx, r rune) float64 {
	if v.widths == nil || v.widthsFor != v.FontSize {
		v.widths, v.widthsFor = map[rune]float64{}, v.FontSize
	}
	if w, ok := v.widths[r]; ok {
		return w
	}
	w := x.Measure(v.font(x), string(r)).W
	v.widths[r] = w
	return w
}

// xOf is the x offset (from the text's left edge) of column col of s.
func (v *View) xOf(x *ui.Ctx, s string, col int64) float64 {
	end := byteAt(s, col)
	px, n := 0.0, 0
	sp := v.runeW(x, ' ')
	for _, r := range s[:end] {
		if r == '\t' {
			step := v.TabSize - n%v.TabSize
			px += float64(step) * sp
			n += step
			continue
		}
		px += v.runeW(x, r)
		n++
	}
	return px
}

// colOf is the column nearest to x offset px in s.
func (v *View) colOf(x *ui.Ctx, s string, px float64) int64 {
	at, n := 0.0, 0
	sp := v.runeW(x, ' ')
	col := int64(0)
	for _, r := range s {
		w := v.runeW(x, r)
		step := 1
		if r == '\t' {
			step = v.TabSize - n%v.TabSize
			w = float64(step) * sp
		}
		if px < at+w/2 {
			return col
		}
		at += w
		n += step
		col++
		if r >= 0x10000 {
			col++
		}
	}
	return col
}

func (v *View) lineWidth(x *ui.Ctx, s string) float64 { return v.xOf(x, s, u16len(s)) }

// lineAtY is the line under window y (may be past the end).
func (v *View) lineAtY(x *ui.Ctx, y float64) int64 {
	if v.Wrap {
		r, ok := v.rowAtY(x, y)
		if !ok {
			return v.Doc.wrapLine
		}
		return r.line
	}
	t := v.textRect(x)
	n := int64(math.Floor((y - t.Y + v.Doc.ScrollY - padTop) / v.lineH()))
	if v.aligned() {
		line, _, ok := v.Align.lineAt(max(0, min(n, v.Align.rows-1)))
		if !ok {
			return v.Doc.Caret.Line
		}
		n = line
	}
	if n < 0 {
		return 0
	}
	if n > v.Doc.Lines()-1 {
		return v.Doc.Lines() - 1
	}
	return n
}

// posAt is the position under a window point, when its line is in the page.
func (v *View) posAt(x *ui.Ctx, p ui.Point) (Pos, bool) {
	if v.Wrap {
		r, ok := v.rowAtY(x, p.Y)
		if !ok {
			return Pos{}, false
		}
		t := v.textRect(x)
		c := v.colIn(x, r.s, r.start, r.end, r.start.px+p.X-t.X-padLeft)
		if !r.last && c >= r.end && r.end > r.start.col {
			c = r.end - 1
		}
		return Pos{r.line, c}, true
	}
	n := v.lineAtY(x, p.Y)
	s, ok := v.Doc.Line(n)
	if !ok {
		return Pos{}, false
	}
	t := v.textRect(x)
	return Pos{n, v.colOf(x, s, p.X-t.X-padLeft+v.Doc.ScrollX)}, true
}

// Selection returns the selection in order.
func (v *View) Selection() (Pos, Pos) {
	a, b := v.Doc.Anchor, v.Doc.Caret
	if b.Less(a) {
		return b, a
	}
	return a, b
}

// HasSelection reports a non-empty selection.
func (v *View) HasSelection() bool { return v.Doc != nil && v.Doc.Anchor != v.Doc.Caret }

func (v *View) changed(x *ui.Ctx) {
	v.restartBlink(x)
	if v.Changed != nil {
		v.Changed()
	}
	x.Invalidate()
}

// setCaret moves the caret; extend keeps the anchor (Shift).
func (v *View) setCaret(x *ui.Ctx, p Pos, extend bool) {
	d := v.Doc
	d.Caret = p
	v.caretOff = v.offsetOr(p)
	if !extend {
		d.Anchor = p
		v.anchorOff = v.caretOff
	}
	v.reveal(x)
	v.changed(x)
}

func (v *View) offsetOr(p Pos) int64 {
	if o, ok := v.Doc.offset(p); ok {
		return o
	}
	return -1
}

// reveal scrolls so the caret is in view.
func (v *View) reveal(x *ui.Ctx) {
	d := v.Doc
	if v.Wrap {
		d.ScrollX = 0
		v.revealWrapped(x)
		return
	}
	t := v.textRect(x)
	lh := v.lineH()
	top := padTop + float64(d.Caret.Line)*lh
	if v.aligned() {
		r, ok := v.Align.rowOf(d.Caret.Line)
		if !ok {
			a, caret := v.Align, d.Caret
			a.rowFor(caret.Line, v.linesInView(), func(int64) {
				if v.Align == a && v.Doc == d && d.Caret == caret {
					v.reveal(x)
				}
			})
			return
		}
		top = padTop + float64(r)*lh
	}
	if top < d.ScrollY {
		d.ScrollY = top - padTop
	} else if top+lh > d.ScrollY+t.H-padBottom/2 {
		d.ScrollY = top + lh - t.H + padBottom
	}
	if s, ok := d.Line(d.Caret.Line); ok {
		cx := padLeft + v.xOf(x, s, d.Caret.Col)
		if w := v.lineWidth(x, s); w > v.maxWidth {
			v.maxWidth = w
		}
		if cx < d.ScrollX+padLeft {
			d.ScrollX = math.Max(0, cx-padLeft-t.W/4)
		} else if cx > d.ScrollX+t.W-padRight {
			d.ScrollX = cx - t.W + padRight + t.W/4
		}
	}
	v.clampScroll()
}

// revealRange scrolls so a range (a match) is in view, its start first.
func (v *View) revealRange(x *ui.Ctx, a, b Pos) {
	d := v.Doc
	caret := d.Caret
	d.Caret = b
	v.reveal(x)
	d.Caret = a
	v.reveal(x)
	d.Caret = caret
}

// pageText is the text of [from, to) when the page holds it.
func (v *View) pageText(from, to int64) (string, bool) {
	d := v.Doc
	a, ok1 := d.posAt(from)
	b, ok2 := d.posAt(to)
	if d == nil || !ok1 || !ok2 {
		return "", false
	}
	var sb strings.Builder
	for n := a.Line; n <= b.Line; n++ {
		s, _ := d.Line(n)
		lo, hi := 0, len(s)
		if n == a.Line {
			lo = byteAt(s, a.Col)
		}
		if n == b.Line {
			hi = byteAt(s, b.Col)
		}
		if n > a.Line {
			sb.WriteByte('\n')
		}
		sb.WriteString(s[lo:hi])
	}
	return sb.String(), true
}

// selectionRect is where the selection's first line shows.
func (v *View) selectionRect(x *ui.Ctx) (ui.Rect, bool) {
	d := v.Doc
	if d == nil {
		return ui.Rect{}, false
	}
	a, b := v.Selection()
	s, ok := d.Line(a.Line)
	if !ok {
		return ui.Rect{}, false
	}
	tr := v.textRect(x)
	lh := v.lineH()
	if v.Wrap {
		for _, r := range v.rows(x) {
			if r.line == a.Line && (a.Col < r.end || r.last) && a.Col >= r.start.col {
				x0 := v.xIn(x, s, r.start, a.Col)
				x1 := v.xIn(x, s, r.start, r.end)
				if b.Line == a.Line && b.Col <= r.end {
					x1 = v.xIn(x, s, r.start, b.Col)
				}
				return ui.Rect{X: tr.X + padLeft + x0 - r.start.px, Y: r.y, W: math.Max(2, x1-x0), H: lh}, true
			}
		}
		return ui.Rect{}, false
	}
	left := tr.X + padLeft - d.ScrollX
	x0 := v.xOf(x, s, a.Col)
	x1 := v.lineWidth(x, s)
	if b.Line == a.Line {
		x1 = v.xOf(x, s, b.Col)
	}
	row := a.Line
	if v.aligned() {
		r, ok := v.Align.rowOf(a.Line)
		if !ok {
			return ui.Rect{}, false
		}
		row = r
	}
	return ui.Rect{X: left + x0, Y: tr.Y + padTop + float64(row)*lh - d.ScrollY, W: math.Max(2, x1-x0), H: lh}, true
}

func (v *View) restartBlink(x *ui.Ctx) {
	if v.blinkCancel != nil {
		v.blinkCancel()
		v.blinkCancel = nil
	}
	v.blink = true
	if x.Host == nil || !x.Focused(v) {
		return
	}
	var tick func()
	tick = func() {
		v.blink = !v.blink
		x.Invalidate()
		v.blinkCancel = x.Host.After(530*time.Millisecond, tick)
	}
	v.blinkCancel = x.Host.After(530*time.Millisecond, tick)
}

// Paint draws the gutter, text, selection, caret and scroll bars.
func (v *View) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := v.Bounds
	pal := codeColors{bg: t.Input, fg: t.Text}
	if v.Colors != nil {
		pal = v.Colors(t)
	}
	c.FillRect(r, pal.bg)
	d := v.Doc
	if d == nil {
		return
	}
	g := v.gutter(x)
	c.FillRect(ui.Rect{X: r.X + g - 1, Y: r.Y, W: 1, H: r.H}, t.Border)
	tr := v.textRect(x)
	lh := v.lineH()
	f := v.font(x)
	visible := int64(math.Ceil(tr.H/lh)) + 1
	first := int64(math.Floor((d.ScrollY - padTop) / lh))
	if v.Wrap {
		first = d.wrapLine
	}
	aligned := v.aligned()
	if aligned {
		first, _, _ = v.alignedTop()
	}
	if first < 0 {
		first = 0
	}
	d.Ensure(first, visible)
	last := min(d.Lines()-1, first+visible)
	rows := v.rows(x)
	if (v.Wrap || aligned) && len(rows) > 0 {
		last = rows[len(rows)-1].line
	}
	selA, selB := v.Selection()
	focused := x.Focused(v)
	// Gutter numbers: one per line, on its first row.
	number := func(n int64, y float64) {
		label := strconv.FormatInt(n+1, 10)
		w := c.MeasureText(f, label).W
		col := t.Faint
		if v.Bookmarked != nil && v.Bookmarked(d, n) {
			col = t.Text
			c.FillRoundRect(ui.Rect{X: r.X + 4, Y: y + lh/2 - 4, W: 8, H: 8}, 4, bookmarkColor(t))
		}
		c.Text(f, col, r.X+g-1-gutterPadR-w, y+(lh-ui.LineHeight(f))/2, label)
	}
	if v.Decorate != nil {
		v.paintDecorations(x, c, d, rows, g, tr)
	}
	if aligned {
		// Gap rows: the other side has more lines here.
		_, gaps := v.alignedLayout(x)
		gapCol := t.Muted.WithAlpha(0.17)
		for _, y := range gaps {
			c.FillRect(ui.Rect{X: r.X, Y: y, W: g - 1, H: lh}, gapCol)
			c.FillRect(ui.Rect{X: tr.X, Y: y, W: tr.W, H: lh}, gapCol)
		}
	}
	c.PushClip(ui.Rect{X: r.X, Y: r.Y, W: g - 1, H: tr.H})
	if v.Wrap || aligned {
		for _, row := range rows {
			if row.first {
				number(row.line, row.y)
			}
		}
	} else {
		for n := first; n <= last; n++ {
			number(n, tr.Y+padTop+float64(n)*lh-d.ScrollY)
		}
	}
	c.PopClip()
	c.PushClip(tr)
	sp := v.runeW(x, ' ')
	marks := v.visibleMarks(d, first, last)
	var colours func(int64) []syntax.Span
	if v.Syntax != nil {
		colours = v.Syntax(x, d, first, last)
	}
	current := (*spot)(nil)
	if v.Current != nil {
		current = v.Current(d)
	}
	for _, row := range rows {
		n, s, y := row.line, row.s, row.y
		left := tr.X + padLeft - d.ScrollX - row.start.px
		xl := func(col int64) float64 { return v.xIn(x, s, row.start, col) }
		if !v.Wrap {
			if w := v.lineWidth(x, s); w > v.maxWidth {
				v.maxWidth = w
			}
		}
		// Marks (Mark All), behind the selection.
		if len(marks) > 0 {
			v.paintMarks(x, c, d, row, left, marks, markColor(t))
		}
		// Selection.
		if v.HasSelection() && !n2less(n, selA.Line) && !n2less(selB.Line, n) &&
			!(n == selB.Line && selB.Col < row.start.col) && !(n == selA.Line && (selA.Col > row.end || selA.Col == row.end && !row.last)) {
			x0, x1 := row.start.px, xl(row.end)
			if n == selA.Line && selA.Col > row.start.col {
				x0 = xl(selA.Col)
			}
			if n == selB.Line && selB.Col <= row.end {
				x1 = xl(selB.Col)
			} else if row.last {
				x1 += sp // the line break
			}
			if x1 > x0 || n != selB.Line {
				c.FillRect(ui.Rect{X: left + x0, Y: y, W: math.Max(0, x1-x0), H: lh}, t.AccentBg)
			}
			// The match Find Next selected: the selection colour with an
			// accent outline (.nt-editor-marks mark.is-current).
			if current != nil && selA.Line == selB.Line {
				c.StrokeRoundRect(ui.Rect{X: left + x0 - 1, Y: y - 1, W: math.Max(0, x1-x0) + 2, H: lh + 2}, 3, 1, t.Accent)
			}
		}
		// Text: from the first visible character, in its syntax colours.
		ty := y + (lh-ui.LineHeight(f))/2
		var spans []syntax.Span
		if colours != nil {
			spans = colours(n)
		}
		if len(spans) > 0 || v.Wrap {
			v.paintColoured(x, c, f, s, spans, pal, left, ty, tr, row.start, row.end)
		} else if shown, skip := v.visiblePart(x, s, d.ScrollX); shown != "" {
			c.Text(f, pal.fg, left+skip, ty, shown)
		}
		if focused && v.blink && n == d.Caret.Line && d.Caret.Col >= row.start.col && (d.Caret.Col < row.end || row.last) {
			cx := left + xl(d.Caret.Col)
			c.FillRect(ui.Rect{X: math.Round(cx), Y: y + 1, W: 1, H: lh - 2}, pal.fg)
		}
	}
	c.PopClip()
	v.paintBars(x, c, tr)
}

func n2less(a, b int64) bool { return a < b }

// paintColoured draws s in runs of one colour, tabs expanded, skipping runs
// outside the text area.
func (v *View) paintColoured(x *ui.Ctx, c ui.Canvas, f ui.Font, s string, spans []syntax.Span, pal codeColors, left, y float64, tr ui.Rect, rs rowStart, end int64) {
	sp := v.runeW(x, ' ')
	px, col, unit, si := rs.px, rs.n, int(rs.col), 0
	var run []rune
	runX := 0.0
	var runCol ui.Color
	flush := func() {
		if len(run) > 0 && left+runX < tr.Right() && left+px > tr.X {
			c.Text(f, runCol, left+runX, y, string(run))
		}
		run = run[:0]
	}
	colourAt := func(u int) ui.Color {
		for si < len(spans) && spans[si].To <= u {
			si++
		}
		if si < len(spans) && spans[si].From <= u {
			return pal.kind(spans[si].Kind)
		}
		return pal.fg
	}
	for _, r := range s[rs.b:] {
		if left+px > tr.Right() || int64(unit) >= end {
			break
		}
		cl := colourAt(unit)
		if r == '\t' {
			flush()
			step := v.TabSize - col%v.TabSize
			px += float64(step) * sp
			col += step
			runX = px
			unit++
			continue
		}
		if len(run) == 0 || cl != runCol {
			flush()
			runX, runCol = px, cl
		}
		run = append(run, r)
		px += v.runeW(x, r)
		col++
		if r >= 0x10000 {
			unit += 2
		} else {
			unit++
		}
	}
	flush()
}

// visiblePart returns the text of s from the first character that can show
// at horizontal scroll sx (tabs expanded) and its x offset, so a long line
// is never drawn whole.
func (v *View) visiblePart(x *ui.Ctx, s string, sx float64) (string, float64) {
	if sx <= 0 || len(s) < 256 {
		return expandTabs(s, v.TabSize), 0
	}
	at, n := 0.0, 0
	sp := v.runeW(x, ' ')
	for i, r := range s {
		w := v.runeW(x, r)
		step := 1
		if r == '\t' {
			step = v.TabSize - n%v.TabSize
			w = float64(step) * sp
		}
		if at+w >= sx {
			rest := s[i:]
			// Keep tab stops: pad the expansion as if it started at column n.
			ex := expandTabs(strings.Repeat(" ", n%max(1, v.TabSize))+rest, v.TabSize)[n%max(1, v.TabSize):]
			if len(ex) > 4096 {
				ex = ex[:4096]
			}
			return ex, at
		}
		at += w
		n += step
	}
	return "", at
}

func (v *View) vbar(x *ui.Ctx) (track, thumb ui.Rect) {
	r := v.Bounds
	track = ui.Rect{X: r.Right() - barW, Y: r.Y, W: barW, H: r.H - v.hbarH(x)}
	if v.Wrap {
		return track, v.wrapBar(x, track)
	}
	ch := v.contentH()
	if ch <= track.H {
		return track, ui.Rect{}
	}
	h := math.Max(24, track.H*track.H/ch)
	maxY := ch - track.H
	y := track.Y + (track.H-h)*v.Doc.ScrollY/maxY
	return track, ui.Rect{X: track.X + 2, Y: y + 2, W: barW - 4, H: h - 4}
}

func (v *View) hbar(x *ui.Ctx) (track, thumb ui.Rect) {
	r := v.Bounds
	g := v.gutter(x)
	h := v.hbarH(x)
	track = ui.Rect{X: r.X + g, Y: r.Bottom() - h, W: r.W - g - barW, H: h}
	if h == 0 {
		return track, ui.Rect{}
	}
	cw := v.contentW(x)
	w := math.Max(24, track.W*track.W/cw)
	maxX := cw - track.W
	px := track.X + (track.W-w)*math.Min(1, v.Doc.ScrollX/maxX)
	return track, ui.Rect{X: px + 2, Y: track.Y + 2, W: w - 4, H: h - 4}
}

func (v *View) paintBars(x *ui.Ctx, c ui.Canvas, tr ui.Rect) {
	t := x.Theme
	if track, thumb := v.vbar(x); !thumb.Empty() {
		c.FillRect(track, t.Input)
		col := t.Muted
		if v.drag == 4 {
			col = t.Text
		}
		c.FillRoundRect(thumb, 4, col)
	}
	if track, thumb := v.hbar(x); !thumb.Empty() {
		c.FillRect(track, t.Input)
		col := t.Muted
		if v.drag == 5 {
			col = t.Text
		}
		c.FillRoundRect(thumb, 4, col)
	}
}

// Event handles typing, navigation, the mouse and the wheel.
func (v *View) Event(x *ui.Ctx, e *ui.Event) bool {
	if v.Doc == nil {
		return false
	}
	switch e.Kind {
	case ui.FocusIn:
		v.restartBlink(x)
		return true
	case ui.FocusOut:
		if v.blinkCancel != nil {
			v.blinkCancel()
			v.blinkCancel = nil
		}
		x.Invalidate()
		return true
	case ui.MouseWheel:
		d := v.Doc
		// Ctrl+wheel zooms the text (zoomEditorText): one size per notch.
		if e.Ctrl() {
			if v.Zoom != nil && e.Wheel != 0 {
				step := 1
				if e.Wheel < 0 {
					step = -1
				}
				v.Zoom(step)
			}
			return true
		}
		if e.Shift() {
			if v.Wrap {
				return true
			}
			d.ScrollX -= e.Wheel * wheelPixels
			v.clampScroll()
		} else {
			v.scrollBy(x, -e.Wheel*wheelPixels)
		}
		x.Invalidate()
		return true
	case ui.MouseDown:
		return v.mouseDown(x, e)
	case ui.MouseMove:
		return v.mouseMove(x, e)
	case ui.MouseUp:
		if v.drag != 0 {
			v.drag = 0
			x.Invalidate()
			return true
		}
		return false
	case ui.Char:
		if e.Ctrl() && !e.Alt() || e.Rune < 0x20 || e.Rune == 0x7f {
			return false
		}
		v.Insert(x, string(e.Rune))
		return true
	case ui.KeyDown:
		return v.key(x, e)
	}
	return false
}

func (v *View) mouseDown(x *ui.Ctx, e *ui.Event) bool {
	if v.Pressed != nil {
		v.Pressed()
	}
	d := v.Doc
	if track, thumb := v.vbar(x); !thumb.Empty() && track.Contains(e.Pos) {
		if thumb.Contains(e.Pos) {
			v.drag, v.grab = 4, e.Pos.Y-thumb.Y
		} else {
			page := track.H * 0.9
			if e.Pos.Y < thumb.Y {
				page = -page
			}
			v.scrollBy(x, page)
		}
		x.Capture(v)
		return true
	}
	if track, thumb := v.hbar(x); !thumb.Empty() && track.Contains(e.Pos) {
		if thumb.Contains(e.Pos) {
			v.drag, v.grab = 5, e.Pos.X-thumb.X
		}
		x.Capture(v)
		return true
	}
	if e.Button == ui.ButtonRight {
		if v.ContextMenu != nil {
			p, ok := v.posAt(x, e.Pos)
			a, b := v.Selection()
			if ok && (!v.HasSelection() || p.Less(a) || b.Less(p)) {
				v.setCaret(x, p, false)
			}
			v.ContextMenu(x, e.Pos)
		}
		return true
	}
	if e.Button != ui.ButtonLeft {
		return true
	}
	p, ok := v.posAt(x, e.Pos)
	if !ok {
		return true
	}
	s, _ := d.Line(p.Line)
	switch {
	case e.Clicks >= 3:
		v.drag = 3
		v.dragFrom, v.dragTo = Pos{p.Line, 0}, v.lineEnd(p.Line)
		v.selectRange(x, v.dragFrom, v.dragTo)
	case e.Clicks == 2:
		v.drag = 2
		a, b := wordAt(s, p.Col)
		v.dragFrom, v.dragTo = Pos{p.Line, a}, Pos{p.Line, b}
		v.selectRange(x, v.dragFrom, v.dragTo)
	default:
		v.drag = 1
		v.setCaret(x, p, e.Shift())
		v.goalX = v.rowX(x, p)
	}
	x.Capture(v)
	return true
}

// lineEnd is the start of the next line (a triple click selects the break
// too), or the end of the last line.
func (v *View) lineEnd(n int64) Pos {
	if n < v.Doc.Lines()-1 && v.Doc.HasLine(n+1) {
		return Pos{n + 1, 0}
	}
	s, _ := v.Doc.Line(n)
	return Pos{n, u16len(s)}
}

func (v *View) selectRange(x *ui.Ctx, a, b Pos) {
	d := v.Doc
	d.Anchor, d.Caret = a, b
	v.anchorOff, v.caretOff = v.offsetOr(a), v.offsetOr(b)
	v.reveal(x)
	v.changed(x)
}

func (v *View) mouseMove(x *ui.Ctx, e *ui.Event) bool {
	d := v.Doc
	switch v.drag {
	case 4:
		track, thumb := v.vbar(x)
		room := track.H - (thumb.H + 4)
		if room > 0 && v.Wrap {
			v.dragWrapBar(x, (e.Pos.Y-v.grab-track.Y)/room)
		} else if room > 0 {
			d.ScrollY = (e.Pos.Y - v.grab - track.Y) / room * (v.contentH() - track.H)
			v.clampScroll()
		}
		x.Invalidate()
		return true
	case 5:
		track, thumb := v.hbar(x)
		room := track.W - (thumb.W + 4)
		if room > 0 {
			d.ScrollX = (e.Pos.X - v.grab - track.X) / room * (v.contentW(x) - track.W)
			v.clampScroll()
		}
		x.Invalidate()
		return true
	case 1, 2, 3:
		t := v.textRect(x)
		pt := e.Pos
		// Dragging past the edge scrolls.
		if pt.Y < t.Y {
			v.scrollBy(x, -math.Min(t.Y-pt.Y, 3*v.lineH()))
		} else if pt.Y > t.Bottom() {
			v.scrollBy(x, math.Min(pt.Y-t.Bottom(), 3*v.lineH()))
		}
		p, ok := v.posAt(x, pt)
		if !ok {
			return true
		}
		switch v.drag {
		case 1:
			d.Caret = p
			v.caretOff = v.offsetOr(p)
		case 2:
			s, _ := d.Line(p.Line)
			a, b := wordAt(s, p.Col)
			if p.Less(v.dragFrom) {
				d.Anchor, d.Caret = v.dragTo, Pos{p.Line, a}
			} else {
				d.Anchor, d.Caret = v.dragFrom, Pos{p.Line, b}
			}
		case 3:
			if p.Line < v.dragFrom.Line {
				d.Anchor, d.Caret = v.dragTo, Pos{p.Line, 0}
			} else {
				d.Anchor, d.Caret = v.dragFrom, v.lineEnd(p.Line)
			}
		}
		if v.drag != 1 {
			v.anchorOff, v.caretOff = v.offsetOr(d.Anchor), v.offsetOr(d.Caret)
		}
		v.changed(x)
		return true
	}
	return false
}

// SelectAll selects the whole document.
func (v *View) SelectAll(x *ui.Ctx) {
	d := v.Doc
	d.Anchor = Pos{}
	v.anchorOff = 0
	d.Caret = d.End()
	v.caretOff = d.Units()
	v.changed(x)
}

// selectionOffsets returns the selection as offsets (known even when part of
// it is outside the page, as long as it was set while in view).
func (v *View) selectionOffsets() (int64, int64, bool) {
	a, b := v.Doc.Anchor, v.Doc.Caret
	ao, bo := v.offsetOr(a), v.offsetOr(b)
	if ao < 0 {
		ao = v.anchorOff
	}
	if bo < 0 {
		bo = v.caretOff
	}
	if ao < 0 || bo < 0 {
		return 0, 0, false
	}
	if bo < ao {
		ao, bo = bo, ao
	}
	return ao, bo, true
}

// endAfter is where text inserted at p ends.
func endAfter(p Pos, text string) Pos {
	n := strings.Count(text, "\n")
	if n == 0 {
		return Pos{p.Line, p.Col + u16len(text)}
	}
	return Pos{p.Line + int64(n), u16len(text[strings.LastIndexByte(text, '\n')+1:])}
}

// Insert replaces the selection with text (typing, paste, Enter).
func (v *View) Insert(x *ui.Ctx, text string) {
	d := v.Doc
	text = normalizeNewlines(text)
	a, b := v.Selection()
	end, err := d.Replace(a, b, text)
	if err != nil {
		from, to, ok := v.selectionOffsets()
		if !ok || d.Binary {
			v.note(err.Error(), true)
			return
		}
		start := a
		d.ReplaceOffsets(from, to, text, nil)
		end = endAfter(start, text)
		d.Caret, d.Anchor = end, end
		v.caretOff, v.anchorOff = from+u16len(text), from+u16len(text)
		v.reveal(x)
		v.changed(x)
		return
	}
	d.Caret, d.Anchor = end, end
	v.caretOff = v.offsetOr(end)
	v.anchorOff = v.caretOff
	if d.HasLine(end.Line) {
		v.goalX = v.rowX(x, end)
	}
	v.reveal(x)
	v.changed(x)
}

func (v *View) note(text string, bad bool) {
	if v.Message != nil {
		v.Message(text, bad)
	}
}

// SelectedText gives the selection's text to done (read from the engine
// when it reaches outside the page).
func (v *View) SelectedText(done func(string, error)) {
	d := v.Doc
	a, b := v.Selection()
	if a == b {
		done("", nil)
		return
	}
	if d.HasLine(a.Line) && d.HasLine(b.Line) {
		var sb strings.Builder
		for n := a.Line; n <= b.Line; n++ {
			s, _ := d.Line(n)
			from, to := 0, len(s)
			if n == a.Line {
				from = byteAt(s, a.Col)
			}
			if n == b.Line {
				to = byteAt(s, b.Col)
			}
			sb.WriteString(s[from:to])
			if n < b.Line {
				sb.WriteByte('\n')
			}
		}
		done(sb.String(), nil)
		return
	}
	from, to, ok := v.selectionOffsets()
	if !ok {
		done("", nil)
		return
	}
	d.ReadRange(from, to, done)
}

// clipboardText is the text with the document's line endings, as a
// textarea copy in the page gives (Windows applications expect CRLF).
func clipboardText(s string) string {
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// Copy puts the selection on the clipboard; cut also removes it.
func (v *View) Copy(x *ui.Ctx, cut bool) {
	if !v.HasSelection() {
		return
	}
	v.SelectedText(func(s string, err error) {
		if err != nil {
			v.note("Could not copy: "+err.Error(), true)
			return
		}
		if x.Host != nil && !x.Host.SetClipboardText(clipboardText(s)) {
			v.note("The clipboard is busy. Try again.", true)
			return
		}
		if cut && !v.Doc.Binary {
			v.Insert(x, "")
		}
		x.Invalidate()
	})
}

// Paste inserts the clipboard's text.
func (v *View) Paste(x *ui.Ctx) {
	if x.Host == nil {
		return
	}
	if s, ok := x.Host.ClipboardText(); ok && s != "" {
		v.Insert(x, s)
	}
}

// indentLines indents or outdents every line of the selection (Tab and
// Shift+Tab with a selection; Shift+Tab without one outdents the line).
func (v *View) indentLines(x *ui.Ctx, out bool) {
	d := v.Doc
	a, b := v.Selection()
	last := b.Line
	if b.Col == 0 && b.Line > a.Line {
		last--
	}
	if !d.HasLine(a.Line) || !d.HasLine(last) {
		v.note("Scroll to the text first.", true)
		return
	}
	var sb strings.Builder
	changedA, changedB := int64(0), int64(0)
	for n := a.Line; n <= last; n++ {
		s, _ := d.Line(n)
		delta := int64(0)
		if out {
			cut := 0
			switch {
			case strings.HasPrefix(s, "\t"):
				cut = 1
			default:
				for cut < len(s) && cut < max(1, v.TabSize) && s[cut] == ' ' {
					cut++
				}
			}
			s = s[cut:]
			delta = -int64(cut)
		} else {
			s = v.Indent + s
			delta = u16len(v.Indent)
		}
		if n == a.Line {
			changedA = delta
		}
		if n == last {
			changedB = delta
		}
		sb.WriteString(s)
		if n < last {
			sb.WriteByte('\n')
		}
	}
	endLine, _ := d.Line(last)
	if _, err := d.Replace(Pos{a.Line, 0}, Pos{last, u16len(endLine)}, sb.String()); err != nil {
		v.note(err.Error(), true)
		return
	}
	na := Pos{a.Line, max(0, a.Col+changedA)}
	nb := b
	if b.Line == last {
		nb = Pos{b.Line, max(0, b.Col+changedB)}
	}
	if d.Anchor.Less(d.Caret) || d.Anchor == d.Caret {
		d.Anchor, d.Caret = na, nb
	} else {
		d.Anchor, d.Caret = nb, na
	}
	if a == b {
		d.Anchor = d.Caret
	}
	v.anchorOff, v.caretOff = v.offsetOr(d.Anchor), v.offsetOr(d.Caret)
	v.changed(x)
}

// moveTo is the target of a navigation key from the caret.
func (v *View) moveTo(x *ui.Ctx, e *ui.Event) (Pos, bool) {
	d := v.Doc
	p := d.Caret
	s, ok := d.Line(p.Line)
	if !ok {
		return p, false
	}
	a, b := v.Selection()
	rows := int64(math.Max(1, math.Floor(v.textRect(x).H/v.lineH())-1))
	vertical := func(n int64) Pos {
		if v.Wrap {
			return v.stepRows(x, p, n-p.Line)
		}
		n = max(0, min(d.Lines()-1, n))
		t, ok := d.Line(n)
		if !ok {
			return Pos{n, 0}
		}
		return Pos{n, v.colOf(x, t, v.goalX)}
	}
	switch e.Key {
	case ui.KeyArrowLeft:
		if v.HasSelection() && !e.Shift() {
			return a, true
		}
		if e.Ctrl() {
			if p.Col == 0 && p.Line > 0 {
				t, _ := d.Line(p.Line - 1)
				return Pos{p.Line - 1, u16len(t)}, true
			}
			return Pos{p.Line, wordLeft(s, p.Col)}, true
		}
		if p.Col == 0 {
			if p.Line == 0 {
				return p, true
			}
			t, _ := d.Line(p.Line - 1)
			return Pos{p.Line - 1, u16len(t)}, true
		}
		return Pos{p.Line, prevCol(s, p.Col)}, true
	case ui.KeyArrowRight:
		if v.HasSelection() && !e.Shift() {
			return b, true
		}
		if p.Col >= u16len(s) {
			if p.Line >= d.Lines()-1 {
				return p, true
			}
			return Pos{p.Line + 1, 0}, true
		}
		if e.Ctrl() {
			return Pos{p.Line, wordRight(s, p.Col)}, true
		}
		return Pos{p.Line, nextCol(s, p.Col)}, true
	case ui.KeyArrowUp:
		if e.Ctrl() {
			v.scrollBy(x, -v.lineH())
			return p, false
		}
		if p.Line == 0 && !v.Wrap {
			return Pos{0, 0}, true
		}
		return vertical(p.Line - 1), true
	case ui.KeyArrowDown:
		if e.Ctrl() {
			v.scrollBy(x, v.lineH())
			return p, false
		}
		if p.Line >= d.Lines()-1 && !v.Wrap {
			return Pos{p.Line, u16len(s)}, true
		}
		return vertical(p.Line + 1), true
	case ui.KeyPageUp:
		v.scrollBy(x, -float64(rows)*v.lineH())
		return vertical(p.Line - rows), true
	case ui.KeyPageDown:
		v.scrollBy(x, float64(rows)*v.lineH())
		return vertical(p.Line + rows), true
	case ui.KeyHome:
		if e.Ctrl() {
			return Pos{}, true
		}
		if v.Wrap {
			rs, _, _, _ := v.rowOf(x, p.Line, s, p.Col)
			return Pos{p.Line, rs.col}, true
		}
		return Pos{p.Line, 0}, true
	case ui.KeyEnd:
		if e.Ctrl() {
			end := d.End()
			if end.Col < 0 {
				// Read the last page first; the caret follows when it arrives.
				d.Ensure(end.Line, rows)
				if v.Wrap {
					d.wrapLine, d.wrapPx = end.Line, padTop
				}
				d.ScrollY = v.contentH()
				v.clampScroll()
				return p, false
			}
			return end, true
		}
		if v.Wrap {
			_, rend, i, st := v.rowOf(x, p.Line, s, p.Col)
			if i+1 < len(st) && rend > st[i].col {
				return Pos{p.Line, rend - 1}, true
			}
		}
		return Pos{p.Line, u16len(s)}, true
	}
	return p, false
}

func (v *View) key(x *ui.Ctx, e *ui.Event) bool {
	d := v.Doc
	switch e.Key {
	case ui.KeyArrowLeft, ui.KeyArrowRight, ui.KeyArrowUp, ui.KeyArrowDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		p, ok := v.moveTo(x, e)
		if ok {
			if !d.HasLine(p.Line) {
				d.Ensure(p.Line, 1)
				x.Invalidate()
				return true
			}
			vertical := e.Key == ui.KeyArrowUp || e.Key == ui.KeyArrowDown || e.Key == ui.KeyPageUp || e.Key == ui.KeyPageDown
			v.setCaret(x, p, e.Shift())
			if !vertical {
				v.goalX = v.rowX(x, p)
			}
		} else {
			x.Invalidate()
		}
		return true
	case ui.KeyBack:
		if !v.HasSelection() {
			p := d.Caret
			s, ok := d.Line(p.Line)
			if !ok || p == (Pos{}) {
				return true
			}
			var from Pos
			switch {
			case p.Col == 0:
				t, _ := d.Line(p.Line - 1)
				from = Pos{p.Line - 1, u16len(t)}
			case e.Ctrl():
				from = Pos{p.Line, wordLeft(s, p.Col)}
			default:
				from = Pos{p.Line, prevCol(s, p.Col)}
			}
			d.Anchor = from
		}
		v.Insert(x, "")
		return true
	case ui.KeyDelete:
		if e.Shift() && !e.Ctrl() {
			v.Copy(x, true)
			return true
		}
		if !v.HasSelection() {
			p := d.Caret
			s, ok := d.Line(p.Line)
			if !ok {
				return true
			}
			var to Pos
			switch {
			case p.Col >= u16len(s):
				if p.Line >= d.Lines()-1 {
					return true
				}
				to = Pos{p.Line + 1, 0}
			case e.Ctrl():
				to = Pos{p.Line, wordRight(s, p.Col)}
			default:
				to = Pos{p.Line, nextCol(s, p.Col)}
			}
			d.Anchor = to
		}
		v.Insert(x, "")
		return true
	case ui.KeyEnter:
		if e.Ctrl() || e.Alt() {
			return false
		}
		v.Insert(x, "\n")
		return true
	case ui.KeyTab:
		if e.Ctrl() || e.Alt() {
			return false
		}
		a, b := v.Selection()
		if e.Shift() || a.Line != b.Line {
			v.indentLines(x, e.Shift())
		} else {
			v.Insert(x, v.Indent)
		}
		return true
	case ui.KeyInsert:
		if e.Ctrl() {
			v.Copy(x, false)
			return true
		}
		if e.Shift() {
			v.Paste(x)
			return true
		}
	}
	if e.Ctrl() && !e.Alt() {
		switch e.Key {
		case ui.KeyA:
			v.SelectAll(x)
			return true
		case ui.KeyC:
			v.Copy(x, false)
			return true
		case ui.KeyX:
			v.Copy(x, true)
			return true
		case ui.KeyV:
			v.Paste(x)
			return true
		}
	}
	return false
}

// focus gives the text the keyboard.
func (v *View) focus(x *ui.Ctx) {
	x.Focus(v)
	v.restartBlink(x)
}

// markColor is --nt-find-mark: the code string colour at 42% (30% light).
func markColor(t ui.Theme) ui.Color {
	if t.Name == "light" {
		return ui.Color{R: 0xa0, G: 0x63, B: 0x18, A: 77}
	}
	return ui.Color{R: 0xe3, G: 0xb9, B: 0x78, A: 107}
}

// bookmarkColor is --nt-find-bookmark (the code keyword colour).
func bookmarkColor(t ui.Theme) ui.Color {
	if t.Name == "light" {
		return t.Accent
	}
	return ui.Color{R: 0x91, G: 0xb7, B: 0xff, A: 255}
}

// visibleMarks asks the Find window for the marks of the lines in view.
func (v *View) visibleMarks(d *Document, first, last int64) [][2]int64 {
	if v.Marks == nil {
		return nil
	}
	from, ok1 := d.offset(Pos{first, 0})
	if !ok1 {
		return nil
	}
	s, ok := d.Line(last)
	if !ok {
		return nil
	}
	to, ok2 := d.offset(Pos{last, u16len(s)})
	if !ok2 {
		return nil
	}
	return v.Marks(d, from, to+1)
}

// paintMarks paints the parts of marks on a row.
func (v *View) paintMarks(x *ui.Ctx, c ui.Canvas, d *Document, row vrow, left float64, marks [][2]int64, col ui.Color) {
	start, ok := d.offset(Pos{row.line, 0})
	if !ok {
		return
	}
	s := row.s
	end := start + u16len(s)
	lh := v.lineH()
	for _, m := range marks {
		if m[1] < start || m[0] > end || m[1] == m[0] {
			continue
		}
		a, b := max(m[0], start)-start, min(m[1], end)-start
		if b < row.start.col || a > row.end || a == row.end && !row.last {
			continue
		}
		a, b = max(a, row.start.col), min(b, row.end)
		x0, x1 := v.xIn(x, s, row.start, a), v.xIn(x, s, row.start, b)
		if m[1] > end && row.last {
			x1 += v.runeW(x, ' ')
		}
		c.FillRoundRect(ui.Rect{X: left + x0, Y: row.y + 1, W: math.Max(2, x1-x0), H: lh - 2}, 2, col)
	}
}
