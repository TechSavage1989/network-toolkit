package tools

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	ui "networktoolkit/internal/nativeui"
)

// diagConfig is #toolConfiguration: the heading with the sidebar toggle and
// Expand options, the configuration summary, the target, the source
// interface and the tool's options in collapsible sections
// (configuration-layout.js).
type diagConfig struct {
	ui.Box
	p        *diagPage
	roomy    bool
	toggle   *xbtn
	expand   *xbtn
	summary  *ui.Label
	warning  *ui.Label
	sumBox   *ui.Box
	body     *diagConfigBody
	foot     *ui.Box
	target   *ui.TextField
	scopes   *ui.TextArea
	source   *ui.Select
	srcHint  *ui.Label
	sections []*diagSection
	syncs    []func()
	inputs   map[string]ui.Widget
	// idleHint shows the automatic-routing hint, which the Overview's
	// target bar shows and the diagnostic configuration keeps off screen.
	idleHint bool
}

func newDiagConfig(p *diagPage) *diagConfig {
	c := &diagConfig{p: p, inputs: map[string]ui.Widget{}}
	c.Axis, c.Align = ui.AxisColumn, ui.AlignStretch
	c.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9}
	}
	c.toggle = newXbtn("", arrowLeft, "ghost", 11, 4, 26, func() { p.toggleConfig() })
	c.toggle.IconOnly, c.toggle.IconSz, c.toggle.Muted = true, 13, true
	c.toggle.Kind = "tab"
	c.toggle.Label = "Hide configuration"
	title := ui.Text("Configuration", 12, ui.WeightBold, ui.ToneText)
	c.expand = newXbtn("Expand options", "", "ghost", 9, 6, 26, func() { c.expandAll() })
	c.expand.Muted = true
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{c.toggle, title, ui.Spacer(), c.expand}}, Axis: ui.AxisRow, Gap: 5, Align: ui.AlignCenter}
	head.Style.Padding = ui.Sym(7, 11)
	head.Children[1].Base().MinW = 0
	c.summary = &ui.Label{Size: 10, Tone: ui.ToneMuted, Wrap: true}
	c.warning = &ui.Label{Size: 10, Tone: ui.ToneWarn, Wrap: true}
	c.sumBox = &ui.Box{Node: ui.Node{Children: []ui.Widget{c.summary, c.warning}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 3}
	c.sumBox.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(7, 12), Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, true, false)}
	}
	c.body = &diagConfigBody{c: c, left: c.targetColumn(), right: c.optionsColumn()}
	c.body.Children = []ui.Widget{c.body.left, c.body.right}
	scroll := ui.NewScroll(c.body)
	scroll.Grow = 1
	side := newXbtn("", "arrowSwap", "ghost", 11, 4, 26, func() {
		l := p.e.toolLayout()
		if l.Side == "right" {
			l.Side = "left"
		} else {
			l.Side = "right"
		}
		p.e.setToolLayout(l)
	})
	side.IconOnly, side.IconSz, side.Kind = true, 13, "tab"
	side.Label = "Move configuration sidebar"
	c.foot = &ui.Box{Node: ui.Node{Children: []ui.Widget{side}}, Axis: ui.AxisRow}
	c.foot.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 7), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}
	c.Children = []ui.Widget{head, c.sumBox, scroll, c.foot}
	return c
}

func (c *diagConfig) Layout(x *ui.Ctx, r ui.Rect) {
	c.foot.Hidden = c.p.compact
	c.body.roomy = c.roomy
	c.Box.Layout(x, r)
}

// ---- the target column ----

func fieldLabel(text string, size float64) *ui.Label {
	return &ui.Label{Text: text, Size: size, Weight: ui.WeightMedium, Tone: ui.ToneMuted}
}

func (c *diagConfig) targetColumn() *ui.Box {
	p := c.p
	label := p.def.Label
	if label == "" {
		label = "Current target"
	}
	if networkMode(p.tool) {
		save := newXbtn("", "bookmark", "iconbtn", 13, 6, 33, func() { p.e.saveCurrentTarget(p.tool) })
		save.IconOnly, save.IconSz, save.MinW = true, 15, 29
		save.Label = "Save current target"
		save.H = 33
		entry := ui.HBox(5, c.scopeField(), save)
		entry.Align = ui.AlignStart
		col := ui.VBox(4, fieldLabel(label, 11), entry)
		col.Align = ui.AlignStretch
		out := ui.VBox(9, col, c.sourceControl())
		out.Align = ui.AlignStretch
		sec := c.networksSection()
		c.sections = append(c.sections, sec)
		out.Children = append(out.Children, sec)
		return out
	}
	c.target = ui.NewTextField(p.def.Target, func(v string) {
		p.e.setCurrentTarget(p.tool, v)
	})
	c.target.Mono, c.target.FontSize, c.target.Height, c.target.Clear = true, 12, 33, true
	c.target.SetValue(p.e.currentTarget(p.tool))
	c.target.OnEnter = func() { p.start() }
	c.target.Grow = 1
	c.syncs = append(c.syncs, func() {
		if v := p.e.currentTarget(p.tool); v != c.target.Value && !focused(c.target) {
			c.target.SetValue(v)
		}
	})
	save := newXbtn("", "bookmark", "iconbtn", 13, 6, 33, func() { p.e.saveCurrentTarget(p.tool) })
	save.IconOnly, save.IconSz, save.MinW = true, 15, 29
	save.Label = "Save current target"
	save.H = 33
	entry := ui.HBox(5, c.target, save)
	entry.Align = ui.AlignStretch
	col := ui.VBox(4, fieldLabel(label, 11), entry)
	col.Align = ui.AlignStretch
	out := ui.VBox(9, col)
	out.Align = ui.AlignStretch
	if sourceToolSet[p.tool] {
		out.Children = append(out.Children, c.sourceControl())
	}
	if contains([]string{"ping", "tcp", "monitor", "trace"}, p.tool) {
		scan := newXbtn("Scan a network in Network discovery", "search", "ghost", 11, 9, 30, func() { p.e.navigate("discover") })
		scan.Gap = 6
		out.Children = append([]ui.Widget{ui.HBox(0, scan)}, out.Children...)
	}
	return out
}

func focused(w ui.Widget) bool {
	return lastCtx != nil && lastCtx.Focused(w)
}

// sourceControl is NetworkToolkitSource.controlHTML.
func (c *diagConfig) sourceControl() ui.Widget {
	p := c.p
	refresh := newXbtn("Refresh", "", "ghost", 9, 4, 30, nil)
	refresh.OnClick = func() {
		refresh.Disabled = true
		p.e.app.RefreshSystem(func(error) { refresh.Disabled = false })
	}
	refresh.Label = "Refresh source interfaces"
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{fieldLabel("Source interface", 10), ui.Spacer(), refresh}}, Axis: ui.AxisRow, Align: ui.AlignCenter}
	c.source = ui.NewSelect(nil, "", func(v string) {
		if v == "" {
			p.e.app.State.Set("diagnosticSource", nil)
			return
		}
		for _, s := range sourceChoices(p.e.app.System.Interfaces) {
			if s.key() == v {
				p.e.app.State.Set("diagnosticSource", s)
			}
		}
	})
	c.source.Small = true
	c.srcHint = &ui.Label{Size: 10, Tone: ui.ToneFaint, Wrap: true}
	c.syncSource()
	col := ui.VBox(4, head, c.source, c.srcHint)
	col.Align = ui.AlignStretch
	return col
}

func (c *diagConfig) syncSource() {
	if c.source == nil {
		return
	}
	p := c.p
	src := p.e.diagnosticSource()
	opts := []ui.Option{{Value: "", Text: "Automatic routing"}}
	found := src == nil
	choices := sourceChoices(p.e.app.System.Interfaces)
	for _, s := range choices {
		if src != nil && s.key() == src.key() {
			found = true
		}
	}
	if !found {
		opts = append(opts, ui.Option{Value: src.key(), Text: "Unavailable: " + sourceChoiceLabel(src)})
	}
	for _, s := range choices {
		opts = append(opts, ui.Option{Value: s.key(), Text: sourceChoiceLabel(s)})
	}
	c.source.Options = opts
	c.source.Value = src.key()
	msg := p.e.sourceValidation(p.tool, false)
	switch {
	case msg != "":
		c.srcHint.Text, c.srcHint.Tone = msg, ui.ToneWarn
	case src != nil:
		c.srcHint.Text, c.srcHint.Tone = "Shared across diagnostics. Probes and DNS queries use this source; edits apply to the next run.", ui.ToneFaint
	case c.idleHint:
		c.srcHint.Text, c.srcHint.Tone = "Uses the system routing table. Select an adapter and IP to choose the source for diagnostic probes.", ui.ToneFaint
	default:
		// The web page keeps this hint off screen (.source-hint is clipped).
		c.srcHint.Text = ""
	}
	c.srcHint.Hidden = c.srcHint.Text == ""
}

// ---- the options column ----

func (c *diagConfig) optionsColumn() *ui.Box {
	p := c.p
	t := p.def
	var primary, secondary []diagField
	for _, f := range t.Primary {
		if p.tool == "ping" && f.ID == "timeoutMs" {
			secondary = append(secondary, f)
			continue
		}
		primary = append(primary, f)
	}
	secondary = append(secondary, t.Advanced...)
	col := ui.VBox(8)
	col.Align = ui.AlignStretch
	grid := &formGrid{Gap: 8, ColGap: 7}
	if p.tool == "tcp" || p.tool == "discover" {
		grid.items = append(grid.items, formItem{c.portPreset(), true})
	}
	for _, f := range primary {
		w, wide := c.field(f)
		grid.items = append(grid.items, formItem{w, wide})
	}
	col.Children = append(col.Children, grid)
	if p.tool == "dns" {
		chips := ui.HBox(5)
		for _, v := range [][2]string{{"", "System DNS"}, {"1.1.1.1", "1.1.1.1"}, {"8.8.8.8", "8.8.8.8"}} {
			v := v
			b := newXbtn(v[1], "", "chip", 10, 7, 29, func() { c.setValue("server", v[0]) })
			b.Weight, b.R = ui.WeightNormal, 5
			chips.Children = append(chips.Children, b)
		}
		col.Children = append(col.Children, chips)
	}
	if len(secondary) > 0 {
		g := &formGrid{Gap: 8, ColGap: 7}
		for _, f := range secondary {
			w, wide := c.field(f)
			g.items = append(g.items, formItem{w, wide})
		}
		name, title := "timing", "Timing and limits"
		if p.tool == "http" || p.tool == "tls" {
			name = "options"
			title = map[string]string{"http": "Request options", "tls": "TLS options"}[p.tool]
		}
		sec := newDiagSection(c, p.tool+"."+name, title, "settings", g, func() string {
			var parts []string
			for _, f := range secondary {
				parts = append(parts, c.fieldSummary(f))
			}
			return strings.Join(parts, " | ")
		})
		c.sections = append(c.sections, sec)
		col.Children = append(col.Children, sec)
	}
	var notes []string
	if t.Note != "" {
		notes = append(notes, t.Note)
	}
	if p.tool == "quick" || p.tool == "tcp" || p.tool == "discover" {
		notes = append(notes, "TCP ports accept individual numbers and ranges, for example 22,443,8000-8010. Separate entries with commas, spaces or new lines. You can edit the port list directly.")
	}
	if p.tool == "discover" {
		notes = append(notes, discoveryPresetDescription(c.presetID()), "About the results: every started address is kept, including silent, errored and interrupted checks; addresses that never started have no row. A refused TCP connection is response evidence and may come from a firewall. Unanswered probes do not prove a device is offline.")
	}
	for _, f := range t.fields() {
		if f.Desc != "" {
			notes = append(notes, f.Name+": "+f.Desc)
		}
	}
	if sourceToolSet[p.tool] {
		notes = append(notes, "Source interface is shared across diagnostic tools. Automatic uses the system routing table. An explicit source binds supported probes and DNS queries to that adapter and address. Changes made during a run apply to the next run.")
	}
	if len(notes) > 0 {
		body := ui.VBox(8)
		body.Align = ui.AlignStretch
		for _, n := range notes {
			body.Children = append(body.Children, &ui.Label{Text: n, Size: 10, Tone: ui.ToneMuted, Wrap: true})
		}
		sec := newDiagSection(c, p.tool+".help", "Help and formats", "info", body, nil)
		c.sections = append(c.sections, sec)
		col.Children = append(col.Children, sec)
	}
	return col
}

// fieldSummary is configuration-layout.js fieldSummary.
func (c *diagConfig) fieldSummary(f diagField) string {
	v := c.p.e.formValue(c.p.tool, f)
	switch f.ID {
	case "timeoutMs":
		return valueText(v) + " ms timeout"
	case "intervalMs":
		return valueText(v) + " ms interval"
	case "concurrency":
		if networkMode(c.p.tool) {
			return valueText(v) + " concurrent hosts"
		}
		return valueText(v) + " concurrent connections"
	case "serverName":
		if s := valueText(v); s != "" {
			return "SNI: " + s
		}
		return "SNI: target name"
	case "redirects":
		return "Redirects " + onOff(v == true, "on", "off")
	case "verifyTLS":
		return "TLS verification " + onOff(v == true, "on", "OFF")
	}
	if b, ok := v.(bool); ok {
		return f.Name + ": " + onOff(b, "on", "off")
	}
	return f.Name + ": " + valueText(v)
}

func onOff(b bool, on, off string) string {
	if b {
		return on
	}
	return off
}

func (c *diagConfig) setValue(id string, v any) {
	c.p.e.setForm(c.p.tool, id, v)
	if w, ok := c.inputs[id].(*ui.TextField); ok {
		w.SetValue(valueText(v))
	}
}

// field is fieldHTML(t, f): its control and whether it spans the grid.
func (c *diagConfig) field(f diagField) (ui.Widget, bool) {
	p := c.p
	e, tool := p.e, p.tool
	v := e.formValue(tool, f)
	var control ui.Widget
	switch f.Type {
	case "checkbox":
		on, _ := v.(bool)
		cb := ui.NewCheckbox(f.Name, on, func(b bool) { e.setForm(tool, f.ID, b) })
		cb.FontSize = 10
		c.inputs[f.ID] = cb
		return cb, true
	case "select":
		var opts []ui.Option
		for _, ch := range f.Choices {
			opts = append(opts, ui.Option{Value: ch[0], Text: ch[1]})
		}
		s := ui.NewSelect(opts, valueText(v), func(val string) {
			if _, isNum := f.Value.(float64); isNum {
				n, _ := strconv.ParseFloat(val, 64)
				e.setForm(tool, f.ID, n)
				return
			}
			e.setForm(tool, f.ID, val)
		})
		s.Small = true
		control = s
	case "password":
		tf := ui.NewTextField("Only held in this form; not saved", func(val string) { p.password = val })
		tf.Password, tf.FontSize, tf.Height = true, 11, 33
		control = tf
	default:
		if f.ID == "ports" && (tool == "tcp" || tool == "discover") {
			ta := ui.NewTextArea("", func(val string) { c.portsInput(val) })
			ta.Mono, ta.FontSize, ta.Rows = true, 11, 2
			ta.SetValue(valueText(v))
			c.syncs = append(c.syncs, func() {
				if v := valueText(e.formValue(tool, f)); v != ta.Value && !focused(ta) {
					ta.SetValue(v)
				}
			})
			c.inputs[f.ID] = ta
			control = ta
			break
		}
		tf := ui.NewTextField(f.Placeholder, func(val string) {
			if f.Type == "number" {
				if strings.TrimSpace(val) == "" {
					e.setForm(tool, f.ID, "")
					return
				}
				if n, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
					e.setForm(tool, f.ID, n)
					return
				}
				e.setForm(tool, f.ID, val)
				return
			}
			e.setForm(tool, f.ID, val)
		})
		tf.FontSize, tf.Height, tf.Clear = 11, 33, true
		tf.SetValue(valueText(v))
		c.inputs[f.ID] = tf
		control = tf
		if f.ID == "count" && (tool == "ping" || tool == "monitor") {
			return c.countField(f, tf), false
		}
	}
	col := ui.VBox(4, fieldLabel(f.Name, 10), control)
	col.Align = ui.AlignStretch
	switch {
	case tool == "smtp" && f.ID == "port":
		row := ui.HBox(6)
		for _, port := range []float64{25, 465, 587} {
			port := port
			b := newXbtn(jsNumber(port), "", "ghost", 11, 9, 30, func() { c.setValue("port", port) })
			row.Children = append(row.Children, b)
		}
		col.Children = append(col.Children, row)
	case tool == "dns" && f.ID == "server":
		row := ui.HBox(6)
		row.Wrap = true
		for _, s := range [][2]string{{"", "System DNS"}, {"8.8.8.8", "Google"}, {"1.1.1.1", "Cloudflare"}, {"9.9.9.9", "Quad9"}} {
			s := s
			row.Children = append(row.Children, newXbtn(s[1], "", "ghost", 11, 9, 30, func() { c.setValue("server", s[0]) }))
		}
		col.Children = append(col.Children, row)
	}
	return col, f.Wide
}

// countField is continuous-sampling.js: Packets/Samples with Run until stopped.
func (c *diagConfig) countField(f diagField, tf *ui.TextField) ui.Widget {
	e, tool := c.p.e, c.p.tool
	v := e.formValue(tool, f)
	n, _ := toNumber(v)
	unlimited := valueText(v) != "" && n == 0
	if unlimited {
		fin, ok := toNumber(e.formValueID(tool, "finiteCount"))
		if !ok || fin <= 0 || fin != math.Trunc(fin) {
			fin, _ = f.Value.(float64)
		}
		tf.SetValue(jsNumber(fin))
	}
	tf.ReadOnly = unlimited
	var cb *ui.Checkbox
	cb = ui.NewCheckbox("Run until stopped", unlimited, func(on bool) {
		fin, ok := toNumber(tf.Value)
		fallback, okf := toNumber(e.formValueID(tool, "finiteCount"))
		if !okf || fallback <= 0 {
			fallback, _ = f.Value.(float64)
		}
		if on {
			if ok && fin > 0 {
				e.setForm(tool, "finiteCount", fin)
			}
			e.setForm(tool, "count", 0.0)
			if !ok || fin <= 0 {
				tf.SetValue(jsNumber(fallback))
			}
		} else {
			count := fallback
			if ok && fin > 0 {
				count = fin
			}
			e.setForm(tool, "count", count)
			e.setForm(tool, "finiteCount", count)
			tf.SetValue(jsNumber(count))
		}
		tf.ReadOnly = on
	})
	cb.FontSize = 10
	hint := &ui.Label{Text: "Unlimited mode runs until Stop. Lifetime totals are kept; the latest sample rows are retained.", Size: 10, Tone: ui.ToneFaint, Wrap: true}
	col := ui.VBox(4, fieldLabel(f.Name, 10), tf, cb, hint)
	col.Align = ui.AlignStretch
	return col
}

func (e *env) formValueID(tool, id string) any {
	if m, ok := e.forms()[tool].(map[string]any); ok {
		return m[id]
	}
	return nil
}

// ---- TCP port presets (configuration-layout.js tcpPresets,
// DISCOVERY_PORT_PRESETS) ----

var tcpPresets = [][3]string{
	{"common", "Common services", "22,53,80,443,445,3389"},
	{"windows", "Windows / AD", "53,88,135,139,389,445,464,636,3268,3269,3389,5985,5986"},
	{"remote", "Remote access", "22,23,443,3389,5900,5985,5986"},
	{"web", "Web services", "80,443,8000,8080,8443"},
	{"extended", "Expanded common", "20-25,53,67-69,80,110,123,135,139,143,161,389,443,445,465,587,636,993,995,1433,1521,3306,3389,5432,5900,8080,8443"},
}

var discoveryPresets = [][3]string{
	{"common", "Common services", "22,80,443,445,3389"},
	{"management", "Network management", "22,23,80,443,830,8080,8443"},
	{"web", "Web services", "80,443,8000,8080,8443"},
	{"remote", "Remote access", "22,23,3389,5900,5985,5986"},
	{"windows", "Windows / AD", "53,88,135,139,389,445,464,636,3268,3269,3389,5985,5986"},
	{"files", "File sharing", "21,22,139,445,548,2049"},
	{"printers", "Printers", "80,443,515,631,9100"},
	{"email", "Email", "25,110,143,465,587,993,995"},
	{"databases", "Databases", "1433,1521,3306,5432,6379,27017"},
	{"extended", "Expanded common", "21,22,23,25,53,80,88,110,135,139,143,389,443,445,464,465,515,548,587,631,636,830,993,995,1433,1521,2049,3268,3269,3306,3389,5432,5900,5985,5986,6379,8000,8080,8443,9100,27017"},
}

var discoveryPresetDescriptions = map[string]string{
	"common":     "SSH, web, SMB and Remote Desktop. The original discovery default.",
	"management": "SSH, Telnet, NETCONF and common web management ports.",
	"web":        "HTTP, HTTPS and common alternate web ports.",
	"remote":     "SSH, Telnet, Remote Desktop, VNC and Windows Remote Management.",
	"windows":    "Common Windows, Active Directory, file sharing and administration TCP ports.",
	"files":      "FTP, SSH/SFTP, SMB, AFP and NFS TCP ports.",
	"printers":   "Web management, LPD, IPP and raw printer TCP ports.",
	"email":      "SMTP, POP3 and IMAP, including their common encrypted ports.",
	"databases":  "Common SQL Server, Oracle, MySQL, PostgreSQL, Redis and MongoDB ports.",
	"extended":   "All ports from these presets combined. More ports increase the scan workload.",
}

// discoveryPresetDescription is discoveryPortPresetDescription(id).
func discoveryPresetDescription(id string) string {
	if d, ok := discoveryPresetDescriptions[id]; ok {
		return d + " TCP only. Edit the ports below, or choose Custom ports to restore your last custom list."
	}
	return "Enter TCP ports or ranges, such as 22,443,8000-8010. Separate entries with commas, spaces or new lines. Your custom list is remembered when you use presets."
}

func (c *diagConfig) presets() ([][3]string, int) {
	if c.p.tool == "discover" {
		return discoveryPresets, 64
	}
	return tcpPresets, 1024
}

func portSignature(v string, limit int) string {
	ports, err := parsePorts(v, limit)
	if err != nil {
		return "\x00"
	}
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = itoa(p)
	}
	return strings.Join(parts, ",")
}

// presetID is tcpPresetSelection / discoveryPortPresetSelection: the
// chosen preset when it still matches the ports, else the first match.
func (c *diagConfig) presetID() string {
	e, tool := c.p.e, c.p.tool
	saved := e.formString(tool, "portPreset")
	if saved == "custom" {
		return "custom"
	}
	list, limit := c.presets()
	sig := portSignature(valueText(e.formValue(tool, diagTools[tool].Primary[0])), limit)
	for _, p := range list {
		if p[0] == saved && portSignature(p[2], limit) == sig {
			return p[0]
		}
	}
	for _, p := range list {
		if portSignature(p[2], limit) == sig {
			return p[0]
		}
	}
	return "custom"
}

func (c *diagConfig) portPreset() ui.Widget {
	list, limit := c.presets()
	var opts []ui.Option
	for _, p := range list {
		n, _ := parsePorts(p[2], limit)
		opts = append(opts, ui.Option{Value: p[0], Text: p[1] + " (" + itoa(len(n)) + " ports)"})
	}
	opts = append(opts, ui.Option{Value: "custom", Text: "Custom ports"})
	tool := c.p.tool
	sel := ui.NewSelect(opts, c.presetID(), func(id string) {
		e := c.p.e
		if c.presetID() == "custom" {
			e.setForm(tool, "customPorts", valueText(e.formValue(tool, diagTools[tool].Primary[0])))
		}
		ports := ""
		for _, p := range list {
			if p[0] == id {
				ports = p[2]
			}
		}
		if ports == "" {
			ports = e.formString(tool, "customPorts")
		}
		e.setForm(tool, "ports", ports)
		e.setForm(tool, "portPreset", id)
		if ta, ok := c.inputs["ports"].(*ui.TextArea); ok {
			ta.SetValue(ports)
		}
	})
	sel.Small = true
	c.syncs = append(c.syncs, func() { sel.Value = c.presetID() })
	col := ui.VBox(4, fieldLabel("Port list", 10), sel)
	col.Align = ui.AlignStretch
	return col
}

func (c *diagConfig) portsInput(v string) {
	e, tool := c.p.e, c.p.tool
	list, limit := c.presets()
	e.setForm(tool, "ports", v)
	id := "custom"
	cur := e.formString(tool, "portPreset")
	for _, p := range list {
		if p[0] == cur && portSignature(p[2], limit) == portSignature(v, limit) {
			id = p[0]
		}
	}
	if tool == "tcp" && id == "custom" {
		for _, p := range list {
			if portSignature(p[2], limit) == portSignature(v, limit) {
				id = p[0]
			}
		}
	}
	e.setForm(tool, "portPreset", id)
	if id == "custom" {
		e.setForm(tool, "customPorts", v)
	}
}

// ---- summary, sections ----

// details is detailsFor(tool): the summary line and any warning.
func (c *diagConfig) details() (string, string, bool) {
	e, tool := c.p.e, c.p.tool
	o := e.toolOptions(tool)
	s := func(k string) string { return valueText(o[k]) }
	warning := e.sourceValidation(tool, false)
	critical := false
	var parts []string
	switch tool {
	case "discover":
		plan := e.scanPlan()
		if plan.OK {
			parts = append(parts, groupThousands(plan.Hosts)+plural(plan.Hosts, " host", " hosts"))
			if len(plan.Ports) > 0 {
				parts = append(parts, itoa(len(plan.Ports))+" TCP ports")
			}
			parts = append(parts, groupThousands(plan.Probes)+" checks")
		} else {
			warning = strings.TrimSpace(strings.Join(nonEmpty(warning, plan.Err), " "))
		}
		parts = append(parts, "Names "+onOff(o["resolveHostnames"] == true, "on", "off"), "Model "+onOff(o["identify"] == true, "on", "off"))
	case "ping":
		if n, _ := toNumber(o["count"]); n == 0 && s("count") != "" {
			parts = append(parts, "Until stopped")
		} else {
			parts = append(parts, s("count")+" packets")
		}
		parts = append(parts, s("intervalMs")+" ms interval", s("timeoutMs")+" ms timeout")
	case "trace":
		probes := s("probes") + " probes/hop"
		if n, _ := toNumber(o["probes"]); n == 1 {
			probes = s("probes") + " probe/hop"
		}
		parts = append(parts, s("maxHops")+" hops", probes, "Hostnames "+onOff(o["resolveHostnames"] == true, "on", "off"))
	case "quick", "tcp":
		ports, err := parsePorts(s("ports"), 1024)
		if err != nil {
			warning = strings.TrimSpace(warning + " " + err.Error())
		} else {
			second := s("timeoutMs") + " ms timeout"
			if tool == "quick" {
				second = "ICMP + DNS"
			}
			parts = append(parts, itoa(len(ports))+" TCP ports", second)
		}
	case "dns":
		srv := "System DNS"
		if s("server") != "" {
			srv = "DNS " + s("server")
		} else if e.diagnosticSource() != nil {
			srv = "Adapter DNS"
		}
		parts = append(parts, s("recordType")+" records", srv)
	case "http":
		parts = append(parts, s("method"), s("timeoutMs")+" ms timeout", "Redirects "+onOff(o["redirects"] == true, "on", "off"))
		if o["verifyTLS"] == false {
			parts = append(parts, "TLS verification OFF")
			critical = true
		}
	case "tls":
		sni := "SNI: target name"
		if s("serverName") != "" {
			sni = "SNI: " + s("serverName")
		}
		parts = append(parts, "Port "+s("port"), sni, s("timeoutMs")+" ms timeout")
	case "identify":
		parts = append(parts, "Hostname + MAC/vendor + UPnP", s("timeoutMs")+" ms timeout")
	case "monitor":
		mode := "ICMP"
		if s("mode") == "tcp" {
			mode = "TCP " + s("port")
		}
		count := s("count") + " samples"
		if n, _ := toNumber(o["count"]); n == 0 && s("count") != "" {
			count = "Until stopped"
		}
		parts = append(parts, mode, count, s("intervalMs")+" ms interval")
	case "wol":
		parts = append(parts, "Broadcast "+s("broadcast"), "UDP "+s("port"))
	}
	return strings.Join(parts, " | "), warning, critical
}

func (c *diagConfig) update() {
	text, warning, critical := c.details()
	c.summary.Text = text
	c.summary.Hidden = text == ""
	c.summary.Tone = ui.ToneMuted
	if critical {
		c.summary.Tone = ui.ToneWarn
	}
	c.warning.Text, c.warning.Hidden = warning, warning == ""
	closed := false
	for _, s := range c.sections {
		if !s.open() {
			closed = true
		}
	}
	c.expand.Hidden = len(c.sections) < 2
	c.expand.Text = onOff(closed, "Expand options", "Collapse options")
	for _, fn := range c.syncs {
		fn()
	}
	c.syncSource()
}

func (c *diagConfig) expandAll() {
	open := false
	for _, s := range c.sections {
		if !s.open() {
			open = true
		}
	}
	for _, s := range c.sections {
		s.setOpen(open)
	}
	c.update()
}

// revealField opens the section holding a field (revealField).
func (c *diagConfig) revealField(id string) {
	c.p.reveal()
	for _, s := range c.sections {
		if s.holds(c.inputs[id]) {
			s.setOpen(true)
		}
	}
	if w := c.inputs[id]; w != nil && lastCtx != nil && lastCtx.UI != nil {
		lastCtx.UI.SetFocus(w)
	}
}

// configurationSections (normalizeSections): open state per section key.
func (e *env) sectionOpen(key string) (bool, bool) {
	var m map[string]any
	e.app.State.Get("configurationSections", &m)
	b, ok := m[key].(bool)
	return b, ok
}

func (e *env) setSectionOpen(key string, open bool) {
	m := map[string]any{}
	e.app.State.Get("configurationSections", &m)
	if m == nil {
		m = map[string]any{}
	}
	m[key] = open
	e.app.State.Set("configurationSections", m)
}

// diagSection is details.configuration-section.
type diagSection struct {
	ui.Node
	c       *diagConfig
	key     string
	title   string
	icon    string
	body    *ui.Box
	summary func() string
	sumH    float64
}

func newDiagSection(c *diagConfig, key, title, icon string, content ui.Widget, summary func() string) *diagSection {
	s := &diagSection{c: c, key: key, title: title, icon: icon, summary: summary}
	s.body = &ui.Box{Node: ui.Node{Children: []ui.Widget{content}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	s.body.Style.Padding = ui.Sym(9, 9)
	s.Children = []ui.Widget{s.body}
	s.Focusable, s.Cursor, s.Label = true, ui.CursorHand, title
	return s
}

func (s *diagSection) open() bool {
	b, ok := s.c.p.e.sectionOpen(s.key)
	return ok && b
}

func (s *diagSection) setOpen(open bool) { s.c.p.e.setSectionOpen(s.key, open) }

func (s *diagSection) holds(w ui.Widget) bool {
	var found bool
	var walk func(x ui.Widget)
	walk = func(x ui.Widget) {
		if x == w {
			found = true
		}
		for _, ch := range x.Base().Children {
			walk(ch)
		}
	}
	walk(s.body)
	return found && w != nil
}

func (s *diagSection) headH(x *ui.Ctx) float64 {
	h := 7 + 15 + 7.0
	if s.summary != nil && s.summary() != "" {
		h += 2 + 13
	}
	return h + 1
}

func (s *diagSection) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	h := s.headH(x) + 1
	s.body.Hidden = !s.open()
	if !s.body.Hidden {
		h += s.body.Measure(x, ui.Size{W: a.W - 2, H: math.Inf(1)}).H
	}
	return ui.Size{W: a.W, H: h}
}

func (s *diagSection) Layout(x *ui.Ctx, r ui.Rect) {
	s.Bounds = r
	hh := s.headH(x)
	s.body.Hidden = !s.open()
	if !s.body.Hidden {
		s.body.Layout(x, ui.Rect{X: r.X + 1, Y: r.Y + 1 + hh, W: r.W - 2, H: r.H - hh - 2})
	}
}

func (s *diagSection) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := s.Bounds
	c.FillRoundRect(r, 7, t.Panel)
	hh := s.headH(x)
	head := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: hh}
	bg := t.Panel2
	if x.Hovered(s) {
		bg = t.Hover
	}
	c.FillRoundRect(head, 6, bg)
	if s.open() {
		c.FillRect(ui.Rect{X: head.X, Y: head.Y + head.H - 6, W: head.W, H: 6}, bg)
	}
	c.StrokeRoundRect(r, 7, 1, t.Line)
	ix := head.X + 8
	fy := head.Y + 7
	drawIcon(c, s.icon, ui.Rect{X: ix, Y: fy + 2, W: 11, H: 11}, t.Muted)
	tf := t.SansFont(10, ui.WeightSemibold)
	c.Text(tf, t.Text, ix+11+6, fy+(15-c.MeasureText(tf, "Ag").H)/2, ui.TextFits(c, tf, s.title, head.W-50))
	if s.summary != nil {
		if sum := s.summary(); sum != "" {
			sf := t.SansFont(9, ui.WeightMedium)
			c.Text(sf, t.Muted, ix, fy+15+2+(13-c.MeasureText(sf, "Ag").H)/2, ui.TextFits(c, sf, sum, head.W-50))
		}
	}
	ch := arrowRight
	if s.open() {
		ch = arrowDown
	}
	drawIcon(c, ch, ui.Rect{X: head.X + head.W - 8 - 13, Y: head.Y + (hh-13)/2, W: 13, H: 13}, t.Muted)
	if x.FocusVisible(s) {
		c.StrokeRoundRect(ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}, 9, 2, t.Accent)
	}
	if !s.body.Hidden {
		c.FillRect(ui.Rect{X: head.X, Y: head.Y + hh, W: head.W, H: 1}, t.Line)
		ui.PaintChildren(x, c, &s.Node)
	}
}

func (s *diagSection) Event(x *ui.Ctx, e *ui.Event) bool {
	head := ui.Rect{X: s.Bounds.X, Y: s.Bounds.Y, W: s.Bounds.W, H: s.headH(x) + 1}
	switch e.Kind {
	case ui.MouseDown, ui.MouseMove:
		return head.Contains(e.Pos)
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && head.Contains(e.Pos) {
			s.setOpen(!s.open())
			s.c.update()
			return true
		}
	case ui.KeyDown:
		if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
			s.setOpen(!s.open())
			s.c.update()
			return true
		}
	}
	return false
}

// ---- layout of the body ----

// diagConfigBody is #toolConfigScroll: the target column and the options,
// side by side in a roomy narrow workspace (1.1fr / 1fr, gap 14, the options
// with a left rule) or stacked with a rule between.
type diagConfigBody struct {
	ui.Node
	c           *diagConfig
	left, right *ui.Box
	roomy       bool
}

func (b *diagConfigBody) cols(w float64) (float64, float64) {
	inner := w - 22
	if !b.roomy {
		return inner, inner
	}
	lw := (inner - 14) * 1.1 / 2.1
	return lw, inner - 14 - lw
}

func (b *diagConfigBody) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	lw, rw := b.cols(a.W)
	ls := b.left.Measure(x, ui.Size{W: lw, H: math.Inf(1)})
	if b.roomy {
		rs := b.right.Measure(x, ui.Size{W: rw - 14, H: math.Inf(1)})
		return ui.Size{W: a.W, H: math.Max(ls.H, rs.H) + 20}
	}
	rs := b.right.Measure(x, ui.Size{W: rw, H: math.Inf(1)})
	return ui.Size{W: a.W, H: ls.H + 21 + rs.H + 20}
}

func (b *diagConfigBody) Layout(x *ui.Ctx, r ui.Rect) {
	b.Bounds = r
	lw, rw := b.cols(r.W)
	ls := b.left.Measure(x, ui.Size{W: lw, H: math.Inf(1)})
	b.left.Layout(x, ui.Rect{X: r.X + 11, Y: r.Y + 10, W: lw, H: ls.H})
	if b.roomy {
		rs := b.right.Measure(x, ui.Size{W: rw - 14, H: math.Inf(1)})
		b.right.Layout(x, ui.Rect{X: r.X + 11 + lw + 14 + 14, Y: r.Y + 10, W: rw - 14, H: rs.H})
		return
	}
	rs := b.right.Measure(x, ui.Size{W: rw, H: math.Inf(1)})
	b.right.Layout(x, ui.Rect{X: r.X + 11, Y: r.Y + 10 + ls.H + 21, W: rw, H: rs.H})
}

func (b *diagConfigBody) Paint(x *ui.Ctx, c ui.Canvas) {
	r := b.Bounds
	if b.roomy {
		rx := b.right.Bounds.X - 14
		c.FillRect(ui.Rect{X: rx, Y: r.Y + 10, W: 1, H: math.Max(b.left.Bounds.H, b.right.Bounds.H)}, x.Theme.Line)
	} else {
		c.FillRect(ui.Rect{X: r.X + 11, Y: b.right.Bounds.Y - 11, W: b.right.Bounds.W, H: 1}, x.Theme.Line)
	}
	ui.PaintChildren(x, c, &b.Node)
}

func (b *diagConfigBody) Event(*ui.Ctx, *ui.Event) bool { return false }

// formGrid is .tool-options: two equal columns (gap 8 / 7), wide fields
// span both, items in a row align to the bottom.
type formGrid struct {
	ui.Node
	items       []formItem
	Gap, ColGap float64
}

type formItem struct {
	w    ui.Widget
	wide bool
}

func (g *formGrid) rows(x *ui.Ctx, w float64) [][]formItem {
	var rows [][]formItem
	var cur []formItem
	for _, it := range g.items {
		if !ui.Visible(it.w) {
			continue
		}
		if it.wide {
			if len(cur) > 0 {
				rows = append(rows, cur)
				cur = nil
			}
			rows = append(rows, []formItem{it})
			continue
		}
		cur = append(cur, it)
		if len(cur) == 2 {
			rows = append(rows, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	return rows
}

func (g *formGrid) colW(w float64) float64 { return (w - g.ColGap) / 2 }

func (g *formGrid) rowH(x *ui.Ctx, row []formItem, w float64) float64 {
	h := 0.0
	for _, it := range row {
		iw := g.colW(w)
		if it.wide {
			iw = w
		}
		h = math.Max(h, it.w.Measure(x, ui.Size{W: iw, H: math.Inf(1)}).H)
	}
	return h
}

func (g *formGrid) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	g.Children = g.Children[:0]
	for _, it := range g.items {
		g.Children = append(g.Children, it.w)
	}
	h := 0.0
	rows := g.rows(x, a.W)
	for i, row := range rows {
		if i > 0 {
			h += g.Gap
		}
		h += g.rowH(x, row, a.W)
	}
	return ui.Size{W: a.W, H: h}
}

func (g *formGrid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	y := r.Y
	for _, row := range g.rows(x, r.W) {
		rh := g.rowH(x, row, r.W)
		cx := r.X
		for _, it := range row {
			iw := g.colW(r.W)
			if it.wide {
				iw = r.W
			}
			ih := it.w.Measure(x, ui.Size{W: iw, H: math.Inf(1)}).H
			it.w.Layout(x, ui.Rect{X: cx, Y: y + rh - ih, W: iw, H: ih})
			cx += iw + g.ColGap
		}
		y += rh + g.Gap
	}
}

func (g *formGrid) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *formGrid) Event(*ui.Ctx, *ui.Event) bool { return false }

// parsePorts is NetworkToolkitScanScopes.parsePorts (scan-scopes.js), with
// its messages.
func parsePorts(value string, limit int) ([]int, error) {
	if len(value) > 16384 {
		return nil, errorString("The TCP port list is too long. Use no more than 16,384 bytes.")
	}
	text := rePortDash.ReplaceAllString(strings.TrimSpace(value), "-")
	groups := strings.Split(text, ",")
	for _, g := range groups {
		if strings.TrimSpace(g) == "" {
			return nil, errorString("Enter TCP ports or ranges. Separate entries with commas, spaces or new lines.")
		}
	}
	seen := map[int]bool{}
	tooMany := errorString("Choose no more than " + groupThousands(limit) + " TCP ports for this tool.")
	for _, g := range groups {
		parts := strings.FieldsFunc(g, func(r rune) bool { return strings.ContainsRune("; \t\r\n\f\v", r) })
		if len(parts) == 0 {
			return nil, errorString("Enter at least one TCP port or range.")
		}
		for _, part := range parts {
			m := rePortEntry.FindStringSubmatch(part)
			if m == nil {
				return nil, errorString("Invalid TCP entry \"" + clipUnits(part, 80) + "\". Use port numbers or ranges such as 8000-8010.")
			}
			first, err1 := strconv.Atoi(m[1])
			last, err2 := first, error(nil)
			if m[2] != "" {
				last, err2 = strconv.Atoi(m[2])
			}
			if err1 != nil || err2 != nil || first < 1 || last > 65535 || last < first {
				return nil, errorString("TCP ports must be from 1 to 65,535 with ascending ranges.")
			}
			if last-first+1 > limit {
				return nil, tooMany
			}
			for port := first; port <= last; port++ {
				seen[port] = true
				if len(seen) > limit {
					return nil, tooMany
				}
			}
		}
	}
	out := make([]int, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Ints(out)
	return out, nil
}

var (
	rePortDash  = regexp.MustCompile(`[\t ]*-[\t ]*`)
	rePortEntry = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)
)

func groupThousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// clipUnits is String.slice(0, n) in UTF-16 units.
func clipUnits(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	return string(utf16.Decode(u[:n]))
}

func nonEmpty(v ...string) []string {
	var out []string
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
