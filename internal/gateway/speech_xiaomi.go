package gateway

// Xiaomi MiMo's ASR model (mimo-v2.5-asr) transcribes audio through MiMo's
// OpenAI-compatible Chat Completions endpoint using a single user message
// with an input_audio content part, rather than /v1/audio/transcriptions
// (mimo.mi.com/docs/zh-CN/api/audio/Speech-Recognition-post, #10289):
//
//	POST <chat-base>/chat/completions
//	{"model": "mimo-v2.5-asr",
//	 "messages": [{"role": "user", "content": [
//	   {"type": "input_audio", "input_audio": {"data": "data:audio/wav;base64,…", "format": "wav"}}
//	 ]}],
//	 "asr_options": {"language": "auto"|"zh"|"en"},
//	 "stream": false}
//	→ {"choices": [{"message": {"content": "…"}}],
//	   "usage": {"prompt_tokens": n, "completion_tokens": m, "seconds": s}}

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"path"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

func xiaomiProvider(p provider.Provider) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() {
		return false
	}
	if p.VendorPreset() == "xiaomi" {
		return true
	}
	h := p.VendorHost()
	return h == "xiaomimimo.com" || strings.HasSuffix(h, ".xiaomimimo.com")
}

func isMiMoASR(model string) bool { return isMiMo(model, "-asr") }

// isMiMo is whether model is one of MiMo's of a kind: "-asr" or "-tts",
// with what follows it ("mimo-v2.5-tts-voicedesign").
func isMiMo(model, kind string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	return strings.HasPrefix(m, "mimo-") && (strings.HasSuffix(m, kind) || strings.Contains(m, kind+"-"))
}

// xiaomiTranscribes is whether p is asked for model via Xiaomi MiMo's
// Chat Completions input_audio ASR shape instead of multipart /audio/transcriptions.
func xiaomiTranscribes(p provider.Provider, model string) bool {
	return xiaomiProvider(p) && p.Base(provider.Chat) != "" && isMiMoASR(model)
}

func xiaomiASRLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case l == "auto":
		return "auto"
	case l == "zh" || strings.HasPrefix(l, "zh-") || strings.HasPrefix(l, "zh_"):
		return "zh"
	case l == "en" || strings.HasPrefix(l, "en-") || strings.HasPrefix(l, "en_"):
		return "en"
	default:
		return ""
	}
}

func (a *audioForm) xiaomiTranscription(p provider.Provider, model string) (*vendorAsk, string) {
	if a.op == "translations" {
		return nil, model + " transcribes in the language spoken; Xiaomi MiMo ASR makes no translation: ask /v1/audio/transcriptions"
	}
	format := strings.ToLower(strings.TrimSpace(a.format))
	switch format {
	case "", "json", "text", "verbose_json":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one Xiaomi MiMo ASR can be given back in: json (the default), text or verbose_json", a.format)
	}
	audio, name, ftype, err := a.file()
	if err != nil {
		return nil, err.Error()
	}
	if len(audio) == 0 {
		return nil, `the form has no "file": send the audio as its file part`
	}
	kind := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	mt, _, _ := mime.ParseMediaType(ftype)
	if kind == "" {
		if sub, ok := strings.CutPrefix(mt, "audio/"); ok {
			kind = strings.TrimPrefix(sub, "x-")
		}
	}
	var mimeType string
	switch kind {
	case "", "wav", "wave":
		kind, mimeType = "wav", "audio/wav"
	case "mp3", "mpeg", "mpga":
		kind, mimeType = "mp3", "audio/mpeg"
	default:
		return nil, fmt.Sprintf("Xiaomi MiMo ASR accepts wav or mp3 audio, not %q", kind)
	}
	payload := map[string]any{
		"model": model,
		"messages": []map[string]any{{
			"role": "user",
			"content": []map[string]any{{
				"type": "input_audio",
				"input_audio": map[string]string{
					"data":   "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(audio),
					"format": kind,
				},
			}},
		}},
		"stream": false,
	}
	if lang := xiaomiASRLang(a.language); lang != "" {
		payload["asr_options"] = map[string]string{"language": lang}
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(p.Base(provider.Chat), "/") + "/chat/completions"
	return &vendorAsk{
		url:   url,
		body:  body,
		proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			var res struct {
				Choices []struct {
					Message struct {
						Content json.RawMessage `json:"content"`
					} `json:"message"`
				} `json:"choices"`
				Usage struct {
					PromptTokens     int     `json:"prompt_tokens"`
					CompletionTokens int     `json:"completion_tokens"`
					Seconds          float64 `json:"seconds"`
				} `json:"usage"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(b, &res) != nil {
				return nil, "", 0, 0, fmt.Errorf("the answer isn't Xiaomi MiMo ASR's transcript: %.200s", b)
			}
			if res.Error != nil && res.Error.Message != "" {
				return nil, "", 0, 0, errors.New(res.Error.Message)
			}
			if len(res.Choices) == 0 {
				return nil, "", 0, 0, fmt.Errorf("the answer has no transcript: %.200s", b)
			}
			text := chatContentText(res.Choices[0].Message.Content)
			switch format {
			case "text":
				return []byte(text), "text/plain; charset=utf-8", res.Usage.PromptTokens, res.Usage.CompletionTokens, nil
			case "verbose_json":
				out, _ := json.Marshal(map[string]any{
					"task":     "transcribe",
					"language": a.language,
					"duration": res.Usage.Seconds,
					"text":     text,
					"segments": []any{},
				})
				return out, "application/json", res.Usage.PromptTokens, res.Usage.CompletionTokens, nil
			}
			out, _ := json.Marshal(map[string]string{"text": text})
			return out, "application/json", res.Usage.PromptTokens, res.Usage.CompletionTokens, nil
		},
	}, ""
}

// xiaomiSpeaks is whether p is asked for model as MiMo's text to speech is:
// on Chat Completions, since MiMo has no /audio/speech.
func xiaomiSpeaks(p provider.Provider, model string) bool {
	return xiaomiProvider(p) && p.Base(provider.Chat) != "" && isMiMo(model, "-tts")
}

// MiMo's two models that read in no voice of its own: one makes the voice
// from a description, the other copies a recording.
func isMiMoVoiceDesign(model string) bool {
	return isMiMo(model, "-tts") && strings.Contains(strings.ToLower(model), "voicedesign")
}

func isMiMoVoiceClone(model string) bool {
	return isMiMo(model, "-tts") && strings.Contains(strings.ToLower(model), "voiceclone")
}

// needsVoiceMade is whether p's speech model, by the id p lists it by,
// reads nothing until the request describes or records a voice. The chat
// page, artifacts and calls send a text and a voice's name, so such a model
// isn't offered for them (servingEach, audioServes); a request that names it
// is served as it asks. Another magpie's MiMo is served by this code there.
func needsVoiceMade(p provider.Provider, model string) bool {
	if !xiaomiProvider(p) && !p.IsRemoteMagpie() {
		return false
	}
	own := p.OwnModelID(model)
	return isMiMoVoiceDesign(own) || isMiMoVoiceClone(own)
}

// MiMo reads the assistant's message, not the user's. The latter is
// direction: optional, but for voicedesign, whose voice it describes.
// Like ASR this goes to the configured Chat base, including a Token
// Plan's region (#11495, #9553). speed has no field there and is left out.
// https://mimo.mi.com/docs/zh-CN/api/audio/tts-post
func (sp *speechRequest) xiaomiSpeech(p provider.Provider, model string) (*vendorAsk, string) {
	text := str(sp.req, "input")
	if strings.TrimSpace(text) == "" {
		return nil, `"input" is empty: there is nothing to read aloud`
	}
	format := strings.ToLower(str(sp.req, "response_format"))
	var mimeType string
	switch format {
	case "", "mp3":
		format, mimeType = "mp3", "audio/mpeg"
	case "wav":
		mimeType = "audio/wav"
	case "pcm", "pcm16":
		format, mimeType = "pcm16", "audio/pcm"
	default:
		return nil, fmt.Sprintf("response_format %q isn't one Xiaomi MiMo reads in: mp3 (the default), wav or pcm", format)
	}
	if str(sp.req, "stream_format") == "sse" {
		return nil, "Xiaomi MiMo speech is answered whole here: ask without stream_format sse"
	}
	var voice string
	if v := sp.req["voice"]; v != nil && json.Unmarshal(v, &voice) != nil {
		return nil, `Xiaomi MiMo takes "voice" as a name, such as mimo_default`
	}
	how := strings.TrimSpace(str(sp.req, "instructions"))
	audio := map[string]string{"format": format}
	// The chat page and artifacts send OpenAI names (nova, onyx…).
	// Leave MiMo names, including ones added later, to the vendor.
	switch _, openai := openAIVoices[strings.ToLower(strings.TrimSpace(voice))]; {
	case isMiMoVoiceDesign(model):
		if how == "" {
			return nil, model + ` makes a voice from its description: say how it sounds in "instructions"`
		}
	case isMiMoVoiceClone(model):
		if !strings.HasPrefix(voice, "data:") {
			return nil, model + ` copies a recorded voice: send an mp3 or wav of it in "voice", as data:audio/wav;base64,…`
		}
		audio["voice"] = voice
	case strings.TrimSpace(voice) == "" || openai:
		audio["voice"] = "mimo_default"
	default:
		audio["voice"] = voice
	}
	var messages []map[string]string
	if how != "" {
		messages = append(messages, map[string]string{"role": "user", "content": how})
	}
	messages = append(messages, map[string]string{"role": "assistant", "content": text})
	body, _ := json.Marshal(map[string]any{"model": model, "messages": messages, "audio": audio, "stream": false})
	url := strings.TrimRight(p.Base(provider.Chat), "/") + "/chat/completions"
	return &vendorAsk{url: url, body: body, proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			var res struct {
				Choices []struct {
					Message struct {
						Audio struct{ Data []byte }
					}
					FinishReason string `json:"finish_reason"`
				}
				Usage struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				}
				Error *struct{ Message string }
			}
			if json.Unmarshal(b, &res) != nil {
				return nil, "", 0, 0, fmt.Errorf("the answer isn't Xiaomi MiMo's speech: %.200s", b)
			}
			if res.Error != nil && res.Error.Message != "" {
				return nil, "", 0, 0, errors.New(res.Error.Message)
			}
			if len(res.Choices) == 0 || len(res.Choices[0].Message.Audio.Data) == 0 {
				why := ""
				if len(res.Choices) > 0 && res.Choices[0].FinishReason != "" {
					why = " (finish_reason " + res.Choices[0].FinishReason + ")"
				}
				return nil, "", 0, 0, errors.New("Xiaomi MiMo answered without audio" + why)
			}
			return res.Choices[0].Message.Audio.Data, mimeType, res.Usage.PromptTokens, res.Usage.CompletionTokens, nil
		},
	}, ""
}
