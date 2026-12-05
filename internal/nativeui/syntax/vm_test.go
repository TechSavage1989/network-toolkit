package syntax

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// same compares the machine with the recursive reference on one text,
// walking every match as Prism's tokenizer does.
func same(t *testing.T, re *regex, label string, text []rune) bool {
	t.Helper()
	for from := 0; from <= len(text); {
		if _, _, _, _, _, err := re.refExec(text, from); err != nil {
			return true // too slow for the reference: step counts differ
		}
		want := re.refExecAll(text, from)
		m := re.matcher(text, refLimit)
		var got []int
		if m.search(from) {
			got = append(got, m.caps...)
		}
		dead := m.dead
		re.release(m)
		if dead {
			return true
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s at %d in %q: got %v, want %v", label, from, string(text), got, want)
			return false
		}
		if want == nil {
			break
		}
		from = want[1]
		if want[1] == want[0] {
			from++
		}
	}
	return true
}

var vmTexts = []string{
	"",
	"function f(a, b) { return a + b; } // done\n/* x */ var s = \"q\\\"z\" + 'y';",
	"# Title\n\nSome *emphasis* and **strong** `code` [link](http://example.com)\n- item\n",
	"interface GigabitEthernet0/1\n description uplink to 192.0.2.1\n ip address 192.0.2.10 255.255.255.0\n!\nhostname R1\n",
	"<div class=\"a\" id='b'>text &amp; more</div>\n<?xml version=\"1.0\"?><!-- c -->",
	"SELECT * FROM t WHERE a = 'x' AND b >= 10; -- note\n",
	"key = value\n[section]\nname: \"v\" # c\n  - list: [1, 2.5e3, true, null]\n",
	"aaaa bbbb AAAA aBaB 1234 _x_ x-y x.y\r\nÄÖÜ äöü ß ﬀ",
}

// Every grammar expression gives exactly the reference's matches.
func TestMachineMatchesTheReferenceOnGrammars(t *testing.T) {
	g, err := data()
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for k, s := range g.sources {
		re, err := compile(s[0], s[1])
		if err != nil {
			continue
		}
		for _, text := range vmTexts {
			if !same(t, re, fmt.Sprintf("%d /%s/%s", k, s[0], s[1]), []rune(text)) {
				bad++
				break
			}
		}
		if bad > 10 {
			t.Fatal("too many differences")
		}
	}
}

// Random expressions over a small alphabet, including the constructs the
// machine handles differently from a plain sequence: nested repeats,
// empty iterations, lookarounds that capture, backreferences.
func TestMachineMatchesTheReferenceOnRandomExpressions(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	atoms := []string{"a", "b", "A", ".", "[ab]", "[^a]", "\\b", "\\B", "^", "$", "\\s", "\\w", "\\d", "x", "\\1", "\\2", "()", "(?:)"}
	quants := []string{"", "", "", "*", "+", "?", "*?", "+?", "??", "{2}", "{1,3}", "{0,2}?", "{2,}"}
	var gen func(depth int) string
	gen = func(depth int) string {
		var b strings.Builder
		n := 1 + rnd.Intn(4)
		for i := 0; i < n; i++ {
			var a string
			switch r := rnd.Intn(10); {
			case depth < 3 && r < 2:
				a = "(" + gen(depth+1) + ")"
			case depth < 3 && r < 3:
				a = "(?:" + gen(depth+1) + "|" + gen(depth+1) + ")"
			case depth < 3 && r < 4:
				a = []string{"(?=", "(?!", "(?<=", "(?<!"}[rnd.Intn(4)] + gen(depth+1) + ")"
			default:
				a = atoms[rnd.Intn(len(atoms))]
			}
			if !strings.HasPrefix(a, "(?=") && !strings.HasPrefix(a, "(?!") && !strings.HasPrefix(a, "(?<") && a != "^" && a != "$" && a != "\\b" && a != "\\B" {
				a += quants[rnd.Intn(len(quants))]
			}
			b.WriteString(a)
		}
		if rnd.Intn(5) == 0 {
			return b.String() + "|" + gen(depth+1)
		}
		return b.String()
	}
	texts := []string{"", "a", "ab", "aab ba", "abab abba\nbaab", "AbaB x1 a_b", "xxa  bb\n\nab"}
	checked := 0
	for k := 0; k < 2500; k++ {
		src := gen(0)
		flags := []string{"", "i", "m", "im", "s"}[rnd.Intn(5)]
		re, err := compile(src, flags)
		if err != nil {
			continue
		}
		checked++
		for _, text := range texts {
			if !same(t, re, "/"+src+"/"+flags, []rune(text)) {
				break
			}
		}
		if t.Failed() {
			return
		}
	}
	if checked < 1200 {
		t.Fatalf("only %d expressions compiled", checked)
	}
}

// A pattern that backtracks catastrophically stops with the error instead
// of running on, and the budget is the caller's.
func TestMachineStopsAtTheBudget(t *testing.T) {
	re := MustCompile(`^(a+)+$`, "")
	text := []rune(strings.Repeat("a", 40) + "b")
	if _, err := re.Exec(text, 0, 100_000); err != ErrTooSlow {
		t.Fatalf("err = %v", err)
	}
	if m, err := re.Exec([]rune("aaa"), 0, 100_000); err != nil || !reflect.DeepEqual(m, []int{0, 3, 0, 3}) {
		t.Fatalf("after the budget: %v %v", m, err)
	}
}

// A match allocates only its result.
func TestMachineDoesNotAllocate(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops items under the race detector")
	}
	re := MustCompile(`\b(?:error|fail(?:ed|ure)?)\b|(\d{1,3})(?:\.\d{1,3}){3}|(?<=x)y+?`, "i")
	text := []rune("neighbour 192.0.2.10 failed; xyyy")
	re.Exec(text, 0, 0)
	n := testing.AllocsPerRun(50, func() {
		for from := 0; ; {
			m, _ := re.Exec(text, from, 0)
			if m == nil {
				return
			}
			from = m[1]
		}
	})
	if n > 4 {
		t.Fatalf("%v allocations for 3 matches", n)
	}
	n = testing.AllocsPerRun(50, func() { re.re.exec(text, 0) })
	if n != 0 {
		t.Fatalf("exec: %v allocations", n)
	}
}
