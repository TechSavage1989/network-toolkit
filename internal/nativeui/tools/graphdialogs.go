package tools

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// The graph's Range… (graph-history.js open) and Curve… (openCompression)
// dialogs.

var reUserTime = regexp.MustCompile(`(?i)^(\d{4})-(\d\d)-(\d\d)[T ](\d{1,2}):(\d\d)(?::(\d\d)(?:\.(\d{1,9}))?)?\s*(AM|PM)?$`)

// gParseUserTime is parseTime(): an ISO timestamp with its offset, or a
// date and time in the configured time zone.
func gParseUserTime(text string) (string, error) {
	text = strings.TrimSpace(text)
	if validInstant(text) {
		return text, nil
	}
	m := reUserTime.FindStringSubmatch(text)
	if m == nil {
		return "", errors.New("Enter a date and time, or an ISO timestamp with its UTC offset.")
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	year, month, day, hour, minute, second := n(1), n(2), n(3), n(4), n(5), n(6)
	if m[8] != "" {
		if hour < 1 || hour > 12 {
			return "", errors.New("Use an hour from 1 through 12 with AM or PM.")
		}
		hour %= 12
		if strings.EqualFold(m[8], "PM") {
			hour += 12
		}
	}
	frac := (m[7] + "000000000")[:9]
	ns, _ := strconv.Atoi(frac)
	loc := time.Local
	switch timeZoneMode {
	case "utc":
		loc = time.UTC
	case "named":
		if timeZone != nil {
			loc = timeZone
		}
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, ns, loc)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day || t.Hour() != hour || t.Minute() != minute || t.Second() != second {
		return "", errors.New("This local time does not exist in the configured timezone.")
	}
	// A wall time that occurs twice (the hour clocks go back) is ambiguous.
	if other := t.Add(time.Hour); other.Hour() == hour && other.Minute() == minute && other.Day() == day {
		return "", errors.New("This local time occurs twice. Enter its ISO timestamp with an explicit UTC offset.")
	}
	if other := t.Add(-time.Hour); other.Hour() == hour && other.Minute() == minute && other.Day() == day {
		return "", errors.New("This local time occurs twice. Enter its ISO timestamp with an explicit UTC offset.")
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z"), nil
}

func (ws *graphWS) openRange() {
	if lastCtx == nil {
		return
	}
	p := ws.rangePref()
	zone := timeZoneLabel()
	durations := [][2]string{{"0", "All retained time"}, {"10000", "10 seconds"}, {"30000", "30 seconds"}, {"60000", "1 minute"}, {"300000", "5 minutes"}, {"900000", "15 minutes"}, {"3600000", "1 hour"}, {"21600000", "6 hours"}, {"86400000", "24 hours"}, {"-1", "Custom duration"}}
	var dopts []ui.Option
	dsel := "-1"
	for _, d := range durations {
		dopts = append(dopts, ui.Option{Value: d[0], Text: d[1]})
		if d[0] == strconv.FormatFloat(p.DurationMs, 'f', -1, 64) {
			dsel = d[0]
		}
	}
	dur := ui.NewSelect(dopts, dsel, nil)
	secs := p.DurationMs / 1000
	if secs == 0 {
		secs = 300
	}
	seconds := monoField("", strconv.FormatFloat(secs, 'f', -1, 64), nil)
	anchor := ui.NewSelect([]ui.Option{{Value: "latest", Text: "Follow latest"}, {Value: "end", Text: "End at a chosen date/time"}, {Value: "range", Text: "Explicit start and end"}}, p.Anchor, nil)
	start := monoField("2026-10-26 14:30:00", p.Start, nil)
	end := monoField("2026-10-26 15:30:00", p.End, nil)
	recent := monoField("", strconv.FormatFloat(p.RecentMs/1000, 'f', -1, 64), nil)
	invert := ui.NewCheckbox("Invert wheel zoom", p.Invert, nil)
	errLbl := &ui.Label{Size: 11, Tone: ui.ToneBad, Wrap: true}
	update := func() {
		a, d := anchor.Value, dur.Value
		seconds.Disabled = d != "-1" || a == "range"
		start.Disabled = a != "range"
		end.Disabled = a == "latest"
		dur.Disabled = a == "range"
	}
	dur.OnChange = func(string) { update() }
	anchor.OnChange = func(string) { update() }
	update()
	note := func(s string) *ui.Label {
		return &ui.Label{Text: s, Size: 11, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5}
	}
	pair := func(a, b ui.Widget) *ui.Box {
		a.Base().Grow, b.Base().Grow = 1, 1
		a.Base().MinW, b.Base().MinW = 0, 0
		r := ui.HBox(12, a, b)
		r.Align = ui.AlignStart
		return r
	}
	field := func(label string, w ui.Widget) *ui.Box {
		b := ui.VBox(5, &ui.Label{Text: label, Size: 11, Tone: ui.ToneText}, w)
		b.Align = ui.AlignStretch
		return b
	}
	body := ui.VBox(12,
		note("Dates without an offset use "+zone+". ISO timestamps with an explicit offset are also accepted. Ambiguous daylight-saving times require an offset."),
		pair(field("Time range", dur), field("Custom duration (seconds)", seconds)),
		pair(field("Position", anchor), field("Start date/time", start)),
		pair(field("End date/time", end), field("Condensed history detail scale (seconds)", recent)),
		invert,
		&ui.Label{Text: "Default: scroll down over a graph to zoom in. Timeline wheel input pans time.", Size: 11, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.6},
		errLbl,
		note("The default 60-second detail setting gives the newest points approximately 10-second Linear spacing, then compresses older history. These display settings do not remove recorded results or change list filters."),
	)
	body.Align = ui.AlignStretch
	var dlg *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	apply := ui.NewButton("Apply", "", ui.BtnPrimary, func() {
		a := anchor.Value
		d, _ := strconv.ParseFloat(dur.Value, 64)
		s, err1 := strconv.ParseFloat(strings.TrimSpace(seconds.Value), 64)
		r, err2 := strconv.ParseFloat(strings.TrimSpace(recent.Value), 64)
		if d == -1 && (err1 != nil || !(s >= 1) || s > 315360000) || err2 != nil || !(r >= 1 && r <= 86400) {
			errLbl.Text = "Choose a valid duration in seconds."
			return
		}
		var st, en string
		var err error
		if a == "range" {
			if st, err = gParseUserTime(start.Value); err != nil {
				errLbl.Text = err.Error()
				return
			}
		}
		if a != "latest" {
			if en, err = gParseUserTime(end.Value); err != nil {
				errLbl.Text = err.Error()
				return
			}
		}
		if st != "" && gCompare(st, en) > 0 {
			errLbl.Text = "The start must not be after the end."
			return
		}
		ms := d
		if d == -1 {
			ms = s * 1000
		}
		ws.setRange(map[string]any{"anchor": a, "start": st, "end": en, "allHistory": a == "latest" && d == 0, "durationMs": ms, "recentMs": r * 1000, "invertWheelZoom": invert.Checked})
		dlg.Close()
		ws.fitAll()
	})
	dlg = ui.NewDialog("Graph time range", body, cancel, apply)
	dlg.Show(lastCtx)
}

// openCurve is the Condensed graph curve dialog: the uncompressed newest
// points and the older-history compression curve.
func (ws *graphWS) openCurve() {
	if lastCtx == nil {
		return
	}
	p := ws.rangePref().Comp
	set := func(c gComp) {
		raw := map[string]any{"count": c.Count, "strength": c.Strength, "curve": c.Curve}
		ws.setRange(map[string]any{"compression": gNormalizeComp(raw)})
		ws.invalidate()
	}
	preview := &gCurvePreview{comp: p}
	status := &ui.Label{Size: 11, Tone: ui.ToneFaint, Wrap: true}
	count := monoField("", strconv.Itoa(int(p.Count)), nil)
	strength := ui.NewSlider(0, 100, math.Round(p.Strength*100), nil)
	onset := ui.NewSlider(0, 100, math.Round(p.Curve*100), nil)
	strength.Tooltip = "Higher values pack older history more tightly"
	onset.Tooltip = "Lower values start compressing early; higher values keep spacing longer before compressing sharply"
	apply := func(c gComp) {
		c = gNormalizeComp(map[string]any{"count": c.Count, "strength": c.Strength, "curve": c.Curve})
		preview.comp = c
		strength.Value, onset.Value = math.Round(c.Strength*100), math.Round(c.Curve*100)
		set(c)
		status.Text = ""
		if s := ws.scope; s != nil && s.proj != nil && s.proj.widthLimited {
			status.Text = "This graph's width shows " + strconv.Itoa(s.proj.limit) + " of " + strconv.Itoa(int(c.Count)) + " uncompressed points."
		}
	}
	count.OnChange = func(v string) {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			c := preview.comp
			c.Count = float64(n)
			apply(c)
		}
	}
	strength.OnChange = func(v float64) { c := preview.comp; c.Strength = v / 100; apply(c) }
	onset.OnChange = func(v float64) { c := preview.comp; c.Curve = v / 100; apply(c) }
	preview.onChange = apply
	preset := func(name string, s, cu float64) *ui.Button {
		b := ui.NewButton(name, "", ui.BtnGhost, func() { c := preview.comp; c.Strength, c.Curve = s, cu; apply(c) })
		b.Small = true
		return b
	}
	reset := ui.NewButton("Reset", "", ui.BtnGhost, func() {
		count.SetValue("12")
		apply(gComp{Count: 12, Strength: .55, Curve: .5})
	})
	reset.Small = true
	field := func(label string, w ui.Widget) *ui.Box {
		b := ui.VBox(5, &ui.Label{Text: label, Size: 11, Tone: ui.ToneText}, w)
		b.Align = ui.AlignStretch
		return b
	}
	count.FixedW = 110
	cb := field("Uncompressed newest points", count)
	cb.Align = ui.AlignStart
	sliders := ui.HBox(12, field("Compression strength", strength), field("Compression onset", onset))
	for _, w := range sliders.Children {
		w.Base().Grow = 1
	}
	presets := ui.HBox(6, preset("Gentle", .2, .6), preset("Balanced", .55, .5), preset("Dense history", .9, .25), reset)
	body := ui.VBox(10, cb, preview, sliders,
		&ui.Label{Text: "Drag the curve handle, or use the sliders. The newest region stays evenly spaced by recorded time; older timestamps use this nonlinear curve.", Size: 11, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.6},
		presets, status)
	body.Align = ui.AlignStretch
	body.MaxW = 500
	var dlg *ui.Dialog
	done := ui.NewButton("Done", "", ui.BtnPrimary, func() { dlg.Close() })
	dlg = ui.NewDialog("Condensed graph curve", body, done)
	dlg.Show(lastCtx)
}

// gCurvePreview is compressionPreview(): the curve with a handle dragged
// sideways for the onset and up or down for the strength.
type gCurvePreview struct {
	ui.Node
	comp     gComp
	onChange func(gComp)
	drag     bool
}

func (p *gCurvePreview) Measure(_ *ui.Ctx, a ui.Size) ui.Size {
	w := math.Min(500, a.W)
	if math.IsInf(w, 1) {
		w = 500
	}
	return ui.Size{W: w, H: w * 148 / 320}
}

func (p *gCurvePreview) Layout(_ *ui.Ctx, r ui.Rect) {
	p.Bounds = r
	p.Focusable, p.Cursor = true, ui.CursorMove
	p.Label = "Compression curve: Left or Right changes onset; Up or Down changes strength"
}

func (p *gCurvePreview) pt(x, y float64) ui.Point {
	s := p.Bounds.W / 320
	return ui.Point{X: p.Bounds.X + x*s, Y: p.Bounds.Y + y*s}
}

func gCurveY(c gComp, age float64) float64 {
	return 20 + 90*(1-math.Exp(-(.5+c.Strength*7.5)*math.Pow(age, .3+c.Curve*3.7)))
}

func (p *gCurvePreview) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	s := p.Bounds.W / 320
	guide := t.Line
	c.StrokePath([][]ui.Point{{p.pt(30, 20), p.pt(30, 110), p.pt(290, 110)}, {p.pt(30, 20), p.pt(290, 20)}}, 1, guide)
	var line []ui.Point
	for i := 0; i <= 64; i++ {
		age := float64(i) / 64
		line = append(line, p.pt(290-260*age, gCurveY(p.comp, age)))
	}
	c.StrokePath([][]ui.Point{line, {p.pt(290, 20), p.pt(315, 20)}}, 2, t.Accent)
	ui.DashedLine(c, p.pt(290, 16), p.pt(290, 115), 1, 4, 3, t.Muted)
	h := .25 + .5*p.comp.Curve
	hc := p.pt(290-260*h, gCurveY(p.comp, h))
	col := t.Accent
	if p.drag || x.Hovered(p) {
		col = col.Brightness(1.1)
	}
	c.FillRoundRect(ui.Rect{X: hc.X - 8*s, Y: hc.Y - 8*s, W: 16 * s, H: 16 * s}, 8*s, col)
	c.StrokeRoundRect(ui.Rect{X: hc.X - 8*s, Y: hc.Y - 8*s, W: 16 * s, H: 16 * s}, 8*s, 2, t.Panel)
	f := t.SansFont(10, ui.WeightNormal)
	a := p.pt(30, 135)
	c.Text(f, t.Muted, a.X, a.Y-9, "Older / compressed")
	b := p.pt(290, 135)
	w := c.MeasureText(f, "Newest / normal").W
	c.Text(f, t.Muted, b.X-w, b.Y-9, "Newest / normal")
	if x.FocusVisible(p) {
		c.StrokeRoundRect(p.Bounds, 4, 2, t.Accent)
	}
}

func (p *gCurvePreview) setFrom(pt ui.Point) {
	s := p.Bounds.W / 320
	lx := (pt.X - p.Bounds.X) / s
	ly := (pt.Y - p.Bounds.Y) / s
	h := math.Max(.25, math.Min(.75, (290-lx)/260))
	c := p.comp
	c.Curve = math.Max(0, math.Min(1, (h-.25)/.5))
	// Solve the strength that puts the handle at the pointer's height.
	f := math.Max(.001, math.Min(.999, (ly-20)/90))
	k := -math.Log(1-f) / math.Pow(h, .3+c.Curve*3.7)
	c.Strength = math.Max(0, math.Min(1, (k-.5)/7.5))
	p.onChange(c)
}

func (p *gCurvePreview) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		x.Focus(p)
		x.Capture(p)
		p.drag = true
		p.setFrom(e.Pos)
		return true
	case ui.MouseMove:
		if p.drag {
			p.setFrom(e.Pos)
		}
		return true
	case ui.MouseUp:
		p.drag = false
		return true
	case ui.KeyDown:
		c := p.comp
		switch e.Key {
		case ui.KeyArrowLeft:
			c.Curve = math.Min(1, c.Curve+.05)
		case ui.KeyArrowRight:
			c.Curve = math.Max(0, c.Curve-.05)
		case ui.KeyArrowUp:
			c.Strength = math.Max(0, c.Strength-.05)
		case ui.KeyArrowDown:
			c.Strength = math.Min(1, c.Strength+.05)
		default:
			return false
		}
		p.onChange(c)
		return true
	}
	return false
}
