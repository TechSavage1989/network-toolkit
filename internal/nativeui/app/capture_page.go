package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
)

// The native packet capture page: web/assets/packet-capture.js and
// packet-capture.css rebuilt with the native controls. The engine does the
// recording, decoding and analysis; this page sends the same requests.

func init() {
	Register("capture", Page{
		Eyebrow:     "Traffic analysis",
		Title:       "Packet capture",
		Description: "Record, inspect and filter network packets, or analyze PCAP and PCAPNG files.",
		Diagnostic:  true,
		Build:       func(s *Shell) ui.Widget { return newCapturePage(s) },
		// addToolLayoutReset: the page heading's Reset layout.
		Actions: func(s *Shell) ui.Widget {
			b := ui.NewButton("Reset layout", "refresh", ui.BtnGhost, func() {
				if p, ok := s.built["capture"].(*capturePage); ok {
					p.resetLayout()
				}
			})
			b.Small = true
			b.Tooltip = "Restore panel sizes, positions, and result column widths for this tool"
			return b
		},
	})
}

type captureTask struct{ id, label, hint, filter, tryNow string }

const dhcpFilter = "dhcp || udp.port == 67 || udp.port == 68 || udp.port == 546 || udp.port == 547"

var captureTasks = []captureTask{
	{"general", "General troubleshooting", "Start capture, reproduce the problem once, then stop and review the findings.", "", "Reproduce the problem once now."},
	{"website", "Website or application will not connect", "Start before opening the website or retrying the app. Reproduce the failure, then stop. DNS and connection setup can help narrow where it stops.", "dns || tcp || tls || http || udp.port == 443", "Open the website or retry the app now."},
	{"dns", "A website or device name does not resolve (DNS)", "Start capture, then repeat the name lookup. Cached answers or encrypted DNS may not appear as ordinary DNS packets.", "dns", "Open the website or device name that does not resolve now."},
	{"dhcp", "Device cannot get an IP address (DHCP)", "Start on the affected adapter before an address request or renewal. Record full packets with All protocols; short packets may not decode DHCPv4. Existing leases, static addresses or IPv6 automatic configuration (SLAAC) may produce no DHCP. DHCPv6 stays UDP here. This tool does not renew addresses.", dhcpFilter, "Reconnect the network (cable or Wi-Fi) now, so the computer asks for an address."},
	{"device", "Cannot reach a device", "Start capture, then ping the device or try the connection once. Local address lookup and replies show what was observed.", "arp || icmp || icmpv6 || tcp", "Try to reach the device now: open its page, ping it or connect to it."},
	{"slow", "Slow or intermittent connections", "Record while the slowdown happens. Repeated connection attempts and delivery messages can suggest what to check next; a short capture may miss an intermittent problem.", "tcp || dns || icmp || icmpv6", "Use the slow website or app for a minute."},
}

func taskByID(id string) captureTask {
	for _, t := range captureTasks {
		if t.id == id {
			return t
		}
	}
	return captureTasks[0]
}

type quickFilter struct{ expr, label, hint string }

var quickFilters = []quickFilter{
	{"dns", "Name lookups (DNS)", "Shows recognized DNS records. Cached answers and encrypted DNS may not appear as ordinary DNS packets."},
	{dhcpFilter, "Address assignment (DHCP)", "Shows decoded DHCPv4 plus UDP ports 67, 68, 546 and 547. DHCPv6 and short or undecoded packets appear as UDP; a port match alone does not confirm DHCP."},
	{"arp", "Local address lookup (ARP)", "Shows local IPv4 address lookups. IPv6 neighbor and router discovery uses ICMPv6 under Ping / network messages."},
	{"icmp || icmpv6", "Ping / network messages", "Includes ping, delivery messages and IPv6 neighbor discovery. Not every network control message indicates a fault."},
	{"tcp.flags.syn", "Connection attempts", "Shows TCP connection requests and replies to those requests. Inspect the exchange before deciding whether setup completed."},
	{"tcp.flags.rst", "Connection resets", "Shows TCP resets. A reset can reject or end a connection and does not identify the cause on its own."},
	{"tls", "Encrypted traffic (TLS)", "Shows TLS record headers recognized by the decoder. Encrypted contents are not decrypted; QUIC over UDP may remain labeled UDP."},
	{"udp.port == 5353", "Multicast DNS (mDNS)", "Local discovery queries and replies on UDP 5353."},
	{"tcp.port == 445", "File sharing (SMB)", "SMB traffic using TCP 445. Encryption and negotiation details depend on captured bytes."},
	{"udp.port == 123", "Clock sync (NTP)", "Time synchronization packets using UDP 123."},
	{"tcp.port == 22", "SSH", "Encrypted SSH sessions using TCP 22."},
	{"udp.port == 51820", "VPN / WireGuard port", "Traffic using the common WireGuard UDP port 51820. This does not confirm the application protocol."},
	{"expert", "Decoder notes", "Shows packets with decoder notes, such as incomplete data. A decoder note does not necessarily indicate a network fault."},
}

var keepProtocols = []string{"TCP", "UDP", "ICMP", "ICMPv6", "ARP", "DNS", "DHCP", "HTTP", "TLS", "SSH", "LLDP", "CDP"}

var adapterStateText = map[string]string{"Up": "Connected", "Down": "Not connected", "Lower layer down": "Not connected", "Dormant": "Not connected", "Testing": "Testing", "Disabled": "Disabled", "Not present": "Not present", "Unknown": "Status unknown"}

// captureAdapterLabel is the page's adapter picker text.
func captureAdapterLabel(i capture.Interface) string {
	suffix := ""
	switch i.Engine {
	case "file":
		suffix = " (file)"
	case "live":
		suffix = " (live)"
	}
	var addrs []string
	for _, a := range i.Addresses {
		if a = strings.TrimSpace(a); a != "" {
			addrs = append(addrs, a)
		}
	}
	if i.ID == "nics" || i.Hardware == "" && i.Status == "" && len(addrs) == 0 {
		name := i.Name
		if name == "" {
			name = "Network adapter"
		}
		return name + suffix
	}
	name, hw := strings.TrimSpace(i.Name), strings.TrimSpace(i.Hardware)
	base := name
	switch {
	case name != "" && hw != "" && !strings.EqualFold(name, hw):
		base = name + " - " + hw
	case name == "" && hw != "":
		base = hw
	case name == "":
		base = "Network adapter"
	}
	status := strings.TrimSpace(i.Status)
	v4, v6 := "", ""
	for _, a := range addrs {
		if v4 == "" && isIPv4(a) {
			v4 = a
		}
		if v6 == "" && strings.Contains(a, ":") {
			v6 = a
		}
	}
	detail := ""
	switch {
	case status != "" && status != "Up":
		detail = adapterStateText[status]
		if detail == "" {
			detail = status
		}
	case v4 != "":
		detail = v4 + " (IPv4)"
	case v6 != "":
		detail = v6 + " (IPv6)"
	case status == "Up":
		detail = "No IP address"
	}
	if detail != "" {
		return base + " | " + detail + suffix
	}
	return base + suffix
}

func isIPv4(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 {
			return false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

type checkState struct {
	capture, target, stamp string
	pending                bool
	result                 *capture.TargetCheck
	err                    string
}

// capturePage is #packetCaptureWorkspace.
type capturePage struct {
	ui.Box
	shell *Shell

	caps              *captureCaps
	interfaces        []capture.Interface
	interfacesLoading bool
	interfaceSel      string
	captures          []captureInfo
	selected          string
	newCapture        bool
	view              string
	goal              string
	targets           map[string]string
	expression, query string
	severityFilter    string
	typeFilter        string
	statFilter        string
	typeChoices       map[string]bool
	report            *capture.Troubleshooting
	reportStamp       string
	check             *checkState
	stats             *capture.Statistics
	statsStamp        string
	limitsOpen        bool
	glossaryOpen      bool
	technicalOpen     map[string]bool
	scrolls           map[string]*ui.Scroll
	checkField        *ui.TextField
	checkFor          string
	prefs             *capturePrefs
	startPending      bool
	paused            bool
	busy, queued      bool
	seq               int
	setupManual       bool
	setupFor          string
	unavailable       bool

	// Command bar.
	picker                                   *ui.Select
	startBtn, stopBtn, importBtn, deleteBtn  *ui.Button
	region                                   *ui.Scroll
	regionBox                                *ui.Box
	setup, advanced, display                 *disclosure
	task                                     *ui.Select
	taskHint                                 *ui.Label
	goalBtn                                  *ui.Button
	iface                                    *ui.Select
	refreshBtn                               *ui.Button
	adapterStatus                            *ui.Label
	targetField, duration                    *ui.TextField
	startBig                                 *ui.Button
	engineSel, keepProto, snapLen, ring, dir *ui.Select
	keepHost, keepPorts, maxMB, maxPackets   *ui.TextField
	keepMAC, keepVLAN                        *ui.TextField
	availability, errLbl                     *ui.Label
	errBox                                   *ui.Box
	status                                   *ui.Label
	statusBox                                *ui.Box
	coach                                    *captureCoach
	search, filter                           *ui.TextField
	filterHint                               *ui.Label
	tabs                                     *captureTabs
	pause                                    *ui.Checkbox
	saveBox                                  *ui.Box
	exportFmt                                *ui.Select
	exportShown, exportAll                   *ui.Button
	viewbar                                  *ui.Box
	analysis                                 *ui.Box
	packets                                  *packetsView
	x                                        *ui.Ctx
}

func newCapturePage(s *Shell) *capturePage {
	p := &capturePage{shell: s, view: "troubleshooting", goal: "general", targets: map[string]string{}, severityFilter: "any", typeFilter: "any", typeChoices: map[string]bool{}, technicalOpen: map[string]bool{}}
	p.Axis, p.Align = ui.AxisColumn, ui.AlignStretch
	p.Grow = 1
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	p.build()
	p.prefs = newCapturePrefs(p)
	p.packets = newPacketsView(p)
	p.updateStatus()
	p.renderAnalysis()
	go p.poll()
	go p.initialize()
	return p
}

// barStyle is .packet-commandbar / .packet-viewbar.
func barStyle(pad ui.Insets) func(t ui.Theme) ui.Style {
	return func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: pad, Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
}

func smallField(placeholder string) *ui.TextField {
	f := ui.NewTextField(placeholder, nil)
	f.FontSize, f.Height = 11, 29
	return f
}

func smallSelect(opts []ui.Option, value string, fn func(string)) *ui.Select {
	s := ui.NewSelect(opts, value, fn)
	s.Small = true
	return s
}

func fieldBox(label string, control ui.Widget) *ui.Box {
	return ui.VBox(4, ui.Text(label, 10, ui.WeightMedium, ui.ToneMuted), control)
}

func (p *capturePage) build() {
	// Command bar.
	// The command bar's title is hidden in the app chrome
	// (.app-chrome-ready .packet-commandbar>strong{display:none}).
	title := ui.HBox(6, iconGlyph("activity", 16, toneColor(ui.ToneText)), ui.Text("Packet capture", 12, ui.WeightBold, ui.ToneText))
	title.Hidden = true
	p.picker = smallSelect([]ui.Option{{Value: "", Text: "New capture"}}, "", func(v string) { p.selectCapture(v, true); p.refresh(true) })
	p.picker.MaxW = 230
	p.picker.Label = "Retained capture"
	p.startBtn = smallBtn("Start capture", "play", ui.BtnPrimary, p.start)
	p.stopBtn = smallBtn("Stop capture", "stop", ui.BtnDanger, p.stop)
	p.importBtn = smallBtn("Open capture file", "upload", ui.BtnGhost, p.importCapture)
	p.deleteBtn = smallBtn("Delete capture", "trash", ui.BtnGhost, p.deleteCapture)
	help := smallBtn("How to use", "info", ui.BtnGhost, func() { p.help(false) })
	cmd := styled(ui.AxisRow, 5, barStyle(ui.Sym(7, 9)), title, p.picker, p.startBtn, p.stopBtn, p.importBtn, p.deleteBtn, help)
	cmd.Wrap = true

	// Set up a new capture.
	workflow := newGrid(3, 8,
		ui.VBox(2, ui.Text("Start capture", 11, ui.WeightBold, ui.ToneText), ui.Text("Before the problem happens.", 10, ui.WeightNormal, ui.ToneMuted)),
		ui.VBox(2, ui.Text("Reproduce the problem", 11, ui.WeightBold, ui.ToneText), ui.Text("Try the website, app or device while it records.", 10, ui.WeightNormal, ui.ToneMuted)),
		ui.VBox(2, ui.Text("Stop and review", 11, ui.WeightBold, ui.ToneText), ui.Text("Read what was found, in plain words.", 10, ui.WeightNormal, ui.ToneMuted)),
	)
	workflowBox := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(8, 10), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(true, false, true, false)}
	}, workflow)
	var taskOpts []ui.Option
	for _, t := range captureTasks {
		taskOpts = append(taskOpts, ui.Option{Value: t.id, Text: t.label})
	}
	p.task = smallSelect(taskOpts, p.goal, func(v string) { p.goal = v; p.renderTask() })
	p.task.Label = "What is the problem?"
	p.taskHint = para("", 11, ui.ToneText)
	p.taskHint.Grow = 1
	p.goalBtn = smallBtn("View relevant packets", "", ui.BtnGhost, func() { p.applyFocusFilter(taskByID(p.goal).filter) })
	taskHintRow := ui.HBox(10, p.taskHint, p.goalBtn)
	taskField := ui.VBox(4, stepLabel(1, "What is the problem?", ""), p.task, taskHintRow)

	p.iface = smallSelect([]ui.Option{{Value: "nics", Text: "All network adapters"}}, "nics", func(v string) {
		if v != "nics" {
			p.interfaceSel = v
		} else {
			p.interfaceSel = ""
		}
		p.renderInterfaces()
		p.updateStatus()
	})
	p.iface.Label = "Which network connection?"
	p.refreshBtn = smallBtn("Refresh", "", ui.BtnGhost, func() { p.loadInterfaces() })
	p.refreshBtn.Tooltip = "Refresh adapters"
	p.adapterStatus = para("", 10, ui.ToneFaint)
	ifaceHead := ui.HBox(8, stepLabel(2, "Which network connection?", ""), ui.Spacer(), p.refreshBtn)
	ifaceField := ui.VBox(4, ifaceHead, p.iface, p.adapterStatus)
	p.targetField = smallField("example.com, a web address or 192.0.2.10")
	p.targetField.Label = "Website or device to check"
	targetField := ui.VBox(4, stepLabel(3, "Website or device to check", " (optional)"), p.targetField,
		para("The results then follow it step by step: finding its address, reaching it, connecting and its reply.", 10, ui.ToneFaint))
	adapterHint := para("Choose the connection the problem uses: usually the one that shows an IP address, Wi-Fi for wireless or Ethernet for a wired connection. This records this computer's traffic, not every device on the network.", 10, ui.ToneMuted)
	guided := &setupGrid{task: taskField, iface: ifaceField, target: targetField, hint: adapterHint}
	guided.Children = []ui.Widget{taskField, ifaceField, targetField, adapterHint}

	p.startBig = ui.NewButton("Start capture", "play", ui.BtnPrimary, p.start)
	p.startBig.Height = 36
	p.duration = smallField("")
	p.duration.SetValue("60")
	p.duration.Label = "Stop after (seconds)"
	dur := fieldBox("Stop after (seconds)", p.duration)
	dur.FixedW = 120
	openLink := &linkText{Text: "Open a capture file", OnClick: p.importCapture}
	openLink.Focusable, openLink.Cursor = true, ui.CursorHand
	startRow := &ui.Box{Axis: ui.AxisRow, Gap: 14, Align: ui.AlignEnd, Wrap: true, Style: ui.Style{Padding: ui.Insets{Top: 4, Right: 10, Bottom: 10, Left: 10}}}
	startRow.Children = []ui.Widget{p.startBig, dur, ui.HBox(4, ui.Text("Have a saved recording?", 11, ui.WeightNormal, ui.ToneMuted), openLink, ui.Text("instead.", 11, ui.WeightNormal, ui.ToneMuted))}

	p.engineSel = smallSelect([]ui.Option{{Value: "auto", Text: "Automatic (recommended)"}, {Value: "live", Text: "Live packet stream"}, {Value: "file", Text: "Compatibility file capture"}}, "auto", func(string) { p.renderInterfaces(); p.updateStatus() })
	protoOpts := []ui.Option{{Value: "any", Text: "All protocols"}, {Value: "ipv4", Text: "IPv4"}, {Value: "ipv6", Text: "IPv6"}}
	for _, pr := range keepProtocols {
		protoOpts = append(protoOpts, ui.Option{Value: strings.ToLower(pr), Text: pr})
	}
	p.keepProto = smallSelect(protoOpts, "any", nil)
	p.keepHost = smallField("Any IP, or 192.0.2.0/24")
	p.keepPorts = smallField("Any, or 53,443")
	p.maxMB = smallField("")
	p.maxMB.SetValue("32")
	p.maxPackets = smallField("")
	p.maxPackets.SetValue("50000")
	p.snapLen = smallSelect([]ui.Option{{Value: "9000", Text: "Full live packet (up to 9000)"}, {Value: "128", Text: "128 bytes"}, {Value: "256", Text: "256 bytes"}, {Value: "1518", Text: "1518 bytes"}, {Value: "0", Text: "Full file packet / 9000 live"}}, "9000", nil)
	p.ring = smallSelect([]ui.Option{{Value: "stop", Text: "Stop capture"}, {Value: "ring", Text: "Overwrite oldest packets"}}, "stop", nil)
	p.dir = smallSelect([]ui.Option{{Value: "any", Text: "Inbound and outbound"}, {Value: "in", Text: "Inbound (live only)"}, {Value: "out", Text: "Outbound (live only)"}}, "any", nil)
	p.keepMAC = smallField("Any MAC")
	p.keepVLAN = smallField("Any VLAN")
	adv := newGrid(0, 8,
		ui.VBox(4, ui.Text("Recording method", 10, ui.WeightMedium, ui.ToneMuted), p.engineSel, ui.Text("Compatibility capture shows packets after you stop.", 10, ui.WeightNormal, ui.ToneFaint)),
		fieldBox("Only record protocol", p.keepProto),
		fieldBox("Only record host / network", p.keepHost),
		fieldBox("Only record ports", p.keepPorts),
		fieldBox("Packet data / file limit (MiB)", p.maxMB),
		fieldBox("Packet limit", p.maxPackets),
		fieldBox("Bytes per packet", p.snapLen),
		fieldBox("When decoded storage is full", p.ring),
		fieldBox("Only record direction", p.dir),
		fieldBox("Only record MAC address", p.keepMAC),
		fieldBox("Only record VLAN ID", p.keepVLAN),
	)
	adv.MinCol = 150
	advBody := ui.VBox(8, adv, para("Recording filters discard nonmatching packets. Leave them open for general troubleshooting. Display filters below only hide packets and can be cleared later. Compatibility mode records a bounded circular file and applies recording filters after Stop.", 10, ui.ToneFaint))
	advBody.Style.Padding = ui.Insets{Top: 8}
	p.advanced = newDisclosure("Advanced capture settings and limits", false, advBody)
	p.advanced.SummaryTone, p.advanced.SummaryPad = ui.ToneMuted, ui.Insets{}
	advWrap := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 10), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, p.advanced)

	setupBody := ui.VBox(0, workflowBox, guided, startRow, advWrap)
	p.setup = newDisclosure("Set up a new capture", true, setupBody)
	p.setup.SummaryPad, p.setup.SummaryBorder = ui.Sym(7, 10), true
	p.setup.OnToggle = func(bool) { p.setupManual = true }

	p.availability = para("", 10, ui.ToneFaint)
	p.errLbl = para("", 11, ui.ToneBad)
	errBox := &ui.Box{Axis: ui.AxisColumn, Style: ui.Style{Padding: ui.Sym(6, 9)}}
	errBox.Children = []ui.Widget{p.errLbl}
	// #packetCaptureError:empty{display:none}
	errBox.Hidden = true
	p.errBox = errBox
	p.status = para("Open a capture file or start recording.", 10, ui.ToneText)
	p.statusBox = styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(3, 7), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(true, false, true, false)}
	}, p.status)
	p.coach = newCaptureCoach(p)

	// Find or filter packets.
	p.search = smallField("Address, port, protocol or description")
	p.search.Clear = true
	p.search.OnEnter = func() { p.applyFilterFromFields() }
	p.filter = smallField("tcp && ip.addr == 192.0.2.10")
	p.filter.Mono = false
	p.filter.Clear = true
	p.filter.OnEnter = func() { p.applyFilterFromFields() }
	searchF := fieldBox("Search packets", p.search)
	searchF.FixedW = 260
	exprF := fieldBox("Display filter (does not discard packets)", p.filter)
	exprF.Grow = 1
	exprF.MinW = 280
	presets := &ui.Box{Axis: ui.AxisRow, Gap: 4, Wrap: true}
	for _, q := range quickFilters {
		q := q
		b := smallBtn(q.label, "", ui.BtnGhost, func() { p.applyFocusFilter(q.expr) })
		b.Tooltip = q.hint
		presets.Children = append(presets.Children, b)
	}
	p.filterHint = para("", 10, ui.ToneFaint)
	filterRow := &ui.Box{Axis: ui.AxisRow, Gap: 6, Align: ui.AlignEnd, Wrap: true}
	filterRow.Children = []ui.Widget{searchF, exprF,
		smallBtn("Show matching packets", "", ui.BtnPrimary, p.applyFilterFromFields),
		smallBtn("Show all packets", "", ui.BtnGhost, func() { p.applyFocusFilter("") }),
		smallBtn("Filter help", "", ui.BtnGhost, func() { p.help(true) }),
	}
	displayBody := ui.VBox(6, filterRow, presets, p.filterHint)
	displayBody.Style.Padding = ui.Insets{Top: 8}
	p.display = newDisclosure("Find or filter packets", false, displayBody)
	p.display.SummaryTone, p.display.SummaryPad = ui.ToneMuted, ui.Insets{}
	displayWrap := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Sym(6, 10), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, p.display)

	p.regionBox = ui.VBox(0, p.setup, p.availability, errBox, p.statusBox, p.coach, displayWrap)
	p.regionBox.Align = ui.AlignStretch
	p.region = ui.NewScroll(p.regionBox)
	p.region.Grow = 0

	// View bar.
	p.tabs = newCaptureTabs([]ui.Tab{{ID: "troubleshooting", Text: "Troubleshooting"}, {ID: "packets", Text: "Packets"}, {ID: "conversations", Text: "Conversations"}, {ID: "endpoints", Text: "Devices / endpoints"}, {ID: "statistics", Text: "Statistics"}}, p.view, p.setView)
	p.pause = ui.NewCheckbox("Pause updates", false, func(v bool) {
		p.paused = v
		if !v {
			p.refresh(true)
		}
	})
	p.pause.Tooltip = "Freezes display updates. Recording continues until you stop it."
	p.exportFmt = smallSelect([]ui.Option{{Value: "pcapng", Text: "PCAPNG (packet tools)"}, {Value: "pcap", Text: "PCAP (packet tools)"}, {Value: "csv", Text: "CSV summary"}, {Value: "json", Text: "JSON report"}, {Value: "txt", Text: "Text summary"}}, "pcapng", nil)
	p.exportFmt.Tooltip = "PCAPNG and PCAP open in other packet tools; the summaries are easier to share"
	p.exportShown = smallBtn("Save shown packets", "download", ui.BtnGhost, func() { p.exportCapture(false) })
	p.exportShown.Tooltip = "Save the packets that match the current search and filters"
	p.exportAll = smallBtn("Save all", "", ui.BtnGhost, func() { p.exportCapture(true) })
	p.exportAll.Tooltip = "Save every recorded packet"
	p.saveBox = ui.HBox(5, ui.Text("Save as", 11, ui.WeightMedium, ui.ToneMuted), p.exportFmt, p.exportShown, p.exportAll)
	p.viewbar = styled(ui.AxisRow, 5, barStyle(ui.Sym(3, 9)), p.tabs, ui.Spacer(), p.pause, p.saveBox)
	p.viewbar.Wrap = false

	p.analysis = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	p.analysis.Grow = 1

	p.Children = []ui.Widget{cmd, p.region, p.viewbar, p.analysis}
	p.renderTask()
	p.renderFilterHint()
}

// Layout gives the configuration region its natural height up to 52% of the
// workspace (max-height:52%, scrolling past it) and the analysis the rest.
func (p *capturePage) Layout(x *ui.Ctx, r ui.Rect) {
	p.x = x
	p.Bounds = r
	in := r.Inset(ui.Uniform(1))
	y := in.Y
	place := func(w ui.Widget, h float64) {
		w.Layout(x, ui.Rect{X: in.X, Y: y, W: in.W, H: h})
		y += h
	}
	cmdH := ui.MeasureOf(x, p.Children[0], ui.Size{W: in.W, H: math.Inf(1)}).H
	place(p.Children[0], cmdH)
	barH := ui.MeasureOf(x, p.viewbar, ui.Size{W: in.W, H: math.Inf(1)}).H
	regionH := ui.MeasureOf(x, p.regionBox, ui.Size{W: in.W, H: math.Inf(1)}).H
	regionH = math.Min(regionH, math.Floor(in.H*0.52))
	place(p.region, regionH)
	place(p.viewbar, barH)
	place(p.analysis, math.Max(100, in.Bottom()-y))
}

// stepLabel is a label with .packet-step-number before it.
func stepLabel(n int, text, optional string) *ui.Box {
	num := &ui.Fixed{Node: ui.Node{FixedW: 20, FixedH: 20}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(r, 10, x.Theme.AccentBg)
		f := x.Theme.SansFont(11, ui.WeightHeavy)
		s := strconv.Itoa(n)
		w := c.MeasureText(f, s).W
		ui.TextCentered(c, f, x.Theme.Accent, r.X+(r.W-w)/2, r, s)
	}}
	row := ui.HBox(6, num, ui.Text(text, 10, ui.WeightMedium, ui.ToneMuted))
	if optional != "" {
		row.Children = append(row.Children, ui.Text(optional, 10, ui.WeightNormal, ui.ToneMuted))
	}
	return row
}

// setupGrid is .packet-guided-setup: minmax(240px,1.2fr) minmax(250px,1.5fr)
// 105px... in practice the first two share the row and the target and the
// hint go below; under 900 px the adapter takes the whole row.
type setupGrid struct {
	ui.Node
	task, iface, target, hint ui.Widget
}

func (g *setupGrid) cells(w float64) [][]ui.Widget {
	if w < 700 {
		return [][]ui.Widget{{g.task}, {g.iface}, {g.target}, {g.hint}}
	}
	return [][]ui.Widget{{g.task, g.iface, g.target}, {g.hint}}
}

func (g *setupGrid) widths(w float64, n int) []float64 {
	in := w - 20
	if n == 1 {
		return []float64{in}
	}
	gap := 12.0
	avail := in - gap*2
	f := []float64{1.2, 1.5, 1.2}
	sum := 3.9
	out := make([]float64, 3)
	for i := range out {
		out[i] = avail * f[i] / sum
	}
	return out
}

func (g *setupGrid) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 1000
	}
	h := 9.0 + 6
	for i, row := range g.cells(w) {
		ws := g.widths(w, len(row))
		rh := 0.0
		for j, c := range row {
			rh = math.Max(rh, ui.MeasureOf(x, c, ui.Size{W: ws[j], H: math.Inf(1)}).H)
		}
		if i > 0 {
			h += 8
		}
		h += rh
	}
	return ui.Size{W: w, H: h}
}

func (g *setupGrid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	y := r.Y + 9
	for _, row := range g.cells(r.W) {
		ws := g.widths(r.W, len(row))
		rh := 0.0
		for j, c := range row {
			rh = math.Max(rh, ui.MeasureOf(x, c, ui.Size{W: ws[j], H: math.Inf(1)}).H)
		}
		px := r.X + 10
		for j, c := range row {
			c.Layout(x, ui.Rect{X: px, Y: y, W: ws[j], H: rh})
			px += ws[j] + 12
		}
		y += rh + 8
	}
}
func (g *setupGrid) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *setupGrid) Event(*ui.Ctx, *ui.Event) bool { return false }

// linkText is .packet-link: an underlined accent text button.
type linkText struct {
	ui.Node
	Text    string
	OnClick func()
}

func (l *linkText) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	f := x.Theme.SansFont(11, ui.WeightNormal)
	return ui.Size{W: x.Measure(f, l.Text).W, H: ui.LineHeight(f)}
}
func (l *linkText) Layout(_ *ui.Ctx, r ui.Rect) { l.Bounds = r }
func (l *linkText) Paint(x *ui.Ctx, c ui.Canvas) {
	f := x.Theme.SansFont(11, ui.WeightNormal)
	m := c.MeasureText(f, l.Text)
	y := l.Bounds.Y + (l.Bounds.H-m.H)/2
	c.Text(f, x.Theme.Accent, l.Bounds.X, y, l.Text)
	c.FillRect(ui.Rect{X: l.Bounds.X, Y: y + m.H - 2, W: m.W, H: 1}, x.Theme.Accent)
	if x.FocusVisible(l) {
		c.StrokeRoundRect(l.Bounds.Inset(ui.Insets{Top: -2, Right: -2, Bottom: -2, Left: -2}), 3, 2, x.Theme.Accent)
	}
}
func (l *linkText) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		return true
	case ui.MouseUp:
		if l.Bounds.Contains(e.Pos) && l.OnClick != nil {
			l.OnClick()
		}
		return true
	case ui.KeyDown:
		if (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && l.OnClick != nil {
			l.OnClick()
			return true
		}
	}
	return false
}

// captureTabs is .packet-viewbar .tabs: borderless tabs, padding 6px 9px, 11px.
type captureTabs struct {
	ui.Node
	Items    []ui.Tab
	Active   string
	OnSelect func(string)
	rects    []ui.Rect
}

func newCaptureTabs(items []ui.Tab, active string, fn func(string)) *captureTabs {
	t := &captureTabs{Items: items, Active: active, OnSelect: fn}
	t.Focusable, t.Cursor = true, ui.CursorHand
	t.Label = "Capture analysis"
	return t
}

func (t *captureTabs) font(x *ui.Ctx, active bool) ui.Font {
	if active {
		return x.Theme.SansFont(11, ui.WeightBold)
	}
	return x.Theme.SansFont(11, ui.WeightNormal)
}

func (t *captureTabs) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	w := 0.0
	for _, it := range t.Items {
		w += math.Ceil(x.Measure(t.font(x, true), it.Text).W) + 18 + 3
	}
	return ui.Size{W: w, H: 29}
}

func (t *captureTabs) Layout(x *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.rects = t.rects[:0]
	px := r.X
	for _, it := range t.Items {
		w := math.Ceil(x.Measure(t.font(x, true), it.Text).W) + 18
		t.rects = append(t.rects, ui.Rect{X: px, Y: r.Y + (r.H-29)/2, W: w, H: 29})
		px += w + 3
	}
}

func (t *captureTabs) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	for i, it := range t.Items {
		r := t.rects[i]
		active := it.ID == t.Active
		fg := th.Muted
		switch {
		case active:
			c.FillRoundRect(r, 6, th.AccentBg)
			fg = th.Accent
		case x.Hovered(t) && r.Contains(x.Pointer()):
			c.FillRoundRect(r, 6, th.Hover)
			fg = th.Text
		}
		f := t.font(x, active)
		ui.TextCentered(c, f, fg, r.X+9, r, it.Text)
		if active && x.FocusVisible(t) {
			c.StrokeRoundRect(ui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, 9, 2, th.Accent)
		}
	}
}

func (t *captureTabs) Event(x *ui.Ctx, e *ui.Event) bool {
	pick := func(i int) {
		if i >= 0 && i < len(t.Items) && t.Items[i].ID != t.Active {
			t.Active = t.Items[i].ID
			if t.OnSelect != nil {
				t.OnSelect(t.Active)
			}
		}
	}
	switch e.Kind {
	case ui.MouseMove:
		return true
	case ui.MouseDown:
		for i, r := range t.rects {
			if r.Contains(e.Pos) {
				pick(i)
			}
		}
		return true
	case ui.KeyDown:
		idx := 0
		for i, it := range t.Items {
			if it.ID == t.Active {
				idx = i
			}
		}
		switch e.Key {
		case ui.KeyArrowRight:
			pick((idx + 1) % len(t.Items))
		case ui.KeyArrowLeft:
			pick((idx - 1 + len(t.Items)) % len(t.Items))
		case ui.KeyHome:
			pick(0)
		case ui.KeyEnd:
			pick(len(t.Items) - 1)
		default:
			return false
		}
		return true
	}
	return false
}

// ---- State and engine traffic ----

func (p *capturePage) visible() bool { return p.shell.Active == "capture" }

func (p *capturePage) layout() {
	if p.x != nil {
		p.shell.Relayout(p.x)
	}
}

func (p *capturePage) setError(msg string) {
	p.errLbl.Text = msg
	p.errLbl.Hidden = msg == ""
	p.errBox.Hidden = msg == ""
}

func (p *capturePage) captureTarget(id string) string { return p.targets[id] }

func (p *capturePage) setCaptureTarget(id, target string) {
	if id == "" {
		return
	}
	target = strings.TrimSpace(target)
	if len(target) > 512 {
		target = target[:512]
	}
	p.targets[id] = target
}

func (p *capturePage) selectedInfo() *captureInfo {
	for i := range p.captures {
		if p.captures[i].ID == p.selected {
			return &p.captures[i]
		}
	}
	return nil
}

func (p *capturePage) runningCapture() *captureInfo {
	for i := range p.captures {
		if p.captures[i].active() {
			return &p.captures[i]
		}
	}
	return nil
}

func (p *capturePage) stamp() string {
	c := p.selectedInfo()
	if c == nil {
		return p.selected
	}
	return fmt.Sprintf("%s:%d:%s", c.ID, c.Revision, c.State)
}

func (p *capturePage) selectCapture(id string, user bool) {
	if id != p.selected {
		p.report, p.reportStamp, p.stats, p.statsStamp = nil, "", nil, ""
		p.typeChoices = map[string]bool{}
		p.packets.reset()
		p.seq++
	}
	p.selected = id
	if user {
		p.newCapture = id == ""
	} else if id != "" {
		p.newCapture = false
	}
}

func (p *capturePage) initialize() {
	var caps captureCaps
	err := p.get("/capabilities", &caps)
	p.shell.Post(func() {
		if err != nil {
			p.setError(err.Error())
			return
		}
		p.caps = &caps
		if caps.Available {
			p.availability.Text = ""
		} else {
			p.availability.Text = caps.Note
		}
		p.availability.Hidden = p.availability.Text == ""
		p.interfaces = caps.Interfaces
		p.renderInterfaces()
		p.refresh(true)
		if caps.Available {
			p.loadInterfaces()
		}
		p.layout()
	})
}

func (p *capturePage) loadInterfaces() {
	if p.interfacesLoading {
		return
	}
	p.interfacesLoading = true
	p.refreshBtn.Text, p.refreshBtn.Disabled = "Loading…", true
	p.adapterStatus.Text = "Loading configurable capture adapters..."
	p.renderInterfaces()
	p.updateStatus()
	Go(p.shell, func() ([]capture.Interface, error) {
		var data struct {
			Interfaces []capture.Interface `json:"interfaces"`
		}
		err := p.post("/interfaces", struct{}{}, &data)
		return data.Interfaces, err
	}, func(list []capture.Interface, err error) {
		p.interfacesLoading = false
		p.refreshBtn.Text, p.refreshBtn.Disabled = "Refresh", false
		if err != nil {
			p.adapterStatus.Text = "Could not load adapters: " + err.Error() + " Use Refresh adapters to try again."
		} else {
			p.interfaces = list
			p.renderInterfaces()
			switch {
			case p.unavailable:
				p.adapterStatus.Text = "The selected adapter is unavailable. Refresh adapters or explicitly choose another adapter; capture will not switch to all adapters."
			case p.hasRealAdapter():
				p.adapterStatus.Text = "Adapters loaded without elevation. Capture support for the selected adapter is verified only after Start capture and Windows approval."
			default:
				p.adapterStatus.Text = "No configurable adapters are available for capture. Check that the adapter is enabled in Windows."
			}
		}
		p.renderInterfaces()
		p.updateStatus()
		p.layout()
	})
}

func (p *capturePage) hasRealAdapter() bool {
	for _, i := range p.interfaces {
		if i.ID != "nics" {
			return true
		}
	}
	return false
}

func (p *capturePage) renderInterfaces() {
	sel := p.interfaceSel
	if sel == "" {
		sel = p.iface.Value
	}
	if sel == "" {
		sel = "nics"
	}
	engine := p.engineSel.Value
	var opts []ui.Option
	found := false
	for _, i := range p.interfaces {
		if i.ID == "nics" || engine == "auto" || i.Engine == "auto" || i.Engine == engine {
			opts = append(opts, ui.Option{Value: i.ID, Text: captureAdapterLabel(i)})
			if i.ID == sel {
				found = true
			}
		}
	}
	p.unavailable = sel != "nics" && !found
	if len(opts) == 0 {
		opts = []ui.Option{{Value: "", Text: "No configurable capture adapters"}}
	}
	if p.unavailable {
		opts = append(opts, ui.Option{Value: sel, Text: "Selected adapter unavailable — choose an adapter"})
		p.iface.Value = sel
		p.adapterStatus.Text = "The selected adapter is unavailable for this recording method. Refresh adapters or explicitly choose another adapter. Capture will not switch to all adapters."
	} else if found {
		p.iface.Value = sel
	} else {
		p.iface.Value = opts[0].Value
	}
	p.iface.Options = opts
	p.iface.Disabled = p.interfacesLoading || len(p.interfaces) == 0
	p.iface.Tooltip = ""
	for _, o := range opts {
		if o.Value == p.iface.Value {
			p.iface.Tooltip = o.Text
		}
	}
	p.adapterStatus.Hidden = p.adapterStatus.Text == ""
}

func (p *capturePage) renderTask() {
	t := taskByID(p.goal)
	p.taskHint.Text = t.hint
	p.goalBtn.Disabled = p.selected == ""
	if p.goal == "general" {
		p.goalBtn.Text = "View all packets"
	} else {
		p.goalBtn.Text = "View relevant packets"
	}
}

func (p *capturePage) renderFilterHint() {
	for _, q := range quickFilters {
		if q.expr == p.expression {
			p.filterHint.Text = q.hint
			return
		}
	}
	p.filterHint.Text = "Display filters and Search work together. Named shortcuts replace the current display focus; Show all packets clears it. Recording filters are not changed."
}

// captureStatusText is the status line under the setup.
func captureStatusText(c *captureInfo) string {
	if c == nil {
		return "Follow the three steps above, or open a saved capture file (PCAP or PCAPNG)."
	}
	var parts []string
	switch {
	case c.active():
		if c.Engine == "file" {
			parts = append(parts, "Recording in compatibility mode: packets appear after you stop.")
		} else {
			parts = append(parts, "Recording.")
		}
	case c.State == "failed":
		parts = append(parts, "The capture stopped with an error.")
	default:
		name := c.Name
		if name == "" {
			name = "This capture"
		}
		parts = append(parts, name+" is ready to review.")
	}
	parts = append(parts, groupInt(int64(c.Count))+" packet"+plural(c.Count, "", "s")+" ("+formatBytes(float64(c.Bytes))+")")
	if c.Engine == "import" {
		parts = append(parts, "opened from a file")
	} else {
		parts = append(parts, "recorded on this computer")
	}
	if c.Lost > 0 {
		parts = append(parts, groupInt(int64(c.Lost))+" packets were missed while recording")
	}
	if c.Overwritten > 0 {
		parts = append(parts, groupInt(int64(c.Overwritten))+" older packets were replaced to save space")
	}
	for _, extra := range []string{c.Note, c.Error} {
		if extra != "" {
			parts = append(parts, extra)
		}
	}
	return strings.Join(parts, " · ")
}

func (p *capturePage) updateStatus() {
	sel := p.selectedInfo()
	running := p.runningCapture()
	startOff := p.caps == nil || !p.caps.Available || p.startPending || p.unavailable || p.interfacesLoading || p.iface.Value == "" || running != nil
	p.startBtn.Disabled, p.startBig.Disabled = startOff, startOff
	p.renderTask()
	if p.setupFor != p.selected {
		p.setupFor = p.selected
		if !p.setupManual {
			p.setup.SetOpen(p.selected == "")
		}
	}
	p.status.Text = captureStatusText(sel)
	p.coach.update(sel)
	p.saveBox.Hidden = sel == nil || sel.Count == 0
	p.pause.Hidden = !(sel != nil && sel.active())
	p.stopBtn.Disabled = running == nil
	p.deleteBtn.Disabled = sel == nil || sel.active()
	p.exportShown.Disabled = sel == nil || sel.Count == 0
	p.exportAll.Disabled = p.exportShown.Disabled
	p.tabs.Active = p.view
}

func (p *capturePage) poll() {
	for {
		wait := 3 * time.Second
		done := make(chan bool, 1)
		p.shell.Post(func() { done <- p.runningCapture() != nil })
		select {
		case active := <-done:
			if active {
				wait = time.Second
			}
		case <-time.After(5 * time.Second):
		}
		time.Sleep(wait)
		p.shell.Post(func() {
			if p.visible() {
				p.refresh(false)
			}
		})
	}
}

// refresh is the page's refresh(): the capture list, then the shown view.
// resetLayout is resetCurrentToolLayout() for the capture page: the
// packet details pane returns to its default size, place and visibility.
func (p *capturePage) resetLayout() {
	if p.prefs != nil {
		p.prefs.details = detailPrefs{Width: 360, Height: 260, Dock: "auto"}
		p.prefs.saveDetails()
		if p.packets != nil {
			p.packets.applyPrefs()
		}
	}
	p.layout()
	p.shell.Toast("Layout restored for Packet capture.", "success")
}

func (p *capturePage) refresh(force bool) {
	if p.busy {
		p.queued = true
		return
	}
	p.busy = true
	seq := p.seq
	Go(p.shell, func() ([]captureInfo, error) {
		var data struct {
			Captures []captureInfo `json:"captures"`
		}
		err := p.get("", &data)
		return data.Captures, err
	}, func(list []captureInfo, err error) {
		finish := func() {
			p.busy = false
			if p.queued {
				p.queued = false
				p.refresh(true)
			}
		}
		if err != nil {
			p.setError(err.Error())
			finish()
			return
		}
		p.captures = list
		if !p.newCapture {
			found := false
			for _, c := range list {
				if c.ID == p.selected {
					found = true
				}
			}
			if !found {
				id := ""
				if len(list) > 0 {
					id = list[0].ID
				}
				p.selectCapture(id, false)
			}
		}
		opts := []ui.Option{{Value: "", Text: "New capture"}}
		for _, c := range list {
			opts = append(opts, ui.Option{Value: c.ID, Text: c.Name + " (" + c.State + ")"})
		}
		p.picker.Options, p.picker.Value = opts, p.selected
		p.updateStatus()
		if seq == p.seq {
			p.setError("")
		}
		if !p.paused || force {
			p.analyze(force, finish)
		} else {
			finish()
		}
		p.layout()
	})
}

// analyze loads what the shown view needs.
func (p *capturePage) analyze(force bool, done func()) {
	seq := p.seq
	if p.selected == "" {
		p.renderAnalysis()
		done()
		return
	}
	id, stamp := p.selected, p.stamp()
	switch p.view {
	case "troubleshooting":
		if p.report != nil && p.reportStamp == stamp && !force {
			p.renderAnalysis()
			p.runTargetCheck()
			done()
			return
		}
		Go(p.shell, func() (*capture.Troubleshooting, error) {
			var r capture.Troubleshooting
			err := p.get("/"+id+"/troubleshoot", &r)
			return &r, err
		}, func(r *capture.Troubleshooting, err error) {
			defer done()
			if seq != p.seq {
				return
			}
			if err != nil {
				p.setError(err.Error())
				return
			}
			p.report, p.reportStamp = r, stamp
			p.renderAnalysis()
			p.runTargetCheck()
			p.layout()
		})
	case "packets":
		p.packets.refresh(force, done)
	default:
		key := stamp + "|" + p.parameters(true).Encode()
		if p.stats != nil && p.statsStamp == key && !force {
			p.renderAnalysis()
			done()
			return
		}
		q := p.parameters(true).Encode()
		Go(p.shell, func() (*capture.Statistics, error) {
			var s capture.Statistics
			err := p.get("/"+id+"/statistics?"+q, &s)
			return &s, err
		}, func(s *capture.Statistics, err error) {
			defer done()
			if seq != p.seq {
				return
			}
			if err != nil {
				p.setError(err.Error())
				return
			}
			p.stats, p.statsStamp = s, key
			p.renderAnalysis()
			p.layout()
		})
	}
}

func (p *capturePage) setView(view string) {
	if p.view == view {
		return
	}
	p.view = view
	p.tabs.Active = view
	p.seq++
	p.renderAnalysis()
	p.refresh(true)
	p.layout()
}

// optionRequest reads the setup into capture options, with the page's checks.
func (p *capturePage) optionRequest() (capture.Options, error) {
	var o capture.Options
	intField := func(f *ui.TextField, label string, lo, hi int) (int, error) {
		v, err := strconv.Atoi(strings.TrimSpace(f.Value))
		if err != nil || v < lo || v > hi {
			return 0, fmt.Errorf("Check %s.", label)
		}
		return v, nil
	}
	var err error
	if o.Duration, err = intField(p.duration, "Stop after (seconds)", 1, 7200); err != nil {
		return o, err
	}
	if o.MaxMB, err = intField(p.maxMB, "Packet data / file limit (MiB)", 1, 128); err != nil {
		return o, err
	}
	if o.MaxPackets, err = intField(p.maxPackets, "Packet limit", 1, 200000); err != nil {
		return o, err
	}
	if raw := strings.TrimSpace(p.keepPorts.Value); raw != "" {
		for _, s := range strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == ',' || r == ';' }) {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 || n > 65535 {
				return o, fmt.Errorf("Keep ports must be numbers from 1 to 65535.")
			}
			o.Filter.Ports = append(o.Filter.Ports, uint16(n))
		}
		if len(o.Filter.Ports) > 32 {
			return o, fmt.Errorf("Use no more than 32 keep ports.")
		}
	}
	if v := strings.TrimSpace(p.keepVLAN.Value); v != "" {
		n, err := intField(p.keepVLAN, "Only record VLAN ID", 0, 4094)
		if err != nil {
			return o, err
		}
		vlan := uint16(n)
		o.Filter.VLAN = &vlan
	}
	o.Engine = p.engineSel.Value
	o.Interface = p.iface.Value
	o.SnapLen, _ = strconv.Atoi(p.snapLen.Value)
	o.Ring = p.ring.Value == "ring"
	o.Filter.Protocol = p.keepProto.Value
	o.Filter.Host = strings.TrimSpace(p.keepHost.Value)
	o.Filter.MAC = strings.TrimSpace(p.keepMAC.Value)
	o.Filter.Direction = p.dir.Value
	return o, nil
}

func (p *capturePage) start() {
	if p.startPending || p.unavailable || p.runningCapture() != nil || p.interfacesLoading {
		return
	}
	o, err := p.optionRequest()
	if err != nil {
		p.setError(err.Error())
		return
	}
	p.startPending = true
	p.updateStatus()
	target := strings.TrimSpace(p.targetField.Value)
	Go(p.shell, func() (captureInfo, error) {
		var info captureInfo
		err := p.post("", o, &info)
		return info, err
	}, func(info captureInfo, err error) {
		p.startPending = false
		if err != nil {
			p.setError(err.Error())
			p.updateStatus()
			return
		}
		p.setCaptureTarget(info.ID, target)
		p.view = "troubleshooting"
		p.selectCapture(info.ID, false)
		p.seq++
		p.renderAnalysis()
		p.refresh(true)
	})
}

func (p *capturePage) stop() {
	c := p.runningCapture()
	if c == nil {
		return
	}
	id := c.ID
	Go(p.shell, func() (struct{}, error) { return struct{}{}, p.post("/"+id+"/stop", struct{}{}, nil) }, func(_ struct{}, err error) {
		if err != nil {
			p.setError(err.Error())
		}
		p.refresh(true)
	})
}

func (p *capturePage) deleteCapture() {
	c := p.selectedInfo()
	if c == nil || c.active() {
		return
	}
	id := c.ID
	Go(p.shell, func() (struct{}, error) { return struct{}{}, p.del("/" + id) }, func(_ struct{}, err error) {
		if err != nil {
			p.setError(err.Error())
			return
		}
		p.selectCapture("", false)
		p.refresh(true)
	})
}

func (p *capturePage) importCapture() {
	openFileDialog(p.shell, "Open capture file", []fileFilter{{"Packet captures (*.pcap, *.pcapng, *.cap)", "*.pcap;*.pcapng;*.cap"}, {"All files (*.*)", "*.*"}}, p.importPath)
}

func (p *capturePage) importPath(path string) {
	p.setError("")
	p.status.Text = "Opening " + filepath.Base(path) + "…"
	Go(p.shell, func() (captureInfo, error) {
		f, err := os.Open(path)
		if err != nil {
			return captureInfo{}, err
		}
		defer f.Close()
		return p.importFile(filepath.Base(path), f)
	}, func(info captureInfo, err error) {
		if err != nil {
			p.setError(err.Error())
			p.updateStatus()
			return
		}
		p.view = "troubleshooting"
		p.selectCapture(info.ID, false)
		p.renderAnalysis()
		p.refresh(true)
	})
}

func (p *capturePage) exportCapture(all bool) {
	c := p.selectedInfo()
	if c == nil || c.Count == 0 {
		return
	}
	format := p.exportFmt.Value
	params := p.parameters(true)
	if all {
		params = make(map[string][]string)
	}
	params.Set("format", format)
	name := "Network_Toolkit_Capture_" + c.ID + "." + format
	id := c.ID
	saveFileDialog(p.shell, "Save capture", name, format, func(path string) {
		Go(p.shell, func() (struct{}, error) { return struct{}{}, p.saveTo(path, "/"+id+"/export?"+params.Encode()) }, func(_ struct{}, err error) {
			if err != nil {
				p.setError(err.Error())
				p.layout()
			}
		})
	})
}

func (p *capturePage) saveTo(path, route string) error {
	body, err := p.download(route)
	if err != nil {
		return err
	}
	defer body.Close()
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = ioCopy(f, body); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func (p *capturePage) applyFilterFromFields() {
	p.applyFilter(strings.TrimSpace(p.filter.Value), strings.TrimSpace(p.search.Value))
}

// applyFilter shows the packet list with a display filter and search.
func (p *capturePage) applyFilter(expression, query string) {
	p.filter.SetValue(expression)
	p.search.SetValue(query)
	p.expression, p.query = expression, query
	p.renderFilterHint()
	p.packets.reset()
	p.view = "packets"
	p.tabs.Active = "packets"
	p.seq++
	p.renderAnalysis()
	p.refresh(true)
	p.layout()
}

// applyFocusFilter replaces the whole display focus (applyFocusFilter).
func (p *capturePage) applyFocusFilter(expression string) {
	p.severityFilter, p.typeFilter, p.statFilter = "any", "any", ""
	p.applyFilter(expression, "")
}

func (p *capturePage) showStatistic(key string) {
	p.query, p.severityFilter, p.typeFilter = "", "any", "any"
	p.expression = ""
	p.filter.SetValue("")
	p.search.SetValue("")
	if key == "packets" {
		key = ""
	}
	p.statFilter = key
	p.renderFilterHint()
	p.packets.reset()
	p.view, p.tabs.Active = "packets", "packets"
	p.seq++
	p.renderAnalysis()
	p.refresh(true)
	p.layout()
}

// renderAnalysis puts the shown view into #packetCaptureAnalysis.
func (p *capturePage) renderAnalysis() {
	var w ui.Widget
	switch {
	case p.selected == "":
		w = p.welcomeView()
	case p.view == "troubleshooting":
		if p.report == nil {
			w = emptyNote("Loading view...")
		} else {
			w = p.troubleshootingView()
		}
	case p.view == "packets":
		w = p.packets
	default:
		if p.stats == nil {
			w = emptyNote("Loading view...")
		} else {
			w = p.statisticsView()
		}
	}
	p.analysis.Children = []ui.Widget{w}
}

func emptyNote(s string) ui.Widget {
	l := para(s, 11, ui.ToneMuted)
	b := &ui.Box{Axis: ui.AxisColumn, Style: ui.Style{Padding: ui.Sym(22, 16)}}
	b.Children = []ui.Widget{l}
	return b
}
