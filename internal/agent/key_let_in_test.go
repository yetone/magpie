package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// gatewayAnswers asks the real gateway for its models as an agent on this
// computer that sends key.
func gatewayAnswers(t *testing.T, key string) bool {
	t.Helper()
	req := httptest.NewRequest("GET", gateway.URL()+"/v1/models", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	gateway.New().Front().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/models with key %q: %d %s", key, rec.Code, rec.Body)
	}
	return rec.Code == http.StatusOK
}

// Open Code Review whose key names it in another spelling isn't said to be
// turned away by the gateway, which takes the key and counts its requests as
// Open Code Review's (Hexguu on X: its config.json had "api_key":
// "magpie-opencodereview", its requests went through, and magpie said they
// wouldn't). Every other key is still told of, and so is this one once the
// gateway asks this computer's callers for a key.
func TestCheckTakesAnotherSpellingOfTheAgentsKey(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.SetLocalKey(false) })
	const spelled = "magpie-opencodereview"
	// OpenCode's own start (opencode) is the start of it too
	for ua, id := range map[string]string{
		"opencodereview": ocrID, "opencode": "opencode", "opencode/1.2.3": "opencode",
		// after an SDK's own name too
		"OpenAI/JS 6.1.0 opencodereview/1.0": ocrID, "OpenAI/JS 6.1.0 opencode/1.2.3": "opencode",
	} {
		if got := usage.AgentOf(ua); got != id {
			t.Fatalf("the gateway counts %q as %q, want %q", ua, got, id)
		}
	}
	ocr, err := Find(ocrID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ocr.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	if d := ocr.Check(); d != "" {
		t.Fatalf("as magpie wrote it: %s", d)
	}
	for _, c := range []struct {
		key   string
		asked bool // the gateway asks this computer's callers for a key
		taken bool // it takes this one
		said  bool
	}{
		{spelled, false, true, false},
		{spelled, true, false, true},
		{"sk-other", false, true, true},
		{gateway.Token, false, true, true},
		{gateway.TokenFor("opencode"), false, true, true},
		{gateway.TokenFor("no-such-agent"), false, true, true},
	} {
		if err := settings.SetLocalKey(c.asked); err != nil {
			t.Fatal(err)
		}
		if err := edit.SetJSON(ocr.Path, edit.KV{Path: ocrEntry + ".api_key", Value: c.key}); err != nil {
			t.Fatal(err)
		}
		if got := gatewayAnswers(t, c.key); got != c.taken {
			t.Errorf("key asked here %v: the gateway takes %q: %v, want %v", c.asked, c.key, got, c.taken)
		}
		if d := ocr.Check(); (d != "") != c.said {
			t.Errorf("key asked here %v: Open Code Review with %q says %q, want it said: %v", c.asked, c.key, d, c.said)
		}
	}
}

// The other spelling is taken in a key's own field alone: a provider's name
// begins with "magpie-" too. A sync still writes magpie's key (keyHolds).
func TestAnotherSpellingIsAKeysOwnField(t *testing.T) {
	syncHome(t)
	ocr, spelled := gateway.TokenFor(ocrID), "magpie-opencodereview"
	for _, c := range []struct {
		k, v, want string
		off        bool
	}{
		{"custom_providers.magpie.api_key", spelled, ocr, false},
		{"env.ANTHROPIC_AUTH_TOKEN", spelled, ocr, false},
		{"key.0", spelled, ocr, false},
		{"apiKeys", spelled, ocr, false},
		{"headers.Authorization", "Bearer " + spelled, "Bearer " + ocr, false},
		{"headers.Authorization", spelled, "Bearer " + ocr, true},
		{"provider", spelled, ocr, true},
		{"model", spelled, ocr, true},
		{"api_key", "", ocr, true},
		{"api_key", "sk-other", ocr, true},
		{"api_key", spelled, gateway.Token, true},
		{"api_key", spelled, access.Prefix + "another-computers", true},
		{"api_key", gateway.Token, ocr, true},
		// another agent's, and what only begins with the agent's name
		{"api_key", gateway.TokenFor("opencode"), ocr, true},
		{"api_key", gateway.TokenFor("opencodereview/1"), ocr, true},
		// one of several of an agent is told apart by all of it
		{"api_key", gateway.TokenFor("codex#home"), gateway.TokenFor("codex#work"), true},
		{"api_key", gateway.TokenFor("codex@wsl:Ubuntu"), gateway.TokenFor("codex"), true},
	} {
		d := wiringOff("Some Agent", "/x/config.json", func(string) (string, bool) { return c.v, c.v != "" }, c.k, c.want)
		if (d != "") != c.off {
			t.Errorf("%s = %q where magpie wrote %q: said %q, want it said: %v", c.k, c.v, c.want, d, c.off)
		}
		if c.v == spelled && keyHolds(c.v, c.want) {
			t.Errorf("%s = %q counts as magpie's own key", c.k, c.v)
		}
	}
	// nor once the gateway asks this computer's callers for a key, whatever
	// magpie wrote before that
	if !keyLetIn(spelled, ocr) {
		t.Fatalf("%q isn't let in where no key is asked", spelled)
	}
	t.Cleanup(func() { settings.SetLocalKey(false) })
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	if keyLetIn(spelled, ocr) {
		t.Errorf("%q is let in where a key is asked", spelled)
	}
}
