package terminal

import (
	"context"
	"errors"
	"testing"
)

// Owner request after v1.21.102: the question before trusting a new SSH host
// key can be turned off in Password manager. A new key is then trusted and
// remembered without asking; a changed key still asks and is refused unless
// the user verifies it.
func TestTrustNewHostKeysWithoutAskingStillGuardsChangedKeys(t *testing.T) {
	store, _ := sharedKnownHostStores(t)
	trust := true
	store.trustNew = func() bool { return trust }
	key, _ := generateSSHKey(t)
	other, _ := generateSSHKey(t)
	ctx := context.Background()
	if err := store.verify(ctx, "core.test:22", key.PublicKey(), knownHostNoPrompt(t)); err != nil {
		t.Fatalf("new host key not trusted without asking: %v", err)
	}
	if names := knownHostNames(t, store); names != "core.test:22" {
		t.Fatalf("new host key not remembered: %q", names)
	}
	asked := 0
	err := store.verify(ctx, "core.test:22", other.PublicKey(), func(_ context.Context, p Prompt) (PromptReply, error) {
		asked++
		if !p.Changed {
			t.Error("a changed key was not presented as changed")
		}
		return PromptReply{Action: "reject"}, nil
	})
	if asked != 1 || err == nil {
		t.Fatalf("a changed host key was accepted without asking: asked %d, %v", asked, err)
	}
	trust = false
	asked = 0
	err = store.verify(ctx, "edge.test:22", other.PublicKey(), func(context.Context, Prompt) (PromptReply, error) {
		asked++
		return PromptReply{}, errors.New("declined")
	})
	if asked != 1 || err == nil {
		t.Fatalf("with the question on, a new key was not asked about: asked %d, %v", asked, err)
	}
}
