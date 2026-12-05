package editor

import (
	"context"
	"math"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/syntax"
)

// The Document Map (editor-document-map.js): the document scaled down at
// the right edge of the document area, with a translucent box over the part
// on screen. A click shows the text there, dragging the box scrolls, and the
// wheel over the map scrolls the text, or the map alone when the map
// scrolls. It is editorPreferences.documentMap, its width
// documentMapWidth (absent: 96 px), set by the separator on its inner edge.
//
// A map row is a line of the document. Without word wrap the axis is the
// text area's own pixels, so the box is exactly the visible share; with
// word wrap it is lines. Text mode draws the document's characters once the
// text area's columns scaled to the map's width give a font of 6 px or more
// and every row fits; otherwise rows of 2.5 to 3 px show the characters at
// that height, and blocks below it, a document with more rows than the map
// has pixels scrolling inside the map. Lines not in the page come from the
// engine's samples (buffer action map), read in chunks of 1,024 lines, at
// most 64 held. Colours are the editor's highlighting of the same text.

const (
	mapWidth      = 96.0
	mapWidthMax   = 640.0
	mapWidthShare = 0.5
	mapStep       = 16.0
	mapBigStep    = 64.0
	mapRow        = 3.0
	mapMinBox     = 10.0
	samplePitch   = 2.5
	sampleFontK   = 1.35
	sampleSqueeze = 0.5
	textFont      = 6.0
	textFontMax   = 9.0
	textShare     = 0.6
	textReference = 120
	textFit       = 4.0
	chunkLines    = 1024
	maxChunks     = 64
	sampleColumns = 512
	colourLimit   = 200000
	autoEdge      = 24.0
	autoStart     = 120.0
	autoMax       = 30000.0
	autoReach     = 8.0
)

func clampf(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

// mapGeom is the map's geometry along its axis (geometry in the page).
type mapGeom struct {
	total, used, scale, span, offset, drag float64
	boxTop, boxH                           float64
	max                                    float64 // how far the map scrolls
	own                                    bool
}

func geometry(total, rows, height, start, end, row float64, scroll bool) mapGeom {
	total = math.Max(1, total)
	natural := math.Max(1, math.Max(1, rows)*row)
	span := math.Max(0, math.Min(total, end)-math.Max(0, start))
	if !scroll || natural <= height {
		used := math.Max(1, math.Min(height, natural))
		scale := used / total
		size := math.Min(used, math.Max(mapMinBox, span*scale))
		top := clampf(math.Max(0, start)*scale, 0, math.Max(0, used-size))
		return mapGeom{total: total, used: used, scale: scale, span: span, drag: scale, boxTop: top, boxH: size}
	}
	used := math.Max(1, height)
	scale := natural / total
	size := math.Min(used, math.Max(mapMinBox, span*scale))
	last := math.Max(0, total-span)
	share := 0.0
	if last > 0 {
		share = clampf(math.Max(0, start)/last, 0, 1)
	}
	drag := scale
	if last > 0 && used > size {
		drag = (used - size) / last
	}
	return mapGeom{total: total, used: used, scale: scale, span: span, offset: share * (natural - used), drag: drag, boxTop: share * (used - size), boxH: size}
}

func blockGeometry(total, rows, height, start, end, least float64) mapGeom {
	rows = math.Max(1, rows)
	return geometry(total, rows, height, start, end, math.Max(least, math.Min(mapRow, height/rows)), true)
}

func (g mapGeom) targetAt(y, grab float64) float64 {
	return clampf((y+g.offset-grab)/g.scale, 0, math.Max(0, g.total-g.span))
}

func (g mapGeom) dragTarget(from, moved float64) float64 {
	d := g.drag
	if d == 0 {
		d = g.scale
	}
	return clampf(from+moved/d, 0, math.Max(0, g.total-g.span))
}

func autoSpeed(depth float64) float64 {
	return autoStart + (autoMax-autoStart)*math.Pow(math.Min(1, depth/autoReach), 3)
}

func edgeDepth(top, bottom, height float64) float64 {
	edge := math.Min(autoEdge, height/4)
	v := 0.0
	if top < edge {
		v = (top - edge) / edge
	} else if bottom > height-edge {
		v = (bottom - (height - edge)) / edge
	}
	return clampf(v, -autoReach, autoReach)
}

func boxEdgeDepth(top, size, height, pointer float64) float64 {
	edge := math.Min(autoEdge, height/4)
	if size >= height-2*edge {
		return edgeDepth(pointer, pointer, height)
	}
	return edgeDepth(top, top+size, height)
}

// mapZoom is text mode: the map's font, its scale of the editor's font, its
// character width and the columns that fit.
type mapZoom struct {
	font, scale, cw float64
	columns         int
}

// textZoom is textZoom in the page: the scaled font (quarter pixels) or nil.
func textZoom(width float64, columns int, charWidth, fontSize float64) (font, scale float64, ok bool) {
	if !(width > 0 && columns > 0 && charWidth > 0 && fontSize > 0) {
		return 0, 0, false
	}
	fit := fontSize * width / (float64(min(columns, textReference)) * charWidth)
	if fit < textFont {
		return 0, 0, false
	}
	cap_ := math.Min(textFontMax, math.Max(textFont, fontSize*textShare))
	font = math.Floor(math.Min(fit, cap_)*4) / 4
	return font, font / fontSize, true
}

// mapLayout is the map of the active document for one paint.
type mapLayout struct {
	d          *Document
	g          mapGeom
	zoom       *mapZoom
	unit, base float64 // axis units per line, and where line 0 starts
	start      float64
	wrap       bool
	lines      int64
	columns    int // the text area's columns
}

// docMap is the map (.nt-editor-map).
type docMap struct {
	ui.Node
	e      *Editor
	resize *mapResize

	// The samples of lines not in the page.
	chunks  map[int64]*mapChunk
	forDoc  *Document
	asking  bool
	refresh func()

	// The map's own scrolling (a map that scrolls): offset for doc, the
	// text's start when it was set, and until when a moved text keeps it.
	own      *mapOwn
	drag     *mapDrag
	barDrag  *float64
	autoStop func()
	autoLast time.Time
	hoverBar bool
}

type mapOwn struct {
	d      *Document
	offset float64
	start  float64
	hold   time.Time
	always bool
}

type mapDrag struct {
	y, from, grab, last float64
}

type mapChunk struct {
	seq   uint64
	from  int64
	rows  []string // samples by line from `from`
	lang  string
	spans [][]syntax.Span
	sseq  uint64 // the seq the spans belong to
	busy  bool
}

func newDocMap(e *Editor) *docMap {
	m := &docMap{e: e, chunks: map[int64]*mapChunk{}}
	m.Cursor, m.Label, m.Focusable = ui.CursorHand, "Visible part of the document", true
	m.resize = &mapResize{m: m}
	m.resize.Focusable, m.resize.Cursor = true, ui.CursorResizeEW
	m.resize.Label = "Resize document map"
	m.resize.Tooltip = "Drag to resize the document map. Wide enough, it shows the text. Arrow keys resize; Home / End use the limits; Enter or double-click resets."
	return m
}

// limits are the map's smallest (the default) and largest width.
func (m *docMap) limits() (lo, hi float64) {
	avail := m.e.body.Bounds.W + m.Bounds.W
	if m.Hidden {
		avail = m.e.body.Bounds.W
	}
	return mapWidth, math.Max(mapWidth, math.Min(mapWidthMax, math.Floor(avail*mapWidthShare)))
}

// width is the width the map is shown at.
func (m *docMap) width() float64 {
	lo, hi := m.limits()
	if m.e.mapWidth == 0 {
		return lo
	}
	return clampf(m.e.mapWidth, lo, hi)
}

func (m *docMap) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: m.width()} }
func (m *docMap) Layout(_ *ui.Ctx, r ui.Rect)      { m.Bounds = r }

// layout measures the map of the active document, or nil.
func (m *docMap) layout(x *ui.Ctx) *mapLayout {
	e, v := m.e, m.e.view
	d := e.active
	if d == nil || d.Loading || !d.loaded || v.Hidden || m.Bounds.H <= 0 || m.Bounds.W <= 0 {
		return nil
	}
	height, width := m.Bounds.H, m.Bounds.W
	n := d.Lines()
	lh := v.lineH()
	t := v.textRect(x)
	l := &mapLayout{d: d, lines: n, wrap: v.Wrap}
	var total, rows, start, end float64
	if v.Wrap {
		l.unit, l.base = 1, 0
		vis := v.rows(x)
		total, rows = float64(n), float64(n)
		start = float64(d.wrapLine) + math.Max(0, d.wrapPx-padTop)/(float64(max(1, v.rowCount(x, d.wrapLine)))*lh)
		end = start + 1
		if len(vis) > 0 {
			end = float64(vis[len(vis)-1].line + 1)
		}
	} else {
		l.unit, l.base = lh, padTop
		total = v.contentH()
		rows = total / lh
		start = d.ScrollY
		end = start + t.H
	}
	l.start = start
	cw := v.runeW(x, '0')
	columns := max(16, int(math.Floor(math.Max(1, t.W-padLeft-padRight)/cw)))
	l.columns = columns
	if font, scale, ok := textZoom(width, columns, cw, v.FontSize); ok {
		if rows*lh*scale > height {
			font = math.Floor(v.FontSize*height/(rows*lh)*4) / 4
			scale = font / v.FontSize
			if font < textFit {
				ok = false
			}
		}
		if ok {
			f := x.Theme.MonoFont(font, ui.WeightNormal)
			zcw := x.Host.Measurer().MeasureText(f, "0000000000").W / 10
			l.zoom = &mapZoom{font: font, scale: scale, cw: zcw, columns: max(1, min(320, int(math.Floor(width/math.Max(0.1, zcw)))))}
			l.g = geometry(total, rows, height, start, end, lh*scale, false)
			return l
		}
	}
	l.g = m.ownScroll(d, blockGeometry(total, rows, height, start, end, samplePitch), start)
	return l
}

// ownScroll applies the map's own offset (ownScroll in the page).
func (m *docMap) ownScroll(d *Document, g mapGeom, start float64) mapGeom {
	more := g.scale*g.total - g.used
	if more >= 1 {
		g.max = more
	}
	o := m.own
	if o == nil {
		return g
	}
	if o.d != d || g.max == 0 {
		m.own = nil
		return g
	}
	if math.Abs(start-o.start) > 1e-6 {
		if o.always || time.Now().Before(o.hold) {
			o.start = start
		} else {
			m.own = nil
			return g
		}
	}
	g.own = true
	g.offset = clampf(o.offset, 0, g.max)
	g.drag = g.scale
	g.boxTop = math.Max(0, start)*g.scale - g.offset
	return g
}

// line is the text of line n: the page's, else a sample.
func (m *docMap) line(d *Document, n int64) (string, []syntax.Span, bool) {
	c := m.chunks[n/chunkLines]
	var spans []syntax.Span
	if c != nil && c.spans != nil && c.sseq == d.seq {
		if k := n - c.from; k >= 0 && k < int64(len(c.spans)) {
			spans = c.spans[k]
		}
	}
	if s, ok := d.Line(n); ok {
		return s, spans, true
	}
	if c != nil {
		if k := n - c.from; k >= 0 && k < int64(len(c.rows)) {
			return c.rows[k], spans, true
		}
	}
	return "", nil, false
}

func (m *docMap) Paint(x *ui.Ctx, c ui.Canvas) {
	e := m.e
	r := m.Bounds
	pal := e.colors(x.Theme)
	c.FillRect(r, pal.bg)
	l := m.layout(x)
	if l == nil {
		return
	}
	c.PushClip(r)
	defer c.PopClip()
	g := l.g
	d := l.d
	first := int64(math.Max(0, math.Floor((g.offset/g.scale-l.base)/l.unit)))
	pitch := l.unit * g.scale
	lang := ""
	if e.highlight && !d.Binary {
		lang = e.languageOf(d)
	}
	m.want(x, d, first, int64(math.Ceil(((g.offset+g.used)/g.scale-l.base)/l.unit))+1, lang)
	var f ui.Font
	var cw float64
	columns := 0
	blocks := false
	switch {
	case l.zoom != nil:
		f = x.Theme.MonoFont(l.zoom.font, ui.WeightNormal)
		cw, columns = l.zoom.cw, l.zoom.columns
	case pitch >= samplePitch-1e-6:
		size := math.Round(pitch*sampleFontK*4) / 4
		f = x.Theme.MonoFont(size, ui.WeightNormal)
		cw = c.MeasureText(f, "0000000000").W / 10
		// A row longer than the map is squeezed by at most half, then cut.
		if cw > 0 {
			sq := math.Min(1, math.Max(sampleSqueeze, r.W/(float64(min(320, max(1, l.columns)))*cw)))
			if sq < 1 {
				f.Stretch = sq
				cw *= sq
			}
		}
		columns = max(1, int(math.Ceil(r.W/math.Max(0.1, cw))))
	default:
		blocks = true
		cw = r.W / 120
		columns = 120
	}
	block := math.Max(0.5, pitch)
	if pitch >= 2 {
		block = math.Max(1, math.Min(pitch-0.5, pitch*0.7))
	}
	for n := first; n < l.lines; n++ {
		y := r.Y + (l.base+float64(n)*l.unit)*g.scale - g.offset
		if y > r.Bottom() {
			break
		}
		if y+pitch < r.Y {
			continue
		}
		s, spans, ok := m.line(d, n)
		if !ok || s == "" {
			continue
		}
		units := mapCells(s, v4(e.view.TabSize), columns)
		for _, run := range mapRuns(units, spans) {
			col := pal.kind(run.kind)
			if blocks || f.Size < 1 {
				if strings.TrimSpace(run.text) == "" {
					continue
				}
				alpha := 0.85
				if pitch >= 2 {
					alpha = 1
				}
				if run.kind == "" {
					alpha *= 0.75
				}
				c.FillRect(ui.Rect{X: r.X + float64(run.col)*cw, Y: y, W: math.Max(0.6, float64(len([]rune(run.text)))*cw), H: block}, col.WithAlpha(alpha))
				continue
			}
			c.Text(f, col, r.X+float64(run.col)*cw, y+(pitch-ui.LineHeight(f))/2, run.text)
		}
	}
	// The box over the visible part.
	t := x.Theme
	box := ui.Rect{X: r.X, Y: r.Y + g.boxTop, W: r.W, H: g.boxH}
	a := 0.15
	switch {
	case m.drag != nil:
		a = 0.27
	case x.Hovered(m):
		a = 0.21
	}
	c.FillRect(box, t.Accent.WithAlpha(a))
	c.FillRect(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: 1}, t.Accent.WithAlpha(0.6))
	c.FillRect(ui.Rect{X: box.X, Y: box.Bottom() - 1, W: box.W, H: 1}, t.Accent.WithAlpha(0.6))
	if x.FocusVisible(m) {
		c.StrokeRoundRect(box, 0, 2, t.Accent)
	}
	// The map's own bar, while the map scrolls.
	if g.max > 0 {
		bar := m.barRect()
		c.FillRect(bar, pal.fg.WithAlpha(0.07))
		th := m.thumb(g)
		ta := 0.38
		if m.hoverBar || g.own {
			ta = 0.58
		}
		c.FillRoundRect(th, 4, pal.fg.WithAlpha(ta))
	}
}

func v4(n int) int {
	if n <= 0 {
		return 4
	}
	return n
}

func (m *docMap) barRect() ui.Rect {
	r := m.Bounds
	return ui.Rect{X: r.Right() - 9, Y: r.Y, W: 9, H: r.H}
}

func (m *docMap) thumb(g mapGeom) ui.Rect {
	bar := m.barRect()
	size := math.Max(24, math.Min(g.used, g.used*g.used/(g.max+g.used)))
	top := g.offset / g.max * (g.used - size)
	return ui.Rect{X: bar.X + 1, Y: bar.Y + top, W: bar.W - 2, H: size}
}

// mapRun is a run of one colour in a row: its column and its text.
type mapRun struct {
	col  int
	text string
	kind string
}

// mapCells returns the row's characters with tabs as spaces (by UTF-16
// column, so spans still apply) cut at columns: one entry per unit.
type mapCell struct {
	col  int
	unit int64
	r    rune
}

func mapCells(s string, tab, columns int) []mapCell {
	out := make([]mapCell, 0, min(len(s), columns))
	col := 0
	var unit int64
	for _, r := range s {
		if col >= columns {
			break
		}
		w := int64(1)
		if r >= 0x10000 {
			w = 2
		}
		if r == '\t' {
			col += tab - col%tab
		} else {
			out = append(out, mapCell{col: col, unit: unit, r: r})
			col++
		}
		unit += w
	}
	return out
}

func mapRuns(cells []mapCell, spans []syntax.Span) []mapRun {
	var out []mapRun
	si := 0
	kindAt := func(u int64) string {
		for si < len(spans) && int64(spans[si].To) <= u {
			si++
		}
		if si < len(spans) && int64(spans[si].From) <= u {
			return spans[si].Kind
		}
		return ""
	}
	var b strings.Builder
	cur := mapRun{col: -1}
	next := 0
	flush := func() {
		if cur.col >= 0 && b.Len() > 0 {
			cur.text = b.String()
			out = append(out, cur)
		}
		b.Reset()
		cur.col = -1
	}
	for _, c := range cells {
		k := kindAt(c.unit)
		if cur.col < 0 || k != cur.kind || c.col != next || c.r == ' ' {
			flush()
			if c.r == ' ' {
				next = c.col + 1
				continue
			}
			cur = mapRun{col: c.col, kind: k}
		}
		b.WriteRune(c.r)
		next = c.col + 1
	}
	flush()
	return out
}

// want reads the samples and colours the map window needs.
func (m *docMap) want(x *ui.Ctx, d *Document, first, last int64, lang string) {
	if m.forDoc != d {
		m.forDoc, m.chunks, m.asking = d, map[int64]*mapChunk{}, false
	}
	last = min(last, d.Lines())
	for k := first / chunkLines; k*chunkLines < last; k++ {
		from := k * chunkLines
		to := min(d.Lines(), from+chunkLines)
		c := m.chunks[k]
		whole := true
		for n := max(from, first); n < min(to, last); n++ {
			if !d.HasLine(n) {
				whole = false
				break
			}
		}
		if (c == nil || c.seq != d.seq) && !whole {
			m.ask(d, k, from, to)
			continue
		}
		if c == nil {
			c = &mapChunk{seq: d.seq, from: from}
			m.chunks[k] = c
		}
		if lang != "" && lang != "text" && (c.sseq != d.seq || c.lang != lang) && !c.busy {
			m.colour(x, d, c, k, from, to, lang)
		}
	}
	m.trim(first / chunkLines)
}

// trim keeps the chunks nearest the window.
func (m *docMap) trim(at int64) {
	for len(m.chunks) > maxChunks {
		far, dist := int64(-1), int64(-1)
		for k := range m.chunks {
			if dd := absI(k - at); dd > dist {
				far, dist = k, dd
			}
		}
		delete(m.chunks, far)
	}
}

func absI(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ask reads the samples of one chunk, one request at a time.
func (m *docMap) ask(d *Document, k, from, to int64) {
	if m.asking {
		return
	}
	m.asking = true
	seq := d.seq
	d.enqueue(func(ctx context.Context) func() {
		var out struct {
			Rows []struct {
				Line int64  `json:"line"`
				Text string `json:"text"`
			} `json:"rows"`
		}
		err := d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "map", Limit: int(to - from), Size: sampleColumns, Kind: "lines", From: from, To: to}, &out)
		return func() {
			m.asking = false
			if m.forDoc != d {
				return
			}
			if err != nil || seq != d.seq {
				// An edit came first: ask again once typing pauses.
				m.later()
				return
			}
			rows := make([]string, to-from)
			for _, r := range out.Rows {
				if i := r.Line - from; i >= 0 && i < int64(len(rows)) {
					rows[i] = r.Text
				}
			}
			old := m.chunks[k]
			c := &mapChunk{seq: seq, from: from, rows: rows}
			if old != nil {
				c.spans, c.sseq, c.lang = old.spans, old.sseq, old.lang
			}
			m.chunks[k] = c
			m.e.invalidate()
		}
	})
}

// later paints again after a pause (the samples are read again then).
func (m *docMap) later() {
	x := m.e.x
	if x == nil || x.Host == nil || m.refresh != nil {
		return
	}
	m.refresh = x.Host.After(250*time.Millisecond, func() {
		m.refresh = nil
		m.e.invalidate()
	})
}

// colour colours one chunk's text with the editor's highlighting.
func (m *docMap) colour(x *ui.Ctx, d *Document, c *mapChunk, k, from, to int64, lang string) {
	lines := make([]string, 0, to-from)
	size := 0
	for n := from; n < to; n++ {
		s, _, ok := m.line(d, n)
		if !ok {
			return
		}
		size += len(s) + 1
		lines = append(lines, s)
	}
	if size > colourLimit {
		return
	}
	c.busy = true
	seq := d.seq
	joined := strings.Join(lines, "\n")
	go func() {
		spans, reason, err := syntax.Paint(joined, lang)
		m.e.post(func() {
			c.busy = false
			if err != nil || reason != "" || seq != d.seq || m.chunks[k] != c {
				if seq != d.seq {
					m.later()
				}
				return
			}
			c.spans, c.sseq, c.lang = splitSpans(lines, spans), seq, lang
			m.e.invalidate()
		})
	}()
}

// seek shows the text at axis value v.
func (m *docMap) seek(x *ui.Ctx, l *mapLayout, value float64) {
	v := m.e.view
	d := l.d
	if m.own != nil && m.own.d == d {
		if m.drag != nil {
			m.own.always = true
		} else {
			m.own.hold = time.Now().Add(1500 * time.Millisecond)
		}
	}
	if l.wrap {
		line := int64(math.Floor(value))
		if line >= d.Lines() {
			line = d.Lines() - 1
		}
		if line < 0 {
			line = 0
		}
		d.wrapLine, d.wrapPx = line, 0
		if line > 0 || value > 0 {
			d.wrapPx = padTop + (value-float64(line))*float64(v.rowCount(x, line))*v.lineH()
		}
		d.Ensure(line, 40)
		v.normalizeWrap(x)
	} else {
		d.ScrollY = value
		v.clampScroll()
		d.Ensure(int64(math.Max(0, (d.ScrollY-padTop)/v.lineH())), int64(v.Bounds.H/v.lineH())+2)
	}
	m.e.invalidate()
}

func (m *docMap) Event(x *ui.Ctx, ev *ui.Event) bool {
	switch ev.Kind {
	case ui.MouseMove:
		over := m.barRect().Contains(ev.Pos)
		if over != m.hoverBar {
			m.hoverBar = over
			m.e.invalidate()
		}
		if !x.Pressed(m) {
			return false
		}
		l := m.layout(x)
		if l == nil {
			return true
		}
		y := ev.Pos.Y - m.Bounds.Y
		if m.barDrag != nil {
			m.scrollMap(l, m.barOffset(l, y, *m.barDrag))
			return true
		}
		if m.drag == nil {
			return true
		}
		m.drag.last = y
		if l.g.max > 0 {
			m.dragHeld(x, l)
			return true
		}
		m.seek(x, l, l.g.dragTarget(m.drag.from, m.drag.last-m.drag.y))
		return true
	case ui.MouseDown:
		if ev.Button != ui.ButtonLeft {
			return false
		}
		// Focus stays in the text.
		x.Focus(m.e.view)
		l := m.layout(x)
		if l == nil {
			return true
		}
		y := ev.Pos.Y - m.Bounds.Y
		g := l.g
		if g.max > 0 && m.barRect().Contains(ev.Pos) {
			th := m.thumb(g)
			grab := th.H / 2
			inside := ev.Pos.Y >= th.Y && ev.Pos.Y <= th.Bottom()
			if inside {
				grab = ev.Pos.Y - th.Y
			}
			m.barDrag = &grab
			if !inside {
				m.scrollMap(l, m.barOffset(l, y, grab))
			}
			return true
		}
		inside := y >= g.boxTop && y <= g.boxTop+g.boxH
		from := g.targetAt(y, g.boxH/2)
		grab := g.boxH / 2
		if inside {
			from = clampf(l.start, 0, math.Max(0, g.total-g.span))
			grab = y - g.boxTop
		}
		m.drag = &mapDrag{y: y, from: from, grab: grab, last: y}
		if !inside {
			m.seek(x, l, from)
		}
		m.e.invalidate()
		return true
	case ui.MouseUp:
		m.barDrag = nil
		if m.drag != nil {
			m.drag = nil
			if m.autoStop != nil {
				m.autoStop()
				m.autoStop = nil
			}
			if m.own != nil {
				m.own.always = false
				m.own.hold = time.Now().Add(1500 * time.Millisecond)
			}
			m.e.invalidate()
		}
		return true
	case ui.MouseWheel:
		if ev.Ctrl() {
			return false
		}
		l := m.layout(x)
		if l == nil {
			return true
		}
		dy := -ev.Wheel * wheelPixels
		if l.g.max > 0 {
			m.scrollMap(l, l.g.offset+dy)
			return true
		}
		m.e.view.scrollBy(x, dy)
		m.e.invalidate()
		return true
	case ui.KeyDown:
		l := m.layout(x)
		if l == nil {
			return false
		}
		v := m.e.view
		lh := v.lineH()
		page := math.Max(lh, v.textRect(x).H-lh)
		switch ev.Key {
		case ui.KeyArrowUp:
			v.scrollBy(x, -lh)
		case ui.KeyArrowDown:
			v.scrollBy(x, lh)
		case ui.KeyPageUp:
			v.scrollBy(x, -page)
		case ui.KeyPageDown:
			v.scrollBy(x, page)
		case ui.KeyHome:
			m.seek(x, l, 0)
		case ui.KeyEnd:
			m.seek(x, l, l.g.total)
		default:
			return false
		}
		m.e.invalidate()
		return true
	case ui.MouseLeave:
		if m.hoverBar {
			m.hoverBar = false
			m.e.invalidate()
		}
	}
	return false
}

func (m *docMap) barOffset(l *mapLayout, y, grab float64) float64 {
	g := l.g
	size := m.thumb(g).H
	return (y - grab) / math.Max(1, g.used-size) * g.max
}

func (m *docMap) scrollMap(l *mapLayout, offset float64) {
	g := l.g
	if g.max <= 0 {
		return
	}
	o := &mapOwn{d: l.d, offset: clampf(offset, 0, g.max), start: l.start}
	if m.own != nil && m.own.d == l.d {
		o.hold, o.always = m.own.hold, m.own.always
	}
	m.own = o
	m.e.invalidate()
}

// dragHeld drags the box in a map that scrolls: the map holds still, the box
// follows the pointer, and at the map's edges the map scrolls by itself.
func (m *docMap) dragHeld(x *ui.Ctx, l *mapLayout) {
	if !l.g.own {
		m.own = &mapOwn{d: l.d, offset: l.g.offset, start: l.start, always: true}
	} else {
		m.own.always = true
	}
	held := m.layout(x)
	if held == nil {
		return
	}
	m.holdAt(x, held)
	if m.autoStop == nil && m.autoDepth(held.g) != 0 {
		m.autoLast = time.Time{}
		m.autoStep(x)
	}
}

func (m *docMap) holdAt(x *ui.Ctx, l *mapLayout) {
	g := l.g
	target := g.targetAt(m.drag.last, m.drag.grab)
	top := target * g.scale
	if target <= 0 {
		m.own.offset = 0
	} else if target >= g.total-g.span {
		m.own.offset = clampf(math.Max(m.own.offset, top+g.boxH-g.used), 0, g.max)
	}
	if target >= g.total-g.span {
		target = g.total
	}
	m.seek(x, l, target)
}

func (m *docMap) autoDepth(g mapGeom) float64 {
	return boxEdgeDepth(m.drag.last-m.drag.grab, g.boxH, g.used, m.drag.last)
}

func (m *docMap) autoStep(x *ui.Ctx) {
	m.autoStop = nil
	if m.drag == nil || m.own == nil || x.Host == nil {
		return
	}
	l := m.layout(x)
	if l == nil || !l.g.own {
		return
	}
	depth := m.autoDepth(l.g)
	if depth == 0 {
		return
	}
	now := time.Now()
	passed := 16.0
	if !m.autoLast.IsZero() {
		passed = math.Min(50, float64(now.Sub(m.autoLast).Milliseconds()))
	}
	m.autoLast = now
	sign := 1.0
	if depth < 0 {
		sign = -1
	}
	next := clampf(m.own.offset+sign*autoSpeed(math.Abs(depth))*passed/1000, 0, l.g.max)
	if next == m.own.offset {
		return
	}
	m.own.offset = next
	if moved := m.layout(x); moved != nil {
		m.holdAt(x, moved)
	}
	m.autoStop = x.Host.After(16*time.Millisecond, func() { m.autoStep(x) })
}

// mapResize is the separator on the map's inner edge (.nt-editor-pane-resize).
type mapResize struct {
	ui.Node
	m     *docMap
	right float64 // the map's right edge at the press
}

func (h *mapResize) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 5} }
func (h *mapResize) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }
func (h *mapResize) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	col := t.Border
	if x.Hovered(h) || x.Focused(h) || x.Pressed(h) {
		col = t.Accent
	}
	c.FillRect(h.Bounds, col)
	if x.FocusVisible(h) {
		c.StrokeRoundRect(h.Bounds, 0, 2, t.Text)
	}
}

func (h *mapResize) set(w float64, keep bool) {
	m := h.m
	lo, hi := m.limits()
	w = math.Round(clampf(w, lo, hi))
	if w == lo {
		w = 0
	}
	m.e.mapWidth = w
	m.e.relayout()
	if keep {
		m.e.keepPreferences()
	}
}

func (h *mapResize) Event(x *ui.Ctx, e *ui.Event) bool {
	m := h.m
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft {
			return false
		}
		if e.Clicks == 2 {
			h.set(0, true)
			return true
		}
		h.right = m.Bounds.Right()
		return true
	case ui.MouseMove:
		if x.Pressed(h) {
			h.set(h.right-e.Pos.X-h.Bounds.W/2, false)
			return true
		}
	case ui.MouseUp:
		m.e.keepPreferences()
		return true
	case ui.KeyDown:
		lo, hi := m.limits()
		cur := m.width()
		step := mapStep
		if e.Shift() {
			step = mapBigStep
		}
		switch e.Key {
		case ui.KeyArrowLeft:
			h.set(cur+step, true)
		case ui.KeyArrowRight:
			h.set(cur-step, true)
		case ui.KeyHome:
			h.set(lo, true)
		case ui.KeyEnd:
			h.set(hi, true)
		case ui.KeyEnter:
			h.set(0, true)
		default:
			return false
		}
		return true
	}
	return false
}
