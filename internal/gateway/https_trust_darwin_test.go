package gateway

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type ran struct {
	name string
	args []string
}

func fakeSecurity(t *testing.T, out string, fail bool) *[]ran {
	t.Helper()
	var runs []ran
	was := trustRun
	trustRun = func(name string, args ...string) ([]byte, error) {
		runs = append(runs, ran{name, args})
		if fail {
			return []byte(out), errors.New("exit status 1")
		}
		return []byte(out), nil
	}
	t.Cleanup(func() { trustRun = was })
	return &runs
}

// On a Mac, Trust on this computer adds the local CA to the login
// keychain, trusted as a root for SSL alone in the user's own trust
// settings (no -d, no administrator); untrust removes the trust and the
// certificate, and deletes the CA.
func TestTrustLocalMac(t *testing.T) {
	mtlsHome(t, false)
	kc := filepath.Join(os.Getenv("HOME"), "Library", "Keychains", "login.keychain-db")
	os.MkdirAll(filepath.Dir(kc), 0o700)
	os.WriteFile(kc, nil, 0o600)
	trusted := false
	fakeSystemTrust(t, &trusted)
	runs := fakeSecurity(t, "", false)
	trusted = true
	got, err := TrustLocal()
	if err != nil || !got.Trusted || got.Fingerprint == "" {
		t.Fatalf("TrustLocal: %+v %v", got, err)
	}
	file := MTLSStore().LocalCAFile()
	want := []string{"add-trusted-cert", "-r", "trustRoot", "-p", "ssl", "-k", kc, file}
	if len(*runs) != 1 || (*runs)[0].name != "security" || !slices.Equal((*runs)[0].args, want) {
		t.Fatalf("ran %+v, want security %v", *runs, want)
	}
	ca, _, _ := MTLSStore().LoadLocalCA()
	*runs = nil
	got, err = UntrustLocal()
	if err != nil || got != (LocalTrust{}) || MTLSStore().HasLocalCA() {
		t.Fatalf("UntrustLocal: %+v %v", got, err)
	}
	if len(*runs) != 2 || !slices.Equal((*runs)[0].args, []string{"remove-trusted-cert", file}) ||
		!slices.Equal((*runs)[1].args, []string{"delete-certificate", "-Z", sha1Hex(ca.Raw), kc}) {
		t.Fatalf("untrust ran %+v", *runs)
	}
}

// macOS's dialog dismissed: nothing is trusted, and the CA made for it
// is gone; with no dialog to be had (over SSH), what to run is said.
func TestTrustLocalMacCanceled(t *testing.T) {
	mtlsHome(t, false)
	trusted := false
	fakeSystemTrust(t, &trusted)
	fakeSecurity(t, "SecTrustSettingsSetTrustSettings: The authorization was canceled by the user.", true)
	if _, err := TrustLocal(); !errors.Is(err, ErrTrustCanceled) {
		t.Fatalf("canceled: %v", err)
	}
	if MTLSStore().HasLocalCA() {
		t.Fatal("a local CA left after the prompt was dismissed")
	}
	fakeSecurity(t, "SecTrustSettingsSetTrustSettings: The authorization was denied since no user interaction was possible.", true)
	_, err := TrustLocal()
	if err == nil || !strings.HasPrefix(err.Error(), "macOS can't ask for your password in this session: run this in Terminal on the Mac itself: security add-trusted-cert ") {
		t.Fatalf("no UI: %v", err)
	}

	// untrust dismissed: the CA and its key stay
	fakeSecurity(t, "", false)
	trusted = true
	if _, err := TrustLocal(); err != nil {
		t.Fatal(err)
	}
	fakeSecurity(t, "SecTrustSettingsRemoveTrustSettings: The authorization was cancelled by the user.", true)
	if _, err := UntrustLocal(); !errors.Is(err, ErrTrustCanceled) || !MTLSStore().HasLocalCA() {
		t.Fatalf("untrust canceled: %v, CA kept %v", err, MTLSStore().HasLocalCA())
	}
	// already out of the keychain: untrust still finishes
	fakeSecurity(t, "SecTrustSettingsRemoveTrustSettings: The specified item could not be found in the keychain.", true)
	if _, err := UntrustLocal(); err != nil || MTLSStore().HasLocalCA() {
		t.Fatalf("untrust of a CA already gone: %v", err)
	}
}
