package nativeui

import "math"

// StripTab is one tab of a TabStrip.
type StripTab struct {
	Name  string
	Dirty bool // the unsaved dot
	Tip   string
	// The Terminal's tabs (Terminal option): Sub is the address under the
	// name, Badges the protocol and Admin badges after it, Dot the status
	// colour and Alert a waiting sign-in question.
	Sub    string
	Badges []string
	Dot    Color
	Alert  bool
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
	// Terminal draws .terminal-tab: 200 px tabs of 33 px with a status dot,
	// two-line names, badges, a solid "+" and a rule under the 42 px strip.
	Terminal bool
	// OnClickActive runs when the active tab is clicked without a drag
	// (the editor returns the focus to the text).
	OnClickActive func(x *Ctx, i int)
	// OnFileDrag, when set, makes each tab's icon a drag handle that
	// never reorders (the editor drags the tab out as a file): it runs
	// with "start" once the pressed icon moved 5 px and with "end" when
	// the button is released or the next press begins.
	OnFileDrag func(x *Ctx, i int, phase string)
	// OnDragAway, when set, reports a tab dragged away from the strip
	// (editor-drag.js: 24 px above or below it, 40 px beside it) with
	// "move" while it is away, "back" when it returns and "drop" when it
	// is released away; at is in window coordinates. A drag that began with
	// Alt held (alt true) never reorders and is reported wherever it is.
	OnDragAway func(x *Ctx, i int, at Point, phase string, alt bool)

	scroll float64
	file   int // tab whose icon is pressed (-1 none)
	fileOn bool
	fileAt Point
	press  int // tab index pressed, for a drag reorder
	drag   bool
	dragX  float64
	dragY  float64
	alt    bool // the pressed tab's drag began with Alt
	away   bool // the dragged tab is away from the strip
	dead   bool // the drag was cancelled; its release does nothing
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
	t := &TabStrip{Items: items, Active: active, Icon: "file", press: -1, file: -1}
	t.FixedH = 40
	t.Label = label
	return t
}

// NewTerminalTabStrip makes the Terminal's strip (#terminalTabs).
func NewTerminalTabStrip(items func() []StripTab, active func() int) *TabStrip {
	t := &TabStrip{Items: items, Active: active, Terminal: true, press: -1, file: -1}
	t.FixedH = 42.2
	t.Label = "Terminal sessions"
	return t
}

func (t *TabStrip) tabH() float64 {
	if t.Terminal {
		return 33.2
	}
	return stripTabH
}

func (t *TabStrip) Measure(*Ctx, Size) Size {
	if t.Terminal {
		return Size{W: 100, H: 42.2}
	}
	return Size{W: 100, H: 40}
}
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
	if t.Terminal {
		return 21
	}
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
	if t.Terminal {
		return 200
	}
	w := t.lead() + 8 + x.Measure(t.nameFont(x, active), it.Name).W + t.trail()
	return math.Max(stripTabMin, math.Min(stripTabMax, math.Ceil(w)))
}

type stripGeom struct {
	tab, actions, close Rect
}

func (t *TabStrip) geometry(x *Ctx) ([]stripGeom, Rect) {
	r := t.Bounds
	xpos := r.X + stripPad - t.scroll
	th := t.tabH()
	y := r.Y + (r.H-stripTabH)/2
	if t.Terminal {
		y = r.Y + 4
	}
	items := t.items()
	act := t.active()
	out := make([]stripGeom, len(items))
	for i, it := range items {
		w := t.tabWidth(x, it, i == act)
		tab := Rect{X: xpos, Y: y, W: w, H: th}
		by, bh := y+0.5, 29.0
		if t.Terminal {
			by, bh = y+(th-22)/2, 22
		}
		g := stripGeom{tab: tab, close: Rect{X: tab.Right() - 25, Y: by, W: 22, H: bh}}
		if !t.NoMenu {
			g.actions = Rect{X: tab.Right() - 47, Y: by, W: 22, H: bh}
		}
		out[i] = g
		xpos += w + stripTabGap
	}
	plus := Rect{X: xpos, Y: y, W: 30, H: 30}
	if t.Terminal {
		plus.Y = r.Y + (r.H-1-30)/2
	}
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
	if t.Terminal {
		c.FillRect(Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, th.Border)
		r.H--
	}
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
		if t.Terminal {
			t.paintTerminalName(x, c, g.tab, it, f, fg)
		} else {
			TextCentered(c, f, fg, g.tab.X+t.lead(), g.tab, TextFits(c, f, it.Name, nameW))
		}
		for k, b := range []Rect{g.actions, g.close} {
			if b.W == 0 {
				continue
			}
			col := th.Muted
			if t.Terminal && !active {
				col = th.Faint
			}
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
				Icon(c, "close", Rect{X: b.X + 4, Y: b.Y + (b.H-14)/2, W: 14, H: 14}, col)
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
	} else if t.Terminal {
		c.StrokeRoundRect(plus, 6, 1, th.Border)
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
		case t.OnFileDrag != nil && t.Icon != "" && (Rect{X: g.tab.X + 5, Y: g.tab.Y + 5, W: 20, H: 20}).Contains(p):
			return i, "icon"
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
		if t.file >= 0 && !t.fileOn && math.Hypot(e.Pos.X-t.fileAt.X, e.Pos.Y-t.fileAt.Y) >= 5 {
			t.fileOn = true
			t.OnFileDrag(x, t.file, "start")
			return true
		}
		if t.press >= 0 && e.Button == 0 {
			if math.Abs(e.Pos.X-t.dragX) > 5 || (t.OnDragAway != nil && math.Hypot(e.Pos.X-t.dragX, e.Pos.Y-t.dragY) >= 6) {
				t.drag = true
			}
			if t.drag && t.OnDragAway != nil {
				if t.awayAt(e.Pos) {
					t.away = true
					t.OnDragAway(x, t.press, e.Pos, "move", t.alt)
					x.Invalidate()
					return true
				}
				if t.away {
					t.away = false
					t.OnDragAway(x, t.press, e.Pos, "back", false)
				}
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
		t.endFile(x)
		if t.away && t.press >= 0 {
			t.OnDragAway(x, t.press, e.Pos, "back", false)
		}
		t.away, t.dead = false, false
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
		if part == "icon" && e.Button == ButtonLeft {
			t.call(t.OnSelect, i)
			t.file, t.fileOn, t.fileAt = i, false, e.Pos
			x.Capture(t)
			return true
		}
		if part == "icon" {
			part = "tab"
		}
		if part == "tab" {
			t.call(t.OnSelect, i)
			t.press, t.drag, t.dragX, t.dragY = i, false, e.Pos.X, e.Pos.Y
			t.alt, t.away = e.Alt() && t.OnDragAway != nil, false
		}
		x.Capture(t)
		return true
	case MouseUp:
		if t.file >= 0 {
			wasOn := t.fileOn
			t.endFile(x)
			if !wasOn && e.Button == ButtonLeft && t.OnClickActive != nil {
				if i, part := t.hit(x, e.Pos); part == "icon" || part == "tab" {
					t.OnClickActive(x, i)
				}
			}
			return true
		}
		if t.dead {
			t.dead = false
			return true
		}
		pressed := t.press
		dragged := t.drag
		alt := t.alt
		t.press, t.drag, t.alt = -1, false, false
		if t.away {
			t.away = false
			if pressed >= 0 && e.Button == ButtonLeft && t.awayAt(e.Pos) {
				t.OnDragAway(x, pressed, e.Pos, "drop", alt)
			} else {
				t.OnDragAway(x, pressed, e.Pos, "back", false)
			}
		}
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

// CancelDrag ends a tab drag without moving anything (Escape); the
// release that follows does nothing.
func (t *TabStrip) CancelDrag() {
	if t.press < 0 {
		return
	}
	t.press, t.drag, t.alt, t.away, t.dead = -1, false, false, false, true
}

// awayAt reports a drag point that leaves the strip (or any point of an
// Alt drag).
func (t *TabStrip) awayAt(p Point) bool {
	if t.alt {
		return true
	}
	return !t.Bounds.Inset(Insets{Left: -40, Right: -40, Top: -24, Bottom: -24}).Contains(p)
}

// endFile ends an icon press, telling OnFileDrag when its drag started.
func (t *TabStrip) endFile(x *Ctx) {
	i, on := t.file, t.fileOn
	t.file, t.fileOn = -1, false
	if on && t.OnFileDrag != nil {
		t.OnFileDrag(x, i, "end")
	}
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

// paintTerminalName draws .terminal-tab's contents: the status dot, the
// device name over its address, the badges and the sign-in alert.
func (t *TabStrip) paintTerminalName(x *Ctx, c Canvas, tab Rect, it StripTab, f Font, fg Color) {
	th := x.Theme
	cy := tab.Y + tab.H/2
	dot := it.Dot
	if dot.A == 0 {
		dot = th.Faint
	}
	c.FillRoundRect(Rect{X: tab.X + 8, Y: cy - 2.4, W: 6, H: 6}, 3, dot)
	bf := th.SansFont(9, WeightSemibold)
	extra := 0.0
	for _, b := range it.Badges {
		extra += math.Ceil(c.MeasureText(bf, b).W) + 10 + 4
	}
	if it.Alert {
		extra += 18
	}
	textX := tab.X + t.lead()
	sf := th.SansFont(10, WeightNormal)
	avail := tab.Right() - t.trail() - 8 - 6.4 - extra - textX
	w := math.Min(avail, math.Max(c.MeasureText(f, it.Name).W, c.MeasureText(sf, it.Sub).W))
	if it.Sub != "" {
		c.Text(f, fg, textX, tab.Y+3+(13.2-LineHeight(f))/2, TextFits(c, f, it.Name, w))
		c.Text(sf, th.Muted, textX, tab.Y+18.2+(12-LineHeight(sf))/2, TextFits(c, sf, it.Sub, w))
	} else {
		TextCentered(c, f, fg, textX, tab, TextFits(c, f, it.Name, w))
	}
	bx := textX + math.Ceil(w) + 6.4
	for _, b := range it.Badges {
		bw := math.Ceil(c.MeasureText(bf, b).W) + 10
		h := math.Ceil(LineHeight(bf)) + 4
		r := Rect{X: bx, Y: math.Round(cy - h/2), W: bw, H: h}
		c.FillRoundRect(r, 4, th.Panel2)
		c.StrokeRoundRect(r, 4, 1, th.Line)
		TextCentered(c, bf, th.Muted, bx+5, r, b)
		bx += bw + 4
	}
	if it.Alert {
		Icon(c, "alert", Rect{X: bx, Y: cy - 7, W: 14, H: 14}, th.Warn)
	}
}

// DashedBorder draws a dashed border of width w just inside r (CSS
// border-style: dashed), as the Text Editor's detach target uses.
func DashedBorder(c Canvas, r Rect, rad, w float64, col Color) {
	for i := 0.0; i < w; i++ {
		dashedRect(c, Rect{X: r.X + i, Y: r.Y + i, W: r.W - 2*i, H: r.H - 2*i}, math.Max(0, rad-i), col)
	}
}
