package tools

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"time"
)

// The time model of the Ping and Connection monitor graph: a port of
// result-timeline.js (points, scales, the visible interval) and
// graph-history.js (time range preferences, projections, axis ticks).
// Times are Unix nanoseconds.

const (
	gMinZoom       = .25
	gMaxZoom       = 16
	gRetainedLimit = 10000
	gPlotPadding   = 12
)

var gLogFour = 2 * math.Ln2

// gPoint is one sample (normalize) or a history cluster (aggregate).
type gPoint struct {
	key            string
	index          int
	seq            string
	seqN           float64
	seqOK          bool
	t              int64
	tOK            bool
	success        bool
	rtt, jit       float64
	rttOK, jitOK   bool
	status         string
	address, error string
	row            jv
	// A history cluster: its members, summary and last time.
	agg     bool
	members []*gPoint
	st      gSummary
	endT    int64
	// Plot position of the last drawing.
	x, y float64
}

func (p *gPoint) value(metric string) (float64, bool) {
	if metric == "jitter" {
		return p.jit, p.jitOK
	}
	return p.rtt, p.rttOK
}

// gNumeric is numeric(): a finite number of at least zero.
func gNumeric(v jv) (float64, bool) {
	switch x := v.(type) {
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil && !math.IsInf(f, 0) && f >= 0 {
			return f, true
		}
		return 0, false
	}
	if f, ok := numberOf(v); ok && f >= 0 {
		return f, true
	}
	return 0, false
}

func gSampleTime(r jv) string {
	for _, k := range []string{"time", "timestamp", "observedAt", "recordedAt"} {
		if v := field(r, k); v != nil {
			if s := jvString(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func gInstant(s string) (int64, bool) {
	if !validInstant(s) {
		return 0, false
	}
	t, ok := parseTime(s)
	if !ok {
		return 0, false
	}
	return t.UnixNano(), true
}

// gNormalize is normalize(): the newest 10,000 samples with their RTT
// change from the previous measured, consecutive sample.
func gNormalize(samples []jv) []*gPoint {
	off := 0
	if len(samples) > gRetainedLimit {
		off = len(samples) - gRetainedLimit
	}
	out := make([]*gPoint, 0, len(samples)-off)
	var prev float64
	prevOK := false
	var prevSeq float64
	prevSeqOK := false
	for i, s := range samples[off:] {
		p := &gPoint{index: i, row: s}
		ts := gSampleTime(s)
		p.t, p.tOK = gInstant(ts)
		p.success = field(s, "success") == true
		if p.success {
			p.rtt, p.rttOK = gNumeric(field(s, "rttMs"))
		}
		p.seqN, p.seqOK = gNumeric(field(s, "sequence"))
		consecutive := !prevSeqOK || !p.seqOK || p.seqN == prevSeq+1
		if p.rttOK && prevOK && consecutive {
			p.jit, p.jitOK = math.Abs(p.rtt-prev), true
		}
		prev, prevOK = p.rtt, p.rttOK
		prevSeq, prevSeqOK = p.seqN, p.seqOK
		if v := field(s, "sequence"); v != nil {
			p.seq = jvString(v)
		} else {
			p.seq = strconv.Itoa(off + i + 1)
		}
		p.address = fieldStr(s, "address")
		p.status = fieldStr(s, "status")
		if p.status == "" {
			p.status = "No response"
			if p.success {
				p.status = "Reply"
			}
		}
		p.error = fieldStr(s, "error")
		if field(s, "sequence") != nil || ts != "" {
			b, _ := json.Marshal([]any{field(s, "sequence"), ts, p.address})
			p.key = string(b)
		} else {
			b, _ := json.Marshal([]any{off + i, p.rtt, p.status, p.address})
			p.key = "legacy:" + string(b)
		}
		out = append(out, p)
	}
	return out
}

// gSummary is summary().
type gSummary struct {
	count, received, lost, measured, pairs int
	loss                                   float64
	min, max, avg, jit                     float64
	jitMin, jitMax                         float64
	ok, jitOK                              bool
}

func gSummarize(points []*gPoint) gSummary {
	var s gSummary
	sum, jsum := 0.0, 0.0
	s.min, s.max, s.jitMin, s.jitMax = math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range points {
		s.count++
		if p.success {
			s.received++
		}
		if p.rttOK {
			s.measured++
			sum += p.rtt
			s.min, s.max = math.Min(s.min, p.rtt), math.Max(s.max, p.rtt)
		}
		if p.jitOK {
			s.pairs++
			jsum += p.jit
			s.jitMin, s.jitMax = math.Min(s.jitMin, p.jit), math.Max(s.jitMax, p.jit)
		}
	}
	s.lost = s.count - s.received
	if s.count > 0 {
		s.loss = float64(s.lost) / float64(s.count) * 100
	}
	if s.measured > 0 {
		s.avg, s.ok = sum/float64(s.measured), true
	}
	if s.pairs > 0 {
		s.jit, s.jitOK = jsum/float64(s.pairs), true
	}
	return s
}

// gScale is valueScale().
type gScale struct {
	min, max, lower, upper float64
	empty                  bool
}

func gValueScale(values []float64) gScale {
	if len(values) == 0 {
		return gScale{lower: 0, upper: 1, empty: true}
	}
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, v := range values {
		mn, mx = math.Min(mn, v), math.Max(mx, v)
	}
	span := mx - mn
	var margin float64
	switch {
	case span > 0:
		margin = span * .08
	case mx == 0:
		margin = math.Max(math.Abs(mx)*.05, .1)
	default:
		margin = math.Max(math.Abs(mx)*.05, math.Min(.001, mx*.1))
	}
	lower, upper := math.Max(0, mn-margin), mx+margin
	if !(upper > lower) {
		lower, upper = math.Max(0, mn-.1), mx+.1
	}
	return gScale{min: mn, max: mx, lower: lower, upper: upper}
}

// gSig formats v with at most digits significant digits, en-US grouping
// (Intl.NumberFormat maximumSignificantDigits).
func gSig(v float64, digits int) string {
	if v == 0 {
		return "0"
	}
	e := int(math.Floor(math.Log10(math.Abs(v))))
	d := digits - 1 - e
	if d < 0 {
		p := math.Pow(10, float64(-d))
		return num(math.Round(v/p)*p, 0)
	}
	if d > 20 {
		d = 20
	}
	return num(v, d)
}

// gScaleLabel is scaleLabel(): scientific when that is shorter than a long
// standard form.
func gScaleLabel(v float64, digits int) string {
	std := gSig(v, digits)
	if len(std) > 8 && v != 0 {
		e := int(math.Floor(math.Log10(math.Abs(v))))
		m := v / math.Pow(10, float64(e))
		sci := gSig(m, digits) + "E" + strconv.Itoa(e)
		if len(sci) < len(std) {
			return sci
		}
	}
	return std
}

func gScaleLabels(s gScale) [2]string {
	if s.empty {
		return [2]string{"—", "—"}
	}
	var l [2]string
	for d := 4; d <= 17; d++ {
		l = [2]string{gScaleLabel(s.upper, d), gScaleLabel(s.lower, d)}
		if l[0] != l[1] || s.upper == s.lower {
			break
		}
	}
	return l
}

// gSpanLabel is spanLabel().
func gSpanLabel(a, b int64) string {
	if b < a {
		return "—"
	}
	ns := float64(b - a)
	if ns == 0 {
		return "0 s"
	}
	for _, u := range []struct {
		n    string
		size float64
	}{{"h", 3600e9}, {"min", 60e9}, {"s", 1e9}, {"ms", 1e6}, {"µs", 1e3}, {"ns", 1}} {
		if ns >= u.size {
			return gScaleLabel(ns/u.size, 4) + " " + u.n
		}
	}
	return "<1 ns"
}

// gRange is a graphTimeRange preference (graph-history.js normalize).
type gRange struct {
	DurationMs float64 `json:"durationMs"`
	Anchor     string  `json:"anchor"`
	Start      string  `json:"start"`
	End        string  `json:"end"`
	AllHistory bool    `json:"allHistory,omitempty"`
	RecentMs   float64 `json:"recentMs"`
	Invert     bool    `json:"invertWheelZoom"`
	Comp       gComp   `json:"compression"`
}

type gComp struct {
	Count    float64 `json:"count"`
	Strength float64 `json:"strength"`
	Curve    float64 `json:"curve"`
}

func gBounded(v, lo, hi, def float64, ok bool) float64 {
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	return math.Max(lo, math.Min(hi, v))
}

func gNormalizeComp(raw map[string]any) gComp {
	f := func(k string) (float64, bool) {
		v, ok := raw[k].(float64)
		return v, ok
	}
	c, ok1 := f("count")
	s, ok2 := f("strength")
	cu, ok3 := f("curve")
	return gComp{Count: math.Round(gBounded(c, 2, 500, 12, ok1)), Strength: gBounded(s, 0, 1, .55, ok2), Curve: gBounded(cu, 0, 1, .5, ok3)}
}

func gNormalizeRange(raw map[string]any) gRange {
	r := gRange{Anchor: "latest", RecentMs: 60000}
	if d, ok := raw["durationMs"].(float64); ok && !math.IsInf(d, 0) && d >= 1000 {
		r.DurationMs = math.Min(315360000000, math.Round(d))
	}
	a, _ := raw["anchor"].(string)
	if a != "latest" && a != "end" && a != "range" {
		a = "latest"
	}
	if s, _ := raw["start"].(string); validInstant(s) {
		r.Start = s
	}
	if s, _ := raw["end"].(string); validInstant(s) {
		r.End = s
	}
	switch {
	case a == "latest":
	case r.End != "" && (a != "range" || r.Start != "" && gCompare(r.Start, r.End) <= 0):
	default:
		a = "latest"
	}
	r.Anchor = a
	r.AllHistory = raw["allHistory"] == true
	if v, ok := raw["recentMs"].(float64); ok && !math.IsInf(v, 0) {
		r.RecentMs = math.Max(1000, math.Min(86400000, math.Round(v)))
	}
	r.Invert = raw["invertWheelZoom"] == true
	c, _ := raw["compression"].(map[string]any)
	r.Comp = gNormalizeComp(c)
	return r
}

func gCompare(a, b string) int {
	x, _ := gInstant(a)
	y, _ := gInstant(b)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// gRangeLabel is label(): the caption's duration and anchor.
func gRangeLabel(p gRange) string {
	d := "All retained time"
	if n := p.DurationMs; n > 0 {
		switch {
		case math.Mod(n, 3600000) == 0:
			d = num(n/3600000, 3) + " h"
		case math.Mod(n, 60000) == 0:
			d = num(n/60000, 3) + " min"
		default:
			d = num(n/1000, 3) + " s"
		}
	}
	switch p.Anchor {
	case "latest":
		return d + " · Latest"
	case "range":
		return d + " · Custom interval"
	}
	return d + " · Chosen end time"
}

var gPresets = [][2]string{{"10000", "10s"}, {"30000", "30s"}, {"60000", "1m"}, {"300000", "5m"}, {"900000", "15m"}, {"3600000", "1h"}, {"21600000", "6h"}, {"86400000", "24h"}, {"0", "All"}}

// gCurve is a sampled compression curve (sampledCurve).
type gCurve struct {
	table    [257]float64
	integral float64
	k, q     float64
}

var gCurves = map[[2]float64]*gCurve{}

func gSampledCurve(k, q float64) *gCurve {
	key := [2]float64{k, q}
	if c, ok := gCurves[key]; ok {
		return c
	}
	c := &gCurve{k: k, q: q}
	n := 256.0
	sum := 0.0
	for i := 1; i <= 256; i++ {
		sum += (math.Exp(-k*math.Pow(float64(i-1)/n, q)) + math.Exp(-k*math.Pow(float64(i)/n, q))) / (2 * n)
		c.table[i] = sum
	}
	for i := range c.table {
		c.table[i] /= sum
	}
	c.integral = sum
	if len(gCurves) >= 64 {
		for k := range gCurves {
			delete(gCurves, k)
			break
		}
	}
	gCurves[key] = c
	return c
}

func gCompressionCurve(p gComp) *gCurve {
	return gSampledCurve(.5+p.Strength*7.5, .3+p.Curve*3.7)
}

func (c *gCurve) distance(u float64) float64 {
	x := math.Max(0, math.Min(1, u)) * 256
	i := math.Min(255, math.Floor(x))
	n := int(i)
	return c.table[n] + (c.table[n+1]-c.table[n])*(x-i)
}

func (c *gCurve) inverse(y float64) float64 {
	v := math.Max(0, math.Min(1, y))
	lo, hi := 0, 256
	for hi-lo > 1 {
		m := (hi + lo) >> 1
		if c.table[m] < v {
			lo = m
		} else {
			hi = m
		}
	}
	span := c.table[hi] - c.table[lo]
	f := 0.0
	if span != 0 {
		f = (v - c.table[lo]) / span
	}
	return (float64(lo) + f) / 256
}

// gProjection maps a sample's age before end to a share of the plot
// width: linear, or the condensed curve (sampleProjection).
type gProjection struct {
	curve                                        bool
	end                                          int64
	span                                         float64 // linear
	horizon, baseHorizon, recent, recentShare    float64
	tail, slope, distanceScale                   float64
	c                                            *gCurve
	count, requested, limit                      int
	widthLimited, filled, fitted, windowed       bool
	startup                                      bool
	windowStart, windowEnd, recordedA, recordedB int64
	hasWindow, hasRecorded                       bool
}

func (p *gProjection) start() int64 {
	if p.curve {
		return p.end - int64(math.Round(p.horizon))
	}
	return p.end - int64(math.Round(p.span))
}

func (p *gProjection) distance(age float64) float64 {
	if !p.curve {
		if p.span > 0 {
			return age / p.span
		}
		return 0
	}
	var d float64
	if age <= p.recent {
		d = math.Max(0, age) * p.slope
	} else {
		d = p.recentShare + (1-p.recentShare)*p.c.distance((age-p.recent)/p.tail)
	}
	s := p.distanceScale
	if s == 0 {
		s = 1
	}
	return d * s
}

func (p *gProjection) age(d float64) float64 {
	if !p.curve {
		return math.Max(0, d) * p.span
	}
	s := p.distanceScale
	if s == 0 {
		s = 1
	}
	d /= s
	if d <= p.recentShare {
		return math.Max(0, d) / p.slope
	}
	return p.recent + p.tail*p.c.inverse((d-p.recentShare)/(1-p.recentShare))
}

func gSortedTimes(points []*gPoint) []int64 {
	var ts []int64
	for _, p := range points {
		if p.tOK {
			ts = append(ts, p.t)
		}
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	return ts
}

func gCadence(ts []int64) float64 {
	var gaps []float64
	for i := max(1, len(ts)-256); i < len(ts); i++ {
		if g := float64(ts[i] - ts[i-1]); g > 0 {
			gaps = append(gaps, g)
		}
	}
	sort.Float64s(gaps)
	if len(gaps) == 0 {
		return 0
	}
	return gaps[len(gaps)/2]
}

func gSampleProjection(points []*gPoint, condensed bool, width, referenceMs float64, comp gComp, filled bool) *gProjection {
	ts := gSortedTimes(points)
	if len(ts) == 0 {
		return nil
	}
	a, b := ts[0], ts[len(ts)-1]
	if referenceMs <= 0 {
		referenceMs = 30000
		if condensed {
			referenceMs = 10000
		}
	}
	reference := math.Max(1, referenceMs) * 1e6
	elapsed := float64(b - a)
	if !condensed {
		span := math.Max(reference, elapsed)
		if filled {
			span = elapsed
		}
		return &gProjection{end: b, span: span, filled: filled && len(ts) > 1}
	}
	cad := gCadence(ts)
	if cad == 0 {
		cad = 1e9
	}
	w := math.Max(1, width)
	step := math.Max(.000001, w*cad/reference)
	slope := step / (w * cad)
	limit := max(1, int(math.Floor(w*.65/math.Max(6, step)))+1)
	count := min(int(comp.Count), limit)
	ageFor := func(n int) float64 {
		if len(ts) >= n {
			return float64(b - ts[len(ts)-n])
		}
		return float64(n-1) * cad
	}
	for count > 1 && ageFor(count)*slope > .65 {
		count--
	}
	if count < int(comp.Count) {
		limit = min(limit, count)
	}
	recent := ageFor(count)
	share := recent * slope
	c := gCompressionCurve(comp)
	tail := (1 - share) / (slope * c.integral)
	horizon := recent + tail
	return &gProjection{curve: true, end: b, horizon: horizon, recent: recent, recentShare: share, tail: tail, c: c, slope: slope,
		count: count, requested: int(comp.Count), limit: limit, widthLimited: int(comp.Count) > limit, filled: elapsed >= horizon}
}

func gFitProjection(p *gProjection, span float64) *gProjection {
	if p == nil || !p.curve || !(span > 0) || span >= p.horizon {
		return p
	}
	q := *p
	recent := math.Min(p.recent, span)
	tail := span - recent
	slope := math.Max(p.slope, 1/span)
	target := 1.0
	if tail > 0 {
		target = math.Max(0, math.Min(1, (1/slope-recent)/tail))
	}
	lo, hi := 0.0, p.c.k
	for i := 0; i < 36; i++ {
		mid := (lo + hi) / 2
		if gSampledCurve(mid, p.c.q).integral > target {
			lo = mid
		} else {
			hi = mid
		}
	}
	q.c = gSampledCurve((lo+hi)/2, p.c.q)
	q.recent, q.tail, q.slope, q.recentShare, q.horizon = recent, tail, slope, recent*slope, span
	q.filled, q.fitted = true, true
	return &q
}

// gScaleProjection is scaleProjection(): a selected interval limits which
// samples show without changing the condensed spacing, unless a shorter
// window must be stretched to fill the plot.
func gScaleProjection(p *gProjection, a, b int64, fill bool, first, last int64, hasFL bool) *gProjection {
	if p == nil || b <= a {
		return p
	}
	q := *p
	span := float64(b - a)
	if !p.curve {
		q.end, q.span, q.filled = b, span, true
		q.windowStart, q.windowEnd, q.hasWindow = a, b, true
		return &q
	}
	pin := fill && hasFL && first >= a && last <= b && last > first
	finish, extent := b, span
	if pin {
		finish, extent = last, float64(last-first)
	}
	base := *p
	if p.baseHorizon > 0 {
		base.horizon = p.baseHorizon
	}
	base.distanceScale = 1
	horizon := base.horizon
	if fill {
		horizon = math.Min(extent, base.horizon)
	}
	d := base.distance(horizon)
	q = base
	q.end, q.horizon, q.baseHorizon = finish, horizon, base.horizon
	q.windowStart, q.windowEnd, q.hasWindow = a, b, true
	q.recordedA, q.recordedB, q.hasRecorded = first, last, pin
	q.distanceScale = 1
	if fill && d > 0 {
		q.distanceScale = math.Max(1, 1/d)
	}
	q.filled, q.windowed, q.startup = fill, true, !fill
	return &q
}

// gMinimumWindow is minimumSampleWindow(): an interval holds at least five
// samples or two seconds of them.
func gMinimumWindow(points []*gPoint, a, b int64) (int64, int64) {
	ts := gSortedTimes(points)
	if len(ts) < 5 || b < ts[0] || a > ts[len(ts)-1] {
		return a, b
	}
	need := min(5, len(ts))
	floor := int64(2e9)
	if full := ts[len(ts)-1] - ts[0]; full < floor {
		floor = full
	}
	first := -1
	for i, t := range ts {
		if t >= a {
			first = i
			break
		}
	}
	last := len(ts) - 1
	for last >= 0 && ts[last] > b {
		last--
	}
	if first >= 0 && last-first+1 >= need && ts[last]-ts[first] >= floor {
		return a, b
	}
	last = max(need-1, min(len(ts)-1, last))
	first = max(0, last-need+1)
	for first > 0 && ts[last]-ts[first] < floor {
		first--
	}
	for last < len(ts)-1 && ts[last]-ts[first] < floor {
		last++
	}
	if b-a <= ts[last]-ts[first] {
		return ts[first], ts[last]
	}
	s, e := a, b
	if ts[first] < a {
		s = ts[first]
	}
	if ts[last] > b {
		e = ts[last]
	}
	return s, e
}

func gReferenceFloor(points []*gPoint) float64 {
	ts := gSortedTimes(points)
	if len(ts) < 5 {
		return 0
	}
	return math.Max(2000, float64(ts[len(ts)-1]-ts[len(ts)-5])/1e6+.000001)
}

// gView is a graph's view state (the model fields of result-timeline.js
// that are not data): kept per run while the app runs, never saved.
type gView struct {
	zoom             float64
	follow           bool
	viewEnd          int64
	manual           bool
	manualA, manualB int64
	panSpan          float64
	followSpan       float64
	handleWindow     bool
	mature           bool
	pinned, hovered  string
	heldEnd          int64
}

func newGView() *gView { return &gView{zoom: 1, follow: true} }

// gScope is the computed view: the displayed points and the time mapping.
type gScope struct {
	all, raw, points []*gPoint
	proj             *gProjection
	a, b             int64 // the visible interval
	timed            bool
	condensed        bool
	windowed, floor  bool
	historyCluster   bool
	fullA, fullB     int64
	fullOK           bool
	navA, navB       int64
	stats            gSummary
	rtt, jitter      gScale
}

func (s *gScope) fraction(t int64) float64 {
	if s.proj == nil {
		return math.NaN()
	}
	return 1 - s.proj.distance(float64(s.proj.end-t))
}

func (s *gScope) at(share float64) int64 {
	p := s.proj
	return p.end - int64(math.Round(p.age(1-math.Max(0, math.Min(1, share)))))
}

// gCompute is selectPoints and refreshModel.
func gCompute(v *gView, all []*gPoint, pref gRange, condensed bool, width float64, filter func(*gPoint) bool) *gScope {
	s := &gScope{all: all, condensed: condensed}
	ts := gSortedTimes(all)
	if len(ts) == 0 {
		s.points = all
		s.raw = all
		s.finish()
		return s
	}
	s.timed, s.fullA, s.fullB, s.fullOK = true, ts[0], ts[len(ts)-1], true
	last := ts[len(ts)-1]
	if filter != nil && !(pref.AllHistory && v.zoom == 1 && v.follow) {
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].tOK && filter(all[i]) {
				last = all[i].t
				break
			}
		}
	}
	if v.heldEnd != 0 {
		last = v.heldEnd
	}
	end := last
	if pref.Anchor != "latest" {
		end, _ = gInstant(pref.End)
	}
	start := ts[0]
	switch {
	case pref.Anchor == "range":
		start, _ = gInstant(pref.Start)
	case pref.DurationMs > 0:
		start = end - int64(pref.DurationMs*1e6)
	}
	if v.followSpan > 0 && v.follow && v.pinned == "" {
		start = end - int64(v.followSpan)
	} else if v.panSpan > 0 {
		start = end - int64(v.panSpan)
	}
	enabled := pref.DurationMs > 0 || pref.Anchor != "latest"
	windowed := condensed && (pref.DurationMs > 0 || pref.Anchor == "range" || v.manual) || v.followSpan > 0 || v.handleWindow
	s.windowed = windowed
	a, b := start, end
	if (!condensed || windowed) && v.panSpan == 0 {
		na, nb := gMinimumWindow(all, a, b)
		s.floor = windowed && (na != a || nb != b)
		a, b = na, nb
	}
	baseA, baseB := a, b
	switch {
	case v.manual:
		a, b = v.manualA, v.manualB
	case condensed && !windowed:
	default:
		if b <= a {
			a = b - 1e9
		}
		z := v.zoom
		if v.followSpan > 0 {
			z = 1
		}
		span := math.Max(1, math.Round(float64(b-a)/math.Max(1e-18, z)))
		if v.viewEnd != 0 {
			b = v.viewEnd
		}
		a = b - int64(span)
	}
	if na, nb := gMinimumWindow(all, a, b); na != a || nb != b {
		s.floor = s.floor || windowed
		a, b = na, nb
		if v.manual {
			v.manualA, v.manualB = a, b
		}
		if !condensed || windowed {
			if base, span := float64(baseB-baseA), float64(b-a); base > 0 && span > 0 {
				v.zoom = base / span
			}
		}
	}
	var visible []*gPoint
	for _, p := range all {
		if p.tOK && p.t >= a && p.t <= b {
			visible = append(visible, p)
		}
	}
	sort.SliceStable(visible, func(i, j int) bool { return visible[i].t < visible[j].t })
	in := map[int]bool{}
	for _, p := range visible {
		in[p.index] = true
	}
	raw := make([]*gPoint, len(visible))
	for i, p := range visible {
		q := *p
		if !in[p.index-1] {
			q.jitOK = false
		}
		raw[i] = &q
	}
	s.raw = raw
	floorMs := 0.0
	if condensed {
		floorMs = gReferenceFloor(visible)
	}
	baseRef := 0.0
	if !(condensed && windowed) {
		baseRef = pref.DurationMs
	}
	if baseRef == 0 {
		if condensed {
			baseRef = pref.RecentMs / 6
		} else {
			baseRef = pref.RecentMs / 2
		}
	}
	baseRef = math.Max(baseRef, floorMs)
	reqRef := baseRef / v.zoom
	if !windowed && floorMs > reqRef {
		reqRef = floorMs
		if !v.manual {
			v.zoom = baseRef / floorMs
		}
	}
	var span float64
	if len(visible) > 0 {
		span = float64(visible[len(visible)-1].t - visible[0].t)
	}
	manual := v.manual || pref.Anchor == "range"
	filled := v.mature || manual || enabled && s.fullA <= a || span >= reqRef*1e6
	ref := reqRef
	if windowed {
		ref = baseRef
	}
	proj := gSampleProjection(visible, condensed, width, ref, pref.Comp, filled)
	if windowed && proj != nil {
		fill := v.mature || float64(b-s.fullA) >= proj.horizon
		var f, l int64
		if len(visible) > 0 {
			f, l = visible[0].t, visible[len(visible)-1].t
		}
		proj = gScaleProjection(proj, a, b, fill, f, l, len(visible) > 0)
	}
	if proj != nil && proj.filled {
		v.mature = true
	}
	if condensed && !windowed && v.mature && !manual && proj != nil && !proj.filled && span > 0 {
		proj = gFitProjection(proj, span)
	}
	if proj == nil {
		// No timed sample is visible: the interval itself, linearly.
		proj = &gProjection{end: b, span: float64(b - a)}
	}
	s.proj = proj
	if proj.hasWindow {
		s.a, s.b = proj.windowStart, proj.windowEnd
	} else {
		s.a, s.b = proj.start(), proj.end
	}
	points := make([]*gPoint, 0, len(raw))
	if condensed && proj.curve {
		cutoff := proj.start()
		var old []*gPoint
		for _, p := range raw {
			if p.t <= cutoff {
				old = append(old, p)
			} else {
				points = append(points, p)
			}
		}
		if len(old) == 1 && (proj.fitted || manual || windowed) {
			points = append([]*gPoint{old[0]}, points...)
		} else if len(old) > 0 {
			points = append([]*gPoint{gAggregate(old)}, points...)
			s.historyCluster = true
		}
	} else {
		points = append(points, raw...)
	}
	s.points = points
	s.navA, s.navB = a, b
	if !windowed && len(raw) > 0 {
		s.navA, s.navB = raw[0].t, raw[len(raw)-1].t
	}
	s.finish()
	return s
}

func (s *gScope) finish() {
	s.stats = gSummarize(s.raw)
	var rv, jv []float64
	for _, p := range s.raw {
		if p.rttOK {
			rv = append(rv, p.rtt)
		}
		if p.jitOK {
			jv = append(jv, p.jit)
		}
	}
	s.rtt, s.jitter = gValueScale(rv), gValueScale(jv)
}

// gAggregate is aggregate(): older samples shown as one history cluster.
func gAggregate(items []*gPoint) *gPoint {
	st := gSummarize(items)
	first, last := items[0], items[len(items)-1]
	b, _ := json.Marshal([]any{first.key, last.key, st.count})
	return &gPoint{key: "history:" + string(b), agg: true, members: items, st: st, t: first.t, tOK: first.tOK, endT: last.t,
		seq: first.seq + " to " + last.seq, success: st.lost == 0, rtt: st.avg, rttOK: st.ok, jit: st.jit, jitOK: st.jitOK,
		status: "Historical cluster: " + strconv.Itoa(st.count) + " samples, " + strconv.Itoa(st.lost) + " unsuccessful", address: first.address}
}

// share is a point's place across the plot (coordinate()).
func (s *gScope) share(i int) float64 {
	p := s.points[i]
	if p.agg {
		return 0
	}
	if s.timed && p.tOK {
		if f := s.fraction(p.t); !math.IsNaN(f) {
			return math.Max(0, math.Min(1, f))
		}
	}
	return float64(i) / math.Max(1, float64(len(s.points)-1))
}

// visibleText is visibleInterval(): "59 s visible", "… selected · … recorded".
func (s *gScope) visibleText() string {
	if !s.timed {
		return "— visible"
	}
	a := s.a
	if len(s.points) > 0 && s.points[0].agg && !s.windowed {
		a = s.points[0].t
	}
	out := gSpanLabel(a, s.b)
	if p := s.proj; p != nil && p.hasRecorded && (p.recordedA != a || p.recordedB != s.b) {
		out += " selected · " + gSpanLabel(p.recordedA, p.recordedB) + " recorded"
	} else {
		out += " visible"
	}
	if s.condensed {
		out += " · nonlinear"
		if len(s.points) > 0 && s.points[0].agg {
			out += " · includes history cluster"
		}
	}
	return out
}

// spanText is the zoom label between − and +.
func (s *gScope) spanText() string {
	if !s.timed {
		return "—"
	}
	a := s.a
	if len(s.points) > 0 && s.points[0].agg && !s.windowed {
		a = s.points[0].t
	}
	return gSpanLabel(a, s.b)
}

// gMaximumZoom is maximumZoom().
func gMaximumZoom(v *gView, s *gScope, pref gRange) float64 {
	timed := 0
	for _, p := range s.all {
		if p.tOK {
			timed++
		}
	}
	if timed < 5 {
		return v.zoom
	}
	if s.condensed && !s.windowed && !v.manual {
		floor := gReferenceFloor(s.raw)
		ref := pref.DurationMs
		if ref == 0 {
			ref = pref.RecentMs / 6
		}
		if ref == 0 {
			ref = 10000
		}
		ref = math.Max(ref, floor)
		if floor > 0 {
			return ref / floor
		}
		return gMaxZoom
	}
	a, b := gMinimumWindow(s.all, s.b, s.b)
	base := v.panSpan
	if base == 0 {
		base = float64(s.b-s.a) * v.zoom
	}
	if b > a && base > 0 {
		return base / float64(b-a)
	}
	return v.zoom
}

// gTickTime is NetworkToolkitResultTime.format without the zone.
func gTickTime(t int64, date, millis bool) string {
	tt := zoned(time.Unix(0, t))
	layout := "03:04:05"
	if hour24 {
		layout = "15:04:05"
	}
	if millis {
		layout += ".000"
	}
	if !hour24 {
		layout += " PM"
	}
	if date {
		layout = "01/02/2006, " + layout
	}
	return tt.Format(layout)
}

// gTick is one time-axis label at a share of the plot width.
type gTick struct {
	share float64
	text  string
}

// gTicks is axisHTML(): 2 to 8 evenly spaced labels that fit the width.
func gTicks(s *gScope, width float64) []gTick {
	if !s.timed || s.proj == nil {
		return nil
	}
	p := s.proj
	spanMs := p.span / 1e6
	if p.curve {
		spanMs = p.horizon / 1e6
	}
	if !s.condensed && s.a == s.b {
		share := .5
		return []gTick{{share, gTickTime(s.a, false, true)}}
	}
	date := spanMs >= 86400000
	minLabel := 85.0
	switch {
	case date:
		minLabel = 150
	case spanMs < 10000:
		minLabel = 125
	case !hour24:
		minLabel = 110
	}
	ms := spanMs < 10000
	count := max(2, min(8, int(math.Floor(math.Max(1, width)/minLabel))+1))
	label := func(sh float64) string { return gTickTime(s.at(sh), date, ms) }
	seen := map[string]bool{}
	for i := 0; i < count; i++ {
		l := label(float64(i) / float64(count-1))
		if seen[l] {
			ms = true
			break
		}
		seen[l] = true
	}
	est := 0.0
	for _, sh := range []float64{0, .5, 1} {
		est = math.Max(est, float64(len([]rune(label(sh)))))
	}
	est *= 6.2
	for count > 2 && width/float64(count-1) < est*1.55+8 {
		count--
	}
	out := make([]gTick, count)
	for i := range out {
		sh := float64(i) / float64(count-1)
		l := label(sh)
		if s.condensed && i == 0 {
			if s.historyCluster {
				l = "History"
			} else if s.a <= s.at(sh) {
				l = "≤ " + l
			}
		}
		out[i] = gTick{sh, l}
	}
	return out
}
