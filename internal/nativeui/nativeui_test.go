package nativeui

import (
	"math"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// rec is a recording canvas with a fixed-width font (7 px per rune at 12 px).
type rec struct {
	ops   []string
	clips int
}

func (r *rec) FillRect(x Rect, c Color)                   { r.ops = append(r.ops, "rect "+c.String()) }
func (r *rec) FillRoundRect(x Rect, rad float64, c Color) { r.ops = append(r.ops, "round "+c.String()) }
func (r *rec) StrokeRoundRect(x Rect, rad, w float64, c Color) {
	r.ops = append(r.ops, "stroke "+c.String())
}
func (r *rec) Line(a, b Point, w float64, c Color)        { r.ops = append(r.ops, "line") }
func (r *rec) StrokePath(l [][]Point, w float64, c Color) { r.ops = append(r.ops, "path") }
func (r *rec) FillPath(l [][]Point, c Color)              { r.ops = append(r.ops, "fill") }
func (r *rec) Text(f Font, c Color, x, y float64, s string) {
	r.ops = append(r.ops, "text "+s)
}
func (r *rec) MeasureText(f Font, s string) Size {
	return Size{float64(len([]rune(s))) * f.Size * 7 / 12, LineHeight(f)}
}
func (r *rec) PushClip(Rect) { r.clips++ }
func (r *rec) PopClip()      { r.clips-- }

type host struct {
	c       *rec
	clip    string
	timers  int
	cursor  Cursor
	invalid int
}

func (h *host) Invalidate()                        { h.invalid++ }
func (h *host) SetCursor(c Cursor)                 { h.cursor = c }
func (h *host) ClipboardText() (string, bool)      { return h.clip, true }
func (h *host) SetClipboardText(s string) bool     { h.clip = s; return true }
func (h *host) After(time.Duration, func()) func() { h.timers++; return func() {} }
func (h *host) Measurer() Canvas                   { return h.c }
func (h *host) Close()                             {}

func newTestUI(root Widget) (*UI, *host) {
	h := &host{c: &rec{}}
	u := NewUI(Dark, h, root)
	u.Resize(Size{1280, 800})
	return u, h
}

func readIndex(t *testing.T) string {
	b, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestThemeMatchesTheCSSTokens(t *testing.T) {
	src := readIndex(t)
	block := func(prefix string) map[string]string {
		i := strings.Index(src, prefix)
		if i < 0 {
			t.Fatalf("%s not found", prefix)
		}
		body := src[i+len(prefix) : i+strings.Index(src[i:], "}")]
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`--([a-zA-Z0-9]+):(#[0-9a-fA-F]+)`).FindAllStringSubmatch(body, -1) {
			out[m[1]] = strings.ToLower(m[2])
		}
		return out
	}
	check := func(name string, th Theme, css map[string]string) {
		got := map[string]Color{"bg": th.Bg, "side": th.Side, "panel": th.Panel, "panel2": th.Panel2, "input": th.Input, "hover": th.Hover,
			"border": th.Border, "line": th.Line, "text": th.Text, "muted": th.Muted, "faint": th.Faint, "accent": th.Accent,
			"accent2": th.Accent2, "accentBg": th.AccentBg, "good": th.Good, "warn": th.Warn, "bad": th.Bad}
		for k, c := range got {
			want, ok := css[k]
			if !ok {
				t.Errorf("%s: --%s missing from the CSS", name, k)
				continue
			}
			if Hex(want) != c {
				t.Errorf("%s: --%s is %s in the CSS, %s here", name, k, want, c)
			}
		}
	}
	check("dark", Dark, block(":root{"))
	check("light", Light, block(`[data-theme="light"]{`))
}

func TestIconTableParsesAndDraws(t *testing.T) {
	if err := LoadIcons([]byte(readIndex(t))); err != nil {
		t.Fatal(err)
	}
	if len(Icons) < 50 {
		t.Fatalf("only %d icons", len(Icons))
	}
	for name, d := range Icons {
		if _, err := ParsePath(d); err != nil {
			t.Errorf("icon %s: %v", name, err)
		}
	}
	c := &rec{}
	Icon(c, "terminal", Rect{0, 0, 18, 18}, Dark.Text)
	if len(c.ops) == 0 {
		t.Fatal("the terminal icon drew nothing")
	}
}

func TestPathArcsAndCurves(t *testing.T) {
	lines, err := ParsePath("M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0 M12 7v5l3 2 C1 2 3 4 5 6 Q7 8 9 10 Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) < 2 {
		t.Fatalf("got %d subpaths", len(lines))
	}
}

func TestColorMixMatchesCSS(t *testing.T) {
	// color-mix(in srgb, #ff0000 25%, #0000ff)
	if got := Mix(Hex("#ff0000"), 0.25, Hex("#0000ff")); got != Hex("#4000bf") {
		t.Fatalf("got %s", got)
	}
	if got := Mix(Hex("#6eabff"), 0.13, Transparent); got.A != 33 || got.R != 0x6e {
		t.Fatalf("got %s", got)
	}
}

func TestBoxGrowsJustifiesAndShrinks(t *testing.T) {
	a := &Fixed{Node: Node{FixedW: 100, FixedH: 20}}
	b := &Fixed{Node: Node{FixedW: 50, FixedH: 30}}
	g := Spacer()
	row := HBox(10, a, g, b)
	u, _ := newTestUI(row)
	u.Layout()
	if a.Bounds.X != 0 || b.Bounds.Right() != 1280 {
		t.Fatalf("a %v b %v", a.Bounds, b.Bounds)
	}
	if a.Bounds.Y != 390 { // centred in 800
		t.Fatalf("a not centred: %v", a.Bounds)
	}
	col := &Box{Node: Node{Children: []Widget{&Fixed{Node: Node{FixedW: 10, FixedH: 10}}}}, Axis: AxisColumn, Justify: AlignEnd, Style: Style{Padding: Uniform(20)}}
	u2, _ := newTestUI(col)
	u2.Layout()
	if got := col.Children[0].Base().Bounds; got.Bottom() != 780 || got.W != 1240 {
		t.Fatalf("column child %v", got)
	}
}

func TestButtonClickFocusAndKeyboard(t *testing.T) {
	clicks := 0
	b1 := NewButton("First", "", BtnPrimary, func() { clicks++ })
	b2 := NewButton("Second", "", BtnDefault, func() { clicks += 10 })
	u, h := newTestUI(HBox(8, b1, b2))
	u.Layout()
	p := Point{b1.Bounds.X + 5, b1.Bounds.Y + 5}
	u.Dispatch(&Event{Kind: MouseMove, Pos: p})
	if h.cursor != CursorHand {
		t.Fatalf("cursor %v", h.cursor)
	}
	u.Dispatch(&Event{Kind: MouseDown, Pos: p, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: p, Button: ButtonLeft})
	if clicks != 1 || u.Focus() != b1 {
		t.Fatalf("clicks %d focus %v", clicks, u.Focus())
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyTab})
	if u.Focus() != b2 {
		t.Fatal("Tab did not move to the second button")
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	if clicks != 11 {
		t.Fatalf("Enter: clicks %d", clicks)
	}
	// A press inside and a release outside is not a click.
	u.Dispatch(&Event{Kind: MouseDown, Pos: p, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{1000, 700}, Button: ButtonLeft})
	if clicks != 11 {
		t.Fatal("a release outside clicked")
	}
	c := &rec{}
	u.Paint(c)
	if c.clips != 0 {
		t.Fatalf("unbalanced clips: %d", c.clips)
	}
}

func TestTextFieldEditing(t *testing.T) {
	changes := 0
	f := NewTextField("Hostname or IP address", nil)
	f.OnChange = func(string) { changes++ }
	u, h := newTestUI(VBox(0, f))
	u.Layout()
	u.SetFocus(f)
	for _, r := range "192.0.2.1" {
		u.Dispatch(&Event{Kind: Char, Rune: r})
	}
	if f.Value != "192.0.2.1" || changes != 9 {
		t.Fatalf("value %q changes %d", f.Value, changes)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyBack, Mods: ModCtrl})
	if f.Value != "192.0.2." {
		t.Fatalf("Ctrl+Backspace: %q", f.Value)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyA, Mods: ModCtrl})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyC, Mods: ModCtrl})
	if h.clip != "192.0.2." {
		t.Fatalf("copy: %q", h.clip)
	}
	h.clip = "line1\nline2"
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyV, Mods: ModCtrl})
	if f.Value != "line1 line2" {
		t.Fatalf("paste: %q", f.Value)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyZ, Mods: ModCtrl})
	if f.Value != "192.0.2." {
		t.Fatalf("undo: %q", f.Value)
	}
}

func TestMenuOpensChoosesAndDismisses(t *testing.T) {
	chosen := ""
	var sel *Select
	sel = NewSelect([]Option{{Value: "a", Text: "Alpha"}, {Value: "b", Text: "Beta"}}, "a", func(v string) { chosen = v })
	u, _ := newTestUI(VBox(0, sel))
	u.Layout()
	u.SetFocus(sel)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowDown, Mods: ModAlt})
	if len(u.Overlays()) != 1 {
		t.Fatal("Alt+Down did not open the list")
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowDown})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	if chosen != "b" || len(u.Overlays()) != 0 {
		t.Fatalf("chosen %q overlays %d", chosen, len(u.Overlays()))
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowDown, Mods: ModAlt})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEscape})
	if len(u.Overlays()) != 0 || u.Focus() != sel {
		t.Fatal("Escape did not close the list and return focus")
	}
}

func TestDialogStaysOpenWhenADragEndsOutside(t *testing.T) {
	closed := 0
	field := NewTextField("", nil)
	d := NewDialog("Edit", field, NewButton("Cancel", "", BtnDefault, nil))
	d.OnClose = func() { closed++ }
	u, _ := newTestUI(VBox(0))
	d.Show(&u.Ctx)
	u.Layout()
	in := Point{field.Bounds.X + 3, field.Bounds.Y + 3}
	u.Dispatch(&Event{Kind: MouseDown, Pos: in, Button: ButtonLeft, Clicks: 1})
	u.Dispatch(&Event{Kind: MouseUp, Pos: Point{5, 5}, Button: ButtonLeft})
	if closed != 0 || len(u.Overlays()) != 1 {
		t.Fatal("a drag that ended outside closed the dialog")
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEscape})
	if closed != 1 || len(u.Overlays()) != 0 {
		t.Fatal("Escape did not close the dialog")
	}
}

func TestTableIsVirtualized(t *testing.T) {
	cells := 0
	tbl := NewTable([]Column{{Title: "Address", Mono: true}, {Title: "Time", Width: 80, Right: true}},
		func() int { return 1_000_000 }, func(r, c int) string { cells++; return "192.0.2.1" })
	u, _ := newTestUI(VBox(0, tbl))
	u.Layout()
	u.SetFocus(tbl)
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnd})
	if tbl.Selected != 999_999 {
		t.Fatalf("End selected %d", tbl.Selected)
	}
	u.Paint(&rec{})
	if cells > 100 {
		t.Fatalf("painted %d cells for one screen", cells)
	}
}

func TestTextAreaEditsLinesAndSubmits(t *testing.T) {
	submitted := 0
	a := NewTextArea("", nil)
	a.Mono = true
	a.OnSubmit = func() { submitted++ }
	u, h := newTestUI(VBox(0, a))
	a.SetValue("show run\r\nshow ver")
	u.Layout()
	u.SetFocus(a)
	if a.Value != "show run\nshow ver" || a.caret != len([]rune(a.Value)) {
		t.Fatalf("value %q caret %d", a.Value, a.caret)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter})
	for _, r := range "exit" {
		u.Dispatch(&Event{Kind: Char, Rune: r})
	}
	if a.Value != "show run\nshow ver\nexit" {
		t.Fatalf("typed %q", a.Value)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyArrowUp})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyHome})
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnd, Mods: ModShift})
	if a.Selected() != "show ver" {
		t.Fatalf("selected %q", a.Selected())
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyC, Mods: ModCtrl})
	if h.clip != "show ver" {
		t.Fatalf("copied %q", h.clip)
	}
	h.clip = "a\r\nb"
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyV, Mods: ModCtrl})
	if a.Value != "show run\na\nb\nexit" {
		t.Fatalf("paste %q", a.Value)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyZ, Mods: ModCtrl})
	if a.Value != "show run\nshow ver\nexit" {
		t.Fatalf("undo %q", a.Value)
	}
	u.Dispatch(&Event{Kind: KeyDown, Key: KeyEnter, Mods: ModCtrl})
	if submitted != 1 || strings.Count(a.Value, "\n") != 2 {
		t.Fatal("Ctrl+Enter")
	}
}

func TestTextAreaWrapsAndScrolls(t *testing.T) {
	a := NewTextArea("", nil)
	a.Rows = 3
	u, _ := newTestUI(VBox(0))
	a.SetValue(strings.Repeat("word ", 200))
	a.Layout(&u.Ctx, Rect{0, 0, 200, 80})
	if len(a.rows) < 20 {
		t.Fatalf("only %d rows", len(a.rows))
	}
	for _, r := range a.rows[:len(a.rows)-1] {
		if a.runes[r.end-1] != ' ' {
			t.Fatal("broke mid-word")
		}
	}
	if a.offset <= 0 {
		t.Fatal("did not scroll to the caret at the end")
	}
	c := &rec{}
	a.Paint(&u.Ctx, c)
	if c.clips != 0 {
		t.Fatal("unbalanced clips")
	}
}

type fill struct{ Fixed }

func (f *fill) Measure(_ *Ctx, avail Size) Size { return avail }

func TestRowNeverLaysOutNaNForChildrenThatFill(t *testing.T) {
	side := &Fixed{Node: Node{FixedW: 218, FixedH: 10}}
	f := &fill{}
	f.Grow = 1
	u, _ := newTestUI(&Box{Node: Node{Children: []Widget{side, f}}, Axis: AxisRow})
	u.Layout()
	if b := f.Bounds; math.IsNaN(b.W) || b.X != 218 || b.W != 1280-218 {
		t.Fatalf("fill at %v", b)
	}
}

type layered struct {
	rec
	stack []float64
}

func (l *layered) PushOpacity(a float64) { l.stack = append(l.stack, a) }
func (l *layered) PopOpacity()           { l.stack = l.stack[:len(l.stack)-1] }

func TestWithOpacityUsesTheLayerWhenThereIsOne(t *testing.T) {
	l := &layered{}
	seen := 0.0
	WithOpacity(l, 0.6, func() { seen = l.stack[len(l.stack)-1] })
	if seen != 0.6 || len(l.stack) != 0 {
		t.Fatalf("seen %v stack %v", seen, l.stack)
	}
	ran := false
	WithOpacity(&rec{}, 0.6, func() { ran = true })
	if !ran {
		t.Fatal("no fallback")
	}
}
