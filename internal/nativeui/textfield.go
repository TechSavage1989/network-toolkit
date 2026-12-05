package nativeui

import (
	"math"
	"strings"
	"time"
	"unicode"
)

// TextField is a one-line input (input with the page's border, radius 7,
// padding 9px 11px, accent border and ring on focus).
type TextField struct {
	Node
	Value       string
	Placeholder string
	Mono        bool
	Password    bool
	ReadOnly    bool
	// FontSize defaults to 13 (the page's input font).
	FontSize float64
	// Height overrides the default 38 px (the target bar's 40 px field).
	Height float64
	// Clear shows the in-field Clear button while there is text (input-clear.js).
	Clear bool
	// Compact is the Text Editor's small field (the Find window's inputs):
	// 27 px high, 6 px padding and radius, an accent border on focus and
	// no focus ring.
	Compact bool
	// Trailing keeps room at the right for a control drawn over the field
	// (a combobox's Show all choices button).
	Trailing float64
	// Invalid draws the border in the bad colour (aria-invalid=true).
	Invalid bool
	// Pad overrides the 12 px side padding (the colour picker's 7 px).
	Pad      float64
	OnChange func(string)
	OnEnter  func()

	runes  []rune
	caret  int
	anchor int
	scroll float64
	undo   []fieldState
	redo   []fieldState
	blink  bool
	cancel func()
	drag   bool
}

type fieldState struct {
	text   string
	caret  int
	anchor int
}

// NewTextField makes a field.
func NewTextField(placeholder string, onChange func(string)) *TextField {
	f := &TextField{Placeholder: placeholder, OnChange: onChange}
	f.Focusable, f.Cursor, f.Label = true, CursorText, placeholder
	return f
}

// SetValue replaces the text without calling OnChange.
// It also forgets the undo history, so text replaced or cleared this way
// (a secret after use) cannot come back with Ctrl+Z.
func (f *TextField) SetValue(s string) {
	f.Value = s
	f.runes = []rune(s)
	f.caret, f.anchor = len(f.runes), len(f.runes)
	f.undo, f.redo = nil, nil
}

func (f *TextField) sync() {
	if string(f.runes) != f.Value {
		f.runes = []rune(f.Value)
		if f.caret > len(f.runes) {
			f.caret = len(f.runes)
		}
		if f.anchor > len(f.runes) {
			f.anchor = len(f.runes)
		}
	}
}

func (f *TextField) font(x *Ctx) Font {
	size := f.FontSize
	if size == 0 {
		size = 13
	}
	if f.Mono {
		return x.Theme.MonoFont(size, WeightNormal)
	}
	return x.Theme.SansFont(size, WeightNormal)
}

func (f *TextField) height() float64 {
	if f.Height > 0 {
		return f.Height
	}
	if f.Compact {
		return 27
	}
	return 38
}

func (f *TextField) Measure(x *Ctx, avail Size) Size {
	w := 160.0
	if !math.IsInf(avail.W, 1) && avail.W > 0 {
		w = avail.W
	}
	return Size{w, f.height()}
}

func (f *TextField) Layout(_ *Ctx, r Rect) { f.Bounds = r }

func (f *TextField) shown() []rune {
	if f.Password {
		return []rune(strings.Repeat("•", len(f.runes)))
	}
	return f.runes
}

func (f *TextField) inner() Rect {
	pad := 12.0
	if f.Compact {
		pad = 6
	}
	if f.Pad > 0 {
		pad = f.Pad
	}
	r := f.Bounds.Inset(Sym(0, pad))
	r.W -= f.Trailing
	if f.Clear && len(f.runes) > 0 {
		r.W -= 24
	}
	return r
}

func (f *TextField) clearRect() Rect {
	return Rect{f.Bounds.Right() - 30 - f.Trailing, f.Bounds.Y + (f.Bounds.H-22)/2, 22, 22}
}

func (f *TextField) Paint(x *Ctx, c Canvas) {
	f.sync()
	t := x.Theme
	r := f.Bounds
	focused := x.Focused(f)
	border := t.Border
	rad := 7.0
	if f.Compact {
		rad = 6
	}
	if focused {
		border = t.Accent
		if !f.Compact {
			c.FillRoundRect(Rect{r.X - 2, r.Y - 2, r.W + 4, r.H + 4}, 9, Mix(t.Accent, 0.13, Transparent))
		}
	}
	if f.Invalid {
		border = t.Bad
	}
	c.FillRoundRect(r, rad, t.Input)
	c.StrokeRoundRect(r, rad, 1, border)
	fnt := f.font(x)
	in := f.inner()
	ty := r.Y + (r.H-c.MeasureText(fnt, "Ag").H)/2
	c.PushClip(in)
	defer c.PopClip()
	if len(f.runes) == 0 {
		if f.Placeholder != "" {
			c.Text(fnt, t.Faint, in.X, ty, f.Placeholder)
		}
	} else {
		s := f.shown()
		f.keepCaretVisible(c, fnt, in)
		if lo, hi := f.sel(); hi > lo && focused {
			x0 := in.X - f.scroll + c.MeasureText(fnt, string(s[:lo])).W
			x1 := in.X - f.scroll + c.MeasureText(fnt, string(s[:hi])).W
			c.FillRect(Rect{x0, ty, x1 - x0, c.MeasureText(fnt, "Ag").H}, Mix(t.Accent, 0.35, Transparent))
		}
		col := t.Text
		if f.Disabled {
			col = col.WithAlpha(0.45)
		}
		c.Text(fnt, col, in.X-f.scroll, ty, string(s))
	}
	if focused && !f.blink && !f.ReadOnly {
		cx := in.X - f.scroll + c.MeasureText(fnt, string(f.shown()[:f.caret])).W
		c.FillRect(Rect{math.Round(cx), ty, 1, c.MeasureText(fnt, "Ag").H}, t.Text)
	}
	if f.Clear && len(f.runes) > 0 {
		c.PopClip()
		cr := f.clearRect()
		col := t.Faint
		if x.Hovered(f) {
			col = t.Muted
		}
		Icon(c, "close", cr.Inset(Uniform(5)), col)
		c.PushClip(in)
	}
}

func (f *TextField) keepCaretVisible(c Canvas, fnt Font, in Rect) {
	cx := c.MeasureText(fnt, string(f.shown()[:f.caret])).W
	if cx-f.scroll > in.W-2 {
		f.scroll = cx - in.W + 2
	}
	if cx-f.scroll < 0 {
		f.scroll = cx
	}
	total := c.MeasureText(fnt, string(f.shown())).W
	if total-f.scroll < in.W-2 {
		f.scroll = math.Max(0, total-in.W+2)
	}
}

func (f *TextField) sel() (int, int) {
	if f.caret < f.anchor {
		return f.caret, f.anchor
	}
	return f.anchor, f.caret
}

// Selected returns the selected text.
func (f *TextField) Selected() string {
	lo, hi := f.sel()
	return string(f.runes[lo:hi])
}

func (f *TextField) indexAt(x *Ctx, px float64) int {
	in := f.inner()
	fnt := f.font(x)
	s := f.shown()
	target := px - in.X + f.scroll
	best, bestD := 0, math.Inf(1)
	for i := 0; i <= len(s); i++ {
		d := math.Abs(x.Measure(fnt, string(s[:i])).W - target)
		if d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

func (f *TextField) push() {
	if f.Password {
		// A password field keeps no copies of what was typed.
		f.undo, f.redo = nil, nil
		return
	}
	f.undo = append(f.undo, fieldState{string(f.runes), f.caret, f.anchor})
	if len(f.undo) > 100 {
		f.undo = f.undo[1:]
	}
	f.redo = nil
}

func (f *TextField) changed() {
	f.Value = string(f.runes)
	if f.OnChange != nil {
		f.OnChange(f.Value)
	}
}

func (f *TextField) insert(s string) {
	if f.ReadOnly {
		return
	}
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	f.push()
	lo, hi := f.sel()
	ins := []rune(s)
	out := make([]rune, 0, len(f.runes)-(hi-lo)+len(ins))
	out = append(out, f.runes[:lo]...)
	out = append(out, ins...)
	out = append(out, f.runes[hi:]...)
	f.runes = out
	f.caret = lo + len(ins)
	f.anchor = f.caret
	f.changed()
}

func (f *TextField) restartBlink(x *Ctx) {
	f.blink = false
	if f.cancel != nil {
		f.cancel()
	}
	if x.Host == nil {
		return
	}
	var tick func()
	tick = func() {
		if !x.Focused(f) {
			f.blink = false
			return
		}
		f.blink = !f.blink
		x.Invalidate()
		f.cancel = x.Host.After(530*time.Millisecond, tick)
	}
	f.cancel = x.Host.After(530*time.Millisecond, tick)
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func (f *TextField) wordLeft(i int) int {
	for i > 0 && !isWord(f.runes[i-1]) {
		i--
	}
	for i > 0 && isWord(f.runes[i-1]) {
		i--
	}
	return i
}

func (f *TextField) wordRight(i int) int {
	n := len(f.runes)
	for i < n && !isWord(f.runes[i]) {
		i++
	}
	for i < n && isWord(f.runes[i]) {
		i++
	}
	return i
}

func (f *TextField) Event(x *Ctx, e *Event) bool {
	f.sync()
	switch e.Kind {
	case FocusIn:
		f.restartBlink(x)
		return true
	case FocusOut:
		if f.cancel != nil {
			f.cancel()
			f.cancel = nil
		}
		f.anchor = f.caret
		return true
	case MouseDown:
		if e.Button != ButtonLeft {
			return true
		}
		if f.Clear && len(f.runes) > 0 && f.clearRect().Contains(e.Pos) {
			f.caret, f.anchor = 0, len(f.runes)
			f.insert("")
			return true
		}
		i := f.indexAt(x, e.Pos.X)
		switch {
		case e.Clicks >= 3:
			f.anchor, f.caret = 0, len(f.runes)
		case e.Clicks == 2:
			f.anchor, f.caret = f.wordLeft(i), f.wordRight(i)
		case e.Shift():
			f.caret = i
		default:
			f.caret, f.anchor = i, i
		}
		f.drag = e.Clicks < 2
		f.restartBlink(x)
		return true
	case MouseMove:
		if f.drag && x.Pressed(f) {
			f.caret = f.indexAt(x, e.Pos.X)
		}
		return true
	case MouseUp:
		f.drag = false
		return true
	case Char:
		if e.Rune >= 0x20 && e.Rune != 0x7f && !e.Ctrl() {
			f.insert(string(e.Rune))
			f.restartBlink(x)
			return true
		}
		return false
	case KeyDown:
		return f.key(x, e)
	}
	return false
}

func (f *TextField) key(x *Ctx, e *Event) bool {
	move := func(i int) {
		f.caret = clampInt(i, 0, len(f.runes))
		if !e.Shift() {
			f.anchor = f.caret
		}
		f.restartBlink(x)
	}
	lo, hi := f.sel()
	switch e.Key {
	case KeyArrowLeft:
		if !e.Shift() && hi > lo {
			move(lo)
		} else if e.Ctrl() {
			move(f.wordLeft(f.caret))
		} else {
			move(f.caret - 1)
		}
	case KeyArrowRight:
		if !e.Shift() && hi > lo {
			move(hi)
		} else if e.Ctrl() {
			move(f.wordRight(f.caret))
		} else {
			move(f.caret + 1)
		}
	case KeyHome:
		move(0)
	case KeyEnd:
		move(len(f.runes))
	case KeyBack:
		if hi == lo {
			if f.caret == 0 {
				return true
			}
			if e.Ctrl() {
				f.anchor = f.wordLeft(f.caret)
			} else {
				f.anchor = f.caret - 1
			}
		}
		f.insert("")
	case KeyDelete:
		if hi == lo {
			if f.caret == len(f.runes) {
				return true
			}
			if e.Ctrl() {
				f.anchor = f.wordRight(f.caret)
			} else {
				f.anchor = f.caret + 1
			}
		}
		f.insert("")
	case KeyEnter:
		if f.OnEnter != nil {
			f.OnEnter()
			return true
		}
		return false
	case KeyA:
		if !e.Ctrl() {
			return false
		}
		f.anchor, f.caret = 0, len(f.runes)
	case KeyC, KeyX:
		if !e.Ctrl() {
			return false
		}
		if hi > lo && !f.Password && x.Host != nil {
			x.Host.SetClipboardText(f.Selected())
			if e.Key == KeyX {
				f.insert("")
			}
		}
	case KeyV:
		if !e.Ctrl() {
			return false
		}
		if x.Host != nil {
			if s, ok := x.Host.ClipboardText(); ok {
				f.insert(s)
			}
		}
	case KeyZ, KeyY:
		if !e.Ctrl() {
			return false
		}
		from, to := &f.undo, &f.redo
		if e.Key == KeyY || e.Shift() {
			from, to = &f.redo, &f.undo
		}
		if len(*from) == 0 {
			return true
		}
		st := (*from)[len(*from)-1]
		*from = (*from)[:len(*from)-1]
		*to = append(*to, fieldState{string(f.runes), f.caret, f.anchor})
		f.runes, f.caret, f.anchor = []rune(st.text), st.caret, st.anchor
		f.changed()
	default:
		return false
	}
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Field is .field: a small label above a control, with an optional hint.
func Field(label string, control Widget, hint string) *Box {
	l := Text(label, 11, WeightMedium, ToneMuted)
	b := VBox(6, l, control)
	if hint != "" {
		b.Children = append(b.Children, Text(hint, 10, WeightNormal, ToneFaint))
	}
	return b
}

// SelectAll selects the whole text (a field opened with its last value).
func (f *TextField) SelectAll() {
	f.sync()
	f.anchor, f.caret = 0, len(f.runes)
}

// Caret is the caret's position in characters.
func (f *TextField) Caret() int {
	f.sync()
	return f.caret
}

// Insert replaces the selection with s as if it were typed (one undo step,
// OnChange called), leaving the caret back characters before its end.
func (f *TextField) Insert(s string, back int) {
	f.sync()
	f.insert(s)
	f.caret = max(0, f.caret-back)
	f.anchor = f.caret
}
