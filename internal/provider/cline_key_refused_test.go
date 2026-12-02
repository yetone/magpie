package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// clineUnauthorized is the Cline API's refusal of a credential, word for
// word as Cline's own tests have it (cline/cline apps/examples/desktop-app/
// sidecar/cline-connectors-api.test.ts), and as a ClinePass key's model
// test showed it (jjiabdhhdhjiann on X: 401 · Unauthorized: Please make
// sure you're using the latest version of Cline …).
const clineUnauthorized = `{"error":"Unauthorized: Please make sure you're using the latest version of Cline and re-authenticate your Cline account."}`

// A ClinePass key the Cline API answers 401 is said to be the key, with
// where a new one is made, on every surface the user reads it: the
// provider's Test, the gateway's error (Explain) and the key's usage
// card. Cline's own words ask for the latest Cline, which no version
// fixes: Cline's client answers a 401 by renewing its sign-in, and sends
// "unknown" as its version when it can't tell (cline-client-headers.ts).
// Another vendor's 401, a Cline sign-in's and Cline's other refusals are
// passed on as they were.
func TestClineKeyRefusedSaysTheKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(clineUnauthorized))
	}))
	defer srv.Close()
	old := clineUsageAPI
	clineUsageAPI = srv.URL + "/api/v1"
	t.Cleanup(func() { clineUsageAPI = old })

	p, err := FromPreset("clinepass")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Name, p.Key, p.Chat = "clinepass", "ClinePass", "clp_bad", srv.URL+"/api/v1"
	const model = "cline-pass/deepseek-v4.1-flash-1017"
	p.Models = []string{model}
	said := "Unauthorized: Please make sure you're using the latest version of Cline and re-authenticate your Cline account."
	want := said + " — " + ClineKeyHint

	// the provider's Test
	r := p.TestModels(context.Background(), []string{model})[0]
	if r.OK || r.Status != http.StatusUnauthorized || r.Error != want {
		t.Errorf("Test: %d %q, want %q", r.Status, r.Error, want)
	}
	// the gateway's error, and Routing's row (RefusalHint)
	if got := p.Explain("ClinePass: "+said, http.StatusUnauthorized, []byte(clineUnauthorized)); got != "ClinePass: "+want {
		t.Errorf("Explain: %q", got)
	}
	if got := p.RefusalHint(http.StatusUnauthorized, []byte(clineUnauthorized)); got != ClineKeyHint {
		t.Errorf("RefusalHint: %q", got)
	}
	// the key's usage card
	if _, _, err := clineKeyUsage(context.Background(), p); err == nil || !strings.HasSuffix(err.Error(), " — "+ClineKeyHint) || !strings.Contains(err.Error(), "401") {
		t.Errorf("usage card: %v", err)
	}
	// the hint says what to do, not what Cline said
	for _, w := range []string{"app.cline.bot", "Settings › API Keys", "API key"} {
		if !strings.Contains(ClineKeyHint, w) {
			t.Errorf("hint doesn't name %q: %s", w, ClineKeyHint)
		}
	}

	// Cline's other refusals: a model it doesn't serve the key isn't the key
	if got := p.RefusalHint(http.StatusForbidden, []byte(`{"error":"only available via Cline product surfaces"}`)); got != "" {
		t.Errorf("403 given %q", got)
	}
	// a Cline sign-in (a plugin's account) renews and words its own 401
	signed := p
	signed.Account = &Account{}
	if got := signed.Explain("ClinePass: "+said, http.StatusUnauthorized, []byte(clineUnauthorized)); got != "ClinePass: "+said {
		t.Errorf("signed-in Explain: %q", got)
	}
	// another vendor's 401 is passed on as it was
	other := Provider{ID: "relay", Name: "Relay", Key: "sk-x", Chat: srv.URL + "/v1", Models: []string{"gpt-5"}}
	if other.IsCline() {
		t.Fatal("relay counted as Cline")
	}
	if r := other.TestModels(context.Background(), []string{"gpt-5"})[0]; r.OK || strings.Contains(r.Error, ClineKeyHint) {
		t.Errorf("another vendor's Test: %q", r.Error)
	}
	if got := other.Explain("Relay: "+said, http.StatusUnauthorized, []byte(clineUnauthorized)); got != "Relay: "+said {
		t.Errorf("another vendor's Explain: %q", got)
	}
}
