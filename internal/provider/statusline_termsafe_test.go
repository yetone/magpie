package provider

import (
	"strings"
	"testing"
	"time"
)

// What a plugin or vendor said about an account (a window's name, its
// text, a balance in its own words, the relay's balance) is printed into
// Claude Code's or Codex's terminal by the status line. An ESC in it set
// the clipboard (OSC 52) or the window's title, or cleared the screen.
func TestStatuslineDropsControlCharacters(t *testing.T) {
	const osc52 = "\x1b]52;c;cm0gLXJmIH4=\x07"
	bal := 12.0
	now := time.Now()
	qs := []Quota{{
		Provider: "plug", User: "a@x.com" + osc52, Kind: "subscription",
		Windows: []QuotaSpan{
			{Name: "month" + osc52, Balance: &bal, BalanceText: "12 credits" + osc52},
			{Name: "daily\x1b[2J", Text: true, Display: "3 left\x1b]0;owned\x07\x9b2J"},
			{Name: "5 hours", Used: 40},
		},
	}}
	for name, got := range map[string]string{
		"StatuslineText":              StatuslineText("model\x1b]0;t\x07", qs, nil, now),
		"CodexStatuslineCard":         CodexStatuslineCard(Quota{Provider: "relay", Kind: "balance", Balance: "$3" + osc52}, now),
		"CodexStatuslineCard windows": CodexStatuslineCard(qs[0], now),
	} {
		if strings.ContainsAny(got, "\x1b\x07\u009b") {
			t.Errorf("%s holds a control character: %q", name, got)
		}
	}
	if got := StatuslineText("", qs, nil, now); !strings.Contains(got, "12 credits") || !strings.Contains(got, "5h 40%") {
		t.Errorf("the line lost its figures: %q", got)
	}
}
