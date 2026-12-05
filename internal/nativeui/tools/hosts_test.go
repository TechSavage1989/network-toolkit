package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

const hostsFixture = "# Example hosts file (synthetic)\n127.0.0.1\tlocalhost\n::1\tlocalhost\n192.0.2.10\tapp.example.com app\n192.0.2.11\tapi.example.com\n192.0.2.12\tapi.example.com # second address\n# 192.0.2.20\told.example.com\n198.51.100.20\tstaging.example.com\n"

func hostsRoutes() map[string]any {
	r := overviewRoutes()
	r["/api/local-tools/hosts"] = map[string]any{"available": true, "path": `C:\Windows\System32\drivers\etc\hosts`, "exists": true,
		"content": hostsFixture, "revision": "r1", "encoding": "UTF-8", "newline": "CRLF", "editable": true}
	return r
}

func resetHosts() {
	hostsConf.snapshot, hostsConf.loading, hostsConf.attempted, hostsConf.operation, hostsConf.err = nil, false, false, nil, ""
	hostsConf.draft, hostsConf.view, hostsConf.filter, hostsConf.query = "", "entries", "all", ""
	hostsConf.undo, hostsConf.redo, hostsConf.selected, hostsConf.last = nil, nil, map[int]bool{}, nil
	hostsConf.findOpen, hostsConf.issues = false, false
}

func TestHostsFileEntriesAndText(t *testing.T) {
	nativeuitest.LoadIcons(t)
	resetHosts()
	h := newSVGHarness(t, fakeEngine(t, hostsRoutes()))
	h.shell.Show("hosts")
	words := []string{"Hosts file editor", "Review and save", "Entries", "Add entry", "Find / replace", "0 errors · 1 warnings",
		"6 enabled · 1 disabl", "app.example.com app", "staging.example.com", "Saved", "9 lin"}
	h.pump(func() bool {
		p := h.painted()
		for _, w := range words {
			if !strings.Contains(p, w) {
				return false
			}
		}
		return true
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "hosts-entries")

	page := findHostsPage(h)
	page.toggleSelected(false) // nothing selected: no change
	hostsConf.selected = map[int]bool{8: true}
	page.toggleSelected(false)
	if !strings.Contains(hostsConf.draft, "# 198.51.100.20\tstaging.example.com") || !hostsDirty() {
		t.Fatalf("disable: %q", hostsConf.draft)
	}
	page.travel("undo")
	if hostsDirty() {
		t.Fatal("undo should restore the loaded text")
	}
	page.travel("redo")
	hostsConf.issues = true
	page.toggleFind(nil)
	hostsConf.find = "example"
	page.render()
	h.ui.Layout()
	p := h.painted()
	for _, w := range []string{"Unsaved changes", "Ctrl+F find", "Match case", "Whole hostname", "match", "api.example.com has another IPv4 address on line 5."} {
		if !strings.Contains(p, w) {
			t.Fatalf("text view lacks %q", w)
		}
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "hosts-text")
}

func findHostsPage(h *harness) *hostsPage {
	var out *hostsPage
	ui.Walk(h.shell, func(w ui.Widget) bool {
		if p, ok := w.(*hostsPage); ok {
			out = p
			return false
		}
		return true
	})
	return out
}

func TestHostsModel(t *testing.T) {
	d := hostsParse(hostsFixture + "300.1.1.1 bad\n192.0.2.30 bad_host-\n")
	if d.errors != 2 || d.warnings != 1 || d.enabled != 8 || d.disabled != 1 {
		t.Fatalf("counts %d %d %d %d", d.errors, d.warnings, d.enabled, d.disabled)
	}
	if a := hostsAddress("::ffff:192.0.2.1"); a == nil || a.canonical != "::ffff:c000:201" {
		t.Fatalf("mapped %v", a)
	}
	if got := hostsSort("192.0.2.2 b10.example\n192.0.2.3 b9.example\n# note\n192.0.2.1 a.example\n"); got != "192.0.2.3 b9.example\n192.0.2.2 b10.example\n# note\n192.0.2.1 a.example\n" {
		t.Fatalf("sort %q", got)
	}
	if txt, n := hostsDeduplicate("192.0.2.1 a b\n192.0.2.1 A b\n192.0.2.1 a b # x\n"); n != 1 || txt != "192.0.2.1 a b\n192.0.2.1 a b # x\n" {
		t.Fatalf("dedup %q %d", txt, n)
	}
	if m := hostsMatches("web.example web2 web", "web", false, true); len(m) != 1 || m[0].start != 17 {
		t.Fatalf("whole %v", m)
	}
	if s, err := decodeHostsImport([]byte{0xff, 0xfe, 'a', 0, '\n', 0}, "auto"); err != nil || s != "a\n" {
		t.Fatalf("utf16 %q %v", s, err)
	}
}
