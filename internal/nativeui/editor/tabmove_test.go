package editor

import (
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// A tab dragged away from the strip opens in a new editor window
// (editor-drag.js); Escape keeps it; an Alt drag shows the detach target
// and moves the tab to the editor window it is dropped on.
func TestTabDragAwayOpensANewWindow(t *testing.T) {
	main, u, l, f, h := newTestEditor(t, ui.Light)
	main.win = newWindowSync(main, nil, "")
	main.win.available = true
	destinations := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		if f.views == nil {
			return nil
		}
		for _, id := range f.views.order {
			out = append(out, f.views.transfers[id].info.Destination)
		}
		return out
	}
	open := func(name string) *Document {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("hostname "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		main.OpenPath(path)
		l.pump(t, func() bool { return main.active != nil && main.active.Path == path && !main.active.Loading })
		return main.active
	}
	a := open("a.cfg")
	open("b.cfg")
	u.Layout()
	strip := main.tabs.Bounds
	tab := ui.Point{X: strip.X + 80, Y: strip.Y + strip.H/2}
	down := func(p ui.Point, mods ui.Mods) {
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: p, Button: ui.ButtonLeft, Mods: mods})
	}
	move := func(p ui.Point) { u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p}) }
	up := func(p ui.Point) { u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: p, Button: ui.ButtonLeft}) }
	below := ui.Point{X: tab.X + 20, Y: strip.Bottom() + 120}

	// Escape cancels: nothing moves and the release does nothing.
	down(tab, 0)
	move(below)
	if main.away == nil || main.away.doc != a || main.away.alt {
		t.Fatal("the drag away was not reported")
	}
	u.Paint(h.C)
	main.Event(&u.Ctx, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
	up(below)
	if main.away != nil || len(destinations()) != 0 || len(main.docs) != 2 {
		t.Fatal("Escape did not keep the tab")
	}
	// Back over the strip it reorders as before; released there, nothing moves.
	down(tab, 0)
	move(below)
	move(ui.Point{X: tab.X + 10, Y: tab.Y})
	if main.away != nil {
		t.Fatal("returning to the strip did not end the drag away")
	}
	up(ui.Point{X: tab.X + 10, Y: tab.Y})
	// Released away: a new editor window.
	down(tab, 0)
	move(below)
	up(below)
	l.pump(t, func() bool { return len(destinations()) == 1 && !main.win.busy() })
	if got := destinations(); got[0] != "view1" {
		t.Fatalf("destination %v", got)
	}

}

// An Alt drag shows the detach target and moves the tab to the editor
// window of this engine it is dropped on.
func TestTabAltDragMovesToTheWindowUnderThePointer(t *testing.T) {
	main, u, l, f, h := newTestEditor(t, ui.Light)
	main.win = newWindowSync(main, nil, "")
	main.win.available = true
	destinations := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		if f.views == nil {
			return nil
		}
		for _, id := range f.views.order {
			out = append(out, f.views.transfers[id].info.Destination)
		}
		return out
	}
	open := func(name string) *Document {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("hostname "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		main.OpenPath(path)
		l.pump(t, func() bool { return main.active != nil && main.active.Path == path && !main.active.Loading })
		return main.active
	}
	a := open("a.cfg")
	open("b.cfg")
	u.Layout()
	strip := main.tabs.Bounds
	tab := ui.Point{X: strip.X + 80, Y: strip.Y + strip.H/2}
	down := func(p ui.Point, mods ui.Mods) {
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: p, Button: ui.ButtonLeft, Mods: mods})
	}
	move := func(p ui.Point) { u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p}) }
	up := func(p ui.Point) { u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: p, Button: ui.ButtonLeft}) }
	below := ui.Point{X: tab.X + 20, Y: strip.Bottom() + 120}

	_ = below
	_ = a
	// Alt: the detach target shows, and a drop on another window of this
	// engine moves the tab there.
	shell := &app.Shell{EnginePort: 5000}
	main.win.sh = shell
	main.win.views = []viewInfo{{ID: "0abcdef12", State: "open"}}
	shell.WindowAt = func(p ui.Point) (int, string, bool) {
		if p.X > 2000 {
			return 5000, "0abcdef", false
		}
		return 0, "", false
	}
	down(tab, ui.ModAlt)
	move(ui.Point{X: tab.X + 40, Y: tab.Y})
	if main.away == nil || !main.away.alt {
		t.Fatal("the Alt drag was not reported")
	}
	if z := main.detachZone(&u.Ctx); z.Y < strip.Bottom()+12 || z.H < 54 {
		t.Fatalf("detach target %+v", z)
	}
	u.Paint(h.C)
	// Nowhere useful: the tab stays and the person is told.
	empty := ui.Point{X: 600, Y: 700}
	move(empty)
	up(empty)
	if len(destinations()) != 0 || main.message.Text == "" {
		t.Fatalf("a drop on no window: %v %q", destinations(), main.message.Text)
	}
	down(tab, ui.ModAlt)
	far := ui.Point{X: 2400, Y: 300}
	move(far)
	up(far)
	l.pump(t, func() bool { return len(destinations()) == 1 })
	if got := destinations(); got[0] != "0abcdef12" {
		t.Fatalf("destination %v", got)
	}
}
