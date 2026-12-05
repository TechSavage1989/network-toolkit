package appstate

import "networktoolkit/internal/nativeui"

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
	c := s.String("accentColor", "")
	if p, ok := nativeui.ParseColor(c, false); ok && c != "" && len(p.Hex) == 7 {
		t.Accent = nativeui.Hex(p.Hex)
		t.AccentBg = nativeui.Mix(t.Accent, 0.16, t.Panel)
	}
	return t
}
