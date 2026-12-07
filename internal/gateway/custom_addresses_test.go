package gateway

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// backupRelay is a relay's backup address, the relay's API under /relay:
// it answers every API a custom provider is asked on, and keeps the
// paths it was asked at (below /relay).
type backupRelay struct {
	mu    sync.Mutex
	asked []string
}

func (b *backupRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	path, under := strings.CutPrefix(r.URL.Path, "/relay")
	b.mu.Lock()
	b.asked = append(b.asked, path)
	b.mu.Unlock()
	if !under {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/v1/chat/completions":
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from backup"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`)
	case path == "/v1/responses":
		io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"m","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"from backup","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}`)
	case path == "/v1/messages":
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"from backup"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`)
	case path == "/v1/messages/count_tokens":
		io.WriteString(w, `{"input_tokens":17}`)
	case path == "/v1/embeddings":
		io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"model":"embed-1","usage":{"prompt_tokens":2,"total_tokens":2}}`)
	case path == "/v1/images/generations":
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
	case path == "/v1/models":
		io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model"},{"id":"from-backup","object":"model"}]}`)
	case path == "/user/balance":
		io.WriteString(w, `{"balance":12.5}`)
	case strings.HasPrefix(path, "/v1beta/models/g:"):
		if strings.Contains(path, "stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"from backup"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":2}}`))
			return
		}
		io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"from backup"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":2}}`)
	default:
		w.WriteHeader(404)
	}
}

func (b *backupRelay) paths() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.asked)
}

// customAsks are a request on each route a custom provider is asked on.
var customAsks = []struct{ name, path, body, upstream string }{
	{"chat", "/v1/chat/completions", `{"model":"relay/m","messages":[{"role":"user","content":"hi"}]}`, "/v1/chat/completions"},
	{"responses", "/v1/responses", `{"model":"relay/m","input":"hi"}`, "/v1/responses"},
	{"messages", "/v1/messages", `{"model":"relay/m","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`, "/v1/messages"},
	{"count_tokens", "/v1/messages/count_tokens", `{"model":"relay/m","messages":[{"role":"user","content":"hi"}]}`, "/v1/messages/count_tokens"},
	{"embeddings", "/v1/embeddings", `{"model":"relay/embed-1","input":"hi"}`, "/v1/embeddings"},
	{"images", "/v1/images/generations", `{"model":"relay/gpt-image-1","prompt":"a magpie"}`, "/v1/images/generations"},
	{"gemini", "/v1/chat/completions", `{"model":"gem/g","messages":[{"role":"user","content":"hi"}]}`, "/v1beta/models/g:"},
}

// saveRelays saves a custom provider whose APIs are at paths of their own
// (Chat under /v1, Anthropic at the host, its balance at /user/balance)
// and one at a Gemini URL alone, both at primary, each with the backup's
// relay as its other address, typed as its base URL is.
func saveRelays(t *testing.T, primary, backup string) {
	t.Helper()
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "key", BaseAPI: "chat",
			Chat: primary + "/v1", Responses: primary + "/v1", Anthropic: primary,
			BalanceURL: primary + "/user/balance", BalancePath: "balance",
			Models: []string{"m", "embed-1", "gpt-image-1"}, Addresses: []string{backup + "/relay/v1"}},
		{ID: "gem", Name: "Gem", Key: "key", Gemini: primary + "/v1beta", Models: []string{"g"}, Addresses: []string{backup + "/relay/v1beta"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := catalog.SaveLive("relay", primary+"/v1", []catalog.Model{{ID: "m"}}); err != nil {
		t.Fatal(err)
	}
}

// asOnStart has http.DefaultClient, which a model list and a balance read
// are asked with, send through netproxy's Dispatch as magpie's start
// installs it (netproxy.Install), for the test.
func asOnStart(t *testing.T) {
	t.Helper()
	was := http.DefaultClient.Transport
	http.DefaultClient.Transport = netproxy.Dispatch(&http.Transport{Proxy: netproxy.Func})
	t.Cleanup(func() { http.DefaultClient.Transport = was })
}

// acezan on Discord: a provider of the user's own with backup base URLs.
// Its base URL takes no connection (nothing listens there), so every
// route asks it at the backup instead, at the same path below the base:
// a turn on each API, a token count, embeddings, an image, its model list
// and its balance. Nothing rests: the provider answered.
func TestCustomProviderAskedAtItsBackupAddress(t *testing.T) {
	fresh(t)
	asOnStart(t)
	b := &backupRelay{}
	up := httptest.NewServer(b)
	t.Cleanup(up.Close)
	dead := "http://" + deadAddr(t, strings.TrimPrefix(up.URL, "http://"))
	saveRelays(t, dead, up.URL)
	h := New().Handler()
	for _, c := range customAsks {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if !slices.ContainsFunc(b.paths(), func(p string) bool { return strings.HasPrefix(p, c.upstream) }) {
			t.Errorf("%s: the backup was asked %q, never %s", c.name, b.paths(), c.upstream)
		}
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	ms, err := p.Fetch(context.Background())
	if err != nil || !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "from-backup" }) {
		t.Errorf("model list: %v %v", ms, err)
	}
	if amount, ok, err := provider.Balance(context.Background(), *p); err != nil || !ok || !strings.Contains(amount, "12.5") {
		t.Errorf("balance: %q %v %v", amount, ok, err)
	}
	if r := restingNow(t); len(r) > 0 {
		t.Errorf("rests: %v", r)
	}
}

// Only a connection never made moves a request on. A base URL that
// answers, a 500 too, gave the provider's own answer: nothing of it, a
// turn, the model list or the balance, is asked again at the backup.
func TestCustomProviderAnswerStaysAtItsAddress(t *testing.T) {
	fresh(t)
	asOnStart(t)
	b := &backupRelay{}
	up := httptest.NewServer(b)
	t.Cleanup(up.Close)
	var mu sync.Mutex
	var failed []string
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		failed = append(failed, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		io.WriteString(w, `{"error":{"message":"upstream broke","type":"server_error"}}`)
	}))
	t.Cleanup(primary.Close)
	saveRelays(t, primary.URL, up.URL)
	h := New().Handler()
	for _, c := range customAsks {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code == 200 {
			t.Errorf("%s: %d %s; want the base URL's failure", c.name, rec.Code, rec.Body)
		}
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err == nil {
		t.Error("model list: no error")
	}
	if _, _, err := provider.Balance(context.Background(), *p); err == nil {
		t.Error("balance: no error")
	}
	mu.Lock()
	n := len(failed)
	mu.Unlock()
	if n < len(customAsks) {
		t.Errorf("the base URL was asked %d times", n)
	}
	if got := b.paths(); len(got) > 0 {
		t.Errorf("the backup was asked %q after the base URL answered 500", got)
	}
}
