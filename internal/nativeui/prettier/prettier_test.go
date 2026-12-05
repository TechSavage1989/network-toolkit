package prettier

import (
	"strings"
	"testing"
	"time"
)

// The page's formatter runs natively: one example per parser family.
func TestFormatLikeThePage(t *testing.T) {
	start := time.Now()
	cases := []struct{ parser, in, want string }{
		{"json", `{"name":"edge-1","ports":[1,2,3]}`, "{ \"name\": \"edge-1\", \"ports\": [1, 2, 3] }\n"},
		{"babel", "const a={b:1,c:[1,2]};function f(x){return x*2}", "const a = { b: 1, c: [1, 2] };\nfunction f(x) {\n  return x * 2;\n}\n"},
		{"typescript", "let x:number=1", "let x: number = 1;\n"},
		{"css", "a{color:red;margin:0}", "a {\n  color: red;\n  margin: 0;\n}\n"},
		{"yaml", "a:   1\nb:\n    - x", "a: 1\nb:\n  - x\n"},
		{"markdown", "# Title\n*  item", "# Title\n\n- item\n"},
		{"html", "<div><p>hi</p></div>", "<div><p>hi</p></div>\n"},
		{"graphql", "query{a{b}}", "query {\n  a {\n    b\n  }\n}\n"},
	}
	for _, c := range cases {
		got, err := Format(c.in, c.parser, 2, false)
		if err != nil {
			t.Fatalf("%s: %v", c.parser, err)
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.parser, got, c.want)
		}
	}
	t.Logf("all parsers in %v", time.Since(start))
	if got, _ := Format("function f(){return 1}", "babel", 4, true); !strings.Contains(got, "\treturn 1;") {
		t.Errorf("tabs: %q", got)
	}
	if _, err := Format("{", "json", 2, false); err == nil {
		t.Error("a syntax error was not reported")
	}
}
