package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// mayne_wong on X (v0.1.5692): in a gateway key's "Models this key may
// use", a Claude account ticked beside Devin's swe-2-1 refused every
// Claude model with 403, and with swe-2-1 gone the key's /v1/models was
// empty: a key that listed any model was held to those alone, and its
// accounts' providers dropped. Each provider is held apart now: an
// account picked of acme is every acme model on that account, a model
// picked of swe narrows swe alone, on every route a model reaches the key
// by. What the key never picked stays refused: swe's other models, a
// third provider, a decision model; and a model of acme picked narrows
// acme too.
func TestGatewayKeyAccountBesideAnotherProvidersModel(t *testing.T) {
	fresh(t)
	acme := &fake{t: t, ctype: "application/json", reply: `{"id":"from-acme","choices":[]}`}
	swe := &fake{t: t, ctype: "application/json", reply: `{"id":"from-swe","choices":[]}`}
	third := &fake{t: t, ctype: "application/json", reply: `{"id":"from-third","choices":[]}`}
	for _, x := range []struct {
		p provider.Provider
		f *fake
	}{
		{provider.Provider{ID: "acme", Name: "Acme", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"m1", "m1b"}}, acme},
		{provider.Provider{ID: "swe", Name: "Swe", Key: "s", Models: []string{"swe-2-1", "swe-old"}}, swe},
		{provider.Provider{ID: "third", Name: "Third", Key: "t", Models: []string{"t1"}}, third},
	} {
		up := httptest.NewServer(x.f)
		t.Cleanup(up.Close)
		x.p.Chat = up.URL + "/v1"
		if err := provider.Save(x.p); err != nil {
			t.Fatal(err)
		}
	}
	var decided int
	jev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decided++
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"answers":{"intent":{"choice":"bug"}},"usage":{"input_tokens":10,"output_tokens":2}}`)
	}))
	t.Cleanup(jev.Close)
	if err := provider.Save(provider.Provider{ID: "jev", Name: "Jev", Key: "k", Decide: jev.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Mixed")
	set := func(action string, c access.Change) {
		t.Helper()
		c.Key = keys[0].ID
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(err)
		}
	}
	// the reporter's pick: one account of acme's, one model of swe's
	set("accounts-key", access.Change{Accounts: []string{"acme/" + provider.KeyID("k1")}})
	set("models-key", access.Change{Models: []string{"swe/swe-2-1"}})

	h := New().Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	refused := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 403 || !strings.Contains(w.Body.String(), "Mixed") {
			t.Errorf("%s: %d %s", what, w.Code, w.Body.String())
		}
	}
	listed := func() []string {
		t.Helper()
		var l struct{ Data []struct{ ID string } }
		if w := do("GET", "/v1/models", ""); json.Unmarshal(w.Body.Bytes(), &l) != nil {
			t.Fatal(w.Body.String())
		}
		var ids []string
		for _, m := range l.Data {
			ids = append(ids, m.ID)
		}
		return ids
	}

	// the lists: acme's models and swe-2-1, nothing else
	ids := listed()
	for _, id := range []string{"acme/m1", "acme/m1b", "swe/swe-2-1"} {
		if !slices.Contains(ids, id) {
			t.Errorf("/v1/models leaves out %s: %v", id, ids)
		}
	}
	for _, id := range []string{"swe/swe-old", "third/t1", "jev/jev-latest"} {
		if slices.Contains(ids, id) {
			t.Errorf("/v1/models lists %s: %v", id, ids)
		}
	}
	if w := do("GET", "/v1beta/models", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "m1b") || strings.Contains(w.Body.String(), "swe-old") {
		t.Errorf("gemini list %d %s", w.Code, w.Body.String())
	}
	if w := do("GET", "/v1/models/acme/m1", ""); w.Code != 200 {
		t.Errorf("the account's provider's model isn't found: %d %s", w.Code, w.Body.String())
	}

	// acme's model on every route: the key's, through its account alone
	for what, w := range map[string]*httptest.ResponseRecorder{
		"responses":     do("POST", "/v1/responses", `{"model":"acme/m1","input":"hi"}`),
		"messages":      do("POST", "/v1/messages", `{"model":"acme/m1","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`),
		"gemini":        do("POST", "/v1beta/models/acme/m1:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
		"count_tokens":  do("POST", "/v1/messages/count_tokens", `{"model":"acme/m1","messages":[{"role":"user","content":"hi"}]}`),
		"countTokens":   do("POST", "/v1beta/models/acme/m1:countTokens", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
		"embeddings":    do("POST", "/v1/embeddings", `{"model":"acme/m1","input":"hi"}`),
		"codex backend": do("POST", CodexPath+"/responses", `{"model":"acme/m1","input":"hi","stream":true}`),
	} {
		if w.Code == 403 {
			t.Errorf("%s: %d %s", what, w.Code, w.Body.String())
		}
	}
	for _, model := range []string{"acme/m1", "m1b"} {
		acme.head = nil
		if w := do("POST", "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 || !strings.Contains(w.Body.String(), "from-acme") {
			t.Errorf("chat %s: %d %s", model, w.Code, w.Body.String())
		} else if got := acme.head.Get("Authorization"); got != "Bearer k1" {
			t.Errorf("chat %s went out on %q, not the account picked", model, got)
		}
	}
	if w := do("POST", "/v1/chat/completions", `{"model":"swe/swe-2-1","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 || !strings.Contains(w.Body.String(), "from-swe") {
		t.Errorf("the model picked: %d %s", w.Code, w.Body.String())
	}

	// what it never picked
	sweCalls, thirdCalls := swe.calls, third.calls
	refused("swe's other model", do("POST", "/v1/chat/completions", `{"model":"swe/swe-old","messages":[{"role":"user","content":"hi"}]}`))
	refused("a third provider", do("POST", "/v1/chat/completions", `{"model":"third/t1","messages":[{"role":"user","content":"hi"}]}`))
	refused("a third provider's messages", do("POST", "/v1/messages", `{"model":"third/t1","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`))
	refused("a third provider's count_tokens", do("POST", "/v1/messages/count_tokens", `{"model":"third/t1","messages":[{"role":"user","content":"hi"}]}`))
	refused("system one", do("POST", "/v1/systemone", `{"model":"jev/jev-latest","state":{"message":"hi"},"questions":{"intent":{"type":"choice"}}}`))
	if swe.calls != sweCalls || third.calls != thirdCalls || decided != 0 {
		t.Fatal("a refused request reached a provider", swe.calls-sweCalls, third.calls-thirdCalls, decided)
	}

	// swe-2-1 gone or renamed: the key keeps acme's models
	set("models-key", access.Change{Models: []string{"swe/swe-2-1-renamed"}})
	if ids := listed(); !slices.Contains(ids, "acme/m1") || slices.Contains(ids, "swe/swe-2-1") {
		t.Errorf("with its model gone, /v1/models lists %v", ids)
	}

	// a model of acme picked narrows acme as well
	set("models-key", access.Change{Models: []string{"acme/m1", "swe/swe-2-1"}})
	refused("acme's model not picked", do("POST", "/v1/chat/completions", `{"model":"acme/m1b","messages":[{"role":"user","content":"hi"}]}`))
	acme.head = nil
	if w := do("POST", "/v1/chat/completions", chatAcme); w.Code != 200 || acme.head.Get("Authorization") != "Bearer k1" {
		t.Errorf("acme's model picked: %d %s", w.Code, w.Body.String())
	}

	// models alone hold the key to them, as before
	set("accounts-key", access.Change{})
	set("models-key", access.Change{Models: []string{"swe/swe-2-1"}})
	refused("models alone", do("POST", "/v1/chat/completions", chatAcme))
	if ids := listed(); !slices.Equal(ids, []string{"swe/swe-2-1"}) {
		t.Errorf("models alone list %v", ids)
	}
}

const chatAcme = `{"model":"acme/m1","messages":[{"role":"user","content":"hi"}]}`

// falconzyx, #12105: a key shared with others listed three routing groups
// and was held to a Claude and a Codex account; the accounts gave it every
// model of both providers, so it was answered for models no group of its
// list holds. A key may use the groups it lists, on its accounts, and is
// refused their providers' other models and the groups it doesn't list,
// on every route a model reaches it by.
func TestGatewayKeyAccountBesideAGroup(t *testing.T) {
	fresh(t)
	plan := &fake{t: t, ctype: "application/json", reply: `{"id":"from-plan","choices":[]}`}
	spare := &fake{t: t, ctype: "application/json", reply: `{"id":"from-spare","choices":[]}`}
	twoProviders(t, plan, spare)
	for _, g := range []provider.Group{
		{Name: "Solo", Members: []string{"plan/m1"}, Routing: provider.Ordered},
		{Name: "Twin", Members: []string{"plan/m1", "plan/m9"}, Routing: provider.Ordered},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Shared", "Both")
	for i, ms := range [][]string{{"group/solo"}, {"group/solo", "plan/*"}} {
		if _, err := access.Update("models-key", access.Change{Key: keys[i].ID, Models: ms}); err != nil {
			t.Fatal(err)
		}
		if _, err := access.Update("accounts-key", access.Change{Key: keys[i].ID, Accounts: []string{"plan/" + provider.KeyID("k")}}); err != nil {
			t.Fatal(err)
		}
	}
	h := New().Handler()
	do := func(secret, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	listed := func(secret string) (ids []string) {
		t.Helper()
		var l struct{ Data []struct{ ID string } }
		if w := do(secret, "GET", "/v1/models", ""); json.Unmarshal(w.Body.Bytes(), &l) != nil {
			t.Fatal(w.Body.String())
		}
		for _, m := range l.Data {
			ids = append(ids, m.ID)
		}
		return ids
	}
	if ids := listed(secrets[0]); !slices.Equal(ids, []string{"group/solo"}) {
		t.Errorf("a key that lists group/solo alone is shown %v", ids)
	}
	if ids := listed(secrets[1]); !slices.Contains(ids, "group/solo") || !slices.Contains(ids, "plan/m1") {
		t.Errorf("a key that lists plan/* too is shown %v", ids)
	}
	if w := do(secrets[0], "GET", "/v1/models/plan/m1", ""); w.Code == 200 {
		t.Error("a model the key doesn't list was found", w.Body.String())
	}
	asks := []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"%","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/responses", `{"model":"%","input":"hi"}`},
		{"/v1/messages", `{"model":"%","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`},
	}
	for _, model := range []string{"plan/m1", "m1", "group/twin"} {
		for _, a := range asks {
			before := plan.calls + spare.calls
			if w := do(secrets[0], "POST", a.path, strings.Replace(a.body, "%", model, 1)); w.Code != 403 || plan.calls+spare.calls != before {
				t.Errorf("%s for %s: %d %s", a.path, model, w.Code, w.Body.String())
			}
		}
	}
	for _, c := range []struct{ secret, model string }{{secrets[0], "group/solo"}, {secrets[1], "group/solo"}, {secrets[1], "plan/m1"}} {
		if w := do(c.secret, "POST", asks[0].path, strings.Replace(asks[0].body, "%", c.model, 1)); w.Code != 200 || !strings.Contains(w.Body.String(), "from-plan") {
			t.Errorf("%s: %d %s", c.model, w.Code, w.Body.String())
		}
	}
}
