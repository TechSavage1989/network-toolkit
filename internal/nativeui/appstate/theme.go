package appstate

import (
	"strings"

	"networktoolkit/internal/nativeui"
)

// ThemeName is the saved theme, "dark" or "light" (dark when unset).
func ThemeName(s *Store) string {
	if s != nil && s.String("theme", "dark") == "light" {
		return "light"
	}
	return "dark"
}

// Theme is the saved theme with the saved accent over it, as the page's
// applyAccentColor: an accent that is not a #rrggbb colour keeps the theme's.
func Theme(s *Store) nativeui.Theme {
	t := nativeui.ThemeNamed(ThemeName(s))
	if s == nil {
		return t
	}
	ApplyDiagnosticColors(&t, DiagnosticColors(s))
	c := s.String("accentColor", "")
	if p, ok := nativeui.ParseColor(c, false); ok && c != "" && len(p.Hex) == 7 {
		t.Accent = nativeui.Hex(p.Hex)
		t.AccentBg = nativeui.Mix(t.Accent, 0.16, t.Panel)
	}
	return t
}

// DiagnosticColorKeys are diagnosticColorDefaults' keys, in order.
var DiagnosticColorKeys = []string{"bad", "warn", "good", "info", "latency"}

// DiagnosticColorDefaults is diagnosticColorDefaults.
var DiagnosticColorDefaults = map[string]string{"bad": "#e23e50", "warn": "#e9b53e", "good": "#249a6a", "info": "#267fea", "latency": "#438ef5"}

// DiagnosticColors is cleanDiagnosticColors(state.diagnosticColors): every
// key, a saved #rrggbb (lower case) or its default.
func DiagnosticColors(s *Store) map[string]string {
	out := map[string]string{}
	var saved map[string]any
	if s != nil {
		s.Get("diagnosticColors", &saved)
	}
	for _, k := range DiagnosticColorKeys {
		out[k] = DiagnosticColorDefaults[k]
		if v, ok := saved[k].(string); ok && IsHexColor(v) {
			out[k] = strings.ToLower(v)
		}
	}
	return out
}

// IsHexColor is /^#[0-9a-f]{6}$/i.
func IsHexColor(v string) bool {
	if len(v) != 7 || v[0] != '#' {
		return false
	}
	for _, c := range v[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// ApplyDiagnosticColors is applyDiagnosticColors: the page content's --bad,
// --warn and --good are the diagnostic palette's, in both themes.
func ApplyDiagnosticColors(t *nativeui.Theme, colors map[string]string) {
	t.Bad, t.Warn, t.Good = nativeui.Hex(colors["bad"]), nativeui.Hex(colors["warn"]), nativeui.Hex(colors["good"])
}
