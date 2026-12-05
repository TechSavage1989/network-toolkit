package nativeui

import "math"

// Option is one choice of a Select.
type Option struct {
	Value string
	Text  string
	// Group is the <optgroup label> the option belongs to; consecutive
	// options with the same Group share one header in the open list.
	Group string
}

// Select is a closed <select> that opens the app-coloured list (.ntk-picker).
type Select struct {
	Node
	Options []Option
	Value   string
	Small   bool
	// Compact is the Text Editor options row's select: 26 px high, 6 px
	// radius, 11 px text at 6 px and a 12 px arrow (set FixedW for the width).
	Compact bool
	// Mono shows the chosen value in the monospace font (the subnet prefix).
	Mono bool
	// Height, when set, replaces the 38 px height and keeps the 13 px text
	// (the local network page's 31 px fields).
	Height   float64
	OnChange func(string)
}

// NewSelect makes a select.
func NewSelect(options []Option, value string, onChange func(string)) *Select {
	s := &Select{Options: options, Value: value, OnChange: onChange}
	s.Focusable, s.Cursor = true, CursorHand
	return s
}

func (s *Select) text() string {
	for _, o := range s.Options {
		if o.Value == s.Value {
			return o.Text
		}
	}
	return ""
}

func (s *Select) font(x *Ctx) Font {
	if s.Mono {
		return x.Theme.MonoFont(onSize(s.Small || s.Compact), WeightNormal)
	}
	if s.Small || s.Compact {
		return x.Theme.SansFont(11, WeightNormal)
	}
	return x.Theme.SansFont(13, WeightNormal)
}

func (s *Select) Measure(x *Ctx, avail Size) Size {
	w := 0.0
	for _, o := range s.Options {
		w = math.Max(w, x.Measure(s.font(x), o.Text).W)
	}
	h := 38.0
	if s.Small {
		h = 30
	}
	if s.Height > 0 {
		h = s.Height
	}
	if s.Compact {
		return Size{math.Ceil(w) + 6 + 20, 26}
	}
	return Size{math.Ceil(w) + 22 + 28, h}
}

func (s *Select) Layout(_ *Ctx, r Rect) { s.Bounds = r }

func (s *Select) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	r := s.Bounds
	border := t.Border
	if s.Compact {
		s.paintCompact(x, c)
		return
	}
	if x.Focused(s) {
		border = t.Accent
		c.FillRoundRect(Rect{r.X - 2, r.Y - 2, r.W + 4, r.H + 4}, 9, Mix(t.Accent, 0.13, Transparent))
	}
	c.FillRoundRect(r, 7, t.Input)
	c.StrokeRoundRect(r, 7, 1, border)
	f := s.font(x)
	col := t.Text
	if s.Disabled {
		col = col.WithAlpha(0.45)
	}
	TextCentered(c, f, col, r.X+11, r, TextFits(c, f, s.text(), r.W-11-28))
	Icon(c, "arrowdown", Rect{r.Right() - 24, r.Y + (r.H-14)/2, 14, 14}, t.Muted)
}

func (s *Select) paintCompact(x *Ctx, c Canvas) {
	t := x.Theme
	r := s.Bounds
	border := t.Border
	if x.Focused(s) {
		border = t.Accent
	}
	c.FillRoundRect(r, 6, t.Input)
	c.StrokeRoundRect(r, 6, 1, border)
	f := s.font(x)
	col := t.Text
	if s.Disabled {
		col = col.WithAlpha(0.45)
	}
	TextCentered(c, f, col, r.X+6, r, TextFits(c, f, s.text(), r.W-6-20))
	Icon(c, "arrowdown", Rect{r.Right() - 18, r.Y + (r.H-12)/2, 12, 12}, col)
}

func (s *Select) open(x *Ctx) {
	items := make([]MenuItem, 0, len(s.Options))
	active, group := 0, ""
	for _, o := range s.Options {
		o := o
		if o.Group != group {
			group = o.Group
			if group != "" {
				items = append(items, MenuItem{Text: group, Header: true})
			}
		}
		if o.Value == s.Value {
			active = len(items)
		}
		items = append(items, MenuItem{Text: o.Text, Checked: o.Value == s.Value, Action: func() { s.set(o.Value) }})
	}
	OpenMenu(x, s.Bounds, items, s.Bounds.W)
	if top := x.UI.top(); top != nil {
		if m, ok := top.Widget.(*Menu); ok {
			m.Active = active
		}
		prev := top.Dismiss
		top.Dismiss = func() { prev(); x.Focus(s) }
	}
}

func (s *Select) set(v string) {
	if v == s.Value {
		return
	}
	s.Value = v
	if s.OnChange != nil {
		s.OnChange(v)
	}
}

func (s *Select) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseDown:
		return true
	case MouseUp:
		if s.Bounds.Contains(e.Pos) {
			s.open(x)
		}
		return true
	case KeyDown:
		idx := -1
		for i, o := range s.Options {
			if o.Value == s.Value {
				idx = i
			}
		}
		switch e.Key {
		case KeyArrowDown:
			if e.Alt() {
				s.open(x)
			} else if idx+1 < len(s.Options) {
				s.set(s.Options[idx+1].Value)
			}
		case KeyArrowUp:
			if idx > 0 {
				s.set(s.Options[idx-1].Value)
			}
		case KeyEnter, KeySpace, KeyF4: // F4 opens, as Windows lists do
			s.open(x)
		default:
			return false
		}
		return true
	}
	return false
}

// Tab is one tab of a Tabs row.
type Tab struct {
	ID   string
	Text string
	Icon string
}

// Tabs is the .tabs row (.tab, .tab.active).
type Tabs struct {
	Node
	Items    []Tab
	Active   string
	OnSelect func(id string)
	rects    []Rect
}

// NewTabs makes a tab row.
func NewTabs(items []Tab, active string, onSelect func(string)) *Tabs {
	t := &Tabs{Items: items, Active: active, OnSelect: onSelect}
	t.Focusable = true
	return t
}

func (t *Tabs) tabW(x *Ctx, it Tab) float64 {
	f := x.Theme.SansFont(11, WeightBold)
	w := 22 + x.Measure(f, it.Text).W
	if it.Icon != "" {
		w += 22
	}
	return math.Ceil(w)
}

func (t *Tabs) Measure(x *Ctx, avail Size) Size {
	w := 0.0
	for _, it := range t.Items {
		w += t.tabW(x, it) + 3
	}
	return Size{w, 31 + 9 + 1}
}

func (t *Tabs) Layout(x *Ctx, r Rect) {
	t.Bounds = r
	t.rects = t.rects[:0]
	px, py := r.X, r.Y
	for _, it := range t.Items {
		w := t.tabW(x, it)
		if px > r.X && px+w > r.Right() {
			px, py = r.X, py+34
		}
		t.rects = append(t.rects, Rect{px, py, w, 31})
		px += w + 3
	}
}

func (t *Tabs) Paint(x *Ctx, c Canvas) {
	th := x.Theme
	c.FillRect(Rect{t.Bounds.X, t.Bounds.Bottom() - 1, t.Bounds.W, 1}, th.Border)
	for i, it := range t.Items {
		r := t.rects[i]
		active := it.ID == t.Active
		fg := th.Muted
		f := th.SansFont(11, WeightNormal)
		switch {
		case active:
			c.FillRoundRect(r, 6, th.AccentBg)
			fg, f = th.Accent, th.SansFont(11, WeightBold)
		case x.Hovered(t) && r.Contains(x.UI.pointer()):
			c.FillRoundRect(r, 6, th.Hover)
		}
		px := r.X + 11
		if it.Icon != "" {
			Icon(c, it.Icon, Rect{px, r.Y + 8, 15, 15}, fg)
			px += 22
		}
		TextCentered(c, f, fg, px, r, it.Text)
		if active && x.FocusVisible(t) {
			focusRing(c, x, r, 6)
		}
	}
}

func (t *Tabs) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseMove:
		return true
	case MouseDown:
		for i, r := range t.rects {
			if r.Contains(e.Pos) {
				t.selectIdx(i)
				return true
			}
		}
		return true
	case KeyDown:
		idx := 0
		for i, it := range t.Items {
			if it.ID == t.Active {
				idx = i
			}
		}
		switch e.Key {
		case KeyArrowRight:
			t.selectIdx((idx + 1) % len(t.Items))
		case KeyArrowLeft:
			t.selectIdx((idx - 1 + len(t.Items)) % len(t.Items))
		default:
			return false
		}
		return true
	}
	return false
}

func (t *Tabs) selectIdx(i int) {
	if i < 0 || i >= len(t.Items) {
		return
	}
	t.Active = t.Items[i].ID
	if t.OnSelect != nil {
		t.OnSelect(t.Active)
	}
}

func onSize(small bool) float64 {
	if small {
		return 11
	}
	return 13
}
