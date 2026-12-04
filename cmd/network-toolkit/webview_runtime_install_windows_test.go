//go:build windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The signer check reads Windows' own answer: Microsoft Edge (signed by
// Microsoft Corporation, preinstalled on hosted runners) passes, and this
// unsigned test program does not.
func TestWebViewSignerReadsMicrosoftsSignature(t *testing.T) {
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe")
	if _, err := os.Stat(edge); err != nil {
		t.Skip("Microsoft Edge is not installed here")
	}
	held, err := fullInstallOpenHeld(edge)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	signer, err := webViewSigner(edge, syscall.Handle(held.Fd()))
	if err != nil || signer != webViewMicrosoftSigner {
		t.Fatalf("Edge signer: %q %v", signer, err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), webViewBootstrapperName)
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := webViewRunVerified(t.Context(), copyPath); err == nil {
		t.Fatal("an unsigned program named like Microsoft's installer was started")
	}
}
