package app

import ui "networktoolkit/internal/nativeui"

// The shared Password manager lives in package credentials, which imports
// this package; it sets CredentialsFor so the File Transfer clients use the
// same vault, approvals and dialog as the Terminal (credential-manager.js).

// CredentialTarget is a connection's destination (credentials.Target).
type CredentialTarget struct {
	Protocol, Security, Host string
	Port                     int
	Username, Fingerprint    string
}

// CredentialSecret is what the user typed to save; it is cleared after use.
type CredentialSecret struct {
	Password, PrivateKey, Passphrase string
}

// CredentialMeta is a saved credential's metadata, never its secret.
type CredentialMeta struct {
	ID, Name, Username, Kind string
}

// CredentialService is one window's Password manager.
type CredentialService interface {
	Entries() []CredentialMeta
	Refresh(done func())
	OnChange(fn func())
	Show(x *ui.Ctx)
	// Approve asks the engine (Windows' own confirmation) to approve t.
	Approve(id string, t CredentialTarget, done func(error))
	// SaveConnection saves or updates the linked credential for t.
	SaveConnection(id, name, authMethod string, t CredentialTarget, s CredentialSecret, done func(id string, err error))
}

// CredentialsFor returns the window's Password manager; nil until package
// credentials is linked in.
var CredentialsFor func(*Shell) CredentialService
