package terminal

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

func TestFTPRowsInSavedAndRecent(t *testing.T) {
	w, u := testWorkspace(t)
	prev := OpenFTPEntry
	var opened []string
	OpenFTPEntry = func(_ *app.Shell, kind, id string) { opened = append(opened, kind+":"+id) }
	defer func() { OpenFTPEntry = prev }()
	_ = w.store().Set("ftpProfiles", []map[string]any{
		{"id": "f1", "name": "Backups", "host": "192.0.2.40", "port": 21, "username": "ops", "security": "explicit", "folder": "Lab"},
		{"id": "f2", "host": "192.0.2.41", "port": "990", "username": "ops"},
		{"id": "", "host": "192.0.2.42"},
	})
	_ = w.store().Set("ftpRecent", []map[string]any{{"id": "r1", "host": "192.0.2.43", "port": 21, "username": "u"}})
	defer func() { _ = w.store().Set("ftpProfiles", []any{}); _ = w.store().Set("ftpRecent", []any{}) }()
	s := w.sidebar
	s.show("saved")
	s.folder = ""
	s.changed()
	ftpRows := func() (rows []*ftpRow, head *ftpHead) {
		for _, c := range s.rows.Children {
			if r, ok := c.(*ftpRow); ok {
				rows = append(rows, r)
			}
			if h, ok := c.(*ftpHead); ok {
				head = h
			}
		}
		return
	}
	rows, head := ftpRows()
	if len(rows) != 2 || head == nil || head.count != 2 {
		t.Fatalf("saved ftp rows %d head %v", len(rows), head)
	}
	if rows[0].it.detail() != "ops@192.0.2.40:21 · explicit" || rows[1].it.detail() != "ops@192.0.2.41:990 · ftp" || rows[1].it.title() != "192.0.2.41" {
		t.Fatalf("details %q %q", rows[0].it.detail(), rows[1].it.detail())
	}
	if got := w.folderNames(); len(got) != 1 || got[0] != "Lab" {
		t.Fatalf("folders %v", got)
	}
	// A folder filter that matches no FTP entry hides the section.
	s.folder = "unfiled"
	s.changed()
	if rows, _ := ftpRows(); len(rows) != 1 || rows[0].it.ID != "f2" {
		t.Fatalf("unfiled %d", len(rows))
	}
	s.folder = "folder:Lab"
	s.search.SetValue("nothing-matches")
	s.changed()
	if _, head := ftpRows(); head != nil {
		t.Fatal("empty filtered section shown")
	}
	s.search.SetValue("")
	s.folder = ""
	s.changed()
	rows, _ = ftpRows()
	rows[0].open()
	s.show("recent")
	rec, _ := ftpRows()
	if len(rec) != 1 || rec[0].foldR != (ui.Rect{}) {
		t.Fatalf("recent rows %d", len(rec))
	}
	rec[0].open()
	if len(opened) != 2 || opened[0] != "saved:f1" || opened[1] != "recent:r1" {
		t.Fatalf("opened %v", opened)
	}
	// Remove asks first, then drops only that entry.
	rec[0].remove(w.x)
	u.Layout()
	d := topDialog(u)
	if d == nil {
		t.Fatal("no confirmation")
	}
	var rm *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if b, ok := x.(*ui.Button); ok && b.Text == "Remove connection" {
			rm = b
		}
		return true
	})
	rm.OnClick()
	if len(w.ftpItems("recent")) != 0 || len(w.ftpItems("saved")) != 2 {
		t.Fatal("remove changed the wrong list")
	}
	// Without the FTP client (standalone Terminal) the rows are hidden.
	OpenFTPEntry = nil
	s.show("saved")
	s.changed()
	if rows, head := ftpRows(); len(rows) != 0 || head != nil {
		t.Fatal("ftp rows shown without the FTP client")
	}
}
