package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

const usccAlphabet = "0123456789ABCDEFGHJKLMNPQRTUWXY"

// A label or explicit field name identifies an organization code in text.
// Only the value is captured, so field names and punctuation stay readable.
var usccText = lazyre.New(`(?:统一社会信用代码|統一社會信用代碼|(?i:\b(?:unified[ _-]?social[ _-]?credit[ _-]?code|uscc)\b))` +
	`["']?[ \t\x{3000}]*(?:[:：=][ \t\x{3000}]*|[ \t\x{3000}]+)["']?((?i:[` + usccAlphabet + `]{18}))`)

func usccKey(key string) bool {
	switch strings.ToLower(key) {
	case "统一社会信用代码", "統一社會信用代碼", "uscc", "unifiedsocialcreditcode", "unified_social_credit_code", "unified-social-credit-code", "unified social credit code":
		return true
	}
	return false
}

// GB 32100 checks the 17 data characters modulo 31 with weights 3^i.
// Positions 3 to 8 are the registration authority's six-digit area code.
func usccOK(code string) bool {
	if len(code) != 18 {
		return false
	}
	upper := strings.ToUpper(code)
	if len(upper) != len(code) {
		return false
	}
	const modulus = len(usccAlphabet)
	sum, weight := 0, 1
	for i := range 17 {
		v := strings.IndexByte(usccAlphabet, upper[i])
		if v < 0 || (i >= 2 && i < 8 && v >= 10) {
			return false
		}
		sum += v * weight
		weight = (weight * 3) % modulus
	}
	return upper[17] == usccAlphabet[(modulus-sum%modulus)%modulus]
}
