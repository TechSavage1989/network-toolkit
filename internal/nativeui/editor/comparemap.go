package editor

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// cmpMap is .nt-compare-map-panel: 72 px at the grid's right, the labels
// Left and Right over two 31 px tracks (each with a 1 px border at its
// right) and a 10 px scroll bar gutter (scrollbar-gutter:stable). Each
// track marks its own document's changed lines in its own line positions
// and boxes what its pane shows (paintMap).
type cmpMap struct {
	ui.Node
	c    *comparison
	top  float64 // the map's scroll offset (mapTop)
	data *cmpMapData
	busy bool
	drag *cmpMapDrag
}

type cmpMapData struct {
	key         string
	start, end  int64
	left, right []int
}

type cmpMapDrag struct {
	side   int
	y0     float64
	line   int64
	moved  bool
	thumb  bool
	grabDY float64
}

const (
	cmpMapWidth  = 72.0
	cmpMapLabels = 20.0
	cmpMapBar    = 10.0
)

func newCmpMap(c *comparison) *cmpMap {
	m := &cmpMap{c: c}
	m.Focusable, m.Cursor, m.Label = true, ui.CursorCross, "Comparison change map"
	return m
}

func (m *cmpMap) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: cmpMapWidth} }
func (m *cmpMap) Layout(_ *ui.Ctx, r ui.Rect)      { m.Bounds = r }

// area is the map below its labels.
func (m *cmpMap) area() ui.Rect {
	r := m.Bounds
	return ui.Rect{X: r.X, Y: r.Y + cmpMapLabels, W: r.W, H: math.Max(0, r.H-cmpMapLabels)}
}

func (m *cmpMap) track(side int) ui.Rect {
	a := m.area()
	w := (a.W - cmpMapBar) / 2
	return ui.Rect{X: a.X + float64(side)*w, Y: a.Y, W: w, H: a.H}
}

func (m *cmpMap) lineCount() int64 { return max(m.c.total(0), m.c.total(1)) }

// pitch is mapPitch: pixels per line for the Map zoom.
func (m *cmpMap) pitch() float64 {
	h := math.Max(1, m.area().H)
	switch s := m.c.prefs.scale; {
	case s == -3:
		return h / float64(m.lineCount())
	case s == -2:
		return 1.0 / 3
	default:
		return math.Max(2, math.Ceil(h/3500)) * (1 + math.Max(0, s))
	}
}

// extent is how far the map scrolls.
func (m *cmpMap) extent() float64 {
	h := m.area().H
	if m.c.prefs.scale == -3 {
		return 0
	}
	return math.Max(0, math.Ceil(m.pitch()*float64(m.lineCount()))-h)
}

func (m *cmpMap) setTop(t float64) {
	m.top = math.Max(0, math.Min(m.extent(), t))
}

// reveal scrolls the map so side's view is in it (revealMap).
func (m *cmpMap) reveal(side int) {
	top, _ := m.c.view(side).topLine()
	y := float64(top) * m.pitch()
	if y < m.top || y >= m.top+m.area().H {
		m.setTop(y - m.area().H/2)
	}
}

// follow keeps the map on a pane that a gesture moved, unless a drag on the
// map holds it.
func (m *cmpMap) follow(side int) {
	if m.drag == nil {
		m.reveal(side)
	}
}

func (m *cmpMap) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := m.Bounds
	c.FillRect(r, t.Panel2)
	f := t.SansFont(10, ui.WeightNormal)
	for side, name := range []string{"Left", "Right"} {
		tr := m.track(side)
		w := x.Measure(f, name).W
		c.Text(f, t.Muted, tr.X+(tr.W-w)/2, r.Y+(cmpMapLabels-ui.LineHeight(f))/2, name)
	}
	a := m.area()
	m.setTop(m.top)
	cmp := m.c
	j := cmp.job
	pitch := m.pitch()
	fit := cmp.prefs.scale == -3
	step := int64(1)
	if cmp.prefs.scale == -2 {
		step = 3
	}
	first := int64(math.Floor(m.top/(pitch*float64(step)))) * step
	end := int64(math.Ceil((m.top+a.H)/(pitch*float64(step)))) * step
	key := ""
	if j != nil && j.status != nil && j.status.Count > 0 {
		key = j.id + ":" + count(j.status.Count) + ":" + map[bool]string{true: "1", false: "0"}[j.status.Done]
	}
	data := m.data
	if data != nil && data.key != key {
		data = nil
	}
	c.PushClip(a)
	k := defaultDiffColors.themed(t)
	for side := 0; side < 2; side++ {
		tr := m.track(side)
		c.FillRect(ui.Rect{X: tr.Right() - 1, Y: tr.Y, W: 1, H: tr.H}, t.Border)
		inner := ui.Rect{X: tr.X, Y: tr.Y, W: tr.W - 1, H: tr.H}
		if fit && j != nil && j.status != nil {
			bins := j.status.overview(side)
			marks := map[int]int{}
			for i, b := range bins {
				if b > 0 {
					y := int(math.Floor(float64(i) / float64(len(bins)) * a.H))
					marks[y] = max(marks[y], b)
				}
			}
			for y, kind := range marks {
				c.FillRect(ui.Rect{X: inner.X, Y: a.Y + float64(y), W: inner.W, H: 1}, k.of(kind))
			}
		} else if data != nil {
			marks := data.left
			if side == 1 {
				marks = data.right
			}
			h := math.Max(1, pitch-1)
			if step > 1 {
				h = 1
			}
			for line := first; line < end; line += step {
				kind := 0
				for row := line; row < line+step; row++ {
					if i := row - data.start; i >= 0 && i < int64(len(marks)) {
						kind = max(kind, marks[i])
					}
				}
				if kind > 0 {
					c.FillRect(ui.Rect{X: inner.X, Y: a.Y + float64(line-first)*pitch + float64(first)*pitch - m.top, W: inner.W, H: h}, k.of(kind))
				}
			}
		}
		// The view's box (data-compare-map-viewport).
		v := cmp.view(side)
		if v.Doc != nil {
			top, _ := v.topLine()
			n := cmp.total(side)
			y := a.Y + float64(top)*pitch - m.top
			h := math.Max(4, float64(min(v.linesInView(), n-top))*pitch)
			box := ui.Rect{X: tr.X + 1, Y: y, W: tr.W - 3, H: h}
			c.FillRect(box, ui.Mix(t.Accent, 0.13, ui.Transparent))
			c.StrokeRoundRect(box, 0, 1, t.Accent)
		}
		if x.FocusVisible(m) && side == cmp.e.side {
			c.StrokeRoundRect(ui.Rect{X: tr.X, Y: tr.Y, W: tr.W, H: tr.H}, 0, 2, t.Accent)
		}
	}
	// The scroll bar (10 px, a muted thumb with a 2 px border of the panel).
	if ext := m.extent(); ext > 0 {
		bar := ui.Rect{X: a.Right() - cmpMapBar, Y: a.Y, W: cmpMapBar, H: a.H}
		th := math.Max(20, a.H*a.H/(a.H+ext))
		ty := bar.Y + (a.H-th)*m.top/ext
		c.FillRoundRect(ui.Rect{X: bar.X + 2, Y: ty + 2, W: bar.W - 4, H: th - 4}, 4, t.Muted)
	}
	c.PopClip()
	// Ask for the marks of the lines in view (zoomed maps).
	if !fit && key != "" && !m.busy && (data == nil || first < data.start || end > data.end) {
		m.fetch(key, max(0, first-256), min(max(0, first-256)+32768, end+256))
	}
}

func (m *cmpMap) fetch(key string, start, stop int64) {
	j := m.c.job
	if j == nil {
		return
	}
	m.busy = true
	var res struct {
		Left  []int `json:"left"`
		Right []int `json:"right"`
	}
	m.c.request(j, CompareRequest{Action: "map", Start: start, End: stop}, &res, func(err error) {
		m.busy = false
		if err == nil {
			m.data = &cmpMapData{key: key, start: start, end: stop, left: res.Left, right: res.Right}
			m.c.e.invalidate()
		}
	})
}

// sideAt is the track under x.
func (m *cmpMap) sideAt(px float64) int {
	if px >= m.track(1).X {
		return 1
	}
	return 0
}

// point moves side to the line under y (pointOnMap): that line in the
// middle of its pane.
func (m *cmpMap) point(side int, y float64) int64 {
	c := m.c
	line := int64(math.Floor((y - m.area().Y + m.top) / m.pitch()))
	line = max(0, min(line, c.total(side)-1))
	half := int64(c.view(side).Bounds.H / c.view(side).lineH() / 2)
	c.gesture = side
	c.goLine(side, max(0, line-half), 0)
	c.expect[side] = -1 // a gesture: the other pane follows
	return line
}

func (m *cmpMap) Event(x *ui.Ctx, e *ui.Event) bool {
	c := m.c
	a := m.area()
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft || e.Pos.Y < a.Y {
			return e.Button == ui.ButtonLeft
		}
		if ext := m.extent(); ext > 0 && e.Pos.X >= a.Right()-cmpMapBar {
			m.drag = &cmpMapDrag{thumb: true, y0: e.Pos.Y, grabDY: m.top}
			return true
		}
		side := m.sideAt(e.Pos.X)
		if c.doc(side) == nil {
			return true
		}
		m.drag = &cmpMapDrag{side: side, y0: e.Pos.Y}
		m.drag.line = m.point(side, e.Pos.Y)
		return true
	case ui.MouseMove:
		d := m.drag
		if d == nil || !x.Pressed(m) {
			return false
		}
		if d.thumb {
			ext := m.extent()
			th := math.Max(20, a.H*a.H/(a.H+ext))
			if a.H > th {
				m.setTop(d.grabDY + (e.Pos.Y-d.y0)*ext/(a.H-th))
			}
			return true
		}
		if math.Abs(e.Pos.Y-d.y0) > 3 {
			d.moved = true
		}
		m.point(d.side, e.Pos.Y)
		return true
	case ui.MouseUp:
		d := m.drag
		m.drag = nil
		if d != nil && !d.thumb && !d.moved && m.extent() > 0 {
			m.setTop((float64(d.line)+.5)*m.pitch() - a.H/2)
		}
		return true
	case ui.MouseWheel:
		if e.Wheel == 0 || e.Ctrl() {
			return false
		}
		if m.extent() == 0 {
			side := m.sideAt(e.Pos.X)
			v := c.view(side)
			if v.Doc == nil {
				return true
			}
			top, f := v.topLine()
			at := math.Max(0, float64(top)+f-e.Wheel*wheelPixels/v.lineH())
			c.gesture = side
			c.goLine(side, int64(at), at-math.Floor(at))
			c.expect[side] = -1
			return true
		}
		m.setTop(m.top - e.Wheel*wheelPixels)
		return true
	case ui.KeyDown:
		side := c.e.side
		v := c.view(side)
		if v.Doc == nil {
			return false
		}
		top, _ := v.topLine()
		n := c.total(side)
		var to int64
		switch e.Key {
		case ui.KeyHome:
			to = 0
		case ui.KeyEnd:
			to = n - 1
		case ui.KeyArrowUp:
			to = top - 1
		case ui.KeyArrowDown:
			to = top + 1
		case ui.KeyPageUp:
			to = top - v.linesInView()
		case ui.KeyPageDown:
			to = top + v.linesInView()
		default:
			return false
		}
		to = max(0, min(to, n-1))
		c.gesture = side
		c.goLine(side, to, 0)
		c.expect[side] = -1
		m.reveal(side)
		return true
	}
	return false
}
