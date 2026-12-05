package nativeui

import "math"

// HScroll is a row that keeps its content on one line and scrolls it
// sideways when it does not fit (flex:0 1 auto; min-width:0;
// overflow-x:auto; scrollbar-width:thin): it measures at the content's
// width but may shrink in a Box, and the wheel or a drag of the thin bar
// along its bottom edge moves it.
type HScroll struct {
	Node
	Content Widget
	Offset  float64
	content Size
	drag    bool
	grab    float64
}

// NewHScroll wraps content.
func NewHScroll(content Widget) *HScroll {
	s := &HScroll{Content: content}
	s.Children = []Widget{content}
	s.Shrink = true
	return s
}

const hscrollBarH = 4

func (s *HScroll) Measure(x *Ctx, avail Size) Size {
	m := MeasureOf(x, s.Content, Size{math.Inf(1), avail.H})
	return m
}

func (s *HScroll) Layout(x *Ctx, r Rect) {
	s.Bounds = r
	s.content = MeasureOf(x, s.Content, Size{math.Inf(1), r.H})
	s.Offset = clamp(s.Offset, 0, s.max())
	s.Content.Layout(x, Rect{r.X - s.Offset, r.Y, math.Max(s.content.W, r.W), r.H})
}

func (s *HScroll) max() float64 { return math.Max(0, s.content.W-s.Bounds.W) }

func (s *HScroll) thumb() Rect {
	r := s.Bounds
	if s.content.W <= r.W+0.5 {
		return Rect{}
	}
	w := math.Max(24, r.W*r.W/s.content.W)
	return Rect{r.X + (r.W-w)*s.Offset/s.max(), r.Bottom() - hscrollBarH, w, hscrollBarH}
}

func (s *HScroll) Paint(x *Ctx, c Canvas) {
	c.PushClip(s.Bounds)
	if Visible(s.Content) {
		s.Content.Paint(x, c)
	}
	if t := s.thumb(); !t.Empty() && (x.Hovered(s) || s.drag) {
		c.FillRoundRect(t, 2, x.Theme.Faint)
	}
	c.PopClip()
}

// ScrollToShow moves so that the child w is fully visible.
func (s *HScroll) ScrollToShow(x *Ctx, w Widget) {
	b := w.Base().Bounds
	left, right := b.X-s.Bounds.X+s.Offset, b.Right()-s.Bounds.X+s.Offset
	if left < s.Offset {
		s.Offset = left
	} else if right > s.Offset+s.Bounds.W {
		s.Offset = right - s.Bounds.W
	}
	s.Layout(x, s.Bounds)
}

func (s *HScroll) Event(x *Ctx, e *Event) bool {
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
		if !t.Empty() && e.Pos.Y >= s.Bounds.Bottom()-hscrollBarH-2 && t.Inset(Insets{Top: -2}).Contains(e.Pos) {
			s.drag, s.grab = true, e.Pos.X-t.X
			x.Capture(s)
			return true
		}
	case MouseMove:
		if s.drag {
			t := s.thumb()
			if track := s.Bounds.W - t.W; track > 0 {
				s.Offset = clamp((e.Pos.X-s.grab-s.Bounds.X)/track*s.max(), 0, s.max())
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
