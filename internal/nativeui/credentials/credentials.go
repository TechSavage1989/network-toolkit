// Package credentials is the native Password manager (credential-manager.js):
// the shared credential vault, saved credentials and their approved
// destinations, and the approval prompts. Saved secrets stay in the engine:
// this package sends a secret only when the user types one to save, and never
// reads one back. Destination approvals and turning a prompt off are
// confirmed by the engine's own Windows confirmation, never here.
package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
)

// Binding is one approved destination of a credential.
type Binding struct {
	Protocol    string `json:"protocol"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Entry is a saved credential's metadata (never its secret).
type Entry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Username  string    `json:"username"`
	Kind      string    `json:"kind"`
	UpdatedAt string    `json:"updatedAt"`
	Bindings  []Binding `json:"bindings"`
}

// Vault is the vault's state (cleanVaultStatus).
type Vault struct {
	Available    bool   `json:"available"`
	State        string `json:"state"`
	Remembered   bool   `json:"remembered"`
	HasRecovery  bool   `json:"hasRecovery"`
	LegacyBackup bool   `json:"legacyBackup"`
	Warning      string `json:"warning"`
	Protection   string `json:"protection"`
	Mode         string `json:"mode"`
}

func (v Vault) clean() Vault {
	switch v.State {
	case "setup-required", "legacy", "locked", "unlocked":
	default:
		v.State = "unavailable"
	}
	if len(v.Warning) > 2000 {
		v.Warning = v.Warning[:2000]
	}
	if v.Mode != "windows" {
		v.Mode = "password"
	}
	return v
}

// Previous is a vault an earlier standalone Terminal or Text Editor kept.
type Previous struct {
	Source   string `json:"source"`
	Imported bool   `json:"imported"`
}

func (p Previous) Label() string {
	if p.Source == "editor" {
		return "Text Editor"
	}
	return "Terminal"
}

func cleanPrevious(v []Previous) []Previous {
	var out []Previous
	for _, p := range v {
		if (p.Source == "terminal" || p.Source == "editor") && len(out) < 4 {
			out = append(out, p)
		}
	}
	return out
}

// Prompts are the approval prompt settings (all on by default).
type Prompts map[string]bool

// Manager is the credential state of one window.
type Manager struct {
	shell *app.Shell
	e     *engine.Client

	entries    []Entry
	vault      Vault
	previous   []Previous
	protection string
	loaded     bool
	epoch      int
	pending    bool // a vault action runs
	importing  bool
	approvals  map[string]bool
	prompts    Prompts
	listeners  []func()

	// open is the Password manager while it shows.
	open *managerDialog
}

var (
	mu       sync.Mutex
	managers = map[*app.Shell]*Manager{}
)

// For is the window's credential manager (one per shell).
func For(sh *app.Shell) *Manager {
	mu.Lock()
	defer mu.Unlock()
	m := managers[sh]
	if m == nil {
		m = &Manager{shell: sh, e: sh.Engine, approvals: map[string]bool{}}
		managers[sh] = m
	}
	if m.e == nil {
		m.e = sh.Engine
	}
	return m
}

// OnChange runs fn after every refresh (credentials-updated).
func (m *Manager) OnChange(fn func()) { m.listeners = append(m.listeners, fn) }

func (m *Manager) changed() {
	for _, fn := range m.listeners {
		fn()
	}
	if m.open != nil {
		m.open.render()
	}
}

// Vault is the vault's state as last read.
func (m *Manager) Vault() Vault { return m.vault }

// Loaded reports whether a list was read.
func (m *Manager) Loaded() bool { return m.loaded }

// Ready is vaultReady(): saved credentials can be used.
func (m *Manager) Ready() bool { return m.vault.Available && m.vault.State == "unlocked" }

func (m *Manager) requireReady() error {
	if m.Ready() {
		return nil
	}
	if m.vault.State == "locked" {
		return errors.New("The credential vault is locked. Open Password manager and choose Unlock vault.")
	}
	return errors.New("Set up the master-password vault in Password manager before saving or using credentials.")
}

// Entries are the saved credentials (only while the vault is unlocked).
func (m *Manager) Entries() []Entry { return append([]Entry(nil), m.entries...) }

// Meta is the saved credential with this ID.
func (m *Manager) Meta(id string) *Entry {
	for i := range m.entries {
		if m.entries[i].ID == id {
			e := m.entries[i]
			return &e
		}
	}
	return nil
}

// Options is the Saved credential select (kind "" lists every kind).
func (m *Manager) Options(kind string) []ui.Option {
	out := []ui.Option{{Value: "", Text: "Do not use a saved credential"}}
	for _, e := range m.entries {
		if kind != "" && e.Kind != kind {
			continue
		}
		t := "Password"
		if e.Kind == "ssh-key" {
			t = "SSH key"
		}
		user := e.Username
		if user == "" {
			user = "No username"
		}
		out = append(out, ui.Option{Value: e.ID, Text: e.Name + " · " + user + " · " + t})
	}
	return out
}

func (m *Manager) unavailableMessage() string {
	for _, p := range m.previous {
		if !p.Imported {
			return "This saved credential is not in the shared password manager yet. It may still be in the previous " + p.Label() + " vault: open Password manager and choose Import saved credentials from the previous " + p.Label() + " vault."
		}
	}
	return "The saved credential is unavailable."
}

// Refresh reads the list again; done (optional) runs on the window thread.
func (m *Manager) Refresh(done func()) {
	if m.e == nil {
		if done != nil {
			done()
		}
		return
	}
	m.epoch++
	epoch := m.epoch
	type answer struct {
		Entries    []Entry    `json:"entries"`
		Vault      Vault      `json:"vault"`
		Previous   []Previous `json:"previousVaults"`
		Protection string     `json:"protection"`
	}
	app.Go(m.shell, func() (answer, error) {
		var a answer
		err := m.e.Get(context.Background(), "/api/credentials", &a)
		return a, err
	}, func(a answer, err error) {
		if epoch == m.epoch {
			if err != nil {
				m.entries, m.loaded, m.vault = nil, false, Vault{}.clean()
			} else {
				m.vault = a.Vault.clean()
				m.previous = cleanPrevious(a.Previous)
				m.entries = nil
				if m.Ready() {
					for _, e := range a.Entries {
						e.Bindings = cleanBindings(e.Bindings)
						m.entries = append(m.entries, e)
					}
				}
				m.protection = a.Protection
				if m.protection == "" {
					m.protection = m.vault.Protection
				}
				if m.protection == "" {
					m.protection = "Encrypted credential storage"
				}
				m.loaded = true
			}
			m.changed()
		}
		if done != nil {
			done()
		}
	})
}

// ---- destinations ----

// Target is what a destination is made from: a connection's settings.
type Target struct {
	Protocol    string // ssh, telnet or ftp (or a credential protocol)
	Security    string // ftp: explicit or implicit
	Host        string
	Port        int
	Username    string
	Fingerprint string
}

var (
	hostLabel = regexp.MustCompile(`^[-a-z0-9_]+$`)
	hostBad   = regexp.MustCompile(`[\s/@\\?#%*]`)
	hasScheme = regexp.MustCompile(`^\w+://`)
)

var errDestination = errors.New("Enter a valid host, port, and username before approving a credential destination.")

// Endpoint is endpoint(): the exact destination a credential is approved for.
func Endpoint(t Target) (Binding, error) {
	protocol := t.Protocol
	if protocol == "" {
		protocol = "ssh"
	}
	if protocol == "ftp" {
		switch t.Security {
		case "explicit":
			protocol = "ftp-explicit"
		case "implicit":
			protocol = "ftp-implicit"
		default:
			protocol = ""
		}
	}
	switch protocol {
	case "ssh", "telnet", "ftp-explicit", "ftp-implicit":
	default:
		return Binding{}, errors.New("Saved credentials require SSH, Telnet or encrypted FTPS. Plain FTP is not allowed.")
	}
	host := strings.TrimSpace(t.Host)
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if strings.Contains(host, ":") {
		// new URL('http://['+host+']/').hostname: the canonical IPv6 text.
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() != nil && !strings.Contains(host, "::") {
			return Binding{}, errDestination
		}
		host = ip.String()
	}
	port := t.Port
	if port == 0 {
		switch protocol {
		case "ssh":
			port = 22
		case "telnet":
			port = 23
		case "ftp-implicit":
			port = 990
		default:
			port = 21
		}
	}
	user := strings.TrimSpace(t.Username)
	bad := host == "" || hostBad.MatchString(host) || hasScheme.MatchString(host) || user == "" || port < 1 || port > 65535
	if !bad && !strings.Contains(host, ":") {
		if len(host) > 253 {
			bad = true
		}
		for _, l := range strings.Split(host, ".") {
			if l == "" || len(l) > 63 || !hostLabel.MatchString(l) {
				bad = true
			}
		}
	}
	if bad {
		return Binding{}, errDestination
	}
	b := Binding{Protocol: protocol, Host: host, Port: port, Username: user}
	if protocol != "telnet" {
		b.Fingerprint = strings.TrimSpace(t.Fingerprint)
	}
	return b, nil
}

func same(a, b Binding) bool {
	return a.Protocol == b.Protocol && a.Host == b.Host && a.Port == b.Port && a.Username == b.Username
}

// Label is bindingLabel().
func (b Binding) Label() string {
	host := b.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	s := strings.ToUpper(b.Protocol) + " · " + b.Username + "@" + host + ":" + strconv.Itoa(b.Port)
	switch {
	case b.Fingerprint != "":
		s += " · " + b.Fingerprint
	case b.Protocol == "ssh":
		s += " · host key checked on first connect"
	case b.Protocol == "telnet":
		s += " · not encrypted"
	}
	return s
}

func cleanBindings(v []Binding) []Binding {
	var out []Binding
	for _, b := range v {
		c, err := Endpoint(Target{Protocol: b.Protocol, Host: b.Host, Port: b.Port, Username: b.Username, Fingerprint: b.Fingerprint})
		if err != nil {
			continue
		}
		dup := false
		for _, o := range out {
			if same(o, c) {
				dup = true
			}
		}
		if !dup {
			out = append(out, c)
		}
	}
	return out
}

// Use is what prepare() hands the connection: the credential and the
// sign-in it implies.
type Use struct {
	CredentialID string
	Username     string
	AuthMethod   string // password or key
}

func (m *Manager) check(id string, t Target) (*Entry, Binding, error) {
	if err := m.requireReady(); err != nil {
		return nil, Binding{}, err
	}
	rec := m.Meta(id)
	if rec == nil {
		return nil, Binding{}, errors.New(m.unavailableMessage())
	}
	if rec.Kind != "password" && rec.Kind != "ssh-key" {
		return nil, Binding{}, errors.New("This saved credential type cannot authenticate a connection.")
	}
	if t.Username == "" {
		t.Username = rec.Username
	}
	b, err := Endpoint(t)
	if err != nil {
		return nil, Binding{}, err
	}
	if rec.Kind == "ssh-key" && b.Protocol != "ssh" {
		if b.Protocol == "telnet" {
			return nil, Binding{}, errors.New("Telnet sign-in needs a saved password, not an SSH key.")
		}
		return nil, Binding{}, errors.New("FTPS requires a saved password credential.")
	}
	return rec, b, nil
}

// Prepare is prepare(): the credential may be used for this destination.
func (m *Manager) Prepare(id string, t Target) (Use, error) {
	rec, b, err := m.check(id, t)
	if err != nil {
		return Use{}, err
	}
	for _, x := range rec.Bindings {
		if same(x, b) {
			method := "password"
			if rec.Kind == "ssh-key" {
				method = "key"
			}
			return Use{CredentialID: rec.ID, Username: b.Username, AuthMethod: method}, nil
		}
	}
	return Use{}, errors.New("This credential is not approved for " + b.Label() + ". Choose Approve destination; Windows will ask you to confirm.")
}

// Approve is approveConnection(): the engine asks Windows to confirm a new
// destination, then the credential is prepared for it.
func (m *Manager) Approve(id string, t Target, done func(Use, error)) {
	rec, b, err := m.check(id, t)
	if err != nil {
		done(Use{}, err)
		return
	}
	for _, x := range rec.Bindings {
		if same(x, b) {
			u, err := m.Prepare(id, t)
			done(u, err)
			return
		}
	}
	key := rec.ID + "|" + b.Label()
	if m.approvals[key] {
		done(Use{}, errors.New("An approval for this destination is already waiting."))
		return
	}
	m.approvals[key] = true
	app.Go(m.shell, func() (struct{}, error) {
		return struct{}{}, m.e.Post(context.Background(), "/api/credentials/"+url.PathEscape(rec.ID)+"/bindings", map[string]any{"binding": b}, nil)
	}, func(_ struct{}, err error) {
		delete(m.approvals, key)
		if err != nil {
			done(Use{}, err)
			return
		}
		m.Refresh(func() {
			u, err := m.Prepare(id, t)
			done(u, err)
		})
	})
}

// Secret is what the user typed to save; it is cleared after the request.
type Secret struct {
	Password   string
	PrivateKey string
	Passphrase string
}

// SaveConnection is saveConnection(): save (or update) the linked credential
// with the typed secret, approved for this destination.
func (m *Manager) SaveConnection(id, name, authMethod string, t Target, s Secret, done func(Entry, error)) {
	kind := "password"
	if authMethod == "key" && (t.Protocol == "" || t.Protocol == "ssh") {
		kind = "ssh-key"
	}
	fail := func(msg string) { done(Entry{}, errors.New(msg)) }
	if err := m.requireReady(); err != nil {
		done(Entry{}, err)
		return
	}
	prior := m.Meta(id)
	if id != "" && prior == nil {
		fail("The linked credential is unavailable. Choose another credential or clear the selection.")
		return
	}
	secret := s.Password
	if kind == "ssh-key" {
		if strings.TrimSpace(s.PrivateKey) == "" {
			fail("Enter or load the private key before saving it.")
			return
		}
		secret = keySecret(s.PrivateKey, s.Passphrase)
	} else if secret == "" {
		fail("Enter the password before saving it.")
		return
	}
	b, err := Endpoint(t)
	if err != nil {
		done(Entry{}, err)
		return
	}
	if kind == "ssh-key" && b.Protocol != "ssh" {
		fail("Private-key credentials can only be approved for SSH / SFTP.")
		return
	}
	n := strings.TrimSpace(name)
	if n == "" && prior != nil {
		n = prior.Name
	}
	if n == "" {
		n = t.Host
	}
	if n == "" {
		n = "Connection credential"
	}
	if len([]rune(n)) > 120 {
		n = string([]rune(n)[:120])
	}
	var bindings []Binding
	if prior != nil {
		bindings = prior.Bindings
	}
	bindings = cleanBindings(append(append([]Binding(nil), bindings...), b))
	body := map[string]any{"id": id, "name": n, "username": b.Username, "kind": kind, "secret": secret, "bindings": bindings}
	m.save(body, done)
}

func keySecret(key, passphrase string) string {
	b, _ := json.Marshal(map[string]string{"privateKey": key, "passphrase": passphrase})
	return string(b)
}

func (m *Manager) save(body map[string]any, done func(Entry, error)) {
	app.Go(m.shell, func() (Entry, error) {
		var out struct {
			Entry Entry `json:"entry"`
		}
		err := m.e.Post(context.Background(), "/api/credentials", body, &out)
		body["secret"] = ""
		if err == nil && out.Entry.ID == "" {
			err = errors.New("The credential could not be saved.")
		}
		return out.Entry, err
	}, func(e Entry, err error) {
		if err != nil {
			done(Entry{}, err)
			return
		}
		e.Bindings = cleanBindings(e.Bindings)
		m.Refresh(func() { done(e, nil) })
	})
}
