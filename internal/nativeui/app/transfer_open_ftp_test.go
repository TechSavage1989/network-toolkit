package app

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestOpenFTPLibraryEntryFromTheTerminal(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	st := h.page.store
	if st == nil {
		t.Skip("no store")
	}
	st.Set("ftpProfiles", []map[string]any{
		{"id": "f1", "name": "Backups", "host": "192.0.2.40", "port": 21, "username": "ops", "security": "explicit"},
		{"id": "f2", "name": "Archive", "host": "192.0.2.41", "port": 990, "username": "ops", "security": "implicit", "credentialId": "cred1"},
	})
	h.page.setProtocol("sftp")
	OpenFTPLibraryEntry(h.shell, "saved", "f1")
	h.ui.Layout()
	c := h.page.clients["ftp"]
	if h.page.proto != "ftp" || c == nil || c.cfg.Host != "192.0.2.40" || c.cfg.Security != "explicit" || c.profileID != "f1" {
		t.Fatalf("settings not loaded: %+v", c)
	}
	if c.note != "Enter a password or select a protected credential, then connect." {
		t.Fatalf("note %q", c.note)
	}
	OpenFTPLibraryEntry(h.shell, "saved", "gone")
	if c.note != "This connection no longer exists." {
		t.Fatalf("missing note %q", c.note)
	}
	OpenFTPLibraryEntry(h.shell, "saved", "f2")
	h.settle("connect", func() bool {
		for _, p := range h.posts() {
			if p["action"] == "list" && p["protocol"] == "ftp" && p["credentialId"] == "cred1" {
				return true
			}
		}
		return false
	})
}
