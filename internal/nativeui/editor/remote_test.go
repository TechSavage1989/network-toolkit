package editor

import (
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/terminal"
)

func TestRemoteFileOpensBoundToItsTerminal(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	// The fake engine reads the "remote" path from the local disk.
	path := filepath.Join(t.TempDir(), "router.cfg")
	if err := os.WriteFile(path, []byte("hostname lab-router\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved := 0
	e.openRemote(terminal.RemoteFile{SessionID: "s1", Path: path, Name: "router.cfg", AfterSave: func() { saved++ }})
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	d := e.active
	id := f.opened[len(f.opened)-1]
	if id.Binding.Kind != "terminal" || id.Binding.SessionID != "s1" || id.ID != "terminal:s1:"+path || id.Source != "SSH terminal" {
		t.Fatalf("identity %+v", id)
	}
	if s, _ := d.Line(0); s != "hostname lab-router" {
		t.Fatalf("line %q", s)
	}
	// Opening it again shows the same tab.
	e.openRemote(terminal.RemoteFile{SessionID: "s1", Path: path})
	if len(e.docs) != 1 {
		t.Fatalf("%d tabs", len(e.docs))
	}
	u.Layout()
	e.view.focus(&u.Ctx)
	typeText(u, "!")
	l.pump(t, func() bool { return !d.Busy() })
	e.Save(false)
	l.pump(t, func() bool { return !d.Busy() && saved == 1 })
	// A new remote file opens empty and is written by its first save.
	np := filepath.Join(filepath.Dir(path), "new.txt")
	e.openRemote(terminal.RemoteFile{SessionID: "s1", Path: np, Create: true})
	l.pump(t, func() bool { return e.active != d && !e.active.Loading })
	if got := f.opened[len(f.opened)-1]; got.Path != np || e.active.Units() != 0 {
		t.Fatalf("new file %+v units %d", got, e.active.Units())
	}
}
