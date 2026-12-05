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

// tabStrip is #terminalTabs.
type tabStrip struct {
	ui.Node
	w     *Workspace
	tabs  []tabRect
	add   ui.Rect
	press int
	hover int
}

type tabRect struct {
	id                 string
	r, main, more, cls ui.Rect
}

const (
	tabW   = 200.0
	tabH   = 33.2
	tabGap = 4.0
)

func (t *tabStrip) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 42.2} }

func (t *tabStrip) Layout(_ *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.tabs = t.tabs[:0]
	x := r.X + 8
	y := r.Y + 4
	for _, id := range t.w.order {
		tr := tabRect{id: id, r: ui.Rect{X: x, Y: y, W: tabW, H: tabH}}
		tr.main = ui.Rect{X: x, Y: y, W: 153, H: tabH}
		tr.more = ui.Rect{X: x + 153, Y: y + (tabH-22)/2, W: 22, H: 22}
		tr.cls = ui.Rect{X: x + 175, Y: tr.more.Y, W: 22, H: 22}
		t.tabs = append(t.tabs, tr)
		x += tabW + tabGap
	}
	t.add = ui.Rect{X: x, Y: r.Y + (r.H-1-30)/2, W: 30, H: 30}
}

func (t *tabStrip) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := t.Bounds
	c.FillRect(r, th.Side)
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, th.Border)
	c.PushClip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H - 1})
	defer c.PopClip()
	ptr := x.Pointer()
	inside := x.Hovered(t)
	for _, tr := range t.tabs {
		s := t.w.sessions[tr.id]
		if s == nil {
			continue
		}
		active := tr.id == t.w.active
		fg := th.Muted
		if active {
			c.FillRoundRect(tr.r, 6, th.AccentBg)
			fg = th.Accent
		} else if inside && tr.r.Contains(ptr) {
			c.FillRoundRect(tr.r, 6, th.Hover)
			fg = th.Text
		}
		cy := tr.r.Y + tr.r.H/2
		paintDot(c, tr.r.X+11, cy+0.6, stateColor(th, s.info.State))
		name, sub := tabLabels(s.info)
		weight := ui.WeightNormal
		if active {
			weight = ui.WeightBold
		}
		nf := th.SansFont(11, weight)
		sf := th.SansFont(10, ui.WeightNormal)
		badge := ProtocolLabel(s.info.Type)
		bw := math.Ceil(c.MeasureText(th.SansFont(9, ui.WeightSemibold), badge).W) + 10
		textX := tr.r.X + 21
		avail := tr.main.Right() - 8 - bw - 6.4 - textX
		if s.info.Elevated {
			avail -= 40
		}
		if s.info.Prompt != nil {
			avail -= 20
		}
		nw := math.Min(avail, math.Max(c.MeasureText(nf, name).W, c.MeasureText(sf, sub).W))
		if sub != "" {
			c.Text(nf, fg, textX, tr.r.Y+3+(13.2-ui.LineHeight(nf))/2, ui.TextFits(c, nf, name, nw))
			c.Text(sf, th.Muted, textX, tr.r.Y+18.2+(12-ui.LineHeight(sf))/2, ui.TextFits(c, sf, sub, nw))
		} else {
			ui.TextCentered(c, nf, fg, textX, tr.r, ui.TextFits(c, nf, name, nw))
		}
		bx := textX + math.Ceil(nw) + 6.4
		bx += paintBadge(x, c, bx, cy, badge) + 4
		if s.info.Elevated {
			bx += paintBadge(x, c, bx, cy, "Admin") + 4
		}
		if s.info.Prompt != nil {
			ui.Icon(c, "alert", ui.Rect{X: bx, Y: cy - 7, W: 14, H: 14}, th.Warn)
		}
		// ⋯ and close.
		mc := th.Faint
		if active {
			mc = th.Muted
		}
		for i, b := range []ui.Rect{tr.more, tr.cls} {
			col := mc
			if inside && b.Contains(ptr) {
				bg := th.Hover
				if active {
					bg = th.Panel
				}
				c.FillRoundRect(b, 5, bg)
				col = th.Text
			}
			if i == 0 {
				ui.TextCentered(c, th.SansFont(15, ui.WeightNormal), col, b.X+(b.W-c.MeasureText(th.SansFont(15, ui.WeightNormal), "⋯").W)/2, b, "⋯")
			} else {
				ui.Icon(c, "close", ui.Rect{X: b.X + 4, Y: b.Y + 4, W: 14, H: 14}, col)
			}
		}
	}
	// .terminal-add
	bg, border := ui.Transparent, th.Border
	if inside && t.add.Contains(ptr) {
		bg, border = th.AccentBg, th.Accent
	}
	c.FillRoundRect(t.add, 6, bg)
	c.StrokeRoundRect(t.add, 6, 1, border)
	ui.Icon(c, "plus", ui.Rect{X: t.add.X + 7.5, Y: t.add.Y + 7.5, W: 15, H: 15}, th.Accent)
}

func (t *tabStrip) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		x.Invalidate()
		return false
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft || e.Button == ui.ButtonMiddle
	case ui.MouseUp:
		p := e.Pos
		if t.add.Contains(p) && e.Button == ui.ButtonLeft {
			t.w.openConnect("ssh", nil)
			return true
		}
		for _, tr := range t.tabs {
			switch {
			case !tr.r.Contains(p):
				continue
			case e.Button == ui.ButtonMiddle || tr.cls.Contains(p):
				t.w.closeTab(tr.id)
			case tr.more.Contains(p):
				t.w.tabMenu(x, tr.id, tr.more)
			default:
				t.w.activate(tr.id)
			}
			return true
		}
		return true
	}
	return false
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
