// Package terminal is the native Terminal page: the console view over the
// term emulator, sessions talking to the engine's /api/terminals routes, and
// the workspace around them (toolbar, tabs, panes, connection form, saved
// connections, settings). It replicates web/index.html's Terminal and the
// web/assets/terminal-*.js modules.
package terminal

import (
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/term"
	"networktoolkit/internal/nativeui/terminal/highlight"
)

// Look is what the console looks like (terminal-appearance.js normalize()
// plus the font size, state.terminalFontSize).
type Look struct {
	Palette    Palette
	FontFamily string
	Bold       bool    // fontWeight 'bold'
	LineHeight float64 // 1 to 2, default 1.15
	FontSize   float64 // 8 to 36, default 13
	Cursor     string  // block, underline, bar, each with -blink
	BoldBright bool
	Scrollbar  bool
}

// DefaultLook is the page's default appearance for the given app theme.
func DefaultLook(theme string) Look {
	p := DarkPalette
	if theme == "light" {
		p = LightPalette
	}
	return Look{Palette: p, FontFamily: "Consolas", LineHeight: 1.15, FontSize: 13, Cursor: "block-blink", BoldBright: true, Scrollbar: true}
}

// colors is a Look's palette parsed once.
type colors struct {
	bg, fg, cursor, sel ui.Color
	ansi                [256]ui.Color
}

func parse(s string, def ui.Color) ui.Color {
	c, err := ui.ParseHex(s)
	if err != nil {
		return def
	}
	return c
}

func (l Look) colors() colors {
	var c colors
	c.bg = parse(l.Palette.Background, ui.Hex("#0b1220"))
	c.fg = parse(l.Palette.Foreground, ui.Hex("#dce6f6"))
	c.cursor = parse(l.Palette.Cursor, c.fg)
	c.sel = parse(l.Palette.Selection, ui.Hex("#537bac66"))
	for i := 0; i < 16; i++ {
		c.ansi[i] = parse(l.Palette.ANSI[i], c.fg)
	}
	// xterm's 6x6x6 cube and grey ramp.
	steps := [6]uint8{0, 95, 135, 175, 215, 255}
	for i := 0; i < 216; i++ {
		c.ansi[16+i] = ui.Color{R: steps[i/36], G: steps[i/6%6], B: steps[i%6], A: 255}
	}
	for i := 0; i < 24; i++ {
		v := uint8(8 + 10*i)
		c.ansi[232+i] = ui.Color{R: v, G: v, B: v, A: 255}
	}
	return c
}

// View is one session's console (.terminal-view with its xterm). It owns
// no connection: OnInput receives what the user types.
type View struct {
	ui.Node
	Emu  *term.Emulator
	look Look
	col  colors
	font ui.Font

	cellW, cellH float64
	inner        ui.Rect
	cols, rows   int

	// top is the absolute line number (Trimmed + index) at the top of the
	// view; follow keeps the view at the bottom as output arrives.
	top    int
	follow bool
	// NoFollow is Auto scroll off: output never moves the view.
	NoFollow bool

	sel      selection
	selDrag  int // 0 none, 1 chars, 2 words, 3 lines
	lastDown time.Time
	clicks   int
	barDrag  bool
	barGrab  float64

	blinkOn    bool
	blinkStop  func()
	focused    bool
	lastChange uint64

	// Disabled input (not connected, queue full) still shows the console.
	InputEnabled bool

	// OnInput receives typed and reply bytes for the host.
	OnInput func(data string, origin string)
	// OnResize reports a new size in cells.
	OnResize func(cols, rows int)
	// OnSelect reports the selected text after a mouse selection ends.
	OnSelect func(text string)
	// OnContext is a right click (paste or menu, as the setting says).
	OnContext func(x *ui.Ctx, at ui.Point, shift bool)
	// OnKey sees keys first (app shortcuts: copy, paste, find, zoom).
	OnKey func(x *ui.Ctx, e *ui.Event) bool
	// OnFocus is called when the view takes focus (the pane becomes active).
	OnFocus func()
	// OnZoom is Ctrl+wheel: +1 or -1.
	OnZoom func(step int)
	// Bell flashes the view (bell setting "visual").
	flashUntil time.Time

	// Coloring is the output highlighting (SetColoring).
	Coloring    Coloring
	coloringKey string
	markCache   map[string][]rowMark
	hitCache    map[string][]highlight.Hit
}

type selection struct {
	active     bool
	aLine, aX  int // anchor (absolute line, column)
	hLine, hX  int // head
	wordAnchor [2]int
}

// NewView makes a console with an emulator of 80x24.
func NewView(look Look, opts term.Options) *View {
	v := &View{Emu: term.New(80, 24, opts), follow: true, InputEnabled: true}
	v.Focusable = true
	v.Cursor = ui.CursorText
	v.Grow = 1
	v.Shrink = true
	v.SetLook(look)
	v.SetColoring(Coloring{})
	v.Emu.Reply = func(b []byte) {
		if v.OnInput != nil && v.InputEnabled {
			v.OnInput(string(b), "reply")
		}
	}
	return v
}

// SetLook changes colours, font and cursor.
func (v *View) SetLook(l Look) {
	if l.LineHeight < 1 || l.LineHeight > 2 {
		l.LineHeight = 1.15
	}
	if l.FontSize < 8 || l.FontSize > 36 {
		l.FontSize = 13
	}
	v.look = l
	v.col = l.colors()
	w := ui.WeightNormal
	if l.Bold {
		w = ui.WeightBold
	}
	v.font = ui.Font{Family: l.FontFamily, Size: l.FontSize, Weight: w}
	v.cellW = 0
}

// Look returns the current appearance.
func (v *View) Look() Look { return v.look }

// Background is the console background colour (the pane fills with it).
func (v *View) Background() ui.Color { return v.col.bg }

func (v *View) metrics(x *ui.Ctx) {
	if v.cellW > 0 {
		return
	}
	// xterm.js measures the width of 'W' and floors charHeight * lineHeight.
	w := x.Measure(v.font, strings.Repeat("W", 50)).W / 50
	if w <= 0 {
		w = v.font.Size * 0.55
	}
	charH := math.Round(v.font.Size * 1.172)
	v.cellW = w
	v.cellH = math.Max(1, math.Floor(charH*v.look.LineHeight))
}

// CellSize is the size of one cell in DIPs.
func (v *View) CellSize(x *ui.Ctx) ui.Size {
	v.metrics(x)
	return ui.Size{W: v.cellW, H: v.cellH}
}

func (v *View) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 60} }

const scrollbarW = 10

// Layout fits the emulator to the space (the fit addon): the scroll bar
// keeps its strip on the right.
func (v *View) Layout(x *ui.Ctx, r ui.Rect) {
	v.Bounds = r
	v.metrics(x)
	v.inner = r.Inset(ui.Insets{Top: 4, Right: 6, Bottom: 4, Left: 6})
	w := v.inner.W
	if v.look.Scrollbar {
		w -= scrollbarW
	}
	cols := int(math.Floor(w / v.cellW))
	rows := int(math.Floor(v.inner.H / v.cellH))
	if cols < 2 || rows < 2 {
		return
	}
	if cols != v.cols || rows != v.rows {
		v.cols, v.rows = cols, rows
		v.FitTo(cols, rows)
	}
}

// FitTo resizes the emulator (serial consoles may use fewer columns).
func (v *View) FitTo(cols, rows int) {
	if v.OnResize != nil {
		v.OnResize(cols, rows)
		return
	}
	v.ResizeEmulator(cols, rows)
}

// ResizeEmulator resizes the screen model and keeps the view at the bottom.
func (v *View) ResizeEmulator(cols, rows int) {
	ec, er := v.Emu.Size()
	if ec == cols && er == rows {
		return
	}
	v.Emu.Resize(cols, rows)
	v.sel.active = false
	v.follow = true
	v.clampTop()
}

// Write feeds output and keeps a scrolled-up view where it was.
func (v *View) Write(x *ui.Ctx, b []byte) {
	v.Emu.Write(b)
	v.clampTop()
	if x != nil {
		x.Invalidate()
	}
}

func (v *View) bottomTop() int {
	_, rows := v.Emu.Size()
	return v.Emu.Trimmed() + v.Emu.Lines() - rows
}

func (v *View) clampTop() {
	b := v.bottomTop()
	if v.follow && !v.NoFollow || v.Emu.AltScreen() {
		v.top = b
		return
	}
	if v.top > b {
		v.top = b
		v.follow = true
	}
	if v.top < v.Emu.Trimmed() {
		v.top = v.Emu.Trimmed()
	}
}

// ScrollBy moves the view by n lines (negative is up).
func (v *View) ScrollBy(n int) {
	v.top += n
	v.follow = false
	if v.top >= v.bottomTop() {
		v.follow = true
	}
	v.clampTop()
}

// ScrollToTop and ScrollToBottom are the toolbar's buttons.
func (v *View) ScrollToTop() { v.follow = false; v.top = v.Emu.Trimmed(); v.clampTop() }
func (v *View) ScrollToBottom() {
	v.follow = true
	v.top = v.bottomTop()
	v.clampTop()
}

// ScrollToLine shows absolute line n near the top.
func (v *View) ScrollToLine(n int) {
	_, rows := v.Emu.Size()
	v.follow = false
	v.top = n - rows/3
	if v.top >= v.bottomTop() {
		v.follow = true
	}
	v.clampTop()
}

// line returns the line at absolute index n, or nil.
func (v *View) line(n int) *term.Line { return v.Emu.Line(n - v.Emu.Trimmed()) }

// resolve turns an emulator colour into a screen colour.
func (v *View) resolve(c term.Color, fg bool, bold bool) ui.Color {
	if i, ok := c.Index(); ok {
		if fg && bold && v.look.BoldBright && i < 8 {
			i += 8
		}
		return v.col.ansi[i]
	}
	if r, g, b, ok := c.RGB(); ok {
		return ui.Color{R: r, G: g, B: b, A: 255}
	}
	if fg {
		return v.col.fg
	}
	return v.col.bg
}

func (v *View) cellColors(a term.Attr) (fg, bg ui.Color, bgSet bool) {
	bold := a.Flags&term.AttrBold != 0
	fg = v.resolve(a.FG, true, bold)
	bg = v.resolve(a.BG, false, false)
	bgSet = !a.BG.IsDefault()
	inverse := a.Flags&term.AttrInverse != 0
	if v.Emu.ReverseVideo {
		inverse = !inverse
	}
	if inverse {
		fg, bg = bg, fg
		bgSet = true
		if a.FG.IsDefault() {
			bg = v.col.fg
		}
		if a.BG.IsDefault() {
			fg = v.col.bg
		}
	}
	if a.Flags&term.AttrDim != 0 {
		fg = fg.WithAlpha(0.5).Over(bg)
	}
	return fg, bg, bgSet
}

func (v *View) Paint(x *ui.Ctx, c ui.Canvas) {
	v.metrics(x)
	if v.Emu.Changed != v.lastChange {
		v.lastChange = v.Emu.Changed
	}
	r := v.Bounds
	c.FillRect(r, v.col.bg)
	c.PushClip(r)
	defer c.PopClip()
	cols, rows := v.Emu.Size()
	cx, cy := v.Emu.Cursor()
	cursorAbs := v.Emu.Trimmed() + v.Emu.Lines() - rows + cy
	fontFor := func(a term.Attr) ui.Font {
		f := v.font
		if a.Flags&term.AttrBold != 0 {
			f.Weight = ui.WeightBold
		}
		f.Italic = a.Flags&term.AttrItalic != 0
		return f
	}
	sa, sb := v.selRange()
	for y := 0; y < rows; y++ {
		abs := v.top + y
		l := v.line(abs)
		if l == nil {
			continue
		}
		top := v.inner.Y + float64(y)*v.cellH
		// Backgrounds, merged into runs.
		for i := 0; i < len(l.Cells) && i < cols; {
			_, bg, set := v.cellColors(l.Cells[i].Attr)
			j := i + 1
			for j < len(l.Cells) && j < cols {
				_, bg2, set2 := v.cellColors(l.Cells[j].Attr)
				if set2 != set || bg2 != bg {
					break
				}
				j++
			}
			if set {
				c.FillRect(ui.Rect{X: v.inner.X + float64(i)*v.cellW, Y: top, W: float64(j-i) * v.cellW, H: v.cellH}, bg)
			}
			i = j
		}
		// Selection.
		if v.sel.active {
			from, to := -1, -1
			switch {
			case abs > sa[0] && abs < sb[0]:
				from, to = 0, cols
			case abs == sa[0] && abs == sb[0]:
				from, to = sa[1], sb[1]
			case abs == sa[0]:
				from, to = sa[1], cols
			case abs == sb[0]:
				from, to = 0, sb[1]
			}
			if from >= 0 && to > from {
				c.FillRect(ui.Rect{X: v.inner.X + float64(from)*v.cellW, Y: top, W: float64(to-from) * v.cellW, H: v.cellH}, v.col.sel)
			}
		}
		// Highlights: a colour for neutral cells and underlines.
		marks := v.marks(abs)
		var over []ui.Color
		if len(marks) > 0 {
			over = make([]ui.Color, len(l.Cells))
			for _, m := range marks {
				col, ok := v.Coloring.Colors[m.kind]
				if !m.colorable || !ok || m.kind == "syn-underline" {
					continue
				}
				for i := m.x; i < m.x+m.w && i < len(over); i++ {
					over[i] = col
				}
			}
		}
		overAt := func(i int) ui.Color {
			if over == nil || i >= len(over) {
				return ui.Color{}
			}
			return over[i]
		}
		// Text in runs of the same look; wide characters on their own so
		// font fallback never moves the grid.
		textY := top + (v.cellH-ui.LineHeight(v.font))/2
		for i := 0; i < len(l.Cells) && i < cols; {
			cell := l.Cells[i]
			if cell.Width == 0 || cell.Ch == 0 || cell.Ch == ' ' && l.Combining(i) == "" {
				i++
				continue
			}
			fg, _, _ := v.cellColors(cell.Attr)
			if cell.Attr.Flags&term.AttrInvisible != 0 {
				i++
				continue
			}
			if o := overAt(i); o.A != 0 {
				fg = o
				if cell.Attr.Flags&term.AttrDim != 0 {
					_, bg, _ := v.cellColors(cell.Attr)
					fg = fg.WithAlpha(0.5).Over(bg)
				}
			}
			f := fontFor(cell.Attr)
			var b strings.Builder
			j := i
			for j < len(l.Cells) && j < cols {
				cj := l.Cells[j]
				if cj.Attr != cell.Attr || overAt(j) != overAt(i) || cj.Width != 1 || cj.Ch == 0 || cj.Ch > 0x2500 && cj.Ch < 0x2600 && j > i {
					break
				}
				if cj.Ch > 0x2500 && cj.Ch < 0x2600 {
					// Box drawing on its own cell so lines meet at cell edges.
					b.WriteRune(cj.Ch)
					b.WriteString(l.Combining(j))
					j++
					break
				}
				b.WriteRune(cj.Ch)
				b.WriteString(l.Combining(j))
				j++
			}
			if j == i {
				b.WriteRune(cell.Ch)
				b.WriteString(l.Combining(i))
				j = i + int(max(cell.Width, 1))
			}
			px := v.inner.X + float64(i)*v.cellW
			c.Text(f, fg, px, textY, b.String())
			if fl := cell.Attr.Flags; fl&(term.AttrUnderline|term.AttrStrike|term.AttrOverline) != 0 {
				w := float64(j-i) * v.cellW
				if fl&term.AttrUnderline != 0 {
					uy := top + v.cellH - 1.5
					c.Line(ui.Point{X: px, Y: uy}, ui.Point{X: px + w, Y: uy}, 1, fg)
					if fl&term.AttrDoubleUnderline != 0 {
						c.Line(ui.Point{X: px, Y: uy - 2}, ui.Point{X: px + w, Y: uy - 2}, 1, fg)
					}
				}
				if fl&term.AttrStrike != 0 {
					sy := top + v.cellH/2
					c.Line(ui.Point{X: px, Y: sy}, ui.Point{X: px + w, Y: sy}, 1, fg)
				}
				if fl&term.AttrOverline != 0 {
					c.Line(ui.Point{X: px, Y: top + 0.5}, ui.Point{X: px + w, Y: top + 0.5}, 1, fg)
				}
			}
			i = j
		}
		for _, m := range marks {
			style, width, ok := v.underline(m.kind)
			col, has := v.Coloring.Colors[m.kind]
			if !ok || !has {
				continue
			}
			x0 := v.inner.X + float64(m.x)*v.cellW
			paintUnderline(c, x0, x0+float64(m.w)*v.cellW, top+v.cellH, style, width, col)
		}
		// Cursor.
		if abs == cursorAbs && v.Emu.CursorVisible && v.InputEnabled {
			v.paintCursor(x, c, l, cx, top, fontFor, textY)
		}
	}
	if v.look.Scrollbar {
		if t := v.thumb(); !t.Empty() {
			col := x.Theme.Border
			if v.barDrag || x.Hovered(v) && t.Contains(x.Pointer()) {
				col = x.Theme.Faint
			}
			c.FillRoundRect(t, 3, col)
		}
	}
	if time.Now().Before(v.flashUntil) {
		c.StrokeRoundRect(r, 4, 3, x.Theme.Accent)
	}
}

func (v *View) paintCursor(x *ui.Ctx, c ui.Canvas, l *term.Line, cx int, top float64, fontFor func(term.Attr) ui.Font, textY float64) {
	shape := v.look.Cursor
	blink := strings.HasSuffix(shape, "-blink")
	shape = strings.TrimSuffix(shape, "-blink")
	switch s := v.Emu.CursorShape; {
	case s == 1 || s == 2:
		shape, blink = "block", s == 1
	case s == 3 || s == 4:
		shape, blink = "underline", s == 3
	case s == 5 || s == 6:
		shape, blink = "bar", s == 5
	}
	if v.focused && blink && !v.blinkOn {
		return
	}
	px := v.inner.X + float64(cx)*v.cellW
	w := v.cellW
	if cx < len(l.Cells) && l.Cells[cx].Width == 2 {
		w *= 2
	}
	cell := ui.Rect{X: px, Y: top, W: w, H: v.cellH}
	switch {
	case !v.focused:
		// xterm.js draws an outline block when the terminal is not focused.
		c.StrokeRoundRect(cell, 0, 1, v.col.cursor)
	case shape == "underline":
		c.FillRect(ui.Rect{X: px, Y: top + v.cellH - 2, W: w, H: 2}, v.col.cursor)
	case shape == "bar":
		c.FillRect(ui.Rect{X: px, Y: top, W: 2, H: v.cellH}, v.col.cursor)
	default:
		c.FillRect(cell, v.col.cursor)
		if cx < len(l.Cells) {
			ch := l.Cells[cx]
			if ch.Ch != 0 && ch.Ch != ' ' {
				c.Text(fontFor(ch.Attr), v.col.bg, px, textY, string(ch.Ch)+l.Combining(cx))
			}
		}
	}
}

// thumb is the scroll bar's thumb, empty when everything fits.
func (v *View) thumb() ui.Rect {
	_, rows := v.Emu.Size()
	total := v.Emu.Lines()
	if total <= rows || v.Emu.AltScreen() {
		return ui.Rect{}
	}
	track := ui.Rect{X: v.Bounds.Right() - scrollbarW, Y: v.Bounds.Y + 2, W: scrollbarW - 2, H: v.Bounds.H - 4}
	h := math.Max(20, track.H*float64(rows)/float64(total))
	maxTop := total - rows
	pos := float64(v.top-v.Emu.Trimmed()) / float64(maxTop)
	return ui.Rect{X: track.X + 1, Y: track.Y + (track.H-h)*pos, W: track.W - 2, H: h}
}

// cellAt turns a point into an absolute line and column (columns may be
// cols, meaning past the last character).
func (v *View) cellAt(p ui.Point) (int, int) {
	cols, rows := v.Emu.Size()
	y := int(math.Floor((p.Y - v.inner.Y) / v.cellH))
	y = max(0, min(y, rows-1))
	xf := (p.X - v.inner.X) / v.cellW
	col := int(math.Floor(xf + 0.5))
	col = max(0, min(col, cols))
	return v.top + y, col
}

func (v *View) selRange() ([2]int, [2]int) {
	a := [2]int{v.sel.aLine, v.sel.aX}
	b := [2]int{v.sel.hLine, v.sel.hX}
	if b[0] < a[0] || b[0] == a[0] && b[1] < a[1] {
		a, b = b, a
	}
	return a, b
}

// HasSelection reports a non-empty selection.
func (v *View) HasSelection() bool {
	if !v.sel.active {
		return false
	}
	a, b := v.selRange()
	return a != b
}

// ClearSelection drops the selection.
func (v *View) ClearSelection() { v.sel.active = false }

// SelectAll selects every retained line.
func (v *View) SelectAll() {
	cols, _ := v.Emu.Size()
	v.sel = selection{active: true, aLine: v.Emu.Trimmed(), aX: 0, hLine: v.Emu.Trimmed() + v.Emu.Lines() - 1, hX: cols}
}

// Select marks absolute lines and columns (search results).
func (v *View) Select(line, from, to int) {
	v.sel = selection{active: true, aLine: line, aX: from, hLine: line, hX: to}
}

// SelectRows selects absolute lines a through b whole (xterm selectLines).
func (v *View) SelectRows(a, b int) {
	cols, _ := v.Emu.Size()
	v.sel = selection{active: true, aLine: a, aX: 0, hLine: b, hX: cols}
}

// SelectionText is the selected text: wrapped lines joined, other lines
// ended with a line break, trailing blanks trimmed (xterm.js getSelection).
func (v *View) SelectionText() string {
	if !v.HasSelection() {
		return ""
	}
	a, b := v.selRange()
	cols, _ := v.Emu.Size()
	var out strings.Builder
	for n := a[0]; n <= b[0]; n++ {
		l := v.line(n)
		if l == nil {
			continue
		}
		from, to := 0, cols
		if n == a[0] {
			from = a[1]
		}
		if n == b[0] {
			to = b[1]
		}
		next := v.line(n + 1)
		wrappedNext := next != nil && next.Wrapped && n < b[0]
		end := min(to, len(l.Cells))
		if !wrappedNext {
			end = min(end, l.Length())
		}
		if end > from {
			out.WriteString(l.Text(from, end))
		}
		if n < b[0] && !wrappedNext {
			out.WriteString("\n")
		}
	}
	return out.String()
}

// Text returns all retained lines, wrapped lines joined (transcripts).
func (v *View) Text() string {
	var out strings.Builder
	n := v.Emu.Lines()
	for i := 0; i < n; i++ {
		l := v.Emu.Line(i)
		next := v.Emu.Line(i + 1)
		if next != nil && next.Wrapped {
			out.WriteString(l.Text(0, len(l.Cells)))
			continue
		}
		out.WriteString(l.String())
		if i < n-1 {
			out.WriteString("\n")
		}
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// wordSeparators is xterm.js's default wordSeparator; the Behavior
// setting can change it.
var wordSeparators = " ()[]{}',\"`"

// SetWordSeparators sets the characters that end a word for double-click.
func SetWordSeparators(s string) {
	if s != "" {
		wordSeparators = s
	}
}

func (v *View) wordBounds(line, col int) (int, int) {
	l := v.line(line)
	if l == nil {
		return col, col
	}
	isSep := func(i int) bool {
		if i < 0 || i >= len(l.Cells) {
			return true
		}
		ch := l.Cells[i].Ch
		if ch == 0 {
			return false
		}
		return strings.ContainsRune(wordSeparators, ch) || unicode.IsSpace(ch)
	}
	if col >= len(l.Cells) {
		col = len(l.Cells) - 1
	}
	if isSep(col) {
		return col, col + 1
	}
	a, b := col, col
	for a > 0 && !isSep(a-1) {
		a--
	}
	for b < len(l.Cells) && !isSep(b) {
		b++
	}
	return a, b
}

// mouseReport returns true when the program takes the mouse (and Shift is
// not held, which keeps local selection as xterm.js does).
func (v *View) mouseReport(e *ui.Event) bool {
	return v.Emu.Mouse != term.MouseOff && !e.Shift() && v.InputEnabled && v.OnInput != nil
}

func (v *View) sendMouse(e *ui.Event, button int, release, motion bool) {
	cols, rows := v.Emu.Size()
	col := int(math.Floor((e.Pos.X-v.inner.X)/v.cellW)) + 1
	row := int(math.Floor((e.Pos.Y-v.inner.Y)/v.cellH)) + 1
	col, row = max(1, min(col, cols)), max(1, min(row, rows))
	code := button
	if e.Shift() {
		code |= 4
	}
	if e.Alt() {
		code |= 8
	}
	if e.Ctrl() {
		code |= 16
	}
	if motion {
		code |= 32
	}
	if v.Emu.MouseSGR {
		final := "M"
		if release {
			final = "m"
		}
		v.OnInput("\x1b[<"+itoa(code)+";"+itoa(col)+";"+itoa(row)+final, "user")
		return
	}
	if release {
		code = 3 | code&^3
	}
	if col > 223 || row > 223 {
		return
	}
	v.OnInput(string([]byte{0x1b, '[', 'M', byte(32 + code), byte(32 + col), byte(32 + row)}), "user")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func (v *View) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.FocusIn:
		v.focused = true
		v.startBlink(x)
		if v.Emu.FocusEvents && v.OnInput != nil && v.InputEnabled {
			v.OnInput("\x1b[I", "reply")
		}
		if v.OnFocus != nil {
			v.OnFocus()
		}
		x.Invalidate()
		return true
	case ui.FocusOut:
		v.focused = false
		v.stopBlink()
		if v.Emu.FocusEvents && v.OnInput != nil && v.InputEnabled {
			v.OnInput("\x1b[O", "reply")
		}
		x.Invalidate()
		return true
	case ui.MouseWheel:
		if e.Ctrl() {
			if v.OnZoom != nil {
				if e.Wheel > 0 {
					v.OnZoom(1)
				} else {
					v.OnZoom(-1)
				}
			}
			return true
		}
		if v.mouseReport(e) && v.Emu.Mouse != term.MouseX10 {
			b := 64
			if e.Wheel < 0 {
				b = 65
			}
			for n := int(math.Max(1, math.Abs(e.Wheel))); n > 0; n-- {
				v.sendMouse(e, b, false, false)
			}
			return true
		}
		if v.Emu.AltScreen() && v.InputEnabled && v.OnInput != nil {
			// xterm.js sends arrow keys for the wheel on the alternate screen.
			seq := "\x1b[A"
			if e.Wheel < 0 {
				seq = "\x1b[B"
			}
			if v.Emu.AppCursorKeys {
				seq = "\x1bO" + seq[2:]
			}
			v.OnInput(strings.Repeat(seq, int(math.Max(1, math.Abs(e.Wheel))*3)), "user")
			return true
		}
		v.ScrollBy(-int(math.Round(e.Wheel * 3)))
		x.Invalidate()
		return true
	case ui.MouseDown:
		if t := v.thumb(); v.look.Scrollbar && !t.Empty() && e.Pos.X >= v.Bounds.Right()-scrollbarW {
			if t.Contains(e.Pos) {
				v.barDrag, v.barGrab = true, e.Pos.Y-t.Y
			} else {
				_, rows := v.Emu.Size()
				if e.Pos.Y < t.Y {
					v.ScrollBy(-rows)
				} else {
					v.ScrollBy(rows)
				}
			}
			x.Capture(v)
			return true
		}
		if e.Button == ui.ButtonRight {
			if v.OnContext != nil {
				v.OnContext(x, e.Pos, e.Shift())
			}
			return true
		}
		if v.mouseReport(e) {
			b := 0
			if e.Button == ui.ButtonMiddle {
				b = 1
			}
			v.sendMouse(e, b, false, false)
			x.Capture(v)
			return true
		}
		if e.Button != ui.ButtonLeft {
			return true
		}
		now := time.Now()
		if e.Clicks >= 2 || now.Sub(v.lastDown) < 400*time.Millisecond && v.clicks > 0 {
			v.clicks++
		} else {
			v.clicks = 1
		}
		if e.Clicks >= 2 && v.clicks < e.Clicks {
			v.clicks = e.Clicks
		}
		v.lastDown = now
		line, col := v.cellAt(e.Pos)
		switch {
		case v.clicks >= 3:
			cols, _ := v.Emu.Size()
			a, b := line, line
			for l := v.line(a); l != nil && l.Wrapped; l = v.line(a) {
				a--
			}
			for l := v.line(b + 1); l != nil && l.Wrapped; l = v.line(b + 1) {
				b++
			}
			v.sel = selection{active: true, aLine: a, aX: 0, hLine: b, hX: cols}
			v.selDrag = 3
		case v.clicks == 2:
			c := int(math.Floor((e.Pos.X - v.inner.X) / v.cellW))
			a, b := v.wordBounds(line, max(c, 0))
			v.sel = selection{active: true, aLine: line, aX: a, hLine: line, hX: b, wordAnchor: [2]int{a, b}}
			v.selDrag = 2
		default:
			if e.Shift() && v.sel.active {
				v.sel.hLine, v.sel.hX = line, col
			} else {
				v.sel = selection{active: true, aLine: line, aX: col, hLine: line, hX: col}
			}
			v.selDrag = 1
		}
		x.Capture(v)
		x.Invalidate()
		return true
	case ui.MouseMove:
		if v.barDrag {
			t := v.thumb()
			track := v.Bounds.H - 4 - t.H
			if track > 0 {
				_, rows := v.Emu.Size()
				maxTop := v.Emu.Lines() - rows
				pos := (e.Pos.Y - v.barGrab - v.Bounds.Y - 2) / track
				v.top = v.Emu.Trimmed() + int(math.Round(math.Max(0, math.Min(1, pos))*float64(maxTop)))
				v.follow = v.top >= v.bottomTop()
				v.clampTop()
			}
			x.Invalidate()
			return true
		}
		if v.mouseReport(e) && x.Pressed(v) && (v.Emu.Mouse == term.MouseDrag || v.Emu.Mouse == term.MouseAny) {
			v.sendMouse(e, 0, false, true)
			return true
		}
		if v.mouseReport(e) && v.Emu.Mouse == term.MouseAny && !x.Pressed(v) {
			v.sendMouse(e, 3, false, true)
			return true
		}
		if v.selDrag == 0 {
			return false
		}
		// Dragging past the top or bottom scrolls.
		if e.Pos.Y < v.inner.Y {
			v.ScrollBy(-1)
		} else if e.Pos.Y > v.inner.Bottom() {
			v.ScrollBy(1)
		}
		line, col := v.cellAt(e.Pos)
		switch v.selDrag {
		case 1:
			v.sel.hLine, v.sel.hX = line, col
		case 2:
			c := int(math.Floor((e.Pos.X - v.inner.X) / v.cellW))
			a, b := v.wordBounds(line, max(c, 0))
			if line < v.sel.aLine || line == v.sel.aLine && a < v.sel.wordAnchor[0] {
				v.sel.aX, v.sel.hLine, v.sel.hX = v.sel.wordAnchor[1], line, a
			} else {
				v.sel.aX, v.sel.hLine, v.sel.hX = v.sel.wordAnchor[0], line, b
			}
		case 3:
			cols, _ := v.Emu.Size()
			if line < v.sel.aLine {
				v.sel.hLine, v.sel.hX = line, 0
			} else {
				v.sel.hLine, v.sel.hX = line, cols
			}
		}
		x.Invalidate()
		return true
	case ui.MouseUp:
		if v.barDrag {
			v.barDrag = false
			return true
		}
		if v.mouseReport(e) && v.selDrag == 0 {
			if v.Emu.Mouse != term.MouseX10 {
				v.sendMouse(e, 0, true, false)
			}
			return true
		}
		if v.selDrag != 0 {
			v.selDrag = 0
			if !v.HasSelection() {
				v.sel.active = false
			} else if v.OnSelect != nil {
				v.OnSelect(v.SelectionText())
			}
			return true
		}
	case ui.KeyDown:
		if v.OnKey != nil && v.OnKey(x, e) {
			return true
		}
		if s, ok := v.keySequence(e); ok {
			v.typed(x, s)
			return true
		}
		return false
	case ui.Char:
		if e.Ctrl() && !e.Alt() {
			return true
		}
		s := string(e.Rune)
		v.typed(x, s)
		return true
	}
	return false
}

func (v *View) typed(x *ui.Ctx, s string) {
	if !v.InputEnabled || v.OnInput == nil {
		return
	}
	v.ScrollToBottom()
	v.sel.active = false
	v.blinkOn = true
	v.OnInput(s, "user")
	x.Invalidate()
}

// keySequence is xterm.js's keyboard mapping for keys that do not produce
// a character through WM_CHAR.
func (v *View) keySequence(e *ui.Event) (string, bool) {
	mod := 1
	if e.Shift() {
		mod++
	}
	if e.Alt() {
		mod += 2
	}
	if e.Ctrl() {
		mod += 4
	}
	csi := func(final string) string {
		if mod > 1 {
			return "\x1b[1;" + itoa(mod) + final
		}
		if v.Emu.AppCursorKeys {
			return "\x1bO" + final
		}
		return "\x1b[" + final
	}
	tilde := func(n string) string {
		if mod > 1 {
			return "\x1b[" + n + ";" + itoa(mod) + "~"
		}
		return "\x1b[" + n + "~"
	}
	switch e.Key {
	case ui.KeyEnter:
		if e.Alt() {
			return "\x1b\r", true
		}
		return "\r", true
	case ui.KeyBack:
		if e.Ctrl() {
			return "\x08", true
		}
		if e.Alt() {
			return "\x1b\x7f", true
		}
		return "\x7f", true
	case ui.KeyTab:
		if e.Shift() {
			return "\x1b[Z", true
		}
		return "\t", true
	case ui.KeyEscape:
		if e.Alt() {
			return "\x1b\x1b", true
		}
		return "\x1b", true
	case ui.KeyArrowUp:
		return csi("A"), true
	case ui.KeyArrowDown:
		return csi("B"), true
	case ui.KeyArrowRight:
		return csi("C"), true
	case ui.KeyArrowLeft:
		return csi("D"), true
	case ui.KeyHome:
		return csi("H"), true
	case ui.KeyEnd:
		return csi("F"), true
	case ui.KeyInsert:
		return tilde("2"), true
	case ui.KeyDelete:
		return tilde("3"), true
	case ui.KeyPageUp:
		if e.Shift() && !e.Ctrl() {
			_, rows := v.Emu.Size()
			v.ScrollBy(-(rows - 1))
			return "", false
		}
		return tilde("5"), true
	case ui.KeyPageDown:
		if e.Shift() && !e.Ctrl() {
			_, rows := v.Emu.Size()
			v.ScrollBy(rows - 1)
			return "", false
		}
		return tilde("6"), true
	}
	if e.Key >= ui.KeyF1 && e.Key <= ui.KeyF12 {
		n := int(e.Key - ui.KeyF1)
		if n < 4 {
			f := string(rune('P' + n))
			if mod > 1 {
				return "\x1b[1;" + itoa(mod) + f, true
			}
			return "\x1bO" + f, true
		}
		codes := []string{"15", "17", "18", "19", "20", "21", "23", "24"}
		return tilde(codes[n-4]), true
	}
	// Ctrl and Alt with letters, digits and the punctuation xterm maps.
	if e.Ctrl() && !e.Alt() {
		if e.Key >= ui.KeyA && e.Key <= ui.KeyZ {
			return string(rune(e.Key - ui.KeyA + 1)), true
		}
		switch e.Key {
		case ui.KeySpace, 0x32: // Ctrl+Space, Ctrl+2: NUL
			return "\x00", true
		case 0xDB: // [
			return "\x1b", true
		case 0xDC: // backslash
			return "\x1c", true
		case 0xDD: // ]
			return "\x1d", true
		case 0x36: // 6 → ^
			return "\x1e", true
		case 0xBD: // -
			return "\x1f", true
		}
	}
	if e.Alt() && !e.Ctrl() {
		if e.Key >= ui.KeyA && e.Key <= ui.KeyZ {
			r := rune('a' + (e.Key - ui.KeyA))
			if e.Shift() {
				r = unicode.ToUpper(r)
			}
			return "\x1b" + string(r), true
		}
		if e.Key >= 0x30 && e.Key <= 0x39 {
			return "\x1b" + string(rune(e.Key)), true
		}
	}
	return "", false
}

func (v *View) startBlink(x *ui.Ctx) {
	v.stopBlink()
	v.blinkOn = true
	if x.Host == nil {
		return
	}
	var tick func()
	tick = func() {
		v.blinkOn = !v.blinkOn
		x.Invalidate()
		v.blinkStop = x.Host.After(600*time.Millisecond, tick)
	}
	v.blinkStop = x.Host.After(600*time.Millisecond, tick)
}

func (v *View) stopBlink() {
	if v.blinkStop != nil {
		v.blinkStop()
		v.blinkStop = nil
	}
	v.blinkOn = true
}

// Flash shows the visual bell for 250 ms.
func (v *View) Flash(x *ui.Ctx) {
	v.flashUntil = time.Now().Add(250 * time.Millisecond)
	x.Invalidate()
	if x.Host != nil {
		x.Host.After(260*time.Millisecond, x.Invalidate)
	}
}

// viewportY is xterm's buffer.active.viewportY: the top line of the view,
// counted from the first retained line.
func (v *View) viewportY() int { return max(0, v.top-v.Emu.Trimmed()) }

// Restore replaces the screen with a snapshot (term.Emulator.Restore) and
// shows line viewportY at the top; a view at the bottom keeps following.
// The next Layout fits the restored screen to this window.
func (v *View) Restore(data string, state json.RawMessage, viewportY int) error {
	if err := v.Emu.Restore(data, state); err != nil {
		return err
	}
	v.sel.active = false
	v.cols, v.rows = 0, 0
	v.top = v.Emu.Trimmed() + max(0, viewportY)
	v.follow = v.top >= v.bottomTop()
	v.clampTop()
	return nil
}
