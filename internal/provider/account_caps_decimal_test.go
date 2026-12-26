package provider

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// A cap takes one decimal place (dzxx on Discord asked for 99.5 and
// 99.9): an account capped at 99.9% of its windows is used at 99.5% and
// held at 99.9%, not at 99%.
func TestDecimalCapHeldAtItsShare(t *testing.T) {
	signIn(t) // me@example.com on codex
	if err := SetAccountCap("codex", "me@example.com", 99.9); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowCap("codex", "me@example.com", "5 hours", 99.5); err != nil {
		t.Fatal(err)
	}
	c := AccountCapsOf("codex", "me@example.com")
	if c.All != 99.9 {
		t.Fatalf("the account's cap read as %v", c.All)
	}
	if s, _ := c.Of("5 hours"); s != 99.5 {
		t.Fatalf("the five hours' own read as %v", s)
	}
	now := time.Now()
	week := now.Add(4 * 24 * time.Hour)
	read := func(fiveUsed, weekUsed float64) Allowance {
		five := now.Add(3 * time.Hour)
		return allowanceOf([]QuotaWindow{
			{Name: "5 hours", Used: fiveUsed, ResetsAt: &five, Span: 5 * time.Hour},
			{Name: "Weekly", Used: weekUsed, ResetsAt: &week, Span: 7 * 24 * time.Hour},
		}, now)
	}
	if h := read(10, 99.5).CapHeld("gpt-6", c, now); h != nil {
		t.Fatalf("the week at 99.5%% of a 99.9%% cap held: %+v", h)
	}
	if h := read(10, 99.9).CapHeld("gpt-6", c, now); h == nil || h.Cap != 99.9 || !h.Back.Equal(week) {
		t.Fatalf("the week at 99.9%% of a 99.9%% cap: %+v", h)
	}
	if h := read(99.4, 10).CapHeld("gpt-6", c, now); h != nil {
		t.Fatalf("the five hours at 99.4%% of its 99.5%% held: %+v", h)
	}
	if h := read(99.5, 10).CapHeld("gpt-6", c, now); h == nil || h.Cap != 99.5 {
		t.Fatalf("the five hours at 99.5%% of its 99.5%%: %+v", h)
	}
	if p, _ := Find("codex"); p.AccountCap("ME@example.com") != 99.9 {
		t.Fatalf("AccountCap: %v", p.AccountCap("me@example.com"))
	}
	all, wins := ptrTo(mustFind(t)).CapShares()
	if all["me@example.com"] != 99.9 || wins["me@example.com"]["5 hours"] != 99.5 {
		t.Fatalf("CapShares: %v %v", all, wins)
	}
	// 0.1 is a cap, not none
	if err := SetAccountCap("codex", "me@example.com", 0.1); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("codex", "me@example.com"); c.All != 0.1 {
		t.Fatalf("0.1 read as %v", c.All)
	}
	for _, bad := range []float64{0.05, 99.95, 100, 150, -1, 12.34} {
		if err := SetAccountCap("codex", "me@example.com", bad); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
	if c := AccountCapsOf("codex", "me@example.com"); c.All != 0.1 {
		t.Fatalf("a refused cap changed it: %v", c.All)
	}
	for in, want := range map[float64]string{70: "70", 99.9: "99.9", 0.1: "0.1", 5: "5"} {
		if got := FormatCap(in); got != want {
			t.Errorf("FormatCap(%v) = %q", in, got)
		}
	}
}

func mustFind(t *testing.T) Provider {
	t.Helper()
	p, err := Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

// olderBuild is providers.json as a magpie from before decimal caps reads
// it: whole percents only, and none of the keys beside them.
type olderBuild struct {
	Providers []struct {
		ID                string                    `json:"id"`
		AccountCaps       map[string]int            `json:"accountCaps"`
		AccountWindowCaps map[string]map[string]int `json:"accountWindowCaps"`
	} `json:"providers"`
}

func codexIn(t *testing.T, f olderBuild) (map[string]int, map[string]map[string]int) {
	t.Helper()
	for _, p := range f.Providers {
		if p.ID == "codex" {
			return p.AccountCaps, p.AccountWindowCaps
		}
	}
	t.Fatal("no codex in providers.json")
	return nil, nil
}

// A whole cap is kept as it always was, and a file with whole caps only
// is the same bytes as before: no key beside them. A decimal one keeps
// its whole percent below it where an older build reads it, so that build
// still parses the file and holds the account at 99%, never with no cap.
func TestDecimalCapOlderBuildsRead(t *testing.T) {
	signIn(t)
	if err := SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 40); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Permille") {
		t.Fatalf("whole caps wrote a key beside them: %s", b)
	}
	var f olderBuild
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if caps, wins := codexIn(t, f); caps["me@example.com"] != 70 || wins["me@example.com"]["weekly"] != 40 {
		t.Fatalf("whole caps saved as %v %v", caps, wins)
	}
	if c := AccountCapsOf("codex", "me@example.com"); c.All != 70 || c.Window("weekly") != 40 {
		t.Fatalf("whole caps read back as %+v", c)
	}

	if err := SetAccountCap("codex", "me@example.com", 99.9); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 0.5); err != nil {
		t.Fatal(err)
	}
	if b, err = os.ReadFile(Path()); err != nil {
		t.Fatal(err)
	}
	f = olderBuild{}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("an older build can't read a file with a decimal cap: %v", err)
	}
	if caps, wins := codexIn(t, f); caps["me@example.com"] != 99 || wins["me@example.com"]["weekly"] != 1 {
		t.Fatalf("an older build reads %v %v", caps, wins)
	}
	// back to a whole cap: the decimal is gone, from the file too
	if err := SetAccountCap("codex", "me@example.com", 80); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 100); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("codex", "me@example.com"); c.All != 80 || c.Window("weekly") != 100 {
		t.Fatalf("whole again: %+v", c)
	}
	if b, _ = os.ReadFile(Path()); strings.Contains(string(b), "Permille") {
		t.Fatalf("a whole cap kept a decimal beside it: %s", b)
	}
}

// An older build that saves a whole cap over a decimal one leaves the
// tenths beside it as they were: they no longer agree with the whole
// percent, so the whole percent is the cap, and the next save drops them.
func TestDecimalCapStaleTenthsIgnored(t *testing.T) {
	signIn(t)
	if err := SetAccountCap("codex", "me@example.com", 99.9); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 40.5); err != nil {
		t.Fatal(err)
	}
	p := mustFind(t)
	// as an older build saves it: its own whole caps, the rest kept
	p.AccountCaps = map[string]int{"me@example.com": 80}
	p.AccountWindowCaps = map[string]map[string]int{"me@example.com": {"weekly": 30}}
	if p.AccountCapsPermille["me@example.com"] != 999 || p.AccountWindowCapsPermille["me@example.com"]["weekly"] != 405 {
		t.Fatalf("tenths kept as %v %v", p.AccountCapsPermille, p.AccountWindowCapsPermille)
	}
	if got := capFrom(80, 999); got != 80 {
		t.Fatalf("stale tenths read as %v", got)
	}
	if c := capsOfKey(&p, "me@example.com"); c.All != 80 || c.Window("weekly") != 30 {
		t.Fatalf("stale tenths won: %+v", c)
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(Path()); strings.Contains(string(b), "Permille") {
		t.Fatalf("stale tenths saved again: %s", b)
	}
	for whole, pm := range map[int]int{99: 990, 1: 0, 5: 1000, 0: 5} {
		if got := capFrom(whole, pm); got != float64(whole) {
			t.Errorf("capFrom(%d, %d) = %v", whole, pm, got)
		}
	}
	if got := capFrom(1, 5); got != 0.5 {
		t.Errorf("capFrom(1, 5) = %v", got)
	}
}
