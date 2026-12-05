package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// fakeTransferEngine answers the File Transfer routes with fictional data.
func fakeTransferEngine(t *testing.T) (*httptest.Server, func() []map[string]any) {
	var mu sync.Mutex
	var posts []map[string]any
	h := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mod := "2026-11-01T06:00:00Z"
	h.HandleFunc("/api/transfer/local", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"path": `C:\Users\operator`, "parent": `C:\Users`, "separator": `\`, "roots": []string{`C:\`},
			"drives": []map[string]any{{"path": `C:\`, "label": "Local Disk", "kind": "fixed"}},
			"entries": []map[string]any{
				{"name": "archive", "path": `C:\Users\operator\archive`, "directory": true, "modified": mod},
				{"name": "switch-2-2026-11-01.cfg", "path": `C:\Users\operator\switch-2-2026-11-01.cfg`, "size": 9830, "modified": mod},
				{"name": "switch-10-2026-11-01.cfg", "path": `C:\Users\operator\switch-10-2026-11-01.cfg`, "size": 8192, "modified": mod},
			}})
	})
	h.HandleFunc("/api/transfer/local-files", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		write(w, map[string]any{"ok": true})
	})
	h.HandleFunc("/api/credentials", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"entries": []map[string]any{{"id": "cred1", "name": "Lab switch", "username": "operator", "kind": "password"}}})
	})
	h.HandleFunc("/api/remote-browser", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			write(w, map[string]any{"sessions": []any{}})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		switch body["action"] {
		case "fingerprint":
			write(w, map[string]any{"fingerprint": "SHA256:exampleexampleexample"})
		case "connect", "list":
			write(w, map[string]any{"ok": true, "connectionId": "conn1", "path": "/backups", "parent": "/",
				"entries": []map[string]any{
					{"name": "2026-11", "path": "/backups/2026-11", "directory": true, "modified": mod},
					{"name": "ap-floor2.cfg", "path": "/backups/ap-floor2.cfg", "size": 13312, "modified": mod},
				}})
		default:
			write(w, map[string]any{"ok": true})
		}
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any(nil), posts...) }
}

type transferHarness struct {
	t     *testing.T
	shell *Shell
	ui    *ui.UI
	page  *transferPage
	queue chan func()
	posts func() []map[string]any
}

func newTransferHarness(t *testing.T, theme ui.Theme) *transferHarness {
	nativeuitest.LoadIcons(t)
	srv, posts := fakeTransferEngine(t)
	h := &transferHarness{t: t, queue: make(chan func(), 512), posts: posts}
	h.shell = NewShell(engine.New(srv.URL, "token"), "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.ui = ui.NewUI(theme, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(ui.Size{W: 1440, H: 900})
	h.shell.Show("sftp")
	h.page = h.shell.built["sftp"].(*transferPage)
	h.ui.Layout()
	return h
}

func (h *transferHarness) settle(what string, cond func() bool) {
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
	h.ui.Layout()
}

func (h *transferHarness) text() string { return nativeuitest.SVG(h.ui, ui.Size{W: 1440, H: 900}) }

func TestTransferClientBrowsesAndConnects(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	h.settle("the local folder", func() bool { return c.local.loaded })
	// Folders first, then natural name order.
	rows := c.local.visible()
	if rows[0].Name != "archive" || rows[1].Name != "switch-2-2026-11-01.cfg" || rows[2].Name != "switch-10-2026-11-01.cfg" {
		t.Fatalf("local order %v", rows)
	}
	c.cfg.Host, c.cfg.Username = "192.0.2.12", "operator"
	c.connect()
	if !strings.Contains(c.note, "fingerprint") {
		t.Fatalf("SFTP connected without a verified fingerprint: %q", c.note)
	}
	c.cfg.Fingerprint = "SHA256:exampleexampleexample"
	c.cfg.password = "secret"
	c.connect()
	h.settle("the connection", func() bool { return c.connected && c.remote.loaded })
	if c.connID != "conn1" || c.cfg.password != "" {
		t.Errorf("connection %q; the typed password is kept: %v", c.connID, c.cfg.password != "")
	}
	text := h.text()
	for _, want := range []string{"SFTP connection", "Connected", "This computer", "Remote SFTP server", "ap-floor2.cfg", "Transfer queue and activity", "Connected SSH file browser to 192.0.2.12", "Upload", "Rename / move", "Active session"} {
		if !strings.Contains(text, want) {
			t.Errorf("client does not show %q", want)
		}
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1440, H: 900}, "transfer-client")
	// Download one file into the local folder.
	c.remote.selected = map[string]bool{"/backups/ap-floor2.cfg": true}
	c.perform(rbOp{action: "download", entries: c.remote.chosen()})
	h.settle("the download", func() bool { return !c.busy })
	var got map[string]any
	for _, p := range h.posts() {
		if p["action"] == "download" {
			got = p
		}
	}
	if got == nil || got["connectionId"] != "conn1" || got["localPath"] != `C:\Users\operator\ap-floor2.cfg` || got["password"] != nil {
		t.Errorf("download request %v", got)
	}
	// The rail's open tab collapses the sidebar on a second press.
	v.selectTab("settings", true)
	if !v.layoutPrefs().Collapsed {
		t.Error("the open rail tab did not collapse the sidebar")
	}
	v.selectTab("settings", true)
	if v.layoutPrefs().Collapsed {
		t.Error("the rail tab did not reopen the sidebar")
	}
}

func TestTransferNamesAndPaths(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "x\n"} {
		if rbSimpleName(bad) {
			t.Errorf("%q accepted as a file name", bad)
		}
	}
	if rbJoinRemote("/", "a") != "/a" || rbJoinRemote("/x/", "a") != "/x/a" || rbJoinRemote("", "a") != "./a" {
		t.Error("joinRemote")
	}
	if rbJoinLocal(`C:\Users\`, "a") != `C:\Users\a` || rbJoinLocal("/home", "a") != "/home/a" {
		t.Error("joinLocal")
	}
	if rbDirname("/a/b", "remote") != "/a" || rbDirname("/a", "remote") != "/" || rbDirname("a", "remote") != "." {
		t.Error("dirname")
	}
	if rbBytes(float64(9830)) != "9.6 KB" || rbBytes(float64(512)) != "512 B" || rbBytes(nil) != "-" {
		t.Errorf("bytes %q %q", rbBytes(float64(9830)), rbBytes(float64(512)))
	}
}
