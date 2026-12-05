package gateway

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Use before expiry weighs the five hours beside the week (xianhongtao on
// Discord): A, its week 60% left over 100h but its five hours 12% left
// for 4.5h, could spend only 12/7 of its week before they renew, and goes
// after B, its week 50% left over 100h, its five hours fresh. Before, A
// went first on its week alone and was sent into its cap. The trace says
// the five hours decided, with what they have left.
func TestPaceWeighsTheFiveHours(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	const model = "gpt-5.6-sol"
	p := provider.Provider{ID: "codex", Routing: provider.Pace, Account: &provider.Account{Agent: "codex", User: "a@x.com"}}
	acct := func(user string) candidate {
		return candidate{p: provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: user}}, model: model, rest: "codex#" + user}
	}
	share["a@x.com"] = provider.Allowance{
		{Name: "5 hours", Used: 88, Resets: now.Add(4*time.Hour + 30*time.Minute), Span: 5 * time.Hour},
		{Name: "Week", Used: 40, Resets: now.Add(100 * time.Hour), Span: 7 * 24 * time.Hour},
	}
	share["b@x.com"] = provider.Allowance{
		{Name: "5 hours", Used: 0, Span: 5 * time.Hour},
		{Name: "Week", Used: 50, Resets: now.Add(100 * time.Hour), Span: 7 * 24 * time.Hour},
	}
	got, wg := weigh(p, []candidate{acct("a@x.com"), acct("b@x.com")}, model, provider.Chat)
	var order []string
	for _, c := range got {
		order = append(order, c.p.Account.User[:1])
	}
	if s := strings.Join(order, ""); s != "ba" {
		t.Fatalf("A, near the end of its five hours, goes first: %s", s)
	}
	a := weighed(got[1], p, wg, false, provider.Chat)
	if a.DueBy != "short" || a.Due == nil || !a.Due.Equal(now.Add(4*time.Hour+30*time.Minute)) || math.Abs(a.DueLeft-12) > 1e-9 {
		t.Fatalf("trace A: due %v by %q, %v left", a.Due, a.DueBy, a.DueLeft)
	}
	if b := weighed(got[0], p, wg, false, provider.Chat); b.DueBy != "" || b.DueLeft != 0 {
		t.Fatalf("trace B: by %q, %v left", b.DueBy, b.DueLeft)
	}
}
