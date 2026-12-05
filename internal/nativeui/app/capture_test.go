package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
)

// textCanvas records drawn text so tests can read the page.
type textCanvas struct{ texts []string }

func (c *textCanvas) FillRect(ui.Rect, ui.Color)                          {}
func (c *textCanvas) FillRoundRect(ui.Rect, float64, ui.Color)            {}
func (c *textCanvas) StrokeRoundRect(ui.Rect, float64, float64, ui.Color) {}
func (c *textCanvas) Line(ui.Point, ui.Point, float64, ui.Color)          {}
func (c *textCanvas) StrokePath([][]ui.Point, float64, ui.Color)          {}
func (c *textCanvas) FillPath([][]ui.Point, ui.Color)                     {}
func (c *textCanvas) Text(_ ui.Font, _ ui.Color, _, _ float64, s string) {
	c.texts = append(c.texts, s)
}
func (c *textCanvas) MeasureText(f ui.Font, s string) ui.Size {
	return ui.Size{W: float64(len([]rune(s))) * f.Size * 0.55, H: ui.LineHeight(f)}
}
func (c *textCanvas) PushClip(ui.Rect) {}
func (c *textCanvas) PopClip()         {}

type testHost struct {
	c    *textCanvas
	clip string
}

func (h *testHost) Invalidate()                            {}
func (h *testHost) SetCursor(ui.Cursor)                    {}
func (h *testHost) ClipboardText() (string, bool)          { return h.clip, true }
func (h *testHost) SetClipboardText(s string) bool         { h.clip = s; return true }
func (h *testHost) After(time.Duration, func()) (c func()) { return func() {} }
func (h *testHost) Measurer() ui.Canvas                    { return h.c }
func (h *testHost) Close()                                 {}

// fakeCaptureEngine answers the packet capture routes with one finished capture.
func fakeCaptureEngine(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var seen []string
	started := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	packets := []capture.Packet{
		{Number: 1, Time: started, Source: "192.0.2.10", Destination: "192.0.2.53", SourcePort: 53000, DestinationPort: 53, Protocol: "DNS", Transport: "UDP", Length: 74, Captured: 74, Info: "Standard query A example.com", IPVersion: 4},
		{Number: 2, Time: started.Add(time.Millisecond), Relative: 0.001, Source: "192.0.2.10", Destination: "198.51.100.7", SourcePort: 51000, DestinationPort: 443, Protocol: "TCP", Transport: "TCP", Length: 66, Captured: 66, Info: "51000 → 443 [SYN]", TCPFlags: 2, Stream: "tcp-1", IPVersion: 4},
		{Number: 3, Time: started.Add(2 * time.Millisecond), Relative: 0.002, Source: "198.51.100.7", Destination: "192.0.2.10", SourcePort: 443, DestinationPort: 51000, Protocol: "TCP", Transport: "TCP", Length: 60, Captured: 60, Info: "443 → 51000 [RST, ACK]", TCPFlags: 20, Stream: "tcp-1", IPVersion: 4},
	}
	info := map[string]any{"id": "c1", "name": "Capture 1", "state": "stopped", "engine": "import", "started": started, "count": 3, "bytes": 200, "revision": 1}
	h := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	h.HandleFunc("/api/packet-captures/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		if r.Header.Get("X-Session-Token") != "token" {
			http.Error(w, "no token", 403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/packet-captures")
		switch {
		case path == "/capabilities":
			write(w, map[string]any{"available": true, "interfaces": []capture.Interface{{ID: "nics", Name: "All network adapters"}}})
		case path == "/interfaces":
			write(w, map[string]any{"interfaces": []capture.Interface{{ID: "nics", Name: "All network adapters"}, {ID: "eth0", Name: "Ethernet", Hardware: "Example adapter", Status: "Up", Addresses: []string{"192.0.2.10"}, Engine: "auto"}}})
		case path == "" || path == "/":
			write(w, map[string]any{"captures": []any{info}})
		case path == "/c1/troubleshoot":
			write(w, capture.Troubleshooting{
				Verdict:     capture.TroubleshootVerdict{State: "problems", Headline: "A connection was refused", Detail: "198.51.100.7 refused the connection."},
				PacketCount: 3, Duration: 0.002, Summary: "3 packets reviewed.",
				Metrics:     capture.TroubleshootMetrics{DNSQueries: 1, TCPConnectionAttempts: 1, TCPResets: 1},
				Findings:    []capture.TroubleshootFinding{{ID: "reset", Severity: "attention", Title: "TCP reset", Headline: "198.51.100.7 refused the connection", Observation: "A reset answered the SYN.", Meaning: "The device said no.", NextSteps: []string{"Check the service is running."}, Count: 1, PacketNumbers: []uint64{3}, Filter: "tcp.flags.rst"}},
				Limitations: []string{"Only this computer's traffic."},
			})
		case strings.HasPrefix(path, "/c1/packets"):
			q := r.URL.Query()
			shown := packets
			if q.Get("filter") != "" {
				shown = packets[2:]
			}
			locate := -1
			if q.Get("locate_number") == "3" {
				locate = len(shown) - 1
			}
			write(w, map[string]any{"capture": info, "total": len(shown), "offset": 0, "packets": shown, "locateIndex": locate})
		case strings.HasPrefix(path, "/c1/packet/"):
			write(w, map[string]any{"packet": packets[2], "layers": []capture.Layer{{Name: "Ethernet II", Length: 14, Fields: []capture.Field{{Name: "Source", Value: "02:00:00:00:00:01", Offset: 6, Length: 6}}}}, "data": []byte{0x02, 0, 0, 0, 0, 1, 0x41, 0x42}})
		case strings.HasPrefix(path, "/c1/graph-overview"):
			end2 := started.Add(2 * time.Millisecond)
			write(w, map[string]any{"start": started, "end": end2, "timed": 3, "bins": []map[string]any{{"time": started, "endTime": end2, "packets": 3}}})
		case strings.HasPrefix(path, "/c1/overview"):
			write(w, map[string]any{"packetMarks": "!!R", "interesting": 1, "counts": map[string]int{"note": 1},
				"signals": []map[string]any{{"id": "reset", "severity": "note", "title": "TCP reset", "explanation": "The device refused the connection.", "count": 1, "number": 3, "index": 2}}})
		case strings.HasPrefix(path, "/c1/statistics"):
			end := started.Add(time.Millisecond)
			end2 := started.Add(2 * time.Millisecond)
			write(w, capture.Statistics{Started: &started, Finished: &end2,
				Timeline:  []capture.Bucket{{PacketNumber: 1, Time: &started, EndTime: &end, Packets: 2, Bytes: 140, IntervalSeconds: .001}, {PacketNumber: 3, Time: &end, EndTime: &end2, Packets: 1, Bytes: 60, IntervalSeconds: .001, Severities: map[string]int{"note": 1}}},
				Protocols: map[string]int{"TCP": 2, "DNS": 1}, Bytes: 200, Duration: 0.002,
				Conversations: []capture.Conversation{{ID: "tcp-1", Protocol: "TCP", A: "192.0.2.10", B: "198.51.100.7", Packets: 2, Outcome: "refused", Service: "HTTPS", ServicePort: 443, Start: started}},
				Endpoints:     []capture.Endpoint{{Address: "192.0.2.10", Packets: 3}}})
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// pageHarness runs posted functions on the test goroutine, as the window
// thread would.
type pageHarness struct {
	t     *testing.T
	shell *Shell
	page  *capturePage
	ui    *ui.UI
	host  *testHost
	queue chan func()
	seen  func() []string
}

func newPageHarness(t *testing.T) *pageHarness {
	srv, seen := fakeCaptureEngine(t)
	h := &pageHarness{t: t, queue: make(chan func(), 256), seen: seen}
	h.shell = NewShell(engine.New(srv.URL, "token"), "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.shell.Active = "capture"
	h.page = newCapturePage(h.shell)
	h.host = &testHost{c: &textCanvas{}}
	h.ui = ui.NewUI(ui.Dark, h.host, h.page)
	h.ui.Resize(ui.Size{W: 1180, H: 760})
	return h
}

// settle runs posted work until cond holds.
func (h *pageHarness) settle(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case fn := <-h.queue:
			fn()
			h.ui.Layout()
		case <-deadline:
			h.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (h *pageHarness) paintText() string {
	c := &textCanvas{}
	h.ui.Layout()
	h.ui.Paint(c)
	return strings.Join(c.texts, "\n")
}

func TestCapturePageShowsTheTroubleshootingReview(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil && h.page.selected == "c1" })
	text := h.paintText()
	for _, want := range []string{"Packet capture", "A connection was refused", "198.51.100.7 refused the connection", "Problem", "View example packets", "Traffic at a glance", "Connections cut off or refused", "Capture 1 is ready to review."} {
		if !strings.Contains(text, want) {
			t.Errorf("page does not show %q", want)
		}
	}
	if h.page.setup.Open {
		t.Error("the setup stays open after a capture was selected")
	}
	h.page.reviewText()
	if !strings.Contains(h.page.reviewText(), "1. 198.51.100.7 refused the connection") {
		t.Error("review text misses the finding")
	}
}

func TestCaptureFindingOpensItsPacketsAndInspector(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.showFinding(0)
	if h.page.view != "packets" || h.page.expression != "tcp.flags.rst" {
		t.Fatalf("view %s expression %q", h.page.view, h.page.expression)
	}
	h.settle("the example packet", func() bool { return h.page.packets.detail != nil })
	text := h.paintText()
	for _, want := range []string{"Packet 3", "Ethernet II (14 bytes)", "443 → 51000 [RST, ACK]", "Filtered view: tcp.flags.rst", "Hexadecimal and ASCII"} {
		if !strings.Contains(text, want) {
			t.Errorf("packet view does not show %q", want)
		}
	}
	if got := packetLevel(h.page.packets.detail.Packet); got != "note" {
		t.Errorf("a reset is level %q, want note", got)
	}
}

func TestCaptureStatisticsViews(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.setView("conversations")
	h.settle("conversations", func() bool { return h.page.stats != nil })
	text := h.paintText()
	for _, want := range []string{"Refused", "HTTPS", "Follow", "Repeated payloads"} {
		if !strings.Contains(text, want) {
			t.Errorf("conversations do not show %q", want)
		}
	}
	h.page.setView("statistics")
	h.settle("statistics", func() bool { return h.page.view == "statistics" && h.page.stats != nil && !h.page.busy })
	if text := h.paintText(); !strings.Contains(text, "Protocol distribution") || !strings.Contains(text, "66.7%") {
		t.Error("statistics do not show the protocol distribution")
	}
}

func TestCaptureStartChecksTheSetup(t *testing.T) {
	h := newPageHarness(t)
	h.settle("adapters", func() bool { return len(h.page.interfaces) == 2 && !h.page.interfacesLoading })
	if !strings.Contains(captureAdapterLabel(h.page.interfaces[1]), "Ethernet - Example adapter | 192.0.2.10 (IPv4)") {
		t.Errorf("adapter label %q", captureAdapterLabel(h.page.interfaces[1]))
	}
	h.page.duration.SetValue("0")
	if _, err := h.page.optionRequest(); err == nil || !strings.Contains(err.Error(), "Stop after") {
		t.Errorf("a zero duration was accepted: %v", err)
	}
	h.page.duration.SetValue("60")
	h.page.keepPorts.SetValue("53, 70000")
	if _, err := h.page.optionRequest(); err == nil {
		t.Error("port 70000 was accepted")
	}
	h.page.keepPorts.SetValue("53,443")
	o, err := h.page.optionRequest()
	if err != nil || len(o.Filter.Ports) != 2 || o.Duration != 60 || o.MaxPackets != 50000 {
		t.Fatalf("options %+v %v", o, err)
	}
}

func TestCapturePacketsShowInsightsMapsAndGraph(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.setView("packets")
	v := h.page.packets
	h.settle("overview and graph", func() bool { return v.overview != nil && v.graph.stats != nil })
	text := h.paintText()
	for _, want := range []string{"Interesting traffic", "TCP reset", "Traffic graph", "Collapse graph", "Each bar shows the packets recorded in 1 ms", "Hide insights", "What to look for", "Colors & maps"} {
		if !strings.Contains(text, want) {
			t.Errorf("packets view does not show %q", want)
		}
	}
	if got := v.graph.chart.String(); got != "2,1" {
		t.Errorf("graph bars %q", got)
	}
	if got := bucketSeverity(v.graph.stats.Timeline[1], "any"); got != "note" {
		t.Errorf("bucket severity %q", got)
	}
	if !strings.Contains(bucketText(v.graph.stats.Timeline[0]), "2,000 packets/s") {
		t.Errorf("bucket text %q", bucketText(v.graph.stats.Timeline[0]))
	}
	// The toggles: one floating panel at a time, a second press closes it.
	v.guideBtn.OnClick()
	if !v.guideOpen || !v.guideBtn.Selected {
		t.Fatal("What to look for did not open")
	}
	v.appearanceBtn.OnClick()
	if v.guideOpen || !v.appearanceOpen {
		t.Fatal("Colors & maps did not replace What to look for")
	}
	if text := h.paintText(); !strings.Contains(text, "Restore default colors & maps") {
		t.Error("Colors & maps does not show its restore button")
	}
	v.appearanceBtn.OnClick()
	if v.appearanceOpen || v.appearanceBtn.Selected {
		t.Error("Colors & maps did not close on its second press")
	}
	v.insightsBtn.OnClick()
	if h.page.prefs.insights || !strings.Contains(h.paintText(), "Show insights") {
		t.Error("Hide insights did not hide the panel")
	}
	// Collapse graph keeps its preference and hides the chart.
	v.graph.collapse.OnClick()
	if !h.page.prefs.graph().Collapsed || !v.graph.chart.Hidden || v.graph.collapse.Text != "Expand graph" {
		t.Error("Collapse graph did not collapse")
	}
}

func TestCapturePreferenceLimits(t *testing.T) {
	m := normalizeMapPrefs([]byte(`{"overviewWidth":5,"detailWidth":9999,"rowStyle":"bogus","colors":{"error":"#123456","x":"nope"}}`))
	d := defaultMapPrefs()
	if m.OverviewWidth < 4 || m.DetailWidth > 400 || m.RowStyle != d.RowStyle {
		t.Errorf("map preferences not clamped: %+v", m)
	}
	p := normalizeDetailPrefs([]byte(`{"width":10,"height":9000,"dock":"top"}`))
	if p.Width != 260 || p.Height != 650 || p.Dock != "auto" {
		t.Errorf("detail preferences not clamped: %+v", p)
	}
	if packetNiceCeiling(7) != 8 || packetNiceCeiling(0) != 1 || packetNiceCeiling(101) != 120 {
		t.Error("nice ceiling")
	}
	if packetDurationLabel(.001) != "1 ms" || packetDurationLabel(90) != "1.5 min" {
		t.Errorf("duration labels %q %q", packetDurationLabel(.001), packetDurationLabel(90))
	}
}

func TestCaptureGraphZoomNavigatorAndFollow(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.setView("packets")
	g := h.page.packets.graph
	h.settle("navigator", func() bool { return g.nav != nil && g.stats != nil })
	if g.window != nil || !g.zoomOut.Disabled || g.span.Text != "2 ms" {
		t.Fatalf("whole capture: window %v span %q", g.window, g.span.Text)
	}
	g.zoomIn.OnClick()
	if g.window == nil || g.window[1].Sub(g.window[0]) != time.Millisecond || g.span.Text != "1 ms" {
		t.Fatalf("zoom in: %v %q", g.window, g.span.Text)
	}
	// Following keeps the window at the newest packets.
	_, end, _ := g.full()
	if !g.window[1].Equal(end) || !g.followBtn.Selected {
		t.Error("a zoomed, following window is not at the newest packets")
	}
	h.settle("windowed graph", func() bool { return !g.busy })
	// Moving the navigator to the start stops following.
	g.navigator.Event(nil, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome})
	start, _, _ := g.full()
	if !g.window[0].Equal(start) || g.follow || g.followBtn.Selected {
		t.Errorf("Home in the navigator: window %v follow %v", g.window, g.follow)
	}
	if !strings.Contains(strings.Join(h.seen(), "\n"), "graph_start=") {
		t.Error("the windowed graph was not requested with its range")
	}
	g.followBtn.OnClick()
	if !g.follow || !g.window[1].Equal(end) {
		t.Error("Follow latest did not return to the newest packets")
	}
	g.zoomOut.OnClick()
	if g.window != nil {
		t.Error("zooming out to the whole capture keeps a window")
	}
}

func TestResultTimePreferences(t *testing.T) {
	defer setResultTimePreferences(nil)
	at := time.Date(2026, 12, 5, 13, 4, 5, 6e6, time.UTC)
	setResultTimePreferences([]byte(`{"hourFormat":"24","zoneMode":"utc"}`))
	if got := packetClock(at); got != "12/05/2026, 13:04:05.006" || zoneLabel() != "UTC" {
		t.Errorf("24-hour UTC: %q %q", got, zoneLabel())
	}
	setResultTimePreferences([]byte(`{"zoneMode":"named","timeZone":"Asia/Tokyo"}`))
	if got := packetClock(at); got != "12/05/2026, 10:04:05.006 PM" || zoneLabel() != "Asia/Tokyo" {
		t.Errorf("named zone: %q %q", got, zoneLabel())
	}
	setResultTimePreferences([]byte(`{"zoneMode":"named","timeZone":"Not/AZone"}`))
	if zoneLabel() != "local" {
		t.Errorf("an unknown zone is %q, want local", zoneLabel())
	}
}
