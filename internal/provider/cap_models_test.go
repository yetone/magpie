package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// capRelay is a provider that lists models of its own, two of them as a
// team shares them: one that is to stop at the cap, one that goes on.
func capRelay(t *testing.T) Provider {
	t.Helper()
	isolate(t)
	return lists(t, "relay", "", "gpt-6.3-astra", "gpt-6.3-astra-mini", "GLM-6", "bar:latest", "m:high")
}

// qzcn2 on X: a team shares one ChatGPT Pro, and at 80% of the week the big
// model alone should stop. Every kind of cap follows the account's one
// list: a model on it is held as by any cap, and says it is the model's
// (Some); any other goes on as if there were no cap; and asked of no model
// the account isn't at its cap. With no list all is as it was.
func TestCapStopsChosenModelsOnly(t *testing.T) {
	p := capRelay(t)
	forgetPaces(t)
	now := time.Now()
	five, week := now.Add(3*time.Hour), now.Add(4*24*time.Hour)
	al := paceAllowance([]QuotaWindow{
		{Name: "5 hours", Used: 20, Span: 5 * time.Hour, ResetsAt: &five}, // 40% gone by
		{Name: "7 days", Used: 85, Span: 7 * 24 * time.Hour, ResetsAt: &week, Amount: 850, Limit: 1000, Unit: "credits"},
	}, now)
	const listed, other = "gpt-6.3-astra", "gpt-6.3-astra-mini"
	for _, c := range []struct {
		name string
		caps WindowCaps
		pace bool
	}{
		{"the account's", WindowCaps{All: 80}, false},
		{"one window's", WindowCaps{Windows: map[string]int{"7 days": 80}}, false},
		{"one window's, with a decimal", WindowCaps{Windows: map[string]int{"7 days": 81}, Permille: map[string]int{"7 days": 805}}, false},
		{"an amount", WindowCaps{Amounts: map[string]float64{"7 days": 800}}, false},
		{"keep pace", WindowCaps{Paces: map[string]bool{"7 days": true}}, true},
	} {
		for _, m := range []string{listed, other, ""} {
			h := al.CapHeld(m, p.CapsOn(c.caps, m), now)
			if h == nil || h.Some || h.Pace != c.pace {
				t.Errorf("%s cap, no list, %q: %+v, want held for every model", c.name, m, h)
			}
		}
		c.caps.Models = []string{listed}
		h := al.CapHeld(listed, p.CapsOn(c.caps, listed), now)
		if h == nil || !h.Some || h.Pace != c.pace || h.Used != 85 || h.Back.IsZero() {
			t.Errorf("%s cap, the model on its list: %+v", c.name, h)
		}
		for _, m := range []string{other, "GLM-6", ""} {
			if h := al.CapHeld(m, p.CapsOn(c.caps, m), now); h != nil {
				t.Errorf("%s cap, %q isn't on its list: held %+v", c.name, m, h)
			}
			// one that wasn't resolved for a model holds none by mistake
			if h := al.CapHeld(m, c.caps, now); h != nil {
				t.Errorf("%s cap as it is kept, %q: held %+v", c.name, m, h)
			}
		}
	}
}

// Near its cap an account takes one turn at a time and is read again for
// each: for a model on the list, not for the ones that go on past it.
func TestNearCapOfChosenModels(t *testing.T) {
	p := capRelay(t)
	now := time.Now()
	week := now.Add(4 * 24 * time.Hour)
	ws := []QuotaWindow{{Name: "7 days", Used: 79, Span: 7 * 24 * time.Hour, ResetsAt: &week}}
	al, q := allowanceOf(ws, now), SubscriptionQuota{Windows: ws}
	caps := WindowCaps{All: 80}
	near := func(m string) bool { return al.NearCap(m, p.CapsOn(caps, m), 2, now) }
	if !near("gpt-6.3-astra") || !near("GLM-6") || !capNear(q, caps, 2, now) {
		t.Fatal("not near a cap on every model")
	}
	caps.Models = []string{"gpt-6.3-astra"}
	if !near("gpt-6.3-astra") {
		t.Error("a listed model isn't near the cap")
	}
	if near("GLM-6") || near("") || capNear(q, caps, 2, now) {
		t.Error("near a cap that doesn't stop it")
	}
	// caps nobody asked CapsOn of are the account's as a whole
	if al.NearCap("gpt-6.3-astra", caps, 2, now) {
		t.Error("a list not asked of the model is near for it")
	}
	ws[0].Used = 90
	if capReached(q, caps, now) {
		t.Error("the account as a whole is at a cap that stops one model")
	}
	if room := roomLeft(q, 90, caps, now); room != roomLeft(q, 90, WindowCaps{}, now) {
		t.Errorf("room %v, want as with no cap", room)
	}
	caps.Models = nil
	if !capReached(q, caps, now) {
		t.Error("a cap on every model isn't reached")
	}
}

// What isn't the user's usage cap holds every model, on the list or not:
// credits or extra usage the account is set not to spend, and a cap on a
// Claude account's extra usage, which is money.
func TestCapListLoosensNoCredits(t *testing.T) {
	p := capRelay(t)
	now := time.Now()
	al := allowanceOf(claudeRead(100, 30, 25, now), now)
	for _, c := range []struct {
		name string
		caps WindowCaps
	}{
		{"extra usage off", WindowCaps{Credits: true}},
		{"a share of its extra usage", WindowCaps{Windows: map[string]int{"usage credits": 40}}},
		{"an amount of its extra usage", WindowCaps{Amounts: map[string]float64{"usage credits": 20}}},
	} {
		c.caps.Models = []string{"gpt-6.3-astra"}
		for _, m := range []string{"gpt-6.3-astra", "GLM-6"} {
			h := al.CapHeld(m, p.CapsOn(c.caps, m), now)
			if h == nil || !h.Credits || h.Some {
				t.Errorf("%s, %s: %+v, want held at the plan for every model", c.name, m, h)
			}
		}
		if !al.extraCapped("", c.caps, now).Credits {
			t.Errorf("%s: extra usage not held for the account", c.name)
		}
	}
	// its own cap beside it stops the listed model alone
	caps := WindowCaps{All: 25, Credits: true, Models: []string{"gpt-6.3-astra"}}
	al = allowanceOf(claudeRead(60, 30, 0, now), now)
	if h := al.CapHeld("gpt-6.3-astra", p.CapsOn(caps, "gpt-6.3-astra"), now); h == nil || h.Credits || !h.Some {
		t.Errorf("the listed model at 60%% of 25%%: %+v", h)
	}
	if h := al.CapHeld("GLM-6", p.CapsOn(caps, "GLM-6"), now); h != nil {
		t.Errorf("a model not on the list at 60%%: %+v", h)
	}
}

// Held by the account's own cap and by the cap on its extra usage at once,
// the others of the account don't go on: the hold says it isn't the listed
// model's alone. With the extra usage under its cap, or the plan not used
// up yet, so that none of it would be spent, it is.
func TestCapListBesideExtraUsageCap(t *testing.T) {
	p := capRelay(t)
	now := time.Now()
	share := WindowCaps{All: 25, Windows: map[string]int{"usage credits": 40}}
	amount := WindowCaps{All: 25, Amounts: map[string]float64{"usage credits": 20}}
	for _, c := range []struct {
		name  string
		caps  WindowCaps
		plan  float64 // of its 5 hours
		spent float64 // of 50
		some  bool
	}{
		{"share past, plan used up", share, 100, 30, false},
		{"share past, plan left", share, 60, 30, true},
		{"share under, plan used up", share, 100, 10, true},
		{"amount past, plan used up", amount, 100, 30, false},
		{"amount past, plan left", amount, 60, 30, true},
		{"amount under, plan used up", amount, 100, 10, true},
	} {
		c.caps.Models = []string{"gpt-6.3-astra"}
		al := allowanceOf(claudeRead(c.plan, 20, c.spent, now), now)
		h := al.CapHeld("gpt-6.3-astra", p.CapsOn(c.caps, "gpt-6.3-astra"), now)
		if h == nil || h.Some != c.some {
			t.Errorf("%s: the listed model %+v, want Some %v", c.name, h, c.some)
		}
		if h := al.CapHeld("GLM-6", p.CapsOn(c.caps, "GLM-6"), now); (h == nil) != c.some {
			t.Errorf("%s: a model not on the list %+v, want it to go on %v", c.name, h, c.some)
		}
	}
}

// The list is said, and offered, only with a cap it goes by.
func TestStopsSome(t *testing.T) {
	list := []string{"gpt-6.3-astra"}
	for _, c := range []struct {
		name string
		caps WindowCaps
		want bool
	}{
		{"no cap", WindowCaps{Models: list}, false},
		{"no list", WindowCaps{All: 80}, false},
		{"the account's", WindowCaps{All: 80, Models: list}, true},
		{"a window's", WindowCaps{Windows: map[string]int{"weekly": 50}, Models: list}, true},
		{"an amount", WindowCaps{Amounts: map[string]float64{"weekly": 50}, Models: list}, true},
		{"a pace", WindowCaps{Paces: map[string]bool{"weekly": true}, Models: list}, true},
		{"the extra usage's share", WindowCaps{Windows: map[string]int{"usage credits": 40}, Models: list}, false},
		{"the extra usage's amount", WindowCaps{Amounts: map[string]float64{"usage credits": 20}, Models: list}, false},
		{"the extra usage's pace", WindowCaps{Paces: map[string]bool{"usage credits": true}, Models: list}, false},
		{"both", WindowCaps{Windows: map[string]int{"usage credits": 40, "weekly": 50}, Models: list}, true},
		{"credits left unspent", WindowCaps{Credits: true, Models: list}, false},
	} {
		if got := c.caps.StopsSome(); got != c.want {
			t.Errorf("%s: StopsSome %v, want %v", c.name, got, c.want)
		}
	}
	// asked, it leaves the caps as they were
	w := WindowCaps{Windows: map[string]int{"usage credits": 40}, Models: list}
	if w.StopsSome(); w.Windows["usage credits"] != 40 {
		t.Errorf("the caps were changed: %+v", w)
	}
}

// The list names a model as the provider lists it, and a request may write
// it any way magpie knows it by: in any case, at a level, fast, with Claude
// Code's 1M mark, on an account, or by the vendor's id for one the user
// gave an id of their own. A model whose own name ends as a level does, or
// that only starts alike, is another.
func TestCapListKnowsTheModel(t *testing.T) {
	p := capRelay(t)
	if _, _, err := SetModelID("relay/GLM-6", "cheap"); err != nil {
		t.Fatal(err)
	}
	p = found(t, "relay")
	for _, c := range []struct {
		list, asked string
		want        bool
	}{
		{"gpt-6.3-astra", "gpt-6.3-astra", true},
		{"gpt-6.3-astra", "GPT-6.3-Astra", true},
		{"GPT-6.3-ASTRA", "gpt-6.3-astra", true},
		{"gpt-6.3-astra", "gpt-6.3-astra:high", true},
		{"gpt-6.3-astra", "gpt-6.3-astra:high:fast", true},
		{"gpt-6.3-astra", "gpt-6.3-astra:fast", true},
		{"gpt-6.3-astra", "gpt-6.3-astra[1m]", true},
		{"gpt-6.3-astra", "gpt-6.3-astra:high#me@example.com", true},
		{"gpt-6.3-astra", "models/gpt-6.3-astra", true},
		{"gpt-6.3-astra", " gpt-6.3-astra ", true},
		{"gpt-6.3-astra", "gpt-6.3-astra-mini", false},
		{"gpt-6.3-astra", "gpt-6.3", false},
		{"gpt-6.3-astra", "", false},
		{"cheap", "GLM-6", true},
		{"glm-6", "cheap", true},
		{"bar:latest", "bar", true},
		{"m:high", "m:high", true},
		{"m:high", "m:low", false},
		{"m:high", "m", false},
		{"gone-model", "gone-model", true}, // no longer listed: by its id
		{"gone-model", "gpt-6.3-astra", false},
	} {
		if got := p.capStops([]string{"other", c.list}, c.asked); got != c.want {
			t.Errorf("a cap on %q, asked for %q: %v", c.list, c.asked, got)
		}
	}
}

// The list is set, kept and dropped apart from the caps: every cap set
// after it follows it, a cap lifted leaves it for the next one, the user's
// own words become the ids the provider lists, and none is every model.
func TestSetAccountCapModels(t *testing.T) {
	capRelay(t)
	// a list with no cap to follow it is refused where a cap is
	if err := SetAccountCapModels("relay", "k", []string{"GLM-6"}); err == nil {
		t.Error("taken for a key with no windows to cap")
	}
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1", "M2"}, Key: "go-a", KeyName: "A", Keys: []KeyAccount{{Name: "B", Key: "go-b"}}}); err != nil {
		t.Fatal(err)
	}
	a := KeyID("go-a")
	if err := SetAccountCapModels("go", "nobody", []string{"m1"}); err == nil {
		t.Error("taken for a key it hasn't")
	}
	if err := SetAccountCapModels("go", "A", []string{"m2", " go/m1 ", "M2:high", "gone", "", "gone"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"M2", "m1", "gone"}
	if ms, err := CapModelsOf("go", "A"); err != nil || !slices.Equal(ms, want) {
		t.Fatalf("kept as %q, %v", ms, err)
	}
	if err := SetAccountCap("go", "A", 80); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowPace("go", "A", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("go", a); !slices.Equal(c.Models, want) || c.All != 80 || !c.Paced("5 hours") {
		t.Fatalf("the caps: %+v", c)
	}
	if c := AccountCapsOf("go", KeyID("go-b")); c.Models != nil {
		t.Fatalf("B's: %+v", c)
	}
	// an id the user gives a model goes with it, and the key's new value
	// keeps the list, as it does the caps
	if _, _, err := SetModelID("go/M2", "big"); err != nil {
		t.Fatal(err)
	}
	if ms, _ := CapModelsOf("go", "A"); !slices.Equal(ms, []string{"big", "m1", "gone"}) {
		t.Fatalf("after the model's id changed: %q", ms)
	}
	_, now, err := ReplaceKey("go", a, "go-a2")
	if err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("go", now); len(c.Models) != 3 || c.All != 80 || AccountCapsOf("go", a).Models != nil {
		t.Fatalf("after its key was replaced: %+v", c)
	}
	// a copy's list is its own
	p := found(t, "go")
	p.clone().AccountCapModels[now][0] = "x"
	if p.AccountCapModels[now][0] != "big" {
		t.Error("a copy's list is the provider's own")
	}
	// lifted, the cap leaves the list for the next one; none is every model
	if err := SetAccountCap("go", "A", 0); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("go", now); c.All != 0 || len(c.Models) != 3 {
		t.Fatalf("the cap lifted: %+v", c)
	}
	if err := SetAccountCapModels("go", "A", nil); err != nil {
		t.Fatal(err)
	}
	if p := found(t, "go"); p.AccountCapModels != nil {
		t.Fatalf("none, kept as %v", p.AccountCapModels)
	}
	if !slices.Contains(settingFields, "AccountCapModels") {
		t.Error("not one of the settings a computer can keep to itself")
	}
	// the key removed takes its list with it, as its caps
	if err := SetAccountCapModels("go", "A", []string{"m1"}); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("go", "A", 70); err != nil {
		t.Fatal(err)
	}
	if err := RemoveKey("go", now); err != nil {
		t.Fatal(err)
	}
	if p := found(t, "go"); (p.AccountCaps[now] != 0) != (len(p.AccountCapModels[now]) != 0) {
		t.Errorf("the key gone: caps %v, their models %v", p.AccountCaps, p.AccountCapModels)
	}
}

// A key held for the models its cap stops isn't held as a whole: KeyCapHeld
// says so for the one asked, and KeyCapStops which are held, for the
// Providers page.
func TestKeyCapStopsChosenModels(t *testing.T) {
	isolate(t)
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1", "m2", "m3"}, Key: "go-a"}); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("go", KeyID("go-a"), 80); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	used, known := 85.0, true
	read := func(Provider) (Allowance, bool) {
		return Allowance{{Name: "5 hours", Used: used, Resets: now.Add(time.Hour), Span: 5 * time.Hour}}, known
	}
	at := func() (Provider, KeyAccount) {
		p := found(t, "go")
		k, ok := p.KeyAccountOf(KeyID("go-a"))
		if !ok {
			t.Fatal("no such key")
		}
		return p, k
	}
	p, k := at()
	if h, ms := p.KeyCapStops(k, now, read); h != nil || ms != nil {
		t.Fatalf("a cap on every model said as on some: %+v %q", h, ms)
	}
	if p.KeyCapHeld(k, "", now, read) == nil {
		t.Fatal("the key at its cap isn't held")
	}
	if err := SetAccountCapModels("go", KeyID("go-a"), []string{"m1", "gone"}); err != nil {
		t.Fatal(err)
	}
	p, k = at()
	if h := p.KeyCapHeld(k, "m1", now, read); h == nil || !h.Some {
		t.Fatalf("m1: %+v", h)
	}
	for _, m := range []string{"m2", ""} {
		if h := p.KeyCapHeld(k, m, now, read); h != nil {
			t.Fatalf("%q held: %+v", m, h)
		}
	}
	h, ms := p.KeyCapStops(k, now, read)
	if h == nil || h.Used != 85 || h.Cap != 80 || !slices.Equal(ms, []string{"m1", "gone"}) {
		t.Fatalf("stops %q, %+v", ms, h)
	}
	used = 79
	if h, ms := p.KeyCapStops(k, now, read); h != nil || ms != nil {
		t.Fatalf("below its cap: stops %q, %+v", ms, h)
	}
	used, known = 85, false
	if h, _ := p.KeyCapStops(k, now, read); h != nil {
		t.Fatalf("by a reading that isn't known: %+v", h)
	}
}

// The account an agent is signed in to isn't switched at a cap that stops
// some models only: a switch asks of no model, and the account goes on for
// the others. One on every model switches it, as before.
func TestCodexNotSwitchedAtAChosenModelsCap(t *testing.T) {
	home := signIn(t) // me@example.com, acct-1
	rememberLogins(true)
	codexSignIn(t, home, "new@example.com", "r-new") // signed in to now
	rememberLogins(true)
	used := map[string]float64{"acct-new@example.com": 75, "acct-1": 20}
	reset := time.Now().Add(3 * time.Hour).Unix()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": used[r.Header.Get("chatgpt-account-id")], "limit_window_seconds": 18000, "reset_at": reset}}})
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	switched := func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		to, err := SwitchWhenSpent(context.Background(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	if err := SetLoginOn("codex", "me@example.com", true); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("codex", "new@example.com", 70); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowPace("codex", "new@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCapModels("codex", "new@example.com", []string{"gpt-5.5"}); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("switched to %s at a cap on one model", to)
	}
	if err := SetAccountCapModels("codex", "new@example.com", nil); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "me@example.com" {
		t.Fatalf("at a cap on every model, switched to %q", to)
	}
}

// providers.json as an older magpie wrote it reads as before, and the list
// is written under a name of its own, which that magpie leaves alone.
func TestCapModelsInTheFile(t *testing.T) {
	var p Provider
	if err := json.Unmarshal([]byte(`{"id":"codex","accountCaps":{"me@x":80}}`), &p); err != nil {
		t.Fatal(err)
	}
	if c := p.CapsOf("me@x"); c.All != 80 || c.Models != nil {
		t.Fatalf("an old file's caps: %+v", c)
	}
	b, err := json.Marshal(p)
	if err != nil || strings.Contains(string(b), "accountCapModels") {
		t.Fatalf("no list written as %s, %v", b, err)
	}
	p.AccountCapModels = map[string][]string{"ME@X": {" a ", "a", ""}, "b@x": {}}
	if got := normalize(p).AccountCapModels; len(got) != 1 || !slices.Equal(got["me@x"], []string{"a"}) {
		t.Fatalf("kept as %v", got)
	}
}

// A backup carries the list as it does the caps, and puts it back.
func TestCapModelsInABackup(t *testing.T) {
	isolate(t)
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1", "m2"}, Key: "go-a"}); err != nil {
		t.Fatal(err)
	}
	a := KeyID("go-a")
	if err := SetAccountCap("go", a, 80); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCapModels("go", a, []string{"m1"}); err != nil {
		t.Fatal(err)
	}
	ps, err := Stored()
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(ps)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCapModels("go", a, nil); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("go", a, 0); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("go", a); c.All != 0 || c.Models != nil {
		t.Fatalf("cleared: %+v", c)
	}
	var back []Provider
	if err := json.Unmarshal(file, &back); err != nil {
		t.Fatal(err)
	}
	if _, n, err := Restore(back); err != nil || n != 1 {
		t.Fatalf("restored %d, %v", n, err)
	}
	if c := AccountCapsOf("go", a); c.All != 80 || !slices.Equal(c.Models, []string{"m1"}) {
		t.Fatalf("restored: %+v", c)
	}
}
