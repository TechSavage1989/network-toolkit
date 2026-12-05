package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
)

// The traffic graph above the packet list (#packetGraphDock): the statistic
// tiles, a column chart of packets per interval and its collapse toggle.

type graphPrefs struct {
	Height    float64 `json:"height"`
	Collapsed bool    `json:"collapsed"`
	Zoom      float64 `json:"zoom"`
}

func (c *capturePrefs) graph() graphPrefs {
	g := graphPrefs{Height: 230, Zoom: 1}
	if c.store == nil {
		return c.graphLocal
	}
	var v map[string]any
	if raw := c.store.Raw("packetGraphPreferences"); raw != nil && json.Unmarshal(raw, &v) == nil {
		if f, ok := v["height"].(float64); ok {
			g.Height = math.Max(100, math.Min(600, f))
		}
		g.Collapsed = v["collapsed"] == true
		if f, ok := v["zoom"].(float64); ok && f > 0 {
			g.Zoom = f
		}
	}
	return g
}

func (c *capturePrefs) setGraph(g graphPrefs) {
	c.graphLocal = g
	if c.store != nil {
		c.store.Set("packetGraphPreferences", g)
	}
}

// packetNiceCeiling is the graph's top value.
func packetNiceCeiling(v float64) float64 {
	if !(v > 0) {
		return 1
	}
	power := math.Pow(10, math.Floor(math.Log10(v)))
	for _, step := range []float64{1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if step*power >= v {
			return step * power
		}
	}
	return 10 * power
}

// packetDurationLabel names a bar's span.
func packetDurationLabel(seconds float64) string {
	if !(seconds > 0) {
		return ""
	}
	for _, u := range []struct {
		unit string
		size float64
	}{{"h", 3600}, {"min", 60}, {"s", 1}, {"ms", .001}, {"µs", .000001}} {
		if seconds >= u.size*.9995 {
			v := seconds / u.size
			digits := 2
			if v >= 10 || math.Abs(v-math.Round(v)) < .0005 {
				digits = 0
			}
			return trimNumber(v, digits) + " " + u.unit
		}
	}
	return groupInt(int64(seconds*1e9)) + " ns"
}

func bucketSeverity(b capture.Bucket, filter string) string {
	for _, l := range []string{"error", "warn", "note"} {
		if b.Severities[l] > 0 {
			return l
		}
	}
	if filter != "any" && filter != "normal" {
		return filter
	}
	return "normal"
}

func bucketText(b capture.Bucket) string {
	s := packetLocalTime(b.Time) + " to " + packetLocalTime(b.EndTime) + " | " + groupInt(int64(b.Packets)) + " packets | " + formatBytes(float64(b.Bytes))
	measured := b.Time != nil && b.EndTime != nil && b.IntervalSeconds > 0 && math.Abs(b.EndTime.Sub(*b.Time).Seconds()-b.IntervalSeconds) < .002
	if measured {
		s += " | " + trimNumber(float64(b.Packets)/b.IntervalSeconds, 2) + " packets/s | " + trimNumber(float64(b.Bytes)*8/b.IntervalSeconds, 2) + " bit/s"
	} else {
		s += " | Rate not measured"
	}
	return s
}

type graphDock struct {
	ui.Box
	v        *packetsView
	stats    *capture.Statistics
	summary  *capture.Statistics
	key      string
	busy     bool
	tiles    *ui.Box
	collapse *ui.Button
	chart    *trafficChart
	caption  *ui.Label
	note     *ui.Label
	divider  *graphDivider

	// The time window shown (nil: the whole capture), Follow latest, and
	// the navigator's full-capture overview (graph-overview).
	window    *[2]time.Time
	follow    bool
	nav       *capture.Navigator
	navKey    string
	navBusy   bool
	span      *ui.Label
	zoomIn    *ui.Button
	zoomOut   *ui.Button
	followBtn *ui.Button
	navigator *graphNavigator
	zoomGroup *ui.Box
}

func newGraphDock(v *packetsView) *graphDock {
	g := &graphDock{v: v}
	g.Axis, g.Align = ui.AxisColumn, ui.AlignStretch
	g.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	g.tiles = ui.VBox(0)
	g.tiles.Style.Padding = ui.Sym(6, 9)
	g.collapse = smallBtn("Collapse graph", "", ui.BtnGhost, func() {
		pref := v.p.prefs.graph()
		pref.Collapsed = !pref.Collapsed
		v.p.prefs.setGraph(pref)
		g.render()
		v.p.layout()
	})
	g.follow = true
	g.zoomOut = smallBtn("−", "", ui.BtnGhost, func() { g.zoom(0.5, 0.5) })
	g.zoomOut.Label, g.zoomOut.Tooltip = "Zoom packet graph out", "Zoom out"
	g.zoomIn = smallBtn("+", "", ui.BtnGhost, func() { g.zoom(2, 0.5) })
	g.zoomIn.Label, g.zoomIn.Tooltip = "Zoom packet graph in", "Zoom in"
	fit := smallBtn("Fit", "", ui.BtnGhost, func() { g.fit() })
	fit.Label, fit.Tooltip = "Fit all retained packet history", "Fit all retained history"
	g.span = ui.Text("—", 10, ui.WeightNormal, ui.ToneMuted)
	g.zoomGroup = ui.HBox(2, g.zoomOut, g.span, g.zoomIn, fit)
	g.zoomGroup.Label = "Packet graph zoom"
	g.followBtn = smallBtn("Follow latest", "", ui.BtnGhost, func() { g.setFollow(!g.follow) })
	g.followBtn.Label = "Follow latest"
	g.followBtn.Tooltip = "Follow the newest matching packet in graph and list without opening Details"
	head := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style { return ui.Style{Padding: ui.Sym(2, 9)} },
		ui.Text("Traffic graph", 11, ui.WeightBold, ui.ToneText), ui.Spacer(), g.zoomGroup, g.followBtn, g.collapse)
	g.navigator = &graphNavigator{g: g}
	g.navigator.Focusable = true
	g.navigator.Label = "Full capture. Drag the outlined window to move through time."
	g.navigator.Cursor = ui.CursorHand
	g.chart = &trafficChart{g: g}
	g.chart.Focusable, g.chart.Cursor = true, ui.CursorHand
	g.chart.Label = "Packet graph"
	g.caption = para("", 10, ui.ToneMuted)
	g.note = para("", 10, ui.ToneMuted)
	capBox := ui.VBox(2, g.caption, g.note)
	capBox.Style.Padding = ui.Insets{Left: 9, Right: 9, Bottom: 4}
	g.divider = &graphDivider{g: g}
	g.divider.Focusable = true
	g.divider.Label = "Resize packet graph and packet list"
	g.divider.Tooltip = "Drag to resize graph area. Arrow keys resize; Home resets."
	g.divider.Cursor = ui.CursorArrow
	g.Children = []ui.Widget{g.tiles, head, g.chart, g.navigator, capBox, g.divider}
	g.render()
	return g
}

func (g *graphDock) refresh(force bool) {
	p := g.v.p
	if p.selected == "" || p.view != "packets" {
		return
	}
	g.refreshNavigator()
	g.applyFollow()
	gq := p.parameters(true)
	if g.window != nil {
		gq.Set("graph_mode", "linear")
		gq.Set("graph_start", g.window[0].UTC().Format(time.RFC3339Nano))
		gq.Set("graph_end", g.window[1].UTC().Format(time.RFC3339Nano))
	}
	graphQ := gq.Encode()
	sumQ := p.parameters(false).Encode()
	key := p.stamp() + "|" + graphQ
	if !force && g.key == key || g.busy {
		return
	}
	g.busy = true
	id, seq, stat := p.selected, p.seq, p.statFilter != ""
	type pair struct{ graph, summary *capture.Statistics }
	Go(p.shell, func() (pair, error) {
		var a, b capture.Statistics
		if err := p.get("/"+id+"/statistics?"+graphQ, &a); err != nil {
			return pair{}, err
		}
		if !stat {
			return pair{&a, &a}, nil
		}
		err := p.get("/"+id+"/statistics?"+sumQ, &b)
		return pair{&a, &b}, err
	}, func(r pair, err error) {
		g.busy = false
		if id != p.selected || seq != p.seq {
			return
		}
		if err != nil {
			p.setError(err.Error())
			return
		}
		g.stats, g.summary, g.key = r.graph, r.summary, key
		for k := range r.summary.Protocols {
			p.typeChoices[k] = true
		}
		g.v.update()
		g.render()
		p.layout()
	})
}

func (g *graphDock) render() {
	p := g.v.p
	collapsed := p.prefs.graph().Collapsed
	if collapsed {
		g.collapse.Text = "Expand graph"
	} else {
		g.collapse.Text = "Collapse graph"
	}
	g.collapse.Label = g.collapse.Text
	g.chart.Hidden, g.divider.Hidden, g.navigator.Hidden, g.zoomGroup.Hidden, g.followBtn.Hidden = collapsed, collapsed, collapsed, collapsed, collapsed
	g.followBtn.Selected = g.follow
	if start, end, ok := g.full(); ok {
		s := end.Sub(start)
		if g.window != nil {
			s = g.window[1].Sub(g.window[0])
		}
		g.span.Text = packetDurationLabel(s.Seconds())
		g.zoomOut.Disabled = g.window == nil
		g.zoomIn.Disabled = s <= time.Millisecond
	} else {
		g.span.Text = "—"
		g.zoomOut.Disabled, g.zoomIn.Disabled = true, true
	}
	g.caption.Hidden, g.note.Hidden = collapsed, true
	s := g.summary
	if s == nil {
		s = &capture.Statistics{}
	}
	total := 0
	for _, n := range s.Protocols {
		total += max(0, n)
	}
	g.tiles.Children = []ui.Widget{p.statisticSummary(s, total)}
	if g.stats != nil {
		var visible []capture.Bucket
		for _, b := range g.stats.Timeline {
			visible = append(visible, b)
		}
		g.caption.Text = "Each bar shows the packets recorded in one interval"
		if span := medianSpan(visible); span > 0 {
			g.caption.Text = "Each bar shows the packets recorded in " + packetDurationLabel(span)
		}
		if g.stats.GraphNote != "" {
			g.note.Text, g.note.Hidden = g.stats.GraphNote, collapsed
		}
	}
}

func medianSpan(rows []capture.Bucket) float64 {
	var spans []float64
	for _, b := range rows {
		if b.Time != nil && b.EndTime != nil && b.EndTime.After(*b.Time) {
			spans = append(spans, b.EndTime.Sub(*b.Time).Seconds())
		}
	}
	if len(spans) == 0 {
		return 0
	}
	for i := 1; i < len(spans); i++ {
		for j := i; j > 0 && spans[j] < spans[j-1]; j-- {
			spans[j], spans[j-1] = spans[j-1], spans[j]
		}
	}
	return spans[len(spans)/2]
}

// full is the whole capture's time range (the navigator's extent).
func (g *graphDock) full() (time.Time, time.Time, bool) {
	var a, b *time.Time
	if g.nav != nil {
		a, b = g.nav.Start, g.nav.End
	}
	if (a == nil || b == nil) && g.stats != nil {
		a, b = g.stats.Started, g.stats.Finished
	}
	if a == nil || b == nil || !b.After(*a) {
		return time.Time{}, time.Time{}, false
	}
	return *a, *b, true
}

func (g *graphDock) refreshNavigator() {
	p := g.v.p
	q := p.parameters(true).Encode()
	key := p.stamp() + "|" + q
	if g.navKey == key || g.navBusy {
		return
	}
	g.navBusy = true
	id := p.selected
	Go(p.shell, func() (*capture.Navigator, error) {
		var n capture.Navigator
		return &n, p.get("/"+id+"/graph-overview?"+q, &n)
	}, func(n *capture.Navigator, err error) {
		g.navBusy = false
		if err != nil || id != p.selected {
			return
		}
		g.nav, g.navKey = n, key
		g.render()
		p.layout()
	})
}

// applyFollow keeps a zoomed window at the newest packets while following.
func (g *graphDock) applyFollow() {
	if !g.follow || g.window == nil {
		return
	}
	_, end, ok := g.full()
	if !ok {
		return
	}
	span := g.window[1].Sub(g.window[0])
	g.window = &[2]time.Time{end.Add(-span), end}
}

// setWindow shows [a, b], clamped to the capture; the whole capture clears it.
func (g *graphDock) setWindow(a, b time.Time, follow bool) {
	start, end, ok := g.full()
	if !ok {
		return
	}
	span := b.Sub(a)
	if span >= end.Sub(start) {
		g.window = nil
	} else {
		if span < time.Millisecond {
			span = time.Millisecond
			b = a.Add(span)
		}
		if a.Before(start) {
			a, b = start, start.Add(span)
		}
		if b.After(end) {
			a, b = end.Add(-span), end
		}
		g.window = &[2]time.Time{a, b}
		follow = follow || !b.Before(end)
	}
	g.follow = follow
	g.render()
	g.refresh(false)
	g.v.p.layout()
}

// zoom scales the window by factor around the share of its width.
func (g *graphDock) zoom(factor, share float64) {
	start, end, ok := g.full()
	if !ok {
		return
	}
	a, b := start, end
	if g.window != nil {
		a, b = g.window[0], g.window[1]
	}
	span := float64(b.Sub(a))
	anchor := a.Add(time.Duration(share * span))
	next := span / factor
	na := anchor.Add(-time.Duration(share * next))
	g.setWindow(na, na.Add(time.Duration(next)), g.follow)
}

func (g *graphDock) fit() {
	g.window = nil
	g.render()
	g.refresh(false)
	g.v.p.layout()
}

// setFollow turns Follow latest on (the window and the list go to the
// newest packets) or off.
func (g *graphDock) setFollow(on bool) {
	g.follow = on
	if on {
		g.applyFollow()
		v := g.v
		if v.total > 0 {
			v.table.reveal(v.total - 1)
			v.load(max(0, v.total-packetWindowSize), false, func() {})
		}
		g.refresh(false)
	}
	g.render()
	g.v.p.layout()
}

// Layout gives the chart the saved graph height less the rest of the dock.
func (g *graphDock) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	s := g.Box.Measure(x, avail)
	if !g.v.p.prefs.graph().Collapsed {
		s.H = math.Max(s.H, g.v.p.prefs.graph().Height)
	}
	return s
}

// trafficChart is the column chart (packetTrafficHTML).
type trafficChart struct {
	ui.Node
	g     *graphDock
	hover int
	sel   int
}

const chartAxisW = 46.0

func (c *trafficChart) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 300, H: 110} }
func (c *trafficChart) Layout(_ *ui.Ctx, r ui.Rect)      { c.Bounds = r }

func (c *trafficChart) plot() ui.Rect {
	r := c.Bounds
	return ui.Rect{X: r.X + chartAxisW, Y: r.Y + 8, W: math.Max(10, r.W-chartAxisW-12), H: math.Max(10, r.H-8-18)}
}

func (c *trafficChart) rows() []capture.Bucket {
	if c.g.stats == nil {
		return nil
	}
	return c.g.stats.Timeline
}

// barRect is packetBucketGeometry over the graph's time range.
func (c *trafficChart) barRect(i int, rows []capture.Bucket, upper float64) (ui.Rect, ui.Rect) {
	pl := c.plot()
	s := c.g.stats
	var x0, x1 float64
	start, end := s.GraphStarted, s.GraphFinished
	if start == nil {
		start = s.Started
	}
	if end == nil {
		end = s.Finished
	}
	b := rows[i]
	if start != nil && end != nil && end.After(*start) && b.Time != nil && b.EndTime != nil {
		span := end.Sub(*start).Seconds()
		x0 = b.Time.Sub(*start).Seconds() / span
		x1 = b.EndTime.Sub(*start).Seconds() / span
	} else {
		x0 = float64(i) / float64(len(rows))
		x1 = float64(i+1) / float64(len(rows))
	}
	col := ui.Rect{X: pl.X + x0*pl.W, Y: pl.Y, W: math.Max(2, (x1-x0)*pl.W), H: pl.H}
	h := math.Max(0, math.Min(1, float64(b.Packets)/upper)) * pl.H
	gap := math.Min(0.6, col.W/6)
	bar := ui.Rect{X: col.X + gap, Y: pl.Bottom() - h, W: math.Max(1, col.W-2*gap), H: h}
	return col, bar
}

func (c *trafficChart) Paint(x *ui.Ctx, cv ui.Canvas) {
	th := x.Theme
	pl := c.plot()
	rows := c.rows()
	maxv := 0.0
	for _, b := range rows {
		maxv = math.Max(maxv, float64(b.Packets))
	}
	upper := packetNiceCeiling(maxv)
	f := th.SansFont(9, ui.WeightNormal)
	// Axis and grid.
	for _, frac := range []float64{0, 0.5, 1} {
		y := pl.Bottom() - frac*pl.H
		cv.FillRect(ui.Rect{X: pl.X, Y: y, W: pl.W, H: 1}, th.Line)
		label := trimNumber(upper*frac, 1)
		w := cv.MeasureText(f, label).W
		cv.Text(f, th.Muted, pl.X-6-w, y-6, label)
	}
	cv.Text(f, th.Muted, c.Bounds.X+2, pl.Y-2, "pkts")
	if len(rows) == 0 {
		msg := "No timed packets to plot."
		cv.Text(th.SansFont(10, ui.WeightNormal), th.Muted, pl.X+8, pl.Y+pl.H/2-7, msg)
		return
	}
	cv.PushClip(ui.Rect{X: pl.X, Y: c.Bounds.Y, W: pl.W, H: c.Bounds.H})
	filter := c.g.v.p.severityFilter
	for i, b := range rows {
		col, bar := c.barRect(i, rows, upper)
		if i == c.hover && x.Hovered(c) {
			cv.FillRect(col, th.AccentBg)
		}
		level := bucketSeverity(b, filter)
		color := th.Accent
		if level != "normal" {
			color = c.g.v.p.prefs.color(level)
		}
		cv.FillRect(bar, color)
		if level != "normal" && b.Severities[level] > 0 {
			cv.FillRect(ui.Rect{X: bar.X, Y: math.Max(pl.Y, bar.Y-6), W: bar.W, H: 2.5}, c.g.v.p.prefs.color(level))
		}
		if i == c.sel {
			cv.StrokeRoundRect(col, 0, 1.5, th.Text)
		}
	}
	cv.PopClip()
	// Time labels at both ends.
	s := c.g.stats
	start, end := s.GraphStarted, s.GraphFinished
	if start == nil {
		start = s.Started
	}
	if end == nil {
		end = s.Finished
	}
	if start != nil {
		cv.Text(f, th.Muted, pl.X, pl.Bottom()+3, clockOnly(*start))
	}
	if end != nil {
		t := clockOnly(*end)
		cv.Text(f, th.Muted, pl.Right()-cv.MeasureText(f, t).W, pl.Bottom()+3, t)
	}
	if x.FocusVisible(c) {
		cv.StrokeRoundRect(c.Bounds, 3, 2, th.Accent)
	}
}

func clockOnly(t time.Time) string { return resultTime(t, false, false) }

func (c *trafficChart) indexAt(p ui.Point) int {
	rows := c.rows()
	maxv := 0.0
	for _, b := range rows {
		maxv = math.Max(maxv, float64(b.Packets))
	}
	upper := packetNiceCeiling(maxv)
	for i := range rows {
		col, _ := c.barRect(i, rows, upper)
		if p.X >= col.X && p.X < col.Right() {
			return i
		}
	}
	return -1
}

func (c *trafficChart) choose(i int) {
	rows := c.rows()
	if i < 0 || i >= len(rows) {
		return
	}
	c.sel = i
	if n := rows[i].PacketNumber; n != 0 {
		v := c.g.v
		v.pendingNumber = n
		v.load(v.windowOffset(), false, func() {})
	}
}

func (c *trafficChart) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		i := c.indexAt(e.Pos)
		if i != c.hover {
			c.hover = i
			c.Tooltip = ""
			if i >= 0 {
				c.Tooltip = bucketText(c.rows()[i])
			}
			x.Invalidate()
		}
		return true
	case ui.MouseDown:
		x.Focus(c)
		c.choose(c.indexAt(e.Pos))
		return true
	case ui.MouseWheel:
		pl := c.plot()
		share := math.Max(0, math.Min(1, (e.Pos.X-pl.X)/pl.W))
		if e.Wheel > 0 {
			c.g.zoom(2, share)
		} else if e.Wheel < 0 {
			c.g.zoom(0.5, share)
		}
		return true
	case ui.KeyDown:
		n := len(c.rows())
		switch e.Key {
		case ui.KeyArrowRight:
			c.choose(min(n-1, c.sel+1))
		case ui.KeyArrowLeft:
			c.choose(max(0, c.sel-1))
		case ui.KeyHome:
			c.choose(0)
		case ui.KeyEnd:
			c.choose(n - 1)
		default:
			return false
		}
		return true
	}
	return false
}

// graphDivider resizes the graph against the list.
type graphDivider struct {
	ui.Node
	g          *graphDock
	drag       bool
	start, h0  float64
	dragHeight float64
}

func (d *graphDivider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 10, H: 6} }
func (d *graphDivider) Layout(_ *ui.Ctx, r ui.Rect)      { d.Bounds = r }
func (d *graphDivider) Paint(x *ui.Ctx, c ui.Canvas) {
	col := x.Theme.Line
	if d.drag || x.Hovered(d) || x.FocusVisible(d) {
		col = x.Theme.Accent
	}
	c.FillRect(ui.Rect{X: d.Bounds.X, Y: d.Bounds.Y + 2.5, W: d.Bounds.W, H: 1}, col)
}

func (d *graphDivider) set(h float64) {
	pref := d.g.v.p.prefs.graph()
	pref.Height = math.Round(math.Max(100, math.Min(600, h)))
	d.g.v.p.prefs.setGraph(pref)
	d.g.v.p.layout()
}

func (d *graphDivider) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		x.Focus(d)
		x.Capture(d)
		d.drag, d.start, d.h0 = true, e.Pos.Y, d.g.v.p.prefs.graph().Height
		return true
	case ui.MouseMove:
		if d.drag {
			d.set(d.h0 + e.Pos.Y - d.start)
		}
		return true
	case ui.MouseUp:
		d.drag = false
		return true
	case ui.KeyDown:
		h := d.g.v.p.prefs.graph().Height
		switch e.Key {
		case ui.KeyArrowUp:
			d.set(h - 20)
		case ui.KeyArrowDown:
			d.set(h + 20)
		case ui.KeyHome:
			d.set(230)
		default:
			return false
		}
		return true
	}
	return false
}

// String forms used by tests.
func (c *trafficChart) String() string {
	var parts []string
	for _, b := range c.rows() {
		parts = append(parts, strconv.Itoa(b.Packets))
	}
	return fmt.Sprint(strings.Join(parts, ","))
}

// graphNavigator is the full-capture strip under the graph with the shown
// window outlined (NetworkToolkitGraphNavigator).
type graphNavigator struct {
	ui.Node
	g       *graphDock
	drag    bool
	grab    float64
	preview *[2]time.Time
}

func (n *graphNavigator) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 200, H: 34} }
func (n *graphNavigator) Layout(_ *ui.Ctx, r ui.Rect)      { n.Bounds = r }

func (n *graphNavigator) track() ui.Rect {
	r := n.Bounds
	return ui.Rect{X: r.X + chartAxisW, Y: r.Y + 4, W: math.Max(10, r.W-chartAxisW-12), H: math.Max(8, r.H-8)}
}

func (n *graphNavigator) shown() (time.Time, time.Time, bool) {
	start, end, ok := n.g.full()
	if !ok {
		return start, end, false
	}
	if n.preview != nil {
		return n.preview[0], n.preview[1], true
	}
	if n.g.window != nil {
		return n.g.window[0], n.g.window[1], true
	}
	return start, end, true
}

func (n *graphNavigator) xOf(t time.Time) float64 {
	start, end, _ := n.g.full()
	tr := n.track()
	return tr.X + float64(t.Sub(start))/float64(end.Sub(start))*tr.W
}

func (n *graphNavigator) timeAt(x float64) time.Time {
	start, end, _ := n.g.full()
	tr := n.track()
	share := math.Max(0, math.Min(1, (x-tr.X)/tr.W))
	return start.Add(time.Duration(share * float64(end.Sub(start))))
}

func (n *graphNavigator) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	tr := n.track()
	c.FillRect(tr, th.Panel2)
	c.StrokeRoundRect(tr, 2, 1, th.Line)
	f := th.SansFont(9, ui.WeightNormal)
	c.Text(f, th.Muted, n.Bounds.X+2, tr.Y+tr.H/2-6, "Full")
	start, end, ok := n.g.full()
	if !ok {
		return
	}
	if n.g.nav != nil {
		peak := 0
		for _, b := range n.g.nav.Bins {
			peak = max(peak, b.Packets)
		}
		if peak > 0 {
			for _, b := range n.g.nav.Bins {
				if b.Time == nil || b.EndTime == nil {
					continue
				}
				x0, x1 := n.xOf(*b.Time), n.xOf(*b.EndTime)
				h := float64(b.Packets) / float64(peak) * (tr.H - 2)
				color := th.Accent.WithAlpha(150)
				if level := bucketSeverity(b, "any"); level != "normal" {
					color = n.g.v.p.prefs.color(level)
				}
				c.FillRect(ui.Rect{X: x0, Y: tr.Bottom() - 1 - h, W: math.Max(1, x1-x0), H: h}, color)
			}
		}
	}
	a, b, _ := n.shown()
	if a.Equal(start) && b.Equal(end) && !n.drag {
		return
	}
	box := ui.Rect{X: n.xOf(a), Y: tr.Y, W: math.Max(4, n.xOf(b)-n.xOf(a)), H: tr.H}
	c.FillRect(box, th.Accent.WithAlpha(40))
	c.StrokeRoundRect(box, 2, 1.5, th.Accent)
	if x.FocusVisible(n) {
		c.StrokeRoundRect(n.Bounds, 3, 2, th.Accent)
	}
}

func (n *graphNavigator) move(a time.Time, span time.Duration) {
	start, end, _ := n.g.full()
	if a.Before(start) {
		a = start
	}
	if a.Add(span).After(end) {
		a = end.Add(-span)
	}
	n.preview = &[2]time.Time{a, a.Add(span)}
}

func (n *graphNavigator) commit() {
	if n.preview == nil {
		return
	}
	w := *n.preview
	n.preview = nil
	_, end, _ := n.g.full()
	n.g.setWindow(w[0], w[1], !w[1].Before(end))
}

func (n *graphNavigator) Event(x *ui.Ctx, e *ui.Event) bool {
	if _, _, ok := n.g.full(); !ok {
		return false
	}
	switch e.Kind {
	case ui.MouseDown:
		x.Focus(n)
		a, b, _ := n.shown()
		span := b.Sub(a)
		x0, x1 := n.xOf(a), n.xOf(b)
		if e.Pos.X < x0 || e.Pos.X > x1 {
			// A press outside the window centres it there.
			n.move(n.timeAt(e.Pos.X).Add(-span/2), span)
			a, _, _ = n.shown()
			x0 = n.xOf(a)
		}
		n.drag, n.grab = true, e.Pos.X-x0
		x.Capture(n)
		x.Invalidate()
		return true
	case ui.MouseMove:
		if n.drag {
			a, b, _ := n.shown()
			n.move(n.timeAt(e.Pos.X-n.grab), b.Sub(a))
			x.Invalidate()
		}
		return true
	case ui.MouseUp:
		if n.drag {
			n.drag = false
			n.commit()
		}
		return true
	case ui.KeyDown:
		a, b, _ := n.shown()
		span := b.Sub(a)
		switch e.Key {
		case ui.KeyArrowLeft:
			n.move(a.Add(-span/4), span)
		case ui.KeyArrowRight:
			n.move(a.Add(span/4), span)
		case ui.KeyHome:
			start, _, _ := n.g.full()
			n.move(start, span)
		case ui.KeyEnd:
			_, end, _ := n.g.full()
			n.move(end.Add(-span), span)
		default:
			return false
		}
		n.commit()
		return true
	}
	return false
}
