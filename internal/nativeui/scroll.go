package nativeui

import "math"

// Scroll shows one child taller than itself with a thin scroll bar
// (scrollbar-width:thin; scrollbar-color:var(--border) transparent).
type Scroll struct {
	Node
	Content Widget
	Offset  float64
	// MaxH caps the measured height (max-height with overflow:auto).
	MaxH float64
	// HoverBar draws the bar only while the pointer is over the area or the
	// bar is dragged (the sidebar's overlay scroll bar).
	HoverBar bool
	content  Size
	drag     bool
	grab     float64
}

// NewScroll wraps content.
func NewScroll(content Widget) *Scroll {
	s := &Scroll{Content: content}
	s.Children = []Widget{content}
	s.Grow = 1
	return s
}

const scrollBarW = 8

func (s *Scroll) Measure(x *Ctx, avail Size) Size {
	m := MeasureOf(x, s.Content, Size{avail.W, math.Inf(1)})
	if s.MaxH > 0 && m.H > s.MaxH {
		m.H = s.MaxH
	}
	return m
}

func (s *Scroll) Layout(x *Ctx, r Rect) {
	s.Bounds = r
	s.content = MeasureOf(x, s.Content, Size{r.W, math.Inf(1)})
	if s.content.H > r.H {
		s.content = MeasureOf(x, s.Content, Size{r.W - scrollBarW, math.Inf(1)})
	}
	s.Offset = clamp(s.Offset, 0, math.Max(0, s.content.H-r.H))
	w := r.W
	if s.content.H > r.H {
		w -= scrollBarW
	}
	s.Content.Layout(x, Rect{r.X, r.Y - s.Offset, w, math.Max(s.content.H, r.H)})
}

func (s *Scroll) max() float64 { return math.Max(0, s.content.H-s.Bounds.H) }

func (s *Scroll) thumb() Rect {
	r := s.Bounds
	if s.content.H <= r.H {
		return Rect{}
	}
	h := math.Max(24, r.H*r.H/s.content.H)
	y := r.Y + (r.H-h)*s.Offset/s.max()
	return Rect{r.Right() - scrollBarW + 1, y, scrollBarW - 2, h}
}

func (s *Scroll) Paint(x *Ctx, c Canvas) {
	c.PushClip(s.Bounds)
	if Visible(s.Content) {
		s.Content.Paint(x, c)
	}
	c.PopClip()
	if t := s.thumb(); !t.Empty() && (!s.HoverBar || s.drag || hoveredWithin(x, s)) {
		col := x.Theme.Border
		if s.drag || x.Hovered(s) && t.Contains(Point{}) {
			col = x.Theme.Faint
		}
		c.FillRoundRect(t, 3, col)
	}
}

// ScrollTo moves so that y (content coordinate) is visible.
func (s *Scroll) ScrollTo(x *Ctx, top, bottom float64) {
	if top < s.Offset {
		s.Offset = top
	} else if bottom > s.Offset+s.Bounds.H {
		s.Offset = bottom - s.Bounds.H
	}
	s.Layout(x, s.Bounds)
}

func (s *Scroll) Event(x *Ctx, e *Event) bool {
	switch e.Kind {
	case MouseWheel:
		if s.max() == 0 {
			return false
		}
		s.Offset = clamp(s.Offset-e.Wheel*40, 0, s.max())
		s.Layout(x, s.Bounds)
		return true
	case MouseDown:
		t := s.thumb()
		if !t.Empty() && e.Pos.X >= s.Bounds.Right()-scrollBarW {
			if t.Contains(e.Pos) {
				s.drag, s.grab = true, e.Pos.Y-t.Y
			} else {
				page := s.Bounds.H * 0.9
				if e.Pos.Y < t.Y {
					page = -page
				}
				s.Offset = clamp(s.Offset+page, 0, s.max())
				s.Layout(x, s.Bounds)
			}
			x.Capture(s)
			return true
		}
	case MouseMove:
		if s.drag {
			t := s.thumb()
			track := s.Bounds.H - t.H
			if track > 0 {
				s.Offset = clamp((e.Pos.Y-s.grab-s.Bounds.Y)/track*s.max(), 0, s.max())
				s.Layout(x, s.Bounds)
			}
			return true
		}
	case MouseUp:
		if s.drag {
			s.drag = false
			return true
		}
	}
	return false
}

// hoveredWithin reports the pointer over w or one of its descendants.
func hoveredWithin(x *Ctx, w Widget) bool {
	if x == nil || x.UI == nil {
		return false
	}
	return w.Base().Bounds.Contains(x.UI.pointer())
}
