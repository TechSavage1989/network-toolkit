package editor

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestIndentCodeKeepsStringsAndComments(t *testing.T) {
	in := "int main(void) {\nif (x) {\nputs(\"{ not a brace\");\n/* {\n  kept */\n}\n#define A 1\nfoo(a,\nb);\n}"
	got, err := indentCode(in, "c", 4, false)
	if err != nil {
		t.Fatal(err)
	}
	want := "int main(void) {\n    if (x) {\n        puts(\"{ not a brace\");\n        /* {\n  kept */\n    }\n#define A 1\n    foo(a,\n        b);\n}"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if out, _ := indentCode("a {\nb\n", "c", 2, true); out != "" {
		t.Fatal("an open brace was indented")
	}
	if _, err := indentCode("}\n", "c", 4, false); err == nil || !strings.Contains(err.Error(), "Unbalanced") {
		t.Fatalf("err %v", err)
	}
}

func TestIndentDocumentIsOneEdit(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Light)
	d := openText(t, e, l, "main.go", "package main\nfunc main() {\nprintln(\"x\")\n}\n")
	if !e.formatAvailable(d) {
		t.Fatal("Indent document is unavailable for Go")
	}
	e.indentDocument(d)
	l.pump(t, func() bool { return !d.Busy() && d.loaded && e.message.Text == "Code indentation updated." })
	if s, _ := d.Line(2); s != "    println(\"x\")" {
		t.Fatalf("line %q", s)
	}
	e.history(false)
	l.pump(t, func() bool { s, _ := d.Line(2); return !d.Busy() && s == "println(\"x\")" })
	j := openText(t, e, l, "a.json", "{\"a\":1}")
	if e.formatAvailable(j) {
		t.Fatal("JSON formatting needs the page's formatter")
	}
}
