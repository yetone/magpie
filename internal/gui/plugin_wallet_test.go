package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// gaubeebangeel on X: an Open Design account spends its wallet past the
// plan only once Use wallet balance posts it on, for that account alone;
// off again, it is held. A plugin that bills no wallet, or no account, is
// refused, and the answer carries the list the card reads.
func TestPluginWalletPosted(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := Handler(nil, nil)
	post := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/plugin-wallet", strings.NewReader(body)))
		return rec
	}
	if provider.SpendsWallet("opendesign", "Me@example.com") {
		t.Fatal("on before it was turned on")
	}
	rec := post(`{"wallet":"opendesign","user":"Me@example.com","on":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("on: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		PluginSpendsWallet []string `json:"pluginSpendsWallet"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !slices.Contains(got.PluginSpendsWallet, "opendesign:me@example.com") {
		t.Fatalf("the answer's settings: %v %s", err, rec.Body)
	}
	if !provider.SpendsWallet("opendesign", "me@example.com") || provider.SpendsWallet("opendesign", "two@example.com") {
		t.Fatal("on for that account alone")
	}
	if rec := post(`{"wallet":"opendesign","user":"Me@example.com","on":false}`); rec.Code != http.StatusOK || provider.SpendsWallet("opendesign", "Me@example.com") {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{`{"wallet":"kimi-work","user":"Me@example.com","on":true}`, `{"wallet":"opendesign","user":" ","on":true}`} {
		if rec := post(body); rec.Code == http.StatusOK {
			t.Fatalf("%s: taken", body)
		}
	}
}
