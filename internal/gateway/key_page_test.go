package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// keyPageGateway is a shared gateway with a plan of two models and two
// keys, each with calls of its own: "Alice" held to plan/m1 and called
// once, "Bob" held to a daily token limit and called twice.
func keyPageGateway(t *testing.T) (http.Handler, []access.Key, []string) {
	t.Helper()
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	budget.Forget()
	pinLimitClock(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Alice", "Bob")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/m1"}}); err != nil {
		t.Fatal(err)
	}
	setLimit(t, keys[1].ID, &access.Limit{Period: "day", Tokens: 1000})
	h := lanGuard(New().Handler())
	for _, secret := range []string{secrets[0], secrets[1], secrets[1]} {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("call", w.Code, w.Body.String())
		}
	}
	return h, keys, secrets
}

type keyPageReq struct {
	method, path, from, host string
	header                   map[string]string
}

func (q keyPageReq) do(h http.Handler) *httptest.ResponseRecorder {
	r := httptest.NewRequest(q.method, q.path, nil)
	r.RemoteAddr = q.from
	if q.host != "" {
		r.Host = q.host
	}
	for k, v := range q.header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type keyPageInfo struct {
	Name      string                   `json:"name"`
	ReadOnly  bool                     `json:"readOnly"`
	Limits    []budget.Status          `json:"limits"`
	Usage     map[string]keyPageTotals `json:"usage"`
	TopModels []keyPageModel           `json:"topModels"`
	Unread    bool                     `json:"unread"`
	Models    []struct{ ID, Label string }
}

// zytszone on X: a department's people each have a gateway key and can't
// be given the admin's app. The key page's data tells a key what is its
// own: its name, limits, calls and models, from another machine, and
// nothing of the other key, the provider's key or either secret.
func TestKeyPageTellsAKeyItsOwn(t *testing.T) {
	h, keys, secrets := keyPageGateway(t)
	for i, secret := range secrets {
		w := keyPageReq{method: "GET", path: keyPageData, from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secret}}.do(h)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Error("Cache-Control", cc)
		}
		body := w.Body.String()
		other := 1 - i
		for _, leak := range []string{keys[other].Name, keys[other].ID, secrets[other], secret, "upstream-secret", Token} {
			if strings.Contains(body, leak) {
				t.Errorf("key %s is told %q: %s", keys[i].Name, leak, body)
			}
		}
		var got keyPageInfo
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Name != keys[i].Name || got.ReadOnly {
			t.Errorf("name %q readOnly %v", got.Name, got.ReadOnly)
		}
		calls := []int{1, 2}[i]
		for _, p := range []string{"today", "7d", "30d"} {
			if u := got.Usage[p]; u.Calls != calls || u.Input != 30*calls || u.Output != 5*calls {
				t.Errorf("%s: %s usage %+v", keys[i].Name, p, u)
			}
		}
		if len(got.TopModels) != 1 || got.TopModels[0].ID != "m1" || got.TopModels[0].Calls != calls {
			t.Errorf("%s: top models %+v", keys[i].Name, got.TopModels)
		}
		var ids []string
		for _, m := range got.Models {
			ids = append(ids, m.ID)
		}
		if want := []string{"plan/m1", "plan/m1,plan/m2"}[i]; strings.Join(ids, ",") != want {
			t.Errorf("%s: models %v, want %s", keys[i].Name, ids, want)
		}
		if i == 0 && len(got.Limits) != 0 {
			t.Errorf("Alice has no limit: %+v", got.Limits)
		}
		if i == 1 && (len(got.Limits) != 1 || got.Limits[0].TokenLimit != 1000 || got.Limits[0].Tokens != 70) {
			t.Errorf("Bob's limit: %+v", got.Limits)
		}
	}
}

// While the usage log can't be read the key page's data says so, with the
// calls read before it (#11204), and nothing of where the log is.
func TestKeyPageSaysUsageUnread(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode keeps neither its owner on Windows nor root out")
	}
	h, _, secrets := keyPageGateway(t)
	want := func(what string, unread bool, calls int) {
		t.Helper()
		w := keyPageReq{method: "GET", path: keyPageData, from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secrets[1]}}.do(h)
		var got keyPageInfo
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatal(what, w.Code, err, w.Body.String())
		}
		if got.Unread != unread || got.Usage["today"].Calls != calls {
			t.Errorf("%s: unread %v with %d calls, want %v and %d", what, got.Unread, got.Usage["today"].Calls, unread, calls)
		}
		if strings.Contains(w.Body.String(), filepath.Dir(usage.Path())) {
			t.Errorf("%s: a key's holder is told where the log is: %s", what, w.Body.String())
		}
	}
	want("read", false, 2)
	log, err := os.ReadFile(usage.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usage.Path(), append(log, log...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(usage.Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(usage.Path(), 0o600) })
	want("written on, and not to be opened", true, 2)
	if err := os.Chmod(usage.Path(), 0o600); err != nil {
		t.Fatal(err)
	}
	want("put right", false, 4)
}

// No key, a wrong one, one turned off or removed, magpie's own token and
// a key in the address are all told nothing, from another machine and
// from this one; and a page from elsewhere (Origin null, a *.localhost
// name, another site, a rebound name) is refused as on every route.
func TestKeyPageRefusesWithoutItsKey(t *testing.T) {
	h, keys, secrets := keyPageGateway(t)
	if _, err := access.Update("off-key", access.Change{Key: keys[1].ID}); err != nil {
		t.Fatal(err)
	}
	remote, here := "192.168.1.9:5000", "127.0.0.1:5000"
	bearer := func(k string) map[string]string { return map[string]string{"Authorization": "Bearer " + k} }
	for _, c := range []struct {
		name string
		q    keyPageReq
		want int
	}{
		{"no key", keyPageReq{from: remote}, 401},
		{"wrong key", keyPageReq{from: remote, header: bearer("sk-magpie-not-a-key")}, 401},
		{"turned off", keyPageReq{from: remote, header: bearer(secrets[1])}, 401},
		{"turned off, x-api-key", keyPageReq{from: remote, header: map[string]string{"x-api-key": secrets[1]}}, 401},
		{"key in the address", keyPageReq{from: remote, path: keyPageData + "?key=" + secrets[0]}, 400},
		{"here, no key", keyPageReq{from: here}, 401},
		{"here, wrong key", keyPageReq{from: here, header: bearer("sk-magpie-not-a-key")}, 401},
		{"here, turned off", keyPageReq{from: here, header: bearer(secrets[1])}, 401},
		{"here, magpie's token", keyPageReq{from: here, header: bearer(Token)}, 401},
		{"here, key in the address", keyPageReq{from: here, path: keyPageData + "?key=" + secrets[0]}, 400},
		{"Origin null", keyPageReq{from: here, header: map[string]string{"Origin": "null"}}, 403},
		{"a localhost subdomain", keyPageReq{from: here, header: map[string]string{"Origin": "http://evil.localhost"}}, 403},
		{"another site, with the key", keyPageReq{from: here, header: map[string]string{"Origin": "https://evil.example", "Authorization": "Bearer " + secrets[0]}}, 403},
		{"another site, remote, with the key", keyPageReq{from: remote, header: map[string]string{"Origin": "https://evil.example", "Authorization": "Bearer " + secrets[0]}}, 403},
		{"rebound name", keyPageReq{from: here, host: "evil.example:3425", header: map[string]string{"Sec-Fetch-Site": "same-origin"}}, 403},
		{"remote, Origin null, no key", keyPageReq{from: remote, header: map[string]string{"Origin": "null"}}, 401},
	} {
		c.q.method = "GET"
		if c.q.path == "" {
			c.q.path = keyPageData
		}
		w := c.q.do(h)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d: %s", c.name, w.Code, c.want, w.Body.String())
		}
		for _, k := range keys {
			if strings.Contains(w.Body.String(), k.Name) || strings.Contains(w.Body.String(), k.ID) {
				t.Errorf("%s: told %s: %s", c.name, k.Name, w.Body.String())
			}
		}
	}
	// and the key that works still does
	if w := (keyPageReq{method: "GET", path: keyPageData, from: remote, header: bearer(secrets[0])}).do(h); w.Code != 200 {
		t.Fatal("Alice", w.Code)
	}
}

// The page itself is opened before its key is typed: from another machine
// without a key while magpie is shared, never framed, loading nothing
// from elsewhere and never sending the key in an address. Not shared, it
// isn't answered at all; a rebound name is refused it here.
func TestKeyPageOpensWithoutAKey(t *testing.T) {
	h, _, _ := keyPageGateway(t)
	w := keyPageReq{method: "GET", path: KeyPagePath, from: "192.168.1.9:5000", header: map[string]string{"User-Agent": "Mozilla/5.0"}}.do(h)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatal(w.Code, w.Header())
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "connect-src 'self'", "frame-ancestors 'none'", "form-action 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error(w.Header())
	}
	page := w.Body.String()
	if strings.Contains(page, "?key=") || strings.Contains(page, "&key=") || !strings.Contains(page, `Authorization: "Bearer " + k`) {
		t.Error("the page sends its key some other way than the Authorization header")
	}
	// a path that isn't the page's exactly, and any other method, needs
	// the key as every other route does
	for _, q := range []keyPageReq{{method: "POST", path: KeyPagePath}, {method: "GET", path: KeyPagePath + "/x"}, {method: "GET", path: "/%6De"}} {
		q.from = "192.168.1.9:5000"
		if w := q.do(h); w.Code != 401 {
			t.Errorf("%s %s: %d", q.method, q.path, w.Code)
		}
	}
	if w := (keyPageReq{method: "GET", path: KeyPagePath, from: "127.0.0.1:5000", host: "evil.example:3425", header: map[string]string{"User-Agent": "Mozilla/5.0"}}).do(h); w.Code != 403 {
		t.Error("rebound", w.Code)
	}
	s := settings.Load()
	s.LAN = false
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if w := (keyPageReq{method: "GET", path: KeyPagePath, from: "192.168.1.9:5000"}).do(h); w.Code != 403 {
		t.Error("not shared", w.Code)
	}
	if w := (keyPageReq{method: "GET", path: KeyPagePath, from: "127.0.0.1:5000"}).do(h); w.Code != 200 {
		t.Error("here", w.Code)
	}
}

// A read-only key opens the page and reads its own usage, and is told
// no models, as it may call none.
func TestKeyPageReadOnlyKey(t *testing.T) {
	h, keys, secrets := keyPageGateway(t)
	if _, err := access.Update("access-key", access.Change{Key: keys[0].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + secrets[0]}
	if w := (keyPageReq{method: "GET", path: KeyPagePath, from: "192.168.1.9:5000", header: bearer}).do(h); w.Code != 200 {
		t.Fatal("page", w.Code, w.Body.String())
	}
	w := keyPageReq{method: "GET", path: keyPageData, from: "192.168.1.9:5000", header: bearer}.do(h)
	var got keyPageInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if !got.ReadOnly || len(got.Models) != 0 || got.Usage["30d"].Calls != 1 {
		t.Fatalf("%+v", got)
	}
}

// Oranguice on X (#8362): a key with a $50 total for one model and $50 for
// another saw two bars both named "total" on /me. Each limit comes with
// the models it counts, and an account's window with its name ("5h") but
// never the account, which is the admin's subscription, often an email.
func TestKeyPageLimitsSayTheirModels(t *testing.T) {
	h, keys, secrets := keyPageGateway(t)
	setLimit(t, keys[1].ID, &access.Limit{Period: "total", Cost: 50, Models: []string{"plan/m1"}})
	for n, l := range []*access.Limit{
		{Period: "total", Cost: 50, Models: []string{"plan/m2"}},
		{Period: "account", Tokens: 1000, Account: "plan/boss@example.com", AccountWindow: "5h"},
	} {
		if _, err := access.Update("limit-key", access.Change{Key: keys[1].ID, Limit: l, Index: new(n + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	w := keyPageReq{method: "GET", path: keyPageData, from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secrets[1]}}.do(h)
	var got keyPageInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "boss") {
		t.Errorf("the account is told: %s", w.Body.String())
	}
	var says []string
	for _, l := range got.Limits {
		says = append(says, l.Period+" "+strings.Join(l.Models, ",")+" "+l.AccountWindow)
	}
	if want := []string{"total plan/m1 ", "total plan/m2 ", "account  5h"}; strings.Join(says, "|") != strings.Join(want, "|") {
		t.Errorf("limits say %q, want %q", says, want)
	}
	// nor is it told on /v1/magpie/limit, which says the same limits
	w = keyPageReq{method: "GET", path: "/v1/magpie/limit", from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secrets[1]}}.do(h)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"5h"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "boss") {
		t.Errorf("/v1/magpie/limit tells the account: %s", w.Body.String())
	}
}

// strinah on Discord: the key page's Claude Code setup wrote the picked
// model into every tier, so a pick of Opus ran haiku's small asks and
// /model's sonnet and haiku on Opus. Each tier is named the newest model
// of its family the key may use, none where it may use none, and a model
// the key is held from is never named.
func TestKeyPageTiersAreTheirFamilys(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	budget.Forget()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: "http://127.0.0.1:1/v1", Models: []string{
		"gpt-6", "claude-opus-4-8", "claude-opus-5", "claude-sonnet-4-6", "claude-sonnet-5", "claude-haiku-4-5-20251001", "claude-fable-5-1",
	}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Held", "Whole")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"plan/gpt-6", "plan/claude-opus-4-8", "plan/claude-sonnet-4-6"}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	want := []map[string]string{
		{"opus": "claude-opus-4-8", "sonnet": "claude-sonnet-4-6"},
		{"opus": "claude-opus-5", "sonnet": "claude-sonnet-5", "haiku": "claude-haiku-4-5-20251001"},
	}
	for i, secret := range secrets {
		w := keyPageReq{method: "GET", path: keyPageData, from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secret}}.do(h)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var got struct {
			Tiers map[string]string `json:"tiers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Tiers) != len(want[i]) {
			t.Errorf("%s: tiers %v, want %v", keys[i].Name, got.Tiers, want[i])
		}
		for tier, id := range want[i] {
			if got.Tiers[tier] != id {
				t.Errorf("%s: %s tier %q, want %q (all %v)", keys[i].Name, tier, got.Tiers[tier], id, got.Tiers)
			}
		}
	}
}

func TestKeyPageTiersPickTheNewest(t *testing.T) {
	shown := []provider.Entry{
		{ID: "a/claude-haiku-4-5", Model: "claude-haiku-4-5"},
		{ID: "copilot/claude-opus-5.5", Model: "claude-opus-5.5"},
		{ID: "b/claude-opus-5-5", Model: "claude-opus-5-5"},
		{ID: "or/anthropic/claude-sonnet-4.6", Model: "anthropic/claude-sonnet-4.6"},
		{ID: "a/claude-opus-4-8", Model: "claude-opus-4-8"},
		{ID: "group/auto-claude", Model: "claude-haiku-5-5", Group: "auto-claude"},
		{ID: "x/old", Model: "claude-3-5-haiku-20241022"},
		{ID: "a/claude-fable-5-1", Model: "claude-fable-5-1"},
	}
	got := map[string]string{}
	for tier, i := range keyPageTiers(shown) {
		got[tier] = shown[i].ID
	}
	want := map[string]string{"opus": "copilot/claude-opus-5.5", "sonnet": "or/anthropic/claude-sonnet-4.6", "haiku": "a/claude-haiku-4-5"}
	if len(got) != len(want) {
		t.Errorf("tiers %v, want %v", got, want)
	}
	for tier, id := range want {
		if got[tier] != id {
			t.Errorf("%s tier %q, want %q", tier, got[tier], id)
		}
	}
}

// An issued key held by its issuer's limits (#10948) sees those limits on
// /me (/v1/magpie/me) too, tagged issuer:true with any account name stripped,
// never an empty "No limit on this key." list.
func TestKeyPageIncludesIssuerLimits(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	budget.Forget()
	pinLimitClock(t)
	limitedUpstream(t, 0) // 350 tokens a call
	keys, secrets := newCaller(t, "Orchestrator")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 700})
	if _, err := access.Update("issuer-key", access.Change{Key: keys[0].ID, Issues: true}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	child := issuedFrom(t, keysCall(h, "POST", KeysPath, fromThere, secrets[0], `{"ttl":"1h","name":"sandbox"}`))
	w := keyPageReq{method: "GET", path: keyPageData, from: fromThere, header: map[string]string{"Authorization": "Bearer " + child.Key}}.do(h)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var got keyPageInfo
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Limits) != 1 || !got.Limits[0].Issuer || got.Limits[0].TokenLimit != 700 || got.Limits[0].Account != "" {
		t.Fatalf("/v1/magpie/me limits = %+v, want 1 issuer day limit of 700", got.Limits)
	}
}
