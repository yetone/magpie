package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// quentin_hsu on X: a card's action and a check-in name the account by
// the name the user gave it (Alias, Name), the vendor's only without one;
// the action still goes to the account as the vendor names it.
func TestRenamedAccountShownOnCardActions(t *testing.T) {
	var asked []string
	was := runCardAction
	t.Cleanup(func() { runCardAction = was })
	runCardAction = func(_ context.Context, p, user, id string) (plugin.ActionResult, error) {
		asked = append(asked, p+"/"+user)
		return plugin.ActionResult{}, errors.New("refused")
	}
	q := provider.SubscriptionQuota{Provider: "fakeco", Name: "FakeCo", User: "31****36@qq.com", Alias: "work"}
	r, ok := cardActionCmd(q, "top-up", "Top up").(cardActionMsg)
	if !ok || !strings.HasPrefix(r.text, "FakeCo · work: Top up") {
		t.Fatalf("named: %#v", r)
	}
	if len(asked) != 1 || asked[0] != "fakeco/31****36@qq.com" {
		t.Fatalf("the action went to %q", asked)
	}
	q.Alias = ""
	if r, _ := cardActionCmd(q, "top-up", "Top up").(cardActionMsg); !strings.HasPrefix(r.text, "FakeCo · 31****36@qq.com: Top up") {
		t.Fatalf("unnamed: %#v", r)
	}
	c := provider.WorkBuddyCheckin{User: "arno", Name: "work", By: "plugin:qoder", Vendor: "Qoder", Outcome: provider.CheckinInactive}
	if w := checkinWords(c); !strings.Contains(w, "work") || strings.Contains(w, "arno") {
		t.Fatalf("check-in words %q", w)
	}
}
