package app

import (
	"os"
	"strings"
	"testing"

	"networktoolkit/internal/nativeui"
)

// The sidebar must list the same groups and entries as the web page.
func TestNavigationMatchesThePage(t *testing.T) {
	b, err := os.ReadFile("../../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, g := range Navigation {
		if !strings.Contains(src, "['"+g.Label+"',[") {
			t.Errorf("group %s is not in renderNavigation", g.Label)
		}
		for _, it := range g.Items {
			if !strings.Contains(src, "'"+it.Name+"','"+it.Icon+"']") {
				t.Errorf("%s (%s) is not in renderNavigation", it.Name, it.Icon)
			}
		}
	}
}

func TestShellSwitchesPages(t *testing.T) {
	Register("test-page", Page{Title: "Test page", Build: func(*Shell) nativeui.Widget { return nativeui.Text("hello", 12, 400, nativeui.ToneText) }})
	s := NewShell(nil, "0.0.0")
	if s.Active != "overview" {
		t.Fatalf("starts on %s", s.Active)
	}
	s.Show("test-page")
	if s.title.Text != "Test page" || len(s.slot.Children) != 1 {
		t.Fatal("page not shown")
	}
	s.Show("terminal")
	if s.title.Text != "Terminal" {
		t.Fatalf("placeholder title %q", s.title.Text)
	}
}
