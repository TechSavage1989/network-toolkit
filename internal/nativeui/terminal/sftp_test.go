package terminal

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

// fakeSFTP is /api/remote-browser over a tiny in-memory tree.
type fakeSFTP struct {
	mu       sync.Mutex
	tree     map[string][]sftpEntry
	requests []map[string]any
	probe    bool
}

func newFakeSFTP() *fakeSFTP {
	return &fakeSFTP{probe: true, tree: map[string][]sftpEntry{
		"/home/admin": {
			{Name: "notes10.txt", Path: "/home/admin/notes10.txt", Size: 2048.0},
			{Name: "configs", Path: "/home/admin/configs", Directory: true},
			{Name: "notes9.txt", Path: "/home/admin/notes9.txt", Size: 12.0},
			{Name: "bad/name", Path: "/home/admin/bad/name"},
		},
		"/home/admin/configs": {
			{Name: "core.cfg", Path: "/home/admin/configs/core.cfg", Size: 3000000.0},
		},
	}}
}

func (f *fakeSFTP) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/remote-browser" {
		http.NotFound(w, r)
		return
	}
	var req map[string]any
	json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	out := json.NewEncoder(w)
	p, _ := req["path"].(string)
	switch req["action"] {
	case "probe":
		out.Encode(map[string]any{"ok": true, "supported": f.probe})
	case "list":
		if p == "." {
			p = "/home/admin"
		}
		list, ok := f.tree[p]
		if !ok {
			w.WriteHeader(400)
			out.Encode(map[string]string{"error": "No such folder"})
			return
		}
		out.Encode(map[string]any{"ok": true, "path": p, "entries": list})
	case "preview":
		out.Encode(map[string]any{"binary": false, "content": "hostname core\n"})
	default:
		out.Encode(map[string]any{"ok": true})
	}
}

func (f *fakeSFTP) actions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		a, _ := r["action"].(string)
		if p, ok := r["path"].(string); ok {
			a += " " + p
		}
		if p, ok := r["newPath"].(string); ok {
			a += " -> " + p
		}
		out = append(out, a)
	}
	return out
}

func rowNames(f *sftpUI) []string {
	var out []string
	for _, c := range f.list.Children {
		if r, ok := c.(*sftpRow); ok {
			out = append(out, r.e.Name)
		}
	}
	return out
}

func TestSFTPSidebarBrowsesAndChangesFiles(t *testing.T) {
	fake := newFakeSFTP()
	w, u, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	f := w.files
	if !f.available() || w.sidebar.railBtn["files"].Hidden {
		t.Fatal("SFTP tab not offered for a connected SSH terminal")
	}
	// Nothing is probed until the tab is shown.
	if len(fake.actions()) != 0 {
		t.Fatalf("probed early: %v", fake.actions())
	}
	w.sidebar.show("files")
	if f.check.Hidden || !strings.Contains(f.checkMsg.Text, "Checking") {
		t.Fatalf("check note: %q", f.checkMsg.Text)
	}
	settle()
	if f.browser.Hidden {
		t.Fatal("browser not shown")
	}
	if got := strings.Join(rowNames(f), ","); got != "configs,notes9.txt,notes10.txt" {
		t.Fatalf("rows %s", got)
	}
	if f.address.Value != "/home/admin" || f.status.Text != "3 items" || f.title.Text != "switch-core" {
		t.Fatalf("address %q status %q title %q", f.address.Value, f.status.Text, f.title.Text)
	}
	// Filter, then select and open a folder.
	f.filter.SetValue("notes")
	f.filter.OnChange("notes")
	if got := strings.Join(rowNames(f), ","); got != "notes9.txt,notes10.txt" {
		t.Fatalf("filter rows %s", got)
	}
	f.filter.SetValue("")
	f.filter.OnChange("")
	m := f.current()
	m.selected = "/home/admin/notes9.txt"
	f.paint()
	for _, b := range f.needFile {
		if b.Disabled {
			t.Fatal("file buttons disabled with a selection")
		}
	}
	f.open(m, m.entries[0])
	settle()
	if f.address.Value != "/home/admin/configs" || len(f.list.Children) != 1 {
		t.Fatalf("open folder: %q %d", f.address.Value, len(f.list.Children))
	}
	if got := f.list.Children[0].(*sftpRow).size; got != "2.9 MB" {
		t.Errorf("size %q", got)
	}
	f.command("up")
	settle()
	if f.address.Value != "/home/admin" {
		t.Fatalf("up: %q", f.address.Value)
	}

	// Rename through its dialog.
	m.selected = "/home/admin/notes9.txt"
	f.command("rename")
	d := topDialog(u)
	if d == nil {
		t.Fatal("no rename dialog")
	}
	var field *ui.TextField
	ui.Walk(d, func(x ui.Widget) bool {
		if tf, ok := x.(*ui.TextField); ok && field == nil {
			field = tf
		}
		return true
	})
	field.SetValue("notes-old.txt")
	field.OnEnter()
	settle()
	// Delete needs its confirmation box.
	m.selected = "/home/admin/configs"
	f.command("delete")
	d = topDialog(u)
	var box *ui.Checkbox
	var del *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if c, ok := x.(*ui.Checkbox); ok {
			box = c
		}
		if b, ok := x.(*ui.Button); ok && b.Text == "Delete" {
			del = b
		}
		return true
	})
	del.OnClick()
	settle()
	box.Checked = true
	del.OnClick()
	settle()
	want := []string{
		"rename /home/admin/notes9.txt -> /home/admin/notes-old.txt",
		"list /home/admin/configs", "remove /home/admin/configs/core.cfg", "rmdir /home/admin/configs",
	}
	got := strings.Join(fake.actions(), "\n")
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
	if strings.Count(got, "rmdir") != 1 {
		t.Errorf("deleted without confirmation:\n%s", got)
	}

	// Copy and paste into another folder copies the tree.
	fake.mu.Lock()
	fake.requests = nil
	fake.mu.Unlock()
	m.selected = "/home/admin/configs"
	f.command("copy")
	f.load(m, "/home/admin/configs")
	settle()
	f.command("paste")
	settle()
	if got := strings.Join(fake.actions(), "|"); !strings.Contains(got, "mkdir /home/admin/configs/configs") && !strings.Contains(got, "Cannot copy") {
		// copying a folder inside itself is refused before any request
		if strings.Contains(got, "mkdir") {
			t.Errorf("copied a folder into itself: %s", got)
		}
	}
	if !strings.Contains(f.noteText.Text, "inside itself") {
		t.Errorf("note %q", f.noteText.Text)
	}

	// Every request names only the session and the file operation.
	fake.mu.Lock()
	for _, r := range fake.requests {
		for k := range r {
			switch k {
			case "protocol", "sessionId", "action", "path", "newPath", "localPath", "overwrite", "confirm", "permissions":
			default:
				t.Errorf("unexpected field %q", k)
			}
		}
	}
	fake.mu.Unlock()
}

func TestSFTPSidebarUnsupportedAndClosedTerminal(t *testing.T) {
	fake := newFakeSFTP()
	fake.probe = false
	w, _, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	w.sidebar.show("files")
	settle()
	if !strings.Contains(w.files.checkMsg.Text, "does not offer SFTP") || !w.files.browser.Hidden {
		t.Fatalf("note %q", w.files.checkMsg.Text)
	}
	// A terminal that is not a connected SSH session has no SFTP tab.
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "a", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", State: "disconnected"}, {ID: "b", Type: "ssh", Label: "switch-2", Host: "192.0.2.6", State: "disconnected"}}})
	w.sync()
	if !w.sidebar.railBtn["files"].Hidden || w.sidebar.tab != "saved" {
		t.Fatalf("tab %q hidden %v", w.sidebar.tab, w.sidebar.railBtn["files"].Hidden)
	}
}
