package gateway

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"mime"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Google's Gemini Transcribe models (gemini-transcribe-1, and
// gemini-3.5-transcribe before it) transcribe on the Gemini API's
// Interactions (POST /v1beta/interactions) and generateContent. Google's
// OpenAI-compatible API beside it has no /audio/transcriptions, so a model
// sent there as OpenAI's form was a 404, and one asked on Interactions
// was a chat that lost generation_config.transcription_config and came
// back empty (oranguice, #10730).

// geminiTranscribes is whether model is a Gemini Transcribe model.
func geminiTranscribes(model string) bool {
	m := strings.ToLower(model)
	return catalog.ServesOf(model) == catalog.ServesTranscription && strings.Contains(m, "gemini") && strings.Contains(m, "transcribe")
}

// geminiTranscribeBase is the Gemini API base p transcribes model at: AI
// Studio's (its chat base without /openai, as geminiSpeechBase has it), or
// that of a provider of keys with a Gemini API and no OpenAI-style one;
// "" for a model that is no Gemini Transcribe one, a plugin, another
// magpie, a signed-in account or Vertex AI (geminiTranscribeRefusal).
func geminiTranscribeBase(p provider.Provider, model string) string {
	if p.IsPlugin() || p.IsRemoteMagpie() || p.Account != nil || p.IsVertex() || !geminiTranscribes(model) {
		return ""
	}
	switch {
	case isGoogle(p):
		return strings.TrimSuffix(strings.TrimRight(p.Base(provider.Chat), "/"), "/openai")
	case p.OpenAIBase() == "":
		return strings.TrimRight(p.Base(provider.Gemini), "/")
	}
	return ""
}

// geminiTranscribeRefusal is why p isn't asked for a Gemini Transcribe
// model at all: Vertex AI, whose OpenAI-compatible API has no
// /audio/transcriptions either, and whose Interactions magpie doesn't ask.
func geminiTranscribeRefusal(p provider.Provider, model string) string {
	if p.IsVertex() && geminiTranscribes(model) && !p.IsPlugin() {
		return fmt.Sprintf("%s: magpie transcribes with %s through Google AI Studio's Gemini API alone, not Vertex AI; add a Google AI Studio provider", p.Name, geminiBareID(model))
	}
	return ""
}

// geminiAudioTypes are the audio types Google's Gemini API reads, by a
// file's extension.
var geminiAudioTypes = map[string]string{
	"wav": "audio/wav", "wave": "audio/wav", "mp3": "audio/mp3", "mpeg": "audio/mp3", "mpga": "audio/mp3",
	"aiff": "audio/aiff", "aif": "audio/aiff", "aac": "audio/aac", "ogg": "audio/ogg", "oga": "audio/ogg",
	"opus": "audio/ogg", "flac": "audio/flac",
}

// geminiAudioType is the MIME type a form's file goes to Google with: the
// part's own audio type, or one its name's extension says.
func geminiAudioType(name, ctype string) string {
	if mt, _, err := mime.ParseMediaType(ctype); err == nil && strings.HasPrefix(mt, "audio/") {
		return mt
	}
	return geminiAudioTypes[strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")]
}

// timedFormats are the response formats that need the words' times.
var timedFormats = []string{"verbose_json", "srt", "vtt"}

// geminiTranscription asks a Gemini Transcribe model on Interactions: the
// form's file as inline audio, the language as a language code, and, for a
// format with times (verbose_json, srt, vtt), verbatim mode with word
// timestamps, which Google gives in that mode alone. The transcript comes
// back as OpenAI's json, text, verbose_json (words when
// timestamp_granularities asks them, segments made from the words), srt or
// vtt. The prompt has no Gemini field (custom_vocabulary takes terms, not
// a text) and is not sent; a translation is turned away.
func (a *audioForm) geminiTranscription(model, base string) (*vendorAsk, string) {
	if a.op == "translations" {
		return nil, geminiBareID(model) + " transcribes in the language spoken and makes no translation: ask /v1/audio/transcriptions"
	}
	format := strings.ToLower(a.format)
	switch format {
	case "", "json", "text", "verbose_json", "srt", "vtt":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one Gemini Transcribe's transcript can be given back in: json (the default), text, verbose_json, srt or vtt", a.format)
	}
	audio, name, ftype, err := a.file()
	if err != nil {
		return nil, err.Error()
	}
	if len(audio) == 0 {
		return nil, "the form has no \"file\": send the audio as its file part"
	}
	mt := geminiAudioType(name, ftype)
	if mt == "" {
		return nil, fmt.Sprintf("the audio's type isn't known: name the file by its type (.wav, .mp3, .aiff, .aac, .ogg or .flac) or give its part an audio/* Content-Type, not %q", ftype)
	}
	conf := map[string]any{}
	timed := slices.Contains(timedFormats, format)
	if timed {
		conf["mode"] = map[string]any{"type": "verbatim", "timestamp_granularities": []string{"word"}}
	}
	if l := strings.TrimSpace(a.language); l != "" {
		conf["language_codes"] = []string{l}
	}
	ask := map[string]any{
		"model": geminiBareID(model),
		"store": false,
		"input": []map[string]any{{"type": "audio", "mime_type": mt, "data": base64.StdEncoding.EncodeToString(audio)}},
	}
	if len(conf) > 0 {
		ask["generation_config"] = map[string]any{"transcription_config": conf}
	}
	body, _ := json.Marshal(ask)
	return &vendorAsk{url: base + "/interactions", body: body, proto: provider.Gemini,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			t, err := readGeminiTranscript(b)
			if err != nil {
				return nil, "", 0, 0, err
			}
			out, ctype := t.openAI(format, a.language, slices.Contains(a.granularities, "word"))
			return out, ctype, t.in, t.out, nil
		}}, ""
}

// geminiWord is a word Google timed, in seconds.
type geminiWord struct {
	text       string
	start, end float64
	// from and to are the word's bytes in its block's text, -1 when
	// Google gave none
	from, to int
	block    int
}

// geminiTranscript is an Interactions answer's transcript: its text, the
// words in it, and the tokens counted.
type geminiTranscript struct {
	text    string
	blocks  []string
	words   []geminiWord
	lang    string
	in, out int
}

// readGeminiTranscript reads an Interactions answer: the text blocks of
// its model_output steps one after another, and their word_info
// annotations with times (a segment's, without them, has none and is not
// a word).
func readGeminiTranscript(b []byte) (geminiTranscript, error) {
	var res struct {
		Status string `json:"status"`
		Steps  []struct {
			Type    string `json:"type"`
			Content []struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Annotations []struct {
					Type       string `json:"type"`
					Text       string `json:"text"`
					Language   string `json:"language_code"`
					Start      string `json:"start_offset"`
					End        string `json:"end_offset"`
					StartIndex *int   `json:"start_index"`
					EndIndex   *int   `json:"end_index"`
				} `json:"annotations"`
			} `json:"content"`
		} `json:"steps"`
		Usage struct {
			In  int `json:"total_input_tokens"`
			Out int `json:"total_output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return geminiTranscript{}, fmt.Errorf("the answer isn't an interaction: %v", err)
	}
	t := geminiTranscript{in: res.Usage.In, out: res.Usage.Out}
	var texts []string
	for _, st := range res.Steps {
		if st.Type != "" && st.Type != "model_output" {
			continue
		}
		for _, c := range st.Content {
			if c.Type != "" && c.Type != "text" {
				continue
			}
			block := len(t.blocks)
			t.blocks = append(t.blocks, c.Text)
			if s := strings.TrimSpace(c.Text); s != "" {
				texts = append(texts, s)
			}
			for _, an := range c.Annotations {
				if an.Type != "word_info" {
					continue
				}
				if t.lang == "" {
					t.lang = an.Language
				}
				start, ok1 := googleSeconds(an.Start)
				end, ok2 := googleSeconds(an.End)
				if !ok1 || !ok2 {
					continue
				}
				w := geminiWord{text: strings.TrimSpace(an.Text), start: start, end: end, from: -1, to: -1, block: block}
				if an.StartIndex != nil && an.EndIndex != nil && 0 <= *an.StartIndex && *an.StartIndex <= *an.EndIndex && *an.EndIndex <= len(c.Text) {
					w.from, w.to = *an.StartIndex, *an.EndIndex
				}
				t.words = append(t.words, w)
			}
		}
	}
	if len(texts) == 0 && res.Status != "" && res.Status != "completed" {
		return geminiTranscript{}, fmt.Errorf("the interaction is %s, with no transcript", res.Status)
	}
	t.text = strings.Join(texts, " ")
	return t, nil
}

// googleSeconds reads a protobuf Duration as JSON gives it, "1.250s".
func googleSeconds(s string) (float64, bool) {
	v, ok := strings.CutSuffix(strings.TrimSpace(s), "s")
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil && f >= 0 && !math.IsInf(f, 0)
}

// geminiSegmentPause is the silence between two words that starts a new
// segment, when no sentence ended before it.
const geminiSegmentPause = 1.0

// segment is a run of words: a sentence, or what is said between pauses.
type segment struct {
	start, end float64
	text       string
}

// segments groups the words into segments, each ended by a sentence's
// last word or a pause: its text the transcript's own between the first
// word and the last when Google said where they are, else the words
// joined. Places that go back into what an earlier segment took are not
// said right: a few words at once, each placed over the whole transcript,
// would have it written again for every one of them.
func (t geminiTranscript) segments() []segment {
	var out []segment
	from := 0
	block, taken := -1, 0 // up to where a block's text is in a segment
	for i, w := range t.words {
		last := i == len(t.words)-1
		if !last {
			next := t.words[i+1]
			if !sentenceEnds(w.text) && next.block == w.block && next.start-w.end < geminiSegmentPause {
				continue
			}
		}
		run := t.words[from : i+1]
		s := segment{start: run[0].start, end: w.end}
		if run[0].block != block {
			block, taken = run[0].block, 0
		}
		if f, l := run[0], w; f.from >= taken && l.to >= f.from && f.block == l.block {
			s.text = strings.TrimSpace(t.blocks[f.block][f.from:l.to])
			taken = l.to
		}
		if s.text == "" || !utf8.ValidString(s.text) {
			parts := make([]string, len(run))
			for j, rw := range run {
				parts[j] = rw.text
			}
			s.text = strings.Join(parts, " ")
		}
		out = append(out, s)
		from = i + 1
	}
	return out
}

// sentenceEnds is whether a word ends a sentence.
func sentenceEnds(w string) bool {
	w = strings.TrimRight(w, `"'”’)]」』`)
	r, _ := utf8.DecodeLastRuneInString(w)
	return strings.ContainsRune(".?!。？！…", r)
}

// openAI is the transcript in the format an OpenAI client asked.
func (t geminiTranscript) openAI(format, language string, words bool) ([]byte, string) {
	usage := map[string]any{"type": "tokens", "input_tokens": t.in, "output_tokens": t.out, "total_tokens": t.in + t.out}
	switch format {
	case "text":
		return []byte(t.text), "text/plain; charset=utf-8"
	case "srt", "vtt":
		return []byte(subtitles(t.segments(), format == "vtt")), "text/plain; charset=utf-8"
	case "verbose_json":
		segs := []map[string]any{}
		for i, s := range t.segments() {
			segs = append(segs, map[string]any{"id": i, "seek": 0, "start": s.start, "end": s.end, "text": s.text,
				"tokens": []int{}, "temperature": 0, "avg_logprob": 0, "compression_ratio": 0, "no_speech_prob": 0})
		}
		duration := 0.0
		if n := len(t.words); n > 0 {
			duration = t.words[n-1].end
		}
		v := map[string]any{"task": "transcribe", "language": cmp.Or(t.lang, language), "duration": duration, "text": t.text, "segments": segs, "usage": usage}
		if words {
			ws := []map[string]any{}
			for _, w := range t.words {
				ws = append(ws, map[string]any{"word": w.text, "start": w.start, "end": w.end})
			}
			v["words"] = ws
		}
		out, _ := json.Marshal(v)
		return out, "application/json"
	}
	out, _ := json.Marshal(map[string]any{"text": t.text, "usage": usage})
	return out, "application/json"
}

// geminiBareID is a Gemini model's id without the "models/" the Gemini
// API's list names it with, as Interactions takes it (gemini-transcribe-1).
func geminiBareID(model string) string { return strings.TrimPrefix(model, "models/") }

// vttCueEscaper escapes characters WebVTT cue text parses as markup or
// character references (&, <, > — which also neutralizes literal "-->").
var vttCueEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// subtitles are the segments as SubRip, or WebVTT when vtt.
func subtitles(segs []segment, vtt bool) string {
	var b strings.Builder
	if vtt {
		b.WriteString("WEBVTT\n\n")
	}
	for i, s := range segs {
		if !vtt {
			fmt.Fprintf(&b, "%d\n", i+1)
		}
		text := s.text
		if vtt {
			text = vttCueEscaper.Replace(text)
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(s.start, vtt), stamp(s.end, vtt), text)
	}
	return b.String()
}

// stamp is a time as a subtitle file writes it: 00:01:02,345 (SubRip) or
// 00:01:02.345 (WebVTT).
func stamp(sec float64, vtt bool) string {
	ms := int64(math.Round(sec * 1000))
	sep := ","
	if vtt {
		sep = "."
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}
