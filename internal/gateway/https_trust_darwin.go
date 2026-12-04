package gateway

import (
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// On a Mac the local CA goes into the login keychain, trusted as a root
// for SSL alone in the user's own trust settings: changing them asks for
// the user's password in macOS's own dialog, with no administrator and
// no other user touched. Apple's TLS (Safari, apps on URLSession), Chrome,
// Go programs and curl read these settings.

func loginKeychain() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	k := filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	if _, err := os.Stat(k); err != nil {
		return ""
	}
	return k
}

func canAskTrust() bool { return true }

func trustArgs(file string) []string {
	args := []string{"add-trusted-cert", "-r", "trustRoot", "-p", "ssl"}
	if k := loginKeychain(); k != "" {
		args = append(args, "-k", k)
	}
	return append(args, file)
}

func trustCommand(file string) string {
	return "security " + strings.Join(quoteAll(trustArgs(file)), " ")
}

func untrustCommand() string {
	return "security remove-trusted-cert " + shellWord(MTLSStore().LocalCAFile())
}

// securityErr reads what `security` said: a dismissed dialog is
// ErrTrustCanceled, and no dialog to be had (a session without a
// screen, over SSH) says what to run in Terminal.app instead.
func securityErr(out []byte, err error, cmd string) error {
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "canceled by the user") || strings.Contains(low, "cancelled by the user"):
		return ErrTrustCanceled
	case strings.Contains(low, "no user interaction was possible"):
		return errors.New("macOS can't ask for your password in this session: run this in Terminal on the Mac itself: " + cmd)
	case msg != "":
		return errors.New(msg)
	}
	return err
}

func osTrust(file string, _ *x509.Certificate) error {
	out, err := trustRun("security", trustArgs(file)...)
	return securityErr(out, err, trustCommand(file))
}

// notFound: `security` found nothing to remove, which is what was wanted.
func notFound(out []byte) bool {
	return strings.Contains(strings.ToLower(string(out)), "could not be found")
}

func osUntrust(file string, ca *x509.Certificate) error {
	out, err := trustRun("security", "remove-trusted-cert", file)
	if err != nil && !notFound(out) {
		return securityErr(out, err, untrustCommand())
	}
	args := []string{"delete-certificate", "-Z", sha1Hex(ca.Raw)}
	if k := loginKeychain(); k != "" {
		args = append(args, k)
	}
	if out, err := trustRun("security", args...); err != nil && !notFound(out) {
		return securityErr(out, err, "security "+strings.Join(args, " "))
	}
	return nil
}

func osVerifies(leaf, _ *x509.Certificate) bool { return platformVerifies(leaf) }
