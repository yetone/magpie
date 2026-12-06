package gateway

// How often each member of a group answered a turn the user then said was
// wrong: the next message of the conversation says the reply didn't work,
// missed what was asked, or asks the same again. The Routing page puts it
// on the group's card beside what routing saved, so a cheaper member that
// saves money by being corrected more often is seen to. Applied Compute's
// Shift-1 counts the same (a developer's negative feedback, which its
// router is trained to avoid); magpie reads it from the words alone, with
// nothing asked: a heuristic, which the card's tooltip says.
//
// A turn is counted for the member that answered the conversation last
// (turnRule.by) as the next turn begins, once: a retry of that turn's
// first request is the same turn. Kept in the routing history's folder,
// correctionsFile, for the week (weekStore).

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/provider"
)

const (
	correctionsFile = "corrections.json"
	// correctionShort is how long a message is read whole for a
	// correction; a longer one, a new ask that may quote an old error, by
	// its first correctionHead runes only
	correctionShort = 160
	correctionHead  = 60
	// correctionRepeat is how long a message the same as the one before
	// must be to be asked again, not a "go on" said twice
	correctionRepeat = 12
)

// correctionWords say the reply before didn't do what was asked, in the
// languages magpie speaks: lowercased, with ' for ’.
var correctionWords = []string{
	// en
	"didn't work", "did not work", "doesn't work", "does not work", "not working", "still not", "still fail",
	"still broken", "still the same", "still doesn't", "still does not", "still getting", "still get the",
	"that's wrong", "that is wrong", "this is wrong", "it's wrong", "wrong answer", "not what i asked",
	"not what i meant", "not what i wanted", "you didn't", "you did not", "you broke", "you missed",
	"same error", "same problem", "same issue", "try again", "nope",
	// zh, zh-TW
	"还是不行", "還是不行", "不行啊", "不对", "不對", "错了", "錯了", "没用", "沒用", "没有用", "沒有用",
	"还是报错", "還是報錯", "还是一样", "還是一樣", "还是有问题", "還是有問題", "不是我要的", "不是這個意思",
	"不是这个意思", "不是这样", "不是這樣", "没解决", "沒解決", "没有解决", "沒有解決", "又报错", "又報錯", "搞错", "搞錯", "重新来", "重新來",
	// ja
	"動かない", "動きません", "違います", "違うよ", "それは違う", "うまくいかない", "うまくいきません", "直ってない",
	"直っていない", "直りません", "まだエラー", "同じエラー",
	// de
	"funktioniert nicht", "funktioniert immer noch nicht", "geht nicht", "klappt nicht", "immer noch nicht",
	"ist falsch", "das ist nicht richtig", "gleiche fehler", "selbe fehler",
}

// correctionStarts say it at the start of a message only: "no, use the
// other one", where "no" further in is any no.
var correctionStarts = []string{"no,", "no.", "no!", "wrong", "nein,", "nein.", "いいえ", "不，", "不,"}

// corrects reports whether text, a user's message, says the reply before
// it went wrong, or asks again what before (the user's message before
// it) asked.
func corrects(text, before string) bool {
	s := correctionText(text)
	if s == "" {
		return false
	}
	if utf8.RuneCountInString(s) >= correctionRepeat && s == correctionText(before) {
		return true
	}
	for _, w := range correctionStarts {
		if strings.HasPrefix(s, w) {
			return true
		}
	}
	if r := []rune(s); len(r) > correctionShort {
		s = string(r[:correctionHead])
	}
	for _, w := range correctionWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// correctionText is a message as corrects reads it: one line, lowercased,
// a typographic apostrophe made plain.
func correctionText(s string) string {
	return strings.ReplaceAll(strings.ToLower(oneLine(s)), "’", "'")
}

// answerSample is one turn a member answered: when the next began (unix
// seconds), the member, and whether the user said it went wrong.
type answerSample struct {
	At        int64  `json:"t"`
	Member    string `json:"m"`
	Corrected bool   `json:"c,omitempty"`
}

var corrections = &weekStore[answerSample]{file: correctionsFile, at: func(s answerSample) int64 { return s.At }}

// noteTurn keeps that member answered a turn of group, and whether the
// next message corrected it, as that message began a turn at now.
func noteTurn(group, member string, corrected bool, now time.Time) {
	if member == "" {
		return
	}
	corrections.add(group, answerSample{At: now.Unix(), Member: member, Corrected: corrected}, now)
}

// noteCorrected counts the turn before req for the member of ms that
// answered it (by), corrected when req's message says it went wrong; no
// answer known from a member, nothing.
func noteCorrected(group string, ms []provider.Member, by answeredBy, req *Request, now time.Time) {
	i := slices.IndexFunc(ms, by.of)
	if i < 0 {
		return
	}
	at, text := lastSaid(req, len(req.Messages))
	if at < 0 {
		return
	}
	_, before := lastSaid(req, at)
	noteTurn(group, ms[i].ID, corrects(text, before), now)
}

// Corrected is how often a member's answers were corrected over the last
// 7 days: the turns it answered that a next message followed, and how
// many of those the message said went wrong.
type Corrected struct {
	Member    string `json:"member"`
	Turns     int    `json:"turns"`
	Corrected int    `json:"corrected"`
}

// GroupCorrections is Corrected for each member of group with a turn in
// the week up to now, the one with the most turns first; nil for none.
func GroupCorrections(group string, now time.Time) []Corrected {
	var out []Corrected
	at := map[string]int{}
	for _, s := range corrections.week(group, now) {
		i, ok := at[s.Member]
		if !ok {
			i = len(out)
			at[s.Member] = i
			out = append(out, Corrected{Member: s.Member})
		}
		out[i].Turns++
		if s.Corrected {
			out[i].Corrected++
		}
	}
	// most turns first, the first answered first among equals
	slices.SortStableFunc(out, func(a, b Corrected) int { return b.Turns - a.Turns })
	return out
}
