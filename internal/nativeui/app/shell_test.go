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

func TestHeadingActionsSitRightAndWrapWhenNarrow(t *testing.T) {
	var act *nativeui.Fixed
	Register("actions-page", Page{Title: "Actions", Description: "d", Actions: func(*Shell) nativeui.Widget {
		act = &nativeui.Fixed{Node: nativeui.Node{FixedW: 200, FixedH: 36}}
		return act
	}})
	s := NewShell(nil, "0.0.0")
	s.Show("actions-page")
	x := &nativeui.Ctx{Theme: nativeui.Dark}
	s.heading.Layout(x, nativeui.Rect{W: 800, H: 80})
	if act.Bounds.Right() != 800 || act.Bounds.Y != 0 {
		t.Fatalf("actions at %v", act.Bounds)
	}
	s.heading.Layout(x, nativeui.Rect{W: 400, H: 200})
	if act.Bounds.X != 0 || act.Bounds.Y <= 0 {
		t.Fatalf("narrow actions at %v", act.Bounds)
	}
	s.SetHeading("", "SFTP", "")
	if s.title.Text != "SFTP" || !s.eyebrow.Hidden {
		t.Fatal("SetHeading")
	}
	s.Show("overview")
	if s.heading.actions != nil {
		t.Fatal("actions kept on another page")
	}
}
