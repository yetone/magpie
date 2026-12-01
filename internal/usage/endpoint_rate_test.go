package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// endpointRateHome is a home with sol at $2 a million in and a router
// whose one key serves Chat at the provider's 0.8× and Google's Gemini API
// at 0.5× (@iXerol on X), its Typed key at its own 1.5×.
func endpointRateHome(t *testing.T) (plain, typed string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"anthropic":{"id":"anthropic","models":{"sol":{"id":"sol","cost":{"input":2,"output":8}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	plain, typed = provider.KeyID("sk-plain"), provider.KeyID("sk-typed")
	if err := provider.Save(provider.Provider{ID: "router", Name: "Router", Key: "sk-plain", Chat: "https://router.example/v1", Gemini: "https://router.example/v1beta", PriceRate: 0.8,
		Keys:               []provider.KeyAccount{{Name: "Typed", Key: "sk-typed"}},
		KeyPriceRates:      map[string]float64{typed: 1.5},
		EndpointPriceRates: map[string]float64{"gemini": 0.5}}); err != nil {
		t.Fatal(err)
	}
	return plain, typed
}

// endpointCases are calls on the router's APIs and what a million tokens
// in cost on each: a Gemini call at 0.5×, one an agent sent on Chat that
// magpie translated to Gemini too, a Chat call and a translated one at
// the provider's 0.8×, and the Typed key's at its own 1.5× on any API.
func endpointCases(plain, typed string) []struct {
	key, endpoint string
	want          float64
} {
	return []struct {
		key, endpoint string
		want          float64
	}{
		{plain, "/v1beta/models/sol:streamGenerateContent?alt=sse", 1},
		{plain, "/v1/chat/completions → /models/sol:streamGenerateContent?alt=sse", 1},
		{plain, "/v1/chat/completions", 1.6},
		{plain, "/v1beta/models/sol:generateContent → /v1/chat/completions", 1.6},
		{"", "/v1beta/models/sol:generateContent", 1},
		{"", "", 1.6},
		{typed, "/v1beta/models/sol:generateContent", 3},
		{typed, "/v1/chat/completions", 3},
	}
}

// The Usage page and every sum read through Pricer price a call at the
// rate of the API it went out on, and the memo never hands one API's
// price to another's call.
func TestPricerEndpointPriceRates(t *testing.T) {
	plain, typed := endpointRateHome(t)
	price := Pricer()
	now := time.Now()
	for range 2 {
		for _, c := range endpointCases(plain, typed) {
			pr := price(Record{Time: now, Agent: "codex", Provider: "router", ProviderKeyID: c.key, Endpoint: c.endpoint, Model: "sol", Input: 1e6, Status: 200})
			if pr == nil {
				t.Fatalf("%q: no price", c.endpoint)
			}
			if got := pr.Cost(1e6, 0, 0, 0); math.Abs(got-c.want) > 1e-9 {
				t.Errorf("key %q on %q: $%v, want $%v", c.key, c.endpoint, got, c.want)
			}
		}
	}
}

// The ask a call's price is cached under names its API only where the
// provider rates that API apart, so every other call's ask, and the
// request chunks priced by it, stay as they were; and an ask that names
// it is answered at that API's rate.
func TestPriceAskNamesARatedEndpoint(t *testing.T) {
	endpointRateHome(t)
	plain := priceAsk{ID: "router", Model: "sol", Key: provider.KeyID("sk-plain")}
	if q := plain.ask(); q != "p"+askSep+"router"+askSep+"sol"+askSep+askSep+askSep+askSep+plain.Key+askSep+"0"+askSep+"0" {
		t.Fatalf("an ask with no API changed: %q", q)
	}
	s := settings.Load()
	wires := s.Wires()
	onGemini := plain
	onGemini.Endpoint = "gemini"
	a, ok := answerAsk(s, wires, onGemini.ask())
	b, _ := answerAsk(s, wires, plain.ask())
	if !ok || a == b {
		t.Fatalf("the Gemini ask answered as Chat's: %q %v", a, ok)
	}
	pr, ws := basePriceIn(s, wires, onGemini)
	if want := priceAnswer(pr, ws); a != want {
		t.Fatalf("answer %q, want %q", a, want)
	}
	if pr == nil || math.Abs(pr.Input-1) > 1e-9 {
		t.Fatalf("Gemini at $%v in, want $1", pr)
	}
}

// The Requests tab prices a block's rows at the rate of the API each went
// out on, as the Usage page does.
func TestBlockRowsTakeTheirEndpointRate(t *testing.T) {
	plain, typed := endpointRateHome(t)
	var probe Row
	if rowText(&probe)[rowEndpoint] != &probe.Endpoint {
		t.Fatal("rowEndpoint is not the row's endpoint")
	}
	cases := endpointCases(plain, typed)
	now := time.Now()
	var raw rowChunk
	for i := 0; i < logBlockRows; i++ {
		c := cases[i%len(cases)]
		raw.add(Row{Record: Record{Time: now, Provider: "router", Model: "sol", ProviderKeyID: c.key, Endpoint: c.endpoint, Input: 1_000_000}}, "", int64(i), false)
	}
	c, _ := newBlockPricerWithWindows(provider.Renames{}, nil, pricerWithWindows()).priceBlock(raw.pack())
	if c == nil {
		t.Fatal("no block")
	}
	for i := range c.Rows {
		r, want := c.row(i), cases[i%len(cases)]
		if r.Endpoint != want.endpoint {
			t.Fatalf("row %d: endpoint %q, want %q", i, r.Endpoint, want.endpoint)
		}
		if math.Abs(r.Cost-want.want) > 1e-9 {
			t.Errorf("row %d on %q: $%v, want $%v", i, want.endpoint, r.Cost, want.want)
		}
	}
}

// A key's spend cap counts its calls at the rate of the API each went out
// on.
func TestKeySpentTakesTheEndpointRate(t *testing.T) {
	plain, _ := endpointRateHome(t)
	spendMemo.Lock()
	spendMemo.path, spendMemo.sums = "", nil
	spendMemo.Unlock()
	now := time.Now()
	call := func(endpoint string) Record {
		return Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "router", Model: "sol", ProviderKeyID: plain, Endpoint: endpoint, Input: 1e6, Status: 200}
	}
	Append(call("/v1beta/models/sol:streamGenerateContent?alt=sse")) // $1
	Append(call("/v1/chat/completions"))                             // $1.6
	if got := KeySpent(plain, now.Add(-time.Hour)); math.Abs(got-2.6) > 1e-9 {
		t.Fatalf("spent $%v, want $2.6", got)
	}
}
