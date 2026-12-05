package app

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
)

// The Packets view: detail filters, the list scope, the virtualized packet
// list and the packet inspector (tableHTML, packetRowHTML, renderDetail).

var packetPalette = map[string]string{
	"error": "#ff0000", "warn": "#ffff00", "note": "#0000ff", "other": "#8a97a8",
	"tcp": "#5b8def", "udp": "#2fb7a3", "dns": "#e0a03c", "dhcp": "#c99a6b", "arp": "#b0855a",
	"icmp": "#e8745a", "icmpv6": "#e8745a", "tls": "#9a78ec", "http": "#5fbf5f", "ssh": "#d46fb0",
	"mdns": "#c08be0", "smb": "#6fa0a8", "ntp": "#9aa86b", "wireguard": "#4fa3d4", "lldp": "#8fb87a", "cdp": "#a3b85a",
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]`)

func protocolKey(name string) string { return nonAlnum.ReplaceAllString(strings.ToLower(name), "") }

func packetProtocolColor(name string) ui.Color {
	if c, ok := packetPalette[protocolKey(name)]; ok {
		return ui.Hex(c)
	}
	return ui.Hex(packetPalette["other"])
}

var (
	reBadNotes  = regexp.MustCompile(`malformed|invalid|incomplete`)
	reDrop      = regexp.MustCompile(`drop reason`)
	reDNSWarn   = regexp.MustCompile(`servfail|refused`)
	reDHCPWarn  = regexp.MustCompile(`nak|decline`)
	reICMPWarn  = regexp.MustCompile(`unreachable|administratively prohibited`)
	reNXDomain  = regexp.MustCompile(`nxdomain`)
	reRetrans   = regexp.MustCompile(`retransmission|out-of-order`)
	reDHCPType  = regexp.MustCompile(`(?i)^DHCP\s+(Discover|Offer|Request|Decline|ACK|NAK|Release|Inform)\b`)
	reMAC       = regexp.MustCompile(`(?i)^[\da-f]{2}(:[\da-f]{2}){5}$`)
	reIPv4      = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
	reIPv6Value = regexp.MustCompile(`(?i)^[\da-f:.]+(?:%[\w.-]+)?$`)
)

// packetLevel is the page's packetLevel.
func packetLevel(p capture.Packet) string {
	switch p.Highlight {
	case "error", "warn", "note":
		return p.Highlight
	}
	notes := strings.ToLower(strings.Join(p.Expert, " "))
	info := strings.ToLower(p.Info)
	switch {
	case reBadNotes.MatchString(notes):
		return "error"
	case reDrop.MatchString(notes) || p.Protocol == "DNS" && reDNSWarn.MatchString(info) || p.Protocol == "DHCP" && reDHCPWarn.MatchString(info) || (p.Protocol == "ICMP" || p.Protocol == "ICMPv6") && reICMPWarn.MatchString(info):
		return "warn"
	case p.Transport == "TCP" && p.TCPFlags&4 != 0 || notes != "" || p.Protocol == "DNS" && reNXDomain.MatchString(info) || p.Transport == "TCP" && reRetrans.MatchString(info):
		return "note"
	}
	return ""
}

const packetWindowSize = 500

// keyApps is VK_APPS, the context-menu key.
const keyApps = ui.Key(0x5D)

type packetsView struct {
	ui.Box
	p             *capturePage
	total         int
	retained      int
	rows          map[int]capture.Packet
	windowStart   int
	loading       bool
	wantOffset    int
	sort          string
	direction     string
	selectedIndex int
	detail        *packetDetail
	detailBytes   []byte
	rangeSel      [2]int
	pendingNumber uint64
	detailSeq     int

	severity, typeSel *ui.Select
	statLabel         *ui.Label
	clearStat         *ui.Button
	scope             *ui.Label
	showAll           *ui.Button
	table             *packetTable
	inspector         *ui.Box
	inspectScroll     *ui.Scroll
	footer            *ui.Label
	empty             *ui.Box
	layerOpen         map[string]bool
	explainOpen       bool
	hexOpen, asciiOpn bool

	overview                             *packetOverview
	overviewKey                          string
	overviewBusy                         bool
	insights                             *ui.Box
	dmap                                 *detailMap
	omap                                 *overviewMap
	float                                ui.Widget
	guideOpen, appearanceOpen            bool
	guideBtn, appearanceBtn, insightsBtn *ui.Button
	dock                                 *ui.Select
	area                                 *detailsArea
	graph                                *graphDock
}

func newPacketsView(p *capturePage) *packetsView {
	v := &packetsView{p: p, rows: map[int]capture.Packet{}, selectedIndex: -1, layerOpen: map[string]bool{}, hexOpen: true}
	v.Axis, v.Align, v.Grow = ui.AxisColumn, ui.AlignStretch, 1
	v.severity = smallSelect([]ui.Option{{Value: "any", Text: "All severities"}, {Value: "error", Text: "Decoder error"}, {Value: "warn", Text: "Warning"}, {Value: "note", Text: "Informational note"}, {Value: "normal", Text: "No recorded clue"}}, "any", func(s string) {
		p.severityFilter = s
		v.filtersChanged()
	})
	v.typeSel = smallSelect([]ui.Option{{Value: "any", Text: "All packet types"}}, "any", func(s string) {
		p.typeFilter = s
		v.filtersChanged()
	})
	reset := smallBtn("Reset detail filters", "", ui.BtnGhost, func() {
		p.severityFilter, p.typeFilter = "any", "any"
		v.filtersChanged()
	})
	v.statLabel = para("", 10, ui.ToneMuted)
	v.statLabel.Grow = 1
	v.clearStat = smallBtn("Clear statistic", "", ui.BtnGhost, func() { p.statFilter = ""; v.filtersChanged() })
	filters := styled(ui.AxisRow, 8, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(5, 9), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, ui.HBox(5, ui.Text("Severity", 10, ui.WeightMedium, ui.ToneMuted), v.severity), ui.HBox(5, ui.Text("Packet type", 10, ui.WeightMedium, ui.ToneMuted), v.typeSel), reset, v.statLabel, v.clearStat)
	filters.Wrap = true

	v.scope = para("", 10, ui.ToneMuted)
	v.scope.Grow = 1
	v.showAll = smallBtn("Show all", "", ui.BtnGhost, func() {
		p.query, p.statFilter = "", ""
		p.applyFocusFilter("")
	})
	scope := styled(ui.AxisRow, 8, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(4, 9), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, v.scope, v.showAll)
	v.insightsBtn = smallBtn("Hide insights", "", ui.BtnGhost, func() {
		p.prefs.insights = !p.prefs.insights
		p.prefs.saveDetails()
		v.applyPrefs()
		v.requestOverview()
		p.layout()
	})
	v.guideBtn = v.toggleButton("What to look for", &v.guideOpen)
	v.appearanceBtn = v.toggleButton("Colors & maps", &v.appearanceOpen)
	for _, b := range []*ui.Button{v.insightsBtn, v.guideBtn, v.appearanceBtn} {
		b.Label = b.Text
	}
	scope.Children = append(scope.Children, v.insightsBtn, v.guideBtn, v.appearanceBtn)
	scope.Wrap = true

	v.table = &packetTable{v: v}
	v.table.Focusable, v.table.Grow = true, 1
	v.table.Label = "Captured packets, continuous scroll"
	v.empty = &ui.Box{Axis: ui.AxisColumn, Gap: 6, Style: ui.Style{Padding: ui.Sym(22, 16)}}
	v.empty.Hidden = true
	tableCol := ui.VBox(0, v.table, v.empty)
	tableCol.Grow, tableCol.Align = 1, ui.AlignStretch
	v.omap = &overviewMap{v: v}
	v.omap.Label = "Full-capture traffic map"
	v.omap.Tooltip = "Whole-capture map, top to bottom. The outlined window is the packets on screen. Drag the window to scroll; click to jump."
	v.omap.Cursor = ui.CursorHand
	v.dmap = &detailMap{v: v}
	v.dmap.Focusable = true
	v.dmap.Label = "Packet-level traffic map, one line per packet"
	v.dmap.Tooltip = "Close-up map: one line per packet around the ones shown. The outlined window is exactly the packets on screen, in the same colors as their rows. Scroll the wheel here to look around without moving the list; drag the window to move the list (hold it at the top or bottom edge to keep going); click a line to select that packet."
	v.insights = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	v.insights.FixedW = 215
	v.insights.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, false, true)}
	}
	v.renderInsights()
	listCol := &ui.Box{Axis: ui.AxisRow, Align: ui.AlignStretch}
	listCol.Children = []ui.Widget{tableCol, v.omap, v.dmap, v.insights}

	v.inspector = &ui.Box{Axis: ui.AxisColumn, Gap: 4, Align: ui.AlignStretch}
	v.inspector.Style.Padding = ui.Uniform(7)
	v.inspectScroll = ui.NewScroll(v.inspector)
	insWrap := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	insWrap.Children = []ui.Widget{v.inspectScroll}
	v.dock = v.dockSelect()
	body := v.buildDetailsArea(listCol, insWrap)
	body.Grow = 1
	v.area = body

	v.footer = para("", 10, ui.ToneMuted)
	v.footer.Grow = 1
	top := smallBtn("Top", "", ui.BtnGhost, func() { v.table.offset = 0; v.ensureRows() })
	footer := styled(ui.AxisRow, 5, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(5, 7), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}, v.footer, top)
	v.graph = newGraphDock(v)
	v.Children = []ui.Widget{v.graph, filters, scope, body, footer}
	v.renderDetail()
	v.applyPrefs()
	return v
}

// Layout places the floating What to look for or Colors & maps panel under
// the list scope bar, at the right, over the list (anchorPacketPopovers).
func (v *packetsView) Layout(x *ui.Ctx, r ui.Rect) {
	if len(v.Children) > 5 {
		v.Children = v.Children[:5]
	}
	v.Box.Layout(x, r)
	if v.float != nil {
		scope := v.Children[2].Base().Bounds
		top := scope.Bottom() + 3
		w := math.Min(460, r.W-12)
		if v.appearanceOpen {
			w = math.Min(440, r.W-12)
		}
		maxH := math.Min((r.Bottom()-top)*0.95, 650)
		h := math.Min(maxH, ui.MeasureOf(x, v.float, ui.Size{W: w, H: math.Inf(1)}).H)
		v.float.Layout(x, ui.Rect{X: r.Right() - 5 - w, Y: top, W: w, H: h})
		v.Children = append(v.Children, v.float)
	}
}

func (v *packetsView) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	if len(v.Children) > 5 {
		v.Children = v.Children[:5]
	}
	return v.Box.Measure(x, avail)
}

func (v *packetsView) reset() {
	v.rows = map[int]capture.Packet{}
	v.total, v.windowStart = 0, 0
	v.selectedIndex = -1
	v.detail, v.detailBytes = nil, nil
	v.table.offset, v.table.hx = 0, 0
	v.renderDetail()
}

func (v *packetsView) filtersChanged() {
	v.p.packets.reset()
	v.p.seq++
	v.p.refresh(true)
}

// refresh reloads the window in view (refreshPacketWindow).
func (v *packetsView) refresh(force bool, done func()) {
	v.load(v.windowOffset(), force, done)
}

func (v *packetsView) windowOffset() int {
	first := int(v.table.offset / packetRowH)
	return max(0, first-packetWindowSize/4)
}

func (v *packetsView) ensureRows() {
	first := int(v.table.offset / packetRowH)
	last := first + int(v.table.Bounds.H/packetRowH) + 1
	missing := false
	for i := first; i <= last && i < v.total; i++ {
		if _, ok := v.rows[i]; !ok {
			missing = true
			break
		}
	}
	if missing && !v.loading {
		v.load(max(0, first-packetWindowSize/4), false, func() {})
	}
}

func (v *packetsView) load(offset int, force bool, done func()) {
	p := v.p
	if p.selected == "" {
		done()
		return
	}
	v.loading = true
	q := p.parameters(true)
	q.Set("offset", strconv.Itoa(offset))
	q.Set("limit", strconv.Itoa(packetWindowSize))
	q.Set("overview", "0")
	if v.sort != "" {
		q.Set("sort", v.sort)
		q.Set("direction", v.direction)
	}
	if v.pendingNumber != 0 {
		q.Set("locate_number", strconv.FormatUint(v.pendingNumber, 10))
	}
	id, seq := p.selected, p.seq
	Go(p.shell, func() (*packetWindow, error) {
		var w packetWindow
		err := p.get("/"+id+"/packets?"+q.Encode(), &w)
		return &w, err
	}, func(w *packetWindow, err error) {
		v.loading = false
		defer done()
		if seq != p.seq || id != p.selected {
			return
		}
		if err != nil {
			p.setError(err.Error())
			return
		}
		if force || w.Total != v.total {
			v.rows = map[int]capture.Packet{}
		}
		v.total, v.retained, v.windowStart = w.Total, w.Capture.Count, w.Offset
		for i, pk := range w.Packets {
			v.rows[w.Offset+i] = pk
		}
		// Keep at most three windows in memory.
		if len(v.rows) > packetWindowSize*3 {
			for k := range v.rows {
				if k < w.Offset-packetWindowSize || k >= w.Offset+packetWindowSize*2 {
					delete(v.rows, k)
				}
			}
		}
		for _, pk := range w.Packets {
			if !p.typeChoices[pk.Protocol] && pk.Protocol != "" {
				p.typeChoices[pk.Protocol] = true
			}
		}
		if v.pendingNumber != 0 && w.LocateIndex >= 0 {
			idx := w.LocateIndex
			v.pendingNumber = 0
			if pk, ok := v.rows[idx]; ok {
				v.table.reveal(idx)
				v.selectPacket(idx, pk)
			}
		}
		v.update()
		v.requestOverview()
		v.graph.refresh(force)
		p.layout()
	})
}

// update refreshes the bars around the list.
func (v *packetsView) update() {
	p := v.p
	v.severity.Value = p.severityFilter
	types := []ui.Option{{Value: "any", Text: "All packet types"}}
	var names []string
	for k := range p.typeChoices {
		names = append(names, k)
	}
	if p.typeFilter != "any" && !p.typeChoices[p.typeFilter] {
		names = append(names, p.typeFilter)
	}
	sortStrings(names)
	for _, n := range names {
		types = append(types, ui.Option{Value: n, Text: n})
	}
	v.typeSel.Options, v.typeSel.Value = types, p.typeFilter
	if p.statFilter != "" {
		v.statLabel.Text = "Statistic: " + packetStatisticLabels[p.statFilter] + ". " + packetStatisticExplanations[p.statFilter]
	}
	v.statLabel.Hidden, v.clearStat.Hidden = p.statFilter == "", p.statFilter == ""
	filtered := p.hasFilters()
	var focus []string
	for _, s := range []string{p.expression, prefixed("Search: ", p.query), cond(p.severityFilter != "any", "Severity: "+p.severityFilter), cond(p.typeFilter != "any", "Type: "+p.typeFilter), prefixed("Statistic: ", packetStatisticLabels[p.statFilter])} {
		if s != "" {
			focus = append(focus, s)
		}
	}
	text := groupInt(int64(v.total)) + " displayed of " + groupInt(int64(v.retained)) + " retained packets · Continuous scroll"
	if filtered {
		text += "   Filtered view: " + strings.Join(focus, " | ")
	}
	v.scope.Text = text
	v.showAll.Hidden = !filtered
	rendered := min(len(v.rows), v.total)
	v.footer.Text = groupInt(int64(rendered)) + " rendered of " + groupInt(int64(v.total)) + " matching · scroll to load more"
	// Empty states (emptyPacketsHTML).
	v.empty.Hidden = v.total > 0 || v.loading
	if !v.empty.Hidden {
		var title, body string
		var extra []ui.Widget
		if v.retained == 0 {
			title = "No decoded packets are retained yet."
			body = "For live recording, reproduce the issue on the selected adapter. Compatibility file recording loads packets after Stop capture. A completed empty recording may have missed the traffic or excluded it with recording filters."
		} else {
			title, body = "No packets are available in the selected window.", "Scroll to another part of the capture."
			if filtered {
				title = "No packets match these display filters."
				body = "Use Show all packets above to remove Search and display restrictions. All " + groupInt(int64(v.retained)) + " retained packets remain in the recording."
			}
			if p.goal == "dhcp" || p.expression == dhcpFilter {
				extra = append(extra, para("For DHCP, capture before an address request or renewal with full packet length. An existing lease, a static address or IPv6 SLAAC may produce no DHCP traffic. No matching packet does not prove address assignment failed.", 11, ui.ToneMuted))
			}
		}
		v.empty.Children = append([]ui.Widget{ui.Text(title, 11, ui.WeightBold, ui.ToneText), para(body, 11, ui.ToneMuted)}, extra...)
	}
	v.table.Hidden = !v.empty.Hidden && v.total == 0
}

func prefixed(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

func cond(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func (v *packetsView) setSort(field string) {
	if field == "info" || field == "severity" {
		return
	}
	if v.sort == field && v.direction == "asc" {
		v.direction = "desc"
	} else {
		v.direction = "asc"
	}
	v.sort = field
	v.reset()
	v.p.seq++
	v.p.refresh(true)
}

// ---- Selection and the inspector ----

func (v *packetsView) selectPacket(index int, pk capture.Packet) {
	v.selectedIndex = index
	v.rangeSel = [2]int{}
	id := v.p.selected
	v.detailSeq++
	seq := v.detailSeq
	Go(v.p.shell, func() (*packetDetail, error) {
		var d packetDetail
		err := v.p.get(fmt.Sprintf("/%s/packet/%d", id, pk.Number), &d)
		return &d, err
	}, func(d *packetDetail, err error) {
		if seq != v.detailSeq || id != v.p.selected {
			return
		}
		if err != nil {
			v.p.setError(err.Error())
			return
		}
		v.detail = d
		v.detailBytes = d.Data
		v.renderDetail()
		v.p.layout()
	})
}

func (v *packetsView) selectedNumber() uint64 {
	if v.detail == nil {
		return 0
	}
	return v.detail.Packet.Number
}

func (v *packetsView) renderDetail() {
	in := v.inspector
	d := v.detail
	if d == nil {
		in.Children = []ui.Widget{ui.HBox(4, v.hideButton(), ui.Text("Packet details", 11, ui.WeightBold, ui.ToneText), ui.Spacer(), v.dock),
			para("Select a packet to inspect its protocol fields, hexadecimal bytes and ASCII payload.", 11, ui.ToneMuted)}
		return
	}
	pk := d.Packet
	head := ui.HBox(4, v.hideButton(), ui.Text("Packet "+strconv.FormatUint(pk.Number, 10), 11, ui.WeightBold, ui.ToneText), ui.Spacer(), v.dock,
		smallBtn("Copy details", "copy", ui.BtnGhost, v.copyDetails),
		smallBtn("Save bytes", "", ui.BtnGhost, v.saveBytes))
	var actions *ui.Button
	actions = smallBtn("Packet actions", "", ui.BtnGhost, func() { v.packetMenu(pk, actions.Bounds, nil) })
	head.Children = append(head.Children, actions)
	if pk.Stream != "" {
		stream := pk.Stream
		head.Children = append(head.Children, smallBtn("Follow conversation", "", ui.BtnGhost, func() { v.p.followStream(stream) }))
	}
	head.Wrap = true
	response := "Not measured"
	meta := &ui.Box{Axis: ui.AxisRow, Gap: 5, Wrap: true}
	for _, s := range []string{"Frame " + strconv.FormatUint(pk.Number, 10), fmt.Sprintf("%d bytes on wire", pk.Length), fmt.Sprintf("%d captured", pk.Captured), pk.Protocol, "Response time: " + response, "Recorded: " + packetLocalTime(&pk.Time)} {
		meta.Children = append(meta.Children, chip(s))
	}
	explain := newDisclosure("Explain this packet", v.explainOpen, plainPacket(pk))
	explain.SummarySize, explain.SummaryPad = 10, ui.Sym(6, 3)
	explain.OnToggle = func(b bool) { v.explainOpen = b }
	in.Children = []ui.Widget{head, meta, explain}
	if len(pk.Expert) > 0 {
		note := para(strings.Join(pk.Expert, "; "), 10, ui.ToneWarn)
		in.Children = append(in.Children, styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
			return ui.Style{Border: t.Line, BorderW: 1, Radius: 5, Padding: ui.Uniform(5)}
		}, note))
	}
	for i, layer := range d.Layers {
		layer := layer
		key := layer.Name
		open, seen := v.layerOpen[key]
		if !seen {
			open = i < 3
		}
		fields := ui.VBox(0)
		for _, f := range layer.Fields {
			fields.Children = append(fields.Children, v.fieldRow(pk, f))
		}
		if len(layer.Fields) == 0 {
			fields.Children = append(fields.Children, para("No additional fields were decoded for this layer. Its captured bytes are available below.", 10, ui.ToneMuted))
		}
		name := layer.Name
		if name == "" {
			name = "Protocol layer"
		}
		dl := newDisclosure(fmt.Sprintf("%s (%d bytes)", name, layer.Length), open, fields)
		dl.SummarySize, dl.SummaryPad, dl.SummaryBorder = 10, ui.Sym(6, 3), true
		dl.OnToggle = func(b bool) {
			v.layerOpen[key] = b
			v.rangeSel = [2]int{layer.Offset, layer.Length}
		}
		in.Children = append(in.Children, dl)
	}
	hex := newDisclosure("Hexadecimal and ASCII", v.hexOpen, &hexView{v: v})
	hex.SummarySize, hex.SummaryPad = 10, ui.Sym(6, 3)
	hex.OnToggle = func(b bool) { v.hexOpen = b }
	ascii := d.ASCII
	if ascii == "" {
		var sb strings.Builder
		for _, b := range v.detailBytes {
			if b >= 32 && b < 127 || b == '\r' || b == '\n' || b == '\t' {
				sb.WriteByte(b)
			} else {
				sb.WriteByte('.')
			}
		}
		ascii = sb.String()
	}
	if len(ascii) > 65536 {
		ascii = ascii[:65536]
	}
	al := para(ascii, 10, ui.ToneText)
	al.Mono = true
	as := newDisclosure("ASCII payload", v.asciiOpn, al)
	as.SummarySize, as.SummaryPad = 10, ui.Sym(6, 3)
	as.OnToggle = func(b bool) { v.asciiOpn = b }
	in.Children = append(in.Children, hex, as)
}

func chip(s string) ui.Widget {
	l := ui.Text(s, 10, ui.WeightNormal, ui.ToneText)
	b := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Line, BorderW: 1, Radius: 5, Padding: ui.Sym(2, 6)}
	}, l)
	return b
}

// fieldRow is button.packet-field: name left, value right in mono; a click
// selects its bytes, a right click opens Copy value.
func (v *packetsView) fieldRow(pk capture.Packet, f capture.Field) ui.Widget {
	name := para(f.Name, 10, ui.ToneText)
	if f.Name == "" {
		name.Text = "Field"
	}
	name.Grow = 1
	val := para(f.Value, 10, ui.ToneText)
	val.Mono = true
	row := &fieldButton{}
	row.Axis, row.Gap, row.Align = ui.AxisRow, 7, ui.AlignStart
	row.Style.Padding = ui.Sym(4, 7)
	row.Children = []ui.Widget{name, val}
	row.Focusable, row.Cursor = true, ui.CursorHand
	row.Tooltip = "Select matching bytes. Right-click or press Shift+F10 to copy this value."
	row.onClick = func() { v.rangeSel = [2]int{f.Offset, f.Length} }
	row.onMenu = func(r ui.Rect) { v.packetMenu(pk, r, &f) }
	return row
}

type fieldButton struct {
	ui.Box
	onClick func()
	onMenu  func(ui.Rect)
}

func (b *fieldButton) Paint(x *ui.Ctx, c ui.Canvas) {
	if x.Hovered(b) {
		c.FillRect(b.Bounds, x.Theme.AccentBg)
	}
	b.Box.Paint(x, c)
	if x.FocusVisible(b) {
		c.StrokeRoundRect(b.Bounds, 3, 2, x.Theme.Accent)
	}
}

func (b *fieldButton) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		return true
	case ui.MouseDown:
		x.Focus(b)
		if e.Button == ui.ButtonRight {
			b.onMenu(ui.Rect{X: e.Pos.X, Y: e.Pos.Y})
		} else {
			b.onClick()
		}
		return true
	case ui.KeyDown:
		switch {
		case e.Key == ui.KeyF10 && e.Shift(), e.Key == keyApps:
			b.onMenu(b.Bounds)
			return true
		case e.Key == ui.KeyEnter || e.Key == ui.KeySpace:
			b.onClick()
			return true
		}
	}
	return false
}

func (v *packetsView) copyDetails() {
	d := v.detail
	if d == nil || v.p.x == nil || v.p.x.Host == nil {
		return
	}
	var lines []string
	pk := d.Packet
	lines = append(lines, fmt.Sprintf("Packet %d", pk.Number), fmt.Sprintf("%d bytes on wire, %d captured", pk.Length, pk.Captured), "Recorded: "+packetLocalTime(&pk.Time))
	for _, l := range d.Layers {
		lines = append(lines, l.Name)
		for _, f := range l.Fields {
			lines = append(lines, "  "+f.Name+": "+f.Value)
		}
	}
	v.p.x.Host.SetClipboardText(strings.Join(lines, "\n"))
}

func (v *packetsView) saveBytes() {
	d := v.detail
	if d == nil {
		return
	}
	data := append([]byte(nil), v.detailBytes...)
	name := fmt.Sprintf("Network_Toolkit_Packet_%s_%d.bin", v.p.selected, d.Packet.Number)
	saveFileDialog(v.p.shell, "Save packet bytes", name, "bin", func(path string) {
		Go(v.p.shell, func() (struct{}, error) { return struct{}{}, writeFileAtomic(path, data) }, func(_ struct{}, err error) {
			if err != nil {
				v.p.setError(err.Error())
				v.p.layout()
			}
		})
	})
}

// hexView is #packetBytes: 8 bytes per row, at most 16384.
type hexView struct {
	ui.Node
	v *packetsView
}

const hexRowH = 18

func (h *hexView) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	n := min(len(h.v.detailBytes), 16384)
	rows := (n + 7) / 8
	extra := 0.0
	if len(h.v.detailBytes) > 16384 || n == 0 {
		extra = 20
	}
	return ui.Size{W: 420, H: float64(rows)*hexRowH + extra}
}
func (h *hexView) Layout(_ *ui.Ctx, r ui.Rect) { h.Bounds = r }
func (h *hexView) Paint(x *ui.Ctx, c ui.Canvas) {
	data := h.v.detailBytes
	f := x.Theme.MonoFont(10, ui.WeightNormal)
	n := min(len(data), 16384)
	r := h.Bounds
	charW := c.MeasureText(f, "0").W
	sel := h.v.rangeSel
	for off := 0; off < n; off += 8 {
		y := r.Y + float64(off/8)*hexRowH
		if y > r.Bottom() {
			break
		}
		c.Text(f, x.Theme.Muted, r.X, y+1, fmt.Sprintf("%06x", off))
		hx := r.X + charW*6 + 10
		ax := hx + 290 + 10
		for i := off; i < min(off+8, n); i++ {
			b := data[i]
			selected := sel[1] > 0 && i >= sel[0] && i < sel[0]+sel[1]
			col := x.Theme.Text
			cell := ui.Rect{X: hx + float64(i-off)*charW*3, Y: y, W: charW * 2, H: hexRowH}
			acell := ui.Rect{X: ax + float64(i-off)*charW, Y: y, W: charW, H: hexRowH}
			if selected {
				c.FillRect(cell, x.Theme.Accent)
				c.FillRect(acell, x.Theme.Accent)
				col = x.Theme.Panel
			}
			c.Text(f, col, cell.X, y+1, fmt.Sprintf("%02x", b))
			ch := "."
			if b >= 32 && b < 127 {
				ch = string(rune(b))
			}
			c.Text(f, col, acell.X, y+1, ch)
		}
	}
	note := ""
	switch {
	case len(data) == 0:
		note = "This packet has no captured bytes."
	case len(data) > 16384:
		note = "The first 16384 bytes are shown. Save bytes exports every captured byte."
	}
	if note != "" {
		c.Text(x.Theme.SansFont(10, ui.WeightNormal), x.Theme.Muted, r.X, r.Y+float64((n+7)/8)*hexRowH+2, note)
	}
}
func (h *hexView) Event(*ui.Ctx, *ui.Event) bool { return false }

// plainPacket is plainPacketHTML.
func plainPacket(p capture.Packet) ui.Widget {
	descriptions := map[string]string{
		"DNS": "Traffic with a DNS server, such as looking up the address for a website or device name.", "TCP": "Connection-based traffic. Open the conversation to see how the connection starts, exchanges data and ends.",
		"UDP": "Messages sent without a TCP-style connection setup. Some applications reply; others do not.", "ARP": "A local IPv4 device is looking up the hardware address of another device or its gateway.",
		"DHCP": "Decoded DHCPv4 traffic for automatic IPv4 address settings. DHCPv6 port traffic is shown separately as UDP.", "ICMP": "Network control traffic, including ping checks and messages about delivery problems.",
		"ICMPv6": "IPv6 network control traffic, including ping checks and messages about delivery problems.", "HTTP": "An unencrypted web request or response. The start line may show what the server returned.",
		"TLS": "Encrypted application traffic. Some handshake information may be visible; encrypted contents are not readable here.", "SSH": "Secure remote-terminal traffic. An identification banner may be visible; later commands and data are encrypted.",
		"LLDP": "A nearby network device is advertising information about itself.", "CDP": "A nearby network device is advertising information about itself.",
	}
	desc := descriptions[p.Protocol]
	if desc == "" {
		desc = "This packet is not fully decoded. Its captured bytes remain available for inspection or export."
	}
	b := ui.VBox(5, ui.Text("In plain language", 11, ui.WeightBold, ui.ToneText), para(desc, 10, ui.ToneText))
	if p.Source != "" && p.Destination != "" {
		path := "From " + p.Source
		if p.SourcePort != 0 {
			path += fmt.Sprintf(" port %d", p.SourcePort)
		}
		path += " to " + p.Destination
		if p.DestinationPort != 0 {
			path += fmt.Sprintf(" port %d", p.DestinationPort)
		}
		b.Children = append(b.Children, para(path, 10, ui.ToneText))
	}
	b.Children = append(b.Children, dhcpHint(p)...)
	flags := p.TCPFlags
	hint := ""
	switch {
	case flags&4 != 0:
		hint = "This side sent a reset to end or reject the connection. A reset alone does not identify the cause."
	case flags&2 != 0 && flags&16 != 0:
		hint = "This side answered a connection request. The rest of the exchange is needed to confirm setup."
	case flags&2 != 0:
		hint = "This side is asking to start a TCP connection."
	case flags&1 != 0:
		hint = "This side is closing its sending direction normally."
	case flags&16 != 0:
		hint = "This acknowledges TCP traffic; it does not prove the application processed it."
	}
	if hint != "" {
		b.Children = append(b.Children, para(hint, 10, ui.ToneText))
	}
	b.Style.Padding = ui.Insets{Left: 3, Bottom: 6}
	return b
}

func dhcpHint(p capture.Packet) []ui.Widget {
	port := func(n uint16) bool { return p.SourcePort == n || p.DestinationPort == n }
	if p.Protocol == "UDP" && (port(546) || port(547)) {
		return []ui.Widget{para("This packet uses a DHCPv6 port (546 or 547). DHCPv6 messages are not decoded here; inspect or export the captured bytes. A port match alone does not confirm DHCP.", 10, ui.ToneMuted)}
	}
	if p.Protocol == "UDP" && (port(67) || port(68)) {
		return []ui.Widget{para("This packet uses a DHCPv4 port (67 or 68), but a DHCPv4 message was not decoded. Short or incomplete packets, BOOTP, or other traffic on these ports can appear as UDP. Use full packets for a new recording.", 10, ui.ToneMuted)}
	}
	if p.Protocol != "DHCP" {
		return nil
	}
	meanings := map[string]string{"discover": "Discover: a client is looking for a DHCPv4 server.", "offer": "Offer: a server proposes an address. This does not mean the client has accepted or applied it.", "request": "Request: a client is requesting or renewing address settings.", "ack": "ACK: a server acknowledges a request or supplies requested settings. This does not prove the client applied them.", "nak": "NAK: a server rejects the requested configuration. This alone does not show that the server is unavailable.", "decline": "Decline: a client reports that the proposed address appears to be in use. Check the surrounding traffic before concluding there is an address conflict.", "release": "Release: a client is giving up its lease.", "inform": "Inform: a client that already has an address is asking for other configuration."}
	var out []ui.Widget
	if m := reDHCPType.FindStringSubmatch(p.Info); m != nil {
		out = append(out, para(meanings[strings.ToLower(m[1])], 10, ui.ToneText))
	}
	return append(out, para("A new IPv4 lease commonly uses Discover, Offer, Request and ACK. Renewals may use only Request and ACK. Missing messages may be outside this capture; they are not proof of failure. Compare transaction IDs in the DHCP summaries.", 10, ui.ToneText))
}

// ---- Packet actions menu (openPacketMenu / packetMenuAction) ----

func addressFilter(p capture.Packet, side string) string {
	value, suffix := p.Source, "src"
	if side == "destination" {
		value, suffix = p.Destination, "dst"
	}
	if value == "" {
		return ""
	}
	if reMAC.MatchString(value) {
		return "eth." + suffix + " == " + quotedFilter(value)
	}
	ipv4 := false
	if reIPv4.MatchString(value) {
		ipv4 = true
		for _, part := range strings.Split(value, ".") {
			if n, _ := strconv.Atoi(part); n > 255 {
				ipv4 = false
			}
		}
	}
	ipv6 := strings.Contains(value, ":") && reIPv6Value.MatchString(value)
	switch {
	case ipv4 && p.IPVersion == 4:
		return "ip." + suffix + " == " + quotedFilter(value)
	case ipv6 && p.IPVersion == 6:
		return "ipv6." + suffix + " == " + quotedFilter(value)
	}
	return ""
}

func endpointText(p capture.Packet, side string) string {
	value, port := p.Source, p.SourcePort
	if side == "destination" {
		value, port = p.Destination, p.DestinationPort
	}
	if value == "" {
		return ""
	}
	address := value
	if strings.Contains(value, ":") && !reMAC.MatchString(value) {
		address = "[" + value + "]"
	}
	if port != 0 {
		return address + ":" + strconv.Itoa(int(port))
	}
	return value
}

func (v *packetsView) packetMenu(pk capture.Packet, anchor ui.Rect, field *capture.Field) {
	x := v.p.x
	if x == nil {
		return
	}
	copyText := func(s string) {
		if x.Host != nil && s != "" {
			x.Host.SetClipboardText(s)
		}
	}
	apply := func(filter string) {
		v.p.query = ""
		v.p.search.SetValue("")
		v.p.applyFilter(filter, "")
		x.Focus(v.table)
	}
	var items []ui.MenuItem
	if field != nil {
		value := field.Value
		items = []ui.MenuItem{{Text: field.Name, Disabled: true}, {Text: "Copy value", Action: func() { copyText(value) }}}
	} else {
		src, dst := addressFilter(pk, "source"), addressFilter(pk, "destination")
		items = []ui.MenuItem{
			{Text: "Packet " + strconv.FormatUint(pk.Number, 10), Disabled: true},
			{Text: "Show traffic from this source", Disabled: src == "", Action: func() { apply(src) }},
			{Text: "Show traffic to this destination", Disabled: dst == "", Action: func() { apply(dst) }},
			{Text: "Show this conversation", Disabled: pk.Stream == "", Action: func() { apply("stream == " + quotedFilter(pk.Stream)) }},
			{Text: "Show this protocol", Disabled: pk.Protocol == "", Action: func() { apply("protocol == " + quotedFilter(pk.Protocol)) }},
			{Text: "Hide traffic from this source", Disabled: src == "", Action: func() { apply("!(" + src + ")") }},
			{Text: "Show all packets", Action: func() { apply("") }},
			{Text: "Copy source endpoint", Disabled: endpointText(pk, "source") == "", Action: func() { copyText(endpointText(pk, "source")) }},
			{Text: "Copy destination endpoint", Disabled: endpointText(pk, "destination") == "", Action: func() { copyText(endpointText(pk, "destination")) }},
		}
	}
	if anchor.H == 0 {
		anchor.H = 1
	}
	ui.OpenMenu(x, anchor, items, 250)
}

// ---- The packet list ----

const packetRowH = 21.0
const packetHeadH = 25.0

type packetColumn struct {
	key, title string
	width      float64
}

func (t *packetTable) columns() []packetColumn {
	return []packetColumn{{"number", "No.", 56}, {"time", "Recorded (" + zoneLabel() + ")", 300}, {"source", "Source", 150}, {"destination", "Destination", 150}, {"protocol", "Protocol", 83}, {"length", "Length", 65}, {"severity", "!", 26}, {"info", "Info", 0}}
}

type packetTable struct {
	ui.Node
	v      *packetsView
	offset float64
	hx     float64
	drag   bool
	grab   float64
}

const packetTableMinW = 1060

func (t *packetTable) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 120} }
func (t *packetTable) Layout(_ *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.offset = math.Max(0, math.Min(t.offset, t.maxOffset()))
	t.hx = math.Max(0, math.Min(t.hx, t.maxHX()))
}

func (t *packetTable) bodyH() float64 {
	h := t.Bounds.H - packetHeadH
	if t.maxHX() > 0 {
		h -= 8
	}
	return math.Max(0, h)
}
func (t *packetTable) contentW() float64 { return math.Max(packetTableMinW, t.Bounds.W-8) }
func (t *packetTable) maxHX() float64    { return math.Max(0, t.contentW()-(t.Bounds.W-8)) }
func (t *packetTable) maxOffset() float64 {
	return math.Max(0, float64(t.v.total)*packetRowH-t.bodyH())
}

func (t *packetTable) reveal(index int) {
	top := float64(index) * packetRowH
	if top < t.offset {
		t.offset = top
	} else if top+packetRowH > t.offset+t.bodyH() {
		t.offset = top + packetRowH - t.bodyH()
	}
}

func (t *packetTable) widths() []float64 {
	cols := t.columns()
	out := make([]float64, len(cols))
	fixed := 0.0
	for i, c := range cols {
		out[i] = c.width
		fixed += c.width
	}
	out[len(out)-1] = math.Max(80, t.contentW()-fixed)
	return out
}

func (t *packetTable) cells(p capture.Packet) []string {
	src, dst := p.Source, p.Destination
	if p.SourcePort != 0 {
		src += ":" + strconv.Itoa(int(p.SourcePort))
	}
	if p.DestinationPort != 0 {
		dst += ":" + strconv.Itoa(int(p.DestinationPort))
	}
	length := strconv.Itoa(int(p.Length))
	if uint32(p.Captured) < p.Length {
		length += "*"
	}
	return []string{strconv.FormatUint(p.Number, 10), "", src, dst, p.Protocol, length, "", p.Info}
}

func (t *packetTable) Paint(x *ui.Ctx, c ui.Canvas) {
	r := t.Bounds
	th := x.Theme
	cols := t.columns()
	ws := t.widths()
	font := th.MonoFont(11, ui.WeightNormal)
	c.PushClip(r)
	// Header.
	c.FillRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: packetHeadH}, th.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: r.Y + packetHeadH - 1, W: r.W, H: 1}, th.Border)
	hf := th.SansFont(11, ui.WeightSemibold)
	px := r.X - t.hx
	for i, col := range cols {
		title := col.title
		if t.v.sort == col.key {
			if t.v.direction == "asc" {
				title += " ▲"
			} else {
				title += " ▼"
			}
		}
		cell := ui.Rect{X: px, Y: r.Y, W: ws[i], H: packetHeadH}
		c.PushClip(cell)
		ui.TextCentered(c, hf, th.Text, px+5, cell, title)
		c.PopClip()
		px += ws[i]
	}
	body := ui.Rect{X: r.X, Y: r.Y + packetHeadH, W: r.W - 8, H: t.bodyH()}
	c.PushClip(body)
	first := int(t.offset / packetRowH)
	last := min(t.v.total, first+int(body.H/packetRowH)+2)
	selNum := t.v.selectedNumber()
	prefs := t.v.p.prefs
	style := prefs.maps.RowStyle
	for i := first; i < last; i++ {
		y := body.Y + float64(i)*packetRowH - t.offset
		row := ui.Rect{X: body.X, Y: y, W: body.W, H: packetRowH}
		pk, ok := t.v.rows[i]
		if !ok {
			continue
		}
		selected := pk.Number == selNum && selNum != 0
		hover := x.Hovered(t) && row.Contains(x.Pointer()) && x.Pointer().Y >= body.Y
		level := packetLevel(pk)
		rowColor := prefs.color(rowColorKey(level, pk.Protocol))
		fg := th.Text
		muted := th.Muted
		switch {
		case selected || hover:
			c.FillRect(row, th.AccentBg)
		case style == "subtle":
			c.FillRect(row, ui.Mix(rowColor, 0.11, th.Panel))
		case style == "strong":
			c.FillRect(row, ui.Mix(rowColor, 0.25, th.Panel))
			c.FillRect(ui.Rect{X: row.X, Y: row.Y, W: 3, H: row.H}, rowColor)
		case style == "full":
			c.FillRect(row, rowColor)
			fg = contrastText(rowColor)
			muted = fg
		}
		c.FillRect(ui.Rect{X: row.X, Y: row.Bottom() - 1, W: row.W, H: 1}, th.Line)
		if selected {
			c.StrokeRoundRect(row.Inset(ui.Uniform(0.5)), 0, 1, th.Accent)
		}
		texts := t.cells(pk)
		cx := body.X - t.hx
		for ci := range cols {
			cell := ui.Rect{X: cx, Y: y, W: ws[ci], H: packetRowH}
			c.PushClip(cell)
			tx := cx + 5
			switch cols[ci].key {
			case "time":
				clock := packetClock(pk.Time)
				c.Text(font, fg, tx, y+(packetRowH-c.MeasureText(font, clock).H)/2, clock)
				ew := c.MeasureText(font, clock).W
				ef := th.MonoFont(10, ui.WeightNormal)
				el := " +" + strconv.FormatFloat(pk.Relative, 'f', 6, 64) + " s"
				ui.TextCentered(c, ef, muted, tx+ew+8, cell, el)
			case "protocol":
				pfg := fg
				if style != "off" {
					sq := ui.Rect{X: tx, Y: y + (packetRowH-8)/2, W: 8, H: 8}
					c.FillRoundRect(sq, 2, rowColor)
					c.StrokeRoundRect(sq, 2, 1, th.Text.WithAlpha(0.18))
					tx += 14
				}
				if (pk.Protocol == "DNS" || pk.Protocol == "ARP") && style != "full" {
					pfg = th.Accent
				}
				ui.TextCentered(c, font, pfg, tx, cell, pk.Protocol)
			case "severity":
				if level != "" {
					dot := ui.Rect{X: cx + 6, Y: y + (packetRowH-14)/2, W: 14, H: 14}
					dc := prefs.color(level)
					c.FillRoundRect(dot, 7, dc)
					mark := "·"
					if level == "error" || level == "warn" {
						mark = "!"
					}
					mf := th.SansFont(10, ui.WeightBold)
					mw := c.MeasureText(mf, mark).W
					ui.TextCentered(c, mf, contrastText(dc), dot.X+(dot.W-mw)/2, dot, mark)
				}
			default:
				s := texts[ci]
				ui.TextCentered(c, font, fg, tx, cell, ellipsize(c, font, s, ws[ci]-10))
			}
			c.PopClip()
			cx += ws[ci]
		}
	}
	c.PopClip()
	// Scroll bars.
	if max := t.maxOffset(); max > 0 {
		track := body.H
		h := math.Max(24, track*track/(float64(t.v.total)*packetRowH))
		ty := body.Y + (track-h)*t.offset/max
		c.FillRoundRect(ui.Rect{X: r.Right() - 7, Y: ty, W: 6, H: h}, 3, th.Border)
	}
	if mh := t.maxHX(); mh > 0 {
		track := r.W - 8
		w := math.Max(24, track*track/t.contentW())
		tx := r.X + (track-w)*t.hx/mh
		c.FillRoundRect(ui.Rect{X: tx, Y: r.Bottom() - 7, W: w, H: 6}, 3, th.Border)
	}
	if x.FocusVisible(t) {
		c.StrokeRoundRect(r.Inset(ui.Uniform(1)), 0, 2, th.Accent)
	}
	c.PopClip()
	t.v.ensureRows()
}

// ellipsize cuts s to fit w with an ellipsis (text-overflow:ellipsis).
func ellipsize(c ui.Canvas, f ui.Font, s string, w float64) string {
	if c.MeasureText(f, s).W <= w {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.MeasureText(f, string(r[:mid])+"…").W <= w {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(r[:lo]) + "…"
}

func (t *packetTable) rowAt(pt ui.Point) int {
	if pt.Y < t.Bounds.Y+packetHeadH {
		return -1
	}
	i := int((pt.Y - t.Bounds.Y - packetHeadH + t.offset) / packetRowH)
	if i < 0 || i >= t.v.total {
		return -1
	}
	return i
}

func (t *packetTable) columnAt(px float64) string {
	cx := t.Bounds.X - t.hx
	cols := t.columns()
	for i, w := range t.widths() {
		if px >= cx && px < cx+w {
			return cols[i].key
		}
		cx += w
	}
	return ""
}

func (t *packetTable) pick(x *ui.Ctx, i int) {
	if pk, ok := t.v.rows[i]; ok {
		t.reveal(i)
		t.v.selectPacket(i, pk)
	}
}

func (t *packetTable) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseWheel:
		if e.Shift() {
			t.hx = math.Max(0, math.Min(t.hx-e.Wheel*60, t.maxHX()))
		} else {
			t.offset = math.Max(0, math.Min(t.offset-e.Wheel*packetRowH*3, t.maxOffset()))
		}
		x.Invalidate()
		return true
	case ui.MouseMove:
		if t.drag {
			track := t.bodyH()
			h := math.Max(24, track*track/(float64(t.v.total)*packetRowH))
			if track-h > 0 {
				t.offset = math.Max(0, math.Min((e.Pos.Y-t.grab-t.Bounds.Y-packetHeadH)/(track-h)*t.maxOffset(), t.maxOffset()))
			}
		}
		x.Invalidate()
		return true
	case ui.MouseUp:
		t.drag = false
		return true
	case ui.MouseDown:
		x.Focus(t)
		if e.Pos.X >= t.Bounds.Right()-8 && t.maxOffset() > 0 {
			track := t.bodyH()
			h := math.Max(24, track*track/(float64(t.v.total)*packetRowH))
			ty := t.Bounds.Y + packetHeadH + (track-h)*t.offset/t.maxOffset()
			if e.Pos.Y >= ty && e.Pos.Y <= ty+h {
				t.drag, t.grab = true, e.Pos.Y-ty
			} else if e.Pos.Y < ty {
				t.offset = math.Max(0, t.offset-t.bodyH()*0.9)
			} else {
				t.offset = math.Min(t.maxOffset(), t.offset+t.bodyH()*0.9)
			}
			x.Capture(t)
			return true
		}
		if e.Pos.Y < t.Bounds.Y+packetHeadH {
			t.v.setSort(t.columnAt(e.Pos.X))
			return true
		}
		i := t.rowAt(e.Pos)
		if i < 0 {
			return true
		}
		t.pick(x, i)
		if e.Button == ui.ButtonRight {
			if pk, ok := t.v.rows[i]; ok {
				t.v.packetMenu(pk, ui.Rect{X: e.Pos.X, Y: e.Pos.Y, H: 1}, nil)
			}
		}
		return true
	case ui.KeyDown:
		cur := t.v.selectedIndex
		page := int(t.bodyH()/packetRowH) - 1
		next := cur
		switch e.Key {
		case ui.KeyArrowDown:
			next = cur + 1
		case ui.KeyArrowUp:
			next = cur - 1
		case ui.KeyPageDown:
			next = cur + page
		case ui.KeyPageUp:
			next = cur - page
		case ui.KeyHome:
			next = 0
		case ui.KeyEnd:
			next = t.v.total - 1
		case ui.KeyF10, keyApps:
			if (e.Key == keyApps || e.Shift()) && cur >= 0 {
				if pk, ok := t.v.rows[cur]; ok {
					y := t.Bounds.Y + packetHeadH + float64(cur)*packetRowH - t.offset
					t.v.packetMenu(pk, ui.Rect{X: t.Bounds.X + 40, Y: y, W: 1, H: packetRowH}, nil)
				}
				return true
			}
			return false
		default:
			return false
		}
		if next < 0 {
			next = 0
		}
		if next >= t.v.total {
			next = t.v.total - 1
		}
		if next >= 0 {
			if _, ok := t.v.rows[next]; ok {
				t.pick(x, next)
			} else {
				t.reveal(next)
				t.v.selectedIndex = next
			}
		}
		x.Invalidate()
		return true
	}
	return false
}

func (v *packetsView) hideButton() *ui.IconButton {
	b := ui.NewIconButton("chevron", "Hide packet details", v.toggleDetails)
	return b
}
