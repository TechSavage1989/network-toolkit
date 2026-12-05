//go:build windows

package main

import (
	"crypto/x509"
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
	var root []byte
	var status uint32
	var read bool
	webViewObserveChain = func(r []byte, s uint32, ok bool) { root, status, read = r, s, ok }
	defer func() { webViewObserveChain = nil }()
	signer, err := webViewSigner(edge, syscall.Handle(held.Fd()))
	if err != nil || signer != webViewMicrosoftSigner {
		t.Fatalf("Edge signer: %q %v", signer, err)
	}
	// The chain context is read the same way when the root is untrusted:
	// here it must be a trusted chain ending in a self-signed Microsoft root.
	if !read || status != 0 {
		t.Fatalf("chain not read: ok=%v status=0x%X", read, status)
	}
	cert, err := x509.ParseCertificate(root)
	if err != nil || cert.CheckSignatureFrom(cert) != nil || len(cert.Subject.Organization) == 0 || cert.Subject.Organization[0] != "Microsoft Corporation" {
		t.Fatalf("Edge chain root is not a self-signed Microsoft root: %v %v", err, cert)
	}
	t.Logf("Edge chain root %q pinned=%v", cert.Subject.CommonName, webViewPinnedRoot(root))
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
