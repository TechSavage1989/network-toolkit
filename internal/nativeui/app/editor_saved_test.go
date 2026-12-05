package app

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

// Saved connections are listed in the editor's Connections panel and
// opened with the client's normal sign-in; a detached window requests one.
func TestEditorSavedConnections(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	st := h.page.store
	if st == nil {
		t.Skip("no store")
	}
	st.Set("terminalProfiles", []map[string]any{
		{"id": "s1", "type": "ssh", "name": "Core", "host": "192.0.2.12", "port": 22, "username": "operator", "credentialId": "cred1", "fingerprint": "SHA256:exampleexampleexample"},
	})
	f := NewEditorFiles(h.shell, "ssh", "local")
	f.RefreshSources()
	h.settle("the saved list", func() bool { return len(f.saved.profiles) == 2 })
	var labels []string
	for _, o := range f.sources.Options {
		labels = append(labels, o.Group+"|"+o.Text)
	}
	if !strings.Contains(strings.Join(labels, "\n"), "Saved connections — connect explicitly|Core — SSH 192.0.2.12:22") || f.sources.Options[0].Text != "Select an active or saved connection" {
		t.Fatalf("options %q", labels)
	}
	if f.hint.Text != "Select a saved connection, then use Connect or Request connection. Listing and selection do not connect." {
		t.Fatalf("hint %q", f.hint.Text)
	}
	f.sources.Value = "saved:ssh:s1"
	f.syncUse()
	if !f.useB.Hidden || f.saved.connectB.Hidden || f.saved.connectB.Text != "Connect" {
		t.Fatal("Connect is not offered for a saved connection")
	}
	// A profile that changed after it was listed is refused.
	if _, err := f.UseSaved(SavedProfile{ID: "ssh:s1", Name: "Core", Protocol: "ssh", Host: "192.0.2.99", Port: 22}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed profile: %v", err)
	}
	f.connectSaved()
	h.settle("the connection", func() bool {
		for _, p := range h.posts() {
			if p["action"] == "connect" && p["credentialId"] == "cred1" {
				return true
			}
		}
		return false
	})

	// A detached window lists SSH only and asks the main window.
	d := NewEditorFiles(h.shell, "ssh", "local")
	d.Detached = true
	d.RefreshSources()
	h.settle("the detached list", func() bool { return len(d.saved.profiles) == 1 })
	d.sources.Value = "saved:ssh:s1"
	d.syncUse()
	if d.saved.connectB.Text != "Request connection" {
		t.Fatalf("button %q", d.saved.connectB.Text)
	}
	if _, err := d.UseSaved(d.saved.profiles[0]); err == nil {
		t.Fatal("a detached window connected by itself")
	}
	d.connectSaved()
	h.settle("the request", func() bool { return d.saved.pending != "" })
	if d.saved.banner.Hidden || !strings.Contains(d.hint.Text, "Review this request in the main window") {
		t.Fatalf("pending request not shown: %q", d.hint.Text)
	}
}
