package editor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/terminal"
)

// Send to Text Editor from the Terminal (listDocuments, insertText and
// pickInsert of file-editor.js): text is added as an ordinary edit, so the
// document becomes unsaved and Undo removes it.

func init() {
	terminal.EditorDocuments = editorDocuments
	terminal.SendToEditor = sendToEditor
}

func editorDocuments(sh *app.Shell) []terminal.EditorDocument {
	e := editors[sh]
	if e == nil {
		return nil
	}
	return e.docsFor()
}

// docsFor is listDocuments of the page.
func (e *Editor) docsFor() []terminal.EditorDocument {
	var out []terminal.EditorDocument
	for _, d := range e.docs {
		out = append(out, terminal.EditorDocument{ID: d.UID, Name: d.Name(), Unsaved: d.Dirty(), Active: d == e.active, Busy: e.insertBlocked(d) != ""})
	}
	return out
}

// insertBlocked is insertBlocked() of the page: why d cannot take text now.
func (e *Editor) insertBlocked(d *Document) string {
	switch {
	case d == nil:
		return "That document is no longer open."
	case d.Loading:
		return "That document is still loading."
	case d.Binary:
		return "This file is not text. It is shown read-only."
	case d.locked:
		return "Wait for the document operation to finish."
	case e.cmp != nil:
		return "Close the document comparison first."
	}
	return ""
}

func sendToEditor(sh *app.Shell, req terminal.EditorInsert) error {
	if req.Text == "" {
		return errors.New("There is no text to insert.")
	}
	e := editorOf(sh)
	if e == nil {
		return errors.New("The Text Editor is not available.")
	}
	return e.sendText(req)
}

// sendText adds req's text to a new document or an open one.
func (e *Editor) sendText(req terminal.EditorInsert) error {
	if req.Document == "" {
		e.New()
		d := e.active
		d.whenOpen(func() { e.insert(d, "start", 0, req.Text) })
		return nil
	}
	var d *Document
	for _, doc := range e.docs {
		if doc.UID == req.Document {
			d = doc
		}
	}
	if msg := e.insertBlocked(d); msg != "" {
		return errors.New(msg)
	}
	e.activate(d)
	if req.Where == "pick" {
		e.pickInsert(d, req.Text, "Terminal output")
		return nil
	}
	e.insert(d, req.Where, int64(req.Line), req.Text)
	return nil
}

// whenOpen runs fn once d's buffer is open (after its open in the queue).
func (d *Document) whenOpen(fn func()) {
	d.enqueue(func(context.Context) func() { return fn })
}

// insert adds text at where: cursor (replacing the selection), start, end
// (on a line of its own) or line (the start of line n, 1-based; past the
// last line, the end).
func (e *Editor) insert(d *Document, where string, line int64, text string) {
	if msg := e.insertBlocked(d); msg != "" {
		e.setMessage(msg, true)
		return
	}
	var from, to int64
	cursor := where == "cursor"
	if cursor {
		v := e.viewOf(d)
		if v == nil {
			e.setMessage("The editor is not ready.", true)
			return
		}
		a, b, ok := v.selectionOffsets()
		if !ok {
			e.setMessage("Scroll to the text first.", true)
			return
		}
		from, to = a, b
	}
	text = normalizeNewlines(text)
	d.locked = true
	d.enqueue(func(ctx context.Context) func() {
		var err error
		at, end := from, to
		if !cursor {
			var st Status
			err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "status"}, &st)
			units, lines := st.Metadata.Units, st.Metadata.Lines
			switch {
			case err != nil:
			case where == "start":
				at, end = 0, 0
			case where == "line" && line > 0 && line <= lines:
				var w Window
				n := line - 1
				err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "window", Line: &n, Limit: 2, Revision: d.rev}, &w)
				at, end = w.Start, w.Start
			default:
				at, end = units, units
				if where == "end" && units > 0 && !strings.HasPrefix(text, "\n") {
					var w Window
					err = d.backend.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "window", Start: max(0, units-2), Limit: 3, Align: true, Revision: d.rev}, &w)
					if err == nil && !strings.HasSuffix(w.Text, "\n") && !strings.HasSuffix(w.Text, "\r") {
						text = "\n" + text
					}
				}
			}
		}
		return func() {
			d.locked = false
			if err != nil {
				e.setMessage("The text could not be inserted: "+err.Error(), true)
				return
			}
			n := u16len(text)
			d.ReplaceOffsets(at, end, text, func() {
				e.selectOffsets(d, at+n, at+n, -1, nil)
			})
			e.setMessage(fmt.Sprintf("Inserted %s characters from the Terminal. Undo (Ctrl+Z) removes them.", group(n)), false)
			e.refresh()
		}
	})
}

// viewOf is the view showing d (the single view, or a split pane).
func (e *Editor) viewOf(d *Document) *View {
	if e.view.Doc == d {
		return e.view
	}
	if e.split {
		for _, p := range e.panes {
			if p != nil && p.view.Doc == d {
				return p.view
			}
		}
	}
	return nil
}

// pickInsert is "A position I choose in the editor": a bar above the
// document until Insert here or Cancel.
func (e *Editor) pickInsert(d *Document, text, label string) {
	e.endPick()
	lines := strings.Count(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if !strings.HasSuffix(text, "\n") && !strings.HasSuffix(text, "\r") {
		lines++
	}
	unit := " lines"
	if lines == 1 {
		unit = " line"
	}
	msg := ui.Text(label+" ("+group(int64(lines))+unit+") is ready for "+d.Name()+". Click where it should go, or select text to replace, then choose Insert here.", 11, ui.WeightNormal, ui.ToneText)
	msg.Wrap, msg.Grow, msg.Shrink = true, 1, true
	here := ui.NewButton("Insert here", "", ui.BtnPrimary, func() {
		if !e.docOpen(d) {
			e.endPick()
			e.setMessage("That document is no longer open. Nothing was added.", true)
			return
		}
		if e.active != d {
			e.setMessage("Switch back to "+d.Name()+" to insert the text there, or choose Cancel.", true)
			return
		}
		if msg := e.insertBlocked(d); msg != "" {
			e.setMessage(msg, true)
			return
		}
		e.endPick()
		e.insert(d, "cursor", 0, text)
	})
	here.Small = true
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() {
		e.endPick()
		e.setMessage("Insert cancelled. Nothing was added.", false)
	})
	cancel.Small = true
	actions := ui.HBox(4, here, cancel)
	bar := &ui.Box{Node: ui.Node{Children: []ui.Widget{msg, actions}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8}
	bar.Label = "Insert terminal output"
	bar.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.AccentBg, Border: x.Theme.Accent, BorderW: 1, Radius: 6, Padding: ui.Sym(8, 12)}
	}
	// .nt-editor-insert-bar's 4 px 8 px margin.
	outer := &ui.Box{Node: ui.Node{Children: []ui.Widget{bar}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(4, 8)}}
	e.insertBar = outer
	kids := []ui.Widget{}
	for _, w := range e.main.Children {
		kids = append(kids, w)
		if w == e.options {
			kids = append(kids, outer)
		}
	}
	e.main.Children = kids
	e.relayout()
	if v := e.viewOf(d); v != nil && e.x != nil {
		v.focus(e.x)
	}
}

// endPick removes the insert bar.
func (e *Editor) endPick() {
	if e.insertBar == nil {
		return
	}
	kids := e.main.Children[:0]
	for _, w := range e.main.Children {
		if w != e.insertBar {
			kids = append(kids, w)
		}
	}
	e.main.Children = kids
	e.insertBar = nil
	e.relayout()
}

func (e *Editor) docOpen(d *Document) bool {
	for _, x := range e.docs {
		if x == d {
			return true
		}
	}
	return false
}
