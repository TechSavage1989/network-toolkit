package app

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
)

// ---- Recording coach (#packetRecordingCoach) ----

type captureCoach struct {
	ui.Box
	p        *capturePage
	id       string
	text     *ui.Label
	time     *ui.Label
	count    *ui.Label
	limit    *ui.Label
	progress *ui.Fixed
	fraction float64
	cancel   func()
}

func newCaptureCoach(p *capturePage) *captureCoach {
	c := &captureCoach{p: p}
	c.Axis, c.Gap, c.Align, c.Wrap = ui.AxisRow, 12, ui.AlignCenter, true
	c.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.AccentBg, Border: x.Theme.Accent, BorderW: 1, Radius: 8, Padding: ui.Sym(9, 12)}
	}
	c.Hidden = true
	dot := &ui.Fixed{Node: ui.Node{FixedW: 10, FixedH: 10}, PaintFn: func(x *ui.Ctx, cv ui.Canvas, r ui.Rect) {
		cv.FillRoundRect(r, 5, x.Theme.Bad)
	}}
	c.text = para("", 11, ui.ToneText)
	main := ui.HBox(10, dot, ui.VBox(2, ui.Text("Recording · now reproduce the problem", 12, ui.WeightBold, ui.ToneText), c.text))
	main.Grow, main.Align = 1, ui.AlignStart
	main.MinW = 260
	c.time = ui.Text("0:00", 12, ui.WeightBold, ui.ToneText)
	c.limit = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	c.count = ui.Text("0", 12, ui.WeightBold, ui.ToneText)
	c.progress = &ui.Fixed{Node: ui.Node{FixedW: 120, FixedH: 6}, PaintFn: func(x *ui.Ctx, cv ui.Canvas, r ui.Rect) {
		cv.FillRoundRect(r, 3, x.Theme.Line)
		cv.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: r.W * c.fraction, H: r.H}, 3, x.Theme.Accent)
	}}
	stats := ui.HBox(12, ui.HBox(0, c.time, c.limit), ui.HBox(4, c.count, ui.Text("packets", 11, ui.WeightNormal, ui.ToneMuted)), c.progress)
	stop := ui.NewButton("Stop and analyse", "stop", ui.BtnPrimary, p.stop)
	c.Children = []ui.Widget{main, stats, stop}
	return c
}

func packetClockText(seconds float64) string {
	s := int(math.Max(0, math.Floor(seconds)))
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (c *captureCoach) update(sel *captureInfo) {
	if sel == nil || !sel.active() {
		c.Hidden, c.id = true, ""
		if c.cancel != nil {
			c.cancel()
			c.cancel = nil
		}
		return
	}
	c.Hidden, c.id = false, sel.ID
	target := c.p.captureTarget(sel.ID)
	text := ""
	if target != "" {
		text = "Try " + target + " now. "
	}
	text += taskByID(c.p.goal).tryNow + " Then choose Stop and analyse."
	if sel.Engine == "file" {
		text += " In compatibility mode, packets appear after you stop."
	}
	c.text.Text = text
	c.tick()
	if c.cancel == nil && c.p.x != nil && c.p.x.Host != nil {
		var loop func()
		loop = func() {
			c.tick()
			c.p.x.Invalidate()
			if c.id != "" {
				c.cancel = c.p.x.Host.After(time.Second, loop)
			}
		}
		c.cancel = c.p.x.Host.After(time.Second, loop)
	}
}

func (c *captureCoach) tick() {
	var cur *captureInfo
	for i := range c.p.captures {
		if c.p.captures[i].ID == c.id {
			cur = &c.p.captures[i]
		}
	}
	if cur == nil || !cur.active() {
		return
	}
	elapsed := 0.0
	if !cur.Started.IsZero() {
		elapsed = math.Max(0, time.Since(cur.Started).Seconds())
	}
	limit := float64(cur.Options.Duration)
	c.time.Text = packetClockText(elapsed)
	c.count.Text = groupInt(int64(cur.Count))
	c.limit.Hidden, c.progress.Hidden = limit == 0, limit == 0
	if limit > 0 {
		c.limit.Text = " of " + packetClockText(limit)
		c.fraction = math.Min(1, elapsed/limit)
	}
}

// ---- Welcome and glossary ----

func glossary() *disclosure {
	terms := [][2]string{
		{"Packet", "A small piece of network traffic with sender, destination and protocol information."},
		{"Protocol", "The kind of conversation, such as DNS name lookups or TCP connections."},
		{"Port", "A numbered service on a device, such as HTTPS commonly using port 443."},
		{"Conversation", "Packets exchanged between a pair of addresses and service ports."},
		{"Recording filter", "Decides what is saved. Excluded traffic is not available to review."},
		{"Display filter", "Only changes what is shown. Clear it to see the other retained packets."},
	}
	body := ui.VBox(4)
	for _, t := range terms {
		body.Children = append(body.Children, bold(t[0], 11), indent(para(t[1], 11, ui.ToneMuted), 14))
	}
	body.Style.Padding = ui.Insets{Top: 6}
	d := newDisclosure("Quick guide to the terms", false, body)
	d.SummaryTone, d.SummaryPad = ui.ToneMuted, ui.Insets{}
	return d
}

func indent(w ui.Widget, left float64) *ui.Box {
	b := &ui.Box{Axis: ui.AxisColumn, Style: ui.Style{Padding: ui.Insets{Left: left}}}
	b.Children = []ui.Widget{w}
	return b
}

func (p *capturePage) welcomeView() ui.Widget {
	b := ui.VBox(8,
		ui.Text("Start with the problem you want to reproduce", 17, ui.WeightBold, ui.ToneText),
		para("Choose the network adapter above, select a troubleshooting task, and start capture before trying the connection. Stop once the problem occurs.", 12, ui.ToneMuted),
		para("Already have a recording? Use Open capture file to review a PCAP or PCAPNG file.", 12, ui.ToneMuted),
		para("The Troubleshooting view explains observed patterns and suggests next checks. Packets and technical details remain available in the other tabs.", 12, ui.ToneMuted),
		glossary(),
	)
	b.Style.Padding = ui.Sym(22, 16)
	b.MaxW = 760
	return ui.NewScroll(b)
}

// ---- Troubleshooting (#packetTroubleshooting) ----

var verdictIcons = map[string]string{"problems": "alert", "notes": "info", "clear": "check", "little": "clock", "empty": "info"}
var checkStateText = map[string]string{"ok": "Worked", "fail": "Failed", "warn": "Check", "unknown": "Not seen", "skipped": "Not needed"}
var checkMarks = map[string]string{"ok": "✓", "fail": "✕", "warn": "!", "unknown": "?", "skipped": "–"}

func verdictColor(state string) func(x *ui.Ctx) ui.Color {
	return func(x *ui.Ctx) ui.Color {
		switch state {
		case "problems":
			return x.Theme.Bad
		case "clear":
			return x.Theme.Good
		}
		return x.Theme.Warn
	}
}

// edgeBox is a panel with a coloured left edge (.packet-verdict, .packet-finding-attention).
type edgeBox struct {
	ui.Box
	edge  func(x *ui.Ctx) ui.Color
	width float64
}

func (b *edgeBox) Paint(x *ui.Ctx, c ui.Canvas) {
	b.Box.Paint(x, c)
	if b.edge != nil {
		r := b.Bounds
		c.PushClip(r)
		c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: b.width + 8, H: r.H}, 8, b.edge(x))
		c.PopClip()
		// Repaint the panel over the rounded part beyond the edge.
		st := b.Style
		if b.StyleFn != nil {
			st = b.StyleFn(x)
		}
		c.FillRect(ui.Rect{X: r.X + b.width, Y: r.Y + 1, W: 8, H: r.H - 2}, st.Background)
		ui.PaintChildren(x, c, &b.Node)
	}
}

func (p *capturePage) troubleshootingView() ui.Widget {
	r := p.report
	findings := r.Findings
	state := r.Verdict.State
	if _, ok := verdictIcons[state]; !ok {
		state = "clear"
		for _, f := range findings {
			if f.Severity == "attention" {
				state = "problems"
			}
		}
		if state == "clear" && len(findings) > 0 {
			state = "notes"
		}
	}
	headline := r.Verdict.Headline
	if headline == "" {
		headline = "What this capture shows"
	}
	detail := r.Verdict.Detail
	if detail == "" {
		detail = r.Summary
	}
	if detail == "" {
		detail = "Review the observed traffic and the next checks below."
	}
	text := ui.VBox(4, ui.Text(headline, 17, ui.WeightBold, ui.ToneText), para(detail, 12, ui.ToneText))
	if r.Verdict.Detail != "" && r.Summary != "" {
		text.Children = append(text.Children, para(r.Summary, 11, ui.ToneMuted))
	}
	text.Grow = 1
	actions := ui.VBox(6,
		smallBtn("Copy findings", "copy", ui.BtnGhost, func() {
			if p.x != nil && p.x.Host != nil {
				p.x.Host.SetClipboardText(p.reviewText())
			}
		}),
		smallBtn("Save troubleshooting report", "download", ui.BtnGhost, p.saveReview),
	)
	icon := iconGlyph(verdictIcons[state], 24, verdictColor(state))
	verdict := &edgeBox{edge: verdictColor(state), width: 4}
	verdict.Axis, verdict.Gap, verdict.Align = ui.AxisRow, 14, ui.AlignStart
	verdict.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Insets{Top: 14, Right: 14, Bottom: 14, Left: 18}}
	}
	verdict.Children = []ui.Widget{icon, text, actions}

	body := ui.VBox(14, verdict, p.targetCheckView())
	var cards []ui.Widget
	for i, f := range findings {
		cards = append(cards, p.findingCard(i, f))
	}
	if len(cards) > 0 {
		g := newGrid(2, 10, cards...)
		g.MinCol = 320
		body.Children = append(body.Children, g)
	}
	body.Children = append(body.Children,
		ui.VBox(4, ui.Text("Traffic at a glance", 13, ui.WeightBold, ui.ToneText),
			para("Covers every recorded packet. Packet-list search and display filters do not change this review. Select a number to see its packets.", 11, ui.ToneMuted)))
	m := r.Metrics
	metrics := []struct {
		key, label string
		value      int
	}{{"packets", "Packets recorded", r.PacketCount}, {"dnsrequests", "Name lookups (DNS)", m.DNSQueries}, {"dnsreplies", "Lookup answers", m.DNSResponses}, {"tcpstarts", "Connections started", m.TCPConnectionAttempts}, {"tcpresets", "Connections cut off or refused", m.TCPResets}, {"icmperrors", "Delivery problems reported", m.ICMPErrors}}
	var tiles []ui.Widget
	for _, mt := range metrics {
		mt := mt
		var accent func(x *ui.Ctx) ui.Color
		switch {
		case mt.key == "tcpresets" && mt.value > 0:
			accent = func(x *ui.Ctx) ui.Color { return x.Theme.Accent }
		case mt.key == "icmperrors" && mt.value > 0:
			accent = func(x *ui.Ctx) ui.Color { return x.Theme.Warn }
		}
		tile := cardButton([]ui.Widget{ui.Text(groupInt(int64(mt.value)), 17, ui.WeightBold, ui.ToneText), para(mt.label, 10, ui.ToneMuted)}, func() { p.showStatistic(mt.key) }, accent)
		tile.Tooltip = packetStatisticExplanations[mt.key]
		tile.Label = fmt.Sprintf("%s: %s. Show related packets", mt.label, groupInt(int64(mt.value)))
		tiles = append(tiles, tile)
	}
	mg := newGrid(6, 8, tiles...)
	mg.MinCol = 120
	body.Children = append(body.Children, mg)
	if len(r.Limitations) > 0 {
		list := ui.VBox(4)
		for _, l := range r.Limitations {
			list.Children = append(list.Children, bullet(l))
		}
		list.Style.Padding = ui.Insets{Top: 6}
		d := newDisclosure(fmt.Sprintf("What this capture cannot show (%d)", len(r.Limitations)), p.limitsOpen, list)
		d.SummaryTone, d.SummaryPad = ui.ToneMuted, ui.Insets{}
		d.OnToggle = func(v bool) { p.limitsOpen = v }
		body.Children = append(body.Children, d)
	}
	g := glossary()
	g.SetOpen(p.glossaryOpen)
	g.OnToggle = func(v bool) { p.glossaryOpen = v }
	body.Children = append(body.Children, g)
	body.Style.Padding = ui.Uniform(14)
	return p.keepScroll("troubleshooting", body)
}

// keepScroll wraps a view in a scroll area that keeps its place across the
// periodic re-render (the page keeps scrollTop the same way).
func (p *capturePage) keepScroll(key string, content ui.Widget) *ui.Scroll {
	s := ui.NewScroll(content)
	if p.scrolls == nil {
		p.scrolls = map[string]*ui.Scroll{}
	}
	if old := p.scrolls[key]; old != nil {
		s.Offset = old.Offset
	}
	p.scrolls[key] = s
	return s
}

func bullet(s string) *ui.Box {
	dot := ui.Text("•", 11, ui.WeightNormal, ui.ToneMuted)
	l := para(s, 11, ui.ToneText)
	l.Grow = 1
	b := ui.HBox(6, dot, l)
	b.Align = ui.AlignStart
	b.Style.Padding = ui.Insets{Left: 6}
	return b
}

func (p *capturePage) findingCard(index int, f capture.TroubleshootFinding) ui.Widget {
	attention := f.Severity == "attention"
	head := f.Headline
	if head == "" {
		head = f.Title
	}
	h := para(head, 13, ui.ToneText)
	h.Weight = ui.WeightBold
	h.Grow = 1
	tag := "Good to know"
	tone := ui.ToneMuted
	if attention {
		tag, tone = "Problem", ui.ToneWarn
	}
	headRow := ui.HBox(8, h, ui.Text(tag, 10, ui.WeightBold, tone))
	headRow.Align = ui.AlignStart
	card := &edgeBox{width: 3}
	if attention {
		card.edge = func(x *ui.Ctx) ui.Color { return x.Theme.Warn }
	}
	card.Axis, card.Gap, card.Align = ui.AxisColumn, 7, ui.AlignStretch
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Line, BorderW: 1, Radius: 7, Padding: ui.Sym(11, 13)}
	}
	card.Children = []ui.Widget{headRow, para(f.Meaning, 12, ui.ToneText)}
	if len(f.NextSteps) > 0 {
		card.Children = append(card.Children, ui.Text("What to check next", 11, ui.WeightBold, ui.ToneMuted))
		for _, s := range f.NextSteps {
			card.Children = append(card.Children, bullet(s))
		}
	}
	if f.Filter != "" && len(f.PacketNumbers) > 0 {
		n := len(f.PacketNumbers)
		count := f.Count
		if count == 0 {
			count = n
		}
		hint := fmt.Sprintf("%d example%s from %s observation%s", n, plural(n, "", "s"), groupInt(int64(count)), plural(f.Count, "", "s"))
		card.Children = append(card.Children, ui.HBox(8, smallBtn("View example packets", "", ui.BtnGhost, func() { p.showFinding(index) }), ui.Text(hint, 10, ui.WeightNormal, ui.ToneFaint)))
	}
	tech := ui.VBox(4)
	if f.Headline != "" && f.Title != "" {
		tech.Children = append(tech.Children, bold(f.Title, 11))
	}
	tech.Children = append(tech.Children, para("Observed: "+f.Observation, 11, ui.ToneText))
	if f.Technical != "" {
		tech.Children = append(tech.Children, para(f.Technical, 11, ui.ToneText))
	}
	tech.Style.Padding = ui.Insets{Top: 6}
	id := f.ID
	if id == "" {
		id = strconv.Itoa(index)
	}
	d := newDisclosure("Technical details", p.technicalOpen[id], tech)
	d.SummaryTone, d.SummaryPad, d.SummarySize = ui.ToneMuted, ui.Insets{}, 11
	d.OnToggle = func(v bool) { p.technicalOpen[id] = v }
	card.Children = append(card.Children, d)
	return card
}

// showFinding is showFinding: the finding's filter with its example packets.
func (p *capturePage) showFinding(index int) {
	if p.report == nil || index >= len(p.report.Findings) {
		return
	}
	f := p.report.Findings[index]
	if f.Filter == "" {
		return
	}
	if len(f.PacketNumbers) > 0 {
		p.packets.pendingNumber = f.PacketNumbers[0]
	}
	p.applyFocusFilter(f.Filter)
}

func (p *capturePage) targetCheckView() ui.Widget {
	target := p.captureTarget(p.selected)
	var c *checkState
	if p.check != nil && p.check.capture == p.selected && p.check.target == target {
		c = p.check
	}
	title := ui.HBox(6, iconGlyph("route", 15, toneColor(ui.ToneAccent)), ui.Text("Check a website or device", 13, ui.WeightBold, ui.ToneText))
	headText := ui.VBox(3, title)
	if target != "" {
		headText.Children = append(headText.Children, para("Following "+target+" through this capture.", 11, ui.ToneMuted))
	}
	headText.Grow = 1
	if p.checkField == nil {
		p.checkField = smallField("example.com or 192.0.2.10")
		p.checkField.Label = "Website or device"
		p.checkField.FixedW = 240
		p.checkField.OnEnter = p.checkTargetFromInput
		p.checkField.SetValue(target)
		p.checkFor = p.selected
	} else if p.checkFor != p.selected {
		p.checkField.SetValue(target)
		p.checkFor = p.selected
	}
	form := ui.HBox(6, p.checkField, smallBtn("Check", "", ui.BtnGhost, p.checkTargetFromInput))
	if target != "" {
		form.Children = append(form.Children, smallBtn("Clear", "", ui.BtnGhost, func() {
			p.checkField.SetValue("")
			p.setCaptureTarget(p.selected, "")
			p.check = nil
			p.renderAnalysis()
			p.layout()
		}))
	}
	head := ui.HBox(12, headText, form)
	head.Wrap, head.Align = true, ui.AlignStart
	box := styled(ui.AxisColumn, 10, func(t ui.Theme) ui.Style {
		return ui.Style{Background: t.Panel2, Border: t.Line, BorderW: 1, Radius: 8, Padding: ui.Sym(12, 14)}
	}, head)
	switch {
	case target == "":
		box.Children = append(box.Children, para("Enter the website or device that has the problem to see, step by step, where it stops: finding its address, reaching it, connecting and its reply.", 11, ui.ToneMuted))
	case c == nil || c.pending:
		box.Children = append(box.Children, para("Checking "+target+"…", 11, ui.ToneMuted))
	case c.err != "":
		box.Children = append(box.Children, para(c.err, 11, ui.ToneBad))
	default:
		res := c.result
		tone := map[string]ui.Tone{"ok": ui.ToneGood, "problem": ui.ToneBad, "warn": ui.ToneWarn}[res.State]
		concl := para(res.Conclusion, 12, ui.ToneText)
		concl.Weight = ui.WeightBold
		if tone != ui.ToneText {
			concl.Tone = tone
		}
		box.Children = append(box.Children, concl)
		var steps []ui.Widget
		for i, st := range res.Steps {
			steps = append(steps, p.checkStep(i, st))
		}
		g := newGrid(4, 8, steps...)
		g.MinCol = 170
		box.Children = append(box.Children, g)
	}
	return box
}

func (p *capturePage) checkStep(index int, st capture.TargetStep) ui.Widget {
	state := st.State
	if _, ok := checkStateText[state]; !ok {
		state = "unknown"
	}
	mark := &ui.Fixed{Node: ui.Node{FixedW: 22, FixedH: 22}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		bg, fg := x.Theme.Line, x.Theme.Muted
		switch state {
		case "ok":
			bg, fg = x.Theme.Good, ui.Hex("#06130c")
		case "fail":
			bg, fg = x.Theme.Bad, ui.Hex("#ffffff")
		case "warn":
			bg, fg = x.Theme.Warn, ui.Hex("#1b1300")
		}
		c.FillRoundRect(r, 11, bg)
		f := x.Theme.SansFont(12, ui.WeightHeavy)
		w := c.MeasureText(f, checkMarks[state]).W
		ui.TextCentered(c, f, fg, r.X+(r.W-w)/2, r, checkMarks[state])
	}}
	stateTone := map[string]ui.Tone{"ok": ui.ToneGood, "fail": ui.ToneBad, "warn": ui.ToneWarn}[state]
	if stateTone == ui.ToneText {
		stateTone = ui.ToneMuted
	}
	lbl := ui.Text(st.Label, 12, ui.WeightBold, ui.ToneText)
	titleRow := ui.HBox(6, lbl, ui.Text(checkStateText[state], 10, ui.WeightBold, stateTone))
	col := ui.VBox(4, titleRow, para(st.Detail, 11, ui.ToneMuted))
	col.Grow = 1
	if st.Filter != "" {
		col.Children = append(col.Children, ui.HBox(0, smallBtn("Show packets", "", ui.BtnGhost, func() {
			if len(st.PacketNumbers) > 0 {
				p.packets.pendingNumber = st.PacketNumbers[0]
			}
			p.applyFocusFilter(st.Filter)
		})))
	}
	row := ui.HBox(8, mark, col)
	row.Align = ui.AlignStart
	return row
}

func (p *capturePage) checkTargetFromInput() {
	if p.checkField == nil {
		return
	}
	p.setCaptureTarget(p.selected, strings.TrimSpace(p.checkField.Value))
	p.check = nil
	p.renderAnalysis()
	p.runTargetCheck()
	p.layout()
}

func (p *capturePage) runTargetCheck() {
	target := p.captureTarget(p.selected)
	if p.selected == "" || target == "" {
		p.check = nil
		return
	}
	stamp := p.stamp() + "|" + target
	if p.check != nil && p.check.stamp == stamp {
		return
	}
	id := p.selected
	p.check = &checkState{capture: id, target: target, stamp: stamp, pending: true}
	Go(p.shell, func() (*capture.TargetCheck, error) {
		var r capture.TargetCheck
		err := p.get("/"+id+"/check?target="+urlQueryEscape(target), &r)
		return &r, err
	}, func(r *capture.TargetCheck, err error) {
		if p.check == nil || p.check.stamp != stamp {
			return
		}
		if err != nil {
			p.check = &checkState{capture: id, target: target, stamp: stamp, err: err.Error()}
		} else {
			p.check = &checkState{capture: id, target: target, stamp: stamp, result: r}
		}
		if p.view == "troubleshooting" && p.selected == id {
			p.renderAnalysis()
			p.layout()
		}
	})
}

// reviewText is the page's reviewText().
func (p *capturePage) reviewText() string {
	r := p.report
	if r == nil {
		return ""
	}
	c := p.selectedInfo()
	name, state := p.selected, "Unknown"
	if c != nil {
		name, state = c.Name, c.State
	}
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	add("Network Toolkit - Packet capture troubleshooting", "Capture: "+name, "State: "+state, "")
	if r.Verdict.Headline != "" {
		add("Result: "+r.Verdict.Headline, r.Verdict.Detail)
	}
	scope := r.Scope
	if scope == "" {
		scope = "All retained packets"
	}
	add(r.Summary, scope, "Packet-list search and display filters do not change this review.", "Retained packets: "+strconv.Itoa(r.PacketCount), fmt.Sprintf("Capture span: %.3f seconds", r.Duration), "")
	if ch := p.check; ch != nil && ch.capture == p.selected && ch.result != nil {
		x := ch.result
		add("Connection check: "+x.Target, x.Conclusion)
		for _, st := range x.Steps {
			text := checkStateText[st.State]
			if text == "" {
				text = st.State
			}
			add("  - " + st.Label + ": " + text + ". " + st.Detail)
		}
		add("")
	}
	for i, f := range r.Findings {
		h := f.Headline
		if h == "" {
			h = f.Title
		}
		add(strconv.Itoa(i+1) + ". " + h)
		if f.Headline != "" && f.Title != "" {
			add("Finding: " + f.Title)
		}
		add("Observed: " + f.Observation)
		if f.Technical != "" {
			add("Technical: " + f.Technical)
		}
		add("What it means: "+f.Meaning, "What to check next:")
		for _, s := range f.NextSteps {
			add("  - " + s)
		}
		if len(f.PacketNumbers) > 0 {
			var nums []string
			for _, n := range f.PacketNumbers {
				nums = append(nums, strconv.FormatUint(n, 10))
			}
			add("Example packet numbers: " + strings.Join(nums, ", "))
		}
		add("")
	}
	add("Limits:")
	for _, s := range r.Limitations {
		add("  - " + s)
	}
	add("", "Captured traffic may include addresses and unencrypted content. Review the recording before sharing it.")
	return strings.Join(out, "\n")
}

func (p *capturePage) saveReview() {
	if p.report == nil {
		return
	}
	text := p.reviewText()
	saveFileDialog(p.shell, "Save troubleshooting report", "Network_Toolkit_Troubleshooting_"+p.selected+".txt", "txt", func(path string) {
		Go(p.shell, func() (struct{}, error) { return struct{}{}, writeFileAtomic(path, []byte(text)) }, func(_ struct{}, err error) {
			if err != nil {
				p.setError(err.Error())
				p.layout()
			}
		})
	})
}

// ---- Conversations, endpoints and statistics ----

var outcomeText = map[string][2]string{
	"worked":   {"Worked", "The connection was accepted."},
	"refused":  {"Refused", "The device answered but would not accept the connection."},
	"no-reply": {"No reply", "Nothing came back to the connection request."},
	"ongoing":  {"Already open", "This connection started before the recording."},
	"replied":  {"Answered", "Traffic went both ways."},
	"one-way":  {"One way", "Traffic was seen in one direction only."},
}

func outcomePill(outcome string) ui.Widget {
	o := outcomeText[outcome]
	l := ui.Text(o[0], 10, ui.WeightBold, ui.ToneText)
	b := &ui.Box{Axis: ui.AxisRow}
	b.Children = []ui.Widget{l}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		col := x.Theme.Muted
		switch outcome {
		case "worked", "replied":
			col = x.Theme.Good
		case "refused":
			col = x.Theme.Bad
		case "no-reply":
			col = x.Theme.Warn
		}
		l.ColorFn = func(*ui.Ctx) ui.Color { return col }
		return ui.Style{Background: col.WithAlpha(0.14), Radius: 999, Padding: ui.Sym(2, 8)}
	}
	b.Tooltip = o[1]
	return ui.HBox(0, b)
}

func who(address, name string) ui.Widget {
	if name == "" {
		return para(address, 11, ui.ToneText)
	}
	return ui.VBox(1, ui.Text(name, 11, ui.WeightBold, ui.ToneText), para(address, 10, ui.ToneMuted))
}

func withHint(main, hint string) ui.Widget {
	if hint == "" {
		return para(main, 11, ui.ToneText)
	}
	return ui.VBox(1, para(main, 11, ui.ToneText), para(hint, 10, ui.ToneMuted))
}

func (p *capturePage) statisticsView() ui.Widget {
	s := p.stats
	zone := zoneLabel()
	switch p.view {
	case "conversations":
		t := newSummaryTable("Result", "Service", "From", "To", "Packets", "Bytes", "Duration", "First seen ("+zone+")", "Last seen ("+zone+")", "Resets", "Repeated payloads", "Actions")
		for _, c := range s.Conversations {
			c := c
			var result ui.Widget
			if _, ok := outcomeText[c.Outcome]; ok {
				result = outcomePill(c.Outcome)
			} else {
				result = para(c.Protocol, 10, ui.ToneMuted)
			}
			var service ui.Widget
			switch {
			case c.Service != "":
				service = withHint(c.Service, fmt.Sprintf("%s port %d", c.Protocol, c.ServicePort))
			case c.ServicePort != 0:
				service = withHint(c.Protocol, fmt.Sprintf("port %d", c.ServicePort))
			default:
				service = withHint(c.Protocol, "")
			}
			start := c.Start
			acts := ui.HBox(4,
				smallBtn("Follow", "", ui.BtnGhost, func() { p.followStream(c.ID) }),
				smallBtn("Filter", "", ui.BtnGhost, func() { p.applyFilter("stream == "+quotedFilter(c.ID), p.search.Value) }))
			t.add(result, service, who(c.A, c.NameA), who(c.B, c.NameB),
				withHint(strconv.Itoa(c.Packets), fmt.Sprintf("%d / %d", c.AToB, c.BToA)),
				para(formatBytes(float64(c.Bytes)), 11, ui.ToneText), para(fmt.Sprintf("%.3f s", c.Duration), 11, ui.ToneText),
				para(packetLocalTime(&start), 11, ui.ToneText), para(packetLocalTime(c.End), 11, ui.ToneText),
				para(strconv.Itoa(c.Resets), 11, ui.ToneText), para(strconv.Itoa(c.Retransmissions), 11, ui.ToneText), acts)
		}
		hint := para("Result: Worked the connection was accepted · Refused the device said no · No reply nothing came back · Already open it started before the recording · Answered / One way for other traffic. Packets shows the total, then each direction. Names come from name lookups seen in this capture. Repeated identical TCP payloads may indicate retransmission or multiple observations within the network stack.", 11, ui.ToneMuted)
		b := ui.VBox(10, t, hint)
		b.Style.Padding = ui.Uniform(14)
		return p.keepScroll("conversations", b)
	case "endpoints":
		t := newSummaryTable("Device", "First seen ("+zone+")", "Last seen ("+zone+")", "Packets", "Sent", "Received", "Bytes", "Actions")
		for _, e := range s.Endpoints {
			e := e
			t.add(who(e.Address, e.Name), para(packetLocalTime(e.Start), 11, ui.ToneText), para(packetLocalTime(e.End), 11, ui.ToneText),
				para(strconv.Itoa(e.Packets), 11, ui.ToneText), para(strconv.Itoa(e.Sent), 11, ui.ToneText), para(strconv.Itoa(e.Received), 11, ui.ToneText),
				para(formatBytes(float64(e.Bytes)), 11, ui.ToneText),
				ui.HBox(0, smallBtn("Filter endpoint", "", ui.BtnGhost, func() { p.applyFilter(endpointFilter(e.Address), p.search.Value) })))
		}
		b := ui.VBox(10, t, para("Names come from name lookups seen in this capture.", 11, ui.ToneMuted))
		b.Style.Padding = ui.Uniform(14)
		return p.keepScroll("endpoints", b)
	}
	type pc struct {
		name  string
		count int
	}
	var list []pc
	total := 0
	for k, v := range s.Protocols {
		list = append(list, pc{k, v})
		total += max(0, v)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].name < list[j].name
	})
	b := ui.VBox(14, p.statisticSummary(s, total))
	t := newSummaryTable("Protocol", "Packets", "Share of displayed packets")
	for _, it := range list {
		share := 0.0
		if total > 0 {
			share = math.Max(0, math.Min(100, float64(it.count)/float64(total)*100))
		}
		color := packetProtocolColor(it.name)
		frac := share / 100
		bar := &ui.Fixed{Node: ui.Node{FixedH: 7, MinW: 80}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
			c.FillRoundRect(r, 3.5, x.Theme.Line)
			c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, 3.5, color)
		}}
		bar.Grow = 1
		shareRow := ui.HBox(8, ui.Text(trimNumber(share, 1)+"%", 11, ui.WeightNormal, ui.ToneText), bar)
		t.add(para(it.name, 11, ui.ToneText), para(groupInt(int64(it.count)), 11, ui.ToneText), shareRow)
	}
	b.Children = append(b.Children, ui.VBox(8, ui.Text("Protocol distribution", 13, ui.WeightBold, ui.ToneText), t))
	b.Style.Padding = ui.Uniform(14)
	return p.keepScroll("statistics", b)
}

// trimNumber is toLocaleString with maximumFractionDigits.
func trimNumber(v float64, digits int) string {
	s := strconv.FormatFloat(v, 'f', digits, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	whole, frac, _ := strings.Cut(s, ".")
	n, _ := strconv.ParseInt(strings.TrimPrefix(whole, "-"), 10, 64)
	out := groupInt(n)
	if strings.HasPrefix(whole, "-") {
		out = "-" + out
	}
	if frac != "" {
		out += "." + frac
	}
	return out
}

// statisticSummary is #packetGraphSummary.
func (p *capturePage) statisticSummary(s *capture.Statistics, total int) ui.Widget {
	measured := s.Duration > 0 && s.Started != nil && s.Finished != nil
	values := map[string]string{
		"packets":  groupInt(int64(total)),
		"bytes":    formatBytes(float64(s.Bytes)),
		"duration": fmt.Sprintf("%.3f s", s.Duration),
		"expert":   groupInt(int64(s.Expert)),
		"average":  "Not measured",
		"traffic":  "Not measured",
	}
	if total > 0 {
		avg := float64(s.Bytes) / float64(total)
		if avg < 1024 {
			values["average"] = trimNumber(avg, 2) + " B"
		} else {
			values["average"] = formatBytes(avg)
		}
	}
	if measured {
		values["traffic"] = trimNumber(float64(s.TimedBytes)*8/s.Duration, 2) + " bit/s"
	}
	var tiles []ui.Widget
	for _, key := range []string{"packets", "bytes", "duration", "expert", "average", "traffic"} {
		key := key
		tile := cardButton([]ui.Widget{ui.Text(values[key], 15, ui.WeightBold, ui.ToneText), para(packetStatisticLabels[key], 10, ui.ToneMuted)}, func() { p.showStatistic(key) }, nil)
		tile.active = func() bool { return p.statFilter == key }
		tile.Tooltip = packetStatisticExplanations[key]
		tiles = append(tiles, tile)
	}
	g := newGrid(6, 8, tiles...)
	g.MinCol = 120
	return g
}

// summaryTable is .packet-summary-table: a header row and rows of cells,
// columns sized by their content and shared out when they do not fit.
type summaryTable struct {
	ui.Node
	heads []*ui.Label
	rows  [][]ui.Widget
	cols  []float64
}

func newSummaryTable(heads ...string) *summaryTable {
	t := &summaryTable{}
	for _, h := range heads {
		l := ui.Text(h, 10, ui.WeightBold, ui.ToneMuted)
		l.Wrap = true
		t.heads = append(t.heads, l)
		t.Children = append(t.Children, l)
	}
	return t
}

func (t *summaryTable) add(cells ...ui.Widget) {
	t.rows = append(t.rows, cells)
	t.Children = append(t.Children, cells...)
}

const cellPadX, cellPadY = 9.0, 7.0

func (t *summaryTable) widths(x *ui.Ctx, w float64) []float64 {
	n := len(t.heads)
	natural := make([]float64, n)
	minimum := make([]float64, n)
	for i, h := range t.heads {
		natural[i] = ui.MeasureOf(x, h, ui.Size{W: math.Inf(1), H: math.Inf(1)}).W
		minimum[i] = math.Min(natural[i], 60)
	}
	for _, row := range t.rows {
		for i, c := range row {
			if i < n {
				natural[i] = math.Max(natural[i], ui.MeasureOf(x, c, ui.Size{W: math.Inf(1), H: math.Inf(1)}).W)
			}
		}
	}
	sum := 0.0
	for i := range natural {
		natural[i] += cellPadX * 2
		minimum[i] += cellPadX * 2
		sum += natural[i]
	}
	if sum <= w {
		extra := (w - sum) / float64(n)
		for i := range natural {
			natural[i] += extra
		}
		return natural
	}
	// Shrink proportionally to what each column has above its minimum.
	over, room := sum-w, 0.0
	for i := range natural {
		room += natural[i] - minimum[i]
	}
	for i := range natural {
		if room > 0 {
			natural[i] -= over * (natural[i] - minimum[i]) / room
		}
		natural[i] = math.Max(natural[i], minimum[i])
	}
	return natural
}

func (t *summaryTable) rowHeight(x *ui.Ctx, cells []ui.Widget) float64 {
	h := 0.0
	for i, c := range cells {
		if i < len(t.cols) {
			h = math.Max(h, ui.MeasureOf(x, c, ui.Size{W: t.cols[i] - cellPadX*2, H: math.Inf(1)}).H)
		}
	}
	return h + cellPadY*2
}

func (t *summaryTable) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 900
	}
	t.cols = t.widths(x, w)
	total := 0.0
	for _, c := range t.cols {
		total += c
	}
	heads := make([]ui.Widget, len(t.heads))
	for i, h := range t.heads {
		heads[i] = h
	}
	h := t.rowHeight(x, heads)
	for _, row := range t.rows {
		h += t.rowHeight(x, row)
	}
	return ui.Size{W: math.Max(w, total), H: h}
}

func (t *summaryTable) Layout(x *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.cols = t.widths(x, r.W)
	y := r.Y
	place := func(cells []ui.Widget) {
		h := t.rowHeight(x, cells)
		px := r.X
		for i, c := range cells {
			if i >= len(t.cols) {
				c.Layout(x, ui.Rect{})
				continue
			}
			cw := t.cols[i] - cellPadX*2
			ch := ui.MeasureOf(x, c, ui.Size{W: cw, H: math.Inf(1)}).H
			c.Layout(x, ui.Rect{X: px + cellPadX, Y: y + cellPadY, W: cw, H: ch})
			px += t.cols[i]
		}
		y += h
	}
	heads := make([]ui.Widget, len(t.heads))
	for i, h := range t.heads {
		heads[i] = h
	}
	place(heads)
	for _, row := range t.rows {
		place(row)
	}
}

func (t *summaryTable) Paint(x *ui.Ctx, c ui.Canvas) {
	r := t.Bounds
	headH := 0.0
	if len(t.heads) > 0 {
		headH = t.heads[0].Bounds.Y - r.Y
		for _, h := range t.heads {
			headH = math.Max(headH, h.Bounds.Bottom()-r.Y+cellPadY)
		}
	}
	c.FillRect(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: headH}, x.Theme.Panel2)
	y := r.Y + headH
	c.FillRect(ui.Rect{X: r.X, Y: y - 1, W: r.W, H: 1}, x.Theme.Line)
	for _, row := range t.rows {
		h := t.rowHeight(x, row)
		y += h
		c.FillRect(ui.Rect{X: r.X, Y: y - 1, W: r.W, H: 1}, x.Theme.Line)
	}
	ui.PaintChildren(x, c, &t.Node)
}

func (t *summaryTable) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- Follow conversation (capture.Stream) ----

func (p *capturePage) followStream(id string) {
	capID := p.selected
	Go(p.shell, func() (*capture.Stream, error) {
		var s capture.Stream
		err := p.get("/"+capID+"/stream?id="+urlQueryEscape(id), &s)
		return &s, err
	}, func(s *capture.Stream, err error) {
		if err != nil {
			p.setError(err.Error())
			p.layout()
			return
		}
		p.showStream(s)
	})
}

// ---- Help (help(filters)) ----

func (p *capturePage) help(filters bool) {
	if p.x == nil {
		return
	}
	body := ui.VBox(8)
	add := func(w ...ui.Widget) { body.Children = append(body.Children, w...) }
	h3 := func(s string) ui.Widget { return ui.Text(s, 13, ui.WeightBold, ui.ToneText) }
	pr := func(s string) ui.Widget { return para(s, 12, ui.ToneText) }
	num := func(items ...string) {
		for i, s := range items {
			l := para(s, 12, ui.ToneText)
			l.Grow = 1
			row := ui.HBox(6, ui.Text(strconv.Itoa(i+1)+".", 12, ui.WeightNormal, ui.ToneMuted), l)
			row.Align = ui.AlignStart
			row.Style.Padding = ui.Insets{Left: 6}
			add(row)
		}
	}
	title := "Packet capture"
	if filters {
		title = "Packet display filters"
		add(pr("Display filters support &&, ||, ! and parentheses. These are the supported fields; this is a focused filter language."))
		for _, s := range []string{
			"Protocols: tcp, udp, ip, ipv6, arp, icmp, icmpv6, dns, dhcp, http, tls, ssh, lldp, cdp.",
			"IP fields: ip.addr, ip.src, ip.dst, ipv6.addr, ipv6.src, ipv6.dst. Address comparisons accept CIDR networks.",
			"Ports: tcp.port, udp.port, tcp.srcport, tcp.dstport, udp.srcport, udp.dstport.",
			"TCP flags: tcp.flags.syn, tcp.flags.ack, tcp.flags.fin, tcp.flags.rst.",
			"Other fields: eth.addr, eth.src, eth.dst, vlan.id, frame.number, frame.len, frame.cap_len, frame.time_relative, frame.time_recorded, frame.severity (error / warn / note / normal), dns.request, dns.response, icmp.error, protocol, info, interface, direction, stream and expert.",
		} {
			add(bullet(s))
		}
		add(pr("Examples:"))
		pre := ui.VBox(2)
		for _, s := range []string{"tcp && ip.addr == 192.0.2.0/24", "dns || arp", "tcp.port == 443 && !tcp.flags.rst", `info contains "example.com"`, "frame.len > 1400"} {
			l := ui.Text(s, 12, ui.WeightNormal, ui.ToneText)
			l.Mono = true
			pre.Children = append(pre.Children, l)
		}
		pre.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.Input, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Uniform(10)}
		}
		add(pre)
	} else {
		add(h3("Find a problem in three steps"))
		num("Say what the problem is, choose the network connection and, if you know it, enter the website or device that fails. Then select Start.",
			"While it records, try the failing website, app or device once. The recording panel shows the time and what to do.",
			"Select Stop and analyse. The result says first whether problems were found, then explains each one in everyday words with what to check next.")
		add(pr("Check a website or device follows one name or address through the recording, step by step: finding its address, reaching it, connecting and its reply. It shows where it stopped. It only reads the recording; nothing is sent."),
			pr("Each finding keeps its exact evidence under Technical details and View example packets. Conversations shows whether each connection worked, was refused or got no reply, with service names and device names learned from name lookups in the recording."),
			pr("Choose Wi-Fi for a wireless connection or Ethernet for a wired connection. Recording normally sees this computer's traffic, not every device on the network."),
			pr("For name-lookup problems, cached answers, the Hosts file or encrypted DNS can explain why ordinary DNS packets are absent. A short recording with no findings does not prove the network is healthy."),
			pr("TLS and SSH contents are encrypted and are not decrypted by this tool. Captures can include addresses and unencrypted content; review them before sharing."),
			glossary(),
			h3("Recording and file details"),
			pr("Live capture uses the Windows Packet Monitor API when available. It creates its own monitoring session and does not install a capture driver. Administrator approval is needed for recording and adapter enumeration."),
			pr("Compatibility file capture uses Windows Packet Monitor and shows decoded packets after Stop. Both directions are required in this mode. Its file is circular. Existing Packet Monitor filters or another active file capture can prevent a new recording."),
			pr("Windows versions without Packet Monitor (Windows Server 2016 and Windows 10 before version 2004) record with Windows network tracing (netsh trace), which is built into Windows and installs nothing. It works like compatibility file capture: packets appear after Stop, and another network trace that is already running prevents a new recording. Stopping can take up to a minute."),
			pr("Only traffic visible to this computer or its selected adapter can be recorded. This does not enable switch mirroring, wireless monitor mode or TLS decryption."),
			pr("Capture duration, memory and packet limits are explicit. Pause display freezes the view while recording continues. Keep filters determine retained packets; display filters only change analysis and filtered export."),
			pr("PCAP and PCAPNG imports support Ethernet, VLAN, raw IP, loopback and Linux cooked frames. Protocol decoding includes IPv4/IPv6, ARP, TCP/UDP, ICMP, DNS, DHCP, HTTP start lines, TLS record headers/SNI, SSH identification, LLDP and CDP. Other link types retain their bytes for export."),
			pr("Captured payload remains in this application session until cleared or the application closes. Three captures are retained; starting or importing another removes the oldest completed capture."))
	}
	var d *ui.Dialog
	closeBtn := ui.NewButton("Close", "", ui.BtnPrimary, func() { d.Close() })
	d = ui.NewDialog(title, body, closeBtn)
	d.Wide = true
	d.Show(p.x)
}

// endpointFilter is the page's data-packet-endpoint filter.
func endpointFilter(value string) string {
	field := "ip.addr"
	if macPattern.MatchString(value) {
		field = "eth.addr"
	} else if strings.Contains(value, ":") {
		field = "ipv6.addr"
	}
	return field + ` == "` + value + `"`
}

var macPattern = regexp.MustCompile(`(?i)^[\da-f]{2}(:[\da-f]{2}){5}$`)

func urlQueryEscape(s string) string { return url.QueryEscape(s) }

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// showStream is follow(): the conversation's payload per direction.
func (p *capturePage) showStream(s *capture.Stream) {
	if p.x == nil {
		return
	}
	body := ui.VBox(10, para(s.Note, 11, ui.ToneMuted))
	var texts []string
	for _, d := range s.Directions {
		info := fmt.Sprintf("%d retained bytes, %d gap markers", d.Bytes, d.Gaps)
		if d.Truncated {
			info += ", output limit reached"
		}
		texts = append(texts, d.Text)
		body.Children = append(body.Children, ui.VBox(4, ui.Text(d.From+" to "+d.To, 13, ui.WeightBold, ui.ToneText), para(info, 11, ui.ToneMuted), newMonoText(d.Text, 220)))
	}
	var dlg *ui.Dialog
	closeBtn := ui.NewButton("Close", "", ui.BtnGhost, func() { dlg.Close() })
	copyBtn := ui.NewButton("Copy conversation", "", ui.BtnPrimary, func() {
		if p.x.Host != nil {
			p.x.Host.SetClipboardText(strings.Join(texts, "\n\n"))
		}
	})
	dlg = ui.NewDialog("Follow conversation", body, closeBtn, copyBtn)
	dlg.Wide = true
	dlg.Show(p.x)
}

// newMonoText is a read-only monospace text box (textarea.packet-stream-text).
func newMonoText(text string, height float64) ui.Widget {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	inner := ui.VBox(0)
	for _, l := range lines {
		lb := ui.Text(l, 11, ui.WeightNormal, ui.ToneText)
		lb.Mono = true
		lb.Wrap = true
		inner.Children = append(inner.Children, lb)
	}
	inner.Style.Padding = ui.Uniform(8)
	sc := ui.NewScroll(inner)
	box := &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	box.Children = []ui.Widget{sc}
	box.FixedH = height
	box.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Input, Border: x.Theme.Border, BorderW: 1, Radius: 8}
	}
	return box
}
