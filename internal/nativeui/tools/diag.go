package tools

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// The diagnostic workspace (#toolWorkspace in web/index.html): the test
// tabs, the command bar, the configuration sidebar and the results panel,
// for Test a target, Test a website, SMTP test and Wake on LAN.

func init() {
	for _, t := range targetTests {
		registerDiag(t)
		app.SetNavMember(t, "ping")
	}
	for _, t := range webTests {
		registerDiag(t)
		app.SetNavMember(t, "http")
	}
	registerDiag("smtp")
	registerDiag("wol")
	app.SetNavOpen("ping", func() string { return lastTest("targetTest", targetTests, "ping") })
	app.SetNavOpen("http", func() string { return lastTest("webTest", webTests, "http") })
}

// lastTest is targetTestPage()/webTestPage(): the last test the user opened.
func lastTest(key string, members []string, def string) string {
	for _, e := range envs {
		v := e.app.State.String(key, def)
		for _, m := range members {
			if m == v {
				return v
			}
		}
	}
	return def
}

func registerDiag(tool string) {
	app.Register(tool, app.Page{
		Title:      titleFor(tool),
		FullBleed:  true,
		Footer:     true,
		OwnHeading: true,
		Padding:    &ui.Insets{Top: 8, Right: 10, Bottom: 6, Left: 10},
		Build: func(s *app.Shell) ui.Widget {
			return newDiagPage(envOf(s), tool)
		},
	})
}

// ---- form values ----

func (e *env) forms() map[string]any {
	forms := map[string]any{}
	e.app.State.Get("forms", &forms)
	return forms
}

// formValue is state.forms[t][id] ?? the field's default.
func (e *env) formValue(tool string, f diagField) any {
	if m, ok := e.forms()[tool].(map[string]any); ok {
		if v, ok := m[f.ID]; ok && v != nil {
			return v
		}
	}
	return f.Value
}

func (e *env) formString(tool, id string) string {
	if m, ok := e.forms()[tool].(map[string]any); ok {
		if s, ok := m[id].(string); ok {
			return s
		}
	}
	return ""
}

func valueText(v any) string {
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
	return scalar(v)
}

func (t diagTool) fields() []diagField {
	return append(append([]diagField(nil), t.Primary...), t.Advanced...)
}

// toolOptions is toolOptions(t) without the password, plus the source.
func (e *env) toolOptions(tool string) map[string]any {
	out := map[string]any{}
	for _, f := range diagTools[tool].fields() {
		out[f.ID] = e.formValue(tool, f)
	}
	e.sourceRequestOptions(tool, out)
	return out
}

// currentTarget is currentTarget() for the single-target tools.
func (e *env) currentTarget(tool string) string {
	if networkMode(tool) {
		return e.networkRange()
	}
	if tool == "wol" {
		return e.formString("wol", "target")
	}
	return e.app.State.String("target", "")
}

func (e *env) setCurrentTarget(tool, v string) {
	if networkMode(tool) {
		e.setNetworkRange(v)
		return
	}
	if tool == "wol" {
		e.setForm("wol", "target", v)
		return
	}
	e.app.State.Set("target", v)
}

// ---- the page ----

type diagPage struct {
	ui.Node
	e    *env
	tool string
	def  diagTool

	head   *ui.Box
	bar    *ui.Box
	config *diagConfig
	rail   *ui.Box
	div    *diagDivider
	result *diagResults

	run, stop             *xbtn
	panelTabs             *ui.Box
	cfgTab, resTab        *xbtn
	tLabel, tValue, tMeta *ui.Label

	compact, collapsed bool
	view               string // compact: "configuration" or "results"
	password           string // never saved (smtp)

	// onRefresh replaces refresh for a page that borrows only the results
	// panel (Local network's snapshot tools).
	onRefresh func()
}

// diagPanelViews is toolPanelViews: the compact panel shown per tool.
var diagPanelViews = map[string]string{}

func newDiagPage(e *env, tool string) ui.Widget {
	p := &diagPage{e: e, tool: tool, def: diagTools[tool]}
	p.Grow = 1
	p.head = p.headRow()
	p.bar = p.commandBar()
	p.config = newDiagConfig(p)
	p.result = newDiagResults(p)
	p.div = &diagDivider{p: p}
	toggle := newXbtn("", arrowRight, "ghost", 11, 4, 26, func() { p.toggleConfig() })
	toggle.IconOnly, toggle.IconSz, toggle.Muted = true, 15, true
	toggle.Kind = "tab"
	toggle.Label = "Show configuration"
	p.rail = &ui.Box{Node: ui.Node{Children: []ui.Widget{toggle}}, Axis: ui.AxisColumn, Align: ui.AlignCenter}
	p.rail.Style.Padding = ui.Insets{Top: 5}
	p.rail.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Top: 5}, Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 8}
	}
	p.Children = []ui.Widget{p.head, p.bar, p.config, p.rail, p.div, p.result}
	unsub := []func(){
		e.app.Jobs.Subscribe(func() { p.refresh() }),
		e.app.State.Subscribe("target", func() { p.refresh() }),
		e.app.State.Subscribe("networkRange", func() { p.refresh() }),
		e.app.State.Subscribe("configurationNetworkTab", func() { p.refresh() }),
		e.app.State.Subscribe("forms", func() { p.refresh() }),
		e.app.State.Subscribe("diagnosticSource", func() { p.refresh() }),
	}
	_ = unsub
	e.app.SubscribeSystem(func() { p.config.syncSource(); p.refresh() })
	p.refresh()
	return pageRoot(p)
}

// headRow is .page-heading.has-test-tabs: the test tabs, Status colors and
// Reset layout.
func (p *diagPage) headRow() *ui.Box {
	// #pageActions.has-test-tabs: one row; the tabs scroll sideways when
	// the row is too narrow (.nt-target-tests{flex:0 1 auto;min-width:0;
	// overflow-x:auto}), the other buttons keep their size.
	row := &ui.Box{Axis: ui.AxisRow, Gap: 6, Align: ui.AlignCenter}
	// A narrow window's Show navigation and Search come first in the row.
	if p.e.shell != nil {
		if slot := p.e.shell.NavSlot(); slot != nil {
			row.Children = append(row.Children, slot)
		}
	}
	var group string
	var members []string
	switch {
	case contains(targetTests, p.tool):
		group, members = "target", targetTests
	case contains(webTests, p.tool):
		group, members = "web", webTests
	}
	if group != "" {
		tabs := ui.HBox(5)
		for _, t := range p.e.orderedTestTabs(group, members) {
			t := t
			label := testTabLabels[t]
			if label == "" {
				label = diagTools[t].Name
			}
			kind := "ghost"
			if t == p.tool {
				kind = "primary"
			}
			b := newXbtn(label, diagTools[t].Icon, kind, 12, 10, 32, func() { p.e.navigate(t) })
			b.Gap = 6
			b.Dot = func(x *ui.Ctx) ui.Color {
				switch p.e.testStatus(t) {
				case "running":
					return x.Theme.Accent
				case "done":
					return x.Theme.Good
				case "failed":
					return x.Theme.Bad
				case "cancelled":
					return x.Theme.Warn
				}
				return x.Theme.Faint
			}
			tabs.Children = append(tabs.Children, b)
		}
		tabs.Style.Padding = ui.Insets{Bottom: 1}
		row.Children = append(row.Children, ui.NewHScroll(tabs), &ui.Fixed{Node: ui.Node{FixedW: 8, FixedH: 1}})
	}
	colors := newXbtn("Status colors", "settings", "ghost", 12, 10, 32, func() { p.e.diagnosticColors() })
	reset := newXbtn("Reset layout", "refresh", "ghost", 12, 10, 32, func() { p.resetLayout() })
	colors.Gap, reset.Gap = 6, 6
	row.Children = append(row.Children, colors, reset)
	return row
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// orderedTestTabs is orderedTestTabs(group, members).
func (e *env) orderedTestTabs(group string, members []string) []string {
	var base []string
	for _, t := range testTabOrder[group] {
		if contains(members, t) {
			base = append(base, t)
		}
	}
	for _, t := range members {
		if !contains(base, t) {
			base = append(base, t)
		}
	}
	var saved map[string][]string
	e.app.State.Get("testTabOrder", &saved)
	s, ok := saved[group]
	if !ok {
		return base
	}
	var out []string
	for _, t := range s {
		if contains(base, t) && !contains(out, t) {
			out = append(out, t)
		}
	}
	for _, t := range base {
		if !contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// testStatus is targetTestStatus(t).kind.
func (e *env) testStatus(t string) string {
	target := e.currentTarget(t)
	for _, j := range e.app.Jobs.List() {
		if j.Tool == t && j.Target == target {
			switch {
			case j.Running():
				return "running"
			case j.Status == "completed":
				return "done"
			case j.Status == "cancelled":
				return "cancelled"
			}
			return "failed"
		}
	}
	return "none"
}

// commandBar is #toolCommandBar: Run/Stop, the current target and, in a
// narrow workspace, the Configuration/Results tabs.
func (p *diagPage) commandBar() *ui.Box {
	p.run = newXbtn(p.runLabel(), "play", "primary", 11, 8, 28, func() { p.start() })
	p.run.Gap = 6
	p.stop = newXbtn("Stop", "stop", "danger", 11, 8, 28, func() {
		if j := p.runningJob(); j != nil {
			p.e.cancelJob(j.ID)
		}
	})
	p.stop.Gap = 6
	p.tLabel = &ui.Label{Text: "Current target", Size: 9, Tone: ui.ToneFaint, Upper: true, Spacing: 0.9}
	p.tValue = &ui.Label{Text: "", Size: 12, Weight: ui.WeightSemibold, Mono: true, Tone: ui.ToneText}
	p.tMeta = &ui.Label{Text: "", Size: 10, Tone: ui.ToneMuted}
	target := ui.VBox(2, p.tLabel, p.tValue, p.tMeta)
	target.Grow, target.MinW = 1, 90
	p.cfgTab = newXbtn("Configuration", "", "tab", 11, 9, 29, func() { p.setView("configuration") })
	p.resTab = newXbtn("Results", "", "tab", 11, 9, 29, func() { p.setView("results") })
	p.cfgTab.R, p.resTab.R = 5, 5
	p.panelTabs = &ui.Box{Node: ui.Node{Children: []ui.Widget{p.cfgTab, p.resTab}}, Axis: ui.AxisRow, Gap: 3, Align: ui.AlignCenter}
	p.panelTabs.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(3, 3), Background: x.Theme.Input, Border: x.Theme.Border, BorderW: 1, Radius: 7}
	}
	runs := ui.HBox(6, p.run, p.stop)
	bar := &ui.Box{Node: ui.Node{Children: []ui.Widget{runs, target, p.panelTabs}}, Axis: ui.AxisRow, Gap: 12, Align: ui.AlignCenter}
	bar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 12), Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	return bar
}

func (p *diagPage) runLabel() string {
	if p.runningJob() != nil {
		return "Running..."
	}
	return p.def.Run
}

func (p *diagPage) runningJob() *appstate.Job {
	if id := selectedJob[p.tool]; id != "" {
		if j := p.e.app.Jobs.Get(id); j != nil && j.Running() {
			return j
		}
	}
	for _, j := range p.e.app.Jobs.List() {
		if j.Tool == p.tool && j.Running() {
			return j
		}
	}
	return nil
}

// job is selectedJob(t): the chosen run, else the latest of this tool.
func (p *diagPage) job() *appstate.Job {
	if id := selectedJob[p.tool]; id != "" {
		if j := p.e.app.Jobs.Get(id); j != nil {
			return j
		}
	}
	return p.e.app.Jobs.Latest(p.tool)
}

// refresh is updateRunButtons + updateToolCommandSummary + the summary.
func (p *diagPage) refresh() {
	if p.onRefresh != nil {
		p.onRefresh()
		return
	}
	active := p.runningJob()
	target := strings.TrimSpace(p.e.currentTarget(p.tool))
	srcErr := p.e.sourceValidation(p.tool, false)
	p.run.Disabled = !p.e.app.Jobs.Online() || active != nil || target == "" || srcErr != ""
	p.run.Text = p.runLabel()
	p.run.Icon = "play"
	if active != nil {
		p.run.Icon = "refresh"
	}
	p.stop.Hidden = active == nil
	p.tLabel.Text = "Current target"
	if target != "" {
		p.tValue.Text = strings.Join(strings.Fields(target), " ")
	} else {
		p.tValue.Text = "Enter a target"
	}
	meta := "Settings apply to the next run"
	if networkMode(p.tool) {
		plan := p.e.scanPlan()
		p.tLabel.Text = "Scan scopes"
		if target == "" {
			p.tValue.Text = "Add a network, host or range"
		} else if len(plan.Scopes) > 0 {
			p.tValue.Text = strings.Join(plan.Scopes, ", ")
		}
		meta = plan.commandMeta()
	}
	if active != nil {
		meta = "Running: " + strings.Join(strings.Fields(orText(active.Target, "Local computer")), " ") + " · Edits apply to the next run"
	}
	if sourceToolSet[p.tool] {
		meta = "Source: " + p.e.sourceSummary() + " | " + meta
	}
	p.tMeta.Text = meta
	p.config.update()
	p.result.update()
}

func (p *diagPage) setView(v string) {
	diagPanelViews[p.tool] = v
	p.view = v
}

func (p *diagPage) toggleConfig() {
	if p.compact {
		if p.view == "results" {
			p.setView("configuration")
		} else {
			p.setView("results")
		}
		return
	}
	l := p.e.toolLayout()
	l.Collapsed = !l.Collapsed
	p.e.setToolLayout(l)
}

func (p *diagPage) resetLayout() {
	p.e.setToolLayout(toolLayout{Width: 300, Side: "left"})
	delete(diagPanelViews, p.tool)
	p.e.toast("Layout restored for "+titleFor(p.tool)+".", "success")
}

// toolLayout is state.toolLayout (safeToolLayout).
type toolLayout struct {
	Width     float64 `json:"width"`
	Collapsed bool    `json:"collapsed"`
	Side      string  `json:"side"`
}

func (e *env) toolLayout() toolLayout {
	var raw map[string]any
	e.app.State.Get("toolLayout", &raw)
	l := toolLayout{Width: 300, Side: "left"}
	if w, ok := raw["width"].(float64); ok && !math.IsNaN(w) && !math.IsInf(w, 0) {
		l.Width = math.Round(math.Max(260, math.Min(440, w)))
	}
	if c, ok := raw["collapsed"].(bool); ok {
		l.Collapsed = c
	}
	if raw["side"] == "right" {
		l.Side = "right"
	}
	return l
}

func (e *env) setToolLayout(l toolLayout) { e.app.State.Set("toolLayout", l) }

func (p *diagPage) Measure(x *ui.Ctx, a ui.Size) ui.Size { return ui.Size{W: a.W} }

func (p *diagPage) Layout(x *ui.Ctx, r ui.Rect) {
	p.Bounds = r
	w := r.W
	p.compact = w < 1120
	l := p.e.toolLayout()
	if p.compact {
		v := diagPanelViews[p.tool]
		if v == "" {
			v = "configuration"
			if l.Collapsed {
				v = "results"
			}
		}
		p.view = v
		p.collapsed = v == "results"
	} else {
		p.collapsed = l.Collapsed
	}
	p.panelTabs.Hidden = !p.compact
	p.cfgTab.Selected, p.resTab.Selected = !p.collapsed, p.collapsed
	y := r.Y
	hs := p.head.Measure(x, ui.Size{W: w, H: math.Inf(1)})
	p.head.Layout(x, ui.Rect{X: r.X, Y: y, W: w, H: hs.H})
	y += hs.H + 5
	bs := p.bar.Measure(x, ui.Size{W: w, H: math.Inf(1)})
	p.bar.Layout(x, ui.Rect{X: r.X, Y: y, W: w, H: bs.H})
	y += bs.H + 6
	h := math.Max(0, r.Y+r.H-y)
	right := l.Side == "right"
	p.config.roomy = p.compact && w >= 600
	switch {
	case p.compact && !p.collapsed:
		p.config.Hidden, p.rail.Hidden, p.div.Hidden, p.result.Hidden = false, true, true, true
		p.config.Layout(x, ui.Rect{X: r.X, Y: y, W: w, H: h})
	case p.collapsed:
		p.config.Hidden, p.rail.Hidden, p.result.Hidden = true, false, false
		p.div.Hidden = p.compact
		rw := 34.0
		rest := w - rw - 6
		if !p.compact {
			rest -= 12
		}
		rx, resX := r.X, r.X+rw+6
		if !p.compact {
			resX += 12
		}
		if right {
			rx, resX = r.X+w-rw, r.X
		}
		p.rail.Layout(x, ui.Rect{X: rx, Y: y, W: rw, H: h})
		if !p.compact {
			dx := r.X + rw + 6
			if right {
				dx = r.X + rest + 6
			}
			p.div.Layout(x, ui.Rect{X: dx, Y: y, W: 6, H: h})
		}
		p.result.Layout(x, ui.Rect{X: resX, Y: y, W: rest, H: h})
	default:
		p.config.Hidden, p.rail.Hidden, p.div.Hidden, p.result.Hidden = false, true, false, false
		cw := math.Min(l.Width, math.Max(260, math.Min(440, w-446)))
		rest := w - cw - 18
		cx, dx, resX := r.X, r.X+cw+6, r.X+cw+18
		if right {
			resX, dx, cx = r.X, r.X+rest+6, r.X+rest+18
		}
		p.config.Layout(x, ui.Rect{X: cx, Y: y, W: cw, H: h})
		p.div.Layout(x, ui.Rect{X: dx, Y: y, W: 6, H: h})
		p.result.Layout(x, ui.Rect{X: resX, Y: y, W: rest, H: h})
	}
}

func (p *diagPage) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &p.Node) }
func (p *diagPage) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- starting and stopping ----

// start is startJob() for the single-target tools.
func (p *diagPage) start() {
	e, t := p.e, p.tool
	if !e.app.Jobs.Online() {
		e.toast("Open the portable executable to run live diagnostics.", "error")
		return
	}
	if p.runningJob() != nil {
		e.toast("This diagnostic is already running.", "")
		return
	}
	target := strings.TrimSpace(e.currentTarget(t))
	fail := func(msg string) {
		p.reveal()
		e.toast(msg, "error")
	}
	if target == "" {
		if networkMode(t) {
			fail("Add a network, host or range to the scan scopes.")
		} else {
			fail("Enter a target first.")
		}
		return
	}
	if msg := e.sourceValidation(t, false); msg != "" {
		fail(msg)
		return
	}
	opts := e.toolOptions(t)
	if t == "smtp" {
		opts["password"] = p.password
	}
	if networkMode(t) {
		plan := e.scanPlan()
		if !plan.OK {
			fail(plan.Err)
			return
		}
		target = plan.CIDR
	} else if t != "wol" {
		if _, err := parseSubnet(target); err == nil {
			fail("This test checks one device. Use Network discovery to scan a network or address range.")
			return
		}
	}
	if t == "http" && !reScheme.MatchString(target) {
		if reAnyScheme.MatchString(target) {
			fail("Enter a web address beginning with http:// or https://, or just a hostname.")
			return
		}
		target = "https://" + target
	}
	if t == "tls" && reScheme.MatchString(target) {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" {
			fail("Enter a hostname or a web address such as https://example.com.")
			return
		}
		target = strings.Trim(u.Hostname(), "[]")
	}
	if t == "identify" {
		n, err := ipToNum(target)
		if err != nil {
			fail("Device details requires a single IPv4 address.")
			return
		}
		target = numToIp(n)
	}
	for _, f := range p.def.fields() {
		switch f.Type {
		case "number":
			v, ok := toNumber(opts[f.ID])
			if !ok || v != math.Trunc(v) || v < f.Min || v > f.Max {
				p.config.revealField(f.ID)
				e.toast(f.Name+" must be a whole number from "+jsNumber(f.Min)+" to "+jsNumber(f.Max)+".", "error")
				return
			}
			opts[f.ID] = v
		case "select":
			if _, isNum := f.Value.(float64); isNum {
				v, _ := toNumber(opts[f.ID])
				opts[f.ID] = v
			}
		}
	}
	p.run.Disabled = true
	e.app.Jobs.Create(t, target, opts, func(j *appstate.Job, err error) {
		if t == "smtp" {
			opts["password"] = ""
		}
		if err != nil {
			e.toast(err.Error(), "error")
			p.refresh()
			return
		}
		selectedJob[t] = j.ID
		if p.compact {
			p.setView("results")
		}
		p.refresh()
	})
}

func toNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// reveal is revealToolConfiguration().
func (p *diagPage) reveal() {
	if p.compact {
		p.setView("configuration")
		return
	}
	if l := p.e.toolLayout(); l.Collapsed {
		l.Collapsed = false
		p.e.setToolLayout(l)
	}
}

func (e *env) cancelJob(id string) {
	e.app.Jobs.Cancel(id, func(err error) {
		if err != nil {
			e.toast(err.Error(), "error")
			return
		}
		e.toast("Cancellation requested.", "")
		e.app.Jobs.PollSoon()
	})
}

// diagnosticColors opens Status colors (openDiagnosticColorSettings).
func (e *env) diagnosticColors() {
	if fn := diagnosticColorsHook; fn != nil {
		fn(e)
		return
	}
	e.toast("Status colors are set in App settings.", "")
}

var diagnosticColorsHook func(e *env)

// ---- the divider ----

// diagDivider is #toolDivider: drag to resize, double-click to hide.
type diagDivider struct {
	ui.Node
	p      *diagPage
	dragX  float64
	startW float64
	drag   bool
	last   int64
}

func (d *diagDivider) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 6} }
func (d *diagDivider) Layout(_ *ui.Ctx, r ui.Rect)      { d.Bounds = r; d.Cursor = ui.CursorResizeEW }
func (d *diagDivider) Paint(x *ui.Ctx, c ui.Canvas) {
	r := d.Bounds
	col := x.Theme.Border
	if d.drag || x.Hovered(d) {
		col = x.Theme.Accent
	}
	c.FillRoundRect(ui.Rect{X: r.X + 2, Y: r.Y + r.H/2 - 14, W: 2, H: 28}, 1, col)
}
func (d *diagDivider) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		if e.Clicks >= 2 {
			d.p.toggleConfig()
			return true
		}
		if d.p.collapsed {
			return true
		}
		d.drag, d.dragX, d.startW = true, e.Pos.X, d.p.config.Bounds.W
		return true
	case ui.MouseMove:
		if d.drag {
			l := d.p.e.toolLayout()
			dir := 1.0
			if l.Side == "right" {
				dir = -1
			}
			limit := math.Max(260, math.Min(440, d.p.Bounds.W-446))
			w := math.Round(math.Max(260, math.Min(limit, d.startW+dir*(e.Pos.X-d.dragX))))
			if w != l.Width {
				l.Width = w
				d.p.e.setToolLayout(l)
			}
		}
		return true
	case ui.MouseUp:
		d.drag = false
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyEnter, ui.KeySpace:
			d.p.toggleConfig()
			return true
		}
	}
	return false
}

var (
	reScheme    = regexp.MustCompile(`(?i)^https?://`)
	reAnyScheme = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://`)
)
