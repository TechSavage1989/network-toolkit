package editor

import (
	"errors"
	"math"
	"regexp"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// Detach and Move / merge (editor-windows.js mount, render, showMenu): two
// toolbar buttons after Compare while separate editor windows are available,
// and the "Move or merge documents" box over the editor.

type viewInfo struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Name  string `json:"name"`
}

var attentionWords = regexp.MustCompile(`(?i)failed|rejected|uncertain|unavailable|could not|cannot|waiting|finish|restarted|not confirmed|protected`)

// windowChoices is render()'s destination list.
func (w *windowSync) windowChoices() []ui.Option {
	out := []ui.Option{{Value: "new", Text: "New editor window"}}
	if w.self != "" {
		out = append(out, ui.Option{Value: "main", Text: "Main workspace"})
	}
	for _, v := range w.views {
		if v.ID == w.self || v.State == "closed" || v.State == "returned" {
			continue
		}
		name := v.Name
		if name == "" {
			id := v.ID
			if len(id) > 6 {
				id = id[:6]
			}
			name = "Editor window " + id
		}
		out = append(out, ui.Option{Value: v.ID, Text: name})
	}
	return out
}

// syncWindowButtons is render() for the two toolbar buttons.
func (e *Editor) syncWindowButtons() {
	det, mm := e.buttons["detach"], e.buttons["moveMerge"]
	if det == nil || mm == nil {
		return
	}
	w := e.win
	on := w != nil && w.available
	det.Hidden, mm.Hidden = !on, !on
	if !on {
		e.closeWindowMenu()
		return
	}
	det.Disabled = w.busy() || e.closing
	label := "Open separately"
	if len(e.docs) > 0 {
		label = "Detach editor"
	}
	det.Label, det.Tooltip = label, label
	det.Text = label
	if label == "Detach editor" {
		det.Text = "Detach"
	}
	w.mu.Lock()
	pending := len(w.outgoing)
	w.mu.Unlock()
	msg := w.err
	if msg == "" {
		msg = "Move a tab or all documents without creating competing copies."
	}
	text := "Move / merge"
	status := "idle"
	switch {
	case pending > 0:
		text, status = "Move pending · details", "pending"
	case w.incoming > 0:
		text, status = "Receive pending · details", "pending"
	case w.err != "" && attentionWords.MatchString(w.err):
		text, status = "Window needs attention", "attention"
	}
	mm.Text = text
	mm.Label, mm.Tooltip = "Move or merge documents. "+msg, "Move or merge documents. "+msg
	// With icon buttons a pending move or a problem still shows its words.
	mm.setLabels(e.labels)
	if status != "idle" && !e.labels {
		mm.Icon, mm.IconOnly = mm.icon, false
	}
	if e.winMenu != nil {
		e.winMenu.render()
	}
}

// windowMenu is the open "Move or merge documents" box.
type windowMenu struct {
	e       *Editor
	box     *ui.Box
	dest    *ui.Select
	moveTab *ui.Button
	moveAll *ui.Button
	cancel  *ui.Button
	message *ui.Label
	choices string
	close   func()
}

func (e *Editor) toggleWindowMenu() {
	if e.winMenu != nil {
		e.closeWindowMenu()
		return
	}
	if e.x == nil || e.x.UI == nil || e.win == nil || !e.win.available {
		return
	}
	m := &windowMenu{e: e}
	title := ui.Text("Move or merge documents", 12, ui.WeightBold, ui.ToneText)
	title.Grow = 1
	closeBtn := ui.NewButton("Close", "", ui.BtnGhost, e.closeWindowMenu)
	closeBtn.Small, closeBtn.Label = true, "Close move menu"
	help := ui.Text("Drag tabs to reorder or away to detach. Hold Alt before dragging to another editor window, or choose its destination below.", 12, ui.WeightNormal, ui.ToneText)
	help.Wrap = true
	m.dest = ui.NewSelect(e.win.windowChoices(), "new", nil)
	m.dest.Label = "Destination editor window"
	destLabel := ui.Text("Destination", 12, ui.WeightNormal, ui.ToneText)
	run := func(all bool) func() {
		return func() {
			list := e.docs
			if !all {
				if e.active == nil {
					return
				}
				list = []*Document{e.active}
			}
			dest := m.dest.Value
			e.closeWindowMenu()
			e.win.move(append([]*Document(nil), list...), dest, func(err error) {
				if err != nil {
					e.win.err = err.Error()
					e.setMessage(err.Error(), true)
					e.syncWindowButtons()
				}
			})
		}
	}
	m.moveTab = ui.NewButton("Move tab", "", ui.BtnGhost, run(false))
	m.moveAll = ui.NewButton("Move all / detach editor", "", ui.BtnGhost, run(true))
	m.cancel = ui.NewButton("Cancel pending move", "", ui.BtnGhost, func() { e.closeWindowMenu(); e.win.cancelMoves() })
	for _, b := range []*ui.Button{m.moveTab, m.moveAll, m.cancel} {
		b.Small = true
	}
	m.message = ui.Text("", 12, ui.WeightNormal, ui.ToneMuted)
	m.message.Wrap = true
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{title, closeBtn}}, Axis: ui.AxisRow, Align: ui.AlignCenter}
	row := &ui.Box{Node: ui.Node{Children: []ui.Widget{m.moveTab, m.moveAll, m.cancel}}, Axis: ui.AxisRow, Gap: 7, Wrap: true}
	field := ui.VBox(6, destLabel, m.dest)
	m.box = &ui.Box{Node: ui.Node{Children: []ui.Widget{head, help, field, row, m.message}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 12}
	m.box.Label = "Move or merge documents"
	m.box.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: 9, Padding: ui.Uniform(14)}
	}
	m.render()
	e.winMenu = m
	if mm := e.buttons["moveMerge"]; mm != nil {
		mm.expanded = true
	}
	area := func() ui.Rect { return e.Bounds }
	m.close = e.x.UI.Open(&ui.Overlay{Widget: m.box, Modal: true, Dismiss: e.closeWindowMenu, Place: func(x *ui.Ctx, win ui.Rect) ui.Rect {
		r := area()
		if r.W <= 0 {
			r = win
		}
		pad := 12.0
		if r.W <= 600 {
			pad = 7
		}
		w := math.Min(430, r.W-2*pad)
		h := math.Min(m.box.Measure(x, ui.Size{W: w, H: math.Inf(1)}).H, r.H-2*pad)
		return ui.Rect{X: math.Round(r.X + (r.W-w)/2), Y: math.Round(r.Y + (r.H-h)/2), W: w, H: h}
	}})
	e.x.Focus(m.dest)
	e.invalidate()
}

func (e *Editor) closeWindowMenu() {
	m := e.winMenu
	if m == nil {
		return
	}
	e.winMenu = nil
	if mm := e.buttons["moveMerge"]; mm != nil {
		mm.expanded = false
	}
	if m.close != nil {
		m.close()
	}
	e.invalidate()
}

// render keeps the box's choices and buttons current.
func (m *windowMenu) render() {
	e, w := m.e, m.e.win
	opts := w.windowChoices()
	sig := ""
	for _, o := range opts {
		sig += o.Value + "\x00" + o.Text + "\x01"
	}
	if sig != m.choices {
		prev := m.dest.Value
		m.dest.Options = opts
		m.dest.Value = "new"
		for _, o := range opts {
			if o.Value == prev {
				m.dest.Value = prev
			}
		}
		m.choices = sig
	}
	busy := w.busy() || !w.available
	for _, b := range []*ui.Button{m.moveTab, m.moveAll} {
		b.Disabled = busy || len(e.docs) == 0
	}
	w.mu.Lock()
	pending := len(w.outgoing)
	w.mu.Unlock()
	m.cancel.Hidden = pending == 0
	msg := w.err
	if msg == "" {
		msg = "Move a tab or all documents without creating competing copies."
	}
	m.message.Text = msg
}

// detachEditor moves every document to a new window, or opens a new blank
// document there when there are none.
func (e *Editor) detachEditor() {
	w := e.win
	if w == nil || !w.available {
		e.setMessage("Native editor windows are unavailable in this mode.", true)
		return
	}
	if w.busy() || e.closing {
		e.setMessage("Finish pending editor operations before detaching.", true)
		return
	}
	list := append([]*Document(nil), e.docs...)
	go2 := func() {
		w.move(list, "new", func(err error) {
			if err != nil {
				w.err = err.Error()
				e.setMessage(err.Error(), true)
				e.syncWindowButtons()
			}
		})
	}
	if len(list) > 0 {
		go2()
		return
	}
	e.New()
	d := e.active
	if d == nil {
		e.setMessage("The new document is no longer available.", true)
		return
	}
	var wait func(int)
	wait = func(n int) {
		if e.indexOf(d) < 0 {
			return
		}
		if d.Loading || d.Busy() {
			if n > 200 {
				e.setMessage("The new document is no longer available.", true)
				return
			}
			e.after(25*time.Millisecond, func() { wait(n + 1) })
			return
		}
		list = []*Document{d}
		go2()
	}
	wait(0)
}

// cancelMoves cancels the pending outgoing moves (cancel()).
func (w *windowSync) cancelMoves() {
	w.mu.Lock()
	ids := make([]string, 0, len(w.outgoing))
	for id := range w.outgoing {
		ids = append(ids, id)
	}
	w.mu.Unlock()
	go func() {
		var failed error
		for _, id := range ids {
			var t transferInfo
			if err := w.call("POST", "/transfers/"+id+"/cancel", map[string]any{}, &t); err != nil {
				failed = err
				continue
			}
			w.onUI(func() { w.outgoing1(t) })
		}
		w.onUI(func() {
			if failed != nil {
				w.err = "Cancellation could not be confirmed. Documents remain protected. " + failed.Error()
				w.e.setMessage(w.err, true)
			}
			w.e.syncWindowButtons()
		})
	}()
}

var errNoWindowHere = errors.New("Drop the tab on another editor window of this app, or use Move / merge.")
