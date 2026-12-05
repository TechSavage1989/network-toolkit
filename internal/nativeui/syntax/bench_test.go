package syntax

import (
	"strings"
	"testing"
)

const benchJS = `function greet(name) {
  // say hello to 192.0.2.10
  const msg = "Hello, " + name + "!";
  if (/^[a-z]+$/i.test(name)) { return msg.toUpperCase(); }
  return ` + "`${msg} again`" + `;
}
`

func BenchmarkHighlightJS(b *testing.B) {
	text := strings.Repeat(benchJS, 60)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Highlight(text, "javascript"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHighlightMarkdown(b *testing.B) {
	text := strings.Repeat("# Title\n\nSome *emphasis* and **strong** text with `code` and a [link](http://example.com).\n\n- item one\n- item two\n\n", 60)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Highlight(text, "markdown"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRegexpExec(b *testing.B) {
	re := MustCompile(`\b(?:error|fail(?:ed|ure)?|denied)\b|\d{1,3}(?:\.\d{1,3}){3}`, "i")
	text := []rune(strings.Repeat("Interface Gi0/1 is up, line protocol is up; neighbour 192.0.2.10 failed to respond. ", 4))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		from := 0
		for {
			m, err := re.Exec(text, from, 0)
			if err != nil {
				b.Fatal(err)
			}
			if m == nil {
				break
			}
			from = m[1]
			if m[1] == m[0] {
				from++
			}
		}
	}
}
