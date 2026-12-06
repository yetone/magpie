package cli

import (
	"errors"
	"testing"
)

// `gateway-key limit <id> account --account … --window …` is a limit that
// follows that account's window (ljayic on X); one without either, or
// either on another period, is refused.
func TestParseAccountWindowLimit(t *testing.T) {
	usage := errors.New("usage")
	l, err := parseKeyLimit("account", []string{"--account", "codex/me@example.com", "--window=5h", "--tokens", "2m"}, usage)
	if err != nil || l.Period != "account" || l.Account != "codex/me@example.com" || l.AccountWindow != "5h" || l.Tokens != 2000000 {
		t.Fatalf("%+v %v", l, err)
	}
	for _, args := range [][]string{
		{"--account", "codex/me@example.com", "--tokens", "2m"},
		{"--window", "5h", "--tokens", "2m"},
	} {
		if l, err := parseKeyLimit("account", args, usage); err == nil {
			t.Errorf("%v taken: %+v", args, l)
		}
	}
	if l, err := parseKeyLimit("week", []string{"--window", "5h", "--tokens", "2m"}, usage); err == nil {
		t.Errorf("--window on a week taken: %+v", l)
	}
}

// --stop-at stops an account limit's key at a share of the account's
// window (pppuuu on Discord): 80 or 80%, a limit alone, and refused out
// of 1 to 100 or on another period.
func TestParseAccountStopAt(t *testing.T) {
	usage := errors.New("usage")
	for _, v := range []string{"80", "80%", "--stop-at=80"} {
		args := []string{"--account", "codex/me@example.com", "--window", "Weekly", "--stop-at", v}
		if v == "--stop-at=80" {
			args = []string{"--account", "codex/me@example.com", "--window", "Weekly", v}
		}
		l, err := parseKeyLimit("account", args, usage)
		if err != nil || l.UsedPct != 80 || l.Tokens != 0 || l.Cost != 0 {
			t.Fatalf("%s: %+v %v", v, l, err)
		}
	}
	for _, v := range []string{"0", "101", "8o", "-5", "80.5"} {
		if l, err := parseKeyLimit("account", []string{"--account", "codex/me@example.com", "--window", "Weekly", "--stop-at", v}, usage); err == nil {
			t.Errorf("--stop-at %s taken: %+v", v, l)
		}
	}
	if l, err := parseKeyLimit("week", []string{"--stop-at", "80"}, usage); err == nil {
		t.Errorf("--stop-at on a week taken: %+v", l)
	}
}
