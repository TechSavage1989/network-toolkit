package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// tabStrip is .nt-editor-tabs (ux-tab-strip.css): 40 px on the sidebar
// colour with 4 px 8 px padding, rounded 30 px tabs (file icon, unsaved dot,
// name, "⋯" and ×) and the dashed "+" button.
type tabStrip struct {
	ui.Node
	ed     *Editor
	scroll float64
	press  int // tab index pressed, for a drag reorder
	drag   bool
	dragX  float64
}

const (
	tabH     = 30.0
	tabMinW  = 150.0
	tabMaxW  = 255.0
	tabGap   = 4.0
	stripPad = 8.0
)

func newTabStrip(ed *Editor) *tabStrip {
	t := &tabStrip{ed: ed, press: -1}
	t.FixedH = 40
	t.Label = "Open document tabs"
	return t
}

func (t *tabStrip) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 40} }
func (t *tabStrip) Layout(x *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.clamp(x)
}

func (t *tabStrip) nameFont(x *ui.Ctx, active bool) ui.Font {
	w := ui.WeightNormal
	if active {
		w = 650
	}
	return x.Theme.SansFont(11, w)
}

// tabWidth is the tab's natural width: 8 + icon 14 - 3 + 7 + dot 7 + 7 +
// name + 8, then "⋯" 22, × 22 and 3, between 150 and 255.
func (t *tabStrip) tabWidth(x *ui.Ctx, d *Document, active bool) float64 {
	w := 48 + x.Measure(t.nameFont(x, active), d.Name()).W + 47
	return math.Max(tabMinW, math.Min(tabMaxW, math.Ceil(w)))
}

type tabGeom struct {
	tab, actions, close ui.Rect
}

func (t *tabStrip) geometry(x *ui.Ctx) ([]tabGeom, ui.Rect) {
	r := t.Bounds
	xpos := r.X + stripPad - t.scroll
	y := r.Y + (r.H-tabH)/2
	out := make([]tabGeom, len(t.ed.docs))
	for i, d := range t.ed.docs {
		w := t.tabWidth(x, d, d == t.ed.active)
		tab := ui.Rect{X: xpos, Y: y, W: w, H: tabH}
		out[i] = tabGeom{tab: tab,
			actions: ui.Rect{X: tab.Right() - 47, Y: y + 0.5, W: 22, H: 29},
			close:   ui.Rect{X: tab.Right() - 25, Y: y + 0.5, W: 22, H: 29}}
		xpos += w + tabGap
	}
	plus := ui.Rect{X: xpos, Y: y, W: 30, H: 30}
	return out, plus
}

func (t *tabStrip) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := t.Bounds
	c.FillRect(r, th.Side)
	c.PushClip(r)
	defer c.PopClip()
	geo, plus := t.geometry(x)
	p := x.Pointer()
	for i, d := range t.ed.docs {
		g := geo[i]
		active := d == t.ed.active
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
		ui.Icon(c, "file", ui.Rect{X: g.tab.X + 8, Y: g.tab.Y + 8, W: 14, H: 14}, iconCol)
		if d.Dirty() {
			ui.TextCentered(c, th.SansFont(9, 650), th.Accent, g.tab.X+26, g.tab, "●")
		}
		f := t.nameFont(x, active)
		nameW := g.actions.X - (g.tab.X + 40) - 8
		ui.TextCentered(c, f, fg, g.tab.X+40, g.tab, ui.TextFits(c, f, d.Name(), nameW))
		for k, b := range []ui.Rect{g.actions, g.close} {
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
				ui.TextCentered(c, th.SansFont(15, ui.WeightNormal), col, b.X+(b.W-c.MeasureText(th.SansFont(15, ui.WeightNormal), "⋯").W)/2, b, "⋯")
			} else {
				ui.Icon(c, "close", ui.Rect{X: b.X + 4, Y: b.Y + 7.5, W: 14, H: 14}, col)
			}
		}
		if t.drag && i == t.press {
			c.StrokeRoundRect(g.tab, 6, 1, th.Accent)
		}
	}
	// "+": dashed until hovered.
	if x.Hovered(t) && plus.Contains(p) {
		c.FillRoundRect(plus, 6, th.AccentBg)
		c.StrokeRoundRect(plus, 6, 1, th.Accent)
	} else {
		dashedRect(c, plus, 6, th.Border)
	}
	ui.Icon(c, "plus", ui.Rect{X: plus.X + 7.5, Y: plus.Y + 7.5, W: 15, H: 15}, th.Accent)
}

// dashedRect draws a 1 px dashed rounded border (border:1px dashed).
func dashedRect(c ui.Canvas, r ui.Rect, rad float64, col ui.Color) {
	dash := func(x0, y0, x1, y1 float64) {
		dx, dy := x1-x0, y1-y0
		n := math.Hypot(dx, dy)
		for s := 0.0; s < n; s += 6 {
			e := math.Min(n, s+3)
			c.FillRect(ui.Rect{X: x0 + dx*s/n, Y: y0 + dy*s/n, W: math.Max(1, dx*(e-s)/n), H: math.Max(1, dy*(e-s)/n)}, col)
		}
	}
	dash(r.X+rad, r.Y, r.Right()-rad, r.Y)
	dash(r.X+rad, r.Bottom()-1, r.Right()-rad, r.Bottom()-1)
	dash(r.X, r.Y+rad, r.X, r.Bottom()-rad)
	dash(r.Right()-1, r.Y+rad, r.Right()-1, r.Bottom()-rad)
	// Corners as short arcs.
	for _, k := range [][2]float64{{r.X + rad, r.Y + rad}, {r.Right() - rad, r.Y + rad}, {r.X + rad, r.Bottom() - rad}, {r.Right() - rad, r.Bottom() - rad}} {
		var pts []ui.Point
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
			pts = append(pts, ui.Point{X: k[0] + (rad-0.5)*math.Cos(a), Y: k[1] + (rad-0.5)*math.Sin(a)})
		}
		c.StrokePath([][]ui.Point{pts}, 1, col)
	}
}

func (t *tabStrip) hit(x *ui.Ctx, p ui.Point) (index int, part string) {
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

func (t *tabStrip) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		if t.press >= 0 && e.Button == 0 {
			if math.Abs(e.Pos.X-t.dragX) > 5 {
				t.drag = true
			}
			if t.drag {
				if i, part := t.hit(x, e.Pos); part == "tab" && i != t.press && i >= 0 {
					t.ed.moveTab(t.press, i)
					t.press = i
				}
			}
		}
		x.Invalidate()
		return true
	case ui.MouseLeave:
		x.Invalidate()
		return false
	case ui.MouseWheel:
		t.scroll = math.Max(0, t.scroll-e.Wheel*wheelPixels)
		t.clamp(x)
		x.Invalidate()
		return true
	case ui.MouseDown:
		i, part := t.hit(x, e.Pos)
		if e.Button == ui.ButtonMiddle && i >= 0 {
			t.ed.closeDoc(t.ed.docs[i])
			return true
		}
		if e.Button == ui.ButtonRight && i >= 0 {
			t.ed.activate(t.ed.docs[i])
			t.ed.openTabMenu(x, t.ed.docs[i], e.Pos)
			return true
		}
		if part == "tab" {
			t.ed.activate(t.ed.docs[i])
			t.press, t.drag, t.dragX = i, false, e.Pos.X
		}
		x.Capture(t)
		return true
	case ui.MouseUp:
		pressed := t.press
		dragged := t.drag
		t.press, t.drag = -1, false
		if dragged || e.Button != ui.ButtonLeft {
			return true
		}
		i, part := t.hit(x, e.Pos)
		switch part {
		case "new":
			t.ed.New()
		case "close":
			t.ed.closeDoc(t.ed.docs[i])
		case "actions":
			g, _ := t.geometry(x)
			t.ed.openTabMenu(x, t.ed.docs[i], ui.Point{X: g[i].actions.X, Y: g[i].actions.Bottom()})
		case "tab":
			if i == pressed {
				t.ed.view.focus(x)
			}
		}
		return true
	}
	return false
}

// clamp keeps the strip's scroll within its tabs and shows the active tab.
func (t *tabStrip) clamp(x *ui.Ctx) {
	_, plus := t.geometry(x)
	total := plus.Right() + t.scroll - t.Bounds.X + stripPad
	t.scroll = math.Max(0, math.Min(t.scroll, total-t.Bounds.W))
}

// reveal scrolls the active tab into view.
func (t *tabStrip) reveal(x *ui.Ctx) {
	if t.Bounds.W <= 0 {
		return
	}
	geo, _ := t.geometry(x)
	for i, d := range t.ed.docs {
		if d != t.ed.active {
			continue
		}
		g := geo[i].tab
		if g.X < t.Bounds.X+stripPad {
			t.scroll -= t.Bounds.X + stripPad - g.X
		} else if g.Right() > t.Bounds.Right()-stripPad-34 {
			t.scroll += g.Right() - (t.Bounds.Right() - stripPad - 34)
		}
	}
	t.clamp(x)
}
