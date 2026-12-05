package editor

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestDetachedWindowAsksForSFTPAccess(t *testing.T) {
	main, u, l, f, _ := newTestEditor(t, ui.Light)
	main.win = newWindowSync(main, nil, "")
	main.sidebar.filesBody = &ui.Box{}
	main.sidebar.manage = ui.NewButton("Editor window access", "", ui.BtnGhost, main.manageAccess)
	main.sidebar.manage.Hidden = true

	view := NewEditor(viewsBackend{f, "view1"}, l.post)
	vu := ui.NewUI(ui.Light, nativeuitest.NewHost(), &ui.Box{Node: ui.Node{Children: []ui.Widget{view}}, Axis: ui.AxisColumn, Align: ui.AlignStretch})
	vu.Resize(ui.Size{W: 640, H: 400})
	view.x = &vu.Ctx
	s := view.sidebar
	s.filesBody = &ui.Box{}
	s.newAccessCard()
	// The SFTP side of Files shows the request card.
	s.prefs.Panel, s.prefs.Side, s.prefs.Collapsed = "files", "remote", false
	s.sync()
	l.pump(t, func() bool { return !s.access.checking })
	if len(s.filesBody.Children) != 1 || s.filesBody.Children[0] != s.access.card || s.access.msg.Text != accessIntro {
		t.Fatalf("card %q", s.access.msg.Text)
	}
	s.access.request.OnClick()
	l.pump(t, func() bool { return s.access.pending && !s.access.checking })
	if s.access.msg.Text != accessWaiting || !s.access.request.Disabled {
		t.Fatalf("pending %q", s.access.msg.Text)
	}

	// The main window shows the request and allows it.
	poll := func(w *windowSync) {
		done := make(chan struct{})
		go func() { w.poll(); close(done); l.post(func() {}) }()
		l.pump(t, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}
	poll(main.win)
	if main.accessBar == nil || len(main.accessRows) != 1 || main.sidebar.manage.Hidden {
		t.Fatal("no request shown in the main window")
	}
	u.Layout()
	main.manageAccess()
	var allow *ui.Button
	for _, o := range u.Overlays() {
		walkWidgets(o.Widget, func(w ui.Widget) {
			if b, ok := w.(*ui.Button); ok && b.Text == "Allow" {
				allow = b
			}
		})
	}
	if allow == nil {
		t.Fatal("no Allow button")
	}
	allow.OnClick()
	l.pump(t, func() bool { return main.accessBar == nil })

	// The window learns it at its next check and shows the panel again.
	s.checkAccess()
	l.pump(t, func() bool { return s.access.allowed })
	if len(s.filesBody.Children) == 1 && s.filesBody.Children[0] == s.access.card {
		t.Fatal("the card stayed after access was allowed")
	}
}
