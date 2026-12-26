package provider

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// peakBilling is sub2api's reply for a key at group rate 1 with the peak
// fields given, in the order its handler writes them
// (backend/internal/handler/gateway_key_billing.go).
func peakBilling(peak string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"object":"sub2api.key_billing","schema_version":1,"billing_scope":"token","group_rate_multiplier":1,"resolved_rate_multiplier":1,` +
			peak + `,"effective_rate_multiplier":1,"observed_at":"2026-12-09T05:00:00Z"}`))
	}
}

func onPeak(start, end, rate, zone string) func(w http.ResponseWriter) {
	return peakBilling(`"peak_rate_enabled":true,"peak_start":"` + start + `","peak_end":"` + end + `","peak_rate_multiplier":` + rate + `,"timezone":"` + zone + `"`)
}

// sub2api bills a group at its peak multiplier from peak_start up to
// peak_end on the relay's clock (its timezone), a window within one day
// (backend/internal/service/group.go, PeakMultiplierAt). A key read with
// such a window bills each call by its own time there, in the ledger's
// base price and windows (BaseKeyPriceIn, read as the ledger's RateAt
// reads them) and in PriceAt, which By price routing ranks by, whatever
// zone the call's time is written in.
func TestKeyPeakHoursBilled(t *testing.T) {
	keyRateHome(t)
	f := &relayKeys{reply: map[string]func(w http.ResponseWriter){
		"sk-sh":    onPeak("09:00", "18:00", "1.5", "Asia/Shanghai"),
		"sk-hnl":   onPeak("09:00", "18:00", "2", "Pacific/Honolulu"),
		"sk-night": onPeak("22:00", "02:00", "2", "Asia/Shanghai"),
		"sk-off":   peakBilling(`"peak_rate_enabled":false,"peak_start":"00:00","peak_end":"23:59","peak_rate_multiplier":2,"timezone":"Asia/Shanghai"`),
		"sk-local": onPeak("00:00", "23:59", "2", "Local"),
		"sk-none":  peakBilling(`"peak_rate_enabled":true,"peak_start":"00:00","peak_end":"23:59","peak_rate_multiplier":2`),
		"sk-mars":  onPeak("00:00", "23:59", "2", "Mars/Olympus"),
		"sk-own":   onPeak("00:00", "23:59", "2", "Asia/Shanghai"),
	}}
	srv := f.serve(t)
	var keys []KeyAccount
	for k := range f.reply {
		if k != "sk-sh" {
			keys = append(keys, KeyAccount{Name: k, Key: k})
		}
	}
	if err := Save(Provider{ID: "openai", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-sh", Models: []string{"sol", "luna"}, PriceRate: 0.5, TopUpRate: 1,
		Keys: keys, KeyPriceRates: map[string]float64{keyID("sk-own"): 0.3}}); err != nil {
		t.Fatal(err)
	}
	readKeyRatesDue(t.Context())
	far := time.FixedZone("far", -11*3600)
	utc := func(h, m, s int) time.Time { return time.Date(2026, 12, 9, h, m, s, 0, time.UTC).In(far) }
	check := func(s settings.Settings, key, model string, at time.Time, want float64) {
		t.Helper()
		pr, ok, ws := BaseKeyPriceIn(&s, "openai", keyID(key), model)
		if r := RateAt(ws, at); r > 0 && r != 1 {
			pr = pr.Times(r)
		}
		if !ok || !near(pr.Input, want) {
			t.Errorf("ledger, %s %s at %s: $%v, want $%v", key, model, at.UTC().Format("15:04:05Z"), pr.Input, want)
		}
		p, _ := Find("openai")
		q := *p
		q.Key = key
		if pr, ok := q.PriceAt(&s, model, at); !ok || !near(pr.Input, want) {
			t.Errorf("PriceAt, %s %s at %s: $%v, want $%v", key, model, at.UTC().Format("15:04:05Z"), pr.Input, want)
		}
	}
	s := settings.Load()
	for _, c := range []struct {
		key  string
		at   time.Time
		want float64
	}{
		// $2 list × group 1 × top-up 1; 09:00 to 18:00 in Shanghai (UTC+8)
		// is 01:00Z to 10:00Z, the start in and the end out
		{"sk-sh", utc(0, 59, 59), 2}, {"sk-sh", utc(1, 0, 0), 3}, {"sk-sh", utc(9, 59, 59), 3}, {"sk-sh", utc(10, 0, 0), 2},
		// one instant, two relays 18 hours apart: 05:00Z is 13:00 in
		// Shanghai and 19:00 in Honolulu, 20:00Z is 04:00 and 10:00
		{"sk-sh", utc(5, 0, 0), 3}, {"sk-hnl", utc(5, 0, 0), 2}, {"sk-sh", utc(20, 0, 0), 2}, {"sk-hnl", utc(20, 0, 0), 4},
		// sub2api bills no peak for a window across midnight: 23:00, 01:00
		{"sk-night", utc(15, 0, 0), 2}, {"sk-night", utc(17, 0, 0), 2},
		// a window kept while the peak is off, and a zone that names no
		// place this computer knows, are no peak
		{"sk-off", utc(5, 0, 0), 2}, {"sk-local", utc(5, 0, 0), 2}, {"sk-none", utc(5, 0, 0), 2}, {"sk-mars", utc(5, 0, 0), 2},
		// a rate the user gave the key stands as given
		{"sk-own", utc(5, 0, 0), 0.6},
	} {
		check(s, c.key, "sol", c.at, c.want)
	}
	// a price the user set for a model stands as set, at its peak too
	check(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"openai/luna": statePrice(1)}}, "sk-sh", "luna", utc(5, 0, 0), 1)

	// kept in key-rates.json and read back by a magpie started after
	if b, err := os.ReadFile(keyRatesPath()); err != nil || !strings.Contains(string(b), `"zone":"Asia/Shanghai"`) {
		t.Fatalf("key-rates.json: %s %v", b, err)
	}
	forget := func() {
		keyRates.Lock()
		keyRates.m = nil
		keyRates.Unlock()
	}
	forget()
	check(s, "sk-sh", "sol", utc(5, 0, 0), 3)

	// the peak multiplies the rate window that holds the call
	p, _ := Find("openai")
	p.RateWindows = []RateWindow{{Start: "00:00", End: "24:00", Rate: 3}}
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	check(s, "sk-sh", "sol", utc(5, 0, 0), 9)
	check(s, "sk-sh", "sol", utc(10, 0, 0), 6)
	p.RateWindows = nil
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}

	// a reread that finds another peak moves the caches' key, and one
	// that finds it off takes it away
	reread := func(do func(w http.ResponseWriter)) {
		f.set("sk-sh", do)
		keyRates.Lock()
		m := keyRatesLocked()
		r := m[keyRateKey("openai", keyID("sk-sh"))]
		r.At = time.Now().Add(-keyRateEvery - time.Minute)
		m[keyRateKey("openai", keyID("sk-sh"))] = r
		keyRates.Unlock()
		readKeyRatesDue(t.Context())
	}
	was := KeyRatesKey()
	reread(onPeak("09:00", "18:00", "2", "Asia/Shanghai"))
	if KeyRatesKey() == was {
		t.Fatal("a new peak multiplier kept the caches' key")
	}
	check(s, "sk-sh", "sol", utc(5, 0, 0), 4)
	reread(peakBilling(`"peak_rate_enabled":false`))
	check(s, "sk-sh", "sol", utc(5, 0, 0), 2)

	// a reading kept by a magpie from before peaks were read has none
	old := `{"openai ` + keyID("sk-sh") + `":{"rate":1.5,"known":true,"at":"` + time.Now().UTC().Format(time.RFC3339) + `","origin":"` + srv.URL + `"}}`
	if err := os.WriteFile(keyRatesPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	forget()
	check(s, "sk-sh", "sol", utc(5, 0, 0), 3)
	check(s, "sk-sh", "sol", utc(20, 0, 0), 3)
}
