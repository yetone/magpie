package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// mayne_wong on X (magpie 0.1.5515, agy-cli 0.1.204): a relay served behind
// a key passed on the agy-cli plugin's quota refusal for one model, "agy
// bridge: Antigravity quota reached: Individual quota reached. … Resets in
// 115h…", and magpie rested the whole key for 115h: every other model on
// that relay was answered the kept 429 in a few milliseconds. The refusal
// is Antigravity's for the model's pool upstream, not the key's allowance
// at the relay, so it rests the model on that key.
func TestRelayAgyQuotaRestsTheModelOnTheKey(t *testing.T) {
	fresh(t)
	const opus, gemini = "claude-opus-4-6", "gemini-3-pro"
	const said = "agy bridge: Antigravity quota reached: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 115h0m0s. (out of its allowance: not asked again before 18:20)"
	var mu sync.Mutex
	asked := map[string]int{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string `json:"model"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		mu.Lock()
		asked[q.Model]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if q.Model == opus {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"`+said+`","type":"rate_limit_error"}}`)
			return
		}
		io.WriteString(w, chatOK)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: up.URL + "/v1", Models: []string{opus, gemini}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	if code, body := postAs(t, s, "", `{"model":"relay/`+opus+`","messages":[{"role":"user","content":"hi"}]}`); code != http.StatusTooManyRequests {
		t.Fatalf("Opus answered %d %s", code, body)
	}
	if r, ok := restOf("relay"); ok {
		t.Fatalf("the whole key rests: %+v", r)
	}
	r, ok := restOf("relay/" + opus)
	if !ok || r.By != "resets" || r.Model != opus {
		t.Fatalf("Opus on the relay rests %+v (%v)", r, ok)
	}
	if d := time.Until(r.Until); d < 115*time.Hour-time.Minute || d > 115*time.Hour {
		t.Fatalf("Opus rests %v, not the 115h the refusal says", d)
	}
	code, body := postAs(t, s, "", `{"model":"relay/`+gemini+`","messages":[{"role":"user","content":"hi"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || asked[gemini] != 1 {
		t.Fatalf("the relay's other model: %d %s (asked %v)", code, body, asked)
	}
	// and Opus, still refused upstream, isn't asked again before its reset
	if asked[opus] != 1 {
		t.Fatalf("Opus was asked %d times", asked[opus])
	}
}

// Scoped to that refusal: a key's own quota rests the key, and Antigravity's
// bare words from a provider that isn't a Google sign-in don't say whose
// quota it is: the model rests, and the key when another of its models is
// refused so too (unsaidLimit).
func TestRelayQuotaInOtherWordsRestsTheKey(t *testing.T) {
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"claude-opus-4-6", "gemini-3-pro"}}
	for said, first := range map[string]string{
		agyQuotaNotice: "relay/claude-opus-4-6",
		"Quota exceeded for this API key. Resets in 1h.":                            "relay",
		"agy bridge: request failed: upstream closed. Individual quota reached? no": "relay/claude-opus-4-6",
	} {
		fresh(t)
		for i, want := range []string{first, "relay"} {
			c := candidate{p: p, model: p.Models[i], rest: "relay"}
			r := (&Server{}).restAfter(&c, http.StatusTooManyRequests, http.Header{}, []byte(`{"error":{"message":"`+said+`","type":"rate_limit_error"}}`))
			if r.Key != want {
				t.Fatalf("%q for %s rested %+v, want %s", said, c.model, r, want)
			}
		}
	}
	// Code Assist's words name the model themselves, through any route
	fresh(t)
	c := candidate{p: p, model: "claude-opus-4-6", rest: "relay"}
	if r := (&Server{}).restAfter(&c, http.StatusTooManyRequests, http.Header{}, []byte(`{"error":{"message":"You have exhausted your capacity on this model. Your quota will reset after 1h18m40s.","type":"rate_limit_error"}}`)); r.Key != c.restID() || r.Model != c.model {
		t.Fatalf("Code Assist's refusal through a relay rested %+v, want the model", r)
	}
	// and the agy-tui plugin's own framing of the same notice
	// (plugins#2093), as a relay serving an agy-tui account passes it on
	fresh(t)
	if r := (&Server{}).restAfter(&c, http.StatusTooManyRequests, http.Header{}, []byte(`{"error":{"message":"`+agyTUIThirdParty+`","type":"rate_limit_error"}}`)); r.Key != c.restID() || r.Model != c.model {
		t.Fatalf("agy-tui's refusal through a relay rested %+v, want the model", r)
	}
}
