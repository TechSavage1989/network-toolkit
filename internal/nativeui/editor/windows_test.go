package editor

import (
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// A tab moves to a detached editor window with its unsaved edits and comes
// back when that window closes; the source lets it go only once accepted.
func TestMoveToSeparateWindowAndBack(t *testing.T) {
	main, u, l, f, _ := newTestEditor(t, ui.Light)
	main.win = newWindowSync(main, nil, "")
	main.win.available = true
	view := NewEditor(viewsBackend{f, "view1"}, l.post)
	vu := ui.NewUI(ui.Light, nativeuitest.NewHost(), &ui.Box{Node: ui.Node{Children: []ui.Widget{view}}, Axis: ui.AxisColumn, Align: ui.AlignStretch})
	vu.Resize(ui.Size{W: 640, H: 400})
	view.x = &vu.Ctx
	view.win = newWindowSync(view, nil, "view1")
	view.win.available = true
	transfers := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.views == nil {
			return 0
		}
		return len(f.views.order)
	}
	poll := func(w *windowSync) {
		done := make(chan struct{})
		go func() { w.poll(); close(done); l.post(func() {}) }()
		l.pump(t, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}

	path := filepath.Join(t.TempDir(), "edge.cfg")
	if err := os.WriteFile(path, []byte("hostname edge-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main.OpenPath(path)
	l.pump(t, func() bool { return main.active != nil && !main.active.Loading })
	d := main.active
	u.Layout()
	main.view.focus(&u.Ctx)
	typeText(u, "!")
	l.pump(t, func() bool { return !d.Busy() })

	moved := false
	main.moveToWindow(d)
	l.pump(t, func() bool { return transfers() == 1 && !main.win.busy() })
	if !d.frozen || len(main.docs) != 1 {
		t.Fatal("the tab is not protected while it moves")
	}
	if _, err := d.Replace(Pos{}, Pos{}, "x"); err == nil {
		t.Fatal("a moving tab took an edit")
	}
	// The detached window receives and accepts it; the main window then
	// lets the tab go without closing its buffer.
	poll(view.win)
	l.pump(t, func() bool { return len(view.docs) == 1 && !view.docs[0].Loading })
	got := view.docs[0]
	if s, _ := got.Line(0); s != "!hostname edge-1" || !got.Dirty() || got.UID != d.UID || got.Path != path {
		t.Fatalf("received %q dirty %v", s, got.Dirty())
	}
	poll(main.win)
	moved = len(main.docs) == 0
	f.mu.Lock()
	kept := f.docs[d.UID] != nil
	f.mu.Unlock()
	if !moved || !kept {
		t.Fatal("the source kept the tab or closed the buffer")
	}
	// It edits there with its own lease.
	vu.Layout()
	view.view.focus(&vu.Ctx)
	vu.Dispatch(&ui.Event{Kind: ui.Char, Rune: '#'})
	l.pump(t, func() bool { return !got.Busy() })
	if s, _ := got.Line(0); s != "#!hostname edge-1" || got.Err != "" {
		t.Fatalf("edit in the detached window: %q %q", s, got.Err)
	}
	// Closing the detached window returns the document first.
	if view.win.beforeViewClose() {
		t.Fatal("the window closed with a document")
	}
	l.pump(t, func() bool { return transfers() == 2 && !view.win.busy() })
	poll(main.win)
	l.pump(t, func() bool { return len(main.docs) == 1 && !main.docs[0].Loading })
	poll(view.win)
	f.mu.Lock()
	released := f.views.released["view1"]
	f.mu.Unlock()
	if len(view.docs) != 0 || !view.closing || !released {
		t.Fatalf("detached window: %d docs closing %v", len(view.docs), view.closing)
	}
	back := main.docs[0]
	if s, _ := back.Line(0); s != "#!hostname edge-1" || !back.Dirty() {
		t.Fatalf("returned %q", s)
	}
}
