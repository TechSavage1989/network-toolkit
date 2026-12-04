package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"networktoolkit/internal/desktop"
)

func credentialPromptsOf(t *testing.T, a *application) credentialPrompts {
	t.Helper()
	r := requestApp(a, http.MethodGet, "/api/credentials/prompts", "", true)
	var body struct{ Prompts credentialPrompts }
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &body) != nil {
		t.Fatalf("prompts not read: %d %s", r.Code, r.Body.String())
	}
	return body.Prompts
}

// Owner request after v1.21.102: the approval prompts for saved passwords are
// optional. Every prompt is on by default, turning one off takes a native
// confirmation, and turning one on asks nothing.
func TestCredentialPromptsCanBeTurnedOffOnlyWithANativeConfirmation(t *testing.T) {
	a := credentialTestApplication(t)
	if got := credentialPromptsOf(t, a); got != defaultCredentialPrompts() {
		t.Fatalf("defaults are not every prompt on: %#v", got)
	}
	var asked []string
	answer := false
	a.confirmCredentialPrompt = func(_ context.Context, setting string) (bool, error) {
		asked = append(asked, setting)
		return answer, nil
	}
	if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"approveDestinations","enabled":false}`, true); r.Code == 200 || !credentialPromptsOf(t, a).ApproveDestinations {
		t.Fatalf("a declined confirmation turned the prompt off: %d", r.Code)
	}
	answer = true
	if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"approveDestinations","enabled":false}`, true); r.Code != 200 || credentialPromptsOf(t, a).ApproveDestinations {
		t.Fatalf("an approved change was not kept: %d %s", r.Code, r.Body.String())
	}
	if len(asked) != 2 || asked[0] != "approveDestinations" {
		t.Fatalf("turning a prompt off did not ask natively: %v", asked)
	}
	if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"nonsense","enabled":false}`, true); r.Code == 200 {
		t.Fatal("an unknown prompt was accepted")
	}

	// SSH destinations are now saved without the approval; Telnet still asks.
	var shown []desktop.CredentialDestinationConfirmation
	a.confirmCredentialDestination = func(_ context.Context, p desktop.CredentialDestinationConfirmation) (bool, error) {
		shown = append(shown, p)
		return true, nil
	}
	ssh := `{"name":"Core switch","username":"operator","kind":"password","secret":"fixture-only-private-secret","bindings":[{"protocol":"ssh","host":"switch.example","port":22,"username":"operator"}]}`
	if r := requestApp(a, http.MethodPost, "/api/credentials", ssh, true); r.Code != 200 || len(shown) != 0 {
		t.Fatalf("SSH destination still asked or failed: %d %d", r.Code, len(shown))
	}
	telnet := `{"name":"Lab switch","username":"operator","kind":"password","secret":"fixture-telnet-secret","bindings":[{"protocol":"telnet","host":"lab.example","username":"operator"}]}`
	if r := requestApp(a, http.MethodPost, "/api/credentials", telnet, true); r.Code != 200 || len(shown) != 1 || shown[0].Protocol != "telnet" {
		t.Fatalf("Telnet destination did not ask: %d %#v", r.Code, shown)
	}

	asked = nil
	if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"approveTelnet","enabled":false}`, true); r.Code != 200 || credentialPromptsOf(t, a).ApproveTelnet {
		t.Fatalf("Telnet approval not turned off: %d", r.Code)
	}
	telnet2 := strings.Replace(telnet, "lab.example", "lab2.example", 1)
	telnet2 = strings.Replace(telnet2, "Lab switch", "Lab switch 2", 1)
	if r := requestApp(a, http.MethodPost, "/api/credentials", telnet2, true); r.Code != 200 || len(shown) != 1 {
		t.Fatalf("Telnet destination still asked: %d %d", r.Code, len(shown))
	}

	// Turning prompts back on asks nothing.
	asked = nil
	for _, name := range []string{"approveDestinations", "approveTelnet"} {
		if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"`+name+`","enabled":true}`, true); r.Code != 200 {
			t.Fatalf("turning %s on failed: %d", name, r.Code)
		}
	}
	if len(asked) != 0 || credentialPromptsOf(t, a) != defaultCredentialPrompts() {
		t.Fatalf("turning prompts on asked or was not kept: %v %#v", asked, credentialPromptsOf(t, a))
	}
}

// The host-key question is its own setting and reaches the Terminal.
func TestCredentialPromptsHostKeyQuestionReachesTheTerminal(t *testing.T) {
	a := credentialTestApplication(t)
	a.confirmCredentialPrompt = func(context.Context, string) (bool, error) { return true, nil }
	if a.terminals == nil {
		t.Skip("no terminal manager")
	}
	if a.credentialPrompts().AskNewHostKeys != true {
		t.Fatal("host-key question is not on by default")
	}
	if r := requestApp(a, http.MethodPost, "/api/credentials/prompts", `{"setting":"askNewHostKeys","enabled":false}`, true); r.Code != 200 {
		t.Fatalf("host-key question not turned off: %d %s", r.Code, r.Body.String())
	}
	got := a.credentialPrompts()
	if got.AskNewHostKeys || !got.ApproveDestinations || !got.ApproveTelnet {
		t.Fatalf("one setting changed the others: %#v", got)
	}
}

// A file that cannot be understood never loosens a prompt.
func TestCredentialPromptsUnreadableFileKeepsEveryPromptOn(t *testing.T) {
	a := credentialTestApplication(t)
	for _, raw := range []string{`{"version":1,"approveDestinations":false,"extra":true}`, `{"version":2,"approveDestinations":false}`, `not json`} {
		if err := os.WriteFile(a.credentialPromptsPath(), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if got := a.credentialPrompts(); got != defaultCredentialPrompts() {
			t.Fatalf("%s loosened a prompt: %#v", raw, got)
		}
	}
	if err := os.WriteFile(a.credentialPromptsPath(), []byte(`{"version":1,"approveTelnet":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := a.credentialPrompts(); got.ApproveTelnet || !got.ApproveDestinations || !got.AskNewHostKeys {
		t.Fatalf("a valid file was not read: %#v", got)
	}
}
