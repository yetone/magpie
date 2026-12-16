package settings

import (
	"fmt"
	"strconv"
	"strings"
)

// RetryCountMost is the most times RetryCount (and a provider's own)
// asks a failed request again in place.
const RetryCountMost = 10

// CodeSpan is one status of a list of them as written, or a range of
// them, both ends in it: "429" is {429, 429}, "500-599" {500, 599}.
type CodeSpan struct{ From, To int }

// ParseCodes reads a list of HTTP statuses as the user writes it (#10287,
// HeavenZhi on X): single codes and ranges, "429, 500-599", split by
// commas, spaces or semicolons. "" is no list. Each code is 400 to 599:
// only a failure is asked again or passed on.
func ParseCodes(s string) ([]CodeSpan, error) {
	var out []CodeSpan
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '，' || r == '、' || r == ' ' || r == '\t' || r == '\n'
	}) {
		from, to, ranged := strings.Cut(w, "-")
		a, err := strconv.Atoi(strings.TrimSpace(from))
		b := a
		if err == nil && ranged {
			b, err = strconv.Atoi(strings.TrimSpace(to))
		}
		if err != nil || a < 400 || b > 599 || b < a {
			return nil, fmt.Errorf("a status code is 400 to 599, or a range of them as 500-599, not %q", w)
		}
		out = append(out, CodeSpan{a, b})
	}
	return out, nil
}

// CodesHave says whether code is in spans.
func CodesHave(spans []CodeSpan, code int) bool {
	for _, s := range spans {
		if code >= s.From && code <= s.To {
			return true
		}
	}
	return false
}

// RetryRulesOK says what is wrong with a count of retries and two lists
// of codes (Settings' RetryCount, RetryCodes and PassCodes, a provider's
// own), nil when nothing is.
func RetryRulesOK(count *int, retry, pass string) error {
	if count != nil && (*count < 0 || *count > RetryCountMost) {
		return fmt.Errorf("retries are 0 to %d, not %d", RetryCountMost, *count)
	}
	for _, s := range []string{retry, pass} {
		if _, err := ParseCodes(s); err != nil {
			return err
		}
	}
	return nil
}
