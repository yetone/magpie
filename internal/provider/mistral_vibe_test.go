package provider

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

// A Vibe key's body says call_source "vibe_code" in its top-level metadata,
// as Vibe sends it, written in beside what is there; a call_source already
// there, and a body or metadata that isn't an object, go as they came.
func TestWithVibeSource(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"none", `{"model":"m","messages":[]}`, `{"metadata":{"call_source":"vibe_code"},"model":"m","messages":[]}`},
		{"empty", `{}`, `{"metadata":{"call_source":"vibe_code"}}`},
		{"spaces", " { \"model\" : \"m\" } ", ` {"metadata":{"call_source":"vibe_code"}, "model" : "m" } `},
		{"null", `{"model":"m","metadata":null}`, `{"model":"m","metadata":{"call_source":"vibe_code"}}`},
		{"client's", `{"model":"m","metadata":{"user":"u1","trace":{"id":"x"}}}`, `{"model":"m","metadata":{"call_source":"vibe_code","user":"u1","trace":{"id":"x"}}}`},
		{"empty metadata", `{"metadata":{ },"model":"m"}`, `{"metadata":{"call_source":"vibe_code" },"model":"m"}`},
		{"theirs", `{"metadata":{"call_source":"mine"},"model":"m"}`, `{"metadata":{"call_source":"mine"},"model":"m"}`},
		{"not an object", `{"metadata":"x","model":"m"}`, `{"metadata":"x","model":"m"}`},
		{"array body", `[{"model":"m"}]`, `[{"model":"m"}]`},
		{"not JSON", `{"model":`, `{"model":`},
		{"nested metadata only", `{"messages":[{"metadata":{"a":1}}]}`, `{"metadata":{"call_source":"vibe_code"},"messages":[{"metadata":{"a":1}}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := string(withVibeSource([]byte(c.in)))
			if got != c.want {
				t.Fatalf("withVibeSource(%s)\n got %s\nwant %s", c.in, got, c.want)
			}
			if gjson.Valid(c.in) && !gjson.Valid(got) {
				t.Fatalf("not JSON: %s", got)
			}
		})
	}
}

// Only a Mistral key whoami told as a Vibe key's ("chat") has its Chat
// completions said to be Vibe's; a Studio key, a kind not known, another
// path, an account and a plugin go as they came.
func TestVibeAttributed(t *testing.T) {
	defer MistralKeyKindForTest("vibe-k", "chat")()
	defer MistralKeyKindForTest("studio-k", "api")()
	ctx := context.Background()
	body := []byte(`{"model":"mistral-medium-latest","metadata":{"user":"u"}}`)
	relay := "https://relay.example/v1/chat/completions"
	for _, c := range []struct {
		name string
		p    Provider
		url  string
		vibe bool
	}{
		{"vibe key", Provider{Preset: "mistral", Key: "vibe-k", Chat: "https://relay.example/v1"}, relay, true},
		{"vibe key, own host", Provider{Key: "vibe-k", Chat: "https://api.mistral.ai/v1"}, "https://api.mistral.ai/v1/chat/completions", true},
		{"vibe key, query", Provider{Preset: "mistral", Key: "vibe-k"}, relay + "?x=1", true},
		{"studio key", Provider{Preset: "mistral", Key: "studio-k"}, relay, false},
		{"kind not known, relay", Provider{Preset: "mistral", Key: "other-k"}, relay, false},
		{"not Mistral", Provider{Preset: "openai", Key: "vibe-k", Chat: "https://relay.example/v1"}, relay, false},
		{"embeddings", Provider{Preset: "mistral", Key: "vibe-k"}, "https://relay.example/v1/embeddings", false},
		{"fim", Provider{Preset: "mistral", Key: "vibe-k"}, "https://relay.example/v1/fim/completions", false},
		{"no key", Provider{Preset: "mistral"}, relay, false},
		{"plugin", pluginMistral(), relay, false},
		{"account", Provider{Preset: "mistral", Key: "vibe-k", Account: &Account{Agent: "claude"}}, relay, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := c.p.VibeAttributed(ctx, c.url, body)
			src := gjson.GetBytes(got, "metadata.call_source").String()
			if c.vibe && (src != "vibe_code" || gjson.GetBytes(got, "metadata.user").String() != "u") {
				t.Fatalf("want call_source vibe_code beside the client's user: %s", got)
			}
			if !c.vibe && string(got) != string(body) {
				t.Fatalf("want the body as it came: %s", got)
			}
		})
	}
}

func pluginMistral() Provider {
	p := PluginForTest("mistral", "opencode-x")
	p.Preset, p.Key = "mistral", "vibe-k"
	return p
}

// whoami stub: every https request is answered by srv, whichever host it
// names, so no test reaches Mistral.
func stubMistralWhoami(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}

func forgetMistralKey(t *testing.T, key string) {
	h := sha256.Sum256([]byte(key))
	drop := func() {
		mistralKeyKinds.Delete(h)
		mistralAsking.Lock()
		delete(mistralAsking.out, h)
		delete(mistralAsking.failed, h)
		mistralAsking.Unlock()
	}
	drop()
	t.Cleanup(drop)
}

// A key going to api.mistral.ai whose kind isn't known yet is asked of
// whoami once, however many requests wait on it, and its first request
// already goes as Vibe's; the provider test's ask (tested) is one of them.
func TestVibeKindAskedOnce(t *testing.T) {
	forgetMistralKey(t, "first-k")
	var asks atomic.Int32
	release := make(chan struct{})
	stubMistralWhoami(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/vibe/whoami" || r.Header.Get("Authorization") != "Bearer first-k" {
			t.Errorf("asked %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		asks.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"plan_type":"CHAT","plan_name":"INDIVIDUAL"}`))
	})
	p := Provider{ID: "mistral", Preset: "mistral", Key: "first-k", Chat: "https://api.mistral.ai/v1"}
	url := "https://api.mistral.ai/v1/chat/completions"
	var wg sync.WaitGroup
	out := make([][]byte, 4)
	for i := range out {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i == 0 {
				_, out[i] = p.tested(context.Background(), "m", url, `{"model":"m"}`)
				return
			}
			out[i] = p.VibeAttributed(context.Background(), url, []byte(`{"model":"m"}`))
		}()
	}
	// every request is waiting on the one ask before it is answered
	for deadline := time.Now().Add(5 * time.Second); asks.Load() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("whoami never asked")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if n := asks.Load(); n != 1 {
		t.Fatalf("whoami asked %d times, want once", n)
	}
	for i, b := range out {
		if gjson.GetBytes(b, "metadata.call_source").String() != "vibe_code" {
			t.Fatalf("request %d: %s", i, b)
		}
	}
}

// A whoami that fails leaves the kind unknown: the request goes as it
// came, and the key isn't asked again for every request that follows.
func TestVibeKindUnknownGoesAsItCame(t *testing.T) {
	forgetMistralKey(t, "down-k")
	var asks atomic.Int32
	stubMistralWhoami(t, func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	})
	p := Provider{ID: "mistral", Preset: "mistral", Key: "down-k", Chat: "https://api.mistral.ai/v1"}
	body := []byte(`{"model":"m"}`)
	for range 3 {
		if got := p.VibeAttributed(context.Background(), "https://api.mistral.ai/v1/chat/completions", body); string(got) != string(body) {
			t.Fatalf("unknown kind changed the body: %s", got)
		}
	}
	if n := asks.Load(); n != 1 {
		t.Fatalf("whoami asked %d times, want once", n)
	}
	// a Studio key told by whoami goes as it came too
	forgetMistralKey(t, "studio-ask-k")
	stubMistralWhoami(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"plan_type":"API","plan_name":"SCALE"}`))
	})
	p.Key = "studio-ask-k"
	if got := p.VibeAttributed(context.Background(), "https://api.mistral.ai/v1/chat/completions", body); string(got) != string(body) {
		t.Fatalf("Studio key changed the body: %s", got)
	}
}
