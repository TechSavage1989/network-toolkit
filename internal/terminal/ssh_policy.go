package terminal

import (
	"errors"
	"slices"

	"golang.org/x/crypto/ssh"
	"networktoolkit/internal/sshpolicy"
)

// sshAlgorithmPolicy returns the connection's lists: Automatic (the default)
// offers modern algorithms first and a finite list of older ones after them, as
// PuTTY does; Strict offers modern ones only. Certificates and host-key trust
// are unchanged.
func sshAlgorithmPolicy(compatibility string) ssh.Algorithms {
	return sshpolicy.Algorithms(compatibility)
}

// This typed diagnosis preserves the original error and offered algorithm
// lists. It means Automatic has an alternative for this failed category of a
// Strict connection, not that a retry will necessarily authenticate.
type sshLegacyRequiredError struct{ cause error }

func (e *sshLegacyRequiredError) Error() string { return e.cause.Error() }
func (e *sshLegacyRequiredError) Unwrap() error { return e.cause }

func diagnoseSSHHandshake(err error, compatibility string) error {
	if err == nil || compatibility != SSHCompatibilityStrict {
		return err
	}
	var negotiation *ssh.AlgorithmNegotiationError
	if !errors.As(err, &negotiation) {
		return err
	}
	var additions []string
	switch negotiation.What {
	case "key exchange":
		additions = sshpolicy.OlderKeyExchanges
	case "host key":
		additions = sshpolicy.OlderHostKeys
	case "client to server cipher", "server to client cipher":
		additions = sshpolicy.OlderCiphers
	case "client to server MAC", "server to client MAC":
		additions = sshpolicy.OlderMACs
	default:
		return err
	}
	for _, algorithm := range negotiation.RequestedAlgorithms {
		if slices.Contains(additions, algorithm) {
			return &sshLegacyRequiredError{cause: err}
		}
	}
	return err
}
