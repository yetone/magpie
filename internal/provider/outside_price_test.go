package provider

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// One relay's price list whose ratios are numbers, but come to none once
// multiplied (or to one no call can be counted at), leaves those models
// without a price: every relay's list is still kept on disk, and a call's
// cost stays a number, or the Usage page's answer can't be written.
func TestRelayPriceThatIsNoPrice(t *testing.T) {
	keyRateHome(t)
	wild := strings.Replace(newAPIPricingReply, `"data":[`, `"data":[`+
		`{"model_name":"over","quota_type":0,"model_ratio":1e200,"completion_ratio":1e200},`+
		`{"model_name":"vast","quota_type":0,"model_ratio":1e307,"completion_ratio":1},`+
		`{"model_name":"dear","quota_type":0,"model_ratio":1000,"completion_ratio":1000},`+
		`{"model_name":"read","quota_type":0,"model_ratio":1,"completion_ratio":1,"cache_ratio":1e300},`, 1)
	bad := &newAPIPricedRelay{pricing: wild, logs: map[string]string{"sk-bad": newAPILogReply}}
	good := &newAPIPricedRelay{pricing: newAPIPricingReply, logs: map[string]string{"sk-good": newAPILogReply}}
	for id, r := range map[string]*newAPIPricedRelay{"bad": bad, "good": good} {
		if err := Save(Provider{ID: id, Name: id, Chat: r.serve(t).URL + "/v1", Key: "sk-" + id,
			Models: []string{"sol", "over", "vast", "dear", "read"}, PriceRate: 0.9, TopUpRate: 0.5}); err != nil {
			t.Fatal(err)
		}
	}
	readKeyRatesDue(t.Context())
	var kept map[string]relayPriceRead
	b, err := os.ReadFile(relayPricesPath())
	if err != nil || json.Unmarshal(b, &kept) != nil {
		t.Fatalf("no relay's prices were kept: %v", err)
	}
	for _, id := range []string{"bad", "good"} {
		if len(kept[id].Models) != 1 || !near(kept[id].Models["sol"].In, 1) {
			t.Errorf("%s: kept %+v, want sol alone", id, kept[id].Models)
		}
		if pr, ok, _ := BaseKeyPriceIn(settings.Ref(), id, keyID("sk-"+id), "sol"); !ok || !near(pr.Input, 0.3) {
			t.Errorf("%s/sol: %+v %v, want $0.3", id, pr, ok)
		}
	}
	for _, m := range []string{"over", "vast", "dear", "read"} {
		if pr, ok, _ := BaseKeyPriceIn(settings.Ref(), "bad", keyID("sk-bad"), m); ok {
			t.Errorf("%s has a price: %+v", m, pr)
		}
	}
}

// A rate no relay bills at is no answer, whichever reply it came in: a
// new-api group's ratio, a sub2api group's rate, its peak hours' one.
func TestRelayRateThatIsNoRate(t *testing.T) {
	for _, r := range []string{"1e7", "1e300"} {
		if g, err := parseNewAPIGroupRatio([]byte(strings.ReplaceAll(newAPILogReply, `\"group_ratio\":0.6`, `\"group_ratio\":`+r))); err == nil && g != 1 {
			t.Errorf("group ratio %s read as %v", r, g)
		}
		if g, err := parseKeyBilling([]byte(`{"object":"sub2api.key_billing","resolved_rate_multiplier":` + r + `}`)); err == nil {
			t.Errorf("group rate %s read as %v", r, g)
		}
	}
	keyRateHome(t)
	f := &relayKeys{reply: map[string]func(w http.ResponseWriter){"sk-peak": onPeak("00:00", "23:59", "1e300", "UTC"), "sk-fair": onPeak("00:00", "23:59", "2", "UTC")}}
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: f.serve(t).URL + "/v1", Key: "sk-peak", Models: []string{"sol"}, PriceRate: 0.9, TopUpRate: 0.5,
		Keys: []KeyAccount{{Name: "Fair", Key: "sk-fair"}}}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	if k := readKeyPeak("openai", keyID("sk-peak")); k != nil {
		t.Errorf("peak hours at 1e300 were kept: %+v", k)
	}
	if k := readKeyPeak("openai", keyID("sk-fair")); k == nil || k.Rate != 2 {
		t.Errorf("peak hours at 2: %+v", k)
	}
}

// What an older magpie kept of such a relay is read as nothing said: the
// list's price at the provider's own rate.
func TestRelayPriceKeptBefore(t *testing.T) {
	keyRateHome(t)
	now := time.Now().UTC().Format(time.RFC3339)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	origin := "https://relay.example"
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: origin + "/v1", Key: "sk-one", Models: []string{"sol"}, PriceRate: 0.9, TopUpRate: 0.5,
		Keys: []KeyAccount{{Name: "Two", Key: "sk-two"}, {Name: "Three", Key: "sk-three"}}}); err != nil {
		t.Fatal(err)
	}
	write(relayPricesPath(), `{"openai":{"origin":"`+origin+`","at":"`+now+`","models":{"sol":{"in":1e307,"out":1e307,"cache":0,"write":0}}}}`)
	at := func(kind string, rate string) string {
		return `{"rate":` + rate + `,"known":true,"at":"` + now + `","origin":"` + origin + `","kind":"` + kind + `"}`
	}
	write(keyRatesPath(), `{"openai `+keyID("sk-one")+`":`+at(keyKindNewAPI, "1")+
		`,"openai `+keyID("sk-two")+`":`+at(keyKindNewAPI, "1e300")+
		`,"openai `+keyID("sk-three")+`":`+at("", "1e300")+`}`)
	for _, k := range []string{"sk-one", "sk-two", "sk-three"} {
		if pr, ok, _ := BaseKeyPriceIn(settings.Ref(), "openai", keyID(k), "sol"); ok && pr.Input > 1000 {
			t.Errorf("%s: %+v", k, pr)
		}
	}
	for _, k := range []string{"sk-two", "sk-three"} {
		if pr, ok, _ := BaseKeyPriceIn(settings.Ref(), "openai", keyID(k), "sol"); !ok || !near(pr.Input, 1.8) {
			t.Errorf("%s: %+v %v, want the list's $2 x 0.9", k, pr, ok)
		}
	}
}

// A subscription's, a plugin's and Cloudflare's list are held the same
// way: a price no vendor could charge is none.
func TestListedPriceThatIsNoPrice(t *testing.T) {
	for _, c := range []struct {
		body string
		want bool
	}{
		{`{"batch_size":1000000,"default":{"input_price":500,"output_price":2500}}`, true},
		{`{"batch_size":5e-324,"default":{"input_price":500,"output_price":2500}}`, false},
		{`{"batch_size":1000000,"default":{"input_price":1e300,"output_price":2500}}`, false},
	} {
		var tp copilotTokenPrices
		if err := json.Unmarshal([]byte(c.body), &tp); err != nil {
			t.Fatal(err)
		}
		var m catalog.Model
		tp.apply(&m)
		if (m.Price != nil) != c.want {
			t.Errorf("Copilot %s: price %+v, want one: %v", c.body, m.Price, c.want)
		}
	}
	for in, want := range map[string]bool{"2": true, "1e307": false} {
		if pr := cloudflarePrice(json.RawMessage(`[{"unit":"per M input tokens","price":` + in + `,"currency":"USD"}]`)); (pr != nil) != want {
			t.Errorf("Cloudflare %s: %+v, want one: %v", in, pr, want)
		}
	}
	for in, want := range map[float64]bool{2: true, 1e307: false, math.Inf(1): false} {
		if pr, ok := pluginPrice(plugin.Model{Cost: &plugin.Cost{Input: in, Output: 1}}); ok != want {
			t.Errorf("a plugin's %v: %+v %v, want one: %v", in, pr, ok, want)
		}
	}
}

// Whatever a price came from, one a call can't be counted at is unknown;
// the user's own, in any currency they like, stands.
func TestPriceStaysCountable(t *testing.T) {
	priceHome(t)
	priceCatalog(t)
	for v, want := range map[float64]bool{7: true, 5e7: true, 1e307: false} {
		if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"relay/m": statePrice(v)}}); err != nil {
			t.Fatal(err)
		}
		pr, ok := EffectivePrice("relay", "m")
		if ok != want || ok && pr.Input != v {
			t.Errorf("a price of %v: %+v %v, want counted: %v", v, pr, ok, want)
		}
	}
}
