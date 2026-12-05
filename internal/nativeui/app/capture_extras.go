package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
)

// The parts of the Packets view around the list: saved packet preferences,
// the close-up and whole-capture maps, Interesting traffic (Insights), What
// to look for, Colors & maps, and the details panel's position and size.

// ---- Saved preferences ----

// mapPrefs is state.packetMapSettings (normalizeMapSettings).
type mapPrefs struct {
	Version       int               `json:"version"`
	LineHeight    any               `json:"lineHeight"`
	OverviewScale any               `json:"overviewScale"`
	OverviewWidth int               `json:"overviewWidth"`
	DetailWidth   int               `json:"detailWidth"`
	RowStyle      string            `json:"rowStyle"`
	MapColors     string            `json:"mapColors"`
	ShowOverview  bool              `json:"showOverview"`
	ShowDetail    bool              `json:"showDetail"`
	Colors        map[string]string `json:"colors"`
}

func defaultMapPrefs() mapPrefs {
	colors := map[string]string{}
	for k, v := range packetPalette {
		colors[k] = v
	}
	return mapPrefs{Version: 3, LineHeight: "auto", OverviewScale: "fit", OverviewWidth: 12, DetailWidth: 24, RowStyle: "marker", MapColors: "mixed", ShowDetail: true, Colors: colors}
}

func choiceNumber(v any, allowed []int) (int, bool) {
	f, ok := v.(float64)
	if !ok {
		return 0, false
	}
	for _, a := range allowed {
		if float64(a) == f {
			return a, true
		}
	}
	return 0, false
}

func choiceInt(v int, allowed []int, def int) int {
	for _, a := range allowed {
		if a == v {
			return v
		}
	}
	return def
}

func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range strings.ToLower(s[1:]) {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// normalizeMapPrefs is normalizeMapSettings.
func normalizeMapPrefs(raw json.RawMessage) mapPrefs {
	d := defaultMapPrefs()
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return d
	}
	version, _ := v["version"].(float64)
	if n, ok := choiceNumber(v["lineHeight"], []int{1, 2, 3, 4, 6, 8}); ok && !(version != 2 && version != 3 && n == 1) {
		d.LineHeight = float64(n)
	}
	if n, ok := choiceNumber(v["overviewScale"], []int{1, 2, 3, 4}); ok {
		d.OverviewScale = float64(n)
	}
	if n, ok := choiceNumber(v["overviewWidth"], []int{8, 12, 16, 20, 24}); ok {
		d.OverviewWidth = n
	}
	if n, ok := choiceNumber(v["detailWidth"], []int{10, 15, 18, 24, 32}); ok && !(version != 3 && n == 15) {
		d.DetailWidth = n
	}
	if s, ok := v["rowStyle"].(string); ok {
		switch s {
		case "off", "marker", "subtle", "strong", "full":
			d.RowStyle = s
		}
	}
	d.ShowOverview = version == 3 && v["showOverview"] == true
	d.ShowDetail = v["showDetail"] != false
	if colors, ok := v["colors"].(map[string]any); ok {
		for k := range d.Colors {
			if s, ok := colors[k].(string); ok && isHexColor(s) {
				d.Colors[k] = strings.ToLower(s)
			}
		}
	}
	return d
}

// detailPrefs is state.packetDetails.
type detailPrefs struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Hidden bool   `json:"hidden"`
	Dock   string `json:"dock"`
}

func normalizeDetailPrefs(raw json.RawMessage) detailPrefs {
	d := detailPrefs{Width: 360, Height: 260, Dock: "auto"}
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return d
	}
	if f, ok := v["width"].(float64); ok && f == math.Trunc(f) {
		d.Width = int(math.Max(260, math.Min(700, f)))
	}
	if f, ok := v["height"].(float64); ok && f == math.Trunc(f) {
		d.Height = int(math.Max(80, math.Min(650, f)))
	}
	d.Hidden = v["hidden"] == true
	if s, ok := v["dock"].(string); ok {
		switch s {
		case "auto", "right", "left", "bottom":
			d.Dock = s
		}
	}
	return d
}

// prefs connects the page to the shared settings store.
type capturePrefs struct {
	p        *capturePage
	store    *appstate.Store
	maps     mapPrefs
	details  detailPrefs
	insights bool
	// graphLocal holds packetGraphPreferences without a store (tests).
	graphLocal graphPrefs
}

func newCapturePrefs(p *capturePage) *capturePrefs {
	c := &capturePrefs{p: p, maps: defaultMapPrefs(), details: detailPrefs{Width: 360, Height: 260, Dock: "auto"}, insights: true, graphLocal: graphPrefs{Height: 230, Zoom: 1}}
	if p.shell.Engine == nil {
		return c
	}
	c.store = appstate.Of(p.shell.Engine, p.shell.Post).State
	c.read()
	for _, key := range []string{"packetMapSettings", "packetDetails", "packetInsightsOpen", "resultTimePreferences"} {
		c.store.Subscribe(key, func() {
			c.read()
			if p.packets == nil {
				return
			}
			p.packets.applyPrefs()
			p.layout()
		})
	}
	return c
}

func (c *capturePrefs) read() {
	if c.store == nil {
		return
	}
	if raw := c.store.Raw("packetMapSettings"); raw != nil {
		c.maps = normalizeMapPrefs(raw)
	}
	if raw := c.store.Raw("packetDetails"); raw != nil {
		c.details = normalizeDetailPrefs(raw)
	}
	c.insights = c.store.Bool("packetInsightsOpen", true)
	setResultTimePreferences(c.store.Raw("resultTimePreferences"))
}

func (c *capturePrefs) saveMaps() {
	if c.store != nil {
		c.store.Set("packetMapSettings", c.maps)
	}
}

func (c *capturePrefs) saveDetails() {
	if c.store != nil {
		// Set notifies at once and read() rereads both keys, so keep the
		// values before the first write.
		details, insights := c.details, c.insights
		c.store.Set("packetInsightsOpen", insights)
		c.store.Set("packetDetails", details)
		c.details, c.insights = details, insights
	}
}

func (c *capturePrefs) color(key string) ui.Color {
	if s, ok := c.maps.Colors[key]; ok && isHexColor(s) {
		return ui.Hex(s)
	}
	if s, ok := packetPalette[key]; ok {
		return ui.Hex(s)
	}
	return ui.Hex(packetPalette["other"])
}

// rowColorKey is the palette key a packet's row and map line use.
func rowColorKey(level, protocol string) string {
	if level != "" {
		return level
	}
	if _, ok := packetPalette[protocolKey(protocol)]; ok {
		return protocolKey(protocol)
	}
	return "other"
}

// contrastText is the page's contrastText.
func contrastText(c ui.Color) ui.Color {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	if 0.2126*lin(c.R)+0.7152*lin(c.G)+0.0722*lin(c.B) > 0.179 {
		return ui.Hex("#101820")
	}
	return ui.Hex("#ffffff")
}

// ---- Overview data (/overview) ----

type overviewSignal struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"`
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	Count       int    `json:"count"`
	Number      uint64 `json:"number"`
	Index       int    `json:"index"`
}

type overviewBin struct {
	Level       string `json:"level"`
	Protocol    string `json:"protocol"`
	Interesting int    `json:"interesting"`
}

type packetOverview struct {
	Bins        []overviewBin    `json:"bins"`
	PacketMarks string           `json:"packetMarks"`
	Signals     []overviewSignal `json:"signals"`
	Interesting int              `json:"interesting"`
	Counts      map[string]int   `json:"counts"`
}

const mapAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

var mapProtocolNames = []string{"other", "tcp", "udp", "dns", "dhcp", "arp", "icmp", "icmpv6", "tls", "http", "ssh", "mdns", "smb", "ntp", "wireguard", "other"}

// markKey reads one packetMarks character as a palette key.
func markKey(code byte) string {
	v := strings.IndexByte(mapAlphabet, code)
	if v < 0 {
		return "other"
	}
	if sev := []string{"", "note", "warn", "error"}[v/16]; sev != "" {
		return sev
	}
	return mapProtocolNames[v%16]
}

func (v *packetsView) requestOverview() {
	p := v.p
	prefs := p.prefs.maps
	if p.selected == "" || p.view != "packets" || !prefs.ShowOverview && !prefs.ShowDetail && !p.prefs.insights {
		return
	}
	q := p.parameters(true)
	q.Set("sort", v.sortOrDefault())
	q.Set("direction", v.directionOrDefault())
	key := p.stamp() + "|" + q.Encode()
	if v.overviewKey == key || v.overviewBusy {
		return
	}
	v.overviewBusy = true
	id, seq := p.selected, p.seq
	Go(p.shell, func() (*packetOverview, error) {
		var o packetOverview
		err := p.get("/"+id+"/overview?"+q.Encode(), &o)
		return &o, err
	}, func(o *packetOverview, err error) {
		v.overviewBusy = false
		if id != p.selected || seq != p.seq {
			return
		}
		if err != nil {
			p.setError("Traffic map could not update: " + err.Error())
			return
		}
		v.overview, v.overviewKey = o, key
		v.renderInsights()
		p.layout()
	})
}

func (v *packetsView) sortOrDefault() string {
	if v.sort == "" {
		return "number"
	}
	return v.sort
}

func (v *packetsView) directionOrDefault() string {
	if v.direction == "" {
		return "asc"
	}
	return v.direction
}

// ---- Interesting traffic (#packetInsights) ----

func (v *packetsView) renderInsights() {
	o := v.overview
	if o == nil {
		o = &packetOverview{}
	}
	head := styled(ui.AxisRow, 5, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(7, 7), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, ui.Text("Interesting traffic", 11, ui.WeightBold, ui.ToneText))
	totals := styled(ui.AxisColumn, 3, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Uniform(7), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, ui.HBox(4, ui.Text(groupInt(int64(o.Interesting)), 15, ui.WeightBold, ui.ToneText), ui.Text("highlighted packets", 10, ui.WeightNormal, ui.ToneMuted)),
		para(fmt.Sprintf("%d errors · %d warnings · %d notes", o.Counts["error"], o.Counts["warn"], o.Counts["note"]), 10, ui.ToneMuted))
	list := ui.VBox(0)
	for _, s := range o.Signals {
		list.Children = append(list.Children, v.insightEvent(s))
	}
	if len(o.Signals) == 0 {
		list.Children = []ui.Widget{indent(para("No packet-level events were highlighted by the supported decoder. This does not establish that the traffic is healthy.", 10, ui.ToneMuted), 0)}
		list.Style.Padding = ui.Uniform(10)
	}
	scroll := ui.NewScroll(list)
	caution := styled(ui.AxisColumn, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Padding: ui.Uniform(7), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}, para("Clues from decoded, displayed packets, not a diagnosis. See Troubleshooting for broader request/reply analysis.", 9, ui.ToneMuted))
	v.insights.Children = []ui.Widget{head, totals, scroll, caution}
}

func (v *packetsView) insightEvent(s overviewSignal) ui.Widget {
	key := s.Severity
	dot := &ui.Fixed{Node: ui.Node{FixedW: 13, FixedH: 13}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		col := v.p.prefs.color(key)
		c.FillRoundRect(r, 6.5, col)
		mark := "·"
		if key == "error" || key == "warn" {
			mark = "!"
		}
		f := x.Theme.SansFont(9, ui.WeightBold)
		w := c.MeasureText(f, mark).W
		ui.TextCentered(c, f, contrastText(col), r.X+(r.W-w)/2, r, mark)
	}}
	title := para(s.Title, 10, ui.ToneText)
	title.Weight, title.Grow = ui.WeightBold, 1
	count := styled(ui.AxisRow, 0, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Radius: 4, Padding: ui.Sym(2, 4)}
	}, ui.Text(groupInt(int64(s.Count)), 9, ui.WeightNormal, ui.ToneText))
	top := ui.HBox(4, dot, title, count)
	loc := ui.Text("Jump to frame "+strconv.FormatUint(s.Number, 10), 10, ui.WeightBold, ui.ToneAccent)
	btn := cardButton([]ui.Widget{top, para(s.Explanation, 10, ui.ToneMuted), loc}, func() { v.jumpTo(s.Index, s.Number) }, nil)
	btn.flat = true
	btn.Tooltip = s.Explanation
	return btn
}

// jumpTo shows the packet at a list index and selects it (data-packet-jump).
func (v *packetsView) jumpTo(index int, number uint64) {
	v.table.reveal(index)
	if pk, ok := v.rows[index]; ok && pk.Number == number {
		v.selectPacket(index, pk)
		return
	}
	v.pendingNumber = number
	v.load(max(0, index-packetWindowSize/2), false, func() {})
}

// ---- The close-up map (#packetDetailMap) ----

type detailMap struct {
	ui.Node
	v      *packetsView
	top    float64 // first packet index drawn at the map's top (map's own scroll)
	own    bool    // the wheel moved the map away from the list
	drag   bool
	grab   float64
	moved  bool
	pressY float64
}

func (m *detailMap) lineHeight() float64 {
	if f, ok := m.v.p.prefs.maps.LineHeight.(float64); ok && f > 0 {
		return f
	}
	rows := math.Max(1, m.v.table.bodyH()/packetRowH)
	return math.Max(1, math.Min(8, math.Floor(m.Bounds.H/(rows*3))))
}

func (m *detailMap) Measure(*ui.Ctx, ui.Size) ui.Size {
	return ui.Size{W: float64(m.v.p.prefs.maps.DetailWidth), H: 100}
}
func (m *detailMap) Layout(_ *ui.Ctx, r ui.Rect) { m.Bounds = r }

// view returns the list's first row and row count.
func (m *detailMap) view() (float64, float64) {
	return m.v.table.offset / packetRowH, m.v.table.bodyH() / packetRowH
}

// follow keeps the list's window inside the map (packetMapFollowTop).
func (m *detailMap) follow() {
	lh := m.lineHeight()
	lines := m.Bounds.H / lh
	first, count := m.view()
	total := float64(m.v.total)
	maxTop := math.Max(0, total-lines)
	if !m.own {
		m.top = first + count/2 - lines/2
	}
	m.top = math.Max(0, math.Min(m.top, maxTop))
}

func (m *detailMap) keyAt(i int) string {
	if pk, ok := m.v.rows[i]; ok {
		return rowColorKey(packetLevel(pk), pk.Protocol)
	}
	if o := m.v.overview; o != nil && i < len(o.PacketMarks) {
		return markKey(o.PacketMarks[i])
	}
	return ""
}

func (m *detailMap) Paint(x *ui.Ctx, c ui.Canvas) {
	r := m.Bounds
	c.FillRect(r, x.Theme.Panel2)
	m.follow()
	lh := m.lineHeight()
	c.PushClip(r)
	first := int(m.top)
	lines := int(r.H/lh) + 2
	for i := first; i < first+lines && i < m.v.total; i++ {
		key := m.keyAt(i)
		if key == "" {
			continue
		}
		y := r.Y + (float64(i)-m.top)*lh
		c.FillRect(ui.Rect{X: r.X, Y: y, W: r.W - 1, H: lh}, m.v.p.prefs.color(key))
	}
	// The packets on screen.
	vf, vc := m.view()
	box := ui.Rect{X: r.X, Y: r.Y + (vf-m.top)*lh, W: r.W - 1, H: math.Max(2, vc*lh)}
	c.StrokeRoundRect(box, 0, 1.5, x.Theme.Text)
	if sel := m.v.selectedIndex; sel >= 0 {
		y := r.Y + (float64(sel)-m.top)*lh
		c.FillRect(ui.Rect{X: r.X, Y: y - 1, W: r.W - 1, H: 2}, x.Theme.Accent)
	}
	c.PopClip()
	c.FillRect(ui.Rect{X: r.Right() - 1, Y: r.Y, W: 1, H: r.H}, x.Theme.Border)
	if x.FocusVisible(m) {
		c.StrokeRoundRect(r, 0, 2, x.Theme.Accent)
	}
}

func (m *detailMap) indexAt(y float64) int {
	return int(m.top + (y-m.Bounds.Y)/m.lineHeight())
}

func (m *detailMap) Event(x *ui.Ctx, e *ui.Event) bool {
	lh := m.lineHeight()
	switch e.Kind {
	case ui.MouseWheel:
		// The wheel looks around without moving the list.
		m.own = true
		m.top = math.Max(0, math.Min(m.top-e.Wheel*3*(12/lh+1), math.Max(0, float64(m.v.total)-m.Bounds.H/lh)))
		x.Invalidate()
		return true
	case ui.MouseDown:
		x.Focus(m)
		x.Capture(m)
		vf, vc := m.view()
		boxTop := m.Bounds.Y + (vf-m.top)*lh
		m.pressY, m.moved = e.Pos.Y, false
		if e.Pos.Y >= boxTop && e.Pos.Y <= boxTop+math.Max(2, vc*lh) {
			m.drag, m.grab = true, e.Pos.Y-boxTop
		}
		return true
	case ui.MouseMove:
		if m.drag {
			if math.Abs(e.Pos.Y-m.pressY) > 2 {
				m.moved = true
			}
			first := m.top + (e.Pos.Y-m.grab-m.Bounds.Y)/lh
			// Hold at the map's edges to keep going.
			if e.Pos.Y < m.Bounds.Y+12 {
				m.top = math.Max(0, m.top-2)
			} else if e.Pos.Y > m.Bounds.Bottom()-12 {
				m.top = math.Min(math.Max(0, float64(m.v.total)-m.Bounds.H/lh), m.top+2)
			}
			m.own = true
			m.v.table.offset = math.Max(0, math.Min(first*packetRowH, m.v.table.maxOffset()))
			x.Invalidate()
		}
		return true
	case ui.MouseUp:
		if !m.moved {
			i := m.indexAt(e.Pos.Y)
			if i >= 0 && i < m.v.total {
				m.own = false
				m.v.jumpTo(i, m.v.rows[i].Number)
			}
		}
		m.drag = false
		return true
	case ui.KeyDown:
		switch e.Key {
		case ui.KeyArrowUp, ui.KeyArrowDown, ui.KeyPageUp, ui.KeyPageDown, ui.KeyHome, ui.KeyEnd:
			return m.v.table.Event(x, e)
		}
	}
	return false
}

// ---- The whole-capture map (#packetOverviewMap) ----

type overviewMap struct {
	ui.Node
	v *packetsView
}

func (m *overviewMap) Measure(*ui.Ctx, ui.Size) ui.Size {
	return ui.Size{W: float64(m.v.p.prefs.maps.OverviewWidth), H: 100}
}
func (m *overviewMap) Layout(_ *ui.Ctx, r ui.Rect) { m.Bounds = r }

func (m *overviewMap) scale() float64 {
	if f, ok := m.v.p.prefs.maps.OverviewScale.(float64); ok && f > 0 {
		return f
	}
	return 0
}

func (m *overviewMap) Paint(x *ui.Ctx, c ui.Canvas) {
	r := m.Bounds
	c.FillRect(r, x.Theme.Panel2)
	total := float64(m.v.total)
	o := m.v.overview
	if total > 0 && o != nil {
		c.PushClip(r)
		if s := m.scale(); s > 0 && len(o.PacketMarks) > 0 {
			first := math.Max(0, m.v.table.offset/packetRowH-r.H/s/2)
			for i := int(first); i < len(o.PacketMarks) && float64(i-int(first))*s < r.H; i++ {
				c.FillRect(ui.Rect{X: r.X, Y: r.Y + float64(i-int(first))*s, W: r.W - 1, H: s}, m.v.p.prefs.color(markKey(o.PacketMarks[i])))
			}
		} else if n := len(o.Bins); n > 0 {
			h := r.H / float64(n)
			for i, b := range o.Bins {
				c.FillRect(ui.Rect{X: r.X, Y: r.Y + float64(i)*h, W: r.W - 1, H: math.Ceil(h)}, m.v.p.prefs.color(rowColorKey(b.Level, b.Protocol)))
			}
		}
		vf, vc := m.v.table.offset/packetRowH, m.v.table.bodyH()/packetRowH
		box := ui.Rect{X: r.X, Y: r.Y + vf/total*r.H, W: r.W - 1, H: math.Max(3, vc/total*r.H)}
		c.StrokeRoundRect(box, 0, 1.5, x.Theme.Text)
		c.PopClip()
	}
	c.FillRect(ui.Rect{X: r.Right() - 1, Y: r.Y, W: 1, H: r.H}, x.Theme.Border)
}

func (m *overviewMap) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown, ui.MouseMove:
		if e.Kind == ui.MouseMove && !x.Pressed(m) {
			return true
		}
		if e.Kind == ui.MouseDown {
			x.Capture(m)
		}
		frac := (e.Pos.Y - m.Bounds.Y) / m.Bounds.H
		t := m.v.table
		t.offset = math.Max(0, math.Min(frac*float64(m.v.total)*packetRowH-t.bodyH()/2, t.maxOffset()))
		x.Invalidate()
		return true
	case ui.MouseUp:
		return true
	}
	return false
}

// ---- What to look for (#packetQuickGuide) ----

var packetTroubleCases = []struct{ title, look, meaning, filter string }{
	{"A device cannot obtain an address", "DHCP Discover, Offer, Request and ACK/NAK. Check whether the exchange reaches a reply.", "No Offer seen may mean the response was missed, blocked or not captured. NAK means an address request was rejected.", dhcpFilter},
	{"Names fail to resolve", "DNS query and its matching response. Check name, requested record and response status.", "NXDOMAIN means the requested name was not found; SERVFAIL means the resolver could not complete it. No reply in this capture is not proof of a server failure.", "dns"},
	{"Connection refused or never opens", "TCP SYN, SYN/ACK, ACK and RST packets around the connection attempt.", "SYN without a visible reply may be a path, host or capture-point issue. RST explicitly rejects or closes a connection but may be normal.", "tcp.flags.syn || tcp.flags.rst"},
	{"Slow or intermittent communication", "Repeated TCP payloads, resets, long gaps or ICMP delivery errors. Compare both directions.", "Repeated packets may suggest retransmission, but duplicate capture observations can look similar. One trace cannot prove packet loss.", "tcp || icmp || icmpv6"},
	{"A local device or gateway is unreachable", "ARP requests and replies, ICMP echo or unreachable messages, and ICMPv6 neighbor discovery.", "Unanswered ARP can suggest reachability or VLAN issues, but traffic may not be visible at your capture point. IPv6 does not use ARP.", "arp || icmp || icmpv6"},
	{"Website or TLS handshake fails", "DNS, TCP connection attempts, TLS handshake or UDP 443 traffic.", "A successful TCP handshake does not prove HTTPS works. TLS is encrypted, and HTTP/3 over QUIC may only decode as UDP.", "dns || tcp || tls || udp.port == 443"},
	{"VPN tunnel traffic is suspect", "UDP exchanges on expected VPN ports, such as WireGuard 51820 or IPsec 500/4500.", "Traffic on a port does not confirm a working tunnel. Custom VPN ports and encapsulated traffic may need separate inspection.", "udp.port == 51820 || udp.port == 500 || udp.port == 4500"},
	{"Device discovery or file sharing is missing", "Multicast DNS (5353), local discovery, or TCP SMB (445) packets.", "Service discovery often depends on the local segment. Seeing discovery traffic does not prove the destination service is available.", "udp.port == 5353 || tcp.port == 445"},
}

// popover is the floating panel of What to look for and Colors & maps.
func popover(title string, body ui.Widget, footer ui.Widget) *ui.Box {
	head := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(6, 8), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}, ui.Text(title, 11, ui.WeightBold, ui.ToneText))
	scroll := ui.NewScroll(body)
	b := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Children = []ui.Widget{head, scroll}
	if footer != nil {
		b.Children = append(b.Children, footer)
	}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 7}
	}
	return b
}

func (v *packetsView) guidePanel() ui.Widget {
	body := ui.VBox(0)
	intro := para("Choose the problem, then use Show packets. Inspect both directions and correlate with the time of the failure.", 10, ui.ToneMuted)
	body.Children = append(body.Children, indent(intro, 0))
	for _, item := range packetTroubleCases {
		item := item
		t := para(item.title, 10, ui.ToneText)
		t.Weight, t.Grow = ui.WeightBold, 1
		show := smallBtn("Show packets", "", ui.BtnGhost, func() {
			v.guideOpen = false
			v.applyToggles()
			v.p.applyFocusFilter(item.filter)
		})
		show.Tooltip = "Filter the packet list"
		sec := ui.VBox(4, ui.HBox(6, t, show), para("Look for: "+item.look, 10, ui.ToneText), para("Interpret: "+item.meaning, 10, ui.ToneText))
		sec.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(7, 8), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
		}
		body.Children = append(body.Children, sec)
	}
	caution := para("Map colors are customizable under Colors & maps. Alerts or protocols can be highlighted independently. Each line in the detailed strip is one packet (1 pixel by default). These are clues, not confirmed faults. A capture only shows traffic visible on the chosen adapter. The Troubleshooting tab gives a broader review.", 9, ui.ToneMuted)
	body.Children = append(body.Children, indent(caution, 0))
	for _, ch := range []ui.Widget{body.Children[0], body.Children[len(body.Children)-1]} {
		ch.(*ui.Box).Style.Padding = ui.Sym(7, 8)
	}
	return popover("What packets should I look for?", body, nil)
}

var paletteGroups = []struct {
	name   string
	colors [][2]string
}{
	{"Events", [][2]string{{"error", "Error"}, {"warn", "Warning"}, {"note", "Note"}}},
	{"Protocols", [][2]string{{"tcp", "TCP"}, {"udp", "UDP"}, {"dns", "DNS"}, {"dhcp", "DHCP"}, {"arp", "ARP"}, {"icmp", "ICMP"}, {"icmpv6", "ICMPv6"}, {"tls", "TLS"}, {"http", "HTTP"}, {"ssh", "SSH"}, {"mdns", "mDNS"}, {"smb", "SMB"}, {"ntp", "NTP"}, {"wireguard", "WireGuard"}, {"lldp", "LLDP"}, {"cdp", "CDP"}, {"other", "Other / unknown"}}},
}

func choiceValue(v any) string {
	switch t := v.(type) {
	case float64:
		return strconv.Itoa(int(t))
	case string:
		return t
	}
	return ""
}

func parseChoice(s string) any {
	if n, err := strconv.Atoi(s); err == nil {
		return float64(n)
	}
	return s
}

func (v *packetsView) appearancePanel() ui.Widget {
	prefs := v.p.prefs
	m := prefs.maps
	changed := func() {
		prefs.saveMaps()
		v.applyPrefs()
		v.p.layout()
	}
	sel := func(label string, opts []ui.Option, value string, set func(string)) ui.Widget {
		s := smallSelect(opts, value, func(val string) { set(val); changed() })
		s.Label = label
		return fieldBox(label, s)
	}
	rows := []ui.Widget{
		sel("Packet row coloring", []ui.Option{{Value: "off", Text: "Off"}, {Value: "marker", Text: "Color marker only"}, {Value: "subtle", Text: "Subtle row tint"}, {Value: "strong", Text: "Strong row tint"}, {Value: "full", Text: "Full strength (100% color)"}}, m.RowStyle, func(s string) { prefs.maps.RowStyle = s }),
		ui.NewCheckbox("Show whole-capture map", m.ShowOverview, func(b bool) { prefs.maps.ShowOverview = b; changed(); v.requestOverview() }),
		ui.NewCheckbox("Show close-up map", m.ShowDetail, func(b bool) { prefs.maps.ShowDetail = b; changed(); v.requestOverview() }),
		sel("Whole-capture map width", []ui.Option{{Value: "8", Text: "8 px"}, {Value: "12", Text: "12 px"}, {Value: "16", Text: "16 px"}, {Value: "20", Text: "20 px"}, {Value: "24", Text: "24 px"}}, strconv.Itoa(m.OverviewWidth), func(s string) { prefs.maps.OverviewWidth, _ = strconv.Atoi(s) }),
		sel("Whole-capture map pixels per packet", []ui.Option{{Value: "fit", Text: "Fit entire capture (default)"}, {Value: "1", Text: "1 px / packet"}, {Value: "2", Text: "2 px / packet"}, {Value: "3", Text: "3 px / packet"}, {Value: "4", Text: "4 px / packet"}}, choiceValue(m.OverviewScale), func(s string) { prefs.maps.OverviewScale = parseChoice(s) }),
		sel("Close-up map width", []ui.Option{{Value: "10", Text: "10 px"}, {Value: "15", Text: "15 px"}, {Value: "18", Text: "18 px"}, {Value: "24", Text: "24 px (default)"}, {Value: "32", Text: "32 px"}}, strconv.Itoa(m.DetailWidth), func(s string) { prefs.maps.DetailWidth, _ = strconv.Atoi(s) }),
		sel("Close-up map pixels per packet", []ui.Option{{Value: "auto", Text: "Auto: packets on screen fill a third (default)"}, {Value: "1", Text: "1 px"}, {Value: "2", Text: "2 px"}, {Value: "3", Text: "3 px"}, {Value: "4", Text: "4 px"}, {Value: "6", Text: "6 px"}, {Value: "8", Text: "8 px"}}, choiceValue(m.LineHeight), func(s string) { prefs.maps.LineHeight = parseChoice(s) }),
	}
	g := newGrid(2, 8, rows...)
	g.MinCol = 170
	body := ui.VBox(9, g, para("The map beside the list shows one line per packet in the same color as its row, and its outlined window is the packets on screen. Scroll the map with the wheel to look around without moving the list; drag the window to move the list, and hold it near the map's top or bottom edge to keep going. Auto sizes the lines so the packets on screen fill about a third of the map. The whole-capture map, off by default, compresses the entire capture for quick navigation.", 10, ui.ToneMuted))
	for _, group := range paletteGroups {
		var cells []ui.Widget
		for _, c := range group.colors {
			key := c[0]
			btn := ui.NewColorButton(m.Colors[key], c[1], func(val string) {
				if isHexColor(val) {
					prefs.maps.Colors[key] = strings.ToLower(val)
					changed()
				}
			})
			cells = append(cells, ui.HBox(6, btn, ui.Text(c[1], 10, ui.WeightNormal, ui.ToneText)))
		}
		pg := newGrid(3, 6, cells...)
		pg.MinCol = 110
		body.Children = append(body.Children, ui.VBox(6, ui.Text(group.name, 11, ui.WeightBold, ui.ToneText), pg))
	}
	body.Style.Padding = ui.Sym(7, 9)
	reset := smallBtn("Restore default colors & maps", "", ui.BtnGhost, func() {
		prefs.maps = defaultMapPrefs()
		changed()
		v.appearanceOpen = true
		v.applyToggles()
	})
	foot := styled(ui.AxisRow, 6, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Padding: ui.Sym(5, 8), Border: t.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
	}, reset, ui.Spacer(), ui.Text("Saved automatically", 9, ui.WeightNormal, ui.ToneMuted))
	return popover("Packet colors & maps", body, foot)
}

// ---- Toggles in the list scope bar ----

func (v *packetsView) toggleButton(text string, open *bool) *ui.Button {
	var b *ui.Button
	b = smallBtn(text, "", ui.BtnGhost, func() {
		was := *open
		v.guideOpen, v.appearanceOpen = false, false
		*open = !was
		v.applyToggles()
		v.p.layout()
	})
	return b
}

// applyToggles shows the open panel (only one floats at a time) and sets
// the toggles' pressed look.
func (v *packetsView) applyToggles() {
	v.guideBtn.Selected = v.guideOpen
	v.appearanceBtn.Selected = v.appearanceOpen
	v.insightsBtn.Selected = v.p.prefs.insights
	if v.p.prefs.insights {
		v.insightsBtn.Text = "Hide insights"
	} else {
		v.insightsBtn.Text = "Show insights"
	}
	switch {
	case v.guideOpen:
		v.float = v.guidePanel()
	case v.appearanceOpen:
		v.float = v.appearancePanel()
	default:
		v.float = nil
	}
}

// applyPrefs applies saved preferences to the view.
func (v *packetsView) applyPrefs() {
	m := v.p.prefs.maps
	v.dmap.Hidden = !m.ShowDetail
	v.omap.Hidden = !m.ShowOverview
	v.insights.Hidden = !v.p.prefs.insights
	v.dock.Value = v.p.prefs.details.Dock
	v.applyToggles()
}

// ---- Details position, size and the hidden rail ----

// detailsArea is #packetCaptureAnalysis's grid: the list, a 6 px divider and
// the inspector, at the right, left or bottom (layoutDetails).
type detailsArea struct {
	ui.Node
	v                      *packetsView
	list, inspector, rail  ui.Widget
	divider                *ui.Fixed
	bottom, left           bool
	size                   float64
	minSize, maxSize       float64
	dragging               bool
	dragStart, dragInitial float64
}

func (a *detailsArea) Measure(_ *ui.Ctx, avail ui.Size) ui.Size { return ui.Size{W: avail.W, H: 200} }

func (a *detailsArea) Layout(x *ui.Ctx, r ui.Rect) {
	a.Bounds = r
	pref := a.v.p.prefs.details
	held := a.v.detail != nil
	threshold := 1070.0
	if held {
		threshold = 760
	}
	a.bottom = pref.Dock == "bottom" || pref.Dock == "auto" && r.W < threshold
	a.left = !a.bottom && pref.Dock == "left"
	if a.bottom {
		listMin := 96.0
		a.minSize = math.Min(80, math.Max(40, r.H-listMin))
		a.maxSize = math.Max(a.minSize, math.Min(650, math.Min(r.H*0.65, r.H-listMin)))
		a.size = math.Round(math.Max(a.minSize, math.Min(float64(pref.Height), a.maxSize)))
	} else {
		a.minSize = 260
		a.maxSize = math.Max(260, math.Min(700, r.W-326))
		a.size = math.Round(math.Max(a.minSize, math.Min(float64(pref.Width), a.maxSize)))
	}
	hidden := pref.Hidden
	a.inspector.Base().Hidden = hidden
	a.rail.Base().Hidden = !hidden
	a.divider.Hidden = hidden
	side := a.inspector
	size := a.size
	if hidden {
		side, size = a.rail, 30
	}
	switch {
	case a.bottom:
		dh := 6.0
		if hidden {
			dh = 0
		}
		a.list.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H - size - dh})
		a.divider.Layout(x, ui.Rect{X: r.X, Y: r.Bottom() - size - dh, W: r.W, H: dh})
		side.Layout(x, ui.Rect{X: r.X, Y: r.Bottom() - size, W: r.W, H: size})
	case a.left:
		side.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: size, H: r.H})
		a.divider.Layout(x, ui.Rect{X: r.X + size, Y: r.Y, W: 6, H: r.H})
		a.list.Layout(x, ui.Rect{X: r.X + size + 6, Y: r.Y, W: r.W - size - 6, H: r.H})
	default:
		a.list.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: r.W - size - 6, H: r.H})
		a.divider.Layout(x, ui.Rect{X: r.Right() - size - 6, Y: r.Y, W: 6, H: r.H})
		side.Layout(x, ui.Rect{X: r.Right() - size, Y: r.Y, W: size, H: r.H})
	}
	if hidden {
		a.divider.Bounds = ui.Rect{}
	}
}

func (a *detailsArea) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &a.Node) }
func (a *detailsArea) Event(*ui.Ctx, *ui.Event) bool { return false }

// divider events (resizeDetails, keyboard steps).
type dividerHandle struct {
	ui.Fixed
	a *detailsArea
}

func (d *dividerHandle) Event(x *ui.Ctx, e *ui.Event) bool {
	a := d.a
	pos := func(p ui.Point) float64 {
		if a.bottom {
			return p.Y
		}
		return p.X
	}
	set := func(v float64) {
		v = math.Round(math.Max(a.minSize, math.Min(v, a.maxSize)))
		pref := &a.v.p.prefs.details
		if a.bottom {
			pref.Height = int(math.Max(80, math.Min(650, v)))
		} else {
			pref.Width = int(math.Max(260, math.Min(700, v)))
		}
		a.v.p.layout()
	}
	sign := -1.0
	if a.left {
		sign = 1
	}
	switch e.Kind {
	case ui.MouseDown:
		x.Focus(d)
		x.Capture(d)
		a.dragging, a.dragStart, a.dragInitial = true, pos(e.Pos), a.size
		return true
	case ui.MouseMove:
		if a.dragging {
			set(a.dragInitial + sign*(pos(e.Pos)-a.dragStart))
		}
		return true
	case ui.MouseUp:
		if a.dragging {
			a.dragging = false
			a.v.p.prefs.saveDetails()
		}
		return true
	case ui.KeyDown:
		step := 20.0
		if e.Shift() {
			step = 60
		}
		grow, shrink := ui.KeyArrowLeft, ui.KeyArrowRight
		if a.bottom {
			grow, shrink = ui.KeyArrowUp, ui.KeyArrowDown
		} else if a.left {
			grow, shrink = ui.KeyArrowRight, ui.KeyArrowLeft
		}
		switch e.Key {
		case grow:
			set(a.size + step)
		case shrink:
			set(a.size - step)
		case ui.KeyHome:
			if a.bottom {
				set(260)
			} else {
				set(360)
			}
		default:
			return false
		}
		a.v.p.prefs.saveDetails()
		return true
	}
	return false
}

func (v *packetsView) toggleDetails() {
	d := &v.p.prefs.details
	d.Hidden = !d.Hidden
	v.p.prefs.saveDetails()
	v.p.layout()
}

func (v *packetsView) buildDetailsArea(listCol, inspector ui.Widget) *detailsArea {
	a := &detailsArea{v: v, list: listCol, inspector: inspector}
	show := ui.NewIconButton("chevron-left", "Show packet details", v.toggleDetails)
	rail := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignCenter}
	rail.Children = []ui.Widget{show}
	rail.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Padding: ui.Insets{Top: 5}}
	}
	a.rail = rail
	h := &dividerHandle{a: a}
	h.Focusable = true
	h.Label = "Resize packet details"
	h.Tooltip = "Drag to resize. Arrow keys resize; Home resets."
	h.PaintFn = func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		col := x.Theme.Border
		if a.dragging || x.Hovered(h) || x.FocusVisible(h) {
			col = x.Theme.Accent
		}
		if a.bottom {
			c.FillRect(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 0.5, W: r.W, H: 1}, col)
		} else {
			c.FillRect(ui.Rect{X: r.X + r.W/2 - 0.5, Y: r.Y, W: 1, H: r.H}, col)
		}
	}
	a.divider = &h.Fixed
	a.Children = []ui.Widget{listCol, h, inspector, rail}
	return a
}

// dockSelect is #packetDetailsDock.
func (v *packetsView) dockSelect() *ui.Select {
	s := smallSelect([]ui.Option{{Value: "auto", Text: "Auto"}, {Value: "right", Text: "Right"}, {Value: "left", Text: "Left"}, {Value: "bottom", Text: "Bottom"}}, v.p.prefs.details.Dock, func(val string) {
		v.p.prefs.details.Dock = val
		v.p.prefs.saveDetails()
		v.p.layout()
	})
	s.Label, s.Tooltip = "Details position", "Details position"
	return s
}
