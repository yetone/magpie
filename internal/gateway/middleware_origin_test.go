package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/provider"
)

// originVendor is an Anthropic upstream that keeps the first message's
// content of each request, which the test's onProvider writes the origin
// it was told into.
type originVendor struct {
	mu     sync.Mutex
	texts  []string
	status int
}

func (v *originVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Messages []struct {
			Content any `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal(raw, &body)
	var content []byte
	if len(body.Messages) > 0 {
		content, _ = json.Marshal(body.Messages[0].Content)
	}
	v.mu.Lock()
	v.texts = append(v.texts, string(content))
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if v.status != 0 {
		w.WriteHeader(v.status)
		io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"try the next provider"}}`)
		return
	}
	io.WriteString(w, rhAnthropicJSON)
}

func (v *originVendor) seen() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.texts...)
}

type originTry struct{ to gwmw.To }

func (r *originTry) Tried(body []byte, to gwmw.To) []byte {
	r.to = to
	return body
}

// originOf is the origin a test server at u is told by.
func originOf(u string) string { return strings.ToLower(u) }

const originMiddleware = `
export function onProvider(body, ctx) {
  body.messages[0].content = "origin=" + (ctx.provider.origin || "");
  return body;
}`

// A middleware tells where a try goes from ctx.provider.origin, whatever
// the provider is called (#8519): two providers on one endpoint give the
// same origin, a group's members each their own, and nothing a URL can
// hold a secret in reaches it.
func TestMiddlewareProviderOrigin(t *testing.T) {
	t.Run("aliases and secrets", func(t *testing.T) {
		fresh(t)
		v := &originVendor{}
		up := httptest.NewServer(v)
		t.Cleanup(up.Close)
		origin := originOf(up.URL)
		for _, id := range []string{"origin-alias-one", "origin-alias-two"} {
			u, err := url.Parse(up.URL)
			if err != nil {
				t.Fatal(err)
			}
			u.User = url.UserPassword("user-"+id, "secret")
			u.Path = "/route/" + id
			u.RawQuery = "api_key=querysecret"
			u.Fragment = "fragment-" + id
			if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Models: []string{"m"}, Anthropic: u.String()}); err != nil {
				t.Fatal(err)
			}
		}
		onMiddleware(t, originMiddleware)
		for _, id := range []string{"origin-alias-one", "origin-alias-two"} {
			if code, body := post(t, "/v1/messages", `{"model":"`+id+`/m","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`); code != http.StatusOK {
				t.Fatalf("%s: %d %s", id, code, body)
			}
		}
		seen := v.seen()
		if len(seen) != 2 {
			t.Fatalf("upstream saw %d requests, want 2: %q", len(seen), seen)
		}
		for _, text := range seen {
			if text != `"origin=`+origin+`"` {
				t.Errorf("middleware was told %s, want origin=%s", text, origin)
			}
			for _, secret := range []string{"secret", "querysecret", "/route/", "fragment-", "user-"} {
				if strings.Contains(text, secret) {
					t.Errorf("the origin carries %q: %s", secret, text)
				}
			}
		}
	})

	t.Run("routing group members", func(t *testing.T) {
		fresh(t)
		first := &originVendor{status: http.StatusInternalServerError}
		second := &originVendor{}
		firstUp, secondUp := httptest.NewServer(first), httptest.NewServer(second)
		t.Cleanup(firstUp.Close)
		t.Cleanup(secondUp.Close)
		for _, p := range []provider.Provider{
			{ID: "origin-group-first", Name: "First", Key: "k", Models: []string{"m"}, Anthropic: firstUp.URL},
			{ID: "origin-group-second", Name: "Second", Key: "k", Models: []string{"m"}, Anthropic: secondUp.URL},
		} {
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
		}
		if err := provider.SaveGroup(provider.Group{
			Name: "origin-group", Members: []string{"origin-group-first/m", "origin-group-second/m"}, Routing: provider.Ordered,
		}); err != nil {
			t.Fatal(err)
		}
		onMiddleware(t, originMiddleware)
		if code, body := post(t, "/v1/messages", `{"model":"group/origin-group","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		if got, want := first.seen(), `"origin=`+originOf(firstUp.URL)+`"`; len(got) != 1 || got[0] != want {
			t.Errorf("first member saw %q, want %s", got, want)
		}
		if got, want := second.seen(), `"origin=`+originOf(secondUp.URL)+`"`; len(got) != 1 || got[0] != want {
			t.Errorf("second member saw %q, want %s", got, want)
		}
	})

	// onProvider runs before the try's protocol is chosen, so a provider
	// whose protocols go to two hosts names neither rather than maybe the
	// wrong one
	t.Run("protocols on two hosts", func(t *testing.T) {
		fresh(t)
		chat, anthropic := &originVendor{status: http.StatusInternalServerError}, &originVendor{}
		chatUp, anthropicUp := httptest.NewServer(chat), httptest.NewServer(anthropic)
		t.Cleanup(chatUp.Close)
		t.Cleanup(anthropicUp.Close)
		if err := provider.Save(provider.Provider{
			ID: "origin-two-hosts", Name: "Two hosts", Key: "k", Models: []string{"m"},
			Chat: chatUp.URL + "/v1", Anthropic: anthropicUp.URL,
		}); err != nil {
			t.Fatal(err)
		}
		onMiddleware(t, originMiddleware)
		if code, body := post(t, "/v1/messages", `{"model":"origin-two-hosts/m","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		if got := anthropic.seen(); len(got) != 1 || got[0] != `"origin="` {
			t.Errorf("the upstream saw %q, want no origin", got)
		}
	})

	t.Run("a plugin's own transport", func(t *testing.T) {
		p := provider.PluginForTest("origin-plugin", "origin-plugin")
		p.Chat = "https://api.example.com/v1"
		got := &originTry{}
		ctx := context.WithValue(context.Background(), triedKey{}, mwRuns{tried: []gwmw.Tried{got}})
		triedOn(ctx, p, "m", []byte(`{}`))
		if got.to.Origin != "" {
			t.Fatalf("a plugin's origin %q, want none", got.to.Origin)
		}
		if b, _ := json.Marshal(got.to); strings.Contains(string(b), `"origin"`) {
			t.Fatalf("an empty origin is sent: %s", b)
		}
	})
}
