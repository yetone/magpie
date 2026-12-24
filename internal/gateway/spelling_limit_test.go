package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// listsUsed saves the provider id, of preset, listing models at a fake that
// answers with 350 tokens used.
func listsUsed(t *testing.T, id, preset string, models ...string) *fake {
	t.Helper()
	up := &fake{t: t, ctype: "application/json", reply: usedReply("ok")}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	var ms []catalog.Model
	for _, m := range models {
		ms = append(ms, catalog.Model{ID: m, Context: 128000})
	}
	if err := catalog.SaveLive(id, srv.URL+"/v1", ms); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: id, Name: "P " + id, Preset: preset, Key: "k", Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return up
}

// A limit of a model counts it, and holds it, however a request writes its
// id: relay/models/small-1, which the vendor reads as small-1, was neither
// counted by relay/small-1's limit nor refused once that was spent.
func TestKeyModelLimitHoldsEverySpellingOfItsModel(t *testing.T) {
	for _, c := range []struct {
		name, id, preset string
		lists            []string
		limit            string
		same, other      []string
	}{
		{"gemini's and ollama's", "relay", "", []string{"small-1", "big-1"}, "relay/small-1",
			[]string{"models/small-1", "small-1:latest", "/small-1", "small-1/", "SMALL-1", "models/Small-1:LATEST", "small-1[1m]"},
			[]string{"big-1", "models/big-1", "small-1:free"}},
		{"listed as x:latest", "relay", "", []string{"llama9:latest", "llama8", "llama8:latest"}, "relay/llama9",
			[]string{"llama9", "llama9:latest", "models/llama9"}, []string{"llama8", "llama8:latest"}},
		{"a model beside its x:latest", "relay", "", []string{"llama8", "llama8:latest"}, "relay/llama8:latest",
			[]string{"llama8:latest", "models/llama8:latest"}, []string{"llama8", "models/llama8"}},
		{"a glob of :latest", "relay", "", []string{"small-1", "llama9:latest"}, "relay/*:latest",
			[]string{"llama9:latest", "llama9"}, []string{"small-1"}},
		{"levels", "relay", "", []string{"gemini-4-argon-high", "gemini-4-argon-low", "gemini-4-argon-medium", "small-1"}, "relay/gemini-4-argon",
			[]string{"gemini-4-argon", "gemini-4-argon-high", "models/gemini-4-argon-low", "GEMINI-4-argon-high"}, []string{"small-1"}},
		{"openrouter's variants", "openrouter", "openrouter", []string{"lab/x", "lab/x:free", "lab/y"}, "openrouter/lab/x",
			[]string{"lab/x:nitro", "lab/x:floor:online", "lab/X:Exacto", "models/lab/x:nitro"}, []string{"lab/y:nitro", "lab/x:free", "lab/x:free:nitro"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			budget.Forget()
			pinLimitClock(t)
			up := listsUsed(t, c.id, c.preset, c.lists...)
			ask := func(secret, model string) *httptest.ResponseRecorder {
				return keyCall(New().Handler(), secret, "/v1/chat/completions", `{"model":"`+c.id+"/"+model+`","messages":[{"role":"user","content":"hi"}]}`)
			}
			for i, first := range c.same {
				// counted by this one, for every other
				keys, secrets := newCaller(t, fmt.Sprint("Capped ", i))
				setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 350, Models: []string{c.limit}})
				secret := secrets[0]
				for _, m := range c.other {
					if w := ask(secret, m); w.Code != 200 {
						t.Fatalf("%s, another model: %d %s", m, w.Code, w.Body)
					}
				}
				if w := ask(secret, first); w.Code != 200 {
					t.Fatalf("%s within the limit: %d %s", first, w.Code, w.Body)
				}
				calls := up.calls
				for _, m := range c.same {
					if w := ask(secret, m); w.Code != 429 || !strings.Contains(w.Body.String(), c.limit) {
						t.Errorf("%s, after a call to %s spent %s: %d %.200s", m, first, c.limit, w.Code, w.Body)
					}
				}
				if up.calls != calls {
					t.Errorf("after a call to %s: %d requests went out past the limit", first, up.calls-calls)
				}
				budget.Forget() // a restart: the log tells the same
				if w := ask(secret, first); w.Code != 429 {
					t.Errorf("%s after a restart: %d", first, w.Code)
				}
			}
		})
	}
}

// A request goes on by the id its model is listed by, so what the user set
// for that id counts for every way to write it. One of a plugin's or
// OpenRouter's that says more than the model goes as it is written.
func TestAnotherSpellingGoesOnAsListed(t *testing.T) {
	fresh(t)
	up := listsUsed(t, "relay", "", "small-1", "llama9:latest", "both", "both:latest")
	or := listsUsed(t, "openrouter", "openrouter", "lab/x")
	s := New()
	for model, want := range map[string]string{
		"relay/models/small-1": "small-1", "relay/small-1:latest": "small-1", "relay/SMALL-1": "small-1", "relay//small-1": "small-1",
		"relay/llama9": "llama9:latest", "relay/models/both:latest": "both:latest", "relay/models/both": "both", "relay/new-1:latest": "new-1:latest",
		"openrouter/lab/x:nitro": "lab/x:nitro",
	} {
		code, body := askOf(s, "/v1/chat/completions", everyTalk(model)[0].body)
		got := up
		if strings.HasPrefix(model, "openrouter/") {
			got = or
		}
		if code != 200 || !strings.Contains(string(got.got), `"model":"`+want+`"`) {
			t.Errorf("%s: %d %.200s, sent %.200s, want %s", model, code, body, got.got, want)
		}
		if rec := lastUsage(t); rec.Model != want {
			t.Errorf("%s is in the log as %s, want %s", model, rec.Model, want)
		}
	}
}

// A disabled model of OpenRouter's is off by its routing variants, which
// are the model at another host.
func TestDisabledModelRefusedByOpenRoutersVariants(t *testing.T) {
	for _, how := range []string{"disabled", "unticked"} {
		t.Run(how, func(t *testing.T) {
			fresh(t)
			up := listsUsed(t, "openrouter", "openrouter", "lab/x", "lab/x:free", "lab/y")
			var err error
			if how == "disabled" {
				err = provider.DisableModels("openrouter/lab/x")
			} else {
				err = provider.SetModels("openrouter", []string{"lab/y", "lab/x:free"})
			}
			if err != nil {
				t.Fatal(err)
			}
			s := New()
			for _, model := range []string{"lab/x:nitro", "lab/x:FLOOR", "lab/x:exacto:online", "models/lab/x:nitro"} {
				for _, c := range everyTalk("openrouter/" + model) {
					if code, body := askOf(s, c.path, c.body); code < 400 || up.calls != 0 {
						t.Errorf("%s as %s: %d %.200s, %d sent", c.name, model, code, body, up.calls)
					}
					up.calls = 0
				}
			}
			for _, model := range []string{"lab/y:nitro", "lab/x:free", "lab/x:free:nitro"} {
				if code, body := askOf(s, "/v1/chat/completions", everyTalk("openrouter/" + model)[0].body); code != 200 {
					t.Errorf("%s: %d %.200s", model, code, body)
				}
			}
		})
	}
}
