package nativeui

import "math"

// Slider is <input type="range"> with accent-color: a 4 px rounded track
// filled with the accent up to a 16 px accent thumb, 21 px high.
type Slider struct {
	Node
	Min, Max, Step, Value float64
	// OnChange runs while the value changes (the input event).
	OnChange func(float64)
	drag     bool
}

// NewSlider makes a slider; step 0 means 1.
func NewSlider(min, max, value float64, onChange func(float64)) *Slider {
	s := &Slider{Min: min, Max: max, Step: 1, Value: value, OnChange: onChange}
	s.Focusable, s.Cursor = true, CursorHand
	return s
}

const sliderThumb = 16

func (s *Slider) Measure(_ *Ctx, avail Size) Size {
	w := 129.0
	if !math.IsInf(avail.W, 1) && avail.W > 0 {
		w = avail.W
	}
	return measureFixed(&s.Node, Size{w, 21})
}

func (s *Slider) Layout(_ *Ctx, r Rect) { s.Bounds = r }

func (s *Slider) frac() float64 {
	if s.Max <= s.Min {
		return 0
	}
	return clamp((s.Value-s.Min)/(s.Max-s.Min), 0, 1)
}

func (s *Slider) track() (x0, x1, cy float64) {
	r := s.Bounds
	return r.X + sliderThumb/2, r.Right() - sliderThumb/2, r.Y + r.H/2
}

func (s *Slider) Paint(x *Ctx, c Canvas) {
	t := x.Theme
	x0, x1, cy := s.track()
	tx := x0 + (x1-x0)*s.frac()
	accent := t.Accent
	if s.Disabled {
		accent = accent.WithAlpha(0.45)
	}
	c.FillRoundRect(Rect{x0 - 2, cy - 2, x1 - x0 + 4, 4}, 2, Mix(t.Text, 0.22, t.Input))
	c.FillRoundRect(Rect{x0 - 2, cy - 2, tx - x0 + 2, 4}, 2, accent)
	thumb := Rect{tx - sliderThumb/2, cy - sliderThumb/2, sliderThumb, sliderThumb}
	if x.Hovered(s) || s.drag {
		accent = accent.Brightness(1.08)
	}
	c.FillRoundRect(thumb, sliderThumb/2, accent)
	if x.FocusVisible(s) {
		c.StrokeRoundRect(thumb.Inset(Uniform(-3)), sliderThumb/2+3, 2, t.Text)
	}
}

func (s *Slider) set(v float64) {
	step := s.Step
	if step <= 0 {
		step = 1
	}
	v = s.Min + math.Round((v-s.Min)/step)*step
	v = clamp(v, s.Min, s.Max)
	if v == s.Value {
		return
	}
	s.Value = v
	if s.OnChange != nil {
		s.OnChange(v)
	}
}

func (s *Slider) at(px float64) {
	x0, x1, _ := s.track()
	if x1 <= x0 {
		return
	}
	s.set(s.Min + clamp((px-x0)/(x1-x0), 0, 1)*(s.Max-s.Min))
}

func (s *Slider) Event(x *Ctx, e *Event) bool {
	if s.Disabled {
		return false
	}
	step := s.Step
	if step <= 0 {
		step = 1
	}
	switch e.Kind {
	case MouseDown:
		if e.Button != ButtonLeft {
			return false
		}
		s.drag = true
		x.Capture(s)
		s.at(e.Pos.X)
		return true
	case MouseMove:
		if s.drag {
			s.at(e.Pos.X)
			return true
		}
	case MouseUp:
		if s.drag {
			s.drag = false
			return true
		}
	case KeyDown:
		big := math.Max(step, (s.Max-s.Min)/10)
		switch e.Key {
		case KeyArrowRight, KeyArrowUp:
			s.set(s.Value + step)
		case KeyArrowLeft, KeyArrowDown:
			s.set(s.Value - step)
		case KeyPageUp:
			s.set(s.Value + big)
		case KeyPageDown:
			s.set(s.Value - big)
		case KeyHome:
			s.set(s.Min)
		case KeyEnd:
			s.set(s.Max)
		default:
			return false
		}
		return true
	}
	return false
}
