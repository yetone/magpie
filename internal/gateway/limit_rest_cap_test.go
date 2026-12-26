package gateway

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #1421 (LoneFireBlossom): a relay said "resets in 7 days" for a key it
// served again within the hour, and the key sat out the week. A provider's
// LimitRestCap is the most one of its keys or accounts sits out for a
// limit — out of quota or credit, or rate limited — a time the vendor
// names included. Without it the same refusals rest as long as before.
func TestLimitRestCapBoundsEveryLimitRest(t *testing.T) {
	s := &Server{}
	week := strconv.Itoa(7 * 24 * 3600)
	limits := []struct {
		name   string
		status int
		header http.Header
		body   string
	}{
		{"usage resets", 429, nil, `{"error":{"message":"You've hit your usage limit. Your limit resets in 5 hours."}}`},
		{"rate limit, a week's Retry-After", 429, http.Header{"Retry-After": {week}}, `{"error":{"message":"Too many requests","type":"rate_limit_error"}}`},
		{"quota exhausted", 403, nil, `{"error":{"message":"Your quota has been exhausted","type":"insufficient_quota"}}`},
		{"no credit", 402, nil, `{"error":{"message":"Insufficient balance","type":"insufficient_balance"}}`},
	}
	for _, capped := range []int{0, 10} {
		c := candidate{p: provider.Provider{ID: "lim", Key: "k", LimitRestCap: capped}, model: "m", rest: "lim#k"}
		clean := func() {
			for _, id := range []string{c.restKey(), c.restID()} {
				clearRest(id)
				routed.Lock()
				delete(routed.failures, id)
				routed.Unlock()
				sunk.Lock()
				delete(sunk.m, id)
				sunk.Unlock()
			}
		}
		t.Cleanup(clean)
		for _, k := range limits {
			clean()
			h := http.Header{}
			for n, v := range k.header {
				h[n] = v
			}
			r := s.restAfter(&c, k.status, h, []byte(k.body))
			d := time.Until(r.Until)
			if !resting(c) {
				t.Fatalf("cap %d, %s: not rested (%s by %s)", capped, k.name, r.Why, r.By)
			}
			if capped > 0 && d > time.Duration(capped)*time.Minute+time.Second {
				t.Fatalf("cap %dm, %s: rests %v by %s, past the cap", capped, k.name, d, r.By)
			}
			if capped == 0 && d <= 11*time.Minute {
				t.Fatalf("no cap, %s: rests only %v by %s; the case shows nothing", k.name, d, r.By)
			}
		}
		// a key refused is no limit: it rests as it did, cap or none
		clean()
		r := s.restAfter(&c, 401, http.Header{}, []byte(`{"error":{"message":"invalid api key"}}`))
		if r.By == "off" || !resting(c) {
			t.Fatalf("cap %d: a refused key isn't rested: %s by %s", capped, r.Why, r.By)
		}
	}
}

// The image model of a ChatGPT account out of its allowance (restDrawer)
// rests no longer than the cap either.
func TestLimitRestCapBoundsADrawersRest(t *testing.T) {
	at := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	body := `{"error":{"type":"usage_limit_reached","resets_at":` + itoa(int(at.Unix())) + `}}`
	for _, capped := range []int{0, 30} {
		c := candidate{p: provider.Provider{ID: "codex", LimitRestCap: capped, Account: &provider.Account{Agent: "codex", User: "cap" + itoa(capped) + "@example.com"}}, model: codexDrawer}
		t.Cleanup(func() { clearRest(c.restID()) })
		restDrawer(&c, http.StatusTooManyRequests, body)
		restingUntil.Lock()
		until, ok := restingUntil.m[c.restID()]
		restingUntil.Unlock()
		d := time.Until(until)
		if !ok || capped > 0 && d > 30*time.Minute+time.Second || capped == 0 && d < 2*time.Hour {
			t.Fatalf("cap %d: the drawer rests %v (%v), want %s", capped, d, ok, map[bool]string{true: "at most 30m", false: "until the reset ~3h away"}[capped > 0])
		}
	}
}

// ChatGPT's 429 that names when the account is back holds Codex's own
// sign-in (codexHolds) no longer than the Codex subscription's cap.
func TestLimitRestCapBoundsCodexsHold(t *testing.T) {
	for _, capped := range []int{0, 30} {
		t.Run(itoa(capped), func(t *testing.T) {
			b := &spentBackend{refuse: codexSpent[0].refuse} // resets in 2h
			spentAccount(t, b, false)
			if capped > 0 {
				if err := provider.Save(provider.Provider{ID: "codex", LimitRestCap: capped}); err != nil {
					t.Fatal(err)
				}
			}
			reviewOn(New(), oneAccountTurn, false)
			codexHolds.Lock()
			var longest time.Time
			for _, h := range codexHolds.m {
				if h.until.After(longest) {
					longest = h.until
				}
			}
			codexHolds.Unlock()
			d := time.Until(longest)
			if capped > 0 && (d <= 0 || d > 30*time.Minute+time.Second) || capped == 0 && d < time.Hour {
				t.Fatalf("cap %d: Codex's sign-in held %v", capped, d)
			}
		})
	}
}
