package terminal

import (
	"math"
	"networktoolkit/internal/macros"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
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

// TestPreview renders the page for a look beside the web page
// (NTK_PREVIEW=<folder> go test -run Preview).
func TestPreview(t *testing.T) {
	nativeuitest.LoadIcons(t)
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		s := app.NewShell(nil, "0.0.0")
		p := &queuedPoster{}
		s.SetPost(p.post)
		h := nativeuitest.NewHost()
		u := ui.NewUI(theme, h, s)
		u.Resize(ui.Size{W: 1280, H: 800})
		s.Show("terminal")
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-empty-"+theme.Name)
		var w *Workspace
		ui.Walk(s, func(x ui.Widget) bool {
			if ws, ok := x.(*Workspace); ok {
				w = ws
			}
			return w == nil
		})
		w.apply(&Batch{Sessions: []SessionInfo{
			{ID: "a", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", Port: 22, State: "connected"},
			{ID: "b", Type: "ssh", Label: "switch-2", Host: "192.0.2.6", Port: 22, State: "connected"},
			{ID: "c", Type: "serial", Label: "Console COM3", SerialPort: "COM3", State: "connected"},
		}, Next: 1, Events: []Event{{Seq: 1, SessionID: "a", Type: "output", Data: []byte(previewOutput)}}})
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-sessions-"+theme.Name)
		w.toggleSettings()
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-settings-"+theme.Name)
		for _, id := range []string{"smart", "network"} {
			w.openSyntaxCustomize(id)
			u.Layout()
			nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-customize-"+id+"-"+theme.Name)
			w.custom.d.Close()
		}
		w.toggleSettings()
		w.setLayout(Layout{Kind: "grid", ColumnRatio: .5, RowRatio: .5})
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-grid-"+theme.Name)
		if w.panes[0] != "a" || w.panes[1] != "b" && w.panes[1] != "" {
			t.Fatalf("panes %v", w.panes)
		}
		if w.settingsT.Selected || len(u.Overlays()) != 0 {
			t.Fatal("Settings is not a toggle")
		}
		previewMacros(t, u, w, theme.Name)
		previewSFTP(t, u, w, theme.Name)
		previewOutputTools(t, u, w, theme.Name)
	}
}

// previewOutputTools renders a typed command's output, Send to Text Editor
// and the serial line controls.
func previewOutputTools(t *testing.T, u *ui.UI, w *Workspace, theme string) {
	w.setLayout(Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5})
	w.showInPane("b")
	s := w.sessions["b"]
	out := func(text string) {
		seq := w.dv.feedAfter + 1
		w.apply(&Batch{Next: seq, Events: []Event{{Seq: seq, SessionID: "b", Type: "output", Data: []byte(text)}}})
	}
	out("switch-2# ")
	for _, r := range "show interfaces brief" {
		w.send(s, string(r), "user")
		out(string(r))
	}
	w.send(s, "\r", "user")
	out("\r\nPort  Status  Speed\r\n1/1   up      1G\r\n1/2   down    --\r\nswitch-2# ")
	old := SendToEditor
	SendToEditor = func(*app.Shell, EditorInsert) error { return nil }
	EditorDocuments = func(*app.Shell) []EditorDocument {
		return []EditorDocument{{ID: "d1", Name: "core-backup.cfg", Active: true}, {ID: "d2", Name: "Untitled 2", Unsaved: true}}
	}
	defer func() { SendToEditor, EditorDocuments = old, nil }()
	w.sync()
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-output-"+theme)
	w.sendToEditor()
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-send-editor-"+theme)
	closeTop(u)
	w.outputPreview(s, s.out.current(), "select", false)
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-output-window-"+theme)
	closeTop(u)
	c := w.sessions["c"]
	openedSerial(c, Config{Type: "serial", FlowControl: "none", LineEnding: "crlf", SerialWidth: "80"})
	c.cfg.LineEnding, c.cfg.SerialWidth = "crlf", "80"
	w.showInPane("c")
	w.sync()
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-serial-"+theme)
	_ = w.store().Set("terminalProfiles", []any{})
	_ = w.saveProfile("", "core-sw1", "Lab", Config{Type: "ssh", Host: "192.0.2.5", Port: 22, Username: "admin"})
	_ = w.saveProfile("", "edge-rtr", "", Config{Type: "telnet", Host: "192.0.2.9", Port: 23})
	w.sidebar.show("saved")
	w.sidebar.changed()
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-saved-folders-"+theme)
	_ = w.store().Set("terminalProfiles", []any{})
}

// previewSFTP renders the SFTP tab with a made-up folder.
func previewSFTP(t *testing.T, u *ui.UI, w *Workspace, theme string) {
	w.setLayout(Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5})
	w.showInPane("a")
	f := w.files
	m := f.current()
	m.status, m.loaded, m.folder, m.home = "supported", true, "/home/admin", "/home/admin"
	m.entries = []sftpEntry{
		{Name: "configs", Path: "/home/admin/configs", Directory: true},
		{Name: "backups", Path: "/home/admin/backups", Directory: true},
		{Name: "running-config-2026-12-05.cfg", Path: "/home/admin/running-config-2026-12-05.cfg", Size: 48213.0},
		{Name: "notes.txt", Path: "/home/admin/notes.txt", Size: 812.0},
		{Name: "firmware-image-with-a-rather-long-name-v17.12.1.bin", Path: "/home/admin/fw.bin", Size: 52428800.0},
	}
	m.gen++
	m.selected = "/home/admin/notes.txt"
	w.sidebar.show("files")
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-sftp-"+theme)
	m.selected = "/home/admin/configs"
	f.command("delete")
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-sftp-delete-"+theme)
	closeTop(u)
	w.sidebar.show("saved")
}

// previewMacros renders the Macros panel and its dialogs with a made-up library.
func previewMacros(t *testing.T, u *ui.UI, w *Workspace, theme string) {
	shot := func(name string) {
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "terminal-macros-"+name+"-"+theme)
	}
	w.setLayout(Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5})
	m := w.mac
	m.loaded = true
	m.library = macroLibrary{Macros: []macros.Definition{
		{ID: "m1", Name: "Show interfaces", Folder: "Switches", Tags: []string{"cisco"}, Favorite: true, Shortcut: "Ctrl+Alt+1", Steps: []macros.Step{{ID: "s1", Kind: "command", Text: "show ip interface brief"}, {ID: "s2", Kind: "command", Text: "show interfaces status"}}, WaitForPrompt: true, TimeoutMs: 30000, PacingMs: 100},
		{ID: "m2", Name: "Backup config", Description: "Copies the running config to TFTP", Parameters: []macros.Parameter{{Name: "server", Label: "server", Required: true}}, Steps: []macros.Step{{ID: "s3", Kind: "command", Text: "copy running-config tftp://{{server}}/{{host}}.cfg"}}, WaitForPrompt: true, TimeoutMs: 30000, PacingMs: 100},
	}}
	m.targets = []macros.Target{{ID: "a", Generation: 1, Label: "switch-core", Type: "ssh", Host: "192.0.2.5"}, {ID: "b", Generation: 1, Label: "switch-2", Type: "ssh", Host: "192.0.2.6"}}
	w.sidebar.open("macros")
	shot("library")
	m.runs = []macros.Run{{ID: "r1", Name: "Show interfaces", State: "running", Targets: []macros.RunTarget{{ID: "a", Label: "switch-core", State: "running", Step: 1, Total: 2}, {ID: "b", Label: "switch-2", State: "completed", Step: 2, Total: 2}}}, {ID: "r2", Name: "Backup config", State: "completed", Targets: []macros.RunTarget{{ID: "a", Label: "switch-core", State: "completed", Step: 1, Total: 1}}}}
	m.view = "runs"
	m.render()
	shot("runs")
	m.view = "library"
	m.mode = "selected"
	m.selected = map[string]bool{"a": true}
	m.render()
	m.showPicker(true)
	shot("picker")
	m.showPicker(false)
	m.editor(jsonClone(m.library.Macros[1]))
	shot("editor")
	closeTop(u)
	m.mode = "all"
	m.preview(jsonClone(m.library.Macros[1]), true)
	shot("preview")
	closeTop(u)
	m.input.SetValue("show version\nshow clock")
	m.send(true)
	shot("review")
	closeTop(u)
	w.sidebar.open("macros")
}

func closeTop(u *ui.UI) {
	if ov := u.Overlays(); len(ov) > 0 {
		u.CloseOverlay(ov[len(ov)-1])
	}
}

const previewOutput = "switch-core# show ip interface brief\r\n" +
	"Interface              IP-Address      OK? Method Status                Protocol\r\n" +
	"GigabitEthernet1/0/1   192.0.2.1       YES manual up                    up\r\n" +
	"GigabitEthernet1/0/2   unassigned      YES unset  administratively down down\r\n" +
	"Vlan10                 192.0.2.65      YES manual up                    up\r\n" +
	"switch-core# show running-config interface Gi1/0/1\r\n" +
	"interface GigabitEthernet1/0/1\r\n" +
	" description Uplink to core-2\r\n" +
	" switchport mode trunk\r\n" +
	" switchport trunk allowed vlan 10,20,30\r\n" +
	" spanning-tree portfast\r\n" +
	"!\r\n" +
	"%LINK-3-UPDOWN: Interface GigabitEthernet1/0/2, changed state to down\r\n" +
	"4 packets transmitted, 4 received, 0% packet loss, time 3004ms\r\n" +
	"MAC 00:1a:2b:3c:4d:5e learned on Gi1/0/3, see https://example.com/docs\r\n" +
	"\x1b[1;32mswitch-core#\x1b[0m "
