package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// transcribe serves OpenAI's speech-to-text APIs (#2053):
// POST /v1/audio/transcriptions and /v1/audio/translations. The body is the
// multipart form OpenAI's take (file, model, language, prompt,
// response_format…); it goes to the model's provider at its OpenAI-style
// base + path as the client sent it, boundary and all, and the vendor's
// answer comes back as it said it, in its own type (json, text, srt, vtt).
// Only the form's model, the provider's own id of it, a prompt masked as the
// settings say, and the language where the model reads it (manyLanguages) are
// ever rewritten. It is routed, limited and recorded as an embeddings call is
// (serveRetrieval).
func (s *Server) transcribe(path, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, admitted := s.requestBody(w, r, provider.Chat)
		if !admitted {
			return
		}
		start := time.Now()
		a, err := readAudioForm(r.Header.Get("Content-Type"), body)
		if err != nil {
			writeError(w, provider.Chat, 400, err.Error())
			return
		}
		a.op = operation
		if a.model == "" {
			// a form that names no model is served by Settings › Models
			// › Speech's pick, as an image request's is by Images'
			a.pick = &audioChoice{kind: catalog.ServesTranscription, asIs: a.asIs()}
			if !a.pick.choose() {
				writeError(w, provider.Chat, 400, audioUnset(catalog.ServesTranscription, "name the model: the form's \"model\" is a magpie model id, provider/model (openai/gpt-transcribe, groq/whisper-large-v3)"))
				return
			}
			a.model = a.pick.ref
		}
		for s.serveRetrieval(w, r, path, operation, start, a.model, a) {
			a.model, a.masked = a.pick.ref, nil
		}
	}
}

// audioFieldMost bounds a field of the form magpie reads, a prompt in
// several parts as one.
const audioFieldMost = 1 << 20

// audioForm is a speech-to-text request: its multipart body as sent, and
// the fields magpie reads or may rewrite.
type audioForm struct {
	raw      []byte
	ctype    string // as sent, its boundary in it
	boundary string
	model    string
	prompt   string
	// pick is Settings' choice of the model when the form named none, to be
	// written into it
	pick *audioChoice
	// named is how many parts of the form the vendor could read a model
	// in, one with a file name among them
	named int
	// held says which of the provider's models the form's other fields may
	// name, when its key is held to some or some are turned off (judgedNames)
	held *heldNames
	// op is the API asked: transcriptions or translations
	op string
	// language and format are the form's language and response_format,
	// for a vendor asked in its own shape (DashScope's, speech_dashscope.go)
	language, format string
	// languages: the form names its languages as gpt-transcribe reads them
	// (languages[]), so a language beside them isn't sent there too
	languages bool
	// granularities are the form's timestamp_granularities (word,
	// segment), for a vendor that times the words only when asked
	// (Gemini Transcribe's, transcribe_gemini.go)
	granularities []string
	// masked is the prompt as it goes to a vendor, when masking changed it
	masked *string
}

// readAudioForm reads the form's model and prompt; the rest of it, the
// audio among it, is left as it is.
func readAudioForm(ctype string, body []byte) (*audioForm, error) {
	mt, params, err := mime.ParseMediaType(ctype)
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("send the audio as multipart/form-data, as OpenAI's /v1/audio/transcriptions takes it: a file and a model")
	}
	a := &audioForm{raw: body, ctype: ctype, boundary: params["boundary"]}
	mr := multipart.NewReader(bytes.NewReader(body), a.boundary)
	var prompts []string
	for {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("the multipart form doesn't parse: " + err.Error())
		}
		if namesModelPart(p) {
			a.named++
		}
		switch p.FormName() {
		case "languages[]", "languages":
			a.languages = true
		case "model", "prompt", "language", "response_format", "timestamp_granularities[]", "timestamp_granularities":
			if p.FileName() != "" {
				continue
			}
			v, err := io.ReadAll(io.LimitReader(p, audioFieldMost+1))
			if err != nil {
				return nil, errors.New("the multipart form doesn't parse: " + err.Error())
			}
			if len(v) > audioFieldMost {
				// what is past it would go to the vendor unread, unmasked too
				return nil, fmt.Errorf("the form's %s is over %d KB", p.FormName(), audioFieldMost>>10)
			}
			switch p.FormName() {
			case "model":
				a.model = strings.TrimSpace(string(v))
				if err := nameFits(a.model); err != nil {
					return nil, err
				}
			case "prompt":
				prompts = append(prompts, string(v))
			case "language":
				a.language = strings.TrimSpace(string(v))
			case "timestamp_granularities[]", "timestamp_granularities":
				for _, g := range strings.Split(string(v), ",") {
					if g = strings.ToLower(strings.TrimSpace(g)); g != "" {
						a.granularities = append(a.granularities, g)
					}
				}
			default:
				a.format = strings.TrimSpace(string(v))
			}
		}
	}
	// Which of several prompts a vendor reads is its own affair, so they
	// are masked as one, and go as one when that changed them (forModel).
	if a.prompt = strings.Join(prompts, "\n"); len(a.prompt) > audioFieldMost {
		return nil, fmt.Errorf("the form's prompt is over %d KB", audioFieldMost>>10)
	}
	return a, nil
}

func (a *audioForm) chosen() *audioChoice { return a.pick }

// asIs is whether the form asks what whisper-1 does and gpt-transcribe
// doesn't: a transcript in another format than json, or timed, or a
// translation. Automatic leaves such a request on the model it has.
func (a *audioForm) asIs() bool {
	return a.op == "translations" || len(a.granularities) > 0 || a.format != "" && !strings.EqualFold(a.format, "json")
}

// file is the form's first file part: its bytes, name and type. It is read
// only for a vendor that takes the audio in a shape of its own, so a form
// passed on as sent is never copied.
func (a *audioForm) file() (audio []byte, name, ctype string, err error) {
	mr := multipart.NewReader(bytes.NewReader(a.raw), a.boundary)
	for {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			return nil, "", "", nil
		}
		if err != nil {
			return nil, "", "", errors.New("the multipart form doesn't parse: " + err.Error())
		}
		if p.FormName() != "file" {
			continue
		}
		v, err := io.ReadAll(p)
		if err != nil {
			return nil, "", "", errors.New("the multipart form doesn't parse: " + err.Error())
		}
		return v, p.FileName(), p.Header.Get("Content-Type"), nil
	}
}

// mask masks the prompt, the form's only text a vendor is sent; the
// audio can't be, and the transcript gets the masked values back.
func (a *audioForm) mask(ctx context.Context, w http.ResponseWriter) (http.ResponseWriter, func(), maskHits, string, error) {
	if a.prompt == "" {
		return w, func() {}, maskHits{}, "", nil
	}
	w, masked, done, hits, err := redactedPromptHits(ctx, w, a.prompt)
	if masked != a.prompt {
		a.masked = &masked
	}
	return w, done, hits, masked, err
}

// forModel is the form as sent when nothing in it changes; otherwise it is
// written again part by part, under the same boundary, with the model the
// provider's own id, the prompt masked, and the language where the model
// reads it (manyLanguages).
func (a *audioForm) forModel(model string) ([]byte, string, error) {
	many := a.language != "" && manyLanguages(model)
	if model == a.model && a.masked == nil && a.pick == nil && a.named == 1 && a.held == nil && !many {
		return a.raw, a.ctype, nil
	}
	named, spoken, prompted := false, a.languages, false
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.SetBoundary(a.boundary); err != nil {
		return nil, "", err
	}
	mr := multipart.NewReader(bytes.NewReader(a.raw), a.boundary)
	for {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", errors.New("the multipart form doesn't parse: " + err.Error())
		}
		if namesModelPart(p) {
			// one model, under its own name: a vendor that takes the first
			// of two, or one sent as a file, ran another than magpie read
			if !named {
				named = true
				if err := mw.WriteField("model", model); err != nil {
					return nil, "", err
				}
			}
			continue
		}
		name := p.FormName()
		if many && name == "language" && p.FileName() == "" {
			if spoken {
				continue
			}
			spoken, name = true, "languages[]"
			if a.held == nil {
				if err := mw.WriteField(name, a.language); err != nil {
					return nil, "", err
				}
				continue
			}
		}
		if a.held != nil && p.FileName() == "" && name != "file" && name != "prompt" {
			v, err := io.ReadAll(io.LimitReader(p, 1<<20))
			if err != nil {
				return nil, "", errors.New("the multipart form doesn't parse: " + err.Error())
			}
			h := &heldNames{allowed: a.held.allowed, upstream: model, offOnly: a.held.offOnly}
			if kept, ok := h.field(strings.TrimSuffix(name, "[]"), string(v)); ok {
				text, _ := kept.(string)
				if h.offOnly && name == p.FormName() && text == string(v) {
					// as it came, its own headers with it
					pw, err := mw.CreatePart(p.Header)
					if err != nil {
						return nil, "", err
					}
					pw.Write(v)
					continue
				}
				if err := mw.WriteField(name, text); err != nil {
					return nil, "", err
				}
			}
			continue
		}
		prompt := p.FormName() == "prompt" && p.FileName() == "" && a.masked != nil
		if prompt && prompted {
			continue // it is in the first one's, masked
		}
		pw, err := mw.CreatePart(p.Header)
		if err != nil {
			return nil, "", err
		}
		switch {
		case prompt:
			prompted = true
			io.WriteString(pw, *a.masked)
		default:
			if _, err := io.Copy(pw, p); err != nil {
				return nil, "", err
			}
		}
	}
	if !named {
		if err := mw.WriteField("model", model); err != nil {
			return nil, "", err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// manyLanguages is whether model reads the language spoken from languages[],
// several of them, and not from language: OpenAI's gpt-transcribe, whose
// API takes one of the two fields and not both
// (developers.openai.com/api/docs/guides/transcription). Every client
// written for whisper-1 sends language.
func manyLanguages(model string) bool {
	own := strings.ToLower(model[strings.LastIndex(model, "/")+1:])
	return own == "gpt-transcribe" || strings.HasPrefix(own, "gpt-transcribe-20")
}

// namesModelPart says a part of a form is one a vendor may take the model
// from: named model in any letter case, a file's part too, or by a
// Content-Disposition Go can't read and another parser may.
func namesModelPart(p *multipart.Part) bool {
	said := p.Header.Values("Content-Disposition")
	if name := p.FormName(); name != "" && len(said) == 1 {
		return strings.EqualFold(strings.TrimSpace(name), "model")
	}
	return strings.Contains(strings.ToLower(strings.Join(said, ";")), "model")
}

// answerType is the vendor's own: a transcript asked as text, srt or vtt
// is no JSON.
func (a *audioForm) answerType(got string) string {
	if got == "" {
		return "application/json"
	}
	return got
}

// answeredTokens is the output tokens an answer says it counted:
// gpt-4o-transcribe's usage.output_tokens; whisper's answer counts none.
func answeredTokens(b []byte) int {
	var a struct {
		Usage struct {
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &a) != nil {
		return 0
	}
	return a.Usage.Output
}
