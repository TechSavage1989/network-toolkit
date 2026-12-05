package terminal

// Send to terminal from the Text Editor (editor-send-terminal.js): a small
// dialog chooses the selection or the whole document and a connected
// session of this window. Sending shows the Terminal on that session and
// enters the text through the console's paste path (pasteText): the paste
// review, paste warnings, bracketed paste and the 1 MiB limit apply, and no
// Enter is added. Nothing is sent from the dialog itself.

import (
	"errors"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// EditorSend is what the Text Editor offers to send.
type EditorSend struct {
	// Name is the document's name.
	Name string
	// Selection is the selected text ("" when nothing is selected) and
	// Content the whole document ("" when it is empty or not available).
	Selection, Content string
	// Stamp, when set, is read when the dialog opens and again at Send; a
	// different value means the document changed (the dialog then asks to
	// open it again).
	Stamp func() string
	// HideFloating hides a floating editor before the Terminal shows.
	HideFloating func()
}

// maxEditorSend is MAX_BYTES: 1 MiB at a time.
const maxEditorSend = 1 << 20

// workspaces maps each window's Shell to its Terminal page (window thread).
var workspaces = map[*app.Shell]*Workspace{}

// lastEditorTarget is lastTarget: the session chosen last.
var lastEditorTarget string

// SendFromEditor opens Send to terminal over the window of sh. It returns
// the reason when the dialog cannot open (no Terminal, no connected session).
func SendFromEditor(sh *app.Shell, req EditorSend) error {
	w := workspaces[sh]
	if sh != nil && sh.View() != nil && sh.View().Kind == app.ViewTerminal {
		return errors.New("Open the main window to send text to a terminal.")
	}
	if w == nil || w.x == nil {
		return errors.New("Open Terminal and connect a session, then choose Send to terminal again.")
	}
	return w.openEditorSend(req)
}

// editorTargets is targets(): connected sessions shown and owned by this
// window, in tab order.
func (w *Workspace) editorTargets() []*session {
	var out []*session
	for _, id := range w.order {
		s := w.sessions[id]
		if s != nil && s.info.State == "connected" && w.shown(s) && w.canMutate(s) && !s.busy {
			out = append(out, s)
		}
	}
	return out
}

func kindName(t string) string {
	switch t {
	case "ssh":
		return "SSH"
	case "telnet":
		return "Telnet"
	case "serial":
		return "Serial"
	case "powershell":
		return "PowerShell"
	case "cmd":
		return "Command Prompt"
	}
	return ""
}

func (w *Workspace) openEditorSend(req EditorSend) error {
	list := w.editorTargets()
	if len(list) == 0 {
		return errors.New("No terminal session is connected in this window. Connect one in Terminal, then choose Send to terminal again.")
	}
	chosen := list[0]
	for _, s := range list {
		if s.info.ID == w.active {
			chosen = s
		}
	}
	for _, s := range list {
		if s.info.ID == lastEditorTarget {
			chosen = s
		}
	}
	stamp := ""
	if req.Stamp != nil {
		stamp = req.Stamp()
	}
	useSel := req.Selection != ""
	selHelp, docHelp := "(nothing selected)", "(empty)"
	if useSel {
		selHelp = "(" + describeText(req.Selection) + ")"
	}
	if req.Content != "" {
		docHelp = "(" + describeText(req.Content) + ")"
	}
	selR := newRadio("Selection", selHelp, useSel, nil)
	docR := newRadio("Whole document", docHelp, !useSel, nil)
	selR.Disabled, docR.Disabled = !useSel, req.Content == ""
	selR.OnPick = func() { useSel = true; selR.Checked, docR.Checked = true, false; w.x.Invalidate() }
	docR.OnPick = func() { useSel = false; selR.Checked, docR.Checked = false, true; w.x.Invalidate() }
	var opts []ui.Option
	for _, s := range list {
		name, _ := tabLabels(s.info)
		if k := kindName(s.info.Type); k != "" {
			name += " · " + k
		}
		opts = append(opts, ui.Option{Value: s.info.ID, Text: name})
	}
	target := ui.NewSelect(opts, chosen.info.ID, nil)
	target.Label = "Terminal session"
	errB := newErrorBox()
	sendSet := ui.VBox(4, legend("Send"), selR, docR)
	sendSet.Align = ui.AlignStretch
	body := ui.VBox(12, sendSet, mfield("Terminal session", target),
		hint("The Terminal opens on this session and the text is entered as a paste, using your Terminal paste settings. Text with line breaks is shown for review first when Review multi-line paste is on. Line breaks can run commands."),
		errB.Box)
	body.Align = ui.AlignStretch
	var d *ui.Dialog
	send := ui.NewButton("Send to terminal", "", ui.BtnPrimary, func() {
		text := req.Content
		if useSel {
			text = req.Selection
		}
		switch {
		case text == "":
			errB.show("There is no text to send.")
			return
		case len(text) > maxEditorSend:
			errB.show("Send no more than 1 MiB at a time. Select a smaller part of the document.")
			return
		case req.Stamp != nil && req.Stamp() != stamp:
			errB.show("The document changed after this dialog opened. Cancel and choose Send to terminal again.")
			return
		}
		s := w.sessions[target.Value]
		if s == nil || s.info.State != "connected" || !w.shown(s) || !w.canMutate(s) {
			errB.show("That terminal session is no longer connected. Choose another session.")
			return
		}
		lastEditorTarget = s.info.ID
		d.Close()
		if req.HideFloating != nil {
			req.HideFloating()
		}
		w.deliver(s, text)
	})
	d = ui.NewDialog("Send to terminal", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), send)
	d.Show(w.x)
	return nil
}

// deliver is deliver(): show the Terminal on the session and paste the text
// as pasteText does (never an added Enter). It returns "review" when the
// paste review shows the text and "sent" otherwise (the report:true
// outcomes of editor-send-terminal.js).
func (w *Workspace) deliver(s *session, text string) string {
	w.shell.Show("terminal")
	w.showInPane(s.info.ID)
	w.sync()
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\r"), "\n", "\r")
	if w.prefs(s).pasteReview && strings.Contains(text, "\r") || len(pasteWarnings(text, w.interaction().PasteWarnings)) > 0 {
		w.reviewPasteFrom(s, text, false)
		return "review"
	}
	w.sendPaste(s, text, false)
	if w.x != nil {
		w.x.Focus(s.view)
	}
	return "sent"
}
