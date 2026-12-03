package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// equinox0253 on Discord, A's side: B sends a request held to some of
// A's own accounts (X-Magpie-Held-Accounts), and A serves it from those
// alone, within what A's key for B allows: B's hold narrows A's key and
// never widens it, a kept-out account stays out, the header isn't sent
// on, and A's reply says it held.
func TestRemoteHoldNarrowsAKey(t *testing.T) {
	heads := twoAccounts(t)
	s := New()
	keys, secrets := newCaller(t, "B", "B held")
	me, err := provider.ResolveAccount("codex", "me@example.com")
	if err != nil {
		t.Fatal(err)
	}
	spare, err := provider.ResolveAccount("codex", "spare@example.com")
	if err != nil {
		t.Fatal(err)
	}
	post := func(secret, held string) (int, string, http.Header) {
		t.Helper()
		*heads = nil
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-5.5","stream":true,"input":"ping"}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		if held != "" {
			req.Header.Set(provider.RemoteHeldHeader, held)
		}
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String(), rec.Header()
	}
	// no hold: the first account, and no word of holding
	code, body, h := post(secrets[0], "")
	if code != 200 || !strings.Contains(body, "from acct-1") || h.Get(provider.RemoteHoldsHeader) != "" {
		t.Fatalf("unheld: %d %s %v", code, body, h)
	}
	// held to spare: spare alone, said held
	code, body, h = post(secrets[0], spare)
	if code != 200 || !strings.Contains(body, "from acct-2") || h.Get(provider.RemoteHoldsHeader) != "1" {
		t.Fatalf("held to spare: %d %s %v", code, body, h)
	}
	for _, hd := range *heads {
		if hd.Get("chatgpt-account-id") != "acct-2" {
			t.Fatalf("an account not held to was tried: %v", hd.Get("chatgpt-account-id"))
		}
		if hd.Get(provider.RemoteHeldHeader) != "" {
			t.Fatal("the hold was sent on to the vendor")
		}
	}
	// me kept out: spare
	if code, body, _ := post(secrets[0], strings.Replace(me, "/", "/!", 1)); code != 200 || !strings.Contains(body, "from acct-2") {
		t.Fatalf("me kept out: %d %s", code, body)
	}
	// A's key held to me: B naming spare widens nothing
	if _, err := access.Update("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{"codex/me@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := post(secrets[1], spare); code != 403 || len(*heads) != 0 {
		t.Fatalf("B widened A's key: %d %s %v", code, body, *heads)
	}
	if code, body, _ := post(secrets[1], me+","+spare); code != 200 || !strings.Contains(body, "from acct-1") {
		t.Fatalf("held to both, A's key to me: %d %s", code, body)
	}
	// the ask alone holds nothing and is answered
	if code, body, h := post(secrets[0], provider.RemoteHoldsAsk); code != 200 || !strings.Contains(body, "from acct-1") || h.Get(provider.RemoteHoldsHeader) != "1" {
		t.Fatalf("ask: %d %s %v", code, body, h)
	}
}

// fakeRemoteA is a Remote magpie A that lists two Codex accounts and
// records the hold each request carries; holds says whether it answers
// that it holds them (one from before doesn't).
type fakeRemoteA struct {
	*httptest.Server
	mu    sync.Mutex
	holds bool
	held  []string // each POST's X-Magpie-Held-Accounts
}

func newFakeRemoteA(t *testing.T, holds bool) *fakeRemoteA {
	f := &fakeRemoteA{holds: holds}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if f.holds && len(r.Header.Values(provider.RemoteHeldHeader)) > 0 {
			w.Header().Set(provider.RemoteHoldsHeader, "1")
		}
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, provider.RemoteAccountsPath):
			io.WriteString(w, `{"data":[{"provider":"codex","providerName":"Codex","id":"acct-me","kind":"account","label":"me@example.com","plan":"plus","on":true},`+
				`{"provider":"codex","providerName":"Codex","id":"acct-sp","kind":"account","label":"spare@example.com","on":true},`+
				`{"provider":"bad","id":"a/b","kind":"account","label":"slash"}]}`)
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"object":"list","data":[{"id":"codex/gpt-5.5","object":"model"}]}`)
		default:
			f.mu.Lock()
			f.held = append(f.held, r.Header.Get(provider.RemoteHeldHeader))
			f.mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/responses") {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"r1","model":"codex/gpt-5.5"}}`,
					`data: {"type":"response.output_text.delta","delta":"from A"}`,
					`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"from A"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRemoteA) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.held...)
}

// B's side: a key held to one of A's own accounts ("office/codex/<id>",
// kept by the id A lists, picked by its name) passes the hold on with
// each request to A; a key held otherwise passes none on, and B's own
// key for A still serves it.
func TestRemoteHoldPassedOn(t *testing.T) {
	fresh(t)
	a := newFakeRemoteA(t, true)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-a",
		Chat: a.URL + "/v1", Models: []string{"codex/gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	keys, secrets := newCaller(t, "Held", "Free", "Out")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{"office/codex/spare@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("accounts-key", access.Change{Key: keys[2].ID, Accounts: []string{"office/codex/!acct-me"}}); err != nil {
		t.Fatal(err)
	}
	ks, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		if k.ID == keys[0].ID && (len(k.Accounts) != 1 || k.Accounts[0] != "office/codex/acct-sp") {
			t.Fatalf("kept as %v", k.Accounts)
		}
	}
	// an account A doesn't list is refused when it is set
	if _, err := access.Update("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{"office/codex/nobody"}}); err == nil {
		t.Fatal("an account A doesn't list was kept")
	}
	post := func(secret string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"office/codex/gpt-5.5","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set(provider.RemoteHeldHeader, "codex/acct-me") // a caller's own is never passed on
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	for i, want := range []string{"codex/acct-sp", "", "codex/!acct-me"} {
		code, body := post(secrets[i])
		if code != 200 || !strings.Contains(body, "from A") {
			t.Fatalf("%s: %d %s", keys[i].Name, code, body)
		}
		sent := a.sent()
		if got := sent[len(sent)-1]; got != want {
			t.Fatalf("%s passed on %q, want %q", keys[i].Name, got, want)
		}
	}
	// the held key may use the remote's Codex models only
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"office/claude/opus","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+secrets[0])
	s.Handler().ServeHTTP(rec, req)
	if rec.Code == 200 {
		t.Fatalf("held to A's Codex, another model served: %s", rec.Body.String())
	}
}

// A Remote magpie from before doesn't say it holds: a key held to its
// accounts is sent nothing there, rather than served on any account B's
// key for it allows; a key not held to them is served as ever.
func TestRemoteHoldRefusedByAnOldRemote(t *testing.T) {
	fresh(t)
	a := newFakeRemoteA(t, false)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-old",
		Chat: a.URL + "/v1", Models: []string{"codex/gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	keys, secrets := newCaller(t, "Held", "Free")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{"office/codex/acct-sp"}}); err != nil {
		t.Fatal(err)
	}
	post := func(secret string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"office/codex/gpt-5.5","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := post(secrets[0]); code != 403 || len(a.sent()) != 0 {
		t.Fatalf("held, old remote: %d %s, sent %v", code, body, a.sent())
	}
	if code, body := post(secrets[1]); code != 200 || !strings.Contains(body, "from A") {
		t.Fatalf("free, old remote: %d %s", code, body)
	}
	// passOnHold, every way to A's backstop: refuses for an old remote
	who := access.Identity{Accounts: []string{"office/codex/acct-sp"}}
	p, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("POST", a.URL, nil)
	if err := passOnHold(access.WithIdentity(t.Context(), who), r, *p); err == nil || r.Header.Get(provider.RemoteHeldHeader) != "" {
		t.Fatalf("passOnHold to an old remote: %v %v", err, r.Header)
	}
}
