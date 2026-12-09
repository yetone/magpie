package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// baijiu666 (#9532): a vendor that tells a balance and no total, whose
// window's name already says it is what is left ("积分"), words the
// figure itself with balanceText: "10,996" in place of magpie's "10,996
// 积分 left". The window is still a wallet's: routing knows the account
// by its balance, sorts by it, and an empty one is used up exactly as a
// wallet without the words. Words with no balance say nothing.
func TestPluginWalletInItsOwnWords(t *testing.T) {
	read := func(s string) SubscriptionQuota {
		t.Helper()
		var u plugin.Usage
		if err := json.Unmarshal([]byte(s), &u); err != nil {
			t.Fatal(err)
		}
		return quotaOfPlugin(SubscriptionQuota{Provider: "musicbuddy-plugin", User: "u"}, u)
	}
	now := time.Now()
	q := read(`{"windows":[{"name":"积分","balance":10996,"balanceText":"10,996"}]}`)
	w := q.Windows[0]
	if w.Balance == nil || *w.Balance != 10996 || w.BalanceText != "10,996" {
		t.Fatalf("the wallet: %+v", w)
	}
	if w.Text || w.Aside || w.Display != "" {
		t.Errorf("worded, the wallet became a text row: Text %v, Aside %v, Display %q", w.Text, w.Aside, w.Display)
	}
	a, ok := routedAllowance("plugin:musicbuddy", "u", q, now)
	if !ok {
		t.Fatal("a worded wallet is not known to routing")
	}
	if left, _, ok := a.Left(""); !ok || left != 10996 {
		t.Errorf("Left: %v %v", left, ok)
	}
	if used, _ := a.For("", now); used != 0 {
		t.Errorf("used invented: %v", used)
	}

	e, ok := routedAllowance("plugin:musicbuddy", "v", read(`{"windows":[{"name":"积分","balance":0,"balanceText":"0"}]}`), now)
	if !ok {
		t.Fatal("an empty worded wallet is not known")
	}
	if used, _ := e.For("", now); used < SpentShare {
		t.Errorf("an empty worded wallet is not used up: %v", used)
	}

	if w := read(`{"windows":[{"name":"积分","display":"lots","balanceText":"10,996"}]}`).Windows[0]; w.BalanceText != "" || w.Balance != nil || !w.Text {
		t.Errorf("words with no balance: %+v", w)
	}

	// as the CLI, the status line and the Quotas API carry it
	cards := quotaReport([]SubscriptionQuota{q}, nil, nil, now)
	if len(cards) != 1 || len(cards[0].Windows) != 1 || cards[0].Windows[0].BalanceText != "10,996" {
		t.Fatalf("the card: %+v", cards)
	}
	spans := cards[0].Windows
	if got := StatuslineCard(Quota{Provider: "musicbuddy-plugin", Windows: spans}, now); got != "musicbuddy-plugin 积分 10,996" {
		t.Errorf("status line: %q", got)
	}
	bal := 6291.0
	if got := StatuslineCard(Quota{Provider: "magicrew-plugin", Windows: []QuotaSpan{{Name: "Wallet", Balance: &bal, Unit: "积分"}}}, now); got != "magicrew-plugin Wallet 6,291 积分 left" {
		t.Errorf("status line, no words: %q", got)
	}
}

// Through the plugin host: the words reach magpie beside the figure.
func TestPluginHostPassesBalanceTextOn(t *testing.T) {
	windows := filepath.Join(t.TempDir(), "windows.json")
	if err := os.WriteFile(windows, []byte(`{
		"a@fake": [{"name": "积分", "balance": 10996, "balanceText": "10,996"}],
		"full@fake": [{"name": "积分", "balance": 0, "balanceText": 7}]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u := fakePluginUsage(t, windows)
	if w := u["a@fake"].Windows; len(w) != 1 || w[0].Balance == nil || *w[0].Balance != 10996 || w[0].BalanceText != "10,996" || w[0].Text {
		t.Errorf("worded: %+v", w)
	}
	if w := u["full@fake"].Windows; len(w) != 1 || w[0].Balance == nil || *w[0].Balance != 0 || w[0].BalanceText != "" {
		t.Errorf("words not a string: %+v", w)
	}
}
