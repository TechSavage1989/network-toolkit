package editor

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestWordWrapBreaksAtSpacesAndInsideLongWords(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	long := strings.Repeat("description uplink to 192.0.2.9 ", 12)
	word := strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVo", 12)
	d := openText(t, e, l, "wrap.txt", "short line\n"+long+"\n"+word+"\nlast")
	e.wrap.OnChange(true)
	u.Layout()
	if !e.view.Wrap || e.view.hbarH(&u.Ctx) != 0 {
		t.Fatal("wrap not on")
	}
	x := &u.Ctx
	s1, _ := d.Line(1)
	st := e.view.starts(x, 1, s1)
	if len(st) < 2 {
		t.Fatalf("long line not wrapped: %d rows", len(st))
	}
	width := e.view.wrapWidth(x)
	for i, rs := range st {
		end := u16len(s1)
		if i+1 < len(st) {
			end = st[i+1].col
			// Rows break after spaces: each later row starts a word.
			if s1[byteAt(s1, end)-1] != ' ' {
				t.Fatalf("row %d breaks inside a word at %d", i, end)
			}
		}
		// Without its hanging spaces, a row fits.
		text := strings.TrimRight(s1[rs.b:byteAt(s1, end)], " ")
		if w := e.view.xIn(x, s1, rs, rs.col+u16len(text)) - rs.px; w > width+0.01 {
			t.Fatalf("row %d is %.1f wide, room %.1f", i, w, width)
		}
	}
	s2, _ := d.Line(2)
	if st2 := e.view.starts(x, 2, s2); len(st2) < 2 {
		t.Fatal("a word longer than the row was not broken")
	}
	rows := e.view.rows(x)
	if rows[0].line != 0 || !rows[1].first || rows[1].line != 1 || rows[2].line != 1 || rows[2].first {
		t.Fatalf("rows %+v", rows[:3])
	}
	// The gutter numbers only the first row of each line, and a click on
	// a continuation row puts the caret in it.
	r := rows[2]
	tr := e.view.textRect(x)
	p, ok := e.view.posAt(x, ui.Point{X: tr.X + padLeft + 2, Y: r.y + 3})
	if !ok || p.Line != 1 || p.Col != r.start.col {
		t.Fatalf("click on row 2 gave %v, row starts at %d", p, r.start.col)
	}
	// Down moves by row, Home and End stay in the row.
	e.view.setCaret(x, Pos{1, 0}, false)
	e.view.goalX = 0
	e.focusIn(e.view)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowDown})
	if d.Caret != (Pos{1, st[1].col}) {
		t.Fatalf("Down went to %v, the next row starts at %d", d.Caret, st[1].col)
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd})
	if d.Caret.Line != 1 || d.Caret.Col != st[2].col-1 {
		t.Fatalf("End went to %v", d.Caret)
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome})
	if d.Caret.Col != st[1].col {
		t.Fatalf("Home went to %v", d.Caret)
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "wrap")
	// A document that fits does not scroll.
	u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: ui.Point{X: tr.X + 50, Y: tr.Y + 50}, Wheel: -1})
	if d.wrapLine != 0 || d.wrapPx != 0 {
		t.Fatalf("wheel: line %d px %.1f", d.wrapLine, d.wrapPx)
	}
}

func TestWordWrapScrollsALongDocument(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	var b strings.Builder
	for i := 0; i < 400; i++ {
		b.WriteString(strings.Repeat("interface GigabitEthernet0/1 description uplink ", 1+i%4))
		b.WriteString("\n")
	}
	d := openText(t, e, l, "many.txt", b.String())
	e.wrap.OnChange(true)
	u.Layout()
	x := &u.Ctx
	e.focusIn(e.view)
	// Ctrl+End reaches the end; the last row shows at the bottom.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd, Mods: ui.ModCtrl})
	l.pump(t, func() bool { return d.HasLine(d.Lines() - 1) })
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd, Mods: ui.ModCtrl})
	rows := e.view.rows(x)
	lastRow := rows[len(rows)-1]
	if d.Caret.Line != d.Lines()-1 || lastRow.line != d.Lines()-1 {
		t.Fatalf("caret %v, last row on line %d", d.Caret, lastRow.line)
	}
	// The wheel scrolls by rows; turning wrap off keeps the line at the top.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome, Mods: ui.ModCtrl})
	tr := e.view.textRect(x)
	for i := 0; i < 30; i++ {
		u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: ui.Point{X: tr.X + 50, Y: tr.Y + 50}, Wheel: -1})
	}
	top := d.wrapLine
	if top < 10 || top > 60 {
		t.Fatalf("30 notches reached line %d", top)
	}
	e.wrap.OnChange(false)
	if got := int64((d.ScrollY - padTop) / e.view.lineH()); got < top-1 || got > top+1 {
		t.Fatalf("wrap off shows line %d, wrap showed %d", got, top)
	}
	e.wrap.OnChange(true)
	// Ctrl+Home goes back to the top.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome, Mods: ui.ModCtrl})
	if d.wrapLine != 0 || d.wrapPx != 0 {
		t.Fatalf("top: line %d px %.1f", d.wrapLine, d.wrapPx)
	}
	// The bar's thumb moves with the view.
	track, thumb := e.view.vbar(x)
	if thumb.Empty() || thumb.Y > track.Y+3 {
		t.Fatalf("thumb %+v", thumb)
	}
	e.view.dragWrapBar(x, 0.5)
	if d.wrapLine < 150 || d.wrapLine > 250 {
		t.Fatalf("half way is line %d", d.wrapLine)
	}
}
