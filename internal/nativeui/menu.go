package nativeui

import (
	"math"
	"strings"
)

// MenuItem is one row of a menu or dropdown list.
type MenuItem struct {
	Text     string
	Icon     string
	Hint     string // shortcut or description at the right
	Checked  bool
	Disabled bool
	Divider  bool // a separator line instead of an item
	// Header is a group label (<optgroup label>): 10 px uppercase muted
	// text that cannot be chosen.
	Header bool
	// Sub is a second, muted mono line under Text (the entry menu's
	// .connection-destination); Title makes the item the menu's heading
	// (.context-heading: bold Text over muted Sub), which cannot be chosen.
	Sub    string
	Title  bool
	Action func()
}

// menuItemH is an item's row height.
func menuItemH(it MenuItem) float64 {
	switch {
	case it.Divider:
		return 9
	case it.Header:
		return menuHeaderH
	case it.Title:
		return 44
	case it.Sub != "":
		return 46
	}
	return menuRowH
}

// Menu is a popup list (.ntk-picker, context and toolbar menus).
type Menu struct {
	Node
	Items   []MenuItem
	Active  int
	MinW    float64
	onClose func()
	scroll  float64
}

const menuRowH = 30

// menuHeaderH is an optgroup label row: 6 px above, 2 px below a 10 px line.
const menuHeaderH = 22

func (m *Menu) Measure(x *Ctx, _ Size) Size {
	f := x.Theme.SansFont(12, WeightNormal)
	w := m.MinW
	h := 8.0
	for _, it := range m.Items {
		if it.Divider {
			h += 9
			continue
		}
		if it.Header {
			h += menuHeaderH
			w = math.Max(w, 20+x.Measure(x.Theme.SansFont(10, WeightBold), strings.ToUpper(it.Text)).W+float64(len([]rune(it.Text)))*0.4)
			continue
		}
		iw := 24 + x.Measure(f, it.Text).W + 24
		if it.Sub != "" {
			iw = math.Max(iw, 24+x.Measure(x.Theme.MonoFont(10, WeightNormal), it.Sub).W+24)
		}
		if it.Icon != "" || it.Checked {
			iw += 24
		}
		if it.Hint != "" {
			iw += 24 + x.Measure(x.Theme.SansFont(11, WeightNormal), it.Hint).W
		}
		w = math.Max(w, iw)
		h += menuItemH(it)
	}
	return Size{math.Ceil(w), h}
}

func (m *Menu) Layout(_ *Ctx, r Rect) { m.Bounds = r }

func (m *Menu) rows() []Rect {
	out := make([]Rect, len(m.Items))
	y := m.Bounds.Y + 4 - m.scroll
	for i, it := range m.Items {
		h := menuItemH(it)
		out[i] = Rect{m.Bounds.X + 4, y, m.Bounds.W - 8, h}
		y += h
	}
	return out
}

func (m *Menu) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	r := m.Bounds
	c.FillRoundRect(Rect{r.X, r.Y + 4, r.W, r.H}, 9, Hex("#00000033"))
	c.FillRoundRect(r, 9, t.Panel)
	c.StrokeRoundRect(r, 9, 1, t.Border)
	c.PushClip(r.Inset(Uniform(1)))
	defer c.PopClip()
	f := t.SansFont(12, WeightNormal)
	hf := t.SansFont(11, WeightNormal)
	for i, row := range m.rows() {
		it := m.Items[i]
		if it.Divider {
			c.FillRect(Rect{row.X + 4, row.Y + 4, row.W - 8, 1}, t.Line)
			continue
		}
		if it.Header {
			paintMenuHeader(c, t, row, it.Text)
			continue
		}
		if it.Title {
			c.Text(t.SansFont(12, WeightBold), t.Text, row.X+10, row.Y+8, it.Text)
			c.Text(t.SansFont(10, WeightNormal), t.Muted, row.X+10, row.Y+26, it.Sub)
			continue
		}
		fg := t.Text
		if i == m.Active && !it.Disabled {
			c.FillRoundRect(row, 6, t.Hover)
		}
		if it.Disabled {
			fg = fg.WithAlpha(0.45)
		}
		px := row.X + 10
		if it.Checked {
			Icon(c, "check", Rect{px, row.Y + 7, 16, 16}, t.Accent)
			px += 24
		} else if it.Icon != "" {
			Icon(c, it.Icon, Rect{px, row.Y + 7, 16, 16}, t.Muted)
			px += 24
		}
		if it.Sub != "" {
			c.Text(f, fg, px, row.Y+7, it.Text)
			sub := t.Muted
			if it.Disabled {
				sub = sub.WithAlpha(0.45)
			}
			c.Text(t.MonoFont(10, WeightNormal), sub, px, row.Y+25, it.Sub)
		} else {
			TextCentered(c, f, fg, px, row, it.Text)
		}
		if it.Hint != "" {
			hw := c.MeasureText(hf, it.Hint).W
			TextCentered(c, hf, t.Faint, row.Right()-10-hw, row, it.Hint)
		}
	}
}

func (m *Menu) indexAt(p Point) int {
	for i, r := range m.rows() {
		if r.Contains(p) && !m.Items[i].Divider && !m.Items[i].Header && !m.Items[i].Title {
			return i
		}
	}
	return -1
}

func (m *Menu) step(d int) {
	n := len(m.Items)
	for k := 0; k < n; k++ {
		m.Active = (m.Active + d + n) % n
		if it := m.Items[m.Active]; !it.Divider && !it.Header && !it.Title && !it.Disabled {
			return
		}
	}
}

func (m *Menu) choose(i int) {
	if i < 0 || i >= len(m.Items) || m.Items[i].Disabled || m.Items[i].Divider || m.Items[i].Header || m.Items[i].Title {
		return
	}
	if m.onClose != nil {
		m.onClose()
	}
	if m.Items[i].Action != nil {
		m.Items[i].Action()
	}
}

func (m *Menu) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseMove:
		if i := m.indexAt(e.Pos); i >= 0 {
			m.Active = i
		}
		return true
	case MouseDown:
		return true
	case MouseUp:
		if i := m.indexAt(e.Pos); i >= 0 {
			m.choose(i)
		}
		return true
	case MouseWheel:
		return true
	case KeyDown:
		switch e.Key {
		case KeyArrowDown:
			m.step(1)
		case KeyArrowUp:
			m.step(-1)
		case KeyHome:
			m.Active = -1
			m.step(1)
		case KeyEnd:
			m.Active = len(m.Items)
			m.step(-1)
		case KeyEnter, KeySpace:
			m.choose(m.Active)
		default:
			return false
		}
		return true
	}
	return false
}

// OpenMenu shows items below (or above, when there is no room) anchor.
func OpenMenu(x *Ctx, anchor Rect, items []MenuItem, minW float64) {
	m := &Menu{Items: items, Active: -1, MinW: minW}
	m.Focusable = true
	var o *Overlay
	o = &Overlay{Widget: m}
	close := func() { x.UI.CloseOverlay(o) }
	m.onClose = close
	o.Dismiss = close
	o.Place = func(x *Ctx, win Rect) Rect {
		s := m.Measure(x, Size{win.W, win.H})
		s.W = math.Max(s.W, anchor.W)
		r := Rect{anchor.X, anchor.Bottom() + 4, s.W, s.H}
		if r.Bottom() > win.H-8 && anchor.Y-s.H-4 >= 8 {
			r.Y = anchor.Y - s.H - 4
		}
		if r.Bottom() > win.H-8 {
			r.H = win.H - 8 - r.Y
		}
		if r.Right() > win.W-8 {
			r.X = math.Max(8, win.W-8-r.W)
		}
		return r
	}
	x.UI.Open(o)
	x.UI.SetFocus(m)
}

// paintMenuHeader draws an optgroup label (dropdowns.css: padding 6px 10px
// 2px, 10 px, weight 650, letter-spacing .04em, uppercase, muted).
func paintMenuHeader(c Canvas, t Theme, row Rect, text string) {
	f := t.SansFont(10, WeightBold)
	px := row.X + 10
	for _, r := range strings.ToUpper(text) {
		s := string(r)
		c.Text(f, t.Muted, px, row.Y+6, s)
		px += c.MeasureText(f, s).W + 0.4
	}
}
