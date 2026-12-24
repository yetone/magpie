package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The account rows' marks and the chip's check are offered for the
// accounts on (the check skips those off): two or more of any provider's,
// set beside each other, and one of ChatGPT's, whose backend says itself
// which model answered (zyh6036 on X, #9435). One of another provider's has
// nothing to tell, and keys carry no account the backend answers for.
func TestServedCheckOffered(t *testing.T) {
	codex := provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: "a"}}
	claude := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "a"}}
	two := []provider.TestPick{{ID: "a"}, {ID: "b"}}
	oneOff := []provider.TestPick{{ID: "a"}, {ID: "b", Off: true, Note: "Off"}}
	for _, c := range []struct {
		name  string
		p     provider.Provider
		picks []provider.TestPick
		want  int
	}{
		{"two accounts on", claude, two, 2},
		{"two ChatGPT accounts on", codex, two, 2},
		{"one ChatGPT account on, one off", codex, oneOff, 1},
		{"one ChatGPT account", codex, nil, 1},
		{"one ChatGPT account, off", codex, oneOff[1:], 0},
		{"no ChatGPT account", provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex"}}, nil, 0},
		{"one account of another provider's", claude, nil, 0},
		{"one on, one off, of another provider's", claude, oneOff, 0},
		{"two keys", provider.Provider{ID: "relay"}, two, 0},
	} {
		if got := servedCheckable(c.p, c.picks); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
