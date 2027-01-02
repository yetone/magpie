package redact

import (
	"regexp"
	"slices"
)

// HoldsAnyCase says of a text whether it holds a secret, personal data, or
// what o's words and rules name, whatever case it is written in. It is for
// a text kept in lower case (a memory thrown away, internal/memory's norm):
// Mask looks for the user's words and rules as they are written, and for a
// vendor's key by its capitals (AKIA…), so it would let the same text
// through that it masks as it was first written. Nothing is remembered
// (Places).
//
// It would rather say yes: a long run of letters and digits together is a
// key for all it can tell.
func HoldsAnyCase(o Options) func(text string) bool {
	var own []*regexp.Regexp
	for _, r := range o.Rules {
		if r.Prefix != "" {
			r.Regex, r.Prefix = regexp.QuoteMeta(r.Prefix)+prefixTail, ""
		}
		r.Regex = "(?i:" + r.Regex + ")"
		// one that doesn't work, or matches nothing at all, masks nothing
		// either (customRules)
		if re, err := r.compile(); err == nil && !re.MatchString("") {
			own = append(own, re)
		}
	}
	o.Rules = nil
	o.Secrets, o.Personal = true, true
	o.WordsAnyCase, o.WordsWhole = true, false
	return func(text string) bool {
		return keyRun(text) ||
			slices.ContainsFunc(own, func(re *regexp.Regexp) bool { return re.MatchString(text) }) ||
			len(Places(text, o)) > 0
	}
}

// keyRunMin is how long a run of letters and digits is to be a key.
const keyRunMin = 16

// keyRun says s has a run of keyRunMin or more ASCII letters, digits and _
// with both a letter and a digit in it.
func keyRun(s string) bool {
	n, letter, digit := 0, false, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			digit = true
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			letter = true
		case c == '_':
		default:
			n, letter, digit = 0, false, false
			continue
		}
		if n++; n >= keyRunMin && letter && digit {
			return true
		}
	}
	return false
}
