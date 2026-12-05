package tools

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// diagResults is #toolResult: renderJob's panel (the heading with the
// title, status, summary and run line, Previous runs, Copy and Export) and
// the tool's result body, or the tool's guidance before its first run.
type diagResults struct {
	ui.Box
	p       *diagPage
	head    *ui.Box
	title   *ui.Label
	status  *Pill
	summary *ui.Label
	meta    *ui.Label
	runs    *ui.Select
	body    *ui.Box
	scroll  *ui.Scroll
	fill    *ui.Box
	empty   ui.Widget
	sig     string
	shownID string
	unwatch func()
}

func newDiagResults(p *diagPage) *diagResults {
	r := &diagResults{p: p}
	r.Axis, r.Align = ui.AxisColumn, ui.AlignStretch
	r.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 12}
	}
	r.title = &ui.Label{Size: 14, Weight: ui.WeightBold, Tone: ui.ToneText}
	r.status = pill("", "")
	titleRow := ui.HBox(8, r.title, r.status)
	r.summary = &ui.Label{Size: 10, Tone: ui.ToneMuted, Wrap: true}
	r.meta = &ui.Label{Size: 9, Tone: ui.ToneFaint}
	left := ui.VBox(3, titleRow, r.summary, r.meta)
	left.Align = ui.AlignStretch
	left.Grow = 1
	r.runs = ui.NewSelect(nil, "", func(id string) {
		selectedJob[p.tool] = id
		p.refresh()
	})
	r.runs.Small = true
	r.runs.Label = "Previous runs"
	r.runs.MaxW = 210
	cp := newXbtn("", "copy", "iconbtn", 13, 7, 34, func() { r.copyJob() })
	cp.IconOnly, cp.IconSz, cp.Label = true, 18, "Copy result text"
	ex := newXbtn("", "download", "iconbtn", 13, 7, 34, func() {
		if j := p.job(); j != nil {
			(&reportsPage{e: p.e}).exportDialog(j.ID)
		}
	})
	ex.IconOnly, ex.IconSz, ex.Label = true, 18, "Export this result"
	actions := ui.HBox(6, r.runs, cp, ex)
	actions.Align = ui.AlignStart
	r.head = &ui.Box{Node: ui.Node{Children: []ui.Widget{left, actions}}, Axis: ui.AxisRow, Gap: 10, Align: ui.AlignStart}
	r.head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(11, 13), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	r.body = ui.VBox(0)
	r.body.Align = ui.AlignStretch
	r.body.Style.Padding = ui.Sym(12, 13)
	r.scroll = ui.NewScroll(r.body)
	r.scroll.Grow = 1
	// A graph workspace fills the panel instead of scrolling in it
	// (#toolResultsScroll:has(>.graph-workspace)).
	r.fill = ui.VBox(6)
	r.fill.Align = ui.AlignStretch
	r.fill.Style.Padding = ui.Sym(12, 13)
	r.fill.Grow = 1
	r.fill.Hidden = true
	r.Children = []ui.Widget{r.head, r.scroll, r.fill}
	return r
}

// update is renderCurrentResult: rebuild only when the job changed.
func (r *diagResults) update() {
	p := r.p
	j := p.job()
	if j == nil {
		r.watch("")
		sig := "empty-" + p.tool + itoa(boolInt(p.e.app.Jobs.Online()))
		if sig == r.sig {
			return
		}
		r.sig = sig
		g := guidance(p.tool, p.e.app.Jobs.Online())
		r.head.Hidden = true
		r.setContent([]ui.Widget{withMinH(emptyState(p.def.Icon, g[0], g[1], false), 360)})
		r.scroll.Offset = 0
		return
	}
	r.watch(j.ID)
	r.head.Hidden = false
	// The brief list entry carries no events or data until Full read it.
	sig := strings.Join([]string{j.ID, j.Status, itoa(len(j.Events)), itoa(j.EventSequence), j.Error, j.Finished, j.SummaryText(), string(resultData(j)), p.e.app.State.String("resultTimePreferences", "")}, "\x00")
	r.header(j)
	if sig == r.sig {
		return
	}
	r.sig = sig
	if r.shownID != j.ID+"|"+j.Started {
		r.scroll.Offset = 0
		r.shownID = j.ID + "|" + j.Started
	}
	r.setContent(r.content(j))
}

// setContent shows the result: scrolling, or filling the panel when it
// holds a graph workspace.
func (r *diagResults) setContent(ws []ui.Widget) {
	graph := false
	for _, w := range ws {
		if _, ok := w.(*graphWS); ok {
			graph = true
		}
	}
	r.scroll.Hidden, r.fill.Hidden = graph, !graph
	if graph {
		r.fill.Children, r.body.Children = ws, nil
		return
	}
	r.body.Children, r.fill.Children = ws, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// watch keeps the shown job's full record current.
func (r *diagResults) watch(id string) {
	if r.unwatch != nil && id == r.shownWatch() {
		return
	}
	if r.unwatch != nil {
		r.unwatch()
		r.unwatch = nil
	}
	if id != "" {
		r.unwatch = r.p.e.app.Jobs.Watch(id)
		watching[r] = id
	}
}

var watching = map[*diagResults]string{}

func (r *diagResults) shownWatch() string { return watching[r] }

func resultData(j *appstate.Job) json.RawMessage {
	if j.Result == nil {
		return nil
	}
	return j.Result.Data
}

// header fills .result-heading (renderJob, renderRunContext).
func (r *diagResults) header(j *appstate.Job) {
	p := r.p
	r.title.Text = jobTitle(j)
	if j.Tool != "discover" {
		r.title.Text += " results"
	}
	np := pill(j.Status, "")
	r.status.Status, r.status.Text = np.Status, np.Text
	running := j.Running()
	sum := j.Error
	if sum == "" {
		sum = j.SummaryText()
	}
	if j.Error != "" {
		// renderRunContext of a failed run shows the summary; the error is
		// the notice in the body.
		sum = j.SummaryText()
		if sum == "" {
			sum = "Diagnostic ended with an error."
		}
	}
	if sum == "" {
		if running {
			sum = "Diagnostic in progress. Results update as probes complete."
		} else {
			sum = "Diagnostic ended."
		}
	}
	r.summary.Text = sum
	target := orText(j.Target, "Local computer")
	short := strings.Join(strings.Fields(target), " ")
	r.meta.Text = short + " · " + dateTime(j.Started) + " · " + elapsedText(j.Started, j.Finished, running)
	var same []*appstate.Job
	for _, x := range p.e.app.Jobs.List() {
		if x.Tool == j.Tool {
			same = append(same, x)
		}
	}
	r.runs.Hidden = len(same) < 2
	var opts []ui.Option
	for _, x := range same {
		opts = append(opts, ui.Option{Value: x.ID, Text: clock(x.Started) + " · " + orText(x.Target, "Local") + " · " + x.Status})
	}
	r.runs.Options, r.runs.Value = opts, j.ID
}

// guidance is NetworkToolkitPhase5.guidance.
func guidance(tool string, available bool) [2]string {
	g, ok := phase5Guides[tool]
	if !ok {
		g = phase5Guides["quick"]
	}
	if !available {
		g[1] = "Open Network_Toolkit.exe to use live network tools. Saved targets, imported reports and calculators are still available offline."
	}
	return g
}

var phase5Guides = map[string][2]string{
	"quick":       {"Check a device", "Enter a hostname or IP address, such as example.com, then select Run device check."},
	"ping":        {"Measure response time", "Enter a hostname or IP address, such as 192.0.2.10, then select Start ping."},
	"trace":       {"See the network path", "Enter a hostname or IP address, such as example.com, then select Trace route."},
	"dns":         {"Look up DNS records", "Enter a domain such as example.com, choose a record type, then select Look up DNS."},
	"tcp":         {"Test a TCP port", "Enter a host such as example.com and ports such as 22,80,443, then start the check."},
	"smtp":        {"Test a mail server", "Enter a mail server hostname and review the connection and encryption options before testing."},
	"http":        {"Check a website", "Enter an address such as https://example.com, then start the HTTP check."},
	"tls":         {"Check a website certificate", "Enter a server name such as example.com, then check its certificate."},
	"identify":    {"Identify a device", "Enter a hostname or IP address and start the device details check."},
	"discover":    {"Find devices on a network", "Enter a permitted subnet such as 192.0.2.0/28, review the scope, then start discovery."},
	"monitor":     {"Watch a connection", "Enter a hostname or IP address, choose a test interval, then start monitoring."},
	"wol":         {"Wake a device", "Enter the device MAC address and select the network adapter before sending Wake on LAN."},
	"routes":      {"Inspect routes", "Refresh the view to see the routing table on this computer."},
	"arp":         {"Inspect nearby devices", "Refresh the neighbor cache to see addresses this computer has recently contacted."},
	"connections": {"Inspect active connections", "Refresh the list to see current local network connections."},
	"wifi":        {"Inspect wireless networks", "Choose a wireless adapter, then refresh the available network information."},
	"ipconfig":    {"Review network adapters", "Refresh to see this computer’s adapter addresses, gateways and DNS servers."},
}

// recovery is NetworkToolkitPhase5.recovery.
func recovery(tool string) string {
	switch tool {
	case "dns":
		return "Check the name, DNS server and network connection, then try the lookup again."
	case "sftp", "ftp", "tftp":
		return "Check the server address, connection and access permissions, then retry. Do not bypass a certificate or host-key warning."
	case "capture":
		return "Check the selected interface and capture permissions, then try again."
	case "hosts", "local", "ipconfig":
		return "Review the selected adapter or file and Windows permissions before trying again."
	case "smtp", "tls", "http":
		return "Check the server address and connection settings, then try again. Keep certificate verification enabled."
	}
	return "Check the target, your network connection and the selected options, then try again."
}

// copyJob is copy-job: the job as the TXT report (jobText).
func (r *diagResults) copyJob() {
	e := r.p.e
	j := r.p.job()
	if j == nil {
		return
	}
	id, title := j.ID, jobTitle(j)+" - "+orText(j.Target, "Local computer")
	system := e.app.System.Raw
	app.Go(e.shell, func() (string, error) {
		var raw json.RawMessage
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := e.app.Engine.Get(ctx, "/api/jobs/"+url.PathEscape(id), &raw); err != nil {
			return "", err
		}
		report := orderedMap{{"app", "Network Toolkit"}, {"version", e.shell.Version}, {"label", title},
			{"exported", time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}, {"system", any(system)}, {"jobs", []json.RawMessage{raw}}}
		b, _ := json.Marshal(report)
		parsed, err := parseOrdered(b)
		if err != nil {
			return "", err
		}
		return reportText(parsed), nil
	}, func(text string, err error) {
		if err != nil {
			e.toast("Could not copy: "+err.Error(), "error")
			return
		}
		e.copyText(text)
	})
}

// ---- the body ----

// jobData is the job's result data (resultBodyData) and its events as
// ordered JSON values.
type jobData struct {
	j      *appstate.Job
	d      jv
	events []jv
}

func readJobData(j *appstate.Job) *jobData {
	out := &jobData{j: j}
	if raw := resultData(j); len(raw) > 0 {
		if v, err := parseOrdered(raw); err == nil {
			if o, ok := v.(*jobj); ok {
				v = o.without("source", "target", "recordedAt", "timeKind")
			}
			out.d = v
		}
	}
	for _, ev := range j.Events {
		var v jv
		if len(ev.Data) > 0 {
			v, _ = parseOrdered(ev.Data)
		}
		out.events = append(out.events, eventRecord{time: ev.Time, data: v})
	}
	return out
}

type eventRecord struct {
	time string
	data jv
}

// values is eventValues(j, type): the event values of one type, with the
// event's time when the value records none.
func (jd *jobData) values(typ string) []jv {
	var out []jv
	for _, x := range jd.events {
		ev := x.(eventRecord)
		if fieldStr(ev.data, "type") != typ {
			continue
		}
		row := field(ev.data, "value")
		if o, ok := row.(*jobj); ok && recordedTime(o) == "" {
			if _, ok := parseTime(ev.time); ok {
				c := o.without()
				c.set("time", ev.time)
				row = c
			}
		}
		out = append(out, row)
	}
	return out
}

func (jd *jobData) list(key, typ string) []jv {
	if a, ok := field(jd.d, key).([]jv); ok {
		return a
	}
	return jd.values(typ)
}

var timeKeyList = []string{"time", "timestamp", "observedAt", "recordedAt", "snapshotTime", "captured", "checkedAt"}

// recordedTime is NetworkToolkitResultTime.value.
func recordedTime(row jv) string {
	for _, k := range timeKeyList {
		if s, ok := field(row, k).(string); ok && validInstant(s) {
			return s
		}
	}
	return ""
}

var reInstant = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$`)

func validInstant(s string) bool {
	if !reInstant.MatchString(s) || strings.HasPrefix(s, "0001-01-01T00:00:00") {
		return false
	}
	_, ok := parseTime(s)
	return ok
}

func isTimeKey(k string) bool { return timeKeys[k] }

func timeZoneLabel() string {
	switch timeZoneMode {
	case "utc":
		return "UTC"
	case "named":
		if timeZone != nil {
			return timeZone.String()
		}
	}
	return "local"
}

func timeCell(v jv, date bool) string {
	s, _ := v.(string)
	if !validInstant(s) {
		return "Not recorded"
	}
	t, _ := parseTime(s)
	return formatTime(t, date, true)
}

func (r *diagResults) content(j *appstate.Job) []ui.Widget {
	var out []ui.Widget
	if j.Error != "" {
		out = append(out, notice("bad", "alert", "", j.Error), vgap(12),
			helpLine(recovery(j.Tool)), vgap(12))
	}
	out = append(out, r.p.e.renderDiagnostic(j)...)
	if w := r.p.e.sourceResult(j); w != nil {
		out = append(out, w)
	}
	return out
}

// sourceResult is NetworkToolkitSource.resultHTML: the run's recorded
// source interface.
func (e *env) sourceResult(j *appstate.Job) ui.Widget {
	if !sourceToolSet[j.Tool] || j.Tool == "ping" || j.Tool == "monitor" {
		return nil
	}
	raw := resultData(j)
	if len(raw) == 0 {
		return nil
	}
	v, err := parseOrdered(raw)
	if err != nil {
		return nil
	}
	src := field(v, "source")
	if !isRecord(src) {
		return nil
	}
	name := orText(fieldStr(src, "interfaceName"), fieldStr(src, "interface"))
	addr := fieldStr(src, "address")
	if name == "" && addr == "" {
		return nil
	}
	return kvGridOf([][2]string{{"Source interface", strings.TrimSpace(name + " " + addr)}})
}

// renderDiagnostic is renderDiagnosticData(j).
func (e *env) renderDiagnostic(j *appstate.Job) (out []ui.Widget) {
	defer func() {
		if recover() != nil {
			out = []ui.Widget{notice("warn", "info", "", "A structured view is not available for this result. Use Export this result to retain the complete recorded data.")}
		}
	}()
	jd := readJobData(j)
	d := jd.d
	t := j.Tool
	if fn := resultRenderers[t]; fn != nil {
		return fn(e, jd)
	}
	switch t {
	case "ping", "monitor":
		return e.renderSamples(jd)
	case "tcp":
		return e.renderTCP(jd)
	case "trace":
		return e.renderTrace(jd)
	case "dns":
		return e.renderDNS(jd)
	case "quick":
		return e.renderQuick(jd)
	}
	if d == nil {
		if j.Running() {
			return []ui.Widget{ui.HBox(8, iconWidget("refresh", 14, ui.ToneMuted), ui.Text("Collecting diagnostic results...", 13, ui.WeightNormal, ui.ToneMuted))}
		}
		return nil
	}
	switch t {
	case "identify":
		return e.renderIdentity(jd)
	case "http":
		return e.renderHTTP(jd)
	case "tls":
		return e.renderTLS(jd)
	case "wol":
		return renderWol(jd)
	case "smtp":
		return e.renderObject(jd, d, 0, map[string]bool{"elapsedMs": true}, "data")
	}
	return e.renderObject(jd, d, 0, nil, "data")
}

// resultRenderers lets other tools' files add their result views
// (discovery, local network, transfers).
var resultRenderers = map[string]func(e *env, jd *jobData) []ui.Widget{}

func vgap(h float64) ui.Widget { return &gapW{h: h} }

type gapW struct {
	ui.Node
	h float64
}

func (g *gapW) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{H: g.h} }
func (g *gapW) Layout(_ *ui.Ctx, r ui.Rect)      { g.Bounds = r }
func (g *gapW) Paint(*ui.Ctx, ui.Canvas)         {}
func (g *gapW) Event(*ui.Ctx, *ui.Event) bool    { return false }

func helpLine(text string) *ui.Label {
	return &ui.Label{Text: text, Size: 11, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.6}
}

func iconWidget(name string, size float64, tone ui.Tone) ui.Widget {
	return &iconW{name: name, size: size, tone: tone}
}

type iconW struct {
	ui.Node
	name string
	size float64
	tone ui.Tone
}

func (i *iconW) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: i.size, H: i.size} }
func (i *iconW) Layout(_ *ui.Ctx, r ui.Rect)      { i.Bounds = r }
func (i *iconW) Paint(x *ui.Ctx, c ui.Canvas)     { drawIcon(c, i.name, i.Bounds, toneColor(x, i.tone)) }
func (i *iconW) Event(*ui.Ctx, *ui.Event) bool    { return false }

func toneColor(x *ui.Ctx, t ui.Tone) ui.Color {
	th := x.Theme
	switch t {
	case ui.ToneMuted:
		return th.Muted
	case ui.ToneFaint:
		return th.Faint
	case ui.ToneAccent:
		return th.Accent
	case ui.ToneGood:
		return th.Good
	case ui.ToneWarn:
		return th.Warn
	case ui.ToneBad:
		return th.Bad
	}
	return th.Text
}

// ---- notice ----

// noticeW is .notice: an icon and text in a bordered box; kind "info",
// "warn", "bad" or "".
type noticeW struct {
	ui.Node
	kind, icon string
	strong     string
	label      *ui.Label
}

func notice(kind, icon, strong, text string) *noticeW {
	n := &noticeW{kind: kind, icon: icon, strong: strong}
	if strong != "" {
		text = strong + " " + text
	}
	n.label = &ui.Label{Text: strings.TrimSpace(text), Size: 11, Wrap: true, LineHeight: 1.5}
	n.label.ColorFn = func(x *ui.Ctx) ui.Color { return n.fg(x) }
	n.Children = []ui.Widget{n.label}
	return n
}

func (n *noticeW) fg(x *ui.Ctx) ui.Color {
	switch n.kind {
	case "info":
		return x.Theme.Accent
	case "warn":
		return x.Theme.Warn
	case "bad":
		return x.Theme.Bad
	}
	return x.Theme.Muted
}

func (n *noticeW) colors(x *ui.Ctx) (bg, border ui.Color) {
	t := x.Theme
	switch n.kind {
	case "info":
		return t.AccentBg, t.Border
	case "warn":
		return ui.Mix(t.Warn, 0.06, t.Panel), ui.Mix(t.Warn, 0.30, t.Border)
	case "bad":
		return t.Panel2, ui.Mix(t.Bad, 0.25, t.Border)
	}
	return t.Panel2, t.Border
}

// iconW is the room the icon takes (none for a notice without one).
func (n *noticeW) iconW() float64 {
	if n.icon == "" {
		return 0
	}
	return 16 + 9
}

func (n *noticeW) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	s := n.label.Measure(x, ui.Size{W: a.W - 26 - n.iconW(), H: math.Inf(1)})
	return ui.Size{W: a.W, H: math.Max(s.H, 17) + 22}
}

func (n *noticeW) Layout(x *ui.Ctx, r ui.Rect) {
	n.Bounds = r
	n.label.Layout(x, ui.Rect{X: r.X + 13 + n.iconW(), Y: r.Y + 11, W: r.W - 26 - n.iconW(), H: r.H - 22})
}

func (n *noticeW) Paint(x *ui.Ctx, c ui.Canvas) {
	bg, border := n.colors(x)
	c.FillRoundRect(n.Bounds, 8, bg)
	c.StrokeRoundRect(n.Bounds, 8, 1, border)
	if n.icon != "" {
		drawIcon(c, n.icon, ui.Rect{X: n.Bounds.X + 13, Y: n.Bounds.Y + 12, W: 16, H: 16}, n.fg(x))
	}
	n.label.Paint(x, c)
}

func (n *noticeW) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- data grid ----

// kvGrid is .data-grid of .data-item: two equal columns of key (10 px
// faint) over value (11 px mono), each value with a copy control when
// value-copy.js would add one.
type kvGrid struct {
	ui.Node
	items [][2]string
	vals  []*ui.Label
	rects []ui.Rect
	hover int
	// SpanLast lets an odd last item take the whole row (grid-column:1/-1).
	SpanLast bool
	// Compact is the local network page's grid: no copy-button minimum
	// height, so a one-line cell is 54 px.
	Compact bool
}

var (
	reNonDataLabel  = regexp.MustCompile(`(?i)^(?:tools?|actions?|result|status|state|type|record|hop|asc|sort|controls?|options?|elapsed|duration|count|records?|rtt)$`)
	reInformational = regexp.MustCompile(`(?i)^(?:timeout|ttl_expired|destination|completed|failed|success|error|warning|info|pending|running|stopped|not applicable|lookup timed out)$`)
	reSensitive     = regexp.MustCompile(`(?i)password|passphrase|private[\s_-]*key|secret|credential|(?:access|refresh|api|auth|session)[\s_-]*token|api[\s_-]*key|^key$`)
	rePlaceholder   = regexp.MustCompile(`(?i)^(?:[-\x{2013}\x{2014}]|true|false|yes|no|n/a|null|undefined|not reported|not measured|not available|not loaded|not checked|unavailable|loading|checking|no data|unknown|none)$`)
	reLetterDigit   = regexp.MustCompile(`[\pL\pN]`)
)

// valueCopyable is value-copy.js captureContext's test.
func valueCopyable(label, value string) bool {
	v := strings.TrimSpace(value)
	if reSensitive.MatchString(label) || reNonDataLabel.MatchString(label) {
		return false
	}
	return v != "" && !rePlaceholder.MatchString(v) && !reInformational.MatchString(v) && reLetterDigit.MatchString(v)
}

func kvGridOf(items [][2]string) *kvGrid {
	g := &kvGrid{items: items, hover: -1}
	for _, it := range items {
		l := &ui.Label{Text: it[1], Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.45}
		g.vals = append(g.vals, l)
	}
	return g
}

// valTop is where a value starts in its cell: the local network page's
// compact grid (.local-kv) puts it 1 px higher, under a 13 px label line.
func (g *kvGrid) valTop() float64 {
	if g.Compact {
		return 10 + 13 + 4
	}
	return 10 + 15 + 3
}

func (g *kvGrid) copyLift() float64 {
	if g.Compact {
		return 3
	}
	return 0
}

func (g *kvGrid) colW(w float64) float64 { return (w - 2 - 1) / 2 }

func (g *kvGrid) valW(i int, cw float64) float64 {
	w := cw - 24
	if valueCopyable(g.items[i][0], g.items[i][1]) {
		w -= 28
	}
	return w
}

func (g *kvGrid) cellH(x *ui.Ctx, i int, cw float64) float64 {
	h := g.vals[i].Measure(x, ui.Size{W: g.valW(i, cw), H: math.Inf(1)}).H
	if g.Compact {
		return 10 + 13 + 4 + h + 10
	}
	if valueCopyable(g.items[i][0], g.items[i][1]) {
		h = math.Max(h, 22)
	}
	return 10 + 15 + 3 + h + 10
}

func (g *kvGrid) spans(i int) bool {
	return g.SpanLast && i == len(g.items)-1 && i%2 == 0
}

func (g *kvGrid) rowsH(x *ui.Ctx, w float64) []float64 {
	cw := g.colW(w)
	var out []float64
	for i := 0; i < len(g.items); i += 2 {
		if g.spans(i) {
			out = append(out, g.cellH(x, i, 2*cw+1))
			continue
		}
		h := g.cellH(x, i, cw)
		if i+1 < len(g.items) {
			h = math.Max(h, g.cellH(x, i+1, cw))
		}
		out = append(out, h)
	}
	return out
}

func (g *kvGrid) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	h := 2.0
	rows := g.rowsH(x, a.W)
	for i, rh := range rows {
		h += rh
		if i < len(rows)-1 {
			h++
		}
	}
	return ui.Size{W: a.W, H: h + 13}
}

func (g *kvGrid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	cw := g.colW(r.W)
	y := r.Y + 1
	g.rects = g.rects[:0]
	for ri, rh := range g.rowsH(x, r.W) {
		for k := 0; k < 2; k++ {
			i := ri*2 + k
			if i >= len(g.items) {
				break
			}
			cx := r.X + 1 + float64(k)*(cw+1)
			w := cw
			if g.spans(i) {
				w = 2*cw + 1
			}
			g.rects = append(g.rects, ui.Rect{X: cx, Y: y, W: w, H: rh})
			g.vals[i].Layout(x, ui.Rect{X: cx + 12, Y: y + g.valTop(), W: g.valW(i, w), H: rh - g.valTop() - 10})
		}
		y += rh + 1
	}
}

func (g *kvGrid) box() ui.Rect {
	b := g.Bounds
	b.H -= 13
	return b
}

func (g *kvGrid) copyRect(i int) ui.Rect {
	c := g.rects[i]
	return ui.Rect{X: c.X + c.W - 12 - 22, Y: c.Y + g.valTop() - g.copyLift(), W: 22, H: 22}
}

func (g *kvGrid) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := g.box()
	c.StrokeRoundRect(b, 8, 1, t.Line)
	cw := g.colW(b.W)
	rows := (len(g.items) + 1) / 2
	if len(g.rects) > 0 {
		h := b.H - 2
		if n := len(g.rects); g.spans(n - 1) {
			h = g.rects[n-1].Y - b.Y - 1
		}
		c.FillRect(ui.Rect{X: b.X + 1 + cw, Y: b.Y + 1, W: 1, H: h}, t.Line)
	}
	kf := t.SansFont(10, ui.WeightNormal)
	for i, r := range g.rects {
		if i/2 < rows-1 {
			c.FillRect(ui.Rect{X: r.X, Y: r.Y + r.H, W: r.W, H: 1}, t.Line)
		}
		key := g.items[i][0]
		if isTimeKey(lowerFirst(strings.ReplaceAll(key, " ", ""))) {
			key = "Recorded (" + timeZoneLabel() + ")"
		}
		c.Text(kf, t.Faint, r.X+12, r.Y+10, ui.TextFits(c, kf, key, r.W-24))
		g.vals[i].Paint(x, c)
		if valueCopyable(g.items[i][0], g.items[i][1]) {
			cr := g.copyRect(i)
			col := t.Muted
			if g.hover == i {
				c.FillRoundRect(cr, 4, t.Hover)
				col = t.Text
			}
			drawIcon(c, "copy", ui.Rect{X: cr.X + 4, Y: cr.Y + 4, W: 14, H: 14}, col)
		}
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func (g *kvGrid) Event(x *ui.Ctx, e *ui.Event) bool {
	hit := -1
	for i := range g.rects {
		if valueCopyable(g.items[i][0], g.items[i][1]) && g.copyRect(i).Contains(e.Pos) {
			hit = i
		}
	}
	switch e.Kind {
	case ui.MouseMove:
		if hit != g.hover {
			g.hover = hit
			x.Invalidate()
		}
		if hit >= 0 {
			g.Cursor = ui.CursorHand
		} else {
			g.Cursor = ui.CursorArrow
		}
		return hit >= 0
	case ui.MouseDown:
		return hit >= 0
	case ui.MouseUp:
		if hit >= 0 && e.Button == ui.ButtonLeft {
			for _, env := range envs {
				env.copyText(g.items[hit][1])
				break
			}
			return true
		}
	}
	return false
}

// ---- compact stats ----

// statRow is .result-stats of .result-stat: a value over its name.
type statRow struct {
	ui.Node
	items [][3]string // name, value, class (good, bad, info)
	// Joined draws one box divided into cells (.subnet-stats).
	Joined bool
}

func compactStats(items ...[3]string) *statRow { return &statRow{items: items} }

func (s *statRow) cellW(w float64) (float64, int) {
	n := len(s.items)
	cols := n
	for cols > 1 && (w-float64(cols-1)*8)/float64(cols) < 120 {
		cols--
	}
	return (w - float64(cols-1)*8) / float64(cols), cols
}

func (s *statRow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	if s.Joined {
		return ui.Size{W: a.W, H: 72 + 12}
	}
	_, cols := s.cellW(a.W)
	rows := (len(s.items) + cols - 1) / cols
	return ui.Size{W: a.W, H: float64(rows)*58 + float64(rows-1)*8 + 12}
}

func (s *statRow) Layout(_ *ui.Ctx, r ui.Rect) { s.Bounds = r }

func (s *statRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	if s.Joined {
		r := s.Bounds
		r.H = 72
		c.FillRoundRect(r, 8, t.Panel2)
		c.StrokeRoundRect(r, 8, 1, t.Line)
		cw := r.W / float64(len(s.items))
		vf, nf := t.SansFont(19, ui.WeightBold), t.SansFont(11, ui.WeightNormal)
		for i, it := range s.items {
			x0 := r.X + float64(i)*cw
			if i > 0 {
				c.FillRect(ui.Rect{X: x0, Y: r.Y + 1, W: 1, H: r.H - 2}, t.Line)
			}
			c.Text(vf, t.Text, x0+16, r.Y+14, ui.TextFits(c, vf, it[1], cw-32))
			c.Text(nf, t.Muted, x0+16, r.Y+44, ui.TextFits(c, nf, it[0], cw-32))
		}
		return
	}
	cw, cols := s.cellW(s.Bounds.W)
	vf := t.SansFont(17, ui.WeightBold)
	nf := t.SansFont(10, ui.WeightNormal)
	for i, it := range s.items {
		r := ui.Rect{X: s.Bounds.X + float64(i%cols)*(cw+8), Y: s.Bounds.Y + float64(i/cols)*66, W: cw, H: 58}
		c.FillRoundRect(r, 8, t.Panel2)
		c.StrokeRoundRect(r, 8, 1, t.Line)
		col := t.Text
		switch it[2] {
		case "good":
			col = t.Good
		case "bad":
			col = t.Bad
		case "info":
			col = t.Accent
		}
		c.Text(vf, col, r.X+12, r.Y+9, ui.TextFits(c, vf, it[1], r.W-24))
		c.Text(nf, t.Muted, r.X+12, r.Y+35, ui.TextFits(c, nf, it[0], r.W-24))
	}
}

func (s *statRow) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- details and sections ----

// details is a <details> block in a result (the shared disclosure), its
// open state kept per key in memory as the page keeps open details across
// redraws.
var detailsOpen = map[string]bool{}

func details(key, title string, open bool, content ...ui.Widget) ui.Widget {
	if _, ok := detailsOpen[key]; !ok {
		detailsOpen[key] = open
	}
	body := ui.VBox(8, content...)
	body.Align = ui.AlignStretch
	d := ui.NewDisclosure(title, detailsOpen[key], body)
	d.SummarySize = 11
	d.Gap = 8
	d.OnToggle = func(open bool) { detailsOpen[key] = open }
	return d
}

// section is .data-section: an h3 (11 px muted) over its content.
func section(title string, content ...ui.Widget) ui.Widget {
	h := &ui.Label{Text: title, Size: 11, Weight: ui.WeightSemibold, Tone: ui.ToneMuted}
	b := ui.VBox(8, append([]ui.Widget{h}, content...)...)
	b.Align = ui.AlignStretch
	b.Style.Padding = ui.Insets{Top: 14, Bottom: 14}
	return b
}

// ---- generic objects (renderObject / renderStaticObject) ----

func displayFieldVisible(k string) bool {
	return !strings.HasPrefix(k, "_") && !contains([]string{"jobId", "eventId", "requestId", "ownerInstanceId", "viewId"}, k)
}

func displayEntries(o *jobj, skip map[string]bool) []string {
	_, hasIf := o.get("interface")
	var out []string
	for _, k := range o.keys {
		if !displayFieldVisible(k) || skip[k] || (hasIf && (k == "interfaceName" || k == "interfaceDescription")) {
			continue
		}
		out = append(out, k)
	}
	return out
}

func displayKeys(rows []jv) []string {
	var keys []string
	seen := map[string]bool{}
	for _, r := range rows {
		if o, ok := r.(*jobj); ok {
			for _, k := range o.keys {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	var filtered, times []string
	for _, k := range keys {
		if !displayFieldVisible(k) || (seen["interface"] && (k == "interfaceName" || k == "interfaceDescription")) {
			continue
		}
		if isTimeKey(k) {
			times = append(times, k)
			continue
		}
		filtered = append(filtered, k)
	}
	if len(times) > 0 {
		n := 12 - len(times)
		if n < 0 {
			n = 0
		}
		if len(filtered) > n {
			filtered = filtered[:n]
		}
		return append(filtered, times...)
	}
	if len(filtered) > 12 {
		filtered = filtered[:12]
	}
	return filtered
}

func displayValue(row jv, k string) jv {
	if k == "interface" && (fieldStr(row, "interfaceName") != "" || fieldStr(row, "interfaceDescription") != "") {
		return recordedInterfaceLabel(row)
	}
	return field(row, k)
}

func recordedInterfaceLabel(row jv) string {
	raw := ""
	if v := field(row, "interface"); v != nil {
		raw = strings.TrimSpace(jvScalar(v))
	}
	name := strings.TrimSpace(fieldStr(row, "interfaceName"))
	desc := strings.TrimSpace(fieldStr(row, "interfaceDescription"))
	idx := ""
	if v := field(row, "interfaceIndex"); v != nil {
		idx = jvString(v)
	}
	n := orText(name, orText(raw, func() string {
		if idx != "" {
			return "Interface " + idx
		}
		return ""
	}()))
	value := nameDescLabel(n, desc, "Not reported")
	if name != "" && raw != "" && name != raw {
		return value + " (" + raw + ")"
	}
	return value
}

// jvScalar is scalar() of an ordered JSON value.
func jvScalar(v jv) string {
	switch x := v.(type) {
	case *jobj, []jv:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return scalar(v)
}

// jvString is String(v).
func jvString(v jv) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return jsNumber(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// kvItems makes data-grid items of an object's simple members.
func kvItems(o *jobj, keys []string) [][2]string {
	var items [][2]string
	for _, k := range keys {
		v := displayValue(o, k)
		text := jvScalar(v)
		if isTimeKey(k) {
			text = timeCell(v, true)
		}
		items = append(items, [2]string{label(k), text})
	}
	return items
}

// renderObject is renderObject(obj, depth, skip, path).
func (e *env) renderObject(jd *jobData, obj jv, depth int, skip map[string]bool, path string) []ui.Widget {
	if depth > 4 {
		return e.renderStatic(obj, depth, skip)
	}
	switch x := obj.(type) {
	case []jv:
		if len(x) == 0 {
			return []ui.Widget{&ui.Label{Text: "No entries.", Size: 13, Tone: ui.ToneMuted}}
		}
		allRecords := true
		for _, r := range x {
			if !isRecord(r) {
				allRecords = false
			}
		}
		if allRecords {
			keys := displayKeys(x)
			var cols []ListCol
			for _, k := range keys {
				k := k
				cols = append(cols, ListCol{ID: k, Name: label(k), Type: columnType(k), Mono: true,
					Value: func(row any) any { return displayValue(row, k) },
					Text: func(row any) string {
						v := displayValue(row, k)
						if isTimeKey(k) {
							return timeCell(v, true)
						}
						if v == nil {
							if _, ok := row.(*jobj).get(k); !ok {
								return "Not reported"
							}
						}
						return jvScalar(v)
					}})
			}
			def := ""
			if len(keys) > 0 {
				def = keys[0]
			}
			return []ui.Widget{e.resultTable(jd, path, cols, x, def, false, len(x) <= 25)}
		}
		var rows []any
		for i, v := range x {
			rows = append(rows, indexed{i, v})
		}
		parts := strings.Split(path, ".")
		cfg := &ListConfig{ID: "job:" + jd.j.ID + ":" + jd.j.Started + ":" + path, View: "result:" + jd.j.Tool + ":" + path, Name: label(parts[len(parts)-1]),
			Columns: []ListCol{
				{ID: "index", Name: "#", Type: "number", Value: func(r any) any { return float64(r.(indexed).i + 1) }},
				{ID: "value", Name: "Value", Type: "ip", Value: func(r any) any {
					v := r.(indexed).v
					if isPrimitive(v) {
						return v
					}
					b, _ := json.Marshal(v)
					return string(b)
				}, Text: func(r any) string { return jvScalar(r.(indexed).v) }},
			},
			Rows:        func() []any { return rows },
			Search:      func(r any) string { b, _ := json.Marshal(r.(indexed).v); return string(b) },
			DefaultSort: "index"}
		return []ui.Widget{e.dataList(cfg)}
	case *jobj:
		keys := displayEntries(x, skip)
		var simple, complex []string
		for _, k := range keys {
			if v, _ := x.get(k); isPrimitive(v) {
				simple = append(simple, k)
			} else {
				complex = append(complex, k)
			}
		}
		var out []ui.Widget
		if len(simple) > 0 {
			out = append(out, kvGridOf(kvItems(x, simple)))
		}
		for _, k := range complex {
			v, _ := x.get(k)
			out = append(out, section(label(k), e.renderObject(jd, v, depth+1, nil, path+"."+k)...))
		}
		return out
	}
	return e.renderStatic(obj, depth, skip)
}

type indexed struct {
	i int
	v jv
}

func columnType(id string) string {
	switch {
	case isTimeKey(id) || regexp.MustCompile(`(?i)(?:time|date|started|finished|created|updated|notbefore|notafter)`).MatchString(id):
		return "date"
	case regexp.MustCompile(`(?i)(?:port|pid|metric|count|length|bytes|ttl|sequence|hop|ms|latency|mtu|speed|usable)`).MatchString(id):
		return "number"
	case regexp.MustCompile(`(?i)(?:address|gateway|destination|subnet|remote|local|first|last|broadcast)`).MatchString(id):
		return "ip"
	}
	return ""
}

// renderStatic is renderStaticObject for values past the list depth.
func (e *env) renderStatic(obj jv, depth int, skip map[string]bool) []ui.Widget {
	if depth > 12 {
		return []ui.Widget{helpLine("Additional nested fields are available in Copy JSON or the exported report.")}
	}
	switch x := obj.(type) {
	case nil:
		return nil
	case []jv:
		if len(x) == 0 {
			return []ui.Widget{&ui.Label{Text: "No entries.", Size: 13, Tone: ui.ToneMuted}}
		}
		var out []ui.Widget
		for i, v := range x {
			if i >= 200 {
				out = append(out, helpLine("Showing 200 of "+itoa(len(x))+" entries. Export the report for the complete list."))
				break
			}
			if isPrimitive(v) {
				out = append(out, &ui.Label{Text: "• " + jvScalar(v), Size: 11, Tone: ui.ToneText, Wrap: true})
				continue
			}
			out = append(out, section("Entry "+itoa(i+1), e.renderStatic(v, depth+1, nil)...))
		}
		return out
	case *jobj:
		keys := displayEntries(x, skip)
		var simple []string
		var out []ui.Widget
		for _, k := range keys {
			if v, _ := x.get(k); isPrimitive(v) {
				simple = append(simple, k)
			}
		}
		if len(simple) > 0 {
			out = append(out, kvGridOf(kvItems(x, simple)))
		}
		for _, k := range keys {
			if v, _ := x.get(k); !isPrimitive(v) {
				out = append(out, details("static:"+k+itoa(depth), label(k), false, e.renderStatic(v, depth+1, nil)...))
			}
		}
		return out
	}
	return []ui.Widget{&ui.Label{Text: jvScalar(obj), Size: 11, Tone: ui.ToneText, Wrap: true}}
}

// resultTable is resultTable(j, name, columns, rows, options): a data list
// of a result's rows, with the recorded time column when rows carry times.
func (e *env) resultTable(jd *jobData, name string, cols []ListCol, rows []jv, defSort string, desc, noToolbar bool) *DataList {
	cfg, rf := e.resultListConfig(jd, name, cols, func() []jv { return rows }, defSort, desc, noToolbar)
	d := e.dataList(cfg)
	rf.list = d
	return d
}

// resultListConfig is the data list of a result table, with the result
// filters' status select (result-filters.js controls) among its tools.
// The caller sets the filters' list once it is made.
func (e *env) resultListConfig(jd *jobData, name string, cols []ListCol, rowsOf func() []jv, defSort string, desc, noToolbar bool) (*ListConfig, *resultFilters) {
	j := jd.j
	rows := rowsOf()
	hasTime := false
	for _, c := range cols {
		if isTimeKey(c.ID) {
			hasTime = true
		}
	}
	if !hasTime {
		recorded := false
		for _, r := range rows {
			if recordedTime(r) != "" {
				recorded = true
				break
			}
		}
		if recorded {
			kind := "Recorded"
			if snapshotTool(j) {
				kind = "Snapshot"
			}
			compactTime := name == "samples"
			cols = append(cols, ListCol{ID: "time", Name: kind + " (" + timeZoneLabel() + ")", Type: "date", Mono: true,
				Value: func(r any) any { return recordedTime(r) },
				Text:  func(r any) string { return timeCell(recordedTime(r), !compactTime) }})
		}
	}
	cols = valueCopyColumns(cols)
	tool := j.Tool
	view := "result:" + j.Tool + ":" + name
	rf := &resultFilters{e: e, view: view, tool: tool, stats: field(jd.d, "statistics"), rowsOf: rowsOf}
	cfg := &ListConfig{ID: "job:" + j.ID + ":" + j.Started + ":" + name, View: view, Name: label(name),
		Columns: cols, Rows: rf.rows, DefaultSort: defSort, DefaultDesc: desc, NoTools: noToolbar,
		Search:  func(r any) string { b, _ := json.Marshal(r); return string(b) },
		Results: true, Tone: func(r any) string { return rowSeverity(r, tool) },
		Extra: rf.matches, OnReset: rf.clear}
	if !noToolbar {
		rf.sel = ui.NewSelect(nil, "all", func(v string) {
			p := e.resultFilter(view)
			if v == p.Status && p.Statistic == "" {
				v = "all"
			}
			e.setResultFilter(view, rfPref{Status: v, Type: p.Type})
			rf.changed()
		})
		rf.sel.Small = true
		rf.sel.Label = "Filter " + label(name) + " by detailed status"
		cfg.Tools = append(cfg.Tools, rf.sel)
	}
	rf.sync()
	return cfg, rf
}

// resultFilters holds a result table's status and statistic filters.
type resultFilters struct {
	e      *env
	view   string
	tool   string
	stats  jv
	rowsOf func() []jv
	sel    *ui.Select
	list   *DataList
	// onChange runs after a filter changed (the graph repaints).
	onChange func()
	cacheOf  []jv
	ctx      *rfContext
	index    map[*jobj]int
	all      []any
}

func (rf *resultFilters) data() {
	rows := rf.rowsOf()
	if rf.ctx != nil && len(rows) == len(rf.cacheOf) && (len(rows) == 0 || &rows[0] == &rf.cacheOf[0]) {
		return
	}
	rf.cacheOf = rows
	rf.ctx = newRFContext(rows, rf.tool, rf.stats)
	rf.index = make(map[*jobj]int, len(rows))
	rf.all = make([]any, len(rows))
	for i, r := range rows {
		if o, ok := r.(*jobj); ok {
			rf.index[o] = i
		}
		rf.all[i] = r
	}
}

func (rf *resultFilters) rows() []any {
	rf.data()
	return rf.all
}

func (rf *resultFilters) pref() rfPref { return rf.e.resultFilter(rf.view) }

func (rf *resultFilters) matches(r any) bool {
	rf.data()
	p := rf.pref()
	if p.Status == "all" && p.Statistic == "" {
		return true
	}
	i := -1
	if o, ok := r.(*jobj); ok {
		if n, ok := rf.index[o]; ok {
			i = n
		}
	}
	return rfMatches(p, r, i, rf.tool, rf.ctx)
}

// active is current().active: any filter, the list's query included.
func (rf *resultFilters) active() bool {
	p := rf.pref()
	if p.Status != "all" || p.Type != "all" || p.Statistic != "" {
		return true
	}
	lp := rf.e.listPref(rf.view, "", false)
	return strings.TrimSpace(lp.Query) != ""
}

func (rf *resultFilters) clear() {
	rf.e.setResultFilter(rf.view, rfPref{})
	rf.sync()
	if rf.onChange != nil {
		rf.onChange()
	}
}

func (rf *resultFilters) changed() {
	rf.sync()
	if rf.list != nil {
		rf.list.page = 0
		rf.list.Refresh()
	}
	if rf.onChange != nil {
		rf.onChange()
	}
}

// sync fills the status select: the statuses present plus a chosen one
// that is not ("(not in current results)").
func (rf *resultFilters) sync() {
	if rf.sel == nil {
		return
	}
	p := rf.pref()
	statuses := rfStatuses(rf.rowsOf(), rf.tool)
	opts := []ui.Option{{Value: "all", Text: "All statuses"}}
	present := false
	for _, s := range statuses {
		opts = append(opts, ui.Option{Value: s, Text: statusLabel(s)})
		present = present || s == p.Status
	}
	if p.Status != "all" && !present {
		opts = append(opts, ui.Option{Value: p.Status, Text: statusLabel(p.Status) + " (not in current results)"})
	}
	rf.sel.Options, rf.sel.Value = opts, p.Status
	rf.sel.Hidden = len(statuses) == 0 && p.Status == "all" && p.Statistic == ""
}

// valueCopyColumns gives each text column of a result table value-copy.js's
// copy button, for values worth copying.
func valueCopyColumns(cols []ListCol) []ListCol {
	out := make([]ListCol, len(cols))
	for i, c := range cols {
		if c.Pill == nil && c.Button == nil && c.Check == nil && c.Copy == nil && c.Icon == nil {
			c := c
			c.Copy = func(row any) string {
				if t := c.text(row); valueCopyable(c.Name, t) {
					return t
				}
				return ""
			}
			c.CopyAtEnd = true
			out[i] = c
			continue
		}
		out[i] = c
	}
	return out
}

func snapshotTool(j *appstate.Job) bool {
	return contains([]string{"routes", "arp", "connections", "wifi", "ipconfig"}, j.Tool)
}

// ---- per-tool views ----

func numberOf(v jv) (float64, bool) {
	f, ok := v.(float64)
	return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func msText(v jv) string {
	if f, ok := numberOf(v); ok {
		return num(f, 2) + " ms"
	}
	return "Not measured"
}

func resolvedGrid(jd *jobData) ui.Widget {
	addr := fieldStr(jd.d, "address")
	if addr == "" {
		return nil
	}
	items := [][2]string{{"Resolved IP address", addr}}
	if jd.j.Target != "" && jd.j.Target != addr {
		items = append(items, [2]string{"Hostname", jd.j.Target})
	}
	return kvGridOf(items)
}

func appendW(out []ui.Widget, ws ...ui.Widget) []ui.Widget {
	for _, w := range ws {
		if w != nil {
			if g, ok := w.(*kvGrid); ok && g == nil {
				continue
			}
			out = append(out, w)
		}
	}
	return out
}

// renderSamples is the Ping / Connection monitor view: the run statistics,
// the response-time graph and the samples (graph-workspace.js).
func (e *env) renderSamples(jd *jobData) []ui.Widget {
	j, d := jd.j, jd.d
	samples := jd.list("samples", "sample")
	stats := sampleStatistics(field(d, "statistics"), samples)
	var out []ui.Widget
	if len(samples) == 0 {
		out = append(out, newSampleStats(j, stats))
		out = append(out, &ui.Label{Text: "Waiting for the first sample.", Size: 13, Tone: ui.ToneMuted})
	} else {
		out = append(out, e.graphFor(jd, samples))
	}
	var notes []ui.Widget
	if n, _ := toNumber(j.Options["count"]); j.Options["count"] != nil && n == 0 {
		t := "This run used Run until stopped mode."
		if j.Running() {
			t = "Running until stopped. Use Stop to finish this run."
		}
		notes = append(notes, helpLine(t))
	}
	if stats.sent > float64(len(samples)) {
		notes = append(notes, helpLine("Showing the latest "+num(float64(len(samples)), 0)+" of "+num(stats.sent, 0)+" samples. Statistics cover the complete run."))
	}
	if g := resolvedGrid(jd); g != nil {
		notes = append([]ui.Widget{g}, notes...)
	}
	if len(notes) > 0 {
		out = append(out, details("run:"+j.ID, "Run details", len(samples) == 0, notes...))
	}
	return out
}

func sampleStatus(r jv) string {
	if s := fieldStr(r, "status"); s != "" {
		return s
	}
	if field(r, "success") == true {
		return "Reply"
	}
	return "No response"
}

type sampleStats struct {
	sent, received, lost, loss float64
	min, max, avg              float64
	hasRTT                     bool
}

// sampleStatistics is d.statistics, else sampleStats(samples).
func sampleStatistics(s jv, samples []jv) sampleStats {
	var out sampleStats
	if isRecord(s) {
		out.sent, _ = numberOf(field(s, "sent"))
		out.received, _ = numberOf(field(s, "received"))
		out.lost, _ = numberOf(field(s, "lost"))
		out.loss, _ = numberOf(field(s, "lossPercent"))
		var ok1, ok2, ok3 bool
		out.min, ok1 = numberOf(field(s, "minMs"))
		out.max, ok2 = numberOf(field(s, "maxMs"))
		out.avg, ok3 = numberOf(field(s, "avgMs"))
		out.hasRTT = ok1 && ok2 && ok3
		return out
	}
	out.sent = float64(len(samples))
	total, count := 0.0, 0
	out.min, out.max = math.Inf(1), math.Inf(-1)
	for _, x := range samples {
		if field(x, "success") != true {
			continue
		}
		out.received++
		if v, ok := numberOf(field(x, "rttMs")); ok {
			count++
			total += v
			out.min = math.Min(out.min, v)
			out.max = math.Max(out.max, v)
		}
	}
	out.lost = out.sent - out.received
	if out.sent > 0 {
		out.loss = out.lost / out.sent * 100
	}
	if count > 0 {
		out.avg = total / float64(count)
		out.hasRTT = true
	}
	return out
}

func newSampleStats(j *appstate.Job, s sampleStats) ui.Widget {
	ms := func(v float64) string {
		if !s.hasRTT {
			return "-"
		}
		return num(v, 2) + " ms"
	}
	lossCls := "good"
	if s.loss > 0 {
		lossCls = "bad"
	}
	return compactStats(
		[3]string{"Total elapsed", elapsedText(j.Started, j.Finished, j.Running()), ""},
		[3]string{"Sent", num(s.sent, 0), "info"},
		[3]string{"Received", num(s.received, 0), "good"},
		[3]string{"Loss", num(s.loss, 1) + "%", lossCls},
		[3]string{"Minimum", ms(s.min), "info"},
		[3]string{"Average", ms(s.avg), "info"},
		[3]string{"Maximum", ms(s.max), "info"},
	)
}

// renderTCP is the TCP port check view.
func (e *env) renderTCP(jd *jobData) []ui.Widget {
	ports := jd.list("ports", "port")
	count := func(state string) float64 {
		n := 0.0
		for _, p := range ports {
			if fieldStr(p, "state") == state {
				n++
			}
		}
		return n
	}
	pick := func(key, state string) string {
		if f, ok := numberOf(field(jd.d, key)); ok {
			return num(f, 0)
		}
		return num(count(state), 0)
	}
	stats := compactStats(
		[3]string{"Checked", num(float64(len(ports)), 0), "info"},
		[3]string{"Open", pick("openCount", "open"), "good"},
		[3]string{"Closed", pick("closedCount", "closed"), "bad"},
		[3]string{"Timeout", pick("timeoutCount", "timeout"), "bad"},
	)
	cols := []ListCol{
		{ID: "port", Name: "Port", Type: "number", Mono: true, Value: func(r any) any { return field(r, "port") }, Text: func(r any) string { return jvString(field(r, "port")) }},
		{ID: "service", Name: "Common service", Value: func(r any) any { return field(r, "service") }},
		{ID: "state", Name: "Result", Value: func(r any) any { return field(r, "state") }, Pill: func(r any) (string, string) {
			return fieldStr(r, "state"), label(fieldStr(r, "state"))
		}},
		{ID: "latencyMs", Name: "Connect time", Type: "number", Value: func(r any) any {
			if fieldStr(r, "state") == "open" {
				return field(r, "latencyMs")
			}
			return nil
		}, Text: func(r any) string {
			if fieldStr(r, "state") == "open" {
				return msText(field(r, "latencyMs"))
			}
			return "Not measured"
		}},
		{ID: "address", Name: "Address / detail", Type: "ip", Mono: true, Value: func(r any) any { return fieldStr(r, "address") }, Text: func(r any) string {
			var parts []string
			for _, k := range []string{"address", "error"} {
				if s := fieldStr(r, k); s != "" {
					parts = append(parts, s)
				}
			}
			return strings.Join(parts, " · ")
		}},
	}
	t := e.resultTable(jd, "ports", cols, ports, "port", false, true)
	if jd.j.Running() {
		t.cfg.Empty = "Waiting for port results."
	} else {
		t.cfg.Empty = "No port results were recorded."
	}
	t.Refresh()
	return []ui.Widget{stats, t}
}

// renderTrace is the Trace route view.
func (e *env) renderTrace(jd *jobData) []ui.Widget {
	var out []ui.Widget
	if g := resolvedGrid(jd); g != nil {
		out = append(out, g)
	}
	if jd.d != nil {
		if field(jd.d, "reached") == true {
			out = append(out, notice("info", "check", "", "Destination reached."), vgap(12))
		} else {
			out = append(out, notice("bad", "info", "", "The destination did not return a final response within this trace."), vgap(12))
		}
	}
	hops := jd.list("hops", "hop")
	if len(hops) == 0 {
		t := "No hops were recorded."
		if jd.j.Running() {
			t = "Waiting for the first hop."
		}
		return append(out, &ui.Label{Text: t, Size: 13, Tone: ui.ToneMuted})
	}
	cols := []ListCol{
		{ID: "hop", Name: "Hop", Type: "number", Value: func(r any) any { return field(r, "hop") }, Text: func(r any) string { return jvString(field(r, "hop")) }},
		{ID: "address", Name: "IP address", Type: "ip", Mono: true, Value: func(r any) any { return field(r, "address") }, Text: func(r any) string { return orText(fieldStr(r, "address"), "Not reported") }},
		{ID: "hostname", Name: "Hostname", Value: func(r any) any { return fieldStr(r, "hostname") }, Text: func(r any) string {
			if h := fieldStr(r, "hostname"); h != "" {
				return h
			}
			switch fieldStr(r, "hostnameStatus") {
			case "disabled":
				return "Not requested"
			case "timeout":
				return "Lookup timed out"
			case "cancelled":
				return "Lookup cancelled"
			}
			if fieldStr(r, "address") == "" {
				return "No response"
			}
			return "Not resolved"
		}},
		{ID: "status", Name: "Result", Value: func(r any) any { return traceResult(r) }, Pill: func(r any) (string, string) {
			return severityPill(rowSeverity(r, "trace")), traceResult(r)
		}},
		{ID: "rttMs", Name: "RTT", Type: "number", Value: func(r any) any { return hopRTT(r) }, Text: func(r any) string {
			if v, ok := hopRTT(r).(float64); ok {
				return num(v, 2) + " ms"
			}
			return "Not measured"
		}},
		{ID: "samples", Name: "Probe results", Value: func(r any) any { return probeResults(r) }, Text: func(r any) string { return probeResults(r) }},
	}
	return append(out, e.resultTable(jd, "hops", cols, hops, "hop", false, true))
}

// traceResult is a hop's Result: Destination, Hop replied for a hop that
// answered with ttl_expired, else its own status.
func traceResult(r jv) string {
	st := fieldStr(r, "status")
	switch {
	case field(r, "reached") == true:
		return "Destination"
	case fieldStr(r, "address") != "" && st == "ttl_expired":
		return "Hop replied"
	case st != "":
		return st
	}
	return "No response"
}

// probeResults lists each probe: its round trip, or its status.
func probeResults(r jv) string {
	a, _ := field(r, "samples").([]jv)
	var parts []string
	for _, s := range a {
		v, ok := numberOf(field(s, "rttMs"))
		if field(s, "success") == true || ok && v > 0 {
			parts = append(parts, num(v, 2)+" ms")
		} else {
			parts = append(parts, orText(fieldStr(s, "status"), "No response"))
		}
	}
	return strings.Join(parts, " / ")
}

// hopRTT is the hop's round trip: rttMs, else the best of its probes.
func hopRTT(r jv) any {
	if v, ok := numberOf(field(r, "rttMs")); ok {
		return v
	}
	if a, ok := field(r, "rtts").([]jv); ok {
		best := math.Inf(1)
		for _, x := range a {
			if v, ok := numberOf(x); ok {
				best = math.Min(best, v)
			}
		}
		if !math.IsInf(best, 1) {
			return best
		}
	}
	return nil
}

// renderDNS is the DNS lookup view.
func (e *env) renderDNS(jd *jobData) []ui.Widget {
	j, d := jd.j, jd.d
	var records []jv
	if a, ok := field(d, "records").([]jv); ok {
		records = a
	} else {
		for _, v := range jd.values("dns") {
			if a, ok := field(v, "records").([]jv); ok {
				records = append(records, a...)
			} else if fieldStr(v, "type") != "" && field(v, "value") != nil {
				records = append(records, v)
			}
		}
	}
	var out []ui.Widget
	var ips []string
	seen := map[string]bool{}
	for _, r := range records {
		t := strings.ToUpper(fieldStr(r, "type"))
		if t != "A" && t != "AAAA" {
			continue
		}
		v := strings.TrimSpace(orText(jvString(field(r, "value")), fieldStr(r, "address")))
		if v != "" && !seen[v] {
			seen[v] = true
			ips = append(ips, v)
		}
	}
	if len(ips) > 0 {
		k := "Resolved IP address"
		if len(ips) > 1 {
			k += "es"
		}
		out = append(out, kvGridOf([][2]string{{k, strings.Join(ips, ", ")}}))
	}
	if d != nil {
		elapsed := "-"
		if f, ok := numberOf(field(d, "elapsedMs")); ok {
			elapsed = num(f, 2)
		}
		out = append(out, kvGridOf([][2]string{
			{"Query", orText(fieldStr(d, "query"), j.Target)},
			{"Resolver", orText(fieldStr(d, "server"), "System resolver")},
			{"Elapsed", elapsed + " ms"},
			{"Records", itoa(len(records))},
		}))
	}
	if len(records) == 0 {
		t := "No DNS records returned."
		if j.Running() {
			t = "Waiting for DNS records."
		}
		return append(out, &ui.Label{Text: t, Size: 13, Tone: ui.ToneMuted})
	}
	withTTL := 0
	for _, r := range records {
		if field(r, "ttl") != nil {
			withTTL++
		}
	}
	note := itoa(withTTL) + " of " + itoa(len(records)) + " records include a resolver-reported TTL. TTLs can decrease in caches and vary by DNS server."
	if withTTL < len(records) {
		note += " To obtain TTLs, use a server with wire DNS access or the Windows system resolver."
	}
	out = append(out, helpLine(note), vgap(4))
	cols := []ListCol{
		{ID: "type", Name: "Record", Value: func(r any) any { return field(r, "type") }, Pill: func(r any) (string, string) { return "plain", fieldStr(r, "type") }},
		{ID: "name", Name: "Name", Value: func(r any) any { return orText(fieldStr(r, "name"), j.Target) }},
		{ID: "value", Name: "Value", Type: "ip", Mono: true, Value: func(r any) any { return field(r, "value") }, Text: func(r any) string { return jvString(field(r, "value")) }},
		{ID: "ttl", Name: "TTL", Type: "number", Value: func(r any) any { return field(r, "ttl") }, Text: func(r any) string {
			if v := field(r, "ttl"); v != nil {
				return jvString(v) + " s"
			}
			return "Unavailable"
		}},
		{ID: "details", Name: "Details", NoSort: true, Muted: true, Text: dnsRecordMeta},
		{ID: "section", Name: "Section", Value: func(r any) any { return orText(fieldStr(r, "section"), "answer") }},
	}
	return append(out, e.resultTable(jd, "records", cols, records, "type", false, true))
}

// dnsRecordMeta is the Details cell's summary line (dnsRecordMeta).
func dnsRecordMeta(r any) string {
	meta, ok := field(r, "details").(*jobj)
	if !ok || len(meta.keys) == 0 {
		return "-"
	}
	get := func(k string) string {
		v, _ := meta.get(k)
		if v == nil {
			return ""
		}
		return jvString(v)
	}
	var head string
	switch fieldStr(r, "type") {
	case "SOA":
		head = "Serial " + get("serial")
	case "MX":
		head = "Priority " + get("preference")
	case "TXT":
		head = orText(get("purpose"), "Record fields")
	case "SRV":
		head = "Port " + get("port")
	case "CAA":
		head = orText(get("tag"), "CAA")
	default:
		head = "Details"
	}
	order := map[string][]string{"MX": {"preference", "mailExchanger"}, "SOA": {"serial", "primaryNameServer", "responsibleMailbox", "refreshSeconds", "retrySeconds", "expireSeconds", "minimumTTLSeconds"}, "SRV": {"priority", "weight", "port", "target"}, "CAA": {"tag", "flags", "issuer"}, "TXT": {"purpose"}}
	labels := map[string]string{"preference": "Priority", "mailExchanger": "Mail server", "serial": "Serial", "primaryNameServer": "Primary NS", "responsibleMailbox": "Responsible mailbox", "refreshSeconds": "Refresh", "retrySeconds": "Retry", "expireSeconds": "Expire", "minimumTTLSeconds": "Minimum TTL", "priority": "Priority", "weight": "Weight", "port": "Port", "target": "Target", "tag": "Tag", "flags": "Flags", "issuer": "Issuer", "purpose": "Purpose"}
	keys := append(append([]string{}, order[fieldStr(r, "type")]...), meta.keys...)
	seen := map[string]bool{}
	var parts []string
	for _, k := range keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		v, ok := meta.get(k)
		if !ok || v == nil {
			continue
		}
		s := jvString(v)
		if strings.HasSuffix(k, "Seconds") {
			s += " s"
		}
		parts = append(parts, orText(labels[k], k)+": "+s)
	}
	if len(parts) == 0 {
		return "-"
	}
	return "▸ " + head
}

// renderQuick is the Device check view: one card per check.
func (e *env) renderQuick(jd *jobData) []ui.Widget {
	checks := jd.list("checks", "check")
	if len(checks) == 0 {
		return nil
	}
	rows := make([]any, len(checks))
	for i, c := range checks {
		rows[i] = indexed{i, c}
	}
	cfg := &ListConfig{ID: "job:" + jd.j.ID + ":checks", View: "result:quick:checks", Name: "checks", NoTools: true,
		Columns: []ListCol{
			{ID: "order", Name: "Recorded order", Type: "number", Value: func(r any) any { return float64(r.(indexed).i + 1) }},
			{ID: "name", Name: "Check", Value: func(r any) any { return field(r.(indexed).v, "name") }},
			{ID: "status", Name: "Status", Value: func(r any) any { return field(r.(indexed).v, "status") }},
		},
		Rows: func() []any { return rows }, DefaultSort: "order", CardGap: 8,
		Search: func(r any) string { b, _ := json.Marshal(r.(indexed).v); return string(b) },
		Card:   func(r any) ui.Widget { return checkItem(r.(indexed).v) },
	}
	return []ui.Widget{e.dataList(cfg)}
}

// checkItem is .check-item.
func checkItem(row jv) ui.Widget {
	st := strings.ToLower(jvString(field(row, "status")))
	icon, tone := "info", ui.ToneMuted
	switch {
	case contains([]string{"ok", "success", "passed", "open", "reachable"}, st):
		icon, tone = "check", ui.ToneGood
	case contains([]string{"failed", "error"}, st):
		icon, tone = "close", ui.ToneBad
	}
	title := &ui.Label{Text: fieldStr(row, "name"), Size: 12, Weight: ui.WeightBold, Tone: ui.ToneText}
	title.Grow = 1
	head := ui.HBox(8, title, pill(jvString(field(row, "status")), ""))
	detail := &ui.Label{Text: jvString(field(row, "detail")), Size: 11, Tone: ui.ToneMuted, Wrap: true}
	text := ui.VBox(3, head, detail)
	text.Align = ui.AlignStretch
	text.Grow = 1
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{iconWidget(icon, 16, tone), text}}, Axis: ui.AxisRow, Gap: 11, Align: ui.AlignStart}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(12, 12), Border: x.Theme.Line, BorderW: 1, Radius: 8}
	}
	return b
}

// renderIdentity is renderDeviceIdentity.
func (e *env) renderIdentity(jd *jobData) []ui.Widget {
	d := jd.d.(*jobj)
	addr := orText(fieldStr(d, "address"), orText(fieldStr(d, "target"), jd.j.Target))
	host := strings.TrimSpace(fieldStr(d, "hostname"))
	hostText := host
	if hostText == "" {
		hostText = "Not resolved"
		if fieldStr(d, "hostnameStatus") == "disabled" {
			hostText = "Not requested"
		}
	}
	mac := rowMAC(fieldStr(d, "mac"))
	items := [][2]string{{"IP address", addr}, {"Hostname", hostText}}
	if a, ok := field(d, "hostnames").([]jv); ok {
		var more []string
		for _, h := range a {
			if s, ok := h.(string); ok && strings.TrimSpace(s) != "" && strings.TrimSpace(s) != host {
				more = append(more, s)
			}
		}
		if len(more) > 0 {
			items = append(items, [2]string{"Additional hostnames", strings.Join(more, ", ")})
		}
	}
	if s := fieldStr(d, "hostnameSource"); s != "" {
		items = append(items, [2]string{"Hostname source", s})
	}
	model := fieldStr(d, "model")
	if model == "" {
		var parts []string
		for _, k := range []string{"modelName", "modelNumber"} {
			if s := fieldStr(d, k); s != "" {
				parts = append(parts, s)
			}
		}
		model = orText(strings.Join(parts, " · "), "Not reported")
	}
	items = append(items,
		[2]string{"MAC address", orText(mac, "Not available")},
		[2]string{"Device manufacturer", orText(fieldStr(d, "manufacturer"), "Not reported")},
		[2]string{"Device model", model},
		[2]string{"Advertised device name (UPnP)", orText(fieldStr(d, "friendlyName"), "Not reported")},
		[2]string{"MAC vendor assignment", macVendorLabel(mac, fieldStr(d, "macKind"), fieldStr(d, "vendor"))},
	)
	out := []ui.Widget{kvGridOf(items)}
	en := targetEntry(addr, "identify")
	out = append(out, ui.HBox(0, e.entryToolsButton(en)), vgap(12))
	skip := map[string]bool{}
	for _, k := range []string{"address", "target", "hostname", "hostnames", "hostnameSource", "hostnameStatus", "hostnameNote", "mac", "manufacturer", "model", "modelName", "modelNumber", "friendlyName", "vendor", "identityMethod", "elapsedMs", "source", "recordedAt"} {
		skip[k] = true
	}
	return append(out, e.renderObject(jd, d, 0, skip, "data")...)
}

// macVendorLabel is macVendorLabel(row).
func macVendorLabel(mac, kind, vendor string) string {
	if mac == "" {
		return "Not available"
	}
	var first int
	for _, ch := range mac[:2] {
		first <<= 4
		switch {
		case ch >= '0' && ch <= '9':
			first |= int(ch - '0')
		case ch >= 'A' && ch <= 'F':
			first |= int(ch-'A') + 10
		}
	}
	k := strings.ToLower(kind)
	switch {
	case first&1 != 0:
		return "Group address"
	case first&2 != 0 || strings.Contains(k, "local") || strings.Contains(k, "random") || strings.Contains(k, "private"):
		return "Locally administered"
	}
	if strings.TrimSpace(vendor) != "" {
		return vendor
	}
	return "Unknown"
}

// renderHTTP is renderHttp(d).
func (e *env) renderHTTP(jd *jobData) []ui.Widget {
	d, _ := jd.d.(*jobj)
	if d == nil {
		return e.renderObject(jd, jd.d, 0, nil, "data")
	}
	var out []ui.Widget
	code, hasCode := d.get("statusCode")
	if !hasCode || code == nil {
		code, hasCode = d.get("status")
	}
	skip := map[string]bool{"bodyPreview": true, "body": true, "preview": true, "url": true, "finalUrl": true, "statusText": true, "headers": true, "redirects": true}
	if hasCode && code != nil {
		cls := "good"
		if f, _ := numberOf(code); f >= 400 {
			cls = "bad"
		}
		total := "-"
		el := firstOf(d, "elapsedMs", "durationMs")
		if f, ok := numberOf(el); ok {
			total = num(f, 2) + " ms"
		}
		by := firstOf(d, "bodyBytesRead", "bodyBytes", "bytesRead")
		bytesText := "-"
		if by != nil {
			bytesText = jvScalar(by)
		}
		out = append(out, compactStats([3]string{"HTTP status", jvScalar(code), cls}, [3]string{"Total time", total, ""}, [3]string{"Response bytes", bytesText, ""}))
		for _, k := range []string{"statusCode", "status"} {
			if v, ok := d.get(k); ok && v == code {
				skip[k] = true
			}
		}
		for _, k := range []string{"elapsedMs", "durationMs"} {
			if v, ok := d.get(k); ok && v == el {
				skip[k] = true
			}
		}
		for _, k := range []string{"bodyBytesRead", "bodyBytes", "bytesRead"} {
			if v, ok := d.get(k); ok && v == by {
				skip[k] = true
			}
		}
	}
	if f, u := fieldStr(d, "finalUrl"), fieldStr(d, "url"); f != "" && u != "" && f != u {
		out = append(out, kvGridOf([][2]string{{"Final URL", f}}))
	}
	out = append(out, e.renderObject(jd, d, 0, skip, "data")...)
	if a, ok := field(d, "redirects").([]jv); ok && len(a) > 0 {
		out = append(out, section("Redirects", e.renderObject(jd, a, 1, nil, "data.redirects")...))
	}
	if h, ok := field(d, "headers").(*jobj); ok && len(h.keys) > 0 {
		out = append(out, details("headers:"+jd.j.ID, "Headers · "+num(float64(len(h.keys)), 0), false, e.renderObject(jd, h, 1, nil, "data.headers")...))
	}
	if b := orText(fieldStr(d, "bodyPreview"), orText(fieldStr(d, "body"), fieldStr(d, "preview"))); b != "" {
		out = append(out, details("body:"+jd.j.ID, "Response body preview", false, &ui.Label{Text: b, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true}))
	}
	return out
}

func firstOf(o *jobj, keys ...string) jv {
	for _, k := range keys {
		if v, ok := o.get(k); ok && v != nil {
			return v
		}
	}
	return nil
}

// renderTLS is renderTLS(d).
func (e *env) renderTLS(jd *jobData) []ui.Widget {
	d, _ := jd.d.(*jobj)
	if d == nil {
		return e.renderObject(jd, jd.d, 0, nil, "data")
	}
	ver := field(d, "verification")
	verified := firstOf(d, "verified", "valid")
	if verified == nil {
		verified = field(ver, "valid")
		if verified == nil {
			verified = field(ver, "verified")
		}
	}
	var out []ui.Widget
	b, isBool := verified.(bool)
	visible := d
	if isBool {
		shown := orText(fieldStr(d, "verificationError"), orText(fieldStr(d, "verifyError"), fieldStr(ver, "error")))
		if b {
			out = append(out, notice("info", "shield", "Certificate validation passed.", shown), vgap(12))
		} else {
			out = append(out, notice("warn", "alert", "Certificate validation failed.", shown), vgap(12))
		}
		var drop []string
		for _, k := range []string{"verified", "valid"} {
			if v, ok := d.get(k); ok && v == verified {
				drop = append(drop, k)
			}
		}
		for _, k := range []string{"verificationError", "verifyError"} {
			if v, ok := d.get(k); ok && v == shown {
				drop = append(drop, k)
			}
		}
		visible = d.without(drop...)
		if vo, ok := ver.(*jobj); ok {
			var vd []string
			for _, k := range []string{"valid", "verified"} {
				if v, ok := vo.get(k); ok && v == verified {
					vd = append(vd, k)
				}
			}
			if v, ok := vo.get("error"); ok && v == shown {
				vd = append(vd, "error")
			}
			nv := vo.without(vd...)
			if len(nv.keys) == 0 {
				visible = visible.without("verification")
			} else {
				visible.set("verification", nv)
			}
		}
	}
	return append(out, e.renderObject(jd, visible, 0, nil, "data")...)
}

// renderWol is renderWol(j, d).
func renderWol(jd *jobData) []ui.Widget {
	d := jd.d
	mac := orText(fieldStr(d, "mac"), jd.j.Target)
	where := orText(fieldStr(d, "broadcast"), fieldStr(d, "address"))
	if p := field(d, "port"); p != nil && jvString(p) != "" && jvString(p) != "0" {
		where += ":" + jvString(p)
	}
	count, _ := numberOf(firstOf(asObj(d), "packets", "count"))
	sent := field(d, "sent") != false && fieldStr(d, "error") == ""
	var out []ui.Widget
	if sent {
		t := "Magic packet"
		if count > 1 {
			t += "s (" + num(count, 0) + ")"
		}
		t += " sent to " + mac
		if where != "" {
			t += " via " + where
		}
		out = append(out, notice("info", "check", "", t+"."), vgap(12))
	} else {
		out = append(out, notice("bad", "alert", "", orText(fieldStr(d, "error"), "The magic packet could not be sent.")), vgap(12))
	}
	if n := fieldStr(d, "note"); n != "" {
		out = append(out, helpLine(n))
	}
	return out
}

func asObj(v jv) *jobj {
	if o, ok := v.(*jobj); ok {
		return o
	}
	return newObj()
}

// sortedKeys is a helper for deterministic map output in tests.
func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// nameDescLabel is adapterLabel({name, description}, fallback).
func nameDescLabel(name, desc, fallback string) string {
	name, desc = strings.TrimSpace(name), strings.TrimSpace(desc)
	if name != "" && desc != "" && !strings.EqualFold(name, desc) {
		return name + " - " + desc
	}
	return orText(name, orText(desc, fallback))
}
