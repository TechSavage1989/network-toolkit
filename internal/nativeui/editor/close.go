package editor

import (
	"fmt"

	"networktoolkit/internal/nativeui/app"
)

// Closing the window (prepareWindowClose of file-editor.js) and installing
// an update (editorInstallBlockReason of app-updater.js).

// hookShell connects the editor to its window's close and the updater.
func (e *Editor) hookShell(sh *app.Shell) {
	sh.InstallBlockers = append(sh.InstallBlockers, e.installBlock)
	sh.BeforeClose = append(sh.BeforeClose, func() bool {
		return e.beforeClose(func() { sh.Show("editor") }, func() {
			if sh.ForceClose != nil {
				sh.ForceClose()
			}
		})
	})
}

func (e *Editor) installBlock() string {
	if len(e.docs) > 0 || e.closing {
		return "Save your work and close all Text Editor documents and editor windows before installing. Finish or cancel any pending editor move or close; installation was not started."
	}
	return ""
}

// beforeClose reports whether the window may close now. Otherwise it asks
// (show brings the editor forward first) and calls force once the user
// chose to discard.
func (e *Editor) beforeClose(show, force func()) bool {
	if e.closing {
		return true
	}
	for _, d := range e.docs {
		if d.Loading || d.locked || d.Busy() {
			e.setMessage("Finish pending editor operations before closing this window.", true)
			show()
			return false
		}
	}
	kept := map[*Document]bool{}
	if e.keepForClose != nil {
		kept = e.keepForClose()
	}
	dirty, failed := 0, false
	for _, d := range e.docs {
		if kept[d] {
			continue
		}
		if d.Dirty() {
			dirty++
		}
		failed = failed || d.saveFailed
	}
	if !failed && !(e.askOnClose && dirty > 0) {
		return true
	}
	msg := fmt.Sprintf("Discard unsaved changes in %d file(s) when this window closes?", dirty)
	if failed {
		msg = "A previous save failed. " + msg
	}
	show()
	e.ask(askOptions{title: "Close editor window", message: msg, accept: "Discard and close"}, func(string) {
		e.closing = true
		force()
	})
	return false
}
