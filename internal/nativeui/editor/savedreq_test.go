package editor

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// The main window shows a detached window's saved connection request and
// answers it through the engine.
func TestMainWindowReviewsSavedConnectionRequests(t *testing.T) {
	main, u, l, f, _ := newTestEditor(t, ui.Light)
	main.win = newWindowSync(main, nil, "")
	if err := main.viewsCall("GET", "/current", nil, nil); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.views.saved = []savedRequest{
		{ViewID: "0123456789abcdef0123456789abcdef", RequestID: "fedcba9876543210fedcba9876543210", Name: "Editor 2",
			Profile: app.SavedProfile{ID: "ssh:s1", Name: "Core", Protocol: "ssh", Host: "192.0.2.12", Port: 22}},
		{ViewID: "bad", RequestID: "x", Profile: app.SavedProfile{ID: "ssh:s2"}},
	}
	f.mu.Unlock()
	poll := func() {
		done := make(chan struct{})
		go func() { main.win.poll(); close(done); l.post(func() {}) }()
		l.pump(t, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}
	poll()
	if main.savedBar == nil || len(main.savedRows) != 1 {
		t.Fatalf("request not shown: %d rows", len(main.savedRows))
	}
	u.Layout()
	main.manageSavedRequests()
	find := func(text string) *ui.Button {
		var found *ui.Button
		for _, o := range u.Overlays() {
			walkWidgets(o.Widget, func(w ui.Widget) {
				if b, ok := w.(*ui.Button); ok && b.Text == text {
					found = b
				}
			})
		}
		return found
	}
	if find("Review / Connect") == nil {
		t.Fatal("no Review / Connect")
	}
	find("Review / Connect").OnClick()
	l.pump(t, func() bool { return main.savedBar == nil })
	// Without a file client here, connecting is refused with a message.
	if main.message.Text != "Saved connections must be opened in the main window." {
		t.Fatalf("message %q", main.message.Text)
	}
	f.mu.Lock()
	left := len(f.views.saved)
	f.mu.Unlock()
	if left != 1 {
		t.Fatalf("the reviewed request stayed: %d", left)
	}
}
