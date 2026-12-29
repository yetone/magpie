package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// geminiTranscribed is an Interactions answer of gemini-transcribe-1 asked
// for word timestamps, in the shape Google's transcription guide gives:
// one model_output step, its text block's word_info annotations each a
// word with its offsets (protobuf Durations) and UTF-8 byte indices.
const geminiTranscribed = `{"id":"","status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"Hello there. This is the magpie.","annotations":[` +
	`{"type":"word_info","text":"Hello","language_code":"en","start_offset":"0.100s","end_offset":"0.400s","start_index":0,"end_index":5},` +
	`{"type":"word_info","text":"there.","language_code":"en","start_offset":"0.450s","end_offset":"0.900s","start_index":6,"end_index":12},` +
	`{"type":"word_info","text":"This","language_code":"en","start_offset":"1.300s","end_offset":"1.500s","start_index":13,"end_index":17},` +
	`{"type":"word_info","text":"is","language_code":"en","start_offset":"1.520s","end_offset":"1.650s","start_index":18,"end_index":20},` +
	`{"type":"word_info","text":"the","language_code":"en","start_offset":"1.700s","end_offset":"1.800s","start_index":21,"end_index":24},` +
	`{"type":"word_info","text":"magpie.","language_code":"en","start_offset":"1.850s","end_offset":"2.400s","start_index":25,"end_index":32}]}]}],` +
	`"usage":{"total_input_tokens":304,"total_output_tokens":28,"total_tokens":332}}`

// geminiAsked is one request Google was sent.
type geminiAsked struct {
	url, key, auth string
	body           []byte
}

// googleScribe is a gateway with the Google Gemini preset as oranguice
// had it (#10730): AI Studio's OpenAI-compatible base, a key, and the two
// Gemini Transcribe models as Google's list names them. Its client stands
// in for generativelanguage.googleapis.com: Interactions and
// generateContent answer with reply; anything under /openai is the 404
// Google gives there. Secrets are masked, so a body passed on as sent is
// masked too, and its audio must come through it whole.
func googleScribe(t *testing.T, reply string) (*Server, func() []geminiAsked) {
	t.Helper()
	fresh(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "google", Name: "Google Gemini", Chat: provider.AIStudioChat, Key: "AIza-test",
		Models: []string{"models/gemini-2.5-flash", "models/gemini-transcribe-1", "models/gemini-3.5-transcribe"}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []geminiAsked
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, geminiAsked{r.URL.String(), r.Header.Get("x-goog-api-key"), r.Header.Get("Authorization"), b})
		mu.Unlock()
		if r.URL.Host != "generativelanguage.googleapis.com" {
			return nil, fmt.Errorf("unexpected request to %s", r.URL)
		}
		if strings.HasPrefix(r.URL.Path, "/v1beta/openai/") {
			return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json; charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	return s, func() []geminiAsked {
		mu.Lock()
		defer mu.Unlock()
		return append([]geminiAsked(nil), seen...)
	}
}

// oranguice's request (#10730): a WAV sent by curl -F (no type of its
// own), verbose_json with word and segment timestamps. It was sent to
// /v1beta/openai/audio/transcriptions, which Google has not, and was a
// 404. Now it goes to Google's Interactions with the key, the bare model
// id, the audio inline as audio/wav and verbatim mode with word
// timestamps; the words come back as OpenAI's words, the sentences as
// segments, and the call is in the usage ledger with Google's counts.
func TestGeminiTranscribeVerboseJSON(t *testing.T) {
	s, seen := googleScribe(t, geminiTranscribed)
	wav := []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00")
	body, ctype := audioNamedFormBody(t, "test.wav", wav, "model", "google/models/gemini-transcribe-1",
		"response_format", "verbose_json", "timestamp_granularities[]", "word", "timestamp_granularities[]", "segment")
	code, h, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	if code != 200 || h.Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q %s", code, h.Get("Content-Type"), got)
	}
	asked := seen()
	if len(asked) != 1 {
		t.Fatalf("Google was asked %d times: %+v", len(asked), asked)
	}
	a := asked[0]
	if a.url != "https://generativelanguage.googleapis.com/v1beta/interactions" || a.key != "AIza-test" || a.auth != "" {
		t.Fatalf("asked %s, key %q, auth %q", a.url, a.key, a.auth)
	}
	if m := gjson.GetBytes(a.body, "model").String(); m != "gemini-transcribe-1" {
		t.Fatalf("model %q: %s", m, a.body)
	}
	in := gjson.GetBytes(a.body, "input.0")
	if in.Get("type").String() != "audio" || in.Get("mime_type").String() != "audio/wav" || in.Get("data").String() != base64.StdEncoding.EncodeToString(wav) {
		t.Fatalf("input %s", in.Raw)
	}
	if m := gjson.GetBytes(a.body, "generation_config.transcription_config.mode"); m.Get("type").String() != "verbatim" || m.Get("timestamp_granularities").Raw != `["word"]` {
		t.Fatalf("transcription_config %s", gjson.GetBytes(a.body, "generation_config").Raw)
	}
	if gjson.GetBytes(a.body, "store").Raw != "false" || gjson.GetBytes(a.body, "response_format").Exists() {
		t.Fatalf("body %s", a.body)
	}
	var v struct {
		Task     string  `json:"task"`
		Language string  `json:"language"`
		Duration float64 `json:"duration"`
		Text     string  `json:"text"`
		Words    []struct {
			Word       string
			Start, End float64
		} `json:"words"`
	}
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatal(err, got)
	}
	if v.Task != "transcribe" || v.Language != "en" || v.Duration != 2.4 || v.Text != "Hello there. This is the magpie." || len(v.Words) != 6 {
		t.Fatalf("transcript %s", got)
	}
	if w := v.Words[1]; w.Word != "there." || w.Start != 0.45 || w.End != 0.9 {
		t.Fatalf("word %+v", w)
	}
	segs := gjson.Get(got, "segments")
	if n := len(segs.Array()); n != 2 || segs.Get("0.text").String() != "Hello there." || segs.Get("0.start").Float() != 0.1 || segs.Get("0.end").Float() != 0.9 ||
		segs.Get("1.text").String() != "This is the magpie." || segs.Get("1.id").Int() != 1 || segs.Get("1.start").Float() != 1.3 || segs.Get("1.end").Float() != 2.4 {
		t.Fatalf("segments %s", segs.Raw)
	}
	var recs []usage.Record
	for i := 0; i < 100; i++ {
		if recs = usage.Load(time.Time{}); len(recs) >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(recs) != 1 || recs[0].Operation != "transcriptions" || recs[0].Provider != "google" || recs[0].Model != "models/gemini-transcribe-1" || recs[0].Status != 200 || recs[0].Input != 304 || recs[0].Output != 28 {
		t.Fatalf("usage %+v", recs)
	}
}

// Every other format: json (no timestamps asked, so Google's default
// mode, and the language as a language code), text, srt and vtt (timed,
// so verbatim with words); verbose_json without words asked has its
// segments and no words. gemini-3.5-transcribe goes the same way. A
// translation, a format OpenAI has none of, and audio of no type Google
// reads are turned away before Google is asked.
func TestGeminiTranscribeFormats(t *testing.T) {
	s, seen := googleScribe(t, geminiTranscribed)
	wav := []byte("RIFF....WAVE")
	post := func(name string, fields ...string) (int, http.Header, string) {
		body, ctype := audioNamedFormBody(t, name, wav, fields...)
		return postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
	}
	last := func() []byte { a := seen(); return a[len(a)-1].body }

	code, _, got := post("a.mp3", "model", "google/models/gemini-3.5-transcribe", "language", "en")
	if code != 200 || gjson.Get(got, "text").String() != "Hello there. This is the magpie." || gjson.Get(got, "usage.input_tokens").Int() != 304 {
		t.Fatalf("json: %d %s", code, got)
	}
	b := last()
	if gjson.GetBytes(b, "model").String() != "gemini-3.5-transcribe" || gjson.GetBytes(b, "input.0.mime_type").String() != "audio/mp3" ||
		gjson.GetBytes(b, "generation_config.transcription_config.mode").Exists() || gjson.GetBytes(b, "generation_config.transcription_config.language_codes").Raw != `["en"]` {
		t.Fatalf("json asked %s", b)
	}

	code, h, got := post("a.flac", "model", "google/models/gemini-transcribe-1", "response_format", "text")
	if code != 200 || got != "Hello there. This is the magpie." || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		t.Fatalf("text: %d %q %q", code, h.Get("Content-Type"), got)
	}

	code, _, got = post("a.wav", "model", "google/models/gemini-transcribe-1", "response_format", "srt")
	want := "1\n00:00:00,100 --> 00:00:00,900\nHello there.\n\n2\n00:00:01,300 --> 00:00:02,400\nThis is the magpie.\n\n"
	if code != 200 || got != want || gjson.GetBytes(last(), "generation_config.transcription_config.mode.type").String() != "verbatim" {
		t.Fatalf("srt: %d %q", code, got)
	}
	code, _, got = post("a.wav", "model", "google/models/gemini-transcribe-1", "response_format", "vtt")
	if code != 200 || !strings.HasPrefix(got, "WEBVTT\n\n00:00:00.100 --> 00:00:00.900\nHello there.\n") {
		t.Fatalf("vtt: %d %q", code, got)
	}
	code, _, got = post("a.wav", "model", "google/models/gemini-transcribe-1", "response_format", "verbose_json")
	if code != 200 || gjson.Get(got, "words").Exists() || len(gjson.Get(got, "segments").Array()) != 2 {
		t.Fatalf("verbose_json without words: %d %s", code, got)
	}

	n := len(seen())
	for _, c := range []struct {
		path, name, want string
		fields           []string
	}{
		{"/v1/audio/translations", "a.wav", "makes no translation", []string{"model", "google/models/gemini-transcribe-1"}},
		{"/v1/audio/transcriptions", "a.wav", "json (the default), text, verbose_json, srt or vtt", []string{"model", "google/models/gemini-transcribe-1", "response_format", "diarized_json"}},
		{"/v1/audio/transcriptions", "a.bin", "the audio's type isn't known", []string{"model", "google/models/gemini-transcribe-1"}},
	} {
		body, ctype := audioNamedFormBody(t, c.name, wav, c.fields...)
		if code, _, got := postAudio(t, s, c.path, ctype, body); code != 400 || !strings.Contains(got, c.want) {
			t.Fatalf("%s %v: %d %s", c.path, c.fields, code, got)
		}
	}
	if m := len(seen()); m != n {
		t.Fatalf("Google was asked %d times for requests turned away", m-n)
	}
}

// The word_info indices are UTF-8 bytes of the text, so a segment of a
// Chinese transcript is cut on them, not on runes; a pause of a second or
// more ends a segment where no sentence did, and words with no offsets (a
// segment's own word_info, when no timestamps were asked) are no words.
func TestGeminiTranscriptSegments(t *testing.T) {
	text := "你好 喜鹊 今天"
	idx := func(w string) (int, int) { i := strings.Index(text, w); return i, i + len(w) }
	var ann []string
	for _, w := range []struct {
		w          string
		start, end string
	}{{"你好", "0.0s", "0.5s"}, {"喜鹊", "0.6s", "1.0s"}, {"今天", "2.5s", "3.0s"}} {
		f, l := idx(w.w)
		ann = append(ann, fmt.Sprintf(`{"type":"word_info","text":%q,"language_code":"zh","start_offset":%q,"end_offset":%q,"start_index":%d,"end_index":%d}`, w.w, w.start, w.end, f, l))
	}
	ann = append(ann, `{"type":"word_info","text":"你好 喜鹊 今天","language_code":"zh"}`)
	b := []byte(`{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":` + fmt.Sprintf("%q", text) + `,"annotations":[` + strings.Join(ann, ",") + `]}]}]}`)
	tr, err := readGeminiTranscript(b)
	if err != nil {
		t.Fatal(err)
	}
	segs := tr.segments()
	if len(tr.words) != 3 || len(segs) != 2 || segs[0].text != "你好 喜鹊" || segs[0].end != 1.0 || segs[1].text != "今天" || segs[1].start != 2.5 {
		t.Fatalf("words %+v, segments %+v", tr.words, segs)
	}
	if _, err := readGeminiTranscript([]byte(`{"status":"failed","steps":[]}`)); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("a failed interaction: %v", err)
	}
}

func TestGeminiTranscribeOnVertexSaysWhy(t *testing.T) {
	p := provider.Provider{ID: "vx", Name: "Vertex", Preset: provider.VertexPreset, Vertex: &provider.Vertex{Project: "p"}}
	if why := geminiTranscribeRefusal(p, "gemini-transcribe-1"); !strings.Contains(why, "Google AI Studio") {
		t.Fatalf("%q", why)
	}
	if geminiTranscribeBase(p, "gemini-transcribe-1") != "" || geminiTranscribeRefusal(p, "whisper-1") != "" {
		t.Fatal("vertex")
	}
	relay := provider.Provider{ID: "relay", Chat: "https://relay.example/v1", Key: "k"}
	if geminiTranscribeBase(relay, "gemini-transcribe-1") != "" {
		t.Fatal("a relay with an OpenAI-style API is asked there")
	}
}

// WebVTT cue text escapes &, < and > so spoken expressions like "x < 10" or
// "-->" aren't read as cue tags or timing separators (#10759); timing lines
// keep literal "-->", and srt/text/json/verbose_json stay unescaped.
func TestGeminiTranscribeVTTEscapesCueText(t *testing.T) {
	text := "x < 10. a & b > c. &lt; a --> b."
	type span struct {
		w          string
		start, end string
	}
	words := []span{
		{"x", "0.100s", "0.200s"}, {"<", "0.250s", "0.350s"}, {"10.", "0.400s", "0.900s"},
		{"a", "1.100s", "1.200s"}, {"&", "1.250s", "1.350s"}, {"b", "1.400s", "1.500s"}, {">", "1.550s", "1.650s"}, {"c.", "1.700s", "2.000s"},
		{"&lt;", "2.100s", "2.300s"}, {"a", "2.350s", "2.450s"}, {"-->", "2.500s", "2.700s"}, {"b.", "2.750s", "3.000s"},
	}
	var ann []string
	pos := 0
	for _, w := range words {
		i := strings.Index(text[pos:], w.w)
		if i < 0 {
			t.Fatalf("missing %q in %q from %d", w.w, text, pos)
		}
		f, l := pos+i, pos+i+len(w.w)
		pos = l
		ann = append(ann, fmt.Sprintf(`{"type":"word_info","text":%q,"language_code":"en","start_offset":%q,"end_offset":%q,"start_index":%d,"end_index":%d}`, w.w, w.start, w.end, f, l))
	}
	reply := `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":` + fmt.Sprintf("%q", text) + `,"annotations":[` + strings.Join(ann, ",") + `]}]}]}`
	s, _ := googleScribe(t, reply)
	wav := []byte("RIFF....WAVE")
	post := func(format string) (int, string) {
		body, ctype := audioNamedFormBody(t, "a.wav", wav, "model", "google/models/gemini-transcribe-1", "response_format", format)
		code, _, got := postAudio(t, s, "/v1/audio/transcriptions", ctype, body)
		return code, got
	}

	code, vtt := post("vtt")
	wantVTT := "WEBVTT\n\n" +
		"00:00:00.100 --> 00:00:00.900\nx &lt; 10.\n\n" +
		"00:00:01.100 --> 00:00:02.000\na &amp; b &gt; c.\n\n" +
		"00:00:02.100 --> 00:00:03.000\n&amp;lt; a --&gt; b.\n\n"
	if code != 200 || vtt != wantVTT {
		t.Fatalf("vtt (%d):\ngot:\n%q\nwant:\n%q", code, vtt, wantVTT)
	}

	code, srt := post("srt")
	wantSRT := "1\n00:00:00,100 --> 00:00:00,900\nx < 10.\n\n" +
		"2\n00:00:01,100 --> 00:00:02,000\na & b > c.\n\n" +
		"3\n00:00:02,100 --> 00:00:03,000\n&lt; a --> b.\n\n"
	if code != 200 || srt != wantSRT {
		t.Fatalf("srt (%d):\ngot:\n%q\nwant:\n%q", code, srt, wantSRT)
	}

	code, plain := post("text")
	if code != 200 || plain != text {
		t.Fatalf("text (%d): %q", code, plain)
	}
	code, js := post("json")
	if code != 200 || gjson.Get(js, "text").String() != text {
		t.Fatalf("json (%d): %s", code, js)
	}
	code, vj := post("verbose_json")
	if code != 200 || gjson.Get(vj, "segments.0.text").String() != "x < 10." || gjson.Get(vj, "segments.1.text").String() != "a & b > c." || gjson.Get(vj, "segments.2.text").String() != "&lt; a --> b." {
		t.Fatalf("verbose_json (%d): %s", code, vj)
	}
}

// Words each placed over the whole transcript don't have it written again
// for every one of them: a transcript's segments say it once.
func TestGeminiSegmentsSayTheTextOnce(t *testing.T) {
	text := strings.Repeat("magpie ", 10_000)
	tr := geminiTranscript{text: text, blocks: []string{text, "Good. Night."}}
	for i := range 1_000 {
		tr.words = append(tr.words, geminiWord{text: "a.", start: float64(i), end: float64(i) + .5, from: 0, to: len(text)})
	}
	tr.words = append(tr.words,
		geminiWord{text: "Good.", start: 1_001, end: 1_002, from: 0, to: 5, block: 1},
		geminiWord{text: "Night.", start: 1_003, end: 1_004, from: 6, to: 12, block: 1})
	segs, said := tr.segments(), 0
	for _, s := range segs {
		said += len(s.text)
	}
	if len(segs) != 1_002 || said > 2*len(text) {
		t.Fatalf("%d segments of %d bytes, from a text of %d", len(segs), said, len(text))
	}
	if a, b, c := segs[1].text, segs[1_000].text, segs[1_001].text; a != "a." || b != "Good." || c != "Night." {
		t.Fatalf("said %.20q, %q, %q", a, b, c)
	}
}
