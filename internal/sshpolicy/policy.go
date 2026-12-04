// Package sshpolicy defines the one SSH algorithm policy shared by the
// interactive terminal, the SFTP browser and the standalone SFTP check.
package sshpolicy

import (
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	// Automatic offers the modern algorithms first and a finite list of older
	// ones after them, as PuTTY and OpenSSH clients do. SSH picks the first
	// algorithm in the client's list that the server also supports, and the
	// lists are covered by the signed key exchange, so a server that supports a
	// modern method always gets it: older methods are used only by servers that
	// offer nothing newer.
	Automatic = "auto"
	// Strict offers the modern algorithms only.
	Strict = "strict"
)

// Normalize maps a requested or saved value to the policy in force. Values
// written by earlier versions ("modern", the old default, "legacy", or none)
// mean Automatic (owner decision after v1.21.102). Anything else is refused.
func Normalize(value string) (string, bool) {
	switch value {
	case "", Automatic, "modern", "legacy":
		return Automatic, true
	case Strict:
		return Strict, true
	}
	return "", false
}

// Older algorithms appended after the modern ones in Automatic. Keep this list
// finite: never add RC4, certificates of insecure key types or "none".
var (
	OlderKeyExchanges = []string{ssh.InsecureKeyExchangeDH14SHA1, ssh.InsecureKeyExchangeDHGEXSHA1, ssh.InsecureKeyExchangeDH1SHA1}
	OlderHostKeys     = []string{ssh.KeyAlgoRSA, ssh.InsecureKeyAlgoDSA}
	OlderCiphers      = []string{ssh.InsecureCipherAES128CBC, ssh.InsecureCipherTripleDESCBC}
	OlderMACs         = []string{ssh.InsecureHMACSHA196}
)

// Algorithms returns a fresh copy of the lists for one connection.
func Algorithms(compatibility string) ssh.Algorithms {
	algorithms := ssh.SupportedAlgorithms()
	hostKeys := make([]string, 0, len(algorithms.HostKeys))
	for _, name := range algorithms.HostKeys {
		if !strings.Contains(name, "-cert-") {
			hostKeys = append(hostKeys, name)
		}
	}
	algorithms.HostKeys = hostKeys
	if policy, _ := Normalize(compatibility); policy != Strict {
		algorithms.KeyExchanges = append(algorithms.KeyExchanges, OlderKeyExchanges...)
		algorithms.HostKeys = append(algorithms.HostKeys, OlderHostKeys...)
		algorithms.Ciphers = append(algorithms.Ciphers, OlderCiphers...)
		algorithms.MACs = append(algorithms.MACs, OlderMACs...)
	}
	return algorithms
}
