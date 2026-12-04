package gateway

import (
	"errors"
	"slices"
	"testing"
)

// On Windows, Trust on this computer adds the local CA to the user's own
// Root store, which Windows confirms; No there is a dismissal, and
// untrust deletes it by its thumbprint.
func TestTrustLocalWindows(t *testing.T) {
	mtlsHome(t, false)
	trusted := false
	fakeSystemTrust(t, &trusted)
	var runs [][]string
	out, fail := "", false
	was := trustRun
	trustRun = func(name string, args ...string) ([]byte, error) {
		runs = append(runs, append([]string{name}, args...))
		if fail {
			return []byte(out), errors.New("exit status 1")
		}
		return []byte(out), nil
	}
	t.Cleanup(func() { trustRun = was })

	out, fail = "CertUtil: -addstore command FAILED: 0x800704c7 (WIN32: 1223 ERROR_CANCELLED)", true
	if _, err := TrustLocal(); !errors.Is(err, ErrTrustCanceled) || MTLSStore().HasLocalCA() {
		t.Fatalf("canceled: %v", err)
	}
	out, fail, trusted = "", false, true
	got, err := TrustLocal()
	if err != nil || !got.Trusted {
		t.Fatalf("TrustLocal: %+v %v", got, err)
	}
	file := MTLSStore().LocalCAFile()
	if !slices.Equal(runs[len(runs)-1], []string{"certutil", "-user", "-addstore", "Root", file}) {
		t.Fatalf("ran %q", runs[len(runs)-1])
	}
	ca, _, _ := MTLSStore().LoadLocalCA()
	if _, err := UntrustLocal(); err != nil || MTLSStore().HasLocalCA() {
		t.Fatalf("UntrustLocal: %v", err)
	}
	if !slices.Equal(runs[len(runs)-1], []string{"certutil", "-user", "-delstore", "Root", sha1Hex(ca.Raw)}) {
		t.Fatalf("ran %q", runs[len(runs)-1])
	}
}
