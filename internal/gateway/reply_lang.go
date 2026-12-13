package gateway

import (
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// A text the gateway answers with itself, as the tool loop's notice, is
// read by the person at the agent, in the conversation's own language
// (tenacious_eagle_96548 on Discord: a Chinese conversation got an English
// notice). conversationLang tells the language from what the user wrote,
// by its script: kana is Japanese, Hangul Korean, Han Chinese (Traditional
// when its common characters are), and Latin German when its common words
// are, else English. Those are the GUI's languages, and Korean.

// Languages a gateway text is written in.
const (
	langEN   = "en"
	langZH   = "zh"
	langZHTW = "zh-TW"
	langJA   = "ja"
	langKO   = "ko"
	langDE   = "de"
)

// langSample is how much of the user's newest words are read: enough for
// a few asks, little next to a request that carries a whole conversation.
const langSample = 4000

// conversationLang is the language the user writes body's conversation
// in, from the user's own words, newest first: not the agent's prompt, a
// tool's output (a file read, a log) or what the agent adds to a user turn
// in a tag of its own (<system-reminder>, <environment_context>).
func conversationLang(from provider.Protocol, body []byte) string {
	return langOf(langWords(from, body))
}

// convLang is body's conversation language, read the first time it is
// asked for. The loop guard wants it only for the notice of a loop it
// found, which most replies never have, and reading it walks the whole
// request for the user's turns: on every streamed try it was a parse of
// the conversation and ~55 KB a request (Claude Code's, a 12-230 KB
// conversation), for a language almost never used.
type convLang struct {
	from provider.Protocol
	body []byte
	lang string
	read bool
}

// convLangReads counts the requests whose language was read, for a test
// to tell it is read only for a loop.
var convLangReads atomic.Int64

// get is the language; a nil convLang's is the default's ("").
func (c *convLang) get() string {
	if c == nil {
		return ""
	}
	if !c.read {
		convLangReads.Add(1)
		c.lang, c.body, c.read = conversationLang(c.from, c.body), nil, true
	}
	return c.lang
}

// langWords is up to langSample runes of the user's words in body, the
// newest first.
func langWords(from provider.Protocol, body []byte) string {
	list := getIn(body, conversationKey[from])
	if list.Type == gjson.String { // Responses' input as one string
		return keptWords(list.String())
	}
	if !list.IsArray() {
		return ""
	}
	items := list.Array()
	var b strings.Builder
	n := 0
	add := func(s string) {
		s = keptWords(s)
		if s == "" || n >= langSample {
			return
		}
		// its first runes, counted where they lie: s as []rune was four
		// times a pasted text's size to keep 4000 of them, on each
		// streamed try (a 26 MB text took ~100 MB, precis1onz on X)
		k, cut := 0, len(s)
		for i := range s {
			if k == langSample-n {
				cut = i
				break
			}
			k++
		}
		n += k
		s = s[:cut]
		b.WriteString(s)
		b.WriteByte('\n')
	}
	for i := len(items) - 1; i >= 0 && n < langSample; i-- {
		it := items[i]
		if it.Get("role").String() != "user" {
			continue
		}
		parts := it.Get("content")
		if from == provider.Gemini {
			parts = it.Get("parts")
		}
		if parts.Type == gjson.String {
			add(parts.String())
			continue
		}
		parts.ForEach(func(_, p gjson.Result) bool {
			switch p.Get("type").String() {
			case "", "text", "input_text":
				add(p.Get("text").String())
			}
			return n < langSample
		})
	}
	return b.String()
}

// keptWords is s unless it is all one tagged block an agent adds to a user
// turn (<system-reminder>…</system-reminder>), which isn't the user's.
func keptWords(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">") {
		return ""
	}
	return t
}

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

// langOf is the language s is written in, by its script.
func langOf(s string) string {
	var han, kana, hangul, simp, trad int
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r) && r != 'ー' && r != '・':
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
			if strings.ContainsRune(simplifiedOnly, r) {
				simp++
			} else if strings.ContainsRune(traditionalOnly, r) {
				trad++
			}
		}
	}
	// a word or two of another script (a name, a quoted error) doesn't
	// make the conversation that language
	switch {
	case kana >= 2:
		return langJA
	case hangul >= 2:
		return langKO
	case han >= 2:
		if trad > simp {
			return langZHTW
		}
		return langZH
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
		return langDE
	}
	return langEN
}
