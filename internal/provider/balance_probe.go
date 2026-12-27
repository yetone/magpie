package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/urlmemo"
)

// A relay added by hand, with no Balance URL, is asked where relays tell a
// key its balance: a sub2api relay's /v1/usage, then a new-api (one-api)
// relay's /api/usage/token, both with the key alone. A relay imported from
// its own site names its query; one typed in had none, so its balance
// showed nowhere until the user found the field at the foot of the form
// (小鱼 of yylx.io, 11-05: deleted and imported again, it worked).
//
// What is found is kept for the origin and key, for balanceProbeHit, and
// then looked for again, so a relay that moved to other software is not
// read at a query that now means something else; finding nothing is kept
// for balanceProbeMiss.
var balanceProbes = []string{sub2APIKeyUsage, newAPIKeyUsage}

// balanceProbeDown is how long a relay that couldn't be reached at all
// is left before it is looked at again.
const (
	balanceProbeHit  = 24 * time.Hour
	balanceProbeMiss = 6 * time.Hour
	balanceProbeDown = 5 * time.Minute
)

type probeFound struct {
	url   string    // "" when neither query told a balance
	until time.Time // when it is looked for again
}

// probeLocal lets a test's relay on loopback be looked at.
var probeLocal bool

var probed struct {
	sync.Mutex
	m map[string]probeFound
}

// What was found, or not found, is kept in balance-probes.json beside
// providers.json, so a restart does not ask every relay again: an entry
// holds until its time (balanceProbeHit, balanceProbeMiss), and the key
// is only a hash of the origins and the key.
type probeSaved struct {
	URL   string    `json:"url,omitempty"`
	Until time.Time `json:"until"`
}

func probesPath() string { return filepath.Join(filepath.Dir(Path()), "balance-probes.json") }

// probedLocked is the map, read from the file the first time. A file that
// can't be read or doesn't parse is no entries: the relays are asked again.
// The caller holds probed.
func probedLocked() map[string]probeFound {
	if probed.m != nil {
		return probed.m
	}
	probed.m = map[string]probeFound{}
	var saved map[string]probeSaved
	if b, err := os.ReadFile(probesPath()); err == nil && json.Unmarshal(b, &saved) == nil {
		for k, v := range saved {
			if v.Until.After(time.Now()) {
				probed.m[k] = probeFound{v.URL, v.Until}
			}
		}
	}
	return probed.m
}

// saveProbedLocked writes the entries still holding, for the next start.
// The caller holds probed.
func saveProbedLocked() {
	saved := map[string]probeSaved{}
	for k, v := range probed.m {
		if v.until.After(time.Now()) {
			saved[k] = probeSaved{v.url, v.until}
		}
	}
	b, err := json.Marshal(saved)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(probesPath()), 0o700)
	_ = writeFileAtomic(probesPath(), b)
}

// ForgetBalanceProbe drops what was found for p, so its balance is looked
// for again at the next read (the editor's Check balance).
func ForgetBalanceProbe(p Provider) {
	p = keyQueryOf(p)
	if !probesBalance(p) {
		return
	}
	probed.Lock()
	delete(probedLocked(), balanceProbeKey(probeOrigins(p), p.Key))
	saveProbedLocked()
	probed.Unlock()
	ForgetBalances()
}

// errBalanceUndetected is the card of a relay looked at, with neither
// query telling a balance. It is not a balance of 0, and the editor has
// the Balance URL for one of its own.
const errBalanceUndetected = "no balance query found at this address: give its Balance URL in the provider's settings"

// balanceUndetected says p was looked at and no query told a balance.
func balanceUndetected(p Provider) bool {
	if !probesBalance(p) {
		return false
	}
	probed.Lock()
	defer probed.Unlock()
	f, ok := probedLocked()[balanceProbeKey(probeOrigins(p), p.Key)]
	return ok && f.url == "" && time.Now().Before(f.until)
}

// balanceProbeKey is what a probe is kept by: the origins and the key
// (hashed, never kept as it is).
func balanceProbeKey(origins []string, key string) string {
	return strings.Join(origins, " ") + " " + keyTag("probe", key)
}

// probesBalance is a provider whose balance is looked for: added by hand
// (no preset, no account, a key), with no Balance URL and no host magpie
// knows the query of, and at a relay's address, never a model vendor's own
// or this computer's.
func probesBalance(p Provider) bool {
	if p.NoBalanceProbe || p.Account != nil || p.Key == "" || strings.TrimSpace(p.BalanceURL) != "" || !relayPreset(p.Preset) {
		return false
	}
	if _, ok := balanceSourceOf(p); ok || clineKeyCard(p) || openCodeZen(p) {
		return false
	}
	if _, ok := planQuotaSourceOf(p); ok {
		return false // a plan's windows are its card
	}
	return len(probeOrigins(p)) > 0
}

// relayPreset is a provider added by hand, or from a relay's preset,
// which names no balance query of its own (鱼鱼连线's, the same relay
// as 小鱼's).
func relayPreset(id string) bool {
	if id == "" {
		return true
	}
	for _, d := range presets {
		if d.ID == id {
			return d.Kind == KindRelay || d.Kind == KindPartner
		}
	}
	if d := partnerPreset(id); d != nil {
		return d.Kind == KindPartner
	}
	return false
}

// TakesBalanceQuery is a provider from a relay's or a partner's preset
// whose balance magpie looks for (the switch for it aside), or that named
// a Balance URL already from the CLI, so its editor has the Balance URL
// and field a custom provider's has, under Advanced, to name a query or
// put right the one found (HuAustin, #9603: CoreCode's could be set from
// the CLI only). A relay magpie reads some way of its own (OpenRouter,
// AiHubMix) has none.
func TakesBalanceQuery(p Provider) bool {
	if p.Account != nil || p.Preset == "" || !relayPreset(p.Preset) {
		return false
	}
	if strings.TrimSpace(p.BalanceURL) != "" {
		return true
	}
	p.NoBalanceProbe = false
	return probesBalance(p) || fireworksBalanceKey(p)
}

// noProbeHosts are relays whose keys are told their balance some other
// way, or not at all: OpenCode's Zen and Go (openCodeZen, its plan),
// the Cline API (clineKeyCard), and Synthetic (/v2/quotas).
var noProbeHosts = []string{"opencode.ai", "api.cline.bot", "api.synthetic.new"}

// probeOrigins are the scheme and host of each base the provider names,
// each once, leaving out a vendor's own host and a local one.
func probeOrigins(p Provider) []string {
	var out []string
	for _, raw := range []string{p.Chat, p.Responses, p.Anthropic} {
		// an empty base has no host: not parsed, as minimaxHost
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := urlmemo.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		if notProbed(u.Hostname()) {
			continue
		}
		o := u.Scheme + "://" + strings.ToLower(u.Host)
		if panel, ok := relayPanels[strings.ToLower(u.Hostname())]; ok {
			o = panel
		}
		if !contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// relayPanels are relays whose API host serves the API alone: their
// queries (balance, a key's group rate) are asked at the panel's origin.
// PackyAPI's cf.api.fan and slb-v1.api.fan answer /api/usage/token with
// 404 (or an empty 200), its console www.packyapi.ai with the key's
// new-api usage, the origin its docs' CC Switch usage page names. A
// provider added by hand on those hosts is asked there too.
var relayPanels = map[string]string{
	"cf.api.fan":     "https://www.packyapi.ai",
	"slb-v1.api.fan": "https://www.packyapi.ai",
}

// notProbed is a host never asked a relay's query: this computer, or a
// host a vendor's or a local server's preset names.
func notProbed(host string) bool {
	host = strings.ToLower(host)
	if !probeLocal && (isLoopback(host) || strings.HasSuffix(host, ".localhost")) {
		return true
	}
	if contains(noProbeHosts, host) {
		return true
	}
	return presetHosts()[host]
}

// presetHosts are the hostnames, lowered, that a vendor's or a local
// server's preset names. The presets never change, and gathering their
// bases again for every provider of every Providers poll was 3.5 MB of
// what forty polls allocated with real accounts.
var presetHosts = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, d := range presets {
		if d.Kind != KindVendor && d.Kind != KindLocal {
			continue
		}
		bases := []string{d.Chat, d.Responses, d.Anthropic}
		for _, r := range d.Regions {
			bases = append(bases, r.Chat, r.Responses, r.Anthropic)
		}
		for _, b := range bases {
			if b != "" {
				if h := strings.ToLower(hostnameOf(b)); h != "" {
					out[h] = true
				}
			}
		}
	}
	return out
})

func hostnameOf(raw string) string { return hostParts(raw).name }

// hostParts are raw's host (port kept, lowered: hostOf) and hostname,
// parsed once per URL.
func hostParts(raw string) parsedHost {
	hostnames.Lock()
	h, ok := hostnames.m[raw]
	hostnames.Unlock()
	if ok {
		return h
	}
	if u, err := url.Parse(raw); err == nil {
		h = parsedHost{strings.ToLower(u.Host), u.Hostname()}
	}
	hostnames.Lock()
	if hostnames.m == nil || len(hostnames.m) >= 512 {
		hostnames.m = map[string]parsedHost{}
	}
	hostnames.m[raw] = h
	hostnames.Unlock()
	return h
}

type parsedHost struct{ host, name string }

// hostnames are the base URLs hostParts has parsed: the provider list
// asks every provider's on each poll (hostnameOf, hostOf), and parsing them again was ~0.4 MB
// of its garbage an ask. A URL's hostname is the same every time.
var hostnames struct {
	sync.Mutex
	m map[string]parsedHost
}

// probedBalanceURL is the query found for p, without asking: "" when none
// was found or none was looked for yet.
func probedBalanceURL(p Provider) string {
	if !probesBalance(p) {
		return ""
	}
	probed.Lock()
	defer probed.Unlock()
	return probedLocked()[balanceProbeKey(probeOrigins(p), p.Key)].url
}

// BalanceFound is the balance query magpie found for p by itself, with
// its field ("" when none was found yet), and whether p is one it looks
// for at all: a relay added by hand with no Balance URL. The editor shows
// it, so a wrong amount can be put right with a Balance URL of the user's.
func BalanceFound(p Provider) (u, field string, looked bool) {
	p = keyQueryOf(p)
	if !probesBalance(p) {
		return "", "", false
	}
	if u = probedBalanceURL(p); u != "" {
		p.BalanceURL = u
		field = balanceFieldRead(p, balancePathOf(p))
	}
	return u, field, true
}

// BalanceProbeState says whether magpie looks for p's balance query (the
// off switch aside, so the editor can offer to turn it on again), and
// whether it looked and found none.
func BalanceProbeState(p Provider) (eligible, undetected bool) {
	p = keyQueryOf(p)
	off := p.NoBalanceProbe
	p.NoBalanceProbe = false
	if fireworksBalanceKey(p) {
		return true, false // its wallet is read, or it is on a plan
	}
	if !probesBalance(p) {
		return false, false
	}
	return true, !off && balanceUndetected(p)
}

// probeBalance looks for p's balance query, asking each origin's relay
// queries in turn, and is what was found (false: none told a balance).
// A query that answers 200 with its field read is the one; a failure to
// reach the relay is not kept, so the next read looks again.
func probeBalance(ctx context.Context, p Provider) (string, bool, error) {
	origins := probeOrigins(p)
	k := balanceProbeKey(origins, p.Key)
	probed.Lock()
	f, seen := probedLocked()[k]
	probed.Unlock()
	if seen && time.Now().Before(f.until) {
		return f.url, f.url != "", nil
	}
	found, reached, refused := "", false, false
	for _, o := range origins {
		for _, path := range balanceProbes {
			ok, code, err := askProbe(ctx, p, o+path)
			if err != nil {
				return f.url, f.url != "", err
			}
			reached = reached || code != 0
			if o+path == f.url && (code == http.StatusUnauthorized || code == http.StatusForbidden) {
				refused = true
			}
			if ok {
				found = o + path
				break
			}
		}
		if found != "" {
			break
		}
	}
	if ctx.Err() != nil {
		return "", false, nil // cut short: nothing learnt
	}
	wait := balanceProbeMiss
	switch {
	case found != "":
		wait = balanceProbeHit
	case f.url != "" && (refused || !reached):
		// the query found before turned the key away, or the relay is
		// down: still its query, where the card says what went wrong
		found, wait = f.url, balanceProbeDown
		if refused {
			wait = balanceProbeHit
		}
	case !reached:
		wait = balanceProbeDown
	}
	probed.Lock()
	probedLocked()[k] = probeFound{found, time.Now().Add(wait)}
	if wait != balanceProbeDown {
		saveProbedLocked() // a relay that was down is asked again at once
	}
	probed.Unlock()
	return found, found != "", nil
}

// askProbe asks one relay query as balanceRead asks it, and is whether it
// told a balance, and the status the relay answered with (0: none).
func askProbe(ctx context.Context, p Provider, raw string) (ok bool, code int, retErr error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return false, 0, nil
	}
	for k, v := range AuthHeaders(p, Chat) {
		req.Header.Set(k, v)
	}
	for k, v := range p.SentHeaders(ctx) {
		req.Header.Set(k, withBalanceKey(v, p.Key, false))
	}
	req.Header.Set("Accept", "application/json")
	if err := balanceReadLimits.take(ctx, req.URL.String()); err != nil {
		return false, http.StatusTooManyRequests, err
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return false, 0, nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusTooManyRequests {
		if err := balanceReadLimits.rateLimited(req.URL.String(), res.Header.Get("Retry-After"), b); err != nil {
			return false, res.StatusCode, err
		}
	} else {
		balanceReadLimits.clear(req.URL.String())
	}
	if res.StatusCode != http.StatusOK {
		return false, res.StatusCode, nil
	}
	q := p
	q.BalanceURL, q.BalancePath = raw, ""
	if sub2APIKeyLimits(q) {
		// a sub2api key on a subscription plan tells its plan, whose
		// windows are its card, with no subscription running too
		if _, isPlan, _ := readSub2APIPlan(b, time.Now()); isPlan {
			return true, res.StatusCode, nil
		}
	}
	amount, err := readBalancePath(b, balancePathOf(q))
	return err == nil && amount != "", res.StatusCode, nil
}
