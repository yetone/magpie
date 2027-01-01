package cli

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie quota's table holds what a vendor or plugin said: its plan, a
// window's name and text, a balance in its own words. An ESC in any of
// them reached the terminal as it came, so it could set the clipboard
// (OSC 52) or the title, or clear the screen.
func TestQuotaTableDropsControlCharacters(t *testing.T) {
	const osc52 = "\x1b]52;c;cm0gLXJmIH4=\x07"
	bal := 12.0
	qs := []provider.Quota{{
		Provider: "plug", Kind: "subscription", Plan: "Pro" + osc52, User: "a@x.com\x1b]0;t\x07",
		Windows: []provider.QuotaSpan{
			{Name: "month" + osc52, Balance: &bal, BalanceText: "12 credits\x1b[2J"},
			{Name: "daily", Text: true, Display: "3 left\x9b2J"},
		},
		Balance: "$3" + osc52,
	}}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	printQuotas(qs, nil)
	w.Close()
	os.Stdout = old
	out := string(<-done)
	for _, c := range []string{"\x07", "\u009b", "\x1b]", "\x1b[2J"} {
		if strings.Contains(out, c) {
			t.Errorf("the table holds %q: %q", c, out)
		}
	}
	if !strings.Contains(out, "12 credits") || !strings.Contains(out, "Pro") {
		t.Errorf("the table lost its words: %q", out)
	}
}
