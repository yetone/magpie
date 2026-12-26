package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// alertWorld is check-ins of made-up plugins at a held clock, and the app
// looking at them.
type alertWorld struct {
	t      *testing.T
	now    time.Time
	ps     []pluginCheckinProvider
	answer map[string]WorkBuddyCheckin // by "provider|user"
	asks   int
	app    checkinAlerts
}

// newAlertWorld has an account for each "provider|user" of accts, each
// provider's check-in switched on, every answer a failure.
func newAlertWorld(t *testing.T, accts ...string) *alertWorld {
	t.Helper()
	claudeHome(t)
	w := &alertWorld{t: t, now: time.Date(2026, 11, 5, 4, 0, 0, 0, time.UTC), answer: map[string]WorkBuddyCheckin{}} // 12:00 Beijing
	on := map[string]bool{}
	at := map[string]int{}
	for _, k := range accts {
		id, user, _ := strings.Cut(k, "|")
		i, ok := at[id]
		if !ok {
			i = len(w.ps)
			at[id], on[id] = i, true
			w.ps = append(w.ps, pluginCheckinProvider{ID: id, Name: strings.ToUpper(id)})
		}
		w.answer[k] = WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "the system is busy"}
		w.ps[i].accounts = append(w.ps[i].accounts, pluginCheckinAcct{User: user, On: true, key: k, card: id, do: func(context.Context) WorkBuddyCheckin {
			w.asks++
			return w.answer[k]
		}})
	}
	w.set(func(s *settings.Settings) { s.PluginCheckins = on })
	was := pluginCheckinProviders
	pluginCheckinProviders = func() []pluginCheckinProvider { return w.ps }
	t.Cleanup(func() { pluginCheckinProviders = was })
	return w
}

func (w *alertWorld) set(f func(*settings.Settings)) {
	w.t.Helper()
	s := settings.Load()
	f(&s)
	if err := settings.Save(s); err != nil {
		w.t.Fatal(err)
	}
}

// ask runs every check-in after d, by the daily loop or by a press.
func (w *alertWorld) ask(d time.Duration, press bool) {
	w.now = w.now.Add(d)
	for _, p := range w.ps {
		p.checkiner(func() time.Time { return w.now }).checkinNow(context.Background(), press)
	}
}

// fail has the loop ask n times, half an hour and a minute apart.
func (w *alertWorld) fail(n int) {
	for range n {
		w.ask(31*time.Minute, false)
	}
}

// looks is what the app tells in the next looks, a notification a look.
func (w *alertWorld) looks(n int) (out [][]CheckinAlert) {
	for range n {
		w.now = w.now.Add(signInAlertEvery)
		if as := w.app.look(w.now); len(as) > 0 {
			out = append(out, as)
		}
	}
	return out
}

func (w *alertWorld) nothing(why string) {
	w.t.Helper()
	if got := w.looks(8); len(got) != 0 {
		w.t.Fatalf("%s: told %+v", why, got)
	}
}

func (w *alertWorld) one(why string) []CheckinAlert {
	w.t.Helper()
	got := w.looks(8)
	if len(got) != 1 {
		w.t.Fatalf("%s: %d notifications, want 1: %+v", why, len(got), got)
	}
	return got[0]
}

// A failed check-in is told of once magpie's own tries haven't helped: not
// at the first failure or the second, at the third in a row. An answer no
// try changes is told at once.
func TestCheckinAlertAfterItsTries(t *testing.T) {
	w := newAlertWorld(t, "acme|ann")
	w.fail(1)
	w.nothing("one failure")
	w.fail(1)
	w.nothing("two failures")
	w.fail(1)
	got := w.one("three failures")
	if a := got[0]; len(got) != 1 || a.Provider != "acme" || a.Name != "ACME" || a.Account != "" || a.Outcome != CheckinFailed || a.Reason != "the system is busy" || !a.Plugin {
		t.Fatalf("told %+v", got)
	}

	// a check-in that went through in between starts the count again
	w = newAlertWorld(t, "acme|ann")
	w.fail(2)
	failed := w.answer["acme|ann"]
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinDone}
	w.fail(1)
	w.answer["acme|ann"] = failed
	w.ask(24*time.Hour, false)
	w.fail(1)
	w.nothing("two failures since the last answer that was none")
	w.fail(1)
	w.one("three failures since")

	// across the day's turn it is one run
	w = newAlertWorld(t, "acme|ann")
	w.fail(2)
	w.ask(20*time.Hour, false)
	w.one("a third failure the day after")

	for name, r := range map[string]WorkBuddyCheckin{
		"captcha": {Outcome: CheckinCaptcha, Msg: "slide the puzzle"},
		"own-app": {Outcome: CheckinOwnApp},
		"action":  {Outcome: CheckinActionRequired, Msg: "accept the new terms"},
		"held past the day": {Outcome: CheckinFailed, Msg: "too many requests",
			ValidUntil: time.Date(2026, 11, 5, 18, 0, 0, 0, time.UTC)}, // 02:00 Beijing the next day
	} {
		t.Run(name, func(t *testing.T) {
			w := newAlertWorld(t, "acme|ann")
			w.answer["acme|ann"] = r
			w.fail(1)
			if got := w.one("the first answer"); got[0].Outcome != r.Outcome {
				t.Fatalf("told %+v", got)
			}
		})
	}
	// one held to a time the same day is tried again then
	w = newAlertWorld(t, "acme|ann")
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, ValidUntil: w.now.Add(4 * time.Hour)}
	w.fail(1)
	w.nothing("held to later that day")
}

// A press shows its answer to who pressed, so it is neither told of nor
// counted.
func TestCheckinAlertNotOfAPress(t *testing.T) {
	w := newAlertWorld(t, "acme|ann")
	for range 5 {
		w.ask(31*time.Minute, true)
	}
	w.nothing("five presses")
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinCaptcha}
	w.ask(31*time.Minute, true)
	w.nothing("a press asked for a captcha")
	// the loop's own is
	w.ask(24*time.Hour, false)
	w.one("the loop asked for one")

	w = newAlertWorld(t, "acme|ann")
	w.fail(2)
	w.ask(31*time.Minute, true)
	w.nothing("two of the loop's and a press")
	w.fail(1)
	w.one("the loop's third")
}

// What isn't a failure of magpie's check-ins is not told: the day's credits
// in already, an account that has none to claim, a computer that was
// offline, and an account, its check-in or its provider the user turned
// off.
func TestCheckinAlertLeavesOut(t *testing.T) {
	for name, r := range map[string]WorkBuddyCheckin{
		"in already":   {Outcome: CheckinDone},
		"claimed":      {Outcome: CheckinClaimed},
		"no campaign":  {Outcome: CheckinInactive},
		"not eligible": {Outcome: CheckinIneligible, Msg: "not a member"},
		"offline":      {Outcome: CheckinFailed, Offline: true, Msg: "dial tcp: no such host"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newAlertWorld(t, "acme|ann")
			w.answer["acme|ann"] = r
			w.fail(6)
			w.nothing(name)
			if w.asks == 0 {
				t.Fatal("never asked")
			}
		})
	}
	// offline after failures it was told nothing of: still nothing
	w := newAlertWorld(t, "acme|ann")
	w.fail(2)
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, Offline: true}
	w.fail(4)
	w.nothing("two failures, then offline")
	// nor do the tries that never reached the vendor count
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "busy"}
	w.fail(1)
	w.one("the third answered failure")
	w = newAlertWorld(t, "acme|ann")
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, Offline: true}
	w.fail(4)
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "busy"}
	w.fail(2)
	w.nothing("offline, then two failures")
	// failed three times, offline before the app looked: the next answer
	w = newAlertWorld(t, "acme|ann")
	w.fail(3)
	w.answer["acme|ann"] = WorkBuddyCheckin{Outcome: CheckinFailed, Offline: true}
	w.fail(1)
	w.nothing("three failures, then offline")

	for name, off := range map[string]func(*alertWorld){
		"the vendor's check-in off": func(w *alertWorld) {
			w.set(func(s *settings.Settings) { s.PluginCheckins = map[string]bool{"acme": false} })
		},
		"the account's check-in off": func(w *alertWorld) {
			w.set(func(s *settings.Settings) { s.CheckinOff = []string{"acme|ann"} })
		},
		"the account not in use": func(w *alertWorld) { w.ps[0].accounts[0].On = false },
		"the account removed":    func(w *alertWorld) { w.ps[0].accounts = nil },
		"the provider off": func(w *alertWorld) {
			writeFile(w.t, Path(), map[string]any{"providers": []Provider{{ID: "acme", Off: true}}})
			Changed()
		},
		"the provider removed": func(w *alertWorld) {
			writeFile(w.t, Path(), map[string]any{"providers": []Provider{{ID: "acme", Hidden: true}}})
			Changed()
		},
		"an answer of days ago": func(w *alertWorld) { w.now = w.now.Add(3 * 24 * time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newAlertWorld(t, "acme|ann", "acme|bob", "other|cy")
			w.answer["acme|bob"], w.answer["other|cy"] = WorkBuddyCheckin{Outcome: CheckinDone}, WorkBuddyCheckin{Outcome: CheckinDone}
			w.fail(3)
			off(w)
			w.nothing(name)
		})
	}
}

// An account that has to be signed in again is told of by the sign-in
// alert, not by its check-in's as well.
func TestCheckinAlertNotOfASignedOutAccount(t *testing.T) {
	// told says whether user's failed check-in at provider id is told
	told := func(t *testing.T, id, user string) bool {
		t.Helper()
		forgetAccountCaches()
		key := id + "|1"
		was := pluginCheckinProviders
		t.Cleanup(func() { pluginCheckinProviders = was })
		pluginCheckinProviders = func() []pluginCheckinProvider {
			return []pluginCheckinProvider{{ID: id, Name: "Acme", accounts: []pluginCheckinAcct{{User: user, On: true, key: key, card: id}}}}
		}
		s := settings.Load()
		s.PluginCheckins = map[string]bool{id: true}
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		writeFile(t, pluginCheckinPath(), map[string]WorkBuddyCheckin{key: {Day: wbCheckinDay(now), At: now, Outcome: CheckinFailed, Fails: 3, Msg: "refused"}})
		var app checkinAlerts
		app.look(now)
		return len(app.look(now.Add(signInAlertEvery))) == 1
	}
	for _, lapsed := range []string{claudeAuthLapse, ""} {
		// a sign-in magpie keeps itself: runs without Bun
		t.Run("kept/lapsed="+lapsed, func(t *testing.T) {
			_, side := claudeAuthFixture(t, lapsed)
			if got, want := told(t, "claude", side.User), lapsed == ""; got != want {
				t.Fatalf("told %v, want %v", got, want)
			}
		})
		t.Run("plugin/lapsed="+lapsed, func(t *testing.T) {
			ctx, _, _ := timedWorld(t, "workbuddy", nil)
			k, err := plugin.Import(ctx, "workbuddy", map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": "13800138000", "uid": "u"})
			if err != nil {
				t.Fatal(err)
			}
			saveLogins(t, savedLogin{Agent: "plugin:workbuddy", User: "13800138000", Home: k, On: true, Lapsed: lapsed})
			if got, want := told(t, "workbuddy", "13800138000"), lapsed == ""; got != want {
				t.Fatalf("told %v, want %v", got, want)
			}
		})
	}
}

// An account told of isn't again until a check-in of it has worked, by a
// restarted magpie either.
func TestCheckinAlertOncePerRun(t *testing.T) {
	w := newAlertWorld(t, "acme|ann")
	ann := "acme|ann"
	failed := w.answer[ann]
	w.fail(3)
	w.one("the third failure")
	w.fail(6)
	w.nothing("the same run of failures")
	w.app = checkinAlerts{}
	w.nothing("after a restart")
	w.ask(24*time.Hour, false)
	w.fail(5)
	w.nothing("the day after")

	// the user checks in by hand in the vendor's app: that isn't magpie's
	// working
	w.answer[ann] = WorkBuddyCheckin{Outcome: CheckinDone}
	w.fail(1)
	w.nothing("in already")
	w.answer[ann] = failed
	w.ask(24*time.Hour, false)
	w.fail(3)
	w.nothing("failing again after the user's own")

	w.answer[ann] = WorkBuddyCheckin{Outcome: CheckinClaimed, Credit: 10}
	w.fail(1)
	w.nothing("claimed")
	w.answer[ann] = failed
	w.ask(24*time.Hour, false)
	w.fail(2)
	w.one("a new run of failures")

	// worked and failed again while the app wasn't running
	w.answer[ann] = WorkBuddyCheckin{Outcome: CheckinClaimed, Credit: 10}
	w.ask(24*time.Hour, false)
	w.answer[ann] = failed
	w.ask(24*time.Hour, false)
	w.fail(2)
	w.one("a new run after one the app didn't see end")
}

// Turned off in Settings nothing is told, nor while settings.json can't be
// read; turned on again, an account still failing is.
func TestCheckinAlertTurnedOff(t *testing.T) {
	w := newAlertWorld(t, "acme|ann")
	w.set(func(s *settings.Settings) { s.CheckinAlertOff = true })
	w.fail(3)
	w.nothing("turned off")
	w.set(func(s *settings.Settings) { s.CheckinAlertOff = false })
	good, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings.Path(), []byte(`{"checkinAlertOff": tr`), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(lastgood.Bak(settings.Path()))
	if _, err := settings.SharedChecked(); err == nil {
		t.Fatal("the cut settings.json was read")
	}
	w.nothing("settings unreadable")
	if err := os.WriteFile(settings.Path(), good, 0o600); err != nil {
		t.Fatal(err)
	}
	w.one("turned on again")
}

// Marks, or a check-in file, that can't be read are unknown: nothing is
// told twice and no mark is lost.
func TestCheckinAlertUnreadable(t *testing.T) {
	for _, bad := range []string{`{"plugin-checkin.json|acme|ann": {"at"`, "null", "[]", ""} {
		w := newAlertWorld(t, "acme|ann")
		w.fail(3)
		if err := os.WriteFile(checkinAlertPath(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		w.nothing("marks " + bad)
		if b, _ := os.ReadFile(checkinAlertPath()); string(b) != bad {
			t.Fatalf("marks %q written over with %q", bad, b)
		}
	}

	w := newAlertWorld(t, "acme|ann")
	w.fail(3)
	w.one("told")
	kept, _ := os.ReadFile(pluginCheckinPath())
	os.WriteFile(pluginCheckinPath(), kept[:len(kept)/2], 0o600)
	w.now = w.now.Add(alertKeep + 24*time.Hour)
	w.nothing("a check-in file cut short")
	os.WriteFile(pluginCheckinPath(), kept, 0o600)
	w.fail(3)
	w.nothing("the file back, the account still failing")
}

// The accounts that fail in one round make one notification, though they
// come due one after another.
func TestCheckinAlertsOfARoundAreOne(t *testing.T) {
	w := newAlertWorld(t, "acme|ann@example.com", "acme|bob", "other|cy")
	w.fail(2)
	// each provider answers later than the one before
	w.now = w.now.Add(31 * time.Minute)
	clock := func() time.Time { return w.now }
	w.ps[0].checkiner(clock).checkinNow(context.Background(), false)
	if got := w.looks(1); len(got) != 0 {
		t.Fatalf("told before the round was over: %+v", got)
	}
	w.ps[1].checkiner(clock).checkinNow(context.Background(), false)
	got := w.one("a round of three")
	var names []string
	for _, a := range got {
		names = append(names, a.Name+"/"+a.Account)
	}
	if s := strings.Join(names, " "); s != "ACME/a…@example.com ACME/bob OTHER/" {
		t.Fatalf("told of %s", s)
	}

	// a new one at every look doesn't hold them for good
	var many []string
	for i := range 12 {
		many = append(many, fmt.Sprintf("p%d|u", i))
	}
	w = newAlertWorld(t, many...)
	w.fail(2)
	w.now = w.now.Add(31 * time.Minute)
	for i := range many {
		w.ps[i].checkiner(func() time.Time { return w.now }).checkinNow(context.Background(), false)
		if got := w.looks(1); len(got) > 0 {
			if waited := time.Duration(i) * signInAlertEvery; waited > checkinGather {
				t.Fatalf("held %v", waited)
			}
			return
		}
	}
	t.Fatal("held for good")
}

// Two magpies looking at once tell of an account once between them.
func TestCheckinAlertLockedAcrossMagpies(t *testing.T) {
	w := newAlertWorld(t, "acme|ann")
	w.fail(3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	told := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var app checkinAlerts
			app.look(w.now)
			n := len(app.look(w.now.Add(signInAlertEvery)))
			mu.Lock()
			told += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if told != 1 {
		t.Fatalf("told %d times", told)
	}
}

// An account is named by the name the user gave it, as it is, else with an
// e-mail address or a phone number shortened, and only where its provider
// has another.
func TestCheckinAlertAccount(t *testing.T) {
	claudeHome(t)
	writeFile(t, Path(), map[string]any{"providers": []map[string]any{
		{"id": "acme", "accountNames": map[string]string{"13800138000": "13900139000 (work)"}},
		{"id": "workbuddy", "accountNames": map[string]string{"13700137000": "home"}},
	}})
	Changed()
	for _, c := range []struct{ by, id, user, want string }{
		{"plugin:acme", "acme", "13800138000", "13900139000 (work)"},
		{"plugin:acme", "acme", "13812345678", "138…78"},
		{"plugin:acme", "acme", "+86 138 1234 5678", "138…78"},
		{"plugin:acme", "acme", "138****5678", "138****5678"},
		{"plugin:acme", "acme", "+1 (415) 555-1234", "141…34"},
		{"plugin:acme", "acme", "someone.long@mail.example.com", "s…@mail.example.com"},
		{"plugin:acme", "acme", "王小明@example.cn", "王…@example.cn"},
		{"plugin:acme", "acme", "someone@example.com · Team", "s…@example.com · Team"},
		{"plugin:acme", "acme", "bob", "bob"},
		{"plugin:workbuddy", "workbuddy", "13700137000", "home"},
		{"plugin:workbuddy", "workbuddy", "13800138000", "138…00"},
		{"plugin:workbuddy", "workbuddy", "13800138000 · Team", "138…00 · Team"},
		{"plugin:workbuddy-ai", "workbuddy-ai", "13800138000", "138…00"},
		{"", "workbuddy", "Wang", ""},
		{"plugin:workbuddy-ai", "workbuddy-ai", "ann@example.com", ""},
		{"relay:acme", "acme", Mask("sk-abcdefghijklmnop"), ""},
		{"relay:acme", "acme", Mask("sk-abc"), ""},
		{"relay:acme", "acme", "main key", "main key"},
	} {
		if got := checkinAccount(c.by, c.id, c.user); got != c.want {
			t.Errorf("%s of %s: %q, want %q", c.user, c.by, got, c.want)
		}
	}

	// the alert itself, one account and two
	w := newAlertWorld(t, "acme|13812345678", "other|13812345678", "other|x@example.com")
	w.fail(3)
	got := w.one("three")
	b, _ := json.Marshal([]string{got[0].Account, got[1].Account, got[2].Account})
	if string(b) != `["","138…78","x…@example.com"]` {
		t.Fatalf("accounts %s", b)
	}
}

// A reason leaves this computer: its first line, with no reply as it came,
// address, key, e-mail address or phone number, then cut.
func TestCheckinReason(t *testing.T) {
	key := "sk-proj-" + strings.Repeat("Ab3dE9", 9)
	long := strings.Repeat("the vendor is busy ", 4) // 76 letters: the key is across the cut
	for _, c := range []struct{ name, msg, want string }{
		{"plain", "当前参与用户太多，请稍后再试", "当前参与用户太多，请稍后再试"},
		{"a code", "[10001] 系统繁忙", "[10001] 系统繁忙"},
		{"the first line", "  the system is busy\r\n  at handler (index.mjs:120)", "the system is busy"},
		{"JSON", `{"code":401,"message":"token expired","uid":"13812345678"}`, ""},
		{"JSON on lines", "{\n  \"code\": 401\n}", ""},
		{"JSON in the text", `HTTP 400: {"error":{"message":"bad"}}`, "HTTP 400"},
		{"JSON quoted", `answered [{\"code\":1}]`, "answered"},
		{"HTML", "<!DOCTYPE html><html><head><title>502</title>", ""},
		{"HTML in the text", "502 Bad Gateway: <html><body>nginx</body></html>", "502 Bad Gateway"},
		{"an address", `Post "https://api.example.com/v1/checkin?key=` + key + `&u=1": bad gateway`, "Post: bad gateway"},
		{"an address with a user", "GET https://ann:hunter22@example.com/x failed", "GET failed"},
		{"an address in Chinese", "签到失败，请到https://example.com/a?token=abc123，重新登录", "签到失败，请到，重新登录"},
		{"a path with a key", "POST /v1/checkin?api_key=abcdef0123 answered 500", "POST answered 500"},
		{"a host", "no answer from api.example.com:8443/v1 or www.example.cn", "no answer from or"},
		{"an IP address", "refused by 10.0.0.7:3128 and [fe80::1]:443", "refused by and"},
		{"an app and a file", "open WorkBuddy.app; auth.json is empty", "open WorkBuddy.app; auth.json is empty"},
		{"an e-mail address", "someone.long@example.com has no plan", "s…@example.com has no plan"},
		{"a phone number", "账号13812345678今天不能签到", "账号138…78今天不能签到"},
		{"a phone number apart", "+86 138-1234-5678 is locked since 2026-12-26 10:00:01", "138…78 is locked since 2026-12-26 10:00:01"},
		{"a phone number after a code", "code 40001 13812345678", "code 40001 138…78"},
		{"nothing said", " : ", ""},
	} {
		if got := checkinReason(c.msg); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	for name, msg := range map[string]string{
		"a key":                "the key " + key + " is not valid",
		"a key across the cut": long + key + " is not valid",
		"a bearer token":       long + "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
	} {
		got := checkinReason(msg)
		for _, part := range []string{"sk-pr", "Ab3dE9", "eyJ"} {
			if strings.Contains(got, part) {
				t.Errorf("%s: %q holds %q", name, got, part)
			}
		}
		if got == "" {
			t.Errorf("%s: nothing left", name)
		}
	}
	// a phone number and an address across the cut
	for _, tail := range []string{"13812345678 is locked", "someone.long@example.com is locked"} {
		got := checkinReason(strings.Repeat("x", 92) + " " + tail)
		if strings.Contains(got, "1381") || strings.Contains(got, "som") {
			t.Errorf("%q cut to %q", tail, got)
		}
	}
	if got := checkinReason(strings.Repeat("签", 300)); len([]rune(got)) != checkinReasonMost || !strings.HasSuffix(got, "签…") {
		t.Errorf("cut to %d letters", len([]rune(got)))
	}
}

// WorkBuddy accounts the user gave no name are told apart by their phone
// numbers, cut, and in the log by their sign-ins' numbers alone.
func TestCheckinAlertTellsWorkBuddyAccountsApart(t *testing.T) {
	ctx, _, _ := timedWorld(t, "workbuddy", nil)
	var ls []savedLogin
	var accts []pluginCheckinAcct
	recs := map[string]WorkBuddyCheckin{}
	now := time.Now()
	for i, phone := range []string{"13800138000", "13800145600", "13912345678"} {
		k, err := plugin.Import(ctx, "workbuddy", map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": phone, "uid": fmt.Sprintf("u%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		ls = append(ls, savedLogin{Agent: "plugin:workbuddy", User: phone, Home: k, On: true})
		accts = append(accts, pluginCheckinAcct{User: phone, On: true, key: k, card: "workbuddy"})
		recs[k] = WorkBuddyCheckin{Day: wbCheckinDay(now), At: now, Outcome: CheckinFailed, Fails: 3, Msg: "busy"}
	}
	saveLogins(t, ls...)
	forgetAccountCaches()
	was := pluginCheckinProviders
	t.Cleanup(func() { pluginCheckinProviders = was })
	pluginCheckinProviders = func() []pluginCheckinProvider {
		return []pluginCheckinProvider{{ID: "workbuddy", Name: "WorkBuddy", accounts: accts}}
	}
	s := settings.Load()
	s.PluginCheckins = map[string]bool{"workbuddy": true}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	writeFile(t, pluginCheckinPath(), recs)
	var app checkinAlerts
	app.look(now)
	got := app.look(now.Add(signInAlertEvery))
	var names []string
	for _, a := range got {
		names = append(names, a.Account)
		line := a.logged()
		if n := workBuddyLoginNumber("workbuddy", a.User); n == "" || !strings.HasSuffix(line, " sign-in "+n) || strings.Contains(line, a.User[:3]+"…") || strings.Contains(line, a.User) {
			t.Errorf("the line: %q", line)
		}
	}
	if want := []string{"138…000", "138…600", "139…78"}; !slices.Equal(names, want) {
		t.Fatalf("named %q, want %q", names, want)
	}
}

// The log names no account: a user hands its lines to others.
func TestCheckinAlertLogNamesNoOne(t *testing.T) {
	a := CheckinAlert{Provider: "workbuddy", Name: "WorkBuddy", User: "13800138000", Account: "home", Outcome: CheckinFailed, Reason: "x"}
	if got := a.logged(); got != "check-in alert: failed WorkBuddy" {
		t.Fatalf("the line: %q", got)
	}
	a.num = "a07cc137"
	if got := a.logged(); got != "check-in alert: failed WorkBuddy sign-in a07cc137" {
		t.Fatalf("the line: %q", got)
	}
}
