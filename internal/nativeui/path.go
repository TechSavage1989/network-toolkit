package nativeui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParsePath flattens an SVG path's d attribute (the subset the app's icons
// use: M L H V C S Q T A Z, absolute and relative) into polylines. Curves are
// cut into segments fine enough for a 24-unit icon drawn up to 64 pixels.
func ParsePath(d string) ([][]Point, error) {
	tok := pathTokens(d)
	var out [][]Point
	var cur []Point
	var p, start, ctrl Point
	var last byte
	i := 0
	num := func() (float64, error) {
		if i >= len(tok) || isCmd(tok[i]) {
			return 0, fmt.Errorf("nativeui: path %q: number expected", d)
		}
		v, err := strconv.ParseFloat(tok[i], 64)
		i++
		return v, err
	}
	flush := func() {
		if len(cur) > 1 {
			out = append(out, cur)
		}
		cur = nil
	}
	lineTo := func(q Point) {
		if len(cur) == 0 {
			cur = append(cur, p)
		}
		cur = append(cur, q)
		p = q
	}
	for i < len(tok) {
		var cmd byte
		if isCmd(tok[i]) {
			cmd = tok[i][0]
			i++
		} else if last != 0 {
			cmd = last
			if cmd == 'M' {
				cmd = 'L'
			} else if cmd == 'm' {
				cmd = 'l'
			}
		} else {
			return nil, fmt.Errorf("nativeui: path %q: command expected", d)
		}
		rel := cmd >= 'a'
		base := Point{}
		if rel {
			base = p
		}
		up := cmd &^ 0x20
		switch up {
		case 'M':
			x, err := num()
			if err != nil {
				return nil, err
			}
			y, err := num()
			if err != nil {
				return nil, err
			}
			flush()
			p = Point{base.X + x, base.Y + y}
			start = p
			cur = []Point{p}
		case 'L':
			x, err := num()
			if err != nil {
				return nil, err
			}
			y, err := num()
			if err != nil {
				return nil, err
			}
			lineTo(Point{base.X + x, base.Y + y})
		case 'H':
			x, err := num()
			if err != nil {
				return nil, err
			}
			lineTo(Point{base.X + x, p.Y})
		case 'V':
			y, err := num()
			if err != nil {
				return nil, err
			}
			lineTo(Point{p.X, base.Y + y})
		case 'Z':
			lineTo(start)
			flush()
			cur = []Point{start}
		case 'C', 'S', 'Q', 'T':
			var c1, c2 Point
			var vals []float64
			n := map[byte]int{'C': 6, 'S': 4, 'Q': 4, 'T': 2}[up]
			for k := 0; k < n; k++ {
				v, err := num()
				if err != nil {
					return nil, err
				}
				vals = append(vals, v)
			}
			lu := last &^ 0x20
			reflect := Point{2*p.X - ctrl.X, 2*p.Y - ctrl.Y}
			var end Point
			switch up {
			case 'C':
				c1 = Point{base.X + vals[0], base.Y + vals[1]}
				c2 = Point{base.X + vals[2], base.Y + vals[3]}
				end = Point{base.X + vals[4], base.Y + vals[5]}
			case 'S':
				c1 = p
				if lu == 'C' || lu == 'S' {
					c1 = reflect
				}
				c2 = Point{base.X + vals[0], base.Y + vals[1]}
				end = Point{base.X + vals[2], base.Y + vals[3]}
			case 'Q', 'T':
				q := Point{base.X + vals[0], base.Y + vals[1]}
				if up == 'T' {
					q = p
					if lu == 'Q' || lu == 'T' {
						q = reflect
					}
					end = Point{base.X + vals[0], base.Y + vals[1]}
				} else {
					end = Point{base.X + vals[2], base.Y + vals[3]}
				}
				c1 = Point{p.X + 2.0/3*(q.X-p.X), p.Y + 2.0/3*(q.Y-p.Y)}
				c2 = Point{end.X + 2.0/3*(q.X-end.X), end.Y + 2.0/3*(q.Y-end.Y)}
				ctrl = q
			}
			p0 := p
			for s := 1; s <= 16; s++ {
				t := float64(s) / 16
				u := 1 - t
				lineTo(Point{
					u*u*u*p0.X + 3*u*u*t*c1.X + 3*u*t*t*c2.X + t*t*t*end.X,
					u*u*u*p0.Y + 3*u*u*t*c1.Y + 3*u*t*t*c2.Y + t*t*t*end.Y,
				})
			}
			if up == 'C' || up == 'S' {
				ctrl = c2
			}
		case 'A':
			var v [7]float64
			for k := range v {
				x, err := num()
				if err != nil {
					return nil, err
				}
				v[k] = x
			}
			end := Point{base.X + v[5], base.Y + v[6]}
			for _, q := range arcPoints(p, end, v[0], v[1], v[2], v[3] != 0, v[4] != 0) {
				lineTo(q)
			}
		default:
			return nil, fmt.Errorf("nativeui: path %q: unsupported command %c", d, cmd)
		}
		last = cmd
	}
	flush()
	return out, nil
}

func isCmd(s string) bool {
	return len(s) == 1 && strings.ContainsRune("MmLlHhVvCcSsQqTtAaZz", rune(s[0]))
}

func pathTokens(d string) []string {
	var out []string
	var b strings.Builder
	push := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	prev := byte(0)
	for k := 0; k < len(d); k++ {
		ch := d[k]
		switch {
		case isCmd(string(ch)) && ch != 'e' && ch != 'E':
			push()
			out = append(out, string(ch))
		case ch == ' ' || ch == ',' || ch == '\t' || ch == '\n':
			push()
		case ch == '-' && prev != 'e' && prev != 'E':
			push()
			b.WriteByte(ch)
		case ch == '.' && strings.Contains(b.String(), "."):
			push()
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
		prev = ch
	}
	push()
	return out
}

// arcPoints converts an SVG elliptical arc (endpoint form) to points after p0.
func arcPoints(p0, p1 Point, rx, ry, phiDeg float64, large, sweep bool) []Point {
	if rx == 0 || ry == 0 || (p0 == p1) {
		return []Point{p1}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := phiDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (p0.X-p1.X)/2, (p0.Y-p1.Y)/2
	x1 := cos*dx + sin*dy
	y1 := -sin*dx + cos*dy
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		s := math.Sqrt(l)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	co := 0.0
	if den != 0 && num > 0 {
		co = math.Sqrt(num / den)
	}
	if large == sweep {
		co = -co
	}
	cx1 := co * rx * y1 / ry
	cy1 := -co * ry * x1 / rx
	cx := cos*cx1 - sin*cy1 + (p0.X+p1.X)/2
	cy := sin*cx1 + cos*cy1 + (p0.Y+p1.Y)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		a := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
		return a
	}
	t1 := ang(1, 0, (x1-cx1)/rx, (y1-cy1)/ry)
	dt := ang((x1-cx1)/rx, (y1-cy1)/ry, (-x1-cx1)/rx, (-y1-cy1)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 16)))
	if n < 2 {
		n = 2
	}
	pts := make([]Point, 0, n)
	for k := 1; k <= n; k++ {
		t := t1 + dt*float64(k)/float64(n)
		x, y := rx*math.Cos(t), ry*math.Sin(t)
		pts = append(pts, Point{cos*x - sin*y + cx, sin*x + cos*y + cy})
	}
	pts[len(pts)-1] = p1
	return pts
}

// IconStroke is the web interface's svg stroke width (1.7 in a 24-unit box).
const IconStroke = 1.7

// DrawIcon strokes a 24x24 icon path into r (scaled to fit), as the page's
// inline <svg viewBox="0 0 24 24"> elements are drawn.
func DrawIcon(c Canvas, d string, r Rect, col Color, stroke float64) {
	lines, err := iconLines(d)
	if err != nil || r.Empty() {
		return
	}
	s := math.Min(r.W, r.H) / 24
	ox, oy := r.X+(r.W-24*s)/2, r.Y+(r.H-24*s)/2
	scaled := make([][]Point, len(lines))
	for i, l := range lines {
		pl := make([]Point, len(l))
		for k, q := range l {
			pl[k] = Point{ox + q.X*s, oy + q.Y*s}
		}
		scaled[i] = pl
	}
	if stroke <= 0 {
		stroke = IconStroke
	}
	c.StrokePath(scaled, stroke*s, col)
}

var iconCache = map[string][][]Point{}

func iconLines(d string) ([][]Point, error) {
	if l, ok := iconCache[d]; ok {
		return l, nil
	}
	l, err := ParsePath(d)
	if err == nil {
		iconCache[d] = l
	}
	return l, err
}
