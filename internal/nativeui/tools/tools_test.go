package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// textCanvas records the text a page paints.
type textCanvas struct{ texts []string }

func (c *textCanvas) FillRect(ui.Rect, ui.Color)                          {}
func (c *textCanvas) FillRoundRect(ui.Rect, float64, ui.Color)            {}
func (c *textCanvas) StrokeRoundRect(ui.Rect, float64, float64, ui.Color) {}
func (c *textCanvas) Line(ui.Point, ui.Point, float64, ui.Color)          {}
func (c *textCanvas) StrokePath([][]ui.Point, float64, ui.Color)          {}
func (c *textCanvas) FillPath([][]ui.Point, ui.Color)                     {}
func (c *textCanvas) Text(f ui.Font, col ui.Color, x, y float64, s string) {
	c.texts = append(c.texts, s)
}
func (c *textCanvas) MeasureText(f ui.Font, s string) ui.Size {
	return ui.Size{W: float64(len([]rune(s))) * f.Size * 0.55, H: f.Size * 1.3}
}
func (c *textCanvas) PushClip(ui.Rect) {}
func (c *textCanvas) PopClip()         {}

// testHost is a window without a screen.
type testHost struct{ clip string }

func (h *testHost) Invalidate()                    {}
func (h *testHost) SetCursor(ui.Cursor)            {}
func (h *testHost) ClipboardText() (string, bool)  { return h.clip, true }
func (h *testHost) SetClipboardText(s string) bool { h.clip = s; return true }
func (h *testHost) After(d time.Duration, fn func()) func() {
	t := time.AfterFunc(d, fn)
	return func() { t.Stop() }
}
func (h *testHost) Measurer() ui.Canvas { return &textCanvas{} }
func (h *testHost) Close()              {}

// fakeEngine answers the routes the pages read with made-up data
// (documentation addresses only).
func fakeEngine(t *testing.T, routes map[string]any) *engine.Client {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := r.URL.Path
		v, ok := routes[r.Method+" "+path]
		if !ok {
			v, ok = routes[path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(srv.Close)
	return engine.New(srv.URL, "tok")
}

// harness runs a shell with a queue as its window thread.
type harness struct {
	shell *app.Shell
	ui    *ui.UI
	queue chan func()
	t     *testing.T
}

func newHarness(t *testing.T, e *engine.Client) *harness {
	h := &harness{queue: make(chan func(), 256), t: t}
	h.shell = app.NewShell(e, "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.ui = ui.NewUI(ui.Dark, &testHost{}, h.shell)
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	return h
}

// pump runs queued work until cond holds or two seconds pass.
func (h *harness) pump(cond func() bool) {
	h.t.Helper()
	deadline := time.After(2 * time.Second)
	for !cond() {
		select {
		case fn := <-h.queue:
			fn()
			h.ui.Layout()
		case <-deadline:
			h.t.Fatal("timed out")
		}
	}
}

func (h *harness) painted() string {
	h.ui.Layout()
	c := &textCanvas{}
	h.ui.Paint(c)
	// Wrapped labels paint word by word: compare words with single spaces.
	return strings.Join(strings.Fields(strings.Join(c.texts, " ")), " ")
}

func overviewRoutes() map[string]any {
	return map[string]any{
		"/api/state":  map[string]any{},
		"/api/status": map[string]any{},
		"/api/jobs":   []any{map[string]any{"id": "000000000000000000000001", "tool": "ping", "target": "192.0.2.10", "status": "ok", "started": "2026-12-05T10:00:00Z", "finished": "2026-12-05T10:00:05Z"}},
		"/api/system": map[string]any{
			"hostname": "LAB-PC", "os": "windows", "arch": "amd64",
			"gateways":   []any{"192.0.2.1"},
			"dnsServers": []any{"192.0.2.53"},
			"interfaces": []any{map[string]any{"index": 7, "name": "Ethernet", "description": "Example Adapter", "mac": "00-00-5E-00-53-01", "mtu": 1500, "up": true,
				"addresses": []any{"192.0.2.25/24"}, "gateway": "192.0.2.1", "dns": []any{"192.0.2.53"}}},
		},
		"/api/local-tools/ip": map[string]any{"adapters": []any{map[string]any{"index": 7, "name": "Ethernet", "dhcpServer": "192.0.2.2"}}},
		"/api/public-ip": map[string]any{"provider": "ipify", "checkedAt": "2026-12-05T10:00:00Z", "expiresAt": "2099-01-01T00:00:00Z",
			"ipv4": map[string]any{"status": "ok", "address": "203.0.113.7"}, "ipv6": map[string]any{"status": "unavailable", "error": "No IPv6 route."}},
	}
}

func TestOverviewShowsTheComputerAndItsNetwork(t *testing.T) {
	h := newHarness(t, fakeEngine(t, overviewRoutes()))
	h.ui.Resize(ui.Size{W: 1920, H: 2400})
	h.shell.Show("overview")
	h.pump(func() bool {
		s := h.painted()
		return strings.Contains(s, "LAB-PC") && strings.Contains(s, "DHCP server 192.0.2.2") && strings.Contains(s, "203.0.113.7") && strings.Contains(s, "Ping")
	})
	s := h.painted()
	for _, want := range []string{"Current target", "Enter to run", "Run device check", "Source interface", "Computer", "Active adapters", "Local IPv4", "192.0.2.25", "Mask 255.255.255.0 (/24) · Ethernet - Example Adapter",
		"Default gateways", "Configured DNS servers", "DHCP server", "Public IP", "IPv4 detected", "No IPv6 route.",
		"Scan a local network", "Network adapters", "On LAB-PC", "Recent activity", "192.0.2.10", "View"} {
		if !strings.Contains(s, want) {
			t.Errorf("Overview does not show %q", want)
		}
	}
}

func TestOverviewHidesSectionsTheLayoutHides(t *testing.T) {
	r := overviewRoutes()
	r["/api/state"] = map[string]any{"overviewLayout": map[string]any{"order": []any{"activity"}, "hidden": []any{"publicIP", "stats", "network", "discovery", "adapters"}}}
	h := newHarness(t, fakeEngine(t, r))
	h.shell.Show("overview")
	// The saved layout can arrive after the first paint of the activity.
	h.pump(func() bool {
		p := h.painted()
		return strings.Contains(p, "192.0.2.10") && !strings.Contains(p, "Public IP")
	})
	s := h.painted()
	if strings.Contains(s, "Public IP") || strings.Contains(s, "Network adapters") || !strings.Contains(s, "Recent activity") {
		t.Fatalf("hidden sections shown:\n%s", s)
	}
}

func TestTableCellsWrapInsteadOfCutting(t *testing.T) {
	x := &ui.Ctx{Theme: ui.Dark, Host: &testHost{}}
	f := x.Theme.MonoFont(11, ui.WeightNormal)
	lines := wrapAnywhere(x, f, "2001:db8:1234:5678::1 and more", 60)
	if len(lines) < 3 || strings.ReplaceAll(strings.Join(lines, ""), " ", "") != "2001:db8:1234:5678::1andmore" {
		t.Fatalf("lines %q", lines)
	}
	for _, l := range lines {
		if x.Measure(f, l).W > 60 {
			t.Fatalf("line %q is wider than the column", l)
		}
	}
}

func TestSavedTargetsAddDeleteAndUndo(t *testing.T) {
	r := overviewRoutes()
	r["/api/state"] = map[string]any{"profiles": []any{map[string]any{"id": "target-a", "name": "Core switch", "target": "192.0.2.1", "tool": "ping", "note": "Rack 4", "extra": "kept"}}}
	h := newHarness(t, fakeEngine(t, r))
	h.shell.Show("profiles")
	h.pump(func() bool { return strings.Contains(h.painted(), "Core switch") })
	e := envOf(h.shell)
	if !e.saveProfile("", "Branch", "198.51.100.0/24", "quick", "") {
		t.Fatal("save refused")
	}
	list := e.profiles()
	if len(list) != 2 || str(list[1], "tool") != "discover" || str(list[0], "extra") != "kept" {
		t.Fatalf("profiles %v", list)
	}
	e.deleteProfile("target-a")
	if len(e.profiles()) != 1 {
		t.Fatal("not deleted")
	}
	h.pump(func() bool { return strings.Contains(h.painted(), "Undo") })
	var undo *ui.Button
	var find func(w ui.Widget)
	find = func(w ui.Widget) {
		if b, ok := w.(*ui.Button); ok && b.Text == "Undo" {
			undo = b
		}
		for _, c := range w.Base().Children {
			find(c)
		}
	}
	for _, o := range h.ui.Overlays() {
		find(o.Widget)
	}
	if undo == nil {
		t.Fatal("no Undo button")
	}
	undo.OnClick()
	list = e.profiles()
	if len(list) != 2 || str(list[0], "id") != "target-a" || str(list[0], "extra") != "kept" {
		t.Fatalf("not restored in place: %v", list)
	}
}
