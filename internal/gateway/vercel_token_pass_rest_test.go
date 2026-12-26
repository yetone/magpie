package gateway

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The bodies below are written from Vercel's own docs
// (vercel.com/docs/ai-gateway/token-pass, Errors, last updated
// 2026-12-17), not from a reply captured from Vercel: the docs give the
// type and the message's start, and the 429's reset time "in UTC" after
// it, without its format, so the times here are two guesses at it and one
// with none (justacati on X).
const (
	vercelWindowRefusal = `{"error":{"message":"Your Vercel Token Pass 5-hour limit is used up.","type":"rate_limit_exceeded"}}`
	vercelSpentRefusal  = `{"error":{"message":"Your Vercel Token Pass credits are used up until your next billing cycle.","type":"no_providers_available"}}`
	vercelModelRefusal  = `{"error":{"message":"This API key is scoped to Vercel Token Pass and can only be used with Token Pass models.","type":"no_providers_available"}}`
	vercelNoPassRefusal = `{"error":{"message":"This API key requires an active Vercel Token Pass.","type":"no_providers_available"}}`
)

func vercelKey() candidate {
	return candidate{p: provider.Provider{ID: "vercel", Name: "Vercel AI Gateway", Preset: "vercel", Key: "k", Chat: "https://ai-gateway.vercel.sh/v1"}, model: "anthropic/claude-sonnet-4.6", rest: "vercel"}
}

func wakeAll(c candidate) {
	clearRest(c.restKey())
	clearRest(c.restID())
}

// The 5-hour window used up rests the key until it renews: the time its
// words name, else its Retry-After, past the hour a header is held to.
// Its row says quota used up, not rate limited.
func TestVercelTokenPassWindowRestsTillItRenews(t *testing.T) {
	fresh(t)
	s := New()
	c := vercelKey()
	back := time.Now().Add(3 * time.Hour).UTC()
	retry := http.Header{"Retry-After": {strconv.Itoa(int(time.Until(back).Seconds()))}}
	for name, body := range map[string]string{
		"no time":  vercelWindowRefusal,
		"HH:MM":    `{"error":{"message":"Your Vercel Token Pass 5-hour limit is used up. It resets at ` + back.Format("2006-01-02 15:04") + ` UTC.","type":"rate_limit_exceeded"}}`,
		"RFC 3339": `{"error":{"message":"Your Vercel Token Pass 5-hour limit is used up. Resets at ` + back.Format(time.RFC3339) + `.","type":"rate_limit_exceeded"}}`,
	} {
		wakeAll(c)
		if f := failureOf(&c, http.StatusTooManyRequests, []byte(body)); f != failQuota {
			t.Errorf("%s: reads as %s, want quota", name, f)
		}
		r := s.restAfter(&c, http.StatusTooManyRequests, retry, []byte(body))
		if r.Why != failQuota || r.Rate || r.Model != "" || !restNear(time.Until(r.Until), 3*time.Hour, 2*time.Minute) {
			t.Errorf("%s: rests %v (%s by %s, rate %v, model %q), want 3h as quota used up, the key whole", name, time.Until(r.Until).Round(time.Minute), r.Why, r.By, r.Rate, r.Model)
		}
	}
	// a Retry-After past the window is held to it
	wakeAll(c)
	r := s.restAfter(&c, http.StatusTooManyRequests, http.Header{"Retry-After": {"86400"}}, []byte(vercelWindowRefusal))
	if !restNear(time.Until(r.Until), vercelWindow, time.Minute) {
		t.Errorf("a day's Retry-After rests %v, want %v", time.Until(r.Until).Round(time.Minute), vercelWindow)
	}
}

// The pass's credits used up until the next billing cycle are its
// allowance spent: out of quota, the key whole, longer each time it is
// refused again after a rest, never out of credit for half an hour, a
// sign-in fault or a plain 403.
func TestVercelTokenPassMonthClimbs(t *testing.T) {
	fresh(t)
	s := New()
	c := vercelKey()
	body := []byte(vercelSpentRefusal)
	if f := failureOf(&c, http.StatusForbidden, body); f != failQuota {
		t.Fatalf("reads as %s, want quota", f)
	}
	if plainForbidden(&c, http.StatusForbidden, body) || modelRefused(http.StatusForbidden, body) {
		t.Fatal("read as a plain 403, or the model's")
	}
	now := time.Now()
	var got []time.Duration
	for i := range len(copilotQuotaLadder) + 1 {
		r := s.restAfter(&c, http.StatusForbidden, http.Header{}, body)
		if r.Why != failQuota || r.By != "quota" || r.Model != "" {
			t.Fatalf("refusal %d rests %+v", i, r)
		}
		got = append(got, r.Until.Sub(now).Round(time.Minute))
		restingUntil.Lock()
		restingUntil.m[r.Key] = now.Add(-time.Second) // the rest ends
		restingUntil.Unlock()
	}
	want := append(append([]time.Duration(nil), copilotQuotaLadder...), copilotQuotaLadder[len(copilotQuotaLadder)-1])
	for i := range want {
		if got[i] < want[i]-time.Minute || got[i] > want[i]+time.Minute {
			t.Fatalf("rests %v, want %v", got, want)
		}
	}
}

// A model the pass doesn't feature rests on that key alone: the key goes
// on serving the pass's models.
func TestVercelTokenPassModelRestsAlone(t *testing.T) {
	fresh(t)
	s := New()
	c := vercelKey()
	body := []byte(vercelModelRefusal)
	if !modelRefused(http.StatusForbidden, body) || plainForbidden(&c, http.StatusForbidden, body) {
		t.Fatal("not read as the model's")
	}
	r := s.restAfter(&c, http.StatusForbidden, http.Header{}, body)
	if r.Model != c.model || r.Key != c.restID() {
		t.Fatalf("rests %+v, want the model alone", r)
	}
	if _, ok := restOf(c.restKey()); ok {
		t.Fatal("the key rests whole")
	}
}

// The same words from another vendor, and Vercel's other refusals, rest
// as before.
func TestVercelTokenPassWordsElsewhere(t *testing.T) {
	fresh(t)
	s := New()
	other := candidate{p: provider.Provider{ID: "relay", Key: "k", Chat: "https://relay.example.com/v1"}, model: "m", rest: "relay"}
	retry := http.Header{"Retry-After": {"10800"}}
	if f := failureOf(&other, http.StatusForbidden, []byte(vercelSpentRefusal)); f != failCredit {
		t.Errorf("another vendor's 403 reads as %s, want credit as before", f)
	}
	if r := s.restAfter(&other, http.StatusForbidden, http.Header{}, []byte(vercelSpentRefusal)); r.Why != failCredit || r.By != "credit" || !restNear(time.Until(r.Until), creditRest, time.Minute) {
		t.Errorf("another vendor's 403 rests %v (%s by %s), want credit's %v", time.Until(r.Until).Round(time.Minute), r.Why, r.By, creditRest)
	}
	wakeAll(other)
	if f := failureOf(&other, http.StatusTooManyRequests, []byte(vercelWindowRefusal)); f != failRate {
		t.Errorf("another vendor's 429 reads as %s, want rate as before", f)
	}
	if r := s.restAfter(&other, http.StatusTooManyRequests, retry, []byte(vercelWindowRefusal)); !restNear(time.Until(r.Until), longestWait, time.Minute) {
		t.Errorf("another vendor's 429 rests %v (%s by %s), want its Retry-After held to %v", time.Until(r.Until).Round(time.Minute), r.Why, r.By, longestWait)
	}
	// a Vercel key without a pass: a plain 403, as before
	c := vercelKey()
	if !plainForbidden(&c, http.StatusForbidden, []byte(vercelNoPassRefusal)) {
		t.Error("no pass: not a plain 403")
	}
	// a Vercel account (not a key) is no Token Pass key
	acct := c
	acct.p.Account = &provider.Account{Agent: "plugin:vercel", User: "me"}
	if vercelPassOut(acct.p, http.StatusForbidden, []byte(vercelSpentRefusal)) != "" {
		t.Error("an account read as a Token Pass key")
	}
}
