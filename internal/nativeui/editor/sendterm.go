package editor

import (
	"fmt"

	"networktoolkit/internal/nativeui/terminal"
)

// Send to terminal (sendToTerminal of file-editor.js): the Terminal's
// dialog chooses the selection or the whole document and a connected
// session, and enters the text through its paste path. A document the
// page would hold whole (memoryEditorUnits, memoryEditorLines) offers both;
// a larger one sends only its selection, as the disk view does.

const (
	pageHeldUnits = 512 << 10
	pageHeldLines = 4000
	sendTermMax   = 1 << 20
)

func (e *Editor) sendToTerminal() {
	d, v := e.active, e.view
	if d == nil || d.Loading || v == nil || v.Doc != d {
		return
	}
	if e.sendTerm == nil {
		e.setMessage("Send to terminal is not available in this window.", true)
		return
	}
	stamp := func() string {
		if e.active != d || e.indexOf(d) < 0 {
			return "changed"
		}
		return fmt.Sprintf("%d:%d", d.Meta.Revision, d.Units())
	}
	open := func(selection, content string) {
		if e.active != d {
			return
		}
		if err := e.sendTerm(terminal.EditorSend{Name: d.Name(), Selection: selection, Content: content, Stamp: stamp}); err != nil {
			e.setMessage(err.Error(), true)
		}
	}
	small := d.Units() <= pageHeldUnits && d.Lines() <= pageHeldLines
	if !small {
		if !v.HasSelection() {
			e.setMessage("Select the commands you want to send to the Terminal.", false)
			return
		}
		if a, b := v.Selection(); selectionUnits(d, a, b) > sendTermMax {
			e.setMessage("Send no more than 1 MiB at a time. Select a smaller part of the document.", true)
			return
		}
		v.SelectedText(func(s string, err error) {
			if err != nil {
				e.setMessage(err.Error(), true)
				return
			}
			open(s, s)
		})
		return
	}
	v.SelectedText(func(sel string, err error) {
		if err != nil {
			e.setMessage(err.Error(), true)
			return
		}
		d.ReadRange(0, d.Units(), func(all string, err error) {
			if err != nil {
				e.setMessage(err.Error(), true)
				return
			}
			open(sel, all)
		})
	})
}

// selectionUnits is the selection's length when both ends are in the
// loaded page (0 when it is not known; the Terminal checks the limit again).
func selectionUnits(d *Document, a, b Pos) int64 {
	x, ok1 := d.offset(a)
	y, ok2 := d.offset(b)
	if !ok1 || !ok2 {
		return 0
	}
	if y < x {
		x, y = y, x
	}
	return y - x
}
