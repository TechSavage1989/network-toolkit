package tools

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/speedtest"
)

// Speed test (Diagnose): web/assets/speed-test.js and speed-test.css rebuilt
// with the native controls. The engine measures (internal/speedtest through
// /api/speed-test); this page only starts, stops and shows it. Results live
// in the engine's memory; only the form choices are saved, in the per-window
// speedTest key, and never the other computer's access code.

func init() {
	app.Register("speedtest", app.Page{
		Eyebrow:     "Diagnose",
		Title:       "Speed test",
		Description: "Measure download, upload, latency and jitter to the Internet or to another computer on your network.",
		Diagnostic:  true,
		Build:       func(s *app.Shell) ui.Widget { return newSpeedTestPage(envOf(s)) },
		Leave: func(s *app.Shell) {
			if p := speedPages[s]; p != nil {
				p.stopPolling()
			}
		},
	})
}

var speedPages = map[*app.Shell]*speedTestPage{}

const (
	speedPollRunning = 300 * time.Millisecond
	speedPollIdle    = 2 * time.Second
)

// speedPrefs is prefs() of speed-test.js: the saved form, sanitised.
type speedPrefs struct {
	Mode       string `json:"mode"`
	Streams    int    `json:"streams"`
	Seconds    int    `json:"seconds"`
	Download   bool   `json:"download"`
	Upload     bool   `json:"upload"`
	LanHost    string `json:"lanHost"`
	LanPort    int    `json:"lanPort"`
	ServerPort int    `json:"serverPort"`
}

var reNonDigit = regexp.MustCompile(`\D`)

// speedCode is the access code as the page keeps it: digits only, at most six.
func speedCode(v string) string {
	v = reNonDigit.ReplaceAllString(v, "")
	if len(v) > 6 {
		v = v[:6]
	}
	return v
}

func (e *env) speedPrefs() speedPrefs {
	var s map[string]any
	e.app.State.Get("speedTest", &s)
	integer := func(key string, lo, hi, def int) int {
		f, ok := s[key].(float64)
		if !ok || f != math.Trunc(f) || f < float64(lo) || f > float64(hi) {
			return def
		}
		return int(f)
	}
	p := speedPrefs{Mode: "internet", Streams: integer("streams", 1, 16, 4), Seconds: integer("seconds", 3, 30, 10),
		Download: s["download"] != false, Upload: s["upload"] != false,
		LanPort: integer("lanPort", 1, 65535, speedtest.DefaultLANPort), ServerPort: integer("serverPort", 1, 65535, speedtest.DefaultLANPort)}
	if s["mode"] == "lan" {
		p.Mode = "lan"
	}
	if h, ok := s["lanHost"].(string); ok {
		if r := []rune(h); len(r) > 253 {
			h = string(r[:253])
		}
		p.LanHost = h
	}
	return p
}

// speedStatus is the engine's speedTestStatus (speed_test_tool.go).
type speedStatus struct {
	Run *struct {
		ID       string              `json:"id"`
		Kind     string              `json:"kind"`
		Status   string              `json:"status"`
		Error    string              `json:"error"`
		Progress *speedtest.Progress `json:"progress"`
		Result   *speedtest.Result   `json:"result"`
	} `json:"run"`
	History   []speedtest.Result      `json:"history"`
	Server    *speedtest.ServerStatus `json:"server"`
	Addresses []string                `json:"addresses"`
}

type speedTestPage struct {
	ui.Box
	e    *env
	mode string
	// status is the last engine answer; nil before the first.
	status *speedStatus
	busy   bool
	err    string
	// lanCode is the access code typed this session (memory only).
	lanCode string
	// request numbers polls so a late answer never replaces a newer one.
	request    int
	stop       func()
	polling    bool
	fingerprint string

	seconds, streams, host, port, code, serverPort *ui.TextField
	download, upload                               *ui.Checkbox
	estimate                                       *ui.Label
}

func newSpeedTestPage(e *env) ui.Widget {
	p := &speedTestPage{e: e}
	speedPages[e.shell] = p
	p.Axis, p.Align = ui.AxisColumn, ui.AlignStretch
	f := e.speedPrefs()
	p.mode = f.Mode
	number := func(v int, enter func()) *ui.TextField {
		t := ui.NewTextField("", func(string) { p.changed() })
		t.SetValue(strconv.Itoa(v))
		t.OnEnter = enter
		return t
	}
	p.seconds = number(f.Seconds, p.start)
	p.seconds.Label = "Seconds each way"
	p.streams = number(f.Streams, p.start)
	p.streams.Label = "Connections"
	p.port = number(f.LanPort, p.start)
	p.port.Label = "Port"
	p.serverPort = number(f.ServerPort, p.startServer)
	p.serverPort.Label = "Port"
	p.host = ui.NewTextField("192.0.2.20", func(string) { p.changed() })
	p.host.Mono = true
	p.host.SetValue(f.LanHost)
	p.host.Label = "Other computer"
	p.host.OnEnter = p.start
	p.code = ui.NewTextField("000000", nil)
	p.code.Mono, p.code.Label = true, "Access code"
	p.code.OnChange = func(v string) {
		p.lanCode = speedCode(v)
		if v != p.lanCode {
			p.code.SetValue(p.lanCode)
		}
	}
	p.code.OnEnter = p.start
	p.download = ui.NewCheckbox("Download", f.Download, func(bool) { p.changed() })
	p.upload = ui.NewCheckbox("Upload", f.Upload, func(bool) { p.changed() })
	p.estimate = helpLine("")
	e.app.State.Subscribe("speedTest", p.stateChanged)
	r := pageRoot(p)
	r.onLayout = func(*ui.Ctx) {
		if !p.polling && p.shown() {
			p.poll()
		}
	}
	p.paint(true)
	return pageScroll(r)
}

// stateChanged applies a form that arrived from elsewhere (the saved state
// loading after the page was built, or another window). The page's own
// saves change nothing here.
func (p *speedTestPage) stateChanged() {
	f := p.e.speedPrefs()
	if f == p.readForm() {
		return
	}
	p.mode = f.Mode
	p.seconds.SetValue(strconv.Itoa(f.Seconds))
	p.streams.SetValue(strconv.Itoa(f.Streams))
	p.port.SetValue(strconv.Itoa(f.LanPort))
	p.serverPort.SetValue(strconv.Itoa(f.ServerPort))
	p.host.SetValue(f.LanHost)
	p.download.Checked, p.upload.Checked = f.Download, f.Upload
	p.paint(true)
}

func (p *speedTestPage) shown() bool { return p.e.shell.Active == "speedtest" }

func (p *speedTestPage) invalidate() {
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func (p *speedTestPage) running() bool {
	return p.status != nil && p.status.Run != nil && p.status.Run.Status == "running"
}

func (p *speedTestPage) stopPolling() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.polling = false
	p.request++
}

// poll reads the engine's state, paints it and schedules the next read.
func (p *speedTestPage) poll() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	if !p.shown() {
		p.polling = false
		return
	}
	p.polling = true
	p.request++
	request := p.request
	app.Go(p.e.shell, func() (*speedStatus, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var s speedStatus
		err := p.e.app.Engine.Get(ctx, "/api/speed-test", &s)
		return &s, err
	}, func(s *speedStatus, err error) {
		if request != p.request || !p.shown() {
			return
		}
		if err != nil {
			p.err = err.Error()
			if p.err == "" {
				p.err = "The speed test is unavailable."
			}
		} else {
			p.status, p.err = s, ""
		}
		p.paint(false)
		p.schedule()
	})
}

func (p *speedTestPage) schedule() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	if !p.shown() {
		p.polling = false
		return
	}
	d := speedPollIdle * 3
	if p.running() {
		d = speedPollRunning
	} else if p.status != nil && p.status.Server != nil {
		d = speedPollIdle
	}
	p.polling = true
	p.stop = p.e.after(d, p.poll)
}

// act posts an action; the answer is the new state (act in speed-test.js).
func (p *speedTestPage) act(path string, payload map[string]any, ok string) {
	if p.busy {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	p.busy = true
	p.paint(false)
	app.Go(p.e.shell, func() (*speedStatus, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var s speedStatus
		err := p.e.app.Engine.Post(ctx, "/api/speed-test"+path, payload, &s)
		return &s, err
	}, func(s *speedStatus, err error) {
		p.busy = false
		if err != nil {
			msg := err.Error()
			if msg == "" {
				msg = "The speed test request failed."
			}
			p.e.toast(msg, "error")
		} else {
			p.status, p.err = s, ""
			if ok != "" {
				p.e.toast(ok, "success")
			}
		}
		p.paint(false)
		p.schedule()
	})
}

func fieldInt(f *ui.TextField) (int, bool) {
	v := jsTrim(f.Value)
	n, err := strconv.ParseFloat(v, 64)
	if v == "" || err != nil || n != math.Trunc(n) || math.Abs(n) > 1e9 {
		return 0, false
	}
	return int(n), true
}

// readForm is readForm in speed-test.js.
func (p *speedTestPage) readForm() speedPrefs {
	out := p.e.speedPrefs()
	out.Mode = p.mode
	if n, ok := fieldInt(p.streams); ok {
		out.Streams = min(16, max(1, n))
	}
	if n, ok := fieldInt(p.seconds); ok {
		out.Seconds = min(30, max(3, n))
	}
	out.Download, out.Upload = p.download.Checked, p.upload.Checked
	out.LanHost = jsTrim(p.host.Value)
	if n, ok := fieldInt(p.port); ok {
		out.LanPort = n
	}
	if n, ok := fieldInt(p.serverPort); ok {
		out.ServerPort = n
	}
	return out
}

// keep saves the form without the access code.
func (p *speedTestPage) keep(f speedPrefs) { p.e.app.State.Set("speedTest", f) }

// changed is onChange: save the form and update the estimate. It never
// rebuilds the form, so a click right after typing lands on its button.
func (p *speedTestPage) changed() {
	f := p.readForm()
	p.keep(f)
	p.estimate.Text = speedHelpText(f)
	p.invalidate()
}

func (p *speedTestPage) focus(w ui.Widget) {
	if lastCtx != nil {
		lastCtx.Focus(w)
	}
}

func (p *speedTestPage) start() {
	if p.running() || p.busy {
		return
	}
	f := p.readForm()
	if !f.Download && !f.Upload {
		p.e.toast("Choose download, upload or both.", "error")
		return
	}
	payload := map[string]any{"kind": p.mode, "streams": f.Streams, "seconds": f.Seconds, "download": f.Download, "upload": f.Upload}
	if p.mode == "lan" {
		if f.LanHost == "" {
			p.e.toast("Enter the address of the computer running the LAN speed test server.", "error")
			p.focus(p.host)
			return
		}
		if len(p.lanCode) != 6 {
			p.e.toast("Enter the six digit access code shown on the other computer.", "error")
			p.focus(p.code)
			return
		}
		if f.LanPort < 1 || f.LanPort > 65535 {
			p.e.toast("Choose a port from 1 to 65535.", "error")
			return
		}
		payload["host"], payload["port"], payload["code"] = f.LanHost, f.LanPort, p.lanCode
	}
	p.keep(f)
	p.act("/start", payload, "")
}

func (p *speedTestPage) startServer() {
	if p.busy || (p.status != nil && p.status.Server != nil) {
		return
	}
	f := p.readForm()
	if f.ServerPort < 1 || f.ServerPort > 65535 {
		p.e.toast("Choose a port from 1 to 65535.", "error")
		return
	}
	p.keep(f)
	p.act("/server/start", map[string]any{"port": f.ServerPort}, "LAN speed test server started.")
}

func (p *speedTestPage) setMode(mode string) {
	if p.running() || mode == p.mode {
		return
	}
	p.mode = mode
	f := p.readForm()
	p.keep(f)
	p.paint(true)
}

// ---- formatting (mbps, ms, bytes in speed-test.js) ----

// toFixed is Number.prototype.toFixed for the page's values: the exact
// value rounded, an exact half rounded up (FormatFloat rounds it to even).
func toFixed(v float64, d int) string {
	x := new(big.Float).SetPrec(256).SetFloat64(v)
	x.Mul(x, new(big.Float).SetPrec(256).SetFloat64(math.Pow(10, float64(d))))
	whole, _ := x.Int(nil)
	frac := new(big.Float).SetPrec(256).Sub(x, new(big.Float).SetPrec(256).SetInt(whole))
	if v > 0 && frac.Cmp(big.NewFloat(0.5)) == 0 {
		return strconv.FormatFloat(v+math.Pow(10, -float64(d))/4, 'f', d, 64)
	}
	return strconv.FormatFloat(v, 'f', d, 64)
}

func speedMbps(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return "—"
	}
	switch {
	case v >= 1000:
		d := 2
		if v >= 10000 {
			d = 1
		}
		return toFixed(v/1000, d) + " Gbps"
	case v >= 100:
		return toFixed(v, 0) + " Mbps"
	case v >= 10:
		return toFixed(v, 1) + " Mbps"
	}
	return toFixed(v, 2) + " Mbps"
}

func speedMs(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return "—"
	}
	switch {
	case v < 0.01:
		return "<0.01 ms"
	case v >= 100:
		return toFixed(v, 0) + " ms"
	case v >= 1:
		return toFixed(v, 1) + " ms"
	}
	return toFixed(v, 2) + " ms"
}

func speedBytes(v float64) string {
	if math.IsNaN(v) || v <= 0 {
		return "0 MB"
	}
	if v >= 1e9 {
		return toFixed(v/1e9, 2) + " GB"
	}
	return toFixed(v/1e6, 1) + " MB"
}

// speedHelpText is the Internet form's help line with the data estimate.
func speedHelpText(f speedPrefs) string {
	return "The test moves real data: about " + speedEstimateText(f) + " on a 100 Mbps connection, more on faster ones. Results depend on Wi-Fi, other traffic, VPNs and the path to Cloudflare."
}

func speedEstimateText(f speedPrefs) string {
	dirs := 0
	if f.Download {
		dirs++
	}
	if f.Upload {
		dirs++
	}
	mb := 100.0 / 8 * float64(f.Seconds) * float64(dirs)
	if mb >= 1000 {
		return toFixed(mb/1000, 1) + " GB"
	}
	return toFixed(math.Round(mb), 0) + " MB"
}

func speedCount(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func speedKindName(kind string) string {
	if kind == "lan" {
		return "LAN"
	}
	return "Internet"
}

// speedSummary is summaryText: the copied result.
func speedSummary(r *speedtest.Result) string {
	lines := []string{"Network Toolkit speed test (" + speedKindName(r.Kind) + ")", dateTime(r.Finished)}
	if r.Server != "" {
		lines = append(lines, "Server: "+r.Server)
	}
	lines = append(lines, "Download: "+speedMbps(r.DownloadMbps), "Upload: "+speedMbps(r.UploadMbps), "Latency: "+speedMs(r.LatencyMs)+" (jitter "+speedMs(r.JitterMs)+")")
	if r.DownloadLatencyMs > 0 {
		lines = append(lines, "Latency while downloading: "+speedMs(r.DownloadLatencyMs))
	}
	if r.UploadLatencyMs > 0 {
		lines = append(lines, "Latency while uploading: "+speedMs(r.UploadLatencyMs))
	}
	if r.Streams > 0 {
		lines = append(lines, "Connections: "+strconv.Itoa(r.Streams)+", "+jsNumber(r.DurationSeconds)+" s each way")
	}
	out := lines[:0]
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

var speedPhases = map[string]string{"connecting": "Connecting", "latency": "Measuring latency", "download": "Measuring download", "upload": "Measuring upload"}

// ---- painting ----

// paint rebuilds the page from the state, as paint() in speed-test.js
// rewrites #speedTestRoot. The form's fields are kept, with their text and
// focus. Nothing changes when the state did not.
func (p *speedTestPage) paint(force bool) {
	running := p.running()
	key, _ := json.Marshal([]any{p.status, p.mode, p.busy, p.err})
	if !force && string(key) == p.fingerprint {
		return
	}
	p.fingerprint = string(key)
	for _, w := range []*ui.TextField{p.seconds, p.streams, p.host, p.port, p.code} {
		w.Disabled = running
	}
	p.seconds.Disabled = running || p.busy
	p.streams.Disabled = running || p.busy
	p.download.Disabled, p.upload.Disabled = running || p.busy, running || p.busy
	p.serverPort.Disabled = p.busy
	p.estimate.Text = speedHelpText(p.readForm())

	var kids []ui.Widget
	if p.err != "" {
		kids = append(kids, marginBottom(notice("bad", "alert", "", p.err), 16))
	}
	kids = append(kids, p.tabs(running))
	var run *speedRun
	if s := p.status; s != nil && s.Run != nil && (running || s.Run.Kind == p.mode) {
		run = &speedRun{Kind: s.Run.Kind, Status: s.Run.Status, Error: s.Run.Error, Progress: s.Run.Progress, Result: s.Run.Result}
	}
	if p.mode == "internet" {
		kids = append(kids, speedPanel("Internet speed", "Measures your connection to the Internet through Cloudflare's public speed test service (speed.cloudflare.com).", iconBox("globe"),
			ui.VBox(14, p.options(running, "Start Internet test"), p.estimate)))
	} else {
		kids = append(kids, p.lanPanels(running))
	}
	// Result
	title := "Result"
	if run != nil {
		title = speedKindName(run.Kind) + " result"
	}
	var actions []ui.Widget
	if run != nil && run.Result != nil && !running && run.Status == "completed" {
		r := run.Result
		b := ui.NewButton("Copy result", "copy", ui.BtnDefault, func() { p.copyResult(r) })
		b.Small = true
		actions = append(actions, b)
	}
	kids = append(kids, marginTop(speedPanel(title, "", nil, resultView(run), actions...), 16))
	// History
	var hist []ui.Widget
	var history []speedtest.Result
	if p.status != nil {
		history = p.status.History
	}
	if len(history) > 0 {
		b := ui.NewButton("Clear", "trash", ui.BtnGhost, func() { p.act("/history/clear", nil, "") })
		b.Small, b.Disabled = true, p.busy
		hist = append(hist, b)
	}
	kids = append(kids, marginTop(speedPanel("History", "This session only", nil, historyView(history), hist...), 16))
	p.Children = kids
	p.invalidate()
}

func (p *speedTestPage) copyResult(r *speedtest.Result) {
	if lastCtx != nil && lastCtx.Host != nil && lastCtx.Host.SetClipboardText(speedSummary(r)) {
		p.e.toast("Result copied.", "success")
		return
	}
	p.e.toast("The result could not be copied.", "error")
}

type speedRun struct {
	Kind, Status, Error string
	Progress            *speedtest.Progress
	Result              *speedtest.Result
}

// tabs is .tabs with the Internet and LAN tabs (margin-bottom 15 px).
func (p *speedTestPage) tabs(running bool) ui.Widget {
	row := ui.HBox(3)
	for _, t := range [][3]string{{"internet", "Internet", "globe"}, {"lan", "LAN", "network"}} {
		id := t[0]
		b := newXbtn(t[1], t[2], "tab", 11, 11, 29, func() { p.setMode(id) })
		b.Selected, b.Disabled, b.Gap = p.mode == id, running, 7
		b.ID = "speed-mode-" + id
		row.Children = append(row.Children, b)
	}
	row.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Padding: ui.Insets{Bottom: 9}, Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	return marginBottom(row, 15)
}

// speedPanel is .panel with .panel-head (title, sub and an icon or action
// at the right, aligned to the top) over an 18 px .panel-body.
func speedPanel(title, sub string, icon ui.Widget, body ui.Widget, actions ...ui.Widget) *ui.Box {
	titles := ui.VBox(3, ui.Text(title, 16, ui.WeightBold, ui.ToneText))
	titles.Align = ui.AlignStretch
	if sub != "" {
		titles.Children = append(titles.Children, &ui.Label{Text: sub, Size: 11, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.45})
	}
	var right []ui.Widget
	if icon != nil {
		right = append(right, icon)
	}
	right = append(right, actions...)
	head := &speedHead{titles: titles, right: right}
	head.Children = append([]ui.Widget{titles}, right...)
	wrap := &ui.Box{Node: ui.Node{Children: []ui.Widget{body}, Grow: 1}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Uniform(18)}}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{head, wrap}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius}
	}
	return b
}

// speedHead is the Speed test's .panel-head (align-items:flex-start, no
// wrapping): the titles take the width the icon or actions leave, so a
// long sub-title wraps instead of being cut.
type speedHead struct {
	ui.Node
	titles *ui.Box
	right  []ui.Widget
}

const speedHeadPadV, speedHeadPadH, speedHeadGap = 16.0, 18.0, 12.0

func (h *speedHead) sizes(x *ui.Ctx, w float64) (tw float64, ts ui.Size, rs []ui.Size) {
	inner := w - 2*speedHeadPadH
	used := 0.0
	for _, r := range h.right {
		s := ui.MeasureOf(x, r, ui.Size{W: inner, H: math.Inf(1)})
		rs = append(rs, s)
		used += s.W + speedHeadGap
	}
	tw = math.Max(0, inner-used)
	ts = ui.MeasureOf(x, h.titles, ui.Size{W: tw, H: math.Inf(1)})
	return
}

func (h *speedHead) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	_, ts, rs := h.sizes(x, a.W)
	ht := ts.H
	for _, r := range rs {
		ht = math.Max(ht, r.H)
	}
	return ui.Size{W: a.W, H: ht + 2*speedHeadPadV + 1}
}

func (h *speedHead) Layout(x *ui.Ctx, r ui.Rect) {
	h.Bounds = r
	tw, ts, rs := h.sizes(x, r.W)
	h.titles.Layout(x, ui.Rect{X: r.X + speedHeadPadH, Y: r.Y + speedHeadPadV, W: tw, H: ts.H})
	px := r.X + speedHeadPadH + tw + speedHeadGap
	for i, w := range h.right {
		w.Layout(x, ui.Rect{X: px, Y: r.Y + speedHeadPadV, W: rs[i].W, H: rs[i].H})
		px += rs[i].W + speedHeadGap
	}
}

func (h *speedHead) Paint(x *ui.Ctx, c ui.Canvas) {
	c.FillRect(ui.Rect{X: h.Bounds.X, Y: h.Bounds.Bottom() - 1, W: h.Bounds.W, H: 1}, x.Theme.Line)
	ui.PaintChildren(x, c, &h.Node)
}

func (h *speedHead) Event(*ui.Ctx, *ui.Event) bool { return false }

func speedField(label string, w ui.Widget, width float64) ui.Widget {
	b := ui.VBox(6, fieldLabel(label, 11), w)
	b.Align = ui.AlignStretch
	if width > 0 {
		b.FixedW = width
	}
	return b
}

// options is .speed-options: seconds, connections, the directions and the
// run button pushed to the right, wrapping when narrow.
func (p *speedTestPage) options(running bool, label string) ui.Widget {
	dirs := ui.HBox(14, p.download, p.upload)
	dirs.Align = ui.AlignCenter
	dirs.Style.Padding.Right = 4
	measure := ui.VBox(6, fieldLabel("Measure", 11), withMinH(dirs, 38))
	var run ui.Widget
	if running {
		b := ui.NewButton("Stop test", "stop", ui.BtnDanger, func() { p.act("/stop", nil, "") })
		b.Disabled, b.ID = p.busy, "speed-stop"
		run = b
	} else {
		b := ui.NewButton(label, "play", ui.BtnPrimary, p.start)
		b.Disabled, b.ID = p.busy, "speed-start"
		run = b
	}
	return &speedFlow{Node: ui.Node{Children: []ui.Widget{speedField("Seconds each way", p.seconds, 130), speedField("Connections", p.streams, 130), measure, run}}, GapX: 16, GapY: 12}
}

// lanPanels is .speed-lan-grid: the client form and the server, side by
// side (1.25fr / 1fr) until the window is 1180 px or narrower.
func (p *speedTestPage) lanPanels(running bool) ui.Widget {
	form := ui.VBox(9,
		speedFormRow(speedField("Other computer", p.host, 0), speedField("Port", p.port, 120), speedField("Access code", p.code, 120)),
		p.options(running, "Start LAN test"),
		helpLine("Download is data sent from the other computer to this one; upload is the reverse. Both computers need Network Toolkit; no other program is installed."),
	)
	form.Align = ui.AlignStretch
	var server *speedtest.ServerStatus
	var addrs []string
	if p.status != nil {
		server, addrs = p.status.Server, p.status.Addresses
	}
	g := &Grid{Cols: []GridCol{{Fr: 1.25}, {Fr: 1}}, Gap: 15, Start: true}
	g.Responsive = func(g *Grid, w float64) {
		g.Cols = []GridCol{{Fr: 1.25}, {Fr: 1}}
		if viewport(w) <= 1180 {
			g.Cols = []GridCol{{Fr: 1}}
		}
	}
	g.Children = []ui.Widget{
		speedPanel("Test to another computer", "Measures the network between this computer and another one running Network Toolkit's LAN speed test server.", iconBox("network"), form),
		speedPanel("Let other computers test to this one", "LAN speed test server", iconBox("server"), p.serverView(server, addrs)),
	}
	return g
}

// speedFormRow is .form-row: the first field takes the free width.
func speedFormRow(first ui.Widget, rest ...ui.Widget) ui.Widget {
	b := ui.HBox(8, append([]ui.Widget{first}, rest...)...)
	first.Base().Grow, first.Base().Shrink = 1, true
	b.Align = ui.AlignEnd
	return b
}

func (p *speedTestPage) serverView(server *speedtest.ServerStatus, addresses []string) ui.Widget {
	if server == nil {
		start := ui.NewButton("Start server", "server", ui.BtnDefault, p.startServer)
		start.Disabled, start.ID = p.busy, "speed-server-start"
		row := ui.HBox(8, speedField("Port", p.serverPort, 120), start)
		row.Align = ui.AlignEnd
		return ui.VBox(16, &ui.Label{Text: "Start the server here, then run the LAN test from Network Toolkit on another computer. Windows may ask whether this app may accept connections on your network.", Size: 12, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5}, row)
	}
	addrs := server.Addresses
	if len(addrs) == 0 {
		addrs = addresses
	}
	addrText := "No network address found"
	if len(addrs) > 0 {
		addrText = strings.Join(addrs, "\n")
	}
	code := &ui.Label{Text: server.Code, Size: 22, Weight: ui.WeightBold, Mono: true, Tone: ui.ToneAccent, Spacing: 4}
	code.ID = "speed-code"
	cells := &Grid{Cols: repeatCols(2), Gap: 0, Start: false}
	cells.Children = []ui.Widget{speedDataItem("Access code", code), speedDataItem("This computer's addresses", &ui.Label{Text: addrText, Size: 11, Mono: true, Tone: ui.ToneText, Wrap: true, LineHeight: 1.45})}
	stop := ui.NewButton("Stop server", "stop", ui.BtnDanger, func() { p.act("/server/stop", nil, "LAN speed test server stopped.") })
	stop.Disabled, stop.ID = p.busy, "speed-server-stop"
	activity := "Waiting for a test"
	if server.Active > 0 {
		activity = speedCount(server.Active, "connection") + " now"
	}
	wait := &ui.Label{Text: activity, Size: 12, Tone: ui.ToneMuted, Wrap: true}
	wait.Grow, wait.Shrink = 1, true
	row := ui.HBox(6, stop, wait)
	row.Align = ui.AlignCenter
	kids := []ui.Widget{notice("info", "server", "", "Server running on port "+strconv.Itoa(server.Port)+". On the other computer, enter one of the addresses below, this port and the access code."), marginTop(speedDataGrid(cells), 16), row}
	if len(server.Events) > 0 {
		events := server.Events
		if len(events) > 8 {
			events = events[:8]
		}
		list := ui.VBox(0)
		list.Align = ui.AlignStretch
		for i, ev := range events {
			what := ""
			if ev.Refused != "" {
				what = "Refused: " + ev.Refused
			} else {
				what = "Upload"
				if ev.Mode == "download" {
					what = "Download"
				}
				if ev.Streams > 1 {
					what += ", " + strconv.Itoa(ev.Streams) + " connections"
				}
				what += ", " + speedBytes(float64(ev.Bytes))
			}
			remote := &ui.Label{Text: ev.Remote, Size: 11, Mono: true, Tone: ui.ToneText}
			remote.MinW = 90
			text := &ui.Label{Text: what, Size: 11, Tone: ui.ToneText, Wrap: true}
			text.Grow, text.Shrink = 1, true
			li := ui.HBox(10, remote, text, &ui.Label{Text: clock(ev.Time), Size: 11, Tone: ui.ToneFaint})
			li.Align = ui.AlignStart
			last := i == len(events)-1
			li.StyleFn = func(x *ui.Ctx) ui.Style {
				st := ui.Style{Padding: ui.Sym(8, 12)}
				if !last {
					st.Border, st.BorderW, st.BorderSides = x.Theme.Line, 1, ui.Sides(false, false, true, false)
				}
				return st
			}
			list.Children = append(list.Children, li)
		}
		list.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 8}
		}
		kids = append(kids, marginTop(ui.VBox(10, ui.Text("Recent tests", 13, ui.WeightBold, ui.ToneText), list), 6))
	}
	v := ui.VBox(12, kids...)
	v.Align = ui.AlignStretch
	return v
}

// speedDataItem is .data-item: a 10 px faint key over its value.
func speedDataItem(key string, value ui.Widget) ui.Widget {
	b := ui.VBox(4, &ui.Label{Text: key, Size: 10, Tone: ui.ToneFaint}, value)
	b.Align = ui.AlignStretch
	b.Style.Padding = ui.Sym(10, 12)
	return b
}

// speedDataGrid frames the cells as .data-grid (1 px lines, 8 px radius).
func speedDataGrid(g *Grid) ui.Widget {
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{g}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, Radius: 8}
	}
	return &speedColumnLine{Box: b, grid: g}
}

// speedColumnLine draws the line between the grid's two columns.
type speedColumnLine struct {
	*ui.Box
	grid *Grid
}

func (s *speedColumnLine) Paint(x *ui.Ctx, c ui.Canvas) {
	s.Box.Paint(x, c)
	kids := s.grid.Children
	if len(kids) > 1 && ui.Visible(kids[1]) {
		a, b := kids[0].Base().Bounds, kids[1].Base().Bounds
		if b.Y == a.Y {
			c.FillRect(ui.Rect{X: b.X - 0.5, Y: s.Bounds.Y + 1, W: 1, H: s.Bounds.H - 2}, x.Theme.Line)
		}
	}
}

// ---- results ----

func resultView(run *speedRun) ui.Widget {
	live := run != nil && run.Status == "running"
	var r *speedtest.Result
	var prog *speedtest.Progress
	phase := ""
	if live {
		prog = run.Progress
		if prog != nil {
			r, phase = &prog.Partial, prog.Phase
		}
	} else if run != nil {
		r = run.Result
	}
	current := 0.0
	if live && prog != nil {
		current = prog.CurrentMbps
	}
	var down, up float64
	val := func(f func(*speedtest.Result) float64) float64 {
		if r == nil {
			return 0
		}
		return f(r)
	}
	down, up = val(func(r *speedtest.Result) float64 { return r.DownloadMbps }), val(func(r *speedtest.Result) float64 { return r.UploadMbps })
	if phase == "download" {
		down = current
	}
	if phase == "upload" {
		up = current
	}
	var downFoot, upFoot, latFoot, jitFoot string
	if r != nil {
		switch {
		case r.DownloadLatencyMs > 0:
			downFoot = "Latency while downloading " + speedMs(r.DownloadLatencyMs)
		case r.DownloadBytes > 0:
			downFoot = speedBytes(float64(r.DownloadBytes)) + " received"
		}
		switch {
		case r.UploadLatencyMs > 0:
			upFoot = "Latency while uploading " + speedMs(r.UploadLatencyMs)
		case r.UploadBytes > 0:
			upFoot = speedBytes(float64(r.UploadBytes)) + " sent"
		}
		if r.LatencySamples > 0 {
			latFoot = "Idle, median of " + strconv.Itoa(r.LatencySamples)
			if r.LatencyMinMs > 0 {
				latFoot += " · " + speedMs(r.LatencyMinMs) + " to " + speedMs(r.LatencyMaxMs)
			}
		}
	}
	jitFoot = "Change between replies"
	if r != nil && r.LatencyLost > 0 {
		jitFoot = strconv.Itoa(r.LatencyLost) + " of " + strconv.Itoa(r.LatencySamples+r.LatencyLost) + " replies missing"
	}
	tiles := &Grid{Cols: repeatCols(4), Gap: 15}
	tiles.Responsive = func(g *Grid, w float64) {
		v := viewport(w)
		g.Gap = 15
		if v <= 1200 {
			g.Gap = 11
		}
		g.Cols = repeatCols(4)
		if v <= 1000 {
			g.Cols = repeatCols(2)
		}
	}
	tiles.Children = []ui.Widget{
		speedTile("download", "Download", "download", speedMbps(down), downFoot, phase == "download"),
		speedTile("upload", "Upload", "upload", speedMbps(up), upFoot, phase == "upload"),
		speedTile("latency", "Latency", "clock", speedMs(val(func(r *speedtest.Result) float64 { return r.LatencyMs })), latFoot, phase == "latency"),
		speedTile("jitter", "Jitter", "pulse", speedMs(val(func(r *speedtest.Result) float64 { return r.JitterMs })), jitFoot, false),
	}
	if run == nil {
		v := ui.VBox(14, tiles, helpLine("Results appear here while the test runs."))
		v.Align = ui.AlignStretch
		return v
	}
	var out []ui.Widget
	switch {
	case live:
		pct := 0
		if prog != nil {
			pct = int(math.Round(prog.Fraction * 100))
		}
		name := speedPhases[phase]
		if name == "" {
			name = "Measuring"
		}
		head := ui.HBox(8, ui.Text(name+"…", 12, ui.WeightBold, ui.ToneText), ui.Text(strconv.Itoa(pct)+"%", 12, ui.WeightNormal, ui.ToneMuted))
		head.Justify = ui.AlignBetween
		head.Style.Padding.Right = 2
		frac := float64(pct) / 100
		bar := &ui.Fixed{Node: ui.Node{FixedH: 8, ID: "speed-progress"}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
			c.FillRoundRect(r, 4, x.Theme.Input)
			if frac > 0 {
				c.FillRoundRect(ui.Rect{X: r.X, Y: r.Y, W: math.Max(8, r.W*frac), H: r.H}, 4, x.Theme.Accent)
			}
		}}
		bar.Label = "Speed test progress"
		pr := ui.VBox(7, head, bar)
		pr.Align = ui.AlignStretch
		out = append(out, marginBottom(pr, 14))
	case run.Status == "failed":
		msg := run.Error
		if msg == "" {
			msg = "The speed test failed."
		}
		out = append(out, marginBottom(notice("bad", "alert", "", msg), 14))
	case run.Status == "cancelled":
		out = append(out, marginBottom(notice("", "info", "", "The speed test was stopped. Results so far are shown below and are not added to the history."), 14))
	}
	out = append(out, marginBottom(tiles, 14))
	if r != nil && (r.Server != "" || r.ClientIP != "") {
		var parts []string
		if r.Server != "" {
			parts = append(parts, "Server: "+r.Server)
		}
		if r.ClientIP != "" {
			parts = append(parts, "Your public address: "+r.ClientIP)
		}
		if r.Streams > 0 {
			parts = append(parts, speedCount(r.Streams, "connection")+", "+jsNumber(r.DurationSeconds)+" s each way")
		}
		if !live && r.Finished != "" {
			parts = append(parts, dateTime(r.Finished))
		}
		out = append(out, marginBottom(&ui.Label{Text: strings.Join(parts, " · "), Size: 11, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.45}, 13))
	}
	if r != nil {
		for _, n := range r.Notes {
			out = append(out, marginBottom(notice("warn", "alert", "", n), 10))
		}
	}
	if live {
		if prog != nil && (phase == "download" || phase == "upload") {
			name := "Download"
			if phase == "upload" {
				name = "Upload"
			}
			out = append(out, speedChart(prog.Series, name))
		}
	} else if r != nil && (len(r.DownloadSeries) > 0 || len(r.UploadSeries) > 0) {
		charts := &Grid{AutoMin: 280, Gap: 12}
		if len(r.DownloadSeries) > 0 {
			charts.Children = append(charts.Children, speedChart(r.DownloadSeries, "Download"))
		}
		if len(r.UploadSeries) > 0 {
			charts.Children = append(charts.Children, speedChart(r.UploadSeries, "Upload"))
		}
		out = append(out, charts)
	}
	v := ui.VBox(0, out...)
	v.Align = ui.AlignStretch
	return v
}

// speedTile is .panel.stat.speed-stat: the label and icon on top, the
// value (25 px) and its foot; a live tile has the accent border and label.
func speedTile(id, label, icon, value, foot string, live bool) ui.Widget {
	top := &ui.Label{Text: label, Size: 11}
	top.ColorFn = func(x *ui.Ctx) ui.Color {
		if live {
			return x.Theme.Accent
		}
		return x.Theme.Muted
	}
	ic := &ui.Fixed{Node: ui.Node{FixedW: 16, FixedH: 16}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		col := x.Theme.Faint
		if live {
			col = x.Theme.Accent
		}
		drawIcon(c, icon, r, col)
	}}
	top.Grow = 1
	head := ui.HBox(10, top, ic)
	head.Align = ui.AlignCenter
	v := &ui.Label{Text: value, Size: 25, Weight: ui.WeightBold, Tone: ui.ToneText, Spacing: -0.7, LineHeight: 1.3}
	v.ID = "speed-" + id
	f := &ui.Label{Text: foot, Size: 10, Tone: ui.ToneFaint, Wrap: true, LineHeight: 1.45}
	b := ui.VBox(0, head, marginTop(v, 7), marginTop(f, 2))
	b.Align = ui.AlignStretch
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		border := x.Theme.Border
		if live {
			border = x.Theme.Accent
		}
		return ui.Style{Background: x.Theme.Panel, Border: border, BorderW: 1, Radius: x.Theme.Radius, Padding: ui.Sym(16, 18)}
	}
	return withMinH(b, 110)
}

// speedChart is .chart.speed-chart: 150 px, the throughput line over a
// light area, the peak in the corner label.
func speedChart(series []speedtest.Point, label string) ui.Widget {
	var pts []speedtest.Point
	for _, p := range series {
		if !math.IsNaN(p.Seconds) && !math.IsInf(p.Seconds, 0) && !math.IsNaN(p.Mbps) && !math.IsInf(p.Mbps, 0) {
			pts = append(pts, p)
		}
	}
	text := label
	maxT, maxV, peak := 1.0, 1.0, 0.0
	if len(pts) >= 2 {
		for _, p := range pts {
			maxT = math.Max(maxT, p.Seconds)
			peak = math.Max(peak, p.Mbps)
		}
		maxV = math.Max(peak, 1) * 1.1
		text += " · peak " + speedMbps(peak)
	}
	f := &ui.Fixed{Node: ui.Node{FixedH: 150, Label: text}, PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		t := x.Theme
		c.FillRoundRect(r, 9, t.Input)
		c.StrokeRoundRect(r, 9, 1, t.Line)
		lf := t.SansFont(9, ui.WeightNormal)
		c.Text(lf, t.Faint, r.Right()-12-c.MeasureText(lf, text).W, r.Y+9, text)
		if len(pts) < 2 {
			return
		}
		in := ui.Rect{X: r.X + 11, Y: r.Y + 11, W: r.W - 22, H: r.H - 22}
		line := make([]ui.Point, len(pts))
		for i, p := range pts {
			line[i] = ui.Point{X: in.X + p.Seconds/maxT*in.W, Y: in.Bottom() - p.Mbps/maxV*in.H*290/300}
		}
		area := append(append([]ui.Point{}, line...), ui.Point{X: in.Right(), Y: in.Bottom()}, ui.Point{X: in.X, Y: in.Bottom()})
		c.PushClip(r)
		c.FillPath([][]ui.Point{area}, t.Accent.WithAlpha(0.14))
		c.StrokePath([][]ui.Point{line}, 2, t.Accent)
		c.PopClip()
	}}
	f.ID = "speed-chart-" + strings.ToLower(label)
	return f
}

func historyView(history []speedtest.Result) ui.Widget {
	if len(history) == 0 {
		return &ui.Label{Text: "Finished tests from this session are listed here. They are kept until you close the app.", Size: 12, Tone: ui.ToneMuted, Wrap: true, LineHeight: 1.5}
	}
	rows := append([]speedtest.Result{}, history...)
	t := ui.NewTable([]ui.Column{{Title: "Time", Flex: 1.9}, {Title: "Test", Flex: 0.7}, {Title: "Server", Flex: 1.6, Mono: true}, {Title: "Download"}, {Title: "Upload"}, {Title: "Latency"}, {Title: "Jitter"}},
		func() int { return len(rows) }, func(i, c int) string {
			r := rows[i]
			switch c {
			case 0:
				return dateTime(r.Finished)
			case 1:
				return speedKindName(r.Kind)
			case 2:
				return r.Server
			case 3:
				return speedMbps(r.DownloadMbps)
			case 4:
				return speedMbps(r.UploadMbps)
			case 5:
				return speedMs(r.LatencyMs)
			}
			return speedMs(r.JitterMs)
		})
	t.ID = "speed-history"
	t.Grow = 0
	t.FixedH = 34 + t.RowH*float64(len(rows))
	return t
}

// speedFlow is .speed-options: items wrap with 16 px between them and 12 px
// between lines, aligned to the bottom of their line, and the last item
// (the run button) sits at the right end of its line.
type speedFlow struct {
	ui.Node
	GapX, GapY float64
	lines      [][]int
}

func (f *speedFlow) arrange(x *ui.Ctx, w float64) (sizes []ui.Size, lines [][]int, h float64) {
	sizes = make([]ui.Size, len(f.Children))
	for i, c := range f.Children {
		sizes[i] = ui.MeasureOf(x, c, ui.Size{W: w, H: math.Inf(1)})
		sizes[i].W = math.Min(sizes[i].W, w)
	}
	var line []int
	used := 0.0
	for i := range f.Children {
		if !ui.Visible(f.Children[i]) {
			continue
		}
		if len(line) > 0 && used+f.GapX+sizes[i].W > w {
			lines = append(lines, line)
			line, used = nil, 0
		}
		if len(line) > 0 {
			used += f.GapX
		}
		used += sizes[i].W
		line = append(line, i)
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	for k, l := range lines {
		lh := 0.0
		for _, i := range l {
			lh = math.Max(lh, sizes[i].H)
		}
		h += lh
		if k > 0 {
			h += f.GapY
		}
	}
	return
}

func (f *speedFlow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	_, _, h := f.arrange(x, a.W)
	return ui.Size{W: a.W, H: h}
}

func (f *speedFlow) Layout(x *ui.Ctx, r ui.Rect) {
	f.Bounds = r
	sizes, lines, _ := f.arrange(x, r.W)
	y := r.Y
	last := len(f.Children) - 1
	for _, l := range lines {
		lh := 0.0
		for _, i := range l {
			lh = math.Max(lh, sizes[i].H)
		}
		px := r.X
		for _, i := range l {
			s := sizes[i]
			cx := px
			if i == last {
				cx = math.Max(px, r.Right()-s.W)
			}
			f.Children[i].Layout(x, ui.Rect{X: cx, Y: y + lh - s.H, W: s.W, H: s.H})
			px = cx + s.W + f.GapX
		}
		y += lh + f.GapY
	}
}

func (f *speedFlow) Paint(x *ui.Ctx, c ui.Canvas) { ui.PaintChildren(x, c, &f.Node) }
func (f *speedFlow) Event(*ui.Ctx, *ui.Event) bool { return false }
