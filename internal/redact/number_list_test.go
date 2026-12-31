package redact_test

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// TestListOfPortsIsNoAccount gives masking a model that takes a list of
// numbers for one account's or one phone's, as the local model took the
// ports of sppp's command (Discord, 12-31).
func TestListOfPortsIsNoAccount(t *testing.T) {
	loop := `for p in 1080 7890 7891 7897 10808 20170; do timeout 2 bash -c "</dev/tcp/127.0.0.1/$p" 2>/dev/null && echo "open: $p"; done`
	for _, c := range []struct {
		name, text, value, kind string
		mask                    bool
	}{
		{"loop", loop, "1080 7890 7891 7897 10808 20170", "ACCOUNT", false},
		{"loop as a phone", loop, "1080 7890 7891", "PHONE", false},
		{"part of the loop's list", loop, "7890 7891 7897", "ACCOUNT", false},
		// four digits each, as a card's groups are
		{"loop, one length", "for port in 3000 5173 8000 8080\ndo nc -z localhost $port; done", "3000 5173 8000 8080", "ACCOUNT", false},
		{"loop in a tool call's JSON", `{"command":"for port in 3000 5173 8000 8080\ndo nc -z localhost $port; done"}`, "3000 5173 8000 8080", "ACCOUNT", false},
		{"array", "PORTS=(3000 5173 8000 8080)\nnc -z localhost ${PORTS[0]}", "3000 5173 8000 8080", "ACCOUNT", false},
		{"in a sentence", "Nothing listens on 80 443 1080 7890 10808 on this computer.", "80 443 1080 7890 10808", "ACCOUNT", false},

		{"a bank's groups", "Send it to 6222 0212 3456 7890 123 today.", "6222 0212 3456 7890 123", "ACCOUNT", true},
		{"a French account", "Send it to 30006 00001 12345678901 89 today.", "30006 00001 12345678901 89", "ACCOUNT", true},
		{"a card whose groups go up", "Use 4012 5105 6011 8888 today.", "4012 5105 6011 8888", "ACCOUNT", true},
		{"a loop over accounts", "for n in 6222021234567890123 6217001234567890456; do pay $n; done", "6222021234567890123 6217001234567890456", "ACCOUNT", true},
		{"a loop that says card", "for card in 4111 1111 1111 1111; do echo $card; done", "4111 1111 1111 1111", "ACCOUNT", true},
		{"a phone that goes up", "Ring 1 415 555 2671 today.", "1 415 555 2671", "PHONE", true},
		{"a phone after for and in", "Ask for Ann in 415 555 2671 or later.", "415 555 2671", "PHONE", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			redact.Forget()
			model := func(texts []string) [][]redact.Found {
				out := make([][]redact.Found, len(texts))
				for i, s := range texts {
					if a := strings.Index(s, c.value); a >= 0 {
						out[i] = []redact.Found{{Start: a, End: a + len(c.value), Label: map[string]string{"ACCOUNT": "account_number", "PHONE": "private_phone"}[c.kind], Score: 1}}
					}
				}
				return out
			}
			got := redact.Preview(c.text, redact.Options{Personal: true, Model: model})
			if masked := !strings.Contains(got, c.value); masked != c.mask {
				t.Errorf("%s %q masked: %v, want %v\n%s", c.kind, c.value, masked, c.mask, got)
			}
		})
	}
}
