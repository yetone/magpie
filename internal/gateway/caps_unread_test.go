package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Every kind of cap, with a usage log that can't be read since magpie
// started: a provider's budget of money and of tokens, the spend cap of a
// key of a provider, and a gateway key's limit in tokens and in money. A
// request held to it is answered 429 with what can't be checked, not that
// it was used up, and to try again in a minute; one held to none is served.
// The user's own agents are told which file it is. A gateway key's holder
// may be someone else on the network: no answer to a request with one, nor
// what its own page reads, says where the log is. The log put right, all
// are served (#11204).
func TestCapsWithTheUsageLogUnreadable(t *testing.T) {
	const file = "usage-000001.jsonl.gz"
	secret := ""
	holder := func(t *testing.T) {
		_, secrets := newCaller(t, "Friend")
		secret = secrets[0]
	}
	for _, c := range []struct {
		name string
		set  func(t *testing.T)
		says string
		key  bool // the cap is the gateway key's: a request without it is served
	}{
		{"a provider's budget of money", func(t *testing.T) { setBudget(t, "day", 100) }, "Plan's daily budget of $100.00 can't be checked", false},
		{"a provider's budget of tokens", func(t *testing.T) {
			if err := provider.SetBudget("plan", "week", &provider.SpendCap{Tokens: 100e6}); err != nil {
				t.Fatal(err)
			}
		}, "Plan's weekly budget of 100M tokens can't be checked", false},
		{"a key's spend cap", func(t *testing.T) {
			if err := provider.SetKeySpendCap("plan", provider.KeyID("sk-plan"), &provider.SpendCap{USD: 100, Period: provider.SpendDay}); err != nil {
				t.Fatal(err)
			}
		}, "spend cap of $100.00 for today can't be checked", false},
		{"a provider's budget of money, asked with a gateway key", func(t *testing.T) { holder(t); setBudget(t, "day", 100) }, "Plan's daily budget of $100.00 can't be checked", false},
		{"a key's spend cap, asked with a gateway key", func(t *testing.T) {
			holder(t)
			if err := provider.SetKeySpendCap("plan", provider.KeyID("sk-plan"), &provider.SpendCap{USD: 100, Period: provider.SpendDay}); err != nil {
				t.Fatal(err)
			}
		}, "spend cap of $100.00 for today can't be checked", false},
		{"a gateway key's limit in tokens", func(t *testing.T) {
			keys, secrets := newCaller(t, "Friend")
			secret = secrets[0]
			setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 100e6})
		}, `gateway key "Friend" has a limit that magpie can't check now`, true},
		{"a gateway key's limit in money", func(t *testing.T) {
			keys, secrets := newCaller(t, "Friend")
			secret = secrets[0]
			setLimit(t, keys[0].ID, &access.Limit{Period: "day", Cost: 100})
		}, `gateway key "Friend" has a limit that magpie can't check now`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("MAGPIE_ADDR", "")
			calls := budgetHome(t, 3, 0)
			budget.Forget()
			secret = ""
			c.set(t)
			usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "plan", Model: "m1", ProviderKeyID: provider.KeyID("sk-plan"), Input: 1e6, Status: 200})
			part := filepath.Join(filepath.Dir(usage.Path()), "usage-archive", file)
			if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(part, []byte("not gzip"), 0o600); err != nil {
				t.Fatal(err)
			}
			h := lanGuard(New().Handler())
			code, body, msg, retry := postLocal(t, h, secret, chatReq)
			if code != 429 || len(calls()) != 0 || !strings.Contains(msg, c.says) || strings.Contains(msg, file) != (secret == "") || !strings.Contains(msg, "can't be read") ||
				strings.Contains(msg, "reached") || strings.Contains(msg, "used up") || strings.Contains(msg, "has spent") {
				t.Fatalf("%d %s", code, body)
			}
			if retry != "60" && retry != "59" {
				t.Errorf("Retry-After %q, want a minute", retry)
			}
			if secret != "" {
				said := body
				for _, path := range []string{keyPageData, "/v1/magpie/limit", "/v1/magpie/usage/requests", "/v1/magpie/usage", "/v1/models"} {
					w := keyPageReq{method: "GET", path: path, from: "192.168.1.9:5000", header: map[string]string{"Authorization": "Bearer " + secret}}.do(h)
					want := 200
					if c.key && path == "/v1/magpie/usage" {
						want = 403 // a key with a limit is told its own calls alone
					}
					if w.Code != want {
						t.Fatal(path, w.Code, w.Body.String())
					}
					if c.key && (path == keyPageData || path == "/v1/magpie/limit") && !strings.Contains(w.Body.String(), "can't be read") {
						t.Errorf("%s doesn't say its limit can't be checked: %s", path, w.Body.String())
					}
					said += w.Body.String()
				}
				for _, where := range []string{file, "usage-archive", "usage.jsonl", filepath.Dir(usage.Path()), "~/", "unreadFile"} {
					if strings.Contains(said, where) {
						t.Errorf("a gateway key's holder is told %q: %s", where, said)
					}
				}
			}
			free := strings.Replace(chatReq, "plan/m1", "spare/m2", 1)
			if c.key {
				free = chatReq
			}
			if code, body, _, _ := postLocal(t, h, "", free); code != 200 || len(calls()) != 1 {
				t.Fatalf("held to no cap: %d %s", code, body)
			}
			if err := os.Remove(part); err != nil {
				t.Fatal(err)
			}
			if code, body, _, _ := postLocal(t, h, secret, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
				t.Fatalf("put right: %d %s", code, body)
			}
		})
	}
}

// A part of the log that is broken for good and was last written before a
// cap's period began holds no cap: each is held to what the rest of the log
// says was spent, under it and over it, from magpie's start on. One written
// since may have calls the cap counts, so what was spent is unknown; a cap
// in all is no other, by when it was set.
func TestCapsPastAnOldBrokenPart(t *testing.T) {
	const file = "usage-000001.jsonl.gz"
	secret, caller := "", ""
	set := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	keyCap := func(period string) func(*testing.T, float64) {
		return func(t *testing.T, usd float64) {
			set(t, provider.SetKeySpendCap("plan", provider.KeyID("sk-plan"), &provider.SpendCap{USD: usd, Period: period}))
		}
	}
	limit := func(period string, tokens bool) func(*testing.T, float64) {
		return func(t *testing.T, usd float64) {
			keys, secrets := newCaller(t, "Friend")
			secret, caller = secrets[0], keys[0].ID
			l := access.Limit{Period: period, Cost: usd}
			if tokens {
				l.Cost, l.Tokens = 0, int64(usd*1e6)
			}
			setLimit(t, caller, &l)
		}
	}
	for _, c := range []struct {
		name string
		set  func(t *testing.T, usd float64)
	}{
		{"a provider's budget of money", func(t *testing.T, usd float64) { setBudget(t, "day", usd) }},
		{"a provider's budget of tokens", func(t *testing.T, usd float64) {
			set(t, provider.SetBudget("plan", "week", &provider.SpendCap{Tokens: int64(usd * 1e6)}))
		}},
		{"a key's daily spend cap", keyCap(provider.SpendDay)},
		{"a key's spend cap in all", keyCap(provider.SpendTotal)},
		{"a gateway key's limit in tokens", limit("day", true)},
		{"a gateway key's limit in money", limit("week", false)},
		{"a gateway key's limit in all", limit("total", false)},
	} {
		for _, k := range []struct {
			name    string
			usd     float64
			written time.Duration // how long ago the part was last written
		}{
			{"under it", 100, 40 * 24 * time.Hour},
			{"over it", 0.5, 40 * 24 * time.Hour},
			{"the part written since", 100, 0},
		} {
			t.Run(c.name+", "+k.name, func(t *testing.T) {
				calls := budgetHome(t, 3, 0)
				budget.Forget()
				secret, caller = "", ""
				c.set(t, k.usd)
				usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "plan", Model: "m1", ProviderKeyID: provider.KeyID("sk-plan"), CallerKeyID: caller, Input: 1e6, Status: 200})
				part := filepath.Join(filepath.Dir(usage.Path()), "usage-archive", file)
				set(t, os.MkdirAll(filepath.Dir(part), 0o700))
				set(t, os.WriteFile(part, []byte("not gzip"), 0o600))
				at := time.Now().Add(-k.written)
				set(t, os.Chtimes(part, at, at))
				code, body, msg, _ := postLocal(t, New().Handler(), secret, chatReq)
				unread := strings.Contains(msg, "can't be read")
				if k.usd == 100 && k.written > 0 {
					if code != 200 || strings.Join(calls(), ",") != "plan" {
						t.Errorf("%d %s, want it served", code, body)
					}
				} else if code != 429 || len(calls()) != 0 || unread != (k.written == 0) {
					t.Errorf("%d %s, want it held, the log unread: %v", code, body, k.written == 0)
				}
			})
		}
	}
}
