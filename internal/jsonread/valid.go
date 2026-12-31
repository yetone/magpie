package jsonread

import (
	"strings"
	"unsafe"

	"github.com/tidwall/gjson"
)

// MaxNest is how deep a text Valid and ValidBytes accept, encoding/json's
// maxNestingDepth.
const MaxNest = 10000

// Valid says whether s is valid JSON that nests no deeper than MaxNest.
//
// It is what magpie asks instead of gjson.Valid, which calls itself for each
// level with no end to it: a few megabytes of "[" fill a goroutine's whole
// stack, and Go ends the process there, which no recover catches. What is
// asked about here is a request's or a reply's, so anyone who may send
// either could end magpie (TestGjsonValidIsAskedHere).
func Valid(s string) bool {
	return !tooDeep(s) && gjson.Valid(s)
}

// ValidBytes is Valid for bytes.
func ValidBytes(b []byte) bool {
	return !tooDeep(unsafe.String(unsafe.SliceData(b), len(b))) && gjson.ValidBytes(b)
}

// tooDeep says whether s nests deeper than MaxNest. It counts right up to the
// first place where s stops being JSON, which is as far as gjson reads.
func tooDeep(s string) bool {
	if len(s) <= MaxNest {
		return false
	}
	// most texts don't hold that many brackets at all, and counting them is
	// far quicker than telling a string's from the others
	if strings.Count(s, "[")+strings.Count(s, "{") <= MaxNest {
		return false
	}
	deep := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '{':
			if deep++; deep > MaxNest {
				return true
			}
		case ']', '}':
			deep--
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		}
	}
	return false
}
