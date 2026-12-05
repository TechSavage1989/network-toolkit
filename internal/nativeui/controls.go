package nativeui

import (
	"math"
	"strings"
)

// Tone picks one of the theme's text colours.
type Tone int

const (
	ToneText Tone = iota
	ToneMuted
	ToneFaint
	ToneAccent
	ToneGood
	ToneWarn
	ToneBad
)

// Color returns the tone's colour in t.
func (tone Tone) Color(t Theme) Color {
	switch tone {
	case ToneMuted:
		return t.Muted
	case ToneFaint:
		return t.Faint
	case ToneAccent:
		return t.Accent
	case ToneGood:
		return t.Good
	case ToneWarn:
		return t.Warn
	case ToneBad:
		return t.Bad
	}
	return t.Text
}

// Label is text. With Wrap it breaks at spaces to its width (pre-wrap keeps
// line breaks); otherwise it is one line cut with an ellipsis.
type Label struct {
	Node
	Text   string
	Size   float64
	Weight int
	Mono   bool
	Tone   Tone
	// ColorFn overrides Tone.
	ColorFn func(x *Ctx) Color
	Wrap    bool
	// LineHeight is the CSS line-height factor (1.5 by default).
	LineHeight float64
	// Upper draws in capitals (text-transform:uppercase) with Spacing letter-spacing.
	Upper   bool
	Spacing float64
	lines   []string
}

// Text makes a label of size px in the muted/normal tone.
func Text(s string, size float64, weight int, tone Tone) *Label {
	return &Label{Text: s, Size: size, Weight: weight, Tone: tone}
}

func (l *Label) font(x *Ctx) Font {
	size := l.Size
	if size == 0 {
		size = 13
	}
	w := l.Weight
	if w == 0 {
		w = WeightNormal
	}
	if l.Mono {
		return x.Theme.MonoFont(size, w)
	}
	return x.Theme.SansFont(size, w)
}

func (l *Label) lh(f Font) float64 {
	if l.LineHeight > 0 {
		return f.Size * l.LineHeight
	}
	return LineHeight(f)
}

func (l *Label) shown() string {
	if l.Upper {
		return strings.ToUpper(l.Text)
	}
	return l.Text
}

func (l *Label) Measure(x *Ctx, avail Size) Size {
	f := l.font(x)
	if !l.Wrap {
		return Size{x.Measure(f, l.shown()).W + l.spacing(l.shown()), l.lh(f)}
	}
	w := avail.W
	if math.IsInf(w, 1) || w <= 0 {
		w = 100000
	}
	lines := wrapText(x, f, l.shown(), w)
	widest := 0.0
	for _, s := range lines {
		widest = math.Max(widest, x.Measure(f, s).W)
	}
	return Size{widest, l.lh(f) * float64(len(lines))}
}

func (l *Label) spacing(s string) float64 { return l.Spacing * float64(len([]rune(s))) }

func (l *Label) Layout(x *Ctx, r Rect) {
	l.Bounds = r
	if l.Wrap {
		l.lines = wrapText(x, l.font(x), l.shown(), r.W)
	}
}

func (l *Label) Paint(x *Ctx, c Canvas) {
	f := l.font(x)
	col := l.Tone.Color(x.Theme)
	if l.ColorFn != nil {
		col = l.ColorFn(x)
	}
	if l.Disabled {
		col = col.WithAlpha(0.45)
	}
	lh := l.lh(f)
	pad := (lh - c.MeasureText(f, "Ag").H) / 2
	if !l.Wrap {
		s := l.shown()
		if l.Spacing != 0 {
			px := l.Bounds.X
			for _, r := range s {
				c.Text(f, col, px, l.Bounds.Y+(l.Bounds.H-lh)/2+pad, string(r))
				px += c.MeasureText(f, string(r)).W + l.Spacing
			}
			return
		}
		c.Text(f, col, l.Bounds.X, l.Bounds.Y+(l.Bounds.H-lh)/2+pad, TextFits(c, f, s, l.Bounds.W+0.5))
		return
	}
	y := l.Bounds.Y
	for _, s := range l.lines {
		c.Text(f, col, l.Bounds.X, y+pad, s)
		y += lh
	}
}

func (l *Label) Event(*Ctx, *Event) bool { return false }

// wrapText breaks s into lines no wider than w (overflow-wrap:anywhere for long words).
func wrapText(x *Ctx, f Font, s string, w float64) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Split(para, " ")
		line := ""
		for _, word := range words {
			try := word
			if line != "" {
				try = line + " " + word
			}
			if x.Measure(f, try).W <= w || line == "" && x.Measure(f, word).W <= w {
				line = try
				continue
			}
			if line != "" {
				out = append(out, line)
			}
			line = ""
			for x.Measure(f, word).W > w && len([]rune(word)) > 1 {
				r := []rune(word)
				n := len(r) - 1
				for n > 1 && x.Measure(f, string(r[:n])).W > w {
					n--
				}
				out = append(out, string(r[:n]))
				word = string(r[n:])
			}
			line = word
		}
		out = append(out, line)
	}
	return out
}

// ButtonKind is the .btn variant.
type ButtonKind int

const (
	BtnDefault ButtonKind = iota
	BtnPrimary
	BtnGhost
	BtnDanger
)

// Button is .btn (with .small, .primary, .ghost, .danger and .selected).
type Button struct {
	Node
	Text  string
	Icon  string
	Kind  ButtonKind
	Small bool
	// Selected is the toggle's open look (.btn.selected, aria-pressed).
	Selected bool
	// IconOnly draws only the icon (the editor's icon toolbar).
	IconOnly bool
	OnClick  func()
	// Height overrides min-height (the target bar's 40 px buttons).
	Height float64
}

// NewButton makes a default button.
func NewButton(text, icon string, kind ButtonKind, onClick func()) *Button {
	b := &Button{Text: text, Icon: icon, Kind: kind, OnClick: onClick}
	b.Focusable, b.Cursor, b.Label = true, CursorHand, text
	return b
}

func (b *Button) font(x *Ctx) Font {
	if b.Small {
		return x.Theme.SansFont(11, WeightSemibold)
	}
	return x.Theme.SansFont(12, WeightSemibold)
}

func (b *Button) metrics() (padV, padH, minH, gap, icon float64) {
	if b.Small {
		return 5, 9, 29, 7, 15
	}
	h := 36.0
	if b.Height > 0 {
		h = b.Height
	}
	return 8, 12, h, 7, 18
}

func (b *Button) Measure(x *Ctx, _ Size) Size {
	padV, padH, minH, gap, icon := b.metrics()
	w := 2*padH + 2
	if b.Icon != "" {
		w += icon
	}
	if b.Text != "" && !b.IconOnly {
		if b.Icon != "" {
			w += gap
		}
		w += x.Measure(b.font(x), b.Text).W
	}
	h := math.Max(minH, LineHeight(b.font(x))+2*padV+2)
	if b.IconOnly {
		w = math.Max(w, h)
	}
	return Size{math.Ceil(w), h}
}

func (b *Button) Layout(_ *Ctx, r Rect) { b.Bounds = r }

func (b *Button) colors(x *Ctx) (bg, border, fg Color) {
	t := x.Theme
	hover := x.Hovered(b) && !b.Disabled
	bg, border, fg = t.Panel2, t.Border, t.Text
	switch b.Kind {
	case BtnPrimary:
		bg, border, fg = t.Accent, t.Accent, t.PrimaryText
		if hover {
			bg = bg.Brightness(1.08)
			border = border.Brightness(1.08)
		}
		return
	case BtnGhost:
		bg = Transparent
	case BtnDanger:
		fg = t.Bad
	}
	if b.Selected {
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
	}
	if hover {
		bg, border = t.Hover, t.Faint
	}
	return
}

func (b *Button) Paint(x *Ctx, c Canvas) {
	bg, border, fg := b.colors(x)
	if b.Disabled {
		bg, border, fg = bg.WithAlpha(0.45), border.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	r := b.Bounds
	c.FillRoundRect(r, 7, bg)
	c.StrokeRoundRect(r, 7, 1, border)
	_, _, _, gap, icon := b.metrics()
	f := b.font(x)
	content := 0.0
	if b.Icon != "" {
		content += icon
	}
	tw := 0.0
	if b.Text != "" && !b.IconOnly {
		tw = c.MeasureText(f, b.Text).W
		if b.Icon != "" {
			content += gap
		}
		content += tw
	}
	px := r.X + math.Max(1, (r.W-content)/2)
	if b.Icon != "" {
		Icon(c, b.Icon, Rect{px, r.Y + (r.H-icon)/2, icon, icon}, fg)
		px += icon + gap
	}
	if tw > 0 {
		avail := r.Right() - px - 1
		TextCentered(c, f, fg, px, r, TextFits(c, f, b.Text, avail))
	}
	if x.Focused(b) {
		focusRing(c, x, r, 7)
	}
}

func focusRing(c Canvas, x *Ctx, r Rect, rad float64) {
	c.StrokeRoundRect(Rect{r.X - 3, r.Y - 3, r.W + 6, r.H + 6}, rad+3, 2, x.Theme.Accent)
}

func (b *Button) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseDown:
		return e.Button == ButtonLeft
	case MouseUp:
		if e.Button == ButtonLeft && b.Bounds.Contains(e.Pos) && b.OnClick != nil {
			b.OnClick()
		}
		return true
	case KeyDown:
		if (e.Key == KeyEnter || e.Key == KeySpace) && b.OnClick != nil {
			b.OnClick()
			return true
		}
	}
	return false
}

// IconButton is .iconbtn: a 34 px square with an icon.
type IconButton struct {
	Node
	Icon     string
	Size     float64
	Plain    bool // no border/background until hovered (rail and footer buttons)
	Selected bool
	OnClick  func()
}

// NewIconButton makes an icon button with a tooltip and accessible name.
func NewIconButton(icon, label string, onClick func()) *IconButton {
	b := &IconButton{Icon: icon, OnClick: onClick}
	b.Focusable, b.Cursor, b.Label, b.Tooltip = true, CursorHand, label, label
	return b
}

func (b *IconButton) side() float64 {
	if b.Size > 0 {
		return b.Size
	}
	return 34
}
func (b *IconButton) Measure(*Ctx, Size) Size { return Size{b.side(), b.side()} }
func (b *IconButton) Layout(_ *Ctx, r Rect)   { b.Bounds = r }
func (b *IconButton) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	r := b.Bounds
	fg := t.Muted
	hover := x.Hovered(b) && !b.Disabled
	switch {
	case b.Selected:
		c.FillRoundRect(r, 7, t.AccentBg)
		fg = t.Accent
	case hover:
		c.FillRoundRect(r, 7, t.Hover)
		fg = t.Text
		if !b.Plain {
			c.StrokeRoundRect(r, 7, 1, t.Border)
		}
	case !b.Plain:
		c.FillRoundRect(r, 7, t.Panel)
		c.StrokeRoundRect(r, 7, 1, t.Border)
	}
	if b.Disabled {
		fg = fg.WithAlpha(0.45)
	}
	is := math.Min(18, r.W-14)
	Icon(c, b.Icon, Rect{r.X + (r.W-is)/2, r.Y + (r.H-is)/2, is, is}, fg)
	if x.Focused(b) {
		focusRing(c, x, r, 7)
	}
}
func (b *IconButton) Event(x *Ctx, e *Event) bool {
	return (&Button{OnClick: b.OnClick, Node: b.Node}).Event(x, e) || e.Kind == MouseDown
}

// Checkbox is a 16 px input[type=checkbox] with a label beside it.
type Checkbox struct {
	Node
	Text     string
	Checked  bool
	OnChange func(bool)
}

// NewCheckbox makes a checkbox.
func NewCheckbox(text string, checked bool, onChange func(bool)) *Checkbox {
	cb := &Checkbox{Text: text, Checked: checked, OnChange: onChange}
	cb.Focusable, cb.Cursor, cb.Label = true, CursorHand, text
	return cb
}

func (cb *Checkbox) Measure(x *Ctx, _ Size) Size {
	w := 16.0
	if cb.Text != "" {
		w += 9 + x.Measure(x.Theme.SansFont(12, WeightMedium), cb.Text).W
	}
	return Size{w, 20}
}
func (cb *Checkbox) Layout(_ *Ctx, r Rect) { cb.Bounds = r }
func (cb *Checkbox) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	box := Rect{cb.Bounds.X, cb.Bounds.Y + (cb.Bounds.H-16)/2, 16, 16}
	if cb.Checked {
		c.FillRoundRect(box, 3, t.Accent)
		Icon(c, "check", box.Inset(Uniform(1)), t.PrimaryText)
	} else {
		c.FillRoundRect(box, 3, t.Input)
		border := t.Faint
		if x.Hovered(cb) {
			border = t.Muted
		}
		c.StrokeRoundRect(box, 3, 1, border)
	}
	if cb.Text != "" {
		f := x.Theme.SansFont(12, WeightMedium)
		TextCentered(c, f, t.Text, box.Right()+9, cb.Bounds, cb.Text)
	}
	if x.Focused(cb) {
		focusRing(c, x, box, 3)
	}
}
func (cb *Checkbox) Event(x *Ctx, e *Event) bool {
	toggle := func() {
		cb.Checked = !cb.Checked
		if cb.OnChange != nil {
			cb.OnChange(cb.Checked)
		}
	}
	switch e.Kind {
	case MouseDown:
		return true
	case MouseUp:
		if cb.Bounds.Contains(e.Pos) {
			toggle()
		}
		return true
	case KeyDown:
		if e.Key == KeySpace {
			toggle()
			return true
		}
	}
	return false
}

// Separator is a 1 px line (border-bottom/top: 1px solid var(--line)).
func Separator(vertical bool) *Fixed {
	f := &Fixed{PaintFn: func(x *Ctx, c Canvas, r Rect) { c.FillRect(r, x.Theme.Line) }}
	if vertical {
		f.FixedW = 1
	} else {
		f.FixedH = 1
	}
	return f
}
