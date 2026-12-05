package tools

import (
	"math"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// latencyGraph is the response-time graph of Ping and Connection monitor
// (latencyChart / result-timeline.js): replies as a line, lost samples as
// red marks, the scale in milliseconds at the left.
type latencyGraph struct {
	ui.Node
	e       *env
	j       *appstate.Job
	samples []jv
}

func newLatencyGraph(e *env, j *appstate.Job, samples []jv) ui.Widget {
	return &latencyGraph{e: e, j: j, samples: samples}
}

func (g *latencyGraph) Measure(_ *ui.Ctx, a ui.Size) ui.Size {
	if len(g.samples) == 0 {
		return ui.Size{W: a.W}
	}
	return ui.Size{W: a.W, H: 180 + 12}
}

func (g *latencyGraph) Layout(_ *ui.Ctx, r ui.Rect) { g.Bounds = r }

func (g *latencyGraph) Paint(x *ui.Ctx, c ui.Canvas) {
	if len(g.samples) == 0 {
		return
	}
	t := x.Theme
	box := g.Bounds
	box.H -= 12
	c.FillRoundRect(box, 8, t.Panel2)
	c.StrokeRoundRect(box, 8, 1, t.Line)
	tf := t.SansFont(11, ui.WeightSemibold)
	c.Text(tf, t.Text, box.X+12, box.Y+9, "Response time")
	list := g.samples
	if len(list) > 600 {
		list = list[len(list)-600:]
	}
	maxV := 1.0
	for _, s := range list {
		if field(s, "success") == true {
			if v, ok := numberOf(field(s, "rttMs")); ok {
				maxV = math.Max(maxV, v)
			}
		}
	}
	maxV *= 1.12
	af := t.MonoFont(9, ui.WeightNormal)
	plot := ui.Rect{X: box.X + 52, Y: box.Y + 32, W: box.W - 52 - 12, H: box.H - 32 - 14}
	for i := 0; i <= 3; i++ {
		y := plot.Y + plot.H*float64(i)/3
		c.FillRect(ui.Rect{X: plot.X, Y: math.Round(y), W: plot.W, H: 1}, t.Line)
		v := maxV * float64(3-i) / 3
		lbl := num(v, 1) + " ms"
		w := c.MeasureText(af, lbl).W
		c.Text(af, t.Faint, plot.X-6-w, y-6, lbl)
	}
	n := len(list)
	xAt := func(i int) float64 {
		if n <= 1 {
			return plot.X + plot.W/2
		}
		return plot.X + float64(i)*plot.W/float64(n-1)
	}
	var seg []ui.Point
	var segs [][]ui.Point
	for i, s := range list {
		v, ok := numberOf(field(s, "rttMs"))
		if field(s, "success") != true || !ok {
			if len(seg) > 0 {
				segs = append(segs, seg)
				seg = nil
			}
			xx := xAt(i)
			c.FillRect(ui.Rect{X: xx - 1, Y: plot.Y, W: 2, H: plot.H}, t.Bad.WithAlpha(0.55))
			continue
		}
		seg = append(seg, ui.Point{X: xAt(i), Y: plot.Y + plot.H - v/maxV*plot.H})
	}
	if len(seg) > 0 {
		segs = append(segs, seg)
	}
	for _, s := range segs {
		if len(s) == 1 {
			c.FillRoundRect(ui.Rect{X: s[0].X - 2, Y: s[0].Y - 2, W: 4, H: 4}, 2, t.Accent)
		}
	}
	c.StrokePath(segs, 1.6, t.Accent)
}

func (g *latencyGraph) Event(*ui.Ctx, *ui.Event) bool { return false }
