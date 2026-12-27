package provider

// A new-api relay's own prices (cheez_ai on X: route a group to the member
// that bills least, a relay's group ratio and subsidised prices counted).
// A relay built on new-api (or one-api, which it grew from) doesn't bill a
// model at its official price times a rate, as sub2api does: it bills each
// model at a price of its own, a model ratio where 1 is $2 a million input
// tokens, output at that times the model's completion ratio, a cache read
// times its cache ratio and a cache write times its create-cache ratio,
// all times the ratio of the key's group. A relay's dollar is what the
// user bought at the provider's top-up rate, as for sub2api.
//
// So a provider with a top-up rate whose relay doesn't answer sub2api's
// billing query (key_rate_read.go) is asked new-api's two: its public
// GET /api/pricing, with no key, for each model's ratios, and
// GET /api/log/token with each key for the group ratio its newest logged
// call was billed at (other.group_ratio: the one the relay applied, a
// user group's own ratio on that group included). A key with a group
// ratio then bills a model the relay prices by the token at that price ×
// the group ratio × the top-up rate × the key's factor, wherever a call is
// priced: Cheapest first and Free, then cheapest in routing (PriceAt), the
// Usage page and a key's spend (BaseCallPriceIn).
//
// What isn't read stays as it was: a model the relay prices by the call
// (quota_type 1) or by an expression (billing_mode tiered_expr), one it
// doesn't list, and every model of a key whose group isn't known (nothing
// logged yet, or the log can't be read) bill at the list price times the
// provider's rate, never at a guessed ratio. A failed read keeps the last
// good one; a price the user set for a model, a key's own rate and an
// API's rate stand over it.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
)

const (
	// newAPIPricing is new-api's model square: every model's ratios and
	// the groups' (controller/pricing.go), public unless the relay made
	// it sign-in only
	newAPIPricing = "/api/pricing"
	// newAPILogByKey is the calls logged for the key asking
	// (controller/log.go GetLogByKey, TokenAuthReadOnly), newest first
	newAPILogByKey = "/api/log/token"
	// newAPIRatioDollars is what a model ratio of 1 bills a million input
	// tokens at, in the relay's dollars (ratio_setting: "1 === $0.002 /
	// 1K tokens")
	newAPIRatioDollars = 2.0
	// keyKindNewAPI marks a key's reading as a new-api group ratio, not a
	// sub2api rate on the official price
	keyKindNewAPI = "new-api"
)

// new-api's ratios when a model has none of its own
// (setting/ratio_setting/cache_ratio.go): a cache read at the input
// price, a cache write at 1.25 times it.
const (
	newAPICacheRatio       = 1.0
	newAPICreateCacheRatio = 1.25
)

// relayModelPrice is a model's price at a relay, in its dollars a million
// tokens, before the key's group ratio.
type relayModelPrice struct {
	In    float64 `json:"in"`
	Out   float64 `json:"out"`
	Cache float64 `json:"cache"`
	Write float64 `json:"write"`
}

// price is r as a price, and whether it is one a vendor could charge
// (catalog.PriceMost).
func (r relayModelPrice) price() (catalog.Price, bool) {
	pr := catalog.Price{Input: r.In, Output: r.Out, CacheRead: r.Cache, CacheWrite: r.Write}
	return pr, pr.Within(catalog.PriceMost)
}

// relayPriceRead is a provider's relay's prices as last read.
type relayPriceRead struct {
	Origin string    `json:"origin"`
	At     time.Time `json:"at"`
	Err    string    `json:"err,omitempty"`
	// Models are the models it prices by the token, by id; nil when
	// nothing was ever read
	Models map[string]relayModelPrice `json:"models,omitempty"`
}

var relayPrices struct {
	sync.Mutex
	m    map[string]relayPriceRead // by provider id
	path string
}

func relayPricesPath() string { return appdir.Join(filepath.Dir(Path()), "relay-prices.json") }

// relayPricesLocked is the map, read from the file the first time (and
// again for another config folder); a file that can't be read or doesn't
// parse is nothing read yet. The caller holds relayPrices.
func relayPricesLocked() map[string]relayPriceRead {
	path := relayPricesPath()
	if relayPrices.m != nil && relayPrices.path == path {
		return relayPrices.m
	}
	relayPrices.m, relayPrices.path = map[string]relayPriceRead{}, path
	if b, err := os.ReadFile(path); err == nil {
		var saved map[string]relayPriceRead
		if json.Unmarshal(b, &saved) == nil && saved != nil {
			relayPrices.m = saved
		}
	}
	return relayPrices.m
}

func saveRelayPricesLocked() {
	b, err := json.Marshal(relayPrices.m)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(relayPricesPath()), 0o700)
	_ = writeFileAtomic(relayPricesPath(), b)
}

// relayPriceOf is model's price at the provider id's relay as last read,
// before the key's group ratio: its id as the relay lists it, else in
// another case.
func relayPriceOf(providerID, model string) (catalog.Price, bool) {
	relayPrices.Lock()
	defer relayPrices.Unlock()
	m := relayPricesLocked()[providerID].Models
	pr, ok := m[model]
	if !ok {
		for id, v := range m {
			if strings.EqualFold(id, model) {
				pr, ok = v, true
				break
			}
		}
	}
	if !ok {
		return catalog.Price{}, false
	}
	return pr.price()
}

// readRelayGroup is the new-api group ratio last read for the key keyID
// of the provider id, and whether one is known.
func readRelayGroup(providerID, keyID string) (float64, bool) {
	if providerID == "" || keyID == "" {
		return 0, false
	}
	keyRates.Lock()
	defer keyRates.Unlock()
	r, ok := keyRatesLocked()[keyRateKey(providerID, keyID)]
	return r.Rate, ok && r.Known && r.Kind == keyKindNewAPI && ratioOK(&r.Rate)
}

// readRelayRate is what the key keyID's calls cost times its relay's own
// prices: its group ratio read from a new-api relay × the provider's
// top-up rate × the key's factor, when it has a top-up rate and both the
// group ratio and the relay's prices were read.
func (p *Provider) readRelayRate(keyID string) (float64, bool) {
	if p.TopUpRate <= 0 || p.Account != nil || keyID == "" {
		return 0, false
	}
	g, ok := p.KeyRelayGroupRate(keyID)
	if !ok {
		return 0, false
	}
	return math.Round(g*p.TopUpRate*p.KeyRateFactor(keyID)*1e6) / 1e6, true
}

// KeyRelayGroupRate is the group ratio read from the key keyID's new-api
// relay, and whether one is known and the relay's prices were read too,
// for a page to show; its calls cost the relay's own prices times it,
// not the list's.
func (p *Provider) KeyRelayGroupRate(keyID string) (float64, bool) {
	g, ok := readRelayGroup(p.ID, keyID)
	if !ok {
		return 0, false
	}
	relayPrices.Lock()
	read := relayPricesLocked()[p.ID].Models != nil
	relayPrices.Unlock()
	return g, read
}

// relayPricesKey names the relay prices read so far by what they are,
// for KeyRatesKey.
func relayPricesKey() string {
	relayPrices.Lock()
	defer relayPrices.Unlock()
	m := relayPricesLocked()
	var ks []string
	for id, r := range m {
		for model, pr := range r.Models {
			ks = append(ks, id+" "+model+"="+strconv.FormatFloat(pr.In, 'g', -1, 64)+","+strconv.FormatFloat(pr.Out, 'g', -1, 64)+","+strconv.FormatFloat(pr.Cache, 'g', -1, 64)+","+strconv.FormatFloat(pr.Write, 'g', -1, 64))
		}
	}
	if len(ks) == 0 {
		return ""
	}
	slices.Sort(ks)
	sum := sha256.Sum256([]byte(strings.Join(ks, ";")))
	return "|relay:" + hex.EncodeToString(sum[:8])
}

// newAPIModelPricing is the part of a model's entry in new-api's
// /api/pricing read (model/pricing.go Pricing).
type newAPIModelPricing struct {
	ModelName        string   `json:"model_name"`
	QuotaType        int      `json:"quota_type"`
	ModelRatio       *float64 `json:"model_ratio"`
	CompletionRatio  *float64 `json:"completion_ratio"`
	CacheRatio       *float64 `json:"cache_ratio"`
	CreateCacheRatio *float64 `json:"create_cache_ratio"`
	BillingMode      string   `json:"billing_mode"`
}

// newAPIReply is new-api's envelope: success, a message when it failed,
// and data.
type newAPIReply[T any] struct {
	Success *bool  `json:"success"`
	Message string `json:"message"`
	Data    *T     `json:"data"`
}

func (r newAPIReply[T]) check() error {
	if r.Success == nil {
		return errors.New("not a new-api reply")
	}
	if !*r.Success {
		if m := strings.TrimSpace(r.Message); m != "" {
			return fmt.Errorf("the relay says: %s", trimTo(m, 200))
		}
		return errors.New("the relay refused it")
	}
	if r.Data == nil {
		return errors.New("the reply has no data")
	}
	return nil
}

func trimTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ratioMost is the largest ratio or rate a relay's reply is believed to
// mean: past it a price times it is no price (catalog.PriceMost).
const ratioMost = 1e6

// ratioOK reports whether r is a ratio a relay could bill at: said, a
// number, and from 0 to ratioMost.
func ratioOK(r *float64) bool {
	return r != nil && *r >= 0 && *r <= ratioMost // NaN is neither
}

// parseNewAPIPricing is the models a reply of new-api's /api/pricing
// prices by the token, by id, each a million tokens in the relay's
// dollars before a group's ratio; an error for anything else. A model
// priced by the call, by an expression, with a ratio that isn't one, or
// with ratios that come to no price (relayModelPrice.price) is left out:
// what it costs a million tokens isn't known.
func parseNewAPIPricing(b []byte) (map[string]relayModelPrice, error) {
	var r newAPIReply[[]newAPIModelPricing]
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("not a new-api pricing reply: %w", err)
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	out := map[string]relayModelPrice{}
	for _, m := range *r.Data {
		id := strings.TrimSpace(m.ModelName)
		if id == "" || m.QuotaType != 0 || (m.BillingMode != "" && m.BillingMode != "ratio") || !ratioOK(m.ModelRatio) || !ratioOK(m.CompletionRatio) {
			continue
		}
		cache, write := newAPICacheRatio, newAPICreateCacheRatio
		if m.CacheRatio != nil {
			if !ratioOK(m.CacheRatio) {
				continue
			}
			cache = *m.CacheRatio
		}
		if m.CreateCacheRatio != nil {
			if !ratioOK(m.CreateCacheRatio) {
				continue
			}
			write = *m.CreateCacheRatio
		}
		in := *m.ModelRatio * newAPIRatioDollars
		pr := relayModelPrice{In: in, Out: in * *m.CompletionRatio, Cache: in * cache, Write: in * write}
		if _, ok := pr.price(); !ok {
			continue
		}
		out[id] = pr
	}
	return out, nil
}

// newAPILog is the part of a logged call read (model/log.go Log): its
// type (2 a call billed), when, and its billing details, a JSON object
// in a string.
type newAPILog struct {
	Type      int    `json:"type"`
	CreatedAt int64  `json:"created_at"`
	Other     string `json:"other"`
}

// newAPILogConsume is new-api's LogTypeConsume.
const newAPILogConsume = 2

// parseNewAPIGroupRatio is the group ratio the newest billed call in a
// reply of new-api's /api/log/token was billed at; an error when the
// reply isn't one or no billed call in it says its ratio.
func parseNewAPIGroupRatio(b []byte) (float64, error) {
	var r newAPIReply[[]newAPILog]
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, fmt.Errorf("not a new-api log reply: %w", err)
	}
	if err := r.check(); err != nil {
		return 0, err
	}
	var (
		best float64
		at   int64
		seen bool
	)
	for _, l := range *r.Data {
		if l.Type != newAPILogConsume || l.Other == "" || (seen && l.CreatedAt <= at) {
			continue
		}
		var o struct {
			GroupRatio *float64 `json:"group_ratio"`
		}
		if json.Unmarshal([]byte(l.Other), &o) != nil || !ratioOK(o.GroupRatio) {
			continue
		}
		best, at, seen = *o.GroupRatio, l.CreatedAt, true
	}
	if !seen {
		return 0, errors.New("the relay has logged no billed call of this key, so its group's ratio isn't known yet")
	}
	return best, nil
}

// askNewAPI gets origin+path, with p's key when keyed, and gives the
// reply's body.
func askNewAPI(ctx context.Context, p Provider, origin, path string, keyed bool, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(p.Via(ctx), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return nil, err
	}
	client := http.DefaultClient
	if keyed {
		for k, v := range AuthHeaders(p, Chat) {
			req.Header.Set(k, v)
		}
		for k, v := range p.SentHeaders(ctx) {
			req.Header.Set(k, withBalanceKey(v, p.Key, false))
		}
		client = Keyed(client)
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("%s", res.Status)
	}
	if int64(len(b)) > limit {
		return nil, errors.New("the reply is too long")
	}
	return b, nil
}

// askNewAPIGroup reads the group ratio of p's key from origin's log.
func askNewAPIGroup(ctx context.Context, p Provider, origin string) (float64, error) {
	b, err := askNewAPI(ctx, p, origin, newAPILogByKey, true, 8<<20)
	if err != nil {
		return 0, err
	}
	return parseNewAPIGroupRatio(b)
}

// readRelayPrices reads the prices of p's relay at origin and keeps them,
// a failed read keeping those read before from the same relay. It says
// whether the relay gave its prices.
func readRelayPrices(ctx context.Context, p Provider, origin string) bool {
	b, err := askNewAPI(ctx, p, origin, newAPIPricing, false, 16<<20)
	var models map[string]relayModelPrice
	if err == nil {
		models, err = parseNewAPIPricing(b)
	}
	relayPrices.Lock()
	defer relayPrices.Unlock()
	m := relayPricesLocked()
	r := m[p.ID]
	if r.Origin != origin {
		r = relayPriceRead{} // another relay's prices are not this one's
	}
	r.At, r.Origin = time.Now(), origin
	if err != nil {
		r.Err = err.Error()
	} else {
		r.Models, r.Err = models, ""
	}
	m[p.ID] = r
	saveRelayPricesLocked()
	return err == nil
}
