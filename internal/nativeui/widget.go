package nativeui

// Widget is one control. Controls are retained: the tree is built once and
// changed in place; the UI repaints after every event that returns true from
// Event or calls Ctx.Invalidate.
type Widget interface {
	Base() *Node
	// Measure returns the preferred size within avail (avail.W/H may be +Inf).
	Measure(x *Ctx, avail Size) Size
	// Layout places the widget and its children in r.
	Layout(x *Ctx, r Rect)
	// Paint draws the widget (children included) onto c.
	Paint(x *Ctx, c Canvas)
	// Event handles input aimed at this widget; true means handled.
	Event(x *Ctx, e *Event) bool
}

// Node holds what every control shares.
type Node struct {
	Bounds   Rect
	Children []Widget
	Hidden   bool
	Disabled bool
	// Grow is the flex-grow factor inside a Box; Shrink lets it go below its size.
	Grow   float64
	Shrink bool
	// Fixed sizes override Measure on that axis when non-zero.
	FixedW, FixedH float64
	MinW, MaxW     float64
	// Focusable controls take keyboard focus by Tab and click.
	Focusable bool
	// Tooltip is shown after the pointer rests on the control.
	Tooltip string
	// Label is the accessible name (aria-label).
	Label string
	// Cursor is the pointer shape over the control.
	Cursor Cursor
	// ID names the control for tests and for code that looks it up.
	ID string
}

func (n *Node) Base() *Node { return n }

// Visible reports whether the widget takes part in layout and painting.
func Visible(w Widget) bool { return w != nil && !w.Base().Hidden }

// Cursor is a pointer shape.
type Cursor int

const (
	CursorArrow Cursor = iota
	CursorHand
	CursorText
	CursorResizeEW
	CursorResizeNS
	CursorNotAllowed
	CursorMove
	CursorCross
)

// measureFixed applies a node's fixed and limit sizes to a measured size.
func measureFixed(n *Node, s Size) Size {
	if n.FixedW > 0 {
		s.W = n.FixedW
	}
	if n.FixedH > 0 {
		s.H = n.FixedH
	}
	if n.MinW > 0 && s.W < n.MinW {
		s.W = n.MinW
	}
	if n.MaxW > 0 && s.W > n.MaxW {
		s.W = n.MaxW
	}
	return s
}

// MeasureOf measures w and applies its fixed sizes.
func MeasureOf(x *Ctx, w Widget, avail Size) Size {
	if !Visible(w) {
		return Size{}
	}
	return measureFixed(w.Base(), w.Measure(x, avail))
}

// PaintChildren paints every visible child clipped to its bounds' parent.
func PaintChildren(x *Ctx, c Canvas, n *Node) {
	for _, ch := range n.Children {
		if Visible(ch) && !ch.Base().Bounds.Intersect(n.Bounds).Empty() {
			ch.Paint(x, c)
		}
	}
}

// HitTest returns the deepest visible widget under p, or nil.
func HitTest(w Widget, p Point) Widget {
	if !Visible(w) || !w.Base().Bounds.Contains(p) {
		return nil
	}
	n := w.Base()
	for i := len(n.Children) - 1; i >= 0; i-- {
		if h := HitTest(n.Children[i], p); h != nil {
			return h
		}
	}
	return w
}

// Walk visits w and its visible descendants depth first; returning false stops.
func Walk(w Widget, fn func(Widget) bool) bool {
	if !Visible(w) {
		return true
	}
	if !fn(w) {
		return false
	}
	for _, ch := range w.Base().Children {
		if !Walk(ch, fn) {
			return false
		}
	}
	return true
}

// Find returns the first widget with the given ID.
func Find(w Widget, id string) Widget {
	var found Widget
	Walk(w, func(c Widget) bool {
		if c.Base().ID == id {
			found = c
			return false
		}
		return true
	})
	return found
}

// Parent returns the parent of target under root, or nil.
func Parent(root, target Widget) Widget {
	var p Widget
	var walk func(w Widget) bool
	walk = func(w Widget) bool {
		for _, ch := range w.Base().Children {
			if ch == target {
				p = w
				return false
			}
			if !walk(ch) {
				return false
			}
		}
		return true
	}
	walk(root)
	return p
}
