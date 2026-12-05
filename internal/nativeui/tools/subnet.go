package tools

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// Network utilities (renderUtilities): the IPv4 subnet calculator with its
// possible networks and split, the transfer time estimate and the MAC
// formatter. Everything is calculated locally; nothing reaches the network.

func init() {
	app.Register("subnet", app.Page{
		Title:     "Network utilities",
		FullBleed: true,
		Footer:    true,
		Padding:   &ui.Insets{Top: 8, Right: 10, Bottom: 6, Left: 10},
		Build:     func(s *app.Shell) ui.Widget { return newUtilitiesPage(envOf(s)) },
	})
}

var utilityTabs = [][3]string{{"subnet", "IPv4 subnet", "calculator"}, {"bandwidth", "Transfer estimate", "activity"}, {"mac", "MAC formatter", "network"}}

// subnetPlanState is index.html's subnetPlanState (memory only).
var subnetPlanState = struct {
	open, splitOpen bool
	filter, sort    string
	split           int
}{sort: "asc"}

type utilitiesPage struct {
	ui.Box
	e    *env
	tabs *ui.Box
	body *ui.Box
}

func newUtilitiesPage(e *env) ui.Widget {
	p := &utilitiesPage{e: e}
	p.Axis, p.Align, p.Gap = ui.AxisColumn, ui.AlignStretch, 8
	p.Grow = 1
	reset := newXbtn("Reset layout", "refresh", "ghost", 12, 10, 32, func() { (&diagPage{e: e, tool: "subnet"}).resetLayout() })
	reset.Gap = 6
	p.tabs = ui.HBox(4)
	p.tabs.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Bottom: 10}, Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	p.body = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	p.body.Grow = 1
	p.Children = []ui.Widget{ui.HBox(0, reset), p.tabs, p.body}
	p.render()
	return pageRoot(p)
}

func (e *env) utilityTab() string {
	t := e.app.State.String("utilityTab", "subnet")
	for _, u := range utilityTabs {
		if u[0] == t {
			return t
		}
	}
	return "subnet"
}

func (p *utilitiesPage) render() {
	active := p.e.utilityTab()
	p.tabs.Children = nil
	for _, t := range utilityTabs {
		t := t
		b := newXbtn(t[1], t[2], "tab", 11, 10, 29, func() {
			p.e.app.State.Set("utilityTab", t[0])
			p.render()
		})
		b.Weight, b.Gap, b.IconSz = ui.WeightMedium, 8, 15
		b.Selected = t[0] == active
		p.tabs.Children = append(p.tabs.Children, b)
	}
	var content ui.Widget
	switch active {
	case "bandwidth":
		content = ui.NewScroll(newBandwidthTab(p.e))
	case "mac":
		content = newMacTab(p.e)
	default:
		content = ui.NewScroll(newSubnetTab(p.e))
	}
	p.body.Children = []ui.Widget{content}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// ---- shared pieces ----

// utilPanel is #utilityBody's .panel: a 10/12 px head (16 px title, 11 px
// sub, an icon or action at the right) over a 12 px body.
func utilPanel(title, sub string, right ui.Widget, body ui.Widget) *ui.Box {
	titles := ui.VBox(3, ui.Text(title, 16, ui.WeightBold, ui.ToneText))
	if sub != "" {
		titles.Children = append(titles.Children, ui.Text(sub, 11, ui.WeightNormal, ui.ToneMuted))
	}
	titles.Grow = 1
	head := ui.HBox(12, titles)
	if right != nil {
		head.Children = append(head.Children, right)
	}
	head.Align = ui.AlignCenter
	head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 12), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	wrap := &ui.Box{Node: ui.Node{Children: []ui.Widget{body}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(12)}}
	p := &ui.Box{Node: ui.Node{Children: []ui.Widget{head, wrap}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	return p
}

func hintLine(text string) *ui.Label {
	return &ui.Label{Text: text, Size: 10, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.5}
}

// formField is .field: a label over its control and an optional hint.
func formField(label string, w ui.Widget, hint string) *ui.Box {
	b := ui.VBox(4, fieldLabel(label, 11), w)
	if hint != "" {
		b.Children = append(b.Children, hintLine(hint))
	}
	b.Align = ui.AlignStretch
	return b
}

func monoField(placeholder, value string, onChange func(string)) *ui.TextField {
	f := ui.NewTextField(placeholder, onChange)
	f.Mono, f.FontSize, f.Height, f.Clear = true, 12, 32, true
	f.SetValue(value)
	return f
}

func iconBox(name string) ui.Widget { return iconWidget(name, 17, ui.ToneMuted) }

// noteDisclosure is .subnet-disclosure: a panel whose summary carries a
// second, muted line (.summary-note) and opens its body.
type noteDisclosure struct {
	ui.Box
	head *noteSummary
	body *ui.Box
	Open bool
	// OnToggle runs after the open state changes.
	OnToggle func(open bool)
}

type noteSummary struct {
	ui.Node
	d           *noteDisclosure
	title, note string
}

func newNoteDisclosure(title string, open bool, body *ui.Box) *noteDisclosure {
	d := &noteDisclosure{body: body, Open: open}
	d.head = &noteSummary{d: d, title: title}
	d.head.Focusable, d.head.Cursor, d.head.Label = true, ui.CursorHand, title
	body.Style.Padding = ui.Sym(10, 12)
	d.Axis, d.Align = ui.AxisColumn, ui.AlignStretch
	d.Children = []ui.Widget{d.head, body}
	body.Hidden = !open
	d.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	return d
}

func (d *noteDisclosure) setNote(s string) { d.head.note = s }

func (d *noteDisclosure) toggle() {
	d.Open = !d.Open
	d.body.Hidden = !d.Open
	if d.OnToggle != nil {
		d.OnToggle(d.Open)
	}
}

func (s *noteSummary) fonts(x *ui.Ctx) (ui.Font, ui.Font) {
	return x.Theme.SansFont(12, ui.WeightSemibold), x.Theme.SansFont(10, ui.WeightNormal)
}

func (s *noteSummary) noteLines(x *ui.Ctx, w float64) []string {
	if s.note == "" {
		return nil
	}
	_, nf := s.fonts(x)
	return wrapLines(x, nf, s.note, w-17-24)
}

func (s *noteSummary) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	tf, nf := s.fonts(x)
	h := 10 + ui.LineHeight(tf) + 10
	if n := len(s.noteLines(x, a.W)); n > 0 {
		h += 3 + float64(n)*ui.LineHeight(nf)
	}
	return ui.Size{W: a.W, H: h}
}

func (s *noteSummary) Layout(_ *ui.Ctx, r ui.Rect) { s.Bounds = r }

func (s *noteSummary) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	tf, nf := s.fonts(x)
	r := s.Bounds
	lh := ui.LineHeight(tf)
	top := r.Y + 10
	sz := tf.Size * 0.5
	cx, cy := r.X+12+sz/2+0.5, top+lh*0.54
	var tri []ui.Point
	if s.d.Open {
		tri = []ui.Point{{X: cx - sz/2, Y: cy - sz*0.35}, {X: cx + sz/2, Y: cy - sz*0.35}, {X: cx, Y: cy + sz*0.5}}
	} else {
		tri = []ui.Point{{X: cx - sz*0.35, Y: cy - sz/2}, {X: cx + sz*0.5, Y: cy}, {X: cx - sz*0.35, Y: cy + sz/2}}
	}
	c.FillPath([][]ui.Point{tri}, t.Text)
	c.Text(tf, t.Text, r.X+12+17-4, top, ui.TextFits(c, tf, s.title, r.W-41))
	y := top + lh + 3
	for _, l := range s.noteLines(x, r.W) {
		c.Text(nf, t.Muted, r.X+12+17, y, l)
		y += ui.LineHeight(nf)
	}
	if x.FocusVisible(s) {
		c.StrokeRoundRect(ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}, 6, 2, t.Accent)
	}
}

func (s *noteSummary) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && s.Bounds.Contains(e.Pos) {
			s.d.toggle()
			x.Invalidate()
		}
		return true
	case ui.KeyDown:
		if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
			s.d.toggle()
			x.Invalidate()
			return true
		}
	}
	return false
}

func (e *env) saveCSV(title, name, text string) {
	e.shell.SaveFile(title, name, "csv", []app.FileFilter{{Label: "CSV files", Pattern: "*.csv"}}, func(path string) {
		if path == "" {
			return
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			e.toast("Could not save "+baseName(path)+": "+err.Error(), "error")
			return
		}
		e.toast("Saved "+baseName(path)+".", "success")
	})
}

func fmtCount(n uint64) string { return num(float64(n), 0) }

// ---- IPv4 subnet ----

type subnetTab struct {
	ui.Box
	e                    *env
	input, compare       *ui.TextField
	prefix               *ui.Select
	result               *ui.Box
	possible             *noteDisclosure
	planContext          *ui.Label
	filter               *ui.TextField
	sortSel              *ui.Select
	planErr              *ui.Label
	countL, matchL       *ui.Label
	current, clear       *xbtn
	copyList, exportList *xbtn
	rows                 *possibleTable
	split                *noteDisclosure
	splitSel             *ui.Select
	splitCalc, splitCSV  *ui.Button
	splitResult          *ui.Box
	splitNotice          *ui.Box
	selected             *plannedSubnet
	plan                 *plannerPlan
}

func (e *env) subnetPrefixState() int {
	p := e.app.State.Int("subnetPrefix", 24)
	if p < 0 || p > 32 {
		p = 24
	}
	return p
}

func prefixOptions() []ui.Option {
	opts := make([]ui.Option, 0, 33)
	for p := 0; p <= 32; p++ {
		s := planSubnet(0, p)
		suffix := " hosts"
		if p == 31 {
			suffix = " endpoints"
		} else if p == 32 {
			suffix = " address"
		}
		opts = append(opts, ui.Option{Value: strconv.Itoa(p), Text: "/" + strconv.Itoa(p) + " · " + s.MaskAddress + " · " + fmtCount(s.Usable) + suffix})
	}
	return opts
}

func newSubnetTab(e *env) ui.Widget {
	t := &subnetTab{e: e}
	t.Axis, t.Align, t.Gap = ui.AxisColumn, ui.AlignStretch, 0
	t.Style.Padding = ui.Insets{Top: 12, Bottom: 12}
	t.input = monoField("192.168.10.25/26", e.app.State.String("subnetInput", ""), func(string) { t.calculate(false) })
	t.input.OnEnter = func() { t.calculate(true) }
	t.prefix = ui.NewSelect(prefixOptions(), strconv.Itoa(e.subnetPrefixState()), func(v string) { t.selectPrefix(v) })
	t.prefix.Mono = true
	t.compare = monoField("192.168.10.50", e.app.State.String("subnetCompare", ""), func(string) { t.calculate(false) })
	t.compare.OnEnter = func() { t.calculate(true) }
	calc := ui.NewButton("Calculate", "calculator", ui.BtnPrimary, func() { t.calculate(true) })
	local := ui.NewButton("Use local subnet", "", ui.BtnGhost, func() { t.useLocal() })
	local.Disabled = localIPv4Prefix(e) == ""
	form := ui.VBox(9,
		formField("IPv4 address or network", t.input, "Accepts an address, CIDR, or dotted mask such as 192.168.10.25 255.255.255.192. The entered address stays the anchor."),
		formField("CIDR prefix", t.prefix, "A bare IPv4 address uses the selected prefix. The initial default is /24."),
		formField("Check another address (optional)", t.compare, ""),
		ui.HBox(8, calc, local),
		notice("", "info", "", "/31 networks use point-to-point host accounting. /32 identifies one address. This calculator does not change network settings."),
	)
	form.Align = ui.AlignStretch
	calculator := utilPanel("IPv4 subnet calculator", "CIDR, masks, and host ranges", iconBox("calculator"), form)

	t.possible = t.possibleNetworks()
	column := ui.VBox(12, calculator, t.possible)
	column.Align = ui.AlignStretch

	t.result = ui.VBox(0)
	t.result.Align = ui.AlignStretch
	cp := newXbtn("", "copy", "iconbtn", 13, 6, 34, func() { t.copyDetails() })
	cp.Tooltip = "Copy subnet details"
	details := utilPanel("Subnet details", "", cp, t.result)

	grid := &Grid{AutoMin: 300, Gap: 12, Start: true}
	grid.Children = []ui.Widget{column, details}
	t.split = t.splitSection()
	t.Children = []ui.Widget{grid, marginTop(t.split, 10)}
	t.calculate(false)
	return t
}

// localIPv4Prefix is use-local-subnet's address: the first IPv4 address
// with a prefix on an adapter that is up and not loopback.
func localIPv4Prefix(e *env) string {
	for _, a := range e.app.System.Interfaces {
		if !a.Up || a.Loopback {
			continue
		}
		for _, v := range a.Addresses {
			if v != "" && v[0] >= '0' && v[0] <= '9' && strings.Contains(v, ".") && strings.Contains(v, "/") {
				return v
			}
		}
	}
	return ""
}

func (t *subnetTab) useLocal() {
	addr := localIPv4Prefix(t.e)
	if addr == "" {
		t.e.toast("No local IPv4 prefix was reported. Enter the address and prefix manually.", "error")
		return
	}
	t.input.SetValue(addr)
	t.calculate(true)
}

var reAnchorSplit = regexp.MustCompile(`[/` + jsWS + `]`)

func (t *subnetTab) selectPrefix(v string) {
	p, err := strconv.Atoi(v)
	if err != nil || p < 0 || p > 32 {
		return
	}
	t.e.app.State.Set("subnetPrefix", p)
	anchor := reAnchorSplit.Split(jsTrim(t.input.Value), 2)[0]
	value := ""
	if anchor != "" {
		value = anchor + "/" + strconv.Itoa(p)
	}
	t.input.SetValue(value)
	t.calculate(false)
}

func (t *subnetTab) calculate(explicit bool) {
	e := t.e
	input := strings.TrimSpace(t.input.Value)
	cmp := strings.TrimSpace(t.compare.Value)
	e.app.State.Set("subnetInput", input)
	e.app.State.Set("subnetCompare", cmp)
	t.input.Invalid = false
	if input == "" {
		t.prefix.Value = strconv.Itoa(e.subnetPrefixState())
		t.result.Children = []ui.Widget{emptyState("calculator", "Enter a subnet", "The network, broadcast, host range, and masks will be calculated locally.", true)}
		t.update(nil)
		return
	}
	s, err := plannerCalculate(input, e.subnetPrefixState())
	if err != nil {
		if regexp.MustCompile(`[/` + jsWS + `]`).MatchString(input) {
			t.prefix.Value = ""
		} else {
			t.prefix.Value = strconv.Itoa(e.subnetPrefixState())
		}
		t.input.Invalid = true
		t.result.Children = []ui.Widget{notice(onOff(explicit, "warn", ""), "info", "", err.Error())}
		t.update(nil)
		return
	}
	e.app.State.Set("subnetPrefix", s.Prefix)
	t.prefix.Value = strconv.Itoa(s.Prefix)
	k := plannerClassify(s.IP)
	upperKey := "Broadcast"
	if s.Prefix == 0 || s.Prefix >= 31 {
		upperKey = "Upper address"
	}
	classMask := "Not applicable"
	if k.DefaultPrefix >= 0 {
		classMask = k.DefaultMask + " /" + strconv.Itoa(k.DefaultPrefix)
	}
	var bin []string
	for _, o := range strings.Split(s.MaskAddress, ".") {
		n, _ := strconv.Atoi(o)
		bin = append(bin, leftPad(strconv.FormatInt(int64(n), 2), 8, '0'))
	}
	grid := kvGridOf([][2]string{
		{"Network", s.CIDR}, {upperKey, s.UpperAddress},
		{"Subnet mask", s.MaskAddress}, {"Wildcard mask", s.WildcardAddress},
		{"First usable address", s.FirstAddress}, {"Last usable address", s.LastAddress},
		{"Address class (traditional)", k.Label}, {"Default classful mask", classMask},
		{"Address category", addressCategory(s.IP)}, {"Input address", s.Address},
		{"Binary subnet mask", strings.Join(bin, ".")},
	})
	grid.SpanLast = true
	classNote := &ui.Label{Text: "Based on the entered address. " + k.Note, Size: 10, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.6}
	kids := []ui.Widget{
		joinedStats([3]string{"Usable addresses", fmtCount(s.Usable), ""}, [3]string{"Total addresses", fmtCount(s.Total), ""}, [3]string{"Prefix", "/" + strconv.Itoa(s.Prefix), ""}),
		grid, marginTop(classNote, -5),
	}
	if cmp != "" {
		if n, err := ipToNum(cmp); err == nil {
			within := uint64(n) >= s.Network && uint64(n) <= s.Upper
			text := numToIp(n) + onOff(within, " belongs to ", " does not belong to ") + s.CIDR + "."
			kids = append(kids, marginTop(notice(onOff(within, "info", "warn"), onOff(within, "check", "info"), "", text), 8))
		} else {
			kids = append(kids, marginTop(notice("warn", "alert", "", err.Error()), 8))
		}
	}
	kids = append(kids, marginTop(helpLine(s.Note), 8))
	t.result.Children = kids
	t.update(&s)
}

func leftPad(s string, n int, c byte) string {
	for len(s) < n {
		s = string(c) + s
	}
	return s
}

func (t *subnetTab) copyDetails() {
	s, err := plannerCalculate(strings.TrimSpace(t.input.Value), t.e.subnetPrefixState())
	if err != nil {
		t.e.toast("Calculate a valid subnet before copying its details.", "error")
		return
	}
	k := plannerClassify(s.IP)
	upper := "Broadcast: "
	if s.Prefix == 0 || s.Prefix >= 31 {
		upper = "Upper address: "
	}
	classMask := "Not applicable"
	if k.DefaultPrefix >= 0 {
		classMask = k.DefaultMask + " /" + strconv.Itoa(k.DefaultPrefix)
	}
	t.e.copyText(strings.Join([]string{"Input address: " + s.Address, "Network: " + s.CIDR, "Subnet mask: " + s.MaskAddress,
		"Wildcard mask: " + s.WildcardAddress, upper + s.UpperAddress, "First usable: " + s.FirstAddress, "Last usable: " + s.LastAddress,
		"Usable addresses: " + strconv.FormatUint(s.Usable, 10), "Address class (traditional): " + k.Label, "Default classful mask: " + classMask,
		k.Note, s.Note}, "\n"))
}

func (t *subnetTab) update(s *plannedSubnet) {
	t.selected = s
	t.renderPossible()
	t.updateSplit()
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// ---- possible networks ----

func (t *subnetTab) possibleNetworks() *noteDisclosure {
	t.planContext = &ui.Label{Size: 11, Tone: ui.ToneMuted, Wrap: true}
	t.filter = ui.NewTextField("192.168.10.80 or 192.168.0.0/20", func(v string) {
		subnetPlanState.filter = v
		t.renderPossible()
	})
	t.filter.Mono, t.filter.FontSize, t.filter.Height, t.filter.Clear = true, 11, 31, true
	t.filter.SetValue(subnetPlanState.filter)
	t.sortSel = ui.NewSelect([]ui.Option{{Value: "asc", Text: "Ascending"}, {Value: "desc", Text: "Descending"}}, subnetPlanState.sort, func(v string) {
		subnetPlanState.sort = onOff(v == "desc", "desc", "asc")
		t.renderPossible()
	})
	t.sortSel.Small = true
	controls := &Grid{Cols: []GridCol{{Fr: 1}, {Min: 115}}, Gap: 8}
	controls.Children = []ui.Widget{formField("Find by IPv4 address or overlapping CIDR", t.filter, ""), formField("Network order", t.sortSel, "")}
	t.planErr = &ui.Label{Size: 11, Tone: ui.ToneBad, Wrap: true}
	t.countL = &ui.Label{Size: 11, Weight: ui.WeightBold, Tone: ui.ToneText}
	t.matchL = &ui.Label{Size: 11, Tone: ui.ToneMuted}
	t.current = smallBtn("Current subnet", "", "default", func() { t.showCurrent() })
	t.clear = smallBtn("Clear filter", "", "ghost", func() {
		subnetPlanState.filter = ""
		t.filter.SetValue("")
		t.renderPossible()
		if lastCtx != nil {
			lastCtx.Focus(t.filter)
		}
	})
	t.copyList = smallBtn("Copy list", "copy", "ghost", func() {
		if t.plan != nil && len(t.plan.Rows) > 0 {
			var out []string
			for _, r := range t.plan.Rows {
				out = append(out, r.CIDR)
			}
			t.e.copyText(strings.Join(out, "\n"))
		}
	})
	t.copyList.Tooltip = "Copy every displayed network as CIDR"
	t.exportList = smallBtn("Export CSV", "download", "ghost", func() {
		if t.plan == nil || len(t.plan.Rows) == 0 {
			return
		}
		lines := []string{"Network address,Prefix,First usable,Last usable,Broadcast address"}
		for _, r := range t.plan.Rows {
			lines = append(lines, strings.Join([]string{r.NetworkAddress, "/" + strconv.Itoa(r.Prefix), r.FirstAddress, r.LastAddress, orText(r.BroadcastAddress, "Not applicable")}, ","))
		}
		t.e.saveCSV("Export possible networks", "IPv4_Possible_Networks.csv", strings.Join(lines, "\r\n"))
	})
	t.exportList.Tooltip = "Export every displayed network"
	summary := ui.HBox(0, t.countL, t.matchL)
	summary.Grow = 1
	btns := ui.HBox(6, t.current, t.clear, t.copyList, t.exportList)
	btns.Wrap = true
	toolbar := ui.HBox(7, summary, btns)
	toolbar.Align, toolbar.Wrap = ui.AlignCenter, true
	t.rows = &possibleTable{e: t.e, hover: -1}
	body := ui.VBox(0, t.planContext, marginTop(controls, 9),
		marginTop(hintLine("An address finds its containing subnet. A CIDR finds every intersecting subnet. These are calculated ranges, not scanned or assigned networks."), 4),
		marginTop(t.planErr, 8), marginTop(toolbar, 9), marginTop(t.rows, 6))
	body.Align = ui.AlignStretch
	d := newNoteDisclosure("Possible networks", subnetPlanState.open, body)
	d.OnToggle = func(open bool) { subnetPlanState.open = open }
	return d
}

func possibleExplanation(s *plannedSubnet) string {
	switch {
	case s.Prefix == 0:
		return "The /0 mask describes the entire IPv4 address space as one network."
	case s.Prefix == 32:
		return "The /32 mask describes only the entered host address."
	case s.Prefix%8 == 0:
		return "This mask ends at an octet boundary, so there is one /" + strconv.Itoa(s.Prefix) + " network for the entered address."
	}
	fixed := s.Prefix / 8
	octets := strings.Split(s.Address, ".")
	step := 1 << (8 - s.Prefix%8)
	position := []string{"first", "second", "third", "fourth"}[fixed]
	out := "No leading octets are fixed. "
	if fixed == 1 {
		out = "The first 1 octet (" + octets[0] + ") stays fixed. "
	} else if fixed > 1 {
		out = "The first " + strconv.Itoa(fixed) + " octets (" + strings.Join(octets[:fixed], ".") + ") stay fixed. "
	}
	return out + "The " + position + " octet advances in steps of " + strconv.Itoa(step) + "."
}

func (t *subnetTab) renderPossible() {
	s := t.selected
	t.plan = nil
	t.planErr.Text = ""
	t.planErr.Hidden = true
	t.filter.Invalid = false
	t.filter.ReadOnly, t.sortSel.Disabled = s == nil, s == nil
	t.rows.plan, t.rows.empty = nil, ""
	setDisabled := func(available bool) {
		t.copyList.Disabled, t.exportList.Disabled = !available, !available
		t.current.Disabled = s == nil
		t.clear.Disabled = s == nil || subnetPlanState.filter == ""
	}
	if s == nil {
		t.possible.setNote("Enter a valid IPv4 address and mask")
		t.planContext.Text = "Enter a valid subnet above to list the possible networks."
		t.countL.Text, t.matchL.Text = "", ""
		t.rows.empty = "No valid subnet is selected."
		setDisabled(false)
		return
	}
	base, _ := plannerPage(*s, "", subnetPlanState.sort, plannerPageMax)
	count := base.NetworkCount
	ps := strconv.Itoa(s.Prefix)
	if count == 1 {
		t.possible.setNote("One /" + ps + onOff(s.Prefix == 32, " host route: ", " network: ") + s.CIDR)
	} else {
		t.possible.setNote("All " + fmtCount(count) + " possible /" + ps + " networks for " + base.BasePattern)
	}
	t.planContext.Text = possibleExplanation(s) + " Current subnet: " + s.CIDR + "."
	t.countL.Text = fmtCount(count) + " possible " + onOff(count == 1, "network", "networks")
	plan := base
	if strings.TrimSpace(subnetPlanState.filter) != "" {
		p, err := plannerPage(*s, subnetPlanState.filter, subnetPlanState.sort, plannerPageMax)
		if err != nil {
			t.planErr.Text, t.planErr.Hidden = err.Error(), false
			t.filter.Invalid = true
			t.matchL.Text = " · Correct the filter to view networks"
			t.rows.empty = "Enter one complete IPv4 address or CIDR, or clear the filter."
			setDisabled(false)
			return
		}
		plan = p
	}
	t.plan = &plan
	if plan.Filter != "" {
		t.matchL.Text = " · " + fmtCount(plan.Total) + " matching " + onOff(plan.Total == 1, "network", "networks")
	} else {
		t.matchL.Text = " · All shown"
	}
	t.current.Tooltip = onOff(plan.CurrentShown, "Show the subnet containing the entered address", "Clear the filter and show the subnet containing the entered address")
	t.rows.plan = &plan
	if len(plan.Rows) == 0 {
		t.rows.empty = "No possible networks overlap the entered address or CIDR."
	}
	setDisabled(len(plan.Rows) > 0)
}

func (t *subnetTab) showCurrent() {
	if t.plan == nil || !t.plan.CurrentShown {
		subnetPlanState.filter = ""
		t.filter.SetValue("")
		t.renderPossible()
	}
	t.rows.revealSelected = true
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// possibleTable is #possibleTable inside .possible-table-wrap: a sticky
// header and at most 128 rows, 240 px high with its own scroll.
type possibleTable struct {
	ui.Node
	e              *env
	plan           *plannerPlan
	empty          string
	scroll         float64
	hover          int
	revealSelected bool
}

const (
	possibleHeadH = 30.0
	possibleMaxH  = 240.0
)

func (p *possibleTable) rowH(x *ui.Ctx, r plannerRow) float64 {
	h := 6 + 2*ui.LineHeight(x.Theme.MonoFont(11, ui.WeightNormal)) + 6
	if r.Selected {
		h = math.Max(h, 6+ui.LineHeight(x.Theme.MonoFont(11, ui.WeightBold))+3+ui.LineHeight(x.Theme.SansFont(9, ui.WeightNormal))+6)
	}
	return math.Ceil(h)
}

func (p *possibleTable) contentH(x *ui.Ctx) float64 {
	if p.plan == nil || len(p.plan.Rows) == 0 {
		return 60
	}
	h := 0.0
	for _, r := range p.plan.Rows {
		h += p.rowH(x, r) + 1
	}
	return h
}

func (p *possibleTable) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	return ui.Size{W: a.W, H: math.Min(possibleMaxH, possibleHeadH+p.contentH(x)) + 2}
}

func (p *possibleTable) Layout(x *ui.Ctx, r ui.Rect) {
	p.Bounds = r
	maxScroll := math.Max(0, p.contentH(x)-(r.H-2-possibleHeadH))
	if p.revealSelected && p.plan != nil {
		y := 0.0
		for _, row := range p.plan.Rows {
			h := p.rowH(x, row) + 1
			if row.Selected {
				view := r.H - 2 - possibleHeadH
				if y < p.scroll {
					p.scroll = y
				} else if y+h > p.scroll+view {
					p.scroll = y + h - view
				}
				break
			}
			y += h
		}
		p.revealSelected = false
	}
	p.scroll = math.Max(0, math.Min(p.scroll, maxScroll))
}

func (p *possibleTable) cols(w float64) [4]float64 {
	inner := w - 2 - 40
	return [4]float64{inner * 0.34, inner * 0.36, inner * 0.30, 40}
}

func (p *possibleTable) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := p.Bounds
	c.StrokeRoundRect(b, 8, 1, t.Line)
	inner := ui.Rect{X: b.X + 1, Y: b.Y + 1, W: b.W - 2, H: b.H - 2}
	cw := p.cols(b.W)
	hf := t.SansFont(10, ui.WeightSemibold)
	mono := t.MonoFont(11, ui.WeightNormal)
	monoB := t.MonoFont(11, ui.WeightBold)
	nf := t.SansFont(9, ui.WeightNormal)
	c.PushClip(inner)
	defer c.PopClip()
	body := ui.Rect{X: inner.X, Y: inner.Y + possibleHeadH, W: inner.W, H: inner.H - possibleHeadH}
	if p.plan == nil || len(p.plan.Rows) == 0 {
		mf := t.SansFont(11, ui.WeightNormal)
		msg := ui.TextFits(c, mf, p.empty, body.W-28)
		w := c.MeasureText(mf, msg).W
		p.paintHead(x, c, inner, cw, hf)
		c.Text(mf, t.Muted, body.X+(body.W-w)/2, body.Y+24, msg)
		return
	}
	c.PushClip(body)
	y := body.Y - p.scroll
	lh := ui.LineHeight(mono)
	for i, r := range p.plan.Rows {
		h := p.rowH(x, r)
		if y+h >= body.Y && y <= body.Bottom() {
			row := ui.Rect{X: inner.X, Y: y, W: inner.W, H: h}
			if r.Selected {
				c.FillRect(row, t.AccentBg)
				c.FillRect(ui.Rect{X: row.X, Y: row.Y, W: 3, H: h}, t.Accent)
			}
			cx := inner.X + 7
			c.Text(monoB, t.Text, cx, y+6, ui.TextFits(c, monoB, r.NetworkAddress, cw[0]-14))
			if r.Selected {
				c.Text(nf, t.Accent, cx, y+6+ui.LineHeight(monoB)+3, "Current subnet")
			}
			cx = inner.X + cw[0] + 7
			c.Text(mono, t.Text, cx, y+6, ui.TextFits(c, mono, r.FirstAddress, cw[1]-14))
			if r.First != r.Last {
				c.Text(mono, t.Text, cx, y+6+lh, ui.TextFits(c, mono, " to "+r.LastAddress, cw[1]-14))
			}
			cx = inner.X + cw[0] + cw[1] + 7
			if r.Broadcast {
				c.Text(mono, t.Text, cx, y+6, ui.TextFits(c, mono, r.BroadcastAddress, cw[2]-14))
			} else {
				sf := t.SansFont(11, ui.WeightNormal)
				c.Text(sf, t.Muted, cx, y+6, ui.TextFits(c, sf, "Not applicable", cw[2]-14))
			}
			cr := p.copyRect(i, y, h, cw)
			col := t.Muted
			if p.hover == i {
				c.FillRoundRect(cr, 6, t.Hover)
				col = t.Text
			}
			c.StrokeRoundRect(cr, 6, 1, t.Border)
			drawIcon(c, "copy", ui.Rect{X: cr.X + 6, Y: cr.Y + 6, W: 14, H: 14}, col)
		}
		y += h
		c.FillRect(ui.Rect{X: inner.X, Y: y, W: inner.W, H: 1}, t.Line)
		y++
	}
	c.PopClip()
	p.paintHead(x, c, inner, cw, hf)
	if max := p.contentH(x) - body.H; max > 0 {
		th := math.Max(24, body.H*body.H/(body.H+max))
		ty := body.Y + (body.H-th)*p.scroll/max
		c.FillRoundRect(ui.Rect{X: inner.Right() - 6, Y: ty + 2, W: 4, H: th - 4}, 2, t.Border)
	}
}

func (p *possibleTable) paintHead(x *ui.Ctx, c ui.Canvas, inner ui.Rect, cw [4]float64, hf ui.Font) {
	t := x.Theme
	c.FillRect(ui.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: possibleHeadH}, t.Panel)
	c.FillRect(ui.Rect{X: inner.X, Y: inner.Y + possibleHeadH - 1, W: inner.W, H: 1}, t.Line)
	xx := inner.X
	for i, name := range []string{"Network address", "Usable host range", "Broadcast address", "Copy"} {
		c.Text(hf, t.Muted, xx+7, inner.Y+(possibleHeadH-ui.LineHeight(hf))/2, ui.TextFits(c, hf, name, cw[i]-10))
		xx += cw[i]
	}
}

func (p *possibleTable) copyRect(i int, y, h float64, cw [4]float64) ui.Rect {
	return ui.Rect{X: p.Bounds.X + 1 + cw[0] + cw[1] + cw[2] + 7, Y: y + (h-26)/2, W: 26, H: 26}
}

func (p *possibleTable) hit(x *ui.Ctx, pos ui.Point) int {
	if p.plan == nil {
		return -1
	}
	cw := p.cols(p.Bounds.W)
	top := p.Bounds.Y + 1 + possibleHeadH
	if pos.Y < top || pos.Y > p.Bounds.Bottom()-1 {
		return -1
	}
	y := top - p.scroll
	for i, r := range p.plan.Rows {
		h := p.rowH(x, r)
		if p.copyRect(i, y, h, cw).Contains(pos) {
			return i
		}
		y += h + 1
	}
	return -1
}

func (p *possibleTable) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseWheel:
		max := math.Max(0, p.contentH(x)-(p.Bounds.H-2-possibleHeadH))
		if max <= 0 {
			return false
		}
		before := p.scroll
		p.scroll = math.Max(0, math.Min(max, p.scroll-e.Wheel*40))
		if p.scroll != before {
			x.Invalidate()
			return true
		}
		return false
	case ui.MouseMove:
		h := p.hit(x, e.Pos)
		if h != p.hover {
			p.hover = h
			x.Invalidate()
		}
		p.Cursor = ui.CursorArrow
		p.Tooltip = ""
		if h >= 0 {
			p.Cursor = ui.CursorHand
			p.Tooltip = "Copy " + p.plan.Rows[h].CIDR
		}
		return h >= 0
	case ui.MouseLeave:
		if p.hover != -1 {
			p.hover = -1
			x.Invalidate()
		}
	case ui.MouseDown:
		return p.hit(x, e.Pos) >= 0
	case ui.MouseUp:
		if h := p.hit(x, e.Pos); h >= 0 && e.Button == ui.ButtonLeft {
			p.e.copyText(p.plan.Rows[h].CIDR)
			return true
		}
	}
	return false
}

// ---- split ----

type splitRow struct {
	Subnet, First, Last, Broadcast string
	Usable                         uint64
}

func (t *subnetTab) splitSection() *noteDisclosure {
	t.splitSel = ui.NewSelect(nil, "", func(v string) {
		if p, err := strconv.Atoi(v); err == nil {
			subnetPlanState.split = p
		}
		t.renderSplit()
	})
	t.splitCalc = ui.NewButton("Calculate split", "", ui.BtnDefault, func() { t.renderSplit() })
	t.splitCSV = ui.NewButton("Export CSV", "download", ui.BtnGhost, func() { t.exportSplit() })
	field := formField("Smaller subnet prefix", t.splitSel, "")
	field.MinW = 150
	sel := &ui.Box{Node: ui.Node{Children: []ui.Widget{field}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	sel.FixedW = 205
	controls := ui.HBox(8, sel, t.splitCalc, t.splitCSV)
	controls.Align, controls.Wrap = ui.AlignEnd, true
	t.splitResult = ui.VBox(0)
	t.splitResult.Align = ui.AlignStretch
	t.splitNotice = ui.VBox(0)
	t.splitNotice.Align = ui.AlignStretch
	body := ui.VBox(0, controls, t.splitNotice, t.splitResult)
	body.Align = ui.AlignStretch
	d := newNoteDisclosure("Split into smaller subnets", subnetPlanState.splitOpen, body)
	d.OnToggle = func(open bool) {
		subnetPlanState.splitOpen = open
		if open {
			t.renderSplit()
		}
	}
	return d
}

func (t *subnetTab) updateSplit() {
	s := t.selected
	supported := s != nil && s.Prefix < 32
	t.splitSel.Disabled, t.splitCalc.Disabled, t.splitCSV.Disabled = !supported, !supported, !supported
	t.splitResult.Children = nil
	t.splitNotice.Children = nil
	if !supported {
		t.splitSel.Options, t.splitSel.Value = nil, ""
		if s != nil {
			t.split.setNote("A /32 is a single host route and cannot be split further")
			t.splitNotice.Children = []ui.Widget{marginTop(notice("", "info", "", "A /32 has no smaller IPv4 subnet."), 12)}
		} else {
			t.split.setNote("Enter a valid subnet to calculate smaller ranges")
			t.splitNotice.Children = []ui.Widget{marginTop(notice("", "info", "", "Enter a valid subnet above."), 12)}
		}
		return
	}
	maximum := min(32, s.Prefix+8)
	if subnetPlanState.split <= s.Prefix || subnetPlanState.split > maximum {
		subnetPlanState.split = s.Prefix + 1
	}
	var opts []ui.Option
	for p := s.Prefix + 1; p <= maximum; p++ {
		opts = append(opts, ui.Option{Value: strconv.Itoa(p), Text: "/" + strconv.Itoa(p) + " (" + fmtCount(uint64(1)<<(p-s.Prefix)) + " subnets)"})
	}
	t.splitSel.Options, t.splitSel.Value = opts, strconv.Itoa(subnetPlanState.split)
	t.split.setNote("Divide " + s.CIDR + " into up to 256 smaller ranges")
	if t.split.Open {
		t.renderSplit()
	}
}

func (t *subnetTab) splitRows() ([]splitRow, error) {
	s := t.selected
	if s == nil {
		return nil, pfail("split", "Choose a supported smaller subnet.")
	}
	p := subnetPlanState.split
	if p <= s.Prefix || p > 32 || p-s.Prefix > 8 {
		return nil, pfail("split", "Choose a supported smaller subnet.")
	}
	total := uint64(1) << (32 - p)
	count := uint64(1) << (p - s.Prefix)
	rows := make([]splitRow, 0, count)
	for i := uint64(0); i < count; i++ {
		n := s.Network + i*total
		c := planSubnet(n, p)
		r := splitRow{Subnet: c.CIDR, First: c.FirstAddress, Last: c.LastAddress, Broadcast: "Not applicable", Usable: c.Usable}
		if c.Broadcast {
			r.Broadcast = c.BroadcastAddress
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func (t *subnetTab) renderSplit() {
	rows, err := t.splitRows()
	if err != nil {
		t.e.toast(err.Error(), "error")
		return
	}
	list := t.e.dataList(&ListConfig{
		ID: "utility:subnet-split", View: "utility:subnet-split", Name: "subnets",
		Columns: []ListCol{
			{ID: "subnet", Name: "Subnet", Type: "ip", Value: func(r any) any { return r.(splitRow).Subnet }},
			{ID: "first", Name: "First usable", Type: "ip", Value: func(r any) any { return r.(splitRow).First }},
			{ID: "last", Name: "Last usable", Type: "ip", Value: func(r any) any { return r.(splitRow).Last }},
			{ID: "broadcast", Name: "Broadcast", Type: "ip", Value: func(r any) any { return r.(splitRow).Broadcast }},
			{ID: "usable", Name: "Usable addresses", Type: "number", Value: func(r any) any { return float64(r.(splitRow).Usable) }, Text: func(r any) string { return fmtCount(r.(splitRow).Usable) }},
		},
		Rows: func() []any {
			out := make([]any, len(rows))
			for i, r := range rows {
				out[i] = r
			}
			return out
		},
		Search: func(r any) string {
			s := r.(splitRow)
			return strings.Join([]string{s.Subnet, s.First, s.Last, s.Broadcast, strconv.FormatUint(s.Usable, 10)}, " ")
		},
		DefaultSort: "subnet",
	})
	t.splitResult.Children = []ui.Widget{marginTop(list, 12)}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (t *subnetTab) exportSplit() {
	rows, err := t.splitRows()
	if err != nil {
		t.e.toast(err.Error(), "error")
		return
	}
	lines := []string{"Subnet,First usable,Last usable,Broadcast,Usable addresses"}
	for _, r := range rows {
		lines = append(lines, strings.Join([]string{r.Subnet, r.First, r.Last, r.Broadcast, strconv.FormatUint(r.Usable, 10)}, ","))
	}
	t.e.saveCSV("Export subnets", "IPv4_Subnets.csv", strings.Join(lines, "\r\n"))
}

func joinedStats(items ...[3]string) *statRow {
	r := compactStats(items...)
	r.Joined = true
	return r
}
