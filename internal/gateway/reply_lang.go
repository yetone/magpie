package gateway

import (
	"strings"
	"sync/atomic"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/textlang"
)

// A text the gateway answers with itself, as the tool loop's notice, is
// read by the person at the agent, in the conversation's own language
// (tenacious_eagle_96548 on Discord: a Chinese conversation got an English
// notice). conversationLang tells the language from what the user wrote
// (textlang.Of).

// Languages a gateway text is written in.
const (
	langEN   = textlang.EN
	langZH   = textlang.ZH
	langZHTW = textlang.ZHTW
	langJA   = textlang.JA
	langKO   = textlang.KO
	langDE   = textlang.DE
)

// langSample is how much of the user's newest words are read: enough for
// a few asks, little next to a request that carries a whole conversation.
const langSample = 4000

// conversationLang is the language the user writes body's conversation
// in, from the user's own words, newest first: not the agent's prompt, a
// tool's output (a file read, a log) or what the agent adds to a user turn
// in a tag of its own (<system-reminder>, <environment_context>).
func conversationLang(from provider.Protocol, body []byte) string {
	return textlang.Of(langWords(from, body))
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
