package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The account rows' marks and the chip's "Check each account's model"
// are offered for two or more accounts on: one account on beside one off
// has nothing to be set beside (the check skips accounts off), and keys
// carry no account the backend answers for.
func TestServedCheckOfferedForTwoAccountsOn(t *testing.T) {
	two := []provider.TestPick{{ID: "a"}, {ID: "b"}}
	oneOff := []provider.TestPick{{ID: "a"}, {ID: "b", Off: true, Note: "Off"}}
	for _, c := range []struct {
		name    string
		account bool
		picks   []provider.TestPick
		want    bool
	}{
		{"two accounts on", true, two, true},
		{"one on, one off", true, oneOff, false},
		{"one account", true, nil, false},
		{"two keys", false, two, false},
	} {
		if got := servedCheckable(c.account, c.picks); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
