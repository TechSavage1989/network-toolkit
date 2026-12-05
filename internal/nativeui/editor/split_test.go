package editor

import (
	"fmt"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func sampleLines(n int, changed bool) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if changed && i%7 == 3 {
			fmt.Fprintf(&b, "interface Gi0/%d\n description changed %d\n", i, i)
			continue
		}
		fmt.Fprintf(&b, "interface Gi0/%d\n description uplink to 192.0.2.%d\n", i, i%250)
	}
	return b.String()
}

func TestSplitViewShowsTwoDocuments(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	a := openText(t, e, l, "a.cfg", sampleLines(20, false))
	b := openText(t, e, l, "b.cfg", sampleLines(20, true))
	u.Layout()
	click(u, center(e.buttons["split"].Bounds), ui.ButtonLeft)
	if !e.split || e.panes[0].sel != b || e.panes[1].sel != a || e.active != b {
		t.Fatalf("split %v left %v right %v", e.split, e.panes[0].sel, e.panes[1].sel)
	}
	if !e.buttons["split"].Selected {
		t.Fatal("the Split button does not look pressed")
	}
	u.Layout()
	l0, r0 := e.panes[0].col.Bounds, e.panes[1].col.Bounds
	if l0.W < 100 || r0.X != l0.Right()+6 || l0.W != r0.W {
		t.Fatalf("panes %+v %+v", l0, r0)
	}
	if got := e.panes[1].state.Text; !strings.HasSuffix(got, "a.cfg · Saved") || !strings.HasPrefix(got, "Local computer · ") {
		t.Fatalf("state %q", got)
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "split-view")
	// A press in the right text makes it the active pane: the status bar,
	// tools and Find follow it.
	click(u, center(e.panes[1].view.Bounds), ui.ButtonLeft)
	if e.active != a || e.view != e.panes[1].view || e.side != 1 {
		t.Fatal("the right pane did not become active")
	}
	typeText(u, "!")
	l.pump(t, func() bool { return !a.Busy() })
	if got := f.engineText(a.UID); !strings.Contains(got, "!") || strings.Contains(f.engineText(b.UID), "!") {
		t.Fatal("typing went to the wrong document")
	}
	if !strings.HasSuffix(e.panes[1].state.Text, "· Unsaved") {
		t.Fatalf("state %q", e.panes[1].state.Text)
	}
	// A new document joins the left view.
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	if e.sideOf(e.active) != 0 || len(e.docsOf(0)) != 2 || len(e.docsOf(1)) != 1 {
		t.Fatalf("left %d right %d", len(e.docsOf(0)), len(e.docsOf(1)))
	}
	// Closing the right view's only document leaves it empty.
	e.drop(a)
	if e.panes[1].sel != nil || !e.panes[1].view.Hidden || e.panes[1].state.Text != "Open or create a second document." {
		t.Fatal("the empty right view")
	}
	// Split again goes back to one view with every document.
	click(u, center(e.buttons["split"].Bounds), ui.ButtonLeft)
	u.Layout()
	if e.split || len(e.docsOf(0)) != 2 || e.view != e.panes[0].view || e.view.Hidden {
		t.Fatal("single view")
	}
}

// The tab menu moves a document to the other view.
func TestTabMenuMovesToTheOtherView(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openText(t, e, l, "a.txt", "a\n")
	openText(t, e, l, "b.txt", "b\n")
	e.sidebar.open("documents")
	u.Layout()
	d := e.docs[1]
	click(u, center(e.sidebar.docs.rows.Children[1].(*docRow).Bounds), ui.ButtonRight)
	svg := nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	for _, s := range []string{"Move to right view", "Close tabs to the right", "Copy file name", "Compare to…"} {
		if !strings.Contains(svg, s) {
			t.Fatalf("missing %q", s)
		}
	}
	e.moveToView(d, 1)
	if !e.split || e.sideOf(d) != 1 {
		t.Fatal("not moved to the right view")
	}
}
