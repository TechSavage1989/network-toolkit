package term

import (
	"strings"
	"testing"
)

func dump(e *Emulator) string {
	var b strings.Builder
	for i := 0; i < e.Lines(); i++ {
		l := e.Line(i)
		if l.Wrapped {
			b.WriteString("~")
		}
		for j, c := range l.Cells {
			b.WriteRune(c.Ch)
			b.WriteString(strings.Repeat("|", int(c.Width)))
			b.WriteString(l.Combining(j))
		}
		b.WriteString("\n")
	}
	x, y := e.Cursor()
	b.WriteString(strings.Repeat("#", x+1) + strings.Repeat("$", y+1))
	return b.String()
}

func TestSnapshotRoundTrip(t *testing.T) {
	e := New(20, 5, Options{Scrollback: 100})
	e.WriteString("\x1b]0;core-sw1\x07plain line\r\n\x1b[1;31mred bold\x1b[0m \x1b[38;2;10;20;30mrgb\x1b[48;5;200m bg\x1b[0m\r\n")
	e.WriteString("wide 日本 and é combining\r\n")
	for i := 0; i < 12; i++ {
		e.WriteString("scroll line " + strings.Repeat("x", i) + "\r\n")
	}
	e.WriteString("\x1b[?2004h\x1b[?1h\x1b[5 q\x1b[3;4r\x1b[2;7H")
	data, state, err := e.Capture(0)
	if err != nil {
		t.Fatal(err)
	}
	r := New(80, 24, Options{Scrollback: 100})
	if err := r.Restore(data, state); err != nil {
		t.Fatal(err)
	}
	if dump(r) != dump(e) {
		t.Fatalf("restored display differs:\n%s\n---\n%s", dump(r), dump(e))
	}
	for i := 0; i < e.Lines(); i++ {
		for j := range e.Line(i).Cells {
			if e.Line(i).Cells[j].Attr != r.Line(i).Cells[j].Attr {
				t.Fatalf("attr %d,%d", i, j)
			}
		}
	}
	if !r.BracketedPaste || !r.AppCursorKeys || r.CursorShape != 5 || r.Title() != "core-sw1" || r.cur.top != 2 || r.cur.bottom != 3 {
		t.Fatal("modes not restored")
	}
	// Output after the restore continues where it was.
	e.WriteString("next")
	r.WriteString("next")
	if dump(r) != dump(e) {
		t.Fatal("continued output differs")
	}
	// The alternate screen comes back as the shown one.
	e.WriteString("\x1b[?1049h\x1b[Hvi screen")
	data, state, _ = e.Capture(0)
	r2 := New(10, 3, Options{})
	if err := r2.Restore(data, state); err != nil || !r2.AltScreen() || dump(r2) != dump(e) {
		t.Fatalf("alt screen: %v", err)
	}
	// A size limit leaves out the oldest scrollback lines only.
	data, state, err = e.Capture(23 * 12)
	if err != nil {
		t.Fatal(err)
	}
	r3 := New(10, 3, Options{})
	if err := r3.Restore(data, state); err != nil || r3.MainLines() >= e.MainLines() || r3.MainLines() < 5 {
		t.Fatalf("limited: %v %d", err, r3.MainLines())
	}
}

func TestSnapshotRefusesDamagedInput(t *testing.T) {
	e := New(10, 3, Options{})
	e.WriteString("abc")
	data, state, _ := e.Capture(0)
	before := dump(e)
	for _, bad := range []struct{ data, state string }{
		{data[:len(data)-3], string(state)},
		{strings.Replace(data, "abc", "ab\x01", 1), string(state)},
		{data, strings.Replace(string(state), SnapshotFormat, "xterm", 1)},
		{data, strings.Replace(string(state), `"cols":10`, `"cols":9`, 1)},
		{data, "[]"},
	} {
		if err := e.Restore(bad.data, []byte(bad.state)); err == nil {
			t.Fatalf("accepted %q", bad.state)
		}
		if dump(e) != before {
			t.Fatal("a refused restore changed the display")
		}
	}
}
