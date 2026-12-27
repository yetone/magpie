package provider

// Usage alerts (#368): a notification when a subscription's or plan's window
// has reached the share of it the user chose, or a balance has fallen to the
// amount they chose (settings.UsageAlert, settings.BalanceAlert); and the
// reset reminder (#720), before a window renews or a reset credit runs out
// with much left unused (settings.ResetReminder). Each is
// said once: a window once each time it runs, a balance once until it is
// topped up past the amount again. What was said is kept in a file, so a
// restart doesn't say it again.

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
)

// QuotaAlert is one thing to tell the user: a window used past the share
// (Window set) or a balance at or under the amount (Balance set).
type QuotaAlert struct {
	Provider string
	Name     string // the card's name, as the Usage page shows it
	User     string // the account or key, when the provider has several
	Window   string // the window's name
	// Group: the window is a quota group, named by the user, so its name
	// is said as they typed it, never taken for a word to translate
	Group    bool
	Used     float64
	ResetsAt *time.Time
	Balance  string // the balance as the vendor tells it
	// Kind is "" for the alerts above; "renews" for a long window renewing
	// within the reminder's hours with much of it left, "expires" for
	// reset credits running out by then, Credits of them (#720); "lapses"
	// for a window's credits lost on their own day (QuotaWindow.RunsOutAt,
	// a Kiro bonus), Amount of them in Unit, by ResetsAt
	Kind    string
	Credits int
	Amount  float64
	Unit    string
}

// alertMark is what was said of one window or balance: when, and for a
// window the reset it was said before, which is how a new run of the window
// is told from the same one read again. For an account told of as signed
// out, Usable is since when it has read usable again (signInSettles).
type alertMark struct {
	At     time.Time  `json:"at"`
	Until  *time.Time `json:"until,omitempty"`
	Usable *time.Time `json:"usable,omitempty"`
}

// alertSameRun is how far apart two readings of a window's reset may be and
// still be the same run of it: Codex's is the reading's time plus the
// seconds left, and moves a little from one reading to the next.
const alertSameRun = 10 * time.Minute

// alertKeep is how long the mark of a window or balance no longer read
// (signed out, a key removed) is kept.
const alertKeep = 40 * 24 * time.Hour

// toldAside is whether a window aside from the account is still told of:
// a pool's weekly one is (#523) — using it up doesn't stop the account,
// but the week it would waste is worth knowing of — while the pools'
// 5-hour ones and the rest aren't. A quota group set as statistics only
// is told of too: the user named it to be watched.
func toldAside(w QuotaWindow) bool {
	return w.Pool != "" && w.Span == 7*24*time.Hour || w.Group
}

// dueAlerts is what the readings qs call for with a window alert at pct
// percent used (0 off) and a balance alert at bal (0 off), and the marks
// brought up to date with it. A reading that failed, or is one kept from
// before (AsOf), neither alerts nor clears: nothing new is known.
func dueAlerts(qs []SubscriptionQuota, marks map[string]alertMark, pct int, bal float64, now time.Time) []QuotaAlert {
	var out []QuotaAlert
	seen := map[string]bool{}
	for _, q := range qs {
		if q.Error != "" || q.AsOf != nil {
			for k := range marks {
				if strings.HasPrefix(k, alertPrefix(q)) {
					seen[k] = true
				}
			}
			continue
		}
		// the pools' own windows stand in for the models' drawing on them,
		// so a pool is told of once, not once per model
		for _, w := range PooledWindows(q.Windows) {
			if w.Aside && !toldAside(w) {
				continue // using it up doesn't stop the account
			}
			key := alertPrefix(q) + "w|" + w.Name + "|" + w.Model
			seen[key] = true
			resets := w.ResetsAt
			if resets == nil && w.ResetSecs > 0 {
				t := now.Add(time.Duration(w.ResetSecs) * time.Second)
				resets = &t
			}
			at := pct
			if w.AlertAt > 0 {
				at = w.AlertAt // a quota group's own (quota_groups.go)
			}
			if at <= 0 || w.Used < float64(at) {
				delete(marks, key)
				continue
			}
			if m, ok := marks[key]; ok && sameRun(m.Until, resets) {
				continue
			}
			marks[key] = alertMark{At: now, Until: resets}
			out = append(out, QuotaAlert{Provider: q.Provider, Name: q.Name, User: q.User, Window: w.Name, Group: w.Group, Used: w.Used, ResetsAt: resets})
		}
	}
	// the balances, one account's told of once however many of its keys
	// read it (FoldShared)
	cards, _ := FoldShared(qs)
	for _, q := range cards {
		if q.Balance == "" || q.Error != "" {
			continue
		}
		key := alertPrefix(q) + "b"
		seen[key] = true
		n, ok := BalanceNumber(q.Balance)
		if !ok || q.AsOf != nil {
			continue
		}
		if bal <= 0 || n > bal {
			delete(marks, key)
			continue
		}
		if _, ok := marks[key]; ok {
			continue
		}
		marks[key] = alertMark{At: now}
		out = append(out, QuotaAlert{Provider: q.Provider, Name: q.Name, User: q.User, Balance: q.Balance})
	}
	// one not read at all now is kept a while, in case it is read again
	for k, m := range marks {
		if !seen[k] && now.Sub(m.At) > alertKeep {
			delete(marks, k)
		}
	}
	return out
}

// reminderUnder is how much of a window, in percent, may be used for its
// renewal to be worth a reminder: past it, little is lost.
const reminderUnder = 85

// reminderSpan is the shortest window a renewal is reminded of: a 5-hour
// one renews too often for it to be news.
const reminderSpan = 24 * time.Hour

// dueReminders is what the readings qs call for with the reset reminder at
// lead before a renewal (0 off, #720): a window of a day or more renewing
// within lead with under reminderUnder percent of it used, and reset
// credits running out within lead — each once, by the time it renews or
// runs out, kept in marks as the alerts are. A reading that failed, or is
// one kept from before, says nothing.
func dueReminders(qs []SubscriptionQuota, marks map[string]alertMark, lead time.Duration, now time.Time) []QuotaAlert {
	if lead <= 0 {
		return nil
	}
	var out []QuotaAlert
	due := func(key string, at time.Time) bool {
		if !at.After(now) || at.Sub(now) > lead {
			return false
		}
		if m, ok := marks[key]; ok && sameRun(m.Until, &at) {
			return false
		}
		marks[key] = alertMark{At: now, Until: &at}
		return true
	}
	for _, q := range qs {
		if q.Error != "" || q.AsOf != nil {
			continue
		}
		for _, w := range PooledWindows(q.Windows) {
			if w.Aside && !toldAside(w) || w.Span < reminderSpan || w.Used >= reminderUnder {
				continue
			}
			at := w.ResetsAt
			if at == nil && w.ResetSecs > 0 {
				t := now.Add(time.Duration(w.ResetSecs) * time.Second)
				at = &t
			}
			if at == nil || !due(alertPrefix(q)+"r|"+w.Name+"|"+w.Model, *at) {
				continue
			}
			out = append(out, QuotaAlert{Provider: q.Provider, Name: q.Name, User: q.User, Window: w.Name, Group: w.Group, Used: w.Used, ResetsAt: at, Kind: "renews"})
		}
		// credits set aside that lapse on their own day, apart from any
		// reset (a Kiro bonus), with some left: what is left then is lost
		for _, w := range q.Windows {
			if !lapsesAlone(w) || !due(alertPrefix(q)+"l|"+w.Name+"|"+w.Model, *w.RunsOutAt) {
				continue
			}
			at := *w.RunsOutAt
			out = append(out, QuotaAlert{Provider: q.Provider, Name: q.Name, User: q.User, Window: w.Name, Group: w.Group, Used: w.Used, ResetsAt: &at,
				Kind: "lapses", Amount: w.RunsOut, Unit: w.Unit})
		}
		if r := q.Resets; r != nil && r.Count > 0 && r.Until != nil && due(alertPrefix(q)+"c", *r.Until) {
			at := *r.Until
			out = append(out, QuotaAlert{Provider: q.Provider, Name: q.Name, User: q.User, ResetsAt: &at, Kind: "expires", Credits: r.Count})
		}
	}
	return out
}

// lapsesAlone is whether w is credits of their own, shown beside the
// windows that are weighed (aside), that lapse on a day of their own with
// some left (RunsOutAt, RunsOut): a Kiro bonus, Cursor's free credit. A
// window that renews (a reset, a span) is the renewal reminder's, and its
// lapse is often each day's (Loomy's daily credits at midnight), as is a
// weighed pool's soonest batch (Raccoon's daily pool): reminded of, they
// would be told every day.
func lapsesAlone(w QuotaWindow) bool {
	return w.RunsOutAt != nil && w.RunsOut > 0 && w.Aside && !w.Text && w.ResetsAt == nil && w.ResetSecs <= 0 && w.Span <= 0
}

// alertPrefix begins the keys of one card's marks: its provider and account.
func alertPrefix(q SubscriptionQuota) string { return q.Provider + "|" + q.User + "|" }

// sameRun is whether a window marked as resetting at was and one read now
// resetting at now are one run of it. A window that says no reset is taken
// for the same run until its use falls under the share.
func sameRun(was, now *time.Time) bool {
	if was == nil || now == nil {
		return was == nil && now == nil
	}
	d := was.Sub(*now)
	return d < alertSameRun && d > -alertSameRun
}

var balanceNum = lazyre.New(`-?\d[\d,]*(?:\.\d+)?`)

// BalanceNumber is the amount a balance as a vendor tells it holds: "$12.34",
// "¥1,024.50", "CNY 8", "12.3k credits". A share ("45%"), or text with no
// number, is none.
func BalanceNumber(s string) (float64, bool) {
	if strings.Contains(s, "%") {
		return 0, false
	}
	loc := balanceNum.FindStringIndex(s)
	if loc == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(s[loc[0]:loc[1]], ",", ""), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	switch rest := strings.TrimSpace(s[loc[1]:]); {
	case strings.HasPrefix(rest, "k") || strings.HasPrefix(rest, "K"):
		n *= 1e3
	case strings.HasPrefix(rest, "M"):
		n *= 1e6
	}
	return n, true
}

func quotaAlertPath() string { return filepath.Join(filepath.Dir(Path()), "usage-alerts.json") }

// quotaAlertMu keeps the file to one writer in this magpie.
var quotaAlertMu sync.Mutex

func readAlertMarks(path string) map[string]alertMark {
	m := map[string]alertMark{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// checkAlerts reads what is left everywhere and says what is due, keeping
// the marks in path.
func checkAlerts(path string, qs []SubscriptionQuota, pct int, bal float64, lead time.Duration, now time.Time) []QuotaAlert {
	quotaAlertMu.Lock()
	defer quotaAlertMu.Unlock()
	marks := readAlertMarks(path)
	before, _ := json.Marshal(marks)
	out := dueAlerts(qs, marks, pct, bal, now)
	out = append(out, dueReminders(qs, marks, lead, now)...)
	if after, _ := json.Marshal(marks); string(after) != string(before) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, append(after, '\n'), 0o600)
	}
	return out
}

// quotaAlertEvery is how often the allowances are read for the alerts: the
// vendors' private endpoints limit how often they are asked, and the
// windows move slowly.
const quotaAlertEvery = 5 * time.Minute

// quotaAlertsOn is whether s has an alert set that goes by the allowances.
func quotaAlertsOn(s settings.Settings) bool {
	return s.UsageAlert > 0 || s.BalanceAlert > 0 || s.ResetReminder > 0 || QuotaGroupAlerts()
}

// WatchQuotas reads every allowance and balance while an alert is set, and
// hands send each one due, until ctx ends. wake, when it gets a value,
// has it look at once (an alert just turned on).
func WatchQuotas(ctx context.Context, wake <-chan struct{}, send func(QuotaAlert)) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
		if s := settings.Load(); quotaAlertsOn(s) {
			cx, cancel := context.WithTimeout(ctx, time.Minute)
			// what the menu bar or the background refresh read in this
			// while stands (quota_clock.go)
			qs := Quotas(ReadEvery(cx, quotaAlertEvery))
			cancel()
			lead := time.Duration(s.ResetReminder) * time.Hour
			for _, a := range checkAlerts(quotaAlertPath(), qs, s.UsageAlert, s.BalanceAlert, lead, time.Now()) {
				log.Printf("usage alert: %s %s %s %s %.0f%% %s", a.Kind, a.Name, a.User, a.Window, a.Used, a.Balance)
				send(a)
			}
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(quotaAlertEvery)
	}
}

// NearLimits is what the readings qs show now at or past the alert's share
// of a window (pct, 0 is none) or at or under its balance (bal, 0 is none),
// said or not: the daily summary's (EV_John_Liu on X), where the alerts
// themselves go once, by their marks. A reading that failed, or is one kept
// from before, says nothing.
func NearLimits(qs []SubscriptionQuota, pct int, bal float64, now time.Time) []QuotaAlert {
	return dueAlerts(qs, map[string]alertMark{}, pct, bal, now)
}
