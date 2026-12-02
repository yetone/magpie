package provider

import (
	"encoding/json"
	"testing"
	"time"
)

// A Remote magpie's routing cards are only for accounts the user left on.
// Its Usage page may still keep the unchecked account's reading, but
// /v1/magpie/quotas/cards must not offer that account to another magpie.
func TestPeerCardsOnlyOnAccounts(t *testing.T) {
	azureHome(t)
	auth := json.RawMessage(`{"tokens":{"access_token":"a","refresh_token":"r"}}`)
	saveLogins(t,
		savedLogin{Agent: "codex", User: "a@example.com", On: true, Auth: auth},
		savedLogin{Agent: "codex", User: "off@example.com", On: false, Auth: auth},
		savedLogin{Agent: "codex", User: "c@example.com", On: true, Auth: auth},
	)

	c := &subscriptionUsageCache
	c.Lock()
	keep, keepAt := c.data, c.at
	c.data = []SubscriptionQuota{
		{Provider: "codex", Name: "Codex", User: "a@example.com", Windows: []QuotaWindow{{Name: "5h", Used: 10}}},
		{Provider: "codex", Name: "Codex", User: "off@example.com", Windows: []QuotaWindow{{Name: "5h", Used: 1}}},
		{Provider: "codex", Name: "Codex", User: "c@example.com", Windows: []QuotaWindow{{Name: "5h", Used: 20}}},
	}
	c.at = time.Now()
	c.Unlock()
	t.Cleanup(func() {
		c.Lock()
		c.data, c.at = keep, keepAt
		c.Unlock()
	})

	users := func(cs []SubscriptionQuota) map[string]bool {
		got := map[string]bool{}
		for _, q := range cs {
			if q.Provider == "codex" {
				got[q.User] = true
			}
		}
		return got
	}
	if got := users(PeerCards(time.Now())); !got["a@example.com"] || !got["c@example.com"] || got["off@example.com"] {
		t.Fatalf("cards told another magpie: %v", got)
	}
	// the Usage page and the status line (CachedCards) keep its reading
	if got := users(CachedCards(time.Now())); !got["a@example.com"] || !got["c@example.com"] || !got["off@example.com"] {
		t.Fatalf("cards kept here: %v", got)
	}
}
