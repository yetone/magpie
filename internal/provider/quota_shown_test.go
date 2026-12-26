package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// ManTouMT (#9103): a card of one of a provider's keys was hidden by the
// key's name, so a rename brought it back and hiding one of two keys named
// alike hid both. It is kept by the key's fingerprint now; one an older
// magpie hid by the name still reads as hidden.
func TestQuotaHideKeyIsTheKeysFingerprint(t *testing.T) {
	main1 := SubscriptionQuota{Provider: "relay", User: "Main", Key: "aaaaaaaa01", Balance: "$4.00"}
	main2 := SubscriptionQuota{Provider: "relay", User: "Main", Key: "aaaaaaaa02", Balance: "$9.50"}
	if got := QuotaHideKey(main2); got != "relay|aaaaaaaa02|balance" {
		t.Fatalf("QuotaHideKey = %q, want the key's fingerprint", got)
	}
	s := settings.Settings{UsageCardsHidden: []string{QuotaHideKey(main2)}}
	if QuotaCardHidden(main1, &s) || !QuotaCardHidden(main2, &s) {
		t.Fatalf("two keys named alike: hidden %v %v, want the second alone", QuotaCardHidden(main1, &s), QuotaCardHidden(main2, &s))
	}
	renamed := main2
	renamed.User = "Build"
	if !QuotaCardHidden(renamed, &s) {
		t.Fatal("renamed, the key's card came back")
	}
	if got := ShownQuotas([]SubscriptionQuota{main1, renamed}, &s); len(got) != 1 || got[0].Key != "aaaaaaaa01" {
		t.Fatalf("ShownQuotas = %+v, want the first key's card alone", got)
	}

	// an older magpie's entry, by the key's name
	old := settings.Settings{UsageCardsHidden: []string{"relay|Backup|balance"}}
	backup := SubscriptionQuota{Provider: "relay", User: "Backup", Key: "aaaaaaaa03", Balance: "$1.00"}
	if !QuotaCardHidden(backup, &old) {
		t.Fatal("hidden by an older magpie, by its name: shown")
	}

	// a signed-in account's card is kept by its account, as before
	acct := SubscriptionQuota{Provider: "claude", User: "a@b.c", Windows: []QuotaWindow{{Name: "5h"}}}
	if got := QuotaHideKey(acct); got != "claude|a@b.c|plan" {
		t.Fatalf("an account's card: %q", got)
	}
	if got := QuotaCardWas(acct); got != "" {
		t.Fatalf("an account's card has no older id: %q", got)
	}
}
