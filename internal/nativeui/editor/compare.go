package editor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	ui "networktoolkit/internal/nativeui"
)

// Comparison (editor-disk-compare.js): the two panes of the split view with
// the comparison's tools above them and its change map at the right. Every
// native document is an engine buffer, so the engine compares the two
// buffers (/api/editor-views/buffers/compare) and the page asks only for
// what is in view: the differences around each pane's lines (locate), a
// page of differences for Previous and Next, and the map's marks.

// CompareSource names one side: a buffer at a revision.
type CompareSource struct {
	UID      string `json:"uid"`
	Lease    uint64 `json:"lease"`
	Revision uint64 `json:"revision"`
}

// CompareRequest is diskComparisonRequest.
type CompareRequest struct {
	ID     string         `json:"id"`
	Action string         `json:"action"`
	Left   *CompareSource `json:"left,omitempty"`
	Right  *CompareSource `json:"right,omitempty"`
	Start  int64          `json:"start,omitempty"`
	Limit  int            `json:"limit,omitempty"`
	Side   string         `json:"side,omitempty"`
	Line   int64          `json:"line,omitempty"`
	End    int64          `json:"end,omitempty"`
	Spaces string         `json:"spaces,omitempty"`
}

// CompareStatus is diskComparisonStatus.
type CompareStatus struct {
	LeftLines     int64  `json:"leftLines"`
	RightLines    int64  `json:"rightLines"`
	LeftBytes     int64  `json:"leftBytes"`
	RightBytes    int64  `json:"rightBytes"`
	Rows          int64  `json:"rows"`
	ChangedRows   int64  `json:"changedRows"`
	LeftSize      int64  `json:"leftSize"`
	RightSize     int64  `json:"rightSize"`
	LeftTotal     int64  `json:"leftTotal"`
	RightTotal    int64  `json:"rightTotal"`
	Count         int64  `json:"count"`
	Done          bool   `json:"done"`
	Error         string `json:"error"`
	LeftOverview  []int  `json:"leftOverview"`
	RightOverview []int  `json:"rightOverview"`
}

func (s *CompareStatus) lines(side int) int64 {
	if side == 1 {
		return s.RightLines
	}
	return s.LeftLines
}

func (s *CompareStatus) overview(side int) []int {
	if side == 1 {
		return s.RightOverview
	}
	return s.LeftOverview
}

// Diff is one difference (zero-based lines; MovedTo one-based).
type Diff struct {
	Left       int64 `json:"left"`
	Right      int64 `json:"right"`
	LeftCount  int64 `json:"leftCount"`
	RightCount int64 `json:"rightCount"`
	MovedTo    int64 `json:"movedTo"`
}

func (d Diff) at(side int) int64 {
	if side == 1 {
		return d.Right
	}
	return d.Left
}

func (d Diff) count(side int) int64 {
	if side == 1 {
		return d.RightCount
	}
	return d.LeftCount
}

type locateResult struct {
	Aligned     bool   `json:"aligned"`
	PeerLine    int64  `json:"peerLine"`
	Start       int64  `json:"start"`
	Differences []Diff `json:"differences"`
}

var sideNames = [2]string{"left", "right"}

const (
	comparePage = 64
	// compareSettle is the page's 300 ms wait before a comparison starts.
	compareSettle = 300 * time.Millisecond
)

// cmpJob is one comparison run.
type cmpJob struct {
	id     string
	ctx    context.Context
	cancel context.CancelFunc
	status *CompareStatus
	sent   bool
	pages  map[int64][]Diff
}

// cmpMapping is what a locate answered for a stretch of a pane's lines.
type cmpMapping struct {
	job        *cmpJob
	count      int64
	done       bool
	top, end   int64
	peerLine   int64
	sync, sent bool
}

// comparePrefs are the comparison's members of editorPreferences.
type comparePrefs struct {
	sync, hsync, underline, intraline bool
	wrapNav, showMap, showSummary     bool
	scale                             float64
	spaces                            string
}

type comparison struct {
	e       *Editor
	tools   *ui.Box
	summary *ui.Label
	sumRow  *ui.Box
	sel     [2]*ui.Select
	prev    *ui.Button
	next    *ui.Button
	optBtn  *ui.Button
	optOv   *ui.Overlay
	cmap    *cmpMap
	prefs   comparePrefs
	// only is Show only differences: preview covers the grid.
	only    bool
	preview *cmpPreview

	job      *cmpJob
	selected int
	sigKey   string
	timer    int // the pending start's generation
	ranges   [2][]Diff
	mapping  [2]*cmpMapping
	pending  [2]*cmpMapping
	want     [2]*cmpMapping
	tops     [2]float64 // each pane's top line as last seen (line + fraction)
	expect   [2]float64 // where code put a pane (not a gesture), -1 none
	gesture  int
	syncing  int
	hl       *cmpHighlight
	pairs    map[[2]int64][2][][2]int64
	listKey  string
	disposed bool

	// The layout before the comparison opened (comparisonReturnLayout).
	ret struct {
		split  bool
		groups map[*Document]int
		sel    [2]*Document
	}
}

// cmpHighlight is the caret's line and its counterpart (lineHighlight).
type cmpHighlight struct {
	side  int
	lines [2]int64
	job   *cmpJob
}

// toggleCompare is the toolbar's Compare button.
func (e *Editor) toggleCompare() {
	if e.cmp != nil {
		e.closeCompare()
		return
	}
	e.openCompare(nil, nil)
}

// openCompare shows the comparison of left and right (nil: the active
// document and another one).
func (e *Editor) openCompare(left, right *Document) {
	c := e.cmp
	if c == nil {
		c = newComparison(e)
		c.ret.split = e.split
		c.ret.groups = map[*Document]int{}
		for d, s := range e.groups {
			c.ret.groups[d] = s
		}
		c.ret.sel = [2]*Document{e.panes[0].sel, e.panes[1].sel}
		e.cmp = c
	}
	if left == nil {
		left = e.active
	}
	if !e.split {
		e.split = true
		for _, d := range e.docs {
			e.groups[d] = 0
		}
		e.panes[0].sel = left
	}
	if left != nil {
		e.groups[left] = 0
		e.panes[0].sel = left
	}
	if right == nil && left != nil && (e.panes[1].sel == nil || e.panes[1].sel == left) {
		for _, d := range e.docs {
			if d != left {
				right = d
				break
			}
		}
	}
	if right != nil && right != left {
		e.groups[right] = 1
		e.panes[1].sel = right
	}
	e.placeBody()
	if left != nil {
		e.active = nil
		e.activate(left)
	}
	e.refresh()
	e.relayout()
	if left != nil && right != nil {
		e.setMessage("Comparing "+left.Name()+" (left) to "+right.Name()+" (right).", false)
	}
}

// closeCompare goes back to the layout from before the comparison.
func (e *Editor) closeCompare() {
	c := e.cmp
	if c == nil {
		return
	}
	c.clearJob()
	c.disposed = true
	e.cmp = nil
	active := e.active
	if !c.ret.split {
		e.single()
	} else {
		for d := range e.groups {
			if s, ok := c.ret.groups[d]; ok {
				e.groups[d] = s
			}
		}
		e.panes[0].sel, e.panes[1].sel = c.ret.sel[0], c.ret.sel[1]
		e.reconcile()
		e.placeBody()
		if active != nil {
			e.active = nil
			e.activate(active)
		}
	}
	e.refresh()
	e.relayout()
}

// compareWith is the tab menu's Compare to….
func (e *Editor) compareWith(a, b *Document) {
	e.openCompare(a, b)
}

func newComparison(e *Editor) *comparison {
	c := &comparison{e: e, selected: -1, gesture: -1, pairs: map[[2]int64][2][][2]int64{}}
	c.expect = [2]float64{-1, -1}
	c.readPrefs()
	for i := range c.sel {
		side := i
		s := ui.NewSelect(nil, "", func(v string) { c.choose(side, v) })
		s.Compact = true
		s.FixedW = 164
		if side == 1 {
			s.FixedW = 160
		}
		s.Label = sideNames[side] + " comparison document"
		c.sel[i] = s
	}
	btn := func(text, tip string, f func()) *ui.Button {
		b := ui.NewButton(text, "", ui.BtnGhost, f)
		b.Compact = true
		b.Tooltip = tip
		return b
	}
	swap := btn("Swap sides", "", c.swap)
	c.prev = btn("Previous", "Previous difference", func() { c.difference(-1) })
	c.next = btn("Next", "Next difference", func() { c.difference(1) })
	c.optBtn = btn("Options", "", c.openOptions)
	c.optBtn.Chevron = true
	label := func(text string, s *ui.Select) *ui.Box {
		l := ui.Text(text, 11, ui.WeightNormal, ui.ToneText)
		return &ui.Box{Node: ui.Node{Children: []ui.Widget{l, s}}, Axis: ui.AxisRow, Gap: 4, Align: ui.AlignCenter}
	}
	c.tools = &ui.Box{Node: ui.Node{Children: []ui.Widget{label("Left", c.sel[0]), label("Right", c.sel[1]), swap, c.prev, c.next, c.optBtn}}, Axis: ui.AxisRow, Gap: 6, Align: ui.AlignCenter, Wrap: true}
	c.tools.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(5, 8), Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	c.summary = ui.Text("", 11, ui.WeightNormal, ui.ToneText)
	c.summary.Wrap = true
	c.summary.Shrink = true
	c.sumRow = &ui.Box{Node: ui.Node{Children: []ui.Widget{c.summary, &legend{}}}, Axis: ui.AxisRow, Gap: 10, Align: ui.AlignCenter, Wrap: true}
	c.sumRow.StyleFn = func(*ui.Ctx) ui.Style { return ui.Style{Padding: ui.Sym(3, 8)} }
	c.cmap = newCmpMap(c)
	c.buttons()
	return c
}

// legend is .nt-compare-legend: + Added, − Removed, ~ Modified, ↔ Moved.
type legend struct{ ui.Node }

var legendItems = []struct {
	text string
	kind int
}{{"+ Added", diffAdded}, {"− Removed", diffRemoved}, {"~ Modified", diffChanged}, {"↔ Moved", diffMoved}}

func (l *legend) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	f := x.Theme.SansFont(10, ui.WeightNormal)
	w := 0.0
	for i, it := range legendItems {
		if i > 0 {
			w += 9
		}
		w += x.Measure(f, it.text).W
	}
	return ui.Size{W: math.Ceil(w), H: 15}
}
func (l *legend) Layout(_ *ui.Ctx, r ui.Rect)   { l.Bounds = r }
func (l *legend) Event(*ui.Ctx, *ui.Event) bool { return false }
func (l *legend) Paint(x *ui.Ctx, c ui.Canvas) {
	f := x.Theme.SansFont(10, ui.WeightNormal)
	at := l.Bounds.X
	for _, it := range legendItems {
		c.Text(f, defaultDiffColors.themed(x.Theme).of(it.kind), at, l.Bounds.Y+(l.Bounds.H-ui.LineHeight(f))/2, it.text)
		at += x.Measure(f, it.text).W + 9
	}
}

// ---- Preferences ----

func (c *comparison) readPrefs() {
	m := c.e.prefMap()
	b := func(k string, def bool) bool {
		var v *bool
		_ = json.Unmarshal(m[k], &v)
		if v == nil {
			return def
		}
		return *v
	}
	c.prefs = comparePrefs{sync: true, hsync: b("compareHorizontalSync", false), underline: b("compareUnderline", true),
		intraline: b("compareIntralineHighlight", true), wrapNav: b("compareWrapNavigation", true),
		showMap: true, showSummary: b("compareShowSummary", true), scale: -3}
	var z *float64
	_ = json.Unmarshal(m["compareMapZoom"], &z)
	if z != nil {
		for _, ok := range []float64{-3, -2, -1, 0, .5, 1, 2, 4} {
			if *z == ok {
				c.prefs.scale = *z
			}
		}
	}
	if c.prefs.scale == 0 {
		c.prefs.scale = -1
	}
}

func (c *comparison) setPref(key string, v any) {
	e := c.e
	if e.prefs == nil {
		return
	}
	m := e.prefMap()
	raw, _ := json.Marshal(v)
	m[key] = raw
	_ = e.prefs.Set(prefKey, m)
}

// ---- Documents ----

func (c *comparison) doc(side int) *Document { return c.e.panes[side].sel }

// choose is a side's selector: that document moves to that view.
func (c *comparison) choose(side int, id string) {
	e := c.e
	for _, d := range e.docs {
		if d.ID == id {
			e.groups[d] = side
			e.panes[side].sel = d
			e.reconcile()
			e.active = nil
			e.activate(d)
			e.refresh()
			return
		}
	}
}

// swap is Swap sides: the views trade their documents.
func (c *comparison) swap() {
	e := c.e
	for d, s := range e.groups {
		e.groups[d] = 1 - s
	}
	e.panes[0].sel, e.panes[1].sel = e.panes[1].sel, e.panes[0].sel
	e.side = 1 - e.side
	if d := e.active; d != nil {
		e.active = nil
		e.activate(d)
	}
	e.refresh()
}

func (c *comparison) ready() bool {
	a, b := c.doc(0), c.doc(1)
	return a != nil && b != nil && a != b && !a.Loading && !b.Loading && a.Lease != 0 && b.Lease != 0
}

// refresh follows the documents: the selectors and, when either side or
// its text changed, a new comparison after the page's 300 ms.
func (c *comparison) refresh() {
	if c.disposed {
		return
	}
	e := c.e
	var key strings.Builder
	for _, d := range e.docs {
		key.WriteString(d.ID + "\x00" + d.Path + "\x00" + d.Source + "\x00" + strconv.FormatBool(d.Dirty()) + "\x01")
	}
	if key.String() != c.listKey {
		c.listKey = key.String()
		opts := []ui.Option{{Value: "", Text: "Choose document"}}
		for _, d := range e.docs {
			t := d.Path + " · " + d.Source
			if d.Dirty() {
				t = "* " + t
			}
			opts = append(opts, ui.Option{Value: d.ID, Text: t})
		}
		c.sel[0].Options, c.sel[1].Options = opts, opts
	}
	for side := range c.sel {
		c.sel[side].Value = ""
		if d := c.doc(side); d != nil {
			c.sel[side].Value = d.ID
		}
	}
	sig := ""
	for side := 0; side < 2; side++ {
		if d := c.doc(side); d != nil {
			sig += d.UID + ":" + strconv.FormatUint(d.seq, 10) + ":" + strconv.FormatBool(d.Loading) + ";"
		} else {
			sig += "-;"
		}
	}
	if sig != c.sigKey {
		c.sigKey = sig
		c.clearJob()
		if c.ready() {
			c.setSummary("Preparing comparison…")
			c.timer++
			gen := c.timer
			e.after(compareSettle, func() {
				if gen == c.timer && !c.disposed {
					c.compute()
				}
			})
		} else {
			c.setSummary("Choose two open documents to compare.")
		}
	}
	c.highlightLine(e.side)
}

func (c *comparison) setSummary(s string) { c.summary.Text = s }

func (c *comparison) buttons() {
	on := c.job != nil && c.job.status != nil && c.job.status.Count > 0 && c.job.status.Error == ""
	c.prev.Disabled, c.next.Disabled = !on, !on
}

// ---- The comparison run ----

func newCompareID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// request sends one action of job and gives the answer to done on the
// window thread, unless the job ended meanwhile.
func (c *comparison) request(job *cmpJob, req CompareRequest, out any, done func(error)) {
	req.ID = job.id
	e := c.e
	go func() {
		err := e.backend.Compare(job.ctx, req, out)
		e.post(func() {
			if c.job != job || c.disposed {
				return
			}
			done(err)
		})
	}()
}

func (c *comparison) clearJob() {
	c.timer++
	if j := c.job; j != nil {
		j.cancel()
		if j.sent {
			id := j.id
			go c.e.backend.Compare(context.Background(), CompareRequest{ID: id, Action: "cancel"}, nil)
		}
	}
	c.job = nil
	c.selected = -1
	c.hl = nil
	c.ranges = [2][]Diff{}
	c.mapping, c.pending, c.want = [2]*cmpMapping{}, [2]*cmpMapping{}, [2]*cmpMapping{}
	c.cmap.data = nil
	for side := 0; side < 2; side++ {
		if p := c.e.panes[side]; p != nil && p.view.Align != nil {
			p.view.setAlign(nil)
		}
	}
	c.buttons()
	c.e.invalidate()
}

func (c *comparison) fail(job *cmpJob, err error) {
	if c.job != job {
		return
	}
	c.clearJob()
	c.setSummary(err.Error())
}

// compute starts a comparison once both documents have sent their edits.
func (c *comparison) compute() {
	c.clearJob()
	if !c.ready() {
		c.setSummary("Choose two open documents to compare.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &cmpJob{id: newCompareID(), ctx: ctx, cancel: cancel, pages: map[int64][]Diff{}}
	c.job = job
	c.setSummary("Preparing comparison…")
	docs := [2]*Document{c.doc(0), c.doc(1)}
	waiting := 2
	for _, d := range docs {
		d.enqueue(func(context.Context) func() {
			return func() {
				waiting--
				if waiting > 0 || c.job != job {
					return
				}
				src := func(d *Document) *CompareSource {
					return &CompareSource{UID: d.UID, Lease: d.Lease, Revision: d.rev}
				}
				job.sent = true
				var st CompareStatus
				c.request(job, CompareRequest{Action: "start", Left: src(docs[0]), Right: src(docs[1]), Spaces: c.prefs.spaces}, &st, func(err error) {
					if err != nil {
						c.fail(job, err)
						return
					}
					c.apply(job, &st)
				})
			}
		})
	}
}

func (c *comparison) apply(job *cmpJob, st *CompareStatus) {
	finished := st.Done && (job.status == nil || !job.status.Done)
	counted := job.status == nil || job.status.ChangedRows != st.ChangedRows
	job.status = st
	if c.only && c.preview != nil && (finished || counted) {
		c.preview.refresh(false)
	}
	if st.Error != "" {
		c.fail(job, errorText(st.Error))
		return
	}
	if c.selected < 0 {
		if st.Done {
			if st.Count > 0 {
				c.setSummary(count(st.Count) + " differences. Use Previous and Next to navigate.")
			} else {
				c.setSummary("The documents are identical.")
			}
		} else {
			pct := 100 * (st.LeftBytes + st.RightBytes) / max(1, st.LeftSize+st.RightSize)
			c.setSummary("Comparing… " + count(pct) + "% · " + count(st.Count) + " differences found.")
		}
	}
	c.buttons()
	if finished {
		job.pages = map[int64][]Diff{}
		if c.prefs.sync && c.gesture < 0 {
			c.gesture = c.e.side
		}
		c.align(job, st.Rows)
	}
	for side := 0; side < 2; side++ {
		c.queueLocate(side, finished && c.gesture == side)
	}
	c.e.invalidate()
	wait := 250 * time.Millisecond
	if st.Done {
		wait = 30 * time.Second
	}
	c.e.after(wait, func() {
		if c.job != job || c.disposed {
			return
		}
		var next CompareStatus
		c.request(job, CompareRequest{Action: "status"}, &next, func(err error) {
			if err != nil {
				c.fail(job, err)
				return
			}
			c.apply(job, &next)
		})
	})
}

type errorText string

func (e errorText) Error() string { return string(e) }

// align lays both panes out on the finished comparison's display rows.
func (c *comparison) align(job *cmpJob, rows int64) {
	if rows <= 0 {
		return
	}
	for side := 0; side < 2; side++ {
		v := c.view(side)
		if v.Doc == nil {
			continue
		}
		name := sideNames[side]
		a := newAlignment(rows)
		a.layout = func(line, end int64, done func(alignLayout, error)) {
			var out alignLayout
			c.request(job, CompareRequest{Action: "alignment", Side: name, Line: line, End: end}, &out, func(err error) { done(out, err) })
		}
		a.source = func(row int64, done func(alignRow, error)) {
			var out alignRow
			c.request(job, CompareRequest{Action: "alignment-row", Side: name, Line: row}, &out, func(err error) { done(out, err) })
		}
		a.ready = c.e.invalidate
		v.Peer = c.view(1 - side)
		v.setAlign(a)
	}
}

// ---- Differences in view ----

func (c *comparison) view(side int) *View { return c.e.panes[side].view }

func (c *comparison) total(side int) int64 {
	if d := c.doc(side); d != nil {
		return max(1, d.Lines())
	}
	return 1
}

// coversViewport reports whether the last locate covers what side shows.
func (c *comparison) coversViewport(side int) bool {
	m, j := c.mapping[side], c.job
	if m == nil || j == nil || j.status == nil || m.job != j || m.count != j.status.Count || m.done != j.status.Done {
		return false
	}
	top, _ := c.view(side).topLine()
	return top >= m.top && min(c.total(side)-1, top+c.view(side).linesInView()) <= m.end
}

// queueLocate asks for the differences around side's lines (a band of 16
// lines above and 48 below the view, as the page does).
func (c *comparison) queueLocate(side int, sync bool) {
	j := c.job
	if j == nil || j.status == nil || c.doc(side) == nil {
		return
	}
	t, _ := c.view(side).topLine()
	top, end := max(0, t-16), t+c.view(side).linesInView()+48
	if w := c.want[side]; w != nil && w.job == j && w.top == top && w.end == end && w.count == j.status.Count && w.done == j.status.Done {
		w.sync = w.sync || sync
		return
	}
	c.want[side] = &cmpMapping{job: j, count: j.status.Count, done: j.status.Done, top: top, end: end, sync: sync}
	if c.pending[side] == nil {
		c.locate(side)
	}
}

func (c *comparison) locate(side int) {
	req := c.want[side]
	j := c.job
	if req == nil || req.job != j {
		return
	}
	c.pending[side] = req
	var res locateResult
	c.request(j, CompareRequest{Action: "locate", Side: sideNames[side], Line: req.top, End: req.end, Limit: comparePage}, &res, func(err error) {
		c.pending[side] = nil
		if err != nil {
			c.fail(j, err)
			return
		}
		end := req.end
		if len(res.Differences) == comparePage {
			end = res.Differences[comparePage-1].at(side)
		}
		c.ranges[side] = res.Differences
		c.mapping[side] = nil
		if res.Aligned {
			m := *req
			m.end, m.peerLine = end, res.PeerLine
			c.mapping[side] = &m
		}
		c.e.invalidate()
		if res.Aligned && (req.sync || c.want[side].sync) && c.gesture == side {
			c.syncFrom(side)
		}
		if c.want[side] != req && !c.coversViewport(side) {
			c.locate(side)
		}
	})
}

func (c *comparison) differenceAt(side int, line int64) (Diff, bool) {
	for _, d := range c.ranges[side] {
		if line >= d.at(side) && line-d.at(side) < d.count(side) {
			return d, true
		}
	}
	return Diff{}, false
}

// decorate is the View's Decorate for a pane (paintDifferences).
func (c *comparison) decorate(side int, line int64) *lineDeco {
	cur := c.hl != nil && c.hl.lines[side] == line
	d, ok := c.differenceAt(side, line)
	if !ok {
		if cur {
			return &lineDeco{current: true}
		}
		return nil
	}
	peer := 1 - side
	off := line - d.at(side)
	tail := off - d.count(peer)
	dc := &lineDeco{current: cur, underline: c.prefs.underline}
	var left, right string
	var have bool
	if tail < 0 {
		var ok1, ok2 bool
		left, ok1 = c.lineOf(0, d.Left+off)
		right, ok2 = c.lineOf(1, d.Right+off)
		have = ok1 && ok2
	}
	switch {
	case tail >= 0 && d.MovedTo > 0:
		dc.kind = diffMoved
		dc.title = "Moved · other document line " + count(d.MovedTo+tail)
	case tail < 0 && !(have && lowSimilarity(left, right)):
		dc.kind = diffChanged
	case side == 0:
		dc.kind = diffRemoved
	default:
		dc.kind = diffAdded
	}
	if have && tail < 0 && lowSimilarity(left, right) {
		dc.title = "Replacement with substantially different text"
	}
	if c.prefs.intraline && dc.kind == diffChanged && have {
		key := [2]int64{d.Left + off, d.Right + off}
		r, ok := c.pairs[key]
		if !ok {
			l16, r16 := utf16.Encode([]rune(left)), utf16.Encode([]rune(right))
			a, b := intralineRanges(l16, r16)
			r = [2][][2]int64{a, b}
			if len(c.pairs) >= 256 {
				c.pairs = map[[2]int64][2][][2]int64{}
			}
			c.pairs[key] = r
		}
		dc.chars = r[side]
	}
	return dc
}

// lineOf is a pane's line when its page holds it.
func (c *comparison) lineOf(side int, n int64) (string, bool) {
	d := c.doc(side)
	if d == nil {
		return "", false
	}
	return d.Line(n)
}

// lowSimilarity is isLowSimilarityReplacement: one trimmed side under 30%
// of the other's length, the longer at least 20 characters.
func lowSimilarity(a, b string) bool {
	x, y := u16len(strings.TrimSpace(a)), u16len(strings.TrimSpace(b))
	larger := max(x, y)
	return larger >= 20 && min(x, y)*10 < larger*3
}

// highlightLine marks the caret's line and asks for its counterpart.
func (c *comparison) highlightLine(side int) {
	d := c.doc(side)
	if d == nil {
		return
	}
	line := d.Caret.Line
	j := c.job
	if c.hl != nil && c.hl.side == side && c.hl.lines[side] == line && c.hl.job == j {
		return
	}
	h := &cmpHighlight{side: side, job: j}
	h.lines[side], h.lines[1-side] = line, -1
	c.hl = h
	c.e.invalidate()
	if j == nil || j.status == nil || line >= j.status.lines(side) {
		return
	}
	var res locateResult
	c.request(j, CompareRequest{Action: "locate", Side: sideNames[side], Line: line, End: line, Limit: 1}, &res, func(err error) {
		if err != nil || c.hl != h || !res.Aligned {
			return
		}
		if len(res.Differences) > 0 {
			df := res.Differences[0]
			rel := line - df.at(side)
			if rel >= df.count(1-side) && rel < df.count(side) {
				return
			}
		}
		h.lines[1-side] = res.PeerLine
		c.e.invalidate()
	})
}

// ---- Scrolling together ----

// tick runs as the panes paint: a pane that moved by itself (a gesture)
// takes the other one along (Sync scroll), asks for the differences now in
// view, and moves the map's box.
func (c *comparison) tick() {
	if c.disposed {
		return
	}
	for side := 0; side < 2; side++ {
		v := c.view(side)
		if v.Doc == nil {
			continue
		}
		l, f := v.topLine()
		at := float64(l) + f
		if at == c.tops[side] {
			continue
		}
		c.tops[side] = at
		if c.expect[side] >= 0 && math.Abs(c.expect[side]-at) < 0.01 {
			c.expect[side] = -1
			if !c.coversViewport(side) {
				c.queueLocate(side, false)
			}
			continue
		}
		c.expect[side] = -1
		c.gesture = side
		c.cmap.follow(side)
		if c.prefs.sync && c.syncing == 0 {
			c.syncFrom(side)
		}
		if c.job != nil && c.job.status != nil && !c.coversViewport(side) {
			c.queueLocate(side, c.prefs.sync)
		}
	}
	if c.prefs.hsync && !c.e.wordWrap && c.gesture >= 0 {
		own, peer := c.view(c.gesture), c.view(1-c.gesture)
		if own.Doc != nil && peer.Doc != nil && peer.Doc.ScrollX != own.Doc.ScrollX {
			peer.Doc.ScrollX = own.Doc.ScrollX
			peer.clampScroll()
		}
	}
}

// syncFrom moves the other pane to the line that matches side's top
// (syncFromCache): from the locate's mapping and the differences above.
func (c *comparison) syncFrom(side int) {
	if !c.prefs.sync {
		return
	}
	// Aligned panes have the same rows: the other side takes the same offset.
	if own, peer := c.view(side), c.view(1-side); own.aligned() && peer.aligned() && own.Doc != nil && peer.Doc != nil {
		if own.Wrap && (peer.Align.top != own.Align.top || peer.Align.px != own.Align.px) {
			peer.Align.top, peer.Align.px = own.Align.top, own.Align.px
			l, f := peer.topLine()
			c.expect[1-side] = float64(l) + f
			c.e.invalidate()
			return
		}
		if !own.Wrap && peer.Doc.ScrollY != own.Doc.ScrollY {
			peer.Doc.ScrollY = own.Doc.ScrollY
			peer.clampScroll()
			l, f := peer.topLine()
			c.expect[1-side] = float64(l) + f
			c.e.invalidate()
		}
		return
	}
	if !c.coversViewport(side) {
		return
	}
	j := c.job
	top, frac := c.view(side).topLine()
	if top >= j.status.lines(side) {
		return
	}
	peer := 1 - side
	m := c.mapping[side]
	line := m.peerLine + top - m.top
	for _, d := range c.ranges[side] {
		start := d.at(side)
		if start > top {
			break
		}
		rel, cnt, pc := top-start, d.count(side), d.count(peer)
		if rel < cnt {
			line = d.at(peer) + min(rel, max(0, pc-1))
		} else {
			line = d.at(peer) + pc + rel - cnt
		}
	}
	line = max(0, min(line, c.total(peer)-1))
	pt, pf := c.view(peer).topLine()
	if pt == line && math.Abs(pf-frac) < 0.03 {
		return
	}
	c.goLine(peer, line, frac)
}

// goLine moves a pane by code (not a gesture).
func (c *comparison) goLine(side int, line int64, frac float64) {
	v := c.view(side)
	if v.Doc == nil {
		return
	}
	v.goLine(line, frac)
	l, f := v.topLine()
	c.expect[side] = float64(l) + f
	c.e.invalidate()
}

// ---- Previous and Next ----

func (c *comparison) difference(step int) {
	c.differenceTo(step, "")
}

// differenceTo shows a difference: step ±1 from the selected one, or
// "first" or "last" (differenceIndex).
func (c *comparison) differenceTo(step int, end string) {
	j := c.job
	if j == nil || j.status == nil || j.status.Count == 0 {
		return
	}
	n := j.status.Count
	var index int64
	switch {
	case end == "first":
		index = 0
	case end == "last":
		index = n - 1
	case c.selected < 0:
		if step > 0 {
			index = 0
		} else {
			index = n - 1
		}
	case c.prefs.wrapNav:
		index = (int64(c.selected) + int64(step) + n) % n
	default:
		index = max(0, min(n-1, int64(c.selected)+int64(step)))
		if index == int64(c.selected) {
			return
		}
	}
	c.getDifference(j, index, func(d Diff) {
		for side := 0; side < 2; side++ {
			c.goLine(side, d.at(side), 0)
		}
		c.cmap.reveal(c.e.side)
		c.selected = int(index)
		c.setSummary("Difference " + count(index+1) + " of " + count(n) + " · " + count(d.LeftCount) + " left / " + count(d.RightCount) + " right lines.")
		for side := 0; side < 2; side++ {
			c.ranges[side] = []Diff{d}
			c.want[side] = nil
			c.queueLocate(side, false)
		}
		c.e.invalidate()
	})
}

func (c *comparison) getDifference(j *cmpJob, index int64, done func(Diff)) {
	start := index / comparePage * comparePage
	if p, ok := j.pages[start]; ok && index-start < int64(len(p)) {
		done(p[index-start])
		return
	}
	var res struct {
		Differences []Diff `json:"differences"`
	}
	c.request(j, CompareRequest{Action: "page", Start: start, Limit: comparePage}, &res, func(err error) {
		if err != nil {
			c.fail(j, err)
			return
		}
		if len(j.pages) > 3 {
			for k := range j.pages {
				delete(j.pages, k)
				break
			}
		}
		j.pages[start] = res.Differences
		if index-start < int64(len(res.Differences)) {
			done(res.Differences[index-start])
		}
	})
}

// key is Alt+PageUp / Alt+PageDown (Previous, Next) and with Ctrl the
// first and last difference.
func (c *comparison) key(e *ui.Event) bool {
	if e.Kind != ui.KeyDown || !e.Alt() || e.Shift() || (e.Key != ui.KeyPageUp && e.Key != ui.KeyPageDown) {
		return false
	}
	if c.prev.Disabled {
		return true
	}
	earlier := e.Key == ui.KeyPageUp
	switch {
	case e.Ctrl() && earlier:
		c.differenceTo(0, "first")
	case e.Ctrl():
		c.differenceTo(0, "last")
	case earlier:
		c.difference(-1)
	default:
		c.difference(1)
	}
	return true
}

// ---- Options ----

// openOptions is the Options dropdown (.nt-compare-settings-actions: 270 px,
// 5 px padding, the comparison's switches and the first and last difference).
func (c *comparison) openOptions() {
	x := c.e.x
	if x == nil || x.UI == nil {
		return
	}
	if c.optOv != nil {
		c.closeOptions()
		return
	}
	check := func(text string, on bool, f func(bool)) *ui.Checkbox {
		b := ui.NewCheckbox(text, on, f)
		b.Compact = true
		return b
	}
	p := &c.prefs
	hsync := check("Sync horizontal scroll", p.hsync, func(on bool) { p.hsync = on; c.setPref("compareHorizontalSync", on) })
	hsync.Disabled = c.e.wordWrap
	zoom := optSelect([]ui.Option{{Value: "-1", Text: "Individual lines"}, {Value: "-2", Text: "Compact (3 lines per pixel)"}, {Value: "-3", Text: "Dynamic fit (1 pixel marks)"},
		{Value: "0.5", Text: "1.5×"}, {Value: "1", Text: "2×"}, {Value: "2", Text: "3×"}, {Value: "4", Text: "5×"}}, strconv.FormatFloat(p.scale, 'f', -1, 64), 0, func(v string) {
		z, _ := strconv.ParseFloat(v, 64)
		line := c.cmap.top / c.cmap.pitch()
		p.scale = z
		c.setPref("compareMapZoom", z)
		c.cmap.data = nil
		c.cmap.setTop(line * c.cmap.pitch())
		c.e.invalidate()
	})
	zoom.FixedW = 0
	spaces := optSelect([]ui.Option{{Value: "", Text: "Exact"}, {Value: "changed", Text: "Ignore changed spaces"}, {Value: "all", Text: "Ignore all spaces"}}, p.spaces, 0, func(v string) {
		p.spaces = v
		c.compute()
	})
	spaces.FixedW = 0
	row := func(text string, s *ui.Select) *ui.Box {
		l := ui.Text(text, 11, ui.WeightNormal, ui.ToneText)
		return &ui.Box{Node: ui.Node{Children: []ui.Widget{l, s}}, Axis: ui.AxisRow, Gap: 4, Align: ui.AlignCenter}
	}
	btn := func(text, end string) *ui.Button {
		b := ui.NewButton(text, "", ui.BtnGhost, func() { c.closeOptions(); c.differenceTo(0, end) })
		b.Compact = true
		b.Disabled = c.prev.Disabled
		return b
	}
	body := &ui.Box{Node: ui.Node{Children: []ui.Widget{
		check("Sync scroll", p.sync, func(on bool) {
			p.sync = on
			if on {
				c.gesture = c.e.side
				c.want[c.gesture] = nil
				c.syncFrom(c.gesture)
				c.queueLocate(c.gesture, true)
			}
		}),
		hsync,
		check("Underline changes", p.underline, func(on bool) { p.underline = on; c.setPref("compareUnderline", on); c.e.invalidate() }),
		check("Highlight changed characters", p.intraline, func(on bool) { p.intraline = on; c.setPref("compareIntralineHighlight", on); c.e.invalidate() }),
		row("Map zoom", zoom),
		row("Whitespace", spaces),
		check("Show only differences", c.only, func(on bool) { c.setOnly(on) }),
		check("Show change map", p.showMap, func(on bool) { p.showMap = on; c.cmap.Hidden = !on; c.e.relayout() }),
		check("Wrap around differences", p.wrapNav, func(on bool) { p.wrapNav = on; c.setPref("compareWrapNavigation", on) }),
		check("Show comparison summary", p.showSummary, func(on bool) {
			p.showSummary = on
			c.sumRow.Hidden = !on
			c.setPref("compareShowSummary", on)
			c.e.relayout()
		}),
		btn("First difference", "first"),
		btn("Last difference", "last"),
	}}, Axis: ui.AxisColumn, Gap: 2, Align: ui.AlignStart}
	body.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 7, Padding: ui.Uniform(5)}
	}
	c.optBtn.Selected = true
	c.optOv = &ui.Overlay{Widget: body, Dismiss: c.closeOptions, Place: func(x *ui.Ctx, win ui.Rect) ui.Rect {
		b := c.optBtn.Bounds
		ms := ui.MeasureOf(x, body, ui.Size{W: 270, H: math.Inf(1)})
		left := math.Max(win.X+6, math.Min(b.X, win.Right()-276))
		return ui.Rect{X: left, Y: b.Bottom() + 2, W: 270, H: math.Min(ms.H, win.H*0.55)}
	}}
	x.UI.Open(c.optOv)
}

func (c *comparison) closeOptions() {
	if c.optOv != nil && c.e.x != nil && c.e.x.UI != nil {
		c.e.x.UI.CloseOverlay(c.optOv)
	}
	c.optOv = nil
	c.optBtn.Selected = false
}
