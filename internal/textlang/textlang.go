// Package textlang tells which of magpie's languages a text is written in:
// Of always answers, for a reply in the reader's own language, and Only is
// whether a text is surely in one, for leaving out its translation.
package textlang

import (
	"strings"
	"unicode"
)

// The languages told apart, by the locale the GUI names them by.
const (
	EN   = "en"
	ZH   = "zh"
	ZHTW = "zh-TW"
	JA   = "ja"
	KO   = "ko"
	DE   = "de"
)

// Characters only one of Chinese's two scripts writes, among its most
// common: 这 and 這 are the same word.
const (
	simplifiedOnly  = "这个们说来为会时对过还后么样没问题请帮发现开关应该实际导吗"
	traditionalOnly = "這個們說來為會時對過還後麼樣沒問題請幫發現開關應該實際導嗎"
)

// germanWords and englishWords are each language's most common words, for
// Latin text to be told apart by.
var (
	germanWords  = wordSet("der die das und nicht ist ich du wir mit ein eine einen zu auf für bitte kannst warum wie noch auch es den dem sich aber oder wenn dass")
	englishWords = wordSet("the and is not i you we with a an to on for please can why how still also it this that of or if but what")
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// letters are how many of a text's characters each script writes: han's
// simp and trad are the common ones only one of Chinese's scripts has.
type letters struct{ han, kana, hangul, simp, trad int }

func lettersOf(s string) (n letters) {
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r) && r != 'ー' && r != '・':
			n.kana++
		case unicode.Is(unicode.Hangul, r):
			n.hangul++
		case unicode.Is(unicode.Han, r):
			n.han++
			if strings.ContainsRune(simplifiedOnly, r) {
				n.simp++
			} else if strings.ContainsRune(traditionalOnly, r) {
				n.trad++
			}
		}
	}
	return n
}

// Of is the language s is written in, by its script: kana is Japanese,
// Hangul Korean, Han Chinese (Traditional when its common characters are),
// and Latin German when its common words are, else English. A mixed text
// is the first of those it has two characters of.
func Of(s string) string {
	// a word or two of another script (a name, a quoted error) doesn't
	// make the conversation that language
	switch n := lettersOf(s); {
	case n.kana >= 2:
		return JA
	case n.hangul >= 2:
		return KO
	case n.han >= 2:
		if n.trad > n.simp {
			return ZHTW
		}
		return ZH
	}
	de, en := 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if germanWords[w] {
			de++
		}
		if englishWords[w] {
			en++
		}
		if strings.ContainsAny(w, "äöüß") {
			de++
		}
	}
	if de >= 2 && de > en {
		return DE
	}
	return EN
}
