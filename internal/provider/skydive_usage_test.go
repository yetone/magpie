package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// skydiveVendor is ChatGPT on loopback, telling a Codex allowance (12% of
// 5 hours, 30% of 7 days) and a Skydive one (2 days and 14 days, lengths
// Codex has none of) apart by the source asked for.
type skydiveVendor struct {
	mu       sync.Mutex
	codex    []string // the accounts asked about, in order
	skydive  []string
	header   http.Header // of the last Skydive ask
	last     http.Header // of the last Codex one
	consumed int         // resets spent
	refresh  int         // sign-ins renewed
	answer   func(w http.ResponseWriter, account string)
	now      time.Time
}

func (v *skydiveVendor) window(secs int, used any, reset time.Duration) map[string]any {
	return map[string]any{"used_percent": used, "limit_window_seconds": secs, "reset_at": v.now.Add(reset).Unix()}
}

// tells sets what the Skydive ask is answered with.
func (v *skydiveVendor) tells(f func(w http.ResponseWriter, account string)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.answer = f
}

func (v *skydiveVendor) told(body any) {
	v.tells(func(w http.ResponseWriter, _ string) { json.NewEncoder(w).Encode(body) })
}

func (v *skydiveVendor) asks() (codex, skydive int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.codex), len(v.skydive)
}

const day = 24 * time.Hour

// spent is a Skydive answer with both windows used up.
func (v *skydiveVendor) spent() map[string]any {
	long := v.window(14*86400, 100, 9*day)
	long["is_trial"] = true
	return map[string]any{"rate_limit": map[string]any{"allowed": false, "limit_reached": true,
		"primary_window": v.window(2*86400, 100, day), "secondary_window": long}}
}

// skydiveAccounts signs Codex in (me@example.com) and saves n more ChatGPT
// accounts, Skydive on, with the clock of the readings held: tick moves it.
func skydiveAccounts(t *testing.T, n int) (v *skydiveVendor, users []string, tick func(time.Duration)) {
	t.Helper()
	users = codexAccounts(t, n)
	v = &skydiveVendor{now: time.Now()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		account, answer := r.Header.Get("chatgpt-account-id"), v.answer
		skydive := r.URL.Path == usagePath && r.URL.Query().Get("source") == "skydive"
		switch {
		case skydive:
			v.skydive, v.header = append(v.skydive, account), r.Header.Clone()
		case r.URL.Path == usagePath:
			v.codex, v.last = append(v.codex, account), r.Header.Clone()
		case strings.HasSuffix(r.URL.Path, "/consume"):
			v.consumed++
		case r.URL.Path == "/oauth/token":
			v.refresh++
		}
		v.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case skydive:
			answer(w, account)
		case r.URL.Path == usagePath:
			json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "account_id": account,
				"rate_limit": map[string]any{"allowed": true, "limit_reached": false,
					"primary_window": v.window(18000, 12, time.Hour), "secondary_window": v.window(7*86400, 30, 3*day)},
				"rate_limit_reset_credits": map[string]any{"available_count": 1}})
		case r.URL.Path == resetCreditsPath:
			json.NewEncoder(w).Encode(map[string]any{"available_count": 1, "credits": []any{map[string]any{"id": "c1",
				"status": "available", "expires_at": v.now.Add(20 * day).UTC().Format(time.RFC3339)}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	codexListedAt(t, srv.URL)
	oldTok := codexTokenURL
	codexTokenURL = srv.URL + "/oauth/token"
	resetUsed(t)
	resetRevoked()
	var mu sync.Mutex
	now := v.now
	loginNow = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	forget := func() { skydiveLeft.Lock(); skydiveLeft.m = nil; skydiveLeft.Unlock() }
	forget()
	t.Cleanup(func() {
		endReadsOut(t, "before the clock goes back")
		loginNow, codexTokenURL = time.Now, oldTok
		forget()
	})
	setSkydive(t, func(s *settings.Settings) { s.Skydive = true })
	v.told(v.spent())
	return v, users, func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
}

func setSkydive(t *testing.T, f func(s *settings.Settings)) {
	t.Helper()
	s := settings.Load()
	f(&s)
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

const me = "me@example.com"

// left is SkydiveLeft of one account, read to its end.
func left(t *testing.T, ctx context.Context, user string) SkydiveUsage {
	t.Helper()
	out, reading := SkydiveLeft(ctx, []string{user})
	if len(out) != 1 || reading || out[0].User != user {
		t.Fatalf("SkydiveLeft(%s) = %+v, reading %v", user, out, reading)
	}
	return out[0]
}

func usedOf(u SkydiveUsage) (out []string) {
	for _, w := range u.Windows {
		s := w.Name + " ?"
		if w.Used != nil {
			s = fmt.Sprintf("%s %v", w.Name, *w.Used)
		}
		if w.Trial {
			s += " trial"
		}
		out = append(out, s)
	}
	return out
}

// The Skydive allowance is asked for as the Codex one is, naming its
// source, after that one was read and no more often.
func TestSkydiveLeftReadAfterCodexs(t *testing.T) {
	v, users, tick := skydiveAccounts(t, 2)
	ctx := t.Context()
	if u := left(t, ctx, me); !u.Unknown || len(u.Windows) != 0 || u.ReadAt != nil {
		t.Fatalf("nothing read yet: %+v", u)
	}
	if _, n := v.asks(); n != 0 {
		t.Fatal("asked before Codex's was read")
	}
	LoginUsage(ctx, "codex")
	if c, n := v.asks(); c != 3 || n != 0 {
		t.Fatalf("reading Codex's asked %d and %d", c, n)
	}

	// the accounts shown, no other
	u := left(t, ctx, me)
	if got := usedOf(u); u.Unknown || !slices.Equal(got, []string{"2 days 100", "14 days 100 trial"}) {
		t.Fatalf("read %v, unknown %v", got, u.Unknown)
	}
	if u.ReadAt == nil || !u.ReadAt.Equal(v.now) {
		t.Fatalf("read at %v", u.ReadAt)
	}
	for i, in := range []time.Duration{day, 9 * day} {
		if at := u.Windows[i].ResetsAt; at == nil || at.Unix() != v.now.Add(in).Unix() {
			t.Fatalf("window %d resets at %v", i, at)
		}
	}
	if !slices.Equal(v.skydive, []string{"acct-1"}) {
		t.Fatalf("asked about %v", v.skydive)
	}
	want := v.last.Clone()
	want.Set("OAI-App-Brand", "chatgpt")
	want.Set("x-openai-codex-pricing-chooser", "1")
	want.Set("Chatgpt-Account-Id", "acct-1")
	for k := range want {
		if k != "Authorization" && v.header.Get(k) != want.Get(k) {
			t.Errorf("%s: %q, want %q", k, v.header.Get(k), want.Get(k))
		}
	}
	for k := range v.header {
		if want.Get(k) == "" {
			t.Errorf("%s is more than Codex's read sends", k)
		}
	}

	// asked again, however long after: from what is kept, Codex's not
	// having been read since
	for range 3 {
		tick(10 * time.Minute)
		left(t, ctx, me)
	}
	if _, n := v.asks(); n != 1 {
		t.Fatalf("asked %d times after one Codex read", n)
	}
	// Codex's read again: once more, and not twice within the minute when
	// the readings in between are a timer's
	noteCodexRead(ctx, me, nil)
	left(t, ctx, me)
	for range 3 {
		tick(10 * time.Second)
		noteCodexRead(ctx, me, nil)
		left(t, ctx, me)
	}
	if _, n := v.asks(); n != 2 {
		t.Fatalf("asked %d times, want 2", n)
	}
	// one the user asked for lets it out at once
	noteCodexRead(Asked(ctx), me, nil)
	left(t, ctx, me)
	left(t, ctx, me)
	if _, n := v.asks(); n != 3 {
		t.Fatalf("asked %d times, want 3", n)
	}

	// several at once, an account magpie hasn't is left out
	out, _ := SkydiveLeft(ctx, append(slices.Clone(users), "nobody@example.com"))
	if len(out) != 3 || out[0].User != me {
		t.Fatalf("told %+v", out)
	}
	if _, n := v.asks(); n != 5 {
		t.Fatalf("asked %d times, want 5", n)
	}
}

// With Skydive off, as it is until the user turns it on, reading the
// allowances sends what it always did, and nothing is told.
func TestSkydiveLeftOffAsksNothing(t *testing.T) {
	for name, off := range map[string]func(t *testing.T){
		"off":               func(t *testing.T) { setSkydive(t, func(s *settings.Settings) { s.Skydive = false }) },
		"sign-ins not read": func(t *testing.T) { setSkydive(t, func(s *settings.Settings) { s.NoAccountDiscovery = true }) },
		"ChatGPT switched off": func(t *testing.T) {
			writeFile(t, Path(), map[string]any{"providers": []any{map[string]any{"id": "codex", "off": true}}})
		},
		"ChatGPT removed": func(t *testing.T) {
			writeFile(t, Path(), map[string]any{"providers": []any{map[string]any{"id": "codex", "hidden": true}}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			v, users, tick := skydiveAccounts(t, 1)
			LoginUsage(t.Context(), "codex") // read while on
			off(t)
			for range 3 {
				if out, reading := SkydiveLeft(Asked(t.Context()), users); out != nil || reading {
					t.Fatalf("told %+v", out)
				}
				tick(2 * time.Minute)
				LoginUsage(t.Context(), "codex")
			}
			if _, n := v.asks(); n != 0 {
				t.Fatalf("asked %d times", n)
			}
		})
	}
}

// Turned off while the read waits its turn, it isn't made.
func TestSkydiveLeftTurnedOffWhileItWaits(t *testing.T) {
	v, _, _ := skydiveAccounts(t, 0)
	LoginUsage(t.Context(), "codex")
	var free []func()
	for range usageReadsAtOnce {
		_, release, _ := takeUsageSlot(t.Context(), Login{Agent: "codex"})
		free = append(free, release)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	out, reading := SkydiveLeft(ctx, []string{me})
	if !reading || len(out) != 1 || !out[0].Unknown {
		t.Fatalf("while it waits: %+v, reading %v", out, reading)
	}
	setSkydive(t, func(s *settings.Settings) { s.Skydive = false })
	for _, f := range free {
		f()
	}
	endReadsOut(t, "the read let go")
	if _, n := v.asks(); n != 0 {
		t.Fatal("asked with Skydive off")
	}
}

// Allowances read only when asked, or a page showing what was read last:
// nothing is asked for but after a Codex read the user asked for just now.
func TestSkydiveLeftHeldBack(t *testing.T) {
	v, _, tick := skydiveAccounts(t, 0)
	want := func(what string, n int) {
		t.Helper()
		if _, got := v.asks(); got != n {
			t.Fatalf("%s: asked %d times, want %d", what, got, n)
		}
	}
	ctx := t.Context()
	noteCodexRead(ctx, me, nil)
	left(t, LeftUnread(ctx), me)
	want("the page kept", 0)
	setSkydive(t, func(s *settings.Settings) { s.QuotaReads = "asked" })
	left(t, ctx, me)
	want("only when asked", 0)
	// one let out for an account turned away is nobody's ask
	noteCodexRead(unheld(ctx), me, nil)
	left(t, ctx, me)
	left(t, LeftUnread(ctx), me)
	want("a refused account's read", 0)

	LoginUsage(Asked(ctx), "codex")
	left(t, ctx, me)
	want("after the user's own", 1)
	tick(2 * time.Minute)
	RefreshUsage(ctx, "codex", me)
	left(t, LeftUnread(ctx), me)
	want("after the user's refresh, the page kept", 2)
	noteCodexRead(Asked(ctx), me, nil)
	tick(2 * time.Minute)
	left(t, ctx, me)
	want("long after the user's own", 2)
}

// What ChatGPT didn't say is unknown: never 0% used, nor what was read
// before. And it says nothing of the account's Codex reading or sign-in.
func TestSkydiveLeftUnknown(t *testing.T) {
	status := func(code int) func(w http.ResponseWriter, _ string) {
		return func(w http.ResponseWriter, _ string) {
			w.WriteHeader(code)
			fmt.Fprint(w, `{"detail":{"code":"token_invalidated","message":"signed out"}}`)
		}
	}
	text := func(s string) func(w http.ResponseWriter, _ string) {
		return func(w http.ResponseWriter, _ string) { fmt.Fprint(w, s) }
	}
	at := time.Now().Add(time.Hour).Unix()
	one := func(w string) func(w http.ResponseWriter, _ string) {
		return text(`{"rate_limit":{"primary_window":` + w + `}}`)
	}
	for _, c := range []struct {
		name    string
		answer  func(w http.ResponseWriter, _ string)
		windows []string
	}{
		{"401", status(401), nil},
		{"403", status(403), nil},
		{"404", status(404), nil},
		{"500", status(500), nil},
		{"no answer", func(w http.ResponseWriter, _ string) { panic(http.ErrAbortHandler) }, nil},
		{"not JSON", text(`<html>`), nil},
		{"half an answer", text(`{"rate_limit":{"primary_window":{"used_per`), nil},
		{"nothing", text(`{}`), nil},
		{"null limit", text(`{"rate_limit":null}`), nil},
		{"null windows", text(`{"rate_limit":{"primary_window":null,"secondary_window":null}}`), nil},
		{"no share", one(fmt.Sprintf(`{"limit_window_seconds":604800,"reset_at":%d}`, at)), []string{"7 days ?"}},
		{"null share", one(`{"limit_window_seconds":604800,"used_percent":null}`), []string{"7 days ?"}},
		{"a word", one(`{"limit_window_seconds":604800,"used_percent":"none"}`), []string{"7 days ?"}},
		{"under 0", one(`{"limit_window_seconds":604800,"used_percent":-1}`), []string{"7 days ?"}},
		{"over 100", one(`{"limit_window_seconds":604800,"used_percent":100.5}`), []string{"7 days ?"}},
		{"over already", one(fmt.Sprintf(`{"limit_window_seconds":604800,"used_percent":40,"reset_at":%d}`, at-7200)), []string{"7 days ?"}},
		{"not a window", one(`"soon"`), []string{"Allowance ?"}},
		{"one of two", text(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000},"secondary_window":{"limit_window_seconds":604800,"used_percent":0}}}`), []string{"5 hours ?", "7 days 0"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, _, _ := skydiveAccounts(t, 0)
			ctx := t.Context()
			LoginUsage(ctx, "codex")
			left(t, ctx, me)
			v.tells(c.answer)
			noteCodexRead(Asked(ctx), me, nil)
			u := left(t, ctx, me)
			if got := usedOf(u); !slices.Equal(got, c.windows) || u.Unknown != (len(c.windows) == 0) {
				t.Fatalf("read %v, unknown %v; want %v", got, u.Unknown, c.windows)
			}
			if _, n := v.asks(); n != 2 && c.name != "no answer" {
				t.Fatalf("asked %d times", n)
			}

			q := LoginUsage(ctx, "codex")[me]
			if q.Error != "" || q.ReadError != "" || q.AsOf != nil || len(q.Windows) != 2 || q.Windows[0].Used != 12 {
				t.Errorf("Codex's own reading: %+v", q)
			}
			if SignInMarked(&Account{Agent: "codex", User: me}) || v.refresh != 0 {
				t.Errorf("the sign-in was judged by it (renewed %d times)", v.refresh)
			}
			for _, l := range Logins("codex") {
				if l.Lapsed != "" {
					t.Errorf("%s: %s", l.User, l.Lapsed)
				}
			}
			if b, err := json.Marshal(u); err != nil || strings.Contains(string(b), "signed out") {
				t.Errorf("told as %s, %v", b, err)
			}
		})
	}
}

// A window read before starts again at its reset: what it holds then is
// unknown till it is read again.
func TestSkydiveLeftPastItsReset(t *testing.T) {
	_, _, tick := skydiveAccounts(t, 0)
	LoginUsage(t.Context(), "codex")
	left(t, t.Context(), me)
	tick(day + time.Second)
	u := left(t, t.Context(), me)
	if got := usedOf(u); !slices.Equal(got, []string{"2 days ?", "14 days 100 trial"}) || u.Windows[0].ResetsAt != nil {
		t.Fatalf("past the first's reset: %v, %v", got, u.Windows[0].ResetsAt)
	}
}

// ChatGPT's word to wait is kept to, whoever asks.
func TestSkydiveLeftWaitsAsTold(t *testing.T) {
	v, _, tick := skydiveAccounts(t, 0)
	v.tells(func(w http.ResponseWriter, _ string) { w.Header().Set("Retry-After", "600"); w.WriteHeader(429) })
	for i, want := range []int{1, 1, 2} {
		noteCodexRead(Asked(t.Context()), me, nil)
		if u := left(t, t.Context(), me); !u.Unknown {
			t.Fatalf("told %+v", u)
		}
		if _, n := v.asks(); n != want {
			t.Fatalf("round %d: asked %d times, want %d", i, n, want)
		}
		tick(6 * time.Minute)
	}
}

// An answer about another account is refused, whether it names it by
// account or by user.
func TestSkydiveLeftOfAnotherAccount(t *testing.T) {
	v, _, _ := skydiveAccounts(t, 0)
	mine := fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_user_id": "user-me"}})
	for _, c := range []struct {
		tok, account, user string
		ok                 bool
	}{
		{mine, "acct-1", "user-me", true},
		{mine, "acct-1", "", true},
		{mine, "", "", true},
		{mine, "user-me", "user-me", true},
		{mine, "acct-2", "user-me", false},
		{mine, "acct-2", "", false},
		{mine, "user-you", "user-you", false},
		{fakeJWT(map[string]any{}), "user-me", "user-me", false}, // can't be told
	} {
		if got := (skydiveAnswer{AccountID: c.account, UserID: c.user}).isOf(c.tok, "acct-1"); got != c.ok {
			t.Errorf("account %q, user %q: %v, want %v", c.account, c.user, got, c.ok)
		}
	}
	LoginUsage(t.Context(), "codex")
	a := v.spent()
	a["account_id"] = "acct-2"
	v.told(a)
	if u := left(t, t.Context(), me); !u.Unknown {
		t.Fatalf("told %+v", u)
	}
}

// The account's Codex windows over again are what a backend that knows no
// such source answers with: they aren't told as Skydive's.
func TestSkydiveLeftNotCodexsOverAgain(t *testing.T) {
	v, _, _ := skydiveAccounts(t, 0)
	LoginUsage(t.Context(), "codex")
	limit := map[string]any{"primary_window": v.window(18000, 12, time.Hour), "secondary_window": v.window(7*86400, 30, 3*day)}
	v.told(map[string]any{"rate_limit": limit})
	if u := left(t, t.Context(), me); !u.Unknown {
		t.Fatalf("told %+v", u)
	}
	// one of them different: its own
	limit["secondary_window"] = v.window(7*86400, 31, 3*day)
	LoginUsage(Asked(t.Context()), "codex")
	noteCodexRead(Asked(t.Context()), me, LoginUsage(t.Context(), "codex")[me].Windows)
	if got := usedOf(left(t, t.Context(), me)); !slices.Equal(got, []string{"5 hours 12", "7 days 31"}) {
		t.Fatalf("told %v", got)
	}
}

// A reset too far off to be one is left out, and nothing of it breaks the
// answer (a year past 9999 can't be written as JSON).
func TestSkydiveWindowOddReset(t *testing.T) {
	now := time.Now()
	for _, at := range []float64{float64(now.UnixMilli()), math.MaxInt64, 0, -5} {
		w := skydiveWindow(json.RawMessage(fmt.Sprintf(`{"used_percent":7,"reset_at":%f}`, at)), now)
		if w.ResetsAt != nil || w.Used == nil || *w.Used != 7 {
			t.Errorf("reset_at %f: %+v", at, w)
		}
	}
	w := skydiveWindow(json.RawMessage(`{"used_percent":7,"reset_after_seconds":60}`), now)
	if w.ResetsAt == nil || w.ResetsAt.Sub(now) != time.Minute {
		t.Errorf("told by seconds: %+v", w)
	}
}

// A Skydive allowance used up decides nothing: each of what goes by an
// account's allowance has it as it is without.
func TestSkydiveLeftDecidesNothing(t *testing.T) {
	v, _, tick := skydiveAccounts(t, 1)
	ctx, now := t.Context(), time.Now()
	for _, u := range []string{me, "plus000@example.com"} {
		if err := SetLoginOn("codex", u, true); err != nil {
			t.Fatal(err)
		}
	}
	LoginUsage(ctx, "codex")
	if got := usedOf(left(t, ctx, me)); !slices.Equal(got, []string{"2 days 100", "14 days 100 trial"}) {
		t.Fatalf("read %v", got)
	}
	// Codex's read again with Skydive's known
	was, _ := v.asks()
	tick(2 * time.Minute)
	LoginUsage(Asked(ctx), "codex")
	if n, _ := v.asks(); n != was+2 {
		t.Fatalf("Codex's was read %d times more, want 2", n-was)
	}
	q := LoginUsage(ctx, "codex")[me]
	has := func(t *testing.T, where string, b []byte) {
		t.Helper()
		for _, s := range []string{"2 days", "14 days", "skydive", "Skydive"} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s has %q: %s", where, s, b)
			}
		}
	}
	asJSON := func(t *testing.T, v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("routing", func(t *testing.T) {
		a, ok := Allowances("codex")[me]
		if used, _ := a.For("gpt-6-sol", now); !ok || used != 30 {
			t.Errorf("%v used, want Codex's 30 (%v)", used, ok)
		}
		if a.WeekUsedUp(now) || a.CapHeld("gpt-6-sol", WindowCaps{All: 50}, now) != nil {
			t.Error("the account is held")
		}
	})
	t.Run("caps", func(t *testing.T) {
		if capReached(q, WindowCaps{All: 50}, now) || capNear(q, WindowCaps{All: 50}, 5, now) {
			t.Error("the cap is reached")
		}
	})
	t.Run("switch", func(t *testing.T) {
		if UsedUp(q, now) || usedPast(q, 50, now) || roomLeft(q, 100, WindowCaps{}, now) != 70 {
			t.Errorf("taken for used up, room %v", roomLeft(q, 100, WindowCaps{}, now))
		}
		if to, err := SwitchWhenSpent(ctx, "codex"); to != "" || err != nil {
			t.Errorf("signed in to %q, %v", to, err)
		}
	})
	t.Run("hold", func(t *testing.T) {
		if CodexUsedUp(ctx) || CodexUsedUpKnown() {
			t.Error("the account is held")
		}
	})
	t.Run("alerts", func(t *testing.T) {
		if got := dueAlerts([]SubscriptionQuota{q}, map[string]alertMark{}, 80, 0, now); len(got) != 0 {
			t.Errorf("told %+v", got)
		}
		if got := NearLimits([]SubscriptionQuota{q}, 80, 0, now); len(got) != 0 {
			t.Errorf("the summary has %+v", got)
		}
	})
	t.Run("resets", func(t *testing.T) {
		if err := SetCodexAutoReset(me, true); err != nil {
			t.Fatal(err)
		}
		if weekUsedUp(q.Windows, now) != nil {
			t.Error("the week is used up")
		}
		if out, err := AutoUseCodexReset(ctx, me); err != nil || out.Code != "" || v.consumed != 0 {
			t.Errorf("spent a reset: %+v, %v, %d", out, err, v.consumed)
		}
	})
	t.Run("cards", func(t *testing.T) {
		has(t, "the cards", asJSON(t, Quotas(ctx)))
		// what a Skydive session's own pause goes by (skydive/live)
		has(t, "the account's reading", asJSON(t, LoginUsage(ctx, "codex")))
		has(t, "the report", asJSON(t, QuotaReport(ctx, now)))
	})
	t.Run("peers", func(t *testing.T) {
		cards := PeerCards(now)
		if len(cards) == 0 {
			t.Fatal("no card")
		}
		has(t, "another magpie", asJSON(t, cards))
	})
	t.Run("disk", func(t *testing.T) {
		FlushQuotaHistory()
		n := 0
		for _, p := range []string{lastQuotasPath(), quotaHistPath()} {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Errorf("%s: %v", p, err)
				continue
			}
			if strings.Contains(string(b), "7 days") {
				n++
			}
			has(t, p, b)
		}
		if n != 2 {
			t.Errorf("Codex's week is in %d of the two", n)
		}
	})
}
