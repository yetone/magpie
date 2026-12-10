package gateway

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// #9749 (moooyo): a gateway key held to one Copilot account, of two
// whose plans list different models. The key's account serves its own
// plan's models on every route; a model only the other account's plan
// lists is refused with a 403 that names the key's account's list as
// what leaves it out, and the account serving it, rather than saying no
// account behind the model is one the key may use.

// heldCopilotKey is a gateway key held to the Copilot account user, the
// copilot provider's lists fetched as a running magpie has them, and a
// post of a body with model as the key.
func heldCopilotKey(t *testing.T, user string, models ...string) func(path, model string) (int, string) {
	t.Helper()
	p, err := provider.Find("copilot")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held")
	acct, err := provider.ResolveAccount("copilot", user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{acct}}); err != nil {
		t.Fatal(err)
	}
	if len(models) > 0 {
		if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	bodies := map[string]string{
		"/v1/chat/completions": `{"model":"M","messages":[{"role":"user","content":"ping"}]}`,
		"/v1/messages":         `{"model":"M","max_tokens":20,"messages":[{"role":"user","content":"ping"}]}`,
		"/v1/responses":        `{"model":"M","input":"ping"}`,
	}
	return func(path, model string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(strings.Replace(bodies[path], `"M"`, `"`+model+`"`, 1)))
		req.Header.Set("Authorization", "Bearer "+secrets[0])
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
}

// The reporter's shape: the key held to one account serves that
// account's models, held to it alone or to some of its models too, and
// with that account the only one signed in.
func TestKeyHeldToACopilotAccountServesItsModels(t *testing.T) {
	for _, tc := range []struct {
		name   string
		models []string
		alone  bool
	}{
		{"account", nil, false},
		{"account and models", []string{"copilot/gpt-4.1", "copilot/claude-opus-9"}, false},
		{"the only account", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tried := copilotTwoPlans(t)
			if tc.alone {
				os.Remove(filepath.Join(filepath.Dir(provider.Path()), "logins.json"))
			}
			post := heldCopilotKey(t, "octocat", tc.models...)
			tried()
			for _, model := range []string{"copilot/gpt-4.1", "copilot/claude-opus-9"} {
				for range 3 {
					code, body := post("/v1/chat/completions", model)
					if got := tried(); code != 200 || !strings.Contains(body, "pong from octocat") || got != "octocat:"+strings.TrimPrefix(model, "copilot/") {
						t.Fatalf("%s: %d %s (sent %s)", model, code, body, got)
					}
				}
			}
		})
	}
}

// A model only the other account's plan lists: a 403 on every route,
// sent to no account, naming the key's account as the one whose plan
// leaves it out, and saying an account outside the key's serves it
// without naming it: the key's holder may be a friend it was shared
// with, who is never told the user's other accounts.
func TestKeyHeldAwayFromTheModelsAccountNamesItsPlan(t *testing.T) {
	tried := copilotTwoPlans(t)
	post := heldCopilotKey(t, "octocat")
	tried()
	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		code, body := post(path, "copilot/gemini-9-pro")
		if got := tried(); got != "" {
			t.Fatalf("%s: gemini-9-pro, only hubot's, was sent %s", path, got)
		}
		if code != 403 {
			t.Fatalf("%s: %d %s, want 403", path, code, body)
		}
		for _, want := range []string{"octocat doesn't serve copilot/gemini-9-pro on its plan", "An account outside them serves it", "copilot/octocat"} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: the 403 doesn't say %q: %s", path, want, body)
			}
		}
		if strings.Contains(body, "hubot") {
			t.Fatalf("%s: the 403 names hubot, an account the key may not use: %s", path, body)
		}
		if strings.Contains(body, "no account or key behind it is one the key may use") {
			t.Fatalf("%s: the 403 says no account behind the model is the key's: %s", path, body)
		}
	}
}

// A model the key's account lists but Copilot refuses it
// (model_not_supported): Copilot's 400 once, then the 403 that names the
// account's plan, not the account asked and refused on every request.
func TestKeyHeldToARefusedCopilotAccountIsToldOnce(t *testing.T) {
	tried := copilotTwoPlansListing(t, []string{"gemini-9-pro"})
	post := heldCopilotKey(t, "octocat")
	tried()
	code, body := post("/v1/chat/completions", "copilot/gemini-9-pro")
	if got := tried(); code != 400 || got != "octocat:gemini-9-pro" {
		t.Fatalf("first: %d %s (sent %s), want Copilot's 400 from octocat", code, body, got)
	}
	for range 3 {
		code, body := post("/v1/chat/completions", "copilot/gemini-9-pro")
		if got := tried(); got != "" || code != 403 || !strings.Contains(body, "octocat doesn't serve copilot/gemini-9-pro on its plan") {
			t.Fatalf("after Copilot refused it: %d %s (sent %s)", code, body, got)
		}
	}
}

// The key's account has its own list of models in magpie, which leaves
// the model out (AccountModels): the 403 names that list and how to
// change it.
func TestKeyHeldToAnAccountWhoseMagpieListLeavesTheModelOut(t *testing.T) {
	tried := copilotTwoPlans(t)
	acct, err := provider.ResolveAccount("copilot", "octocat")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountModels("copilot", strings.TrimPrefix(acct, "copilot/"), []string{"claude-opus-9"}); err != nil {
		t.Fatal(err)
	}
	post := heldCopilotKey(t, "octocat")
	tried()
	code, body := post("/v1/chat/completions", "copilot/gpt-4.1")
	if got := tried(); got != "" || code != 403 {
		t.Fatalf("gpt-4.1, left out of octocat's list in magpie: %d %s (sent %s)", code, body, got)
	}
	for _, want := range []string{"octocat has its own list of models in magpie, which leaves out copilot/gpt-4.1", "magpie provider account-models copilot", "An account outside them serves it"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the 403 doesn't say %q: %s", want, body)
		}
	}
	if strings.Contains(body, "hubot") {
		t.Fatalf("the 403 names hubot, an account the key may not use: %s", body)
	}
}
