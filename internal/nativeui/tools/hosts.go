package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// The Hosts file page (hosts-editor.js): an Entries table and a Text view
// over one draft, its own undo history, find / replace, validation and the
// reviewed save through /api/local-tools/hosts (backup, revision check and
// Windows' approval stay in the engine).

func init() {
	app.Register("hosts", app.Page{
		Title:      "Hosts file",
		FullBleed:  true,
		Footer:     true,
		OwnHeading: true,
		Padding:    &ui.Insets{Top: 8, Right: 10, Bottom: 6, Left: 10},
		Build:      func(s *app.Shell) ui.Widget { return newHostsPage(envOf(s)) },
	})
}

type hostsSnapshot struct {
	Available bool     `json:"available"`
	Path      string   `json:"path"`
	Exists    bool     `json:"exists"`
	Content   string   `json:"content"`
	Revision  string   `json:"revision"`
	Encoding  string   `json:"encoding"`
	Newline   string   `json:"newline"`
	Editable  bool     `json:"editable"`
	Warnings  []string `json:"warnings"`
	Note      string   `json:"note"`
}

type hostsHistory struct {
	text       string
	start, end int
}

// hostsConf is localConfiguration.hosts plus the editor's ui state; the
// draft and its history stay for the session, never saved.
var hostsConf = struct {
	snapshot           *hostsSnapshot
	draft              string
	loading, attempted bool
	err                string
	operation          *localOperation
	token              int

	view, query, filter string
	page                int
	selected            map[int]bool
	undo, redo          []hostsHistory
	last                *string
	issues, wrap        bool
	findOpen            bool
	find, replace       string
	matchCase, whole    bool
	typingAt            time.Time
	doc                 *hostsDoc
	docFor              string
}{view: "entries", filter: "all", selected: map[int]bool{}}

const hostsPageSize = 100

func hostsDoc0() *hostsDoc {
	if hostsConf.doc == nil || hostsConf.docFor != hostsConf.draft {
		hostsConf.doc, hostsConf.docFor = hostsParse(hostsConf.draft), hostsConf.draft
	}
	return hostsConf.doc
}

func hostsDirty() bool {
	s := hostsConf.snapshot
	return s != nil && hostsNormalize(hostsConf.draft) != hostsNormalize(s.Content)
}

func hostsBusy() bool { return hostsConf.operation != nil && hostsConf.operation.Status == "running" }

func (h *hostsPage) editable() bool {
	return hostsConf.snapshot != nil && hostsConf.snapshot.Editable && !hostsConf.loading && !hostsBusy()
}

func smallBtn(text, icon, kind string, fn func()) *xbtn {
	b := newXbtn(text, icon, kind, 11, 9, 29, fn)
	b.Gap, b.IconSz = 6, 14
	return b
}

type hostsPage struct {
	ui.Box
	e      *env
	panel  *ui.Box
	review *xbtn
	reload *xbtn
	editor *ui.TextArea
	// controls that controls() keeps current
	draftStatus, counts, selCount, lineCount, findCount, pageSummary *ui.Label
	issueBtn, findBtn, undoBtn, redoBtn, addBtn                      *xbtn
	enableBtn, disableBtn, deleteBtn, prevBtn, nextBtn               *xbtn
	rows                                                             *ui.Box
	issuesBox                                                        *ui.Box
	selectPage                                                       *ui.Checkbox
	findField                                                        *ui.TextField
	replaceField                                                     *ui.TextField
	analyze                                                          func()
	online                                                           bool
}

func newHostsPage(e *env) ui.Widget {
	h := &hostsPage{e: e}
	h.Axis, h.Align, h.Gap = ui.AxisColumn, ui.AlignStretch, 8
	h.Grow = 1
	h.render()
	e.app.Jobs.Subscribe(func() {
		if on := e.app.Jobs.Online(); on != h.online {
			h.online = on
			h.render()
		}
	})
	return pageRoot(h)
}

// Event takes the page's shortcuts (Ctrl+S, Ctrl+F / Ctrl+H, F3, Ctrl+Z / Ctrl+Y).
func (h *hostsPage) Event(x *ui.Ctx, ev *ui.Event) bool {
	if ev.Kind != ui.KeyDown || hostsConf.snapshot == nil || !hostsConf.snapshot.Available {
		return h.Box.Event(x, ev)
	}
	if ev.Key == ui.Key(0x72) && hostsConf.view == "text" { // F3
		h.findNext(onOff(ev.Shift(), "-", "+") == "+")
		return true
	}
	if ev.Key == ui.KeyEscape && hostsConf.findOpen {
		h.toggleFind(nil)
		return true
	}
	if !ev.Ctrl() {
		return h.Box.Event(x, ev)
	}
	switch ev.Key {
	case ui.Key('S'):
		h.reviewSave()
		return true
	case ui.Key('F'):
		h.toggleFind(h.findField)
		return true
	case ui.Key('H'):
		h.toggleFind(h.replaceField)
		return true
	case ui.KeyZ, ui.KeyY:
		if ev.Key == ui.KeyY || ev.Shift() {
			h.travel("redo")
		} else {
			h.travel("undo")
		}
		return true
	}
	return h.Box.Event(x, ev)
}

// localTabs is localViewTabs / the Local network tab row; active is a
// local tool or "hosts".
func localTabs(e *env, active string) ui.Widget {
	row := ui.HBox(4)
	mk := func(text, icon string, sel bool, fn func()) *xbtn {
		b := newXbtn(text, icon, "tab", 13, 12, 36, fn)
		b.Weight, b.Gap, b.IconSz, b.R = ui.WeightMedium, 8, 17, 7
		b.Selected = sel
		return b
	}
	for _, t := range localTools {
		t := t
		row.Children = append(row.Children, mk(diagTools[t].Name, diagTools[t].Icon, t == active, func() {
			e.app.State.Set("localTab", t)
			e.navigate("local")
		}))
	}
	row.Children = append(row.Children, mk("Hosts file", "file", active == "hosts", func() { e.navigate("hosts") }))
	row.Wrap = true
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Bottom: 6}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return row
}

func (h *hostsPage) render() {
	e := h.e
	cur := hostsConf
	if cur.last != nil && *cur.last != cur.draft {
		hostsConf.undo, hostsConf.redo = nil, nil
		hostsConf.selected = map[int]bool{}
	}
	d := cur.draft
	hostsConf.last = &d
	online := e.app.Jobs.Online()
	h.online = online
	snap := cur.snapshot
	ready := snap != nil && snap.Available

	top := (&diagPage{e: e, tool: "hosts"}).headRow()
	h.reload = smallBtn("Reload", "refresh", "ghost", func() { h.load(false) })
	h.reload.Disabled = !online || cur.loading || hostsBusy()
	h.review = smallBtn("Review and save", "save", "primary", func() { h.reviewSave() })
	h.review.Disabled = true
	title := ui.VBox(2, ui.Text("Hosts file editor", 13, ui.WeightBold, ui.ToneText),
		&ui.Label{Text: "Manage local hostname mappings and review changes before saving.", Size: 10, Tone: ui.ToneMuted})
	title.Grow = 1
	bar := ui.HBox(6, title, h.reload, h.review)
	bar.Align = ui.AlignCenter
	bar.Style.Padding = ui.Sym(10, 12)

	h.panel = ui.VBox(0)
	h.panel.Align = ui.AlignStretch
	h.panel.Grow = 1
	h.panel.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	h.panel.Children = []ui.Widget{bar}
	if st := localStatus(e, cur.operation, cur.err); st != nil {
		b := ui.VBox(0, st)
		b.Align = ui.AlignStretch
		b.Style.Padding = ui.Insets{Left: 9, Right: 9, Bottom: 8}
		h.panel.Children = append(h.panel.Children, b)
	}
	if !ready {
		var body ui.Widget
		switch {
		case snap != nil:
			body = notice("info", "info", "", orText(snap.Note, "Hosts file editing is unavailable."))
		case cur.loading:
			body = emptyState("file", "Reading the hosts file", "The existing file will appear here.", false)
		case online:
			body = emptyState("file", "Hosts file has not been loaded", "Select Reload to read this computer's hosts file.", false)
		default:
			body = emptyState("file", "Open the Windows application", "Hosts file editing is available in the Windows application.", false)
		}
		sb := ui.VBox(0, body)
		sb.Align = ui.AlignStretch
		sb.Style.Padding = ui.Sym(12, 12)
		h.panel.Children = append(h.panel.Children, sb)
	} else {
		h.buildEditor(snap)
	}
	h.Children = []ui.Widget{top, localTabs(e, "hosts"), h.panel}
	if ready {
		hostsDoc0()
		h.renderRows()
		h.renderIssues()
		h.controls()
		h.updateFindCount()
	}
	if online && snap == nil && !cur.loading && !cur.attempted {
		h.load(false)
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func lineBorder(top bool) func(x *ui.Ctx) ui.Style {
	return func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(top, false, !top, false)}
	}
}

func (h *hostsPage) buildEditor(snap *hostsSnapshot) {
	e := h.e
	path := &ui.Label{Text: snap.Path, Size: 10, Mono: true, Tone: ui.ToneText, Wrap: true}
	path.Shrink = true
	cp := newXbtn("", "copy", "iconbtn", 10, 4, 24, func() { e.copyText(snap.Path) })
	cp.IconOnly, cp.IconSz, cp.Label = true, 14, "Copy hosts file path"
	h.draftStatus = &ui.Label{Size: 10, Weight: ui.WeightBold, Tone: ui.ToneText}
	right := ui.HBox(6, &ui.Label{Text: orText(snap.Encoding, "Text"), Size: 10, Tone: ui.ToneMuted}, &ui.Label{Text: snap.Newline, Size: 10, Tone: ui.ToneMuted}, h.draftStatus)
	left := ui.HBox(4, path, cp)
	left.Align, left.Grow, left.Shrink = ui.AlignCenter, 1, true
	meta := ui.HBox(7, left, right)
	meta.Align = ui.AlignCenter
	meta.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(7, 12), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, true, false)}
	}
	kids := []ui.Widget{meta}
	if snap.Note != "" {
		n := ui.VBox(0, helpLine(snap.Note))
		n.Style.Padding = ui.Sym(6, 12)
		kids = append(kids, n)
	}

	// .he-toolbar
	seg := ui.HBox(2)
	for _, v := range [][2]string{{"entries", "Entries"}, {"text", "Text"}} {
		v := v
		b := newXbtn(v[1], "", "ghost", 11, 10, 24, func() { hostsConf.view = v[0]; h.render() })
		b.Weight, b.R = ui.WeightNormal, 5
		b.Kind = "seg"
		b.Selected = hostsConf.view == v[0]
		seg.Children = append(seg.Children, b)
	}
	seg.Style.Padding = ui.Uniform(2)
	seg.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(2), Border: x.Theme.Border, BorderW: 1, Radius: 7}
	}
	h.addBtn = smallBtn("Add entry", "", "ghost", func() { h.entryDialog(0) })
	h.undoBtn = smallBtn("Undo", "", "ghost", func() { h.travel("undo") })
	h.redoBtn = smallBtn("Redo", "", "ghost", func() { h.travel("redo") })
	h.findBtn = smallBtn("Find / replace", "", "ghost", func() { h.toggleFind(h.findField) })
	h.findBtn.Label = "Find and replace in the text (Ctrl+F, Ctrl+H). Press again to close."
	h.findBtn.Selected = hostsConf.view == "text" && hostsConf.findOpen
	var more *xbtn
	more = smallBtn("More", "", "ghost", func() { h.moreMenu(more) })
	h.issueBtn = smallBtn("Validation", "", "ghost", func() {
		hostsConf.issues = !hostsConf.issues
		h.render()
	})
	h.issueBtn.Selected = hostsConf.issues
	h.counts = &ui.Label{Size: 10, Tone: ui.ToneMuted}
	tb := ui.HBox(5, seg, h.addBtn, h.undoBtn, h.redoBtn, h.findBtn, more, h.issueBtn, ui.Spacer(), h.counts)
	tb.Align, tb.Wrap = ui.AlignCenter, false
	tb.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(8, 10), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	kids = append(kids, tb)

	h.issuesBox = ui.VBox(0)
	h.issuesBox.Align = ui.AlignStretch
	h.issuesBox.Hidden = !hostsConf.issues
	h.issuesBox.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(7, 10), Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	issueScroll := ui.NewScroll(h.issuesBox)
	issueScroll.MaxH, issueScroll.Grow = 155, 0
	issueScroll.Hidden = !hostsConf.issues
	kids = append(kids, issueScroll)

	if hostsConf.view == "entries" {
		kids = append(kids, h.entryControls(), h.entriesView())
	} else {
		if hostsConf.findOpen {
			kids = append(kids, h.findPanel())
		}
		kids = append(kids, h.textView())
	}
	h.lineCount = &ui.Label{Size: 10, Tone: ui.ToneMuted}
	help := ui.HBox(10, h.lineCount, ui.Spacer(), &ui.Label{Text: "Drafts and undo history stay in this session. Changes take effect after Review and save.", Size: 10, Tone: ui.ToneMuted, Wrap: true})
	help.Align = ui.AlignCenter
	help.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(8, 14), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	kids = append(kids, help)
	h.panel.Children = append(h.panel.Children, kids...)
}

func (h *hostsPage) entryControls() ui.Widget {
	search := ui.NewTextField("Search IP, hostname, alias or comment", func(v string) {
		hostsConf.query, hostsConf.page = v, 0
		h.renderRows()
	})
	search.Clear, search.Height, search.FontSize = true, 32, 11
	search.Label = "Filter hosts entries"
	search.SetValue(hostsConf.query)
	search.Grow, search.MinW, search.Shrink = 1, 120, true
	filter := ui.NewSelect([]ui.Option{{Value: "all", Text: "All entries"}, {Value: "enabled", Text: "Enabled"}, {Value: "disabled", Text: "Disabled"}, {Value: "issues", Text: "With validation issues"}},
		hostsConf.filter, func(v string) { hostsConf.filter, hostsConf.page = v, 0; h.renderRows() })
	filter.Small, filter.MaxW, filter.MinW = true, 170, 170
	filter.Label = "Entry status filter"
	h.selCount = &ui.Label{Size: 10, Tone: ui.ToneFaint}
	h.enableBtn = smallBtn("Enable selected", "", "ghost", func() { h.toggleSelected(true) })
	h.disableBtn = smallBtn("Disable selected", "", "ghost", func() { h.toggleSelected(false) })
	h.deleteBtn = smallBtn("Delete selected", "", "ghost", func() {
		h.confirmDraft("Delete selected entries", hostsRemove(hostsConf.draft, hostsConf.selected))
	})
	row := ui.HBox(6, search, filter, h.selCount, h.enableBtn, h.disableBtn, h.deleteBtn)
	row.Align, row.Wrap = ui.AlignCenter, false
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(8, 10), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return row
}

func (h *hostsPage) toggleSelected(on bool) {
	t, err := hostsToggle(hostsConf.draft, hostsConf.selected, on)
	if err != nil {
		h.e.toast(err.Error(), "error")
		return
	}
	h.setDraft(t, false)
}

// heCols is .he-table's widths: 32, 62, 180, two shares, 46, 107.
var heCols = []float64{32, 62, 180, -1.4, -1, 46, 107}

func heRow(cells []ui.Widget, header bool) *heRowW {
	r := &heRowW{header: header}
	r.Children = cells
	return r
}

// heRowW lays a table row out in heCols (table-layout:fixed, min 760 px).
type heRowW struct {
	ui.Node
	header bool
	tone   string // "bad", "warn" or ""
	widths []float64
	onDbl  func()
}

func (r *heRowW) cols(w float64) []float64 {
	w = maxf(w, 760)
	fixed, shares := 0.0, 0.0
	for _, c := range heCols {
		if c > 0 {
			fixed += c
		} else {
			shares -= c
		}
	}
	out := make([]float64, len(heCols))
	for i, c := range heCols {
		if c > 0 {
			out[i] = c
		} else {
			out[i] = (w - fixed) * -c / shares
		}
	}
	return out
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func (r *heRowW) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	cw := r.cols(a.W)
	hgt := 0.0
	for i, c := range r.Children {
		s := c.Measure(x, ui.Size{W: cw[i] - 16, H: a.H})
		hgt = maxf(hgt, s.H)
	}
	return ui.Size{W: maxf(a.W, 760), H: hgt + 14 + 1}
}

func (r *heRowW) Layout(x *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	cw := r.cols(b.W)
	px := b.X
	for i, c := range r.Children {
		s := c.Measure(x, ui.Size{W: cw[i] - 16, H: b.H})
		c.Layout(x, ui.Rect{X: px + 8, Y: b.Y + 7, W: cw[i] - 16, H: minf(s.H, b.H-14)})
		px += cw[i]
	}
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func (r *heRowW) Paint(x *ui.Ctx, c ui.Canvas) {
	if r.header {
		c.FillRect(r.Bounds, x.Theme.Panel2)
	}
	c.FillRect(ui.Rect{X: r.Bounds.X, Y: r.Bounds.Bottom() - 1, W: r.Bounds.W, H: 1}, x.Theme.Line)
	for _, ch := range r.Children {
		ch.Paint(x, c)
	}
}

func (r *heRowW) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseDown && e.Clicks == 2 && r.onDbl != nil {
		r.onDbl()
		return true
	}
	return false
}

func (h *hostsPage) entriesView() ui.Widget {
	head := []ui.Widget{}
	h.selectPage = ui.NewCheckbox("", false, func(on bool) {
		for _, row := range h.pageRows() {
			if on {
				hostsConf.selected[row.line] = true
			} else {
				delete(hostsConf.selected, row.line)
			}
		}
		h.renderRows()
	})
	h.selectPage.Compact = true
	h.selectPage.Label = "Select entries on this page"
	head = append(head, h.selectPage)
	for _, t := range []string{"Enabled", "IP address", "Hostnames / aliases", "Comment", "Line", "Actions"} {
		head = append(head, &ui.Label{Text: t, Size: 10, Weight: ui.WeightBold, Tone: ui.ToneMuted})
	}
	h.rows = ui.VBox(0)
	h.rows.Align = ui.AlignStretch
	sc := ui.NewScroll(h.rows)
	sc.Grow = 1
	h.pageSummary = &ui.Label{Size: 10, Tone: ui.ToneMuted}
	h.prevBtn = smallBtn("Previous", "", "ghost", func() {
		if hostsConf.page > 0 {
			hostsConf.page--
		}
		h.renderRows()
	})
	h.nextBtn = smallBtn("Next", "", "ghost", func() { hostsConf.page++; h.renderRows() })
	pag := ui.HBox(6, h.pageSummary, ui.Spacer(),
		smallBtn("Select all matches", "", "ghost", func() {
			for _, r := range h.filtered() {
				hostsConf.selected[r.line] = true
			}
			h.renderRows()
		}),
		smallBtn("Clear selection", "", "ghost", func() { hostsConf.selected = map[int]bool{}; h.renderRows() }),
		h.prevBtn, h.nextBtn)
	pag.Align, pag.Wrap = ui.AlignCenter, false
	pag.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(7, 10), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	box := ui.VBox(0, heRow(head, true), sc, pag)
	box.Align, box.Grow = ui.AlignStretch, 1
	return box
}

func (h *hostsPage) filtered() []*hostsRow {
	d := hostsDoc0()
	term := strings.ToLower(hostsConf.query)
	var out []*hostsRow
	for _, r := range d.rows {
		switch hostsConf.filter {
		case "enabled":
			if !r.enabled {
				continue
			}
		case "disabled":
			if r.enabled {
				continue
			}
		case "issues":
			if !d.related[r.line] {
				continue
			}
		}
		if term != "" && !strings.Contains(strings.ToLower(strings.Join(append(append([]string{r.address}, r.hosts...), r.comment), " ")), term) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (h *hostsPage) pageRows() []*hostsRow {
	rows := h.filtered()
	from := hostsConf.page * hostsPageSize
	if from > len(rows) {
		return nil
	}
	return rows[from:min(len(rows), from+hostsPageSize)]
}

func (h *hostsPage) renderRows() {
	if h.rows == nil {
		return
	}
	rows := h.filtered()
	pages := max(1, (len(rows)+hostsPageSize-1)/hostsPageSize)
	hostsConf.page = min(hostsConf.page, pages-1)
	d := hostsDoc0()
	allowed := h.editable()
	var kids []ui.Widget
	for _, r := range h.pageRows() {
		r := r
		sel := ui.NewCheckbox("", hostsConf.selected[r.line], func(on bool) {
			if on {
				hostsConf.selected[r.line] = true
			} else {
				delete(hostsConf.selected, r.line)
			}
			h.controls()
		})
		sel.Compact, sel.Label = true, "Select line "+itoa(r.line)
		en := ui.NewCheckbox("", r.enabled, func(on bool) {
			t, err := hostsToggle(hostsConf.draft, map[int]bool{r.line: true}, on)
			if err != nil {
				h.e.toast(err.Error(), "error")
				return
			}
			h.setDraft(t, false)
		})
		en.Compact, en.Label = true, "Enable mapping on line "+itoa(r.line)
		en.Disabled = !allowed || !r.valid
		sub := "IPv" + itoa(r.family)
		addrTone := ui.ToneText
		subTone := ui.ToneMuted
		switch {
		case !r.valid:
			sub, addrTone = "Invalid mapping", ui.ToneBad
		case d.related[r.line]:
			sub, subTone = "Review validation", ui.ToneWarn
		}
		addr := ui.VBox(3, &ui.Label{Text: orText(r.address, "Invalid entry"), Size: 11, Mono: true, Tone: addrTone, Wrap: true}, &ui.Label{Text: sub, Size: 9, Tone: subTone})
		names := newXbtn(orText(strings.Join(r.hosts, " "), "Correct this entry"), "", "link", 11, 0, 17, func() { h.entryDialog(r.line) })
		names.Weight = ui.WeightNormal
		names.Disabled = !allowed
		edit := newXbtn("Edit", "", "ghost", 10, 6, 25, func() { h.entryDialog(r.line) })
		edit.Disabled = !allowed
		text := newXbtn("Text", "", "ghost", 10, 6, 25, func() { h.jump(r.line) })
		row := heRow([]ui.Widget{sel, en, addr, names, &ui.Label{Text: r.comment, Size: 11, Tone: ui.ToneText, Wrap: true},
			&ui.Label{Text: itoa(r.line), Size: 11, Tone: ui.ToneText}, ui.HBox(4, edit, text)}, false)
		row.onDbl = func() { h.entryDialog(r.line) }
		kids = append(kids, row)
	}
	if len(kids) == 0 {
		msg := "No mappings yet. Add an entry or use the Text view."
		if len(d.rows) > 0 {
			msg = "No entries match this filter."
		}
		l := &ui.Label{Text: msg, Size: 11, Tone: ui.ToneMuted}
		b := ui.VBox(0, l)
		b.Align = ui.AlignCenter
		b.Style.Padding = ui.Uniform(25)
		kids = []ui.Widget{b}
	}
	h.rows.Children = kids
	if len(rows) > 0 {
		h.pageSummary.Text = itoa(hostsConf.page*hostsPageSize+1) + "-" + itoa(min((hostsConf.page+1)*hostsPageSize, len(rows))) + " of " + groupThousands(len(rows)) + " entries"
	} else {
		h.pageSummary.Text = "0 entries"
	}
	h.prevBtn.Disabled = hostsConf.page == 0
	h.nextBtn.Disabled = hostsConf.page >= pages-1
	h.controls()
}

func (h *hostsPage) textView() ui.Widget {
	wrap := ui.NewCheckbox("Word wrap", hostsConf.wrap, func(on bool) { hostsConf.wrap = on; h.render() })
	wrap.Compact, wrap.FontSize = true, 11
	tools := ui.HBox(10, smallBtn("Go to line", "", "ghost", func() { h.gotoDialog() }), wrap, ui.Spacer(),
		&ui.Label{Text: "Ctrl+F find · Ctrl+H replace · Ctrl+S review and save", Size: 10, Tone: ui.ToneFaint})
	tools.Align, tools.Wrap = ui.AlignCenter, false
	tools.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(5, 10), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	ed := ui.NewTextArea("", func(v string) { h.setDraft(v, true) })
	ed.Mono, ed.FontSize, ed.Flat = true, 12, true
	ed.NoWrap, ed.Gutter = !hostsConf.wrap, !hostsConf.wrap
	ed.Label = "Hosts file source text"
	ed.ReadOnly = !h.editable()
	ed.SetValue(hostsConf.draft)
	ed.Select(0, 0)
	ed.KeyHook = func(x *ui.Ctx, ev *ui.Event) bool {
		if ev.Ctrl() && (ev.Key == ui.KeyZ || ev.Key == ui.KeyY) {
			if ev.Key == ui.KeyY || ev.Shift() {
				h.travel("redo")
			} else {
				h.travel("undo")
			}
			return true
		}
		return false
	}
	ed.Grow = 1
	h.editor = ed
	box := ui.VBox(0, tools, ed)
	box.Align, box.Grow = ui.AlignStretch, 1
	return box
}

func (h *hostsPage) findPanel() ui.Widget {
	h.findField = ui.NewTextField("Find text", func(v string) { hostsConf.find = v; h.updateFindCount() })
	h.findField.SetValue(hostsConf.find)
	h.findField.OnEnter = func() { h.findNext(true) }
	h.replaceField = ui.NewTextField("", func(v string) { hostsConf.replace = v; h.updateFindCount() })
	h.replaceField.SetValue(hostsConf.replace)
	for _, f := range []*ui.TextField{h.findField, h.replaceField} {
		f.Height, f.FontSize = 31, 11
	}
	lbl := func(t string, w ui.Widget) *ui.Box {
		b := ui.VBox(3, &ui.Label{Text: t, Size: 10, Tone: ui.ToneMuted}, w)
		b.Align, b.Grow, b.MinW, b.Shrink = ui.AlignStretch, 1, 120, true
		return b
	}
	mc := ui.NewCheckbox("Match case", hostsConf.matchCase, func(on bool) { hostsConf.matchCase = on; h.updateFindCount() })
	wh := ui.NewCheckbox("Whole hostname", hostsConf.whole, func(on bool) { hostsConf.whole = on; h.updateFindCount() })
	mc.Compact, wh.Compact = true, true
	mc.FontSize, wh.FontSize = 11, 11
	h.findCount = &ui.Label{Size: 10, Tone: ui.ToneFaint}
	rep := smallBtn("Replace", "", "ghost", func() { h.replaceText(true) })
	all := smallBtn("Replace all", "", "ghost", func() { h.replaceText(false) })
	rep.Disabled, all.Disabled = !h.editable(), !h.editable()
	row := ui.HBox(7, lbl("Find", h.findField), lbl("Replace with", h.replaceField), mc, wh,
		smallBtn("Next", "", "ghost", func() { h.findNext(true) }), smallBtn("Previous", "", "ghost", func() { h.findNext(false) }), rep, all, h.findCount)
	row.Align, row.Wrap = ui.AlignEnd, false
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(8, 10), Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return row
}

func (h *hostsPage) renderIssues() {
	if h.issuesBox == nil || !hostsConf.issues {
		return
	}
	d := hostsDoc0()
	var kids []ui.Widget
	for _, is := range d.issues {
		is := is
		tone := ui.ToneWarn
		if is.severity == "error" {
			tone = ui.ToneBad
		}
		b := newXbtn("Line "+itoa(is.line)+" "+is.message, "", "issue", 11, 5, 24, func() { h.jump(is.line) })
		b.Weight = ui.WeightNormal
		b.Muted = tone == ui.ToneWarn
		if tone == ui.ToneBad {
			b.Kind = "issue-bad"
		}
		kids = append(kids, b)
	}
	if len(kids) == 0 {
		kids = []ui.Widget{helpLine("No validation issues.")}
	} else if d.errors+d.warnings > len(d.issues) {
		kids = append(kids, helpLine("Showing the first 200 issues."))
	}
	h.issuesBox.Children = kids
}

// controls is controls(): the buttons and counts that follow the draft.
func (h *hostsPage) controls() {
	if h.draftStatus == nil {
		return
	}
	dirty, allowed := hostsDirty(), h.editable()
	checked := hostsConf.doc
	if hostsConf.docFor != hostsConf.draft {
		checked = nil
	}
	h.review.Disabled = !h.e.app.Jobs.Online() || !allowed || !dirty || checked == nil || checked.errors > 0
	h.draftStatus.Text = onOff(dirty, "Unsaved changes", "Saved")
	if h.editor != nil {
		h.editor.ReadOnly = !allowed
	}
	h.addBtn.Disabled = !allowed
	for _, b := range []*xbtn{h.enableBtn, h.disableBtn, h.deleteBtn} {
		if b != nil {
			b.Disabled = !allowed || len(hostsConf.selected) == 0
		}
	}
	h.undoBtn.Disabled = !allowed || len(hostsConf.undo) == 0
	h.redoBtn.Disabled = !allowed || len(hostsConf.redo) == 0
	if h.selCount != nil {
		h.selCount.Text = ""
		if n := len(hostsConf.selected); n > 0 {
			h.selCount.Text = itoa(n) + " selected"
		}
	}
	if checked != nil {
		h.counts.Text = groupThousands(checked.enabled) + " enabled · " + groupThousands(checked.disabled) + " disabled"
		h.issueBtn.Text = itoa(checked.errors) + " errors · " + itoa(checked.warnings) + " warnings"
		h.issueBtn.Kind = onOff(checked.errors > 0, "ghost-bad", "ghost")
		h.lineCount.Text = groupThousands(len(checked.lines)) + " lines"
	} else {
		h.counts.Text = "Checking entries…"
		h.issueBtn.Text = "Checking…"
		h.lineCount.Text = groupThousands(len(strings.Split(hostsNormalize(hostsConf.draft), "\n"))) + " lines"
	}
	if h.selectPage != nil {
		shown := h.pageRows()
		chosen := 0
		for _, r := range shown {
			if hostsConf.selected[r.line] {
				chosen++
			}
		}
		h.selectPage.Checked = len(shown) > 0 && chosen == len(shown)
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (h *hostsPage) capture() hostsHistory {
	s := hostsHistory{text: hostsConf.draft}
	if h.editor != nil && hostsConf.view == "text" {
		s.start, s.end = h.editor.SelectionRange()
	}
	return s
}

func trimHostsHistory(stack []hostsHistory) []hostsHistory {
	total := 0
	for _, s := range stack {
		total += len(s.text) * 2
	}
	for len(stack) > 1 && (len(stack) > 100 || total > 16*1024*1024) {
		total -= len(stack[0].text) * 2
		stack = stack[1:]
	}
	return stack
}

// setDraft is setDraft(text, {typing}).
func (h *hostsPage) setDraft(text string, typing bool) {
	if !h.editable() {
		return
	}
	text = hostsNormalize(text)
	if text == hostsConf.draft {
		return
	}
	now := time.Now()
	if !typing || now.Sub(hostsConf.typingAt) > 700*time.Millisecond {
		hostsConf.undo = trimHostsHistory(append(hostsConf.undo, h.capture()))
	}
	if typing {
		hostsConf.typingAt = now
	} else {
		hostsConf.typingAt = time.Time{}
	}
	hostsConf.redo = nil
	hostsConf.draft = text
	hostsConf.err = ""
	d := text
	hostsConf.last = &d
	hostsConf.selected = map[int]bool{}
	if typing {
		h.controls()
		if h.analyze != nil {
			h.analyze()
		}
		h.analyze = h.e.after(180*time.Millisecond, func() {
			hostsDoc0()
			h.controls()
			h.renderIssues()
			h.updateFindCount()
		})
		return
	}
	hostsDoc0()
	h.render()
}

func (h *hostsPage) travel(dir string) {
	if !h.editable() {
		return
	}
	from, to := &hostsConf.undo, &hostsConf.redo
	if dir == "redo" {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	*to = trimHostsHistory(append(*to, h.capture()))
	entry := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	hostsConf.draft = entry.text
	d := entry.text
	hostsConf.last = &d
	hostsConf.typingAt = time.Time{}
	hostsConf.selected = map[int]bool{}
	h.render()
	if h.editor != nil && hostsConf.view == "text" {
		n := utf8.RuneCountInString(entry.text)
		h.editor.Select(min(entry.start, n), min(entry.end, n))
		lastCtx.Focus(h.editor)
	}
}

// jump shows a line selected in the Text view.
func (h *hostsPage) jump(line int) {
	hostsConf.view = "text"
	h.render()
	lines := hostsDoc0().lines
	line = max(1, min(len(lines), line))
	start := 0
	for _, l := range lines[:line-1] {
		start += utf8.RuneCountInString(l) + 1
	}
	if h.editor != nil {
		h.editor.Select(start, start+utf8.RuneCountInString(lines[line-1]))
		if lastCtx != nil {
			lastCtx.Focus(h.editor)
		}
	}
}

func (h *hostsPage) toggleFind(field *ui.TextField) {
	if hostsConf.view == "text" && hostsConf.findOpen {
		hostsConf.findOpen = false
		h.render()
		if h.editor != nil && lastCtx != nil {
			lastCtx.Focus(h.editor)
		}
		return
	}
	hostsConf.view, hostsConf.findOpen = "text", true
	want := field == h.replaceField && field != nil
	h.render()
	if lastCtx != nil {
		if want {
			lastCtx.Focus(h.replaceField)
		} else {
			lastCtx.Focus(h.findField)
		}
	}
}

func matchLabel(n int) string {
	return groupThousands(n) + onOff(n == 1, " match", " matches")
}

func (h *hostsPage) updateFindCount() {
	if h.findCount != nil && hostsConf.findOpen {
		h.findCount.Text = matchLabel(len(hostsMatches(hostsConf.draft, hostsConf.find, hostsConf.matchCase, hostsConf.whole)))
	}
}

func (h *hostsPage) findNext(forward bool) {
	if h.editor == nil {
		return
	}
	found := hostsMatches(hostsConf.draft, hostsConf.find, hostsConf.matchCase, hostsConf.whole)
	if h.findCount != nil {
		h.findCount.Text = matchLabel(len(found))
	}
	if len(found) == 0 {
		return
	}
	s, e := h.editor.SelectionRange()
	var m hostsMatch
	if forward {
		m = found[0]
		for _, f := range found {
			if f.start >= e {
				m = f
				break
			}
		}
	} else {
		m = found[len(found)-1]
		for i := len(found) - 1; i >= 0; i-- {
			if found[i].end <= s {
				m = found[i]
				break
			}
		}
	}
	h.editor.Select(m.start, m.end)
	if lastCtx != nil {
		lastCtx.Focus(h.editor)
	}
}

func (h *hostsPage) replaceText(one bool) {
	if !h.editable() || hostsConf.find == "" {
		return
	}
	if !one {
		t, n := hostsReplaceAll(hostsConf.draft, hostsConf.find, hostsConf.replace, hostsConf.matchCase, hostsConf.whole)
		h.setDraft(t, false)
		h.e.toast(matchLabel(n)+" replaced in the draft.", "info")
		return
	}
	found := hostsMatches(hostsConf.draft, hostsConf.find, hostsConf.matchCase, hostsConf.whole)
	if len(found) == 0 {
		return
	}
	s := 0
	if h.editor != nil {
		s, _ = h.editor.SelectionRange()
	}
	m := found[0]
	for _, f := range found {
		if f.start >= s {
			m = f
			break
		}
	}
	src := []rune(hostsConf.draft)
	text := string(src[:m.start]) + hostsConf.replace + string(src[m.end:])
	h.setDraft(text, false)
	if h.editor != nil {
		at := m.start + utf8.RuneCountInString(hostsConf.replace)
		h.editor.Select(at, at)
		lastCtx.Focus(h.editor)
	}
}

func (h *hostsPage) moreMenu(anchor *xbtn) {
	if lastCtx == nil {
		return
	}
	allowed, dirty := h.editable(), hostsDirty()
	sel := "all valid"
	if len(hostsConf.selected) > 0 {
		sel = "selected"
	}
	items := []ui.MenuItem{
		{Text: "Format entries", Disabled: !allowed, Action: func() { h.confirmDraft("Format "+sel+" entries", hostsFormat(hostsConf.draft, hostsConf.selected)) }},
		{Text: "Sort entry groups by hostname", Disabled: !allowed, Action: func() { h.confirmDraft("Sort contiguous entry groups", hostsSort(hostsConf.draft)) }},
		{Text: "Remove exact duplicates", Disabled: !allowed, Action: func() {
			t, n := hostsDeduplicate(hostsConf.draft)
			if n == 0 {
				h.e.toast("No exact active duplicates were found.", "info")
				return
			}
			h.confirmDraft("Remove "+itoa(n)+" exact duplicates", t)
		}},
		{Text: "Import / restore backup", Disabled: !allowed, Action: func() { h.importFile() }},
		{Text: "Export draft", Action: func() { h.export(false) }},
		{Text: "Export loaded copy", Action: func() { h.export(true) }},
		{Text: "Preview changes", Disabled: !dirty, Action: func() {
			var dlg *ui.Dialog
			dlg = ui.NewDialog("Preview hosts file changes", hostsPreview(hostsConf.snapshot.Content, hostsConf.draft), ui.NewButton("Close", "", ui.BtnGhost, func() { dlg.Close() }))
			dlg.Show(lastCtx)
		}},
		{Text: "Revert unsaved changes", Disabled: !allowed || !dirty, Action: func() { h.confirmDraft("Revert unsaved hosts edits", hostsConf.snapshot.Content) }},
	}
	ui.OpenMenu(lastCtx, anchor.Bounds, items, 230)
}

// hostsPreview is previewHTML(before, after).
func hostsPreview(before, after string) ui.Widget {
	d := hostsDiff(before, after)
	var parts []string
	for _, p := range []struct {
		mark  string
		lines []string
	}{{"-", d.removed}, {"+", d.added}} {
		for i, l := range p.lines {
			if i == 120 {
				parts = append(parts, p.mark+" … "+itoa(len(p.lines)-120)+" more lines")
				break
			}
			parts = append(parts, p.mark+" "+l)
		}
	}
	text := strings.Join(parts, "\n")
	if text == "" {
		text = "No text changes."
	}
	b := ui.VBox(8, helpLine("Changed region starts at line "+itoa(d.start)+". "+itoa(len(d.removed))+" original lines and "+itoa(len(d.added))+" draft lines. Unchanged surrounding lines are omitted."), diffBlock(text))
	b.Align = ui.AlignStretch
	return b
}

func diffBlock(text string) ui.Widget {
	l := &ui.Label{Text: text, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.6}
	b := ui.VBox(0, l)
	b.Align = ui.AlignStretch
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(10), Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 6}
	}
	sc := ui.NewScroll(b)
	sc.MaxH, sc.Grow = 340, 0
	return sc
}

func (h *hostsPage) confirmDraft(title, text string) {
	if text == hostsConf.draft {
		h.e.toast("No draft changes are needed.", "info")
		return
	}
	base := hostsConf.draft
	var dlg *ui.Dialog
	body := ui.VBox(8, hostsPreview(base, text), helpLine("Apply this change to the draft? Undo remains available."))
	body.Align = ui.AlignStretch
	dlg = ui.NewDialog(title, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }),
		ui.NewButton("Update draft", "", ui.BtnPrimary, func() {
			if !h.editable() {
				return
			}
			if base != hostsConf.draft {
				h.e.toast("The draft changed. Review the operation again.", "error")
				return
			}
			dlg.Close()
			h.setDraft(text, false)
		}))
	dlg.Show(lastCtx)
}

// entryDialog is the Add / Edit hosts entry form; line 0 adds.
func (h *hostsPage) entryDialog(line int) {
	if !h.editable() {
		return
	}
	row := hostsDoc0().row(line)
	entry := hostsEntry{enabled: true}
	if row != nil {
		entry = hostsEntry{row.address, row.hosts, row.comment, row.enabled, row.indent}
	} else {
		line = 0
	}
	base := hostsConf.draft
	addr := ui.NewTextField("192.168.1.10 or 2001:db8::10", nil)
	addr.SetValue(entry.address)
	names := ui.NewTextArea("server.example.local server", nil)
	names.Rows = 3
	names.SetValue(strings.Join(entry.hosts, " "))
	comment := ui.NewTextField("", nil)
	comment.SetValue(entry.comment)
	enabled := ui.NewCheckbox("Enabled", entry.enabled, nil)
	enabled.Compact, enabled.FontSize = true, 11
	errLabel := &ui.Label{Size: 11, Tone: ui.ToneBad, Wrap: true}
	field := func(label string, w ui.Widget, hint ...ui.Widget) *ui.Box {
		b := ui.VBox(5, append([]ui.Widget{fieldLabel(label, 12), w}, hint...)...)
		b.Align = ui.AlignStretch
		return b
	}
	body := ui.VBox(13, field("IP address", addr), field("Hostname and aliases", names, helpLine("Separate names with spaces, commas or new lines. Enter hostnames rather than URLs.")),
		field("Comment", comment), enabled, helpLine("This edits your draft. Review and save applies it to Windows."), errLabel)
	body.Align = ui.AlignStretch
	var dlg *ui.Dialog
	commit := func() {
		if !h.editable() {
			return
		}
		if base != hostsConf.draft {
			errLabel.Text = "The draft changed while this form was open. Close it and select the entry again."
			return
		}
		e := hostsEntry{address: addr.Value, hosts: hostsSplitNames(names.Value), comment: comment.Value, enabled: enabled.Checked}
		var t string
		var err error
		if line > 0 {
			t, err = hostsReplaceLine(hostsConf.draft, line, e)
		} else {
			t, err = hostsAppend(hostsConf.draft, e)
		}
		if err != nil {
			errLabel.Text = err.Error()
			return
		}
		dlg.Close()
		h.setDraft(t, false)
	}
	addr.OnEnter, comment.OnEnter = commit, commit
	title, ok := "Add hosts entry", "Add entry"
	if line > 0 {
		title, ok = "Edit hosts entry", "Update entry"
	}
	dlg = ui.NewDialog(title, body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }), ui.NewButton(ok, "", ui.BtnPrimary, commit))
	dlg.Show(lastCtx)
	lastCtx.Focus(addr)
}

func (h *hostsPage) gotoDialog() {
	n := len(hostsDoc0().lines)
	f := ui.NewTextField("", nil)
	f.SetValue("1")
	var dlg *ui.Dialog
	go1 := func() {
		v, _ := strconv.Atoi(strings.TrimSpace(f.Value))
		dlg.Close()
		h.jump(v)
	}
	f.OnEnter = go1
	body := ui.VBox(5, fieldLabel("Line number", 12), f, helpLine("1 to "+groupThousands(n)))
	body.Align = ui.AlignStretch
	dlg = ui.NewDialog("Go to hosts line", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }), ui.NewButton("Go", "", ui.BtnPrimary, go1))
	dlg.Show(lastCtx)
	lastCtx.Focus(f)
}

// decodeHostsImport is decodeImport(bytes, encoding).
func decodeHostsImport(b []byte, enc string) (string, error) {
	if enc == "auto" {
		switch {
		case len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe:
			enc = "utf-16le"
		case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
			enc = "utf-16be"
		default:
			enc = "utf-8"
		}
	}
	bad := errors.New("The encoded data was not valid.")
	switch enc {
	case "utf-8":
		b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
		if !utf8.Valid(b) {
			return "", bad
		}
		return string(b), nil
	case "utf-16le", "utf-16be":
		if len(b)%2 != 0 {
			return "", bad
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			if enc == "utf-16le" {
				u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
			} else {
				u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
			}
		}
		if len(u) > 0 && u[0] == 0xfeff {
			u = u[1:]
		}
		for i := 0; i < len(u); i++ {
			if u[i] >= 0xd800 && u[i] < 0xdc00 {
				if i+1 >= len(u) || u[i+1] < 0xdc00 || u[i+1] >= 0xe000 {
					return "", bad
				}
				i++
			} else if u[i] >= 0xdc00 && u[i] < 0xe000 {
				return "", bad
			}
		}
		return string(utf16.Decode(u)), nil
	case "windows-1252":
		var sb strings.Builder
		for _, c := range b {
			sb.WriteRune(cp1252[c])
		}
		return sb.String(), nil
	}
	return "", bad
}

var cp1252 = func() [256]rune {
	var t [256]rune
	for i := range t {
		t[i] = rune(i)
	}
	hi := []rune{0x20AC, 0x81, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x8D, 0x017D, 0x8F,
		0x90, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x9D, 0x017E, 0x0178}
	copy(t[0x80:], hi)
	return t
}()

// importFile is Import / restore backup: the user picks a file, chooses
// its encoding and whether it replaces or extends the draft.
func (h *hostsPage) importFile() {
	if !h.editable() {
		return
	}
	h.e.shell.OpenFile("Import hosts text", []app.FileFilter{{Label: "Text files", Pattern: "*.txt;hosts*;*.bak"}, {Label: "All files", Pattern: "*.*"}}, func(path string) {
		if path == "" || !h.editable() {
			return
		}
		st, err := os.Stat(path)
		if err == nil && st.Size() > hostsLimit*2+2 {
			h.e.toast("The selected file is too large for the hosts editor.", "error")
			return
		}
		b, err := os.ReadFile(path)
		if err != nil {
			h.e.toast("Cannot read the selected file: "+err.Error(), "error")
			return
		}
		h.importDialog(b, baseName(path))
	})
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (h *hostsPage) importDialog(b []byte, name string) {
	base := hostsConf.draft
	var text *string
	summary := helpLine("")
	preview := &ui.Label{Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.5}
	pbox := ui.VBox(0, preview)
	pbox.Align = ui.AlignStretch
	pbox.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Uniform(10), Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, Radius: 6}
	}
	psc := ui.NewScroll(pbox)
	psc.MaxH, psc.Grow = 220, 0
	errLabel := &ui.Label{Size: 11, Tone: ui.ToneBad, Wrap: true}
	var load *ui.Button
	update := func(enc string) {
		t, err := decodeHostsImport(b, enc)
		if err == nil {
			t = hostsNormalize(t)
			switch {
			case len(t) > hostsLimit:
				err = errors.New("The decoded text exceeds the 1 MiB limit.")
			case reHostsCtrl.MatchString(t):
				err = errors.New("This is not a supported hosts text file. Choose the correct text encoding.")
			}
		}
		if err != nil {
			text = nil
			preview.Text, summary.Text = "", ""
			errLabel.Text = "Cannot decode this file. Choose its encoding. " + err.Error()
			if load != nil {
				load.Disabled = true
			}
			return
		}
		text = &t
		d := hostsParse(t)
		summary.Text = itoa(len(d.rows)) + " entries · " + itoa(d.errors) + " errors · " + itoa(d.warnings) + " warnings. Existing comments are retained."
		r := []rune(t)
		preview.Text = t
		if len(r) > 12000 {
			preview.Text = string(r[:12000]) + "\n… Preview limited to 12,000 characters."
		}
		errLabel.Text = ""
		if load != nil {
			load.Disabled = false
		}
	}
	enc := ui.NewSelect([]ui.Option{{Value: "auto", Text: "Automatic UTF-8 / UTF-16"}, {Value: "utf-8", Text: "UTF-8"}, {Value: "utf-16le", Text: "UTF-16 little endian"},
		{Value: "utf-16be", Text: "UTF-16 big endian"}, {Value: "windows-1252", Text: "Windows-1252"}}, "auto", func(v string) { update(v) })
	mode := ui.NewSelect([]ui.Option{{Value: "replace", Text: "Replace draft / restore backup"}, {Value: "append", Text: "Append to draft"}}, "replace", nil)
	g := &Grid{Cols: []GridCol{{Fr: 1}, {Fr: 1}}, Gap: 12}
	f1, f2 := ui.VBox(5, fieldLabel("Source encoding", 12), enc), ui.VBox(5, fieldLabel("Load method", 12), mode)
	f1.Align, f2.Align = ui.AlignStretch, ui.AlignStretch
	g.Children = []ui.Widget{f1, f2}
	intro := ui.Text("Load "+name+" into the draft. Saving to Windows remains a separate reviewed action.", 12, ui.WeightNormal, ui.ToneText)
	body := ui.VBox(10, intro, g, summary, psc, errLabel)
	body.Align = ui.AlignStretch
	var dlg *ui.Dialog
	load = ui.NewButton("Load into draft", "", ui.BtnPrimary, func() {
		if !h.editable() || text == nil {
			return
		}
		if base != hostsConf.draft {
			h.e.toast("The draft changed during import. Select the file again.", "error")
			return
		}
		t := *text
		if mode.Value == "append" {
			d := hostsConf.draft
			if d != "" && !strings.HasSuffix(d, "\n") {
				d += "\n"
			}
			t = d + t
		}
		dlg.Close()
		h.setDraft(t, false)
	})
	update("auto")
	dlg = ui.NewDialog("Import / restore hosts text", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }), load)
	dlg.Show(lastCtx)
}

func (h *hostsPage) export(loaded bool) {
	snap := hostsConf.snapshot
	text := hostsNormalize(hostsConf.draft)
	name := "hosts-draft.txt"
	if loaded {
		text, name = hostsNormalize(snap.Content), "hosts-loaded-copy.txt"
	}
	if snap.Newline == "CRLF" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	h.e.shell.SaveFile("Export hosts text", name, "txt", []app.FileFilter{{Label: "Text files", Pattern: "*.txt"}}, func(path string) {
		if path == "" {
			return
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			h.e.toast("Could not save "+baseName(path)+": "+err.Error(), "error")
			return
		}
		h.e.toast("Saved "+baseName(path)+".", "success")
	})
}

// hostsDraftText is the draft with the file's own line ending.
func hostsDraftText() string {
	c := hostsNormalize(hostsConf.draft)
	nl := hostsConf.snapshot.Newline
	if strings.EqualFold(nl, "crlf") || nl == "\r\n" {
		c = strings.ReplaceAll(c, "\n", "\r\n")
	}
	return c
}

// load is loadLocalConfiguration('hosts').
func (h *hostsPage) load(discard bool) {
	e := h.e
	if !e.app.Jobs.Online() || hostsConf.loading || hostsBusy() {
		return
	}
	if !discard && hostsDirty() {
		var dlg *ui.Dialog
		dlg = ui.NewDialog("Reload hosts file", &ui.Label{Text: "Reload the current settings and discard unsaved hosts file edits?", Size: 12, Tone: ui.ToneText, Wrap: true},
			ui.NewButton("Keep editing", "", ui.BtnGhost, func() { dlg.Close() }),
			ui.NewButton("Discard edits and reload", "", ui.BtnPrimary, func() { dlg.Close(); h.load(true) }))
		dlg.Show(lastCtx)
		return
	}
	hostsConf.loading, hostsConf.attempted = true, true
	hostsConf.err, hostsConf.operation = "", nil
	hostsConf.token++
	token := hostsConf.token
	h.render()
	app.Go(e.shell, func() (*hostsSnapshot, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var s hostsSnapshot
		err := e.app.Engine.Get(ctx, "/api/local-tools/hosts", &s)
		return &s, err
	}, func(s *hostsSnapshot, err error) {
		if token != hostsConf.token {
			return
		}
		hostsConf.loading = false
		if err != nil {
			hostsConf.err = "Could not load the hosts file: " + err.Error()
		} else {
			hostsConf.snapshot = s
			hostsConf.draft = s.Content
		}
		h.render()
	})
}

// reviewSave is reviewLocalConfiguration('hosts').
func (h *hostsPage) reviewSave() {
	if hostsBusy() || hostsConf.loading || !hostsDirty() {
		return
	}
	d := hostsDoc0()
	h.controls()
	if d.errors > 0 {
		var msgs []string
		for _, is := range d.issues {
			if is.severity == "error" && len(msgs) < 8 {
				msgs = append(msgs, "Line "+itoa(is.line)+": "+is.message)
			}
		}
		hostsConf.err, hostsConf.operation = strings.Join(msgs, "\n"), nil
		h.render()
		h.e.toast(hostsConf.err, "error")
		return
	}
	var warnings []string
	for _, is := range d.issues {
		if is.severity == "warning" && len(warnings) < 8 {
			warnings = append(warnings, "Line "+itoa(is.line)+": "+is.message)
		}
	}
	content := hostsDraftText()
	split := func(s string) []string {
		return strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n")
	}
	before, after := split(hostsConf.snapshot.Content), split(content)
	var changed []string
	for i := 0; i < max(len(before), len(after)); i++ {
		var b, a *string
		if i < len(before) {
			b = &before[i]
		}
		if i < len(after) {
			a = &after[i]
		}
		if b != nil && a != nil && *b == *a {
			continue
		}
		if b != nil {
			changed = append(changed, "- "+itoa(i+1)+": "+*b)
		}
		if a != nil {
			changed = append(changed, "+ "+itoa(i+1)+": "+*a)
		}
	}
	text := strings.Join(changed[:min(160, len(changed))], "\n")
	if len(changed) > 160 {
		text += "\nAdditional changed lines are not shown."
	}
	req := map[string]any{"revision": hostsConf.snapshot.Revision, "content": content}
	intro := ui.HBox(0, ui.Text("Save changes to ", 13, ui.WeightNormal, ui.ToneText), &ui.Label{Text: hostsConf.snapshot.Path, Size: 12, Mono: true, Tone: ui.ToneText}, ui.Text("?", 13, ui.WeightNormal, ui.ToneText))
	intro.Align, intro.Wrap = ui.AlignCenter, true
	pre := &ui.Label{Text: text, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.6}
	pbox := ui.VBox(0, pre)
	pbox.Align = ui.AlignStretch
	pbox.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 13), Background: x.Theme.Input, Radius: 4}
	}
	psc := ui.NewScroll(pbox)
	psc.MaxH, psc.Grow = 340, 0
	body := ui.VBox(10, intro, helpLine(itoa(len(before))+" lines before, "+itoa(len(after))+" lines after. Changed lines are shown below."), psc)
	body.Align = ui.AlignStretch
	if len(warnings) > 0 {
		body.Children = append(body.Children, notice("warn", "", "", strings.Join(warnings, " ")))
	}
	body.Children = append(body.Children, notice("info", "info", "", "The file will be checked for changes before saving. A backup is created by the local engine. Windows may ask for administrator approval."))
	var dlg *ui.Dialog
	dlg = ui.NewDialog("Review hosts file changes", body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() }),
		ui.NewButton("Save hosts file", "", ui.BtnPrimary, func() { dlg.Close(); h.apply(req) }))
	dlg.Wide = true
	dlg.Show(lastCtx)
}

// apply is applyLocalConfiguration for the hosts file, then the
// operation's polling.
func (h *hostsPage) apply(req map[string]any) {
	e := h.e
	if hostsBusy() {
		return
	}
	hostsConf.err = ""
	hostsConf.operation = &localOperation{Status: "running", Message: "Submitting the reviewed change. Windows may request administrator approval."}
	h.render()
	app.Go(e.shell, func() (*localOperation, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var res struct {
			Operation *localOperation `json:"operation"`
		}
		if err := e.app.Engine.Post(ctx, "/api/local-tools/hosts", req, &res); err != nil {
			return nil, err
		}
		if res.Operation == nil || res.Operation.ID == "" {
			return nil, errors.New("The local engine did not return an operation.")
		}
		return res.Operation, nil
	}, func(op *localOperation, err error) {
		if err != nil {
			code := "failed"
			var ee *engine.Error
			if errors.As(err, &ee) && ee.Status == 409 {
				code = "conflict"
			}
			hostsConf.operation = &localOperation{Status: "failed", Message: "No changes were applied by this request.", Error: err.Error(), ErrorCode: code}
			h.render()
			return
		}
		hostsConf.operation = op
		h.render()
		h.poll(op.ID, 800*time.Millisecond)
	})
}

func (h *hostsPage) poll(id string, wait time.Duration) {
	e := h.e
	e.after(wait, func() {
		if hostsConf.operation == nil || hostsConf.operation.ID != id {
			return
		}
		app.Go(e.shell, func() (*localOperation, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			var res struct {
				Operation *localOperation `json:"operation"`
			}
			if err := e.app.Engine.Get(ctx, "/api/local-tools/operations/"+id, &res); err != nil {
				return nil, err
			}
			if res.Operation == nil || res.Operation.ID != id {
				return nil, errors.New("The operation response did not match the request.")
			}
			return res.Operation, nil
		}, func(op *localOperation, err error) {
			if hostsConf.operation == nil || hostsConf.operation.ID != id {
				return
			}
			if err != nil {
				o := *hostsConf.operation
				o.Status = "running"
				o.Message = "Waiting to confirm the result. " + err.Error() + " The requested change may still be running."
				hostsConf.operation = &o
				h.render()
				h.poll(id, 2*time.Second)
				return
			}
			hostsConf.operation = op
			var res struct {
				Hosts *hostsSnapshot `json:"hosts"`
			}
			if len(op.Result) > 0 && json.Unmarshal(op.Result, &res) == nil && res.Hosts != nil {
				hostsConf.snapshot = res.Hosts
				if op.Status == "completed" {
					hostsConf.draft = res.Hosts.Content
				}
			}
			h.render()
			if op.Status == "running" {
				h.poll(id, 800*time.Millisecond)
			} else if op.Status == "completed" {
				e.toast("Hosts file saved.", "success")
			}
		})
	})
}
