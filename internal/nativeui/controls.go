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
	// BtnInverse is the colour picker's Apply: text-coloured background
	// with panel-coloured text and no hover change.
	BtnInverse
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
	// Compact is the Text Editor toolbar's button (editorToolButton): 28 px
	// high with 4 px 8 px padding, a 16 px icon, 11 px text and a 6 px
	// radius; IconOnly makes it 34 px wide.
	Compact bool
	// Chevron adds the 14 px down arrow after the text (More ▾).
	Chevron bool
	// MutedText draws an idle ghost button's text muted (the editor's More).
	MutedText bool
	// FontSize overrides the text size (the sidebar's 12 px Search).
	FontSize float64
}

// NewButton makes a default button.
func NewButton(text, icon string, kind ButtonKind, onClick func()) *Button {
	b := &Button{Text: text, Icon: icon, Kind: kind, OnClick: onClick}
	b.Focusable, b.Cursor, b.Label = true, CursorHand, text
	return b
}

func (b *Button) font(x *Ctx) Font {
	if b.FontSize > 0 {
		return x.Theme.SansFont(b.FontSize, WeightSemibold)
	}
	if b.Small || b.Compact {
		return x.Theme.SansFont(11, WeightSemibold)
	}
	return x.Theme.SansFont(12, WeightSemibold)
}

func (b *Button) metrics() (padV, padH, minH, gap, icon float64) {
	if b.Compact {
		return 4, 8, 28, 6, 16
	}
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
	if b.Chevron {
		w += 5 + 14
	}
	h := math.Max(minH, LineHeight(b.font(x))+2*padV+2)
	if b.Compact {
		h = minH
		if b.IconOnly {
			w = 34
		}
	}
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
	case BtnInverse:
		return t.Text, t.Text, t.Panel
	case BtnGhost:
		bg = Transparent
		if b.MutedText {
			fg = t.Muted
		}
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
	rad := 7.0
	if b.Compact {
		rad = 6
	}
	c.FillRoundRect(r, rad, bg)
	c.StrokeRoundRect(r, rad, 1, border)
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
	if b.Chevron {
		content += 5 + 14
	}
	px := r.X + math.Max(1, (r.W-content)/2)
	if b.Icon != "" {
		Icon(c, b.Icon, Rect{px, r.Y + (r.H-icon)/2, icon, icon}, fg)
		px += icon + gap
	}
	if tw > 0 {
		avail := r.Right() - px - 1
		if b.Chevron {
			avail -= 5 + 14
		}
		TextCentered(c, f, fg, px, r, TextFits(c, f, b.Text, avail))
		px += math.Min(tw, avail)
	}
	if b.Chevron {
		Icon(c, "arrowdown", Rect{px + 5, r.Y + (r.H-14)/2, 14, 14}, fg)
	}
	if x.FocusVisible(b) {
		focusRing(c, x, r, rad)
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
	// Glyph draws text in place of the icon (the sidebar's ? help button).
	Glyph string
	// Path draws this SVG path (24-unit box, 1.8 stroke) in place of a named
	// icon (panel-controls.js's chevrons).
	Path string
	// Radius overrides the 7 px corner (.app-utility-actions .iconbtn: 6).
	Radius  float64
	OnClick func()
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
	rad := b.Radius
	if rad <= 0 {
		rad = 7
	}
	fg := t.Muted
	hover := x.Hovered(b) && !b.Disabled
	switch {
	case b.Selected:
		c.FillRoundRect(r, rad, t.AccentBg)
		fg = t.Accent
	case hover:
		c.FillRoundRect(r, rad, t.Hover)
		fg = t.Text
		if !b.Plain {
			c.StrokeRoundRect(r, rad, 1, t.Border)
		}
	case !b.Plain:
		c.FillRoundRect(r, rad, t.Panel)
		c.StrokeRoundRect(r, rad, 1, t.Border)
	}
	if b.Disabled {
		fg = fg.WithAlpha(0.45)
	}
	is := math.Min(18, r.W-14)
	if b.Glyph != "" {
		f := t.SansFont(13, WeightSemibold)
		w := c.MeasureText(f, b.Glyph).W
		c.Text(f, fg, r.X+(r.W-w)/2, r.Y+(r.H-LineHeight(f))/2, b.Glyph)
	} else if b.Path != "" {
		DrawIcon(c, b.Path, Rect{r.X + (r.W-is)/2, r.Y + (r.H-is)/2, is, is}, fg, 1.8)
	} else {
		Icon(c, b.Icon, Rect{r.X + (r.W-is)/2, r.Y + (r.H-is)/2, is, is}, fg)
	}
	if x.FocusVisible(b) {
		focusRing(c, x, r, rad)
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
	// Compact is a 14 px box with a 5 px gap and a 10 px muted label in a
	// 26 px row (the Text Editor's options row).
	Compact bool
	// FontSize overrides the label size; with Compact the label then uses
	// the text colour (the Find window's 12 px options).
	FontSize float64
}

// NewCheckbox makes a checkbox.
func NewCheckbox(text string, checked bool, onChange func(bool)) *Checkbox {
	cb := &Checkbox{Text: text, Checked: checked, OnChange: onChange}
	cb.Focusable, cb.Cursor, cb.Label = true, CursorHand, text
	return cb
}

// look is the box side, the gap, the label font and colour and the row height.
func (cb *Checkbox) look(x *Ctx) (side, gap float64, f Font, col Color, h float64) {
	if cb.Compact {
		if cb.FontSize > 0 {
			return 14, 5, x.Theme.SansFont(cb.FontSize, WeightNormal), x.Theme.Text, math.Max(20, cb.FontSize*1.6)
		}
		return 14, 5, x.Theme.SansFont(10, WeightNormal), x.Theme.Muted, 26
	}
	size := 12.0
	if cb.FontSize > 0 {
		size = cb.FontSize
	}
	return 16, 9, x.Theme.SansFont(size, WeightMedium), x.Theme.Text, 20
}

func (cb *Checkbox) Measure(x *Ctx, _ Size) Size {
	side, gap, f, _, h := cb.look(x)
	w := side
	if cb.Text != "" {
		w += gap + x.Measure(f, cb.Text).W
	}
	return Size{math.Ceil(w), h}
}
func (cb *Checkbox) Layout(_ *Ctx, r Rect) { cb.Bounds = r }
func (cb *Checkbox) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	side, gap, f, col, _ := cb.look(x)
	box := Rect{cb.Bounds.X, cb.Bounds.Y + (cb.Bounds.H-side)/2, side, side}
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
		if cb.Disabled {
			col = col.WithAlpha(0.45)
		}
		TextCentered(c, f, col, box.Right()+gap, cb.Bounds, cb.Text)
	}
	if x.FocusVisible(cb) {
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
