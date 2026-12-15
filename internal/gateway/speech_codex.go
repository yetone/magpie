package gateway

// A ChatGPT (Codex) account transcribes audio through its backend's
// dictation endpoint (codex-rs/backend-client/src/client.rs
// transcribe_audio, and the Codex desktop app's composer dictation):
//
//	POST <backend>/transcribe   (https://chatgpt.com/backend-api/transcribe)
//	Content-Type: multipart/form-data; boundary=…
//	  file: audio bytes (audio/wav, audio/mpeg, audio/mp4, audio/webm, audio/ogg)
//	  language: optional BCP-47 / ISO-639-1 hint
//	→ {"text": "…"}
//
// ChatGPT picks the transcription model itself and takes no model field;
// magpie exposes it as codex/codex-transcribe on /v1/audio/transcriptions
// and in Settings › Models › Speech.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"path"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// codexTranscribes reports whether p is asked for model at ChatGPT's
// dictation endpoint: a ChatGPT (Codex) account asked for codex-transcribe
// or any transcription model id on it.
func codexTranscribes(p provider.Provider, model string) bool {
	if !p.TranscribesCodex() {
		return false
	}
	own := p.OwnModelID(model)
	return own == provider.CodexTranscriber || catalog.ServesOf(own) == catalog.ServesTranscription
}

// codexAudioFormat maps the uploaded file's MIME type or filename extension
// to one of the five formats ChatGPT's /transcribe accepts (codex-rs
// backend-client/src/client.rs). A generic Content-Type such as
// application/octet-stream (as multipart.Writer.CreateFormFile sends) falls
// back to the filename's extension.
func codexAudioFormat(name, ctype string) (mimeType, ext string, ok bool) {
	mt, _, _ := mime.ParseMediaType(ctype)
	mt = strings.ToLower(strings.TrimSpace(mt))
	switch mt {
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio/wav", "wav", true
	case "audio/mpeg", "audio/mp3":
		return "audio/mpeg", "mp3", true
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "audio/mp4", "m4a", true
	case "audio/webm":
		return "audio/webm", "webm", true
	case "audio/ogg", "audio/opus":
		return "audio/ogg", "ogg", true
	}
	if strings.HasPrefix(mt, "audio/") {
		return "", "", false
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(name))) {
	case ".wav", ".wave":
		return "audio/wav", "wav", true
	case ".mp3", ".mpga":
		return "audio/mpeg", "mp3", true
	case ".m4a", ".mp4":
		return "audio/mp4", "m4a", true
	case ".webm":
		return "audio/webm", "webm", true
	case ".ogg", ".oga", ".opus":
		return "audio/ogg", "ogg", true
	}
	return "", "", false
}

// codexTranscription asks ChatGPT's /backend-api/transcribe with the form's
// audio file and optional language hint, returning OpenAI's json (the
// default), text or verbose_json. Translations and timed subtitle formats
// (srt, vtt) aren't produced by /transcribe and are turned away.
func (a *audioForm) codexTranscription(p provider.Provider) (*vendorAsk, string) {
	if a.op == "translations" {
		return nil, "ChatGPT's dictation transcribes in the language spoken and makes no translation: ask /v1/audio/transcriptions"
	}
	format := strings.ToLower(a.format)
	switch format {
	case "", "json", "text", "verbose_json":
	default:
		return nil, fmt.Sprintf("response_format %q isn't one ChatGPT's dictation can be given back in: json (the default), text or verbose_json", a.format)
	}
	audio, name, ftype, err := a.file()
	if err != nil {
		return nil, err.Error()
	}
	if len(audio) == 0 {
		return nil, "the form has no \"file\": send the audio as its file part"
	}
	mt, ext, ok := codexAudioFormat(name, ftype)
	if !ok {
		got := ftype
		if got == "" || strings.EqualFold(got, "application/octet-stream") {
			got = name
		}
		return nil, fmt.Sprintf("ChatGPT's dictation takes wav, mp3, m4a, webm or ogg audio, not %q", got)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="audio.%s"`, ext))
	h.Set("Content-Type", mt)
	pw, err := mw.CreatePart(h)
	if err != nil {
		return nil, err.Error()
	}
	if _, err := pw.Write(audio); err != nil {
		return nil, err.Error()
	}
	if lang := strings.TrimSpace(a.language); lang != "" {
		if err := mw.WriteField("language", lang); err != nil {
			return nil, err.Error()
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err.Error()
	}
	base := strings.TrimRight(p.Base(provider.Responses), "/")
	u := strings.TrimSuffix(base, "/codex") + "/transcribe"
	return &vendorAsk{
		url:   u,
		body:  buf.Bytes(),
		ctype: mw.FormDataContentType(),
		proto: provider.Responses,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			var res struct {
				Text *string `json:"text"`
			}
			if json.Unmarshal(b, &res) != nil || res.Text == nil {
				return nil, "", 0, 0, fmt.Errorf("the answer isn't ChatGPT's transcript: %.200s", b)
			}
			text := *res.Text
			switch format {
			case "text":
				return []byte(text), "text/plain; charset=utf-8", 0, 0, nil
			case "verbose_json":
				out, _ := json.Marshal(map[string]any{"task": "transcribe", "language": a.language, "text": text, "segments": []any{}})
				return out, "application/json", 0, 0, nil
			}
			out, _ := json.Marshal(map[string]string{"text": text})
			return out, "application/json", 0, 0, nil
		},
	}, ""
}
