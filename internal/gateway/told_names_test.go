package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A refusal names the accounts and keys it is about, by the names their
// owner gave them, an account's email among them. A gateway key held to a
// budget, models or accounts is told none of those it isn't told on the
// accounts list; this computer and a key held to nothing still are.
func TestRefusalsNameNoAccountToAHeldKey(t *testing.T) {
	const secretName = "bob-private"
	bob, amy := provider.KeyID("k-bob"), provider.KeyID("k-amy")
	now := time.Now()
	one := 1
	since := now.Add(-time.Hour).UTC().Truncate(time.Second)
	keyed := func(up string) provider.Provider {
		return provider.Provider{ID: "keyed", Name: "Keyed", Chat: up + "/v1", Models: []string{"m"}, Key: "k-bob", KeyName: secretName,
			Keys: []provider.KeyAccount{{Key: "k-amy", Name: "amy-private"}}, Routing: provider.Ordered}
	}
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, p *provider.Provider)
		// busy sends two requests that stay under way first
		busy bool
		says string
	}{
		{name: "a usage cap", says: "cap", setup: func(t *testing.T, p *provider.Provider) {
			keyWindows(t, map[string]provider.Allowance{"k-bob": week(99, now.Add(time.Hour)), "k-amy": week(99, now.Add(time.Hour))})
			p.AccountCaps = map[string]int{bob: 90, amy: 90}
		}},
		{name: "a spend cap", says: "spend cap", setup: func(t *testing.T, p *provider.Provider) {
			s := settings.Load()
			s.ModelPrices = map[string]settings.ModelPrice{"keyed/m": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			limit := provider.SpendCap{USD: 0.5, Period: provider.SpendTotal, Since: since}
			p.KeySpendCaps = map[string]provider.SpendCap{bob: limit, amy: limit}
			for _, id := range []string{bob, amy} {
				usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "keyed", Model: "m", ProviderKeyID: id, Input: 1e6, Status: 200})
			}
		}},
		{name: "no slot", says: "requests at once", busy: true, setup: func(t *testing.T, p *provider.Provider) {
			p.MaxConcurrency, p.NoQueue = &one, true
		}},
		{name: "conversations at once", says: "conversations", busy: true, setup: func(t *testing.T, p *provider.Provider) {
			p.MaxSessions = 1
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			t.Setenv("MAGPIE_ADDR", "")
			var mu sync.Mutex
			asked := 0
			hold := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if b, _ := io.ReadAll(r.Body); strings.Contains(string(b), "stays under way") {
					mu.Lock()
					asked++
					mu.Unlock()
					<-hold
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
			}))
			t.Cleanup(up.Close)
			var let sync.Once
			release := func() { let.Do(func() { close(hold) }) }
			t.Cleanup(release)
			p := keyed(up.URL)
			c.setup(t, &p)
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			keys, secrets := newCaller(t, "Owner", "Budget", "Models")
			if _, err := access.Update("limit-key", access.Change{Key: keys[1].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
				t.Fatal(err)
			}
			if _, err := access.Update("models-key", access.Change{Key: keys[2].ID, Models: []string{"keyed/m"}}); err != nil {
				t.Fatal(err)
			}
			h := lanGuard(New().Handler())
			ask := func(from, bearer, path, convo string) (int, string) {
				body := `{"model":"keyed/m","max_tokens":16,"messages":[{"role":"user","content":"` + convo + `"}]}`
				if path == "/v1/responses" {
					body = `{"model":"keyed/m","input":"` + convo + `"}`
				}
				req := httptest.NewRequest("POST", path, strings.NewReader(body))
				req.RemoteAddr = from
				req.Header.Set("Authorization", "Bearer "+bearer)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec.Code, rec.Body.String()
			}
			var done sync.WaitGroup
			if c.busy {
				for n, words := range []string{"one stays under way", "two stays under way"} {
					done.Go(func() { ask("127.0.0.1:5000", "magpie", "/v1/chat/completions", words) })
					waitFor(t, "a request to reach the provider", func() bool { mu.Lock(); defer mu.Unlock(); return asked == n+1 })
				}
			}
			defer done.Wait()
			defer release()
			for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
				for _, who := range []struct {
					name, from, bearer string
					told               bool
				}{
					{"this computer", "127.0.0.1:5000", "magpie", true},
					{"a key held to nothing", "192.168.1.9:5000", secrets[0], true},
					{"a key with a budget", "192.168.1.9:5000", secrets[1], false},
					{"a key held to models", "192.168.1.9:5000", secrets[2], false},
					{"a key with a budget, here", "127.0.0.1:5000", secrets[1], false},
				} {
					code, body := ask(who.from, who.bearer, path, "another, "+path+who.name)
					if code < 400 || !strings.Contains(body, c.says) || !strings.Contains(strings.ToLower(body), "keyed") {
						t.Errorf("%s, %s: %d %s, want a refusal about %q", path, who.name, code, body, c.says)
						continue
					}
					if got := strings.Contains(body, secretName) || strings.Contains(body, "amy-private"); got != who.told {
						t.Errorf("%s, %s: told the key's name %v, want %v: %s", path, who.name, got, who.told, body)
					}
				}
			}
		})
	}
}
