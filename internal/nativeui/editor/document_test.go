package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTemp(t *testing.T, f *fakeBackend, l *loop, content string) *Document {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	d := newDocument(f, l.post, nil)
	d.Path, d.ID, d.Source = path, "local:"+path, "Local computer"
	var done bool
	var err error
	d.open("", func(e error) { done, err = true, e })
	l.pump(t, func() bool { return done })
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDocumentOpensEditsAndSaves(t *testing.T) {
	f, l := newFake(), newLoop()
	d := openTemp(t, f, l, "hostname lab-switch-01\r\ninterface Gi0/1\r\n description uplink to 192.0.2.10\r\n")
	if d.Format.EOL != "CRLF" || d.Lines() != 4 {
		t.Fatalf("format %+v lines %d", d.Format, d.Lines())
	}
	if s, _ := d.Line(1); s != "interface Gi0/1" {
		t.Fatalf("line 1 %q", s)
	}
	end, err := d.Replace(Pos{0, 9}, Pos{0, 22}, "core-01\nip domain-name example.com")
	if err != nil {
		t.Fatal(err)
	}
	if end != (Pos{1, 26}) || d.Lines() != 5 {
		t.Fatalf("end %v lines %d", end, d.Lines())
	}
	// Typing sends one edit per keystroke, in order.
	at := end
	for _, r := range "!x" {
		at, _ = d.Replace(at, at, string(r))
	}
	l.pump(t, func() bool { return !d.Busy() })
	want := "hostname core-01\nip domain-name example.com!x\ninterface Gi0/1\n description uplink to 192.0.2.10\n"
	if got := f.engineText(d.UID); got != want {
		t.Fatalf("engine holds %q", got)
	}
	if !d.Dirty() || !d.CanUndo() {
		t.Fatal("not dirty")
	}
	var saveErr error
	saved := false
	d.Save("", d.Format, false, func(e error) { saved, saveErr = true, e })
	l.pump(t, func() bool { return saved })
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	b, _ := os.ReadFile(d.Path)
	if string(b) != strings.ReplaceAll(want, "\n", "\r\n") || d.Dirty() {
		t.Fatalf("saved %q dirty %v", b, d.Dirty())
	}
	// Undo goes back through the engine's history and reads the page again.
	undone := false
	d.History(false, func() { undone = true })
	l.pump(t, func() bool { return undone && !d.Busy() })
	if s, _ := d.Line(1); s != "ip domain-name example.com!" {
		t.Fatalf("after undo %q", s)
	}
}

func TestDocumentPagesThroughALargeFile(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 50000; i++ {
		fmt.Fprintf(&b, "interface GigabitEthernet1/0/%d description 192.0.2.%d\n", i, i%250)
	}
	f, l := newFake(), newLoop()
	d := openTemp(t, f, l, b.String())
	if d.Lines() != 50001 || d.HasLine(40000) {
		t.Fatalf("lines %d", d.Lines())
	}
	d.Ensure(40000, 40)
	l.pump(t, func() bool { return d.HasLine(40039) && !d.Busy() })
	if s, _ := d.Line(40000); s != "interface GigabitEthernet1/0/40000 description 192.0.2.0" {
		t.Fatalf("line %q", s)
	}
	// An edit far down the file reaches the engine at the right offset.
	if _, err := d.Replace(Pos{40000, 0}, Pos{40000, 0}, "! "); err != nil {
		t.Fatal(err)
	}
	l.pump(t, func() bool { return !d.Busy() })
	text := f.engineText(d.UID)
	if got := strings.Split(text, "\n")[40000]; got != "! interface GigabitEthernet1/0/40000 description 192.0.2.0" {
		t.Fatalf("engine line %q", got)
	}
	// Select all and copy reads the whole document in pieces.
	var copied string
	d.ReadRange(0, d.Units(), func(s string, err error) { copied = s })
	l.pump(t, func() bool { return copied != "" })
	if copied != text {
		t.Fatal("copy differs")
	}
}

func TestUnicodeColumnsAreUTF16(t *testing.T) {
	f, l := newFake(), newLoop()
	d := openTemp(t, f, l, "a😀b\nc")
	if s, _ := d.Line(0); u16len(s) != 4 {
		t.Fatal(s)
	}
	if _, err := d.Replace(Pos{0, 3}, Pos{0, 3}, "é"); err != nil {
		t.Fatal(err)
	}
	l.pump(t, func() bool { return !d.Busy() })
	if got := f.engineText(d.UID); got != "a😀éb\nc" {
		t.Fatalf("%q", got)
	}
	if nextCol("a😀b", 1) != 3 || prevCol("a😀b", 3) != 1 {
		t.Fatal("steps")
	}
}
