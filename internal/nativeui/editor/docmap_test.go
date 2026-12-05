package editor

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func configText(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "interface GigabitEthernet0/%d\n description uplink to 192.0.2.%d\n ip address 192.0.2.%d 255.255.255.0\n no shutdown\n!\n", i+1, i%200+10, i%200+10)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func TestDocumentMapShowsTheDocumentAndMovesTheView(t *testing.T) {
	e, u, l, _, h := newTestEditor(t, ui.Dark)
	store := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	e.UsePreferences(store)
	d := openText(t, e, l, "switch.cfg", configText(100))
	e.setSidebarPanel("documents", true)
	e.setDocumentMap(true)
	if !strings.Contains(string(store.values[prefKey]), `"documentMap":true`) {
		t.Fatalf("not kept: %s", store.values[prefKey])
	}
	u.Layout()
	m := e.docMap
	if m.Bounds.W != 96 || m.resize.Bounds.W != 5 || m.Bounds.Right() != e.work.Bounds.Right() || m.Bounds.Y != e.sidebar.Bounds.Y {
		t.Fatalf("map %+v resize %+v work %+v", m.Bounds, m.resize.Bounds, e.work.Bounds)
	}
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	h.Fire()
	l.pump(t, func() bool {
		for _, c := range e.docMap.chunks {
			if c.busy {
				return false
			}
		}
		return true
	})
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "map-docs")
	lay := m.layout(&u.Ctx)
	if lay == nil || lay.zoom != nil {
		t.Fatal("expected blocks of small text")
	}
	// 500 lines at 2.5 px scroll inside the 578 px map? 500*2.5 = 1250 > 578.
	if lay.g.max <= 0 || lay.g.boxTop != 0 {
		t.Fatalf("geometry %+v", lay.g)
	}
	// A click below the box shows the text there; dragging moves it.
	before := d.ScrollY
	click(u, ui.Point{X: m.Bounds.X + 40, Y: m.Bounds.Y + 300}, ui.ButtonLeft)
	if d.ScrollY <= before {
		t.Fatalf("click did not scroll: %v", d.ScrollY)
	}
	// The wheel over a map that scrolls moves the map alone.
	y := d.ScrollY
	u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: ui.Point{X: m.Bounds.X + 40, Y: m.Bounds.Y + 100}, Wheel: -3})
	lay = m.layout(&u.Ctx)
	if d.ScrollY != y || !lay.g.own || lay.g.offset <= 0 {
		t.Fatalf("wheel: scroll %v own %v offset %v", d.ScrollY, lay.g.own, lay.g.offset)
	}
	// Widening the map past the threshold shows text.
	m.resize.set(600, true)
	u.Layout()
	if m.Bounds.W != 0.5*(e.body.Bounds.W+m.Bounds.W) && m.Bounds.W > 600 {
		t.Fatalf("width %v", m.Bounds.W)
	}
	if !strings.Contains(string(store.values[prefKey]), `"documentMapWidth":`) {
		t.Fatalf("width not kept: %s", store.values[prefKey])
	}
	if lay = m.layout(&u.Ctx); lay.zoom != nil {
		t.Fatal("500 lines do not fit as text")
	}
	short := openText(t, e, l, "short.cfg", configText(6))
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "map-wide")
	if lay = m.layout(&u.Ctx); lay.zoom == nil {
		t.Fatalf("expected text mode at %v", m.Bounds.W)
	}
	e.activate(d)
	_ = short
	// A double-click on the separator resets the width.
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: center(m.resize.Bounds), Button: ui.ButtonLeft, Clicks: 2})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: center(m.resize.Bounds), Button: ui.ButtonLeft})
	u.Layout()
	if m.Bounds.W != 96 || strings.Contains(string(store.values[prefKey]), `"documentMapWidth"`) {
		t.Fatalf("reset: %v %s", m.Bounds.W, store.values[prefKey])
	}
	// With word wrap the map is by line.
	e.wrap.OnChange(true)
	u.Layout()
	if lay = m.layout(&u.Ctx); !lay.wrap || lay.g.total != float64(d.Lines()) {
		t.Fatalf("wrap layout %+v", lay)
	}
	e.setDocumentMap(false)
	u.Layout()
	if !m.Hidden || e.body.Bounds.Right() != e.work.Bounds.Right() {
		t.Fatal("map should be gone")
	}
}

// A document larger than the page is drawn from the engine's samples.
func TestDocumentMapReadsSamplesOfLinesNotInThePage(t *testing.T) {
	e, u, l, f, _ := newTestEditor(t, ui.Dark)
	d := openText(t, e, l, "big.cfg", configText(6000))
	e.setDocumentMap(true)
	u.Layout()
	if d.HasLine(d.Lines() - 1) {
		t.Fatal("the test needs a document larger than the page")
	}
	// Show the end of the map: the chunks there are read.
	m := e.docMap
	lay := m.layout(&u.Ctx)
	m.scrollMap(lay, lay.g.max)
	nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	l.pump(t, func() bool {
		f.mu.Lock()
		n := f.maps
		f.mu.Unlock()
		return n > 0 && !m.asking
	})
	last := d.Lines() - 1
	if s, _, ok := m.line(d, last); !ok || s == "" {
		t.Fatalf("line %d: %q %v (chunks %d)", last, s, ok, len(m.chunks))
	}
}
