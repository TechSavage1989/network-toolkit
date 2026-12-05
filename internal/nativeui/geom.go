// Package nativeui is the native interface of Network Toolkit: a small set of
// custom-drawn controls that reproduce the web interface's look (web/index.html
// and web/assets/*.css) without a browser engine. The package itself is
// platform neutral: controls lay themselves out, handle input and paint onto a
// Canvas. internal/nativeui/win32 supplies the Windows window and a GDI/GDI+
// canvas with ClearType text. Sizes are CSS pixels (device-independent);
// the host scales them to the monitor's DPI.
package nativeui

import "math"

// Point is a position in device-independent pixels.
type Point struct{ X, Y float64 }

// Rect is an axis-aligned rectangle: X, Y is the top-left corner.
type Rect struct{ X, Y, W, H float64 }

// Insets are CSS-style padding or margin widths.
type Insets struct{ Top, Right, Bottom, Left float64 }

// Uniform returns insets of n on every side.
func Uniform(n float64) Insets { return Insets{n, n, n, n} }

// Sym returns CSS "padding: v h".
func Sym(v, h float64) Insets { return Insets{v, h, v, h} }

func (r Rect) Right() float64  { return r.X + r.W }
func (r Rect) Bottom() float64 { return r.Y + r.H }
func (r Rect) Empty() bool     { return r.W <= 0 || r.H <= 0 }

// Contains reports whether p lies inside r (left/top inclusive).
func (r Rect) Contains(p Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.W && p.Y < r.Y+r.H
}

// Inset shrinks r by in, never below zero size.
func (r Rect) Inset(in Insets) Rect {
	out := Rect{r.X + in.Left, r.Y + in.Top, r.W - in.Left - in.Right, r.H - in.Top - in.Bottom}
	if out.W < 0 {
		out.W = 0
	}
	if out.H < 0 {
		out.H = 0
	}
	return out
}

// Intersect returns the overlap of r and o (empty when they do not touch).
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := math.Max(r.X, o.X), math.Max(r.Y, o.Y)
	x1, y1 := math.Min(r.Right(), o.Right()), math.Min(r.Bottom(), o.Bottom())
	if x1 <= x0 || y1 <= y0 {
		return Rect{x0, y0, 0, 0}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Union returns the smallest rectangle holding r and o; an empty side is ignored.
func (r Rect) Union(o Rect) Rect {
	if r.Empty() {
		return o
	}
	if o.Empty() {
		return r
	}
	x0, y0 := math.Min(r.X, o.X), math.Min(r.Y, o.Y)
	x1, y1 := math.Max(r.Right(), o.Right()), math.Max(r.Bottom(), o.Bottom())
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Offset moves r by dx, dy.
func (r Rect) Offset(dx, dy float64) Rect { return Rect{r.X + dx, r.Y + dy, r.W, r.H} }

// Size is a width and height.
type Size struct{ W, H float64 }

func clamp(v, lo, hi float64) float64 {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
