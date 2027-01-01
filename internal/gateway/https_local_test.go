package gateway

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"strings"
	"testing"
	"time"
)

// localCAFor is the local CA's certificate, made as Trust on this
// computer makes it (the system's trust itself is faked or not reached).
func localCAFor(t *testing.T) *x509.Certificate {
	t.Helper()
	ca, _, err := MTLSStore().LocalCA()
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

// servedLeaf is the certificate the gateway at addr serves a handshake for
// sni, verified by nothing.
func servedLeaf(t *testing.T, addr, sni string) *x509.Certificate {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 30 * time.Second}, "tcp", addr, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("handshake for %q: %v", sni, err)
	}
	defer c.Close()
	return c.ConnectionState().PeerCertificates[0]
}

// eachg0 on X: an app on this computer that takes only an https:// base
// URL. Once the local CA is made, this computer's connections to
// https://localhost, its own name or 127.0.0.1 get a certificate it
// signs, which a client trusting that CA alone verifies; a name it may
// not sign for, and every other computer, are served as before.
func TestHTTPSLocalCAThisComputer(t *testing.T) {
	key := mtlsHome(t, false)
	setHTTPS(t, true)
	addr := serveMTLSGateway(t, false, "")
	_, port, _ := net.SplitHostPort(addr)
	if code, body, err := mcall(t, trusting(t, magpieCA(t)), "GET", "https://localhost:"+port+"/v1/models", key); err != nil || code != 200 {
		t.Fatalf("before the local CA: %d %q %v", code, body, err)
	}
	if MTLSStore().HasLocalCA() {
		t.Fatal("a local CA before Trust on this computer")
	}
	local := localCAFor(t)
	c := trusting(t, local)
	for _, u := range []string{"https://localhost:" + port, "https://127.0.0.1:" + port} {
		if code, body, err := mcall(t, c, "GET", u+"/v1/models", key); err != nil || code != 200 {
			t.Errorf("%s with the local CA alone: %d %q %v", u, code, body, err)
		}
	}
	if code, body, err := mcall(t, plain, "GET", "http://"+addr+"/v1/models", key); err != nil || code != 200 {
		t.Errorf("plain http:// from this computer: %d %q %v", code, body, err)
	}
	leaf := servedLeaf(t, addr, "localhost")
	if leaf.Issuer.CommonName != local.Subject.CommonName || !strings.Contains(strings.Join(leaf.DNSNames, ","), "localhost") {
		t.Errorf("localhost served %v %v", leaf.Issuer, leaf.DNSNames)
	}
	// a name the local CA may not sign for: magpie's CA, as before
	if leaf := servedLeaf(t, addr, "magpie.example.com"); leaf.Issuer.CommonName == local.Subject.CommonName {
		t.Errorf("magpie.example.com served a certificate of the local CA's: %v", leaf.DNSNames)
	}

	// another computer: magpie's CA, as before
	far := serveMTLSGateway(t, true, "")
	if code, body, err := mcall(t, trusting(t, magpieCA(t)), "GET", "https://"+far+"/v1/models", key); err != nil || code != 200 {
		t.Errorf("another computer: %d %q %v", code, body, err)
	}
	if leaf := servedLeaf(t, far, "localhost"); leaf.Issuer.CommonName == local.Subject.CommonName {
		t.Error("another computer was served the local CA's certificate")
	}

	// untrusted: removed, and this computer is served magpie's CA again
	if err := MTLSStore().RemoveLocalCA(); err != nil {
		t.Fatal(err)
	}
	near := serveMTLSGateway(t, false, "")
	if leaf := servedLeaf(t, near, "localhost"); leaf.Issuer.CommonName == local.Subject.CommonName {
		t.Error("the local CA's certificate served after it was removed")
	}
}

// LocalTrustNow says nothing of a CA never made, and reaches no system
// tool for it.
func TestLocalTrustNoCA(t *testing.T) {
	mtlsHome(t, false)
	was := trustRun
	trustRun = func(name string, args ...string) ([]byte, error) {
		t.Errorf("ran %s %v", name, args)
		return nil, nil
	}
	t.Cleanup(func() { trustRun = was })
	if got := LocalTrustNow(); got != (LocalTrust{}) {
		t.Fatalf("LocalTrustNow = %+v", got)
	}
	if got, err := UntrustLocal(); err != nil || got != (LocalTrust{}) {
		t.Fatalf("UntrustLocal with no CA: %+v %v", got, err)
	}
}

// A fresh local CA isn't trusted by this computer's own verifier: the
// state is read from the system, not assumed after the click.
func TestLocalTrustReadsTheSystem(t *testing.T) {
	mtlsHome(t, false)
	localCAFor(t)
	got := LocalTrustNow()
	if got.Trusted || got.Fingerprint == "" || got.File != MTLSStore().LocalCAFile() {
		t.Fatalf("LocalTrustNow = %+v", got)
	}
}

func fakeSystemTrust(t *testing.T, trusted *bool) {
	t.Helper()
	was := systemTrusts
	systemTrusts = func(*x509.Certificate) bool { return *trusted }
	t.Cleanup(func() { systemTrusts = was })
}
