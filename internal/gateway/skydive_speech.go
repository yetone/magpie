package gateway

// In which language what is said to a session another model works is written
// down. A transcription model told none hears it for itself, and of a few
// words it is often wrong: short Chinese comes back as Korean or Japanese,
// and the task goes wrong with it (#11427). Told one, it writes that one
// whatever is spoken, so a language the user didn't choose is no more than
// a guess, and someone who has magpie in one and speaks another would be
// heard worse than before.
//
// So a language they chose is sent with every piece, and else none is: only
// when what comes back is Chinese, Japanese or Korean, and theirs is
// another of the three, is it asked for once more in theirs. Those three
// are told apart by their script, and are the ones taken for each other.
// Nobody else is asked about twice, and what comes back in any other
// language stands.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// skydiveAgain is how long a second answer may take: the first is there,
// and the user waits.
const skydiveAgain = 8 * time.Second

// skydiveSpeech is what a session is told of its user's languages. Its zero
// value is nothing.
type skydiveSpeech struct {
	chosen string   // the one they chose
	theirs []string // else the ones of zh, ja and ko they use, the first first
	// refused is that the transcriber takes no language. The ear asks for
	// one piece at a time.
	refused bool
}

// skydiveSpoken reads it from an offer.
func skydiveSpoken(body []byte) (l skydiveSpeech) {
	said := gjson.GetBytes(body, "session."+turn.SpeechKey)
	if l.chosen = said.Get("language").Str; len(l.chosen) != 2 || strings.Trim(l.chosen, "abcdefghijklmnopqrstuvwxyz") != "" {
		l.chosen = ""
	}
	// where they live counts when none of their languages is one of the
	// three: many a Mac in China is in English (en-CN)
	var lives []string
	for _, v := range said.Get("known").Array() {
		tag := strings.FieldsFunc(strings.ToLower(v.Str), func(c rune) bool { return c == '-' || c == '_' })
		if len(tag) == 0 {
			continue
		}
		switch tag[0] {
		case "zh", "yue", "cmn":
			l.theirs = append(l.theirs, "zh")
		case "ja", "ko":
			l.theirs = append(l.theirs, tag[0])
		}
		switch tag[len(tag)-1] {
		case "cn", "tw", "hk", "mo":
			lives = append(lives, "zh")
		case "jp":
			lives = append(lives, "ja")
		case "kr":
			lives = append(lives, "ko")
		}
	}
	if l.theirs == nil {
		l.theirs = lives
	}
	return l
}

// misheard is the language to ask for text again in, "" when it may be what
// they said.
func (l *skydiveSpeech) misheard(text string) string {
	if len(l.theirs) == 0 {
		return ""
	}
	switch in := eastAsian(text); {
	case in == "" || slices.Contains(l.theirs, in):
		return ""
	case in == "zh" && slices.Contains(l.theirs, "ja"):
		return "" // Japanese may be all Han
	}
	return l.theirs[0]
}

// eastAsian is which of zh, ja and ko text is in, "" for any other: a name
// or two in one of them makes a sentence no less English.
func eastAsian(text string) string {
	var han, kana, hangul, words int
	other := false // in a word of another script
	for _, c := range text {
		was := other
		other = false
		switch {
		case unicode.Is(unicode.Han, c):
			han++
		case unicode.In(c, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Hangul, c):
			hangul++
		case unicode.IsLetter(c), was && (unicode.IsMark(c) || c == '\'' || c == '’'):
			if other = true; !was {
				words++
			}
		}
	}
	in, n := "zh", han
	switch {
	case hangul > han+kana:
		in, n = "ko", hangul
	case kana*4 >= han:
		in, n = "ja", han+kana
	}
	if n <= 2*words {
		return ""
	}
	return in
}

// words asks what is said in a WAV file.
func (t *skydiveSession) words(ctx context.Context, wav []byte) (string, error) {
	if l := t.speech.chosen; l != "" && !t.speech.refused {
		text, err := t.wordsIn(ctx, wav, l)
		if !refusesLanguage(err) {
			return text, err
		}
		// or the piece itself, which is then refused again
		if text, err = t.wordsIn(ctx, wav, ""); err == nil {
			t.speech.refused = true
			t.said("the speech-to-text model takes no language: it is asked without one")
		}
		return text, err
	}
	text, err := t.wordsIn(ctx, wav, "")
	l := t.speech.misheard(text)
	if err != nil || l == "" || t.speech.refused {
		return text, err
	}
	soon, stop := context.WithTimeout(ctx, skydiveAgain)
	defer stop()
	again, err := t.wordsIn(soon, wav, l)
	switch {
	case err == nil && strings.TrimSpace(again) != "" && t.speech.misheard(again) == "":
		t.said("what was said was written down in another language than the user's, and was asked for again in theirs")
		return again, nil
	case refusesLanguage(err):
		t.speech.refused = true
	}
	return text, nil // it has that much
}

// refusesLanguage is whether err is what a transcriber answers to a field it
// doesn't take, among other things.
func refusesLanguage(err error) bool {
	said := skydiveSaid{}
	return errors.As(err, &said) && (said.code == "HTTP 400" || said.code == "HTTP 422")
}

// said notes one of the gateway's own lines, which has none of the user's
// words.
func (t *skydiveSession) said(line string) {
	<-t.ready
	t.notes.say(line)
	SkydiveRecord.Add("gateway: %s", line)
}
