package syntax

import "testing"

func TestEveryExpressionCompiles(t *testing.T) {
	g, err := data()
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for i, s := range g.sources {
		if _, err := compile(s[0], s[1]); err != nil {
			bad++
			if bad < 15 {
				t.Errorf("%d /%s/%s: %v", i, s[0], s[1], err)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d expressions do not compile", bad, len(g.sources))
	}
}
