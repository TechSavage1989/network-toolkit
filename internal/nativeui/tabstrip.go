package nativeui

import "math"

// StripTab is one tab of a TabStrip.
type StripTab struct {
	Name  string
	Dirty bool // the unsaved dot
	Tip   string
}

// TabStrip is the document tab strip (.nt-editor-tabs, ux-tab-strip.css):
// 40 px on the sidebar colour with 4 px 8 px padding, rounded 30 px tabs
// (icon, unsaved dot, name, "⋯" and ×) and the dashed "+" button. Tabs are
// read from Items on every paint; the callbacks act on an index.
type TabStrip struct {
	Node
	Items  func() []StripTab
	Active func() int
	// Icon is drawn before each name ("file"; "" for none).
	Icon string
	// NoMenu hides the "⋯" button; NoNew hides "+".
	NoMenu, NoNew bool
	OnSelect      func(i int)
	OnClose       func(i int)
	OnMenu        func(x *Ctx, i int, at Point)
	OnNew         func()
	OnMove        func(from, to int)
	// OnClickActive runs when the active tab is clicked without a drag
	// (the editor returns the focus to the text).
	OnClickActive func(x *Ctx, i int)

	scroll float64
	press  int // tab index pressed, for a drag reorder
	drag   bool
	dragX  float64
}

const (
	stripTabH   = 30.0
	stripTabMin = 150.0
	stripTabMax = 255.0
	stripTabGap = 4.0
	stripPad    = 8.0
	stripWheel  = 100.0 / 3
)

// NewTabStrip makes a strip with the file icon, menu and new buttons.
func NewTabStrip(label string, items func() []StripTab, active func() int) *TabStrip {
	t := &TabStrip{Items: items, Active: active, Icon: "file", press: -1}
	t.FixedH = 40
	t.Label = label
	return t
}

func (t *TabStrip) Measure(*Ctx, Size) Size { return Size{W: 100, H: 40} }
func (t *TabStrip) Layout(x *Ctx, r Rect) {
	t.Bounds = r
	t.clamp(x)
}

func (t *TabStrip) items() []StripTab {
	if t.Items == nil {
		return nil
	}
	return t.Items()
}

func (t *TabStrip) active() int {
	if t.Active == nil {
		return -1
	}
	return t.Active()
}

func (t *TabStrip) nameFont(x *Ctx, active bool) Font {
	w := WeightNormal
	if active {
		w = 650
	}
	return x.Theme.SansFont(11, w)
}

func (t *TabStrip) lead() float64 {
	if t.Icon == "" {
		return 26
	}
	return 40
}

func (t *TabStrip) trail() float64 {
	if t.NoMenu {
		return 25
	}
	return 47
}

// tabWidth is the tab's natural width: 8 + icon 14 - 3 + 7 + dot 7 + 7 +
// name + 8, then "⋯" 22, × 22 and 3, between 150 and 255.
func (t *TabStrip) tabWidth(x *Ctx, it StripTab, active bool) float64 {
	w := t.lead() + 8 + x.Measure(t.nameFont(x, active), it.Name).W + t.trail()
	return math.Max(stripTabMin, math.Min(stripTabMax, math.Ceil(w)))
}

type stripGeom struct {
	tab, actions, close Rect
}

func (t *TabStrip) geometry(x *Ctx) ([]stripGeom, Rect) {
	r := t.Bounds
	xpos := r.X + stripPad - t.scroll
	y := r.Y + (r.H-stripTabH)/2
	items := t.items()
	act := t.active()
	out := make([]stripGeom, len(items))
	for i, it := range items {
		w := t.tabWidth(x, it, i == act)
		tab := Rect{X: xpos, Y: y, W: w, H: stripTabH}
		g := stripGeom{tab: tab, close: Rect{X: tab.Right() - 25, Y: y + 0.5, W: 22, H: 29}}
		if !t.NoMenu {
			g.actions = Rect{X: tab.Right() - 47, Y: y + 0.5, W: 22, H: 29}
		}
		out[i] = g
		xpos += w + stripTabGap
	}
	plus := Rect{X: xpos, Y: y, W: 30, H: 30}
	if t.NoNew {
		plus.W = 0
	}
	return out, plus
}

// TabRect is the bounds of tab i (for menus placed under it).
func (t *TabStrip) TabRect(x *Ctx, i int) Rect {
	g, _ := t.geometry(x)
	if i < 0 || i >= len(g) {
		return Rect{}
	}
	return g[i].tab
}

func (t *TabStrip) Paint(x *Ctx, c Canvas) {
	th := x.Theme
	r := t.Bounds
	c.FillRect(r, th.Side)
	c.PushClip(r)
	defer c.PopClip()
	geo, plus := t.geometry(x)
	p := x.Pointer()
	act := t.active()
	for i, it := range t.items() {
		g := geo[i]
		active := i == act
		fg := th.Muted
		hover := x.Hovered(t) && g.tab.Contains(p)
		switch {
		case active:
			c.FillRoundRect(g.tab, 6, th.AccentBg)
			fg = th.Accent
		case hover:
			c.FillRoundRect(g.tab, 6, th.Hover)
			fg = th.Text
		}
		// File icon (the drag-out handle), at .6 opacity until hovered.
		iconCol := fg
		if !hover {
			iconCol = fg.WithAlpha(0.6)
		}
		if t.Icon != "" {
			Icon(c, t.Icon, Rect{X: g.tab.X + 8, Y: g.tab.Y + 8, W: 14, H: 14}, iconCol)
		}
		if it.Dirty {
			TextCentered(c, th.SansFont(9, 650), th.Accent, g.tab.X+t.lead()-14, g.tab, "●")
		}
		f := t.nameFont(x, active)
		nameW := g.tab.Right() - t.trail() - (g.tab.X + t.lead()) - 8
		TextCentered(c, f, fg, g.tab.X+t.lead(), g.tab, TextFits(c, f, it.Name, nameW))
		for k, b := range []Rect{g.actions, g.close} {
			if b.W == 0 {
				continue
			}
			col := th.Muted
			if x.Hovered(t) && b.Contains(p) {
				bg := th.Hover
				if active {
					bg = th.Panel
				}
				c.FillRoundRect(b, 5, bg)
				col = th.Text
			}
			if k == 0 {
				TextCentered(c, th.SansFont(15, WeightNormal), col, b.X+(b.W-c.MeasureText(th.SansFont(15, WeightNormal), "⋯").W)/2, b, "⋯")
			} else {
				Icon(c, "close", Rect{X: b.X + 4, Y: b.Y + 7.5, W: 14, H: 14}, col)
			}
		}
		if t.drag && i == t.press {
			c.StrokeRoundRect(g.tab, 6, 1, th.Accent)
		}
	}
	// "+": dashed until hovered.
	if plus.W == 0 {
		return
	}
	if x.Hovered(t) && plus.Contains(p) {
		c.FillRoundRect(plus, 6, th.AccentBg)
		c.StrokeRoundRect(plus, 6, 1, th.Accent)
	} else {
		dashedRect(c, plus, 6, th.Border)
	}
	Icon(c, "plus", Rect{X: plus.X + 7.5, Y: plus.Y + 7.5, W: 15, H: 15}, th.Accent)
}

// dashedRect draws a 1 px dashed rounded border (border:1px dashed).
func dashedRect(c Canvas, r Rect, rad float64, col Color) {
	dash := func(x0, y0, x1, y1 float64) {
		dx, dy := x1-x0, y1-y0
		n := math.Hypot(dx, dy)
		for s := 0.0; s < n; s += 6 {
			e := math.Min(n, s+3)
			c.FillRect(Rect{X: x0 + dx*s/n, Y: y0 + dy*s/n, W: math.Max(1, dx*(e-s)/n), H: math.Max(1, dy*(e-s)/n)}, col)
		}
	}
	dash(r.X+rad, r.Y, r.Right()-rad, r.Y)
	dash(r.X+rad, r.Bottom()-1, r.Right()-rad, r.Bottom()-1)
	dash(r.X, r.Y+rad, r.X, r.Bottom()-rad)
	dash(r.Right()-1, r.Y+rad, r.Right()-1, r.Bottom()-rad)
	// Corners as short arcs.
	for _, k := range [][2]float64{{r.X + rad, r.Y + rad}, {r.Right() - rad, r.Y + rad}, {r.X + rad, r.Bottom() - rad}, {r.Right() - rad, r.Bottom() - rad}} {
		var pts []Point
		var a0 float64
		switch {
		case k[0] < r.X+r.W/2 && k[1] < r.Y+r.H/2:
			a0 = math.Pi
		case k[1] < r.Y+r.H/2:
			a0 = 1.5 * math.Pi
		case k[0] < r.X+r.W/2:
			a0 = 0.5 * math.Pi
		default:
			a0 = 0
		}
		for s := 0.0; s <= 1; s += 0.25 {
			a := a0 + s*math.Pi/2
			pts = append(pts, Point{X: k[0] + (rad-0.5)*math.Cos(a), Y: k[1] + (rad-0.5)*math.Sin(a)})
		}
		c.StrokePath([][]Point{pts}, 1, col)
	}
}

func (t *TabStrip) hit(x *Ctx, p Point) (index int, part string) {
	geo, plus := t.geometry(x)
	if plus.Contains(p) {
		return -1, "new"
	}
	for i, g := range geo {
		switch {
		case g.close.Contains(p):
			return i, "close"
		case g.actions.Contains(p):
			return i, "actions"
		case g.tab.Contains(p):
			return i, "tab"
		}
	}
	return -1, ""
}

func (t *TabStrip) call(f func(int), i int) {
	if f != nil {
		f(i)
	}
}

func (t *TabStrip) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseMove:
		if t.press >= 0 && e.Button == 0 {
			if math.Abs(e.Pos.X-t.dragX) > 5 {
				t.drag = true
			}
			if t.drag {
				if i, part := t.hit(x, e.Pos); part == "tab" && i != t.press && i >= 0 {
					if t.OnMove != nil {
						t.OnMove(t.press, i)
					}
					t.press = i
				}
			}
		}
		x.Invalidate()
		return true
	case MouseLeave:
		x.Invalidate()
		return false
	case MouseWheel:
		t.scroll = math.Max(0, t.scroll-e.Wheel*stripWheel)
		t.clamp(x)
		x.Invalidate()
		return true
	case MouseDown:
		i, part := t.hit(x, e.Pos)
		if e.Button == ButtonMiddle && i >= 0 {
			t.call(t.OnClose, i)
			return true
		}
		if e.Button == ButtonRight && i >= 0 {
			t.call(t.OnSelect, i)
			if t.OnMenu != nil {
				t.OnMenu(x, i, e.Pos)
			}
			return true
		}
		if part == "tab" {
			t.call(t.OnSelect, i)
			t.press, t.drag, t.dragX = i, false, e.Pos.X
		}
		x.Capture(t)
		return true
	case MouseUp:
		pressed := t.press
		dragged := t.drag
		t.press, t.drag = -1, false
		if dragged || e.Button != ButtonLeft {
			return true
		}
		i, part := t.hit(x, e.Pos)
		switch part {
		case "new":
			if t.OnNew != nil {
				t.OnNew()
			}
		case "close":
			t.call(t.OnClose, i)
		case "actions":
			g, _ := t.geometry(x)
			if t.OnMenu != nil {
				t.OnMenu(x, i, Point{X: g[i].actions.X, Y: g[i].actions.Bottom()})
			}
		case "tab":
			if i == pressed && t.OnClickActive != nil {
				t.OnClickActive(x, i)
			}
		}
		return true
	}
	return false
}

// clamp keeps the strip's scroll within its tabs and shows the active tab.
func (t *TabStrip) clamp(x *Ctx) {
	_, plus := t.geometry(x)
	total := plus.Right() + t.scroll - t.Bounds.X + stripPad
	t.scroll = math.Max(0, math.Min(t.scroll, total-t.Bounds.W))
}

// Reveal scrolls the active tab into view.
func (t *TabStrip) Reveal(x *Ctx) {
	if t.Bounds.W <= 0 {
		return
	}
	geo, _ := t.geometry(x)
	if i := t.active(); i >= 0 && i < len(geo) {
		g := geo[i].tab
		if g.X < t.Bounds.X+stripPad {
			t.scroll -= t.Bounds.X + stripPad - g.X
		} else if g.Right() > t.Bounds.Right()-stripPad-34 {
			t.scroll += g.Right() - (t.Bounds.Right() - stripPad - 34)
		}
	}
	t.clamp(x)
}
