package terminal

import (
	"math"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// nullCanvas measures text like the fallback measurer and draws nothing.
type nullCanvas struct{ texts []string }

func (nullCanvas) FillRect(ui.Rect, ui.Color)                          {}
func (nullCanvas) FillRoundRect(ui.Rect, float64, ui.Color)            {}
func (nullCanvas) StrokeRoundRect(ui.Rect, float64, float64, ui.Color) {}
func (nullCanvas) Line(ui.Point, ui.Point, float64, ui.Color)          {}
func (nullCanvas) StrokePath([][]ui.Point, float64, ui.Color)          {}
func (nullCanvas) FillPath([][]ui.Point, ui.Color)                     {}
func (c *nullCanvas) Text(_ ui.Font, _ ui.Color, _, _ float64, s string) {
	c.texts = append(c.texts, s)
}
func (nullCanvas) MeasureText(f ui.Font, s string) ui.Size {
	return ui.Size{W: float64(len([]rune(s))) * f.Size * 0.55, H: ui.LineHeight(f)}
}
func (nullCanvas) PushClip(ui.Rect) {}
func (nullCanvas) PopClip()         {}

func near(a, b float64) bool { return math.Abs(a-b) < 1.5 }

// The workspace keeps the web page's geometry at 1280x800: panel, divider
// and a 300 px sidebar, a 43 px command bar and the stage between the tab
// strip and the console bar.
func TestWorkspaceGeometryMatchesThePage(t *testing.T) {
	s := app.NewShell(nil, "0.0.0")
	w := NewWorkspace(s)
	x := &ui.Ctx{Theme: ui.Dark}
	w.Layout(x, ui.Rect{X: 228, Y: 8, W: 1042, H: 784})
	if !near(w.panel.Bounds.X, 228) || !near(w.panel.Bounds.W, 724) {
		t.Errorf("panel %v", w.panel.Bounds)
	}
	if !near(w.divider.Bounds.X, 958) || !near(w.sidebar.Bounds.X, 970) || !near(w.sidebar.Bounds.W, 300) {
		t.Errorf("divider %v sidebar %v", w.divider.Bounds, w.sidebar.Bounds)
	}
	bar := w.panel.Children[0].Base().Bounds
	if !near(bar.H, 43) || !near(bar.Y, 9) {
		t.Errorf("command bar %v", bar)
	}
	if !near(w.tabs.Bounds.H, 42.2) {
		t.Errorf("tabs %v", w.tabs.Bounds)
	}
	c := &nullCanvas{}
	w.Paint(x, c)
	if !strings.Contains(strings.Join(c.texts, "|"), "Start a terminal") {
		t.Errorf("no welcome card: %v", c.texts)
	}
}

// A batch adds the session's tab, writes its output to the console and the
// status bar describes it.
func TestWorkspaceShowsASessionFromTheFeed(t *testing.T) {
	s := app.NewShell(nil, "0.0.0")
	w := NewWorkspace(s)
	x := &ui.Ctx{Theme: ui.Dark}
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "t1", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", Port: 22, State: "connected", BytesReceived: 1234}},
		Events: []Event{{Seq: 1, SessionID: "t1", Type: "output", Data: []byte("hello\r\nworld")}}})
	w.Layout(x, ui.Rect{X: 228, Y: 8, W: 1042, H: 784})
	w.sync()
	if w.active != "t1" || w.current().view.Emu.ScreenLine(1).String() != "world" {
		t.Fatalf("active %q", w.active)
	}
	if !strings.HasPrefix(w.status.Text, "Connected · SSH · 192.0.2.5:22 · ") || !strings.HasSuffix(w.status.Text, "1,234 bytes received") {
		t.Errorf("status %q", w.status.Text)
	}
	name, sub := tabLabels(w.current().info)
	if name != "switch-core" || sub != "192.0.2.5" {
		t.Errorf("tab labels %q %q", name, sub)
	}
	w.apply(&Batch{Events: []Event{{Seq: 2, SessionID: "t1", Type: "status", Session: &SessionInfo{ID: "t1", State: "removed"}}}})
	if len(w.sessions) != 0 || w.active != "" {
		t.Fatal("removed session kept")
	}
}

func TestSafeConfigKeepsTheAutoContinueRule(t *testing.T) {
	if !SafeConfig([]byte(`{"type":"ssh"}`)).SSHAutoContinueNotices {
		t.Error("missing must default on")
	}
	if SafeConfig([]byte(`{"type":"ssh","sshAutoContinueNotices":false}`)).SSHAutoContinueNotices {
		t.Error("literal false must stay false")
	}
	if SafeConfig([]byte(`{"type":"ssh","sshAutoContinueNotices":"yes"}`)).SSHAutoContinueNotices {
		t.Error("malformed must be off")
	}
	if SafeConfig([]byte(`{"type":"telnet"}`)).SSHAutoContinueNotices {
		t.Error("telnet must be off")
	}
	c := SafeConfig([]byte(`{"type":"telnet","port":"x"}`))
	if c.Port != 23 {
		t.Errorf("telnet port %d", c.Port)
	}
	p := Config{Type: "ssh", Host: "192.0.2.5", Port: 22, Username: "admin", AuthMethod: "password", TimeoutMs: 10000}.Payload(Secrets{Password: "pw"})
	if p["password"] != "pw" || p["username"] != "admin" || p["terminal"] != "xterm-256color" {
		t.Errorf("payload %v", p)
	}
	if err := (Config{Type: "ssh", Host: "ssh://h"}).Validate(false); err == nil {
		t.Error("URL host accepted")
	}
}
