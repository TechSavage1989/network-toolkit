package terminal

import (
	"context"
	"strconv"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// promptForm is #terminalPrompt: the sign-in question of the active session,
// answered in the page (never a native password field).
type promptForm struct {
	id     string
	box    *ui.Box
	fields []*ui.TextField
	fp     *ui.TextField
	err    *ui.Label
	btns   []*btn
	busy   bool
}

var promptActionNames = map[string]string{"reject": "Reject connection", "once": "Trust once", "save": "Save trusted key", "replace": "Replace saved key", "submit": "Continue", "cancel": "Cancel authentication"}

func (w *Workspace) syncPrompt() {
	s := w.current()
	if s == nil || s.info.Prompt == nil {
		w.promptSlot.Children = nil
		return
	}
	p := s.info.Prompt
	if s.prompt != nil && s.prompt.id == p.ID {
		w.promptSlot.Children = []ui.Widget{s.prompt.box}
		return
	}
	s.prompt = w.buildPrompt(s, p)
	w.promptSlot.Children = []ui.Widget{s.prompt.box}
}

func (w *Workspace) buildPrompt(s *session, p *Prompt) *promptForm {
	f := &promptForm{id: p.ID}
	host := p.Kind == "host-key"
	notice := p.Kind == "keyboard-interactive" && len(p.Fields) == 0
	title := p.Title
	if notice {
		title = "SSH sign-in notice"
	} else if title == "" {
		title = "Authentication required"
	}
	ic := "lock"
	if host {
		ic = "shield"
	}
	tone := ui.ToneText
	if p.Changed {
		tone = ui.ToneWarn
	}
	head := ui.HBox(8, iconWidget(ic, 16, tone), ui.Text(title, 13, ui.WeightBold, tone))
	kids := []ui.Widget{head}
	if p.Kind == "keyboard-interactive" && p.ServerName != "" {
		kids = append(kids, ui.Text(p.ServerName, 11, ui.WeightBold, ui.ToneMuted))
	}
	msg := ui.Text(p.Message, 11, ui.WeightNormal, ui.ToneMuted)
	msg.Wrap = true
	kids = append(kids, msg)
	if notice {
		h := ui.Text("The server asks for no answer at this step. Select Continue to acknowledge the notice and continue signing in.", 11, ui.WeightNormal, ui.ToneMuted)
		h.Wrap = true
		kids = append(kids, h)
	}
	if host {
		hostName := p.Host
		if hostName == "" {
			hostName = s.info.Host
		}
		port := p.Port
		if port == 0 {
			port = s.info.Port
		}
		alg := p.Algorithm
		if alg == "" {
			alg = "Not reported"
		}
		fp := p.Fingerprint
		if fp == "" {
			fp = "Not reported"
		}
		rows := [][2]string{{"Server", hostName + ":" + strconv.Itoa(port)}, {"Key algorithm", alg}, {"New SHA256 fingerprint", fp}}
		if len(p.PreviousFingerprints) > 0 {
			rows = append(rows, [2]string{"Previously trusted fingerprint", strings.Join(p.PreviousFingerprints, "\n")})
		}
		grid := &ui.Box{Axis: ui.AxisColumn, Gap: 6, Align: ui.AlignStretch}
		grid.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Sym(8, 10)}
		}
		for _, r := range rows {
			v := ui.Text(r[1], 12, ui.WeightNormal, ui.ToneText)
			v.Mono, v.Wrap = r[0] != "Server", true
			grid.Children = append(grid.Children, ui.VBox(2, ui.Text(r[0], 10, ui.WeightSemibold, ui.ToneMuted), v))
		}
		kids = append(kids, grid, ui.Text("Verify the fingerprint through a trusted channel before accepting this server key.", 11, ui.WeightNormal, ui.ToneMuted))
		if p.Changed {
			f.fp = ui.NewTextField("SHA256:...", nil)
			f.fp.Mono = true
			f.fp.OnChange = func(v string) { f.syncReplace(p) }
			kids = append(kids, ui.VBox(5, ui.Text("Type the verified new fingerprint to replace the saved key", 11, ui.WeightSemibold, ui.ToneText), f.fp))
		}
	} else {
		for i, fd := range p.Fields {
			label := fd.Label
			if label == "" {
				label = "Answer " + strconv.Itoa(i+1)
			}
			tf := ui.NewTextField("", nil)
			tf.Password = !fd.Echo
			tf.Label = label
			tf.OnEnter = func() { w.respond(s, "submit") }
			f.fields = append(f.fields, tf)
			kids = append(kids, ui.VBox(5, ui.Text(label, 11, ui.WeightSemibold, ui.ToneText), tf))
		}
	}
	var acts []ui.Widget
	for _, a := range p.Actions {
		action := a
		kind := kindPrimary
		switch a {
		case "reject", "cancel":
			kind = kindGhost
		case "replace":
			kind = kindDanger
		}
		name := promptActionNames[a]
		if name == "" {
			name = strings.ToUpper(a[:1]) + a[1:]
		}
		b := newBtn(name, "", kind, func() { w.respond(s, action) })
		b.Label = action
		if a == "replace" {
			b.Disabled = true
		}
		f.btns = append(f.btns, b)
		acts = append(acts, b)
	}
	kids = append(kids, &ui.Box{Node: ui.Node{Children: acts}, Axis: ui.AxisRow, Gap: 7, Wrap: true})
	f.err = ui.Text("", 11, ui.WeightNormal, ui.ToneBad)
	f.err.Wrap = true
	kids = append(kids, f.err)
	f.box = &ui.Box{Node: ui.Node{Children: kids}, Axis: ui.AxisColumn, Gap: 8, Align: ui.AlignStretch}
	f.box.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Uniform(12)}
	}
	return f
}

func (f *promptForm) syncReplace(p *Prompt) {
	for _, b := range f.btns {
		if b.Label == "replace" {
			b.Disabled = f.busy || f.fp == nil || strings.TrimSpace(f.fp.Value) != p.Fingerprint
		}
	}
}

// respond is respondTerminalPrompt.
func (w *Workspace) respond(s *session, action string) {
	p := s.info.Prompt
	f := s.prompt
	if p == nil || f == nil || f.busy {
		return
	}
	ok := false
	for _, a := range p.Actions {
		ok = ok || a == action
	}
	if !ok {
		return
	}
	reply := PromptReply{PromptID: p.ID, Action: action}
	if action == "replace" {
		reply.Fingerprint = strings.TrimSpace(f.fp.Value)
		if reply.Fingerprint != p.Fingerprint {
			f.err.Text = "Enter the exact verified new fingerprint before replacing the saved key."
			return
		}
	}
	if action == "submit" {
		for _, tf := range f.fields {
			reply.Answers = append(reply.Answers, tf.Value)
		}
	}
	for _, tf := range f.fields {
		tf.SetValue("")
	}
	f.busy = true
	for _, b := range f.btns {
		b.Disabled = true
	}
	id := s.info.ID
	app.Go(w.shell, func() (struct{}, error) {
		err := w.api.Respond(context.Background(), id, reply)
		for i := range reply.Answers {
			reply.Answers[i] = ""
		}
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		f.busy = false
		if err != nil {
			f.err.Text = err.Error()
			for _, b := range f.btns {
				b.Disabled = false
			}
			f.syncReplace(p)
			return
		}
		s.answered[p.ID] = true
		if s.info.Prompt != nil && s.info.Prompt.ID == p.ID {
			s.info.Prompt = nil
			if action == "reject" || action == "cancel" {
				s.info.State = "disconnecting"
			} else {
				s.info.State = "connecting"
			}
		}
		w.sync()
	})
}

// iconWidget draws one icon.
func iconWidget(name string, size float64, tone ui.Tone) *ui.Fixed {
	f := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) { ui.Icon(c, name, r, tone.Color(x.Theme)) }}
	f.FixedW, f.FixedH = size, size
	return f
}

// reviewPaste is the paste review: the text is editable before it is sent.
func (w *Workspace) reviewPaste(s *session, text string) {
	if w.x == nil {
		return
	}
	area := ui.NewTextArea("", nil)
	area.Mono, area.Rows = true, 10
	area.SetValue(strings.ReplaceAll(text, "\r", "\n"))
	area.CaretToEnd()
	lines := strings.Count(strings.TrimRight(text, "\r"), "\r") + 1
	note := ui.Text(strconv.Itoa(lines)+" lines, "+groupDigits(uint64(len(text)))+" characters will be sent to "+func() string { n, _ := tabLabels(s.info); return n }()+".", 12, ui.WeightNormal, ui.ToneMuted)
	note.Wrap = true
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	send := ui.NewButton("Paste", "", ui.BtnPrimary, func() {
		v := strings.ReplaceAll(area.Value, "\n", "\r")
		d.Close()
		if cur := w.sessions[s.info.ID]; cur != nil {
			w.sendPaste(cur, v, true)
		}
	})
	area.OnSubmit = send.OnClick
	d = ui.NewDialog("Review paste", ui.VBox(10, note, area), cancel, send)
	d.Show(w.x)
	w.x.Focus(area)
}

// rename is the tab menu's Rename: the engine keeps the name.
func (w *Workspace) rename(s *session) {
	if w.x == nil {
		return
	}
	name, _ := tabLabels(s.info)
	f := ui.NewTextField("Automatic device name / address", nil)
	f.SetValue(name)
	var d *ui.Dialog
	apply := func(clear bool) {
		label := strings.TrimSpace(f.Value)
		d.Close()
		id := s.info.ID
		app.Go(w.shell, func() (struct{}, error) {
			return struct{}{}, w.api.Rename(context.Background(), id, label, clear || label == "")
		}, func(_ struct{}, err error) {
			if err != nil {
				w.toast("The name was not changed: " + err.Error())
			}
		})
	}
	f.OnEnter = func() { apply(false) }
	d = ui.NewDialog("Rename terminal tab", ui.VBox(6, ui.Text("Name", 11, ui.WeightSemibold, ui.ToneText), f),
		ui.NewButton("Use automatic name", "", ui.BtnGhost, func() { apply(true) }),
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton("Rename", "", ui.BtnPrimary, func() { apply(false) }))
	d.Show(w.x)
	w.x.Focus(f)
}

// duplicate opens the connection form with the tab's settings.
func (w *Workspace) duplicate(s *session) {
	cfg := s.cfg
	w.openConnect(cfg.Type, &cfg)
}
