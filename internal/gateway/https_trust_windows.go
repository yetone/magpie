package gateway

import (
	"crypto/x509"
	"errors"
	"strings"
)

// On Windows the local CA goes into the user's own Root store, which
// Windows confirms in its own dialog (the thumbprint shown there is the
// SHA-1 one); no administrator is asked. Edge, Chrome and Go programs
// read it.

func canAskTrust() bool { return true }

func trustCommand(file string) string { return `certutil -user -addstore Root "` + file + `"` }

func untrustCommand() string {
	return "certutil -user -delstore Root <thumbprint>"
}

// certutilErr reads what certutil said: "No" in Windows' dialog is
// ErrTrustCanceled (ERROR_CANCELLED, 0x800704c7).
func certutilErr(out []byte, err error) error {
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "800704c7") || strings.Contains(msg, "ERROR_CANCELLED") {
		return ErrTrustCanceled
	}
	if msg != "" {
		// certutil's last line says what failed
		lines := strings.Split(msg, "\n")
		return errors.New(strings.TrimSpace(lines[len(lines)-1]))
	}
	return err
}

func osTrust(file string, _ *x509.Certificate) error {
	out, err := trustRun("certutil", "-user", "-addstore", "Root", file)
	return certutilErr(out, err)
}

func osUntrust(_ string, ca *x509.Certificate) error {
	out, err := trustRun("certutil", "-user", "-delstore", "Root", sha1Hex(ca.Raw))
	if err != nil && (strings.Contains(string(out), "CRYPT_E_NOT_FOUND") || strings.Contains(string(out), "80092004")) {
		return nil // not in the store: what was wanted
	}
	return certutilErr(out, err)
}

func osVerifies(leaf, _ *x509.Certificate) bool { return platformVerifies(leaf) }
