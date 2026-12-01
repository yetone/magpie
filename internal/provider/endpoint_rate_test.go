package provider

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// The API a call went out on, as its record's Endpoint says it: the
// agent's path, or the one after " → " when magpie translated it
// (gateway's endpointOf), Gemini's with its model and ?alt=sse.
func TestEndpointCalled(t *testing.T) {
	for path, want := range map[string]Protocol{
		"/v1/chat/completions":                        Chat,
		"/chat/completions":                           Chat,
		"/v1/responses":                               Responses,
		"/backend-api/codex/responses":                Responses,
		"/v1/responses/compact":                       Responses,
		"/v1/messages":                                Anthropic,
		"/v1/messages?beta=true":                      Anthropic,
		"/v1beta/models/gemini-3-pro:generateContent": Gemini,
		"/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse":                 Gemini,
		"/v1/messages → /v1/chat/completions":                                       Chat,
		"/v1/chat/completions → /models/gemini-3-pro:streamGenerateContent?alt=sse": Gemini,
		"/v1/responses → /v1/messages":                                              Anthropic,
		// the API is the one after the arrow, a query before it cut off
		// with the rest of what the agent asked
		"/v1beta/models/gemini-3-pro:generateContent?alt=sse → /v1/chat/completions": Chat,
		"/v1/messages/count_tokens": "",
		"/v1/embeddings":            "",
		"/v1/images/generations":    "",
		"/api/chat":                 "",
		"":                          "",
	} {
		if got := EndpointCalled(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

// @iXerol on X: one router's key serves OpenAI's models and Google's,
// each maker's at its own rate, told apart by the API it is asked on. A
// call on an API with a rate of its own bills at it; a key's own rate the
// user typed stands over it, and it stands over a key's rate read from
// the relay and the provider's. An API with none bills as before.
func TestEndpointPriceRates(t *testing.T) {
	keyRateHome(t)
	f := &relayKeys{reply: map[string]func(w http.ResponseWriter){"sk-read": billing("2")}}
	srv := f.serve(t)
	own, read, plain := keyID("sk-own"), keyID("sk-read"), keyID("sk-plain")
	if err := Save(Provider{ID: "openai", Name: "Router", Chat: srv.URL + "/v1", Gemini: srv.URL + "/v1beta", Key: "sk-plain", Models: []string{"sol"}, PriceRate: 0.8, TopUpRate: 0.1,
		Keys:          []KeyAccount{{Name: "Own", Key: "sk-own"}, {Name: "Read", Key: "sk-read"}},
		KeyPriceRates: map[string]float64{own: 1.5},
		// an API it hasn't, a rate of 0 and one out of bounds are not kept
		EndpointPriceRates: map[string]float64{"gemini": 0.5, "anthropic": 3, "chat": 0, "responses": 2000}}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("openai")
	if len(p.EndpointPriceRates) != 1 || p.EndpointPriceRates["gemini"] != 0.5 {
		t.Fatalf("kept %v, want gemini 0.5 alone", p.EndpointPriceRates)
	}
	if got := p.RateEndpoints(); len(got) != 2 || got[0] != Chat || got[1] != Gemini {
		t.Fatalf("RateEndpoints: %v", got)
	}
	readKeyRatesDue(t.Context())
	s := settings.Load()
	for _, c := range []struct {
		key      string
		endpoint Protocol
		want     float64
	}{
		{own, Gemini, 2 * 1.5},      // the key's own rate stands over the API's
		{read, Gemini, 2 * 0.5},     // the API's over the key's read rate
		{plain, Gemini, 2 * 0.5},    // and over the provider's
		{"", Gemini, 2 * 0.5},       // a call no key is named for
		{read, Chat, 2 * 2 * 0.1},   // an API with none: the read rate
		{plain, Chat, 2 * 0.8},      // or the provider's
		{plain, "", 2 * 0.8},        // a call on no API of the four
		{plain, Anthropic, 2 * 0.8}, // an API it hasn't
	} {
		pr, ok, _ := BaseCallPriceIn(s, "openai", c.key, c.endpoint, "sol")
		if !ok || !near(pr.Input, c.want) {
			t.Errorf("key %q on %q: $%v in, want $%v (%v)", c.key, c.endpoint, pr.Input, c.want, ok)
		}
	}
	if pr, ok, _ := BaseKeyPriceIn(s, "openai", plain, "sol"); !ok || !near(pr.Input, 1.6) {
		t.Fatalf("BaseKeyPriceIn: %+v %v", pr, ok)
	}

	// a price the user set for the model stays as set, on any API
	set := settings.Load()
	seven := 7.0
	set.ModelPrices = map[string]settings.ModelPrice{"openai/sol": {Input: &seven, Output: &seven, CacheRead: &seven, CacheWrite: &seven}}
	if pr, ok, _ := BaseCallPriceIn(set, "openai", plain, Gemini, "sol"); !ok || !near(pr.Input, 7) {
		t.Fatalf("a set price on Gemini: %+v %v", pr, ok)
	}

	// set by the CLI's word and taken off; refused for an API it hasn't
	r := 0.25
	if err := SetEndpointPriceRate("openai", Chat, &r); err != nil {
		t.Fatal(err)
	}
	if err := SetEndpointPriceRate("openai", Anthropic, &r); err == nil {
		t.Fatal("a rate taken for an API the provider hasn't")
	}
	zero := 0.0
	if err := SetEndpointPriceRate("openai", Chat, &zero); err == nil {
		t.Fatal("a rate of 0 taken")
	}
	if pr, _, _ := BaseCallPriceIn(s, "openai", plain, Chat, "sol"); !near(pr.Input, 0.5) {
		t.Fatalf("chat at 0.25: $%v", pr.Input)
	}
	if err := SetEndpointPriceRate("openai", Chat, nil); err != nil {
		t.Fatal(err)
	}
	if p, _ = Find("openai"); len(p.EndpointPriceRates) != 1 {
		t.Fatalf("taken off: %v", p.EndpointPriceRates)
	}
}

// Routing by price prices a model at the rate of the API it is best asked
// on there (Native), else the first the provider has, a call being priced
// before it goes out.
func TestPriceAtTakesTheEndpointRate(t *testing.T) {
	keyRateHome(t)
	if err := Save(Provider{ID: "router", Name: "Router", Gemini: "https://router.example/v1beta", Key: "sk-plain", Models: []string{"sol"}, PriceRate: 0.8,
		EndpointPriceRates: map[string]float64{"gemini": 0.5}}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find("router")
	if ep := p.pricedEndpoint("sol"); ep != Gemini {
		t.Fatalf("pricedEndpoint: %q", ep)
	}
	if pr, ok := p.PriceAt(settings.Load(), "sol", time.Time{}); !ok || !near(pr.Input, 1) {
		t.Fatalf("PriceAt: %+v %v, want $1 in", pr, ok)
	}
}

// EndpointRater names an API only where its provider prices it apart, so
// every other call is priced, and cached, as it was.
func TestEndpointRater(t *testing.T) {
	keyRateHome(t)
	if err := Save(Provider{ID: "router", Name: "Router", Chat: "https://router.example/v1", Gemini: "https://router.example/v1beta", Key: "sk",
		EndpointPriceRates: map[string]float64{"gemini": 0.5}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "plain", Name: "Plain", Chat: "https://plain.example/v1", Gemini: "https://plain.example/v1beta", Key: "sk"}); err != nil {
		t.Fatal(err)
	}
	of := EndpointRater()
	for _, c := range []struct{ id, path, want string }{
		{"router", "/v1beta/models/sol:streamGenerateContent?alt=sse", "gemini"},
		{"router", "/v1/chat/completions → /models/sol:generateContent", "gemini"},
		{"router", "/v1/chat/completions", ""},
		{"plain", "/v1beta/models/sol:generateContent", ""},
		{"gone", "/v1beta/models/sol:generateContent", ""},
		{"router", "", ""},
	} {
		if got := of(c.id, c.path); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.id, c.path, got, c.want)
		}
	}
}
