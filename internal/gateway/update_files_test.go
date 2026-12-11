package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// A magpie gives another computer a release's file of its own (here the
// program it runs: this test binary) by its SHA-256, only while it is
// shared and the request carries its key; never a file it hasn't, to a
// page, or without the key.
func TestUpdateFileOnlyOwnAndWithAKey(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	exe, err := update.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(body)
	sum := hex.EncodeToString(h[:])
	path := update.UpstreamPath + sum
	h2 := lanGuard(New().Handler())
	const there = "192.0.2.7:4000"
	const host = "nas.local:3425"
	given := func(w *httptest.ResponseRecorder) bool { return w.Code == http.StatusOK }

	if w := skillsGetAt(h2, path, there, host); given(w) {
		t.Fatalf("given while not shared: %d", w.Code)
	}
	_, secrets := newCaller(t, "Laptop")
	key := []string{"Authorization", "Bearer " + secrets[0]}
	for what, w := range map[string]*httptest.ResponseRecorder{
		"no key":                      skillsGetAt(h2, path, there, host),
		"a wrong key":                 skillsGetAt(h2, path, there, host, "Authorization", "Bearer sk-magpie-wrong"),
		"a foreign page with the key": skillsGetAt(h2, path, there, host, append([]string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"}, key...)...),
		"a foreign page here":         skillsGetAt(h2, path, here, "127.0.0.1:3425", "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"),
		"a rebound Host":              skillsGetAt(h2, path, here, "rebind.attacker.example:3425", "Sec-Fetch-Site", "same-origin"),
	} {
		if given(w) {
			t.Errorf("%s: given", what)
		}
	}

	w := skillsGetAt(h2, path, there, host, key...)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), body) {
		t.Fatalf("with the key: %d, %d bytes of %d", w.Code, w.Body.Len(), len(body))
	}
	// a file it hasn't, or a name that isn't a SHA-256, is nothing
	for _, p := range []string{
		update.UpstreamPath + strings.Repeat("ab", 32),
		update.UpstreamPath + "..%2f..%2fsettings.json",
		update.UpstreamPath + sum[:63],
		update.UpstreamPath,
	} {
		if w := skillsGetAt(h2, p, there, host, key...); given(w) {
			t.Errorf("%s: given %d bytes", p, w.Body.Len())
		}
	}
	// sharing turned off takes it away again
	s := settings.Load()
	s.LAN = false
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if w := skillsGetAt(h2, path, there, host, key...); given(w) {
		t.Fatal("given with sharing off")
	}
}
