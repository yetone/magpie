package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// A remote magpie's gateway keys (#1547, PennyVibe): a computer that uses
// another magpie with a gateway key that magpie gave it saw the other
// magpie's subscriptions on its Usage page, but not what the key itself
// may still spend there. Each key of a remote-magpie provider now has a
// card of its own: its limit, what it used and has left of it, the period
// and when it resets, or "no limit".
//
// The other magpie tells a key its own limit and nothing else
// (RemoteKeyLimitPath, answered by the gateway's keyLimit for the key the
// request carries, and only that one). So each key is asked with itself:
// a key never sees another key's numbers, here or there.

// RemoteKeyLimitPath is the gateway's answer of the calling key's limit.
const RemoteKeyLimitPath = "/v1/magpie/limit"

// remoteKeyCard is the card id the keys' cards go under, after the
// remote's ("office/~keys"): no provider id has a "~", so it never meets
// a card the remote has.
const remoteKeyCard = "~keys"

// errRemoteNoKeyLimit is a remote magpie too old to tell a key its limit.
const errRemoteNoKeyLimit = "remote magpie is too old to tell this key's limit; update magpie on that computer"

// GatewayKeyLimit is a remote gateway key's limit as its card carries it.
// Windows on the card show each cap; this says what they don't.
type GatewayKeyLimit struct {
	// Limited is false for a key the remote holds to no limit.
	Limited bool `json:"limited"`
	// Period is "day", "week", "month", "days" (a cycle of Days days) or
	// "hours" (of Hours hours), "total" (until reset by hand) or "account"
	// (one subscription account's window there; Reset zero while the
	// remote can't read it).
	Period string    `json:"period,omitempty"`
	Days   int       `json:"days,omitempty"`
	Hours  int       `json:"hours,omitempty"`
	Start  time.Time `json:"start,omitzero"`
	Reset  time.Time `json:"reset,omitzero"`
	Calls  int       `json:"calls,omitempty"`
	// TokensLeft and CostLeft are what is left of each cap there is.
	TokensLeft *int64   `json:"tokensLeft,omitempty"`
	CostLeft   *float64 `json:"costLeft,omitempty"`
	// Spent: the remote refuses the key until Reset.
	Spent bool `json:"spent,omitempty"`
	// Unpriced calls add nothing to the cost, so it reads low.
	Unpriced int `json:"unpriced,omitempty"`
}

// remoteKeyAnswer is RemoteKeyLimitPath's answer (budget.Status, as the
// gateway's keyLimit sends it): Limit the one holding the key most,
// Limits each of its limits (#2227), from a magpie that has them.
type remoteKeyAnswer struct {
	Limited      *bool            `json:"limited"`
	Key          string           `json:"key"`
	Limit        *remoteKeyLimit  `json:"limit"`
	Limits       []remoteKeyLimit `json:"limits"`
	IssuerLimits []remoteKeyLimit `json:"issuerLimits"`
	// Full: the key may use all of that magpie, as its owner does (the
	// gateway's fullCaller); false from a magpie too old to say.
	Full bool `json:"full"`
}

type remoteKeyLimit struct {
	Period     string    `json:"period"`
	Days       int       `json:"days"`
	Hours      int       `json:"hours"`
	Start      time.Time `json:"start"`
	Reset      time.Time `json:"reset"`
	Calls      int       `json:"calls"`
	Tokens     int64     `json:"tokens"`
	Cost       float64   `json:"cost"`
	Unpriced   int       `json:"unpriced"`
	TokenLimit int64     `json:"tokenLimit"`
	CostLimit  float64   `json:"costLimit"`
	TokensLeft int64     `json:"tokensLeft"`
	CostLeft   float64   `json:"costLeft"`
	Spent      bool      `json:"spent"`
	// Unread is why the remote can't tell what the key has used, and
	// refuses it until it can: not until Reset, as when Spent
	Unread string `json:"unread"`
	// Issuer: the limit is the key's issuer's, not the key's own (#10948)
	Issuer bool `json:"issuer"`
	// Models are the models a limit counts, none for the whole key
	Models []string `json:"models"`
	// UsedPct is an "account" limit's stop at a share of the account's
	// window there, AccountUsed that share as last read there, and
	// AccountUsedUnknown says the remote has no reading of it
	UsedPct            int     `json:"usedPct"`
	AccountUsed        float64 `json:"accountUsed"`
	AccountUsedUnknown bool    `json:"accountUsedUnknown"`
}

type remoteKeyRead struct {
	at     time.Time // when it was last asked
	readAt time.Time // when got was read; zero before any
	got    *remoteKeyAnswer
	err    string
}

var remoteKeyCache struct {
	sync.Mutex
	m map[string]remoteKeyRead // by provider id and key fingerprint
}

// remoteKeys are p's keys in use, each with the name its card goes by:
// the name the user gave it here, else the key masked; a name two keys
// share has each one's masked key after it.
func remoteKeys(p Provider) (names []string, keys []string) {
	on := p.KeysOn()
	seen := map[string]int{}
	for _, k := range on {
		seen[k.Name]++
	}
	for _, k := range on {
		n := KeyShown(k.Name, k.Key)
		if k.Name != "" && seen[n] > 1 {
			n += " · " + Mask(k.Key)
		}
		names, keys = append(names, n), append(keys, k.Key)
	}
	return names, keys
}

// remoteKeyCards are p's keys' cards: each read from the remote when
// what is kept here is older than remoteCardsFor, or fresh is asked for
// the key named only (every key when only is "").
func remoteKeyCards(ctx context.Context, p Provider, fresh bool, only string) []SubscriptionQuota {
	names, keys := remoteKeys(p)
	out := make([]SubscriptionQuota, len(keys))
	var wg sync.WaitGroup
	var slots keySlots
	for i := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer slots.take(ctx, p.ID)()
			out[i] = remoteKeyCardOf(ctx, p, names[i], keys[i], fresh && (only == "" || only == names[i]))
		}()
	}
	wg.Wait()
	return out
}

func remoteKeyCardOf(ctx context.Context, p Provider, name, key string, fresh bool) SubscriptionQuota {
	id := p.ID + "\x00" + keyID(key)
	c := &remoteKeyCache
	c.Lock()
	r, ok := c.m[id]
	c.Unlock()
	if leftUnread(ctx) {
		if r.got == nil && r.err == "" {
			r.err = errNotAsked.Error()
		}
	} else if !ok || fresh || time.Since(r.at) >= remoteCardsFor && !keptOnly(ctx) {
		got, err := askRemoteKeyLimit(ctx, p, key)
		r.at = time.Now()
		if err != nil {
			// what was read before stays, dated: a failed read is not
			// "no limit" and not "nothing used"
			r.err = err.Error()
		} else {
			r.got, r.readAt, r.err = got, r.at, ""
		}
		c.Lock()
		if c.m == nil {
			c.m = map[string]remoteKeyRead{}
		}
		c.m[id] = r
		c.Unlock()
	}
	from := remoteName(p)
	q := SubscriptionQuota{Provider: p.ID + "/" + remoteKeyCard, Name: from, Icon: "magpie", User: name, Kind: "plan", From: from, Windows: []QuotaWindow{}}
	if r.got == nil {
		q.Error = r.err
		return q
	}
	at := r.readAt
	q.ReadAt = &at
	if r.err != "" {
		q.AsOf = &at
	}
	q.GatewayKey, q.Windows = keyLimitCard(r.got)
	return q
}

// keyLimitCard is what a key's card shows of the remote's answer: a
// window for each cap of each of its limits, named for its period and,
// when it counts some models only, those models ("Spend this week ·
// codex/*"), or one window with no limit. What the card says of the key
// itself is of the limit holding it most (budget.Binding): a whole-key
// limit when it has one, never the spent state or what is left of a
// model-scoped limit alone (#10867).
func keyLimitCard(a *remoteKeyAnswer) (*GatewayKeyLimit, []QuotaWindow) {
	l := a.Limit
	all := slices.Clone(a.Limits)
	if len(all) == 0 && l != nil { // a magpie from before #2227 tells one
		all = []remoteKeyLimit{*l}
	}
	// An older magpie reports an issued key's issuer limits only in
	// issuerLimits (leaving them out of limits, and limited:false when the
	// key has none of its own; #10948). Merge them unless limits already
	// carries issuer entries from a newer magpie.
	mergedIssuer := false
	if len(a.IssuerLimits) > 0 && !slices.ContainsFunc(all, func(x remoteKeyLimit) bool { return x.Issuer }) {
		for _, x := range a.IssuerLimits {
			x.Issuer = true
			all = append(all, x)
		}
		mergedIssuer = true
	}
	limited := (a.Limited != nil && *a.Limited) || mergedIssuer
	if !limited || len(all) == 0 {
		return &GatewayKeyLimit{}, []QuotaWindow{{Name: "Limit", Unlimited: true}}
	}
	if l == nil || mergedIssuer { // pick the binding whole-key limit if there, else binding among scoped
		if whole := bindingLimit(all, true); whole != nil {
			l = whole
		} else {
			l = bindingLimit(all, false)
		}
	}
	base, whole := l, l
	if len(l.Models) > 0 {
		whole = bindingLimit(all, true)
		if whole != nil {
			base = whole
		}
	}
	g := &GatewayKeyLimit{Limited: true, Period: base.Period, Days: base.Days, Hours: base.Hours, Start: base.Start, Reset: base.Reset, Calls: base.Calls, Unpriced: base.Unpriced}
	if whole != nil {
		g.Spent = whole.Spent
		if whole.TokenLimit > 0 && whole.Unread == "" {
			left := whole.TokensLeft
			g.TokensLeft = &left
		}
		if whole.CostLimit > 0 && whole.Unread == "" {
			left := whole.CostLeft
			g.CostLeft = &left
		}
	}
	var ws []QuotaWindow
	share := func(used, limit float64) float64 { return math.Min(100, math.Round(used/limit*1000)/10) }
	for _, x := range all {
		resets := &x.Reset
		if x.Period == "total" || x.Reset.IsZero() {
			// it never ends by itself, or follows an account's window
			// whose reset the remote can't read now
			resets = nil
		}
		if x.Unread != "" {
			// it holds the key, as a cap reached does, and may let it go in
			// a minute
			if x.TokenLimit > 0 {
				ws = append(ws, QuotaWindow{Name: keyLimitWindowName("Tokens", x.Period, x.Models, x.Issuer), Used: 100})
			}
			if x.CostLimit > 0 {
				ws = append(ws, QuotaWindow{Name: keyLimitWindowName("Spend", x.Period, x.Models, x.Issuer), Used: 100})
			}
			x.TokenLimit, x.CostLimit = 0, 0
		}
		if x.TokenLimit > 0 {
			ws = append(ws, QuotaWindow{Name: keyLimitWindowName("Tokens", x.Period, x.Models, x.Issuer), Used: share(float64(x.Tokens), float64(x.TokenLimit)), ResetsAt: resets,
				Amount: float64(x.Tokens), Limit: float64(x.TokenLimit), Unit: "tokens"})
		}
		if x.CostLimit > 0 {
			ws = append(ws, QuotaWindow{Name: keyLimitWindowName("Spend", x.Period, x.Models, x.Issuer), Used: share(x.Cost, x.CostLimit), ResetsAt: resets,
				Amount: math.Round(x.Cost*100) / 100, Limit: x.CostLimit, Unit: "USD"})
		}
		if x.UsedPct > 0 {
			// how near the account's window is to the key's stop; one the
			// remote can't read holds the key, as a stop reached does
			used := 100.0
			if !x.AccountUsedUnknown {
				used = share(x.AccountUsed, float64(x.UsedPct))
			}
			ws = append(ws, QuotaWindow{Name: keyLimitWindowName("Account use", x.Period, x.Models, x.Issuer), Used: used, ResetsAt: resets})
		}
	}
	if ws == nil { // limited, with no cap it tells: an answer we can't read
		return &GatewayKeyLimit{}, []QuotaWindow{{Name: "Limit", Unlimited: true}}
	}
	return g, ws
}

// bindingLimit picks the limit holding the key most among all, matching
// budget.Binding: a spent one (latest reset) before one that can't be
// checked, and that before the fullest share. When
// wholeOnly is true, model-scoped limits are skipped.
func bindingLimit(all []remoteKeyLimit, wholeOnly bool) *remoteKeyLimit {
	var b *remoteKeyLimit
	shareOf := func(x *remoteKeyLimit) float64 {
		var f float64
		if x.TokenLimit > 0 {
			f = float64(x.Tokens) / float64(x.TokenLimit)
		}
		if x.CostLimit > 0 {
			f = max(f, x.Cost/x.CostLimit)
		}
		if x.UsedPct > 0 && !x.AccountUsedUnknown {
			f = max(f, x.AccountUsed/float64(x.UsedPct))
		}
		return f
	}
	for i := range all {
		x := &all[i]
		if wholeOnly && len(x.Models) > 0 {
			continue
		}
		switch {
		case b == nil:
			b = x
		case x.Spent != b.Spent:
			if x.Spent {
				b = x
			}
		case x.Spent:
			if b.Reset.IsZero() || (!x.Reset.IsZero() && x.Reset.After(b.Reset)) {
				b = x
			}
		case (x.Unread != "") != (b.Unread != ""):
			if x.Unread != "" {
				b = x
			}
		case shareOf(x) > shareOf(b):
			b = x
		}
	}
	return b
}

// keyLimitWindowName is a cap's window as the GUI translates it: "Tokens
// today", "Spend this week", "Tokens this cycle"; an issuer limit adds
// " · issuer" (#10948) and one of some models only says those after a " · "
// ("Spend this week · codex/*"), so each tells apart from the key's own
// whole-key limit (#10867).
func keyLimitWindowName(what, period string, models []string, issuer bool) string {
	name := keyWindowName(what, period)
	if issuer {
		name += " · issuer"
	}
	if len(models) > 0 {
		name += " · " + strings.Join(models, ", ")
	}
	return name
}

// keyWindowName is a cap's window as the GUI translates it: "Tokens
// today", "Spend this week", "Tokens this cycle".
func keyWindowName(what, period string) string {
	switch period {
	case "day":
		return what + " today"
	case "week":
		return what + " this week"
	case "month":
		return what + " this month"
	case "total":
		return what + " in total"
	}
	return what + " this cycle"
}

// askRemoteKeyLimit asks p's gateway, with key, for that key's limit.
func askRemoteKeyLimit(ctx context.Context, p Provider, key string) (*remoteKeyAnswer, error) {
	ctx, cancel := context.WithTimeout(p.Via(ctx), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Anthropic+RemoteKeyLimitPath, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	p.signRemote(req, key)
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", errRemoteUnreachable, remoteName(p), WithRemoteReachHint(p, err))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed:
		return nil, remoteMissing(ctx, p, res, errRemoteNoKeyLimit)
	case res.StatusCode == http.StatusForbidden:
		return nil, remoteRefused(p, res, b)
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errors.New(errRemoteKey)
	case res.StatusCode < 200 || res.StatusCode >= 300:
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
			return nil, fmt.Errorf("%s: %s", remoteName(p), e.Error.Message)
		}
		return nil, fmt.Errorf("%s answered %s", remoteName(p), res.Status)
	}
	var a remoteKeyAnswer
	if err := json.Unmarshal(b, &a); err != nil || a.Limited == nil {
		// not the answer of a magpie's keyLimit: something else at that
		// address, or a reply cut short
		return nil, fmt.Errorf("%s answered its key's limit in a form magpie doesn't read", remoteName(p))
	}
	return &a, nil
}

// RemoteKeyFull is whether every key p uses may use all of the magpie it
// reaches, as that magpie's owner does (the gateway's fullCaller): no
// budget, models, accounts or MCP servers it is held to, not read-only,
// issued or expiring. A Remote magpie added with such keys is the user's
// own hub, and takes its MCP servers, skills and prompts at once
// (library.AddedRemote; starballl on X). A magpie that can't say, or
// can't be reached, is not: unknown is not full.
func RemoteKeyFull(ctx context.Context, p Provider) bool {
	if !p.IsRemoteMagpie() || p.Account != nil || p.Anthropic == "" {
		return false
	}
	_, keys := remoteKeys(p)
	if len(keys) == 0 {
		return false
	}
	for _, k := range keys {
		if a, err := askRemoteKeyLimit(ctx, p, k); err != nil || !a.Full {
			return false
		}
	}
	return true
}
