package syntax

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestSpansMatchThePage colours samples and compares them with the page's
// own Prism (testdata/spans.json, written by scripts/prism-spans.cjs).
func TestSpansMatchThePage(t *testing.T) {
	raw, err := os.ReadFile("testdata/spans.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Language string
		Text     string
		Spans    [][3]any
	}
	if err := json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	for _, s := range samples {
		start := time.Now()
		got, err := Highlight(s.Text, s.Language)
		if err != nil {
			t.Errorf("%s: %v", s.Language, err)
			continue
		}
		took := time.Since(start)
		want := make([]Span, len(s.Spans))
		for i, w := range s.Spans {
			want[i] = Span{int(w[0].(float64)), int(w[1].(float64)), w[2].(string)}
		}
		n := min(len(got), len(want))
		for i := 0; i < n; i++ {
			if got[i] != want[i] {
				t.Errorf("%s: span %d is %v, the page has %v (%q)", s.Language, i, got[i], want[i], excerpt(s.Text, want[i]))
				break
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d spans, the page has %d", s.Language, len(got), len(want))
		}
		t.Logf("%-10s %6d chars %5d spans %v", s.Language, len(s.Text), len(got), took)
	}
}

func excerpt(text string, s Span) string {
	r := []rune(text)
	from, to := max(0, s.From-10), min(len(r), s.To+10)
	return string(r[from:to])
}

// TestNetworkMatchesThePage paints made-up configurations with the network
// lexer and detects languages, comparing with the page's own code
// (testdata/network.json, written by scripts/prism-spans.cjs).
func TestNetworkMatchesThePage(t *testing.T) {
	raw, err := os.ReadFile("testdata/network.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Samples []struct {
			Language, Text, Detect string
			Spans                  [][3]any
		}
		Detect [][3]string
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	for _, s := range d.Samples {
		got, reason := NetworkPaint(s.Text, s.Language)
		if reason != "" {
			t.Errorf("%s: %s", s.Language, reason)
		}
		want := make([]Span, len(s.Spans))
		for i, w := range s.Spans {
			want[i] = Span{int(w[0].(float64)), int(w[1].(float64)), w[2].(string)}
		}
		for i := 0; i < min(len(got), len(want)); i++ {
			if got[i] != want[i] {
				t.Errorf("%s: span %d is %v, the page has %v (%q)", s.Language, i, got[i], want[i], excerpt(s.Text, want[i]))
				break
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d spans, the page has %d", s.Language, len(got), len(want))
		}
		if id := NetworkDetect(s.Text); id != s.Detect {
			t.Errorf("detect %q: %q, the page says %q", s.Text[:min(40, len(s.Text))], id, s.Detect)
		}
	}
	for _, c := range d.Detect {
		if id := Detect(c[0], c[1]); id != c[2] {
			t.Errorf("Detect(%q, %q) = %q, the page says %q", c[0], c[1][:min(30, len(c[1]))], id, c[2])
		}
	}
}
