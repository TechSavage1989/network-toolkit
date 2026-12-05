package editor

import (
	"context"
	"math"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// resultsPanel is the Search results panel docked at the bottom of the
// editor (.nt-find-results). It never holds every row: the engine keeps the
// rows of each Find All, the panel reads them 200 at a time as it scrolls
// (at most 64 pages kept) and draws only the rows in view.
type resultsPanel struct {
	ui.Node
	f        *finder
	searches []*resultSearch
	pages    map[string][]Row
	asked    map[string]bool
	failed   map[string]string
	order    []string // page keys, oldest first
	scroll   float64
	scrollX  float64
	anchor   int
	focus    int
	height   float64
	sized    bool
	resizing *ui.Point
	startH   float64
	cancel   *ui.Button
	toggle   *resultsToggle
}

type resultSearch struct {
	raw, tag  string
	collapsed bool
	files     []*resultFile
	done      bool
}

type resultFile struct {
	d                *Document
	name, title, job string
	seq              uint64
	rows, hits       int64
	state, note      string
	collapsed, gone  bool
}

const (
	resultRowH   = 20.0
	resultPage   = 200
	resultPages  = 64
	resultHeadH  = 27.0
	resultGrip   = 5.0
	resultCopyMx = 50000
)

const resultsGone = "This search’s results are no longer available. Run it again."

func newResultsPanel(f *finder) *resultsPanel {
	p := &resultsPanel{f: f, pages: map[string][]Row{}, asked: map[string]bool{}, failed: map[string]string{}, anchor: -1, focus: -1, height: 180}
	p.Hidden = true
	p.Focusable = true
	p.Label = "Search results"
	p.cancel = ui.NewButton("Cancel search", "", ui.BtnGhost, f.cancelAll)
	p.cancel.Small, p.cancel.Height = true, 22
	p.cancel.Hidden = true
	p.Children = []ui.Widget{p.cancel}
	p.toggle = &resultsToggle{p: p}
	p.toggle.Hidden = true
	p.toggle.Focusable, p.toggle.Cursor = true, ui.CursorHand
	return p
}

// ---- Find All ----

func (p *resultsPanel) findAll(all bool) {
	f := p.f
	f.stopTyping()
	d := f.e.active
	s := f.search()
	if s == nil {
		return
	}
	var docs []*Document
	if all {
		docs = append(docs, f.e.docs...)
	} else if d != nil {
		docs = []*Document{d}
	}
	if len(docs) == 0 {
		f.status("Open or create a document first.", true)
		return
	}
	var within *[2]int64
	if !all {
		var problem string
		if within, problem = f.area(d); problem != "" {
			f.status(problem, true)
			return
		}
	}
	f.remember("find", s.raw)
	tag := f.modeTag()
	if within != nil {
		tag += " [In selection]"
	}
	block := &resultSearch{raw: s.raw, tag: tag}
	for _, doc := range docs {
		rf := &resultFile{d: doc, name: doc.Name(), title: doc.title(), state: "running"}
		if b := f.readBlocked(doc); b != "" {
			rf.state, rf.note = "skipped", b
		}
		block.files = append(block.files, rf)
	}
	p.searches = append([]*resultSearch{block}, p.searches...)
	p.show(true)
	p.anchor, p.focus, p.scroll = 0, 0, 0
	f.statusEcho("Searching for “"+s.raw+"”…", false, false)
	left := 0
	finish := func() {
		left--
		if left > 0 {
			return
		}
		block.done = true
		var hits, found, searched int64
		var failed *resultFile
		for _, rf := range block.files {
			hits += rf.hits
			if rf.hits > 0 {
				found++
			}
			if rf.state == "done" {
				searched++
			}
			if rf.state == "failed" && failed == nil {
				failed = rf
			}
		}
		if failed != nil && !all {
			f.status(failed.note, true)
		} else {
			f.status("Find All: "+plural(hits, "hit", "hits")+" in "+plural(found, "file", "files")+" of "+count(searched)+" searched.", false)
		}
		p.invalidate()
	}
	q := s.search
	left = 1
	for _, rf := range block.files {
		if rf.state == "skipped" {
			continue
		}
		rf := rf
		left++
		seq := rf.d.seq
		f.job(rf.d, Request{Kind: "all", Search: &q, Within: within}, "Searching", func(st JobState, err error) {
			if err != nil {
				rf.state, rf.note = "failed", err.Error()
			} else {
				rf.job, rf.seq, rf.rows, rf.hits, rf.state = st.Job, seq, st.Rows, st.Hits, "done"
				if rf.hits == 0 {
					f.release(rf.job)
					rf.job = ""
				}
			}
			finish()
		})
	}
	finish()
	p.invalidate()
}

// title is the name shown for a document in the results: its path, or its
// name while it has none.
func (d *Document) title() string {
	if d.Path != "" && !d.Untitled {
		return d.Path
	}
	return d.Name()
}

// ---- The rows ----

type resultItem struct {
	kind  string // search, file, line
	s     *resultSearch
	f     *resultFile
	index int64
}

func (p *resultsPanel) total() int64 {
	var n int64
	for _, s := range p.searches {
		n++
		if s.collapsed {
			continue
		}
		for _, rf := range s.files {
			n++
			if !rf.collapsed {
				n += rf.rows
			}
		}
	}
	return n
}

func (p *resultsPanel) rowAt(i int64) *resultItem {
	at := int64(0)
	for _, s := range p.searches {
		if at == i {
			return &resultItem{kind: "search", s: s}
		}
		at++
		if s.collapsed {
			continue
		}
		for _, rf := range s.files {
			if at == i {
				return &resultItem{kind: "file", s: s, f: rf}
			}
			at++
			if rf.collapsed {
				continue
			}
			if i < at+rf.rows {
				return &resultItem{kind: "line", s: s, f: rf, index: i - at}
			}
			at += rf.rows
		}
	}
	return nil
}

// indexOf is the row index of a search or file block.
func (p *resultsPanel) indexOf(s *resultSearch, rf *resultFile) int64 {
	at := int64(0)
	for _, b := range p.searches {
		if b == s && rf == nil {
			return at
		}
		at++
		if b.collapsed {
			continue
		}
		for _, x := range b.files {
			if x == rf {
				return at
			}
			at++
			if !x.collapsed {
				at += x.rows
			}
		}
	}
	return -1
}

func pageKey(job string, page int64) string { return job + ":" + strconv.FormatInt(page, 10) }

// row is a cached row, asking the engine for its page when it is missing.
func (p *resultsPanel) row(rf *resultFile, index int64) (*Row, string) {
	if rf.gone || rf.job == "" {
		return nil, ""
	}
	page := index / resultPage
	key := pageKey(rf.job, page)
	if rows, ok := p.pages[key]; ok {
		if i := int(index % resultPage); i < len(rows) {
			return &rows[i], ""
		}
		return nil, ""
	}
	if msg := p.failed[key]; msg != "" {
		return nil, msg
	}
	if !p.asked[key] {
		p.asked[key] = true
		job := rf.job
		go func() {
			var st JobState
			err := p.f.e.backend.Find(context.Background(), FindRequest{Action: "page", Job: job, Start: page * resultPage, Limit: resultPage}, &st)
			p.f.e.post(func() {
				delete(p.asked, key)
				if err != nil {
					if strings.Contains(strings.ToLower(err.Error()), "no longer available") || strings.Contains(err.Error(), "409") {
						rf.gone, rf.job, rf.rows, rf.note = true, "", 0, resultsGone
					} else {
						p.failed[key] = err.Error()
					}
				} else {
					p.pages[key] = st.Items
					p.order = append(p.order, key)
					for len(p.order) > resultPages {
						delete(p.pages, p.order[0])
						p.order = p.order[1:]
					}
				}
				p.invalidate()
			})
		}()
	}
	return nil, ""
}

func (p *resultsPanel) fileState(rf *resultFile) string {
	alive := false
	for _, d := range p.f.e.docs {
		alive = alive || d == rf.d
	}
	switch {
	case !alive:
		return "closed"
	case rf.state == "done" && rf.d.seq != rf.seq:
		return "changed"
	}
	return ""
}

func (s *resultSearch) summary() (hits, found, searched int64) {
	for _, rf := range s.files {
		hits += rf.hits
		if rf.hits > 0 {
			found++
		}
		if rf.state != "skipped" {
			searched++
		}
	}
	return
}

// label is a row's text for Copy.
func (p *resultsPanel) label(it *resultItem) string {
	switch it.kind {
	case "search":
		hits, found, searched := it.s.summary()
		return "Search \"" + it.s.raw + "\" (" + plural(hits, "hit", "hits") + " in " + plural(found, "file", "files") + " of " + count(searched) + " searched) " + it.s.tag
	case "file":
		return "  " + it.f.title + " (" + plural(it.f.hits, "hit", "hits") + ")" + p.fileNote(it.f)
	}
	return ""
}

func (p *resultsPanel) fileNote(rf *resultFile) string {
	state := p.fileState(rf)
	switch {
	case rf.gone:
		return " · " + resultsGone
	case rf.state == "skipped":
		return " · skipped: " + rf.note
	case rf.state == "failed":
		return " · " + rf.note
	case state == "closed":
		return " · closed"
	case state == "changed":
		return " · changed since this search"
	}
	return ""
}

// ---- Showing the panel ----

func (p *resultsPanel) invalidate() {
	p.syncToggle()
	p.f.e.invalidate()
}

func (p *resultsPanel) show(on bool) {
	if on && p.Hidden && !p.sized {
		h := 600.0
		if p.f.e.Bounds.H > 0 {
			h = p.f.e.Bounds.H
		}
		p.height = math.Round(math.Min(180, math.Max(90, h*0.3)))
	}
	p.Hidden = !on
	p.syncToggle()
	p.f.e.relayout()
}

func (p *resultsPanel) syncToggle() {
	p.toggle.Hidden = len(p.searches) == 0
	p.syncProgress()
}

func (p *resultsPanel) syncProgress() { p.cancel.Hidden = len(p.f.running) == 0 }

func (p *resultsPanel) totalHits() int64 {
	var n int64
	for _, s := range p.searches {
		h, _, _ := s.summary()
		n += h
	}
	return n
}

func (p *resultsPanel) clear() {
	for _, s := range p.searches {
		for _, rf := range s.files {
			p.f.release(rf.job)
		}
	}
	p.searches = nil
	p.pages, p.order, p.failed = map[string][]Row{}, nil, map[string]string{}
	p.anchor, p.focus = -1, -1
	p.show(false)
	p.f.statusEcho("Search results cleared.", false, false)
	if x := p.f.e.x; x != nil && p.f.e.active != nil {
		p.f.e.view.focus(x)
	}
}

func (p *resultsPanel) setAll(collapsed bool) {
	for _, s := range p.searches {
		s.collapsed = collapsed
		for _, rf := range s.files {
			rf.collapsed = collapsed
		}
	}
	p.anchor, p.focus = 0, 0
	p.invalidate()
}

func (p *resultsPanel) toggleBlock(it *resultItem, set *bool) {
	switch it.kind {
	case "search":
		if set != nil {
			it.s.collapsed = *set
		} else {
			it.s.collapsed = !it.s.collapsed
		}
	case "file":
		if set != nil {
			it.f.collapsed = *set
		} else {
			it.f.collapsed = !it.f.collapsed
		}
	}
	p.invalidate()
}

// jump goes to a row's match (hit: which match of the row).
func (p *resultsPanel) jump(index int64, hit int) {
	f := p.f
	it := p.rowAt(index)
	if it == nil {
		return
	}
	if it.kind != "line" {
		p.toggleBlock(it, nil)
		return
	}
	rf := it.f
	switch p.fileState(rf) {
	case "closed":
		f.status(rf.name+" was closed. Search again to find its matches.", true)
		return
	case "changed":
		f.status(rf.name+" changed since this search. Search again to go to its matches.", true)
		return
	}
	if rf.gone {
		f.status(resultsGone, true)
		return
	}
	row, _ := p.row(rf, it.index)
	if row == nil {
		return
	}
	from, to := row.Start, row.Start
	if len(row.Hits) > 0 {
		h := row.Hits[min(hit, len(row.Hits)-1)]
		from, to = h[0], h[1]
	}
	d := rf.d
	f.e.activate(d)
	f.e.selectOffsets(d, from, to, row.Line, func() {
		f.found(d, from, to)
		f.avoidMatch()
		f.status("Line "+count(row.Line+1)+" of "+rf.name+".", false)
	})
}

func (p *resultsPanel) selected() []int64 {
	lo, hi := min(p.anchor, p.focus), max(p.anchor, p.focus)
	if lo < 0 {
		return nil
	}
	out := make([]int64, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		out = append(out, int64(i))
	}
	return out
}

func (p *resultsPanel) copyRows(linesOnly bool) {
	f := p.f
	idx := p.selected()
	if len(idx) == 0 {
		f.status("Select rows in the search results first.", true)
		return
	}
	if len(idx) > resultCopyMx {
		f.status("Select at most "+count(resultCopyMx)+" rows to copy.", true)
		return
	}
	var out []string
	missing := false
	for _, i := range idx {
		it := p.rowAt(i)
		if it == nil {
			continue
		}
		if it.kind == "line" {
			row, _ := p.row(it.f, it.index)
			if row == nil {
				missing = true
				continue
			}
			if linesOnly {
				out = append(out, row.Text)
			} else {
				out = append(out, "    Line "+strconv.FormatInt(row.Line+1, 10)+": "+row.Text)
			}
		} else if !linesOnly {
			out = append(out, p.label(it))
		}
	}
	if missing {
		f.status("Some rows are still being read. Try Copy again in a moment.", true)
		return
	}
	if len(out) == 0 {
		f.status("There are no lines in the selected rows.", true)
		return
	}
	if x := f.e.x; x == nil || x.Host == nil || !x.Host.SetClipboardText(strings.Join(out, "\r\n")) {
		f.status("The clipboard could not be written.", true)
		return
	}
	f.statusEcho("Copied "+plural(int64(len(out)), "line", "lines")+".", false, true)
}

func (p *resultsPanel) openMenu(x *ui.Ctx, at ui.Point) {
	has := len(p.selected()) > 0
	any := len(p.searches) > 0
	ui.OpenMenu(x, ui.Rect{X: at.X, Y: at.Y, W: 1, H: 1}, []ui.MenuItem{
		{Text: "Copy", Disabled: !has, Action: func() { p.copyRows(false) }},
		{Text: "Copy selected lines", Disabled: !has, Action: func() { p.copyRows(true) }},
		{Divider: true},
		{Text: "Collapse all", Disabled: !any, Action: func() { p.setAll(true) }},
		{Text: "Expand all", Disabled: !any, Action: func() { p.setAll(false) }},
		{Divider: true},
		{Text: "Clear all", Disabled: !any, Action: p.clear},
	}, 180)
}

// ---- Layout and painting ----

func (p *resultsPanel) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: p.height} }

func (p *resultsPanel) Layout(x *ui.Ctx, r ui.Rect) {
	p.Bounds = r
	if !p.cancel.Hidden {
		cw := p.cancel.Measure(x, ui.Size{}).W
		p.cancel.Layout(x, ui.Rect{X: r.Right() - 6 - cw, Y: r.Y + resultGrip + (resultHeadH-22)/2, W: cw, H: 22})
	}
	p.clampScroll()
}

func (p *resultsPanel) list() ui.Rect {
	r := p.Bounds
	top := r.Y + resultGrip + resultHeadH
	return ui.Rect{X: r.X, Y: top, W: r.W, H: math.Max(0, r.Bottom()-top)}
}

func (p *resultsPanel) clampScroll() {
	l := p.list()
	maxY := math.Max(0, float64(p.total())*resultRowH-l.H)
	p.scroll = math.Max(0, math.Min(p.scroll, maxY))
	p.scrollX = math.Max(0, p.scrollX)
}

func (p *resultsPanel) markColor(t ui.Theme) ui.Color {
	if t.Name == "light" {
		return ui.Color{R: 0xa0, G: 0x63, B: 0x18, A: 77}
	}
	return ui.Color{R: 0xe3, G: 0xb9, B: 0x78, A: 107}
}

func (p *resultsPanel) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := p.Bounds
	c.FillRect(r, t.Panel)
	c.FillRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, t.Border)
	// Head.
	head := ui.Rect{X: r.X, Y: r.Y + resultGrip, W: r.W, H: resultHeadH}
	c.FillRect(ui.Rect{X: r.X, Y: head.Bottom() - 1, W: r.W, H: 1}, t.Line)
	bold := t.SansFont(12, ui.WeightBold)
	title := "Search results"
	ui.TextCentered(c, bold, t.Text, head.X+12, head, title)
	sx := head.X + 12 + c.MeasureText(bold, title).W + 8
	summary := "No searches"
	if n := len(p.searches); n > 0 {
		summary = plural(int64(n), "search", "searches") + ", " + plural(p.totalHits(), "hit", "hits")
	}
	small := t.SansFont(11, ui.WeightNormal)
	right := head.Right() - 6
	if !p.cancel.Hidden {
		right = p.cancel.Bounds.X - 8
	}
	ui.TextCentered(c, small, t.Muted, sx, head, ui.TextFits(c, small, summary, right-sx))
	if !p.cancel.Hidden {
		p.cancel.Paint(x, c)
	}
	// Rows.
	l := p.list()
	c.FillRect(l, t.Input)
	c.PushClip(l)
	defer c.PopClip()
	mono := t.MonoFont(12, ui.WeightNormal)
	monoB := t.MonoFont(12, ui.WeightSemibold)
	first := int64(math.Max(0, math.Floor(p.scroll/resultRowH)))
	last := min(p.total(), first+int64(math.Ceil(l.H/resultRowH))+1)
	lo, hi := int64(min(p.anchor, p.focus)), int64(max(p.anchor, p.focus))
	mark := p.markColor(t)
	for i := first; i < last; i++ {
		it := p.rowAt(i)
		if it == nil {
			continue
		}
		y := l.Y + float64(i)*resultRowH - p.scroll
		row := ui.Rect{X: l.X, Y: y, W: l.W, H: resultRowH}
		if it.kind == "search" {
			c.FillRect(row, t.Accent.WithAlpha(0.12))
		}
		if lo >= 0 && i >= lo && i <= hi {
			c.FillRect(row, t.AccentBg)
		}
		if i == int64(p.focus) && x.Focused(p) {
			c.StrokeRoundRect(row, 0, 1, t.Accent)
		}
		tx := l.X - p.scrollX
		ty := y + (resultRowH-ui.LineHeight(mono))/2
		draw := func(f ui.Font, col ui.Color, s string) {
			c.Text(f, col, tx, ty, s)
			tx += c.MeasureText(f, s).W
		}
		arrow := func(collapsed bool) {
			a := "▾"
			if collapsed {
				a = "▸"
			}
			draw(mono, t.Muted, a)
			tx += 1.3*12 - c.MeasureText(mono, a).W
		}
		switch it.kind {
		case "search":
			tx += 8
			arrow(it.s.collapsed)
			hits, found, searched := it.s.summary()
			draw(monoB, t.Text, "Search “"+it.s.raw+"”")
			rest := " (" + plural(hits, "hit", "hits") + " in " + plural(found, "file", "files") + " of " + count(searched) + " searched)"
			if !it.s.done {
				rest += " · searching…"
			}
			draw(monoB, t.Text, rest+" ")
			draw(mono, t.Muted, it.s.tag)
		case "file":
			tx += 24
			arrow(it.f.collapsed)
			draw(mono, t.Accent, it.f.title)
			draw(mono, t.Accent, " ("+plural(it.f.hits, "hit", "hits")+")")
			draw(mono, t.Warn, p.fileNote(it.f))
		default:
			tx += 46
			rw, msg := p.row(it.f, it.index)
			if rw == nil {
				if msg != "" {
					draw(mono, t.Warn, msg)
				} else {
					draw(mono, t.Muted, "Line …")
				}
				continue
			}
			draw(mono, t.Muted, "Line "+count(rw.Line+1)+":")
			tx += c.MeasureText(mono, " ").W
			if rw.CutStart {
				draw(mono, t.Muted, "…")
			}
			// The hits of the row, painted under their text (tabs shown
			// as four spaces, as tab-size:4).
			units := utf16Units(rw.Text)
			shown := func(u []uint16) string { return strings.ReplaceAll(string(utf16Decode(u)), "\t", "    ") }
			for _, h := range rw.Hits {
				a := max(h[0], rw.Start) - rw.Start
				b := min(h[1], rw.Start+int64(len(units))) - rw.Start
				if a < 0 || b < a || a > int64(len(units)) {
					continue
				}
				x0 := c.MeasureText(mono, shown(units[:a])).W
				x1 := c.MeasureText(mono, shown(units[:b])).W
				c.FillRoundRect(ui.Rect{X: tx + x0, Y: y + 2, W: math.Max(2, x1-x0), H: resultRowH - 4}, 2, mark)
			}
			draw(mono, t.Text, strings.ReplaceAll(rw.Text, "\t", "    "))
			if rw.CutEnd {
				draw(mono, t.Muted, "…")
			}
		}
	}
}

func (p *resultsPanel) moveSelection(i int64, extend bool) {
	n := p.total()
	if n == 0 {
		return
	}
	i = max(0, min(n-1, i))
	if extend && p.anchor >= 0 {
		p.focus = int(i)
	} else {
		p.anchor, p.focus = int(i), int(i)
	}
	l := p.list()
	if y := float64(i) * resultRowH; y < p.scroll {
		p.scroll = y
	} else if y+resultRowH > p.scroll+l.H {
		p.scroll = y + resultRowH - l.H
	}
	p.invalidate()
}

func (p *resultsPanel) Event(x *ui.Ctx, e *ui.Event) bool {
	l := p.list()
	switch e.Kind {
	case ui.MouseMove:
		if p.resizing != nil {
			p.sized = true
			maxH := math.Max(120, p.f.e.Bounds.H*0.7)
			p.height = math.Round(math.Max(80, math.Min(maxH, p.startH-(e.Pos.Y-p.resizing.Y))))
			p.f.e.relayout()
		}
		return true
	case ui.MouseWheel:
		if e.Shift() {
			p.scrollX -= e.Wheel * wheelPixels
		} else {
			p.scroll -= e.Wheel * wheelPixels
		}
		p.clampScroll()
		x.Invalidate()
		return true
	case ui.MouseDown:
		if e.Pos.Y < p.Bounds.Y+resultGrip {
			if e.Clicks >= 2 {
				p.height, p.sized = 180, true
				p.f.e.relayout()
				return true
			}
			pt := e.Pos
			p.resizing, p.startH = &pt, p.height
			x.Capture(p)
			return true
		}
		if !l.Contains(e.Pos) {
			return true
		}
		x.Focus(p)
		i := int64(math.Floor((e.Pos.Y - l.Y + p.scroll) / resultRowH))
		it := p.rowAt(i)
		if it == nil {
			return true
		}
		if e.Button == ui.ButtonRight {
			if lo, hi := int64(min(p.anchor, p.focus)), int64(max(p.anchor, p.focus)); i < lo || i > hi {
				p.anchor, p.focus = int(i), int(i)
			}
			p.openMenu(x, e.Pos)
			return true
		}
		if e.Clicks >= 2 {
			p.jump(i, p.hitAt(x, it, e.Pos.X-l.X+p.scrollX))
			return true
		}
		// The ▸/▾ toggles its block.
		indent := map[string]float64{"search": 8, "file": 24}[it.kind]
		if it.kind != "line" && e.Pos.X-l.X+p.scrollX >= indent && e.Pos.X-l.X+p.scrollX < indent+16 {
			p.toggleBlock(it, nil)
		}
		if e.Shift() && p.anchor >= 0 {
			p.focus = int(i)
		} else {
			p.anchor, p.focus = int(i), int(i)
		}
		x.Invalidate()
		return true
	case ui.MouseUp:
		p.resizing = nil
		return true
	case ui.KeyDown:
		return p.key(x, e)
	}
	return false
}

// hitAt is which match of a line row the pointer is over (0 when none).
func (p *resultsPanel) hitAt(x *ui.Ctx, it *resultItem, px float64) int {
	if it.kind != "line" {
		return 0
	}
	rw, _ := p.row(it.f, it.index)
	if rw == nil {
		return 0
	}
	mono := x.Theme.MonoFont(12, ui.WeightNormal)
	pre := 46 + x.Measure(mono, "Line "+count(rw.Line+1)+": ").W
	if rw.CutStart {
		pre += x.Measure(mono, "…").W
	}
	units := utf16Units(rw.Text)
	for k, h := range rw.Hits {
		a := max(h[0], rw.Start) - rw.Start
		b := min(h[1], rw.Start+int64(len(units))) - rw.Start
		if a < 0 || b < a || a > int64(len(units)) {
			continue
		}
		x0 := pre + x.Measure(mono, strings.ReplaceAll(string(utf16Decode(units[:a])), "\t", "    ")).W
		x1 := pre + x.Measure(mono, strings.ReplaceAll(string(utf16Decode(units[:b])), "\t", "    ")).W
		if px >= x0 && px <= x1 {
			return k
		}
	}
	return 0
}

func (p *resultsPanel) key(x *ui.Ctx, e *ui.Event) bool {
	l := p.list()
	page := int64(math.Max(1, math.Floor(l.H/resultRowH)-1))
	focus := int64(p.focus)
	switch {
	case e.Key == ui.KeyF10 && e.Shift():
		p.openMenu(x, ui.Point{X: l.X + 12, Y: l.Y + float64(focus+1)*resultRowH - p.scroll})
	case e.Ctrl() && e.Key == ui.KeyC:
		p.copyRows(false)
	case e.Ctrl() && e.Key == ui.KeyA:
		p.anchor, p.focus = 0, int(p.total()-1)
		x.Invalidate()
	case e.Key == ui.KeyArrowDown:
		p.moveSelection(focus+1, e.Shift())
	case e.Key == ui.KeyArrowUp:
		p.moveSelection(focus-1, e.Shift())
	case e.Key == ui.KeyPageDown:
		p.moveSelection(focus+page, e.Shift())
	case e.Key == ui.KeyPageUp:
		p.moveSelection(focus-page, e.Shift())
	case e.Key == ui.KeyHome:
		p.moveSelection(0, e.Shift())
	case e.Key == ui.KeyEnd:
		p.moveSelection(p.total()-1, e.Shift())
	case e.Key == ui.KeyEnter && focus >= 0:
		p.jump(focus, 0)
	case (e.Key == ui.KeyArrowLeft || e.Key == ui.KeyArrowRight) && focus >= 0:
		it := p.rowAt(focus)
		if it == nil {
			return true
		}
		collapse := e.Key == ui.KeyArrowLeft
		if it.kind == "line" || it.kind == "file" && collapse && it.f.collapsed {
			if collapse {
				if it.kind == "line" {
					p.moveSelection(p.indexOf(it.s, it.f), false)
				} else {
					p.moveSelection(p.indexOf(it.s, nil), false)
				}
			}
		} else {
			p.toggleBlock(it, &collapse)
		}
	case e.Key == ui.KeyEscape:
		if p.f.e.active != nil {
			p.f.e.view.focus(x)
		}
	default:
		return false
	}
	return true
}

// resultsToggle is the status bar's Results button with the hit count
// badge (.nt-find-results-toggle), shown once there are results.
type resultsToggle struct {
	ui.Node
	p *resultsPanel
}

func compactCount(n int64) string {
	trim := func(s string) string { return strings.TrimSuffix(s, ".0") }
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 1e6:
		prec := 0
		if n < 1e4 {
			prec = 1
		}
		return trim(strconv.FormatFloat(float64(n)/1000, 'f', prec, 64)) + "K"
	default:
		prec := 0
		if n < 1e7 {
			prec = 1
		}
		return trim(strconv.FormatFloat(float64(n)/1e6, 'f', prec, 64)) + "M"
	}
}

func (r *resultsToggle) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(10, ui.WeightNormal) }

func (r *resultsToggle) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	f := r.font(x)
	badge := math.Max(16, x.Measure(x.Theme.SansFont(10, ui.WeightSemibold), compactCount(r.p.totalHits())).W+10)
	return ui.Size{W: math.Ceil(7 + x.Measure(f, "Results").W + 5 + badge + 7 + 2), H: 20}
}

func (r *resultsToggle) Layout(_ *ui.Ctx, b ui.Rect) { r.Bounds = b }

func (r *resultsToggle) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	open := !r.p.Hidden
	bg, border, fg := ui.Transparent, t.Border, t.Muted
	switch {
	case open:
		bg, border, fg = t.AccentBg, t.Accent, t.Accent
	case x.Hovered(r):
		bg, fg = t.Hover, t.Text
	}
	c.FillRoundRect(b, 10, bg)
	c.StrokeRoundRect(b, 10, 1, border)
	f := r.font(x)
	ui.TextCentered(c, f, fg, b.X+8, b, "Results")
	bx := b.X + 8 + c.MeasureText(f, "Results").W + 5
	bf := t.SansFont(10, ui.WeightSemibold)
	label := compactCount(r.p.totalHits())
	bw := math.Max(16, c.MeasureText(bf, label).W+10)
	badge := ui.Rect{X: bx, Y: b.Y + 3, W: bw, H: b.H - 6}
	c.FillRoundRect(badge, 7, t.Accent.WithAlpha(0.22))
	ui.TextCentered(c, bf, t.Text, badge.X+(badge.W-c.MeasureText(bf, label).W)/2, badge, label)
	if x.Focused(r) {
		c.StrokeRoundRect(b.Inset(ui.Uniform(-2)), 12, 2, t.Accent)
	}
}

func (r *resultsToggle) tooltip() string {
	verb := "Show"
	if !r.p.Hidden {
		verb = "Hide"
	}
	return verb + " the search results: " + plural(int64(len(r.p.searches)), "search", "searches") + ", " + plural(r.p.totalHits(), "hit", "hits")
}

func (r *resultsToggle) Event(x *ui.Ctx, e *ui.Event) bool {
	r.Tooltip = r.tooltip()
	click := func() {
		r.p.show(r.p.Hidden)
		if r.p.Hidden && r.p.f.e.active != nil {
			r.p.f.e.view.focus(x)
		}
	}
	switch e.Kind {
	case ui.MouseDown:
		return true
	case ui.MouseUp:
		if r.Bounds.Contains(e.Pos) {
			click()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
			click()
			return true
		}
	}
	return false
}
