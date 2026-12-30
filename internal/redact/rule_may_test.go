package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// A rule's may is true of every text its pattern matches: the scan that
// skips a text never skips one the rule would have found something in.
func TestRuleMayHoldsForEveryMatch(t *testing.T) {
	texts := []string{
		"13800138000", "+86 13800138000", "call 15912345678 now",
		"110101199003074514", "id 11010119900307451X",
		"4111111111111111", "4111 1111 1111 1111", "5500-0000-0000-0004", "6011 0009 9013 9424 123",
		"aa:bb:cc:dd:ee:ff", "00-1A-2b-3C-4d-5E", "mac AA:BB:CC:DD:EE:FF.",
		"GB82WEST12345698765432", "GB82 WEST 1234 5698 7654 32", "DE89370400440532013000",
		"password=hunter22xx", `"api_key": "abcd1234efgh5678"`, "DB_PASS = s3cretvalue",
		`\"key\": \"oc_sk_abcdefghijklmnop\"`, "SERVICE_X_KEY:abcdefgh12",
	}
	r := rand.New(rand.NewPCG(1, 2))
	parts := []string{"0", "1", "3", "8", "9", "4", "5", "6", " ", "-", ":", "=", "A", "G", "B", "Z", "a", "f", "F", "x",
		"token", "key", "KEY", "_KEY", "pass", "secret", `"`, "'", "\\"}
	for range 200000 {
		var b strings.Builder
		for range 4 + r.IntN(40) {
			p := parts[r.IntN(len(parts))]
			if r.IntN(3) > 0 { // mostly digits, so long runs happen
				p = string(rune('0' + r.IntN(10)))
			}
			b.WriteString(p)
		}
		texts = append(texts, b.String())
	}
	matched := map[string]int{}
	for _, r := range rules {
		if r.may == nil && r.spots == nil || r.re == nil {
			continue
		}
		re := r.re.Regexp()
		for _, s := range texts {
			if !re.MatchString(s) {
				continue
			}
			matched[r.kind]++
			if !r.can(s) {
				t.Errorf("%s matches %q, and its may skips it", r.kind, s)
			}
		}
	}
	for _, k := range []string{"PHONE", "ID_CARD", "BANK_CARD", "MAC", "IBAN", "SECRET"} {
		if matched[k] == 0 {
			t.Errorf("no text matched %s: the test checked nothing of it", k)
		}
	}
	t.Logf("matches checked: %v", matched)
}

// A text with no long run of digits, no MAC's separators, no IBAN's start
// and no : or = is read by none of the patterns that have no word to look
// for: an agent's prose, a file's path, a tool's name, each too short to
// be remembered, ran them all on every turn.
func TestRulesWithNoWordSkipPlainText(t *testing.T) {
	prose := "body test request config function returns token model error, see the key in file 2024 v1.2"
	skips := map[string]bool{}
	for _, r := range rules {
		switch r.kind {
		case "PHONE", "ID_CARD", "BANK_CARD", "MAC", "IBAN":
		case "SECRET":
			if !r.field || len(r.markers) == 0 {
				continue
			}
		default:
			continue
		}
		if r.may == nil && r.spots == nil || r.can(prose) {
			t.Errorf("%s (%.40q) reads %q, which it can't match", r.kind, r.re.Regexp().String(), prose)
		}
		skips[r.kind] = true
	}
	if len(skips) != 6 {
		t.Errorf("rules looked at: %v", skips)
	}
}
