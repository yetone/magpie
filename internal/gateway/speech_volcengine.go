package gateway

// Volcengine Ark's Agent Plan (火山方舟 Agent Plan) reads text aloud and
// transcribes audio with Doubao's speech models, served not at Ark's host
// but at openspeech.bytedance.com, on the plan's own API key; its page
// warns that ark.cn-beijing.volces.com/api/v3 bills apart (Hank on
// Discord: the plan's speech models weren't listed, and one added by hand
// couldn't be picked for speech). What is asked, as the plan's page
// (www.volcengine.com/docs/82379/2516286) and the APIs it links
// (6561/2528925 TTS 2.0, 6561/1598757 HTTP Chunked TTS, 6561/1354869
// streaming ASR, 6561/2534853 error codes) give it, read 12-05:
//
//	POST https://openspeech.bytedance.com/api/v3/plan/tts/unidirectional
//	X-Api-Key: <the plan's key>, X-Api-Resource-Id: seed-tts-2.0
//	{"req_params": {"text": …, "speaker": "zh_female_vv_uranus_bigtts",
//	  "audio_params": {"format": "mp3"|"pcm"|"ogg_opus"|"wav",
//	  "sample_rate": 24000, "speech_rate": -50…100},
//	  "additions": "{\"context_texts\": [\"…\"]}"}}
//	→ one JSON object a line: {"code": 0, "data": <base64 audio>} for each
//	  piece, {"code": 20000000, "usage": {"text_words": n}} at the end, any
//	  other code > 0 an error with its message
//
//	wss://openspeech.bytedance.com/api/v3/plan/sauc/bigmodel_nostream
//	X-Api-Key, X-Api-Resource-Id: volc.seedasr.sauc.duration,
//	X-Api-Request-Id, X-Api-Connect-Id, X-Api-Sequence: -1
//	binary frames (the plan page's protocols sample): a 4-byte header
//	(version 1 and size 1; type<<4|flags; serialization<<4|compression;
//	0), a big-endian int32 sequence when flags has bit 1, a uint32 size,
//	the gzipped payload. The client sends a full request (type 1, JSON:
//	user, audio, request), then the audio in pieces (type 2), the last
//	with flags 3 and its sequence negated; the server answers each (type
//	9, flags bit 2 on its last) with {"result": {"text": …}, "audio_info":
//	{"duration": ms}}, or an error (type 15: uint32 code, uint32 size, the
//	message).

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// openSpeechRoot is where an Agent Plan's speech is asked; a test points
// it at its own server.
var openSpeechRoot = "https://openspeech.bytedance.com"

// volcPlanSpeech are the Agent Plan's speech models, by the X-Api-Resource-Id
// each is asked with (the plan page's 模型列表).
var volcPlanSpeech = map[string]string{
	"doubao-seed-tts-2.0": "seed-tts-2.0",
	"doubao-seed-asr-2.0": "volc.seedasr.sauc.duration",
}

// isArkHost is whether h is one of Volcengine Ark's hosts; a test names
// its own.
var isArkHost = func(h string) bool {
	return strings.HasPrefix(h, "ark.") && strings.HasSuffix(h, ".volces.com")
}

// volcAgentPlan is whether p is a key at Volcengine Ark's Agent Plan:
// asked at an Ark host's /api/plan (provider.volcPlanOf's rule).
func volcAgentPlan(p provider.Provider) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() || p.Key == "" {
		return false
	}
	for _, base := range []string{p.Base(provider.Chat), p.Base(provider.Responses), p.Base(provider.Anthropic)} {
		u, err := url.Parse(base)
		if err != nil {
			continue
		}
		if isArkHost(strings.ToLower(u.Host)) && strings.HasPrefix(strings.TrimSuffix(u.Path, "/")+"/", "/api/plan/") {
			return true
		}
	}
	return false
}

// volcSpeechResource is the X-Api-Resource-Id p's model is asked with at
// openspeech, a speech model of the kind given (catalog.ServesSpeech or
// ServesTranscription) at an Agent Plan; "" for any other.
func volcSpeechResource(p provider.Provider, model, kind string) string {
	if !volcAgentPlan(p) {
		return ""
	}
	res := volcPlanSpeech[strings.ToLower(model)]
	if strings.HasPrefix(res, "seed-tts") != (kind == catalog.ServesSpeech) {
		return ""
	}
	return res
}

// openSpeechBase says whether base is at openspeech, where Volcengine's
// speech console's own keys are asked.
func openSpeechBase(base string) bool {
	return base != "" && strings.EqualFold(provider.HostOf(base), provider.HostOf(openSpeechRoot))
}

// openSpeechKey puts key where openspeech reads it, in place of the Bearer.
func openSpeechKey(h http.Header, key string) {
	h.Del("Authorization")
	h.Set("X-Api-Key", key)
}

// volcSign signs a request to openspeech with p's key and the model's
// resource, as its APIs take them, in place of Ark's Bearer.
func volcSign(p provider.Provider, resource string) func(http.Header) {
	return func(h http.Header) {
		openSpeechKey(h, p.Key)
		h.Set("X-Api-Resource-Id", resource)
		h.Set("X-Api-Request-Id", newUUID())
	}
}

// volcSpeechTypes are the formats an Agent Plan's speech is given in: the
// format openspeech is asked for and the Content-Type it goes back with.
// wav is asked as pcm, which its doc recommends over wav for a streamed
// answer, and given its header here.
var volcSpeechTypes = map[string][2]string{
	"mp3": {"mp3", "audio/mpeg"}, "opus": {"ogg_opus", "audio/ogg"},
	"pcm": {"pcm", "audio/pcm"}, "wav": {"pcm", "audio/wav"},
}

// volcVoice is the speaker an Agent Plan reads in: the caller's own, or
// the plan page's vv (zh_female_vv_uranus_bigtts) for none and for
// OpenAI's names, which openspeech has none of.
func volcVoice(voice string) string {
	if v := strings.TrimSpace(voice); v != "" {
		if _, openai := openAIVoices[strings.ToLower(v)]; !openai {
			return v
		}
	}
	return "zh_female_vv_uranus_bigtts"
}

// volcSpeech asks an Agent Plan's TTS model at openspeech: the input in
// the voice, OpenAI's speed as its speech_rate (1 is 0, 2 is 100, 0.5 is
// -50), its instructions as additions' context_texts, in the format asked
// (mp3 by default, as OpenAI's) at 24 kHz. aac and flac, which it doesn't
// make, and a streamed answer are turned away.
func (sp *speechRequest) volcSpeech(p provider.Provider, resource string) (*vendorAsk, string) {
	str := func(k string) string {
		var v string
		json.Unmarshal(sp.req[k], &v)
		return v
	}
	format := strings.ToLower(str("response_format"))
	if format == "" {
		format = "mp3"
	}
	ft, ok := volcSpeechTypes[format]
	if !ok {
		return nil, fmt.Sprintf("response_format %q isn't one Volcengine Agent Plan's speech is made in: mp3 (the default), opus, wav or pcm", format)
	}
	if str("stream_format") == "sse" {
		return nil, "Volcengine Agent Plan's speech is answered whole here: ask without stream_format sse"
	}
	text := str("input")
	if strings.TrimSpace(text) == "" {
		return nil, "\"input\" is empty: there is nothing to read aloud"
	}
	audio := map[string]any{"format": ft[0], "sample_rate": 24000}
	var speed float64
	if json.Unmarshal(sp.req["speed"], &speed) == nil && speed > 0 && speed != 1 {
		audio["speech_rate"] = int(min(max((speed-1)*100, -50), 100))
	}
	params := map[string]any{"text": text, "speaker": volcVoice(str("voice")), "audio_params": audio}
	if how := strings.TrimSpace(str("instructions")); how != "" {
		add, _ := json.Marshal(map[string]any{"context_texts": []string{how}})
		params["additions"] = string(add)
	}
	body, _ := json.Marshal(map[string]any{"req_params": params})
	return &vendorAsk{url: openSpeechRoot + "/api/v3/plan/tts/unidirectional", body: body, proto: provider.Chat,
		sign: volcSign(p, resource),
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			out, words, err := volcSpeechAudio(b)
			if err != nil {
				return nil, "", 0, 0, err
			}
			if format == "wav" {
				out = pcmWAV(out, 24000)
			}
			return out, ft[1], words, 0, nil
		}}, ""
}

// volcSpeechAudio is the audio in openspeech's answer, one JSON object a
// line, and the words it says it read; an error for a code it says went
// wrong, or an answer that ended with no audio.
func volcSpeechAudio(b []byte) ([]byte, int, error) {
	var out []byte
	words, done := 0, false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    string `json:"data"`
			Usage   struct {
				Words int `json:"text_words"`
			} `json:"usage"`
		}
		if json.Unmarshal(line, &m) != nil {
			return nil, 0, fmt.Errorf("the answer isn't openspeech's: %.200s", line)
		}
		switch {
		case m.Code == 20000000:
			words, done = m.Usage.Words, true
		case m.Code > 0:
			return nil, 0, fmt.Errorf("openspeech said %d %s", m.Code, m.Message)
		case m.Data != "":
			a, err := base64.StdEncoding.DecodeString(m.Data)
			if err != nil {
				return nil, 0, errors.New("a piece of the speech isn't base64")
			}
			out = append(out, a...)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		if !done {
			return nil, 0, fmt.Errorf("the answer has no audio: %.200s", b)
		}
		return nil, 0, errors.New("openspeech ended with no audio")
	}
	return out, words, nil
}

// The binary frames of openspeech's streaming ASR (its protocols sample).
const (
	sauFull      = 0x1 // a client's full request
	sauAudio     = 0x2 // a piece of the client's audio
	sauAnswer    = 0x9 // the server's answer
	sauError     = 0xf // the server's error
	sauSeq       = 0x1 // flags: a sequence follows the header
	sauLast      = 0x2 // flags: the last packet
	sauJSON      = 0x1
	sauGzip      = 0x1
	sauPieceSize = 6400 // 200ms of 16 kHz 16-bit mono, the sample's piece
)

// sauFrame is one client frame: its type, flags, sequence and payload,
// gzipped, serialized as JSON when json says so.
func sauFrame(kind, flags byte, seq int32, payload []byte, isJSON bool) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(payload)
	w.Close()
	ser := byte(0)
	if isJSON {
		ser = sauJSON
	}
	f := []byte{0x11, kind<<4 | flags, ser<<4 | sauGzip, 0}
	f = binary.BigEndian.AppendUint32(f, uint32(seq))
	f = binary.BigEndian.AppendUint32(f, uint32(z.Len()))
	return append(f, z.Bytes()...)
}

// sauRead is a server frame's JSON payload and whether it is the last;
// an error for the server's error frame or one it can't read.
func sauRead(f []byte) (payload []byte, last bool, err error) {
	if len(f) < 4 {
		return nil, false, errors.New("a frame too short to read")
	}
	size := int(f[0]&0x0f) * 4
	kind, flags, comp := f[1]>>4, f[1]&0x0f, f[2]&0x0f
	if size < 4 || len(f) < size {
		return nil, false, errors.New("a frame with a header too long")
	}
	p := f[size:]
	if flags&sauSeq != 0 {
		if len(p) < 4 {
			return nil, false, errors.New("a frame cut short")
		}
		p = p[4:]
	}
	last = flags&sauLast != 0
	if flags&0x4 != 0 { // an event number
		if len(p) < 4 {
			return nil, false, errors.New("a frame cut short")
		}
		p = p[4:]
	}
	code := uint32(0)
	switch kind {
	case sauAnswer:
	case sauError:
		if len(p) < 4 {
			return nil, false, errors.New("an error frame cut short")
		}
		code, p = binary.BigEndian.Uint32(p), p[4:]
	default:
		return nil, false, fmt.Errorf("a frame of type %d", kind)
	}
	if len(p) < 4 {
		if kind == sauError {
			return nil, false, fmt.Errorf("openspeech said %d", code)
		}
		return nil, last, nil
	}
	n := binary.BigEndian.Uint32(p)
	p = p[4:]
	if uint32(len(p)) < n {
		return nil, false, errors.New("a frame cut short")
	}
	p = p[:n]
	if comp == sauGzip && len(p) > 0 {
		r, err := gzip.NewReader(bytes.NewReader(p))
		if err != nil {
			return nil, false, err
		}
		if p, err = io.ReadAll(io.LimitReader(r, 16<<20)); err != nil {
			return nil, false, err
		}
	}
	if kind == sauError {
		return nil, false, fmt.Errorf("openspeech said %d %s", code, bytes.TrimSpace(p))
	}
	return p, last, nil
}

// volcAudioFormat is the format openspeech's ASR is told the file is in:
// wav, pcm, ogg or mp3, by its name, else its type; wav when neither says.
func volcAudioFormat(name, ctype string) (string, bool) {
	kind := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	if kind == "" {
		mt, _, _ := mime.ParseMediaType(ctype)
		if sub, ok := strings.CutPrefix(mt, "audio/"); ok {
			kind = strings.TrimPrefix(sub, "x-")
		}
	}
	switch kind {
	case "", "wav", "wave":
		return "wav", true
	case "pcm", "raw":
		return "pcm", true
	case "ogg", "oga", "opus":
		return "ogg", true
	case "mp3", "mpeg", "mpga":
		return "mp3", true
	}
	return kind, false
}

// volcLocales are the languages bigmodel_nostream takes, by the ISO 639-1
// code OpenAI's form gives them with (volcengine.com/docs/6561/1354869).
// Told none it hears Chinese with its dialects and English, so zh isn't
// here: zh-CN would leave the dialects out.
var volcLocales = map[string]string{
	"en": "en-US", "ja": "ja-JP", "id": "id-ID", "es": "es-MX", "pt": "pt-BR", "de": "de-DE", "fr": "fr-FR", "ko": "ko-KR",
	"ms": "ms-MY", "th": "th-TH", "ar": "ar-SA", "it": "it-IT", "bn": "bn-BD", "el": "el-GR", "nl": "nl-NL", "ru": "ru-RU",
	"tr": "tr-TR", "vi": "vi-VN", "pl": "pl-PL", "ro": "ro-RO", "ne": "ne-NP", "uk": "uk-UA",
}

// volcTranscription asks an Agent Plan's ASR model at openspeech's
// bigmodel_nostream, which answers once the last piece is in: the form's
// file in pieces, in the format its name or type says (wav, pcm, ogg or
// mp3; a WAV's rate, bits and channels read from its header, 16 kHz
// 16-bit mono for pcm), and a language as a locale (zh-CN, en-US), which
// OpenAI's own code (ja) is made into (volcLocales).
// The transcript is given back as OpenAI's json, text or verbose_json;
// srt, vtt and a translation are turned away.
func (a *audioForm) volcTranscription(p provider.Provider, resource string) (*vendorAsk, string) {
	if a.op == "translations" {
		return nil, "Volcengine Agent Plan's ASR transcribes in the language spoken and makes no translation: ask /v1/audio/transcriptions"
	}
	format := strings.ToLower(a.format)
	switch format {
	case "", "json", "text", "verbose_json":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one Volcengine Agent Plan's transcript can be given back in: json (the default), text or verbose_json", a.format)
	}
	audio, name, ftype, err := a.file()
	if err != nil {
		return nil, err.Error()
	}
	if len(audio) == 0 {
		return nil, "the form has no \"file\": send the audio as its file part"
	}
	kind, ok := volcAudioFormat(name, ftype)
	if !ok {
		return nil, fmt.Sprintf("%s audio isn't one Volcengine Agent Plan's ASR reads: send wav, pcm, ogg (opus) or mp3", kind)
	}
	spec := map[string]any{"format": kind, "codec": "raw", "rate": 16000, "bits": 16, "channel": 1}
	if kind == "ogg" {
		spec["codec"] = "opus"
	}
	if kind == "wav" {
		if ch, bits, rate, ok := wavInfo(audio); ok {
			spec["rate"], spec["bits"], spec["channel"] = rate, bits, ch
		}
	}
	if l := strings.TrimSpace(a.language); strings.Contains(l, "-") {
		spec["language"] = l
	} else if l = volcLocales[strings.ToLower(l)]; l != "" {
		spec["language"] = l
	}
	full, _ := json.Marshal(map[string]any{
		"user":    map[string]any{"uid": "magpie"},
		"audio":   spec,
		"request": map[string]any{"model_name": "bigmodel", "enable_itn": true, "enable_punc": true},
	})
	at := "ws" + strings.TrimPrefix(openSpeechRoot, "http") + "/api/v3/plan/sauc/bigmodel_nostream"
	return &vendorAsk{url: at, proto: provider.Chat,
		exchange: func(ctx context.Context, client *http.Client) ([]byte, int, error) {
			return sauExchange(ctx, client, at, volcSign(p, resource), full, audio)
		},
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			var res struct {
				Result struct {
					Text string `json:"text"`
				} `json:"result"`
				Info struct {
					Duration float64 `json:"duration"`
				} `json:"audio_info"`
			}
			if json.Unmarshal(b, &res) != nil {
				return nil, "", 0, 0, fmt.Errorf("the answer isn't openspeech's transcript: %.200s", b)
			}
			text := res.Result.Text
			switch format {
			case "text":
				return []byte(text), "text/plain; charset=utf-8", 0, 0, nil
			case "verbose_json":
				out, _ := json.Marshal(map[string]any{"task": "transcribe", "language": a.language, "duration": res.Info.Duration / 1000, "text": text, "segments": []any{}})
				return out, "application/json", 0, 0, nil
			}
			out, _ := json.Marshal(map[string]string{"text": text})
			return out, "application/json", 0, 0, nil
		}}, ""
}

// wavInfo is a WAV file's channels, bits a sample and rate.
func wavInfo(b []byte) (ch, bits, rate int, ok bool) {
	if len(b) < 36 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[12:16]) != "fmt " {
		return 0, 0, 0, false
	}
	return int(binary.LittleEndian.Uint16(b[22:])), int(binary.LittleEndian.Uint16(b[34:])), int(binary.LittleEndian.Uint32(b[24:])), true
}

// sauExchange sends a transcription over openspeech's ASR socket: the
// full request, then the audio in pieces, the last marked so; and gives
// back the JSON of the server's last answer, with the handshake's status
// for one it refused.
func sauExchange(ctx context.Context, client *http.Client, at string, sign func(http.Header), full, audio []byte) ([]byte, int, error) {
	h := http.Header{}
	sign(h)
	h.Set("X-Api-Connect-Id", h.Get("X-Api-Request-Id"))
	h.Set("X-Api-Sequence", "-1") // as the sample's headers have it
	c, res, err := websocket.Dial(ctx, at, &websocket.DialOptions{HTTPClient: client, HTTPHeader: h})
	if err != nil {
		code := 502
		if res != nil {
			code = res.StatusCode
			if b, _ := io.ReadAll(io.LimitReader(res.Body, 4096)); len(bytes.TrimSpace(b)) > 0 {
				err = fmt.Errorf("%d %s: %s", code, http.StatusText(code), bytes.TrimSpace(b))
			}
		}
		if ctx.Err() != nil {
			code = 504
		}
		return nil, code, err
	}
	defer c.CloseNow()
	c.SetReadLimit(16 << 20)
	type got struct {
		b   []byte
		err error
	}
	done := make(chan got, 1)
	// the server answers every packet; read as they are sent, until its
	// last answer or its error
	go func() {
		defer func() {
			if panicked("a transcript's stream", recover()) {
				done <- got{nil, errBroke}
			}
		}()
		var last []byte
		for {
			_, f, err := c.Read(ctx)
			if err != nil {
				done <- got{last, fmt.Errorf("the socket closed before the transcript: %v", err)}
				return
			}
			p, end, err := sauRead(f)
			if err != nil {
				done <- got{nil, err}
				return
			}
			if len(p) > 0 {
				last = p
			}
			if end {
				done <- got{last, nil}
				return
			}
		}
	}()
	seq := int32(1)
	send := func(f []byte) error { return c.Write(ctx, websocket.MessageBinary, f) }
	err = send(sauFrame(sauFull, sauSeq, seq, full, true))
	for i := 0; err == nil && i < len(audio); i += sauPieceSize {
		seq++
		piece, flags, n := audio[i:min(i+sauPieceSize, len(audio))], byte(sauSeq), seq
		if i+sauPieceSize >= len(audio) {
			flags, n = sauSeq|sauLast, -seq
		}
		err = send(sauFrame(sauAudio, flags, n, piece, false))
	}
	if err != nil {
		select {
		case g := <-done:
			if g.err != nil {
				return nil, 502, g.err
			}
		default:
		}
		return nil, 502, err
	}
	g := <-done
	if g.err != nil {
		if ctx.Err() != nil {
			return nil, 504, g.err
		}
		return nil, 502, g.err
	}
	c.Close(websocket.StatusNormalClosure, "")
	return g.b, 200, nil
}
