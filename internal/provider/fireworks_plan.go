package provider

// A Fireworks Nexus plan's allowance: the month's, and the short window's
// once it has been used, told to the plan's key as Fireworks' own Nexus CLI
// asks for it (credit-standing.mjs in fw-ai-external/nexus-cli).
// Fireworks' pay-as-you-go keys are on the same host; their wallet is read
// by balance.go.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const fireworksAPI = "https://api.fireworks.ai"

// fireworksOwner is whose a Fireworks key is: an account, and the user in
// it, "" for a service account's key.
type fireworksOwner struct{ account, user string }

// fireworksOwners: whose each key is, by its hash. A key's user, or its
// being a service account's, doesn't change, so it is asked once; that its
// user wasn't found is asked again after fireworksOwnerAge. Both ids can
// hold the start of the user's email: they stay in memory, and out of
// errors.
var fireworksOwners sync.Map

type fireworksOwnerSeen struct {
	fireworksOwner
	until time.Time // zero for good
}

const fireworksOwnerAge = 30 * time.Minute

// fireworksOwnerOf asks whose key is: its account and the email it was
// made with, then the account's user of that email.
func fireworksOwnerOf(ctx context.Context, key string) (fireworksOwner, error) {
	h := sha256.Sum256([]byte(key))
	if v, ok := fireworksOwners.Load(h); ok {
		if seen := v.(fireworksOwnerSeen); seen.until.IsZero() || time.Now().Before(seen.until) {
			return seen.fireworksOwner, nil
		}
	}
	account, email, err := fireworksVerify(ctx, key)
	if err != nil {
		return fireworksOwner{}, err
	}
	o := fireworksOwner{account: account}
	var until time.Time
	if email != "" {
		q := url.Values{"filter": {"email=" + strconv.Quote(email)}, "pageSize": {"2"}}
		_, b, status, err := fireworksGet(ctx, key, "/v1/accounts/"+url.PathEscape(o.account)+"/users?"+q.Encode())
		if err != nil {
			return fireworksOwner{}, err
		}
		var r struct{ Users []struct{ Name string } }
		if !fireworksDenied(status) && (status != http.StatusOK || json.Unmarshal(b, &r) != nil) {
			return fireworksOwner{}, fireworksRefused(status)
		}
		// two users of one email: neither is known to be the key's
		if len(r.Users) == 1 {
			if user, ok := strings.CutPrefix(r.Users[0].Name, "accounts/"+o.account+"/users/"); ok && fireworksID(user) {
				o.user = user
			}
		}
		if o.user == "" {
			until = time.Now().Add(fireworksOwnerAge)
		}
	}
	fireworksOwners.Store(h, fireworksOwnerSeen{o, until})
	return o, nil
}

// fireworksVerify asks the account key is of, and the email it was made
// with, "" for a service account's key.
func fireworksVerify(ctx context.Context, key string) (account, email string, err error) {
	head, _, status, err := fireworksGet(ctx, key, "/verifyApiKey")
	if err != nil {
		return "", "", err
	}
	account = strings.TrimPrefix(head.Get("x-fireworks-account-id"), "accounts/")
	if status != http.StatusOK || !fireworksID(account) {
		return "", "", fireworksRefused(status)
	}
	return account, head.Get("x-fireworks-developer-email"), nil
}

// fireworksID says s can be an id in a path of Fireworks' API: one part of
// it, that names nothing above it.
func fireworksID(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsFunc(s, func(r rune) bool {
		return r == '/' || unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

// fireworksGet asks Fireworks' API for path with key. Its error is without
// the URL, which names the account and may hold the email.
func fireworksGet(ctx context.Context, key, path string) (http.Header, []byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fireworksAPI+path, nil)
	if err != nil {
		return nil, nil, 0, errors.New("fireworks: not an address")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	for ue := (*url.Error)(nil); errors.As(err, &ue); {
		err = ue.Err
	}
	if err != nil {
		return nil, nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return res.Header, b, res.StatusCode, err
}

// fireworksDenied says a status is Fireworks' "not for this key", rather
// than a failure that passes.
func fireworksDenied(status int) bool {
	return status == http.StatusForbidden || status == http.StatusNotFound
}

// fireworksRefused is a reply that told nothing, without its words, which
// name the account.
func fireworksRefused(status int) error {
	if status == http.StatusOK {
		return errors.New("fireworks: a reply that can't be read")
	}
	return fmt.Errorf("fireworks: HTTP %d", status)
}

// fireworksTier is the plan a key's account was last told to be on.
type fireworksTier struct {
	tier string
	at   time.Time
}

// fireworksTiers: each key's, by its hash. The lock is never held while
// Fireworks is asked.
var fireworksTiers = struct {
	sync.Mutex
	m map[[sha256.Size]byte]fireworksTier
}{m: map[[sha256.Size]byte]fireworksTier{}}

const fireworksTierAge = 10 * time.Minute

// fireworksPlan is the tier of the Nexus plan in force on key's account
// ("Pro"), "" when it has none. An error only while none was ever read:
// errNoBalance when Fireworks won't say, or names no tier.
func fireworksPlan(ctx context.Context, key, account string) (string, error) {
	c, h := &fireworksTiers, sha256.Sum256([]byte(key))
	c.Lock()
	last, had := c.m[h]
	c.Unlock()
	if had && time.Since(last.at) < fireworksTierAge {
		return last.tier, nil
	}
	tier, err := askNexusPlan(ctx, key, account)
	if err != nil {
		if had {
			// a read that fails says nothing of the plan last told
			err = nil
		}
		return last.tier, err
	}
	c.Lock()
	c.m[h] = fireworksTier{tier, time.Now()}
	c.Unlock()
	return tier, nil
}

// askNexusPlan asks which Nexus plan is in force: an ACTIVE or CANCELING
// one at once, else the first one not ENDED; "" is no plan.
func askNexusPlan(ctx context.Context, key, account string) (string, error) {
	plans, err := nexusPlans(ctx, key, account)
	if err != nil {
		return "", err
	}
	p, found := nexusPlanInForce(plans)
	if found && strings.TrimSpace(p.Tier) == "" {
		return "", errNoBalance // on a plan, which isn't named
	}
	return nexusTierName(p.Tier), nil
}

// nexusPlan is a row of an account's Nexus plans.
type nexusPlan struct {
	Tier, State      string
	AllowModelChoice bool
}

// paid says the plan is paid for now, one canceled till its end included.
func (p nexusPlan) paid() bool { return p.State == "ACTIVE" || p.State == "CANCELING" }

func nexusPlans(ctx context.Context, key, account string) ([]nexusPlan, error) {
	var r struct{ NexusPlans []nexusPlan }
	err := fireworksRead(ctx, key, "/v1/accounts/"+url.PathEscape(account)+"/nexusPlans", &r)
	return r.NexusPlans, err
}

// nexusPlanInForce is the plan paid for, else the first one not ENDED.
func nexusPlanInForce(plans []nexusPlan) (nexusPlan, bool) {
	i := slices.IndexFunc(plans, nexusPlan.paid)
	if i < 0 {
		i = slices.IndexFunc(plans, func(p nexusPlan) bool { return p.State != "ENDED" })
	}
	if i < 0 {
		return nexusPlan{}, false
	}
	return plans[i], true
}

func nexusTierName(tier string) string {
	tier = strings.TrimSpace(tier)
	if tier == "" {
		return ""
	}
	return strings.ToUpper(tier[:1]) + strings.ToLower(tier[1:])
}

// fireworksBalanceKey says p's keys may have a Fireworks wallet to read:
// not where the user set another query, a quota group, or Auto-detect off.
// It is of the provider, not of one key: a balance typed for one key
// doesn't hide another's wallet (fireworksBalance).
func fireworksBalanceKey(p Provider) bool {
	if p.Account != nil || p.Key == "" || p.NoBalanceProbe || strings.TrimSpace(p.BalanceURL) != "" || hasQuotaGroups(p) {
		return false
	}
	return slices.ContainsFunc([]string{p.Chat, p.Anthropic, p.Responses}, func(base string) bool {
		return hostOf(base) == "api.fireworks.ai"
	})
}

// fireworksRead reads path's reply into v; errNoBalance when Fireworks
// says it is not for this key.
func fireworksRead(ctx context.Context, key, path string, v any) error {
	_, b, status, err := fireworksGet(ctx, key, path)
	switch {
	case err != nil:
		return err
	case fireworksDenied(status):
		return errNoBalance
	case status != http.StatusOK || json.Unmarshal(b, v) != nil:
		return fireworksRefused(status)
	}
	return nil
}

// fireworksWallet is what is left in the account's own wallet, and its
// currency. An organization's wallet, and a 403 or 404, are errNoBalance; a
// wallet that can't be read is an error, never a wallet of 0.
func fireworksWallet(ctx context.Context, key, account string) (left float64, currency string, err error) {
	var a struct{ Organization string }
	if err := fireworksRead(ctx, key, "/v1/accounts/"+url.PathEscape(account), &a); err != nil {
		return 0, "", err
	}
	if strings.TrimSpace(a.Organization) != "" {
		return 0, "", errNoBalance
	}
	// a google.type.Money: units is a string, and what is 0 isn't told
	var r struct {
		Money struct {
			CurrencyCode string
			Units, Nanos any
		}
	}
	if err := fireworksRead(ctx, key, "/v1/accounts/"+url.PathEscape(account)+"/balance", &r); err != nil {
		return 0, "", err
	}
	amount := func(v any) (float64, bool) {
		if v == nil {
			return 0, true
		}
		return number(v)
	}
	units, ok := amount(r.Money.Units)
	nanos, told := amount(r.Money.Nanos)
	currency = strings.TrimSpace(r.Money.CurrencyCode)
	if !ok || !told || currency == "" {
		return 0, "", fireworksRefused(http.StatusOK)
	}
	return units + nanos/1e9, currency, nil
}

// fireworksBalance is what is left on p's key when it is pay-as-you-go: the
// wallet of its account (whose, hashed), the same to each of the account's
// keys. errNoBalance for a key on a plan, whose windows are its card, for an
// organization's wallet and a key with a balance typed by hand. Not knowing
// whose the key is, or on which plan, is errNoBalance too, as the plan's
// card then says what failed; but an error for a key whose wallet was read
// before, which keeps it.
func fireworksBalance(ctx context.Context, p Provider) (amount, whose string, err error) {
	if _, typed := p.KeyOwnBalance(keyID(p.Key)); typed {
		return "", "", errNoBalance
	}
	o, err := fireworksOwnerOf(ctx, p.Key)
	tier := ""
	if err == nil {
		tier, err = fireworksPlan(ctx, p.Key, o.account)
	}
	if tier != "" || err != nil && !hadReading(p.ID, keyTag("balance", p.Key)) {
		return "", "", errNoBalance
	}
	if err != nil {
		return "", "", err
	}
	left, currency, err := fireworksWallet(ctx, p.Key, o.account)
	if err != nil {
		return "", "", err
	}
	return money(currencySign(currency), left), keyTag("account", fireworksAPI+" "+o.account), nil
}

// nexusKeyWindows is the allowance of the Nexus plan key is on; none for a
// key on no plan.
func nexusKeyWindows(ctx context.Context, key string) (plan string, ws []QuotaWindow, err error) {
	o, err := fireworksOwnerOf(ctx, key)
	if err != nil || o.user == "" {
		return "", nil, err
	}
	_, b, status, err := fireworksGet(ctx, key, "/v1/accounts/"+url.PathEscape(o.account)+"/users/"+url.PathEscape(o.user)+"/nexusPlanUsage")
	switch {
	case err != nil:
		return "", nil, err
	case fireworksDenied(status):
		return "", nil, nil
	case status != http.StatusOK:
		return "", nil, fireworksRefused(status)
	}
	ws, overage, err := readNexusPlan(b)
	if err != nil || len(ws) == 0 {
		return "", nil, err
	}
	switch extra := (QuotaWindow{Name: "Extra usage", Aside: true}); overage {
	case "OVERAGE_STATUS_DISABLED":
		extra.Display, extra.Text = "Off", true
		ws = append(ws, extra)
	case "OVERAGE_STATUS_ACTIVE":
		// past the plan it goes on on the account's wallet
		if left, currency, err := fireworksWallet(ctx, key, o.account); err == nil {
			extra.Balance, extra.Unit, extra.noShare = &left, currency, true
		} else {
			extra.Display, extra.Text = "On", true
		}
		ws = append(ws, extra)
	}
	plan, _ = fireworksPlan(ctx, key, o.account)
	return plan, ws, nil
}

// readNexusPlan reads
//
//	{"monthly":{"startTime":"2026-12-01T00:00:00Z","endTime":"2026-12-31T00:00:00Z","usedPercent":42.5},
//	 "rollingWindow":{"startTime":…,"endTime":…,"usedPercent":2.4},"overageStatus":…}
//
// rollingWindow isn't there until something is used in it. A window never
// holds the key (Aside): used up, it pauses the turns Fireworks' own models
// serve (docs.fireworks.ai/nexus/plans), while Nexus Auto still reaches
// Claude and GPT with the user's own keys, which may be set up on the
// account, where magpie can't see them. A request refused for it rests the
// key as any refusal does.
func readNexusPlan(b []byte) ([]QuotaWindow, string, error) {
	type window struct {
		StartTime, EndTime time.Time
		UsedPercent        *float64
	}
	var r struct {
		Monthly, RollingWindow window
		OverageStatus          string `json:"overageStatus"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil, "", fireworksRefused(http.StatusOK)
	}
	var ws []QuotaWindow
	add := func(name string, w window) {
		if w.UsedPercent == nil || !isAmount(*w.UsedPercent) {
			return
		}
		q := QuotaWindow{Name: name, Used: max(*w.UsedPercent, 0), Aside: true}
		if !w.EndTime.IsZero() {
			q.ResetsAt = &w.EndTime
			if !w.StartTime.IsZero() && w.EndTime.After(w.StartTime) {
				q.Span = w.EndTime.Sub(w.StartTime)
			}
		}
		if name == "" {
			q.Name = quotaDurationName(int64(q.Span.Round(time.Minute) / time.Second))
		}
		ws = append(ws, q)
	}
	add("", r.RollingWindow)
	add("Month", r.Monthly)
	return ws, r.OverageStatus, nil
}
