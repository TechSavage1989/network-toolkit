package credentials

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// The same vectors as TestVaultStrengthVectors (internal/desktop) and
// scripts/connection-credentials.test.cjs: keep the three lists equal.
func TestVaultStrengthVectors(t *testing.T) {
	for _, v := range []struct{ password, label string }{
		{"", "Enter a password"}, {"password", "Very weak"}, {"Password1!", "Very weak"}, {"abcdefgh", "Very weak"},
		{"correct horse battery staple", "Very strong"}, {"Tr0ub4dor&3", "Strong"}, {"kX9#mQ2v", "Fair"},
		{"zq8!Lm3@Rt7$wp", "Very strong"}, {"пароль-секрет-2026", "Very strong"}, {"aaaaaaaaaaaaaaaaaaaa", "Very weak"},
	} {
		if got := Strength(v.password).Label; got != v.label {
			t.Errorf("%q: %s", v.password, got)
		}
	}
}

func TestEndpoint(t *testing.T) {
	cases := []struct {
		in   Target
		want string
		bad  bool
	}{
		{in: Target{Host: "Switch-Core.example.com.", Username: " admin "}, want: "SSH · admin@switch-core.example.com:22 · host key checked on first connect"},
		{in: Target{Protocol: "telnet", Host: "192.0.2.7", Username: "ops", Fingerprint: "SHA256:x"}, want: "TELNET · ops@192.0.2.7:23 · not encrypted"},
		{in: Target{Protocol: "ftp", Security: "implicit", Host: "192.0.2.8", Username: "ftp"}, want: "FTP-IMPLICIT · ftp@192.0.2.8:990"},
		{in: Target{Host: "[2001:DB8:0:0::1]", Username: "a", Fingerprint: "SHA256:abc"}, want: "SSH · a@[2001:db8::1]:22 · SHA256:abc"},
		{in: Target{Protocol: "ftp", Host: "192.0.2.8", Username: "ftp"}, bad: true},
		{in: Target{Host: "ssh://h", Username: "a"}, bad: true},
		{in: Target{Host: "h", Username: ""}, bad: true},
		{in: Target{Host: "a b", Username: "x"}, bad: true},
		{in: Target{Host: "h", Username: "x", Port: 70000}, bad: true},
	}
	for _, c := range cases {
		b, err := Endpoint(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%+v accepted: %+v", c.in, b)
			}
			continue
		}
		if err != nil || b.Label() != c.want {
			t.Errorf("%+v: %q %v", c.in, b.Label(), err)
		}
	}
}

func TestPrepareNeedsAnApprovedDestination(t *testing.T) {
	m := &Manager{vault: Vault{Available: true, State: "unlocked"}, approvals: map[string]bool{}}
	m.entries = []Entry{{ID: "c1", Name: "Core", Username: "admin", Kind: "password", Bindings: []Binding{{Protocol: "ssh", Host: "192.0.2.5", Port: 22, Username: "admin"}}},
		{ID: "k1", Name: "Key", Username: "admin", Kind: "ssh-key"}}
	u, err := m.Prepare("c1", Target{Protocol: "ssh", Host: "192.0.2.5", Port: 22})
	if err != nil || u.Username != "admin" || u.AuthMethod != "password" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := m.Prepare("c1", Target{Protocol: "ssh", Host: "192.0.2.6", Port: 22}); err == nil {
		t.Fatal("unapproved destination accepted")
	}
	if _, err := m.Prepare("k1", Target{Protocol: "telnet", Host: "192.0.2.6"}); err == nil || err.Error() != "Telnet sign-in needs a saved password, not an SSH key." {
		t.Fatalf("key for telnet: %v", err)
	}
	m.vault.State = "locked"
	if _, err := m.Prepare("c1", Target{Protocol: "ssh", Host: "192.0.2.5"}); err == nil {
		t.Fatal("locked vault used")
	}
}

// fakeVault is /api/credentials* over memory.
type fakeVault struct {
	mu       sync.Mutex
	state    string
	entries  []Entry
	secrets  map[string]string
	requests []string
	bodies   []map[string]any
	prompts  Prompts
}

func (f *fakeVault) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	f.bodies = append(f.bodies, body)
	out := json.NewEncoder(w)
	vault := map[string]any{"available": true, "state": f.state, "mode": "password"}
	switch {
	case r.URL.Path == "/api/credentials" && r.Method == "GET":
		out.Encode(map[string]any{"entries": f.entries, "vault": vault})
	case r.URL.Path == "/api/credentials" && r.Method == "POST":
		id, _ := body["id"].(string)
		if id == "" {
			id = "c" + strconv.Itoa(len(f.entries)+1)
		}
		e := Entry{ID: id, Name: body["name"].(string), Username: body["username"].(string), Kind: body["kind"].(string), UpdatedAt: "2026-12-05"}
		if raw, ok := body["bindings"].([]any); ok {
			b, _ := json.Marshal(raw)
			json.Unmarshal(b, &e.Bindings)
		}
		if s, ok := body["secret"].(string); ok {
			f.secrets[id] = s
		}
		replaced := false
		for i := range f.entries {
			if f.entries[i].ID == id {
				f.entries[i], replaced = e, true
			}
		}
		if !replaced {
			f.entries = append(f.entries, e)
		}
		out.Encode(map[string]any{"entry": e})
	case strings.HasSuffix(r.URL.Path, "/bindings"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/credentials/"), "/bindings")
		b, _ := json.Marshal(body["binding"])
		var x Binding
		json.Unmarshal(b, &x)
		for i := range f.entries {
			if f.entries[i].ID == id {
				f.entries[i].Bindings = append(f.entries[i].Bindings, x)
			}
		}
		out.Encode(map[string]any{"ok": true})
	case r.URL.Path == "/api/credential-vault":
		if body["action"] == "unlock" {
			secret, _ := body["secret"].(map[string]any)
			if secret["password"] != "fixture pass" {
				w.WriteHeader(400)
				out.Encode(map[string]string{"error": "The master password is not correct."})
				return
			}
			f.state = "unlocked"
		}
		out.Encode(map[string]any{"available": true, "state": f.state, "mode": "password"})
	case r.URL.Path == "/api/credentials/prompts":
		if r.Method == "POST" {
			f.prompts[body["setting"].(string)] = body["enabled"].(bool)
		}
		out.Encode(map[string]any{"prompts": f.prompts})
	default:
		http.NotFound(w, r)
	}
}

func fakeShell(t *testing.T, f *fakeVault) (*app.Shell, *ui.UI, func()) {
	t.Helper()
	nativeuitest.LoadIcons(t)
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	s := app.NewShell(engine.New(srv.URL, "token"), "0.0.0")
	queue := make(chan func(), 64)
	s.SetPost(func(fn func()) { queue <- fn })
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), s)
	u.Resize(ui.Size{W: 1280, H: 800})
	settle := func() {
		t.Helper()
		for {
			select {
			case fn := <-queue:
				fn()
				u.Layout()
			case <-time.After(150 * time.Millisecond):
				return
			}
		}
	}
	return s, u, settle
}

func ctxOf(u *ui.UI) *ui.Ctx { return &ui.Ctx{UI: u, Theme: ui.Dark, Host: nativeuitest.NewHost()} }

func TestManagerUnlocksSavesAndApproves(t *testing.T) {
	f := &fakeVault{state: "locked", secrets: map[string]string{}, prompts: Prompts{"approveDestinations": true, "approveTelnet": true, "askNewHostKeys": true}}
	sh, u, settle := fakeShell(t, f)
	m := For(sh)
	x := ctxOf(u)
	m.Show(x)
	settle()
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "credentials-locked-dark")
	if m.Ready() || m.open == nil {
		t.Fatal("not shown locked")
	}
	// Unlock through the app's own form; a wrong password changes nothing.
	m.VaultAction(x, "unlock", func(err error) {
		if err != nil {
			t.Errorf("unlock: %v", err)
		}
	})
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "credentials-unlock-dark")
	var fields []*ui.TextField
	var accept *ui.Button
	ov := u.Overlays()
	ui.Walk(ov[len(ov)-1].Widget, func(w ui.Widget) bool {
		if tf, ok := w.(*ui.TextField); ok {
			fields = append(fields, tf)
		}
		if b, ok := w.(*ui.Button); ok && b.Text == "Unlock" {
			accept = b
		}
		return true
	})
	if len(fields) != 1 || !fields[0].Password {
		t.Fatalf("unlock fields %d", len(fields))
	}
	fields[0].SetValue("fixture pass")
	accept.OnClick()
	if fields[0].Value != "" {
		t.Fatal("password kept after the form closed")
	}
	settle()
	if !m.Ready() {
		t.Fatalf("not unlocked: %+v", m.vault)
	}
	// Save a credential with a destination from the manager's form.
	md := m.open
	md.name.SetValue("Core switch admin")
	md.username.SetValue("admin")
	md.secret.SetValue("s3cret-fixture")
	md.host.SetValue("192.0.2.5")
	md.saveForm()
	settle()
	if len(m.entries) != 1 || m.entries[0].Bindings[0].Label() != "SSH · admin@192.0.2.5:22 · host key checked on first connect" {
		t.Fatalf("entries %+v", m.entries)
	}
	if f.secrets["c1"] != "s3cret-fixture" || md.secret.Value != "" {
		t.Fatal("secret not sent once or not cleared")
	}
	u.Layout()
	nativeuitest.Render(t, u, ui.Size{W: 1280, H: 800}, "credentials-unlocked-dark")
	// A new destination goes through the engine's approval.
	var got Use
	m.Approve("c1", Target{Protocol: "telnet", Host: "192.0.2.9"}, func(u Use, err error) {
		if err != nil {
			t.Errorf("approve: %v", err)
		}
		got = u
	})
	settle()
	if got.CredentialID != "c1" || got.Username != "admin" {
		t.Fatalf("use %+v", got)
	}
	// Turning a prompt off is asked of the engine (which confirms natively).
	md.setPrompt("askNewHostKeys", md.promptBoxes["askNewHostKeys"], false)
	settle()
	if f.prompts["askNewHostKeys"] || md.promptBoxes["askNewHostKeys"].Checked {
		t.Fatal("prompt not turned off")
	}
	// No request ever reads a secret back.
	for i, r := range f.requests {
		if strings.Contains(r, "secret") {
			t.Errorf("request %d: %s", i, r)
		}
	}
}
