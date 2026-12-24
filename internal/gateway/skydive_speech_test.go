package gateway

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/skydive/turn"
)

var skydiveFormLanguage = regexp.MustCompile(`name="language(?:\[\])?"\r\n\r\n([^\r]*)`)

// askedIn is the language each piece was asked for in, "-" for none.
func (v *skydiveScribe) askedIn() string {
	var l []string
	for _, form := range v.all() {
		in := "-"
		if m := skydiveFormLanguage.FindStringSubmatch(form); m != nil {
			in = m[1]
		}
		l = append(l, in)
	}
	return strings.Join(l, " ")
}

// skydiveWriter is a session of a user who speaks as speech says, with what
// the transcriber answers one ask after the other.
func skydiveWriter(t *testing.T, speech string, answers ...string) (*skydiveSession, *skydiveScribe) {
	t.Helper()
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return nil, 0, "" })
	scribe := skydiveScribes(t, func(n int) (int, string) {
		if n > len(answers) {
			return 500, `{"error":{"message":"asked too often"}}`
		}
		switch a := answers[n-1]; a {
		case "400", "422":
			return int(gjson.Parse(a).Int()), `{"error":{"message":"Unknown field: language"}}`
		case "500":
			return 500, `{"error":{"message":"down"}}`
		default:
			return 200, `{"text":` + string(mustJSON(a)) + `}`
		}
	})
	ready := make(chan struct{})
	close(ready)
	r := httptest.NewRequest("POST", "/v1"+skydivePath, nil)
	return &skydiveSession{r: r, from: &socketOrigin{req: r, via: s.Handler()}, ready: ready,
		notes: &skydiveNotes{start: time.Now(), keep: true}, speech: skydiveSpoken([]byte(`{"session":{"` + turn.SpeechKey + `":` + speech + `}}`))}, scribe
}

// Short Chinese that comes back as Korean or Japanese is asked for again in
// the user's own language, and nobody is heard worse for it (#11427).
func TestSkydiveHeardInTheirLanguage(t *testing.T) {
	const zh, ja, ko, en = "打开邮件", "メールを開いて", "메일 열어 줘", "open the mail"
	for _, c := range []struct {
		name, speech string
		answers      []string
		want, asked  string
	}{
		{"as Korean", `{"known":["zh","en-US"]}`, []string{ko, zh}, zh, "- zh"},
		{"as Japanese", `{"known":["en","zh-Hans-CN"]}`, []string{ja, zh}, zh, "- zh"},
		{"Traditional", `{"known":["zh-Hant-TW"]}`, []string{ko, zh}, zh, "- zh"},
		{"Cantonese", `{"known":["yue-Hant-HK"]}`, []string{ko, zh}, zh, "- zh"},
		{"an English Mac in China", `{"known":["en-CN"]}`, []string{ko, zh}, zh, "- zh"},
		{"Korean as Chinese", `{"known":["ko-KR"]}`, []string{zh, ko}, ko, "- ko"},
		{"Japanese as Korean", `{"known":["ja"]}`, []string{ko, ja}, ja, "- ja"},
		// what may be what they said stands
		{"Chinese", `{"known":["zh"]}`, []string{zh}, zh, "-"},
		{"English in a Chinese magpie", `{"known":["zh"]}`, []string{en}, en, "-"},
		{"another language", `{"known":["zh"]}`, []string{"открой почту"}, "открой почту", "-"},
		{"an app's name", `{"known":["ko"]}`, []string{"open 微信 and say hello"}, "open 微信 and say hello", "-"},
		{"both are theirs", `{"known":["zh","ja","en"]}`, []string{ja}, ja, "-"},
		{"Han alone, to a Japanese speaker", `{"known":["ja"]}`, []string{"天気予報"}, "天気予報", "-"},
		{"an English Mac", `{"known":["en-US"]}`, []string{ko}, ko, "-"},
		{"a Chinese speaker in Korea", `{"known":["zh-Hans-KR"]}`, []string{ko, zh}, zh, "- zh"},
		{"an older client", `null`, []string{ko}, ko, "-"},
		{"nothing said", `{"known":["zh"]}`, []string{""}, "", "-"},
		// a second answer that is none leaves the first
		{"again as Korean", `{"known":["zh"]}`, []string{ko, ko}, ko, "- zh"},
		{"again nothing", `{"known":["zh"]}`, []string{ko, ""}, ko, "- zh"},
		{"again down", `{"known":["zh"]}`, []string{ko, "500"}, ko, "- zh"},
		{"again refused", `{"known":["zh"]}`, []string{ko, "400"}, ko, "- zh"},
		// chosen, it is sent, and what comes back stands
		{"chosen", `{"language":"de"}`, []string{ko}, ko, "de"},
		{"chosen, with the rest", `{"language":"ko","known":["zh"]}`, []string{ko}, ko, "ko"},
		{"no code", `{"language":"zh-CN\n"}`, []string{zh}, zh, "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			talk, scribe := skydiveWriter(t, c.speech, c.answers...)
			if got, err := talk.words(t.Context(), []byte("RIFF")); got != c.want || err != nil {
				t.Errorf("wrote down %q, %v; want %q", got, err, c.want)
			}
			if got := scribe.askedIn(); got != c.asked {
				t.Errorf("asked in %q, want %q", got, c.asked)
			}
			noted, _ := talk.notes.Text()
			if strings.ContainsAny(noted, "打开邮件メールを開いて메일열어줘") || strings.Contains(noted, en) {
				t.Errorf("what was said is noted: %q", noted)
			}
			if again := strings.Contains(noted, "asked for again in theirs"); again != (c.want != c.answers[0] && c.speech != "null") {
				t.Errorf("noted as %q", noted)
			}
		})
	}
}

// A transcriber that takes no language works as it did without one, and is
// asked with one no more.
func TestSkydiveLanguageRefused(t *testing.T) {
	for _, code := range []string{"400", "422"} {
		talk, scribe := skydiveWriter(t, `{"language":"zh"}`, code, "一", "二")
		for _, want := range []string{"一", "二"} {
			if got, err := talk.words(t.Context(), []byte("RIFF")); got != want || err != nil {
				t.Errorf("%s: wrote down %q, %v; want %q", code, got, err, want)
			}
		}
		if got := scribe.askedIn(); got != "zh - -" {
			t.Errorf("%s: asked in %q", code, got)
		}
	}
	// the piece was refused, not the language
	talk, scribe := skydiveWriter(t, `{"language":"zh"}`, "400", "400", "二")
	if got, err := talk.words(t.Context(), []byte("RIFF")); err == nil {
		t.Errorf("wrote down %q", got)
	}
	if got, err := talk.words(t.Context(), []byte("RIFF")); got != "二" || err != nil {
		t.Errorf("then wrote down %q, %v", got, err)
	}
	if got := scribe.askedIn(); got != "zh - zh" {
		t.Errorf("asked in %q", got)
	}
	// down, it is asked once, as before
	talk, scribe = skydiveWriter(t, `{"language":"zh"}`, "500", "500", "500", "500", "500")
	if got, err := talk.words(t.Context(), []byte("RIFF")); err == nil || strings.Contains(scribe.askedIn(), "-") {
		t.Errorf("wrote down %q, asked in %q", got, scribe.askedIn())
	}
	// and one that wouldn't write in theirs isn't asked to twice
	talk, scribe = skydiveWriter(t, `{"known":["zh"]}`, "메일", "400", "메일")
	for range 2 {
		if got, err := talk.words(t.Context(), []byte("RIFF")); got != "메일" || err != nil {
			t.Errorf("wrote down %q, %v", got, err)
		}
	}
	if got := scribe.askedIn(); got != "- zh -" {
		t.Errorf("asked in %q", got)
	}
}

// The languages an offer names reach the transcriber, and the model that
// works is told what was then written down.
func TestSkydiveVoiceInTheirLanguage(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	scribe := skydiveScribes(t, func(n int) (int, string) {
		if n == 1 {
			return 200, `{"text":"메일 열어 줘"}`
		}
		return 200, `{"text":"打开邮件"}`
	})
	c, offer := skydiveTalks(t)
	offer = strings.Replace(offer, `"type":"skydive",`, `"type":"skydive", "`+turn.SpeechKey+`":{"known":["zh"]},`, 1)
	m := skydiveMacs(t, c.skydiveEnd, skydivePost(s, offer, nil))
	c.talks(t)
	skydiveGets(t, c.heard, "打开邮件")
	skydiveGets(t, m.said, "It is open.")
	if got := scribe.askedIn(); got != "- zh" {
		t.Errorf("asked in %q", got)
	}
	if asks := eye.all(); len(asks) != 1 || !strings.Contains(asks[0], "The user said aloud: 打开邮件") {
		t.Errorf("the model was asked %.3000s", asks)
	}
}
