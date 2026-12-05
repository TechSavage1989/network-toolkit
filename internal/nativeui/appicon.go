package nativeui

import "math"

// PaintAppIcon draws assets/Network_Toolkit_Icon.svg (the sidebar's
// .brand-mark image) into r: a 256-unit square scaled to fit.
func PaintAppIcon(c Canvas, r Rect) {
	s := math.Min(r.W, r.H) / 256
	ox, oy := r.X+(r.W-256*s)/2, r.Y+(r.H-256*s)/2
	tr := func(x, y, w, h float64) Rect { return Rect{ox + x*s, oy + y*s, w * s, h * s} }
	pts := func(d string) [][]Point {
		l, err := ParsePath(d)
		if err != nil {
			return nil
		}
		out := make([][]Point, len(l))
		for i, line := range l {
			p := make([]Point, len(line))
			for k, q := range line {
				p[k] = Point{ox + q.X*s, oy + q.Y*s}
			}
			out[i] = p
		}
		return out
	}
	cyan, navy, white, orange := Hex("#08B9F2"), Hex("#071F43"), Hex("#FFFFFF"), Hex("#FF8B17")
	c.FillRoundRect(tr(0, 0, 256, 256), 43*s, cyan)
	c.FillRoundRect(tr(10, 10, 236, 236), 34*s, navy)
	c.StrokePath(pts("M 97 129 H 43 C 35 129 30 124 30 116 V 54 C 30 46 35 42 43 42 H 138 C 146 42 151 48 151 56 V 107"), 8*s, white)
	c.StrokePath(pts("M 32 67 H 148"), 8*s, white)
	c.StrokePath(pts("M 48 83 L 63 96 L 48 109"), 8*s, white)
	c.StrokePath(pts("M 71 107 H 91"), 8*s, white)
	for _, x := range []float64{42, 57, 72} {
		c.FillRoundRect(tr(x, 51, 10, 10), 2.5*s, cyan)
	}
	c.StrokePath(pts("M 169 73 H 224 M 211 60 L 225 73 L 211 86"), 12*s, orange)
	c.StrokePath(pts("M 224 109 H 170 M 184 96 L 169 109 L 184 122"), 12*s, white)
	c.FillPath(pts("M 124 143 H 132 V 157 H 176 C 184 157 188 164 188 172 V 180 H 180 V 173 C 180 169 178 165 174 165 H 132 V 181 H 124 V 165 H 83 C 79 165 76 168 76 172 V 180 H 68 V 172 C 68 163 74 157 83 157 H 124 Z"), cyan)
	for _, n := range [][4]float64{{103, 111, 51, 35}, {57, 180, 36, 34}, {110, 180, 36, 34}, {164, 180, 36, 34}} {
		c.FillRoundRect(tr(n[0], n[1], n[2], n[3]), 8*s, cyan)
	}
	for _, n := range [][4]float64{{111, 119, 35, 19}, {65, 188, 20, 18}, {118, 188, 20, 18}, {172, 188, 20, 18}} {
		c.FillRoundRect(tr(n[0], n[1], n[2], n[3]), 1.5*s, navy)
	}
}
