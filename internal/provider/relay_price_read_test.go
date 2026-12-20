package provider

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// new-api's own replies, in the shapes its handlers write them
// (controller/pricing.go GetPricing, model/pricing.go Pricing;
// controller/log.go GetLogByKey, model/log.go Log, whose other is a JSON
// object in a string, service/log_info.go GenerateTextOtherInfo): sol
// priced by the token with a cache ratio and none for writes, luna by
// the call, tiered by an expression; a key's newest billed call on a
// group at 0.6, an older one at 1, and a top-up between them.
const (
	newAPIPricingReply = `{"success":true,"data":[` +
		`{"model_name":"sol","quota_type":0,"model_ratio":0.5,"model_price":0,"owner_by":"","completion_ratio":4,"cache_ratio":0.1,"enable_groups":["default","vip"],"supported_endpoint_types":["openai"]},` +
		`{"model_name":"luna","quota_type":1,"model_ratio":0,"model_price":0.02,"owner_by":"","completion_ratio":1,"enable_groups":["default"],"supported_endpoint_types":["openai"]},` +
		`{"model_name":"tiered","quota_type":0,"model_ratio":1,"model_price":0,"owner_by":"","completion_ratio":1,"enable_groups":["default"],"supported_endpoint_types":["openai"],"billing_mode":"tiered_expr","billing_expr":"prompt_tokens > 200000 ? 2 : 1"}` +
		`],"vendors":[],"group_ratio":{"default":1,"vip":0.6},"usable_group":{"default":"默认分组","vip":"VIP"},"supported_endpoint":{},"auto_groups":["default"],"model_order":["sol","luna","tiered"],"pricing_version":"a42d372ccf0b5dd13ecf71203521f9d2"}`
	newAPILogReply = `{"success":true,"message":"","data":[` +
		`{"id":3,"user_id":7,"created_at":1766200300,"type":2,"content":"","username":"u","token_name":"vip","model_name":"sol","quota":150,"prompt_tokens":100,"completion_tokens":20,"use_time":1,"is_stream":true,"channel":0,"channel_name":"","token_id":9,"group":"vip","ip":"","other":"{\"cache_ratio\":0.1,\"cache_tokens\":0,\"completion_ratio\":4,\"frt\":512,\"group_ratio\":0.6,\"model_price\":-1,\"model_ratio\":0.5,\"user_group_ratio\":-1}"},` +
		`{"id":2,"user_id":7,"created_at":1766200200,"type":1,"content":"充值","username":"u","token_name":"","model_name":"","quota":500000,"prompt_tokens":0,"completion_tokens":0,"use_time":0,"is_stream":false,"channel":0,"channel_name":"","token_id":9,"group":"","ip":"","other":""},` +
		`{"id":1,"user_id":7,"created_at":1766200100,"type":2,"content":"","username":"u","token_name":"vip","model_name":"sol","quota":250,"prompt_tokens":100,"completion_tokens":20,"use_time":1,"is_stream":false,"channel":0,"channel_name":"","token_id":9,"group":"default","ip":"","other":"{\"cache_ratio\":0.1,\"cache_tokens\":0,\"completion_ratio\":4,\"frt\":300,\"group_ratio\":1,\"model_price\":-1,\"model_ratio\":0.5,\"user_group_ratio\":-1}"}` +
		`]}`
	newAPILogEmpty   = `{"success":true,"message":"","data":[]}`
	newAPIBadToken   = `{"success":false,"message":"无效的令牌"}`
	newAPIPricingOff = `{"success":false,"message":"无权进行此操作，未登录且未提供 access token"}`
)

func TestParseNewAPIPricing(t *testing.T) {
	m, err := parseNewAPIPricing([]byte(newAPIPricingReply))
	if err != nil {
		t.Fatal(err)
	}
	// ratio 0.5 is $1 in; output ×4, a cache read ×0.1, a write at
	// new-api's default 1.25
	if got := m["sol"]; !near(got.In, 1) || !near(got.Out, 4) || !near(got.Cache, 0.1) || !near(got.Write, 1.25) {
		t.Fatalf("sol: %+v", got)
	}
	if _, ok := m["luna"]; ok {
		t.Fatal("a model priced by the call was read by the token")
	}
	if _, ok := m["tiered"]; ok {
		t.Fatal("a model priced by an expression was read by its ratio")
	}
	for _, in := range []string{``, `<html>`, `{}`, newAPIPricingOff, `{"success":true}`, sub2APIBillingGroup} {
		if m, err := parseNewAPIPricing([]byte(in)); err == nil {
			t.Errorf("%q read as %v", in, m)
		}
	}
}

func TestParseNewAPIGroupRatio(t *testing.T) {
	if g, err := parseNewAPIGroupRatio([]byte(newAPILogReply)); err != nil || !near(g, 0.6) {
		t.Fatalf("the newest billed call's: %v %v", g, err)
	}
	for _, in := range []string{``, `<html>`, `{}`, newAPILogEmpty, newAPIBadToken,
		`{"success":true,"message":"","data":[{"id":1,"created_at":1,"type":2,"other":"{\"model_ratio\":1}"}]}`,
		`{"success":true,"message":"","data":[{"id":1,"created_at":1,"type":2,"other":"{\"group_ratio\":-1}"}]}`,
		`{"success":true,"message":"","data":[{"id":1,"created_at":1,"type":5,"other":"{\"group_ratio\":1}"}]}`,
	} {
		if g, err := parseNewAPIGroupRatio([]byte(in)); err == nil {
			t.Errorf("%q read as %v", in, g)
		}
	}
}

// newAPIPricedRelay is a fake new-api relay: its pricing reply, each key's log
// reply by its value, and what it was asked.
type newAPIPricedRelay struct {
	sync.Mutex
	pricing    string
	pricingErr bool
	logs       map[string]string // by key; none a bad token
	priced     int
	pricedKey  []string
	logged     []string
}

func (f *newAPIPricedRelay) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Lock()
		defer f.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case newAPIPricing:
			f.priced++
			f.pricedKey = append(f.pricedKey, r.Header.Get("Authorization"))
			if f.pricingErr {
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(f.pricing))
		case newAPILogByKey:
			key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			f.logged = append(f.logged, key)
			body, ok := f.logs[key]
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(newAPIBadToken))
				return
			}
			_, _ = w.Write([]byte(body))
		default:
			// sub2api's billing query among them: new-api has none
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// cheez_ai on X: a NewAPI relay bills each model at its own price times
// the key's group ratio, not at the official price times a rate. Once a
// provider has a top-up rate, magpie reads both from the relay, so a
// key's calls cost what the relay bills (relay price × group ratio ×
// top-up rate) in routing by price and on the Usage page. A key whose
// group isn't known, and a model the relay doesn't price by the token,
// stay at the list price times the provider's rate; a price the user set
// stands over all of it.
func TestRelayPriceTimesGroupRatio(t *testing.T) {
	keyRateHome(t)
	f := &newAPIPricedRelay{pricing: newAPIPricingReply, logs: map[string]string{"sk-vip": newAPILogReply, "sk-new": newAPILogEmpty}}
	srv := f.serve(t)
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-vip", Models: []string{"sol", "luna"}, PriceRate: 0.9, TopUpRate: 0.5,
		Keys: []KeyAccount{{Name: "New", Key: "sk-new"}, {Name: "Bad", Key: "sk-bad"}}}); err != nil {
		t.Fatal(err)
	}
	before := KeyRatesKey()
	readKeyRatesDue(t.Context())
	f.Lock()
	priced, pricedKey, logged := f.priced, f.pricedKey, len(f.logged)
	f.Unlock()
	if priced != 1 || logged != 3 {
		t.Fatalf("asked prices %d times and logs %d times, want once and once a key", priced, logged)
	}
	if pricedKey[0] != "" {
		t.Fatalf("the prices were asked with a key: %q", pricedKey[0])
	}
	s := settings.Load()
	price := func(k, model string) (float64, float64, bool) {
		t.Helper()
		pr, ok, _ := BaseKeyPriceIn(s, "openai", keyID(k), model)
		return pr.Input, pr.Output, ok
	}
	// $1 at the relay × 0.6 × 0.5; output $4 × 0.3
	if in, out, ok := price("sk-vip", "sol"); !ok || !near(in, 0.3) || !near(out, 1.2) {
		t.Fatalf("read: $%v in $%v out (%v), want $0.3 and $1.2", in, out, ok)
	}
	// nothing logged yet, or a bad key: the list's $2 × the provider's 0.9
	for _, k := range []string{"sk-new", "sk-bad"} {
		if in, _, ok := price(k, "sol"); !ok || !near(in, 1.8) {
			t.Fatalf("%s: $%v (%v), want the provider's $1.8", k, in, ok)
		}
	}
	// priced by the call at the relay and listed nowhere: not known, never
	// free
	if in, _, ok := price("sk-vip", "luna"); ok {
		t.Fatalf("a per-call model: $%v", in)
	}
	p, _ := Find("openai")
	if pr, ok := p.PriceAt(s, "sol", time.Time{}); !ok || !near(pr.Input, 0.3) || !near(pr.CacheRead, 0.03) || !near(pr.CacheWrite, 0.375) {
		t.Fatalf("PriceAt with the read key: %+v %v", pr, ok)
	}
	if g, ok := p.KeyRelayGroupRate(keyID("sk-vip")); !ok || !near(g, 0.6) {
		t.Fatalf("KeyRelayGroupRate: %v %v", g, ok)
	}
	if _, ok := p.KeyGroupRate(keyID("sk-vip")); ok {
		t.Fatal("a new-api group ratio read as a sub2api rate on the official price")
	}
	if KeyRatesKey() == before {
		t.Fatal("KeyRatesKey kept its value: Usage keeps the old prices cached")
	}
	if b, err := os.ReadFile(relayPricesPath()); err != nil || !strings.Contains(string(b), `"sol"`) {
		t.Fatalf("relay-prices.json: %s %v", b, err)
	}
	// the user's own price for the model stands
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"openai/sol": statePrice(7)}}); err != nil {
		t.Fatal(err)
	}
	if pr, ok, _ := BaseKeyPriceIn(settings.Load(), "openai", keyID("sk-vip"), "sol"); !ok || pr.Input != 7 {
		t.Fatalf("the user's price: %+v %v", pr, ok)
	}
	// and so does a rate the user gave the key
	if err := SetKeyPriceRate("openai", keyID("sk-vip"), new(0.25)); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	if in, _, ok := func() (float64, float64, bool) {
		pr, ok, _ := BaseKeyPriceIn(settings.Load(), "openai", keyID("sk-vip"), "sol")
		return pr.Input, pr.Output, ok
	}(); !ok || !near(in, 0.5) {
		t.Fatalf("the key's own rate: $%v %v, want the list's $2 × 0.25", in, ok)
	}
}

// A read that fails keeps the one before: the relay's prices and the
// key's group ratio both, its error kept with the key masked.
func TestRelayPriceFailedReadKeepsLast(t *testing.T) {
	keyRateHome(t)
	f := &newAPIPricedRelay{pricing: newAPIPricingReply, logs: map[string]string{"sk-vip": newAPILogReply}}
	srv := f.serve(t)
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-vip", Models: []string{"sol"}, PriceRate: 0.9, TopUpRate: 0.5}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	f.Lock()
	f.pricingErr, f.logs = true, map[string]string{}
	f.Unlock()
	keyRates.Lock()
	m := keyRatesLocked()
	k := keyRateKey("openai", keyID("sk-vip"))
	r := m[k]
	r.At = time.Now().Add(-keyRateEvery - time.Minute)
	m[k] = r
	keyRates.Unlock()
	readKeyRatesDue(t.Context())
	if pr, ok, _ := BaseKeyPriceIn(settings.Load(), "openai", keyID("sk-vip"), "sol"); !ok || !near(pr.Input, 0.3) {
		t.Fatalf("a failed reread lost the reading: %+v %v", pr, ok)
	}
	keyRates.Lock()
	r = keyRatesLocked()[k]
	keyRates.Unlock()
	if r.Err == "" || strings.Contains(r.Err, "sk-vip") || r.Kind != keyKindNewAPI {
		t.Fatalf("its reading: %+v", r)
	}
	relayPrices.Lock()
	pr := relayPricesLocked()["openai"]
	relayPrices.Unlock()
	if pr.Err == "" || pr.Models == nil {
		t.Fatalf("the relay's prices: %+v", pr)
	}
}

// A group billed at ratio 0 is free, not the provider's rate.
func TestRelayPriceGroupZero(t *testing.T) {
	keyRateHome(t)
	free := strings.ReplaceAll(newAPILogReply, `\"group_ratio\":0.6`, `\"group_ratio\":0`)
	f := &newAPIPricedRelay{pricing: newAPIPricingReply, logs: map[string]string{"sk-free": free}}
	srv := f.serve(t)
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-free", Models: []string{"sol"}, PriceRate: 0.9, TopUpRate: 0.5}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	if pr, ok, _ := BaseKeyPriceIn(settings.Load(), "openai", keyID("sk-free"), "sol"); !ok || pr.Input != 0 || pr.Output != 0 {
		t.Fatalf("a free group: %+v %v", pr, ok)
	}
}

// A relay that answers sub2api's query is read as sub2api, and new-api's
// are never asked of it.
func TestRelayPriceNotAskedOfSub2API(t *testing.T) {
	keyRateHome(t)
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == sub2APIKeyBilling {
			billing("2")(w)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-a", Models: []string{"sol"}, TopUpRate: 0.1}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 1 || paths[0] != sub2APIKeyBilling {
		t.Fatalf("asked %v", paths)
	}
}

// The relay changing its price for a model changes KeyRatesKey, so the
// Usage page prices its calls again, at the group ratio read before.
func TestRelayPriceChangeChangesKeyRatesKey(t *testing.T) {
	keyRateHome(t)
	f := &newAPIPricedRelay{pricing: newAPIPricingReply, logs: map[string]string{"sk-vip": newAPILogReply}}
	srv := f.serve(t)
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-vip", Models: []string{"sol"}, TopUpRate: 0.5}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	before := KeyRatesKey()
	f.Lock()
	f.pricing = strings.Replace(newAPIPricingReply, `"model_ratio":0.5`, `"model_ratio":0.25`, 1)
	f.Unlock()
	p, _ := Find("openai")
	if !readRelayPrices(t.Context(), *p, srv.URL) {
		t.Fatal("the relay's prices weren't read")
	}
	if KeyRatesKey() == before {
		t.Fatal("KeyRatesKey kept its value over a new price")
	}
	if pr, ok, _ := BaseKeyPriceIn(settings.Load(), "openai", keyID("sk-vip"), "sol"); !ok || !near(pr.Input, 0.15) {
		t.Fatalf("the new price: %+v %v", pr, ok)
	}
}
