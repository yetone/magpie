package gateway

// DeepSeek transcribes audio and reads text aloud at two addresses of its
// own API, with no model to name and no OpenAI-style /audio/transcriptions
// or /audio/speech (api-docs.deepseek.com, the ASR and TTS pages, read
// 12-28, #6589):
//
//	POST https://api.deepseek.com/v1/tools/asr
//	multipart/form-data, "file" alone: a 16-bit PCM WAV or Opus in Ogg, told
//	from its bytes, ≤8 MiB and ≤120 seconds; a stereo one's left channel
//	→ {"request_id": …, "text": …, "duration_ms": n}
//
//	POST https://api.deepseek.com/v1/tools/tts
//	{"text": …, "voice_id": "stella"|"tide", "format": "wav"|"pcm",
//	 "filter_markdown": true}
//	→ the audio, sent as it is made: 24 kHz 16-bit mono
//
// provider.DeepSeekTranscriber and DeepSeekSpeaker are magpie's ids for
// them.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

const (
	deepSeekASR = "https://" + provider.DeepSeekHost + "/v1/tools/asr"
	deepSeekTTS = "https://" + provider.DeepSeekHost + "/v1/tools/tts"
)

// deepSeekAudio is whether p is asked for model, magpie's id for DeepSeek's
// own API of kind, with a key of DeepSeek's own.
func deepSeekAudio(p provider.Provider, model, kind string) bool {
	id := provider.DeepSeekSpeaker
	if kind == catalog.ServesTranscription {
		id = provider.DeepSeekTranscriber
	}
	return model == id && p.DeepSeekOwnAudio()
}

// deepSeekVoice is the DeepSeek voice for one a client named: tide, the
// man's, for OpenAI's men, stella for its others and for none, and any
// other name as it is, for DeepSeek to know or refuse.
func deepSeekVoice(v string) string {
	v = strings.TrimSpace(v)
	switch l := strings.ToLower(v); l {
	case "", "stella":
		return "stella"
	case "tide", "ash", "ballad", "cedar", "echo", "fable", "onyx", "verse":
		return "tide"
	default:
		if _, openai := openAIVoices[l]; openai {
			return "stella"
		}
	}
	return v
}

// deepSeekSpeech asks DeepSeek to read the input aloud. It makes 24 kHz PCM
// alone, asked for in a WAV so an answer that isn't audio is told apart,
// and given back as Gemini's is (speechRequest.nativeAt): raw for
// response_format pcm, and a WAV under its own Content-Type for the rest.
// speed and instructions have no DeepSeek field and are left out.
func (sp *speechRequest) deepSeekSpeech() (*vendorAsk, string) {
	str := func(k string) string {
		var v string
		json.Unmarshal(sp.req[k], &v)
		return v
	}
	format := strings.ToLower(str("response_format"))
	switch format {
	case "", "wav", "pcm", "mp3", "opus", "aac", "flac":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one DeepSeek's speech can be given back in: wav (the default) or pcm", format)
	}
	if str("stream_format") == "sse" {
		return nil, "DeepSeek's speech is answered whole here: ask without stream_format sse"
	}
	text := str("input")
	if strings.TrimSpace(text) == "" {
		return nil, "\"input\" is empty: there is nothing to read aloud"
	}
	body, _ := json.Marshal(map[string]string{"text": text, "voice_id": deepSeekVoice(str("voice")), "format": "wav"})
	return &vendorAsk{url: deepSeekTTS, body: body, accept: "*/*", proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			w, ok := readWAV(b)
			switch {
			case !ok:
				return nil, "", 0, 0, fmt.Errorf("the answer isn't DeepSeek's speech: %.200q", b)
			case !w.pcm || w.bits != 16 || w.channels != 1 || format == "pcm" && w.rate != 24000:
				return nil, "", 0, 0, fmt.Errorf("DeepSeek's speech is %s, not 24 kHz 16-bit mono PCM", w)
			case len(w.data) < 2:
				return nil, "", 0, 0, errors.New("DeepSeek gave no audio")
			}
			data := w.data[:len(w.data)&^1]
			if format == "pcm" {
				return data, "audio/pcm", 0, 0, nil
			}
			return pcmWAV(data, w.rate), "audio/wav", 0, 0, nil
		}}, ""
}

// deepSeekASRRates are the sample rates DeepSeek transcribes a WAV of.
var deepSeekASRRates = []int{8000, 16000, 22050, 24000, 32000, 44100, 48000}

const (
	// deepSeekASRMax is the largest file DeepSeek transcribes.
	deepSeekASRMax = 8 << 20
	// deepSeekASRTakes is what a file has to be, said of one that isn't.
	deepSeekASRTakes = "DeepSeek transcribes a 16-bit PCM WAV (at 8000, 16000, 22050, 24000, 32000, 44100 or 48000 Hz) or Opus audio in an Ogg or WebM file, at most 8 MiB and 120 seconds"
)

// deepSeekFile is audio as DeepSeek takes it, with the name and type it is
// sent under: a WAV or an Ogg Opus as it is, and a browser's recording
// (WebM) with its Opus packets put in an Ogg, not encoded again. Anything
// else is turned away with what it takes, since magpie has no decoder for
// it.
func deepSeekFile(audio []byte) (file []byte, name, ctype, why string) {
	name, ctype = "audio.wav", "audio/wav"
	file = audio
	if w, ok := readWAV(audio); ok {
		if !w.pcm || w.bits != 16 || w.channels > 2 || !slices.Contains(deepSeekASRRates, w.rate) {
			return nil, "", "", deepSeekASRTakes + ": this WAV is " + w.String()
		}
	} else {
		name, ctype = "audio.ogg", "audio/ogg"
		if bytes.HasPrefix(audio, []byte(ebmlMagic)) {
			var err error
			if file, err = oggFromWebM(audio); err != nil {
				return nil, "", "", deepSeekASRTakes + ": " + err.Error()
			}
		} else if !bytes.HasPrefix(audio, []byte("OggS")) || !bytes.Contains(audio[:min(len(audio), 512)], []byte("OpusHead")) {
			return nil, "", "", deepSeekASRTakes + ": this file is neither"
		}
	}
	if len(file) > deepSeekASRMax {
		return nil, "", "", fmt.Sprintf("%s: this file is %.1f MiB", deepSeekASRTakes, float64(len(file))/(1<<20))
	}
	return file, name, ctype, ""
}

// deepSeekTranscription asks DeepSeek for the form's file in words. It
// takes the file alone: the prompt and the language have no field and
// aren't sent. The transcript is given back as OpenAI's json (the
// default), text or verbose_json, with the seconds DeepSeek counted; srt,
// vtt and timestamp_granularities, which need timings it doesn't give, and
// a translation, which it doesn't make, are turned away.
func (a *audioForm) deepSeekTranscription(model string) (*vendorAsk, string) {
	if a.op == "translations" {
		return nil, model + " transcribes in the language spoken; DeepSeek makes no translation: ask /v1/audio/transcriptions"
	}
	format := strings.ToLower(a.format)
	switch format {
	case "", "json", "text", "verbose_json":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one DeepSeek's transcript can be given back in: json (the default), text or verbose_json", a.format)
	}
	if format == "verbose_json" && len(a.granularities) > 0 {
		return nil, "DeepSeek's transcript has no timings: ask without timestamp_granularities"
	}
	audio, _, _, err := a.file()
	if err != nil {
		return nil, err.Error()
	}
	if len(audio) == 0 {
		return nil, "the form has no \"file\": send the audio as its file part"
	}
	file, name, ctype, why := deepSeekFile(audio)
	if why != "" {
		return nil, why
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="` + name + `"`},
		"Content-Type":        {ctype},
	})
	part.Write(file)
	form.Close()
	return &vendorAsk{url: deepSeekASR, body: body.Bytes(), ctype: form.FormDataContentType(), proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			var res struct {
				Text   *string  `json:"text"`
				Millis *float64 `json:"duration_ms"`
			}
			if json.Unmarshal(b, &res) != nil || res.Text == nil {
				return nil, "", 0, 0, fmt.Errorf("the answer isn't DeepSeek's transcript: %.200s", b)
			}
			if format == "text" {
				return []byte(*res.Text), "text/plain; charset=utf-8", 0, 0, nil
			}
			said := map[string]any{"text": *res.Text}
			if format == "verbose_json" {
				said["task"], said["language"], said["segments"] = "transcribe", a.language, []any{}
			}
			if res.Millis != nil {
				secs := *res.Millis / 1000
				said["usage"] = map[string]any{"type": "duration", "seconds": secs}
				if format == "verbose_json" {
					said["duration"] = secs
				}
			}
			out, _ := json.Marshal(said)
			return out, "application/json", 0, 0, nil
		}}, ""
}

// wavFile is what a WAV file says of its samples, and the samples.
type wavFile struct {
	pcm                  bool // whole numbers, not floats or a codec's
	bits, channels, rate int
	data                 []byte
}

func (w wavFile) String() string {
	kind := "PCM"
	if !w.pcm {
		kind = "float or compressed audio"
	}
	return fmt.Sprintf("%d-bit %s at %d Hz in %d channel(s)", w.bits, kind, w.rate, w.channels)
}

// readWAV reads a WAV file. One written while it is made names no true
// length, 0 or more than there is: its samples are then all that follows.
func readWAV(b []byte) (w wavFile, ok bool) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return w, false
	}
	for b = b[12:]; len(b) >= 8; {
		id, size := string(b[:4]), int(binary.LittleEndian.Uint32(b[4:]))
		b = b[8:]
		if id == "data" {
			if size == 0 || size > len(b) {
				size = len(b)
			}
			w.data = b[:size]
			return w, w.rate > 0
		}
		size = min(size, len(b))
		if id == "fmt " && size >= 16 {
			tag := binary.LittleEndian.Uint16(b)
			if tag == 0xFFFE && size >= 26 { // extensible: the kind is its subformat's
				tag = binary.LittleEndian.Uint16(b[24:])
			}
			w.pcm = tag == 1
			w.channels = int(binary.LittleEndian.Uint16(b[2:]))
			w.rate = int(binary.LittleEndian.Uint32(b[4:]))
			w.bits = int(binary.LittleEndian.Uint16(b[14:]))
		}
		b = b[min(size+size&1, len(b)):] // chunks start on even bytes
	}
	return w, false
}
