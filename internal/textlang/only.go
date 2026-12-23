package textlang

import (
	"strings"
	"unicode"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// Only is whether s is surely written in lang and in no other language, so
// that whoever reads lang can read all of it. Where Of has to answer, Only
// may doubt: a wrong yes leaves its reader a text they can't read with
// nothing saying so, while a wrong no only has a model give the text back.
// So any sign of another language is a no, and so is a text too short or
// too full of names to tell. English names in a Chinese, Japanese or Korean
// text (PDF, Docker Compose) aren't such a sign; an English sentence beside
// it, as a skill's that quotes what its user may say in Chinese, is.
// English is never told: a Latin text could be any of many languages.
func Only(lang, s string) bool {
	if lang == DE {
		return Of(s) == DE && germanOnly(s)
	}
	n := lettersOf(s)
	names, prose := latinWords(s)
	if own := n.han + n.kana + n.hangul; prose < 0 || own < 4 || own <= names+prose || own <= 3*prose {
		return false
	}
	switch lang {
	case ZH:
		return n.kana == 0 && n.hangul == 0 && hanIn(simplifiedchinese.HZGB2312, s)
	case ZHTW:
		// a text whose characters both scripts write is Simplified as
		// likely as not
		return n.kana == 0 && n.hangul == 0 && hanIn(traditionalchinese.Big5, s) && !hanIn(simplifiedchinese.HZGB2312, s)
	case JA:
		return n.hangul == 0 && n.kana >= 2 && 2*n.kana >= n.han && hanIn(japanese.ShiftJIS, s)
	case KO:
		return n.kana == 0 && n.hangul > n.han
	}
	return false
}

// hanIn is whether the character set a script is written in has every Han
// character of s: GB 2312 has the simplified ones and Big5 the traditional
// ones, so 这 is only in the first and 這 only in the second.
func hanIn(set encoding.Encoding, s string) bool {
	_, err := set.NewEncoder().String(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Han, r) {
			return r
		}
		return -1
	}, s))
	return err == nil
}

// englishSays is whether w is a word an English sentence has and a name
// hasn't: one of englishWords, or one a description uses.
func englishSays(w string) bool { return englishWords[w] || englishDescribes[w] }

var englishDescribes = wordSet("in when use uses using from by are as its your user")

// latinWords counts s's words in Latin letters: names (PDF, FastAPI, a
// file's path) and prose, the ones all in lower case. An English sentence's
// own word makes prose -1.
func latinWords(s string) (names, prose int) {
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.Is(unicode.Latin, r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./+#@", r)
	}) {
		w = strings.Trim(w, "-_./+#@")
		switch {
		case englishSays(strings.ToLower(w)):
			return names, -1
		case strings.IndexFunc(w, unicode.IsLetter) < 0:
		case strings.IndexFunc(w, func(r rune) bool { return !unicode.IsLower(r) }) < 0:
			prose++
		default:
			names++
		}
	}
	return names, prose
}

// germanSays are common German words that English, Dutch, French and the
// Scandinavian languages don't write, as some of germanWords are (die, der,
// den, es).
var germanSays = wordSet("und nicht ist ich wir mit ein eine einen einem einer zu auf für aus bei oder wenn dass das dem im vom zum zur sowie werden wird durch über nach")

// germanOnly is whether s is German and not a neighbour of it: three of
// German's own words or ones with an umlaut, and few English ones. A few
// words with none of them ("PDF-Dateien zusammenfassen") can't be told, so
// they aren't.
func germanOnly(s string) bool {
	said, umlauts, english := map[string]bool{}, map[string]bool{}, 0
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		l := strings.ToLower(w)
		switch {
		case w == strings.ToUpper(w): // MIT, the licence
		case germanSays[l]:
			said[l] = true
		case strings.ContainsAny(l, "äöüß"):
			umlauts[l] = true
		case englishSays(l):
			english++
		}
	}
	return len(said) >= 2 && len(said)+len(umlauts) >= 3 && len(said) > 2*english
}
