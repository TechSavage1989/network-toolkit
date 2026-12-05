package terminal

import (
	"context"
	"errors"
	"strings"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// composerReview is the paste review: the command bar's
// (#terminalCommandPasteForm, fixed recipients, paced or raw through
// /send) and a console's own (#terminalPasteForm, one destination, paced
// through /paste or raw into the console).
type composerReview struct {
	m      *macroUI
	direct bool // a console's own paste review
	// foreign marks text that is not the user's own paste (Send to
	// terminal): it never gets the extra Enter (pasteText).
	foreign  bool
	execute  bool
	original string
	targets  []macros.Target
	options  pagerOptions
	invalid  string
	err      string
	pending  bool
	uncert   bool
	recovery bool
	method   string // for a recovery
	text     string // the text a recovery shows

	d       *ui.Dialog
	area    *ui.TextArea
	status  *ui.Label
	alerts  *ui.Box
	alertK  string
	stats   *ui.Label
	modeSel *ui.Select
	modeH   *ui.Label
	resolve *btn
	submit  *ui.Button
	dismiss *ui.Button
	edited  string // the field's text when it opened
}

type pagerOptions struct {
	auto bool
	key  string
}

func (w *Workspace) pagerOptions() pagerOptions {
	in := w.interaction()
	return pagerOptions{in.AutoPager, in.PagerKey}
}

func httpUncertain(err error) bool {
	var e *engine.Error
	return !errors.As(err, &e) || e.Status >= 500
}

// send is the command bar's Run (execute) or Insert only.
func (m *macroUI) send(execute bool) {
	original := m.input.Value
	ts := append([]macros.Target(nil), m.chosen()...)
	if original == "" || len(ts) == 0 {
		return
	}
	if strings.ContainsAny(original, "\r\n") {
		m.openReview(original, ts, execute, nil)
		return
	}
	// Run presses Enter itself: a literal raw send, never a macro that would
	// wait for a prompt it might not recognise.
	text := original
	if execute {
		text += "\n"
	}
	p := &composerReview{m: m, execute: execute, original: original, targets: ts, options: m.w.pagerOptions()}
	method := ""
	if execute {
		method = "raw"
	}
	m.dispatch(p, text, method)
}

func (m *macroUI) openReview(original string, ts []macros.Target, execute bool, rec *composerReview) {
	w := m.w
	if w.x == nil {
		return
	}
	if m.review != nil && m.review.d != nil {
		m.review.update()
		return
	}
	text := original
	if rec != nil {
		text = rec.text
	} else if execute && !strings.HasSuffix(original, "\n") && !strings.HasSuffix(original, "\r") {
		text += "\n"
	}
	p := &composerReview{m: m, execute: execute, original: original, targets: ts, options: w.pagerOptions()}
	if rec != nil {
		p.recovery, p.err, p.options, p.method = true, rec.err, rec.options, rec.method
	}
	verb := "paste"
	if execute {
		verb = "commands"
	}
	dest := plural(len(ts), "terminal", "terminals")
	if len(ts) == 1 {
		dest = targetName(ts[0])
	}
	head := ui.Text("Recipients: "+plural(len(ts), "terminal", "terminals"), 13, ui.WeightBold, ui.ToneText)
	fixed := hint("These recipients are fixed for this send. Changing the active pane or selection will not change them.")
	fixed.Size = 12
	note := "The text above keeps every original line break. No extra Enter is added when sent."
	if rec != nil {
		note = "This is the exact text from the previous send. Check Runs and terminals before allowing another send."
	} else if text != original {
		note = "Run commands added one final line break so the last command can run. The text above includes it."
	}
	noteL := hint(note)
	noteL.Size = 12
	body := p.build(head, targetsChips(ts), fixed, noteL)
	p.newDialog("Review "+verb+" to "+dest, body)
	p.finish(text)
	mode := "paced"
	if rec != nil {
		mode = rec.method
		if mode == "" {
			mode = "raw"
		}
	} else if m.composerPacedReason(ts, text) != "" {
		mode = "raw"
	}
	p.modeSel.Value = mode
	m.review = p
	p.d.OnClose = func() {
		if m.review == p {
			m.review = nil
		}
	}
	p.area.Select(0, 0)
	p.update()
	p.d.Show(w.x)
	w.x.Focus(p.area)
}

// build lays out the shared form; extra goes between the destination and the status.
func (p *composerReview) build(dest ui.Widget, extra ...ui.Widget) *ui.Box {
	p.status = ui.Text("", 12, ui.WeightNormal, ui.ToneMuted)
	p.status.Wrap, p.status.LineHeight = true, 1.6
	p.alerts = &ui.Box{Axis: ui.AxisColumn, Gap: 2, Align: ui.AlignStretch}
	p.alerts.StyleFn = func(x *ui.Ctx) ui.Style {
		warn := x.Theme.Warn
		return ui.Style{Background: warn.WithAlpha(0.10), Border: mix(warn, x.Theme.Line, 0.55), BorderW: 1, Radius: 6, Padding: ui.Sym(9, 11)}
	}
	p.alerts.Hidden = true
	p.area = ui.NewTextArea("", func(string) { p.err = ""; p.update() })
	p.area.Mono = true
	p.area.FixedH = 220
	p.area.Node.Label = "Text to send"
	p.stats = ui.Text("", 12, ui.WeightNormal, ui.ToneMuted)
	p.modeSel = ui.NewSelect([]ui.Option{{Value: "paced", Text: "One line at a time · wait for prompt"}, {Value: "raw", Text: "Raw paste · all at once"}}, "paced", func(string) { p.update() })
	p.modeSel.Node.Label = "Send method"
	p.modeH = ui.Text("", 12, ui.WeightNormal, ui.ToneMuted)
	p.modeH.Wrap, p.modeH.LineHeight = true, 1.5
	label := "I checked Runs and terminals · allow a new paste"
	if p.direct {
		label = "I checked Runs · allow a new paste"
	}
	p.resolve = newBtn(label, "", kindGhost, func() { p.resolveStart() })
	p.resolve.Hidden = true
	textField := field("Text to send", p.area)
	modeField := ui.VBox(5, label12("Send method"), p.modeSel, p.modeH, ui.HBox(0, p.resolve))
	modeField.Align = ui.AlignStretch
	modeField.Style.Padding = ui.Insets{Top: 4}
	kids := []ui.Widget{dest}
	if len(extra) > 0 {
		kids = append(kids, extra[0])
		if len(extra) > 1 {
			kids = append(kids, extra[1])
		}
	}
	kids = append(kids, p.status, p.alerts, textField, p.stats)
	if len(extra) > 2 {
		kids = append(kids, extra[2])
	}
	kids = append(kids, modeField)
	b := ui.VBox(11, kids...)
	b.Align = ui.AlignStretch
	return b
}

func label12(text string) *ui.Label { return ui.Text(text, 12, ui.WeightSemibold, ui.ToneText) }

func mix(a, b ui.Color, f float64) ui.Color {
	lerp := func(x, y uint8) uint8 { return uint8(float64(x)*f + float64(y)*(1-f) + 0.5) }
	return ui.Color{R: lerp(a.R, b.R), G: lerp(a.G, b.G), B: lerp(a.B, b.B), A: 255}
}

func (p *composerReview) finish(text string) {
	p.area.SetValue(text)
	p.edited = p.area.Value
}

// newDialog makes the dialog with its Cancel and Send buttons.
func (p *composerReview) newDialog(title string, body ui.Widget) {
	p.dismiss = ui.NewButton("Cancel", "", ui.BtnGhost, func() { p.d.Close() })
	label := "Send"
	if p.direct {
		label = "Send to this console"
	}
	p.submit = ui.NewButton(label, "", ui.BtnPrimary, func() { p.send() })
	p.area.OnSubmit = func() { p.send() }
	p.d = ui.NewDialog(title, body, p.dismiss, p.submit)
	p.d.Wide = true
}

// value is the reviewed text with the console's line breaks.
func (p *composerReview) value() string {
	v := p.area.Value
	if v == p.edited && p.recovery {
		return p.text
	}
	return v
}

func (p *composerReview) refs() []startRef { return startRefs(p.targets) }

func (p *composerReview) update() {
	if p.d == nil {
		return
	}
	m, w := p.m, p.m.w
	text := p.value()
	st := statsOf(text)
	paced := p.modeSel.Value == "paced"
	pending, uncertain := w.startState(p.refs())
	p.pending, p.uncert = pending, uncertain
	var reason string
	limit := 65536
	if p.direct {
		limit = maxPasteBytes
		t := p.targets[0]
		s := w.sessions[t.ID]
		if s == nil || s.info.State != "connected" || w.targetGen(t.ID) != t.Generation && t.Generation != 0 {
			p.invalid = "This destination is no longer ready or the focused pane changed. Nothing has been sent. Cancel and paste again in the intended console."
		}
		reason = w.pacedReason(s, text, t.Generation, 2)
	} else {
		if inv := m.targetReason(p.targets); inv != "" && p.invalid == "" {
			p.invalid = inv
		}
		reason = m.composerPacedReason(p.targets, text)
	}
	blocked := p.invalid != "" || pending || uncertain || text == "" || st.bytes > limit || paced && reason != ""
	p.stats.Text = st.String()
	var status string
	switch {
	case p.invalid != "":
		status = p.invalid
	case p.direct && st.bytes > limit:
		status = "This paste exceeds the 1 MiB limit. Reduce the text before sending."
	case !p.direct && pending:
		status = "Send request pending. Closing this review does not stop commands. Do not submit again."
	case !p.direct && uncertain:
		status = p.err
		if status == "" {
			status = "Check the previous send in Runs and the recipient terminals before sending again. Some commands may already have run."
		}
	case !p.direct && st.bytes > limit:
		status = "This command-bar paste exceeds 64 KiB. Reduce the text before sending."
	case paced && reason != "":
		status = "Cannot send lines: " + reason
	case !p.direct && p.err != "":
		status = p.err
	case st.breaks > 0 && p.direct:
		status = "Line breaks may execute commands on the device. Review or edit every line before sending."
	case st.breaks > 0:
		status = "Line breaks may execute commands on the devices. Review or edit every line before sending."
	case p.direct:
		status = "The edited text contains no line breaks. It will be pasted without pressing Enter."
	default:
		status = "The edited text contains no line breaks. Raw paste adds no Enter."
	}
	if p.direct && pending {
		status = "Start request sent. Closing this review does not stop commands. Check Runs for Pause or Stop; do not submit again."
	}
	if p.direct && uncertain {
		status = "Start was not confirmed. Check Runs before sending anything again; some commands may have run."
	}
	p.status.Text = status
	p.status.Tone = ui.ToneMuted
	if blocked && text != "" || !p.direct && p.err != "" {
		p.status.Tone = ui.ToneBad
	}
	warns := pasteWarnings(text, w.interaction().PasteWarnings)
	key := ""
	for _, x := range warns {
		key += x.key + "\x00" + x.sample + "\x00"
	}
	if key != p.alertK {
		p.alertK = key
		p.alerts.Hidden = len(warns) == 0
		kids := []ui.Widget{ui.Text("Check before sending", 12, ui.WeightBold, ui.ToneText)}
		for _, x := range warns {
			line := "•  " + x.message
			if x.sample != "" {
				line += "  " + x.sample
			}
			l := ui.Text(line, 12, ui.WeightNormal, ui.ToneText)
			l.Wrap = true
			kids = append(kids, &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 6, Top: 2}}})
		}
		h := hint("Sending is still allowed. Turn warnings off in Mouse and keyboard defaults.")
		h.Size = 11
		kids = append(kids, &ui.Box{Node: ui.Node{Children: []ui.Widget{h}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 6}}})
		p.alerts.Children = kids
	}
	switch {
	case p.direct && p.err != "":
		p.modeH.Text = p.err
	case p.direct && paced && reason != "":
		p.modeH.Text = reason
	case p.direct && paced:
		note := "Pager prompts such as --More-- are answered for you (Auto pager is on)."
		if !p.options.auto {
			note = "Auto pager is off for this session, so a --More-- prompt waits for you; turn it on in the console bar to page automatically."
		}
		p.modeH.Text = "Sends each complete line literally, then waits for a fresh prompt (30-second timeout, 100 ms stable output). Blank lines are kept. " + note + " Stop or pause in Runs; stopping cannot undo commands already sent."
	case p.direct:
		p.modeH.Text = "Sends all text at once using the original paste behavior. Large command lists may overwhelm a device’s command echo."
	case paced && reason != "":
		p.modeH.Text = reason
	case paced:
		unseen := ""
		for _, t := range p.targets {
			if w.sessions[t.ID] == nil {
				unseen = "Start every recipient at an empty command prompt; terminals shown elsewhere cannot be checked here. "
			}
		}
		p.modeH.Text = "Sends each complete line literally and waits for a fresh prompt. Blank lines are kept. " + unseen + "Pause or Stop is available in Runs."
	default:
		p.modeH.Text = "Sends all reviewed text at once without waiting for prompts. No additional Enter is added; existing line breaks may run commands."
	}
	p.modeSel.Disabled = pending || uncertain
	p.area.ReadOnly = pending || uncertain
	p.resolve.Hidden = !uncertain
	p.submit.Disabled = blocked
	if paced {
		p.submit.Text = "Send lines · wait for prompt"
	} else {
		p.submit.Text = "Paste all at once"
	}
	if pending || uncertain {
		p.dismiss.Text = "Close"
	} else {
		p.dismiss.Text = "Cancel"
	}
	if w.x != nil {
		w.x.Invalidate()
	}
}

func (p *composerReview) resolveStart() {
	if !p.m.w.resolveStart(p.refs()) {
		return
	}
	p.err = ""
	if p.m.recovery != nil && sameRefs(p.m.recovery.targets, p.targets) {
		p.m.recovery = nil
		p.m.result.set("", "", false)
	}
	p.update()
}

func sameRefs(a, b []macros.Target) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Generation != b[i].Generation {
			return false
		}
	}
	return true
}

func (p *composerReview) send() {
	p.update()
	if p.submit.Disabled {
		return
	}
	text := p.value()
	if p.direct {
		p.sendDirect(text)
		return
	}
	p.m.dispatch(p, text, p.modeSel.Value)
}

// targetReason refuses recipients whose connection changed since review.
func (m *macroUI) targetReason(ts []macros.Target) string {
	for _, t := range ts {
		if m.w.targetGen(t.ID) != t.Generation {
			return targetName(t) + ": the connection changed. Cancel and review the intended recipients again."
		}
	}
	return ""
}

func (m *macroUI) composerPacedReason(ts []macros.Target, text string) string {
	if r := pacedTextReason(text, 1); r != "" {
		return r
	}
	for _, t := range ts {
		if t.Type != "ssh" && t.Type != "serial" {
			return targetName(t) + ": one line at a time requires SSH or serial. Choose raw paste for this terminal."
		}
		// A terminal shown in another window keeps that capability without
		// inventing its screen state.
		if s := m.w.sessions[t.ID]; s != nil {
			if why := m.w.pacedReason(s, text, t.Generation, 1); why != "" {
				return targetName(t) + ": " + why
			}
		}
	}
	return ""
}

// dispatch is dispatchComposer: one guarded /send for fixed recipients.
func (m *macroUI) dispatch(p *composerReview, text, method string) {
	w := m.w
	reason := ""
	if method == "paced" {
		reason = m.composerPacedReason(p.targets, text)
	}
	if inv := m.targetReason(p.targets); inv != "" || reason != "" || text == "" || len(text) > 65536 {
		p.err = inv
		if p.err == "" {
			p.err = reason
		}
		if p.err == "" {
			p.err = "Enter text no larger than 64 KiB."
		}
		if p.d != nil {
			p.update()
		} else {
			w.toast(p.err)
		}
		return
	}
	refs := p.refs()
	handle := w.beginStart(refs)
	if handle == nil {
		if p.d != nil {
			p.update()
		}
		w.toast("Check the pending or previous send in Runs and the recipient terminals before sending again.")
		if _, u := w.startState(refs); p.d == nil && u {
			if m.recovery != nil && sameRefs(m.recovery.targets, p.targets) {
				m.openRecovery()
			} else {
				m.offerRecovery(p, text, method)
			}
		}
		return
	}
	p.err = ""
	if p.d != nil {
		p.update()
	}
	req := macros.SendRequest{Targets: refs2(p.targets), Text: text, Execute: p.execute}
	if method != "" {
		req.Method = method
		auto := p.options.auto
		req.AutoPager, req.PagerKey = &auto, p.options.key
		if method == "raw" && (p.d != nil || !p.execute) {
			for _, t := range p.targets {
				if s := w.sessions[t.ID]; s != nil && s.view.Emu.BracketedPaste {
					if req.Bracketed == nil {
						req.Bracketed = map[string]bool{}
					}
					req.Bracketed[t.ID] = true
				}
			}
		}
	}
	if p.execute || method == "paced" {
		for _, t := range p.targets {
			if s := w.sessions[t.ID]; s != nil {
				s.view.ScrollToBottom()
			}
		}
	}
	app.Go(w.shell, func() (sendResult, error) {
		return w.api.sendMacro(context.Background(), req)
	}, func(res sendResult, err error) {
		defer m.renderTargets()
		if err == nil {
			err = m.checkSend(res, p.targets, method)
		}
		if err != nil {
			p.err = err.Error()
			if p.err == "" {
				p.err = "Could not confirm the send."
			}
			unc := httpUncertain(err)
			if _, ok := err.(errText); ok {
				unc = true
			}
			w.endStart(refs, handle, unc)
			w.toast(p.err)
			if p.d != nil {
				p.update()
			}
			if unc {
				m.offerRecovery(p, text, method)
			}
			return
		}
		var failures []string
		accepted := 0
		if res.Run != nil {
			m.putRun(*res.Run)
			m.renderRuns()
			m.schedule()
			for _, t := range res.Run.Targets {
				if t.Error != "" || oneOf(t.State, "failed", "disconnected", "stopped") {
					msg := t.Error
					if msg == "" {
						msg = "Not sent"
					}
					failures = append(failures, nameOf(p.targets, t.ID, t.Label)+": "+msg)
				} else {
					accepted++
				}
			}
		} else {
			for _, t := range res.Targets {
				if t.Error != "" || !t.Sent {
					msg := t.Error
					if msg == "" {
						msg = "Not sent"
					}
					failures = append(failures, nameOf(p.targets, t.ID, t.Label)+": "+msg)
				} else {
					accepted++
				}
			}
		}
		partial := len(failures) > 0 && accepted > 0
		w.endStart(refs, handle, partial)
		var names []string
		for _, t := range p.targets {
			names = append(names, targetName(t))
		}
		message := strings.Join(failures, " · ")
		if message == "" {
			if p.execute {
				message = "Sent to " + strings.Join(names, ", ")
			} else {
				message = "Pasted into " + strings.Join(names, ", ")
			}
		}
		mark := "✓"
		if len(failures) > 0 {
			mark = "!"
		}
		if res.Run != nil {
			m.result.set(mark, message+" · View output", len(failures) > 0)
			id := res.Run.ID
			m.result.run, m.result.tap = id, func() { m.showOutput(id, "") }
		} else {
			m.result.set(mark, message, len(failures) > 0)
		}
		if len(failures) > 0 {
			p.err = message
			if partial {
				p.err += " Some recipients accepted this send. Check Runs and terminals before trying again."
			}
			w.toast(p.err)
			if p.d != nil {
				p.update()
			}
			if partial {
				m.offerRecovery(p, text, method)
			}
			return
		}
		if p.execute && m.input.Value == p.original {
			m.input.SetValue("")
			m.expanded = false
			m.renderComposer()
		}
		if m.review == p && p.d != nil {
			m.review = nil
			p.d.Close()
		} else if m.review != nil && m.review != p && m.review.original == p.original && m.review.value() == text && sameRefs(m.review.targets, p.targets) {
			m.review.invalid = "This command list was already accepted. Close this review before starting another send."
			m.review.update()
		}
	})
}

func refs2(ts []macros.Target) []macros.TargetRef { return refs(ts) }

func nameOf(ts []macros.Target, id, fallback string) string {
	for _, t := range ts {
		if t.ID == id {
			return targetName(t)
		}
	}
	if fallback != "" {
		return fallback
	}
	return id
}

// checkSend is composerResult's validation: the answer must name every
// reviewed recipient once, at the reviewed generation.
func (m *macroUI) checkSend(res sendResult, ts []macros.Target, method string) error {
	expected := map[string]macros.Target{}
	for _, t := range ts {
		expected[t.ID] = t
	}
	seen := map[string]bool{}
	if method == "paced" && res.Run == nil {
		return errText("The paced send was not confirmed. Check Runs and terminals before sending again.")
	}
	if res.Run != nil {
		if res.Run.ID == "" || len(res.Run.Targets) != len(ts) {
			return errText("The send response did not confirm every recipient. Check Runs and terminals before sending again.")
		}
		for _, r := range res.Run.Targets {
			t, ok := expected[r.ID]
			if !ok || seen[r.ID] || r.Generation != t.Generation || !oneOf(r.State, "running", "paused", "completed", "failed", "disconnected", "stopped") {
				return errText("The send response did not match the reviewed connections. Check Runs and terminals before sending again.")
			}
			seen[r.ID] = true
		}
		return nil
	}
	if len(res.Targets) != len(ts) {
		return errText("The send response did not confirm every recipient. Check Runs and terminals before sending again.")
	}
	for _, r := range res.Targets {
		if _, ok := expected[r.ID]; !ok || seen[r.ID] {
			return errText("The send response did not match the reviewed connections. Check Runs and terminals before sending again.")
		}
		seen[r.ID] = true
	}
	return nil
}

func (m *macroUI) offerRecovery(p *composerReview, text, method string) {
	if p.d != nil {
		return
	}
	cp := *p
	cp.text, cp.method = text, method
	m.recovery = &cp
	m.result.set("!", "Check send status · Review the previous send before allowing another paste", true)
	m.result.tap = m.openRecovery
	m.openRecovery()
}

func (m *macroUI) openRecovery() {
	r := m.recovery
	if r == nil {
		return
	}
	if _, u := m.w.startState(startRefs(r.targets)); !u {
		m.recovery = nil
		m.result.set("", "", false)
		return
	}
	m.openReview(r.original, r.targets, r.execute, r)
}

// ---- a console's own paste review (terminal-interaction.js openReview) ----

// reviewPaste opens the paste review for one console.
func (w *Workspace) reviewPaste(s *session, text string) { w.reviewPasteFrom(s, text, true) }

func (w *Workspace) reviewPasteFrom(s *session, text string, own bool) {
	if w.x == nil || w.mac == nil {
		return
	}
	m := w.mac
	name, _ := tabLabels(s.info)
	target := macros.Target{ID: s.info.ID, Generation: w.targetGen(s.info.ID), Label: name, Type: s.info.Type, Host: s.info.Host}
	p := &composerReview{m: m, direct: true, foreign: !own, targets: []macros.Target{target}, options: w.pagerOptions()}
	dest := ui.HBox(8, iconWidget("terminal", 17, ui.ToneText), ui.Text("Destination: ", 13, ui.WeightNormal, ui.ToneText), ui.Text(name, 13, ui.WeightBold, ui.ToneText))
	dest.Gap = 0
	body := p.build(dest)
	p.newDialog("Review paste to "+name, body)
	p.finish(strings.ReplaceAll(text, "\r", "\n"))
	p.area.CaretToEnd()
	if w.pacedReason(s, p.value(), target.Generation, 2) != "" {
		p.modeSel.Value = "raw"
	}
	p.d.OnClose = func() {
		if m.review == p {
			m.review = nil
		}
	}
	m.review = p
	p.update()
	p.d.Show(w.x)
	w.x.Focus(p.area)
}

func (p *composerReview) sendDirect(text string) {
	m, w := p.m, p.m.w
	t := p.targets[0]
	s := w.sessions[t.ID]
	if s == nil {
		return
	}
	if p.modeSel.Value != "paced" {
		p.d.Close()
		w.sendPaste(s, strings.ReplaceAll(text, "\n", "\r"), !p.foreign)
		if w.x != nil {
			w.x.Focus(s.view)
		}
		return
	}
	refs := p.refs()
	handle := w.beginStart(refs)
	if handle == nil {
		p.update()
		return
	}
	p.err = ""
	p.update()
	s.view.ScrollToBottom()
	auto := p.options.auto
	req := macros.PasteRequest{Target: macros.TargetRef{ID: t.ID, Generation: t.Generation}, Text: text, AutoPager: auto, PagerKey: p.options.key}
	app.Go(w.shell, func() (macros.Run, error) {
		return w.api.pastePaced(context.Background(), req)
	}, func(run macros.Run, err error) {
		if err == nil && run.ID == "" {
			err = errText("The paced paste response was not confirmed. Check Runs before sending again.")
		}
		if err == nil {
			m.putRun(run)
			m.renderRuns()
			m.schedule()
			if run.State == "failed" {
				var msgs []string
				for _, t := range run.Targets {
					if t.Error != "" {
						msgs = append(msgs, t.Error)
					}
				}
				msg := strings.Join(msgs, " · ")
				if msg == "" {
					msg = "Paced paste was not started. Review Runs for details."
				}
				err = &engine.Error{Status: 409, Message: msg}
			}
		}
		if err != nil {
			p.err = err.Error()
			unc := httpUncertain(err)
			if _, ok := err.(errText); ok {
				unc = true
			}
			w.endStart(refs, handle, unc)
			if m.review != p {
				if unc {
					w.toast("Paced paste start was not confirmed. Check Runs before sending again.")
				} else {
					w.toast(p.err)
				}
			}
			p.update()
			return
		}
		w.endStart(refs, handle, false)
		// Owner decision (2026-11-03): starting a paste never switches the
		// Macros panel to Runs; the toast says where Pause and Stop live.
		w.shell.Toast("Paced paste started. Pause or Stop is available in Runs.", "")
		if m.review == p {
			m.review = nil
			p.d.Close()
		}
	})
}
