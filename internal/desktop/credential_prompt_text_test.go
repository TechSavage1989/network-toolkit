package desktop

import (
	"context"
	"strings"
	"testing"
)

func TestCredentialPromptTextSaysWhatEachPromptProtects(t *testing.T) {
	for setting, want := range map[string]string{
		"approveDestinations": "exact host, port and username",
		"approveTelnet":       "not encrypted",
		"askNewHostKeys":      "man-in-the-middle",
	} {
		text, err := credentialPromptText(setting)
		if err != nil || !strings.Contains(text, want) {
			t.Fatalf("%s: %v %q", setting, err, text)
		}
	}
	if _, err := credentialPromptText("other"); err == nil {
		t.Fatal("an unknown prompt had a question")
	}
	allowed, err := confirmCredentialPrompt(context.Background(), "approveTelnet", func(string) (bool, error) { return false, nil })
	if allowed || err != nil {
		t.Fatalf("a declined question allowed the change: %v %v", allowed, err)
	}
}
