package terminal

// The console bar (terminal-extras.js bottomHTML, sync, clicked, changed)
// and Send to Text Editor (terminal-send-editor.js).

import (
	"math"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// EditorDocument is an open Text Editor document that Send to Text Editor
// can add text to.
type EditorDocument struct {
	ID, Name        string
	Unsaved, Active bool
	// Busy documents cannot take text now (listed, not chosen).
	Busy bool
}

// EditorInsert is one Send to Text Editor request. Document "" is a new
// document; Where is pick (a position the user chooses in the editor),
// cursor, start, end or line. The text is added as an ordinary edit: the
// document becomes unsaved and Undo removes it.
type EditorInsert struct {
	Text     string
	Title    string
	Document string
	Where    string
	Line     int
}

// Hooks the Text Editor page sets; Send to Text Editor is hidden while
// SendToEditor is nil.
var (
	EditorDocuments func(sh *app.Shell) []EditorDocument
	SendToEditor    func(sh *app.Shell, req EditorInsert) error
)

type consoleBar struct {
	lastCmd, lastBatch, sel, copy  *btn
	start, end, send, up, down     *ibtn
	include, pager, follow, review *check
	pagerKey                       *ui.Select
}

func (w *Workspace) setSessionPref(fn func(p *sessionPrefs)) {
	if s := w.current(); s != nil {
		fn(&s.out.prefs)
	}
	w.syncConsole()
}

// syncConsole shows the active session's switches and what its output
// allows.
func (w *Workspace) syncConsole() {
	c := &w.cons
	if c.lastCmd == nil {
		return
	}
	s := w.current()
	has := s != nil
	p := w.prefs(s)
	kind := "last-command"
	avail := false
	if has {
		kind = s.out.selectedKind()
		b := s.out.current()
		avail = b != nil && b.available(s.view.Emu)
	}
	c.lastCmd.Selected, c.lastBatch.Selected = kind == "last-command", kind == "last-paste"
	c.lastCmd.Disabled, c.lastBatch.Disabled = !has, !has
	for _, b := range []*ibtn{c.start, c.end} {
		b.Disabled = !avail
	}
	c.sel.Disabled, c.copy.Disabled = !avail, !avail
	c.send.Hidden = SendToEditor == nil && !w.peerSender()
	c.send.Disabled = !(avail || has && s.view.HasSelection())
	c.include.Checked, c.pager.Checked, c.follow.Checked, c.review.Checked = p.include, p.autoPager, p.autoScroll, p.pasteReview
	for _, k := range []*check{c.include, c.pager, c.follow, c.review} {
		k.Disabled = !has
	}
	c.pagerKey.Value = p.pagerKey
	c.pagerKey.Disabled = !has || !p.autoPager
	c.up.Disabled, c.down.Disabled = !has, !has
	if has {
		s.view.NoFollow = !p.autoScroll
	}
	if w.x != nil {
		w.x.Invalidate()
	}
}

func (w *Workspace) chooseOutput(kind string) {
	if s := w.current(); s != nil {
		s.out.choice = kind
		w.syncConsole()
	}
}

// followInput: typing follows the output again (Auto scroll on).
func (w *Workspace) followInput(s *session, data string) {
	if strings.HasPrefix(data, "\x1b") && !followKeysRx.MatchString(data) {
		return
	}
	if data == "\x00" || data == "\x05" || data == "\x11" || data == "\x13" {
		return
	}
	w.setFollow(s, true)
	w.syncConsole()
}

// noteInput records commands and batches from what the user sends.
func (w *Workspace) noteInput(s *session, data, origin string) {
	if s == nil || s.view.Emu.AltScreen() {
		return
	}
	switch origin {
	case "paste":
		text := strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "").Replace(data)
		s.out.notePaste(s.view.Emu, text)
	case "user":
		s.out.noteInput(s.view.Emu, data)
	default:
		return
	}
	w.syncConsole()
}

// pagerDelay lets a split explanatory suffix or confirmation finish before
// the automatic key; tests replace it.
var pagerDelay = func(w *Workspace, fn func()) func() {
	t := time.AfterFunc(35*time.Millisecond, func() { w.shell.Post(fn) })
	return func() { t.Stop() }
}

func (w *Workspace) macroOwnsPager(id string) bool {
	if w.mac == nil {
		return false
	}
	for _, r := range w.mac.runs {
		if !runActive(r) {
			continue
		}
		for _, t := range r.Targets {
			if t.ID == id && (t.State == "running" || t.State == "paused") {
				return true
			}
		}
	}
	return false
}

func (w *Workspace) pagerAllowed(s *session) bool {
	return w.prefs(s).autoPager && !w.macroOwnsPager(s.info.ID) && s.info.State == "connected" && s.view.InputEnabled
}

// schedulePager answers a recognized pager prompt once.
func (w *Workspace) schedulePager(s *session) {
	if s == nil {
		return
	}
	o := s.out
	if o.pagerCancel != nil {
		o.pagerCancel()
		o.pagerCancel = nil
	}
	st := o.pager
	if st.current() == nil || !st.ready() || !w.pagerAllowed(s) {
		return
	}
	epoch, id := st.epoch, s.info.ID
	o.pagerCancel = pagerDelay(w, func() {
		cur := w.sessions[id]
		if cur != s || o.pager != st {
			return
		}
		o.pagerCancel = nil
		now := st.current()
		if st.epoch != epoch || now == nil || !st.ready() || !w.pagerAllowed(s) {
			return
		}
		key := w.prefs(s).pagerKey
		if key != "space" && key != "enter" {
			key = now.key
		}
		data := " "
		if key == "enter" {
			data = "\r"
		}
		if err := s.input.Send([]byte(data), "pager"); err == nil {
			st.consume()
		}
	})
}

// ---- console bar actions ----

func (w *Workspace) pauseFollow(s *session) {
	w.setFollow(s, false)
	w.syncConsole()
}

func (w *Workspace) scrollConsole(bottom bool) {
	s := w.current()
	if s == nil {
		return
	}
	if bottom {
		w.setFollow(s, true)
	} else {
		w.pauseFollow(s)
		s.view.ScrollToTop()
	}
	w.syncConsole()
	if w.x != nil {
		w.x.Focus(s.view)
	}
}

// jumpOutput selects the first or last output line in the console (the
// same boundaries as Select and Copy), or shows the output when it has left
// the console.
func (w *Workspace) jumpOutput(which string) {
	s := w.current()
	if s == nil {
		return
	}
	b := s.out.current()
	if b == nil {
		return
	}
	include := w.prefs(s).include
	r := b.screen(s.view.Emu, include)
	w.pauseFollow(s)
	if r == nil {
		w.outputPreview(s, b, which, include)
		return
	}
	start, end := r.start, r.start
	if which == "end" {
		start = max(r.start, r.end)
		end = start
	}
	if n := len(r.lines); n > 0 {
		l := r.lines[0]
		if which == "end" {
			l = r.lines[n-1]
		}
		start, end = l.start, l.end
	}
	s.view.SelectRows(start, end)
	if which == "end" {
		s.view.ScrollToLine(end)
	} else {
		s.view.ScrollToLine(start)
	}
	if w.x != nil {
		w.x.Focus(s.view)
	}
	w.syncConsole()
}

// latestBatch is the toolbar's Jump to latest command batch.
func (w *Workspace) latestBatch() {
	s := w.current()
	if s == nil {
		return
	}
	s.out.choice = "last-paste"
	if s.out.current() == nil {
		w.shell.Toast("No command batch has been captured in this terminal yet.", "")
		return
	}
	w.jumpOutput("start")
}

func (w *Workspace) stepBatch(delta int) {
	if s := w.current(); s != nil && s.out.step(delta) != nil {
		w.jumpOutput("start")
	}
}

// selectOutput selects the output in the console when exactly that text is
// on consecutive rows there; otherwise it shows it in a text window.
func (w *Workspace) selectOutput() {
	s := w.current()
	if s == nil {
		return
	}
	b := s.out.current()
	include := w.prefs(s).include
	shown := b.screen(s.view.Emu, include)
	res := b.output(s.view.Emu, include)
	if shown == nil && res != nil && res.text != "" {
		w.outputPreview(s, b, "select", include)
		return
	}
	if res == nil || res.text == "" {
		w.shell.Toast("No retained output is available for this block yet.", "")
		return
	}
	w.pauseFollow(s)
	contiguous := shown != nil && shown.text == res.text && len(shown.lines) > 0
	if contiguous {
		for i := 1; i < len(shown.lines); i++ {
			if shown.lines[i].start != shown.lines[i-1].end+1 {
				contiguous = false
			}
		}
	}
	if contiguous {
		first, last := shown.lines[0], shown.lines[len(shown.lines)-1]
		s.view.SelectRows(first.start, last.end)
		s.view.ScrollToLine(first.start)
		if w.x != nil {
			w.x.Focus(s.view)
		}
		w.syncConsole()
		return
	}
	reason := "The captured output differs from the text still in the terminal. Select or copy it here."
	if shown != nil && shown.text == res.text {
		reason = "The output is separated by other terminal lines. Select it here without including those lines."
	}
	if res.truncated {
		reason = "This window received a shortened output archive. The retained portion is shown. " + reason
	}
	w.outputDialog("Select output", reason, res.text, "select", include)
}

func outputLabel(include bool) string {
	if include {
		return "Output with command lines included"
	}
	return "Output with recognized command echoes excluded"
}

// outputPreview is the Command output window for output that left the
// console.
func (w *Workspace) outputPreview(s *session, b *outBlock, which string, include bool) {
	res := b.output(s.view.Emu, include)
	if res == nil || res.text == "" {
		w.shell.Toast("No captured output is available for this block yet.", "")
		return
	}
	note := "This output is retained separately from the console scrollback."
	if res.truncated {
		note = "This window received a shortened output archive. The retained portion is shown."
	}
	w.outputDialog("Command output", note, res.text, which, include)
}

func (w *Workspace) outputDialog(title, note, text, which string, include bool) {
	if w.x == nil {
		return
	}
	area := ui.NewTextArea("", nil)
	area.Mono, area.ReadOnly, area.FixedH = true, true, 320
	area.Node.Label = outputLabel(include)
	area.SetValue(text)
	body := ui.VBox(12, hint(note), mfield(outputLabel(include), area))
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	d = ui.NewDialog(title, body,
		ui.NewButton("Close", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton("Copy output", "copy", ui.BtnPrimary, func() { w.copyText(area.Value, false) }))
	d.Wide = true
	d.Show(w.x)
	n := len([]rune(text))
	switch which {
	case "select":
		area.Select(0, n)
	case "end":
		at := strings.LastIndex(text, "\n") + 1
		area.Select(len([]rune(text[:at])), n)
	default:
		end := strings.Index(text, "\n")
		if end < 0 {
			end = len(text)
		}
		area.Select(0, len([]rune(text[:end])))
	}
	w.x.Focus(area)
}

func (w *Workspace) copyText(text string, truncated bool) {
	if w.x == nil || w.x.Host == nil || text == "" {
		return
	}
	w.x.Host.SetClipboardText(text)
	if truncated {
		w.shell.Toast("Copied the retained portion. This window received a shortened output archive.", "")
	}
}

func (w *Workspace) copyOutput() {
	s := w.current()
	if s == nil {
		return
	}
	res := s.out.current().output(s.view.Emu, w.prefs(s).include)
	if res == nil || res.text == "" {
		w.shell.Toast("No retained output is available for this block yet.", "")
		return
	}
	w.copyText(res.text, res.truncated)
}

// ---- Send to Text Editor ----

func countLines(text string) int { return strings.Count(text, "\n") + 1 }

func describeText(text string) string {
	n := countLines(text)
	unit := " lines"
	if n == 1 {
		unit = " line"
	}
	return groupDigits(uint64(n)) + unit + " · " + groupDigits(uint64(len([]rune(text)))) + " characters"
}

// radio is one choice of a group (the page's toggle-row radios).
type radio struct {
	ui.Node
	Text, Help string
	Checked    bool
	OnPick     func()
}

func newRadio(text, help string, on bool, fn func()) *radio {
	r := &radio{Text: text, Help: help, Checked: on, OnPick: fn}
	r.Focusable, r.Cursor, r.Label = true, ui.CursorHand, text
	return r
}

func (r *radio) font(x *ui.Ctx) ui.Font { return x.Theme.SansFont(13, ui.WeightNormal) }
func (r *radio) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	w := 4 + 14 + 8 + x.Measure(r.font(x), r.Text).W
	if r.Help != "" {
		w += 4 + x.Measure(x.Theme.SansFont(12, ui.WeightNormal), r.Help).W
	}
	return ui.Size{W: math.Ceil(w), H: 24}
}
func (r *radio) Layout(_ *ui.Ctx, b ui.Rect) { r.Bounds = b }
func (r *radio) Paint(x *ui.Ctx, cv ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	dot := ui.Rect{X: b.X + 2, Y: math.Round(b.Y + (b.H-14)/2), W: 14, H: 14}
	fg, muted := t.Text, t.Muted
	if r.Disabled {
		fg, muted = fg.WithAlpha(0.55), muted.WithAlpha(0.55)
	}
	if r.Checked {
		cv.FillRoundRect(dot, 7, t.Accent)
		cv.FillRoundRect(ui.Rect{X: dot.X + 4, Y: dot.Y + 4, W: 6, H: 6}, 3, t.PrimaryText)
	} else {
		cv.FillRoundRect(dot, 7, t.Input)
		cv.StrokeRoundRect(dot, 7, 1, t.Faint)
	}
	at := dot.Right() + 8
	ui.TextCentered(cv, r.font(x), fg, at, b, r.Text)
	if r.Help != "" {
		at += x.Measure(r.font(x), r.Text).W + 4
		ui.TextCentered(cv, x.Theme.SansFont(12, ui.WeightNormal), muted, at, b, r.Help)
	}
	if x.FocusVisible(r) {
		ring(cv, x, dot)
	}
}
func (r *radio) Event(x *ui.Ctx, e *ui.Event) bool {
	return click(x, e, &r.Node, func() {
		if r.OnPick != nil {
			r.OnPick()
		}
	})
}

func legend(text string) *ui.Label { return ui.Text(text, 13, ui.WeightBold, ui.ToneText) }

// sendToEditor opens Send to Text Editor: the chosen output or the selected
// terminal text, to a new or an open document. The text is captured now;
// nothing reaches the editor until Send.
func (w *Workspace) sendToEditor() {
	s := w.current()
	peer := w.peerSender()
	if s == nil || SendToEditor == nil && !peer || w.x == nil {
		return
	}
	selection := strings.ReplaceAll(strings.ReplaceAll(s.view.SelectionText(), "\r\n", "\n"), "\r", "\n")
	output, truncated := "", false
	if res := s.out.current().output(s.view.Emu, w.prefs(s).include); res != nil {
		output, truncated = res.text, res.truncated
	}
	if output == "" && selection == "" {
		w.shell.Toast("No retained output or selected text to send yet.", "")
		return
	}
	kind := "Last command output"
	if s.out.selectedKind() == "last-paste" {
		kind = "Last batch output"
	}
	if peer {
		// Standalone Terminal: the documents are those of the app the
		// engine picks (the Text Editor app, or the main window).
		w.peerEditorTargets(func(info peerTargets) {
			if w.current() == s {
				w.openSendToEditor(s, selection, output, kind, truncated, peerDocs(info), &info)
			}
		})
		return
	}
	var docs []EditorDocument
	if EditorDocuments != nil {
		docs = EditorDocuments(w.shell)
	}
	w.openSendToEditor(s, selection, output, kind, truncated, docs, nil)
}

// openSendToEditor is the Send to Text Editor dialog; peer is the other
// app's answer in the standalone Terminal (nil inside one window).
func (w *Workspace) openSendToEditor(s *session, selection, output, kind string, truncated bool, docs []EditorDocument, peer *peerTargets) {
	var active *EditorDocument
	for i := range docs {
		if !docs[i].Busy && (active == nil || docs[i].Active && !active.Active) {
			active = &docs[i]
		}
	}
	useOutput := output != ""
	existing := active != nil
	errB := newErrorBox()
	desc := func(text, none string) string {
		if text == "" {
			return "(" + none + ")"
		}
		return "(" + describeText(text) + ")"
	}
	outR := newRadio(kind, desc(output, "nothing retained yet"), useOutput, nil)
	selR := newRadio("Selected terminal text", desc(selection, "nothing selected"), !useOutput, nil)
	outR.Disabled, selR.Disabled = output == "", selection == ""
	newHelp := ""
	newR := newRadio("New document", newHelp, !existing, nil)
	openHelp := ""
	if len(docs) == 0 {
		openHelp = "(none open)"
	}
	openR := newRadio("Open document", openHelp, existing, nil)
	openR.Disabled = active == nil
	var opts []ui.Option
	for i, d := range docs {
		label := strconv.Itoa(i+1) + ". " + d.Name
		if d.Unsaved {
			label += " (unsaved)"
		}
		if d.Busy {
			label += " · unavailable"
		}
		opts = append(opts, ui.Option{Value: d.ID, Text: label})
	}
	chosen := ""
	if active != nil {
		chosen = active.ID
	}
	docSel := ui.NewSelect(opts, chosen, nil)
	docSel.Label = "Document"
	where := ui.NewSelect([]ui.Option{
		{Value: "pick", Text: "A position I choose in the editor"},
		{Value: "cursor", Text: "The document’s current cursor"},
		{Value: "end", Text: "The end of the document"},
		{Value: "start", Text: "The start of the document"},
		{Value: "line", Text: "The start of line…"},
	}, "pick", nil)
	where.Label = "Insert at"
	line := ui.NewTextField("1", nil)
	line.SetValue("1")
	lineRow := mfield("Line number", line)
	docRow, whereRow := mfield("Document", docSel), mfield("Insert at", where)
	sync := func() {
		outR.Checked, selR.Checked = useOutput, !useOutput
		newR.Checked, openR.Checked = !existing, existing
		docSel.Disabled, where.Disabled = !existing, !existing
		lineRow.Hidden = !existing || where.Value != "line"
		w.x.Invalidate()
	}
	outR.OnPick = func() { useOutput = true; sync() }
	selR.OnPick = func() { useOutput = false; sync() }
	newR.OnPick = func() { existing = false; sync() }
	openR.OnPick = func() { existing = true; sync() }
	where.OnChange = func(string) { sync() }
	sendKids := []ui.Widget{legend("Send"), outR, selR}
	if truncated {
		sendKids = append(sendKids, hint("Only the retained part of a long output is available."))
	}
	sendSet := ui.VBox(4, sendKids...)
	toKids := []ui.Widget{legend("To")}
	peerName := ""
	if peer != nil {
		peerName = peer.Name
		if peerName == "" {
			peerName = peerEditorName
		}
		toKids[0] = legend("To " + peerName)
		if !peer.Running {
			toKids = append(toKids, hint(peerName+" is not open. It opens when you choose Send to editor."))
		}
		if peer.Note != "" {
			toKids = append(toKids, hint(peer.Note))
		}
	}
	toKids = append(toKids, newR, openR, docRow, whereRow, lineRow)
	toSet := ui.VBox(4, toKids...)
	for _, b := range []*ui.Box{sendSet, toSet} {
		b.Align = ui.AlignStretch
	}
	body := ui.VBox(14, errB.Box, sendSet, toSet, hint("The Text Editor opens with the text added as an ordinary edit: the document is marked unsaved and Undo removes it."))
	body.Align = ui.AlignStretch
	label := s.info.Label
	if label == "" {
		label = s.info.Host
	}
	if label == "" {
		label = s.info.SerialPort
	}
	if label == "" {
		label = "Terminal"
	}
	var d *ui.Dialog
	send := ui.NewButton("Send to editor", "", ui.BtnPrimary, func() {
		text := selection
		if useOutput {
			text = output
		}
		req := EditorInsert{Text: text, Title: label}
		if existing {
			req.Document, req.Where = docSel.Value, where.Value
			for _, doc := range docs {
				if doc.ID == req.Document && doc.Busy {
					errB.show("That document cannot take text right now. Choose another one.")
					return
				}
			}
			if req.Where == "line" {
				n, err := strconv.Atoi(strings.TrimSpace(line.Value))
				if err != nil || n < 1 {
					errB.show("Enter a line number of 1 or more.")
					return
				}
				req.Line = n
			}
		}
		if peer != nil {
			if len(text) > maxPeerEditorSend {
				errB.show("Send no more than 8 MiB of text to the Text Editor at a time. Select a smaller part.")
				return
			}
			source := kind
			if !useOutput {
				source = "Selected terminal text"
			}
			payload := map[string]any{"target": "new", "text": text, "label": source + " from " + label}
			target := "a new document"
			if existing {
				payload["target"], payload["where"] = req.Document, req.Where
				if req.Where == "line" {
					payload["line"] = req.Line
				}
				target = ""
				for _, doc := range docs {
					if doc.ID == req.Document {
						target = doc.Name
					}
				}
				if target == "" {
					errB.show("That document is no longer open. Choose another.")
					return
				}
			}
			d.Close()
			go w.peerSend().send(payload, target, peerName)
			return
		}
		if err := SendToEditor(w.shell, req); err != nil {
			errB.show(err.Error())
			return
		}
		d.Close()
	})
	d = ui.NewDialog("Send to Text Editor", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), send)
	d.Wide = true
	sync()
	d.Show(w.x)
}
