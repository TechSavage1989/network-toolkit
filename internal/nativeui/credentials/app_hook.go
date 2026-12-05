package credentials

import (
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// The File Transfer clients (package app) reach this Password manager
// through app.CredentialsFor.
func init() {
	app.CredentialsFor = func(sh *app.Shell) app.CredentialService { return service{For(sh)} }
}

type service struct{ m *Manager }

func target(t app.CredentialTarget) Target {
	return Target{Protocol: t.Protocol, Security: t.Security, Host: t.Host, Port: t.Port, Username: t.Username, Fingerprint: t.Fingerprint}
}

func (s service) Entries() []app.CredentialMeta {
	var out []app.CredentialMeta
	for _, e := range s.m.Entries() {
		out = append(out, app.CredentialMeta{ID: e.ID, Name: e.Name, Username: e.Username, Kind: e.Kind})
	}
	return out
}

func (s service) Refresh(done func()) { s.m.Refresh(done) }
func (s service) OnChange(fn func())  { s.m.OnChange(fn) }
func (s service) Show(x *ui.Ctx)      { s.m.Show(x) }
func (s service) Approve(id string, t app.CredentialTarget, done func(error)) {
	s.m.Approve(id, target(t), func(_ Use, err error) { done(err) })
}

func (s service) SaveConnection(id, name, authMethod string, t app.CredentialTarget, sec app.CredentialSecret, done func(string, error)) {
	s.m.SaveConnection(id, name, authMethod, target(t), Secret{Password: sec.Password, PrivateKey: sec.PrivateKey, Passphrase: sec.Passphrase}, func(e Entry, err error) { done(e.ID, err) })
}
