package app

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

type fakeCredentials struct {
	entries  []CredentialMeta
	listen   []func()
	approved []CredentialTarget
	saved    []CredentialSecret
	shown    int
}

func (f *fakeCredentials) Entries() []CredentialMeta { return f.entries }
func (f *fakeCredentials) Refresh(done func()) {
	for _, fn := range f.listen {
		fn()
	}
	if done != nil {
		done()
	}
}
func (f *fakeCredentials) OnChange(fn func()) { f.listen = append(f.listen, fn) }
func (f *fakeCredentials) Show(*ui.Ctx)       { f.shown++ }
func (f *fakeCredentials) Approve(id string, t CredentialTarget, done func(error)) {
	f.approved = append(f.approved, t)
	done(nil)
}
func (f *fakeCredentials) SaveConnection(id, name, auth string, t CredentialTarget, s CredentialSecret, done func(string, error)) {
	f.saved = append(f.saved, s)
	f.entries = append(f.entries, CredentialMeta{ID: "cred9", Name: name, Username: t.Username, Kind: "password"})
	f.Refresh(func() { done("cred9", nil) })
}

// File Transfer uses the shared Password manager when it is linked in.
func TestTransferClientUsesThePasswordManager(t *testing.T) {
	fake := &fakeCredentials{entries: []CredentialMeta{{ID: "cred1", Name: "Lab switch", Username: "operator", Kind: "ssh-key"}}}
	CredentialsFor = func(*Shell) CredentialService { return fake }
	defer func() { CredentialsFor = nil }()
	h := newTransferHarness(t, ui.Light)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	h.settle("the credentials", func() bool { return len(v.credSel.Options) == 2 })
	if o := v.credSel.Options[1]; o.Value != "cred1" || o.Text != "Lab switch · operator · SSH key" {
		t.Errorf("credential option %+v", o)
	}
	text := h.text()
	for _, want := range []string{"Save / update credential", "Approve destination", "Password manager"} {
		if !strings.Contains(text, want) {
			t.Errorf("connection settings do not show %q", want)
		}
	}
	// Choosing it clears typed secrets and takes its sign-in.
	c.cfg.password = "typed"
	v.credSel.OnChange("cred1")
	if c.cfg.password != "" || c.cfg.Username != "operator" || c.cfg.AuthMode != "key" {
		t.Errorf("after choosing: %+v", c.cfg)
	}
	c.cfg.Host, c.cfg.Fingerprint = "192.0.2.12", "SHA256:exampleexampleexample"
	c.approveCredential()
	if len(fake.approved) != 1 || fake.approved[0].Host != "192.0.2.12" || fake.approved[0].Protocol != "ssh" || !strings.Contains(c.note, "approved") {
		t.Errorf("approve %+v %q", fake.approved, c.note)
	}
	// Saving sends the typed secret once and clears it.
	c.cfg.AuthMode, c.cfg.CredentialID, c.cfg.password = "password", "", "secret"
	c.saveCredential()
	if len(fake.saved) != 1 || fake.saved[0].Password != "secret" || c.cfg.password != "" || c.cfg.CredentialID != "cred9" {
		t.Errorf("save %+v; password kept %v; id %q", fake.saved, c.cfg.password != "", c.cfg.CredentialID)
	}
	if raw := h.page.store.Raw("remoteBrowserSettings"); strings.Contains(string(raw), "secret") {
		t.Errorf("the password was saved: %s", raw)
	}
	if len(v.credSel.Options) != 3 || v.credSel.Value != "cred9" {
		t.Errorf("the new credential is not listed: %+v", v.credSel.Options)
	}
}
