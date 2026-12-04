package mtls

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// The local CA (eachg0 on X: apps that take only an https:// base URL,
// where mkcert and Caddy were each a chore): the one this computer's own
// trust store is given, by Settings → Network and sharing → Trust on this
// computer (`magpie https trust`), so an app here calling
// https://localhost:<port> trusts magpie with nothing else set up.
//
// It is a CA of its own, beside the one above, because a CA a computer
// trusts can vouch for any site it signs, and its key is a file on disk.
// So it is name-constrained (RFC 5280 NameConstraints, critical): it can
// sign only for localhost and its subdomains, this computer's own name
// (and name.local), loopback and the private and link-local address
// ranges, and only server certificates (its ExtKeyUsage). A certificate
// it signed for any public name or address fails verification in every
// client that checks the constraints (Go, OpenSSL, Apple's, Windows',
// browsers). The CA above stays as it was: other computers trust it, and
// dial magpie by DDNS and Tailscale names no constraint can list ahead.
//
// It is made only on that click, and removed with its key when trust is
// taken back.

func (s Store) localCAFile() string    { return filepath.Join(s.Dir, "local-ca.pem") }
func (s Store) localCAKeyFile() string { return filepath.Join(s.Dir, "local-ca-key.pem") }

// LocalCAFile is the local CA's certificate (NODE_EXTRA_CA_CERTS takes it).
func (s Store) LocalCAFile() string { return s.localCAFile() }

// HasLocalCA: the local CA was made, and not removed.
func (s Store) HasLocalCA() bool {
	_, err := os.Stat(s.localCAKeyFile())
	return err == nil
}

// LocalIPRanges are the addresses the local CA may sign for: loopback,
// the private ranges (RFC 1918, IPv6 unique-local), link-local and the
// shared range Tailscale and CGNAT use — none of them reached on the
// internet.
var LocalIPRanges = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "::1/128", "fc00::/7", "fe80::/10"} {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}()

// localSuffixes are names never delegated on the internet, which a
// hostname with a dot may end in and still be named.
var localSuffixes = []string{".local", ".lan", ".home.arpa", ".internal", ".localhost"}

// LocalNames are the DNS names the local CA may sign for, from this
// computer's hostname h: localhost (and, as a constraint, any
// x.localhost), h and h.local for a single-label h, or h itself when it
// ends in a name never delegated. A hostname that is a public suffix
// (a Mac named "dev" or "app") is left out: the constraint "dev" would
// cover every .dev site.
func LocalNames(h string) []string {
	names := []string{"localhost"}
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if h == "" || h == "localhost" || net.ParseIP(h) != nil || strings.ContainsAny(h, " *_/\\") {
		return names
	}
	if !strings.Contains(h, ".") {
		if _, icann := publicsuffix.PublicSuffix(h); icann {
			return names
		}
		return append(names, h, h+".local")
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(h, s) && len(h) > len(s) {
			return append(names, h)
		}
	}
	return names
}

// LoadLocalCA is the local CA, nil (and no error) when none was made.
func (s Store) LoadLocalCA() (*x509.Certificate, crypto.Signer, error) {
	cb, cerr := os.ReadFile(s.localCAFile())
	kb, kerr := os.ReadFile(s.localCAKeyFile())
	if errors.Is(cerr, os.ErrNotExist) && errors.Is(kerr, os.ErrNotExist) {
		return nil, nil, nil
	}
	if cerr != nil {
		return nil, nil, cerr
	}
	if kerr != nil {
		return nil, nil, kerr
	}
	return parsePair(cb, kb)
}

// LocalCA is the local CA, made on first use.
func (s Store) LocalCA() (*x509.Certificate, crypto.Signer, error) {
	mu.Lock()
	defer mu.Unlock()
	if ca, key, err := s.LoadLocalCA(); err != nil || ca != nil {
		return ca, key, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	host, _ := os.Hostname()
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:                serial(),
		Subject:                     pkix.Name{CommonName: strings.TrimSpace("magpie local CA " + host), Organization: []string{"magpie"}},
		NotBefore:                   now.Add(-time.Hour),
		NotAfter:                    now.Add(caLife),
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:                 []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid:       true,
		IsCA:                        true,
		MaxPathLenZero:              true,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         LocalNames(host),
		PermittedIPRanges:           LocalIPRanges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kder, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	if err := writeFile(s.localCAKeyFile(), pemOf("PRIVATE KEY", kder), 0o600); err != nil {
		return nil, nil, err
	}
	if err := writeFile(s.localCAFile(), pemOf("CERTIFICATE", der), 0o644); err != nil {
		os.Remove(s.localCAKeyFile())
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	return cert, key, err
}

// RemoveLocalCA deletes the local CA and its key.
func (s Store) RemoveLocalCA() error {
	mu.Lock()
	defer mu.Unlock()
	for _, f := range []string{s.localCAKeyFile(), s.localCAFile()} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// LocalScopeName: the local CA's constraints let it sign for the DNS
// name.
func LocalScopeName(ca *x509.Certificate, name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" || net.ParseIP(name) != nil {
		return false
	}
	return slices.ContainsFunc(ca.PermittedDNSDomains, func(d string) bool {
		return name == d || strings.HasSuffix(name, "."+d)
	})
}

// LocalScopeIP: the local CA's constraints let it sign for ip.
func LocalScopeIP(ca *x509.Certificate, ip net.IP) bool {
	return ip != nil && slices.ContainsFunc(ca.PermittedIPRanges, func(n *net.IPNet) bool { return n.Contains(ip) })
}

// LocalServerCert is a server certificate the local CA signs for names
// and ips, each of which its constraints must allow; made in memory.
func (s Store) LocalServerCert(names []string, ips []net.IP) (tls.Certificate, error) {
	ca, caKey, err := s.LoadLocalCA()
	if err != nil {
		return tls.Certificate{}, err
	}
	if ca == nil {
		return tls.Certificate{}, errors.New("no local CA")
	}
	for _, n := range names {
		if !LocalScopeName(ca, n) {
			return tls.Certificate{}, fmt.Errorf("the local CA can't sign for %s", n)
		}
	}
	for _, ip := range ips {
		if !LocalScopeIP(ca, ip) {
			return tls.Certificate{}, fmt.Errorf("the local CA can't sign for %s", ip)
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	cn := "localhost"
	if len(names) > 0 {
		cn = names[0]
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"magpie"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(serverLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     names,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der, ca.Raw}, PrivateKey: key, Leaf: leaf}, nil
}
