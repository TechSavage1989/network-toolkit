package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// legacyOnlySSHServer serves SSH handshakes that offer only the given key
// exchanges and ciphers, as an older switch does. It never authenticates.
func legacyOnlySSHServer(t *testing.T, kex, ciphers []string) (int, ssh.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{Config: ssh.Config{KeyExchanges: kex, Ciphers: ciphers}}
	cfg.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
		return nil, errors.New("no sign-in in this fixture")
	}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
				_, _, _, _ = ssh.NewServerConn(conn, cfg)
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, signer.PublicKey()
}

func TestCredentialInspectionReachesLegacyOnlyServers(t *testing.T) {
	port, key := legacyOnlySSHServer(t, []string{ssh.InsecureKeyExchangeDH14SHA1}, []string{ssh.InsecureCipherAES128CBC})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := inspectCredentialDestination(ctx, credentialBinding{Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: "operator"})
	if err != nil {
		t.Fatalf("inspection of a legacy-only server failed: %v", err)
	}
	if want := ssh.FingerprintSHA256(key); got != want {
		t.Fatalf("fingerprint %s, want %s", got, want)
	}
}

func TestCredentialInspectionNamesWhyItFailed(t *testing.T) {
	// Neither profile offers 3des-cbc. The server may close the connection
	// before the client reports the mismatch, so accept either reason.
	port, _ := legacyOnlySSHServer(t, []string{ssh.InsecureKeyExchangeDH14SHA1}, []string{ssh.InsecureCipherTripleDESCBC})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := inspectCredentialDestination(ctx, credentialBinding{Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: "operator"})
	if err == nil {
		t.Fatal("inspection agreed on a cipher neither profile offers")
	}
	text := err.Error()
	if !strings.HasPrefix(text, "Could not inspect the SSH server identity (") || strings.Contains(text, "127.0.0.1") {
		t.Fatalf("error %q does not give a reason without the address", text)
	}
	if strings.Contains(text, "no common") && !strings.Contains(text, ssh.InsecureCipherTripleDESCBC) {
		t.Fatalf("error %q does not name what the server offers", text)
	}
}

func TestInspectFailureReasonNamesTheServerOffer(t *testing.T) {
	err := fmt.Errorf("SFTP SSH handshake: %w", &ssh.AlgorithmNegotiationError{What: "host key", RequestedAlgorithms: []string{ssh.InsecureKeyAlgoDSA}})
	if got := inspectFailureReason(err); got != "no common SSH host key algorithm; the server offers ssh-dss" {
		t.Fatalf("reason %q", got)
	}
}
