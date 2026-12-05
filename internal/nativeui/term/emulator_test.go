package term

import (
	"strings"
	"testing"
)

func screen(e *Emulator) string {
	var out []string
	for y := 0; y < e.rows; y++ {
		out = append(out, e.ScreenLine(y).String())
	}
	return strings.Join(out, "\n")
}

func all(e *Emulator) []string {
	var out []string
	for i := 0; i < e.Lines(); i++ {
		out = append(out, e.Line(i).String())
	}
	return out
}

func TestPrintWrapAndCursor(t *testing.T) {
	e := New(5, 3, Options{})
	e.WriteString("abcdefg")
	if got := screen(e); got != "abcde\nfg\n" {
		t.Fatalf("screen %q", got)
	}
	if !e.ScreenLine(1).Wrapped || e.ScreenLine(0).Wrapped {
		t.Fatal("wrap flags")
	}
	if x, y := e.Cursor(); x != 2 || y != 1 {
		t.Fatalf("cursor %d,%d", x, y)
	}
	// Pending wrap: writing exactly to the last column keeps the cursor there.
	e = New(5, 3, Options{})
	e.WriteString("abcde")
	if x, y := e.Cursor(); x != 4 || y != 0 {
		t.Fatalf("pending wrap cursor %d,%d", x, y)
	}
	e.WriteString("\r\nX")
	if got := screen(e); got != "abcde\nX\n" {
		t.Fatalf("after CRLF %q", got)
	}
}

func TestScrollbackAndTrim(t *testing.T) {
	e := New(10, 3, Options{Scrollback: 5})
	for i := 0; i < 20; i++ {
		e.WriteString("line" + string(rune('a'+i)) + "\r\n")
	}
	if e.Lines() != 8 {
		t.Fatalf("lines %d", e.Lines())
	}
	if e.Trimmed() != 13 {
		t.Fatalf("trimmed %d", e.Trimmed())
	}
	got := all(e)
	if got[0] != "linen" || got[6] != "linet" || got[7] != "" {
		t.Fatalf("%q", got)
	}
}

func TestCSICursorAndErase(t *testing.T) {
	e := New(10, 4, Options{})
	e.WriteString("0123456789\r\nabcdefghij\r\nKLMNOPQRST")
	e.WriteString("\x1b[2;3H\x1b[K")
	if got := e.ScreenLine(1).String(); got != "ab" {
		t.Fatalf("EL0 %q", got)
	}
	e.WriteString("\x1b[1;5H\x1b[1K")
	if got := e.ScreenLine(0).String(); got != "     56789" {
		t.Fatalf("EL1 %q", got)
	}
	e.WriteString("\x1b[3;4H\x1b[2P")
	if got := e.ScreenLine(2).String(); got != "KLMPQRST" {
		t.Fatalf("DCH %q", got)
	}
	e.WriteString("\x1b[2@")
	if got := e.ScreenLine(2).String(); got != "KLM  PQRST" {
		t.Fatalf("ICH %q", got)
	}
	e.WriteString("\x1b[3X")
	if got := e.ScreenLine(2).String(); got != "KLM   QRST" {
		t.Fatalf("ECH %q", got)
	}
	e.WriteString("\x1b[2J")
	if got := screen(e); got != "\n\n\n" {
		t.Fatalf("ED2 %q", got)
	}
}

func TestInsertDeleteLinesInRegion(t *testing.T) {
	e := New(4, 5, Options{})
	e.WriteString("a\r\nb\r\nc\r\nd\r\ne")
	e.WriteString("\x1b[2;4r") // region rows 2..4
	e.WriteString("\x1b[2;1H\x1b[L")
	if got := screen(e); got != "a\n\nb\nc\ne" {
		t.Fatalf("IL %q", got)
	}
	e.WriteString("\x1b[2;1H\x1b[2M")
	if got := screen(e); got != "a\nc\n\n\ne" {
		t.Fatalf("DL %q", got)
	}
	// Scrolling inside a region never feeds the scrollback.
	e.WriteString("\x1b[4;1Hx\n\n\n")
	if e.Lines() != 5 {
		t.Fatalf("region scroll added scrollback: %d", e.Lines())
	}
}

func TestSGR(t *testing.T) {
	e := New(20, 2, Options{})
	e.WriteString("\x1b[1;31mA\x1b[0;38;5;200;48;2;1;2;3mB\x1b[4:3mC\x1b[38:2::9:8:7mD\x1b[m E")
	l := e.ScreenLine(0)
	if a := l.Cells[0].Attr; a.Flags&AttrBold == 0 || a.FG != ColorIndex(1) {
		t.Fatalf("A %+v", a)
	}
	if a := l.Cells[1].Attr; a.FG != ColorIndex(200) || a.BG != ColorRGB(1, 2, 3) || a.Flags&AttrBold != 0 {
		t.Fatalf("B %+v", a)
	}
	if a := l.Cells[2].Attr; a.Flags&AttrCurlyUnderline == 0 {
		t.Fatalf("C %+v", a)
	}
	if a := l.Cells[3].Attr; a.FG != ColorRGB(9, 8, 7) {
		t.Fatalf("D %+v", a)
	}
	if a := l.Cells[5].Attr; a != (Attr{}) {
		t.Fatalf("E %+v", a)
	}
}

func TestAltScreen(t *testing.T) {
	e := New(10, 3, Options{})
	e.WriteString("shell$ ")
	e.WriteString("\x1b[?1049h\x1b[Hvim")
	if !e.AltScreen() || screen(e) != "vim\n\n" {
		t.Fatalf("alt %q", screen(e))
	}
	e.WriteString("\x1b[?1049l")
	if e.AltScreen() || screen(e) != "shell$\n\n" {
		t.Fatalf("back %q", screen(e))
	}
	if x, y := e.Cursor(); x != 7 || y != 0 {
		t.Fatalf("cursor %d,%d", x, y)
	}
}

func TestWideAndCombining(t *testing.T) {
	e := New(5, 2, Options{})
	e.WriteString("ab漢x")
	l := e.ScreenLine(0)
	if l.Cells[2].Width != 2 || l.Cells[3].Width != 0 || l.String() != "ab漢x" {
		t.Fatalf("%q %+v", l.String(), l.Cells)
	}
	e.WriteString("字") // does not fit in the last column: wraps whole
	if e.ScreenLine(1).String() != "字" || e.ScreenLine(0).String() != "ab漢x" {
		t.Fatalf("%q / %q", e.ScreenLine(0).String(), e.ScreenLine(1).String())
	}
	e = New(5, 1, Options{})
	e.WriteString("éz")
	if got := e.ScreenLine(0).String(); got != "éz" {
		t.Fatalf("combining %q", got)
	}
}

func TestReplies(t *testing.T) {
	e := New(10, 5, Options{})
	var got []string
	e.Reply = func(b []byte) { got = append(got, string(b)) }
	e.WriteString("\x1b[3;4H\x1b[6n\x1b[c\x1b[>c\x1b[5n")
	want := []string{"\x1b[3;4R", "\x1b[?1;2c", "\x1b[>0;276;0c", "\x1b[0n"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}

func TestModesAndTitle(t *testing.T) {
	e := New(10, 5, Options{})
	title := ""
	e.OnTitle = func(s string) { title = s }
	e.WriteString("\x1b[?1h\x1b[?2004h\x1b[?1000h\x1b[?1006h\x1b[?25l\x1b]0;my title\x07\x1b]2;two\x1b\\")
	if !e.AppCursorKeys || !e.BracketedPaste || e.Mouse != MouseVT200 || !e.MouseSGR || e.CursorVisible {
		t.Fatal("modes")
	}
	if title != "two" {
		t.Fatalf("title %q", title)
	}
	// Split UTF-8 and split escape sequences across writes.
	e = New(10, 2, Options{})
	e.Write([]byte{0xe6, 0xbc})
	e.Write([]byte{0xa2, 0x1b, '['})
	e.Write([]byte("31mA"))
	if l := e.ScreenLine(0); l.String() != "漢A" || l.Cells[2].Attr.FG != ColorIndex(1) {
		t.Fatalf("%q", l.String())
	}
}

func TestLineDrawing(t *testing.T) {
	e := New(10, 1, Options{})
	e.WriteString("\x1b(0lqk\x1b(Bq")
	if got := e.ScreenLine(0).String(); got != "┌─┐q" {
		t.Fatalf("%q", got)
	}
}

func TestConvertEol(t *testing.T) {
	e := New(10, 3, Options{ConvertEol: true})
	e.WriteString("ab\ncd")
	if screen(e) != "ab\ncd\n" {
		t.Fatalf("%q", screen(e))
	}
}

func TestTabs(t *testing.T) {
	e := New(20, 1, Options{})
	e.WriteString("a\tb\x1b[Zc")
	if got := e.ScreenLine(0).String(); got != "a       c" {
		t.Fatalf("%q", got)
	}
}

func TestReflowNarrowerAndBack(t *testing.T) {
	e := New(10, 3, Options{})
	e.WriteString("0123456789abcd\r\nxy")
	e.Resize(5, 3)
	got := all(e)
	want := []string{"01234", "56789", "abcd", "xy"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("narrow %q", got)
	}
	if x, y := e.Cursor(); x != 2 || y != 2 {
		t.Fatalf("cursor after narrow %d,%d (screen %q)", x, y, screen(e))
	}
	e.Resize(20, 3)
	got = all(e)
	if got[0] != "0123456789abcd" || got[1] != "xy" {
		t.Fatalf("wide %q", got)
	}
	if x, y := e.Cursor(); x != 2 || y != 1 {
		t.Fatalf("cursor after widen %d,%d", x, y)
	}
	e.WriteString("Z")
	if e.ScreenLine(1).String() != "xyZ" {
		t.Fatalf("typing after reflow %q", screen(e))
	}
}

func TestRowsGrowPullsScrollback(t *testing.T) {
	e := New(5, 2, Options{})
	e.WriteString("a\r\nb\r\nc\r\nd")
	e.Resize(5, 4)
	if screen(e) != "a\nb\nc\nd" {
		t.Fatalf("%q", screen(e))
	}
	if _, y := e.Cursor(); y != 3 {
		t.Fatalf("cursor row %d", y)
	}
	e.Resize(5, 2)
	if screen(e) != "c\nd" {
		t.Fatalf("shrink %q", screen(e))
	}
	// Shrinking with blank rows below the cursor drops those first.
	e = New(5, 4, Options{})
	e.WriteString("a")
	e.Resize(5, 2)
	if screen(e) != "a\n" || e.Lines() != 2 {
		t.Fatalf("blank shrink %q %d", screen(e), e.Lines())
	}
}

func TestDECSCUSRAndSaveRestore(t *testing.T) {
	e := New(10, 3, Options{})
	e.WriteString("\x1b[5 q\x1b[2;3H\x1b[31m\x1b7\x1b[H\x1b[m\x1b8X")
	if e.CursorShape != 5 || !e.CursorBlink {
		t.Fatal("cursor shape")
	}
	if c := e.ScreenLine(1).Cells[2]; c.Ch != 'X' || c.Attr.FG != ColorIndex(1) {
		t.Fatalf("%+v", c)
	}
}

func TestRepeatAndReverseIndex(t *testing.T) {
	e := New(10, 3, Options{})
	e.WriteString("x\x1b[3b")
	if e.ScreenLine(0).String() != "xxxx" {
		t.Fatal(screen(e))
	}
	e.WriteString("\x1b[H\x1bMtop")
	if screen(e) != "top\nxxxx\n" {
		t.Fatalf("%q", screen(e))
	}
}
