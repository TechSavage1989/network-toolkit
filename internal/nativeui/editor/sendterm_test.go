package editor

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/terminal"
)

func TestSendToTerminalOffersTheSelectionAndTheDocument(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	var got []terminal.EditorSend
	e.sendTerm = func(r terminal.EditorSend) error { got = append(got, r); return nil }
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	e.view.focus(e.x)
	typeText(u, "show version\nshow clock")
	d := e.active
	l.pump(t, func() bool { return !d.Busy() && d.Units() == 23 })
	// Nothing selected: the whole document, no selection.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter, Mods: ui.ModCtrl | ui.ModShift})
	l.pump(t, func() bool { return len(got) == 1 })
	if got[0].Content != "show version\nshow clock" || got[0].Selection != "" || got[0].Name != "Untitled.txt" {
		t.Fatalf("%+v", got[0])
	}
	stamp := got[0].Stamp()
	// The first line selected.
	d.Anchor, d.Caret = Pos{0, 0}, Pos{0, 12}
	e.sendToTerminal()
	l.pump(t, func() bool { return len(got) == 2 })
	if got[1].Selection != "show version" || got[1].Content != "show version\nshow clock" {
		t.Fatalf("%+v", got[1])
	}
	typeText(u, "x")
	l.pump(t, func() bool { return !d.Busy() && d.Units() == 12 })
	if got[0].Stamp() == stamp {
		t.Fatal("the stamp did not change with the text")
	}
}
