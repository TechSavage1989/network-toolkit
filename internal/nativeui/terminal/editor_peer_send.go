package terminal

// Send to terminal from the standalone Text Editor (openPeer and send of
// editor-send-terminal.js and peer-send.js): the sessions are those of the
// receiver the engine picks (the standalone Terminal, or the main window).
// When nothing runs, the Terminal is opened with no question; a session has
// to be connected there first, and nothing connects one. The other app
// enters the text through its own paste path.

import (
	"context"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// PeerEngine is the engine calls peer send needs (engine.Client).
type PeerEngine interface {
	Get(ctx context.Context, path string, out any) error
	Post(ctx context.Context, path string, body, out any) error
}

type peerTargets struct {
	Name     string `json:"name"`
	Receiver string `json:"receiver"`
	Running  bool   `json:"running"`
	Ready    bool   `json:"ready"`
	Note     string `json:"note"`
	Targets  []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Type      string `json:"type"`
		Connected bool   `json:"connected"`
		Unsaved   bool   `json:"unsaved"`
		Busy      bool   `json:"busy"`
		Active    bool   `json:"active"`
	} `json:"targets"`
}

type peerReply struct {
	RequestID string `json:"requestId"`
	State     string `json:"state"`
	Outcome   string `json:"outcome"`
	Name      string `json:"name"`
	Note      string `json:"note"`
	Message   string `json:"message"`
	Local     bool   `json:"local"`
}

// PeerSend runs on the UI thread of x; post queues a function there and
// note shows a toast ("", "success" or "error").
type PeerSend struct {
	X      *ui.Ctx
	Engine PeerEngine
	Post   func(func())
	Note   func(text, kind string)
	// Interval is the result poll (300 ms when 0).
	Interval time.Duration
}

const peerTerminalName = "Network Toolkit Terminal"

func (p *PeerSend) modalOpen() bool {
	if p.X == nil || p.X.UI == nil {
		return false
	}
	for _, o := range p.X.UI.Overlays() {
		if o.Modal {
			return true
		}
	}
	return false
}

func (p *PeerSend) call(get bool, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if get {
		return p.Engine.Get(ctx, "/api/peer-send/"+path, out)
	}
	return p.Engine.Post(ctx, "/api/peer-send/"+path, body, out)
}

// Open is openPeer: it lists the sessions (opening the Terminal when
// nothing runs) and shows the dialog. Call it on the UI thread.
func (p *PeerSend) Open(req EditorSend) {
	stamp := ""
	if req.Stamp != nil {
		stamp = req.Stamp()
	}
	go func() {
		var info peerTargets
		if err := p.call(true, "targets", nil, &info); err != nil {
			p.Post(func() { p.Note(err.Error(), "error") })
			return
		}
		if !info.Running {
			p.Post(func() { p.Note("Opening "+peerTerminalName+"…", "") })
			if err := p.call(false, "open", map[string]any{}, nil); err != nil {
				p.Post(func() { p.Note(err.Error()+" Nothing was sent; your document is unchanged.", "error") })
				return
			}
			if err := p.call(true, "targets", nil, &info); err != nil {
				p.Post(func() { p.Note(err.Error(), "error") })
				return
			}
		}
		p.Post(func() { p.show(req, stamp, info) })
	}()
}

func (p *PeerSend) show(req EditorSend, stamp string, info peerTargets) {
	name := info.Name
	if name == "" {
		name = peerTerminalName
	}
	// Whatever dialog the user opened meanwhile is never replaced.
	if p.modalOpen() {
		p.Note(name+" is open. A dialog is open here, so Send to terminal was not shown and nothing was sent. Close the dialog, then choose Send to terminal again.", "")
		return
	}
	if info.Note != "" {
		p.Note(info.Note, "")
	}
	type target struct{ id, name string }
	var list []target
	chosen := ""
	for _, t := range info.Targets {
		if !t.Connected {
			continue
		}
		label := t.Name
		if k := kindName(t.Type); k != "" {
			label += " · " + k
		}
		list = append(list, target{t.ID, label})
		if t.Active && chosen == "" {
			chosen = t.ID
		}
	}
	if !info.Running || len(list) == 0 {
		what, next := name+" is not open.", "Choose Send to terminal again in a moment."
		if info.Running && info.Ready {
			what, next = "No terminal session is connected in "+name+".", "Connect one there, then choose Send to terminal again."
		} else if info.Running {
			what = name + " is not ready yet."
		}
		body := ui.VBox(8, ui.Text(what, 13, ui.WeightNormal, ui.ToneText), hint(next))
		body.Align = ui.AlignStretch
		var d *ui.Dialog
		foot := []ui.Widget{}
		if info.Running && info.Receiver == "standalone" {
			foot = append(foot, ui.NewButton("Show Terminal", "", ui.BtnGhost, func() {
				go func() { _ = p.call(false, "open", map[string]any{}, nil) }()
			}))
		}
		foot = append(foot, ui.NewButton("OK", "", ui.BtnPrimary, func() { d.Close() }))
		d = ui.NewDialog("Send to terminal", body, foot...)
		d.Show(p.X)
		return
	}
	for _, t := range list {
		if t.id == lastEditorTarget {
			chosen = t.id
		}
	}
	if chosen == "" {
		chosen = list[0].id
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
	selR.OnPick = func() { useSel = true; selR.Checked, docR.Checked = true, false; p.X.Invalidate() }
	docR.OnPick = func() { useSel = false; selR.Checked, docR.Checked = false, true; p.X.Invalidate() }
	var opts []ui.Option
	names := map[string]string{}
	for _, t := range list {
		opts = append(opts, ui.Option{Value: t.id, Text: t.name})
		names[t.id] = t.name
	}
	sel := ui.NewSelect(opts, chosen, nil)
	sel.Label = "Terminal session"
	errB := newErrorBox()
	sendSet := ui.VBox(4, legend("Send"), selR, docR)
	sendSet.Align = ui.AlignStretch
	body := ui.VBox(12, sendSet, mfield("Terminal session", sel),
		hint(name+" opens on this session and the text is entered as a paste, using its paste settings. Text with line breaks is shown there for review first when Review multi-line paste is on. Line breaks can run commands."),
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
		id := sel.Value
		if _, ok := names[id]; !ok {
			errB.show("Choose a terminal session.")
			return
		}
		lastEditorTarget = id
		d.Close()
		go p.send(map[string]any{"session": id, "text": text}, names[id], name)
	})
	d = ui.NewDialog("Send to terminal", body, ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }), send)
	d.Show(p.X)
}

// send is send() of peer-send.js: queue the payload ({session, text} to a
// terminal, {target, where, line, text, label} to the Text Editor), then
// wait for the other app's answer and say what happened. target names where
// the text goes ("a new document", a session or a document).
func (p *PeerSend) send(payload map[string]any, target, name string) {
	note := func(text, kind string) { p.Post(func() { p.Note(text, kind) }) }
	var queued peerReply
	if err := p.call(false, "send", payload, &queued); err != nil {
		note(err.Error(), "error")
		return
	}
	if queued.Name != "" {
		name = queued.Name
	}
	if queued.Note != "" {
		note(queued.Note, "")
	}
	noted := queued.State == "starting"
	if noted {
		note("Opening "+name+"… The text is sent when it is ready.", "")
	}
	interval := p.Interval
	if interval == 0 {
		interval = 300 * time.Millisecond
	}
	began := time.Now()
	for {
		time.Sleep(interval)
		var reply peerReply
		if err := p.call(true, "result?requestId="+queued.RequestID, nil, &reply); err != nil {
			reply = peerReply{State: "lost", Message: err.Error()}
		}
		switch reply.State {
		case "starting":
			began = time.Now()
			continue
		case "done":
			msg := "Sent to " + target + " in " + name + "."
			switch reply.Outcome {
			case "review":
				msg = name + " is showing the text for review before it goes to " + target + "."
			case "pick":
				msg = name + " is asking where the text goes in " + target + "."
			}
			note(msg, "success")
			return
		case "queued", "taken":
		default:
			msg := reply.Message
			if msg == "" {
				msg = "The text was not accepted."
			}
			if !reply.Local || reply.Message == "" {
				msg = name + ": " + msg
			}
			note(msg, "error")
			return
		}
		if !noted && time.Since(began) > 2500*time.Millisecond {
			noted = true
			note("Waiting for "+name+" to take the text…", "")
		}
		if time.Since(began) > 75*time.Second {
			note(name+" did not confirm the text. Check that window.", "error")
			return
		}
	}
}
