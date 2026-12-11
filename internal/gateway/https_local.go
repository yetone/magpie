package gateway

import (
	"context"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/mtls"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/update"
)

// HTTPS for apps on this computer (eachg0 on X: "那些只认 HTTPS 网关的程序
// 有没有统一的接法？mkcert 和 Caddy 我都试过了都还是很麻烦的"). With HTTPS on,
// this computer's connections are sniffed (tlsListener), so
// https://localhost:<port> answers too; what was missing was a
// certificate this computer trusts. Settings → Network and sharing →
// Trust on this computer (`magpie https trust`) makes magpie's local CA
// (mtls/local.go: name-constrained to localhost, this computer's name and
// private addresses) and has the system trust it, behind the system's own
// prompt:
//
//   - macOS: the login keychain, trusted for SSL alone in the user's
//     trust settings (`security add-trusted-cert -r trustRoot -p ssl`),
//     which asks for the user's password in macOS's own dialog. Apple's
//     TLS, Safari and Chrome, Go programs and curl read it;
//   - Windows: the user's Root store (`certutil -user -addstore Root`),
//     which Windows confirms in its own dialog. Edge, Chrome and Go
//     programs read it;
//   - Linux: the system's anchors (update-ca-certificates, or
//     update-ca-trust) as root through pkexec, or a command to run where
//     there is no polkit prompt. OpenSSL, curl, Python's ssl and Go read
//     them.
//
// Node apps (Claude Code among them) read none of these: they take
// NODE_EXTRA_CA_CERTS=<the local CA's file>, which Settings shows to copy.
//
// From then on a connection from this computer that dials a name or an
// address the local CA may sign for is served a certificate it signs
// (localFirst), whatever serves other computers: magpie's CA, the one
// imported, or --tls-cert. Other computers, WSL's included, are served as
// before. Taking trust back (`magpie https untrust`) removes it from the
// system and deletes the local CA and its key.

// localFirst serves this computer's connections a certificate the local
// CA signs, when one was made and may sign for what was dialled, and
// every other connection next's.
func localFirst(next func(*tls.ClientHelloInfo) (*tls.Certificate, error)) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if c := localServerCert(hello); c != nil {
			return c, nil
		}
		return next(hello)
	}
}

var localCerts struct {
	sync.Mutex
	key   string
	stamp fileStamp
	made  time.Time
	cert  *tls.Certificate
}

// localServerCert is the local CA's certificate for hello, nil when the
// connection isn't this computer's, there is no local CA, or it may not
// sign for the name or address dialled (a Tailscale name of this
// computer, a public address of its own).
func localServerCert(hello *tls.ClientHelloInfo) *tls.Certificate {
	if hello == nil || hello.Conn == nil || !fromThisComputer(hello.Conn) {
		return nil
	}
	st := MTLSStore()
	if !st.HasLocalCA() {
		return nil
	}
	ca, err := localCA(st)
	if err != nil || ca == nil {
		return nil
	}
	names := slices.Clone(ca.PermittedDNSDomains)
	ips := []net.IP{net.IPv4(127, 0, 0, 1).To4(), net.IPv6loopback}
	sni := strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")
	if sni != "" {
		if !mtls.LocalScopeName(ca, sni) {
			return nil
		}
		if !slices.Contains(names, sni) {
			names = append(names, sni)
		}
	} else {
		la, ok := hello.Conn.LocalAddr().(*net.TCPAddr)
		if !ok || !mtls.LocalScopeIP(ca, la.IP) {
			return nil
		}
		if ip := la.IP; !ip.IsLoopback() {
			if v4 := ip.To4(); v4 != nil {
				ip = v4
			}
			ips = append(ips, ip)
		}
	}
	var key strings.Builder
	key.WriteString(st.LocalCAFile() + "|" + strings.Join(names, ","))
	for _, ip := range ips {
		key.WriteString("|" + ip.String())
	}
	localCerts.Lock()
	defer localCerts.Unlock()
	stamp := stampOf(st.LocalCAFile())
	if localCerts.cert != nil && localCerts.key == key.String() && localCerts.stamp == stamp && time.Since(localCerts.made) < 24*time.Hour {
		return localCerts.cert
	}
	c, err := st.LocalServerCert(names, ips)
	if err != nil {
		return nil
	}
	localCerts.key, localCerts.stamp, localCerts.made, localCerts.cert = key.String(), stamp, time.Now(), &c
	return &c
}

var localCACache struct {
	sync.Mutex
	file  string
	stamp fileStamp
	ca    *x509.Certificate
}

// localCA is the local CA's certificate, read again when its file changes.
func localCA(st mtls.Store) (*x509.Certificate, error) {
	localCACache.Lock()
	defer localCACache.Unlock()
	now := stampOf(st.LocalCAFile())
	if localCACache.ca != nil && localCACache.file == st.LocalCAFile() && localCACache.stamp == now {
		return localCACache.ca, nil
	}
	ca, _, err := st.LoadLocalCA()
	if err != nil || ca == nil {
		return nil, err
	}
	localCACache.file, localCACache.stamp, localCACache.ca = st.LocalCAFile(), now, ca
	return ca, nil
}

// LocalTrust is whether this computer trusts magpie's local CA.
type LocalTrust struct {
	Trusted bool `json:"trusted"`
	// Fingerprint: the local CA's SHA-256, once made; File its
	// certificate, for NODE_EXTRA_CA_CERTS
	Fingerprint string `json:"fingerprint,omitempty"`
	File        string `json:"file,omitempty"`
	// Command: what to run in a terminal, where magpie can't ask for the
	// administrator's password itself (Linux without polkit)
	Command string `json:"command,omitempty"`
}

// ErrTrustCanceled is the system's prompt dismissed: nothing changed.
var ErrTrustCanceled = errors.New("canceled")

// errNoPrompt: this system has no prompt magpie can raise; the command
// is to be run by hand.
var errNoPrompt = errors.New("no prompt")

var trustMu sync.Mutex

// LocalTrustNow says whether this computer trusts the local CA now, as
// the system's own verifier answers.
func LocalTrustNow() LocalTrust {
	st := MTLSStore()
	if !st.HasLocalCA() {
		return LocalTrust{}
	}
	ca, _, err := st.LoadLocalCA()
	if err != nil || ca == nil {
		return LocalTrust{}
	}
	t := LocalTrust{Fingerprint: Fingerprint(ca.Raw), File: st.LocalCAFile()}
	t.Trusted = systemTrusts(ca)
	if !t.Trusted && !canAskTrust() {
		t.Command = trustCommand(st.LocalCAFile())
	}
	return t
}

// systemTrusts: this computer's verifier takes a certificate the local
// CA signs for localhost. A var for the tests.
var systemTrusts = func(ca *x509.Certificate) bool {
	c, err := MTLSStore().LocalServerCert([]string{"localhost"}, []net.IP{net.IPv4(127, 0, 0, 1).To4()})
	if err != nil {
		return false
	}
	return osVerifies(c.Leaf, ca)
}

// TrustLocal makes the local CA, if there is none, and has this computer
// trust it, behind the system's own prompt. The prompt dismissed is
// ErrTrustCanceled; where magpie can't raise one, LocalTrustNow's Command
// says what to run. A CA made for a trust that didn't happen is removed,
// so none is left that nothing asked for.
func TrustLocal() (LocalTrust, error) {
	trustMu.Lock()
	defer trustMu.Unlock()
	st := MTLSStore()
	made := !st.HasLocalCA()
	ca, _, err := st.LocalCA()
	if err != nil {
		return LocalTrust{}, err
	}
	err = osTrust(st.LocalCAFile(), ca)
	if errors.Is(err, errNoPrompt) {
		// kept: the command shown names its file
		return LocalTrustNow(), nil
	}
	if err != nil && made {
		st.RemoveLocalCA()
	}
	if err != nil {
		return LocalTrustNow(), err
	}
	return LocalTrustNow(), nil
}

// UntrustLocal takes the local CA out of this computer's trust store and
// deletes it and its key. Dismissing the prompt leaves both as they were.
func UntrustLocal() (LocalTrust, error) {
	trustMu.Lock()
	defer trustMu.Unlock()
	st := MTLSStore()
	ca, _, err := st.LoadLocalCA()
	if err != nil {
		return LocalTrustNow(), err
	}
	if ca == nil {
		return LocalTrust{}, nil
	}
	if err := osUntrust(st.LocalCAFile(), ca); err != nil {
		if errors.Is(err, errNoPrompt) {
			return LocalTrustNow(), errors.New("run this in a terminal, then try again: " + untrustCommand())
		}
		return LocalTrustNow(), err
	}
	if err := st.RemoveLocalCA(); err != nil {
		return LocalTrustNow(), err
	}
	return LocalTrust{}, nil
}

// LocalURL is the address an app on this computer calls magpie at over
// https://.
func LocalURL() string { return "https://localhost:" + Port() }

// sha1Hex is der's SHA-1 in hex, as certutil and security name a
// certificate by.
func sha1Hex(der []byte) string {
	sum := sha1.Sum(der)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// trustRun runs a system tool for trusting; a test stands in for it. It
// is ended after trustWait: macOS' `security` asks for the user's
// password, and waits without end for an answer nobody gives on a locked
// screen (#9846).
var trustRun = func(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), trustWait)
	defer cancel()
	return proc.CommandContext(ctx, name, args...).CombinedOutput()
}

// trustWait is the time the user has to answer the system's prompt to
// trust magpie's certificate.
const trustWait = 5 * time.Minute

// platformVerifies: the system's own verifier (Apple's, Windows') takes
// leaf for localhost, as it trusts now.
func platformVerifies(leaf *x509.Certificate) bool {
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: "localhost"})
	return err == nil
}

// shellWord quotes s for a shell, when it needs it.
func shellWord(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@=+,", r))
	}) < 0 {
		return s
	}
	return update.ShellQuote(s)
}

func quoteAll(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = shellWord(a)
	}
	return out
}
