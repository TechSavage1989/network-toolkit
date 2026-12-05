package terminal

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// TestConnectWithSavedCredential: the form links a saved credential, the
// connection carries only its ID, and a Telnet password typed to save never
// reaches the connect request.
func TestConnectWithSavedCredential(t *testing.T) {
	var mu sync.Mutex
	var connects []map[string]any
	var saves []map[string]any
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		out := json.NewEncoder(w)
		switch {
		case r.URL.Path == "/api/credentials" && r.Method == "GET":
			out.Encode(map[string]any{"vault": map[string]any{"available": true, "state": "unlocked"}, "entries": []map[string]any{
				{"id": "c1", "name": "Core", "username": "admin", "kind": "password", "bindings": []map[string]any{{"protocol": "ssh", "host": "192.0.2.5", "port": 22, "username": "admin"}, {"protocol": "telnet", "host": "192.0.2.5", "port": 23, "username": "admin"}}},
				{"id": "k1", "name": "Key", "username": "ops", "kind": "ssh-key"},
			}})
		case r.URL.Path == "/api/credentials" && r.Method == "POST":
			saves = append(saves, body)
			out.Encode(map[string]any{"entry": map[string]any{"id": "c2", "name": body["name"], "username": body["username"], "kind": body["kind"], "bindings": body["bindings"]}})
		case r.URL.Path == "/api/terminals" && r.Method == "POST":
			connects = append(connects, body)
			out.Encode(map[string]any{"session": map[string]any{"id": "n1", "type": body["type"], "host": "192.0.2.5", "state": "connecting"}})
		default:
			out.Encode(map[string]any{})
		}
	})
	w, _, settle := engineWorkspace(t, h)
	settle()
	w.openConnect("ssh", &Config{Type: "ssh", Host: "192.0.2.5", Port: 22, AuthMethod: "password", TimeoutMs: 10000})
	f := w.cform
	if f == nil || f.credSel == nil {
		t.Fatal("no Saved credential field")
	}
	settle()
	if len(f.credSel.Options) != 3 {
		t.Fatalf("options %+v", f.credSel.Options)
	}
	f.applyCredential("c1")
	if f.draft.Username != "admin" || f.draft.AuthMethod != "password" || !strings.Contains(f.credStatus.Text, "linked") {
		t.Fatalf("draft %+v status %q", f.draft, f.credStatus.Text)
	}
	f.password.SetValue("typed-but-unused")
	f.submit()
	settle()
	mu.Lock()
	if len(connects) != 1 || connects[0]["credentialId"] != "c1" || connects[0]["password"] != nil {
		t.Fatalf("connect %+v", connects)
	}
	mu.Unlock()

	// Telnet: only password credentials are offered; a typed password is for saving.
	w.openConnect("telnet", &Config{Type: "telnet", Host: "192.0.2.5", Port: 23, TimeoutMs: 10000})
	f = w.cform
	if len(f.credSel.Options) != 2 {
		t.Fatalf("telnet options %+v", f.credSel.Options)
	}
	f.draft.Username = "netops"
	f.password.SetValue("fixture-telnet")
	f.saveCredential()
	settle()
	mu.Lock()
	if len(saves) != 1 || saves[0]["secret"] != "fixture-telnet" || saves[0]["kind"] != "password" {
		t.Fatalf("save %+v", saves)
	}
	mu.Unlock()
	if f.draft.CredentialID != "c2" || f.password.Value != "" {
		t.Fatalf("after save: %q %q", f.draft.CredentialID, f.password.Value)
	}
	// An unapproved destination stops the connection with the page's message.
	f.draft.CredentialID = "c1"
	f.draft.Host = "192.0.2.77"
	f.submit()
	if !strings.Contains(f.errLbl.Text, "not approved") {
		t.Fatalf("error %q", f.errLbl.Text)
	}
}
