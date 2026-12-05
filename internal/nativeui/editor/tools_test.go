package editor

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func key(u *ui.UI, k ui.Key, mods ui.Mods) {
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: k, Mods: mods})
}

func TestToolsMenuRunsAnEngineTool(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	d := openText(t, e, l, "list.txt", "b\na10\na2")
	u.Layout()
	b := e.buttons["tools"]
	click(u, center(b.Bounds), ui.ButtonLeft)
	m := e.tools.menu
	if m == nil || !b.expanded {
		t.Fatal("the Tools button did not open its menu")
	}
	u.Layout()
	if got := m.root.rect; got.W != 320 || len(m.root.items) != 3 {
		t.Fatalf("root %+v items %d", got, len(m.root.items))
	}
	// Rows: one-line descriptions are 41 px, two-line ones 54 px.
	if h := m.root.rows[0].H; h != 41 {
		t.Fatalf("Lines row is %v px", h)
	}
	if h := m.root.rows[1].H; h != 54 {
		t.Fatalf("Encode / decode row is %v px", h)
	}
	// The keyboard opens Lines and walks to Sort A→Z.
	key(u, ui.KeyArrowRight, 0)
	if m.sub == nil || !m.inSub || m.sub.active != 0 {
		t.Fatal("ArrowRight did not open the Lines submenu")
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "tools-lines")
	for i := 0; i < 4; i++ {
		key(u, ui.KeyArrowDown, 0)
	}
	if got := m.sub.items[m.sub.active].Label; got != "Sort A→Z" {
		t.Fatalf("active %q", got)
	}
	key(u, ui.KeyEnter, 0)
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if got := f.engineText(d.UID); got != "a2\na10\nb" {
		t.Fatalf("sorted %q", got)
	}
	if e.tools.menu != nil || b.expanded {
		t.Fatal("the menu stayed open")
	}
	if want := "Sorted the whole document A→Z (3 lines). Undo (Ctrl+Z) takes it back."; e.message.Text != want {
		t.Fatalf("message %q", e.message.Text)
	}
	// Running it again changes nothing and says so.
	e.runTool("sort-asc")
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if want := "The lines of the selected lines are already in A→Z order."; e.message.Text != want {
		t.Fatalf("message %q", e.message.Text)
	}
	// Undo takes it back in one step.
	key(u, 'Z', ui.ModCtrl)
	l.pump(t, func() bool { return !d.Busy() })
	if got := f.engineText(d.UID); got != "b\na10\na2" {
		t.Fatalf("after undo %q", got)
	}
}

func TestToolsMenuMouseAndClose(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	openText(t, e, l, "a.txt", "hello")
	u.Layout()
	b := e.buttons["tools"]
	click(u, center(b.Bounds), ui.ButtonLeft)
	m := e.tools.menu
	u.Layout()
	// Hovering a group opens its submenu at once when none is open.
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: center(m.root.rows[2])})
	if m.sub == nil || m.open != 2 {
		t.Fatal("hover did not open Format")
	}
	u.Layout()
	if !m.sub.rect.Intersect(m.root.rect).Empty() && m.sub.rect.X < m.root.rect.Right()-1 && m.sub.rect.Right() > m.root.rect.X+1 {
		t.Fatalf("submenu %+v covers root %+v", m.sub.rect, m.root.rect)
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "tools-format")
	// A second click on the button closes it.
	click(u, center(b.Bounds), ui.ButtonLeft)
	if e.tools.menu != nil {
		t.Fatal("a second click did not close the menu")
	}
	// Escape closes the submenu first, then the menu.
	click(u, center(b.Bounds), ui.ButtonLeft)
	m = e.tools.menu
	key(u, ui.KeyArrowRight, 0)
	key(u, ui.KeyEscape, 0)
	if m.sub != nil || e.tools.menu == nil {
		t.Fatal("Escape did not close only the submenu")
	}
	key(u, ui.KeyEscape, 0)
	if e.tools.menu != nil {
		t.Fatal("Escape did not close the menu")
	}
}

func TestDecodeThePartBeforeIt(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	d := openText(t, e, l, "b64.txt", "aGVsbG8=!rest")
	u.Layout()
	key(u, 'B', ui.ModCtrl|ui.ModShift)
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if got := f.engineText(d.UID); got != "aGVsbG8=!rest" {
		t.Fatalf("a failed decode changed the text: %q", got)
	}
	if e.tools.offer == nil || e.tools.wrap.Hidden || !strings.Contains(e.tools.barText.Text, "line 1, column 9") {
		t.Fatalf("no offer (%q, bar %q)", e.message.Text, e.tools.barText.Text)
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "tools-partial")
	click(u, center(e.tools.decode.Bounds), ui.ButtonLeft)
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if got := f.engineText(d.UID); got != "hello!rest" {
		t.Fatalf("decoded %q", got)
	}
	if !strings.HasPrefix(e.message.Text, "Decoded the part before line 1, column 9 from Base64") || !e.tools.wrap.Hidden {
		t.Fatalf("message %q", e.message.Text)
	}
	// An edit takes an offer away.
	key(u, 'Z', ui.ModCtrl)
	l.pump(t, func() bool { return !d.Busy() })
	e.runTool("base64-decode")
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if e.tools.offer == nil {
		t.Fatal("no offer the second time")
	}
	e.view.focus(&u.Ctx)
	typeText(u, "x")
	l.pump(t, func() bool { return !d.Busy() })
	if e.tools.offer != nil || !e.tools.wrap.Hidden {
		t.Fatal("typing kept the offer")
	}
}

func TestSplitJoinCommentAndDuplicate(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	d := openText(t, e, l, "q.txt", "a&b&c")
	u.Layout()
	key(u, 'L', ui.ModCtrl|ui.ModShift)
	top := u.Overlays()[len(u.Overlays())-1].Widget.(*askCard)
	if top.field.Value != "&" || top.box == nil {
		t.Fatal("the Split dialog has no separator field or checkbox")
	}
	top.answer(true)
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if got := f.engineText(d.UID); got != "a\nb\nc" {
		t.Fatalf("split %q", got)
	}
	// Join with ", " over the whole document.
	e.active.Caret, e.active.Anchor = Pos{0, 0}, Pos{0, 0}
	key(u, 'J', ui.ModCtrl)
	top = u.Overlays()[len(u.Overlays())-1].Widget.(*askCard)
	top.field.SetValue(", ")
	top.answer(true)
	l.pump(t, func() bool { return e.tools.running == nil && !d.Busy() })
	if got := f.engineText(d.UID); got != "a, b, c" {
		t.Fatalf("joined %q", got)
	}

	p := openText(t, e, l, "s.py", "x = 1\n\ny = 2\nz = 3")
	u.Layout()
	// Select lines 1 to 3 (part of line 3).
	p.Anchor, p.Caret = Pos{0, 2}, Pos{2, 1}
	e.view.anchorOff, e.view.caretOff = 2, 8
	key(u, 0xBF, ui.ModCtrl)
	l.pump(t, func() bool { return !p.Busy() })
	if got := f.engineText(p.UID); got != "# x = 1\n\n# y = 2\nz = 3" {
		t.Fatalf("commented %q (%s)", got, e.message.Text)
	}
	p.Anchor, p.Caret = Pos{0, 0}, Pos{2, 3}
	e.view.anchorOff, e.view.caretOff = e.view.offsetOr(p.Anchor), e.view.offsetOr(p.Caret)
	key(u, 0xBF, ui.ModCtrl)
	l.pump(t, func() bool { return !p.Busy() })
	if got := f.engineText(p.UID); got != "x = 1\n\ny = 2\nz = 3" {
		t.Fatalf("uncommented %q", got)
	}
	p.Anchor, p.Caret = Pos{3, 1}, Pos{3, 1}
	e.view.anchorOff, e.view.caretOff = e.view.offsetOr(p.Anchor), e.view.offsetOr(p.Caret)
	key(u, 'D', ui.ModCtrl)
	l.pump(t, func() bool { return !p.Busy() })
	if got := f.engineText(p.UID); got != "x = 1\n\ny = 2\nz = 3\nz = 3" {
		t.Fatalf("duplicated %q", got)
	}
}

func TestToggleCommentRules(t *testing.T) {
	for _, c := range []struct{ lang, in, out string }{
		{"python", "a\n  b", "# a\n  # b"},
		{"python", "# a\n  # b", "a\n  b"},
		{"html", "<p>\n</p>", "<!-- <p> -->\n<!-- </p> -->"},
		{"html", "<!-- <p> -->", "<p>"},
		{"javascript", "x()", "// x()"},
		{"sql", "select", "-- select"},
	} {
		got, ok := toggleComment(c.in, c.lang)
		if !ok || got != c.out {
			t.Errorf("%s %q: %q", c.lang, c.in, got)
		}
	}
	if _, ok := toggleComment("x", "text"); ok {
		t.Error("plain text has comment syntax")
	}
	if got := withExamples("a `x = 1 → # x = 1`."); got != "a x = 1 → # x = 1." {
		t.Errorf("withExamples %q", got)
	}
}

func TestRightClickMenuHasTheToolGroups(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openText(t, e, l, "a.txt", "hello world")
	u.Layout()
	click(u, center(e.view.Bounds), ui.ButtonRight)
	m, ok := u.Overlays()[len(u.Overlays())-1].Widget.(*cascade)
	if !ok {
		t.Fatal("no menu")
	}
	var groups []string
	for _, it := range m.root.items {
		if it.Sub != nil {
			groups = append(groups, it.Label)
		}
	}
	if strings.Join(groups, ",") != "Lines,Encode / decode,Format" || m.descRoot {
		t.Fatalf("groups %v", groups)
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "context-menu")
}
