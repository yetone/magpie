package gui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// heldTo gives u an onHeld that sends what the user is told on the channel.
func heldTo(u *updater) chan update.Held {
	told := make(chan update.Held, 8)
	u.onHeld = func(h update.Held) { told <- h }
	return told
}

// A Mac whose macOS newer versions don't run on is up to date with the last
// one that does: the page gets which version was passed over and why, the
// user is told once, and no more at the checks after it.
func TestHeldBackSaysWhyOnce(t *testing.T) {
	sandboxHome(t)
	h := &update.Held{Version: "0.1.8200", Needs: "13", Have: "12.7.6"}
	u := &updater{state: "latest", asked: time.Now(), latest: &update.Release{Version: "0.1.8049", Held: h}}
	told := heldTo(u)
	if j := u.json(); j.State != "latest" || j.Held == nil || *j.Held != *h {
		t.Fatalf("the page gets %+v", j)
	}
	u.tellHeld()
	u.tellHeld()
	u2 := &updater{state: "latest", asked: time.Now(), latest: u.latest} // magpie started again
	told2 := heldTo(u2)
	u2.tellHeld()
	if len(told) != 1 || len(told2) != 0 || <-told != *h {
		t.Fatalf("told %d times, and %d after a restart", len(told), len(told2))
	}

	// nothing passed over: nothing said
	u = &updater{state: "latest", asked: time.Now(), latest: &update.Release{Version: "0.1.8200"}}
	told = heldTo(u)
	u.tellHeld()
	if j := u.json(); j.Held != nil || len(told) != 0 {
		t.Fatalf("held by nothing: %+v, told %d", j, len(told))
	}
	// a release found that this Mac takes, the last one: that is what the
	// page says
	u = &updater{state: "found", latest: &update.Release{Version: "0.1.8049", Held: h}}
	if j := u.json(); j.Held != nil {
		t.Fatalf("held with an update to take: %+v", j)
	}
}

// A release that doesn't say what macOS it needs is downloaded, and its app
// says it: it isn't put in, the version here runs on, the page and the user
// are told why, and the clock's checks don't download it again.
func TestAppForANewerMacOSIsNotPutIn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's app")
	}
	sandboxHome(t)
	t.Setenv("PATH", "/usr/bin:/bin") // ditto
	t.Cleanup(update.ClearBlocked)
	root := t.TempDir()
	app := filepath.Join(root, "src", "magpie.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("<plist><dict>\n\t<key>LSMinimumSystemVersion</key>\n\t<string>99.0</string>\n</dict></plist>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	zip := filepath.Join(root, "a.zip")
	if b, err := exec.Command("ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
		t.Fatalf("ditto: %v: %s", err, b)
	}
	body, err := os.ReadFile(zip)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	var downloads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			downloads.Add(1)
			w.Write(body)
			return
		}
		json.NewEncoder(w).Encode(update.Release{Version: "0.1.11", Assets: map[string]update.Asset{
			update.AppAsset(): {URL: "http://" + r.Host + "/asset", SHA256: hex.EncodeToString(sum[:])},
		}})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_UPDATE_FEED", srv.URL)
	oldV := Version
	Version = "0.1.10"
	defer func() { Version = oldV }()

	bundle := filepath.Join(root, "Applications", "magpie.app")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	u := &updater{bundle: bundle}
	told := heldTo(u)
	u.check()
	j := u.json()
	if j.State != "blocked" || j.Held == nil || j.Held.Version != "0.1.11" || j.Held.Needs != "99" || downloads.Load() != 1 {
		t.Fatalf("after the check: %+v, %d downloads", j, downloads.Load())
	}
	select {
	case h := <-told:
		if h != *j.Held {
			t.Fatalf("told %+v", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the user isn't told")
	}
	if _, err := os.Stat(filepath.Join(root, "Applications", ".magpie-update")); !os.IsNotExist(err) {
		t.Errorf("the refused app is left: %v", err)
	}
	// started again, the note is on disk: the clock leaves it alone
	u = &updater{bundle: bundle, blocked: update.ReadBlocked(Version)}
	u.checkByClock()
	if j := u.json(); j.State != "blocked" || j.Held == nil || downloads.Load() != 1 {
		t.Fatalf("the clock's check: %+v, %d downloads", j, downloads.Load())
	}
}

// The notification says both macOS versions and that this magpie goes on
// working, in every language.
func TestHeldTextInEveryLanguage(t *testing.T) {
	h := update.Held{Version: "0.1.8200", Needs: "13", Have: "12.7.6"}
	seen := []string{}
	for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko"} {
		title, body := heldText(lang, h, "0.1.8049")
		if !strings.Contains(title, "0.1.8049") || !strings.Contains(body, "macOS 13") || !strings.Contains(body, "12.7.6") || strings.ContainsAny(title+body, "{}") {
			t.Errorf("%s: %q / %q", lang, title, body)
		}
		if said := fmt.Sprint(title, body); slices.Contains(seen, said) {
			t.Errorf("%s says another language's words: %q", lang, said)
		} else {
			seen = append(seen, said)
		}
	}
	if title, _ := heldText("fr", h, "0.1.8049"); title != "magpie stays on 0.1.8049 on this Mac" {
		t.Errorf("another language: %q", title)
	}
}
