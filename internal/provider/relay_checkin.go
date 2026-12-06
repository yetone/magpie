package provider

// A relay's own daily check-in (dsl_492 on X: 中转站每天自动签到): a New
// API relay (new-api, and the panels built on it) pays a little quota
// once a day to an account that presses 签到, through GET and POST
// /api/user/checkin. magpie presses it with the access token the user
// already gave for the account's balance (Balance URL …/api/user/self or
// …/api/usage/token, the token beside it, the user id in New-Api-User),
// as it runs its own check-ins (checkin.go): each account once a Beijing
// day while the user has it on for the provider (settings.RelayCheckins,
// off unless turned on), what came of it on the balance card.
//
// No password is kept and no login is made again: the access token
// doesn't expire as a login session does, and new-api's login asks for a
// Turnstile captcha and 2FA where the relay has them on, which only the
// user can answer. A relay whose check-in wants Turnstile answers captcha:
// the user presses it on the site. A token made with scopes needs
// wallet:write to press it (ACCESS_TOKEN_SCOPE_DENIED otherwise).
//
// What came of it is kept in relay-checkin.json by provider and new-api
// user id (relayCheckinKey).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// relayCheckinBy is the WorkBuddyCheckin.By of a relay's check-in.
func relayCheckinBy(id string) string { return "relay:" + id }

func relayCheckinPath() string { return filepath.Join(filepath.Dir(Path()), "relay-checkin.json") }

var relayCheckinMu sync.Mutex

// newAPICheckin is new-api's check-in: GET says whether it is on and
// whether the account is in today, POST presses it.
const newAPICheckin = "/api/user/checkin"

// newAPIQuotaPerDollar is new-api's quota to the dollar.
const newAPIQuotaPerDollar = 500000

// relayCheckinAcct is an account of a relay checked in: q asks as its
// balance is asked (the token, its New-Api-User), at u.
type relayCheckinAcct struct {
	User string // its balance card's name; "" for the provider's only one
	key  string
	q    Provider
	u    string
}

// relayCheckinProvider is an API-key provider whose relay can check in,
// and its accounts.
type relayCheckinProvider struct {
	ID, Name string
	accounts []relayCheckinAcct
}

// relayCheckinURL is the check-in of the new-api relay q's balance is
// asked at, "" for a balance query that isn't new-api's: the Balance URL
// the user named, else the one found at a relay added by hand.
func relayCheckinURL(q Provider) string {
	raw := strings.TrimSpace(q.BalanceURL)
	if raw == "" {
		plain := q
		plain.BalanceToken = ""
		raw = probedBalanceURL(plain)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	path := strings.TrimRight(u.Path, "/")
	for _, end := range []string{newAPIUserSelf, newAPIKeyUsage} {
		if base, ok := strings.CutSuffix(path, end); ok {
			u.Path, u.RawPath, u.RawQuery, u.Fragment = base+newAPICheckin, "", "", ""
			return u.String()
		}
	}
	return ""
}

// relayUserID is the new-api user id q sends in New-Api-User, "" for none.
func relayUserID(q Provider) string {
	for k, v := range userIDHeader(q.Headers) {
		if strings.EqualFold(k, NewAPIUserHeader) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// relayCheckinKey is a relay account's entry in relay-checkin.json and
// settings.CheckinOff: the provider and the account's new-api user id,
// else its token's fingerprint (never the token itself).
func relayCheckinKey(id string, q Provider) string {
	if u := relayUserID(q); u != "" {
		return id + "|" + u
	}
	return id + "|t" + keyID(q.BalanceToken)
}

// relayCheckinAccounts are p's accounts a check-in can press: those
// asked with an access token, at a new-api relay. A key asked with the
// key alone has none; its relay's check-in wants the account.
func relayCheckinAccounts(p Provider) []relayCheckinAcct {
	if p.Hidden || p.Off || p.Account != nil || p.Key == "" {
		return nil
	}
	type cand struct {
		q    Provider
		user string
	}
	var cs []cand
	if hasKeyBalanceAuth(p) {
		for _, j := range keyBalanceAuthJobs(p, false) {
			cs = append(cs, cand{j.p, j.user})
		}
	} else {
		cs = append(cs, cand{p, ""})
	}
	var out []relayCheckinAcct
	seen := map[string]bool{}
	for _, c := range cs {
		q := keyNotToken(c.q)
		if strings.TrimSpace(q.BalanceToken) == "" {
			continue
		}
		u := relayCheckinURL(q)
		if u == "" {
			continue
		}
		k := relayCheckinKey(p.ID, q)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, relayCheckinAcct{User: c.user, key: k, q: q, u: u})
	}
	return out
}

// relayCheckinProviders are the API-key providers whose relay can check
// in, with their accounts.
var relayCheckinProviders = func() []relayCheckinProvider {
	var out []relayCheckinProvider
	for _, p := range All() {
		if as := relayCheckinAccounts(p); len(as) > 0 {
			out = append(out, relayCheckinProvider{ID: p.ID, Name: p.Name, accounts: as})
		}
	}
	return out
}

// RelayCheckinTakes says whether p is a relay whose own daily check-in
// magpie can press: an account of it has a balance token and a New API
// balance URL, so the editor offers the check-in (dsl_492).
func RelayCheckinTakes(p Provider) bool {
	return len(relayCheckinAccounts(p)) > 0
}

// RelayCheckinOn says whether the relay provider id's accounts are checked
// in each day: off unless the user turned it on.
func RelayCheckinOn(s settings.Settings, id string) bool { return s.RelayCheckins[id] }

func (p relayCheckinProvider) checkiner(now func() time.Time) checkiner {
	return checkiner{path: relayCheckinPath(), now: now, mu: &relayCheckinMu, by: relayCheckinBy(p.ID), label: "relay " + p.ID, accounts: func() []checkinAcct {
		var out []checkinAcct
		for _, a := range p.accounts {
			a := a
			out = append(out, checkinAcct{User: a.User, On: true, key: a.key, provider: p.ID, do: func(ctx context.Context) WorkBuddyCheckin {
				ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
				return relayCheckin(a.q.Via(ctx), a.q, a.u)
			}})
		}
		return out
	}}
}

// relayCheckin presses q's check-in at u, unless it is off or the
// account is in today already, and says what came of it.
func relayCheckin(ctx context.Context, q Provider, u string) WorkBuddyCheckin {
	st, b, err := relayCheckinAsk(ctx, q, u, http.MethodGet)
	if err != nil {
		return wbCheckinFailed(err)
	}
	if r, done := relayCheckinAnswer(st, b); done {
		return r
	}
	var info struct {
		Data struct {
			Enabled bool `json:"enabled"`
			Stats   struct {
				CheckedInToday bool `json:"checked_in_today"`
			} `json:"stats"`
		} `json:"data"`
	}
	_ = json.Unmarshal(b, &info)
	if !info.Data.Enabled {
		return WorkBuddyCheckin{Outcome: CheckinInactive, Msg: "the relay's daily check-in is turned off"}
	}
	if info.Data.Stats.CheckedInToday {
		return WorkBuddyCheckin{Outcome: CheckinDone}
	}
	st, b, err = relayCheckinAsk(ctx, q, u, http.MethodPost)
	if err != nil {
		return wbCheckinFailed(err)
	}
	if r, done := relayCheckinAnswer(st, b); done {
		return r
	}
	var got struct {
		Data struct {
			QuotaAwarded float64 `json:"quota_awarded"`
		} `json:"data"`
	}
	_ = json.Unmarshal(b, &got)
	return WorkBuddyCheckin{Outcome: CheckinClaimed, Credit: math.Round(got.Data.QuotaAwarded/newAPIQuotaPerDollar*100) / 100}
}

// relayCheckinAsk asks the check-in at u with method as q's balance is
// asked: its headers (New-Api-User among them) and its access token.
func relayCheckinAsk(ctx context.Context, q Provider, u, method string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range userIDHeader(q.SentHeaders(ctx)) {
		req.Header.Set(k, withBalanceKey(v, q.Key, false))
	}
	req.Header.Set("Authorization", balanceAuthorization(strings.TrimSpace(q.BalanceToken)))
	req.Header.Set("Accept", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, nil
}

// relayCheckinAnswer is what a reply that isn't the check-in's own says,
// and whether it is one: no check-in at the relay, a refusal, a failing
// status.
func relayCheckinAnswer(status int, b []byte) (WorkBuddyCheckin, bool) {
	var r struct {
		Success *bool  `json:"success"`
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &r) != nil || r.Success == nil {
		if status == http.StatusNotFound || status < 300 {
			// a page, or an answer of some other shape: a relay that
			// isn't new-api, or one too old to check in
			return WorkBuddyCheckin{Outcome: CheckinInactive, Msg: "this relay has no daily check-in"}, true
		}
		return WorkBuddyCheckin{Outcome: CheckinFailed, Msg: http.StatusText(status)}, true
	}
	if *r.Success && status < 300 {
		return WorkBuddyCheckin{}, false
	}
	msg := strings.TrimSpace(r.Message)
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "already") || strings.Contains(msg, "已签到") || strings.Contains(msg, "已经签到"):
		return WorkBuddyCheckin{Outcome: CheckinDone}, true
	case strings.Contains(low, "turnstile") || strings.Contains(low, "captcha") || strings.Contains(msg, "人机"):
		// the relay wants its captcha answered: only on the site
		return WorkBuddyCheckin{Outcome: CheckinCaptcha, Msg: msg}, true
	case strings.Contains(low, "not enabled") || strings.Contains(msg, "未启用") || strings.Contains(msg, "未开启"):
		return WorkBuddyCheckin{Outcome: CheckinInactive, Msg: msg}, true
	case strings.Contains(low, "scope"):
		return WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "the access token can't check in: make one with the wallet:write scope, or one without scopes; the relay said: " + msg}, true
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	msg = newAPIUserHint(msg)
	if status >= 300 {
		msg = fmt.Sprintf("%d %s: %s", status, http.StatusText(status), msg)
	}
	return WorkBuddyCheckin{Outcome: CheckinFailed, Msg: msg}, true
}

// relayCheckiner checks in the relays' accounts: of those whose provider
// only says, all of them when only is nil.
type relayCheckiner struct {
	now  func() time.Time
	only func(id string) bool
}

func (c relayCheckiner) clock() time.Time { return c.now() }

func (c relayCheckiner) checkinBys() []string {
	var out []string
	for _, p := range relayCheckinProviders() {
		if c.only == nil || c.only(p.ID) {
			out = append(out, relayCheckinBy(p.ID))
		}
	}
	return out
}

func (c relayCheckiner) checkinNow(ctx context.Context, soon bool) []WorkBuddyCheckin {
	if discoveryOff() {
		return nil
	}
	var out []WorkBuddyCheckin
	for _, p := range relayCheckinProviders() {
		if c.only != nil && !c.only(p.ID) {
			continue
		}
		for _, r := range p.checkiner(c.now).checkinNow(ctx, soon) {
			r.Vendor = p.Name
			out = append(out, r)
		}
	}
	return out
}

// CheckInRelays checks the relays' accounts in for today now, those not
// in yet; with ids, only those providers'. It says how each stands.
func CheckInRelays(ctx context.Context, ids ...string) []WorkBuddyCheckin {
	c := relayCheckiner{now: time.Now}
	if len(ids) > 0 {
		c.only = func(id string) bool {
			for _, x := range ids {
				if x == id {
					return true
				}
			}
			return false
		}
	}
	return c.checkinNow(ctx, true)
}

// RelayCheckin is a relay provider that can check in, for Settings: its
// switch and how each account's last check-in went.
type RelayCheckin struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	On       bool               `json:"on"`
	Checkins []WorkBuddyCheckin `json:"checkins,omitempty"`
}

// RelayCheckins are the relay providers that can check in, each with its
// accounts' last check-ins as kept; asks nothing.
func RelayCheckins() []RelayCheckin {
	ps := relayCheckinProviders()
	if len(ps) == 0 {
		return nil
	}
	st := shownCheckins(relayCheckinPath())
	s := settings.Load()
	var out []RelayCheckin
	for _, p := range ps {
		rc := RelayCheckin{ID: p.ID, Name: p.Name, On: RelayCheckinOn(s, p.ID)}
		for _, a := range p.accounts {
			if r, ok := st[a.key]; ok {
				r.User, r.By, r.Vendor = a.User, relayCheckinBy(p.ID), p.Name
				rc.Checkins = append(rc.Checkins, r)
			}
		}
		sort.SliceStable(rc.Checkins, func(i, j int) bool { return rc.Checkins[i].User < rc.Checkins[j].User })
		out = append(out, rc)
	}
	return out
}

// relayCheckinMarks is qs with the balance cards of the relays' accounts
// checked in marked, as WithCheckins marks the built-ins': only while the
// provider's check-in is on, so a relay's card says nothing of a
// check-in the user never asked for.
func relayCheckinMarks(qs []SubscriptionQuota) []SubscriptionQuota {
	s := settings.Load()
	if len(s.RelayCheckins) == 0 {
		return qs
	}
	ps := relayCheckinProviders()
	if len(ps) == 0 {
		return qs
	}
	st := shownCheckins(relayCheckinPath())
	for _, p := range ps {
		if !RelayCheckinOn(s, p.ID) {
			continue
		}
		var on []checkinCard
		for _, a := range p.accounts {
			on = append(on, checkinCard{User: a.User, card: p.ID, key: a.key})
		}
		qs = markCheckins(qs, on, st, relayCheckinBy(p.ID))
	}
	return qs
}

// SetRelayCheckin turns provider id's daily check-in on or off.
func SetRelayCheckin(id string, on bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("no provider")
	}
	return settings.Edit(func(s *settings.Settings) error {
		m := map[string]bool{}
		for k, v := range s.RelayCheckins {
			if v && k != id {
				m[k] = true
			}
		}
		if on {
			m[id] = true
		}
		if len(m) == 0 {
			m = nil
		}
		s.RelayCheckins = m
		return nil
	})
}

// KeepRelaysCheckedIn checks the relays' accounts in each day, each
// provider's while settings say to, as KeepPluginsCheckedIn does the
// plugins'.
func KeepRelaysCheckedIn(ctx context.Context) {
	keepCheckedIn(ctx, "relay", relayLoop(time.Now), func() bool { return len(settings.Load().RelayCheckins) > 0 })
}

// relayLoop is the daily loop's checkiner: only the relays whose check-in
// the user turned on.
func relayLoop(now func() time.Time) relayCheckiner {
	return relayCheckiner{now: now, only: func(id string) bool { return RelayCheckinOn(settings.Load(), id) }}
}
