// Package tools holds the native pages outside Terminal, Text Editor and
// Packet capture: Overview, Saved targets, Reports, the diagnostics, Network
// discovery, Wake on LAN, Local network, Network utilities, File Transfer and
// the settings dialogs. Each page replicates its web page (web/index.html and
// the assets it names) and sends the same engine requests.
package tools

import (
	"math"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

// env is what a page of this package holds: the shell, the shared state and
// the last context the window gave a widget (for overlays opened from
// engine answers).
type env struct {
	shell *app.Shell
	app   *appstate.App
	// diagPreview is the Status colors picker's unsaved colour (onPreview).
	diagPreview map[string]string
	// closeEntryDialog closes an open Entry tools or Recorded probes
	// dialog (closeModal in followupDevice and connectDeviceTerminal).
	closeEntryDialog func()
}

var envs = map[*app.Shell]*env{}

// envOf returns the package's view of a window, making it once.
func envOf(s *app.Shell) *env {
	if e := envs[s]; e != nil {
		return e
	}
	e := &env{shell: s, app: appstate.Of(s.Engine, s.Post)}
	envs[s] = e
	e.app.State.OnProblem = func(msg string, isErr bool) {
		if msg == "" {
			return
		}
		kind := ""
		if isErr {
			kind = "error"
		}
		e.toast(msg, kind)
	}
	readTimes := func() {
		var prefs map[string]any
		e.app.State.Get("resultTimePreferences", &prefs)
		setTimePreferences(prefs)
	}
	readTimes()
	e.app.State.Subscribe("resultTimePreferences", readTimes)
	if s.OnSettings == nil {
		s.OnSettings = func() { e.openAppSettings("") }
	}
	if s.OnSearch == nil {
		s.OnSearch = func() { e.openPalette("commands") }
	}
	if s.OnHelp == nil {
		s.OnHelp = func() { e.openPalette("help") }
	}
	e.startUpdates()
	return e
}

// lastCtx is the context of the most recent layout of a page of this
// package (the window's only Ctx), for work that starts outside an event.
var lastCtx *ui.Ctx

// root wraps a page so the package learns the window's Ctx.
type root struct {
	ui.Box
	onLayout func(x *ui.Ctx)
}

func (r *root) Layout(x *ui.Ctx, b ui.Rect) {
	lastCtx = x
	if r.onLayout != nil {
		r.onLayout(x)
	}
	r.Box.Layout(x, b)
}

func pageRoot(children ...ui.Widget) *root {
	r := &root{}
	r.Axis, r.Align = ui.AxisColumn, ui.AlignStretch
	r.Children = children
	r.Grow = 1
	return r
}

// pageScroll scrolls a page's content in the shell's slot (#pageContent
// scrolls with the main area in the web page).
func pageScroll(r *root) ui.Widget {
	s := ui.NewScroll(r)
	s.Grow = 1
	return s
}

// after runs fn on the window thread after d.
func (e *env) after(d time.Duration, fn func()) func() {
	t := time.AfterFunc(d, func() { e.shell.Post(fn) })
	return func() { t.Stop() }
}

// toast is Shell.Toast (toast() in index.html).
func (e *env) toast(message, kind string) { e.shell.Toast(message, kind) }

// viewport is the window width a content width stands for (the web page's
// media queries test the window: sidebar 218 px plus 38 px padding a side).
func viewport(contentW float64) float64 { return contentW + 218 + 76 }

// ---- Grid (display:grid with fr columns) ----

// GridCol is one track: Fr shares the free width, Min is minmax()'s minimum.
type GridCol struct{ Fr, Min float64 }

// Grid lays children out in rows of len(Cols) columns (or, with AutoMin,
// as many columns of at least AutoMin as fit: repeat(auto-fit, minmax(AutoMin, 1fr))).
type Grid struct {
	ui.Node
	Cols    []GridCol
	AutoMin float64
	Gap     float64
	RowGap  float64 // defaults to Gap
	// Responsive changes Cols and Gap by the content width (media queries;
	// see viewport).
	Responsive func(g *Grid, contentW float64)
	// Start keeps each item at its own height (align-items:start).
	Start bool
	cols  []float64
	rows  []float64
}

func (g *Grid) rowGap() float64 {
	if g.RowGap > 0 {
		return g.RowGap
	}
	return g.Gap
}

func (g *Grid) tracks(w float64) []float64 {
	if g.Responsive != nil {
		g.Responsive(g, w)
	}
	cols := g.Cols
	n := len(cols)
	if g.AutoMin > 0 {
		k := 0
		for _, c := range g.Node.Children {
			if ui.Visible(c) {
				k++
			}
		}
		n = k
		if !math.IsInf(w, 0) && !math.IsNaN(w) {
			n = int(math.Max(1, math.Floor((w+g.Gap)/(g.AutoMin+g.Gap))))
		}
		if n < 1 {
			n = 1
		}
		if k > 0 && n > k {
			n = k
		}
		cols = make([]GridCol, n)
		for i := range cols {
			cols[i] = GridCol{Fr: 1, Min: g.AutoMin}
		}
	}
	out := make([]float64, n)
	free := w - g.Gap*float64(n-1)
	frSum := 0.0
	for _, c := range cols {
		frSum += c.Fr
	}
	// Columns whose share is below their minimum take the minimum.
	fixed := make([]bool, n)
	for i, c := range cols {
		if c.Fr == 0 { // a track of known width (auto)
			out[i], fixed[i] = c.Min, true
		}
	}
	for changed := true; changed; {
		changed = false
		rest, fr := free, 0.0
		for i, c := range cols {
			if fixed[i] {
				rest -= out[i]
			} else {
				fr += c.Fr
			}
		}
		for i, c := range cols {
			if fixed[i] || fr == 0 {
				continue
			}
			share := rest * c.Fr / fr
			if share < c.Min {
				out[i], fixed[i], changed = c.Min, true, true
				break
			}
			out[i] = share
		}
	}
	_ = frSum
	return out
}

func (g *Grid) kids() []ui.Widget {
	var out []ui.Widget
	for _, c := range g.Children {
		if ui.Visible(c) {
			out = append(out, c)
		}
	}
	return out
}

func (g *Grid) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 1000
	}
	cols := g.tracks(w)
	kids := g.kids()
	h := 0.0
	for i := 0; i < len(kids); i += len(cols) {
		rowH := 0.0
		for j := 0; j < len(cols) && i+j < len(kids); j++ {
			rowH = math.Max(rowH, ui.MeasureOf(x, kids[i+j], ui.Size{W: cols[j], H: math.Inf(1)}).H)
		}
		if i > 0 {
			h += g.rowGap()
		}
		h += rowH
	}
	return ui.Size{W: w, H: h}
}

func (g *Grid) Layout(x *ui.Ctx, r ui.Rect) {
	g.Bounds = r
	cols := g.tracks(r.W)
	kids := g.kids()
	y := r.Y
	for i := 0; i < len(kids); i += len(cols) {
		rowH := 0.0
		for j := 0; j < len(cols) && i+j < len(kids); j++ {
			rowH = math.Max(rowH, ui.MeasureOf(x, kids[i+j], ui.Size{W: cols[j], H: math.Inf(1)}).H)
		}
		px := r.X
		for j := 0; j < len(cols) && i+j < len(kids); j++ {
			h := rowH
			if g.Start {
				h = ui.MeasureOf(x, kids[i+j], ui.Size{W: cols[j], H: math.Inf(1)}).H
			}
			kids[i+j].Layout(x, ui.Rect{X: px, Y: y, W: cols[j], H: h})
			px += cols[j] + g.Gap
		}
		y += rowH + g.rowGap()
	}
}

func (g *Grid) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &g.Node) }
func (g *Grid) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- Small parts ----

// statusTone is statusClass() of index.html.
func statusTone(s string) string {
	switch strings.ToLower(s) {
	case "completed", "open", "success", "passed", "reachable", "valid", "ok", "responded", "good":
		return "good"
	case "failed", "error", "closed", "invalid", "unreachable":
		return "bad"
	case "running", "queued", "plain":
		// "plain" is a pill without a status class (<span class="pill">).
		return ""
	}
	return "warn"
}

// Pill is .pill: a rounded status label coloured by statusClass.
type Pill struct {
	ui.Node
	Status, Text string
}

func pill(status, text string) *Pill {
	if text == "" {
		text = label(status)
		if status == "" {
			text = "Unknown"
		}
	}
	return &Pill{Status: status, Text: text}
}

func pillFont(x *ui.Ctx) ui.Font { return x.Theme.SansFont(11, ui.WeightSemibold) }

func pillWidth(x *ui.Ctx, status, text string) float64 {
	w := x.Measure(pillFont(x), text).W + 18 + 2
	if status == "running" {
		w += 12
	}
	return math.Ceil(w)
}

func (p *Pill) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	return ui.Size{W: pillWidth(x, p.Status, p.Text), H: 24.5}
}
func (p *Pill) Layout(_ *ui.Ctx, r ui.Rect) { p.Bounds = r }
func (p *Pill) Paint(x *ui.Ctx, c ui.Canvas) {
	r := p.Bounds
	w := pillWidth(x, p.Status, p.Text)
	h := 24.5
	paintPill(x, c, ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: w, H: h}, p.Status, p.Text)
}
func (p *Pill) Event(*ui.Ctx, *ui.Event) bool { return false }

func paintPill(x *ui.Ctx, c ui.Canvas, r ui.Rect, status, text string) {
	t := x.Theme
	bg, border, fg := t.Panel2, t.Border, t.Text
	switch statusTone(status) {
	case "good":
		bg, border, fg = ui.Mix(t.Good, 0.08, t.Panel), ui.Mix(t.Good, 0.24, t.Border), t.Good
	case "warn":
		bg, fg = ui.Mix(t.Warn, 0.08, t.Panel), t.Warn
	case "bad":
		bg, fg = ui.Mix(t.Bad, 0.08, t.Panel), t.Bad
	}
	c.FillRoundRect(r, r.H/2, bg)
	c.StrokeRoundRect(r, r.H/2, 1, border)
	px := r.X + 10
	if status == "running" {
		c.FillRoundRect(ui.Rect{X: px, Y: r.Y + (r.H-6)/2, W: 6, H: 6}, 3, t.Text)
		px += 12
	}
	ui.TextCentered(c, pillFont(x), fg, px, r, text)
}

// emptyState is .empty (with .small): an icon tile, a heading and a line.
func emptyState(icon, title, desc string, small bool) ui.Widget {
	h := ui.Text(title, 14, ui.WeightBold, ui.ToneText)
	p := &ui.Label{Text: desc, Size: 12, Tone: ui.ToneMuted, Wrap: true}
	p.MaxW = 420
	kids := []ui.Widget{}
	if !small {
		tile := &ui.Fixed{Node: ui.Node{FixedW: 48, FixedH: 51}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
			b := ui.Rect{X: r.X, Y: r.Y, W: 48, H: 48}
			c.FillRoundRect(b, 14, x.Theme.Panel2)
			c.StrokeRoundRect(b, 14, 1, x.Theme.Border)
			ui.Icon(c, icon, ui.Rect{X: b.X + 12.5, Y: b.Y + 12.5, W: 23, H: 23}, x.Theme.Faint)
		}}
		kids = append(kids, tile)
	}
	kids = append(kids, h, centred(p))
	b := &ui.Box{Node: ui.Node{Children: kids}, Axis: ui.AxisColumn, Gap: 10, Align: ui.AlignCenter, Justify: ui.AlignCenter}
	b.Style.Padding = ui.Sym(37, 22)
	min := 220.0
	if small {
		b.Style.Padding = ui.Sym(24, 20)
		min = 160
	}
	return withMinH(b, min)
}

// centred draws a wrapped label with each line centred (text-align:center).
type centredLabel struct {
	*ui.Label
}

func centred(l *ui.Label) ui.Widget { return &centredLabel{l} }

func (c *centredLabel) Paint(x *ui.Ctx, cv ui.Canvas) {
	f := x.Theme.SansFont(l0(c.Size), c.Weight)
	if c.Mono {
		f = x.Theme.MonoFont(l0(c.Size), c.Weight)
	}
	lines := wrapLines(x, f, c.Text, c.Bounds.W)
	lh := f.Size * 1.5
	pad := (lh - cv.MeasureText(f, "Ag").H) / 2
	col := c.Tone.Color(x.Theme)
	for i, s := range lines {
		w := cv.MeasureText(f, s).W
		cv.Text(f, col, c.Bounds.X+(c.Bounds.W-w)/2, c.Bounds.Y+float64(i)*lh+pad, s)
	}
}

func l0(v float64) float64 {
	if v == 0 {
		return 13
	}
	return v
}

// wrapLines breaks s at spaces to width w.
func wrapLines(x *ui.Ctx, f ui.Font, s string, w float64) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			try := word
			if line != "" {
				try = line + " " + word
			}
			if line != "" && x.Measure(f, try).W > w {
				out = append(out, line)
				line = word
				continue
			}
			line = try
		}
		out = append(out, line)
	}
	return out
}

// minH gives a widget a minimum height (min-height).
type minH struct {
	ui.Widget
	min float64
}

func withMinH(w ui.Widget, h float64) ui.Widget { return &minH{w, h} }
func (m *minH) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	s := m.Widget.Measure(x, a)
	s.H = math.Max(s.H, m.min)
	return s
}

// card is a panel-coloured box with the theme radius and border.
func card(pad ui.Insets, children ...ui.Widget) *ui.Box {
	b := &ui.Box{Node: ui.Node{Children: children}, Axis: ui.AxisColumn}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius, Padding: pad}
	}
	return b
}

// iconTile is .overview-card-icon: 32 px, accent on accentBg, radius 9.
func iconTile(icon string) *ui.Fixed {
	return &ui.Fixed{Node: ui.Node{FixedW: 32, FixedH: 32}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		c.FillRoundRect(r, 9, x.Theme.AccentBg)
		ui.Icon(c, icon, ui.Rect{X: r.X + 7.5, Y: r.Y + 7.5, W: 17, H: 17}, x.Theme.Accent)
	}}
}

// marginTop adds space above a widget (.mt is 16 px).
func marginTop(w ui.Widget, px float64) *ui.Box {
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{w}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Style.Padding.Top = px
	return b
}
