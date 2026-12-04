package gateway

import (
	"testing"
	"time"
)

// A plugin's account rested until its month renews, then read to go on
// past it on credits (a Kiro month used up while a bonus has credits
// left), is lifted, as a ChatGPT account found to hold credits is: Kiro
// spends the bonus, so the rest only kept the account out of routing
// until the month renewed. A rate limit's rest stands, and another
// plugin's or account's rest is left alone.
func TestPluginCreditsLiftTheWindowRest(t *testing.T) {
	fresh(t)
	rest := func(key, agent, user, why, by string) {
		restingUntil.Lock()
		restingUntil.m[key] = time.Now().Add(20 * 24 * time.Hour)
		r := Rest{Why: why, Status: 429, By: by}
		r.agent, r.user = agent, user
		restingUntil.note[key] = r
		restingUntil.Unlock()
		t.Cleanup(func() {
			restingUntil.Lock()
			delete(restingUntil.m, key)
			delete(restingUntil.note, key)
			restingUntil.Unlock()
		})
	}
	resting := func(key string) bool {
		restingUntil.Lock()
		defer restingUntil.Unlock()
		_, ok := restingUntil.m[key]
		return ok
	}
	rest("kiro#bonus", "plugin:kiro", "Bonus@Example.com", failQuota, "window")
	rest("kiro#rate", "plugin:kiro", "bonus@example.com", failRate, "backoff")
	rest("kiro#other", "plugin:kiro", "other@example.com", failQuota, "window")
	rest("zed#bonus", "plugin:zed", "bonus@example.com", failQuota, "window")

	creditsKnown("plugin:kiro", "bonus@example.com")

	if resting("kiro#bonus") {
		t.Error("the account's window rest stands though it goes on on its bonus credits")
	}
	for _, k := range []string{"kiro#rate", "kiro#other", "zed#bonus"} {
		if !resting(k) {
			t.Errorf("%s was lifted: only the account found on credits, out of its window, is", k)
		}
	}

	// an agent that is neither Codex nor a plugin's is not lifted
	rest("x#bonus", "claude", "bonus@example.com", failQuota, "window")
	creditsKnown("claude", "bonus@example.com")
	if !resting("x#bonus") {
		t.Error("a Claude account's rest was lifted by credits it can't hold")
	}
}
