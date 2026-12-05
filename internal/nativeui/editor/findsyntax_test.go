package editor

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestQuickSearchesMatchThePage(t *testing.T) {
	b, err := os.ReadFile("../../../web/assets/editor-find.js")
	if err != nil {
		t.Fatal(err)
	}
	// A Windows checkout may end lines with CRLF.
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	i, j := strings.Index(s, "// QUICK-BEGIN\n"), strings.Index(s, "// QUICK-END")
	if i < 0 || j < i {
		t.Fatal("QUICK-BEGIN/QUICK-END markers not found in editor-find.js")
	}
	var page, ours []any
	if err := json.Unmarshal([]byte(s[i+len("// QUICK-BEGIN\n"):j]), &page); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(quickJSON), &ours); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(page)
	c, _ := json.Marshal(ours)
	if string(a) != string(c) {
		t.Fatal("the Quick list differs from editor-find.js; copy it again")
	}
	if len(quickSearches) < 10 {
		t.Fatal("quick searches not read")
	}
}

func TestDecodeExtended(t *testing.T) {
	for in, want := range map[string]string{`a\nb`: "a\nb", `a\r\nb`: "a\nb", `\t`: "\t", `\\`: `\`, `\x41`: "A", `é`: "é", `\x0d`: "\n", `\q`: `\q`, `x\`: `x\`} {
		if got, err := decodeExtended(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{`\0`, `\x00`, `\u0000`} {
		if _, err := decodeExtended(in); err == nil {
			t.Errorf("%q decoded", in)
		}
	}
}

func TestExplain(t *testing.T) {
	cases := []struct {
		text, mode, field string
		caret             int
		want              string
	}{
		{`\d+`, "regex", "find", 2, `\d — a digit 0–9`},
		{`\d+`, "regex", "find", 3, `+ — the item before, once or more`},
		{`(?<port>\d+)`, "regex", "find", 3, `(?<port> — starts group 1, named “port”: ${port} in Replace with`},
		{`[^ab]`, "regex", "find", 1, `[^ab] — one character that is not “ab”`},
		{`$2=$1`, "regex", "replace", 2, `$2 — the text of group 2`},
		{`a\tb`, "extended", "find", 3, `\t — a tab`},
		{`abc`, "normal", "find", 1, ``},
	}
	for _, c := range cases {
		if got := explain(c.text, c.caret, c.mode, c.field); got != c.want {
			t.Errorf("%q at %d: %q", c.text, c.caret, got)
		}
	}
}
