package terminal

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestSavedSessionFoldersAndActions(t *testing.T) {
	w, u := testWorkspace(t)
	_ = w.saveProfile("", "core", "Lab", Config{Type: "ssh", Host: "192.0.2.5", Port: 22, Username: "admin", AuthMethod: "password"})
	_ = w.saveProfile("", "", "", Config{Type: "telnet", Host: "192.0.2.9", Port: 23})
	s := w.sidebar
	s.show("saved")
	s.changed()
	if got := w.folderNames(); len(got) != 1 || got[0] != "Lab" {
		t.Fatalf("folders %v", got)
	}
	if len(s.folderSel.Options) != 3 || s.folderBox.Hidden {
		t.Fatalf("filter options %v", s.folderSel.Options)
	}
	rows := func() []*libRow {
		var out []*libRow
		for _, c := range s.rows.Children {
			if r, ok := c.(*libRow); ok {
				out = append(out, r)
			}
		}
		return out
	}
	s.folder = "unfiled"
	s.changed()
	if r := rows(); len(r) != 1 || r[0].p.Config.Type != "telnet" {
		t.Fatalf("unfiled rows %d", len(r))
	}
	s.folder = "folder:Lab"
	s.changed()
	r := rows()
	if len(r) != 1 || r[0].p.Name != "core" {
		t.Fatalf("Lab rows %d", len(r))
	}
	// Move to folder keeps the session where it is in the list.
	r[0].folderDialog()
	u.Layout()
	d := topDialog(u)
	if d == nil {
		t.Fatal("no folder dialog")
	}
	var field *ui.TextField
	ui.Walk(d, func(x ui.Widget) bool {
		if f, ok := x.(*ui.TextField); ok && field == nil {
			field = f
		}
		return true
	})
	field.SetValue("  Core\x07 switches ")
	field.OnEnter()
	ps := w.profiles()
	if ps[1].Folder != "Core switches" || ps[1].Name != "core" {
		t.Fatalf("moved %+v", ps[1])
	}
	if s.folder != "" {
		t.Fatal("filter of a folder that is gone stays")
	}
	// Rename and Duplicate.
	r = rows()
	var core *libRow
	for _, x := range r {
		if x.p.Name == "core" {
			core = x
		}
	}
	core.nameDialog("duplicate")
	u.Layout()
	closeTop(u)
	if got := description(core.p.Config); got != "SSH · admin@192.0.2.5:22" {
		t.Fatalf("description %q", got)
	}
}

func TestSavedOrderAndSidebarDivider(t *testing.T) {
	w, _ := testWorkspace(t)
	_ = w.store().Set("terminalProfiles", []any{})
	_ = w.store().Set("terminalSavedManualOrder", false)
	for _, n := range []string{"bravo", "alpha", "charlie"} {
		_ = w.saveProfile("", n, "", Config{Type: "telnet", Host: "192.0.2.1", Port: 23})
	}
	names := func() string {
		var out []string
		for _, p := range w.savedOrder() {
			out = append(out, p.Name)
		}
		return strings.Join(out, ",")
	}
	if names() != "alpha,bravo,charlie" {
		t.Fatalf("by name %s", names())
	}
	ids := map[string]string{}
	for _, p := range w.profiles() {
		ids[p.Name] = p.ID
	}
	if !w.moveSaved(ids["charlie"], ids["alpha"], false) || names() != "charlie,alpha,bravo" {
		t.Fatalf("moved %s", names())
	}
	if w.moveSaved(ids["charlie"], ids["alpha"], false) {
		t.Fatal("a move that changes nothing")
	}
	d := w.divider
	w.Bounds.W = 1042
	_ = w.store().Set("terminalSidebarCollapsed", false)
	_ = w.store().Set("terminalSidebarWidth", 300)
	key := func(k ui.Key, shift bool) {
		e := &ui.Event{Kind: ui.KeyDown, Key: k}
		if shift {
			e.Mods = ui.ModShift
		}
		d.Event(&ui.Ctx{Theme: ui.Dark}, e)
	}
	key(ui.KeyArrowLeft, true)
	if got := w.store().Int("terminalSidebarWidth", 0); got != 340 {
		t.Fatalf("Shift+Left %d", got)
	}
	key(ui.KeyEnd, false)
	if got := w.store().Int("terminalSidebarWidth", 0); got != 480 {
		t.Fatalf("End %d", got)
	}
	key(ui.KeyHome, false)
	key(ui.KeyEnter, false)
	if !d.collapsed() || w.store().Int("terminalSidebarWidth", 0) != 300 {
		t.Fatal("Enter hides, Home resets")
	}
	key(ui.KeySpace, false)
	if d.collapsed() {
		t.Fatal("Space shows")
	}
}
