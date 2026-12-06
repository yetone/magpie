package mtls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"net"
	"os"
	"slices"
	"testing"
	"time"
)

// The local CA may name only this computer: localhost, its hostname
// (and .local) when that isn't a suffix the internet delegates, and a
// dotted hostname only under a name never delegated.
func TestLocalNames(t *testing.T) {
	for h, want := range map[string][]string{
		"":                 {"localhost"},
		"localhost":        {"localhost"},
		"Yetones-MacBook":  {"localhost", "yetones-macbook", "yetones-macbook.local"},
		"mac.local":        {"localhost", "mac.local"},
		"nas.lan":          {"localhost", "nas.lan"},
		"box.home.arpa":    {"localhost", "box.home.arpa"},
		"dev":              {"localhost"}, // the .dev TLD
		"app":              {"localhost"},
		"com":              {"localhost"},
		"host.example.com": {"localhost"},
		"192.168.1.2":      {"localhost"},
		"bad name":         {"localhost"},
		"*":                {"localhost"},
		".local":           {"localhost"},
		"desktop-ab12cd3.": {"localhost", "desktop-ab12cd3", "desktop-ab12cd3.local"},
	} {
		if got := LocalNames(h); !slices.Equal(got, want) {
			t.Errorf("LocalNames(%q) = %v, want %v", h, got, want)
		}
	}
}

// The local CA is name-constrained (critical), for server certificates
// alone, signs no CA under it, and its key is the user's alone; a
// certificate it signs for this computer verifies, and one it signs for
// a public name or address, or for client auth, doesn't, even made by
// hand around LocalServerCert's own check.
func TestLocalCAConstrained(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	if st.HasLocalCA() {
		t.Fatal("a local CA before one was made")
	}
	if ca, _, err := st.LoadLocalCA(); ca != nil || err != nil {
		t.Fatalf("LoadLocalCA before: %v %v", ca, err)
	}
	ca, key, err := st.LocalCA()
	if err != nil {
		t.Fatal(err)
	}
	if !ca.IsCA || !ca.MaxPathLenZero || !ca.PermittedDNSDomainsCritical || !slices.Contains(ca.PermittedDNSDomains, "localhost") ||
		len(ca.PermittedIPRanges) != len(LocalIPRanges) || !slices.Equal(ca.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) {
		t.Fatalf("local CA: %+v", ca)
	}
	if fi, err := os.Stat(st.localCAKeyFile()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}
	again, _, err := st.LocalCA()
	if err != nil || !again.Equal(ca) {
		t.Fatal("LocalCA made another CA")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	verify := func(c *x509.Certificate, name string, use x509.ExtKeyUsage) error {
		_, err := c.Verify(x509.VerifyOptions{Roots: roots, DNSName: name, KeyUsages: []x509.ExtKeyUsage{use}})
		return err
	}

	ok, err := st.LocalServerCert([]string{"localhost", "a.localhost"}, []net.IP{net.IPv4(127, 0, 0, 1).To4(), net.IPv6loopback, net.ParseIP("192.168.1.20").To4(), net.ParseIP("100.101.2.3").To4()})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"localhost", "a.localhost", "127.0.0.1", "::1", "192.168.1.20", "100.101.2.3"} {
		if err := verify(ok.Leaf, n, x509.ExtKeyUsageServerAuth); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	if err := verify(ok.Leaf, "localhost", x509.ExtKeyUsageClientAuth); err == nil {
		t.Error("the local CA's certificate verified for client auth")
	}

	for _, n := range []string{"example.com", "localhost.example.com", "evil-localhost", "dev"} {
		if _, err := st.LocalServerCert([]string{n}, nil); err == nil {
			t.Errorf("LocalServerCert signed for %s", n)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2001:4860:4860::8888", "172.32.0.1"} {
		if _, err := st.LocalServerCert(nil, []net.IP{net.ParseIP(ip)}); err == nil {
			t.Errorf("LocalServerCert signed for %s", ip)
		}
	}

	// signed by hand, past LocalServerCert's check: what a stolen key
	// could make. Every verifier that reads the constraints refuses it.
	var subKey *ecdsa.PrivateKey
	byHand := func(names []string, ips []net.IP, eku x509.ExtKeyUsage, isCA bool) *x509.Certificate {
		t.Helper()
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		subKey = k
		tmpl := &x509.Certificate{
			SerialNumber: serial(), Subject: pkix.Name{CommonName: "x"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{eku},
			DNSNames: names, IPAddresses: ips,
		}
		if isCA {
			tmpl.IsCA, tmpl.BasicConstraintsValid, tmpl.KeyUsage = true, true, x509.KeyUsageCertSign
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &k.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		return c
	}
	var inv x509.CertificateInvalidError
	if err := verify(byHand([]string{"www.google.com"}, nil, x509.ExtKeyUsageServerAuth, false), "www.google.com", x509.ExtKeyUsageServerAuth); !errors.As(err, &inv) || inv.Reason != x509.CANotAuthorizedForThisName {
		t.Errorf("a public name: %v", err)
	}
	if err := verify(byHand(nil, []net.IP{net.ParseIP("1.1.1.1")}, x509.ExtKeyUsageServerAuth, false), "1.1.1.1", x509.ExtKeyUsageServerAuth); !errors.As(err, &inv) || inv.Reason != x509.CANotAuthorizedForThisName {
		t.Errorf("a public address: %v", err)
	}
	// a public name beside a local one still fails: every name is checked
	if err := verify(byHand([]string{"localhost", "bank.example"}, nil, x509.ExtKeyUsageServerAuth, false), "localhost", x509.ExtKeyUsageServerAuth); err == nil {
		t.Error("a certificate naming a public name beside localhost verified")
	}
	if err := verify(byHand([]string{"localhost"}, nil, x509.ExtKeyUsageCodeSigning, false), "localhost", x509.ExtKeyUsageCodeSigning); err == nil {
		t.Error("a code-signing certificate verified under the local CA")
	}
	// an intermediate under it: path length zero
	sub := byHand([]string{"localhost"}, nil, x509.ExtKeyUsageServerAuth, true)
	inter := x509.NewCertPool()
	inter.AddCert(sub)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: serial(), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, sub, &k.PublicKey, subKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, DNSName: "localhost"}); err == nil {
		t.Error("a certificate under an intermediate the local CA signed verified")
	}

	if err := st.RemoveLocalCA(); err != nil || st.HasLocalCA() {
		t.Fatalf("RemoveLocalCA: %v", err)
	}
	if _, err := os.Stat(st.localCAFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the CA's file is left: %v", err)
	}
	if err := st.RemoveLocalCA(); err != nil {
		t.Fatalf("RemoveLocalCA again: %v", err)
	}
	if _, err := st.LocalServerCert([]string{"localhost"}, nil); err == nil {
		t.Error("signed with no local CA")
	}
}
