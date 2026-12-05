package tools

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// gPlot draws the timeline below its view controls: the axis label, the
// plot (result-timeline.js plotContent), the time axis, the navigator
// (graph-navigator.js) and the caption, and takes their pointer and keys.
type gPlot struct {
	ui.Node
	ws *graphWS

	drag       string // "pan", "window", "start" or "end"
	dragX      float64
	dragShare  float64
	dragA      int64
	dragB      int64
	dragScope  *gScope
	moved      bool
	navHover   string
	lastLayout struct{ svg, axis, nav, caption, track ui.Rect }
}

const (
	gLabelH = 14
	gTailH  = 2 + 20 + 34 + 2 + 13
)

func (g *gPlot) Measure(_ *ui.Ctx, a ui.Size) ui.Size {
	return ui.Size{W: a.W, H: gLabelH + 38 + gTailH}
}

func (g *gPlot) Layout(_ *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	l := &g.lastLayout
	l.svg = ui.Rect{X: r.X, Y: r.Y + gLabelH, W: r.W, H: math.Max(38, r.H-gLabelH-gTailH)}
	left, right := g.xs(l.svg.W)
	l.axis = ui.Rect{X: r.X + left, Y: l.svg.Bottom() + 2, W: right - left, H: 20}
	l.nav = ui.Rect{X: r.X, Y: l.axis.Bottom(), W: r.W, H: 34}
	l.track = ui.Rect{X: r.X + 7, Y: l.nav.Y, W: math.Max(1, r.W-14), H: 22}
	l.caption = ui.Rect{X: r.X, Y: l.nav.Bottom() + 2, W: r.W, H: 13}
}

// xs is plotGeometry(): the plot's left and right edges in the svg.
func (g *gPlot) xs(w float64) (float64, float64) {
	left := math.Min(64, math.Max(24, w*.25))
	return left, math.Max(left+1, w-gPlotPadding)
}

// ys is ordinate()'s top and bottom.
func (g *gPlot) ys(h float64) (float64, float64) {
	top := math.Min(18, h*.42)
	return top, math.Max(top+1, h-gPlotPadding)
}

func (g *gPlot) ordinate(v float64, s gScale) float64 {
	svg := g.lastLayout.svg
	top, bottom := g.ys(svg.H)
	return svg.Y + bottom - (v-s.lower)/(s.upper-s.lower)*(bottom-top)
}

func (g *gPlot) metric() (string, gScale) {
	s := g.ws.scope
	if g.ws.plotName() == "jitter" {
		return "jitter", s.jitter
	}
	return "rtt", s.rtt
}

// reference is the statistic filter's reference value (an average or the
// RTT variability) when it belongs to this plot.
func (g *gPlot) reference(metric string) (float64, bool) {
	rf := g.ws.rf
	p := rf.pref()
	if metric == "rtt" && p.Statistic == "average" || metric == "jitter" && p.Statistic == "jitter" {
		rf.data()
		key := "avgMs"
		if metric == "jitter" {
			key = "jitterMs"
		}
		v, ok, _ := rf.ctx.metric(key)
		return v, ok
	}
	return 0, false
}

func (g *gPlot) Paint(x *ui.Ctx, c ui.Canvas) {
	ws := g.ws
	s := ws.scope
	if s == nil {
		return
	}
	t := x.Theme
	l := g.lastLayout
	metric, scale := g.metric()

	// The axis label.
	head := "Response time"
	if metric == "jitter" {
		head = "Absolute change"
	}
	label := head + " · ms · " + s.visibleText()
	if ref, ok := g.reference(metric); ok && (ref < scale.lower || ref > scale.upper) {
		if ref > scale.upper {
			label += " · Ref ↑"
		} else {
			label += " · Ref ↓"
		}
	}
	if scale.empty {
		label += " · Not measured"
	}
	mf := t.MonoFont(10, ui.WeightNormal)
	c.Text(mf, t.Muted, g.Bounds.X, g.Bounds.Y+(12-c.MeasureText(mf, "0").H)/2, ui.TextFits(c, mf, label, g.Bounds.W))

	g.paintPlot(x, c, metric, scale)
	g.paintAxis(x, c)
	g.paintNavigator(x, c, metric)

	cf := t.SansFont(10, ui.WeightNormal)
	caption := gRangeLabel(ws.rangePref()) + " · " + timeZoneLabel()
	c.Text(cf, t.Muted, l.caption.X, l.caption.Y+(13-c.MeasureText(cf, "0").H)/2, ui.TextFits(c, cf, caption, l.caption.W))
	if x.FocusVisible(g) {
		c.StrokeRoundRect(l.svg, 4, 2, t.Accent)
	}
}

func (g *gPlot) paintPlot(x *ui.Ctx, c ui.Canvas, metric string, scale gScale) {
	ws := g.ws
	s := ws.scope
	t := x.Theme
	svg := g.lastLayout.svg
	left, right := g.xs(svg.W)
	top, bottom := g.ys(svg.H)
	L, R, T, B := svg.X+left, svg.X+right, svg.Y+top, svg.Y+bottom
	// The grid: top, middle and bottom, and both sides.
	for _, f := range []float64{0, .5, 1} {
		y := math.Round(T + f*(B-T))
		c.FillRect(ui.Rect{X: L, Y: y - .5, W: R - L, H: 1}, t.Line)
	}
	c.FillRect(ui.Rect{X: math.Round(L) - .5, Y: T, W: 1, H: B - T}, t.Line)
	c.FillRect(ui.Rect{X: math.Round(R) - .5, Y: T, W: 1, H: B - T}, t.Line)
	// The value labels.
	labels := gScaleLabels(scale)
	af := t.MonoFont(9, ui.WeightNormal)
	asc := c.MeasureText(af, "0").H * .78
	for i, y := range []float64{T + 3, B} {
		w := c.MeasureText(af, labels[i]).W
		c.Text(af, t.Muted, L-5-w, y-asc, labels[i])
	}
	// The displayed average and the statistic's reference line.
	avg, avgOK := s.stats.avg, s.stats.ok
	if metric == "jitter" {
		avg, avgOK = s.stats.jit, s.stats.jitOK
	}
	if avgOK {
		y := g.ordinate(avg, scale)
		ui.DashedLine(c, ui.Point{X: L, Y: y}, ui.Point{X: R, Y: y}, 1, 5, 4, t.Muted)
	}
	if ref, ok := g.reference(metric); ok {
		y := g.ordinate(math.Max(scale.lower, math.Min(scale.upper, ref)), scale)
		ui.DashedLine(c, ui.Point{X: L, Y: y}, ui.Point{X: R, Y: y}, 2, 3, 3, t.Accent)
	}

	// Gaps that break the line: more than four times the median spacing.
	var gaps []float64
	raw := s.raw
	for i := max(1, len(raw)-256); i < len(raw); i++ {
		if raw[i].tOK && raw[i-1].tOK && raw[i].t > raw[i-1].t {
			gaps = append(gaps, float64(raw[i].t-raw[i-1].t))
		}
	}
	gapLimit := math.Inf(1)
	if len(gaps) > 0 {
		sortFloats(gaps)
		gapLimit = gaps[len(gaps)/2] * 4
	}
	filter := ws.filterOn()
	clip := ui.Rect{X: L, Y: T, W: R - L, H: B - T}
	c.PushClip(clip)
	var segs [][]ui.Point
	var seg []ui.Point
	var prev *gPoint
	for i, p := range s.points {
		px := L + s.share(i)*(R-L)
		if prev != nil && (prev.agg || p.agg || prev.seqOK && p.seqOK && p.seqN != prev.seqN+1 || p.tOK && prev.tOK && float64(p.t-prev.t) > gapLimit) {
			if len(seg) > 0 {
				segs = append(segs, seg)
			}
			seg = nil
		}
		prev = p
		v, ok := p.value(metric)
		var py float64
		if ok {
			py = g.ordinate(v, scale)
			seg = append(seg, ui.Point{X: px, Y: py})
		} else {
			if len(seg) > 0 {
				segs = append(segs, seg)
			}
			seg = nil
			py = svg.Y + top + 5
		}
		p.x, p.y = px, py
	}
	if len(seg) > 0 {
		segs = append(segs, seg)
	}
	var lines [][]ui.Point
	for _, sg := range segs {
		if len(sg) > 1 {
			lines = append(lines, sg)
		}
	}
	c.StrokePath(lines, 2, t.Accent)
	for _, p := range s.points {
		sev := g.severity(p)
		col := toneColorOf(t, sev)
		alpha := 1.0
		stroke, sw := t.Panel, 1.0
		if filter != nil {
			if filter(p) {
				sw = 2
			} else {
				alpha = .2
			}
		}
		if p.agg {
			var lo, hi float64
			ok := false
			if metric == "rtt" && p.st.ok {
				lo, hi, ok = p.st.min, p.st.max, true
			} else if metric == "jitter" && p.st.jitOK {
				lo, hi, ok = p.st.jitMin, p.st.jitMax, true
			}
			if ok {
				c.Line(ui.Point{X: p.x, Y: g.ordinate(lo, scale)}, ui.Point{X: p.x, Y: g.ordinate(hi, scale)}, 2, col.WithAlpha(alpha))
			}
		}
		hovered, pinned := p.key == ws.v.hovered, p.key == ws.v.pinned
		if hovered || pinned {
			alpha, stroke = 1, t.Accent
			sw = 2.5
			if pinned {
				sw = 3
			}
			if pinned && hovered {
				sw = 4
			}
		}
		r := 3.5
		if p.agg {
			r = 5
		}
		_, measured := p.value(metric)
		g.dot(c, p.x, p.y, r, sw, col.WithAlpha(alpha), stroke.WithAlpha(alpha), !measured)
	}
	c.PopClip()
	// The details of the hovered or selected sample.
	key := ws.v.hovered
	if key == "" {
		key = ws.v.pinned
	}
	for _, p := range s.points {
		if p.key == key {
			g.paintDetails(x, c, p, clip)
			break
		}
	}
}

// dot draws a marker of radius r with a stroke of width sw centred on its
// edge (an SVG circle); a dashed stroke for an unmeasured sample.
func (g *gPlot) dot(c ui.Canvas, cx, cy, r, sw float64, fill, stroke ui.Color, dashed bool) {
	o := r + sw/2
	if dashed {
		// stroke-dasharray:2 1 around the edge.
		n := int(math.Max(6, math.Round(2*math.Pi*r/3)))
		c.FillRoundRect(ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}, r, fill)
		for i := 0; i < n; i++ {
			a0 := 2 * math.Pi * float64(i) / float64(n)
			a1 := a0 + 2*math.Pi/float64(n)*2/3
			c.StrokePath([][]ui.Point{{{X: cx + r*math.Cos(a0), Y: cy + r*math.Sin(a0)}, {X: cx + r*math.Cos(a1), Y: cy + r*math.Sin(a1)}}}, sw, stroke)
		}
		return
	}
	c.FillRoundRect(ui.Rect{X: cx - o, Y: cy - o, W: 2 * o, H: 2 * o}, o, stroke)
	i := math.Max(0, r-sw/2)
	c.FillRoundRect(ui.Rect{X: cx - i, Y: cy - i, W: 2 * i, H: 2 * i}, i, fill)
}

// severity is severity(): a cluster's worst member, else the row's.
func (g *gPlot) severity(p *gPoint) string {
	if p.agg {
		if p.st.lost > 0 {
			return "bad"
		}
		levels := map[string]bool{}
		for _, m := range p.members {
			levels[g.severity(m)] = true
		}
		for _, l := range []string{"bad", "warn", "info", "good"} {
			if levels[l] {
				return l
			}
		}
		return "info"
	}
	return rowSeverity(p.row, g.ws.tool)
}

func (g *gPlot) paintDetails(x *ui.Ctx, c ui.Canvas, p *gPoint, clip ui.Rect) {
	t := x.Theme
	rows := pointDetails(p)
	lf := t.SansFont(10, ui.WeightNormal)
	vf := t.SansFont(10, ui.WeightSemibold)
	lw, vw := 0.0, 0.0
	for _, r := range rows {
		lw = math.Max(lw, c.MeasureText(lf, r[0]).W)
		vw = math.Max(vw, c.MeasureText(vf, r[1]).W)
	}
	vw = math.Min(vw, 260)
	lh := 15.0
	w := 8 + lw + 10 + vw + 8
	h := 6 + lh*float64(len(rows)) + 6
	bx := p.x + 12
	if bx+w > g.Bounds.Right() {
		bx = p.x - 12 - w
	}
	bx = math.Max(g.Bounds.X, bx)
	by := math.Max(g.Bounds.Y, math.Min(p.y-h/2, g.lastLayout.svg.Bottom()+20-h))
	box := ui.Rect{X: bx, Y: by, W: w, H: h}
	c.FillRoundRect(ui.Rect{X: box.X, Y: box.Y + 2, W: box.W, H: box.H}, 6, ui.Color{A: 64})
	c.FillRoundRect(box, 6, t.Panel)
	c.StrokeRoundRect(box, 6, 1, t.Border)
	for i, r := range rows {
		y := box.Y + 6 + float64(i)*lh
		c.Text(lf, t.Muted, box.X+8, y, r[0])
		c.Text(vf, t.Text, box.X+8+lw+10, y, ui.TextFits(c, vf, r[1], vw))
	}
}

func (g *gPlot) paintAxis(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	ax := g.lastLayout.axis
	ticks := gTicks(g.ws.scope, ax.W)
	f := t.MonoFont(10, ui.WeightNormal)
	if len(ticks) == 0 {
		c.Text(f, t.Muted, ax.X, ax.Y+2, "Recorded time unavailable")
		return
	}
	for i, tk := range ticks {
		w := c.MeasureText(f, tk.text).W
		at := ax.X + tk.share*ax.W
		tx := at - w/2
		switch {
		case len(ticks) == 1:
		case i == 0:
			tx = at
		case i == len(ticks)-1:
			tx = at - w
		}
		c.FillRect(ui.Rect{X: math.Round(at) - .5, Y: ax.Y, W: 1, H: 3}, t.Border)
		c.Text(f, t.Muted, tx, ax.Y+2+(18-c.MeasureText(f, "0").H)/2, tk.text)
	}
}

// navCoverage is coverage(): the displayed interval within all history.
func (g *gPlot) navCoverage() (left, width float64, ok, single bool) {
	s := g.ws.scope
	if !s.fullOK {
		return 0, 1, false, false
	}
	span := float64(s.fullB - s.fullA)
	if span <= 0 {
		return 0, 1, true, true
	}
	a := math.Max(0, math.Min(1, float64(s.navA-s.fullA)/span))
	b := math.Max(0, math.Min(1, float64(s.navB-s.fullA)/span))
	return a, math.Max(0, b-a), true, false
}

func (g *gPlot) paintNavigator(x *ui.Ctx, c ui.Canvas, metric string) {
	ws := g.ws
	s := ws.scope
	t := x.Theme
	l := g.lastLayout
	tr := l.track
	c.FillRoundRect(tr, 3, t.Panel2)
	inner := ui.Rect{X: tr.X, Y: tr.Y + 1, W: tr.W, H: tr.H - 2}
	// The overview: up to 320 time bins, each keeping its extremes.
	if s.fullOK {
		span := float64(s.fullB - s.fullA)
		fx := func(tm int64) float64 {
			if span <= 0 {
				return 500
			}
			return math.Max(0, math.Min(1000, float64(tm-s.fullA)/span*1000))
		}
		var vals []float64
		for _, p := range ws.all {
			if v, ok := p.value(metric); ok && p.tOK {
				vals = append(vals, v)
			}
		}
		sc := gValueScale(vals)
		fy := func(v float64) float64 { return 30 - (v-sc.lower)/(sc.upper-sc.lower)*25 }
		px := func(vx float64) float64 { return inner.X + vx/1000*inner.W }
		py := func(vy float64) float64 { return inner.Y + vy/34*inner.H }
		filter := ws.filterOn()
		type bin struct {
			first, last, mn, mx *gPoint
			missing, match      bool
			levels              map[string]bool
		}
		bins := map[int]*bin{}
		var order []int
		var times []int64
		for _, p := range ws.all {
			if !p.tOK {
				continue
			}
			times = append(times, p.t)
			k := int(math.Min(319, math.Floor(fx(p.t)*.32)))
			b := bins[k]
			if b == nil {
				b = &bin{first: p, last: p, levels: map[string]bool{}}
				bins[k] = b
				order = append(order, k)
			}
			b.last = p
			b.match = b.match || filter == nil || filter(p)
			b.levels[g.severity(p)] = true
			if v, ok := p.value(metric); ok {
				if b.mn == nil || v < b.mn.valueOr(metric) {
					b.mn = p
				}
				if b.mx == nil || v > b.mx.valueOr(metric) {
					b.mx = p
				}
			} else {
				b.missing = true
			}
		}
		var gaps []float64
		for i := max(1, len(times)-256); i < len(times); i++ {
			if d := times[i] - times[i-1]; d > 0 {
				gaps = append(gaps, float64(d))
			}
		}
		sortFloats(gaps)
		gapLimit := 0.0
		if len(gaps) > 0 {
			gapLimit = gaps[len(gaps)/2] * 4
		}
		c.PushClip(inner)
		var prev *gPoint
		for _, k := range order {
			b := bins[k]
			col := t.Accent
			alpha := 1.0
			if !b.match {
				alpha = .25
			}
			if b.mn != nil {
				if prev != nil && !b.missing && float64(b.first.t-prev.t) <= gapLimit {
					if _, ok := b.first.value(metric); ok {
						c.Line(ui.Point{X: px(fx(prev.t)), Y: py(fy(prev.valueOr(metric)))}, ui.Point{X: px(fx(b.first.t)), Y: py(fy(b.first.valueOr(metric)))}, 1, col.WithAlpha(alpha))
					}
				}
				var pts []ui.Point
				for _, p := range sortedByTime(b.first, b.mn, b.mx, b.last) {
					if _, ok := p.value(metric); ok {
						pts = append(pts, ui.Point{X: px(fx(p.t)), Y: py(fy(p.valueOr(metric)))})
					}
				}
				if len(pts) == 1 {
					pts = append(pts, ui.Point{X: pts[0].X + .5, Y: pts[0].Y})
				}
				c.StrokePath([][]ui.Point{pts}, 1, col.WithAlpha(alpha))
			}
			if b.missing {
				prev = nil
				level := "info"
				for _, lv := range []string{"bad", "warn", "info", "good"} {
					if b.levels[lv] {
						level = lv
						break
					}
				}
				left, right := px(fx(b.first.t)), px(fx(b.last.t))
				c.Line(ui.Point{X: left, Y: py(2)}, ui.Point{X: math.Max(left+.5, right), Y: py(2)}, 1, toneColorOf(t, level).WithAlpha(alpha))
			} else {
				prev = b.last
			}
		}
		c.PopClip()
	}
	left, width, ok, single := g.navCoverage()
	wx := tr.X + left*tr.W
	ww := width * tr.W
	shade := t.Panel.WithAlpha(.68)
	c.FillRect(ui.Rect{X: tr.X, Y: tr.Y, W: wx - tr.X, H: tr.H}, shade)
	c.FillRect(ui.Rect{X: wx + ww, Y: tr.Y, W: tr.Right() - wx - ww, H: tr.H}, shade)
	fill := .10
	if g.drag == "window" || g.navHover == "window" {
		fill = .17
	}
	win := ui.Rect{X: wx, Y: tr.Y, W: math.Max(1, ww), H: tr.H}
	c.FillRect(win, t.Accent.WithAlpha(fill))
	c.StrokeRoundRect(win, 0, 1, t.Accent)
	c.StrokeRoundRect(tr, 3, 1, t.Border)
	if ok && !single {
		for _, part := range []string{"start", "end"} {
			hx := wx
			if part == "end" {
				hx = wx + ww
			}
			h := ui.Rect{X: hx - 2.5, Y: tr.Y + tr.H/2 - 9.5, W: 5, H: 19}
			bg := t.Panel
			if g.navHover == part || g.drag == part {
				bg = t.Accent
			}
			c.FillRoundRect(ui.Rect{X: h.X - 1, Y: h.Y - 1, W: h.W + 2, H: h.H + 2}, 3, t.Panel)
			c.FillRoundRect(h, 2, bg)
			c.StrokeRoundRect(h, 2, 1, t.Accent)
		}
	}
	// The labels: first time, "Full history", last time.
	lf := t.MonoFont(9, ui.WeightNormal)
	sf := t.SansFont(9, ui.WeightNormal)
	ly := tr.Bottom() + 1
	lab := ui.Rect{X: l.nav.X + 7, Y: ly, W: l.nav.W - 14, H: 11}
	if !s.fullOK {
		c.Text(lf, t.Muted, lab.X, ly, "No recorded timeline")
		return
	}
	date := s.fullB-s.fullA >= 86400e9
	a, b := gTickTime(s.fullA, date, false), gTickTime(s.fullB, date, false)
	th := c.MeasureText(lf, "0").H
	c.Text(lf, t.Muted, lab.X, ly+(11-th)/2, a)
	bw := c.MeasureText(lf, b).W
	c.Text(lf, t.Muted, lab.Right()-bw, ly+(11-th)/2, b)
	ctx := "Full history"
	cw := c.MeasureText(sf, ctx).W
	c.Text(sf, t.Muted, lab.X+(lab.W-cw)/2, ly+(11-c.MeasureText(sf, "0").H)/2, ctx)
}

func (p *gPoint) valueOr(metric string) float64 {
	v, _ := p.value(metric)
	return v
}

func sortedByTime(ps ...*gPoint) []*gPoint {
	var out []*gPoint
	seen := map[*gPoint]bool{}
	for _, p := range ps {
		if p != nil && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].t < out[j-1].t; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func sortFloats(f []float64) {
	for i := 1; i < len(f); i++ {
		for j := i; j > 0 && f[j] < f[j-1]; j-- {
			f[j], f[j-1] = f[j-1], f[j]
		}
	}
}

// navPart is the navigator part under p: a handle, the window or nothing.
func (g *gPlot) navPart(p ui.Point) string {
	tr := g.lastLayout.track
	if !(ui.Rect{X: tr.X - 7, Y: tr.Y - 2, W: tr.W + 14, H: tr.H + 4}).Contains(p) {
		return ""
	}
	left, width, ok, single := g.navCoverage()
	if !ok || single {
		return ""
	}
	wx := tr.X + left*tr.W
	ww := width * tr.W
	if math.Abs(p.X-wx) <= 7 {
		return "start"
	}
	if math.Abs(p.X-(wx+ww)) <= 7 {
		return "end"
	}
	if p.X >= wx && p.X <= wx+ww {
		return "window"
	}
	return ""
}

// shareAt is the pointer's place across the plot, 0 to 1.
func (g *gPlot) shareAt(p ui.Point) float64 {
	svg := g.lastLayout.svg
	left, right := g.xs(svg.W)
	return math.Max(0, math.Min(1, (p.X-svg.X-left)/(right-left)))
}

// nearest is the point nearest the pointer's time (anywhere vertically).
func (g *gPlot) nearest(p ui.Point) *gPoint {
	var best *gPoint
	d := math.Inf(1)
	for _, q := range g.ws.scope.points {
		if dd := math.Abs(q.x - p.X); dd < d {
			best, d = q, dd
		}
	}
	return best
}

func (g *gPlot) Event(x *ui.Ctx, e *ui.Event) bool {
	ws := g.ws
	s := ws.scope
	if s == nil {
		return false
	}
	l := g.lastLayout
	switch e.Kind {
	case ui.MouseMove:
		if g.drag != "" {
			g.dragTo(e.Pos)
			return true
		}
		g.navHover = g.navPart(e.Pos)
		switch {
		case g.navHover == "window":
			g.Cursor = ui.CursorMove
		case g.navHover != "":
			g.Cursor = ui.CursorResizeEW
		case l.svg.Contains(e.Pos):
			g.Cursor = ui.CursorCross
		default:
			g.Cursor = ui.CursorArrow
		}
		hov := ""
		if l.svg.Contains(e.Pos) {
			if p := g.nearest(e.Pos); p != nil {
				hov = p.key
			}
		}
		if hov != ws.v.hovered {
			ws.v.hovered = hov
		}
		g.Tooltip = ""
		if g.navHover != "" {
			g.Tooltip = "Drag to move time interval. Drag the handles to resize."
		}
		x.Invalidate()
		return true
	case ui.MouseLeave:
		if g.drag == "" {
			ws.v.hovered, g.navHover = "", ""
			x.Invalidate()
		}
		return true
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		x.Focus(g)
		if part := g.navPart(e.Pos); part != "" {
			g.drag, g.dragX, g.dragA, g.dragB, g.moved = part, e.Pos.X, s.navA, s.navB, false
			x.Capture(g)
			return true
		}
		if l.svg.Contains(e.Pos) {
			g.drag, g.dragX, g.dragShare, g.dragA, g.dragB, g.dragScope, g.moved = "pan", e.Pos.X, g.shareAt(e.Pos), s.a, s.b, s, false
			x.Capture(g)
			return true
		}
		return true
	case ui.MouseUp:
		if g.drag == "pan" && !g.moved {
			if p := g.nearest(e.Pos); p != nil {
				ws.pin(p.key, false)
				ws.list.Refresh()
			}
		}
		g.drag, g.dragScope = "", nil
		x.Invalidate()
		return true
	case ui.MouseWheel:
		if e.Ctrl() || e.Alt() || e.Wheel == 0 {
			return false
		}
		px := -e.Wheel / 3 * 100
		if g.navPart(e.Pos) != "" || l.nav.Contains(e.Pos) {
			// The navigator's wheel scrolls older or newer history.
			span := float64(s.navB - s.navA)
			d := int64(px / 100 * .1 * span)
			if d != 0 && span > 0 {
				ws.navigate(s.navA+d, s.navB+d, "window")
			}
			return true
		}
		if !l.svg.Contains(e.Pos) {
			return false
		}
		dir := 1.0
		if ws.rangePref().Invert {
			dir = -1
		}
		level := ws.v.zoom * math.Pow(2, dir*math.Max(-240, math.Min(240, px))/350)
		level = math.Max(gMinZoom, math.Min(gMaxZoom, math.Round(level*1000)/1000))
		ws.zoomTo("level", level, g.shareAt(e.Pos))
		return true
	case ui.KeyDown:
		return g.key(x, e)
	}
	return false
}

func (g *gPlot) dragTo(p ui.Point) {
	ws := g.ws
	if math.Abs(p.X-g.dragX) >= 3 {
		g.moved = true
	}
	if !g.moved {
		return
	}
	if g.drag == "pan" {
		sc := g.dragScope
		if sc == nil || sc.proj == nil {
			return
		}
		d := sc.at(g.dragShare) - sc.at(g.shareAt(p))
		ws.navigate(g.dragA+d, g.dragB+d, "window")
		return
	}
	s := ws.scope
	span := float64(s.fullB - s.fullA)
	if span <= 0 {
		return
	}
	d := int64((p.X - g.dragX) / g.lastLayout.track.W * span)
	a, b := g.dragA, g.dragB
	switch g.drag {
	case "window":
		a, b = a+d, b+d
	case "start":
		a = min(a+d, b-1e6)
	case "end":
		b = max(b+d, a+1e6)
	}
	ws.navigate(a, b, g.drag)
}

// key is the plot's keyboard: arrows move between samples, Enter selects,
// Escape clears the selection.
func (g *gPlot) key(x *ui.Ctx, e *ui.Event) bool {
	ws := g.ws
	pts := ws.scope.points
	if len(pts) == 0 {
		return false
	}
	cur := ws.v.pinned
	if cur == "" {
		cur = ws.v.hovered
	}
	idx := -1
	for i, p := range pts {
		if p.key == cur {
			idx = i
		}
	}
	switch e.Key {
	case ui.KeyArrowLeft, ui.KeyArrowRight, ui.KeyHome, ui.KeyEnd:
		switch e.Key {
		case ui.KeyArrowLeft:
			if idx < 0 {
				idx = len(pts)
			}
			idx = max(0, idx-1)
		case ui.KeyArrowRight:
			idx = min(len(pts)-1, idx+1)
		case ui.KeyHome:
			idx = 0
		case ui.KeyEnd:
			idx = len(pts) - 1
		}
		if ws.v.pinned != "" {
			ws.v.pinned = pts[idx].key
			ws.list.Refresh()
		} else {
			ws.v.hovered = pts[idx].key
		}
	case ui.KeyEnter:
		if idx >= 0 {
			ws.pin(pts[idx].key, false)
			ws.list.Refresh()
		}
	case ui.KeyEscape:
		if ws.v.pinned == "" && ws.v.hovered == "" {
			return false
		}
		ws.v.pinned, ws.v.hovered = "", ""
		ws.list.Refresh()
	default:
		return false
	}
	x.Invalidate()
	return true
}
