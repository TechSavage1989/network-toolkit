//go:build windows

package win32

import (
	"math"
	"syscall"
	"unsafe"

	"networktoolkit/internal/nativeui"
)

type fontKey struct {
	f     nativeui.Font
	scale float64
}

type gdiFont struct {
	h      uintptr
	height int32
}

// canvas draws into a 32-bit top-down DIB: GDI+ for shapes, GDI for text.
// Coordinates arrive in DIPs and are multiplied by scale.
type canvas struct {
	scale float64
	dc    uintptr // memory DC holding the DIB (or a measuring DC)
	g     uintptr // GDI+ graphics on dc while painting, 0 otherwise
	bits  unsafe.Pointer
	w, h  int32
	clips []rect
	fonts map[fontKey]*gdiFont
	alpha []float64 // PushOpacity stack; the top is the product
}

// PushOpacity and PopOpacity implement nativeui.Layered.
func (c *canvas) PushOpacity(a float64) {
	top := 1.0
	if n := len(c.alpha); n > 0 {
		top = c.alpha[n-1]
	}
	c.alpha = append(c.alpha, top*math.Max(0, math.Min(1, a)))
}

func (c *canvas) PopOpacity() {
	if n := len(c.alpha); n > 0 {
		c.alpha = c.alpha[:n-1]
	}
}

// fade applies the opacity stack to a colour.
func (c *canvas) fade(col nativeui.Color) nativeui.Color {
	if n := len(c.alpha); n > 0 && c.alpha[n-1] < 1 {
		col.A = uint8(math.Round(float64(col.A) * c.alpha[n-1]))
	}
	return col
}

func newCanvas(scale float64) *canvas {
	return &canvas{scale: scale, fonts: map[fontKey]*gdiFont{}}
}

func (c *canvas) setScale(s float64) {
	if s == c.scale {
		return
	}
	c.scale = s
	c.dropFonts()
}

func (c *canvas) dropFonts() {
	for k, f := range c.fonts {
		call(pDeleteObject, f.h)
		delete(c.fonts, k)
	}
}

func argbRaw(col nativeui.Color) uintptr {
	return uintptr(uint32(col.A)<<24 | uint32(col.R)<<16 | uint32(col.G)<<8 | uint32(col.B))
}

func (c *canvas) d(v float64) float64 { return v * c.scale }

// begin starts GDI+ drawing on the canvas's DC.
func (c *canvas) begin() {
	call(pGdipCreateFromHDC, c.dc, ptr(&c.g))
	call(pGdipSetSmoothingMode, c.g, smoothingAntiAlias)
	call(pGdipSetPixelOffsetMode, c.g, pixelOffsetHalf)
	c.clips = c.clips[:0]
	c.alpha = c.alpha[:0]
}

func (c *canvas) end() {
	if c.g != 0 {
		call(pGdipDeleteGraphics, c.g)
		c.g = 0
	}
}

func (c *canvas) brush(col nativeui.Color, fn func(b uintptr)) {
	var b uintptr
	if call(pGdipCreateSolidFill, argbRaw(c.fade(col)), ptr(&b)) != 0 || b == 0 {
		return
	}
	fn(b)
	call(pGdipDeleteBrush, b)
}

func (c *canvas) FillRect(r nativeui.Rect, col nativeui.Color) {
	if c.g == 0 || col.A == 0 || r.Empty() {
		return
	}
	// Snap to device pixels so edges stay crisp, as the browser does for boxes.
	x0, y0 := math.Round(c.d(r.X)), math.Round(c.d(r.Y))
	x1, y1 := math.Round(c.d(r.Right())), math.Round(c.d(r.Bottom()))
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	c.brush(col, func(b uintptr) {
		call(pGdipFillRectangle, c.g, b, f32(x0), f32(y0), f32(x1-x0), f32(y1-y0))
	})
}

// roundPath builds a rounded rectangle path in device pixels.
func (c *canvas) roundPath(x, y, w, h, rad float64) uintptr {
	var p uintptr
	if call(pGdipCreatePath, 1, ptr(&p)) != 0 {
		return 0
	}
	rad = math.Min(rad, math.Min(w, h)/2)
	if rad <= 0.5 {
		pts := []pointF{{float32(x), float32(y)}, {float32(x + w), float32(y)}, {float32(x + w), float32(y + h)}, {float32(x), float32(y + h)}}
		call(pGdipAddPathLine2, p, uintptr(unsafe.Pointer(&pts[0])), 4)
	} else {
		d := rad * 2
		call(pGdipAddPathArc, p, f32(x), f32(y), f32(d), f32(d), f32(180), f32(90))
		call(pGdipAddPathArc, p, f32(x+w-d), f32(y), f32(d), f32(d), f32(270), f32(90))
		call(pGdipAddPathArc, p, f32(x+w-d), f32(y+h-d), f32(d), f32(d), f32(0), f32(90))
		call(pGdipAddPathArc, p, f32(x), f32(y+h-d), f32(d), f32(d), f32(90), f32(90))
	}
	call(pGdipClosePathFigure, p)
	return p
}

func (c *canvas) FillRoundRect(r nativeui.Rect, rad float64, col nativeui.Color) {
	if c.g == 0 || col.A == 0 || r.Empty() {
		return
	}
	if rad <= 0 {
		c.FillRect(r, col)
		return
	}
	x, y := math.Round(c.d(r.X)), math.Round(c.d(r.Y))
	p := c.roundPath(x, y, math.Round(c.d(r.Right()))-x, math.Round(c.d(r.Bottom()))-y, c.d(rad))
	if p == 0 {
		return
	}
	c.brush(col, func(b uintptr) { call(pGdipFillPath, c.g, b, p) })
	call(pGdipDeletePath, p)
}

func (c *canvas) pen(col nativeui.Color, w float64, round bool, fn func(p uintptr)) {
	var p uintptr
	if call(pGdipCreatePen1, argbRaw(c.fade(col)), f32(w), unitPixel, ptr(&p)) != 0 || p == 0 {
		return
	}
	if round {
		call(pGdipSetPenLineCap197819, p, lineCapRound, lineCapRound, 0)
		call(pGdipSetPenLineJoin, p, lineJoinRound)
	}
	fn(p)
	call(pGdipDeletePen, p)
}

func (c *canvas) StrokeRoundRect(r nativeui.Rect, rad, w float64, col nativeui.Color) {
	if c.g == 0 || col.A == 0 || r.Empty() || w <= 0 {
		return
	}
	dw := math.Max(1, math.Round(c.d(w)))
	x, y := math.Round(c.d(r.X)), math.Round(c.d(r.Y))
	rw, rh := math.Round(c.d(r.Right()))-x, math.Round(c.d(r.Bottom()))-y
	if rad <= 0 {
		// Four filled edges: exact pixels, no antialiased seams.
		c.brush(col, func(b uintptr) {
			call(pGdipFillRectangle, c.g, b, f32(x), f32(y), f32(rw), f32(dw))
			call(pGdipFillRectangle, c.g, b, f32(x), f32(y+rh-dw), f32(rw), f32(dw))
			call(pGdipFillRectangle, c.g, b, f32(x), f32(y+dw), f32(dw), f32(rh-2*dw))
			call(pGdipFillRectangle, c.g, b, f32(x+rw-dw), f32(y+dw), f32(dw), f32(rh-2*dw))
		})
		return
	}
	p := c.roundPath(x+dw/2, y+dw/2, rw-dw, rh-dw, math.Max(0, c.d(rad)-dw/2))
	if p == 0 {
		return
	}
	c.pen(col, dw, false, func(pen uintptr) { call(pGdipDrawPath, c.g, pen, p) })
	call(pGdipDeletePath, p)
}

func (c *canvas) Line(a, b nativeui.Point, w float64, col nativeui.Color) {
	if a.X == b.X || a.Y == b.Y {
		// Axis-aligned lines are rectangles, so they stay sharp.
		r := nativeui.Rect{X: math.Min(a.X, b.X), Y: math.Min(a.Y, b.Y), W: math.Abs(b.X - a.X), H: math.Abs(b.Y - a.Y)}
		if r.W == 0 {
			r.X -= w / 2
			r.W = w
		} else {
			r.Y -= w / 2
			r.H = w
		}
		c.FillRect(r, col)
		return
	}
	c.StrokePath([][]nativeui.Point{{a, b}}, w, col)
}

func (c *canvas) path(lines [][]nativeui.Point, close bool) uintptr {
	var p uintptr
	if call(pGdipCreatePath, 1, ptr(&p)) != 0 {
		return 0
	}
	for _, l := range lines {
		if len(l) < 2 {
			continue
		}
		pts := make([]pointF, len(l))
		for i, q := range l {
			pts[i] = pointF{float32(c.d(q.X)), float32(c.d(q.Y))}
		}
		call(pGdipStartPathFigure, p)
		call(pGdipAddPathLine2, p, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
		if close {
			call(pGdipClosePathFigure, p)
		}
	}
	return p
}

func (c *canvas) StrokePath(lines [][]nativeui.Point, w float64, col nativeui.Color) {
	if c.g == 0 || col.A == 0 || w <= 0 {
		return
	}
	p := c.path(lines, false)
	if p == 0 {
		return
	}
	c.pen(col, c.d(w), true, func(pen uintptr) { call(pGdipDrawPath, c.g, pen, p) })
	call(pGdipDeletePath, p)
}

func (c *canvas) FillPath(lines [][]nativeui.Point, col nativeui.Color) {
	if c.g == 0 || col.A == 0 {
		return
	}
	p := c.path(lines, true)
	if p == 0 {
		return
	}
	c.brush(col, func(b uintptr) { call(pGdipFillPath, c.g, b, p) })
	call(pGdipDeletePath, p)
}

func (c *canvas) font(f nativeui.Font) *gdiFont {
	k := fontKey{f, c.scale}
	if g, ok := c.fonts[k]; ok {
		return g
	}
	italic := uintptr(0)
	if f.Italic {
		italic = 1
	}
	weight := f.Weight
	if weight == 0 {
		weight = nativeui.WeightNormal
	}
	width := int32(0)
	if st := f.WidthScale(); st != 1 && c.dc != 0 {
		// CreateFontW's nWidth is the average character width: the normal
		// font's, scaled.
		plain := f
		plain.Stretch = 0
		base := c.font(plain)
		if base.h != 0 {
			old := call(pSelectObject, c.dc, base.h)
			var tm textMetric
			call(pGetTextMetricsW, c.dc, ptr(&tm))
			call(pSelectObject, c.dc, old)
			width = int32(math.Max(1, math.Round(float64(tm.AveCharWidth)*st)))
		}
	}
	h := call(pCreateFontW, uintptr(int32(-math.Round(f.Size*c.scale))), uintptr(width), 0, 0, uintptr(weight), italic, 0, 0,
		1 /* DEFAULT_CHARSET */, 0, 0, clearTypeQuality, 0, uintptr(unsafe.Pointer(u16(f.Family))))
	g := &gdiFont{h: h}
	dc := c.dc
	if dc != 0 && h != 0 {
		old := call(pSelectObject, dc, h)
		var tm textMetric
		call(pGetTextMetricsW, dc, ptr(&tm))
		call(pSelectObject, dc, old)
		g.height = tm.Height
	}
	if g.height == 0 {
		g.height = int32(math.Round(f.Size * c.scale * 1.33))
	}
	c.fonts[k] = g
	return g
}

func (c *canvas) MeasureText(f nativeui.Font, s string) nativeui.Size {
	h := nativeui.LineHeight(f)
	if s == "" || c.dc == 0 {
		return nativeui.Size{W: 0, H: h}
	}
	g := c.font(f)
	u := syscall.StringToUTF16(s)
	u = u[:len(u)-1]
	if len(u) == 0 {
		return nativeui.Size{W: 0, H: h}
	}
	old := call(pSelectObject, c.dc, g.h)
	var sz struct{ CX, CY int32 }
	call(pGetTextExtentPoint32W, c.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), ptr(&sz))
	call(pSelectObject, c.dc, old)
	return nativeui.Size{W: float64(sz.CX) / c.scale, H: h}
}

// pixel reads the back buffer, for blending translucent text over what is there.
func (c *canvas) pixel(x, y int32) nativeui.Color {
	if c.bits == nil || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return nativeui.Color{A: 255}
	}
	v := *(*uint32)(unsafe.Add(c.bits, 4*(int(y)*int(c.w)+int(x))))
	return nativeui.Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}

func (c *canvas) Text(f nativeui.Font, col nativeui.Color, x, y float64, s string) {
	col = c.fade(col)
	if c.g == 0 || col.A == 0 || s == "" {
		return
	}
	u := syscall.StringToUTF16(s)
	u = u[:len(u)-1]
	if len(u) == 0 {
		return
	}
	g := c.font(f)
	var hdc uintptr
	if call(pGdipGetDC, c.g, ptr(&hdc)) != 0 || hdc == 0 {
		return
	}
	defer call(pGdipReleaseDC, c.g, hdc)
	saved := call(pSaveDC, hdc)
	defer call(pRestoreDC, hdc, saved)
	if n := len(c.clips); n > 0 {
		r := c.clips[n-1]
		call(pIntersectClipRect, hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	}
	lineH := c.d(nativeui.LineHeight(f))
	dx := int32(math.Round(c.d(x)))
	dy := int32(math.Round(c.d(y) + (lineH-float64(g.height))/2))
	if col.A < 255 {
		// GDI text is opaque: mix the colour with the pixel behind the text.
		col = col.Over(c.pixel(dx, dy+g.height/2))
	}
	call(pSelectObject, hdc, g.h)
	call(pSetBkMode, hdc, transparentBk)
	call(pSetTextColor, hdc, uintptr(uint32(col.R)|uint32(col.G)<<8|uint32(col.B)<<16))
	call(pExtTextOutW, hdc, uintptr(dx), uintptr(dy), 0, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), 0)
}

func (c *canvas) PushClip(r nativeui.Rect) {
	d := rect{int32(math.Floor(c.d(r.X))), int32(math.Floor(c.d(r.Y))), int32(math.Ceil(c.d(r.Right()))), int32(math.Ceil(c.d(r.Bottom())))}
	if n := len(c.clips); n > 0 {
		t := c.clips[n-1]
		d.Left, d.Top = max(d.Left, t.Left), max(d.Top, t.Top)
		d.Right, d.Bottom = min(d.Right, t.Right), min(d.Bottom, t.Bottom)
	}
	if d.Right < d.Left {
		d.Right = d.Left
	}
	if d.Bottom < d.Top {
		d.Bottom = d.Top
	}
	c.clips = append(c.clips, d)
	c.applyClip()
}

func (c *canvas) PopClip() {
	if n := len(c.clips); n > 0 {
		c.clips = c.clips[:n-1]
	}
	c.applyClip()
}

func (c *canvas) applyClip() {
	if c.g == 0 {
		return
	}
	n := len(c.clips)
	if n == 0 {
		call(pGdipResetClip, c.g)
		return
	}
	r := c.clips[n-1]
	call(pGdipSetClipRect, c.g, f32(float64(r.Left)), f32(float64(r.Top)), f32(float64(r.Right-r.Left)), f32(float64(r.Bottom-r.Top)), combineReplace)
}
