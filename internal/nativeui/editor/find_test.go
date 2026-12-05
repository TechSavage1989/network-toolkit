package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// openSample opens a made-up switch configuration of 60 lines, as the
// reference capture of the page's Find window.
func openSample(t *testing.T, e *Editor, l *loop) string {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "interface GigabitEthernet0/%d\n description uplink to 192.0.2.%d\n", i, 9+i)
	}
	text := strings.TrimSuffix(b.String(), "\n")
	path := filepath.Join(t.TempDir(), "Untitled.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && e.active.HasLine(0) })
	return text
}

func idle(t *testing.T, e *Editor, l *loop) {
	t.Helper()
	l.pump(t, func() bool {
		for _, d := range e.docs {
			if d.Busy() {
				return false
			}
		}
		return len(e.find.running) == 0
	})
}

func TestFindWindowFindsCountsReplacesAndMarks(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	openSample(t, e, l)
	u.Layout()
	d := e.active
	// Ctrl+F opens the window on Find with Find what focused; the toolbar's
	// Find shows it is open.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'F', Mods: ui.ModCtrl})
	u.Layout()
	if e.find.win.Hidden || e.find.tab != "find" || u.Focus() != e.find.win.query.field || !e.buttons["find"].Selected {
		t.Fatal("Ctrl+F did not open the Find window on Find")
	}
	if b := e.find.win.Bounds; b.W != 590 || b.X < 400 {
		t.Fatalf("window at %+v", b)
	}
	typeText(u, "uplink")
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
	idle(t, e, l)
	if d.Anchor != (Pos{1, 13}) || d.Caret != (Pos{1, 19}) || e.find.win.message.Text != "Match on line 2." {
		t.Fatalf("Find Next selected %v-%v: %q", d.Anchor, d.Caret, e.find.win.message.Text)
	}
	if e.position.Text != "Ln 2, Col 14 · 6 selected" {
		t.Fatalf("status %q", e.position.Text)
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "find")
	// F3 goes on; Shift+F3 back.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyF3})
	idle(t, e, l)
	if d.Anchor.Line != 3 {
		t.Fatalf("F3 went to line %d", d.Anchor.Line+1)
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyF3, Mods: ui.ModShift})
	idle(t, e, l)
	if d.Anchor.Line != 1 {
		t.Fatalf("Shift+F3 went to line %d", d.Anchor.Line+1)
	}
	// Count.
	e.find.action("count")
	idle(t, e, l)
	if got := e.find.win.message.Text; got != "Count: 30 matches." {
		t.Fatalf("count: %q", got)
	}
	// Find All lists every match in the results panel.
	e.find.action("all-current")
	idle(t, e, l)
	p := e.find.results
	if p.Hidden || p.total() != 32 || p.toggle.Hidden || e.find.win.message.Text != "Find All: 30 hits in 1 file of 1 searched." {
		t.Fatalf("results: hidden %v rows %d: %q", p.Hidden, p.total(), e.find.win.message.Text)
	}
	u.Layout()
	p.row(p.rowAt(2).f, 0)
	l.pump(t, func() bool { r, _ := p.row(p.rowAt(2).f, 0); return r != nil })
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "find-all")
	// A double click on a row goes to its match.
	p.jump(2+5, 0)
	idle(t, e, l)
	if d.Anchor != (Pos{11, 13}) {
		t.Fatalf("jump selected %v", d.Anchor)
	}
	// Mark All paints marks.
	e.find.setTab("mark", false)
	e.find.action("mark")
	idle(t, e, l)
	if got := e.find.win.message.Text; got != "Mark: 30 matches." || len(e.find.marks[d]) != 1 {
		t.Fatalf("mark: %q", got)
	}
	u.Layout()
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	idle(t, e, l)
	if c := e.find.cache[d]; c == nil || len(c.ranges) == 0 {
		t.Fatal("marks were not read for painting")
	}
	// Replace All, then Undo.
	e.find.setTab("replace", false)
	e.find.win.replace.field.SetValue("downlink")
	e.find.action("replace-all")
	idle(t, e, l)
	if got := e.find.win.message.Text; got != "Replace All: 30 occurrences were replaced in the entire file." {
		t.Fatalf("replace all: %q", got)
	}
	if text := f.engineText(d.UID); strings.Contains(text, "uplink") || strings.Count(text, "downlink") != 30 {
		t.Fatal("the engine's text was not replaced")
	}
	if s, _ := d.Line(1); s != " description downlink to 192.0.2.9" {
		t.Fatalf("page not read again: %q", s)
	}
	// Replace one at a time.
	e.find.win.query.field.SetValue("downlink")
	e.find.win.replace.field.SetValue("uplink")
	e.selectOffsets(d, 0, 0, 0, nil)
	e.find.action("next")
	idle(t, e, l)
	e.find.action("replace-one")
	idle(t, e, l)
	if s, _ := d.Line(1); s != " description uplink to 192.0.2.9" || d.Anchor.Line != 3 {
		t.Fatalf("replace: %q, next match on line %d", s, d.Anchor.Line+1)
	}
	// Escape closes the window.
	e.focusIn(e.find.win.query.field)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
	if !e.find.win.Hidden || e.buttons["find"].Selected {
		t.Fatal("Escape did not close the window")
	}
}

func TestFindWindowNotFoundAndModes(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	openSample(t, e, l)
	e.find.open("find")
	e.find.win.query.field.SetValue("nothing-here")
	e.find.action("next")
	idle(t, e, l)
	if got := e.find.win.message.Text; got != "Find: Can’t find the text “nothing-here”." {
		t.Fatal(got)
	}
	// Regular expression mode explains the pattern and finds with it.
	e.find.opts.mode = "regex"
	e.find.win.sync()
	e.find.win.query.field.SetValue(`192\.0\.2\.1\d`)
	e.find.explainCaret(false)
	if e.find.win.explain.Hidden || !strings.Contains(e.find.win.explain.Text, "a digit") {
		t.Fatalf("explain %q", e.find.win.explain.Text)
	}
	e.find.action("count")
	idle(t, e, l)
	if got := e.find.win.message.Text; got != "Count: 10 matches." {
		t.Fatal(got)
	}
	// Extended mode refuses NUL.
	e.find.opts.mode = "extended"
	e.find.win.query.field.SetValue(`a\0`)
	e.find.action("next")
	if !strings.Contains(e.find.win.message.Text, "NUL") {
		t.Fatal(e.find.win.message.Text)
	}
	// Quick fills the fields and the mode and shows Replace.
	for _, q := range quickSearches {
		if q.Label == "Each & on a new line" {
			e.find.useQuick(q)
		}
	}
	if e.find.tab != "replace" || e.find.win.query.field.Value != "&" || e.find.win.replace.field.Value != `\n` || e.find.opts.mode != "extended" {
		t.Fatal("quick search not applied")
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "find-replace-light")
}

func TestBookmarks(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openSample(t, e, l)
	d := e.active
	e.goLine(d, 4)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyF2, Mods: ui.ModCtrl})
	if !e.find.bookmarked(d, 4) {
		t.Fatal("Ctrl+F2 did not bookmark")
	}
	e.goLine(d, 0)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyF2})
	if d.Caret.Line != 4 || !strings.HasPrefix(e.message.Text, "Bookmark on line 5") {
		t.Fatalf("F2 went to %d: %q", d.Caret.Line, e.message.Text)
	}
	// A line added above moves the bookmark.
	e.view.setCaret(&u.Ctx, Pos{0, 0}, false)
	typeText(u, "\n")
	idle(t, e, l)
	if !e.find.bookmarked(d, 5) {
		t.Fatalf("bookmarks %v", e.find.bookmarks[d])
	}
}
