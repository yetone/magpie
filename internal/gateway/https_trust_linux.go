package gateway

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/yetone/magpie/internal/update"
)

// On Linux the local CA goes into the system's anchors, which OpenSSL,
// curl, Python's ssl and Go read: Debian's, Ubuntu's and Alpine's
// /usr/local/share/ca-certificates and update-ca-certificates, or
// Fedora's and Arch's anchors folder and update-ca-trust. That is root's
// to change: magpie asks through polkit (pkexec), and where there is
// none, Settings shows the command to run with sudo.

// linuxAnchors is where the system's trust store takes a CA, and the
// command that rebuilds it; "" where neither is known. A var for the
// tests.
var linuxAnchors = func() (dir, rebuild string) {
	isDir := func(d string) bool { fi, err := os.Stat(d); return err == nil && fi.IsDir() }
	if _, err := exec.LookPath("update-ca-certificates"); err == nil && isDir("/usr/local/share/ca-certificates") {
		return "/usr/local/share/ca-certificates", "update-ca-certificates"
	}
	if _, err := exec.LookPath("update-ca-trust"); err == nil {
		for _, d := range []string{"/etc/pki/ca-trust/source/anchors", "/etc/ca-certificates/trust-source/anchors"} {
			if isDir(d) {
				return d, "update-ca-trust"
			}
		}
	}
	return "", ""
}

const linuxAnchorName = "magpie-local-ca.crt"

// linuxBundles are the files the system's roots are read from, as Go
// reads them; read again at each ask, as a process's own roots are read
// once.
var linuxBundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/ca-bundle.pem",
	"/etc/pki/tls/cacert.pem",
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
	"/etc/ssl/cert.pem",
}

// trustAsAdmin runs a script as root behind polkit's prompt; a test
// stands in for it.
var trustAsAdmin = func(script string) error {
	return update.AsAdmin("magpie is adding its local CA to this computer's trusted certificates.", script)
}

// hasPkexec: polkit can ask for the password. A var for the tests.
var hasPkexec = func() bool { _, err := exec.LookPath("pkexec"); return err == nil }

func canAskTrust() bool {
	dir, _ := linuxAnchors()
	return dir != "" && hasPkexec()
}

func trustScript(file string) string {
	dir, rebuild := linuxAnchors()
	if dir == "" {
		return ""
	}
	return "install -m 0644 " + shellWord(file) + " " + shellWord(filepath.Join(dir, linuxAnchorName)) + " && " + rebuild
}

func untrustScript() string {
	dir, rebuild := linuxAnchors()
	if dir == "" {
		return ""
	}
	return "rm -f " + shellWord(filepath.Join(dir, linuxAnchorName)) + " && " + rebuild
}

func trustCommand(file string) string {
	if s := trustScript(file); s != "" {
		return "sudo sh -c " + shellWord(s)
	}
	return ""
}

func untrustCommand() string {
	if s := untrustScript(); s != "" {
		return "sudo sh -c " + shellWord(s)
	}
	return ""
}

var errNoAnchors = errors.New("magpie doesn't know where this system keeps its trusted certificates: add the local CA's file to them by hand")

func asRoot(script string) error {
	if script == "" {
		return errNoAnchors
	}
	if !hasPkexec() {
		return errNoPrompt
	}
	err := trustAsAdmin(script)
	if errors.Is(err, update.ErrCanceled) {
		return ErrTrustCanceled
	}
	return err
}

func osTrust(file string, _ *x509.Certificate) error { return asRoot(trustScript(file)) }

func osUntrust(string, *x509.Certificate) error { return asRoot(untrustScript()) }

// osVerifies: the CA is among the system's roots as its files hold them
// now.
func osVerifies(_, ca *x509.Certificate) bool {
	for _, f := range linuxBundles {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for {
			var blk *pem.Block
			if blk, b = pem.Decode(b); blk == nil {
				break
			}
			if blk.Type == "CERTIFICATE" && bytes.Equal(blk.Bytes, ca.Raw) {
				return true
			}
		}
	}
	return false
}
