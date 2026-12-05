package nativeui

// Canvas is what controls paint on. Coordinates are device-independent
// pixels; the backend applies the DPI scale. Every method must be safe to
// call with empty rectangles and strings.
type Canvas interface {
	// FillRect fills r with c (alpha blended).
	FillRect(r Rect, c Color)
	// FillRoundRect fills r with corner radius rad, antialiased.
	FillRoundRect(r Rect, rad float64, c Color)
	// StrokeRoundRect draws a border of width w just inside r, as CSS borders are.
	StrokeRoundRect(r Rect, rad, w float64, c Color)
	// Line draws a straight line of width w.
	Line(a, b Point, w float64, c Color)
	// StrokePath strokes polylines with round caps and joins, antialiased.
	StrokePath(lines [][]Point, w float64, c Color)
	// FillPath fills closed polylines (non-zero rule), antialiased.
	FillPath(lines [][]Point, c Color)
	// Text draws s with its top-left at x, y (top of the line box) with ClearType.
	Text(f Font, c Color, x, y float64, s string)
	// MeasureText returns the advance width of s and the font's line height.
	MeasureText(f Font, s string) Size
	// PushClip limits drawing to r intersected with the current clip.
	PushClip(r Rect)
	PopClip()
}

// TextFits cuts s with an ellipsis so it fits in w, as text-overflow:ellipsis does.
func TextFits(c Canvas, f Font, s string, w float64) string {
	if w <= 0 || s == "" {
		return ""
	}
	if c.MeasureText(f, s).W <= w {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.MeasureText(f, string(r[:mid])+"…").W <= w {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return ""
	}
	return string(r[:lo]) + "…"
}

// TextCentered draws s vertically centred in r at x.
func TextCentered(c Canvas, f Font, col Color, x float64, r Rect, s string) {
	h := c.MeasureText(f, s).H
	c.Text(f, col, x, r.Y+(r.H-h)/2, s)
}

// Layered is an optional Canvas feature: drawing between PushOpacity and
// PopOpacity is faded by a (0..1, nested pushes multiply), as CSS opacity on
// a panel (the Find window's Transparency). Each shape is faded on its own,
// so overlapping shapes inside show through one another slightly.
type Layered interface {
	PushOpacity(a float64)
	PopOpacity()
}

// WithOpacity paints fn faded by a where the canvas supports it, else as is.
func WithOpacity(c Canvas, a float64, fn func()) {
	l, ok := c.(Layered)
	if !ok || a >= 1 {
		fn()
		return
	}
	l.PushOpacity(a)
	defer l.PopOpacity()
	fn()
}
