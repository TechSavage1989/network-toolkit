package terminal

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// tabLabels is NetworkToolkitTerminalPromptLabels.labels: the device name
// and the address under it.
func tabLabels(info SessionInfo) (name, sub string) {
	addr := info.Host
	if addr == "" {
		addr = info.SerialPort
	}
	if info.Type == "cmd" || info.Type == "powershell" {
		addr = "This computer"
	}
	name = info.ManualName
	if name == "" {
		name = info.Label
	}
	if name == "" {
		name = addr
	}
	if name == "" {
		name = ProtocolLabel(info.Type)
	}
	if addr != name {
		sub = addr
	}
	return
}

// newTabs is #terminalTabs on the shared strip.
func (w *Workspace) newTabs() *ui.TabStrip {
	t := ui.NewTerminalTabStrip(func() []ui.StripTab {
		out := make([]ui.StripTab, 0, len(w.order))
		for _, id := range w.order {
			s := w.sessions[id]
			name, sub := tabLabels(s.info)
			it := ui.StripTab{Name: name, Sub: sub, Badges: []string{ProtocolLabel(s.info.Type)}, Alert: s.info.Prompt != nil, Tip: name + "\n" + StatusLabel(s.info.State)}
			if s.info.Elevated {
				it.Badges = append(it.Badges, "Admin")
			}
			if w.x != nil {
				it.Dot = stateColor(w.x.Theme, s.info.State)
			}
			out = append(out, it)
		}
		return out
	}, func() int {
		for i, id := range w.order {
			if id == w.active {
				return i
			}
		}
		return -1
	})
	at := func(i int) string {
		if i >= 0 && i < len(w.order) {
			return w.order[i]
		}
		return ""
	}
	t.OnSelect = func(i int) { w.activate(at(i)) }
	t.OnClose = func(i int) { w.closeTab(at(i)) }
	t.OnNew = func() { w.openConnect("ssh", nil) }
	t.OnMenu = func(x *ui.Ctx, i int, p ui.Point) { w.tabMenu(x, at(i), ui.Rect{X: p.X, Y: p.Y}) }
	t.OnMove = func(from, to int) {
		if from < 0 || to < 0 || from >= len(w.order) || to >= len(w.order) {
			return
		}
		id := w.order[from]
		w.order = append(w.order[:from], w.order[from+1:]...)
		w.order = append(w.order[:to], append([]string{id}, w.order[to:]...)...)
	}
	t.OnClickActive = func(x *ui.Ctx, i int) {
		if s := w.sessions[at(i)]; s != nil {
			x.Focus(s.view)
		}
	}
	return t
}

// activate shows a tab and focuses its console.
func (w *Workspace) activate(id string) {
	if w.sessions[id] == nil {
		return
	}
	w.active = id
	w.sync()
	if w.x != nil {
		w.x.Focus(w.sessions[id].view)
	}
}

func (w *Workspace) tabMenu(x *ui.Ctx, id string, at ui.Rect) {
	s := w.sessions[id]
	if s == nil {
		return
	}
	ui.OpenMenu(x, at, []ui.MenuItem{
		{Text: "Rename", Icon: "edit", Action: func() { w.rename(s) }},
		{Text: "Duplicate", Icon: "duplicate", Action: func() { w.duplicate(s) }},
		{Divider: true},
		{Text: "Reconnect", Icon: "refresh", Disabled: live(s.info.State), Action: func() { w.reconnect(s) }},
		{Text: "Disconnect", Icon: "power", Disabled: !live(s.info.State), Action: func() { w.disconnect(s) }},
		{Text: "Close", Icon: "close", Action: func() { w.closeTab(id) }},
	}, 190)
}

// stage is #terminalStage: the active console or the welcome card.
type stage struct {
	ui.Node
	w       *Workspace
	welcome *ui.Box
	kind    string
}

func (s *stage) content() ui.Widget {
	if cur := s.w.current(); cur != nil {
		return cur.view
	}
	if s.welcome == nil || s.kind != s.w.welcomeKey() {
		s.welcome = s.w.welcomeCard()
		s.kind = s.w.welcomeKey()
	}
	return s.welcome
}

func (s *stage) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 100} }
func (s *stage) Layout(x *ui.Ctx, r ui.Rect) {
	s.Bounds = r
	w := s.content()
	s.Children = []ui.Widget{w}
	if v, ok := w.(*View); ok {
		v.Layout(x, ui.Rect{X: r.X + 6, Y: r.Y + 4, W: r.W - 12, H: r.H - 8})
		return
	}
	w.Layout(x, r)
}
func (s *stage) Paint(x *ui.Ctx, c ui.Canvas) {
	bg := DefaultLook(x.Theme.Name).colors().bg
	if cur := s.w.current(); cur != nil {
		bg = cur.view.Background()
	}
	c.FillRect(s.Bounds, bg)
	ui.PaintChildren(x, c, &s.Node)
	if s.w.current() != nil {
		// .terminal-pane.active: the pane the toolbar acts on.
		c.StrokeRoundRect(ui.Rect{X: s.Bounds.X + 1, Y: s.Bounds.Y + 1, W: s.Bounds.W - 2, H: s.Bounds.H - 2}, 2, 2, x.Theme.Accent)
	}
}
func (s *stage) Event(*ui.Ctx, *ui.Event) bool { return false }

func (w *Workspace) welcomeKey() string {
	if w.localShell() {
		return "local"
	}
	return "remote"
}

// welcomeCard is terminalWelcomeHTML.
func (w *Workspace) welcomeCard() *ui.Box {
	light := func(x *ui.Ctx) bool { return x.Theme.Name == "light" }
	iconBox := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		bg, bd, fg := ui.Hex("#141f30"), ui.Hex("#27364d"), ui.Hex("#7aafff")
		if light(x) {
			bg, bd, fg = ui.Hex("#eaf1fa"), ui.Hex("#cbd8e7"), ui.Hex("#2867b9")
		}
		c.FillRoundRect(r, 12, bg)
		c.StrokeRoundRect(r, 12, 1, bd)
		ui.Icon(c, "terminal", ui.Rect{X: r.X + 10.5, Y: r.Y + 10.5, W: 23, H: 23}, fg)
	}}
	iconBox.FixedW, iconBox.FixedH = 44, 44
	title := &welcomeText{text: "Start a terminal", size: 16, weight: ui.WeightBold, dark: "#dce6f6", light: "#19314d"}
	line := "Connect using SSH, Telnet or Serial in this pane."
	if w.localShell() {
		line = "Connect using SSH, Telnet or Serial, or start a local Windows shell in this pane."
	}
	sub := &welcomeText{text: line, size: 11, muted: true}
	types := [][3]string{{"ssh", "SSH", "lock"}, {"telnet", "Telnet", "terminal"}, {"serial", "Serial", "cable"}}
	if w.localShell() {
		types = append(types, [3]string{"cmd", "Command Prompt", "terminal"}, [3]string{"powershell", "PowerShell", "terminal"})
	}
	var btns []ui.Widget
	for i, tp := range types {
		kind := tp[0]
		b := &welcomeBtn{btn: newBtn(tp[1], tp[2], kindDefault, func() { w.openConnect(kind, nil) }), primary: i == 0}
		b.PadV, b.PadH, b.H = 7, 10, 36
		b.Label = "Start " + tp[1] + " connection in pane 1"
		btns = append(btns, b)
	}
	sep := &welcomeBtn{btn: newBtn("Separate terminal window", "terminal", kindGhost, nil)}
	sep.IconSize = 18
	sep.Disabled = true
	sep.Tooltip = "Open an empty terminal in its own window"
	card := &ui.Box{Node: ui.Node{Children: []ui.Widget{iconBox, title, sub, ui.HBox(7, btns...), sep}}, Axis: ui.AxisColumn, Gap: 10, Align: ui.AlignCenter, Justify: ui.AlignCenter, Style: ui.Style{Padding: ui.Sym(18, 14)}}
	card.Grow = 1
	return card
}

type welcomeText struct {
	ui.Node
	text        string
	size        float64
	weight      int
	dark, light string
	muted       bool
}

func (t *welcomeText) font(x *ui.Ctx) ui.Font {
	w := t.weight
	if w == 0 {
		w = ui.WeightNormal
	}
	return x.Theme.SansFont(t.size, w)
}
func (t *welcomeText) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	s := x.Measure(t.font(x), t.text)
	return ui.Size{W: math.Ceil(s.W), H: s.H}
}
func (t *welcomeText) Layout(_ *ui.Ctx, r ui.Rect) { t.Bounds = r }
func (t *welcomeText) Paint(x *ui.Ctx, c ui.Canvas) {
	col := x.Theme.Muted
	if !t.muted {
		col = ui.Hex(t.dark)
		if x.Theme.Name == "light" {
			col = ui.Hex(t.light)
		}
	}
	c.Text(t.font(x), col, t.Bounds.X, t.Bounds.Y, t.text)
}
func (t *welcomeText) Event(*ui.Ctx, *ui.Event) bool { return false }

// welcomeBtn is .terminal-empty .btn: its own colours on the console background.
type welcomeBtn struct {
	*btn
	primary bool
}

func (b *welcomeBtn) Paint(x *ui.Ctx, c ui.Canvas) {
	light := x.Theme.Name == "light"
	bg, bd, fg := ui.Hex("#172439"), ui.Hex("#304561"), ui.Hex("#dce6f6")
	if light {
		bg, bd, fg = ui.Hex("#edf3fb"), ui.Hex("#c4d4e8"), ui.Hex("#20456f")
	}
	if b.primary {
		bg, fg = ui.Hex("#7eb0ff"), ui.Hex("#0b1c34")
		if light {
			bg, fg = ui.Hex("#236cc8"), ui.Hex("#ffffff")
		}
	}
	if x.Hovered(b) && !b.Disabled {
		bg = bg.Brightness(1.1)
	}
	if b.Disabled {
		bg, bd, fg = bg.WithAlpha(0.45), bd.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	r := b.Bounds
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, bd)
	f := b.font(x)
	tw := c.MeasureText(f, b.Text).W
	content := b.IconSize + b.Gap + tw
	px := r.X + (r.W-content)/2
	ui.Icon(c, b.Icon, ui.Rect{X: px, Y: r.Y + (r.H-b.IconSize)/2, W: b.IconSize, H: b.IconSize}, fg)
	ui.TextCentered(c, f, fg, px+b.IconSize+b.Gap, r, b.Text)
	if x.Focused(b) {
		ring(c, x, r)
	}
}
