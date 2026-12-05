package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func gSamples(n int, every time.Duration, rtt func(i int) (float64, bool)) []jv {
	start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	out := make([]jv, n)
	for i := range out {
		o := newObj()
		o.set("sequence", float64(i+1))
		o.set("time", start.Add(time.Duration(i)*every).Format(time.RFC3339Nano))
		o.set("address", "192.0.2.10")
		v, ok := rtt(i)
		o.set("success", ok)
		if ok {
			o.set("rttMs", v)
			o.set("status", "Reply")
		} else {
			o.set("status", "Timed out")
		}
		out[i] = o
	}
	return out
}

func TestGraphValueScaleAndLabels(t *testing.T) {
	s := gValueScale([]float64{7.1, 12.7, 18.3})
	if l := gScaleLabels(s); l != [2]string{"19.2", "6.204"} {
		t.Fatalf("labels %q", l)
	}
	if e := gValueScale(nil); !e.empty || gScaleLabels(e) != [2]string{"—", "—"} {
		t.Fatalf("empty scale %+v", e)
	}
	for in, want := range map[[2]int64]string{{0, 59e9}: "59 s", {0, 598.98e9}: "9.983 min", {0, 0}: "0 s", {0, 1500e6}: "1.5 s", {0, 7200e9}: "2 h"} {
		if got := gSpanLabel(in[0], in[1]); got != want {
			t.Errorf("span %v = %q, want %q", in, got, want)
		}
	}
}

func TestGraphLinearShowsAllRetainedTime(t *testing.T) {
	hour24 = false
	all := gNormalize(gSamples(60, time.Second, func(i int) (float64, bool) { return 10 + float64(i%7), i != 40 }))
	v := newGView()
	s := gCompute(v, all, gNormalizeRange(nil), false, 880, nil)
	if got := s.visibleText(); got != "59 s visible" {
		t.Fatalf("visible %q", got)
	}
	if len(s.points) != 60 || s.share(0) != 0 || s.share(59) != 1 {
		t.Fatalf("points %d, shares %v %v", len(s.points), s.share(0), s.share(59))
	}
	ticks := gTicks(s, 880)
	if len(ticks) != 8 || ticks[0].text != "09:00:00 AM" || ticks[7].text != "09:00:59 AM" {
		t.Fatalf("ticks %+v", ticks)
	}
	// The lost sample has no RTT and breaks the pairs around it.
	if all[40].rttOK || all[41].jitOK || !all[42].jitOK {
		t.Fatalf("pairs around the lost sample")
	}
}

func TestGraphZoomKeepsFiveSamples(t *testing.T) {
	all := gNormalize(gSamples(60, time.Second, func(i int) (float64, bool) { return 5, true }))
	v := newGView()
	v.zoom = 16
	pref := gNormalizeRange(map[string]any{"durationMs": 10000.0})
	s := gCompute(v, all, pref, false, 880, nil)
	if n := len(s.points); n < 5 {
		t.Fatalf("%d samples at the floor", n)
	}
	if s.b-s.a < 2e9 {
		t.Fatalf("window %v under two seconds", time.Duration(s.b-s.a))
	}
}

func TestGraphCondensedGroupsOlderHistory(t *testing.T) {
	all := gNormalize(gSamples(600, time.Second, func(i int) (float64, bool) { return 5 + float64(i%9), true }))
	v := newGView()
	s := gCompute(v, all, gNormalizeRange(nil), true, 880, nil)
	if !s.historyCluster || !s.points[0].agg {
		t.Fatalf("no history cluster: %d points", len(s.points))
	}
	if got := gTicks(s, 880)[0].text; got != "History" {
		t.Fatalf("first tick %q", got)
	}
	if !strings.Contains(s.visibleText(), "nonlinear · includes history cluster") {
		t.Fatalf("visible %q", s.visibleText())
	}
	// Newest samples are evenly spaced, older ones compressed.
	n := len(s.points)
	d1 := s.share(n-1) - s.share(n-2)
	d2 := s.share(2) - s.share(1)
	if !(d1 > d2) {
		t.Fatalf("recent spacing %v not wider than old %v", d1, d2)
	}
}

func TestGraphParsesUserTimes(t *testing.T) {
	timeZoneMode = "utc"
	defer func() { timeZoneMode = "" }()
	got, err := gParseUserTime("2026-10-26 2:30:05 PM")
	if err != nil || got != "2026-10-26T14:30:05.000000000Z" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := gParseUserTime("2026-10-26 13:30 PM"); err == nil {
		t.Fatal("accepted hour 13 PM")
	}
	if got, err := gParseUserTime("2026-10-26T14:30:00+02:00"); err != nil || got != "2026-10-26T14:30:00+02:00" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestSplitKeepsMinimumHeights(t *testing.T) {
	a, b := &ui.Box{}, &ui.Box{}
	s := ui.NewSplit(a, b, .4)
	s.MinA, s.MinB = 230, 180
	var saved float64
	s.OnRatio = func(r float64, save bool) {
		if save {
			saved = r
		}
	}
	x := &ui.Ctx{}
	s.Layout(x, ui.Rect{W: 900, H: 430})
	if a.Bounds.H != 230 || b.Bounds.H != 182 {
		t.Fatalf("heights %v %v", a.Bounds.H, b.Bounds.H)
	}
	s.Layout(x, ui.Rect{W: 900, H: 1018})
	if a.Bounds.H != 400 || b.Bounds.H != 600 {
		t.Fatalf("40/60 split %v %v", a.Bounds.H, b.Bounds.H)
	}
	s.Children[1].Event(x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd})
	if saved != .75 {
		t.Fatalf("End saved %v", saved)
	}
	s.Collapsed = true
	s.Layout(x, ui.Rect{W: 900, H: 430})
	if !a.Hidden || b.Bounds.H != 430 {
		t.Fatalf("collapsed %v %v", a.Hidden, b.Bounds.H)
	}
}

func TestGraphWorkspaceFiltersAndSavesItsSettings(t *testing.T) {
	nativeuitest.LoadIcons(t)
	job := diagJobs(t)["ping"]
	h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
	diagPanelViews["ping"] = "results"
	defer delete(diagPanelViews, "ping")
	h.shell.Show("ping")
	h.pump(func() bool { return strings.Contains(h.painted(), "Full history") })
	var ws *graphWS
	for _, g := range graphWorkspace {
		if g.j.ID == job["id"] {
			ws = g
		}
	}
	if ws == nil {
		t.Fatal("no workspace")
	}
	p := h.painted()
	for _, w := range []string{"Total elapsed", "00:00:59", "Not available", "Response time (RTT)", "Follow latest", "Linear", "Range…", "59 s", "Fit", "Response time · ms · 59 s visible", "19.2", "6.204", "09:00:00 AM", "Full history", "All retained time · Latest", "All statuses", "Recorded"} {
		if !strings.Contains(p, w) {
			t.Errorf("missing %q", w)
		}
	}
	// Loss filters the samples to the lost one; again clears it.
	ws.stats.toggle(3)
	h.ui.Layout()
	if p := h.painted(); !strings.Contains(p, "1-1 of") || !strings.Contains(p, "Loss · Clear") || !strings.Contains(p, "Clear filters") {
		t.Fatalf("loss filter: %s", p)
	}
	raw := string(ws.e.app.State.Raw("resultFilters"))
	if !strings.Contains(raw, `"result:ping:samples":{"status":"all","type":"all","statistic":"loss"}`) {
		t.Fatalf("saved filter %s", raw)
	}
	ws.stats.toggle(3)
	h.ui.Layout()
	if !strings.Contains(h.painted(), "1-60 of") {
		t.Fatal("filter not cleared")
	}
	// The plot tab, collapse, ratio and timeframe are saved preferences.
	ws.setPlot("jitter")
	h.ui.Layout()
	if !strings.Contains(h.painted(), "Absolute change · ms") {
		t.Fatal("jitter plot not shown")
	}
	ws.setCollapsed(true)
	ws.split.OnRatio(.5, true)
	ws.setDuration("60000")
	h.ui.Layout()
	var plots map[string]string
	ws.e.app.State.Get("graphPlotPreferences", &plots)
	var wsp struct {
		Ratio     float64         `json:"ratio"`
		Collapsed map[string]bool `json:"collapsedTools"`
	}
	ws.e.app.State.Get("graphWorkspacePreferences", &wsp)
	var tr map[string]any
	ws.e.app.State.Get("graphTimeRange", &tr)
	if plots["ping"] != "jitter" || !wsp.Collapsed["ping"] || wsp.Ratio != .5 || tr["durationMs"] != 60000.0 {
		b, _ := json.Marshal([]any{plots, wsp, tr})
		t.Fatalf("saved %s", b)
	}
	if !ws.split.Collapsed || ws.toggle.Text != "▾" {
		t.Fatal("graph not collapsed")
	}
	// Selecting a sample holds the view; Follow latest releases it.
	ws.pin(ws.all[10].key, true)
	if ws.following() {
		t.Fatal("still following with a selection")
	}
	ws.latest()
	if !ws.following() || ws.v.pinned != "" {
		t.Fatal("Follow latest did not release the selection")
	}
}
