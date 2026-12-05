package term

import "testing"

func TestMarkerFollowsScrollReflowAndTrim(t *testing.T) {
	e := New(10, 3, Options{Scrollback: 5})
	e.WriteString("aaa\r\nbbbbbbbbbbbbbb\r\nccc\r\n")
	m := e.Mark(e.Trimmed() + 1) // the wrapped "bbbb…" line
	if m == nil || e.Line(m.Line()-e.Trimmed()).String() != "bbbbbbbbbb" {
		t.Fatalf("mark: %v", m.Line())
	}
	e.WriteString("ddd\r\n")
	if got := e.Line(m.Line() - e.Trimmed()).String(); got != "bbbbbbbbbb" {
		t.Fatalf("after scroll %q", got)
	}
	e.Resize(20, 3)
	if got := e.Line(m.Line() - e.Trimmed()).String(); got != "bbbbbbbbbbbbbb" {
		t.Fatalf("after reflow %q", got)
	}
	for i := 0; i < 20; i++ {
		e.WriteString("x\r\n")
	}
	if m.Line() != -1 {
		t.Fatalf("trimmed marker should be gone, got %d", m.Line())
	}
}
