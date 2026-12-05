package appstate

import (
	"encoding/json"
	"testing"

	"networktoolkit/internal/nativeui"
)

func TestThemeTakesTheSavedThemeAndAccent(t *testing.T) {
	s := New(nil, func(fn func()) { fn() })
	s.accept(map[string]json.RawMessage{"theme": json.RawMessage(`"light"`), "accentColor": json.RawMessage(`"#398c6d"`)})
	th := Theme(s)
	if th.Name != "light" || th.Accent != nativeui.Hex("#398c6d") {
		t.Fatalf("theme %s accent %v", th.Name, th.Accent)
	}
	s.accept(map[string]json.RawMessage{"theme": json.RawMessage(`"odd"`), "accentColor": json.RawMessage(`"red;"`)})
	th = Theme(s)
	if th.Name != "dark" || th.Accent != nativeui.ThemeNamed("dark").Accent {
		t.Fatalf("fallback theme %s accent %v", th.Name, th.Accent)
	}
}
func TestDiagnosticColorsCleanSavedValues(t *testing.T) {
	c := DiagnosticColors(nil)
	if c["bad"] != "#e23e50" || c["latency"] != "#438ef5" {
		t.Fatalf("defaults: %v", c)
	}
	for v, ok := range map[string]bool{"#A1b2C3": true, "#abc": false, "red": false, "#12345g": false} {
		if IsHexColor(v) != ok {
			t.Errorf("IsHexColor(%q) != %v", v, ok)
		}
	}
}
