package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// Reports (renderReports, renderReportList, exportDialog, exportReport and
// importReport in index.html): the session's results or an imported JSON
// report, a selection to export, and Clear finished.

func init() {
	app.Register("reports", app.Page{
		Eyebrow:     "Home",
		Title:       "Reports",
		Description: "Review diagnostic sessions and export the results for documentation.",
		Build:       func(s *app.Shell) ui.Widget { return pageScroll(newReportsPage(envOf(s)).root) },
		Actions: func(s *app.Shell) ui.Widget {
			e := envOf(s)
			imp := newXbtn("Import report", "upload", "ghost", 12, 10, 30, func() { e.importReportDialog() })
			imp.Gap = 6
			return imp
		},
	})
}

// importedReport is a JSON report read from a file: raw keeps every member
// for a later export; jobs are the parsed entries the list shows.
type importedReport struct {
	fileName string
	raw      map[string]json.RawMessage
	rawJobs  []json.RawMessage
	jobs     []*appstate.Job
}

type reportsPage struct {
	e         *env
	root      *root
	label     *ui.TextField
	notes     *ui.TextField
	heading   *ui.Label
	meta      *ui.Box
	clear     *ui.Button
	closeImp  *ui.Button
	exportBtn *ui.Button
	list      *DataList
	listArea  *ui.Box
	empty     ui.Widget
	help      *ui.Label
	selected  map[string]bool
	imported  *importedReport
}

var reportPages = map[*env]*reportsPage{}

func newReportsPage(e *env) *reportsPage {
	p := &reportsPage{e: e, selected: map[string]bool{}}
	reportPages[e] = p
	p.label = ui.NewTextField("Client, site or ticket", func(v string) { e.app.State.Set("reportLabel", clip(v, 200)) })
	p.label.SetValue(e.app.State.String("reportLabel", ""))
	p.notes = ui.NewTextField("Symptoms, changes or troubleshooting context", func(v string) { e.app.State.Set("reportNotes", clip(v, 4000)) })
	p.notes.SetValue(e.app.State.String("reportNotes", ""))
	// configuration-surfaces.css: .8fr/1.2fr with a 10 px gap, 4 px between
	// a label and its 32 px input, the panel body at 11/13 px.
	meta := &Grid{Cols: []GridCol{{Fr: 0.8}, {Fr: 1.2}}, Gap: 10}
	field := func(label string, tf *ui.TextField) ui.Widget {
		tf.Height = 32
		f := ui.VBox(4, fieldLabel(label, 11), tf)
		f.Align = ui.AlignStretch
		return f
	}
	meta.Children = []ui.Widget{field("Report label", p.label), field("Notes", p.notes)}
	metaPanel := card(ui.Sym(11, 13), meta)

	p.heading = ui.Text("Session results", 16, ui.WeightBold, ui.ToneText)
	p.meta = ui.HBox(7)
	p.meta.Align = ui.AlignCenter
	left := ui.HBox(10, p.heading, p.meta)
	left.Align, left.Wrap = ui.AlignCenter, true
	p.closeImp = ui.NewButton("Current session", "", ui.BtnGhost, func() {
		p.imported = nil
		p.selected = map[string]bool{}
		p.refresh()
	})
	p.clear = ui.NewButton("Clear finished", "trash", ui.BtnGhost, func() { p.confirmClear() })
	p.exportBtn = ui.NewButton("Export", "download", ui.BtnPrimary, func() { p.exportDialog("") })
	for _, b := range []*ui.Button{p.closeImp, p.clear, p.exportBtn} {
		b.Small = true
	}
	right := ui.HBox(6, p.closeImp, p.clear, p.exportBtn)
	right.Wrap = true
	title := ui.HBox(12, left, right)
	title.Align, title.Justify = ui.AlignCenter, ui.AlignBetween
	title.Style.Padding = ui.Insets{Top: 22, Bottom: 12}

	p.list = e.dataList(p.listConfig())
	p.empty = card(ui.Insets{}, emptyState("report", "No results to report", "Run a diagnostic to build a report, or import a previously exported JSON report.", false))
	p.listArea = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	p.help = &ui.Label{Size: 11, Tone: ui.ToneFaint, LineHeight: 1.6, Wrap: true}
	p.root = pageRoot(metaPanel, title, p.listArea, marginTop(p.help, 13))
	e.app.Jobs.Subscribe(p.refresh)
	p.refresh()
	return p
}

func (p *reportsPage) source() []*appstate.Job {
	if p.imported != nil {
		return p.imported.jobs
	}
	return p.e.app.Jobs.List()
}

func (p *reportsPage) listConfig() *ListConfig {
	e := p.e
	cfg := &ListConfig{ID: "reports:session", View: "reports:session", Name: "report results",
		DefaultSort: "started", DefaultDesc: true, PageSize: 100,
		StatusOptions: [][2]string{{"all", "All statuses"}, {"running", "Running"}, {"completed", "Completed"}, {"failed", "Failed"}, {"cancelled", "Cancelled"}},
		Status:        func(r any) string { return r.(*appstate.Job).Status },
		Rows: func() []any {
			src := p.source()
			out := make([]any, len(src))
			for i, j := range src {
				out[i] = j
			}
			return out
		},
		Search: func(r any) string {
			j := r.(*appstate.Job)
			sum := ""
			if j.Result != nil {
				sum = j.Result.Summary
			}
			return strings.Join([]string{jobTitle(j), j.Target, j.Status, j.Error, sum, j.Started}, " ")
		},
	}
	cfg.Columns = []ListCol{
		{ID: "select", Name: "Select", NoSort: true, Width: 35 + cellPad, Value: func(any) any { return "" },
			HeadCheck: func() (bool, func()) {
				rows := listRows(cfg, e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc))
				all := len(rows) > 0
				for _, r := range rows {
					if !p.selected[r.(*appstate.Job).ID] {
						all = false
					}
				}
				return all, func() {
					for _, r := range rows {
						if all {
							delete(p.selected, r.(*appstate.Job).ID)
						} else {
							p.selected[r.(*appstate.Job).ID] = true
						}
					}
					p.list.Refresh()
				}
			},
			Check: func(r any) (bool, func()) {
				id := r.(*appstate.Job).ID
				return p.selected[id], func() {
					if p.selected[id] {
						delete(p.selected, id)
					} else {
						p.selected[id] = true
					}
					p.list.Refresh()
				}
			}},
		{ID: "tool", Name: "Tool", Value: func(r any) any { return jobTitle(r.(*appstate.Job)) }, Bold: true,
			Glyph: func(r any) string { return jobIcon(r.(*appstate.Job).Tool) }},
		{ID: "target", Name: "Target", Type: "ip", Mono: true, Value: func(r any) any { return orText(r.(*appstate.Job).Target, "Local computer") },
			Copy: func(r any) string { return r.(*appstate.Job).Target }},
		{ID: "started", Name: "Started", Type: "date", Value: func(r any) any { return r.(*appstate.Job).Started },
			Text: func(r any) string { return dateTime(r.(*appstate.Job).Started) },
			Copy: func(r any) string { return dateTime(r.(*appstate.Job).Started) }},
		{ID: "status", Name: "Status", Value: func(r any) any { return r.(*appstate.Job).Status },
			Pill: func(r any) (string, string) { s := r.(*appstate.Job).Status; return s, "" }},
		{ID: "summary", Name: "Summary", Value: func(r any) any {
			j := r.(*appstate.Job)
			switch {
			case j.Error != "":
				return j.Error
			case j.Result != nil && j.Result.Summary != "":
				return j.Result.Summary
			case j.Running():
				return "In progress"
			}
			return "No summary"
		}},
		{ID: "actions", Name: "Actions", NoSort: true, Value: func(any) any { return "" },
			Button: func(r any) (string, func()) { j := r.(*appstate.Job); return "View", func() { p.detail(j) } },
			Menu: func(r any) (string, string, func(ui.Rect)) {
				j := r.(*appstate.Job)
				return "Tools", "settings", func(ui.Rect) { p.e.entryDetails(targetEntry(j.Target, j.Tool)) }
			}},
	}
	cfg.Entry = func(r any) (entry, bool) { j := r.(*appstate.Job); return targetEntry(j.Target, j.Tool), true }
	return cfg
}

func (p *reportsPage) refresh() {
	e := p.e
	imp := p.imported != nil
	view := "reports:session"
	if imp {
		view = "reports:imported"
	}
	if p.list.cfg.View != view {
		p.list.cfg.ID, p.list.cfg.View = view, view
		pr := e.listPref(view, "started", true)
		p.list.query.SetValue(pr.Query)
		if p.list.statusSel != nil {
			p.list.statusSel.Value = orText(pr.Status, "all")
		}
	}
	src := p.source()
	p.heading.Text = "Session results"
	p.meta.Children = nil
	if imp {
		p.heading.Text = "Imported report"
		ic := &ui.Fixed{Node: ui.Node{FixedW: 14, FixedH: 14}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) { ui.Icon(c, "file", r, x.Theme.Warn) }}
		p.meta.Children = []ui.Widget{ic, ui.Text(orText(p.imported.fileName, "Imported JSON"), 11, ui.WeightNormal, ui.ToneWarn)}
		p.help.Text = "Imported results are a saved snapshot. They do not describe this computer's current network state."
	} else {
		n := itoa(len(src)) + " result"
		if len(src) != 1 {
			n += "s"
		}
		p.meta.Children = []ui.Widget{ui.Text(n, 11, ui.WeightNormal, ui.ToneMuted)}
		p.help.Text = "Select results to export a subset, or leave all unchecked to export the entire session. Running diagnostics are exported as a snapshot."
	}
	p.closeImp.Hidden = !imp
	p.clear.Hidden = imp
	finished := false
	for _, j := range e.app.Jobs.List() {
		if !j.Running() {
			finished = true
		}
	}
	p.clear.Disabled = !e.app.Jobs.Online() || !finished
	p.exportBtn.Disabled = len(src) == 0
	// Drop selections of results that are gone.
	known := map[string]bool{}
	for _, j := range src {
		known[j.ID] = true
	}
	for id := range p.selected {
		if !known[id] {
			delete(p.selected, id)
		}
	}
	if len(src) == 0 {
		p.listArea.Children = []ui.Widget{p.empty}
	} else {
		p.listArea.Children = []ui.Widget{card(ui.Uniform(18), p.list)}
		p.list.Refresh()
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// detailHooks render a finished diagnostic's result (renderJob), registered
// by the diagnostic pages; without one the dialog shows the summary and log.
var detailHooks = map[string]func(e *env, j *appstate.Job) ui.Widget{}

func (p *reportsPage) detail(j *appstate.Job) {
	show := func(j *appstate.Job) {
		if lastCtx == nil || j == nil {
			return
		}
		var body ui.Widget
		if fn := detailHooks[j.Tool]; fn != nil {
			body = fn(p.e, j)
		} else {
			body = jobLog(j)
		}
		dlg := ui.NewDialog(jobTitle(j)+" - "+orText(j.Target, "Local computer"), body)
		dlg.Wide = true
		dlg.Show(lastCtx)
	}
	if p.imported != nil || !p.e.app.Jobs.Online() {
		show(j)
		return
	}
	p.e.app.Jobs.Full(j.ID, false, func(full *appstate.Job, err error) {
		if err != nil {
			p.e.toast(err.Error(), "error")
			return
		}
		show(full)
	})
}

// jobLog is a plain result view: status, summary and the event log.
func jobLog(j *appstate.Job) ui.Widget {
	sum := "No summary"
	if j.Error != "" {
		sum = j.Error
	} else if j.Result != nil && j.Result.Summary != "" {
		sum = j.Result.Summary
	}
	head := ui.HBox(10, pill(j.Status, ""), &ui.Label{Text: sum, Size: 12, Tone: ui.ToneText, Wrap: true})
	head.Align = ui.AlignCenter
	lines := ui.VBox(4)
	for _, ev := range j.Events {
		t := clock(ev.Time)
		lines.Children = append(lines.Children, &ui.Label{Text: t + "  " + ev.Message, Size: 11, Mono: true, Tone: ui.ToneMuted, Wrap: true})
	}
	if len(j.Events) == 0 {
		lines.Children = append(lines.Children, ui.Text("No events were recorded.", 11, ui.WeightNormal, ui.ToneFaint))
	}
	b := ui.VBox(14, head, lines)
	b.Align = ui.AlignStretch
	return b
}

func (p *reportsPage) confirmClear() {
	if lastCtx == nil {
		return
	}
	var dlg *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	ok := ui.NewButton("Clear finished results", "", ui.BtnDanger, func() {
		p.e.app.Jobs.Clear(func(err error) {
			if err != nil {
				p.e.toast(err.Error(), "error")
				return
			}
			dlg.Close()
			p.selected = map[string]bool{}
			p.refresh()
			p.e.toast("Finished diagnostics cleared.", "success")
		})
	})
	dlg = ui.NewDialog("Clear finished diagnostics", &ui.Label{Text: "This removes completed, failed, and cancelled results from the current app session. Export any results you need first.", Size: 12, Tone: ui.ToneText, Wrap: true}, cancel, ok)
	dlg.Show(lastCtx)
	lastCtx.UI.SetFocus(cancel)
}

// ---- Export ----

// exportIDs are the results an export includes: one, the selection, or all.
func (p *reportsPage) exportIDs(one string) []string {
	if one != "" {
		return []string{one}
	}
	var ids []string
	for _, j := range p.source() {
		if len(p.selected) == 0 || p.selected[j.ID] {
			ids = append(ids, j.ID)
		}
	}
	return ids
}

func (p *reportsPage) exportDialog(one string) {
	if lastCtx == nil {
		return
	}
	n := len(p.exportIDs(one))
	text := itoa(n) + " result"
	if n != 1 {
		text += "s"
	}
	text += " will be included. "
	switch {
	case one != "":
	case len(p.selected) > 0:
		text += "Selected results only."
	default:
		text += "All available results."
	}
	var dlg *ui.Dialog
	var buttons []*ui.Button
	choice := func(format, icon, name, hint string) ui.Widget {
		b := ui.NewButton(name, icon, ui.BtnDefault, func() {
			for _, b := range buttons {
				b.Disabled = true
			}
			p.export(format, one, func(ok bool) {
				for _, b := range buttons {
					b.Disabled = false
				}
				if ok {
					dlg.Close()
				}
			})
		})
		buttons = append(buttons, b)
		h := ui.Text(hint, 11, ui.WeightNormal, ui.ToneMuted)
		row := &exportChoice{Button: b, hint: h}
		return row
	}
	list := ui.VBox(10,
		choice("html", "globe", "HTML report", "Readable and printable"),
		choice("txt", "file", "TXT list", "Readable plain-text results"),
		choice("json", "file", "JSON report", "Complete data, can be imported"),
		choice("csv", "report", "CSV data", "Events and summaries"),
	)
	list.Align = ui.AlignStretch
	body := ui.VBox(17, &ui.Label{Text: text, Size: 12, Tone: ui.ToneMuted, Wrap: true}, list)
	body.Align = ui.AlignStretch
	title := "Export report"
	if one != "" {
		title = "Export diagnostic result"
	}
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	dlg = ui.NewDialog(title, body, cancel)
	dlg.Show(lastCtx)
}

// exportChoice is a full-width button with its hint at the right.
type exportChoice struct {
	*ui.Button
	hint *ui.Label
}

func (c *exportChoice) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	s := c.Button.Measure(x, a)
	if !isInf(a.W) {
		s.W = a.W
	}
	return s
}
func (c *exportChoice) Layout(x *ui.Ctx, r ui.Rect) {
	c.Button.Layout(x, r)
	hs := ui.MeasureOf(x, c.hint, ui.Size{W: r.W, H: r.H})
	c.hint.Layout(x, ui.Rect{X: r.Right() - 14 - hs.W, Y: r.Y + (r.H-hs.H)/2, W: hs.W, H: hs.H})
}

// Paint is .btn with the icon and name at the left and the hint pushed
// right (the hint span is .grow).
func (c *exportChoice) Paint(x *ui.Ctx, cv ui.Canvas) {
	text, icon := c.Button.Text, c.Button.Icon
	c.Button.Text, c.Button.Icon = "", ""
	c.Button.Paint(x, cv)
	c.Button.Text, c.Button.Icon = text, icon
	r := c.Bounds
	tone := x.Theme.Text
	if c.Disabled {
		tone = tone.WithAlpha(0.45)
	}
	drawIcon(cv, icon, ui.Rect{X: r.X + 12, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, tone)
	ui.TextCentered(cv, x.Theme.SansFont(12, ui.WeightSemibold), tone, r.X+12+16+7, r, text)
	c.hint.Paint(x, cv)
}

func isInf(v float64) bool { return v > 1e300 }

var reUnsafeFile = regexp.MustCompile(`(?i)[^a-z0-9_.-]+`)

// safeFile is a file-name-safe version of the report label.
func safeFile(v string) string {
	s := strings.Trim(reUnsafeFile.ReplaceAllString(v, "_"), "_")
	if len(s) > 70 {
		s = s[:70]
	}
	if s == "" {
		return "Network_Toolkit"
	}
	return s
}

// export reads the full results (session) or the imported ones, asks where
// to save and writes the file.
func (p *reportsPage) export(format, one string, done func(bool)) {
	e := p.e
	ids := p.exportIDs(one)
	imp := p.imported
	label := e.app.State.String("reportLabel", "")
	notes := e.app.State.String("reportNotes", "")
	system := e.app.System.Raw
	app.Go(e.shell, func() ([]json.RawMessage, error) {
		if imp != nil {
			index := map[string]json.RawMessage{}
			for i, j := range imp.jobs {
				index[j.ID] = imp.rawJobs[i]
			}
			var out []json.RawMessage
			for _, id := range ids {
				out = append(out, index[id])
			}
			return out, nil
		}
		out := make([]json.RawMessage, len(ids))
		for i, id := range ids {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := e.app.Engine.Get(ctx, "/api/jobs/"+url.PathEscape(id), &out[i])
			cancel()
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	}, func(jobs []json.RawMessage, err error) {
		if err != nil {
			e.toast("Report could not be exported: "+err.Error(), "error")
			done(false)
			return
		}
		report := orderedMap{{"app", "Network Toolkit"}, {"version", e.shell.Version}, {"exported", time.Now().UTC().Format("2006-01-02T15:04:05.000Z")},
			{"label", label}, {"notes", notes}, {"system", any(system)}, {"jobs", jobs}}
		if imp != nil {
			if s, ok := imp.raw["system"]; ok {
				report[5].V = s
			}
		}
		var data []byte
		var ext, typeName, pattern string
		switch format {
		case "csv":
			data, ext, typeName, pattern = []byte(reportCSV(report, jobs, label)), "csv", "CSV data", "*.csv"
		case "html", "txt":
			raw, _ := json.Marshal(report)
			parsed, err := parseOrdered(raw)
			if err != nil {
				e.toast("Report could not be exported: "+err.Error(), "error")
				done(false)
				return
			}
			if format == "html" {
				data, ext, typeName, pattern = []byte(reportHTML(parsed)), "html", "HTML report", "*.html"
			} else {
				data, ext, typeName, pattern = []byte(reportText(parsed)), "txt", "TXT list", "*.txt"
			}
		default:
			data, _ = json.MarshalIndent(report, "", "  ")
			ext, typeName, pattern = "json", "JSON report", "*.json"
		}
		stamp := strings.NewReplacer(":", "-", ".", "-").Replace(time.Now().UTC().Format("2006-01-02T15:04:05"))
		name := safeFile(orText(label, "Network_Toolkit")) + "_" + stamp + "." + ext
		e.shell.SaveFile("Export report", name, ext, []app.FileFilter{{Label: typeName, Pattern: pattern}, {Label: "All files", Pattern: "*.*"}}, func(path string) {
			app.Go(e.shell, func() (struct{}, error) {
				return struct{}{}, os.WriteFile(path, data, 0o644)
			}, func(_ struct{}, err error) {
				if err != nil {
					e.toast("Report could not be exported: "+err.Error(), "error")
					done(false)
					return
				}
				e.toast("Saved "+filepath.Base(path)+".", "success")
				done(true)
			})
		})
		// The dialog may be cancelled: let the buttons work again.
		done(false)
	})
}

// reportCSV is exportReport's CSV: one row per result and one per event,
// with formula-like cells defused.
func reportCSV(report orderedMap, jobs []json.RawMessage, label string) string {
	cell := func(v string) string {
		if v != "" && strings.ContainsRune("=+@-", rune(v[0])) {
			v = "\t" + v
		}
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	rows := [][]string{{"Report", "Started", "Tool", "Target", "Status", "Summary", "Event time", "Level", "Message", "Details"}}
	for _, raw := range jobs {
		var j appstate.Job
		_ = json.Unmarshal(raw, &j)
		var full struct {
			Result *struct {
				Data json.RawMessage `json:"data"`
			} `json:"result"`
			Events []struct {
				Time    string          `json:"time"`
				Level   string          `json:"level"`
				Message string          `json:"message"`
				Data    json.RawMessage `json:"data"`
			} `json:"events"`
		}
		_ = json.Unmarshal(raw, &full)
		sum := j.Error
		if sum == "" && j.Result != nil {
			sum = j.Result.Summary
		}
		data := "{}"
		if full.Result != nil && len(full.Result.Data) > 0 && string(full.Result.Data) != "null" {
			data = compactJSON(full.Result.Data)
		}
		rows = append(rows, []string{label, j.Started, jobTitle(&j), j.Target, j.Status, sum, "", "", "", data})
		for _, ev := range full.Events {
			d := ""
			if len(ev.Data) > 0 && string(ev.Data) != "null" {
				d = compactJSON(ev.Data)
			}
			rows = append(rows, []string{label, j.Started, jobTitle(&j), j.Target, j.Status, "", ev.Time, ev.Level, ev.Message, d})
		}
	}
	var b strings.Builder
	b.WriteString("\uFEFF")
	for i, r := range rows {
		if i > 0 {
			b.WriteString("\r\n")
		}
		for k, c := range r {
			if k > 0 {
				b.WriteByte(',')
			}
			b.WriteString(cell(c))
		}
	}
	return b.String()
}

func compactJSON(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// ---- Import ----

func (e *env) importReportDialog() {
	e.shell.OpenFile("Import report", []app.FileFilter{{Label: "JSON report", Pattern: "*.json"}, {Label: "All files", Pattern: "*.*"}}, func(path string) {
		app.Go(e.shell, func() (*importedReport, error) { return readReport(path) }, func(r *importedReport, err error) {
			if err != nil {
				e.toast(err.Error(), "error")
				return
			}
			var label, notes string
			if json.Unmarshal(r.raw["label"], &label) == nil {
				e.app.State.Set("reportLabel", clip(label, 200))
			}
			if json.Unmarshal(r.raw["notes"], &notes) == nil {
				e.app.State.Set("reportNotes", clip(notes, 4000))
			}
			e.navigate("reports")
			if p := reportPages[e]; p != nil {
				p.imported = r
				p.selected = map[string]bool{}
				p.label.SetValue(e.app.State.String("reportLabel", ""))
				p.notes.SetValue(e.app.State.String("reportNotes", ""))
				p.refresh()
			}
			e.toast("Report imported.", "success")
		})
	})
}

// readReport is importReport's checks: at most 10 MB and 1,000 results,
// each with a tool and a status; events without a message are dropped.
func readReport(path string) (*importedReport, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("Could not read the report.")
	}
	if st.Size() > 10*1024*1024 {
		return nil, errors.New("Choose a JSON report smaller than 10 MB.")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("Could not read the report.")
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil, errors.New("This file is not a Network Toolkit JSON report.")
	}
	// Kept in the file's member order, as JSON.parse keeps it, so an
	// exported copy of an imported report reads as the original.
	parsed, err := parseOrdered(raw["jobs"])
	jobs, isList := parsed.([]jv)
	if err != nil || raw["jobs"] == nil || !isList {
		return nil, errors.New("This file is not a Network Toolkit JSON report.")
	}
	if len(jobs) > 1000 {
		return nil, errors.New("The report contains too many results.")
	}
	r := &importedReport{fileName: filepath.Base(path), raw: raw}
	for _, x := range jobs {
		j, ok := x.(*jobj)
		if !ok {
			return nil, errors.New("The report contains invalid diagnostic entries.")
		}
		evs, hasEvents := j.get("events")
		_, evList := evs.([]jv)
		_, okTool := field(j, "tool").(string)
		_, okStatus := field(j, "status").(string)
		if !okTool || !okStatus || (hasEvents && evs != nil && evs != false && !evList && !isEmptyJS(evs)) {
			return nil, errors.New("The report contains invalid diagnostic entries.")
		}
	}
	for i, x := range jobs {
		j := x.(*jobj)
		if id, _ := field(j, "id").(string); id == "" {
			j.set("id", "import-"+itoa(i))
		}
		kept := []jv{}
		list, _ := field(j, "events").([]jv)
		for _, ev := range list {
			if _, msg := field(ev, "message").(string); isRecord(ev) && msg {
				kept = append(kept, ev)
			}
			if len(kept) == 10000 {
				break
			}
		}
		j.set("events", kept)
		rb, _ := json.Marshal(j)
		var job appstate.Job
		if json.Unmarshal(rb, &job) != nil {
			// Members of unexpected types: keep what reads as text.
			job = appstate.Job{ID: fieldStr(j, "id"), Tool: fieldStr(j, "tool"), Status: fieldStr(j, "status")}
			job.Target = fieldStr(j, "target")
			job.Started = fieldStr(j, "started")
		}
		r.rawJobs = append(r.rawJobs, rb)
		r.jobs = append(r.jobs, &job)
	}
	return r, nil
}

// isEmptyJS is a value `!value` holds for besides null and false: 0 and "".
func isEmptyJS(v jv) bool {
	switch x := v.(type) {
	case float64:
		return x == 0 || x != x
	case string:
		return x == ""
	}
	return false
}
