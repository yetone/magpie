package provider

// A custom provider's quota groups: the allowances its vendor keeps
// apart under one key, which the user names and magpie reads beside the
// balance (FrankYa25198244 on X: a month's total, and the overseas
// models' share of it). Each is a window on the provider's card, with
// its used, limit and share, kept in quota history and told by the usage
// alert like any other window. A group set as statistics only is Aside:
// it never holds the key. One that isn't holds the key, for the models
// it counts when it names some (the overseas ones, while the others are
// still served), for every model when it names none.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// QuotaGroup is one allowance a provider's quota groups name.
type QuotaGroup struct {
	Name string `json:"name"`
	// URL is where it is asked, as the Balance URL is, with Method (""
	// or GET, POST); "" reads the Balance URL's reply.
	URL    string `json:"url,omitempty"`
	Method string `json:"method,omitempty"`
	// Used and Limit are balance fields (readBalanceOne): a path into
	// the reply or a sum of them; a sign before Used ("$", "¥") is the
	// unit. Used ending in "%" is its share (0.25 as 25%), which needs
	// no Limit. Limit is a field, or a number typed as it is.
	Used  string `json:"used"`
	Limit string `json:"limit,omitempty"`
	// Reset is the path to when it starts again, a time as a balance
	// field's "@" part reads one; Period is how long it runs (day, week,
	// month), which places the reset at the period's next start where
	// the reply tells none.
	Reset  string `json:"reset,omitempty"`
	Period string `json:"period,omitempty"`
	// RunsOut is how much of what is left is lost unspent at RunsOutAt,
	// apart from the reset, in Limit's unit: a balance field, as Used is.
	// RunsOutAt is the path to when, read as Reset is; a path through a
	// list takes the soonest time still ahead (Meepo268, #10383: credits
	// that come in batches, each lost on its own day). Read into the
	// window's RunsOut and RunsOutAt, as a plugin account's are.
	RunsOut   string `json:"runsOut,omitempty"`
	RunsOutAt string `json:"runsOutAt,omitempty"`
	// Models are the only models it counts, by id; none is every model.
	Models []string `json:"models,omitempty"`
	// StatsOnly: shown and kept, never holding the key when used up.
	StatsOnly bool `json:"statsOnly,omitempty"`
	// Alert is the share, in percent, it is told of at; 0 follows the
	// usage alert set in Settings.
	Alert int `json:"alert,omitempty"`
}

// QuotaGroupsMax is how many groups a provider keeps.
const QuotaGroupsMax = 12

// quotaGroupPeriods are the periods a group runs for.
var quotaGroupPeriods = map[string]time.Duration{
	"day":   24 * time.Hour,
	"week":  7 * 24 * time.Hour,
	"month": 30 * 24 * time.Hour,
}

// NormalQuotaGroups is gs as a provider keeps them (normalQuotaGroups),
// for a check of the form's before they are saved.
func NormalQuotaGroups(gs []QuotaGroup) []QuotaGroup { return normalQuotaGroups(gs) }

// normalQuotaGroups is gs trimmed: a group with no name or no used left
// out, a name kept once, an unknown method or period dropped, the alert
// within 1 to 100.
func normalQuotaGroups(gs []QuotaGroup) []QuotaGroup {
	var out []QuotaGroup
	seen := map[string]bool{}
	for _, g := range gs {
		g.Name = strings.TrimSpace(g.Name)
		g.Used = strings.TrimSpace(g.Used)
		g.Limit = strings.TrimSpace(g.Limit)
		g.URL = strings.TrimSpace(g.URL)
		g.Reset = strings.TrimSpace(g.Reset)
		g.RunsOut = strings.TrimSpace(g.RunsOut)
		g.RunsOutAt = strings.TrimSpace(g.RunsOutAt)
		if g.Name == "" || g.Used == "" || seen[strings.ToLower(g.Name)] {
			continue
		}
		seen[strings.ToLower(g.Name)] = true
		if m, err := balanceMethodOf(g.Method); err != nil || m == http.MethodGet {
			g.Method = ""
		} else {
			g.Method = m
		}
		g.Period = strings.ToLower(strings.TrimSpace(g.Period))
		if _, ok := quotaGroupPeriods[g.Period]; !ok {
			g.Period = ""
		}
		var models []string
		for _, m := range g.Models {
			if m = strings.TrimSpace(m); m != "" && !slices.Contains(models, m) {
				models = append(models, m)
			}
		}
		g.Models = models
		g.Alert = min(max(g.Alert, 0), 100)
		out = append(out, g)
		if len(out) == QuotaGroupsMax {
			break
		}
	}
	return out
}

func cloneQuotaGroups(gs []QuotaGroup) []QuotaGroup {
	if gs == nil {
		return nil
	}
	out := slices.Clone(gs)
	for i := range out {
		out[i].Models = slices.Clone(out[i].Models)
	}
	return out
}

// hasQuotaGroups says p's card reads quota groups.
func hasQuotaGroups(p Provider) bool {
	return len(p.QuotaGroups) > 0 && p.Account == nil && p.Key != ""
}

// blocksByGroups says one of p's quota groups holds its key when used up,
// so routing reads its windows (readsKeyWindows).
func blocksByGroups(p Provider) bool {
	if !hasQuotaGroups(p) {
		return false
	}
	return slices.ContainsFunc(p.QuotaGroups, func(g QuotaGroup) bool { return !g.StatsOnly })
}

// QuotaGroupAlerts says a provider has a quota group with an alert of its
// own, which the alerts are watched for though Settings sets none.
func QuotaGroupAlerts() bool {
	for _, p := range All() {
		if p.Off || p.Hidden || !hasQuotaGroups(p) {
			continue
		}
		if slices.ContainsFunc(p.QuotaGroups, func(g QuotaGroup) bool { return g.Alert > 0 }) {
			return true
		}
	}
	return false
}

// readQuotaGroups is p's quota groups as windows, read from seen's reply
// (what balanceReadMain was told) or each from its own URL, each URL asked
// once. One group that can't be read fails them all, by its name: a
// reading with a group left out would be taken for one with none.
func readQuotaGroups(ctx context.Context, p Provider, seen balanceSeen) ([]QuotaWindow, error) {
	ctx = p.Via(ctx)
	q, src := seen.p, seen.src
	if !seen.set {
		q = keyQueryOf(p)
		q.Headers = userIDHeader(q.Headers)
	}
	// the Balance URL's reply, asked as balanceReadMain asks it
	mainMethod := http.MethodGet
	if q.BalanceURL != "" {
		mainMethod, _ = balanceMethodOf(q.BalanceMethod)
	}
	replies := map[string][]byte{}
	if seen.body != nil {
		replies[mainMethod+" "+src.url] = seen.body
	}
	now := time.Now()
	out := make([]QuotaWindow, 0, len(p.QuotaGroups))
	for _, g := range p.QuotaGroups {
		u, method := g.URL, ""
		if u == "" {
			if seen.body == nil {
				return nil, fmt.Errorf("%s: no URL to read it from: give it one, or the provider a Balance URL", g.Name)
			}
			u, method = src.url, mainMethod
		} else {
			var err error
			if method, err = balanceMethodOf(g.Method); err != nil {
				return nil, fmt.Errorf("%s: %w", g.Name, err)
			}
		}
		b, ok := replies[method+" "+u]
		if !ok {
			// the provider's token goes only to its Balance URL's host
			gsrc := balanceSource{url: u}
			if src.token != "" && hostOf(u) == hostOf(src.url) {
				gsrc.token = src.token
			}
			var err error
			if b, err = balanceAsk(ctx, q, gsrc, u, method); err != nil {
				return nil, fmt.Errorf("%s: %w", g.Name, err)
			}
			replies[method+" "+u] = b
		}
		w, err := quotaGroupWindow(g, b, now)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g.Name, err)
		}
		out = append(out, w)
	}
	return out, nil
}

// quotaGroupWindow is g read from b, its reply, at now.
func quotaGroupWindow(g QuotaGroup, b []byte, now time.Time) (QuotaWindow, error) {
	w := QuotaWindow{Name: g.Name, Group: true, Aside: g.StatsOnly, AlertAt: g.Alert, Span: quotaGroupPeriods[g.Period]}
	used, sign, percent, err := readBalanceNumber(b, g.Used)
	if err != nil {
		return w, err
	}
	w.Unit = signUnit(sign)
	switch {
	case percent:
		w.Used = used * 100
		if g.Limit != "" {
			// a share and its whole: the amount as well
			limit, _, _, unlimited, err := readQuotaLimit(b, g.Limit)
			if err != nil {
				return w, err
			}
			if !unlimited {
				w.Limit, w.Amount = limit, used*limit
			}
		}
	case g.Limit == "":
		return w, errors.New(`no limit: give it one, or end its used with "%" for a share`)
	default:
		limit, lsign, _, unlimited, err := readQuotaLimit(b, g.Limit)
		if err != nil {
			return w, err
		}
		if w.Unit == "" {
			w.Unit = signUnit(lsign)
		}
		if unlimited {
			w.Unlimited = true
			w.Amount = used
			break
		}
		w.Amount, w.Limit, w.Used = used, limit, used/limit*100
	}
	w.Used = math.Round(min(max(w.Used, 0), 100)*100) / 100
	if g.Reset != "" {
		t, err := readBalanceClock(b, strings.TrimSuffix(g.Reset, "@"))
		if err != nil {
			return w, err
		}
		w.ResetsAt = &t
	} else if g.Period != "" {
		t := periodEnd(g.Period, now)
		w.ResetsAt = &t
	}
	if err := quotaGroupRunsOut(g, b, now, &w); err != nil {
		return w, err
	}
	if len(g.Models) > 0 {
		w.matches, w.models, w.notModels = windowMatches(g.Models, nil)
	}
	return w, nil
}

// quotaGroupRunsOut reads what of g is lost unspent, and when, into w.
// The amount is in the limit's unit, so a group with no limit can't
// weigh it. A time path that is all past or empty times (Go's zero time,
// "0001-01-01T00:00:00Z", for an account with nothing to lose) is
// nothing lost, not a failure.
func quotaGroupRunsOut(g QuotaGroup, b []byte, now time.Time, w *QuotaWindow) error {
	if g.RunsOut == "" && g.RunsOutAt == "" {
		return nil
	}
	if g.RunsOut == "" || g.RunsOutAt == "" {
		return errors.New("expiring needs both how much and when")
	}
	if w.Limit <= 0 {
		return errors.New("expiring needs the group's limit, which it is a part of")
	}
	at, ok, err := readBalanceSoonest(b, strings.TrimSuffix(g.RunsOutAt, "@"), now)
	if err != nil {
		return fmt.Errorf("expires at: %w", err)
	}
	if !ok {
		return nil
	}
	n, _, percent, err := readBalanceNumber(b, g.RunsOut)
	if err != nil {
		return fmt.Errorf("expiring: %w", err)
	}
	if percent {
		n *= w.Limit
	}
	if n <= 0 {
		return nil
	}
	w.RunsOutAt, w.RunsOut = &at, n
	return nil
}

// readBalanceSoonest is the soonest time after now at path in the reply
// b, which may go through a list ("accounts.*.expires_at"); ok is false
// when no time there is ahead. A value that isn't a time fails, as one
// path alone does; one that is missing from an item is passed over.
func readBalanceSoonest(b []byte, path string, now time.Time) (time.Time, bool, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return time.Time{}, false, errors.New("no path: where in the reply the time is")
	}
	var reply any
	if err := json.Unmarshal(b, &reply); err != nil {
		return time.Time{}, false, errors.New("the reply is not JSON")
	}
	e := &balanceExpr{src: path, reply: reply}
	vs, _, err := e.all(path)
	if err != nil {
		return time.Time{}, false, err
	}
	var soonest time.Time
	for _, v := range vs {
		if v == nil {
			continue
		}
		t, err := balanceClock(v)
		if err != nil {
			if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "0001-01-01") {
				continue
			}
			return time.Time{}, false, fmt.Errorf("%q in the reply is not a time: %w", path, err)
		}
		if t.After(now) && (soonest.IsZero() || t.Before(soonest)) {
			soonest = t
		}
	}
	return soonest, !soonest.IsZero(), nil
}

// readQuotaLimit is a group's limit: a number as typed, else a field of
// the reply. A field present as JSON null, or a value not above 0 (relays
// use both for an unlimited cap), reads as unlimited.
func readQuotaLimit(b []byte, limit string) (float64, string, bool, bool, error) {
	if n, err := strconv.ParseFloat(strings.ReplaceAll(limit, ",", ""), 64); err == nil {
		if n <= 0 {
			return 0, "", false, true, nil
		}
		return n, "", false, false, nil
	}
	if sign, ok := quotaLimitNull(b, limit); ok {
		return 0, sign, false, true, nil
	}
	n, sign, pct, err := readBalanceNumber(b, limit)
	if err != nil {
		return 0, "", false, false, fmt.Errorf("limit: %w", err)
	}
	if n <= 0 {
		return 0, sign, pct, true, nil
	}
	return n, sign, pct, false, nil
}

// quotaLimitNull reports whether limit is a field present as JSON null in
// b, ignoring the same unit signs and trailing "%" readBalanceNumber takes.
func quotaLimitNull(b []byte, limit string) (string, bool) {
	path, sign := strings.TrimSpace(limit), ""
	for _, s := range []string{"$", "¥", "€", "£"} {
		if rest, ok := strings.CutPrefix(path, s); ok {
			sign = s
			path = strings.TrimSpace(rest)
			break
		}
	}
	if rest, ok := strings.CutSuffix(path, "%"); ok {
		path = strings.TrimSpace(rest)
	}
	if path == "" {
		return "", false
	}
	var reply any
	if json.Unmarshal(b, &reply) != nil {
		return "", false
	}
	segs, err := balanceSegments(path)
	if err != nil || len(segs) == 0 {
		return "", false
	}
	vs := []any{reply}
	for _, s := range segs[:len(segs)-1] {
		if s.spreads() {
			return "", false
		}
		next := make([]any, 0, len(vs))
		for _, v := range vs {
			if v == nil {
				return "", false
			}
			next = append(next, s.step(v)...)
		}
		if len(next) != 1 {
			return "", false
		}
		vs = next
	}
	last := segs[len(segs)-1]
	if last.spreads() || last.key == "" {
		return "", false
	}
	parent, ok := vs[0].(map[string]any)
	if !ok {
		return "", false
	}
	v, ok := parent[last.key]
	return sign, ok && v == nil
}

// signUnit is the unit a balance field's sign names.
func signUnit(sign string) string {
	switch sign {
	case "$":
		return "USD"
	case "¥":
		return "CNY"
	case "€":
		return "EUR"
	case "£":
		return "GBP"
	}
	return ""
}

// periodEnd is when a period that runs by the calendar next starts after
// now, on this computer's clock: tomorrow, next Monday, the month's first.
func periodEnd(period string, now time.Time) time.Time {
	now = now.In(time.Local)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	switch period {
	case "week":
		return day.AddDate(0, 0, 7-(int(day.Weekday())+6)%7)
	case "month":
		return time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.Local)
	}
	return day.AddDate(0, 0, 1)
}
