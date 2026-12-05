package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider named to `magpie quota` with no card is told as what it is:
// a subscription's account with nothing read of it yet, never a key with
// no balance endpoint. agy-cli's card, gone while its read was still
// under way, was called "kind: balance … no balance endpoint known"
// (#9061).
func TestQuotaUntoldSubscriptionIsNoBalanceKey(t *testing.T) {
	groupsHome(t)
	sub := untold(provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{Agent: "codex"}})
	if sub.Kind != "subscription" || sub.Error == "" || strings.Contains(sub.Error, "balance") || sub.Windows == nil {
		t.Fatalf("a subscription with no card: %+v", sub)
	}
	qs, err := withUntold(nil, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 1 || qs[0].Kind != "balance" || !strings.Contains(qs[0].Error, "no balance endpoint known") {
		t.Fatalf("a key with no card: %+v", qs)
	}
}
