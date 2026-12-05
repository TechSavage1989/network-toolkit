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

func TestFullBleedPagesUseWorkspacePadding(t *testing.T) {
	Register("bleed-page", Page{Title: "Bleed", FullBleed: true})
	s := NewShell(nil, "0.0.0")
	s.Show("bleed-page")
	if p := s.content.Style.Padding; p.Top != 8 || p.Left != 10 || p.Right != 10 || p.Bottom != 8 {
		t.Fatalf("padding %+v", p)
	}
	s.Show("overview")
	if p := s.content.Style.Padding; p.Top != 26 || p.Left != 38 {
		t.Fatalf("padding %+v", p)
	}
}

func TestFullBleedFooterAndPaddingOverride(t *testing.T) {
	pad := nativeui.Uniform(5)
	Register("bleed-foot", Page{Title: "F", FullBleed: true, Footer: true, Padding: &pad})
	s := NewShell(nil, "0.0.0")
	s.Show("bleed-foot")
	if s.foot.Hidden || s.content.Style.Padding != pad {
		t.Fatalf("footer hidden %v padding %+v", s.foot.Hidden, s.content.Style.Padding)
	}
}

func TestDiagnosticHeading(t *testing.T) {
	Register("diag-page", Page{Eyebrow: "E", Title: "Capture", Description: "d", Diagnostic: true})
	s := NewShell(nil, "0.0.0")
	s.Show("diag-page")
	if !s.eyebrow.Hidden || s.title.Size != 21 || s.desc.Size != 11 || s.heading.bottom != 12 {
		t.Fatal("diagnostic heading")
	}
	s.Show("overview")
	if s.title.Size != 25 || s.heading.bottom != headingBottom {
		t.Fatal("heading not restored")
	}
}

func TestPostWaitsForTheWindowAndKeepsOrder(t *testing.T) {
	s := NewShell(nil, "0.0.0")
	var got []int
	done := make(chan struct{})
	go func() { s.Post(func() { got = append(got, 1) }); close(done) }()
	<-done
	s.Post(func() { got = append(got, 2) })
	if len(got) != 0 {
		t.Fatal("ran before the window existed")
	}
	s.SetPost(func(fn func()) { fn() })
	s.Post(func() { got = append(got, 3) })
	if len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Fatalf("order %v", got)
	}
}

// Pages grouped under one sidebar entry light it up, and the entry opens
// the page its function chooses (Test a target opens the last test used).
func TestNavGroupsAndOpenTarget(t *testing.T) {
	for _, id := range []string{"group-a", "group-b"} {
		id := id
		Register(id, Page{Title: id, Build: func(*Shell) nativeui.Widget { return nativeui.Text(id, 12, 400, nativeui.ToneText) }})
		SetNavMember(id, "http")
	}
	last := "group-b"
	SetNavOpen("http", func() string { return last })
	defer func() {
		delete(navMembers, "group-a")
		delete(navMembers, "group-b")
		delete(navOpen, "http")
	}()
	s := NewShell(nil, "0.0.0")
	var http *navButton
	var walk func(w nativeui.Widget)
	walk = func(w nativeui.Widget) {
		if b, ok := w.(*navButton); ok && b.item.ID == "http" {
			http = b
		}
		for _, c := range w.Base().Children {
			walk(c)
		}
	}
	walk(s)
	if http == nil {
		t.Fatal("no Test a website entry")
	}
	for _, id := range []string{"group-a", "group-b"} {
		s.Show(id)
		if !http.active() {
			t.Errorf("entry not lit on %s", id)
		}
	}
	s.Show("overview")
	if http.active() {
		t.Error("entry lit on another page")
	}
	http.open()
	if s.Active != "group-b" {
		t.Fatalf("opened %s", s.Active)
	}
	last = ""
	http.open()
	if s.Active != "http" {
		t.Fatalf("empty choice opened %s", s.Active)
	}
}
