package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #11242: OpenAI ends every model of its text-to-speech API on 2027-01-06
// and all but one of its speech-to-text API's on 2027-02-26.

// openAIWords is what OpenAI answers for a model it has retired, with 404
// and the code model_not_found.
const openAIWords = "The model `MODEL` has been deprecated, learn more here: https://platform.openai.com/docs/deprecations"

// endedAI is a vendor of speech and transcription models: list is what its
// /models says, and a model of gone is refused with words.
type endedAI struct {
	sp *speaker
	sc *scribe

	mu      sync.Mutex
	list    []string
	ends    map[string]any // a model's shutdown_date in the list
	gone    []string
	words   string
	code    string   // the refusal's code, model_not_found unless set
	refused []string // each model it turned away
	down    bool     // its /models fails
}

func newEndedAI(list ...string) *endedAI {
	return &endedAI{sp: &speaker{more: make(chan struct{})}, sc: &scribe{}, list: list, words: openAIWords}
}

func (o *endedAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	list, ends, gone, words, code, down := o.list, o.ends, o.gone, o.words, o.code, o.down
	o.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/models") {
		if down {
			http.Error(w, "bad gateway", 502)
			return
		}
		rows := []map[string]any{}
		for _, id := range list {
			row := map[string]any{"id": id, "object": "model", "owned_by": "openai"}
			if d, ok := ends[id]; ok {
				row["shutdown_date"] = d
			}
			rows = append(rows, row)
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": rows})
		return
	}
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(strings.NewReader(string(b)))
	for _, id := range gone {
		// the model named, as JSON or as a form's field
		if strings.Contains(string(b), `"`+id+`"`) || strings.Contains(string(b), "\r\n\r\n"+id+"\r\n") {
			o.mu.Lock()
			o.refused = append(o.refused, id)
			o.mu.Unlock()
			if code == "" {
				code = "model_not_found"
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
				"message": strings.ReplaceAll(words, "MODEL", id), "type": "invalid_request_error", "param": nil, "code": code}})
			return
		}
	}
	if strings.HasSuffix(r.URL.Path, "/audio/speech") {
		o.sp.ServeHTTP(w, r)
		return
	}
	o.sc.ServeHTTP(w, r)
}

func (o *endedAI) retire(words string, ids ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.gone, o.words = ids, words
}

func (o *endedAI) turnedAway() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.refused)
}

// sent is the model of every speech and transcription request it served.
func (o *endedAI) sent(t *testing.T) string {
	t.Helper()
	speech, heard := sentModels(t, o.sp, o.sc)
	return strings.Join(append(speech, heard...), ",")
}

// openAIUp stands o in for OpenAI's own API, api.openai.com, as provider
// openai, with its list read: whatever the gateway sends there goes to o,
// and nothing leaves this computer.
func openAIUp(t *testing.T, o *endedAI) *Server {
	t.Helper()
	fresh(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	up := httptest.NewServer(o)
	t.Cleanup(up.Close)
	was := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.openai.com" {
			r = r.Clone(r.Context())
			r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(up.URL, "http://")
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	t.Cleanup(func() { http.DefaultClient = was })
	if err := provider.Save(provider.Provider{ID: "openai", Name: "OpenAI", Key: "key", Chat: "http://api.openai.com/v1", Proxy: up.URL}); err != nil {
		t.Fatal(err)
	}
	listAgain(t)
	return New()
}

// listAgain reads OpenAI's list as the six-hourly look does.
func listAgain(t *testing.T) {
	t.Helper()
	p, err := provider.Find("openai")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Refetch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// otherUp adds a second vendor's speech and transcription models, after
// OpenAI in the Providers order.
func otherUp(t *testing.T) *endedAI {
	t.Helper()
	b := newEndedAI()
	up := httptest.NewServer(b)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Chat: up.URL + "/v1", Key: "key", Models: []string{"voxtral-tts", "whisper-large-v3"}}); err != nil {
		t.Fatal(err)
	}
	return b
}

// clockAt holds the clock a model's last day is judged at.
func clockAt(t *testing.T, when string) {
	t.Helper()
	now, err := time.Parse(time.RFC3339, when)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(provider.EndClockForTest(func() time.Time { return now }))
}

const (
	speechBefore = "2027-01-05T12:00:00Z"
	speechAfter  = "2027-01-06T12:00:00Z"
	hearBefore   = "2027-02-25T12:00:00Z"
	hearAfter    = "2027-02-26T12:00:00Z"
)

// Automatic keeps OpenAI's model until its last day has come in UTC, and
// is another vendor's from then on.
func TestAutomaticKeepsAModelUntilItsLastDay(t *testing.T) {
	openAIUp(t, newEndedAI("gpt-6", "gpt-4o-mini-tts", "gpt-4o-mini-transcribe"))
	otherUp(t)
	for _, tc := range []struct{ when, speech, heard string }{
		{"2026-12-23T12:00:00Z", "openai/gpt-4o-mini-tts", "openai/gpt-4o-mini-transcribe"},
		{"2027-01-05T23:59:59Z", "openai/gpt-4o-mini-tts", "openai/gpt-4o-mini-transcribe"},
		// already the 6th in Auckland, still the 5th in UTC
		{"2027-01-06T12:30:00+13:00", "openai/gpt-4o-mini-tts", "openai/gpt-4o-mini-transcribe"},
		{"2027-01-06T00:00:00Z", "b/voxtral-tts", "openai/gpt-4o-mini-transcribe"},
		// still the 5th in Honolulu, the 6th in UTC
		{"2027-01-05T14:30:00-10:00", "b/voxtral-tts", "openai/gpt-4o-mini-transcribe"},
		{"2027-01-07T12:00:00Z", "b/voxtral-tts", "openai/gpt-4o-mini-transcribe"},
		{hearBefore, "b/voxtral-tts", "openai/gpt-4o-mini-transcribe"},
		{hearAfter, "b/voxtral-tts", "b/whisper-large-v3"},
		{"2027-02-27T12:00:00Z", "b/voxtral-tts", "b/whisper-large-v3"},
	} {
		clockAt(t, tc.when)
		if got := AudioModel(catalog.ServesSpeech); got != tc.speech {
			t.Errorf("%s: text to speech is %s, want %s", tc.when, got, tc.speech)
		}
		if got := AudioModel(catalog.ServesTranscription); got != tc.heard {
			t.Errorf("%s: speech to text is %s, want %s", tc.when, got, tc.heard)
		}
		if a, b := FirstServing(catalog.ServesSpeech), FirstServingIn(ServingAll(catalog.ServesSpeech)); a != tc.speech || b != tc.speech {
			t.Errorf("%s: Settings shows %s and %s for Automatic, want %s", tc.when, a, b, tc.speech)
		}
	}
}

// The list's own shutdown_date goes before magpie's table, and one that is
// null, missing or no date leaves the table's: a day that can't be read is
// never taken as past.
func TestAutomaticReadsTheListsShutdownDate(t *testing.T) {
	for _, tc := range []struct {
		name, when, want string
		day              any
	}{
		{"its own, sooner", "2026-12-30T00:00:00Z", "b/voxtral-tts", "2026-12-30"},
		{"its own, a time", "2026-12-30T00:00:00Z", "b/voxtral-tts", "2026-12-30T00:00:00Z"},
		{"its own, later", speechAfter, "openai/tts-1", "2027-06-01"},
		{"null", speechBefore, "openai/tts-1", nil},
		{"null, the day come", speechAfter, "b/voxtral-tts", nil},
		{"no date", speechBefore, "openai/tts-1", "soon"},
		{"a number", speechBefore, "openai/tts-1", 1},
		{"an object", speechBefore, "openai/tts-1", map[string]any{"on": "2020-01-01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newEndedAI("gpt-6", "tts-1")
			o.ends = map[string]any{"tts-1": tc.day}
			openAIUp(t, o)
			otherUp(t)
			clockAt(t, tc.when)
			if got := AudioModel(catalog.ServesSpeech); got != tc.want {
				t.Fatalf("text to speech is %q, want %s", got, tc.want)
			}
		})
	}
	// a model magpie's table doesn't have
	o := newEndedAI("gpt-6", "gpt-9-tts")
	o.ends = map[string]any{"gpt-9-tts": "2029-03-01"}
	openAIUp(t, o)
	otherUp(t)
	clockAt(t, "2029-02-28T12:00:00Z")
	if got := AudioModel(catalog.ServesSpeech); got != "openai/gpt-9-tts" {
		t.Fatalf("the day before: %q", got)
	}
	clockAt(t, "2029-03-01T12:00:00Z")
	if got := AudioModel(catalog.ServesSpeech); got != "b/voxtral-tts" {
		t.Fatalf("its last day: %q", got)
	}
}

// The days are OpenAI's own API's: a relay, and Azure OpenAI, may go on
// serving a model of the same name.
func TestOtherVendorsKeepOpenAIsNames(t *testing.T) {
	voicesUp(t)
	clockAt(t, "2028-01-01T00:00:00Z")
	if got := AudioModel(catalog.ServesSpeech); got != "a/tts-1" {
		t.Fatalf("a relay's text to speech: %q", got)
	}
	if got := AudioModel(catalog.ServesTranscription); got != "a/whisper-1" {
		t.Fatalf("a relay's speech to text: %q", got)
	}
	for _, base := range []string{"https://me.openai.azure.com/openai/v1", "https://me.services.ai.azure.com/openai/v1", "https://openai.com.relay.dev/v1"} {
		p := provider.Provider{ID: "az", Name: "Azure", Key: "key", Chat: base}
		if day := p.ModelEnds("whisper-1"); day != "" || p.ModelEnded("whisper-1") || p.ModelNext("whisper-1") != "" {
			t.Errorf("%s: whisper-1 ends %q", base, day)
		}
	}
}

// Speech to text goes over to gpt-transcribe before the day, on the same
// key and only where it costs no more; never for a request it can't do,
// a model the user unticked, or a dearer one's.
func TestAutomaticTakesTheSameKeysNextModel(t *testing.T) {
	for _, tc := range []struct {
		name, when, want string
		list, hidden     []string
		asIs             bool
	}{
		{name: "whisper-1", when: hearBefore, want: "openai/gpt-transcribe", list: []string{"whisper-1", "gpt-transcribe"}},
		{name: "gpt-4o-transcribe", when: hearBefore, want: "openai/gpt-transcribe", list: []string{"gpt-4o-transcribe", "whisper-1", "gpt-transcribe"}},
		{name: "the cheaper mini waits", when: hearBefore, want: "openai/gpt-4o-mini-transcribe", list: []string{"gpt-4o-mini-transcribe", "gpt-transcribe"}},
		{name: "the mini, its day come", when: hearAfter, want: "openai/gpt-transcribe", list: []string{"gpt-4o-mini-transcribe", "gpt-transcribe"}},
		{name: "no next listed", when: hearBefore, want: "openai/whisper-1", list: []string{"whisper-1", "gpt-4o-transcribe"}},
		{name: "next unticked", when: hearBefore, want: "openai/whisper-1", list: []string{"whisper-1", "gpt-transcribe"}, hidden: []string{"gpt-transcribe"}},
		{name: "subtitles asked", when: hearBefore, want: "openai/whisper-1", list: []string{"gpt-transcribe", "whisper-1"}, asIs: true},
		{name: "subtitles asked, the day come", when: hearAfter, want: "b/whisper-large-v3", list: []string{"gpt-transcribe", "whisper-1"}, asIs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			openAIUp(t, newEndedAI(append([]string{"gpt-6"}, tc.list...)...))
			otherUp(t)
			if tc.hidden != nil {
				p, err := provider.Find("openai")
				if err != nil {
					t.Fatal(err)
				}
				p.HiddenAPIModels = tc.hidden
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			}
			clockAt(t, tc.when)
			c := audioChoice{kind: catalog.ServesTranscription, asIs: tc.asIs}
			if c.choose(); c.ref != tc.want {
				t.Fatalf("speech to text is %q, want %s", c.ref, tc.want)
			}
		})
	}
	// nothing else set up: gpt-transcribe is still asked for the subtitles,
	// and OpenAI's refusal says what it can't do
	openAIUp(t, newEndedAI("gpt-6", "whisper-1", "gpt-transcribe"))
	clockAt(t, hearAfter)
	c := audioChoice{kind: catalog.ServesTranscription, asIs: true}
	if c.choose(); c.ref != "openai/gpt-transcribe" {
		t.Fatalf("subtitles with OpenAI alone: %q", c.ref)
	}
}

// What a form asks reaches the choice: subtitles stay on whisper-1, a
// plain transcript goes to gpt-transcribe, with its languages.
func TestTranscriptionFormDecidesTheModel(t *testing.T) {
	for _, tc := range []struct {
		path, want string
		fields     []string
	}{
		{"/v1/audio/transcriptions", "gpt-transcribe", nil},
		{"/v1/audio/transcriptions", "gpt-transcribe", []string{"response_format", "json", "language", "de"}},
		{"/v1/audio/transcriptions", "whisper-1", []string{"response_format", "srt"}},
		{"/v1/audio/transcriptions", "whisper-1", []string{"response_format", "verbose_json", "timestamp_granularities[]", "word"}},
		{"/v1/audio/translations", "whisper-1", nil},
	} {
		o := newEndedAI("gpt-6", "whisper-1", "gpt-transcribe")
		s := openAIUp(t, o)
		clockAt(t, hearBefore)
		form, ctype := audioFormBody(t, tc.fields...)
		if code, _, body := postAudio(t, s, tc.path, ctype, form); code != 200 {
			t.Fatalf("%s %v: %d %s", tc.path, tc.fields, code, body)
		}
		forms, types := o.sc.got(tc.path)
		if len(forms) != 1 {
			t.Fatalf("%s %v: %d sent", tc.path, tc.fields, len(forms))
		}
		if vals, _ := formOf(t, types[0], forms[0]); vals["model"] != tc.want {
			t.Errorf("%s %v went to %s, want %s", tc.path, tc.fields, vals["model"], tc.want)
		}
	}
}

// OpenAI answers that Automatic's model is retired before magpie knows a
// day for it: the same request goes on to the next one, on every route
// that names no model, the next request asks that one first, and what the
// user ticked is as it was. The model comes back with the vendor's list.
func TestARetiredAnswerGoesOnToTheNextModel(t *testing.T) {
	noAgents(t)
	o := newEndedAI("gpt-6", "gpt-4o-mini-tts", "whisper-1")
	s := openAIUp(t, o)
	b := otherUp(t)
	clockAt(t, speechBefore)
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	h := lanGuard(s.Handler())
	id := publishFor(t, h, map[string]any{"tts": map[string]any{}, "dictation": map[string]any{}})
	tok := shellTokenOf(t, h, id)
	call := httptest.NewRequest("POST", "/call", nil)
	call.RemoteAddr, call.Host = "127.0.0.1:50001", "127.0.0.1:3425"

	o.retire(openAIWords, "gpt-4o-mini-tts", "whisper-1")
	forget := func() {
		provider.Unretire("openai", "gpt-4o-mini-tts")
		provider.Unretire("openai", "whisper-1")
	}
	var want []string
	for _, r := range []struct {
		name, model string
		do          func() (bool, any)
	}{
		{"/v1/audio/speech", "voxtral-tts", func() (bool, any) {
			code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"input":"Hi.","voice":"alloy","instructions":"Speak in German"}`)
			return code == 200, string(body)
		}},
		{"read-aloud", "voxtral-tts", func() (bool, any) { w := chatSpeak(s); return w.Code == 200, w.Body }},
		{"a page's tts", "voxtral-tts", func() (bool, any) {
			code, body, ec := ttsCall(h, id, map[string]any{"t": tok, "text": "Hi."})
			return code == 200, ec + string(body)
		}},
		{"a call speaks", "voxtral-tts", func() (bool, any) {
			v := s.synthesizeCallTTS(call, "Hi.", "", "German")
			return v.audio != "", v.why
		}},
		{"Quick check speaks", "voxtral-tts", func() (bool, any) {
			c := s.CheckPipeline(context.Background(), PipelineSpeech)
			return c.OK && c.Model == "b/voxtral-tts", c
		}},
		{"/v1/audio/transcriptions", "whisper-large-v3", func() (bool, any) {
			form, ctype := audioFormBody(t, "prompt", "Magpie", "language", "de")
			code, _, body := postAudio(t, s, "/v1/audio/transcriptions", ctype, form)
			return code == 200, body
		}},
		{"voice input", "whisper-large-v3", func() (bool, any) { w := chatHear(t, s); return w.Code == 200, w.Body }},
		{"a page's dictation", "whisper-large-v3", func() (bool, any) {
			code, body, ec := hearCall(h, id, tok, voice)
			return code == 200, ec + string(body)
		}},
		{"a call hears", "whisper-large-v3", func() (bool, any) {
			text, err := s.transcribeCallAudio(call, silentWAV(1e8), "audio/wav", "de")
			return err == nil && text != "", err
		}},
		{"Quick check hears", "whisper-large-v3", func() (bool, any) {
			c := s.CheckPipeline(context.Background(), PipelineTranscription)
			return c.OK && c.Model == "b/whisper-large-v3", c
		}},
	} {
		forget()
		before := len(o.turnedAway())
		if ok, got := r.do(); !ok {
			t.Fatalf("%s didn't go on: %v", r.name, got)
		}
		if n := len(o.turnedAway()) - before; n != 1 {
			t.Fatalf("%s asked OpenAI %d times, want once", r.name, n)
		}
		want = append(want, r.model)
	}
	speech, heard := sentModels(t, b.sp, b.sc)
	if got := append(speech, heard...); len(got) != len(want) || !reflect.DeepEqual(timesIn(got), timesIn(want)) {
		t.Fatalf("the next vendor was sent %v, want %v", got, want)
	}
	// "Speak in German" is told to gpt-4o-mini-tts, which does as told, not
	// to a model that may refuse the field
	bodies, _ := b.sp.got()
	for _, x := range bodies {
		if strings.Contains(string(x), "instructions") {
			t.Fatalf("the next vendor was sent %s", x)
		}
	}
	// known once said: the request after it doesn't ask OpenAI
	if w := chatSpeak(s); w.Code != 200 {
		t.Fatalf("didn't go on: %d %s", w.Code, w.Body)
	}
	before := len(o.turnedAway())
	if w := chatSpeak(s); w.Code != 200 || len(o.turnedAway()) != before {
		t.Fatalf("asked again: %d, OpenAI turned away %d more", w.Code, len(o.turnedAway())-before)
	}
	if got := AudioModel(catalog.ServesSpeech); got != "b/voxtral-tts" {
		t.Fatalf("Automatic: %q", got)
	}
	// the user's list is untouched
	p, err := provider.Find("openai")
	if err != nil || len(p.HiddenAPIModels) != 0 || !slices.Contains(ServingAll(catalog.ServesSpeech), "openai/gpt-4o-mini-tts") {
		t.Fatalf("OpenAI's models were changed: %+v, %v", p, ServingAll(catalog.ServesSpeech))
	}
	// OpenAI's list, read since, still has them: asked again
	o.retire("")
	listAgain(t)
	if got := AudioModel(catalog.ServesSpeech); got != "openai/gpt-4o-mini-tts" {
		t.Fatalf("listed again: %q", got)
	}
	if w := chatSpeak(s); w.Code != 200 || !strings.HasPrefix(o.sent(t), "gpt-4o-mini-tts") {
		t.Fatalf("listed again: %d, OpenAI was sent %s", w.Code, o.sent(t))
	}
	// and retired once more, though that was said before
	o.retire(openAIWords, "gpt-4o-mini-tts")
	listAgain(t)
	if w := chatSpeak(s); w.Code != 200 || AudioModel(catalog.ServesSpeech) != "b/voxtral-tts" {
		t.Fatalf("retired again: %d, Automatic %s", w.Code, AudioModel(catalog.ServesSpeech))
	}
}

func timesIn(s []string) map[string]int {
	n := map[string]int{}
	for _, x := range s {
		n[x]++
	}
	return n
}

// A 404 that doesn't say this model is retired counts for nothing: a wrong
// address and a key with no access answer one too. The request fails as it
// did, and the model stays Automatic's.
func TestAnOrdinary404RetiresNothing(t *testing.T) {
	for _, words := range []string{
		"The model `MODEL` does not exist or you do not have access to it.",
		"Project `proj_x` does not have access to model `MODEL`",
		"Not Found",
		"Invalid URL (POST /v1/audio/speech)",
		"This endpoint has been deprecated.",
	} {
		t.Run(words, func(t *testing.T) {
			o := newEndedAI("gpt-6", "tts-1", "whisper-1")
			s := openAIUp(t, o)
			b := otherUp(t)
			clockAt(t, speechBefore)
			o.retire(words, "tts-1", "whisper-1")
			if w := chatSpeak(s); w.Code != 404 || !strings.Contains(w.Body.String(), strings.ReplaceAll(words, "MODEL", "tts-1")) || strings.Contains(w.Body.String(), "no longer serves") {
				t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
			}
			if w := chatHear(t, s); w.Code != 404 {
				t.Fatalf("voice input: %d %s", w.Code, w.Body)
			}
			if provider.Retired("openai", "tts-1") || provider.Retired("openai", "whisper-1") {
				t.Fatal("counted as retired")
			}
			if a, h := AudioModel(catalog.ServesSpeech), AudioModel(catalog.ServesTranscription); a != "openai/tts-1" || h != "openai/whisper-1" {
				t.Fatalf("Automatic is %s and %s", a, h)
			}
			if got := b.sent(t); got != "" {
				t.Fatalf("another vendor was sent %s", got)
			}
		})
	}
}

// A model the user picked, or a request names, is never changed for
// another: its failure says why and what to do.
func TestAPickedModelThatEndedSaysWhy(t *testing.T) {
	const pick = "Pick another text-to-speech model in magpie's Settings › Models › Speech."
	const hearPick = "Pick another speech-to-text model in magpie's Settings › Models › Speech."
	for _, tc := range []struct {
		name, when, words string
		speech, heard     string
	}{
		{"before its day", speechBefore, openAIWords, "OpenAI no longer serves tts-1. ", "OpenAI no longer serves whisper-1. "},
		{"its day come", hearAfter, openAIWords, "OpenAI ended tts-1 on 2027-01-06. ", "OpenAI ended whisper-1 on 2027-02-26. "},
		// OpenAI may answer a model that is gone as one it never had
		{"its day come, no word of it", hearAfter, "The model `MODEL` does not exist or you do not have access to it.", "OpenAI ended tts-1 on 2027-01-06. ", "OpenAI ended whisper-1 on 2027-02-26. "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newEndedAI("gpt-6", "tts-1", "whisper-1", "gpt-transcribe")
			s := openAIUp(t, o)
			b := otherUp(t)
			pickSpeech(t, "openai/whisper-1", "openai/tts-1")
			clockAt(t, tc.when)
			o.retire(tc.words, "tts-1", "whisper-1")
			check := func(when string) {
				t.Helper()
				if w := chatSpeak(s); w.Code != 404 || !strings.Contains(w.Body.String(), tc.speech+pick) || !strings.Contains(w.Body.String(), strings.ReplaceAll(tc.words, "MODEL", "tts-1")) {
					t.Fatalf("%s, read-aloud: %d %s", when, w.Code, w.Body)
				}
				if w := chatHear(t, s); w.Code != 404 || !strings.Contains(w.Body.String(), tc.heard+hearPick) {
					t.Fatalf("%s, voice input: %d %s", when, w.Code, w.Body)
				}
				if c := s.CheckPipeline(context.Background(), PipelineSpeech); c.OK || c.Model != "openai/tts-1" || !strings.Contains(c.Error, tc.speech+pick) {
					t.Fatalf("%s, Quick check: %+v", when, c)
				}
			}
			check("still listed")
			if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"model":"openai/tts-1","input":"Hi.","voice":"alloy"}`); code != 404 || !strings.Contains(string(body), tc.speech+"Ask for another text-to-speech model.") {
				t.Fatalf("tts-1 named: %d %s", code, body)
			}
			if tc.when == hearAfter {
				// OpenAI's list has left them out: the pick is still the
				// user's, with the reason, not one magpie knows nothing of
				o.mu.Lock()
				o.list = []string{"gpt-6", "gpt-transcribe"}
				o.mu.Unlock()
				listAgain(t)
				if slices.Contains(ServingAll(catalog.ServesSpeech), "openai/tts-1") {
					t.Fatal("tts-1 is still listed")
				}
				if a, h := AudioMissing(catalog.ServesSpeech), AudioMissing(catalog.ServesTranscription); a != "" || h != "" {
					t.Fatalf("missing: %q %q", a, h)
				}
				check("left out of the list")
				// nor may it be picked anew
				if got := AudioMissingOf(catalog.ServesSpeech, "openai/tts-1"); got != "openai/tts-1" {
					t.Fatalf("picked anew: %q", got)
				}
			}
			// with no other model to pick, a provider is what is missing
			if err := provider.Delete("b"); err != nil {
				t.Fatal(err)
			}
			if w := chatSpeak(s); w.Code != 404 || !strings.Contains(w.Body.String(), tc.speech+"magpie has no other text-to-speech model set up: add a provider that has one, such as Gemini or DeepSeek.") {
				t.Fatalf("no other, read-aloud: %d %s", w.Code, w.Body)
			}
			if w := chatHear(t, s); w.Code != 404 || !strings.Contains(w.Body.String(), tc.heard+hearPick) {
				t.Fatalf("no other voice, voice input: %d %s", w.Code, w.Body)
			}
			if got := b.sent(t) + o.sent(t); got != "" {
				t.Fatalf("another model was sent the user's words: %s", got)
			}
		})
	}
	// one the user disabled in magpie, or whose provider is off, is missing
	// as it was, and Automatic's serves
	s := openAIUp(t, newEndedAI("gpt-6", "tts-1"))
	otherUp(t)
	pickSpeech(t, "", "openai/tts-1")
	clockAt(t, speechAfter)
	if err := provider.SetDisabledModels([]string{"openai/tts-1"}); err != nil {
		t.Fatal(err)
	}
	if got := AudioMissing(catalog.ServesSpeech); got != "openai/tts-1" {
		t.Fatalf("disabled: %q", got)
	}
	if w := chatSpeak(s); w.Code != 200 {
		t.Fatalf("disabled, read-aloud: %d %s", w.Code, w.Body)
	}
}

// With OpenAI alone nothing is left once its models end: every route says
// so and what to add, and no vendor is asked.
func TestOpenAIAloneHasNoSpeechAfterTheDay(t *testing.T) {
	o := newEndedAI("gpt-6", "tts-1", "whisper-1", "gpt-transcribe")
	s := openAIUp(t, o)
	clockAt(t, speechAfter)
	const said = "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek."
	if w := chatSpeak(s); w.Code != 501 || !strings.Contains(w.Body.String(), said) {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if code, _, body := postSpeech(t, s, "/v1/audio/speech", `{"input":"Hi.","voice":"alloy"}`); code != 400 || !strings.Contains(string(body), said) {
		t.Fatalf("/v1/audio/speech: %d %s", code, body)
	}
	if c := s.CheckPipeline(context.Background(), PipelineSpeech); c.OK || !c.Unset || c.Error != said {
		t.Fatalf("Quick check: %+v", c)
	}
	// turned off by the user, that is what is said
	pickSpeech(t, "", "off")
	if w := chatSpeak(s); !strings.Contains(w.Body.String(), "is off") {
		t.Fatalf("off: %s", w.Body)
	}
	pickSpeech(t, "", "")
	if got := o.sent(t); got != "" || len(o.turnedAway()) != 0 {
		t.Fatalf("OpenAI was asked: %s, turned away %v", got, o.turnedAway())
	}
	// listening goes on with the model OpenAI keeps
	clockAt(t, hearAfter)
	if w := chatHear(t, s); w.Code != 200 || o.sent(t) != "gpt-transcribe" {
		t.Fatalf("voice input: %d %s, sent %s", w.Code, w.Body, o.sent(t))
	}

	// before the day, a retirement leaves nothing either
	o = newEndedAI("gpt-6", "tts-1")
	s = openAIUp(t, o)
	clockAt(t, speechBefore)
	o.retire(openAIWords, "tts-1")
	if w := chatSpeak(s); w.Code != 404 || !strings.Contains(w.Body.String(), "OpenAI no longer serves tts-1. magpie has no other text-to-speech model set up: add a provider that has one, such as Gemini or DeepSeek.") {
		t.Fatalf("read-aloud: %d %s", w.Code, w.Body)
	}
	if c := s.CheckPipeline(context.Background(), PipelineSpeech); c.OK {
		t.Fatalf("Quick check: %+v", c)
	}
}

// The bar of an artifact's call reads what a call says of a voice OpenAI
// ended (callSaid in shell.js), to say it short and in the viewer's language.
func TestCallBarReadsAnEndedVoice(t *testing.T) {
	js, err := os.ReadFile("../artifact/shell.js")
	if err != nil {
		t.Fatal(err)
	}
	_, src, _ := strings.Cut(string(js), "var ended = /")
	src, _, _ = strings.Cut(src, "/.exec(")
	reads := regexp.MustCompile(src)
	o := newEndedAI("gpt-6", "tts-1")
	s := openAIUp(t, o)
	otherUp(t)
	clockAt(t, speechAfter)
	o.retire(openAIWords, "tts-1")
	said := func() string {
		t.Helper()
		v := s.synthesizeCallTTS(httptest.NewRequest("POST", "http://127.0.0.1/", nil), "Hi.", "", "")
		if v.why == nil {
			t.Fatal("it spoke")
		}
		return v.why.msg
	}
	pickSpeech(t, "", "openai/tts-1")
	if m := reads.FindStringSubmatch(said()); m == nil || m[1] != "tts-1" || m[2] != provider.SpeechEndsOn || m[3] == "" {
		t.Errorf("picked, with another: %q in %q", m, said())
	}
	if err := provider.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if m := reads.FindStringSubmatch(said()); m == nil || m[1] != "tts-1" || m[2] != provider.SpeechEndsOn || m[3] != "" {
		t.Errorf("picked, with no other: %q in %q", m, said())
	}
	pickSpeech(t, "", "")
	if got := said(); strings.Count(string(js), `"`+got+`": "`) != 5 {
		t.Errorf("not in the words of all five languages: %q", got)
	}
	// nor is there one Automatic takes, but one to pick: the call bar's words
	// for it, and Quick check's (#6589)
	page, err := os.ReadFile("../gui/assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	deepSeekKey(t)
	picks := []string{said(), autoNone[catalog.ServesSpeech], autoNone[catalog.ServesTranscription]}
	if picks[0] != speechEndedPick {
		t.Errorf("with DeepSeek's to pick: %q", picks[0])
	}
	for _, words := range append(picks, speechEndedSaid) {
		if n, m := strings.Count(string(js), `"`+words+`": "`), strings.Count(string(page), `"`+words+`": "`); n != 5 || m != 5 {
			t.Errorf("in %d languages of the call bar's and %d of Quick check's: %q", n, m, words)
		}
	}
}

// What the Speech rows say: the last day of the user's own pick; for
// Automatic only when nothing set up would take over; nothing for a
// group, for Off, or once another vendor is added.
func TestAudioEnding(t *testing.T) {
	openAIUp(t, newEndedAI("gpt-6", "gpt-4o-mini-tts", "whisper-1", "gpt-transcribe"))
	say := func(kind, picked string) Ending {
		t.Helper()
		if e := AudioEnding(kind, picked, ServingAll(kind)); e != nil {
			return *e
		}
		return Ending{}
	}
	speech, hear := catalog.ServesSpeech, catalog.ServesTranscription
	clockAt(t, speechBefore)
	for _, tc := range []struct {
		name, kind, picked string
		want               Ending
	}{
		{"Automatic, OpenAI alone", speech, "", Ending{Model: "gpt-4o-mini-tts", Day: "2027-01-06"}},
		{"picked", speech, "openai/gpt-4o-mini-tts", Ending{Model: "gpt-4o-mini-tts", Day: "2027-01-06"}},
		{"Automatic, on gpt-transcribe", hear, "", Ending{}},
		{"picked, whisper-1", hear, "openai/whisper-1", Ending{Model: "whisper-1", Day: "2027-02-26"}},
		{"picked, no last day", hear, "openai/gpt-transcribe", Ending{}},
		{"off", speech, "off", Ending{}},
		{"a group", speech, "group/voices", Ending{}},
		{"gone", speech, "nobody/tts-1", Ending{}},
	} {
		if got := say(tc.kind, tc.picked); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
	clockAt(t, speechAfter)
	if got, want := say(speech, ""), (Ending{Day: "2027-01-06", Past: true}); got != want {
		t.Errorf("Automatic, the day come: %+v, want %+v", got, want)
	}
	if got, want := say(speech, "openai/gpt-4o-mini-tts"), (Ending{Model: "gpt-4o-mini-tts", Day: "2027-01-06", Past: true}); got != want {
		t.Errorf("picked, the day come: %+v, want %+v", got, want)
	}
	otherUp(t)
	if got := say(speech, ""); got != (Ending{}) {
		t.Errorf("Automatic, on the other vendor's: %+v", got)
	}
	clockAt(t, speechBefore)
	if got := say(speech, ""); got != (Ending{}) {
		t.Errorf("Automatic, another vendor to take over: %+v", got)
	}
}

// A routing group goes on to its next member as it did, and says nothing
// of picks when it has none left.
func TestGroupPassesAnEndedMember(t *testing.T) {
	o := newEndedAI("gpt-6", "tts-1")
	s := openAIUp(t, o)
	b := otherUp(t)
	clockAt(t, speechAfter)
	o.retire(openAIWords, "tts-1")
	for id, ms := range map[string][]string{"both": {"openai/tts-1", "b/voxtral-tts"}, "one": {"openai/tts-1"}} {
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: ms, Routing: "order"}); err != nil {
			t.Fatal(err)
		}
	}
	pickSpeech(t, "", "group/both")
	if w := chatSpeak(s); w.Code != 200 || b.sent(t) != "voxtral-tts" {
		t.Fatalf("both: %d %s, sent %s", w.Code, w.Body, b.sent(t))
	}
	pickSpeech(t, "", "group/one")
	if w := chatSpeak(s); w.Code != 404 || !strings.Contains(w.Body.String(), "has been deprecated") {
		t.Fatalf("one: %d %s", w.Code, w.Body)
	}
	if got := b.sent(t); got != "voxtral-tts" {
		t.Fatalf("a group's request left it: %s", got)
	}
}

// Images' Automatic passes over gpt-image-2 from its last day.
func TestAutoDrawerPassesAnEndedModel(t *testing.T) {
	openAIUp(t, newEndedAI("gpt-6", "gpt-image-2"))
	up := httptest.NewServer(newEndedAI())
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Chat: up.URL + "/v1", Key: "key", Models: []string{"flux-2-pro"}}); err != nil {
		t.Fatal(err)
	}
	clockAt(t, "2027-02-09T12:00:00Z")
	if got := AutoDrawer(); got != "openai/gpt-image-2" {
		t.Fatalf("the day before: %q", got)
	}
	clockAt(t, "2027-02-10T00:00:00Z")
	if got := AutoDrawer(); got != "b/flux-2-pro" {
		t.Fatalf("its last day: %q", got)
	}
	if e := PickEnding("openai/gpt-image-2"); e == nil || *e != (Ending{Model: "gpt-image-2", Day: "2027-02-10", Past: true}) {
		t.Fatalf("picked: %+v", e)
	}
}

// openAIHas is OpenAI with a key and models, the user's own: the list it
// answers with has its realtime ones left out, so they are added by hand.
func openAIHas(t *testing.T, models ...string) {
	t.Helper()
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "openai", Name: "OpenAI", Key: "key", Chat: "https://api.openai.com/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
}

// callSpeaksWith is the model a page's call speaks with, named being the one
// the page asks for; "" when it starts in turns.
func callSpeaksWith(named string) string {
	if to := callRealtimeTarget(httptest.NewRequest(http.MethodPost, "http://127.0.0.1/a/x/_api/call", nil), named); to != nil {
		return to.Display
	}
	return ""
}

// A page's call speaks with the first realtime model OpenAI still serves; the
// one the page named is kept past its day, and with none left the call starts
// in turns.
func TestCallVoicePassesOverAnEndedModel(t *testing.T) {
	openAIHas(t, "gpt-6", "gpt-4o-realtime-preview", "gpt-realtime", "gpt-realtime-2.1")
	for _, tc := range []struct{ when, want string }{
		{"2026-05-06T12:00:00Z", "openai/gpt-4o-realtime-preview"},
		{"2026-05-07T00:00:00Z", "openai/gpt-realtime"},
		{"2027-01-19T23:59:59Z", "openai/gpt-realtime"},
		{"2027-01-20T00:00:00Z", "openai/gpt-realtime-2.1"},
		{"2027-01-21T12:00:00Z", "openai/gpt-realtime-2.1"},
	} {
		clockAt(t, tc.when)
		if got := callSpeaksWith(""); got != tc.want {
			t.Errorf("%s: a call speaks with %q, want %s", tc.when, got, tc.want)
		}
		if got := callSpeaksWith("openai/gpt-realtime"); got != "openai/gpt-realtime" {
			t.Errorf("%s: gpt-realtime named, %q taken", tc.when, got)
		}
	}
	openAIHas(t, "gpt-6", "gpt-realtime")
	clockAt(t, "2027-01-20T12:00:00Z")
	if got := callSpeaksWith(""); got != "" {
		t.Errorf("with gpt-realtime alone, its day come: %q", got)
	}
}

// Nor does it speak with a realtime model that only transcribes, reads aloud
// or translates, though it comes first.
func TestCallVoicePassesOverOneThatDoesNotTalk(t *testing.T) {
	clockAt(t, "2026-12-24T12:00:00Z")
	for _, id := range []string{"gpt-realtime-whisper", "gpt-realtime-translate", "qwen3-asr-flash-realtime", "qwen3-tts-flash-realtime",
		"paraformer-realtime-v2", "elevenlabs/scribe-v2-realtime", "inworld/inworld-tts-2-realtime"} {
		openAIHas(t, "gpt-6", id)
		if got := callSpeaksWith(""); got != "" {
			t.Errorf("a call speaks with %s", got)
		}
		openAIHas(t, "gpt-6", id, "gpt-realtime-2.1")
		if got := callSpeaksWith(""); got != "openai/gpt-realtime-2.1" {
			t.Errorf("after %s: a call speaks with %q, want gpt-realtime-2.1", id, got)
		}
	}
}
