package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// nestedGroups is two vendors, "shut" and "open", and a routing group
// "inner" of shut's models bound to the first of its three gateway keys
// (the last held to the groups it is inside), which other groups and a
// provider's fallbacks have in them.
func nestedGroups(t *testing.T) (shut, open *fake, keys []access.Key, secrets []string) {
	t.Helper()
	fresh(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	reply := func(id string) string {
		return `{"id":"` + id + `","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"input_tokens":7,"data":[{"b64_json":"aGk=","embedding":[0.1],"index":0}]}`
	}
	shut = &fake{t: t, ctype: "application/json", reply: reply("from-shut")}
	open = &fake{t: t, ctype: "application/json", reply: reply("from-open")}
	down := &fake{t: t, ctype: "application/json", code: 503, reply: `{"error":{"message":"down"}}`}
	at := func(f *fake) string {
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	a, b, c := at(shut), at(open), at(down)
	for _, p := range []provider.Provider{
		{ID: "shut", Name: "Shut", Key: "k", Chat: a + "/v1", Anthropic: a, Models: []string{"m1", "gpt-image-1"}},
		{ID: "open", Name: "Open", Key: "k", Chat: b + "/v1", Anthropic: b, Models: []string{"m2", "gpt-image-1"}},
		{ID: "down", Name: "Down", Key: "k", Chat: c + "/v1", Models: []string{"m3"}, Fallback: []string{"group/inner", "open/m2"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets = newCaller(t, "Bound", "Other", "Held other")
	bound := []string{keys[0].ID}
	for _, g := range []provider.Group{
		{ID: "inner", Name: "Inner", Members: []string{"shut/m1"}, Keys: bound},
		{ID: "mid", Name: "Mid", Members: []string{"group/inner"}},
		{ID: "outer", Name: "Outer", Members: []string{"group/inner", "open/m2"}},
		{ID: "deep", Name: "Deep", Members: []string{"group/mid", "open/m2"}},
		{ID: "ruled", Name: "Ruled", Members: []string{"open/m2", "group/inner"}, Rules: []provider.Rule{{Tokens: 1, Use: "group/inner"}}},
		{ID: "twice", Name: "Twice", Members: []string{"group/inner", "open/m2", "shut/m1"}},
		{ID: "only", Name: "Only", Members: []string{"group/inner"}},
		{ID: "inner-pics", Name: "Inner pics", Members: []string{"shut/gpt-image-1"}, Keys: bound},
		{ID: "pics", Name: "Pics", Members: []string{"group/inner-pics", "open/gpt-image-1"}},
		{ID: "only-pics", Name: "Only pics", Members: []string{"group/inner-pics"}},
		{ID: "inner-emb", Name: "Inner emb", Members: []string{"shut/embed-1"}, Keys: bound},
		{ID: "emb", Name: "Emb", Members: []string{"group/inner-emb", "open/embed-1"}},
		{ID: "only-emb", Name: "Only emb", Members: []string{"group/inner-emb"}},
	} {
		g.Routing = provider.Ordered
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(g.ID, err)
		}
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[2].ID, Models: []string{"down/m3", "open/m2", "group/outer", "group/deep", "group/twice", "group/ruled",
		"group/only", "group/pics", "group/only-pics", "group/emb", "group/only-emb"}}); err != nil {
		t.Fatal(err)
	}
	return shut, open, keys, secrets
}

// long enough for the group "ruled"'s rule (Tokens: 1)
const nestedChat = `,"messages":[{"role":"user","content":"hello there"}]}`

// #5827: "Only these keys may see and use this group" holds where another
// group has it too, at any depth, where a rule sends to it, and where it is
// a provider's fallback. A key the group isn't bound to is served by the
// others of the outer group and nothing of its request, a token count
// included, reaches the bound group's vendor; with no other there, the
// outer group is refused and isn't listed.
func TestGroupBoundToKeysIsClosedInsideOthers(t *testing.T) {
	shut, open, _, secrets := nestedGroups(t)
	h := New().Handler()
	for _, s := range secrets[1:] {
		for _, c := range []struct{ path, body string }{
			{"/v1/chat/completions", `{"model":"group/outer"` + nestedChat},
			{"/v1/chat/completions", `{"model":"Outer"` + nestedChat},
			{"/v1/chat/completions", `{"model":"group/deep"` + nestedChat},
			{"/v1/chat/completions", `{"model":"group/ruled"` + nestedChat},
			{"/v1/chat/completions", `{"model":"down/m3"` + nestedChat},
			{"/v1/messages", `{"model":"group/outer","max_tokens":9` + nestedChat},
			{"/v1/responses", `{"model":"group/outer","input":"hi"}`},
			{"/v1/messages/count_tokens", `{"model":"group/outer"` + nestedChat},
			{"/v1/messages/count_tokens", `{"model":"group/deep"` + nestedChat},
			{"/v1/images/generations", `{"model":"group/pics","prompt":"a magpie"}`},
			{"/v1/embeddings", `{"model":"group/emb","input":"hi"}`},
		} {
			was := open.calls
			w := keyCall(h, s, c.path, c.body)
			if w.Code != 200 || open.calls != was+1 {
				t.Errorf("%s %s: %d %s (the open vendor asked %d times)", c.path, c.body, w.Code, w.Body, open.calls-was)
			}
			if shut.calls != 0 {
				t.Fatalf("%s %s reached the vendor of a group bound to another key", c.path, c.body)
			}
		}
		for _, c := range []struct{ path, body string }{
			{"/v1/chat/completions", `{"model":"group/only"` + nestedChat},
			{"/v1/messages/count_tokens", `{"model":"group/only"` + nestedChat},
			{"/v1/images/generations", `{"model":"group/only-pics","prompt":"a magpie"}`},
			{"/v1/embeddings", `{"model":"group/only-emb","input":"hi"}`},
		} {
			w := keyCall(h, s, c.path, c.body)
			if w.Code != 403 || !strings.Contains(w.Body.String(), "bound to other gateway keys") || strings.Contains(strings.ToLower(w.Body.String()), "inner") {
				t.Errorf("%s %s: %d %s", c.path, c.body, w.Code, w.Body)
			}
		}
		if shut.calls != 0 {
			t.Fatal("a refused request reached the vendor", shut.calls)
		}
		ids := nestedListed(t, s)
		if slices.Contains(ids, "group/only") || slices.Contains(ids, "group/inner") || !slices.Contains(ids, "group/outer") {
			t.Errorf("listed %v", ids)
		}
	}
}

// The keys the inner group is bound to, and a request of this computer's
// with no key, have it through the outer one as before; a model the outer
// group has at a place of its own as well is every key's there.
func TestGroupBoundToKeysInsideOthersServesItsKeys(t *testing.T) {
	shut, open, _, secrets := nestedGroups(t)
	h := New().Handler()
	for _, s := range []string{secrets[0], ""} {
		for _, c := range []struct{ path, body string }{
			{"/v1/chat/completions", `{"model":"group/outer"` + nestedChat},
			{"/v1/chat/completions", `{"model":"group/deep"` + nestedChat},
			{"/v1/chat/completions", `{"model":"group/only"` + nestedChat},
			{"/v1/chat/completions", `{"model":"group/ruled"` + nestedChat},
			{"/v1/chat/completions", `{"model":"down/m3"` + nestedChat},
			{"/v1/messages/count_tokens", `{"model":"group/outer"` + nestedChat},
			{"/v1/images/generations", `{"model":"group/pics","prompt":"a magpie"}`},
			{"/v1/embeddings", `{"model":"group/emb","input":"hi"}`},
		} {
			was := shut.calls
			r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
			r.RemoteAddr = "127.0.0.1:50000"
			if s != "" {
				r.Header.Set("Authorization", "Bearer "+s)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || shut.calls != was+1 || open.calls != 0 {
				t.Errorf("key %t %s %s: %d %s (shut asked %d, open %d)", s != "", c.path, c.body, w.Code, w.Body, shut.calls-was, open.calls)
			}
		}
	}
	if ids := nestedListed(t, secrets[0]); !slices.Contains(ids, "group/only") || !slices.Contains(ids, "group/inner") {
		t.Errorf("the bound key is listed %v", ids)
	}

	// twice: inner's place is closed to the other key, so open/m2 is its
	// first and shut/m1 follows at the place of its own
	open.code, open.reply = 503, `{"error":{"message":"down"}}`
	shut.calls, open.calls = 0, 0
	w := keyCall(h, secrets[1], "/v1/chat/completions", `{"model":"group/twice"`+nestedChat)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "from-shut") || open.calls == 0 || shut.calls != 1 {
		t.Errorf("a model the outer group has itself: %d %s (shut asked %d, open %d)", w.Code, w.Body, shut.calls, open.calls)
	}
}

func nestedListed(t *testing.T, secret string) (ids []string) {
	t.Helper()
	r := httptest.NewRequest("GET", "/v1/models", nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	var l struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
		t.Fatal(w.Code, w.Body, err)
	}
	for _, m := range l.Data {
		ids = append(ids, m.ID)
	}
	return ids
}

// Where the outer group's requests would go, and the allowances of a key
// held to it, are told a key less the inner group bound to others.
func TestGroupBoundToKeysInsideOthersIsNotTold(t *testing.T) {
	_, _, _, secrets := nestedGroups(t)
	h := New().Handler()
	plan := func(secret, model string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/magpie/plan?model="+model, nil)
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := plan(secrets[0], "group/outer"); w.Code != 200 || !strings.Contains(w.Body.String(), `"shut"`) || !strings.Contains(w.Body.String(), `"inner"`) {
		t.Errorf("the bound key's plan: %d %s", w.Code, w.Body)
	}
	if w := plan(secrets[1], "group/outer"); w.Code != 200 || !strings.Contains(w.Body.String(), `"open"`) ||
		strings.Contains(w.Body.String(), "shut") || strings.Contains(w.Body.String(), "inner") {
		t.Errorf("another key's plan: %d %s", w.Code, w.Body)
	}
	if w := plan(secrets[1], "group/only"); w.Code != 404 {
		t.Errorf("another key's plan of a group all closed: %d %s", w.Code, w.Body)
	}
}

// Claude Code's advisor named as a routing group is the group's Claude
// model at the vendor serving the request, and none of a group in it
// bound to other keys.
func TestGroupBoundToKeysInsideOthersIsNoAdvisor(t *testing.T) {
	_, _, keys, _ := nestedGroups(t)
	shut, _ := provider.Find("shut")
	shut.Models = append(shut.Models, "claude-opus-5-5")
	if err := provider.Save(*shut); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{ID: "wise", Name: "Wise", Members: []string{"shut/claude-opus-5-5"}, Keys: []string{keys[0].ID}},
		{ID: "advisors", Name: "Advisors", Members: []string{"group/wise", "open/m2"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	as := func(k access.Key) *http.Request {
		return r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: k.ID, KeyName: k.Name}))
	}
	for _, c := range []struct {
		who string
		r   *http.Request
		ok  bool
	}{{"no request", nil, true}, {"no key", r, true}, {"its key", as(keys[0]), true}, {"another key", as(keys[1]), false}} {
		for _, id := range []string{"group/advisors", "group/wise"} {
			if name, ok := advisorModel(c.r, *shut, id, nil); ok != c.ok {
				t.Errorf("%s, %s: %q %v, want %v", c.who, id, name, ok, c.ok)
			}
		}
	}
}
