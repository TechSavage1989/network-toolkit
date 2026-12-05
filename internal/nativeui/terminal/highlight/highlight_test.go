package highlight

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

type vectors struct {
	Lines   []string `json:"lines"`
	Configs []struct {
		Name     string          `json:"name"`
		Language string          `json:"language"`
		Rules    map[string]bool `json:"rules"`
		Ruleset  string          `json:"ruleset"`
		Custom   json.RawMessage `json:"custom"`
		Options  struct {
			Prompt     string `json:"prompt"`
			PromptRule *bool  `json:"promptRule"`
		} `json:"options"`
		Results [][][3]any `json:"results"`
	} `json:"configs"`
	Convert [][3]any `json:"convert"`
}

// TestMatchesThePage compares every line and configuration with the page's
// own analyze() (scripts/terminal-highlight-vectors.cjs).
func TestMatchesThePage(t *testing.T) {
	data, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Convert {
		got, caseless := Convert(c[0].(string))
		if got != c[1].(string) || caseless != c[2].(bool) {
			t.Errorf("Convert(%q) = %q %v, want %q %v", c[0], got, caseless, c[1], c[2])
		}
	}
	failures := 0
	for _, c := range v.Configs {
		var matcher *Matcher
		if c.Ruleset != "" {
			matcher = Compile(*FindBuiltIn(c.Ruleset))
		} else if len(c.Custom) > 0 && string(c.Custom) != "null" {
			matcher = Compile(NormalizeJSON(c.Custom))
		}
		if matcher != nil && len(matcher.Errors) > 0 {
			t.Errorf("%s: %v", c.Name, matcher.Errors)
		}
		o := Options{Prompt: c.Options.Prompt, NoPromptRule: c.Options.PromptRule != nil && !*c.Options.PromptRule}
		for i, line := range v.Lines {
			want := fmt.Sprint(c.Results[i])
			got := Analyze(line, c.Language, Enabled(c.Rules), matcher, o)
			list := make([][3]any, len(got))
			for j, h := range got {
				list[j] = [3]any{float64(h.Start), float64(h.End), h.Kind}
			}
			if fmt.Sprint(list) != want {
				failures++
				if failures <= 40 {
					t.Errorf("%s %q:\n got %v\nwant %v", c.Name, line, list, want)
				}
			}
		}
	}
	if failures > 0 {
		t.Errorf("%d differences", failures)
	}
}
