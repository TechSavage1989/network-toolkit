package tools

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

// ---- Transfer estimate (renderBandwidth / calculateBandwidth) ----

// bandwidthState is state.bandwidth; a number field left empty is "".
type bandwidthState struct {
	Size     any    `json:"size"`
	SizeUnit string `json:"sizeUnit"`
	Rate     any    `json:"rate"`
	RateUnit string `json:"rateUnit"`
	Overhead any    `json:"overhead"`
}

var (
	bandwidthSizeUnits = map[string]float64{"MB": 1e6, "GB": 1e9, "TB": 1e12, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40}
	bandwidthRateUnits = map[string]float64{"Kbps": 1e3, "Mbps": 1e6, "Gbps": 1e9}
)

func (e *env) bandwidth() bandwidthState {
	b := bandwidthState{Size: 1.0, SizeUnit: "GB", Rate: 100.0, RateUnit: "Mbps", Overhead: 0.0}
	e.app.State.Get("bandwidth", &b)
	if _, ok := bandwidthSizeUnits[b.SizeUnit]; !ok {
		b.SizeUnit = "GB"
	}
	if _, ok := bandwidthRateUnits[b.RateUnit]; !ok {
		b.RateUnit = "Mbps"
	}
	return b
}

// fieldNumber is calculateBandwidth's numeric(): "" when empty, else
// Number(value) (NaN when it is not a number).
func fieldNumber(v string) any {
	v = jsTrim(v)
	if v == "" {
		return ""
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

func jsValueText(v any) string {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) {
			return ""
		}
		return jsNumber(n)
	case string:
		return n
	}
	return ""
}

type bandwidthTab struct {
	ui.Box
	e                  *env
	size, rate, ovh    *ui.TextField
	sizeUnit, rateUnit *ui.Select
	result             *ui.Box
}

func unitOptions(units []string) []ui.Option {
	out := make([]ui.Option, len(units))
	for i, u := range units {
		out[i] = ui.Option{Value: u, Text: u}
	}
	return out
}

func newBandwidthTab(e *env) ui.Widget {
	t := &bandwidthTab{e: e}
	t.Axis, t.Align = ui.AxisColumn, ui.AlignStretch
	t.Style.Padding = ui.Insets{Top: 12, Bottom: 12}
	b := e.bandwidth()
	field := func(v any) *ui.TextField {
		f := ui.NewTextField("", func(string) { t.calculate() })
		f.FontSize, f.Height = 12, 32
		f.SetValue(jsValueText(v))
		return f
	}
	t.size, t.rate, t.ovh = field(b.Size), field(b.Rate), field(b.Overhead)
	t.sizeUnit = ui.NewSelect(unitOptions([]string{"MB", "GB", "TB", "MiB", "GiB", "TiB"}), b.SizeUnit, func(string) { t.calculate() })
	t.rateUnit = ui.NewSelect(unitOptions([]string{"Kbps", "Mbps", "Gbps"}), b.RateUnit, func(string) { t.calculate() })
	row := func(a, b ui.Widget) ui.Widget {
		g := &Grid{Cols: []GridCol{{Fr: 1.35}, {Fr: 0.85}}, Gap: 8}
		g.Children = []ui.Widget{a, b}
		return g
	}
	form := ui.VBox(9,
		row(formField("Data size", t.size, ""), formField("Unit", t.sizeUnit, "")),
		row(formField("Link rate", t.rate, ""), formField("Unit", t.rateUnit, "")),
		formField("Estimated capacity unavailable (%)", t.ovh, "Allows for protocol overhead, contention, or other traffic."),
		notice("", "info", "", "This is a calculation, not a speed test. Actual performance depends on the complete path and both devices."),
	)
	form.Align = ui.AlignStretch
	t.result = ui.VBox(0)
	t.result.Align = ui.AlignStretch
	grid := &Grid{AutoMin: 300, Gap: 12, Start: true}
	grid.Children = []ui.Widget{utilPanel("Transfer time estimate", "", iconBox("activity"), form), utilPanel("Estimated duration", "", nil, t.result)}
	t.Children = []ui.Widget{grid}
	t.calculate()
	return t
}

// bandwidthDuration is calculateBandwidth's duration text.
func bandwidthDuration(secs float64) string {
	fl := func(v float64) string { return strconv.FormatFloat(math.Floor(v), 'f', 0, 64) }
	switch {
	case secs < 60:
		return num(secs, 2) + " seconds"
	case secs < 3600:
		return fl(secs/60) + " min " + fl(math.Mod(secs, 60)) + " sec"
	case secs < 86400:
		return fl(secs/3600) + " hr " + fl(math.Mod(secs, 3600)/60) + " min"
	}
	return fl(secs/86400) + " days " + fl(math.Mod(secs, 86400)/3600) + " hr"
}

func (t *bandwidthTab) calculate() {
	b := bandwidthState{Size: fieldNumber(t.size.Value), SizeUnit: t.sizeUnit.Value, Rate: fieldNumber(t.rate.Value), RateUnit: t.rateUnit.Value, Overhead: fieldNumber(t.ovh.Value)}
	stored := b
	for _, p := range []*any{&stored.Size, &stored.Rate, &stored.Overhead} {
		if f, ok := (*p).(float64); ok && math.IsNaN(f) {
			*p = nil // JSON has no NaN; the page saves null
		}
	}
	t.e.app.State.Set("bandwidth", stored)
	defer func() {
		if lastCtx != nil {
			lastCtx.Invalidate()
		}
	}()
	if b.Size == "" || b.Rate == "" || b.Overhead == "" {
		t.result.Children = []ui.Widget{notice("", "info", "", "Enter a data size, link rate, and unavailable capacity percentage to calculate the transfer time.")}
		return
	}
	size, rate, ovh := b.Size.(float64), b.Rate.(float64), b.Overhead.(float64)
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !finite(size) || size < 0 || !finite(rate) || rate <= 0 || !finite(ovh) || ovh < 0 || ovh >= 100 {
		t.result.Children = []ui.Widget{notice("warn", "info", "", "Enter a non-negative size, a positive link rate, and unavailable capacity below 100%.")}
		return
	}
	bytes := size * bandwidthSizeUnits[b.SizeUnit]
	bits := rate * bandwidthRateUnits[b.RateUnit]
	effective := bits * (1 - ovh/100)
	secs := bytes * 8 / effective
	if !finite(bytes) || !finite(bits) || !finite(effective) || !finite(secs) || effective <= 0 {
		t.result.Children = []ui.Widget{notice("warn", "info", "", "These values are outside the supported calculation range. Adjust the data size, link rate, or units.")}
		return
	}
	eyebrow := &ui.Label{Text: "Calculated transfer time", Size: 10, Weight: 650, Upper: true, Spacing: 1.5, Tone: ui.ToneAccent}
	value := &ui.Label{Text: bandwidthDuration(secs), Size: 22, Weight: 650, Mono: true, Tone: ui.ToneAccent, Wrap: true}
	grid := kvGridOf([][2]string{
		{"Data size", num(bytes, 0) + " bytes"}, {"Nominal rate", num(bits/1e6, 2) + " Mbps"},
		{"Effective throughput", num(effective/1e6, 2) + " Mbps"}, {"Effective transfer rate", num(effective/8/1e6, 2) + " MB/s"},
		{"Unavailable capacity", num(ovh, 2) + "%"}, {"Exact estimate", num(secs, 3) + " seconds"},
	})
	t.result.Children = []ui.Widget{eyebrow, marginTop(value, 19), marginTop(grid, 24),
		helpLine("MB, GB, and TB use powers of 1,000. MiB, GiB, and TiB use powers of 1,024. A byte contains 8 bits.")}
}

// ---- MAC formatter (renderMac / parseMacBatch) ----

const macBatchLimit = 5000

var macFormats = [][2]string{{"colon", "Colon separated"}, {"hyphen", "Hyphen separated"}, {"dotted", "Dotted groups"}, {"plain", "Plain hexadecimal"}}

// macCopy is macCopyUnique and the copy format (memory only, as the page).
var macCopy = struct {
	unique bool
	format string
}{format: "colon"}

type macRow struct {
	Order, DuplicateOf           int
	Input, Status, Error         string
	Colon, Hyphen, Dotted, Plain string
	Destination, Administration  string
}

func (r *macRow) format(key string) string {
	switch key {
	case "colon":
		return r.Colon
	case "hyphen":
		return r.Hyphen
	case "dotted":
		return r.Dotted
	case "plain":
		return r.Plain
	}
	return ""
}

var (
	reMacSplit = regexp.MustCompile(`[\r\n,;]+`)
	reMacStrip = regexp.MustCompile(`[:.\-` + jsWS + `]`)
	reMacHex   = regexp.MustCompile(`^[0-9a-fA-F]{12}$`)
)

func groupsOf(s string, n int) []string {
	var out []string
	for i := 0; i+n <= len(s); i += n {
		out = append(out, s[i:i+n])
	}
	return out
}

// parseMacBatch is index.html's parseMacBatch.
func parseMacBatch(value string) (rows []*macRow, total int, overflow bool) {
	var entries []string
	for _, p := range reMacSplit.Split(value, -1) {
		if p = jsTrim(p); p != "" {
			entries = append(entries, p)
		}
	}
	seen := map[string]int{}
	for i, input := range entries {
		if i >= macBatchLimit {
			break
		}
		cleaned := reMacStrip.ReplaceAllString(input, "")
		if !reMacHex.MatchString(cleaned) {
			rows = append(rows, &macRow{Order: i + 1, Input: input, Status: "invalid", Error: "Use exactly 12 hexadecimal digits, with optional colons, hyphens, dots or spaces."})
			continue
		}
		plain := strings.ToUpper(cleaned)
		first, _ := strconv.ParseUint(plain[:2], 16, 8)
		dup := seen[plain]
		if dup == 0 {
			seen[plain] = i + 1
		}
		r := &macRow{Order: i + 1, Input: input, Status: "valid", DuplicateOf: dup, Plain: plain,
			Colon: strings.Join(groupsOf(plain, 2), ":"), Hyphen: strings.Join(groupsOf(plain, 2), "-"),
			Dotted:      strings.ToLower(strings.Join(groupsOf(plain, 4), ".")),
			Destination: "Individual / unicast", Administration: "Universally administered"}
		if first&1 != 0 {
			r.Destination = "Group / multicast"
		}
		if first&2 != 0 {
			r.Administration = "Locally administered"
		}
		rows = append(rows, r)
	}
	return rows, len(entries), len(entries) > macBatchLimit
}

// macFormattedList is macFormattedList.
func macFormattedList(rows []*macRow, format string, unique bool) string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rows {
		if r.Status != "valid" || unique && seen[r.Plain] {
			continue
		}
		seen[r.Plain] = true
		out = append(out, r.format(format))
	}
	return strings.Join(out, "\n")
}

type macTab struct {
	ui.Box
	e        *env
	input    *ui.TextArea
	summary  *ui.Label
	copyBtn  *xbtn
	noticeB  *ui.Box
	result   *ui.Box
	list     *DataList
	rows     []*macRow
	overflow bool
}

func growPanel(head ui.Widget, body ...ui.Widget) *ui.Box {
	p := &ui.Box{Node: ui.Node{Children: append([]ui.Widget{head}, body...)}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	p.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	return p
}

func panelHead(title string, sub *ui.Label, right ui.Widget) *ui.Box {
	titles := ui.VBox(3, ui.Text(title, 16, ui.WeightBold, ui.ToneText), sub)
	titles.Grow = 1
	head := ui.HBox(12, titles)
	if right != nil {
		head.Children = append(head.Children, right)
	}
	head.Align = ui.AlignCenter
	head.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 12), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return head
}

func newMacTab(e *env) ui.Widget {
	t := &macTab{e: e}
	t.Axis, t.Align, t.Gap = ui.AxisRow, ui.AlignStretch, 14
	t.Grow = 1
	t.Style.Padding = ui.Insets{Top: 12, Bottom: 2}

	t.input = ui.NewTextArea("AA:BB:CC:DD:EE:FF\naabb.ccdd.ee00\n00-11-22-33-44-55", func(string) { t.calculate() })
	t.input.Mono = true
	t.input.Grow = 1
	t.input.SetValue(e.app.State.String("macInput", ""))
	clear := smallBtn("Clear", "", "ghost", func() {
		t.input.SetValue("")
		t.calculate()
		if lastCtx != nil {
			lastCtx.Focus(t.input)
		}
	})
	fieldBox := ui.VBox(4, fieldLabel("MAC addresses", 11), t.input,
		hintLine("Enter one address per line, or separate entries with commas or semicolons. Accepts colon, hyphen, dotted, spaced or plain hex formats. Up to "+groupThousands(macBatchLimit)+" entries."))
	fieldBox.Align, fieldBox.Grow = ui.AlignStretch, 1
	body := ui.VBox(9, fieldBox, notice("", "info", "", "Formatting runs locally. Entries keep their original order and duplicates. Invalid entries remain visible with an explanation."))
	body.Align, body.Grow = ui.AlignStretch, 1
	body.Style.Padding = ui.Uniform(12)
	left := growPanel(panelHead("MAC address list", ui.Text("Format one address or a batch", 11, ui.WeightNormal, ui.ToneMuted), clear), body)
	left.FixedW = 310

	t.summary = ui.Text("", 11, ui.WeightNormal, ui.ToneMuted)
	var fmtOpts []ui.Option
	for _, f := range macFormats {
		fmtOpts = append(fmtOpts, ui.Option{Value: f[0], Text: f[1]})
	}
	format := ui.NewSelect(fmtOpts, macCopy.format, func(v string) { macCopy.format = v })
	format.Small = true
	formatField := formField("Copy format", format, "")
	formatField.FixedW = 190
	unique := ui.NewCheckbox("Remove duplicates when copying", macCopy.unique, func(v bool) { macCopy.unique = v })
	unique.Compact = true
	uniqueBox := ui.VBox(0, unique)
	uniqueBox.Style.Padding = ui.Insets{Bottom: 8}
	t.copyBtn = smallBtn("Copy valid list", "copy", "primary", func() {
		if text := macFormattedList(t.rows, macCopy.format, macCopy.unique); text != "" {
			e.copyText(text)
		}
	})
	toolbar := ui.HBox(10, formatField, uniqueBox, t.copyBtn)
	toolbar.Align, toolbar.Wrap = ui.AlignEnd, true
	toolbar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Sym(10, 13), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	t.noticeB = ui.VBox(0)
	t.noticeB.Align = ui.AlignStretch
	t.result = ui.VBox(0)
	t.result.Align = ui.AlignStretch
	t.result.Style.Padding = ui.Insets{Left: 12, Right: 12, Bottom: 12}
	scroll := ui.NewScroll(t.result)
	right := growPanel(panelHead("Formatted addresses", t.summary, nil), toolbar, t.noticeB, scroll)
	right.Grow = 1
	t.list = e.dataList(&ListConfig{
		ID: "utility:mac-batch", View: "utility:mac-batch", Name: "addresses",
		Columns: []ListCol{
			{ID: "order", Name: "#", Type: "number", Value: func(r any) any { return float64(r.(*macRow).Order) }},
			{ID: "input", Name: "Input", Mono: true, MinW: 155, Value: func(r any) any { return r.(*macRow).Input }},
			{ID: "status", Name: "Result", Value: func(r any) any { return r.(*macRow).Status }, Pill: func(r any) (string, string) {
				if r.(*macRow).Status == "invalid" {
					return "invalid", "Invalid"
				}
				return "valid", "Valid"
			}, Notes: func(r any) ([]string, bool) {
				m := r.(*macRow)
				if m.Status == "invalid" {
					return []string{m.Error}, true
				}
				var out []string
				if m.DuplicateOf > 0 {
					out = append(out, "Duplicate of entry "+strconv.Itoa(m.DuplicateOf))
				}
				return append(out, m.Destination, m.Administration), false
			}},
			macFormatCol("colon", "Colon separated"), macFormatCol("hyphen", "Hyphen separated"),
			macFormatCol("dotted", "Dotted groups"), macFormatCol("plain", "Plain hexadecimal"),
			{ID: "tools", Name: "Tools", NoSort: true, Value: func(any) any { return "" }, Button: func(r any) (string, func()) {
				m := r.(*macRow)
				if m.Status != "valid" {
					return "", nil
				}
				return "Wake on LAN", func() { e.useTarget(m.Colon, "wol") }
			}},
		},
		Rows: func() []any {
			out := make([]any, len(t.rows))
			for i, r := range t.rows {
				out[i] = r
			}
			return out
		},
		Search: func(r any) string {
			m := r.(*macRow)
			parts := []string{m.Input, m.Colon, m.Hyphen, m.Dotted, m.Plain, m.Status, m.Error, m.Destination, m.Administration}
			if m.DuplicateOf > 0 {
				parts = append(parts, "duplicate")
			}
			var out []string
			for _, p := range parts {
				if p != "" {
					out = append(out, p)
				}
			}
			return strings.Join(out, " ")
		},
		Status:        func(r any) string { return r.(*macRow).Status },
		StatusOptions: [][2]string{{"all", "All entries"}, {"valid", "Valid entries"}, {"invalid", "Invalid entries"}},
		DefaultSort:   "order", PageSize: 50,
	})
	t.Children = []ui.Widget{left, right}
	t.calculate()
	return t
}

func macFormatCol(key, name string) ListCol {
	return ListCol{ID: key, Name: name, Mono: true, NoWrap: true,
		Value: func(r any) any { return r.(*macRow).format(key) },
		Text: func(r any) string {
			if r.(*macRow).Status != "valid" {
				return "Not available"
			}
			return r.(*macRow).format(key)
		},
		Copy: func(r any) string {
			if r.(*macRow).Status != "valid" {
				return ""
			}
			return r.(*macRow).format(key)
		}}
}

func (t *macTab) calculate() {
	t.e.app.State.Set("macInput", t.input.Value)
	rows, total, overflow := parseMacBatch(t.input.Value)
	t.rows, t.overflow = rows, overflow
	valid, dups := 0, 0
	for _, r := range rows {
		if r.Status == "valid" {
			valid++
			if r.DuplicateOf > 0 {
				dups++
			}
		}
	}
	if total > 0 {
		s := groupThousands(total) + " entries · " + groupThousands(valid) + " valid · " + groupThousands(len(rows)-valid) + " invalid"
		if dups > 0 {
			s += " · " + groupThousands(dups) + " duplicate" + onOff(dups == 1, "", "s")
		}
		t.summary.Text = s
	} else {
		t.summary.Text = "Enter one or more MAC addresses"
	}
	t.copyBtn.Disabled = valid == 0 || overflow
	t.noticeB.Children = nil
	if overflow {
		n := groupThousands(macBatchLimit)
		w := notice("warn", "info", "", "This batch exceeds "+n+" entries. Only the first "+n+" are shown. Reduce the batch before copying a list.")
		box := ui.VBox(0, w)
		box.Align = ui.AlignStretch
		box.Style.Padding = ui.Sym(8, 12)
		t.noticeB.Children = []ui.Widget{box}
	}
	if total == 0 {
		t.result.Children = []ui.Widget{marginTop(emptyState("network", "Enter MAC addresses", "Every valid entry will show common formats. Invalid entries will be identified without removing them.", true), 12)}
	} else {
		t.list.Refresh()
		t.result.Children = []ui.Widget{marginTop(t.list, 10)}
	}
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}
