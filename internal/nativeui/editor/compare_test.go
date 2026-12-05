package editor

import (
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// fireUntil runs pending timers and posted work until done.
func fireUntil(t *testing.T, l *loop, h *nativeuitest.Host, done func() bool) {
	t.Helper()
	for i := 0; i < 50 && !done(); i++ {
		h.Fire()
		l.pump(t, func() bool { return len(l.ch) == 0 })
		select {
		case f := <-l.ch:
			f()
		default:
		}
	}
	l.pump(t, done)
}

func TestCompareShowsTheEnginesDifferences(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Dark)
	h.Timers = true
	a := openText(t, e, l, "a.cfg", sampleLines(400, false))
	b := openText(t, e, l, "b.cfg", sampleLines(400, true))
	u.Layout()
	e.activate(a)
	click(u, center(e.buttons["compare"].Bounds), ui.ButtonLeft)
	c := e.cmp
	if c == nil || !e.split || c.doc(0) != a || c.doc(1) != b {
		t.Fatal("Compare did not open with the two documents")
	}
	if !e.buttons["compare"].Selected || e.buttons["split"].Selected {
		t.Fatal("button states")
	}
	fireUntil(t, l, h, func() bool {
		return c.job != nil && c.job.status != nil && c.job.status.Done && len(c.ranges[0]) > 0 && len(c.ranges[1]) > 0
	})
	if !strings.Contains(c.summary.Text, "differences. Use Previous and Next to navigate.") {
		t.Fatalf("summary %q", c.summary.Text)
	}
	u.Layout()
	// Line 7 (zero-based) is " description changed 3" in b and
	// " description uplink to 192.0.2.3" in a: Modified on both sides.
	if dc := c.decorate(0, 7); dc == nil || dc.kind != diffChanged {
		t.Fatalf("left line 8: %+v", dc)
	}
	if dc := c.decorate(1, 7); dc == nil || dc.kind != diffChanged || len(dc.chars) == 0 {
		t.Fatalf("right line 8: %+v", dc)
	}
	if dc := c.decorate(0, 6); dc != nil && dc.kind != diffNone {
		t.Fatal("an equal line is marked")
	}
	svg := nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	for _, s := range []string{"Swap sides", "Previous", "Next", "Options", "+ Added", "~ Modified", "Left", "Right"} {
		if !strings.Contains(svg, s) {
			t.Fatalf("missing %q", s)
		}
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "compare")
	// Next goes to the first difference, then the second.
	click(u, center(c.next.Bounds), ui.ButtonLeft)
	l.pump(t, func() bool { return c.selected == 0 })
	click(u, center(c.next.Bounds), ui.ButtonLeft)
	l.pump(t, func() bool { return c.selected == 1 })
	if !strings.HasPrefix(c.summary.Text, "Difference 2 of ") {
		t.Fatalf("summary %q", c.summary.Text)
	}
	// The right pane reads its page from the engine after the selection
	// moves, so its top line arrives a moment later under load.
	l.pump(t, func() bool { top, _ := c.view(1).topLine(); return top == 21 })
	// A scroll of the left pane takes the right one along.
	u.Layout()
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	c.view(0).goLine(200, 0)
	for i := 0; i < 5; i++ {
		nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
		l.pump(t, func() bool { return len(l.ch) == 0 })
	}
	if top, _ := c.view(1).topLine(); top != 200 {
		t.Fatalf("sync scroll: right at %d", top)
	}
	// Swap sides and close.
	click(u, center(c.tools.Children[2].(*ui.Button).Bounds), ui.ButtonLeft)
	if c.doc(0) != b || c.doc(1) != a {
		t.Fatal("Swap sides")
	}
	click(u, center(e.buttons["compare"].Bounds), ui.ButtonLeft)
	if e.cmp != nil || e.split {
		t.Fatal("closing the comparison should go back to one view")
	}
	for i := 0; ; i++ {
		f.cmp.mu.Lock()
		n := f.cmp.calls["cancel"]
		f.cmp.mu.Unlock()
		if n > 0 {
			break
		}
		if i > 500 {
			t.Fatal("the comparison was not cancelled")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestIntralineRanges(t *testing.T) {
	l, r := intralineRanges([]uint16(toU16(" description uplink to 192.0.2.3")), toU16(" description changed 3"))
	if len(l) == 0 || len(r) == 0 {
		t.Fatal("no ranges")
	}
	l, r = intralineRanges(toU16("interface Gi0/1"), toU16("interface Gi0/2"))
	if len(l) != 1 || l[0] != [2]int64{14, 15} || r[0] != [2]int64{14, 15} {
		t.Fatalf("%v %v", l, r)
	}
}

// Show only differences lists the changed rows of both documents.
func TestCompareShowsOnlyDifferences(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Light)
	h.Timers = true
	a := openText(t, e, l, "a.cfg", sampleLines(400, false))
	openText(t, e, l, "b.cfg", sampleLines(400, true))
	u.Layout()
	e.activate(a)
	e.openCompare(nil, nil)
	c := e.cmp
	fireUntil(t, l, h, func() bool { return c.job != nil && c.job.status != nil && c.job.status.Done })
	c.setOnly(true)
	u.Layout()
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	fireUntil(t, l, h, func() bool { return c.preview.list.cache != nil })
	u.Layout()
	if !strings.HasSuffix(c.preview.status.Text, "changed rows") || e.grid.Bounds.H > 0 && containsWidget(e.body, e.grid) {
		t.Fatalf("status %q", c.preview.status.Text)
	}
	first := c.preview.list.cache.rows[0]
	if first[0] == nil || first[1] == nil || first[0].line != 7 || first[0].kind != "changed" || !strings.Contains(first[1].text, "description changed") {
		t.Fatalf("first row %+v %+v", first[0], first[1])
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "compare-only")
	c.setOnly(false)
	if !containsWidget(e.body, e.grid) {
		t.Fatal("the editable comparison did not come back")
	}
}

func containsWidget(b *ui.Box, w ui.Widget) bool {
	for _, c := range b.Children {
		if c == w {
			return true
		}
	}
	return false
}
