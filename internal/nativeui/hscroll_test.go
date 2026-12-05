package nativeui

import "testing"

func TestHScrollShrinksAndScrollsSideways(t *testing.T) {
	tabs := HBox(5)
	for i := 0; i < 10; i++ {
		tabs.Children = append(tabs.Children, &Fixed{Node: Node{FixedW: 100, FixedH: 30}})
	}
	hs := NewHScroll(tabs)
	after := &Fixed{Node: Node{FixedW: 120, FixedH: 30}}
	row := &Box{Node: Node{Children: []Widget{hs, after}}, Axis: AxisRow, Gap: 6, Align: AlignCenter}
	u, _ := newTestUI(row)
	u.Layout()
	row.Layout(&u.Ctx, Rect{0, 0, 600, 30})
	if row.Bounds.H != 30 {
		t.Fatalf("the row wrapped: height %v", row.Bounds.H)
	}
	if hs.Bounds.W > 600-120-6+0.5 || after.Bounds.W != 120 || after.Bounds.Right() > 600.5 {
		t.Fatalf("scroller %v, after %v", hs.Bounds, after.Bounds)
	}
	first := tabs.Children[0].Base().Bounds.X
	u.Dispatch(&Event{Kind: MouseMove, Pos: Point{hs.Bounds.X + 10, hs.Bounds.Y + 10}})
	u.Dispatch(&Event{Kind: MouseWheel, Pos: Point{hs.Bounds.X + 10, hs.Bounds.Y + 10}, Wheel: -1})
	if hs.Offset != 40 || tabs.Children[0].Base().Bounds.X != first-40 {
		t.Fatalf("offset %v, first tab at %v (was %v)", hs.Offset, tabs.Children[0].Base().Bounds.X, first)
	}
	hs.ScrollToShow(&u.Ctx, tabs.Children[9])
	if r := tabs.Children[9].Base().Bounds.Right(); r > hs.Bounds.Right()+0.5 {
		t.Fatalf("last tab ends at %v past %v", r, hs.Bounds.Right())
	}
}
