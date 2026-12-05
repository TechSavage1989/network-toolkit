package tools

import (
	"encoding/json"
	"math"
	"strconv"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// graphWS is the graph workspace of Ping and Connection monitor
// (graph-workspace.js, result-timeline.js, graph-navigator.js): the run's
// statistics, the plot tabs, the response-time timeline with its
// navigator, a resizable split and the samples list.
type graphWS struct {
	ui.Box
	e       *env
	j       *appstate.Job
	jd      *jobData
	tool    string
	key     string
	v       *gView
	samples []jv
	all     []*gPoint
	keyOf   map[*jobj]string
	scope   *gScope
	dirty   bool
	plotW   float64

	rf    *resultFilters
	list  *DataList
	stats *gStats

	tabs     [2]*xbtn
	follow   *gFollow
	toggle   *xbtn
	split    *ui.Split
	timeline *ui.Box
	modeSel  *ui.Select
	tfLabel  *ui.Label
	timeSel  *ui.Select
	rangeBtn *xbtn
	zoomOut  *xbtn
	zoomIn   *xbtn
	fitBtn   *xbtn
	spanLbl  *ui.Label
	curveBtn *xbtn
	plot     *gPlot
}

// Views and workspaces live while the app runs, one per run.
var (
	graphViews     = map[string]*gView{}
	graphWorkspace = map[string]*graphWS{}
	graphOrder     []string
)

func graphTool(tool string) bool { return tool == "ping" || tool == "monitor" }

// graphFor returns the run's workspace, made once and given new samples on
// every update so that its view, focus and drags survive live results.
func (e *env) graphFor(jd *jobData, samples []jv) *graphWS {
	key := jd.j.ID + "|" + jd.j.Started
	ws := graphWorkspace[key]
	if ws == nil || ws.e != e {
		v := graphViews[key]
		if v == nil {
			v = newGView()
			graphViews[key] = v
		}
		if graphWorkspace[key] == nil {
			graphOrder = append(graphOrder, key)
		}
		ws = newGraphWS(e, jd, key, v, samples)
		graphWorkspace[key] = ws
		for len(graphOrder) > 24 {
			delete(graphWorkspace, graphOrder[0])
			delete(graphViews, graphOrder[0])
			graphOrder = graphOrder[1:]
		}
	}
	ws.setData(jd, samples)
	return ws
}

func newGraphWS(e *env, jd *jobData, key string, v *gView, samples []jv) *graphWS {
	ws := &graphWS{e: e, j: jd.j, jd: jd, tool: jd.j.Tool, key: key, v: v, dirty: true, samples: samples}
	ws.Axis, ws.Align, ws.Gap, ws.Grow = ui.AxisColumn, ui.AlignStretch, 4, 1
	ws.stats = &gStats{ws: ws}

	// The plot tabs, Follow latest and the collapse toggle.
	for i, name := range []string{"Response time (RTT)", "RTT variability"} {
		plot := []string{"rtt", "jitter"}[i]
		b := newXbtn(name, "", "ghost", 10, 4, 30, func() { ws.setPlot(plot) })
		b.Label = name
		ws.tabs[i] = b
	}
	ws.follow = &gFollow{ws: ws}
	ws.follow.Focusable, ws.follow.Cursor = true, ui.CursorHand
	ws.toggle = newXbtn("▴", "", "ghost", 12, 3, 30, func() { ws.setCollapsed(!ws.collapsed()) })
	ws.toggle.Weight, ws.toggle.MinW = ui.WeightNormal, 24
	ws.toggle.Label, ws.toggle.Tooltip = "Expand or collapse graph", "Expand or collapse graph"
	right := ui.HBox(6, ws.follow, ws.toggle)
	tabs := ui.HBox(0, ws.tabs[0], ws.tabs[1])
	spacer := &ui.Box{Node: ui.Node{Grow: 1}}
	header := ui.HBox(8, tabs, spacer, right)
	header.Align = ui.AlignCenter

	// The timeline: its view controls, then the plot.
	ws.modeSel = ui.NewSelect([]ui.Option{{Value: "linear", Text: "Linear"}, {Value: "condensed", Text: "Condensed"}}, "linear", func(m string) {
		ws.setMode(m)
	})
	ws.modeSel.Compact, ws.modeSel.FixedW = true, 150
	ws.modeSel.Label = "Graph view"
	ws.modeSel.Tooltip = "Linear uses proportional recorded time; Condensed compresses older time. Timeframe, zoom and navigation control the displayed range."
	ws.tfLabel = &ui.Label{Text: "Timeframe", Size: 10, Tone: ui.ToneMuted}
	ws.timeSel = ui.NewSelect(nil, "0", func(v string) { ws.setDuration(v) })
	ws.timeSel.Compact, ws.timeSel.FixedW = true, 107
	ws.timeSel.Label = "Graph timeframe"
	tf := ui.HBox(5, ws.tfLabel, ws.timeSel)
	tf.Align = ui.AlignCenter
	small := func(text, label string, fn func()) *xbtn {
		b := newXbtn(text, "", "ghost", 10, 6, 30, fn)
		b.Label, b.Tooltip = label, label
		return b
	}
	ws.rangeBtn = small("Range…", "Custom duration and historical date/time range", func() { ws.openRange() })
	ws.zoomOut = small("−", "Zoom out", func() { ws.zoom("out", math.NaN()) })
	ws.zoomIn = small("+", "Zoom in", func() { ws.zoom("in", math.NaN()) })
	ws.fitBtn = small("Fit", "Fit all retained history", func() { ws.fit() })
	ws.spanLbl = &ui.Label{Text: "—", Size: 10, Tone: ui.ToneMuted, Mono: true}
	zoom := ui.HBox(6, ws.zoomOut, ws.spanLbl, ws.zoomIn, ws.fitBtn)
	zoom.Align = ui.AlignCenter
	ws.curveBtn = small("Curve…", "Adjust recent-point count and the older-history compression curve", func() { ws.openCurve() })
	controls := ui.HBox(5, ws.modeSel, tf, ws.rangeBtn, zoom, ws.curveBtn)
	controls.Align = ui.AlignCenter
	controls.FixedH = 30
	ws.plot = &gPlot{ws: ws}
	ws.plot.Grow = 1
	ws.plot.Focusable = true
	ws.plot.Label = "Response time. Hover or click by sample time anywhere vertically in the plot. Drag to pan time. Use arrows to inspect, Enter to select, Escape to clear."
	ws.timeline = ui.VBox(2, controls, ws.plot)
	ws.timeline.Align = ui.AlignStretch
	ws.timeline.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Sym(6, 8)}
	}

	// The samples list.
	cfg, rf := e.resultListConfig(jd, "samples", sampleColumns(jd.j), func() []jv { return ws.samples }, "sequence", true, false)
	ws.rf = rf
	ws.rf.onChange = func() {
		ws.dirty = true
		ws.stats.sync()
		if lastCtx != nil {
			lastCtx.Invalidate()
		}
	}
	cfg.Graph = true
	// The graph's samples list has no copy buttons.
	for i := range cfg.Columns {
		cfg.Columns[i].Copy, cfg.Columns[i].CopyAtEnd = nil, false
	}
	cfg.Placeholder = "Filter samples..."
	cfg.ResetText = func() string {
		if ws.rf.active() {
			return "Clear filters"
		}
		return "Reset"
	}
	cfg.OnRow = func(r any) {
		if o, ok := r.(*jobj); ok {
			ws.pin(ws.keyOf[o], true)
		}
	}
	cfg.Selected = func(r any) bool {
		o, ok := r.(*jobj)
		return ok && ws.v.pinned != "" && ws.keyOf[o] == ws.v.pinned
	}
	ws.list = e.dataList(cfg)
	rf.list = ws.list
	results := ui.VBox(0, ws.list)
	results.Align = ui.AlignStretch
	results.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 8}
	}

	ws.split = ui.NewSplit(ws.timeline, results, .4)
	ws.split.MinA, ws.split.MinB = 230, 180
	ws.split.OnRatio = func(r float64, save bool) {
		if save {
			ws.savePrefs(func(p map[string]any) { p["ratio"] = r })
		}
	}
	ws.Children = []ui.Widget{ws.stats, header, ws.split}
	return ws
}

func (ws *graphWS) setData(jd *jobData, samples []jv) {
	ws.jd, ws.j = jd, jd.j
	if ws.all == nil || len(samples) != len(ws.samples) || len(samples) > 0 && &samples[0] != &ws.samples[0] {
		ws.samples = samples
		ws.all = gNormalize(samples)
		ws.keyOf = make(map[*jobj]string, len(ws.all))
		for _, p := range ws.all {
			if o, ok := p.row.(*jobj); ok {
				ws.keyOf[o] = p.key
			}
		}
		ws.rf.stats = field(jd.d, "statistics")
		ws.rf.sync()
		ws.list.Refresh()
		ws.dirty = true
	}
	ws.stats.sync()
}

// Preferences (graph-history.js, result-timeline.js, graph-workspace.js).

func (ws *graphWS) rangePref() gRange {
	var raw map[string]any
	ws.e.app.State.Get("graphTimeRange", &raw)
	return gNormalizeRange(raw)
}

func (ws *graphWS) setRange(patch map[string]any) {
	var raw map[string]any
	ws.e.app.State.Get("graphTimeRange", &raw)
	n := gNormalizeRange(raw)
	b, _ := json.Marshal(n)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	for k, v := range patch {
		out[k] = v
	}
	if out["allHistory"] != true {
		delete(out, "allHistory")
	}
	n = gNormalizeRange(out)
	_ = ws.e.app.State.Set("graphTimeRange", n)
}

func (ws *graphWS) mode() string {
	var p struct {
		Mode string `json:"mode"`
	}
	ws.e.app.State.Get("graphPreferences", &p)
	if p.Mode == "condensed" {
		return "condensed"
	}
	return "linear"
}

func (ws *graphWS) plotName() string {
	var p map[string]string
	ws.e.app.State.Get("graphPlotPreferences", &p)
	if p[ws.tool] == "jitter" {
		return "jitter"
	}
	return "rtt"
}

func (ws *graphWS) workspacePrefs() (float64, map[string]bool) {
	var p struct {
		Ratio     *float64        `json:"ratio"`
		Collapsed map[string]bool `json:"collapsedTools"`
	}
	ws.e.app.State.Get("graphWorkspacePreferences", &p)
	r := .4
	if p.Ratio != nil && !math.IsNaN(*p.Ratio) && !math.IsInf(*p.Ratio, 0) {
		r = math.Max(.3, math.Min(.75, *p.Ratio))
	}
	return r, p.Collapsed
}

func (ws *graphWS) savePrefs(patch func(map[string]any)) {
	r, c := ws.workspacePrefs()
	out := map[string]any{"ratio": r, "collapsedTools": map[string]bool{}}
	tools := map[string]bool{}
	for k, v := range c {
		if graphTool(k) {
			tools[k] = v
		}
	}
	out["collapsedTools"] = tools
	patch(out)
	_ = ws.e.app.State.Set("graphWorkspacePreferences", out)
}

func (ws *graphWS) collapsed() bool {
	_, c := ws.workspacePrefs()
	return c[ws.tool]
}

func (ws *graphWS) setCollapsed(on bool) {
	ws.savePrefs(func(p map[string]any) {
		t := p["collapsedTools"].(map[string]bool)
		t[ws.tool] = on
	})
	ws.invalidate()
}

func (ws *graphWS) setPlot(plot string) {
	var p map[string]any
	ws.e.app.State.Get("graphPlotPreferences", &p)
	out := map[string]any{}
	for k, v := range p {
		if (k == "ping" || k == "monitor" || k == "latency") && (v == "rtt" || v == "jitter") {
			out[k] = v
		}
	}
	out[ws.tool] = plot
	_ = ws.e.app.State.Set("graphPlotPreferences", out)
	ws.dirty = true
	ws.invalidate()
}

func (ws *graphWS) setMode(m string) {
	_ = ws.e.app.State.Set("graphPreferences", map[string]string{"mode": m})
	ws.dirty = true
	ws.invalidate()
}

// setDuration is setDuration(): a preset, then Fit.
func (ws *graphWS) setDuration(v string) {
	if v == "custom" {
		ws.openRange()
		return
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return
	}
	patch := map[string]any{"durationMs": n, "allHistory": n == 0}
	if ws.rangePref().Anchor == "range" {
		patch["anchor"] = "end"
	}
	ws.setRange(patch)
	ws.fitAll()
}

// fitAll resets every graph's view (setPreferences with fit).
func (ws *graphWS) fitAll() {
	for _, g := range graphWorkspace {
		g.resetView()
	}
	ws.invalidate()
}

func (ws *graphWS) resetView() {
	v := ws.v
	pinned := v.pinned
	*v = gView{zoom: 1, follow: pinned == "", pinned: pinned, mature: v.mature}
	ws.dirty = true
}

func (ws *graphWS) invalidate() {
	for _, g := range graphWorkspace {
		g.dirty = true
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// filterOn is a point's match with the result filters (pointMatches), nil
// when no filter is active.
func (ws *graphWS) filterOn() func(*gPoint) bool {
	p := ws.rf.pref()
	if p.Status == "all" && p.Statistic == "" {
		return nil
	}
	return func(pt *gPoint) bool {
		if pt.agg {
			for _, m := range pt.members {
				if ws.rf.matches(m.row) {
					return true
				}
			}
			return false
		}
		return ws.rf.matches(pt.row)
	}
}

func (ws *graphWS) recompute() {
	if !ws.dirty && ws.scope != nil {
		return
	}
	ws.dirty = false
	w := ws.plotW
	if w <= 0 {
		w = 744
	}
	left := math.Min(64, math.Max(24, w*.25))
	ws.scope = gCompute(ws.v, ws.all, ws.rangePref(), ws.mode() == "condensed", math.Max(1, w-gPlotPadding-left), ws.filterOn())
	ws.syncControls()
}

func (ws *graphWS) syncControls() {
	s, v, pref := ws.scope, ws.v, ws.rangePref()
	plot := ws.plotName()
	ws.tabs[0].Selected, ws.tabs[1].Selected = plot == "rtt", plot == "jitter"
	condensed := s.condensed
	ws.modeSel.Value = map[bool]string{true: "condensed", false: "linear"}[condensed]
	if condensed {
		ws.tfLabel.Text = "Recent scale"
		ws.timeSel.Tooltip = "Choose the visible duration without reducing Fit point spacing. Short windows expand to fill; All uses the saved Fit scale."
	} else {
		ws.tfLabel.Text = "Timeframe"
		ws.timeSel.Tooltip = "Choose a displayed duration; All means all retained history"
	}
	custom := pref.Anchor == "range"
	if !custom {
		custom = true
		for _, p := range gPresets {
			if p[0] == strconv.FormatFloat(pref.DurationMs, 'f', -1, 64) {
				custom = false
			}
		}
	}
	var opts []ui.Option
	for _, p := range gPresets {
		opts = append(opts, ui.Option{Value: p[0], Text: p[1]})
	}
	if custom {
		opts = append(opts, ui.Option{Value: "custom", Text: "Custom"})
		ws.timeSel.Value = "custom"
	} else {
		ws.timeSel.Value = strconv.FormatFloat(pref.DurationMs, 'f', -1, 64)
	}
	ws.timeSel.Options = opts
	ws.spanLbl.Text = s.spanText()
	ws.spanLbl.Tooltip = s.visibleText()
	ws.zoomOut.Disabled = v.zoom <= gMinZoom
	ws.zoomIn.Disabled = v.zoom >= gMaximumZoom(v, s, pref)-1e-9
	ws.curveBtn.Hidden = !condensed
	ws.curveBtn.Text = "Curve…"
	if p := s.proj; p != nil && p.curve && p.widthLimited {
		ws.curveBtn.Text = "Curve… " + strconv.Itoa(p.limit) + "/" + strconv.Itoa(int(pref.Comp.Count))
	}
	collapsed := ws.collapsed()
	ws.split.Collapsed = collapsed
	if collapsed {
		ws.toggle.Text = "▾"
	} else {
		ws.toggle.Text = "▴"
	}
	ws.split.Ratio, _ = ws.workspacePrefs()
}

func (ws *graphWS) Layout(x *ui.Ctx, r ui.Rect) {
	// --graph-min-height: 230 px, 135 px in a window 720 px high or less.
	ws.split.MinA = 230
	if h := x.WindowSize().H; h > 0 && h <= 720 {
		ws.split.MinA = 135
	}
	ws.recompute()
	ws.Box.Layout(x, r)
	if w := ws.plot.Bounds.W; w > 0 && w != ws.plotW {
		ws.plotW = w
		ws.dirty = true
		ws.recompute()
		ws.Box.Layout(x, r)
	}
}

// following is tracking(): following the newest result, not held.
func (ws *graphWS) following() bool { return ws.v.follow && ws.v.pinned == "" }

// latest is jumpLatest(): release the selection, follow the newest result.
func (ws *graphWS) latest() {
	v := ws.v
	if ws.rangePref().AllHistory && v.zoom == 1 {
		v.panSpan = 0
	}
	v.pinned, v.hovered = "", ""
	v.follow, v.viewEnd, v.manual, v.heldEnd = true, 0, false, 0
	if ws.rangePref().Anchor != "latest" {
		ws.setRange(map[string]any{"anchor": "latest"})
	}
	ws.dirty = true
	ws.invalidate()
}

// fit is the Fit button (graph navigator fit()).
func (ws *graphWS) fit() {
	v := ws.v
	v.zoom, v.manual, v.viewEnd, v.panSpan, v.handleWindow, v.followSpan = 1, false, 0, 0, false, 0
	v.follow = v.pinned == ""
	ws.dirty = true
	ws.invalidate()
}

// navigate is navigateWindow(): show [a, b] after a pan, a navigator drag
// or a zoom about a point.
func (ws *graphWS) navigate(a, b int64, part string) {
	v, s := ws.v, ws.scope
	keep := part == "start" && v.follow && v.pinned == ""
	reqB := b
	a, b = gMinimumWindow(ws.all, a, b)
	if part == "start" {
		b = reqB
	}
	if b <= a {
		return
	}
	base := v.panSpan
	if base == 0 {
		base = math.Max(1, math.Round(float64(s.b-s.a)*v.zoom))
	}
	if base <= 0 {
		base = 1e9
	}
	v.panSpan = base
	v.zoom = base / float64(b-a)
	v.manual, v.manualA, v.manualB, v.viewEnd = true, a, b, b
	v.follow = keep
	v.handleWindow = part == "start" || part == "end"
	v.followSpan = 0
	if keep {
		v.followSpan = float64(b - a)
		v.panSpan = v.followSpan
		v.manual, v.viewEnd, v.zoom = false, 0, 1
	}
	v.hovered = ""
	ws.dirty = true
	ws.invalidate()
}

// zoom is zoom(): in, out or a level, about a share of the plot.
func (ws *graphWS) zoom(action string, share float64) {
	ws.zoomTo(action, 0, share)
}

func (ws *graphWS) zoomTo(action string, level, share float64) {
	ws.recompute()
	v, s := ws.v, ws.scope
	pref := ws.rangePref()
	if v.followSpan > 0 {
		v.panSpan, v.followSpan, v.handleWindow = v.followSpan, 0, true
	}
	ceiling := gMaximumZoom(v, s, pref)
	minimum := math.Min(gMinZoom, v.zoom)
	var want float64
	switch action {
	case "in":
		want = v.zoom * 2
	case "out":
		want = math.Max(minimum, v.zoom/2)
	default:
		want = level
	}
	top := ceiling
	if action == "out" {
		top = math.Max(ceiling, v.zoom)
	}
	next := math.Max(minimum, math.Min(top, math.Max(1e-18, math.Min(1e24, want))))
	timed := 0
	for _, p := range ws.all {
		if p.tOK {
			timed++
		}
	}
	if next == v.zoom || next > v.zoom && timed < 5 {
		return
	}
	if v.manual || !math.IsNaN(share) {
		span := float64(s.b - s.a)
		if span <= 0 {
			return
		}
		base := v.panSpan
		if base == 0 {
			base = span * v.zoom
		}
		length := math.Max(1, math.Round(base/next))
		end := s.b
		if !math.IsNaN(share) {
			old := base / span
			p := math.Max(0, math.Min(1, share))
			anchor := s.at(p)
			end = anchor + int64(math.Round(s.proj.age(1-p)*old/next))
		}
		ws.navigate(end-int64(length), end, "window")
		return
	}
	v.zoom = next
	ws.dirty = true
	ws.invalidate()
}

// pin is pinPoint(): keep a sample selected and hold the view on it;
// reveal brings it into view.
func (ws *graphWS) pin(key string, reveal bool) {
	v := ws.v
	if key == "" || v.pinned == key && !reveal {
		v.pinned = ""
		ws.invalidate()
		return
	}
	v.pinned, v.follow = key, false
	if reveal {
		ws.recompute()
		s := ws.scope
		for _, p := range ws.all {
			if p.key == key && p.tOK && (p.t < s.a || p.t > s.b) {
				half := (s.b - s.a) / 2
				ws.navigate(p.t-half, p.t+half, "window")
				return
			}
		}
	}
	ws.invalidate()
}

// gStats is the complete-run statistics row (sampleRunStatistics):
// Total elapsed, then the statistics that filter the samples.
type gStats struct {
	ui.Node
	ws      *graphWS
	entries []gStat
	cells   []ui.Rect
	focus   int
}

type gStat struct {
	key, label, value, tone, hint string
	mono                          bool
}

func (g *gStats) sync() {
	ws := g.ws
	j, d := ws.j, ws.jd.d
	st := field(d, "statistics")
	sum := gSummarize(ws.all)
	// The run's statistics when it reports them (sampleRunStatistics),
	// else the retained samples'.
	rec := isRecord(st)
	n := func(k string, def float64, ok bool, fallback float64) (float64, bool) {
		if rec {
			if f, ok := numberOf(field(st, k)); ok {
				return f, true
			}
			return fallback, !math.IsNaN(fallback)
		}
		return def, ok
	}
	nan := math.NaN()
	sent, _ := n("sent", float64(sum.count), true, float64(len(ws.samples)))
	recv, _ := n("received", float64(sum.received), true, 0)
	loss, _ := n("lossPercent", sum.loss, true, 0)
	mn, mnOK := n("minMs", sum.min, sum.ok, nan)
	av, avOK := n("avgMs", sum.avg, sum.ok, nan)
	mx, mxOK := n("maxMs", sum.max, sum.ok, nan)
	ji, jiOK := n("jitterMs", sum.jit, sum.jitOK, nan)
	ms := func(v float64, ok bool, none string) string {
		if !ok {
			return none
		}
		return num(v, 2) + " ms"
	}
	lossTone := "good"
	if loss != 0 {
		lossTone = "bad"
	}
	g.entries = []gStat{
		{"", "Total elapsed", elapsedText(j.Started, j.Finished, j.Running()), "", "Total elapsed time for this run, independent of the visible graph window", true},
		{"sent", "Sent", num(sent, 2), "info", "Show all retained samples", false},
		{"received", "Received", num(recv, 2), "good", "Show successful replies", false},
		{"loss", "Loss", num(loss, 1) + "%", lossTone, "Show lost or unsuccessful samples", false},
		{"minimum", "Minimum", ms(mn, mnOK, "-"), "info", "Show replies matching the complete-run minimum, including ties", false},
		{"average", "Average", ms(av, avOK, "-"), "info", "Show measured replies contributing to the average and its reference line", false},
		{"maximum", "Maximum", ms(mx, mxOK, "-"), "info", "Show replies matching the complete-run maximum, including ties", false},
		{"jitter", "RTT variability", ms(ji, jiOK, "Not available"), "info", "Show consecutive measured pairs contributing to mean RTT change", false},
	}
}

func (g *gStats) Measure(_ *ui.Ctx, a ui.Size) ui.Size {
	// 8 + 25.2 + 16.5 + 8 inside a 1 px border.
	return ui.Size{W: a.W, H: 60 + 2}
}

func (g *gStats) Layout(_ *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	g.cells = g.cells[:0]
	n := len(g.entries)
	if n == 0 {
		return
	}
	inner := r.W - 2
	basis := 105.0*float64(n-1) + 170
	extra := math.Max(0, inner-basis) / float64(n)
	scale := math.Min(1, inner/basis)
	x := r.X + 1
	for i := range g.entries {
		b := 105.0
		if i == n-1 {
			b = 170
		}
		w := b*scale + extra
		g.cells = append(g.cells, ui.Rect{X: x, Y: r.Y + 1, W: w, H: r.H - 2})
		x += w
	}
}

func (g *gStats) at(p ui.Point) int {
	for i, c := range g.cells {
		if c.Contains(p) {
			return i
		}
	}
	return -1
}

func (g *gStats) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := g.Bounds
	c.FillRoundRect(r, 8, t.Panel2)
	active := g.ws.rf.pref().Statistic
	ptr := x.Pointer()
	c.PushClip(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2})
	for i, e := range g.entries {
		cell := g.cells[i]
		on := e.key != "" && e.key == active
		switch {
		case on:
			c.FillRect(cell, t.AccentBg)
			c.FillRect(ui.Rect{X: cell.X, Y: cell.Bottom() - 3, W: cell.W, H: 3}, t.Accent)
		case e.key != "" && x.Hovered(g) && cell.Contains(ptr):
			c.FillRect(cell, t.Hover)
		}
		if i < len(g.entries)-1 {
			c.FillRect(ui.Rect{X: cell.Right() - 1, Y: cell.Y, W: 1, H: cell.H}, t.Line)
		}
		vf := t.SansFont(18, ui.WeightSemibold)
		if e.mono {
			vf = t.MonoFont(18, ui.WeightSemibold)
		}
		col := t.Text
		if e.tone != "" {
			col = toneColorOf(t, e.tone)
		}
		w := cell.W - 24
		vy := cell.Y + 8 + (25.2-c.MeasureText(vf, "0").H)/2
		c.Text(vf, col, cell.X+12, vy, e.value)
		lf := t.SansFont(11, ui.WeightNormal)
		label := e.label
		if on {
			label += " · Clear filter"
		}
		c.Text(lf, t.Muted, cell.X+12, cell.Y+8+25.2+(16.5-c.MeasureText(lf, "0").H)/2, ui.TextFits(c, lf, label, w))
		if x.FocusVisible(g) && i == g.focusIndex() {
			c.StrokeRoundRect(ui.Rect{X: cell.X + 1, Y: cell.Y + 1, W: cell.W - 2, H: cell.H - 2}, 2, 2, t.Accent)
		}
	}
	c.PopClip()
	c.StrokeRoundRect(r, 8, 1, t.Line)
}

func (g *gStats) focusIndex() int { return max(1, g.focus) }

func (g *gStats) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		if i := g.at(e.Pos); i >= 0 {
			g.Tooltip = g.hint(i)
			if g.entries[i].key != "" {
				g.Cursor = ui.CursorHand
			} else {
				g.Cursor = ui.CursorArrow
			}
		}
		x.Invalidate()
		return true
	case ui.MouseDown:
		if i := g.at(e.Pos); i >= 0 && g.entries[i].key != "" && e.Button == ui.ButtonLeft {
			g.focus = i
			g.toggle(i)
			return true
		}
	case ui.KeyDown:
		i := g.focus
		if i < 1 {
			i = 1
		}
		switch e.Key {
		case ui.KeyArrowLeft:
			g.focus = max(1, i-1)
		case ui.KeyArrowRight:
			g.focus = min(len(g.entries)-1, i+1)
		case ui.KeyEnter, ui.KeySpace:
			g.toggle(i)
		default:
			return false
		}
		x.Invalidate()
		return true
	}
	return false
}

func (g *gStats) hint(i int) string {
	e := g.entries[i]
	if e.key != "" && e.key == g.ws.rf.pref().Statistic {
		return e.hint + " Click to clear the statistics filter."
	}
	return e.hint
}

// toggle is setStatistic(): the chosen statistic filters the samples;
// choosing it again clears it.
func (g *gStats) toggle(i int) {
	rf := g.ws.rf
	p := rf.pref()
	k := g.entries[i].key
	if p.Statistic == k {
		k = ""
	}
	p.Statistic = k
	rf.e.setResultFilter(rf.view, p)
	rf.changed()
}

// gFollow is the Follow latest button: a dot that is green while the
// graph follows the newest result, amber while a selection holds it.
type gFollow struct {
	ui.Node
	ws *graphWS
}

func (f *gFollow) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(10, ui.WeightSemibold) }

func (f *gFollow) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: math.Ceil(15 + 6 + 2 + x.Measure(f.font(x), "Follow latest").W), H: 30}
}

func (f *gFollow) Layout(_ *ui.Ctx, r ui.Rect) {
	f.Bounds = r
	ws := f.ws
	switch {
	case ws.v.pinned != "":
		f.Tooltip = "Selection held. Follow latest releases the selection and follows the newest matching result."
	case ws.v.follow:
		f.Tooltip = "Following latest matching result."
	default:
		f.Tooltip = "Time view paused. Follow latest resumes the newest matching result."
	}
	f.Label = f.Tooltip
}

func (f *gFollow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := f.Bounds
	bg, border := ui.Transparent, t.Border
	if x.Hovered(f) {
		bg, border = t.Hover, t.Faint
	}
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, border)
	dot := t.Muted
	switch {
	case f.ws.v.pinned != "":
		dot = t.Warn
	case f.ws.v.follow:
		dot = t.Good
	}
	c.FillRoundRect(ui.Rect{X: r.X + 5, Y: r.Y + r.H/2 - 2.5, W: 5, H: 5}, 2.5, dot)
	ui.TextCentered(c, f.font(x), t.Text, r.X+15+1, r, "Follow latest")
	if x.FocusVisible(f) {
		c.StrokeRoundRect(ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}, 8, 2, t.Accent)
	}
}

func (f *gFollow) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseDown && e.Button == ui.ButtonLeft || e.Kind == ui.KeyDown && (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) {
		f.ws.latest()
		return true
	}
	return false
}

// sampleColumns are the samples list's columns.
func sampleColumns(j *appstate.Job) []ListCol {
	return []ListCol{
		{ID: "sequence", Name: "#", Type: "number", Value: func(r any) any { return field(r, "sequence") }, Text: func(r any) string { return jvString(field(r, "sequence")) }},
		{ID: "address", Name: "Address", Type: "ip", Mono: true, Value: func(r any) any { return orText(fieldStr(r, "address"), j.Target) }},
		{ID: "status", Name: "Result", Value: func(r any) any { return sampleStatus(r) }, Pill: func(r any) (string, string) {
			if field(r, "success") == true {
				return "ok", sampleStatus(r)
			}
			return "timeout", sampleStatus(r)
		}},
		{ID: "rttMs", Name: "RTT", Type: "number", Value: func(r any) any {
			if field(r, "success") == true {
				if f, ok := numberOf(field(r, "rttMs")); ok {
					return f
				}
			}
			return nil
		}, Text: func(r any) string {
			if field(r, "success") == true {
				return msText(field(r, "rttMs"))
			}
			return "Not measured"
		}},
	}
}

// pointDetails is the hover and selection details of a point.
func pointDetails(p *gPoint) [][2]string {
	ms := func(v float64, ok bool) string {
		if !ok {
			return "Not measured"
		}
		return num(v, 3) + " ms"
	}
	if p.agg {
		return [][2]string{
			{"Grouped samples", strconv.Itoa(p.st.count)},
			{"History cluster", "Older results; one fixed boundary marker"},
			{"Interval start", gTickTime(p.t, true, true)},
			{"Interval end", gTickTime(p.endT, true, true)},
			{"Unsuccessful", strconv.Itoa(p.st.lost)},
			{"Minimum RTT", ms(p.st.min, p.st.ok)},
			{"Average RTT (aggregate)", ms(p.st.avg, p.st.ok)},
			{"Maximum RTT", ms(p.st.max, p.st.ok)},
		}
	}
	when := "Not recorded"
	if p.tOK {
		when = gTickTime(p.t, true, true)
	}
	jit := "No consecutive measured pair"
	if p.jitOK {
		jit = ms(p.jit, true)
	}
	clip := func(s string, n int) string {
		if r := []rune(s); len(r) > n {
			return string(r[:n]) + "…"
		}
		return s
	}
	out := [][2]string{{timeLabelText(), when}, {"Sample", p.seq}, {"Result", clip(p.status, 160)}, {"Response time", ms(p.rtt, p.rttOK)}, {"RTT change", jit}}
	if p.address != "" {
		out = append(out, [2]string{"Address", clip(p.address, 128)})
	}
	if p.error != "" {
		out = append(out, [2]string{"Error", clip(p.error, 240)})
	}
	return out
}

func timeLabelText() string {
	switch timeZoneMode {
	case "utc":
		return "UTC time"
	case "named":
		return "Time (" + timeZoneLabel() + ")"
	}
	return "Local time"
}

// toneColorOf is a severity colour, the accent for anything else.
func toneColorOf(t ui.Theme, tone string) ui.Color {
	if c, ok := severityColor(t, tone); ok {
		return c
	}
	return t.Accent
}
